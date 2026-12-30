import { AUDIO_LEVEL_SAMPLE_INTERVAL_MS, CallAudioLevels } from '$lib/audio/callAudioLevels';
import {
  microphoneCaptureOptions,
  microphoneProcessingOptions,
  type MicrophoneMode
} from '$lib/audio/microphoneCapture';
import {
  isScreenShareAudioSafe,
  SCREEN_SHARE_PUBLISH_OPTIONS,
  screenShareCaptureOptions
} from '$lib/audio/screenShareAudio';
import type { MicrophoneProcessor } from '$lib/audio/microphoneProcessor';
import { GATE_OFF, microphoneMeter } from '$lib/audio/noiseGate';
import { participantVolumeGain } from '$lib/audio/participantVolume';
import { endCallVideo } from '$lib/state/callPictureInPicture';
import { CallMediaSession } from '$lib/state/callMediaSession';
import { beginCallAudioSession } from '$lib/state/callAudioSession';
import { CallAudioDiagnostics } from '$lib/state/callAudioDiagnostics';
import { toastError } from '$lib/utils/errorMessage';
/**
 * Voice call state — manages LiveKit connection for voice/video calls.
 *
 * Per-instance class that wraps livekit-client's Room instance.
 * Handles joining/leaving calls, mute toggle, camera toggle,
 * screen share toggle, and audio/video device selection.
 */

import {
  CallPreferencesState,
  availableCallDevice,
  DEFAULT_PARTICIPANT_AUDIO,
  normalizeParticipantVolume,
  type ParticipantAudioPreferences,
  type ParticipantVolumeControl
} from './callPreferences.svelte';
import type {
  Participant,
  RemoteTrack,
  RemoteTrackPublication,
  RemoteParticipant,
  Room,
  Track
} from 'livekit-client';
import { toast } from '$lib/ui/toast';
import { playCallSound } from '$lib/audio/callSounds';
import { m } from '$lib/i18n/messages';
import { Code, isConnectCode } from '@chatto/client/api/connect';
import type { VoiceCallAPI } from '@chatto/client/api/voiceCalls';
import type { NativeScreenSharePublisherSession } from '$lib/desktop/nativeScreenSharePublisher';

import {
  NO_CALL_PERMISSIONS,
  type CallConnection,
  type CallParticipantTransition,
  type CallPermissions
} from './callTypes';

export { NO_CALL_PERMISSIONS, type CallPermissions };

export type CallParticipantInfo = {
  identity: string;
  name: string;
  login: string;
  avatarUrl: string | null;
  isBot?: boolean;
  isMuted: boolean;
  isLocal: boolean;
  connectionQuality: 'excellent' | 'good' | 'poor' | 'lost' | 'unknown';
  isCameraEnabled: boolean;
  videoTrack: Track | null;
  isScreenShareEnabled: boolean;
  screenShareTrack: Track | null;
  isLocallyMuted: boolean;
};

/** Non-reactive audio level snapshot, read imperatively by the UI at ~60ms. */
export type AudioLevelInfo = {
  isSpeaking: boolean;
  audioLevel: number;
};

/**
 * Normalized level for a voice-activity display. A participant that LiveKit
 * reports as speaking without a level gets a small visible level. Callers
 * apply mute state.
 */
export function voiceActivityLevel({ audioLevel, isSpeaking }: AudioLevelInfo): number {
  return audioLevel > 0 ? audioLevel : isSpeaking ? 0.06 : 0;
}

export type CallTransitionSoundDecision = 'play' | 'defer' | 'skip';

/** Metadata embedded in the LiveKit token by the backend. */
type ParticipantMetadata = {
  login?: string;
  avatarUrl?: string;
  isBot?: boolean;
  publisherKind?: string;
  ownerIdentity?: string;
};

type LiveKitModule = typeof import('livekit-client');

const RECENTLY_DISCONNECTED_CALL_SOUND_MS = 5_000;
const MEDIA_DEVICE_TOAST_DEDUPLICATION_MS = 1_500;
/** Time a new speaker must stay the loudest remote speaker before replacing the current one. */
export const ACTIVE_SPEAKER_HOLD_MS = 3_000;
let liveKitModule: LiveKitModule | null = null;
let liveKitModulePromise: Promise<LiveKitModule> | null = null;

/** Serialize media joins across servers in this app; only one call may own media. */
const callCoordinator: { pending: Promise<void>; active: VoiceCallState | null } = {
  pending: Promise.resolve(),
  active: null
};

/** An explicit join may replace the active call. An automatic join must keep it. */
export type CallJoinIntent = 'explicit' | 'automatic';

async function loadLiveKit(): Promise<LiveKitModule> {
  liveKitModulePromise ??= import('livekit-client')
    .then((module) => {
      liveKitModule = module;
      return module;
    })
    .catch((error: unknown) => {
      liveKitModulePromise = null;
      throw error;
    });
  return liveKitModulePromise;
}

/** Upper limit for microphone Opus audio. */
const MICROPHONE_MAX_BITRATE = 64_000;

/**
 * Capture and publish a browser screen share. Chatto creates the tracks itself
 * so that it can drop captured audio before publication when that audio could
 * contain remote call playback (see `isScreenShareAudioSafe`).
 */
async function publishBrowserScreenShare(room: Room): Promise<void> {
  const { Track } = getLoadedLiveKit();
  const participant = room.localParticipant;
  let tracks = await participant.createScreenTracks(screenShareCaptureOptions());
  const video = tracks.find((track) => track.source === Track.Source.ScreenShare);
  const audio = tracks.find((track) => track.source === Track.Source.ScreenShareAudio);
  if (
    audio &&
    (!video || !isScreenShareAudioSafe(video.mediaStreamTrack, audio.mediaStreamTrack))
  ) {
    audio.stop();
    tracks = tracks.filter((track) => track !== audio);
  }
  try {
    for (const track of tracks) {
      await participant.publishTrack(track, SCREEN_SHARE_PUBLISH_OPTIONS);
    }
  } catch (err) {
    // Remove a partial share. Unpublishing a track that was not published is a no-op.
    await Promise.allSettled(tracks.map((track) => participant.unpublishTrack(track)));
    for (const track of tracks) track.stop();
    throw err;
  }
}

function getLoadedLiveKit(): LiveKitModule {
  if (!liveKitModule) {
    throw new Error('LiveKit must be loaded before using an active call');
  }
  return liveKitModule;
}

type VoiceCallMediaDeviceTarget = 'microphone' | 'camera' | 'screen' | 'speaker' | 'device';
type VoiceCallMediaDeviceContext = 'join' | 'enable' | 'switch' | 'event';
type MediaDeviceFailureKind =
  'permission-denied' | 'not-found' | 'in-use' | 'constraint' | 'aborted' | 'unknown';

export class VoiceCallJoinError extends Error {
  readonly userMessage: string;
  readonly cause?: unknown;

  constructor(message: string, userMessage: string, cause?: unknown) {
    super(message);
    this.name = 'VoiceCallJoinError';
    this.userMessage = userMessage;
    this.cause = cause;
  }
}

export function getVoiceCallJoinErrorMessage(err: unknown): string {
  if (err instanceof VoiceCallJoinError) return err.userMessage;
  if (isConnectCode(err, Code.ResourceExhausted)) return m('voice.participant_limit');

  const message = errorMessage(err);
  if (/signal connection|serverunreachable|websocket|web socket|abort handler/i.test(message)) {
    return m('voice.signaling_failed');
  }
  if (/e2ee|cryptor|encoded transform|insertable stream/i.test(message)) {
    return m('voice.encrypted_unsupported');
  }

  return m('voice.join_failed');
}

export function getVoiceCallMediaDeviceErrorMessage(
  target: VoiceCallMediaDeviceTarget,
  err: unknown,
  context: VoiceCallMediaDeviceContext = 'event'
): string {
  const failure = classifyMediaDeviceFailure(err);

  if (target === 'microphone' && context === 'join') {
    switch (failure) {
      case 'permission-denied':
        return m('voice.microphone_join_denied');
      case 'not-found':
        return m('voice.microphone_join_not_found');
      case 'in-use':
        return m('voice.microphone_join_in_use');
      default:
        return m('voice.microphone_join_failed');
    }
  }

  if (target === 'microphone') {
    switch (failure) {
      case 'permission-denied':
        return m('voice.microphone_denied');
      case 'not-found':
        return m('voice.microphone_not_found');
      case 'in-use':
        return m('voice.microphone_in_use');
      default:
        return m('voice.microphone_failed');
    }
  }

  if (target === 'camera') {
    switch (failure) {
      case 'permission-denied':
        return m('voice.camera_denied');
      case 'not-found':
        return m('voice.camera_not_found');
      case 'in-use':
        return m('voice.camera_in_use');
      default:
        return m('voice.camera_failed');
    }
  }

  if (target === 'screen') {
    if (failure === 'permission-denied' || failure === 'aborted') {
      return m('voice.screen_share_blocked');
    }
    return m('voice.screen_share_failed');
  }

  if (target === 'speaker') {
    return m('voice.speaker_switch_failed');
  }

  if (context === 'switch') {
    return m('voice.device_switch_failed');
  }

  return m('voice.media_device_failed');
}

export class VoiceCallState implements CallConnection {
  #api: VoiceCallAPI;

  // Current call context
  roomId = $state<string | null>(null);

  // Connection state
  connecting = $state(false);
  connected = $state(false);

  /** System media controls follow the call, independent of the current route. */
  private mediaSession: CallMediaSession | null = null;

  /** Release this call's browser audio intent after its media stops. */
  private releaseAudioSession: (() => void) | null = null;
  private audioDiagnostics: CallAudioDiagnostics | null = null;

  // Audio state
  isMuted = $state(false);
  // True while LiveKit is applying local device enable/disable changes.
  isMicrophonePending = $state(false);

  // Video state — camera is always disabled by default
  isCameraEnabled = $state(false);
  // True while LiveKit is applying local camera enable/disable changes.
  isCameraPending = $state(false);
  isScreenShareEnabled = $state(false);
  // True while LiveKit is applying local screen-share enable/disable changes.
  isScreenSharePending = $state(false);
  isNativeScreenShareEnabled = $state(false);
  isNativeScreenSharePending = $state(false);
  nativeScreenShareSourceName = $state<string | null>(null);

  // Participants (including local)
  participants = $state<CallParticipantInfo[]>([]);

  /**
   * Identity of the remote participant who spoke most recently, from LiveKit's
   * server-side active speaker updates. It ignores the local participant and
   * keeps the last speaker during silence. A new speaker replaces the current
   * one only after staying the loudest remote speaker for
   * ACTIVE_SPEAKER_HOLD_MS without interruption, so short interjections do not
   * change it. The first speaker, or the next one after the current speaker
   * leaves, applies at once. Null until someone speaks.
   */
  activeSpeakerIdentity = $state<string | null>(null);
  /** Loudest connected remote speaker in the latest update, or null during silence. */
  private latestRemoteSpeaker: string | null = null;
  private activeSpeakerTimer: ReturnType<typeof setTimeout> | null = null;

  // Remote participants locally muted by this browser session only.
  locallyMutedParticipantIds = $state<Record<string, boolean>>({});

  // Audio input devices
  audioDevices = $state<MediaDeviceInfo[]>([]);
  selectedDeviceId = $state<string | null>(null);

  // Audio output devices
  audioOutputDevices = $state<MediaDeviceInfo[]>([]);
  selectedOutputDeviceId = $state<string | null>(null);

  // Video input devices
  videoDevices = $state<MediaDeviceInfo[]>([]);
  selectedVideoDeviceId = $state<string | null>(null);

  // Internal LiveKit room instance
  private room: Room | null = null;
  private liveKitURL: string | null = null;
  private activeCallId: string | null = null;
  private pendingOwnJoinSound: {
    roomId: string;
    callId: string;
  } | null = null;
  /** Transition events that played or wait for the connection, oldest first. */
  private playedTransitionSoundEventIds: string[] = [];
  private recentlyDisconnectedCall: {
    roomId: string;
    callId: string;
    disconnectedAt: number;
  } | null = null;
  private joinInFlight: { promise: Promise<void>; roomId: string; intent: CallJoinIntent } | null =
    null;
  private leaveInFlight: Promise<void> | null = null;
  private pushToTalkHeld = false;
  private microphoneIntent = 0;
  private holdMuteTarget: boolean | null = null;
  private microphoneToggleInFlight: Promise<void> | null = null;
  private cameraToggleInFlight: Promise<void> | null = null;
  private screenShareToggleInFlight: Promise<void> | null = null;
  private nativeScreenShareToggleInFlight: Promise<void> | null = null;
  private nativeScreenShareSession: NativeScreenSharePublisherSession | null = null;
  private e2eeWorker: Worker | null = null;
  private audioLevelInterval: ReturnType<typeof setInterval> | null = null;
  private suppressDisconnectToast = false;
  /**
   * LiveKit reported an unexpected disconnect while a join was in progress.
   * LiveKit emits `Disconnected` for a failed connection before `connect`
   * rejects, and that event clears the call state. The join's error path reads
   * this flag, so it still records the leave and reports the failure.
   */
  private connectionLostDuringJoin = false;
  private explicitMediaDeviceOperationDepth = 0;
  private lastMediaDeviceToast: {
    message: string;
    shownAt: number;
  } | null = null;

  // Non-reactive audio level cache — updated at 60ms by the polling interval.
  // Deliberately NOT $state to avoid triggering Svelte reactivity at 60Hz.
  // eslint-disable-next-line svelte/prefer-svelte-reactivity -- deliberately non-reactive, polled imperatively at 60Hz
  private audioLevelCache = new Map<string, AudioLevelInfo>();

  // Optional microphone processing uses the context owned by LiveKit.
  private microphoneProcessor: MicrophoneProcessor | null = null;
  private audioLevels = new CallAudioLevels();
  private microphoneProcessingInFlight: Promise<boolean> = Promise.resolve(true);
  /** Pre-gate microphone activity, with SDK fallback; zero while muted. */
  microphoneLevel = $state(0);
  microphoneGateUnavailable = $state(false);

  private unsavedParticipantAudio = $state<Record<string, ParticipantAudioPreferences>>({});
  /** Native LiveKit playback uses media elements and cannot amplify above 100%. */
  readonly audioBoostAvailable = false;
  /** A user gesture must resume blocked call playback. */
  audioPlaybackBlocked = $state(false);
  /** Whether the active playback path supports a non-default speaker. */
  outputSelectionAvailable = $state(true);

  readonly preferences?: CallPreferencesState;

  readonly permissionsFor: (roomId: string) => CallPermissions;

  constructor(
    api: VoiceCallAPI,
    permissionsFor: (roomId: string) => CallPermissions = () => NO_CALL_PERMISSIONS,
    preferences?: CallPreferencesState
  ) {
    this.#api = api;
    this.permissionsFor = permissionsFor;
    this.preferences = preferences;
  }

  get canUseVoice(): boolean {
    return !!this.roomId && this.permissionsFor(this.roomId).voice;
  }
  get canUseCamera(): boolean {
    return !!this.roomId && this.permissionsFor(this.roomId).camera;
  }
  get canScreenShare(): boolean {
    return !!this.roomId && this.permissionsFor(this.roomId).screenshare;
  }

  /** Stop revoked media after pending capture operations settle. Recheck the
   * room after each await so old work cannot affect a replacement call. */
  async reconcilePermissions(): Promise<void> {
    const room = this.room;
    if (!room || !this.roomId) return;
    this.mediaSession?.setPermissions(this.canUseVoice, this.canUseCamera);
    if (!this.permissionsFor(this.roomId).join) {
      await this.leave();
      return;
    }
    try {
      await Promise.all([
        this.microphoneToggleInFlight,
        this.cameraToggleInFlight,
        this.screenShareToggleInFlight,
        this.nativeScreenShareToggleInFlight
      ]);
      if (this.room !== room) return;
      if (!this.canUseVoice) {
        await room.localParticipant.setMicrophoneEnabled(false);
        if (this.room !== room) return;
        this.isMuted = true;
      }
      if (!this.canUseCamera) {
        await room.localParticipant.setCameraEnabled(false);
        if (this.room !== room) return;
        this.isCameraEnabled = false;
      }
      if (!this.canScreenShare) {
        await this.stopNativeScreenShare();
        if (this.room !== room) return;
        await room.localParticipant.setScreenShareEnabled(false);
        if (this.room !== room) return;
        this.isScreenShareEnabled = false;
      }
      this.updateParticipants();
    } catch {
      // If capture cannot be stopped reliably, close this media session.
      if (this.room === room) await this.leave();
    }
  }

  /**
   * Whether the user is currently in a call in the given room.
   */
  isInCall(roomId: string): boolean {
    return this.connected && this.roomId === roomId;
  }

  matchesActiveCall(roomId: string, callId: string | null): boolean {
    return (
      this.connected && this.roomId === roomId && callId !== null && this.activeCallId === callId
    );
  }

  /**
   * Whether a durable call transition event should be audible to this client.
   *
   * Remote transitions only play while the viewer is actively connected to
   * the same call. The viewer's own join can arrive before LiveKit finishes
   * connecting, so it is deferred until connect succeeds. The viewer's own
   * leave can arrive just after local cleanup, so a short recently-left
   * window keeps that event audible without leaking sounds to bystanders.
   */
  callTransitionSoundDecision(
    kind: 'join' | 'leave',
    roomId: string,
    callId: string | null,
    actorIsCurrentUser: boolean
  ): CallTransitionSoundDecision {
    if (!callId) return 'skip';

    if (this.matchesActiveCall(roomId, callId)) return 'play';

    if (!actorIsCurrentUser) return 'skip';

    if (kind === 'join' && this.roomId === roomId && this.connecting) {
      this.pendingOwnJoinSound = { roomId, callId };
      return 'defer';
    }

    if (kind === 'leave' && this.matchesRecentlyDisconnectedCall(roomId, callId)) {
      return 'play';
    }

    return 'skip';
  }

  /**
   * Play the sound of a durable call transition event once, when
   * {@link callTransitionSoundDecision} allows it. A replay of the same event
   * stays silent. Without a known actor and viewer, nothing plays.
   */
  playTransitionSound(
    eventId: string,
    kind: 'join' | 'leave',
    roomId: string,
    callId: string | null,
    actorId: string | null,
    viewerId: string | null
  ): void {
    if (!actorId || !viewerId || this.playedTransitionSoundEventIds.includes(eventId)) return;
    const decision = this.callTransitionSoundDecision(kind, roomId, callId, actorId === viewerId);
    if (decision === 'skip') return;
    this.playedTransitionSoundEventIds.push(eventId);
    if (this.playedTransitionSoundEventIds.length > 500) this.playedTransitionSoundEventIds.shift();
    if (decision === 'play') void playCallSound(kind);
  }

  /** Forget which transition events played, for example at a projection reset. */
  forgetTransitionSounds(): void {
    this.playedTransitionSoundEventIds = [];
  }

  /** Play the transition sound, and leave when the server removed this viewer. */
  handleParticipantTransition(transition: CallParticipantTransition): void {
    const { eventId, kind, roomId, callId, actorId, viewerId } = transition;
    this.playTransitionSound(eventId, kind, roomId, callId, actorId, viewerId);
    if (kind === 'leave') this.handleParticipantLeftEvent(roomId, callId, actorId, viewerId);
  }

  handleProjectionReset(): void {
    this.forgetTransitionSounds();
  }

  /**
   * Whether the user is currently in any call.
   */
  get isInAnyCall(): boolean {
    return this.connected;
  }

  /**
   * Read the current audio level for a participant. Non-reactive — intended
   * to be called from a manual polling loop (setInterval), not from Svelte
   * templates or $derived expressions.
   */
  getAudioLevel(identity: string): AudioLevelInfo {
    return this.audioLevelCache.get(identity) ?? { isSpeaking: false, audioLevel: 0 };
  }

  /** Native LiveKit has no separate screen-audio meter; report no activity. */
  getScreenShareAudioLevel(identity: string): number {
    // LiveKit does not expose a separate screen-audio level.
    void identity;
    return 0;
  }

  /** Saved listener-local levels for a logical Chatto participant. */
  getParticipantAudio(identity: string): Readonly<ParticipantAudioPreferences> {
    return (
      this.preferences?.getParticipantAudio(identity) ??
      this.unsavedParticipantAudio[identity] ??
      DEFAULT_PARTICIPANT_AUDIO
    );
  }

  /** Save and apply a listener-local source level; self playback stays muted. */
  setParticipantVolume(identity: string, control: ParticipantVolumeControl, value: number): void {
    if (!this.room || identity === this.room.localParticipant.identity) return;
    if (this.preferences) this.preferences.setParticipantVolume(identity, control, value);
    else
      this.unsavedParticipantAudio = {
        ...this.unsavedParticipantAudio,
        [identity]: {
          ...this.getParticipantAudio(identity),
          [control]: normalizeParticipantVolume(value)
        }
      };
    this.applyParticipantAudioVolume(identity);
  }

  /** Restore unity gain without changing the independent local mute state. */
  resetParticipantAudio(identity: string): void {
    this.preferences?.resetParticipantAudio(identity);
    const { [identity]: _removed, ...remaining } = this.unsavedParticipantAudio;
    void _removed;
    this.unsavedParticipantAudio = remaining;
    this.applyParticipantAudioVolume(identity);
  }

  /** Resume browser-blocked audio from an explicit user gesture. */
  async resumeAudio(): Promise<void> {
    const room = this.room;
    if (!room) return;
    try {
      await room.startAudio();
      if (this.room === room) this.audioPlaybackBlocked = !room.canPlaybackAudio;
    } catch {
      if (this.room === room) this.audioPlaybackBlocked = true;
    }
  }

  isParticipantLocallyMuted(identity: string): boolean {
    return !!this.locallyMutedParticipantIds[identity];
  }

  toggleParticipantLocalMute(identity: string): void {
    if (!this.room || identity === this.room.localParticipant.identity) return;

    const muted = !this.isParticipantLocallyMuted(identity);
    this.locallyMutedParticipantIds = {
      ...this.locallyMutedParticipantIds,
      [identity]: muted
    };
    if (!muted) {
      const { [identity]: _removed, ...remaining } = this.locallyMutedParticipantIds;
      void _removed;
      this.locallyMutedParticipantIds = remaining;
    }
    this.applyParticipantAudioVolume(identity);
    this.updateParticipants();
  }

  /** Whether this app has no connected or connecting call on any server. */
  get canAutoJoin(): boolean {
    return callCoordinator.active === null;
  }

  /** Join a voice call. Automatic entry starts muted and skips the join while another call is open. */
  async join(
    livekitUrl: string,
    roomId: string,
    intent: CallJoinIntent = 'explicit'
  ): Promise<void> {
    const automatic = intent === 'automatic';
    if (this.isInCall(roomId) || (automatic && !this.canAutoJoin)) return;

    // An explicit switch must still run if a pending automatic join skips the call.
    const pending = this.joinInFlight;
    if (pending?.roomId === roomId && pending.intent === intent) return pending.promise;

    const joinPromise = callCoordinator.pending.then(async () => {
      // Another server may have claimed the media while this request was queued.
      if (this.#disposed || this.isInCall(roomId) || (automatic && !this.canAutoJoin)) return;
      await this.performJoin(livekitUrl, roomId, automatic);
    });
    // A failed join must not block later attempts, including on another server.
    callCoordinator.pending = joinPromise.catch(() => undefined);
    this.joinInFlight = { promise: joinPromise, roomId, intent };
    try {
      await joinPromise;
    } finally {
      if (this.joinInFlight?.promise === joinPromise) {
        this.joinInFlight = null;
      }
    }
  }

  private async performJoin(
    livekitUrl: string,
    roomId: string,
    startMuted: boolean
  ): Promise<void> {
    if (!this.permissionsFor(roomId).join)
      throw new VoiceCallJoinError('Call join denied', m('voice.permission_denied'));
    assertLiveKitE2EESupported();

    // Stop the previous server's media before creating any replacement media.
    if (callCoordinator.active) await callCoordinator.active.leave();
    if (this.#disposed) return;
    callCoordinator.active = this;

    this.connecting = true;
    this.connectionLostDuringJoin = false;
    this.roomId = roomId;
    let joinIntentRecorded = false;
    let ownedRoom: Room | null = null;

    try {
      const { ExternalE2EEKeyProvider, Room, VideoPresets } = await loadLiveKit();

      await this.#api.joinCall(roomId);
      joinIntentRecorded = true;

      // Request a credential for the active call.
      const tokenResponse = await this.#api.createCallToken(roomId);
      if (!tokenResponse) {
        throw new Error('Failed to get voice call token');
      }
      const { token, e2eeKey, callId } = tokenResponse;
      this.activeCallId = callId;

      const keyProvider = new ExternalE2EEKeyProvider();
      const { default: E2EEWorker } = await import('livekit-client/e2ee-worker?worker');
      this.e2eeWorker = new E2EEWorker();

      // Enumeration never requests capture merely to restore a saved device.
      const outputDevices = this.preferences?.speaker
        ? await Room.getLocalDevices('audiooutput', false).catch(() => [])
        : [];
      let outputDevice = availableCallDevice(this.preferences?.speaker ?? '', outputDevices);

      this.outputSelectionAvailable =
        typeof HTMLMediaElement !== 'undefined' && 'setSinkId' in HTMLMediaElement.prototype;
      if (!this.outputSelectionAvailable) outputDevice = '';

      // A store disposed during the join must not connect or capture media.
      if (this.#disposed) {
        this.cleanup();
        return;
      }

      // Create and connect LiveKit room
      this.releaseAudioSession = beginCallAudioSession();
      this.room = new Room({
        // Keep playback and its lifecycle under LiveKit ownership.
        webAudioMix: false,
        encryption: {
          keyProvider,
          worker: this.e2eeWorker
        },
        ...(outputDevice &&
        typeof HTMLMediaElement !== 'undefined' &&
        'setSinkId' in HTMLMediaElement.prototype
          ? { audioOutput: { deviceId: outputDevice } }
          : {}),
        audioCaptureDefaults: microphoneCaptureOptions(
          this.preferences?.microphone,
          this.preferences?.microphoneMode
        ),
        videoCaptureDefaults: {
          ...(this.preferences?.camera ? { deviceId: { ideal: this.preferences.camera } } : {}),
          resolution: VideoPresets.h720.resolution
        },
        publishDefaults: {
          // LiveKit's speech preset (24 kbps) has audible Opus artifacts.
          // DTX keeps silence nearly free, so the higher limit costs little.
          audioPreset: { maxBitrate: MICROPHONE_MAX_BITRATE },
          forceStereo: false,
          dtx: true,
          red: true,
          simulcast: true
        },
        // Request enough video pixels for HiDPI displays. LiveKit's default
        // density is 1 on a 2x display, which can select a smaller stream.
        adaptiveStream: { pixelDensity: 'screen' },
        dynacast: true,
        disconnectOnPageLeave: true
      });

      this.setupRoomEventListeners();
      const room = this.room;
      ownedRoom = room;
      await keyProvider.setKey(e2eeKey);
      if (this.room !== room) return;
      await room.setE2EEEnabled(true);
      if (this.room !== room) return;
      await room.connect(livekitUrl, token);
      if (this.room !== room) {
        room.disconnect();
        return;
      }
      this.liveKitURL = livekitUrl;

      // Listen-only participants never request microphone access.
      this.isMuted = true;
      if (this.canUseVoice && !startMuted && !this.preferences?.joinMuted)
        try {
          await this.runExplicitMediaDeviceOperation(() => this.enableMicrophone(room));
          if (this.room === room) {
            this.isMuted = false;
            await this.setupMicrophoneProcessor();
          }
        } catch (err) {
          if (this.room === room) {
            this.isMuted = true;
            this.notifyMediaDeviceError(
              getVoiceCallMediaDeviceErrorMessage('microphone', err, 'join')
            );
          }
        }

      // A muted join has no track yet. Apply changes made while connecting.
      if (this.room === room && this.isMuted && this.preferences)
        Object.assign(
          (room.options.audioCaptureDefaults ??= {}),
          microphoneProcessingOptions(this.preferences.microphoneMode)
        );

      // Initial capture can finish after revocation or an explicit leave.
      if (this.room !== room) {
        await room.localParticipant.setMicrophoneEnabled(false);
        room.disconnect();
        return;
      }
      this.connected = true;
      this.mediaSession = new CallMediaSession({
        toggleMicrophone: () => {
          void this.toggleMute().catch((error) => toastError(error));
        },
        toggleCamera: () => {
          void this.toggleCamera().catch((error) => toastError(error));
        },
        hangup: () => {
          void this.leave().catch((error) => toastError(error));
        }
      });
      this.audioPlaybackBlocked = !room.canPlaybackAudio;
      // This also installs LiveKit's iOS foreground playback recovery. A blocked
      // start exposes the existing user-gesture action; it must not delay joining.
      void this.resumeAudio();
      this.applyAllParticipantAudioVolumes();
      await this.reconcilePermissions();
      if (this.room !== room) return;
      this.updateParticipants();
      await this.refreshDevices();
      if (this.room !== room) return;
      if (this.consumePendingOwnJoinSound()) {
        void playCallSound('join');
      }
    } catch (err) {
      // A departed join must not clean up or mutate a replacement call.
      if (ownedRoom && this.room !== ownedRoom && !this.connectionLostDuringJoin) {
        ownedRoom.disconnect();
        return;
      }
      console.error('Failed to join voice call:', summarizeJoinError(err));
      if (joinIntentRecorded) {
        await this.recordLeaveIntent(roomId);
      }
      this.cleanup();
      throw err;
    } finally {
      if (!ownedRoom || this.room === ownedRoom) this.connecting = false;
    }
  }

  /** Set by {@link dispose}: a join in flight then stops before it connects. */
  #disposed = false;

  /**
   * The store was disposed: release the call's media at once, and stop a join
   * in flight. The store and its call UI are gone, so nothing waits for the
   * server; it records the leave from LiveKit.
   */
  dispose(): void {
    this.#disposed = true;
    this.disconnectNow();
  }

  /**
   * Leave the current voice call.
   */
  async leave(): Promise<void> {
    if (this.leaveInFlight) return this.leaveInFlight;
    if (!this.room) return;

    const leavePromise = this.performLeave();
    this.leaveInFlight = leavePromise;
    try {
      await leavePromise;
    } finally {
      if (this.leaveInFlight === leavePromise) {
        this.leaveInFlight = null;
      }
    }
  }

  private async performLeave(): Promise<void> {
    const room = this.room;
    const roomId = this.roomId;
    if (roomId) {
      await this.recordLeaveIntent(roomId);
    }

    try {
      // The native publisher is a separate connection and must stop too.
      // A pending start must finish before stopNativeScreenShare can stop its session.
      await this.nativeScreenShareToggleInFlight;
      if (this.room === room) await this.stopNativeScreenShare();
    } finally {
      await room?.disconnect();
      // A server event can have already cleared this call while intent was pending.
      if (this.room === room) this.cleanup();
    }
  }

  /**
   * Apply a backend-authored participant leave. Used for reconciliation and
   * moderation paths where the server has already committed the leave fact.
   */
  handleParticipantLeftEvent(
    roomId: string,
    callId: string | null,
    actorId: string | null,
    currentUserId: string | null
  ): void {
    if (!actorId || !currentUserId || actorId !== currentUserId) return;
    this.disconnectFromServerEvent(roomId, callId);
  }

  /**
   * Apply a backend-authored call end. Does not record another leave intent.
   */
  handleCallEndedEvent(roomId: string, callId: string | null): void {
    this.disconnectFromServerEvent(roomId, callId);
  }

  /** Disconnect local media immediately when this viewer loses room access. */
  handleRoomAccessRevoked(roomId: string): void {
    if (this.roomId !== roomId) return;
    this.disconnectNow();
  }

  /** Disconnect the room without a toast and release all call state. */
  private disconnectNow(): void {
    const room = this.room;
    if (room) {
      this.suppressDisconnectToast = true;
      room.disconnect();
    }
    this.cleanup();
    this.suppressDisconnectToast = false;
  }

  private disconnectFromServerEvent(roomId: string, callId: string | null): void {
    if (this.roomId !== roomId) return;
    if (!callId || this.activeCallId !== callId) return;
    this.disconnectNow();
  }

  private async recordLeaveIntent(roomId: string): Promise<void> {
    try {
      await this.#api.leaveCall(roomId);
    } catch {
      // LiveKit disconnect/cleanup should still proceed if the intent write fails.
    }
  }

  /**
   * Toggle microphone mute.
   */
  async toggleMute(): Promise<void> {
    this.pushToTalkHeld = false;
    const intent = ++this.microphoneIntent;
    if (this.holdMuteTarget !== null) {
      // A normal toggle takes ownership, including while release is still muting.
      const muted = !this.holdMuteTarget;
      this.holdMuteTarget = null;
      return this.applyMicrophoneIntent(muted, intent);
    }
    return this.toggleMicrophone();
  }

  /** Press opens the microphone; release always closes it, even if it started open. */
  async setPushToTalkHeld(held: boolean): Promise<void> {
    if (this.pushToTalkHeld === held) return;
    this.pushToTalkHeld = held;
    const intent = ++this.microphoneIntent;
    this.holdMuteTarget = !held;
    try {
      await this.applyMicrophoneIntent(!held, intent);
    } finally {
      if (this.microphoneIntent === intent) this.holdMuteTarget = null;
    }
  }

  private async applyMicrophoneIntent(muted: boolean, intent: number): Promise<void> {
    const room = this.room;
    if (this.microphoneToggleInFlight) await this.microphoneToggleInFlight;
    if (intent === this.microphoneIntent && this.room === room && this.isMuted !== muted) {
      await this.toggleMicrophone();
    }
  }

  private async toggleMicrophone(): Promise<void> {
    if (this.isMuted && !this.canUseVoice) return;
    if (this.microphoneToggleInFlight) return this.microphoneToggleInFlight;

    const room = this.room;
    if (!room) return;

    const togglePromise = this.performToggleMute(room);
    this.microphoneToggleInFlight = togglePromise;
    this.isMicrophonePending = true;
    try {
      await togglePromise;
    } finally {
      if (this.microphoneToggleInFlight === togglePromise) {
        this.microphoneToggleInFlight = null;
        this.isMicrophonePending = false;
      }
    }
  }

  private async performToggleMute(room: Room): Promise<void> {
    const newMuted = !this.isMuted;
    try {
      await this.runExplicitMediaDeviceOperation(async () => {
        if (newMuted) await room.localParticipant.setMicrophoneEnabled(false);
        else await this.enableMicrophone(room);
      });
      if (this.room !== room) return;
    } catch (err) {
      if (this.room !== room) return;
      if (newMuted && this.holdMuteTarget === true) {
        // A failed release can leave live audio flowing. Disconnect before waiting for the server.
        const roomId = this.roomId;
        this.disconnectNow();
        toast.error(m('voice.disconnected'));
        if (roomId) await this.recordLeaveIntent(roomId);
      } else if (!newMuted) {
        this.notifyMediaDeviceError(
          getVoiceCallMediaDeviceErrorMessage('microphone', err, 'enable')
        );
      }
      return;
    }

    this.isMuted = newMuted;

    if (!newMuted) {
      await this.setupMicrophoneProcessor();
    }

    this.updateParticipants();
  }

  /** Honour the explicit input; fall back only if that saved device is unavailable. */
  private async enableMicrophone(room: Room): Promise<void> {
    try {
      await room.localParticipant.setMicrophoneEnabled(true);
    } catch (error) {
      const missingDevice =
        errorName(error) === 'NotFoundError' ||
        (errorName(error) === 'OverconstrainedError' &&
          (error as OverconstrainedError).constraint === 'deviceId');
      if (!this.preferences?.microphone || !missingDevice || this.room !== room) throw error;
      // Preserve the saved choice so it can be restored when the device returns.
      // Some browsers have no device with the literal ID "default".
      await room.switchActiveDevice('audioinput', 'default', false);
      if (this.room === room) await room.localParticipant.setMicrophoneEnabled(true);
    }
  }

  /**
   * Toggle camera on/off. Camera is always off by default.
   */
  async toggleCamera(): Promise<void> {
    if (!this.isCameraEnabled && !this.canUseCamera) return;
    if (this.cameraToggleInFlight) return this.cameraToggleInFlight;

    const room = this.room;
    if (!room) return;

    const togglePromise = this.performToggleCamera(room);
    this.cameraToggleInFlight = togglePromise;
    this.isCameraPending = true;
    try {
      await togglePromise;
    } finally {
      if (this.cameraToggleInFlight === togglePromise) {
        this.cameraToggleInFlight = null;
        this.isCameraPending = false;
      }
    }
  }

  private async performToggleCamera(room: Room): Promise<void> {
    const newEnabled = !this.isCameraEnabled;
    try {
      await this.runExplicitMediaDeviceOperation(() =>
        room.localParticipant.setCameraEnabled(newEnabled)
      );
      if (this.room !== room) return;

      this.isCameraEnabled = newEnabled;
      if (newEnabled) {
        await this.refreshDevices({ requestVideoPermissions: true });
      }
    } catch (err) {
      // Permission denied or no camera available — keep current state
      if (this.room !== room) return;
      if (newEnabled) {
        this.notifyMediaDeviceError(getVoiceCallMediaDeviceErrorMessage('camera', err, 'enable'));
      }
      this.isCameraEnabled = false;
    }
    this.updateParticipants();
  }

  /**
   * Toggle video-only screen/window/tab sharing.
   */
  async toggleScreenShare(): Promise<void> {
    if (!this.isScreenShareEnabled && !this.canScreenShare) return;
    if (this.nativeScreenShareToggleInFlight) {
      await this.nativeScreenShareToggleInFlight;
      return;
    }
    if (this.nativeScreenShareSession) {
      await this.stopNativeScreenShare();
      return;
    }
    if (this.screenShareToggleInFlight) return this.screenShareToggleInFlight;

    const room = this.room;
    if (!room) return;

    const togglePromise = this.performToggleScreenShare(room);
    this.screenShareToggleInFlight = togglePromise;
    this.isScreenSharePending = true;
    try {
      await togglePromise;
    } finally {
      if (this.screenShareToggleInFlight === togglePromise) {
        this.screenShareToggleInFlight = null;
        this.isScreenSharePending = false;
      }
    }
  }

  /** Publish a host-provided native capture as this participant's screen share. */
  async startNativeScreenShare(sourceId: string, sourceName: string): Promise<void> {
    const room = this.room;
    if (!room || !this.canScreenShare) return;
    if (this.nativeScreenShareToggleInFlight) return this.nativeScreenShareToggleInFlight;
    if (this.screenShareToggleInFlight) await this.screenShareToggleInFlight;
    if (this.room !== room || !this.canScreenShare) return;

    const startPromise = this.performStartNativeScreenShare(room, sourceId, sourceName);
    this.nativeScreenShareToggleInFlight = startPromise;
    this.isNativeScreenSharePending = true;
    try {
      await startPromise;
    } finally {
      if (this.nativeScreenShareToggleInFlight === startPromise) {
        this.nativeScreenShareToggleInFlight = null;
        this.isNativeScreenSharePending = false;
      }
    }
  }

  private async performStartNativeScreenShare(
    room: Room,
    sourceId: string,
    sourceName: string
  ): Promise<void> {
    if (this.nativeScreenShareSession) await this.performStopNativeScreenShare(room);
    const replacingBrowserScreenShare = this.isScreenShareEnabled;

    const livekitUrl = this.liveKitURL;
    const roomId = this.roomId;
    if (!livekitUrl || !roomId) return;
    const { NativeScreenSharePublisherSession } =
      await import('$lib/desktop/nativeScreenSharePublisher');
    if (this.room !== room || !this.canScreenShare) return;
    const credential = await this.#api.createGameSharePublisherToken(roomId);
    if (!credential || credential.callId !== this.activeCallId) {
      throw new Error('The server could not create a native screen-share publisher credential.');
    }
    const session = await NativeScreenSharePublisherSession.start({
      sourceId,
      livekitUrl,
      token: credential.token,
      e2eeKey: credential.e2eeKey
    });
    let provisionalSessionEnded = false;
    let provisionalSessionError: Error | undefined;
    session.onEnded = (error) => {
      provisionalSessionEnded = true;
      provisionalSessionError = error;
    };
    if (this.room !== room) {
      await session.stop().catch(() => undefined);
      return;
    }

    if (replacingBrowserScreenShare) {
      let replacementError: unknown;
      try {
        await room.localParticipant.setScreenShareEnabled(false);
      } catch (error) {
        replacementError = error;
      }
      if (this.room !== room) {
        await session.stop().catch(() => undefined);
        return;
      }

      const browserScreenShareStillPublished = hasParticipantScreenSharePublication(
        room.localParticipant
      );
      this.isScreenShareEnabled = browserScreenShareStillPublished;
      if (browserScreenShareStillPublished) {
        await session.stop().catch(() => undefined);
        throw (
          replacementError ?? new Error('The existing browser screen share could not be replaced.')
        );
      }

      // LiveKit removes local tracks before its final negotiation completes, so
      // a late rejection can still mean that the browser share was replaced.
      // Keep the working native publisher in that case instead of losing both.
      if (provisionalSessionEnded) {
        this.isNativeScreenShareEnabled = false;
        this.nativeScreenShareSourceName = null;
        this.updateParticipants();
        throw (
          provisionalSessionError ??
          new Error('The native screen-share publisher stopped during handoff.')
        );
      }
    }

    if (provisionalSessionEnded) {
      throw (
        provisionalSessionError ??
        new Error('The native screen-share publisher stopped before it became active.')
      );
    }
    this.nativeScreenShareSession = session;
    session.onEnded = (error) => void this.handleNativeScreenShareEnded(session, error);
    if (this.room !== room || this.nativeScreenShareSession !== session) {
      session.stop();
      return;
    }

    this.isNativeScreenShareEnabled = true;
    this.nativeScreenShareSourceName = sourceName;
    this.isScreenShareEnabled = true;
    this.updateParticipants();
  }

  /** Stop the active native screen-share companion publisher. */
  async stopNativeScreenShare(): Promise<void> {
    if (this.nativeScreenShareToggleInFlight) return this.nativeScreenShareToggleInFlight;
    const room = this.room;
    if (!room || !this.nativeScreenShareSession) return;

    const stopPromise = this.performStopNativeScreenShare(room);
    this.nativeScreenShareToggleInFlight = stopPromise;
    this.isNativeScreenSharePending = true;
    try {
      await stopPromise;
    } finally {
      if (this.nativeScreenShareToggleInFlight === stopPromise) {
        this.nativeScreenShareToggleInFlight = null;
        this.isNativeScreenSharePending = false;
      }
    }
  }

  private async performStopNativeScreenShare(room: Room): Promise<void> {
    const session = this.nativeScreenShareSession;
    if (!session) return;
    session.onEnded = null;
    try {
      await session.stop();
    } finally {
      if (this.nativeScreenShareSession === session) this.nativeScreenShareSession = null;
      if (this.room === room) {
        this.isNativeScreenShareEnabled = false;
        this.nativeScreenShareSourceName = null;
        this.isScreenShareEnabled = false;
        this.updateParticipants();
      }
    }
  }

  private async handleNativeScreenShareEnded(
    session: NativeScreenSharePublisherSession,
    error?: Error
  ): Promise<void> {
    if (this.nativeScreenShareSession !== session) return;
    this.nativeScreenShareSession = null;
    this.isNativeScreenShareEnabled = false;
    this.nativeScreenShareSourceName = null;
    this.isScreenShareEnabled = false;
    this.updateParticipants();
    if (error) toast.error(m('voice.screen_share_failed'));
  }

  private async performToggleScreenShare(room: Room): Promise<void> {
    const newEnabled = !this.isScreenShareEnabled;
    try {
      await this.runExplicitMediaDeviceOperation(async () => {
        if (newEnabled) await publishBrowserScreenShare(room);
        else await room.localParticipant.setScreenShareEnabled(false);
      });
      if (this.room !== room) return;

      this.isScreenShareEnabled = newEnabled;
    } catch (err) {
      if (this.room !== room) return;
      // The browser uses the same error for dismissing its picker and denying
      // capture permission. Neither needs a toast; other capture failures do.
      const pickerDismissed = ['NotAllowedError', 'PermissionDeniedError'].includes(errorName(err));
      if (newEnabled && !pickerDismissed) {
        this.notifyMediaDeviceError(getVoiceCallMediaDeviceErrorMessage('screen', err, 'enable'));
      }
      this.isScreenShareEnabled = newEnabled ? false : this.isScreenShareEnabled;
    }
    this.updateParticipants();
  }

  /**
   * Refresh available audio and video devices.
   */
  async refreshDevices(options: { requestVideoPermissions?: boolean } = {}): Promise<void> {
    const room = this.room;
    try {
      const { Room } = await loadLiveKit();
      const requestVideoPermissions =
        this.canUseCamera && (options.requestVideoPermissions ?? this.isCameraEnabled);
      const [inputDevices, outputDevices, videoInputDevices] = await Promise.all([
        Room.getLocalDevices('audioinput', this.canUseVoice && !this.isMuted),
        Room.getLocalDevices('audiooutput', this.canUseVoice && !this.isMuted),
        Room.getLocalDevices('videoinput', requestVideoPermissions)
      ]);

      if (this.room !== room) return;
      this.audioDevices = inputDevices;
      this.audioOutputDevices = outputDevices;
      this.videoDevices = videoInputDevices;

      // Set default selections if not already set
      const actualMicrophone = room?.getActiveDevice('audioinput');
      if (actualMicrophone) {
        this.selectedDeviceId = actualMicrophone;
      } else if (!this.selectedDeviceId && inputDevices.length > 0) {
        this.selectedDeviceId =
          availableCallDevice(this.preferences?.microphone ?? '', inputDevices) ||
          inputDevices[0].deviceId;
      }
      if (!this.selectedOutputDeviceId && outputDevices.length > 0) {
        this.selectedOutputDeviceId =
          availableCallDevice(this.preferences?.speaker ?? '', outputDevices) ||
          outputDevices[0].deviceId;
      }
      if (!this.selectedVideoDeviceId && videoInputDevices.length > 0) {
        this.selectedVideoDeviceId =
          availableCallDevice(this.preferences?.camera ?? '', videoInputDevices) ||
          videoInputDevices[0].deviceId;
      }
    } catch {
      this.audioDevices = [];
      this.audioOutputDevices = [];
      this.videoDevices = [];
    }
  }

  /**
   * Switch to a different audio input device.
   */
  async setAudioDevice(deviceId: string): Promise<void> {
    const room = this.room;
    if (!room) return;

    try {
      const changed = await this.runExplicitMediaDeviceOperation(() =>
        room.switchActiveDevice(
          'audioinput',
          deviceId || 'default',
          !!deviceId && deviceId !== 'default'
        )
      );
      if (changed === false) throw new Error('Device switch failed');
      if (this.room !== room) return;
      this.selectedDeviceId = room.getActiveDevice('audioinput') || deviceId || 'default';
      this.preferences?.setDevice('audioinput', deviceId);
    } catch (err) {
      this.notifyMediaDeviceError(getVoiceCallMediaDeviceErrorMessage('microphone', err, 'switch'));
      return;
    }

    // Attach processing if the device change created a new local track.
    if (!this.isMuted) {
      await this.setupMicrophoneProcessor();
    }
  }

  /**
   * Switch to a different audio output device.
   */
  async setAudioOutputDevice(deviceId: string): Promise<void> {
    const room = this.room;
    if (!room) return;

    try {
      const changed = await this.runExplicitMediaDeviceOperation(() =>
        room.switchActiveDevice('audiooutput', deviceId || 'default')
      );
      if (changed === false) throw new Error('Output selection unavailable');
      if (this.room !== room) return;
      this.selectedOutputDeviceId = deviceId;
      this.preferences?.setDevice('audiooutput', deviceId);
    } catch (err) {
      if (this.room === room)
        this.notifyMediaDeviceError(getVoiceCallMediaDeviceErrorMessage('speaker', err, 'switch'));
    }
  }

  /**
   * Switch to a different video input device.
   */
  async setVideoDevice(deviceId: string): Promise<void> {
    const room = this.room;
    if (!room) return;

    try {
      const changed = await this.runExplicitMediaDeviceOperation(() =>
        room.switchActiveDevice('videoinput', deviceId || 'default')
      );
      if (changed === false) throw new Error('Device switch failed');
      if (this.room !== room) return;
      this.selectedVideoDeviceId = deviceId;
      this.preferences?.setDevice('videoinput', deviceId);
    } catch (err) {
      this.notifyMediaDeviceError(getVoiceCallMediaDeviceErrorMessage('camera', err, 'switch'));
    }
  }

  private setupRoomEventListeners(): void {
    if (!this.room) return;
    const { RoomEvent, Track, version } = getLoadedLiveKit();
    const room = this.room;
    this.audioDiagnostics = new CallAudioDiagnostics(room, version);
    this.room.on(RoomEvent.ActiveDeviceChanged, (kind: MediaDeviceKind, deviceId: string) => {
      if (this.room !== room) return;
      if (kind === 'audioinput') this.selectedDeviceId = deviceId;
    });

    this.room.on(RoomEvent.AudioPlaybackStatusChanged, (playing: boolean) => {
      if (this.room === room) this.audioPlaybackBlocked = !playing;
    });
    this.room.on(RoomEvent.Reconnected, () => {
      this.updateParticipants();
      void this.setupMicrophoneProcessor();
    });
    this.room.on(RoomEvent.ParticipantConnected, () => {
      this.applyAllParticipantAudioVolumes();
      this.updateParticipants();
    });

    this.room.on(RoomEvent.ParticipantDisconnected, () => {
      this.updateParticipants();
      // LiveKit keeps a departed speaker in its list and sends no speaker
      // update, so select again without them.
      this.handleActiveSpeakers(room.activeSpeakers);
    });

    this.room.on(RoomEvent.TrackMuted, () => {
      this.updateParticipants();
    });

    this.room.on(RoomEvent.TrackUnmuted, () => {
      this.updateParticipants();
    });

    this.room.on(RoomEvent.Disconnected, () => {
      // Only show toast if we were in an active call (not a failed join attempt)
      if (this.connected && !this.suppressDisconnectToast) {
        toast.error(m('voice.disconnected'));
      }
      // An explicit leave or a server event records its own outcome.
      this.connectionLostDuringJoin =
        this.connecting && !this.leaveInFlight && !this.suppressDisconnectToast;
      this.cleanup();
    });

    this.room.on(RoomEvent.MediaDevicesChanged, () => {
      this.refreshDevices();
    });

    this.room.on(RoomEvent.MediaDevicesError, (err: Error) => {
      if (this.explicitMediaDeviceOperationDepth > 0) return;
      this.notifyMediaDeviceError(getVoiceCallMediaDeviceErrorMessage('device', err, 'event'));
    });

    this.room.on(RoomEvent.ConnectionQualityChanged, () => {
      this.updateParticipants();
    });

    this.room.on(RoomEvent.ActiveSpeakersChanged, (speakers: Participant[]) => {
      if (this.room !== room) return;
      this.handleActiveSpeakers(speakers);
    });

    // Attach remote audio tracks so we actually hear other participants.
    // LiveKit delivers audio data over WebRTC, but the browser won't play it
    // until the track is attached to an <audio> element.
    // Video tracks are NOT attached here — VideoThumbnail manages its own lifecycle.
    this.room.on(
      RoomEvent.TrackSubscribed,
      (
        track: RemoteTrack,
        _publication: RemoteTrackPublication,
        participant: RemoteParticipant
      ) => {
        if (track.kind === Track.Kind.Audio) {
          if (!this.isLocalCompanionPublisher(participant)) track.attach();
          this.applyAllParticipantAudioVolumes();
        }
        this.updateParticipants();
      }
    );

    this.room.on(
      RoomEvent.TrackUnsubscribed,
      (track: RemoteTrack, _publication: RemoteTrackPublication) => {
        track.detach();
        this.updateParticipants();
      }
    );

    // Track published/unpublished — catches camera enable/disable by remote participants
    this.room.on(RoomEvent.TrackPublished, () => {
      this.updateParticipants();
    });

    this.room.on(RoomEvent.TrackUnpublished, () => {
      this.updateParticipants();
    });

    this.room.on(RoomEvent.LocalTrackPublished, () => {
      this.updateParticipants();
    });

    this.room.on(RoomEvent.LocalTrackUnpublished, () => {
      this.updateParticipants();
    });

    // Keep audio level snapshots fresh for call UI consumers without pushing
    // frequent updates through Svelte's reactive graph.
    document.addEventListener('visibilitychange', this.handleVisibilityChange);
    this.audioLevelInterval = setInterval(() => {
      this.updateAudioLevels();
    }, AUDIO_LEVEL_SAMPLE_INTERVAL_MS);
  }

  /**
   * Takes LiveKit's speaker list, loudest first, and starts the hold for a new
   * loudest remote speaker. Only connected remote participants count: the list
   * also holds the local participant and can hold participants who left.
   */
  private handleActiveSpeakers(speakers: Participant[]): void {
    const room = this.room;
    if (!room) return;
    const latest =
      speakers.find(
        (speaker) =>
          room.remoteParticipants.get(speaker.identity) === speaker &&
          !isCompanionPublisher(speaker)
      )?.identity ?? null;
    if (this.activeSpeakerIdentity && !room.remoteParticipants.has(this.activeSpeakerIdentity)) {
      this.activeSpeakerIdentity = null;
    }
    if (latest === this.latestRemoteSpeaker && this.activeSpeakerIdentity !== null) return;
    this.latestRemoteSpeaker = latest;

    if (this.activeSpeakerTimer) clearTimeout(this.activeSpeakerTimer);
    this.activeSpeakerTimer = null;
    if (latest === null || latest === this.activeSpeakerIdentity) return;
    if (this.activeSpeakerIdentity === null) {
      this.activeSpeakerIdentity = latest;
      return;
    }
    this.activeSpeakerTimer = setTimeout(() => {
      this.activeSpeakerTimer = null;
      this.activeSpeakerIdentity = latest;
    }, ACTIVE_SPEAKER_HOLD_MS);
  }

  private updateParticipants(): void {
    const previousTracks = this.participants.flatMap((participant) => [
      participant.videoTrack,
      participant.screenShareTrack
    ]);
    if (!this.room) {
      for (const track of previousTracks) {
        if (track) endCallVideo(track);
      }
      this.participants = [];
      return;
    }

    const companionPublishers = Array.from(this.room.remoteParticipants.values()).filter(
      isCompanionPublisher
    );
    const allParticipants: Participant[] = [
      this.room.localParticipant,
      ...Array.from(this.room.remoteParticipants.values()).filter(
        (participant) => !isCompanionPublisher(participant)
      )
    ];
    this.isMuted = isParticipantMuted(this.room.localParticipant);
    this.isCameraEnabled = isParticipantCameraEnabled(this.room.localParticipant);
    this.mediaSession?.update(
      !isParticipantMuted(this.room.localParticipant),
      this.isCameraEnabled
    );
    this.isScreenShareEnabled =
      isParticipantScreenShareEnabled(this.room.localParticipant) ||
      this.isNativeScreenShareEnabled;
    this.applyAllParticipantAudioVolumes();

    this.participants = allParticipants.map((p) => {
      const md = parseParticipantMetadata(p.metadata);
      const isLocal = p === this.room!.localParticipant;
      const companion = companionPublishers.find(
        (candidate) => parseParticipantMetadata(candidate.metadata).ownerIdentity === p.identity
      );
      const screenShareTrack =
        getParticipantScreenShareTrack(p) ??
        (companion ? getParticipantScreenShareTrack(companion) : null);
      return {
        identity: p.identity,
        name: p.name ?? p.identity,
        login: md.login ?? p.identity,
        avatarUrl: md.avatarUrl ?? null,
        isBot: md.isBot ?? false,
        isMuted: isParticipantMuted(p),
        isLocal,
        connectionQuality: p.connectionQuality as CallParticipantInfo['connectionQuality'],
        isCameraEnabled: isParticipantCameraEnabled(p),
        videoTrack: getParticipantCameraTrack(p),
        isScreenShareEnabled:
          screenShareTrack !== null || (isLocal && this.isNativeScreenShareEnabled),
        screenShareTrack,
        isLocallyMuted: !isLocal && this.isParticipantLocallyMuted(p.identity)
      };
    });
    const currentTracks = this.participants.flatMap((participant) => [
      participant.videoTrack,
      participant.screenShareTrack
    ]);
    for (const track of previousTracks) {
      if (track && !currentTracks.includes(track)) endCallVideo(track);
    }
  }

  private applyAllParticipantAudioVolumes(): void {
    if (!this.room) return;
    for (const participant of this.room.remoteParticipants.values()) {
      this.applyRemoteParticipantAudioVolume(participant);
    }
  }

  private applyParticipantAudioVolume(identity: string): void {
    if (!this.room) return;
    for (const participant of this.room.remoteParticipants.values()) {
      const ownerIdentity = parseParticipantMetadata(participant.metadata).ownerIdentity;
      if (participant.identity === identity || ownerIdentity === identity) {
        this.applyRemoteParticipantAudioVolume(participant);
      }
    }
  }

  private applyRemoteParticipantAudioVolume(participant: RemoteParticipant): void {
    const { Track } = getLoadedLiveKit();
    const ownerIdentity = parseParticipantMetadata(participant.metadata).ownerIdentity;
    const logicalIdentity = ownerIdentity || participant.identity;
    const muted =
      logicalIdentity === this.room?.localParticipant.identity ||
      this.isParticipantLocallyMuted(logicalIdentity);
    const settings = this.getParticipantAudio(logicalIdentity);
    // Native media volume can be ignored on iOS. Stop delivery through LiveKit
    // as well, so local mute and zero volume do not depend on that control.
    for (const publication of participant.trackPublications.values()) {
      if (publication.source === Track.Source.Microphone) {
        publication.setEnabled(!muted && settings.voiceVolume > 0);
      } else if (publication.source === Track.Source.ScreenShareAudio) {
        publication.setEnabled(!muted && settings.streamVolume > 0);
      }
    }
    participant.setVolume(
      muted ? 0 : participantVolumeGain(settings.voiceVolume, this.audioBoostAvailable),
      Track.Source.Microphone
    );
    participant.setVolume(
      muted ? 0 : participantVolumeGain(settings.streamVolume, this.audioBoostAvailable),
      Track.Source.ScreenShareAudio
    );
  }

  private isLocalCompanionPublisher(participant: RemoteParticipant): boolean {
    const metadata = parseParticipantMetadata(participant.metadata);
    return (
      isCompanionPublisher(participant) &&
      metadata.ownerIdentity === this.room?.localParticipant.identity
    );
  }

  private handleVisibilityChange = (): void => {
    this.updateAudioLevels();
  };

  /** Sample current audio without reactive updates to participant cards. */
  private updateAudioLevels(): void {
    if (!this.room) return;
    if (document.hidden) {
      this.audioLevels.clear();
      this.audioLevelCache.clear();
      this.microphoneLevel = 0;
      return;
    }
    const { Track } = getLoadedLiveKit();
    const allParticipants = [
      this.room.localParticipant,
      ...this.room.remoteParticipants.values()
    ].filter((participant) => !isCompanionPublisher(participant));
    const tracks: Array<readonly [string, MediaStreamTrack]> = [];
    for (const participant of allParticipants) {
      if (isParticipantMuted(participant)) continue;
      const isLocal = participant === this.room.localParticipant;
      // Listener-local mute and zero volume pause delivery. Keep the SDK activity
      // fallback for those participants, so their speaking indicator stays useful.
      if (
        !isLocal &&
        (this.isParticipantLocallyMuted(participant.identity) ||
          this.getParticipantAudio(participant.identity).voiceVolume === 0)
      )
        continue;
      const track = isLocal
        ? participant.getTrackPublication(Track.Source.Microphone)?.audioTrack
        : participant
            .getTrackPublications()
            .find(
              (publication) =>
                publication.source === Track.Source.Microphone ||
                publication.track?.source === Track.Source.Microphone
            )?.audioTrack;
      // LocalTrack retains original capture in mediaStream while mediaStreamTrack
      // can refer to the noise gate output. Settings and fog need pre-gate input.
      const source = isLocal
        ? (track?.mediaStream?.getAudioTracks()[0] ?? track?.mediaStreamTrack)
        : track?.mediaStreamTrack;
      if (source) tracks.push([participant.identity, source]);
    }
    this.audioLevels.update(tracks);
    this.microphoneProcessor?.setThreshold(this.preferences?.microphoneThreshold ?? GATE_OFF);
    const inputLevel =
      this.isMuted || isParticipantMuted(this.room.localParticipant)
        ? 0
        : (this.audioLevels.get(this.room.localParticipant.identity) ??
          this.microphoneProcessor?.level ??
          this.room.localParticipant.audioLevel);
    this.microphoneLevel = microphoneMeter(inputLevel);
    if (this.microphoneProcessor)
      this.microphoneGateUnavailable = this.microphoneProcessor.unavailable;

    // A participant who left must not retain the last sampled activity.
    this.audioLevelCache.clear();

    for (const p of allParticipants) {
      const isLocal = p === this.room!.localParticipant;
      // Measure decoded audio and capture without waiting for server speaker reports.
      const audioLevel = isParticipantMuted(p)
        ? 0
        : isLocal
          ? inputLevel
          : (this.audioLevels.get(p.identity) ?? p.audioLevel);
      this.audioLevelCache.set(p.identity, {
        isSpeaking: audioLevel > 0.000316,
        audioLevel
      });
    }
  }

  /** Apply the user's processing choice to the current publication without rejoining. */
  async setMicrophoneMode(mode: MicrophoneMode): Promise<void> {
    await this.setupMicrophoneProcessor(mode);
  }

  /** Apply the independent gate without enabling microphone enhancement. */
  async setMicrophoneThreshold(value: number): Promise<void> {
    const room = this.room;
    const previous = this.preferences?.microphoneThreshold ?? GATE_OFF;
    this.preferences?.setMicrophoneThreshold(value);
    const requested = this.preferences?.microphoneThreshold;
    const applied = await this.setupMicrophoneProcessor();
    if (!applied && this.room === room && this.preferences?.microphoneThreshold === requested)
      this.preferences?.setMicrophoneThreshold(previous);
  }

  /** Serialize processor changes with join, device changes, and reconnects. */
  private setupMicrophoneProcessor(mode?: MicrophoneMode): Promise<boolean> {
    const room = this.room;
    const change = this.microphoneProcessingInFlight
      .then(async () => {
        if (this.room !== room) return true;
        const preferences = this.preferences;
        const previous = preferences?.microphoneMode;
        if (!room) {
          if (mode) preferences?.setMicrophoneMode(mode);
          return true;
        }
        const { Track } = getLoadedLiveKit();
        const track = room.localParticipant.getTrackPublication(
          Track.Source.Microphone
        )?.audioTrack;
        // Join and unmute can finish after the user changes the saved mode.
        const defaults = (room.options.audioCaptureDefaults ??= {});
        const processed = track?.constraints?.autoGainControl ?? defaults.autoGainControl;
        const target = mode ?? previous ?? 'standard';
        const options = microphoneProcessingOptions(target);
        const changesCapture = processed !== options.autoGainControl;
        const restoreCapture = async () => {
          if (this.room !== room) return;
          const original = microphoneProcessingOptions(
            processed === false ? 'unprocessed' : 'standard'
          );
          Object.assign(defaults, original);
          try {
            await track?.restartTrack({ ...defaults });
          } catch (error) {
            if (this.room !== room) return;
            this.isMuted = true;
            this.notifyMediaDeviceError(
              getVoiceCallMediaDeviceErrorMessage('microphone', error, 'enable')
            );
            await room.localParticipant.setMicrophoneEnabled(false);
          }
        };
        if (changesCapture && track) {
          try {
            // Chromium can resolve applyConstraints without changing microphone processing.
            // Restart capture on the same publication, preserving the selected input and mute.
            await track.restartTrack({ ...defaults, ...options });
          } catch (error) {
            if (this.room !== room) return false;
            toastError(error, m('voice.media_device_failed'));
            // LiveKit stops the original track before requesting the replacement.
            await restoreCapture();
            if (!mode && this.room === room && preferences?.microphoneMode === target)
              preferences.setMicrophoneMode(processed === false ? 'unprocessed' : 'standard');
            return false;
          }
        }
        Object.assign(defaults, options);
        if (this.room !== room) return true;
        if (mode) preferences?.setMicrophoneMode(mode);
        try {
          if (
            !this.preferences ||
            (!this.preferences.voiceBoosting && this.preferences.microphoneThreshold === GATE_OFF)
          ) {
            if (track?.getProcessor()) await track.stopProcessor();
            if (this.room !== room) return true;
            this.microphoneProcessor?.dispose();
            this.microphoneProcessor = null;
            this.microphoneGateUnavailable = false;
            return true;
          }
          if (!track) return true;
          if (!this.microphoneProcessor) {
            const { MicrophoneProcessor } = await import('$lib/audio/microphoneProcessor');
            if (this.room !== room) return true;
            this.microphoneProcessor = new MicrophoneProcessor(
              this.preferences.microphoneThreshold
            );
          }
          const processor = this.microphoneProcessor;
          processor.setThreshold(this.preferences.microphoneThreshold);
          processor.setEffects(this.preferences.effects);
          if (track.getProcessor() !== processor) await track.setProcessor(processor);
          if (this.room === room) this.microphoneGateUnavailable = processor.unavailable;
          return true;
        } catch (error) {
          if (mode && previous && this.room === room && preferences?.microphoneMode === mode) {
            preferences.setMicrophoneMode(previous);
            if (changesCapture) await restoreCapture();
            if (
              this.room === room &&
              !preferences.voiceBoosting &&
              preferences.microphoneThreshold === GATE_OFF &&
              !track?.getProcessor()
            ) {
              this.microphoneProcessor?.dispose();
              this.microphoneProcessor = null;
              this.microphoneGateUnavailable = false;
              toastError(error, m('voice.media_device_failed'));
              return false;
            }
          }
          throw error;
        }
      })
      .catch((error) => {
        if (this.room === room) {
          if (mode) toastError(error, m('voice.media_device_failed'));
          if (this.microphoneProcessor) this.microphoneProcessor.unavailable = true;
          this.microphoneGateUnavailable = true;
        }
        return false;
      });
    this.microphoneProcessingInFlight = change;
    return change;
  }

  private cleanup(): void {
    if (callCoordinator.active === this) callCoordinator.active = null;
    this.audioDiagnostics?.dispose();
    this.audioDiagnostics = null;
    this.mediaSession?.dispose();
    this.mediaSession = null;
    for (const participant of this.participants) {
      if (participant.videoTrack) endCallVideo(participant.videoTrack);
      if (participant.screenShareTrack) endCallVideo(participant.screenShareTrack);
    }
    this.microphoneProcessor?.dispose();
    this.microphoneProcessor = null;
    this.audioLevels.clear();
    if (typeof document !== 'undefined')
      document.removeEventListener('visibilitychange', this.handleVisibilityChange);
    // A new call must not wait for a module load from the previous call.
    this.microphoneProcessingInFlight = Promise.resolve(true);
    this.microphoneLevel = 0;
    this.microphoneGateUnavailable = false;
    const disconnectedRoomId = this.roomId;
    const disconnectedCallId = this.activeCallId;
    const wasConnected = this.connected;

    if (this.audioLevelInterval) {
      clearInterval(this.audioLevelInterval);
      this.audioLevelInterval = null;
    }
    if (this.activeSpeakerTimer) {
      clearTimeout(this.activeSpeakerTimer);
      this.activeSpeakerTimer = null;
    }
    this.activeSpeakerIdentity = null;
    this.latestRemoteSpeaker = null;

    if (this.room) {
      // Detach all remote audio tracks to clean up <audio> elements
      for (const p of this.room.remoteParticipants.values()) {
        for (const pub of p.trackPublications.values()) {
          pub.track?.detach();
        }
      }
      this.room.removeAllListeners();
      this.room = null;
    }
    this.releaseAudioSession?.();
    this.releaseAudioSession = null;
    this.audioPlaybackBlocked = false;
    this.outputSelectionAvailable = true;
    this.e2eeWorker?.terminate();
    this.e2eeWorker = null;
    if (wasConnected && disconnectedRoomId && disconnectedCallId) {
      this.recentlyDisconnectedCall = {
        roomId: disconnectedRoomId,
        callId: disconnectedCallId,
        disconnectedAt: Date.now()
      };
    }
    this.activeCallId = null;
    this.liveKitURL = null;
    this.pendingOwnJoinSound = null;
    this.microphoneIntent++;
    this.pushToTalkHeld = false;
    this.holdMuteTarget = null;
    this.microphoneToggleInFlight = null;
    this.cameraToggleInFlight = null;
    this.screenShareToggleInFlight = null;
    this.nativeScreenShareToggleInFlight = null;
    if (this.nativeScreenShareSession)
      void this.nativeScreenShareSession.stop().catch(() => undefined);
    this.nativeScreenShareSession = null;
    this.suppressDisconnectToast = false;
    this.connected = false;
    this.connecting = false;
    this.roomId = null;
    this.isMuted = false;
    this.isMicrophonePending = false;
    this.isCameraEnabled = false;
    this.isCameraPending = false;
    this.isScreenShareEnabled = false;
    this.isScreenSharePending = false;
    this.isNativeScreenShareEnabled = false;
    this.isNativeScreenSharePending = false;
    this.nativeScreenShareSourceName = null;
    this.participants = [];
    this.locallyMutedParticipantIds = {};
    this.audioDevices = [];
    this.selectedDeviceId = null;
    this.audioOutputDevices = [];
    this.selectedOutputDeviceId = null;
    this.videoDevices = [];
    this.selectedVideoDeviceId = null;
    this.audioLevelCache.clear();
    this.explicitMediaDeviceOperationDepth = 0;
    this.lastMediaDeviceToast = null;
  }

  private async runExplicitMediaDeviceOperation<T>(operation: () => Promise<T>): Promise<T> {
    this.explicitMediaDeviceOperationDepth += 1;
    try {
      return await operation();
    } finally {
      this.explicitMediaDeviceOperationDepth = Math.max(
        0,
        this.explicitMediaDeviceOperationDepth - 1
      );
    }
  }

  private notifyMediaDeviceError(message: string): void {
    const now = Date.now();
    if (
      this.lastMediaDeviceToast &&
      this.lastMediaDeviceToast.message === message &&
      now - this.lastMediaDeviceToast.shownAt < MEDIA_DEVICE_TOAST_DEDUPLICATION_MS
    ) {
      return;
    }

    this.lastMediaDeviceToast = { message, shownAt: now };
    toast.error(message);
  }

  private consumePendingOwnJoinSound(): boolean {
    const pending = this.pendingOwnJoinSound;
    if (!pending) return false;
    this.pendingOwnJoinSound = null;
    return this.matchesActiveCall(pending.roomId, pending.callId);
  }

  private matchesRecentlyDisconnectedCall(roomId: string, callId: string): boolean {
    const recentlyDisconnectedCall = this.recentlyDisconnectedCall;
    if (!recentlyDisconnectedCall) return false;
    if (
      Date.now() - recentlyDisconnectedCall.disconnectedAt >
      RECENTLY_DISCONNECTED_CALL_SOUND_MS
    ) {
      this.recentlyDisconnectedCall = null;
      return false;
    }
    return recentlyDisconnectedCall.roomId === roomId && recentlyDisconnectedCall.callId === callId;
  }
}

/** Parse the JSON metadata string from a LiveKit participant. */
function parseParticipantMetadata(metadata: string | undefined): ParticipantMetadata {
  if (!metadata) return {};
  try {
    return JSON.parse(metadata) as ParticipantMetadata;
  } catch {
    return {};
  }
}

function isCompanionPublisher(participant: Participant): boolean {
  const metadata = parseParticipantMetadata(participant.metadata);
  return metadata.publisherKind === 'game_share' && !!metadata.ownerIdentity;
}

function isParticipantMuted(participant: Participant): boolean {
  const { Track } = getLoadedLiveKit();
  for (const pub of participant.getTrackPublications()) {
    if (pub.track?.source === Track.Source.Microphone) {
      return pub.isMuted;
    }
  }
  // No audio track = effectively muted
  return true;
}

function isParticipantCameraEnabled(participant: Participant): boolean {
  const { Track } = getLoadedLiveKit();
  for (const pub of participant.getTrackPublications()) {
    if (pub.track?.source === Track.Source.Camera) {
      return !pub.isMuted;
    }
  }
  return false;
}

function getParticipantCameraTrack(participant: Participant): Track | null {
  const { Track } = getLoadedLiveKit();
  for (const pub of participant.getTrackPublications()) {
    if (pub.track?.source === Track.Source.Camera && !pub.isMuted) {
      return pub.track;
    }
  }
  return null;
}

function isParticipantScreenShareEnabled(participant: Participant): boolean {
  const { Track } = getLoadedLiveKit();
  for (const pub of participant.getTrackPublications()) {
    if (pub.track?.source === Track.Source.ScreenShare) {
      return !pub.isMuted;
    }
  }
  return false;
}

function hasParticipantScreenSharePublication(participant: Participant): boolean {
  const { Track } = getLoadedLiveKit();
  return participant
    .getTrackPublications()
    .some((publication) => publication.track?.source === Track.Source.ScreenShare);
}

function getParticipantScreenShareTrack(participant: Participant): Track | null {
  const { Track } = getLoadedLiveKit();
  for (const pub of participant.getTrackPublications()) {
    if (pub.track?.source === Track.Source.ScreenShare && !pub.isMuted) {
      return pub.track;
    }
  }
  return null;
}

function assertLiveKitE2EESupported(): void {
  const globals = globalThis as typeof globalThis & Record<string, unknown>;
  const senderCtor = globals.RTCRtpSender as { prototype?: object } | undefined;
  const senderProto = senderCtor?.prototype as Record<string, unknown> | undefined;
  const hasEncodedTransform =
    typeof globals.RTCRtpScriptTransform === 'function' ||
    typeof senderProto?.createEncodedStreams === 'function';

  if (
    typeof globals.Worker !== 'function' ||
    typeof globals.TransformStream !== 'function' ||
    typeof globals.ReadableStream !== 'function' ||
    typeof globals.WritableStream !== 'function' ||
    !globals.crypto ||
    typeof globals.crypto !== 'object' ||
    !('subtle' in globals.crypto) ||
    !hasEncodedTransform
  ) {
    throw new VoiceCallJoinError(
      'LiveKit E2EE is not supported by this browser',
      m('voice.encrypted_unsupported')
    );
  }
}

function summarizeJoinError(err: unknown): string {
  return redactSensitiveUrlParts(errorMessage(err));
}

function errorMessage(err: unknown): string {
  if (err instanceof Error) return err.message;
  return String(err);
}

function errorName(err: unknown): string {
  if (typeof DOMException !== 'undefined' && err instanceof DOMException) return err.name;
  if (err instanceof Error) return err.name;
  return '';
}

function classifyMediaDeviceFailure(err: unknown): MediaDeviceFailureKind {
  const name = errorName(err).toLowerCase();
  const message = errorMessage(err).toLowerCase();
  const signal = `${name} ${message}`;

  if (
    signal.includes('notallowed') ||
    signal.includes('permissiondenied') ||
    signal.includes('permission denied') ||
    signal.includes('securityerror')
  ) {
    return 'permission-denied';
  }

  if (
    signal.includes('notfound') ||
    signal.includes('devicesnotfound') ||
    signal.includes('device not found') ||
    signal.includes('no device')
  ) {
    return 'not-found';
  }

  if (
    signal.includes('notreadable') ||
    signal.includes('trackstarterror') ||
    signal.includes('deviceinuse') ||
    signal.includes('device in use') ||
    signal.includes('already in use')
  ) {
    return 'in-use';
  }

  if (signal.includes('overconstrained') || signal.includes('constraint')) {
    return 'constraint';
  }

  if (signal.includes('abort')) {
    return 'aborted';
  }

  return 'unknown';
}

function redactSensitiveUrlParts(message: string): string {
  return message
    .replace(/access_token=([^&\s]+)/gi, 'access_token=<redacted>')
    .replace(/join_request=([^&\s]+)/gi, 'join_request=<redacted>')
    .replace(/\beyJ[A-Za-z0-9_-]+\.[A-Za-z0-9_-]+\.[A-Za-z0-9_-]+\b/g, '<jwt-redacted>');
}
