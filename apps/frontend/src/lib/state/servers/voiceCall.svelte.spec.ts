import { Code, ConnectError } from '@connectrpc/connect';
import { CallPreferencesState } from './callPreferences.svelte';
import * as callPictureInPicture from '../callPictureInPicture';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import type { VoiceCallAPI } from '@chatto/client/api/voiceCalls';

vi.mock('../callPictureInPicture', { spy: true });

const { gameCaptureMocks, soundMocks, toastMocks } = vi.hoisted(() => ({
  gameCaptureMocks: {
    start: vi.fn()
  },
  soundMocks: {
    playCallSound: vi.fn(() => Promise.resolve())
  },
  toastMocks: {
    error: vi.fn()
  }
}));

vi.mock('$lib/desktop/nativeScreenSharePublisher', () => ({
  NativeScreenSharePublisherSession: { start: gameCaptureMocks.start }
}));

vi.mock('$lib/audio/callSounds', () => ({
  playCallSound: soundMocks.playCallSound
}));

vi.mock('$lib/ui/toast', () => ({
  toast: toastMocks
}));

import {
  ACTIVE_SPEAKER_HOLD_MS,
  getVoiceCallMediaDeviceErrorMessage,
  getVoiceCallJoinErrorMessage,
  VoiceCallJoinError,
  VoiceCallState
} from './voiceCall.svelte';
import { Room } from 'livekit-client';
import { participantVolumeGain } from '$lib/audio/participantVolume';

const NativeAudioContext = window.AudioContext;
const calls: string[] = [];
let lastRoomOptions: Record<string, unknown> | null = null;
let lastKeyProvider: { setKey: ReturnType<typeof vi.fn> } | null = null;
let lastRoom: {
  disconnect: ReturnType<typeof vi.fn>;
  startAudio: ReturnType<typeof vi.fn>;
  canPlaybackAudio: boolean;
  localParticipant: {
    audioLevel: number;
    setMicrophoneEnabled: ReturnType<typeof vi.fn>;
    setScreenShareEnabled: ReturnType<typeof vi.fn>;
    createScreenTracks: ReturnType<typeof vi.fn>;
    setCameraEnabled: ReturnType<typeof vi.fn>;
    publishTrack: ReturnType<typeof vi.fn>;
    unpublishTrack: ReturnType<typeof vi.fn>;
  };
  switchActiveDevice: ReturnType<typeof vi.fn>;
} | null = null;
let mockMicrophonePublication:
  | {
      source?: string;
      isMuted?: boolean;
      audioTrack: {
        constraints?: MediaTrackConstraints;
        restartTrack?: ReturnType<typeof vi.fn>;
        getProcessor: ReturnType<typeof vi.fn>;
        setProcessor: ReturnType<typeof vi.fn>;
        stopProcessor?: ReturnType<typeof vi.fn>;
        mediaStream?: MediaStream;
        mediaStreamTrack?: MediaStreamTrack;
      };
    }
  | undefined;
let connectFailure: Error | null = null;
/** LiveKit emits `Disconnected` for a failed connection before `connect` rejects. */
let disconnectBeforeConnectFailure = false;
let connectGate: { promise: Promise<void>; resolve: () => void } | null = null;
let microphoneGate: { promise: Promise<void>; resolve: () => void } | null = null;
let microphoneFailure: Error | null = null;
let cameraGate: { promise: Promise<void>; resolve: () => void } | null = null;
let cameraFailure: Error | null = null;
let screenShareGate: { promise: Promise<void>; resolve: () => void } | null = null;
let screenShareFailure: Error | null = null;
let screenShareFailureAfterUpdate: Error | null = null;
/** Settings reported by the captured screen tracks; `null` captures no audio. */
/** Browser screen capture options when `restrictOwnAudio` is unsupported. */
const EXPECTED_SCREEN_CAPTURE = {
  audio: {
    echoCancellation: false,
    noiseSuppression: false,
    autoGainControl: false,
    voiceIsolation: false
  },
  systemAudio: 'exclude'
};
const EXPECTED_SCREEN_PUBLISH = {
  audioPreset: { maxBitrate: 192_000 },
  forceStereo: true,
  dtx: false,
  red: false
};
let screenShareVideoSettings: MediaTrackSettings = { displaySurface: 'browser' };
let screenShareAudioSettings: (MediaTrackSettings & { restrictOwnAudio?: boolean }) | null = {};
let switchActiveDeviceFailure: Error | null = null;
let activeMicrophone: string | undefined;
let roomEventHandlers = new Map<string, (...args: unknown[]) => void>();
let localTrackPublications: Array<{
  isMuted: boolean;
  track: { source: string; mediaStreamTrack?: MediaStreamTrack };
}> = [];
let mockRemoteParticipants = new Map<string, unknown>();
let mockActiveSpeakers: unknown[] = [];

let processorConstructionFails = false;
vi.mock('$lib/audio/microphoneProcessor', async (importOriginal) => {
  const actual = await importOriginal<typeof import('$lib/audio/microphoneProcessor')>();
  return {
    ...actual,
    MicrophoneProcessor: class extends actual.MicrophoneProcessor {
      constructor(...args: ConstructorParameters<typeof actual.MicrophoneProcessor>) {
        if (processorConstructionFails) throw new Error('Processor unavailable');
        super(...args);
      }
    }
  };
});

vi.mock('livekit-client', () => {
  class MockExternalE2EEKeyProvider {
    setKey: ReturnType<typeof vi.fn>;

    constructor() {
      const setKey = vi.fn(async (key: string) => {
        calls.push(`setKey:${key}`);
      });
      this.setKey = setKey;
      lastKeyProvider = { setKey };
    }
  }

  class MockRoom {
    static getLocalDevices = vi.fn(async (kind?: MediaDeviceKind) => {
      if (kind === 'audioinput') {
        return [{ deviceId: 'audio-input-1', kind, label: 'Microphone' }];
      }
      if (kind === 'audiooutput') {
        return [{ deviceId: 'audio-output-1', kind, label: 'Speaker' }];
      }
      if (kind === 'videoinput') {
        return [{ deviceId: 'video-input-1', kind, label: 'Camera' }];
      }
      return [];
    });

    localParticipant = {
      setMicrophoneEnabled: vi.fn(async (enabled: boolean) => {
        calls.push('setMicrophoneEnabled');
        await microphoneGate?.promise;
        if (enabled && microphoneFailure) {
          roomEventHandlers.get('MediaDevicesError')?.(microphoneFailure, 'audioinput');
          throw microphoneFailure;
        }
        localTrackPublications = localTrackPublications.filter(
          (pub) => pub.track.source !== 'microphone'
        );
        if (enabled)
          localTrackPublications.push({ isMuted: false, track: { source: 'microphone' } });
      }),
      setCameraEnabled: vi.fn(async (enabled: boolean) => {
        calls.push(`setCameraEnabled:${enabled}`);
        await cameraGate?.promise;
        if (enabled && cameraFailure) {
          roomEventHandlers.get('MediaDevicesError')?.(cameraFailure, 'videoinput');
          throw cameraFailure;
        }
        localTrackPublications = localTrackPublications.filter(
          (pub) => pub.track.source !== 'camera'
        );
        if (enabled) {
          localTrackPublications.push({
            isMuted: false,
            track: { source: 'camera' }
          });
        }
      }),
      setScreenShareEnabled: vi.fn(async (enabled: boolean) => {
        calls.push(`setScreenShareEnabled:${enabled}`);
        await screenShareGate?.promise;
        if (screenShareFailure) {
          roomEventHandlers.get('MediaDevicesError')?.(screenShareFailure, 'videoinput');
          throw screenShareFailure;
        }
        localTrackPublications = localTrackPublications.filter(
          (pub) => !pub.track.source.startsWith('screen_share')
        );
        if (enabled) {
          localTrackPublications.push({
            isMuted: false,
            track: { source: 'screen_share' }
          });
        }
        if (screenShareFailureAfterUpdate) {
          roomEventHandlers.get('MediaDevicesError')?.(screenShareFailureAfterUpdate, 'videoinput');
          throw screenShareFailureAfterUpdate;
        }
      }),
      createScreenTracks: vi.fn(async () => {
        calls.push('createScreenTracks');
        await screenShareGate?.promise;
        if (screenShareFailure) throw screenShareFailure;
        const screenTrack = (source: string, settings: MediaTrackSettings) => ({
          source,
          mediaStreamTrack: { kind: source, getSettings: () => settings },
          stop: vi.fn()
        });
        return [
          screenTrack('screen_share', screenShareVideoSettings),
          ...(screenShareAudioSettings
            ? [screenTrack('screen_share_audio', screenShareAudioSettings)]
            : [])
        ];
      }),
      publishTrack: vi.fn(
        async (
          track: MediaStreamTrack | { source: string; mediaStreamTrack: MediaStreamTrack },
          options: { source?: string }
        ) => {
          // Native capture publishes raw tracks with a source; browser screen
          // shares publish LiveKit tracks that carry their own source.
          const published =
            'source' in track
              ? track
              : { source: options.source!, mediaStreamTrack: track as MediaStreamTrack };
          calls.push(`publishTrack:${published.source}`);
          localTrackPublications.push({ isMuted: false, track: published });
        }
      ),
      unpublishTrack: vi.fn(
        async (
          track: MediaStreamTrack | { source: string; mediaStreamTrack: MediaStreamTrack }
        ) => {
          const mediaStreamTrack = 'mediaStreamTrack' in track ? track.mediaStreamTrack : track;
          calls.push(`unpublishTrack:${mediaStreamTrack.kind}`);
          localTrackPublications = localTrackPublications.filter(
            (publication) => publication.track.mediaStreamTrack !== mediaStreamTrack
          );
        }
      ),
      getTrackPublication: vi.fn(() => mockMicrophonePublication),
      identity: 'local-user',
      name: 'Local User',
      metadata: '',
      connectionQuality: 'excellent',
      isSpeaking: false,
      audioLevel: 0,
      getTrackPublications: vi.fn(() => localTrackPublications)
    };
    remoteParticipants = mockRemoteParticipants;
    get activeSpeakers() {
      return mockActiveSpeakers;
    }

    constructor(public options: Record<string, unknown>) {
      lastRoomOptions = options;
      const playbackState = this.playbackState;
      lastRoom = {
        disconnect: this.disconnect,
        startAudio: this.startAudio,
        switchActiveDevice: this.switchActiveDevice,
        localParticipant: this.localParticipant,
        get canPlaybackAudio() {
          return playbackState.allowed;
        },
        set canPlaybackAudio(value: boolean) {
          playbackState.allowed = value;
        }
      };
    }

    on = vi.fn((event: string, handler: () => void) => {
      roomEventHandlers.set(event, handler);
      return this;
    });
    off = vi.fn((event: string, handler: () => void) => {
      if (roomEventHandlers.get(event) === handler) roomEventHandlers.delete(event);
      return this;
    });
    switchActiveDevice = vi.fn(async (kind: MediaDeviceKind, deviceId: string) => {
      calls.push(`switchActiveDevice:${kind}:${deviceId}`);
      if (switchActiveDeviceFailure) {
        roomEventHandlers.get('MediaDevicesError')?.(switchActiveDeviceFailure, kind);
        throw switchActiveDeviceFailure;
      }
      if (kind === 'audioinput') activeMicrophone = deviceId;
    });
    getActiveDevice(kind: MediaDeviceKind) {
      return kind === 'audioinput' ? activeMicrophone : undefined;
    }
    connect = vi.fn(async () => {
      calls.push('connect');
      await connectGate?.promise;
      if (connectFailure) {
        if (disconnectBeforeConnectFailure) roomEventHandlers.get('Disconnected')?.();
        throw connectFailure;
      }
    });
    setE2EEEnabled = vi.fn(async (enabled: boolean) => {
      calls.push(`setE2EEEnabled:${enabled}`);
    });
    playbackState = { allowed: true };
    get canPlaybackAudio() {
      return this.playbackState.allowed;
    }
    startAudio = vi.fn(async () => {});
    disconnect = vi.fn();
    removeAllListeners = vi.fn();
  }

  return {
    Room: MockRoom,
    ExternalE2EEKeyProvider: MockExternalE2EEKeyProvider,
    RoomEvent: {
      AudioPlaybackStatusChanged: 'AudioPlaybackStatusChanged',
      Reconnected: 'Reconnected',
      ParticipantConnected: 'ParticipantConnected',
      ParticipantDisconnected: 'ParticipantDisconnected',
      TrackMuted: 'TrackMuted',
      TrackUnmuted: 'TrackUnmuted',
      Disconnected: 'Disconnected',
      MediaDevicesChanged: 'MediaDevicesChanged',
      MediaDevicesError: 'MediaDevicesError',
      ConnectionQualityChanged: 'ConnectionQualityChanged',
      ActiveSpeakersChanged: 'ActiveSpeakersChanged',
      TrackSubscribed: 'TrackSubscribed',
      TrackUnsubscribed: 'TrackUnsubscribed',
      TrackPublished: 'TrackPublished',
      TrackUnpublished: 'TrackUnpublished',
      LocalTrackPublished: 'LocalTrackPublished',
      LocalAudioSilenceDetected: 'LocalAudioSilenceDetected',
      ActiveDeviceChanged: 'ActiveDeviceChanged',
      LocalTrackUnpublished: 'LocalTrackUnpublished'
    },
    Track: {
      Kind: { Audio: 'audio' },
      Source: {
        Microphone: 'microphone',
        Camera: 'camera',
        ScreenShare: 'screen_share',
        ScreenShareAudio: 'screen_share_audio'
      }
    },
    VideoPresets: { h720: { resolution: {} } }
  };
});

vi.mock('livekit-client/e2ee-worker?worker', () => ({
  default: class MockE2EEWorker {
    terminate = vi.fn();
  }
}));

function createVoiceCallClient(overrides: Partial<VoiceCallAPI> = {}): VoiceCallAPI {
  return {
    joinCall: vi.fn(async () => true),
    createCallToken: vi.fn(async () => ({
      token: 'livekit-token',
      e2eeKey: 'shared-e2ee-key',
      callId: 'call-1'
    })),
    createGameSharePublisherToken: vi.fn(async () => ({
      token: 'publisher-token',
      e2eeKey: 'shared-e2ee-key',
      callId: 'call-1'
    })),
    leaveCall: vi.fn(async () => true),
    ...overrides
  };
}

function deferredVoid(): { promise: Promise<void>; resolve: () => void } {
  let resolve!: () => void;
  const promise = new Promise<void>((res) => {
    resolve = res;
  });
  return { promise, resolve };
}

async function flushPromises(times = 5): Promise<void> {
  for (let i = 0; i < times; i++) {
    await Promise.resolve();
  }
}

function createPermittedCallState(api: VoiceCallAPI) {
  return new VoiceCallState(api, () => ({
    start: true,
    join: true,
    voice: true,
    camera: true,
    screenshare: true
  }));
}

describe('VoiceCallState', () => {
  const joinedStates = new Set<VoiceCallState>();
  const originalJoin = VoiceCallState.prototype.join;
  let restoreJoin: () => void;
  beforeEach(() => {
    const joinSpy = vi.spyOn(VoiceCallState.prototype, 'join').mockImplementation(function (
      this: VoiceCallState,
      ...args: Parameters<VoiceCallState['join']>
    ) {
      joinedStates.add(this);
      return originalJoin.apply(this, args);
    });
    restoreJoin = () => joinSpy.mockRestore();
    mockMicrophonePublication = undefined;
    calls.length = 0;
    lastRoomOptions = null;
    lastKeyProvider = null;
    lastRoom = null;
    connectFailure = null;
    disconnectBeforeConnectFailure = false;
    connectGate = null;
    microphoneGate = null;
    microphoneFailure = null;
    cameraGate = null;
    cameraFailure = null;
    screenShareGate = null;
    screenShareFailure = null;
    screenShareFailureAfterUpdate = null;
    screenShareVideoSettings = { displaySurface: 'browser' };
    screenShareAudioSettings = {};
    vi.spyOn(navigator.mediaDevices, 'getSupportedConstraints').mockReturnValue({});
    switchActiveDeviceFailure = null;
    activeMicrophone = undefined;
    roomEventHandlers = new Map();
    localTrackPublications = [];
    mockRemoteParticipants = new Map();
    mockActiveSpeakers = [];
    gameCaptureMocks.start.mockReset();
    vi.stubGlobal(
      'AudioContext',
      class {
        state = 'running';
        setSinkId = vi.fn(async () => undefined);
        close = vi.fn(async () => {
          this.state = 'closed';
        });
        resume = vi.fn(async () => {
          this.state = 'running';
        });
      }
    );
    vi.stubGlobal('Worker', class MockWorker {});
    vi.stubGlobal('TransformStream', class MockTransformStream {});
    vi.stubGlobal('ReadableStream', class MockReadableStream {});
    vi.stubGlobal('WritableStream', class MockWritableStream {});
    vi.stubGlobal('RTCRtpScriptTransform', class MockRTCRtpScriptTransform {});
    vi.stubGlobal('crypto', { subtle: {} });
    soundMocks.playCallSound.mockClear();
    toastMocks.error.mockClear();
    vi.mocked(Room.getLocalDevices).mockClear();
  });

  afterEach(() => {
    for (const state of joinedStates) state.dispose();
    joinedStates.clear();
    restoreJoin();
    vi.unstubAllGlobals();
  });

  it('keeps SDK capture and playback without a Chatto audio context', async () => {
    const context = vi.fn(function () {
      throw new Error('Chatto must not create a context');
    });
    vi.stubGlobal('AudioContext', context);
    const session = { type: 'auto' };
    vi.stubGlobal(
      'navigator',
      Object.create(navigator, {
        audioSession: { value: session },
        mediaSession: { value: navigator.mediaSession }
      })
    );
    const state = createPermittedCallState(createVoiceCallClient());
    await state.join('wss://livekit.example.test', 'R1');
    expect(session.type).toBe('play-and-record');
    await state.toggleMute();
    await state.toggleMute();
    await state.leave();
    expect(context).not.toHaveBeenCalled();
    expect(session.type).toBe('auto');
    expect(lastRoomOptions?.webAudioMix).toBe(false);
    expect(lastRoom!.startAudio).toHaveBeenCalled();
    expect(lastRoomOptions?.audioCaptureDefaults).toMatchObject({ autoGainControl: true });
  });

  it('uses SDK playback status and ignores a resume result from a departed call', async () => {
    const state = createPermittedCallState(createVoiceCallClient());
    await state.join('wss://livekit.example.test', 'R1');
    const room = lastRoom!;
    room.canPlaybackAudio = false;
    roomEventHandlers.get('AudioPlaybackStatusChanged')?.(false);
    await state.resumeAudio();
    expect(state.audioPlaybackBlocked).toBe(true);
    room.canPlaybackAudio = true;
    await state.resumeAudio();
    expect(state.audioPlaybackBlocked).toBe(false);
    const gate = deferredVoid();
    room.startAudio.mockImplementation(() => gate.promise);
    const resume = state.resumeAudio();
    await state.leave();
    room.canPlaybackAudio = false;
    gate.resolve();
    await resume;
    expect(state.audioPlaybackBlocked).toBe(false);
  });

  it('disposes audio diagnostics on leave and failed connection', async () => {
    const log = vi.spyOn(console, 'debug').mockImplementation(() => {});
    const state = createPermittedCallState(createVoiceCallClient());
    try {
      await state.join('wss://livekit.example.test', 'R1');
      expect(roomEventHandlers.has('encryptionError')).toBe(true);
      await state.leave();
      expect(roomEventHandlers.has('encryptionError')).toBe(false);

      connectFailure = new Error('connect failed');
      await expect(state.join('wss://livekit.example.test', 'R1')).rejects.toThrow(
        'connect failed'
      );
      expect(roomEventHandlers.has('encryptionError')).toBe(false);
      const diagnostics = log.mock.calls
        .filter(([prefix]) => prefix === '[call-audio]')
        .map(([, value]) => JSON.parse(value as string) as { event: string });
      expect(diagnostics.filter(({ event }) => event === 'started')).toHaveLength(2);
      expect(diagnostics.filter(({ event }) => event === 'stopped')).toHaveLength(2);
    } finally {
      await state.leave();
      log.mockRestore();
    }
  });

  it('reconciles the mute control when SDK recovery mutes or removes the microphone', async () => {
    const state = createPermittedCallState(createVoiceCallClient());
    await state.join('wss://livekit.example.test', 'R1');
    expect(state.isMuted).toBe(false);
    localTrackPublications[0].isMuted = true;
    roomEventHandlers.get('TrackMuted')?.();
    expect(state.isMuted).toBe(true);
    localTrackPublications[0].isMuted = false;
    roomEventHandlers.get('TrackUnmuted')?.();
    expect(state.isMuted).toBe(false);
    localTrackPublications = [];
    roomEventHandlers.get('LocalTrackUnpublished')?.();
    expect(state.isMuted).toBe(true);
    await state.leave();
  });

  describe('browser audio session', () => {
    let audioSession: { type: string };
    let states: VoiceCallState[];

    beforeEach(() => {
      states = [];
      let type = 'ambient';
      audioSession = {
        get type() {
          return type;
        },
        set type(value: string) {
          calls.push(`audioSession:${value}`);
          type = value;
        }
      };
      vi.stubGlobal(
        'navigator',
        Object.create(navigator, {
          audioSession: { value: audioSession },
          mediaSession: { value: navigator.mediaSession }
        })
      );
    });

    afterEach(() => {
      for (const state of states) state.dispose();
    });

    function createState() {
      const state = createPermittedCallState(createVoiceCallClient());
      states.push(state);
      return state;
    }

    it('requests call audio before connecting, retains it while muted, and restores on leave', async () => {
      const state = createState();
      await state.join('wss://livekit.example.test', 'R1');
      expect(audioSession.type).toBe('play-and-record');
      expect(calls.indexOf('audioSession:play-and-record')).toBeLessThan(calls.indexOf('connect'));
      expect(lastRoomOptions?.disconnectOnPageLeave).toBe(true);
      await state.toggleMute();
      expect(state.isMuted).toBe(true);
      expect(audioSession.type).toBe('play-and-record');
      await state.leave();
      expect(audioSession.type).toBe('ambient');
      state.dispose();
      expect(calls.filter((call) => call === 'audioSession:ambient')).toHaveLength(1);
    });

    it('requests call audio for listen-only members without enabling their microphone', async () => {
      const state = new VoiceCallState(createVoiceCallClient(), () => ({
        start: true,
        join: true,
        voice: false,
        camera: false,
        screenshare: false
      }));
      states.push(state);
      await state.join('wss://livekit.example.test', 'R1');
      expect(audioSession.type).toBe('play-and-record');
      expect(state.isMuted).toBe(true);
      expect(lastRoom!.localParticipant.setMicrophoneEnabled).not.toHaveBeenCalledWith(true);
      roomEventHandlers.get('Disconnected')?.();
      expect(audioSession.type).toBe('ambient');
    });

    it('retains call audio when joining with the microphone muted', async () => {
      const preferences = new CallPreferencesState('audio-session-join-muted');
      preferences.setJoinMuted(true);
      const state = new VoiceCallState(
        createVoiceCallClient(),
        () => ({
          start: true,
          join: true,
          voice: true,
          camera: true,
          screenshare: true
        }),
        preferences
      );
      states.push(state);
      await state.join('wss://livekit.example.test', 'R1');
      expect(state.isMuted).toBe(true);
      expect(audioSession.type).toBe('play-and-record');
      expect(lastRoom!.localParticipant.setMicrophoneEnabled).not.toHaveBeenCalledWith(true);
      await state.leave();
      expect(audioSession.type).toBe('ambient');
    });

    it('restores the previous type when connecting fails', async () => {
      audioSession.type = 'playback';
      connectFailure = new Error('connect failed');
      await expect(createState().join('wss://livekit.example.test', 'R1')).rejects.toThrow(
        'connect failed'
      );
      expect(audioSession.type).toBe('playback');
    });

    it('restores during disposal of a pending join and does not reactivate on completion', async () => {
      connectGate = deferredVoid();
      const state = createState();
      const joining = state.join('wss://livekit.example.test', 'R1');
      await vi.waitFor(() => expect(calls).toContain('connect'));
      expect(audioSession.type).toBe('play-and-record');
      state.dispose();
      expect(audioSession.type).toBe('ambient');
      connectGate.resolve();
      await joining;
      expect(audioSession.type).toBe('ambient');
      expect(state.connected).toBe(false);
    });

    it('does not let stale cleanup reset a replacement call', async () => {
      const first = createState();
      await first.join('wss://livekit.example.test', 'R1');
      const second = createState();
      await second.join('wss://livekit.example.test', 'R2');
      first.dispose();
      expect(audioSession.type).toBe('play-and-record');
      second.dispose();
      expect(audioSession.type).toBe('ambient');
    });

    it('restores audio when the replacement call leaves', async () => {
      const first = createState();
      await first.join('wss://livekit.example.test', 'R1');
      const second = createState();
      await second.join('wss://livekit.example.test', 'R2');
      expect(first.connected).toBe(false);
      expect(audioSession.type).toBe('play-and-record');
      await second.leave();
      expect(audioSession.type).toBe('ambient');
      first.dispose();
      expect(audioSession.type).toBe('ambient');
    });

    it('preserves a different audio intent set during the call', async () => {
      const state = createState();
      await state.join('wss://livekit.example.test', 'R1');
      audioSession.type = 'playback';
      await state.leave();
      expect(audioSession.type).toBe('playback');
    });

    it('allows calls when Audio Session is absent', async () => {
      vi.stubGlobal('navigator', Object.create(navigator, { audioSession: { value: undefined } }));
      const state = createState();
      await state.join('wss://livekit.example.test', 'R1');
      expect(state.connected).toBe(true);
      await state.leave();
      expect(audioSession.type).toBe('ambient');
    });

    it('allows calls and cleanup when the browser rejects type changes', async () => {
      const setter = vi.spyOn(audioSession, 'type', 'set').mockImplementation(() => {
        throw new DOMException('Unsupported', 'NotSupportedError');
      });
      const state = createState();
      await state.join('wss://livekit.example.test', 'R1');
      expect(state.connected).toBe(true);
      await state.leave();
      setter.mockRestore();

      await state.join('wss://livekit.example.test', 'R1');
      const restoreSetter = vi.spyOn(audioSession, 'type', 'set').mockImplementation(() => {
        throw new DOMException('Unavailable', 'InvalidStateError');
      });
      await state.leave();
      expect(state.connected).toBe(false);
      restoreSetter.mockRestore();
    });
  });

  describe('system media controls', () => {
    const handlers = new Map<string, () => void>();
    let states: VoiceCallState[];
    let session: {
      metadata: MediaMetadata | null;
      playbackState: MediaSessionPlaybackState;
      setActionHandler: ReturnType<typeof vi.fn>;
      setMicrophoneActive: ReturnType<typeof vi.fn>;
      setCameraActive: ReturnType<typeof vi.fn>;
    };

    beforeEach(() => {
      states = [];
      handlers.clear();
      session = {
        metadata: null,
        playbackState: 'none',
        setActionHandler: vi.fn((action: string, handler: (() => void) | null) => {
          if (handler) handlers.set(action, handler);
          else handlers.delete(action);
        }),
        setMicrophoneActive: vi.fn(async () => {}),
        setCameraActive: vi.fn(async () => {})
      };
      vi.stubGlobal('navigator', Object.create(navigator, { mediaSession: { value: session } }));
    });

    afterEach(() => {
      for (const state of states) state.dispose();
    });

    async function join() {
      const state = createPermittedCallState(createVoiceCallClient());
      states.push(state);
      await state.join('wss://livekit.example.test', 'R1');
      return state;
    }

    it('exposes private metadata and routes system controls through the call', async () => {
      const state = await join();
      expect(session.metadata?.title).toBe('Chatto');
      expect(session.metadata?.artist).toBe('');
      expect(session.playbackState).toBe('playing');
      expect(session.setCameraActive).toHaveBeenLastCalledWith(false);

      handlers.get('togglemicrophone')!();
      await flushPromises(20);
      expect(state.isMuted).toBe(true);
      expect(lastRoom!.localParticipant.setMicrophoneEnabled).toHaveBeenLastCalledWith(false);

      handlers.get('togglecamera')!();
      await vi.waitFor(() => expect(state.isCameraEnabled).toBe(true));
      expect(session.setCameraActive).toHaveBeenLastCalledWith(true);

      const oldHandler = handlers.get('togglecamera')!;
      handlers.get('hangup')!();
      await flushPromises(20);
      expect(state.connected).toBe(false);
      expect(handlers.size).toBe(0);
      expect(session.metadata).toBeNull();
      expect(session.playbackState).toBe('none');
      expect(session.setCameraActive).toHaveBeenLastCalledWith(false);
      lastRoom!.localParticipant.setCameraEnabled.mockClear();
      oldHandler();
      expect(lastRoom!.localParticipant.setCameraEnabled).not.toHaveBeenCalled();
    });

    it('reports publication changes and clears state after a remote disconnect', async () => {
      await join();
      const microphone = { isMuted: false, track: { source: 'microphone' } };
      localTrackPublications = [microphone];
      roomEventHandlers.get('LocalTrackPublished')?.();
      expect(session.setMicrophoneActive).toHaveBeenLastCalledWith(true);
      microphone.isMuted = true;
      roomEventHandlers.get('TrackMuted')?.();
      expect(session.setMicrophoneActive).toHaveBeenLastCalledWith(false);
      roomEventHandlers.get('Disconnected')?.();
      expect(handlers.size).toBe(0);
      expect(session.playbackState).toBe('none');
    });

    it('does not report failed camera capture as active', async () => {
      const state = await join();
      cameraFailure = new DOMException('Denied', 'NotAllowedError');
      handlers.get('togglecamera')!();
      await flushPromises(20);
      expect(session.setCameraActive).not.toHaveBeenCalledWith(true);
      expect(state.isCameraEnabled).toBe(false);
    });

    it('omits system capture controls without permission', async () => {
      const state = new VoiceCallState(createVoiceCallClient(), () => ({
        start: true,
        join: true,
        voice: false,
        camera: false,
        screenshare: false
      }));
      states.push(state);
      await state.join('wss://livekit.example.test', 'R1');
      lastRoom!.localParticipant.setMicrophoneEnabled.mockClear();
      lastRoom!.localParticipant.setCameraEnabled.mockClear();
      expect(handlers.has('togglemicrophone')).toBe(false);
      expect(handlers.has('togglecamera')).toBe(false);
      expect(handlers.has('hangup')).toBe(true);
      expect(
        session.setActionHandler.mock.calls.some(
          ([action, handler]) => action !== 'hangup' && handler !== null
        )
      ).toBe(false);
      expect(lastRoom!.localParticipant.setMicrophoneEnabled).not.toHaveBeenCalled();
      expect(lastRoom!.localParticipant.setCameraEnabled).not.toHaveBeenCalled();
      expect(session.setMicrophoneActive).not.toHaveBeenCalledWith(true);
      expect(session.setCameraActive).not.toHaveBeenCalledWith(true);
    });

    it('adds and removes system capture controls when permissions change', async () => {
      const permissions = {
        start: true,
        join: true,
        voice: false,
        camera: false,
        screenshare: false
      };
      const state = new VoiceCallState(createVoiceCallClient(), () => permissions);
      states.push(state);
      await state.join('wss://livekit.example.test', 'R1');

      permissions.voice = true;
      await state.reconcilePermissions();
      expect(handlers.has('togglemicrophone')).toBe(true);
      expect(handlers.has('togglecamera')).toBe(false);

      permissions.camera = true;
      await state.reconcilePermissions();
      const oldCameraHandler = handlers.get('togglecamera')!;
      oldCameraHandler();
      await vi.waitFor(() => expect(state.isCameraEnabled).toBe(true));

      permissions.voice = false;
      await state.reconcilePermissions();
      expect(handlers.has('togglemicrophone')).toBe(false);
      expect(handlers.has('togglecamera')).toBe(true);

      permissions.camera = false;
      await state.reconcilePermissions();
      expect(handlers.has('togglecamera')).toBe(false);
      expect(handlers.has('hangup')).toBe(true);
      expect(state.isCameraEnabled).toBe(false);
      lastRoom!.localParticipant.setCameraEnabled.mockClear();
      oldCameraHandler();
      expect(lastRoom!.localParticipant.setCameraEnabled).not.toHaveBeenCalled();

      permissions.voice = true;
      permissions.camera = true;
      await state.reconcilePermissions();
      expect(handlers.has('togglemicrophone')).toBe(true);
      expect(handlers.has('togglecamera')).toBe(true);
      await state.leave();
      expect(handlers.size).toBe(0);
    });

    it('continues calls when actions or capture state reports are unsupported', async () => {
      session.setActionHandler.mockImplementation((action, handler) => {
        if (action === 'togglecamera') throw new DOMException('Unsupported', 'NotSupportedError');
        if (handler) handlers.set(action, handler);
        else handlers.delete(action);
      });
      session.setMicrophoneActive.mockRejectedValue(new Error('Unavailable'));
      session.setCameraActive.mockImplementation(() => {
        throw new Error('Unavailable');
      });
      const state = await join();
      expect(state.connected).toBe(true);
      expect(handlers.has('hangup')).toBe(true);
      expect(handlers.has('togglecamera')).toBe(false);
      await state.leave();
      expect(handlers.size).toBe(0);
    });

    it('does not let an older call clear or invoke a newer call’s controls', async () => {
      const first = await join();
      const staleHangup = handlers.get('hangup')!;
      const second = await join();
      first.dispose();
      staleHangup();
      expect(second.connected).toBe(true);
      expect(session.playbackState).toBe('playing');
      expect(handlers.has('hangup')).toBe(true);
    });

    it('supports browsers without MediaSession', async () => {
      vi.stubGlobal('navigator', Object.create(navigator, { mediaSession: { value: undefined } }));
      const state = await join();
      expect(state.connected).toBe(true);
      await state.leave();
      expect(session.setActionHandler).not.toHaveBeenCalled();
    });
  });

  describe('active speaker', () => {
    function remote(identity: string, metadata = '') {
      return {
        identity,
        name: identity,
        metadata,
        connectionQuality: 'good',
        isSpeaking: false,
        audioLevel: 0,
        setVolume: vi.fn(),
        trackPublications: new Map(),
        getTrackPublications: vi.fn(() => [])
      };
    }

    async function joinedState() {
      const participants = {
        bob: remote('bob'),
        chloe: remote('chloe'),
        dana: remote('dana'),
        publisher: remote(
          'publisher',
          JSON.stringify({ publisherKind: 'game_share', ownerIdentity: 'bob' })
        )
      };
      for (const participant of Object.values(participants)) {
        mockRemoteParticipants.set(participant.identity, participant);
      }
      const state = createPermittedCallState(createVoiceCallClient());
      await state.join('wss://livekit.example.test', 'R1');
      vi.useFakeTimers({ toFake: ['setTimeout', 'clearTimeout', 'Date'] });
      const local = lastRoom!.localParticipant;
      const report = (...identities: string[]) =>
        roomEventHandlers.get('ActiveSpeakersChanged')?.(
          identities.map((id) =>
            id === 'local-user' ? local : participants[id as keyof typeof participants]
          )
        );
      return { state, report, participants };
    }

    afterEach(() => {
      vi.useRealTimers();
    });

    it('takes the loudest connected remote speaker and keeps them during silence', async () => {
      const { state, report } = await joinedState();
      expect(state.activeSpeakerIdentity).toBeNull();

      report('local-user', 'publisher', 'bob', 'chloe');
      expect(state.activeSpeakerIdentity).toBe('bob');

      report();
      vi.advanceTimersByTime(ACTIVE_SPEAKER_HOLD_MS * 2);
      expect(state.activeSpeakerIdentity).toBe('bob');
      await state.leave();
    });

    it('switches only after a new speaker stays the loudest for the hold time', async () => {
      const { state, report } = await joinedState();
      report('bob');
      vi.advanceTimersByTime(ACTIVE_SPEAKER_HOLD_MS * 10);

      // A short interjection does not move the stage, however long Bob talked.
      report('chloe', 'bob');
      vi.advanceTimersByTime(400);
      report('bob');
      vi.advanceTimersByTime(ACTIVE_SPEAKER_HOLD_MS);
      expect(state.activeSpeakerIdentity).toBe('bob');

      // Other list changes do not restart the new speaker's hold.
      report('chloe');
      vi.advanceTimersByTime(ACTIVE_SPEAKER_HOLD_MS - 1);
      report('chloe', 'dana');
      expect(state.activeSpeakerIdentity).toBe('bob');
      vi.advanceTimersByTime(1);
      expect(state.activeSpeakerIdentity).toBe('chloe');
      await state.leave();
    });

    it('ignores a departed speaker that LiveKit still lists', async () => {
      const { state, report, participants } = await joinedState();
      report('bob');
      expect(state.activeSpeakerIdentity).toBe('bob');

      // Bob leaves while marked as speaking. LiveKit keeps him first in its
      // list with a frozen level and sends no speaker update.
      mockRemoteParticipants.delete('bob');
      mockActiveSpeakers = [participants.bob, participants.chloe];
      roomEventHandlers.get('ParticipantDisconnected')?.();
      expect(state.activeSpeakerIdentity).toBe('chloe');

      report('bob', 'dana');
      vi.advanceTimersByTime(ACTIVE_SPEAKER_HOLD_MS);
      expect(state.activeSpeakerIdentity).toBe('dana');
      await state.leave();
    });

    it('forgets the speaker and a pending switch when the call ends', async () => {
      const { state, report } = await joinedState();
      report('bob');
      report('chloe');
      await state.leave();
      expect(state.activeSpeakerIdentity).toBeNull();
      vi.advanceTimersByTime(ACTIVE_SPEAKER_HOLD_MS);
      expect(state.activeSpeakerIdentity).toBeNull();
    });
  });

  it('releases media at once when its store is disposed', async () => {
    const api = createVoiceCallClient();
    const state = new VoiceCallState(api, () => ({
      start: true,
      join: true,
      voice: false,
      camera: false,
      screenshare: false
    }));
    await state.join('wss://livekit.example.test', 'R1');
    const room = lastRoom!;
    state.dispose();
    expect(room.disconnect).toHaveBeenCalled();
    expect(state.connected).toBe(false);
    // The server records the leave from LiveKit; the store is gone.
    expect(api.leaveCall).not.toHaveBeenCalled();
  });

  it('stops a join in flight when its store is disposed', async () => {
    const token = deferredVoid();
    const state = new VoiceCallState(
      createVoiceCallClient({
        createCallToken: vi.fn(async () => {
          await token.promise;
          return { token: 'livekit-token', e2eeKey: 'shared-e2ee-key', callId: 'call-1' };
        })
      }),
      () => ({ start: true, join: true, voice: true, camera: false, screenshare: false })
    );
    lastRoom = null;
    const joining = state.join('wss://livekit.example.test', 'R1');
    await vi.waitFor(() => expect(state.roomId).toBe('R1'));
    state.dispose();
    token.resolve();
    await joining.catch(() => {});
    expect(lastRoom).toBeNull();
    expect(state.connected).toBe(false);
  });

  it('denies a join when permission data is absent', async () => {
    const client = createVoiceCallClient();
    const state = new VoiceCallState(client);
    await expect(state.join('wss://livekit.example.test', 'R1')).rejects.toThrow(
      'Call join denied'
    );
    expect(client.joinCall).not.toHaveBeenCalled();
  });

  it('joins listen-only without requesting capture and rejects media actions', async () => {
    const state = new VoiceCallState(createVoiceCallClient(), () => ({
      start: true,
      join: true,
      voice: false,
      camera: false,
      screenshare: false
    }));
    await state.join('wss://livekit.example.test', 'R1');
    expect(lastRoom!.localParticipant.setMicrophoneEnabled).not.toHaveBeenCalledWith(true);
    expect(state.isMuted).toBe(true);
    expect(Room.getLocalDevices).toHaveBeenCalledWith('audioinput', false);
    expect(Room.getLocalDevices).toHaveBeenCalledWith('audiooutput', false);
    expect(Room.getLocalDevices).toHaveBeenCalledWith('videoinput', false);
    await state.toggleMute();
    await state.toggleCamera();
    await state.toggleScreenShare();
    await state.startNativeScreenShare('source', 'Application');
    expect(lastRoom!.localParticipant.setMicrophoneEnabled).not.toHaveBeenCalledWith(true);
    expect(lastRoom!.localParticipant.setCameraEnabled).not.toHaveBeenCalledWith(true);
    expect(lastRoom!.localParticipant.createScreenTracks).not.toHaveBeenCalled();
    expect(gameCaptureMocks.start).not.toHaveBeenCalled();
    await state.leave();
  });

  it('stops revoked microphone and camera but retains the call', async () => {
    const permissions = { start: true, join: true, voice: true, camera: true, screenshare: true };
    const state = new VoiceCallState(createVoiceCallClient(), () => permissions);
    await state.join('wss://livekit.example.test', 'R1');
    await state.toggleCamera();
    permissions.voice = false;
    permissions.camera = false;
    await state.reconcilePermissions();
    expect(lastRoom!.localParticipant.setMicrophoneEnabled).toHaveBeenLastCalledWith(false);
    expect(lastRoom!.localParticipant.setCameraEnabled).toHaveBeenLastCalledWith(false);
    expect(state.isMuted).toBe(true);
    expect(state.connected).toBe(true);
    permissions.join = false;
    await state.reconcilePermissions();
    expect(state.connected).toBe(false);
  });

  it('stops a capture that completes after permission loss', async () => {
    const permissions = { start: true, join: true, voice: true, camera: true, screenshare: true };
    const state = new VoiceCallState(createVoiceCallClient(), () => permissions);
    await state.join('wss://livekit.example.test', 'R1');
    let release!: () => void;
    cameraGate = {
      promise: new Promise<void>((resolve) => {
        release = resolve;
      }),
      resolve: () => release()
    };
    const enabling = state.toggleCamera();
    permissions.camera = false;
    const reconcile = state.reconcilePermissions();
    release();
    await enabling;
    await reconcile;
    expect(lastRoom!.localParticipant.setCameraEnabled).toHaveBeenLastCalledWith(false);
    expect(state.isCameraEnabled).toBe(false);
    await state.leave();
  });

  it('does not restore connected state when join access is lost during initial capture', async () => {
    const permissions = { start: true, join: true, voice: true, camera: true, screenshare: true };
    const state = new VoiceCallState(createVoiceCallClient(), () => permissions);
    let release!: () => void;
    microphoneGate = {
      promise: new Promise<void>((resolve) => {
        release = resolve;
      }),
      resolve: () => release()
    };
    const joining = state.join('wss://livekit.example.test', 'R1');
    await vi.waitFor(() =>
      expect(lastRoom?.localParticipant.setMicrophoneEnabled).toHaveBeenCalledWith(true)
    );
    const room = lastRoom!;
    permissions.join = false;
    await state.reconcilePermissions();
    release();
    await joining;
    expect(state.connected).toBe(false);
    expect(state.roomId).toBeNull();
    expect(room.disconnect).toHaveBeenCalled();
  });

  it('keeps a replacement listen-only call muted when old capture completes', async () => {
    const permissions = { start: true, join: true, voice: true, camera: true, screenshare: true };
    const state = new VoiceCallState(createVoiceCallClient(), () => permissions);
    const gate = deferredVoid();
    microphoneGate = gate;
    const firstJoin = state.join('wss://livekit.example.test', 'R1');
    await vi.waitFor(() =>
      expect(lastRoom?.localParticipant.setMicrophoneEnabled).toHaveBeenCalledWith(true)
    );
    permissions.join = false;
    await state.reconcilePermissions();
    permissions.join = true;
    permissions.voice = false;
    microphoneGate = null;
    const replacementJoin = state.join('wss://livekit.example.test', 'R2');
    gate.resolve();
    await firstJoin;
    await replacementJoin;
    expect(state.roomId).toBe('R2');
    expect(state.connected).toBe(true);
    expect(state.isMuted).toBe(true);
    await state.leave();
  });

  it('rechecks native sharing permission after waiting for browser capture', async () => {
    const permissions = { start: true, join: true, voice: true, camera: true, screenshare: true };
    const state = new VoiceCallState(createVoiceCallClient(), () => permissions);
    await state.join('wss://livekit.example.test', 'R1');
    screenShareGate = deferredVoid();
    const browserShare = state.toggleScreenShare();
    const nativeShare = state.startNativeScreenShare('window:42', 'Application');
    permissions.screenshare = false;
    const reconcile = state.reconcilePermissions();
    screenShareGate.resolve();
    await browserShare;
    await nativeShare;
    await reconcile;
    expect(gameCaptureMocks.start).not.toHaveBeenCalled();
    expect(state.isScreenShareEnabled).toBe(false);
    await state.leave();
  });

  it('sets up LiveKit E2EE before connecting', async () => {
    const client = createVoiceCallClient();

    const state = createPermittedCallState(client);
    await state.join('wss://livekit.example.test', 'R1');

    expect(client.joinCall).toHaveBeenCalledWith('R1');
    expect(lastKeyProvider?.setKey).toHaveBeenCalledWith('shared-e2ee-key');
    expect(lastRoomOptions?.encryption).toMatchObject({
      keyProvider: lastKeyProvider
    });
    expect(calls.indexOf('setKey:shared-e2ee-key')).toBeLessThan(
      calls.indexOf('setE2EEEnabled:true')
    );
    expect(calls.indexOf('setE2EEEnabled:true')).toBeLessThan(calls.indexOf('connect'));
  });

  it('keeps Standard available and retries Boost after attachment fails', async () => {
    const preferences = new CallPreferencesState('retry-boost');
    const setProcessor = vi
      .fn()
      .mockRejectedValueOnce(new Error('Unavailable'))
      .mockResolvedValue(undefined);
    mockMicrophonePublication = { audioTrack: { getProcessor: vi.fn(), setProcessor } };
    const state = new VoiceCallState(
      createVoiceCallClient(),
      () => ({ start: true, join: true, voice: true, camera: true, screenshare: true }),
      preferences
    );
    try {
      await state.join('wss://livekit.example.test', 'R1');
      await state.setMicrophoneMode('boost');
      expect(preferences.microphoneMode).toBe('standard');
      expect(state.microphoneGateUnavailable).toBe(false);
      await state.setMicrophoneMode('boost');
      expect(setProcessor).toHaveBeenCalledTimes(2);
      expect(setProcessor.mock.calls[1][0]).not.toBe(setProcessor.mock.calls[0][0]);
      expect(preferences.microphoneMode).toBe('boost');
      expect(state.microphoneGateUnavailable).toBe(false);
    } finally {
      await state.leave();
    }
  });

  it('keeps calls usable when optional processor construction fails', async () => {
    processorConstructionFails = true;
    const preferences = new CallPreferencesState('processor-failure');
    preferences.setMicrophoneMode('boost');
    mockMicrophonePublication = { audioTrack: { getProcessor: vi.fn(), setProcessor: vi.fn() } };
    const state = new VoiceCallState(
      createVoiceCallClient(),
      () => ({ start: true, join: true, voice: true, camera: true, screenshare: true }),
      preferences
    );
    try {
      await state.join('wss://livekit.example.test', 'R1');
      expect(state.connected).toBe(true);
      expect(state.isMuted).toBe(false);
      expect(state.microphoneGateUnavailable).toBe(true);
    } finally {
      processorConstructionFails = false;
      await state.leave();
    }
  });

  it.each([false, true])(
    'keeps a call usable when optional processor failure is %s',
    async (fails) => {
      const setProcessor = fails
        ? vi.fn().mockRejectedValue(new Error('Unavailable'))
        : vi.fn().mockResolvedValue(undefined);
      mockMicrophonePublication = { audioTrack: { getProcessor: vi.fn(), setProcessor } };
      const preferences = new CallPreferencesState('processor-attachment');
      preferences.setMicrophoneMode('boost');
      const state = new VoiceCallState(
        createVoiceCallClient(),
        () => ({ start: true, join: true, voice: true, camera: true, screenshare: true }),
        preferences
      );
      await state.join('wss://livekit.example.test', 'R1');
      expect(state.connected).toBe(true);
      expect(state.isMuted).toBe(false);
      expect(setProcessor).toHaveBeenCalledOnce();
      expect(state.microphoneGateUnavailable).toBe(fails);
      expect(lastRoomOptions?.audioCaptureDefaults).not.toHaveProperty('processor');
      await state.leave();
    }
  );

  it('uses SDK microphone levels without constructing an analysis graph', async () => {
    const state = createPermittedCallState(createVoiceCallClient());
    await state.join('wss://livekit.example.test', 'R1');
    try {
      lastRoom!.localParticipant.audioLevel = 0.1;
      await expect.poll(() => state.getAudioLevel('local-user').audioLevel).toBe(0.1);
      await state.toggleMute();
      await expect.poll(() => state.microphoneLevel).toBe(0);
      await state.toggleMute();
      await expect.poll(() => state.getAudioLevel('local-user').audioLevel).toBe(0.1);
    } finally {
      await state.leave();
    }
  });

  it('shows no microphone level when there is no capture', async () => {
    const state = createPermittedCallState(createVoiceCallClient());
    await state.join('wss://livekit.example.test', 'R1');
    try {
      state.microphoneLevel = 0.5;
      await expect.poll(() => state.microphoneLevel).toBe(0);
    } finally {
      await state.leave();
    }
  });

  it('applies settings changed while the processor is attaching during join', async () => {
    const preferences = new CallPreferencesState('late-join-mode');
    preferences.setMicrophoneMode('boost');
    const attaching = deferredVoid();
    let processor: unknown;
    const setProcessor = vi.fn(async (value) => {
      await attaching.promise;
      processor = value;
    });
    const restartTrack = vi.fn();
    const stopProcessor = vi.fn();
    mockMicrophonePublication = {
      audioTrack: {
        getProcessor: vi.fn(() => processor),
        setProcessor,
        stopProcessor,
        restartTrack
      }
    };
    const state = new VoiceCallState(
      createVoiceCallClient(),
      () => ({ start: true, join: true, voice: true, camera: true, screenshare: true }),
      preferences
    );
    try {
      const joining = state.join('wss://livekit.example.test', 'R1');
      await vi.waitFor(() => expect(setProcessor).toHaveBeenCalledOnce());
      preferences.setMicrophoneMode('unprocessed');
      attaching.resolve();
      await joining;
      expect(state.connected).toBe(true);
      expect(stopProcessor).toHaveBeenCalledOnce();
      expect(restartTrack).toHaveBeenCalledWith(
        expect.objectContaining({ echoCancellation: false })
      );
      expect(preferences.microphoneMode).toBe('unprocessed');
    } finally {
      attaching.resolve();
      await state.leave();
    }
  });

  it('applies a mode saved while the microphone permission prompt was open', async () => {
    const preferences = new CallPreferencesState('pending-mode');
    const restartTrack = vi.fn();
    mockMicrophonePublication = {
      audioTrack: { restartTrack, getProcessor: vi.fn(), setProcessor: vi.fn() }
    };
    const state = new VoiceCallState(
      createVoiceCallClient(),
      () => ({ start: true, join: true, voice: true, camera: true, screenshare: true }),
      preferences
    );
    microphoneGate = deferredVoid();
    try {
      const joining = state.join('wss://livekit.example.test', 'R1');
      await vi.waitFor(() =>
        expect(lastRoom?.localParticipant.setMicrophoneEnabled).toHaveBeenCalledWith(true)
      );
      preferences.setMicrophoneMode('unprocessed');
      microphoneGate.resolve();
      await joining;
      expect(restartTrack).toHaveBeenCalledWith(
        expect.objectContaining({ autoGainControl: false, deviceId: { ideal: 'default' } })
      );
      expect(lastRoomOptions?.audioCaptureDefaults).toMatchObject({ echoCancellation: false });
      restartTrack.mockRejectedValue(new Error('device lost'));
      await state.setMicrophoneMode('standard');
      expect(state.isMuted).toBe(true);
      expect(lastRoom?.localParticipant.setMicrophoneEnabled).toHaveBeenCalledWith(false);
    } finally {
      microphoneGate.resolve();
      await state.leave();
    }
  });

  it('restores the previous input and its individual constraints after a failed restart', async () => {
    const preferences = new CallPreferencesState('restore-input');
    preferences.setDevice('audioinput', 'studio');
    const restartTrack = vi.fn();
    const audioTrack = {
      constraints: { noiseSuppression: true },
      restartTrack,
      getProcessor: vi.fn(),
      setProcessor: vi.fn()
    };
    mockMicrophonePublication = { audioTrack };
    const state = new VoiceCallState(
      createVoiceCallClient(),
      () => ({ start: true, join: true, voice: true, camera: true, screenshare: true }),
      preferences
    );
    try {
      await state.join('wss://livekit.example.test', 'R1');
      audioTrack.constraints.noiseSuppression = false;
      restartTrack.mockRejectedValueOnce(new Error('unsupported'));
      await state.setMicrophoneMode('unprocessed');
      expect(restartTrack).toHaveBeenCalledTimes(2);
      expect(restartTrack).toHaveBeenLastCalledWith(
        expect.objectContaining({
          deviceId: { ideal: 'studio' },
          autoGainControl: true,
          echoCancellation: true,
          noiseSuppression: false,
          voiceIsolation: true
        })
      );
      expect(preferences.microphoneMode).toBe('standard');
      expect(state.isMuted).toBe(false);
    } finally {
      await state.leave();
    }
  });

  it('updates live capture and future tracks without joining again or losing the gate', async () => {
    const preferences = new CallPreferencesState('mode-switch');
    preferences.setMicrophoneThreshold(-25);
    const restartTrack = vi.fn();
    let processor: unknown;
    const stopProcessor = vi.fn(() => {
      processor = undefined;
    });
    const setProcessor = vi.fn((value) => {
      processor = value;
    });
    mockMicrophonePublication = {
      audioTrack: {
        restartTrack,
        getProcessor: vi.fn(() => processor),
        stopProcessor,
        setProcessor
      }
    };
    const state = new VoiceCallState(
      createVoiceCallClient(),
      () => ({ start: true, join: true, voice: true, camera: true, screenshare: true }),
      preferences
    );
    try {
      await state.join('wss://livekit.example.test', 'R1');
      await state.setMicrophoneMode('unprocessed');
      const off = {
        autoGainControl: false,
        echoCancellation: false,
        noiseSuppression: false,
        voiceIsolation: false
      };
      expect(restartTrack).toHaveBeenCalledWith(expect.objectContaining(off));
      expect(lastRoomOptions?.audioCaptureDefaults).toMatchObject(off);
      expect(stopProcessor).toHaveBeenCalledOnce();
      restartTrack.mockRejectedValueOnce(new Error('unsupported'));
      await state.setMicrophoneMode('standard');
      expect(preferences.microphoneMode).toBe('unprocessed');
      expect(state.microphoneGateUnavailable).toBe(false);
      expect(restartTrack).toHaveBeenLastCalledWith(expect.objectContaining(off));
      expect(lastRoomOptions?.audioCaptureDefaults).toMatchObject(off);
      await state.setMicrophoneMode('boost');
      expect(restartTrack).toHaveBeenLastCalledWith(
        expect.objectContaining({
          autoGainControl: true,
          echoCancellation: true,
          noiseSuppression: true,
          voiceIsolation: true
        })
      );
      expect(preferences.microphoneThreshold).toBe(-25);
      expect(setProcessor).toHaveBeenCalledTimes(2);
      expect(state.connected).toBe(true);
    } finally {
      await state.leave();
    }
  });

  it('runs the gate independently and removes processing only when both controls are off', async () => {
    const preferences = new CallPreferencesState('call-effects');
    preferences.setMicrophoneMode('standard');
    preferences.setMicrophoneThreshold(-20);
    let processor: unknown;
    const setProcessor = vi.fn(async (value) => {
      processor = value;
    });
    const stopProcessor = vi.fn(async () => {
      processor = undefined;
    });
    mockMicrophonePublication = {
      audioTrack: { getProcessor: vi.fn(() => processor), setProcessor, stopProcessor }
    };
    const state = new VoiceCallState(
      createVoiceCallClient(),
      () => ({ start: true, join: true, voice: true, camera: true, screenshare: true }),
      preferences
    );
    try {
      await state.join('wss://livekit.example.test', 'R1');
      expect(setProcessor).toHaveBeenCalledOnce();
      expect(preferences.voiceBoosting).toBe(false);
      await state.setMicrophoneMode('boost');
      expect(setProcessor).toHaveBeenCalledOnce();
      await state.setMicrophoneMode('standard');
      expect(stopProcessor).not.toHaveBeenCalled();
      expect(preferences.microphoneThreshold).toBe(-20);
      await state.setMicrophoneThreshold(-60);
      expect(stopProcessor).toHaveBeenCalledOnce();
      expect(processor).toBeUndefined();
      expect(state.connected).toBe(true);
      expect(state.isMuted).toBe(false);
      expect(preferences.microphoneThreshold).toBe(-60);
    } finally {
      await state.leave();
    }
  });

  it('enables and changes the gate with Boost off, and retains its setting if removal fails', async () => {
    const preferences = new CallPreferencesState('independent-gate');
    let processor: import('$lib/audio/microphoneProcessor').MicrophoneProcessor | undefined;
    const setProcessor = vi.fn(async (value) => {
      processor = value;
    });
    const stopProcessor = vi.fn().mockRejectedValue(new Error('Cannot remove processor'));
    mockMicrophonePublication = {
      audioTrack: { getProcessor: vi.fn(() => processor), setProcessor, stopProcessor }
    };
    const state = new VoiceCallState(
      createVoiceCallClient(),
      () => ({ start: true, join: true, voice: true, camera: true, screenshare: true }),
      preferences
    );
    try {
      await state.join('wss://livekit.example.test', 'R1');
      expect(setProcessor).not.toHaveBeenCalled();
      await state.setMicrophoneThreshold(-30);
      expect(setProcessor).toHaveBeenCalledOnce();
      expect(preferences.voiceBoosting).toBe(false);
      expect(preferences.microphoneProcessing.effects.polish).toBe(0);
      const threshold = vi.spyOn(processor!, 'setThreshold');
      await state.setMicrophoneThreshold(-25);
      expect(threshold).toHaveBeenCalledWith(-25);
      await state.setMicrophoneThreshold(-60);
      expect(stopProcessor).toHaveBeenCalledOnce();
      expect(preferences.microphoneThreshold).toBe(-25);
      expect(state.microphoneGateUnavailable).toBe(true);
      expect(state.connected).toBe(true);
    } finally {
      await state.leave();
    }
  });

  it('keeps a later gate choice when an earlier processor removal fails', async () => {
    const preferences = new CallPreferencesState('queued-gate');
    preferences.setMicrophoneThreshold(-30);
    let processor: unknown;
    let rejectRemoval: (reason: Error) => void = () => {};
    const removal = new Promise<void>((_resolve, reject) => {
      rejectRemoval = reject;
    });
    const stopProcessor = vi.fn(() => removal);
    mockMicrophonePublication = {
      audioTrack: {
        getProcessor: vi.fn(() => processor),
        setProcessor: vi.fn(async (value) => {
          processor = value;
        }),
        stopProcessor
      }
    };
    const state = new VoiceCallState(
      createVoiceCallClient(),
      () => ({ start: true, join: true, voice: true, camera: true, screenshare: true }),
      preferences
    );
    try {
      await state.join('wss://livekit.example.test', 'R1');
      const disable = state.setMicrophoneThreshold(-60);
      await vi.waitFor(() => expect(stopProcessor).toHaveBeenCalledOnce());
      const change = state.setMicrophoneThreshold(-40);
      rejectRemoval(new Error('Cannot remove processor'));
      await Promise.all([disable, change]);
      expect(preferences.microphoneThreshold).toBe(-40);
      expect(preferences.voiceBoosting).toBe(false);
    } finally {
      await state.leave();
    }
  });

  it('does not report Boost disabled when removing the SDK processor fails', async () => {
    const preferences = new CallPreferencesState('failed-disable');
    preferences.setMicrophoneMode('boost');
    let processor: unknown;
    const setProcessor = vi.fn(async (value) => {
      processor = value;
    });
    const stopProcessor = vi.fn().mockRejectedValue(new Error('Cannot replace sender track'));
    mockMicrophonePublication = {
      audioTrack: { getProcessor: vi.fn(() => processor), setProcessor, stopProcessor }
    };
    const state = new VoiceCallState(
      createVoiceCallClient(),
      () => ({ start: true, join: true, voice: true, camera: true, screenshare: true }),
      preferences
    );
    try {
      await state.join('wss://livekit.example.test', 'R1');
      await state.setMicrophoneMode('standard');
      expect(preferences.voiceBoosting).toBe(true);
      expect(state.microphoneGateUnavailable).toBe(true);
    } finally {
      await state.leave();
    }
  });

  it('serializes a pending processor attachment with disabling Boost', async () => {
    const preferences = new CallPreferencesState('queued-effects');
    preferences.setMicrophoneMode('standard');
    const gate = deferredVoid();
    let processor: unknown;
    const setProcessor = vi.fn(async (value) => {
      await gate.promise;
      processor = value;
    });
    const stopProcessor = vi.fn(async () => {
      processor = undefined;
    });
    mockMicrophonePublication = {
      audioTrack: { getProcessor: vi.fn(() => processor), setProcessor, stopProcessor }
    };
    const state = new VoiceCallState(
      createVoiceCallClient(),
      () => ({ start: true, join: true, voice: true, camera: true, screenshare: true }),
      preferences
    );
    await state.join('wss://livekit.example.test', 'R1');
    const enable = state.setMicrophoneMode('boost');
    await vi.waitFor(() => expect(setProcessor).toHaveBeenCalledOnce());
    const disable = state.setMicrophoneMode('standard');
    gate.resolve();
    await Promise.all([enable, disable]);
    expect(stopProcessor).toHaveBeenCalledOnce();
    expect(processor).toBeUndefined();
    await state.leave();
  });

  it('restores saved devices and joins muted without capture prompts', async () => {
    const preferences = new CallPreferencesState('call-device-restore');
    preferences.setDevice('audioinput', 'preferred-mic');
    preferences.setDevice('audiooutput', 'missing-speaker');
    preferences.setDevice('videoinput', 'preferred-camera');
    preferences.setJoinMuted(true);
    const state = new VoiceCallState(
      createVoiceCallClient(),
      () => ({
        start: true,
        join: true,
        voice: true,
        camera: true,
        screenshare: true
      }),
      new CallPreferencesState('call-device-restore')
    );
    await state.join('wss://livekit.example.test', 'R1');
    expect(lastRoomOptions?.audioCaptureDefaults).toMatchObject({
      deviceId: { ideal: 'preferred-mic' },
      autoGainControl: true
    });
    expect(lastRoomOptions?.videoCaptureDefaults).toMatchObject({
      deviceId: { ideal: 'preferred-camera' }
    });
    expect(lastRoomOptions?.audioOutput).toBeUndefined();
    expect(lastRoom?.localParticipant.setMicrophoneEnabled).not.toHaveBeenCalledWith(true);
    expect(lastRoom?.localParticipant.setCameraEnabled).not.toHaveBeenCalledWith(true);
    expect(Room.getLocalDevices).toHaveBeenCalledWith('audioinput', false);
    expect(Room.getLocalDevices).toHaveBeenCalledWith('videoinput', false);
    expect(preferences.speaker).toBe('missing-speaker');
    await state.toggleMute();
    expect(lastRoom?.localParticipant.setMicrophoneEnabled).toHaveBeenCalledWith(true);
    await state.leave();
  });

  it('reports the active microphone rather than the remembered preference', async () => {
    const preferences = new CallPreferencesState('actual-microphone');
    preferences.setDevice('audioinput', 'preferred-mic');
    activeMicrophone = 'actual-mic';
    const state = new VoiceCallState(
      createVoiceCallClient(),
      () => ({
        start: true,
        join: true,
        voice: true,
        camera: true,
        screenshare: true
      }),
      preferences
    );
    await state.join('wss://livekit.example.test', 'R1');
    expect(state.selectedDeviceId).toBe('actual-mic');
    expect(preferences.microphone).toBe('preferred-mic');
    roomEventHandlers.get('ActiveDeviceChanged')?.('audioinput', 'reported-input');
    expect(state.selectedDeviceId).toBe('reported-input');
    await state.setAudioDevice('');
    expect(lastRoom?.switchActiveDevice).toHaveBeenCalledWith('audioinput', 'default', false);
    expect(preferences.microphone).toBe('');
    await state.leave();
  });

  it('falls back from a missing saved microphone without forgetting it', async () => {
    const preferences = new CallPreferencesState('missing-microphone');
    preferences.setDevice('audioinput', 'missing-mic');
    preferences.setJoinMuted(true);
    const state = new VoiceCallState(
      createVoiceCallClient(),
      () => ({
        start: true,
        join: true,
        voice: true,
        camera: true,
        screenshare: true
      }),
      preferences
    );
    await state.join('wss://livekit.example.test', 'R1');
    lastRoom!.localParticipant.setMicrophoneEnabled.mockRejectedValueOnce(
      Object.assign(new Error('missing input'), {
        name: 'OverconstrainedError',
        constraint: 'deviceId'
      })
    );
    await state.toggleMute();
    expect(state.isMuted).toBe(false);
    expect(lastRoom?.switchActiveDevice).toHaveBeenCalledWith('audioinput', 'default', false);
    expect(preferences.microphone).toBe('missing-mic');
    await state.refreshDevices();
    expect(state.selectedDeviceId).toBe('default');
    await state.leave();
  });

  it('restores an available speaker and keeps saved media subordinate to permission', async () => {
    const preferences = new CallPreferencesState('call-device-permission');
    preferences.setDevice('audioinput', 'audio-input-1');
    preferences.setDevice('audiooutput', 'audio-output-1');
    preferences.setDevice('videoinput', 'video-input-1');
    const state = new VoiceCallState(
      createVoiceCallClient(),
      () => ({
        start: true,
        join: true,
        voice: false,
        camera: false,
        screenshare: false
      }),
      preferences
    );
    await state.join('wss://livekit.example.test', 'R1');
    expect(lastRoomOptions?.audioOutput).toEqual({ deviceId: 'audio-output-1' });
    expect(lastRoom?.localParticipant.setMicrophoneEnabled).not.toHaveBeenCalledWith(true);
    expect(lastRoom?.localParticipant.setCameraEnabled).not.toHaveBeenCalledWith(true);
    await state.leave();
  });

  it('does not save a device when LiveKit reports an unsuccessful switch', async () => {
    const preferences = new CallPreferencesState('call-device-false');
    preferences.setDevice('audioinput', 'working');
    const state = new VoiceCallState(
      createVoiceCallClient(),
      () => ({
        start: true,
        join: true,
        voice: true,
        camera: true,
        screenshare: true
      }),
      preferences
    );
    await state.join('wss://livekit.example.test', 'R1');
    lastRoom!.switchActiveDevice.mockResolvedValueOnce(false);
    await state.setAudioDevice('unavailable');
    expect(new CallPreferencesState('call-device-false').microphone).toBe('working');
    await state.leave();
  });

  it('remembers successful call device switches but not failed switches', async () => {
    const preferences = new CallPreferencesState('call-device-switch');
    const state = new VoiceCallState(
      createVoiceCallClient(),
      () => ({
        start: true,
        join: true,
        voice: true,
        camera: true,
        screenshare: true
      }),
      preferences
    );
    await state.join('wss://livekit.example.test', 'R1');
    await state.setAudioDevice('mic-two');
    await state.setAudioOutputDevice('speaker-two');
    await state.setVideoDevice('camera-two');
    switchActiveDeviceFailure = new Error('unavailable');
    await state.setAudioDevice('missing');
    const restored = new CallPreferencesState('call-device-switch');
    expect([restored.microphone, restored.speaker, restored.camera]).toEqual([
      'mic-two',
      'speaker-two',
      'camera-two'
    ]);
    await state.leave();
  });

  it('uses the shared microphone capture settings and publishes mono audio', async () => {
    const client = createVoiceCallClient();
    const state = createPermittedCallState(client);

    await state.join('wss://livekit.example.test', 'R1');

    expect(lastRoomOptions?.audioCaptureDefaults).toMatchObject({
      deviceId: { ideal: 'default' },
      channelCount: { ideal: 1 },
      echoCancellation: true,
      noiseSuppression: true,
      autoGainControl: true,
      voiceIsolation: true
    });
    expect(lastRoomOptions?.publishDefaults).toMatchObject({
      audioPreset: { maxBitrate: 64_000 },
      forceStereo: false
    });
  });

  it('does not play a join sound without the participant join event', async () => {
    const client = createVoiceCallClient();
    const state = createPermittedCallState(client);

    await state.join('wss://livekit.example.test', 'R1');

    expect(soundMocks.playCallSound).not.toHaveBeenCalled();
  });

  it('joins with microphone enabled but does not request camera permission while refreshing devices', async () => {
    const client = createVoiceCallClient();
    const state = createPermittedCallState(client);

    await state.join('wss://livekit.example.test', 'R1');

    expect(lastRoom?.localParticipant.setMicrophoneEnabled).toHaveBeenCalledWith(true);
    expect(lastRoom?.localParticipant.setCameraEnabled).not.toHaveBeenCalled();
    expect(Room.getLocalDevices).toHaveBeenCalledWith('audioinput', true);
    expect(Room.getLocalDevices).toHaveBeenCalledWith('audiooutput', true);
    expect(Room.getLocalDevices).toHaveBeenCalledWith('videoinput', false);
    expect(Room.getLocalDevices).not.toHaveBeenCalledWith('videoinput');
    expect(Room.getLocalDevices).not.toHaveBeenCalledWith('videoinput', true);
  });

  it('joins muted when microphone enable fails without enabling the camera', async () => {
    microphoneFailure = new Error('microphone unavailable');
    const client = createVoiceCallClient();
    const state = createPermittedCallState(client);

    await state.join('wss://livekit.example.test', 'R1');

    expect(lastRoom?.localParticipant.setMicrophoneEnabled).toHaveBeenCalledWith(true);
    expect(lastRoom?.localParticipant.setCameraEnabled).not.toHaveBeenCalled();
    expect(state.isMuted).toBe(true);
    expect(state.isInAnyCall).toBe(true);
    expect(Room.getLocalDevices).toHaveBeenCalledWith('videoinput', false);
    expect(toastMocks.error).toHaveBeenCalledWith(
      'Could not start your microphone. You joined muted.'
    );
    expect(toastMocks.error).toHaveBeenCalledOnce();
  });

  it('plays a deferred current-user join event after connecting successfully', async () => {
    connectGate = deferredVoid();
    const client = createVoiceCallClient();
    const state = createPermittedCallState(client);

    const join = state.join('wss://livekit.example.test', 'R1');
    await vi.waitFor(() => expect(calls).toContain('connect'));
    expect(state.connecting).toBe(true);
    expect(state.roomId).toBe('R1');
    await flushPromises();

    expect(state.callTransitionSoundDecision('join', 'R1', 'call-1', true)).toBe('defer');
    expect(soundMocks.playCallSound).not.toHaveBeenCalled();

    connectGate.resolve();
    await join;

    expect(soundMocks.playCallSound).toHaveBeenCalledOnce();
    expect(soundMocks.playCallSound).toHaveBeenCalledWith('join');
  });

  it('plays each call transition event at most once', () => {
    const state = createPermittedCallState(createVoiceCallClient());
    const decision = vi.spyOn(state, 'callTransitionSoundDecision').mockReturnValue('play');

    state.playTransitionSound('E1', 'join', 'R1', 'call-1', 'other', 'viewer');
    state.playTransitionSound('E1', 'join', 'R1', 'call-1', 'other', 'viewer');
    expect(decision).toHaveBeenCalledExactlyOnceWith('join', 'R1', 'call-1', false);
    expect(soundMocks.playCallSound).toHaveBeenCalledExactlyOnceWith('join');

    // A deferred event plays after the connection, not when it arrives again.
    decision.mockReturnValue('defer');
    state.playTransitionSound('E2', 'join', 'R1', 'call-1', 'viewer', 'viewer');
    decision.mockReturnValue('play');
    state.playTransitionSound('E2', 'join', 'R1', 'call-1', 'viewer', 'viewer');
    expect(soundMocks.playCallSound).toHaveBeenCalledOnce();

    // A skipped event can play when it arrives again.
    decision.mockReturnValue('skip');
    state.playTransitionSound('E3', 'leave', 'R1', 'call-1', 'other', 'viewer');
    decision.mockReturnValue('play');
    state.playTransitionSound('E3', 'leave', 'R1', 'call-1', 'other', 'viewer');
    expect(soundMocks.playCallSound).toHaveBeenLastCalledWith('leave');
    expect(soundMocks.playCallSound).toHaveBeenCalledTimes(2);

    decision.mockClear();
    state.playTransitionSound('E4', 'join', 'R1', 'call-1', null, 'viewer');
    state.playTransitionSound('E5', 'join', 'R1', 'call-1', 'other', null);
    expect(decision).not.toHaveBeenCalled();

    state.forgetTransitionSounds();
    state.playTransitionSound('E1', 'join', 'R1', 'call-1', 'other', 'viewer');
    expect(soundMocks.playCallSound).toHaveBeenCalledTimes(3);
  });

  it('remembers the latest 500 call transition events', () => {
    const state = createPermittedCallState(createVoiceCallClient());
    vi.spyOn(state, 'callTransitionSoundDecision').mockReturnValue('play');

    for (let index = 0; index <= 500; index++) {
      state.playTransitionSound(`E${index}`, 'join', 'R1', 'call-1', 'other', 'viewer');
    }
    soundMocks.playCallSound.mockClear();
    state.playTransitionSound('E500', 'join', 'R1', 'call-1', 'other', 'viewer');
    expect(soundMocks.playCallSound).not.toHaveBeenCalled();
    state.playTransitionSound('E0', 'join', 'R1', 'call-1', 'other', 'viewer');
    expect(soundMocks.playCallSound).toHaveBeenCalledOnce();
  });

  it('fails before recording join intent when encrypted calls are unsupported', async () => {
    vi.stubGlobal('RTCRtpScriptTransform', undefined);
    vi.stubGlobal('RTCRtpSender', class MockRTCRtpSender {});

    const client = createVoiceCallClient();

    const state = createPermittedCallState(client);

    await expect(state.join('wss://livekit.example.test', 'R1')).rejects.toThrow(
      VoiceCallJoinError
    );

    expect(client.joinCall).not.toHaveBeenCalled();
    expect(client.createCallToken).not.toHaveBeenCalled();
    expect(state.isInAnyCall).toBe(false);
    expect(soundMocks.playCallSound).not.toHaveBeenCalled();
  });

  it('explains when the server call participant limit is reached', () => {
    expect(getVoiceCallJoinErrorMessage(new ConnectError('full', Code.ResourceExhausted))).toBe(
      'This server has reached its call participant limit. Try again later.'
    );
  });

  it('maps signaling failures to an actionable join error message', () => {
    const error = new Error('could not establish signal connection: Abort handler called');

    expect(getVoiceCallJoinErrorMessage(error)).toBe(
      'Could not reach the voice server. Check your network and try again.'
    );
  });

  it('coalesces duplicate joins for the same room while connecting', async () => {
    const client = createVoiceCallClient();

    const state = createPermittedCallState(client);
    await Promise.all([
      state.join('wss://livekit.example.test', 'R1'),
      state.join('wss://livekit.example.test', 'R1')
    ]);

    expect(client.joinCall).toHaveBeenCalledTimes(1);
    expect(client.createCallToken).toHaveBeenCalledTimes(1);
    expect(calls.filter((call) => call === 'connect')).toHaveLength(1);
  });

  it('coalesces duplicate leave actions while the leave intent is in flight', async () => {
    const client = createVoiceCallClient();

    const state = createPermittedCallState(client);
    await state.join('wss://livekit.example.test', 'R1');
    soundMocks.playCallSound.mockClear();

    await Promise.all([state.leave(), state.leave()]);

    expect(client.joinCall).toHaveBeenCalledTimes(1);
    expect(client.leaveCall).toHaveBeenCalledTimes(1);
    expect(lastRoom?.disconnect).toHaveBeenCalledOnce();
    expect(state.isInAnyCall).toBe(false);
    expect(soundMocks.playCallSound).not.toHaveBeenCalled();
  });

  it('waits for the previous server to disconnect before joining another call', async () => {
    const first = createPermittedCallState(createVoiceCallClient());
    const nextAPI = createVoiceCallClient();
    const next = createPermittedCallState(nextAPI);
    await first.join('wss://livekit.example.test', 'R1');
    const disconnect = deferredVoid();
    const previousRoom = lastRoom!;
    previousRoom.disconnect.mockImplementation(() => disconnect.promise);

    const joining = next.join('wss://other.example.test', 'R2');
    await vi.waitFor(() => expect(previousRoom.disconnect).toHaveBeenCalled());
    expect(nextAPI.joinCall).not.toHaveBeenCalled();
    disconnect.resolve();
    await joining;

    expect(first.connected).toBe(false);
    expect(next.isInCall('R2')).toBe(true);
    await next.leave();
  });

  it('serializes three concurrent joins across servers', async () => {
    const first = createPermittedCallState(createVoiceCallClient());
    const second = createPermittedCallState(createVoiceCallClient());
    const third = createPermittedCallState(createVoiceCallClient());
    await Promise.all([
      first.join('wss://livekit.example.test', 'R1'),
      second.join('wss://livekit.example.test', 'R2'),
      third.join('wss://livekit.example.test', 'R3')
    ]);
    expect(first.connected).toBe(false);
    expect(second.connected).toBe(false);
    expect(third.isInCall('R3')).toBe(true);
    await third.leave();
  });

  it.each(['same server', 'another server'])(
    'keeps the active call when opening a Call room on the %s',
    async (server) => {
      const firstAPI = createVoiceCallClient();
      const first = createPermittedCallState(firstAPI);
      const otherAPI = createVoiceCallClient();
      const target = server === 'same server' ? first : createPermittedCallState(otherAPI);
      const targetURL =
        server === 'same server' ? 'wss://livekit.example.test' : 'wss://other.example.test';
      await first.join('wss://livekit.example.test', 'R1');

      await target.join(targetURL, 'R2', 'automatic');

      expect(first.isInCall('R1')).toBe(true);
      expect(firstAPI.leaveCall).not.toHaveBeenCalled();
      expect(firstAPI.joinCall).toHaveBeenCalledExactlyOnceWith('R1');
      expect(otherAPI.joinCall).not.toHaveBeenCalled();

      await target.join(targetURL, 'R2');

      expect(firstAPI.leaveCall).toHaveBeenCalledExactlyOnceWith('R1');
      expect(target.isInCall('R2')).toBe(true);
    }
  );

  it('auto-joins muted when free and keeps that call when another automatic join is queued', async () => {
    const first = createPermittedCallState(createVoiceCallClient());
    const nextAPI = createVoiceCallClient();
    const next = createPermittedCallState(nextAPI);

    await Promise.all([
      first.join('wss://livekit.example.test', 'R1', 'automatic'),
      next.join('wss://other.example.test', 'R2', 'automatic')
    ]);

    expect(first.isInCall('R1')).toBe(true);
    expect(first.isMuted).toBe(true);
    expect(lastRoom?.localParticipant.setMicrophoneEnabled).not.toHaveBeenCalled();
    expect(lastRoom?.localParticipant.setCameraEnabled).not.toHaveBeenCalled();
    expect(nextAPI.joinCall).not.toHaveBeenCalled();
  });

  it('honors an explicit switch queued after an automatic join to the same room', async () => {
    const first = createPermittedCallState(createVoiceCallClient());
    const next = createPermittedCallState(createVoiceCallClient());

    await Promise.all([
      first.join('wss://livekit.example.test', 'R1'),
      next.join('wss://other.example.test', 'R2', 'automatic'),
      next.join('wss://other.example.test', 'R2')
    ]);

    expect(first.isInCall('R1')).toBe(false);
    expect(next.isInCall('R2')).toBe(true);
    expect(next.isMuted).toBe(false);
  });

  it('continues queued joins after a failure', async () => {
    const first = createPermittedCallState(
      createVoiceCallClient({
        joinCall: vi.fn(async () => {
          throw new Error('join failed');
        })
      })
    );
    const next = createPermittedCallState(createVoiceCallClient());
    const failed = first.join('wss://livekit.example.test', 'R1');
    const joining = next.join('wss://livekit.example.test', 'R2');
    await expect(failed).rejects.toThrow('join failed');
    await joining;
    expect(first.connected).toBe(false);
    expect(next.isInCall('R2')).toBe(true);
    await next.leave();
  });

  it('serializes rapid room switches on the same server', async () => {
    const api = createVoiceCallClient();
    const state = createPermittedCallState(api);
    await Promise.all([
      state.join('wss://livekit.example.test', 'R1'),
      state.join('wss://livekit.example.test', 'R2'),
      state.join('wss://livekit.example.test', 'R3')
    ]);
    expect(vi.mocked(api.joinCall).mock.calls.map(([roomId]) => roomId)).toEqual([
      'R1',
      'R2',
      'R3'
    ]);
    expect(vi.mocked(api.leaveCall).mock.calls.map(([roomId]) => roomId)).toEqual(['R1', 'R2']);
    expect(state.isInCall('R3')).toBe(true);
    await state.leave();
  });

  it('records a compensating leave when LiveKit reports the failed connect as a disconnect', async () => {
    connectFailure = new Error('connect failed');
    disconnectBeforeConnectFailure = true;
    const client = createVoiceCallClient();

    const state = createPermittedCallState(client);

    await expect(state.join('wss://livekit.example.test', 'R1')).rejects.toThrow('connect failed');

    expect(client.leaveCall).toHaveBeenCalledWith('R1');
    expect(state.isInAnyCall).toBe(false);
    expect(state.connecting).toBe(false);
  });

  it('records a compensating leave when LiveKit connect fails after join intent', async () => {
    connectFailure = new Error('connect failed');
    const client = createVoiceCallClient();

    const state = createPermittedCallState(client);

    await expect(state.join('wss://livekit.example.test', 'R1')).rejects.toThrow('connect failed');

    expect(client.joinCall).toHaveBeenCalledTimes(1);
    expect(client.leaveCall).toHaveBeenCalledWith('R1');
    expect(state.isInAnyCall).toBe(false);
    expect(soundMocks.playCallSound).not.toHaveBeenCalled();
  });

  it('disconnects without recording leave when the backend ends the current call', async () => {
    const client = createVoiceCallClient();

    const state = createPermittedCallState(client);
    await state.join('wss://livekit.example.test', 'R1');
    soundMocks.playCallSound.mockClear();

    state.handleCallEndedEvent('R1', 'old-call');
    expect(lastRoom?.disconnect).not.toHaveBeenCalled();
    expect(state.isInAnyCall).toBe(true);
    expect(soundMocks.playCallSound).not.toHaveBeenCalled();

    state.handleCallEndedEvent('R1', 'call-1');

    expect(lastRoom?.disconnect).toHaveBeenCalledOnce();
    expect(client.joinCall).toHaveBeenCalledTimes(1);
    expect(client.leaveCall).not.toHaveBeenCalled();
    expect(state.isInAnyCall).toBe(false);
    expect(soundMocks.playCallSound).not.toHaveBeenCalled();
  });

  it('disconnects local media without recording leave when room access is revoked', async () => {
    const client = createVoiceCallClient();
    const state = createPermittedCallState(client);
    await state.join('wss://livekit.example.test', 'R1');
    soundMocks.playCallSound.mockClear();

    state.handleRoomAccessRevoked('R2');
    expect(state.isInAnyCall).toBe(true);

    state.handleRoomAccessRevoked('R1');

    expect(lastRoom?.disconnect).toHaveBeenCalledOnce();
    expect(client.leaveCall).not.toHaveBeenCalled();
    expect(state.isInAnyCall).toBe(false);
    expect(soundMocks.playCallSound).not.toHaveBeenCalled();
  });

  it('disconnects only for the current user participant leave event', async () => {
    const client = createVoiceCallClient();

    const state = createPermittedCallState(client);
    await state.join('wss://livekit.example.test', 'R1');
    soundMocks.playCallSound.mockClear();

    state.handleParticipantLeftEvent('R1', 'call-1', 'remote-user', 'local-user');
    expect(lastRoom?.disconnect).not.toHaveBeenCalled();
    expect(state.isInAnyCall).toBe(true);
    expect(soundMocks.playCallSound).not.toHaveBeenCalled();

    state.handleParticipantLeftEvent('R1', 'old-call', 'local-user', 'local-user');
    expect(lastRoom?.disconnect).not.toHaveBeenCalled();
    expect(state.isInAnyCall).toBe(true);
    expect(soundMocks.playCallSound).not.toHaveBeenCalled();

    state.handleParticipantLeftEvent('R1', 'call-1', 'local-user', 'local-user');
    expect(lastRoom?.disconnect).toHaveBeenCalledOnce();
    expect(client.joinCall).toHaveBeenCalledTimes(1);
    expect(client.leaveCall).not.toHaveBeenCalled();
    expect(state.isInAnyCall).toBe(false);
    expect(soundMocks.playCallSound).not.toHaveBeenCalled();
    expect(state.callTransitionSoundDecision('leave', 'R1', 'call-1', true)).toBe('play');
  });

  it('matches only the currently connected call', async () => {
    const client = createVoiceCallClient();
    const state = createPermittedCallState(client);
    await state.join('wss://livekit.example.test', 'R1');

    expect(state.matchesActiveCall('R1', 'call-1')).toBe(true);
    expect(state.matchesActiveCall('R1', 'old-call')).toBe(false);
    expect(state.matchesActiveCall('R2', 'call-1')).toBe(false);
    expect(state.matchesActiveCall('R1', null)).toBe(false);
  });

  it('toggles screen sharing with browser-tab audio through LiveKit', async () => {
    const client = createVoiceCallClient();
    const state = createPermittedCallState(client);
    await state.join('wss://livekit.example.test', 'R1');

    await state.toggleScreenShare();

    expect(lastRoom?.localParticipant.createScreenTracks).toHaveBeenCalledWith(
      EXPECTED_SCREEN_CAPTURE
    );
    expect(lastRoom?.localParticipant.publishTrack).toHaveBeenCalledWith(
      expect.objectContaining({ source: 'screen_share' }),
      EXPECTED_SCREEN_PUBLISH
    );
    expect(lastRoom?.localParticipant.publishTrack).toHaveBeenCalledWith(
      expect.objectContaining({ source: 'screen_share_audio' }),
      EXPECTED_SCREEN_PUBLISH
    );
    expect(state.isScreenShareEnabled).toBe(true);
    expect(state.participants[0]).toMatchObject({
      identity: 'local-user',
      isCameraEnabled: false,
      isScreenShareEnabled: true
    });
    expect(state.participants[0].videoTrack).toBeNull();
    expect(state.participants[0].screenShareTrack).toMatchObject({ source: 'screen_share' });

    await state.toggleScreenShare();

    expect(lastRoom?.localParticipant.setScreenShareEnabled).toHaveBeenCalledWith(false);
    expect(state.isScreenShareEnabled).toBe(false);
    expect(state.participants[0].screenShareTrack).toBeNull();
  });

  it('requests system audio without call playback when the browser supports it', async () => {
    vi.mocked(navigator.mediaDevices.getSupportedConstraints).mockReturnValue({
      restrictOwnAudio: true
    } as MediaTrackSupportedConstraints);
    screenShareVideoSettings = { displaySurface: 'monitor' };
    screenShareAudioSettings = { restrictOwnAudio: true };
    const state = createPermittedCallState(createVoiceCallClient());
    await state.join('wss://livekit.example.test', 'R1');

    await state.toggleScreenShare();

    expect(lastRoom?.localParticipant.createScreenTracks).toHaveBeenCalledWith({
      audio: { ...EXPECTED_SCREEN_CAPTURE.audio, restrictOwnAudio: true },
      systemAudio: 'include'
    });
    expect(calls).toContain('publishTrack:screen_share_audio');
  });

  it('drops screen audio that can contain call playback before publication', async () => {
    screenShareVideoSettings = { displaySurface: 'monitor' };
    screenShareAudioSettings = { restrictOwnAudio: false };
    const state = createPermittedCallState(createVoiceCallClient());
    await state.join('wss://livekit.example.test', 'R1');

    await state.toggleScreenShare();

    expect(calls).toContain('publishTrack:screen_share');
    expect(calls).not.toContain('publishTrack:screen_share_audio');
    expect(state.isScreenShareEnabled).toBe(true);
  });

  it('removes a partial browser screen share when publication fails', async () => {
    const state = createPermittedCallState(createVoiceCallClient());
    await state.join('wss://livekit.example.test', 'R1');
    lastRoom!.localParticipant.publishTrack.mockImplementationOnce(async (track) => {
      localTrackPublications.push({ isMuted: false, track });
    });
    lastRoom!.localParticipant.publishTrack.mockRejectedValueOnce(new Error('publish failed'));

    await state.toggleScreenShare();

    expect(localTrackPublications.map(({ track }) => track.source)).not.toContain('screen_share');
    expect(state.isScreenShareEnabled).toBe(false);
    expect(state.isInAnyCall).toBe(true);
  });

  it('publishes camera and one native screen share under the local participant', async () => {
    const session = {
      stop: vi.fn(async () => undefined),
      onEnded: null as ((error?: Error) => void) | null
    };
    gameCaptureMocks.start.mockResolvedValue(session);
    const state = createPermittedCallState(createVoiceCallClient());
    await state.join('wss://livekit.example.test', 'R1');

    await state.toggleCamera();
    await state.startNativeScreenShare('window:42', 'Moonring');

    expect(gameCaptureMocks.start).toHaveBeenCalledWith({
      sourceId: 'window:42',
      livekitUrl: 'wss://livekit.example.test',
      token: 'publisher-token',
      e2eeKey: 'shared-e2ee-key'
    });
    expect(state.isCameraEnabled).toBe(true);
    expect(state.isNativeScreenShareEnabled).toBe(true);
    expect(state.nativeScreenShareSourceName).toBe('Moonring');
    expect(state.participants[0]).toMatchObject({
      isCameraEnabled: true,
      isScreenShareEnabled: true
    });

    await state.toggleScreenShare();

    expect(session.stop).toHaveBeenCalledOnce();
    expect(state.isCameraEnabled).toBe(true);
    expect(state.isNativeScreenShareEnabled).toBe(false);
    expect(state.isScreenShareEnabled).toBe(false);
    expect(lastRoom?.localParticipant.setScreenShareEnabled).not.toHaveBeenCalled();
  });

  it('keeps native screen sharing active until the publisher acknowledges stop', async () => {
    const stopGate = deferredVoid();
    const session = {
      stop: vi.fn(() => stopGate.promise),
      onEnded: null as ((error?: Error) => void) | null
    };
    gameCaptureMocks.start.mockResolvedValue(session);
    const state = createPermittedCallState(createVoiceCallClient());
    await state.join('wss://livekit.example.test', 'R1');
    await state.startNativeScreenShare('window:42', 'Moonring');

    const stopping = state.stopNativeScreenShare();
    await flushPromises();

    expect(session.stop).toHaveBeenCalledOnce();
    expect(state.isNativeScreenSharePending).toBe(true);
    expect(state.isNativeScreenShareEnabled).toBe(true);

    stopGate.resolve();
    await stopping;

    expect(state.isNativeScreenSharePending).toBe(false);
    expect(state.isNativeScreenShareEnabled).toBe(false);
    expect(state.isScreenShareEnabled).toBe(false);
  });

  it('coalesces repeated unified-control stops without starting a browser share', async () => {
    const stopGate = deferredVoid();
    const session = {
      stop: vi.fn(() => stopGate.promise),
      onEnded: null as ((error?: Error) => void) | null
    };
    gameCaptureMocks.start.mockResolvedValue(session);
    const state = createPermittedCallState(createVoiceCallClient());
    await state.join('wss://livekit.example.test', 'R1');
    await state.startNativeScreenShare('window:42', 'Moonring');

    const firstStop = state.toggleScreenShare();
    const repeatedStop = state.toggleScreenShare();
    await flushPromises();
    stopGate.resolve();
    await Promise.all([firstStop, repeatedStop]);

    expect(session.stop).toHaveBeenCalledOnce();
    expect(lastRoom?.localParticipant.setScreenShareEnabled).not.toHaveBeenCalled();
    expect(state.isScreenShareEnabled).toBe(false);
  });

  it('waits for a starting native publisher to stop before joining another server', async () => {
    const startGate = deferredVoid();
    const stopGate = deferredVoid();
    const session = {
      stop: vi.fn(() => stopGate.promise),
      onEnded: null as ((error?: Error) => void) | null
    };
    gameCaptureMocks.start.mockImplementation(async () => {
      await startGate.promise;
      return session;
    });
    const first = createPermittedCallState(createVoiceCallClient());
    const nextAPI = createVoiceCallClient();
    const next = createPermittedCallState(nextAPI);
    await first.join('wss://livekit.example.test', 'R1');
    const starting = first.startNativeScreenShare('window:42', 'Test window');
    await vi.waitFor(() => expect(gameCaptureMocks.start).toHaveBeenCalled());
    const joining = next.join('wss://other.example.test', 'R2');
    startGate.resolve();
    await starting;
    await vi.waitFor(() => expect(session.stop).toHaveBeenCalled());
    try {
      expect(nextAPI.joinCall).not.toHaveBeenCalled();
    } finally {
      stopGate.resolve();
      await joining;
    }
    expect(next.isInCall('R2')).toBe(true);
  });

  it('replaces an existing browser screen share when native capture starts', async () => {
    const session = {
      stop: vi.fn(async () => undefined),
      onEnded: null as ((error?: Error) => void) | null
    };
    gameCaptureMocks.start.mockResolvedValue(session);
    const state = createPermittedCallState(createVoiceCallClient());
    await state.join('wss://livekit.example.test', 'R1');
    await state.toggleScreenShare();

    await state.startNativeScreenShare('window:42', 'Moonring');

    expect(lastRoom?.localParticipant.setScreenShareEnabled).toHaveBeenLastCalledWith(false);
    expect(
      localTrackPublications.filter((publication) => publication.track.source === 'screen_share')
    ).toHaveLength(0);
    expect(state.isNativeScreenShareEnabled).toBe(true);
  });

  it('preserves an existing browser screen share when publisher credentials fail', async () => {
    const state = createPermittedCallState(
      createVoiceCallClient({
        createGameSharePublisherToken: vi.fn(async () => {
          throw new Error('credential request failed');
        })
      })
    );
    await state.join('wss://livekit.example.test', 'R1');
    await state.toggleScreenShare();

    await expect(state.startNativeScreenShare('window:42', 'Moonring')).rejects.toThrow(
      'credential request failed'
    );

    expect(gameCaptureMocks.start).not.toHaveBeenCalled();
    expect(lastRoom?.localParticipant.setScreenShareEnabled).not.toHaveBeenCalledWith(false);
    expect(
      localTrackPublications.filter((publication) => publication.track.source === 'screen_share')
    ).toHaveLength(1);
    expect(state.isScreenShareEnabled).toBe(true);
    expect(state.isNativeScreenShareEnabled).toBe(false);
  });

  it('preserves an existing browser screen share when native publisher startup fails', async () => {
    gameCaptureMocks.start.mockRejectedValue(new Error('helper startup failed'));
    const state = createPermittedCallState(createVoiceCallClient());
    await state.join('wss://livekit.example.test', 'R1');
    await state.toggleScreenShare();

    await expect(state.startNativeScreenShare('window:42', 'Moonring')).rejects.toThrow(
      'helper startup failed'
    );

    expect(lastRoom?.localParticipant.setScreenShareEnabled).not.toHaveBeenCalledWith(false);
    expect(
      localTrackPublications.filter((publication) => publication.track.source === 'screen_share')
    ).toHaveLength(1);
    expect(state.isScreenShareEnabled).toBe(true);
    expect(state.isNativeScreenShareEnabled).toBe(false);
  });

  it('stops a started native publisher when browser share replacement fails', async () => {
    const session = {
      stop: vi.fn(async () => undefined),
      onEnded: null as ((error?: Error) => void) | null
    };
    gameCaptureMocks.start.mockResolvedValue(session);
    const state = createPermittedCallState(createVoiceCallClient());
    await state.join('wss://livekit.example.test', 'R1');
    await state.toggleScreenShare();
    screenShareFailure = new Error('browser unpublish failed');

    await expect(state.startNativeScreenShare('window:42', 'Moonring')).rejects.toThrow(
      'browser unpublish failed'
    );

    expect(session.stop).toHaveBeenCalledOnce();
    expect(
      localTrackPublications.filter((publication) => publication.track.source === 'screen_share')
    ).toHaveLength(1);
    expect(state.isScreenShareEnabled).toBe(true);
    expect(state.isNativeScreenShareEnabled).toBe(false);
  });

  it('does not activate a native publisher that ends while browser unpublish is pending', async () => {
    const session = {
      stop: vi.fn(async () => undefined),
      onEnded: null as ((error?: Error) => void) | null
    };
    gameCaptureMocks.start.mockResolvedValue(session);
    const state = createPermittedCallState(createVoiceCallClient());
    await state.join('wss://livekit.example.test', 'R1');
    await state.toggleScreenShare();
    screenShareGate = deferredVoid();

    const starting = state.startNativeScreenShare('window:42', 'Moonring');
    await expect.poll(() => session.onEnded).not.toBeNull();
    session.onEnded?.(new Error('native publisher ended'));
    screenShareGate.resolve();

    await expect(starting).rejects.toThrow('native publisher ended');
    expect(state.isNativeScreenShareEnabled).toBe(false);
    expect(state.isScreenShareEnabled).toBe(false);
    expect(state.nativeScreenShareSourceName).toBeNull();
  });

  it('keeps native capture when browser unpublish removes its track before rejecting', async () => {
    const session = {
      stop: vi.fn(async () => undefined),
      onEnded: null as ((error?: Error) => void) | null
    };
    gameCaptureMocks.start.mockResolvedValue(session);
    const state = createPermittedCallState(createVoiceCallClient());
    await state.join('wss://livekit.example.test', 'R1');
    await state.toggleScreenShare();
    screenShareFailureAfterUpdate = new Error('late browser unpublish failure');

    await state.startNativeScreenShare('window:42', 'Moonring');

    expect(session.stop).not.toHaveBeenCalled();
    expect(
      localTrackPublications.filter((publication) => publication.track.source === 'screen_share')
    ).toHaveLength(0);
    expect(state.isNativeScreenShareEnabled).toBe(true);
    expect(state.isScreenShareEnabled).toBe(true);
    expect(state.nativeScreenShareSourceName).toBe('Moonring');
  });

  it('mutes on release even when the hold started unmuted and allows normal unmute', async () => {
    const state = createPermittedCallState(createVoiceCallClient());
    await state.join('wss://livekit.example.test', 'R1');
    const microphone = lastRoom!.localParticipant.setMicrophoneEnabled;
    microphone.mockClear();
    await state.setPushToTalkHeld(true);
    await state.setPushToTalkHeld(true);
    expect(microphone).not.toHaveBeenCalled();
    await state.setPushToTalkHeld(false);
    expect(state.isMuted).toBe(true);
    await state.toggleMute();
    await state.setPushToTalkHeld(false);
    expect(state.isMuted).toBe(false);
    expect(microphone.mock.calls).toEqual([[false], [true]]);
  });

  it('disconnects the call when push-to-talk release cannot mute the microphone', async () => {
    const client = createVoiceCallClient();
    const state = createPermittedCallState(client);
    await state.join('wss://livekit.example.test', 'R1');
    await state.setPushToTalkHeld(true);
    const room = lastRoom!;
    room.localParticipant.setMicrophoneEnabled.mockRejectedValueOnce(new Error('mute failed'));
    await state.setPushToTalkHeld(false);
    expect(room.disconnect).toHaveBeenCalled();
    expect(state.connected).toBe(false);
    expect(client.leaveCall).toHaveBeenCalledWith('R1');
  });

  it('keeps the call when an ordinary unmute supersedes a failed release', async () => {
    const state = createPermittedCallState(createVoiceCallClient());
    await state.join('wss://livekit.example.test', 'R1');
    await state.setPushToTalkHeld(true);
    const room = lastRoom!;
    room.localParticipant.setMicrophoneEnabled.mockRejectedValueOnce(new Error('mute failed'));
    const release = state.setPushToTalkHeld(false);
    await Promise.all([release, state.toggleMute()]);
    expect(room.disconnect).not.toHaveBeenCalled();
    expect(state.isMuted).toBe(false);
  });

  it('applies a release that arrives while the microphone is starting', async () => {
    const state = createPermittedCallState(createVoiceCallClient());
    await state.join('wss://livekit.example.test', 'R1');
    await state.toggleMute();
    microphoneGate = deferredVoid();
    const press = state.setPushToTalkHeld(true);
    const release = state.setPushToTalkHeld(false);
    microphoneGate.resolve();
    await Promise.all([press, release]);
    expect(state.isMuted).toBe(true);
    expect(lastRoom!.localParticipant.setMicrophoneEnabled).toHaveBeenLastCalledWith(false);
  });

  it('honours an ordinary unmute while release is still muting', async () => {
    const state = createPermittedCallState(createVoiceCallClient());
    await state.join('wss://livekit.example.test', 'R1');
    await state.setPushToTalkHeld(true);
    microphoneGate = deferredVoid();
    const release = state.setPushToTalkHeld(false);
    const continuous = state.toggleMute();
    microphoneGate.resolve();
    await Promise.all([release, continuous]);
    expect(state.isMuted).toBe(false);
  });

  it('keeps microphone pending until LiveKit applies the toggle', async () => {
    const client = createVoiceCallClient();
    const state = createPermittedCallState(client);
    await state.join('wss://livekit.example.test', 'R1');
    microphoneGate = deferredVoid();

    const toggle = state.toggleMute();
    await flushPromises();

    expect(state.isMicrophonePending).toBe(true);
    expect(state.isMuted).toBe(false);
    expect(lastRoom?.localParticipant.setMicrophoneEnabled).toHaveBeenLastCalledWith(false);

    microphoneGate.resolve();
    await toggle;

    expect(state.isMicrophonePending).toBe(false);
    expect(state.isMuted).toBe(true);
  });

  it('blocks previews on other servers while a call starts and uses the camera', async () => {
    const active = createPermittedCallState(createVoiceCallClient());
    const other = createPermittedCallState(createVoiceCallClient());
    await active.join('wss://livekit.example.test', 'R1');
    try {
      expect(other.callCameraBusy).toBe(false);
      const enabling = active.toggleCamera();
      expect(other.callCameraBusy).toBe(true);
      await enabling;
      expect(active.isCameraEnabled).toBe(true);
      expect(other.callCameraBusy).toBe(true);
      await active.toggleCamera();
      expect(other.callCameraBusy).toBe(false);
    } finally {
      await active.leave();
    }
  });

  it('keeps camera pending until LiveKit applies the toggle', async () => {
    const client = createVoiceCallClient();
    const state = createPermittedCallState(client);
    await state.join('wss://livekit.example.test', 'R1');
    cameraGate = deferredVoid();

    const toggle = state.toggleCamera();
    await vi.waitFor(() =>
      expect(lastRoom?.localParticipant.setCameraEnabled).toHaveBeenLastCalledWith(true)
    );
    expect(state.isCameraPending).toBe(true);
    expect(state.isCameraEnabled).toBe(false);

    cameraGate.resolve();
    await toggle;

    expect(state.isCameraPending).toBe(false);
    expect(state.isCameraEnabled).toBe(true);
  });

  it('refreshes devices without camera permission until camera is explicitly enabled', async () => {
    const client = createVoiceCallClient();
    const state = createPermittedCallState(client);
    await state.join('wss://livekit.example.test', 'R1');
    vi.mocked(Room.getLocalDevices).mockClear();

    await state.refreshDevices();
    roomEventHandlers.get('MediaDevicesChanged')?.();
    await flushPromises();

    expect(Room.getLocalDevices).toHaveBeenCalledWith('videoinput', false);
    expect(Room.getLocalDevices).not.toHaveBeenCalledWith('videoinput', true);

    vi.mocked(Room.getLocalDevices).mockClear();
    await state.toggleCamera();

    expect(lastRoom?.localParticipant.setCameraEnabled).toHaveBeenCalledWith(true);
    expect(Room.getLocalDevices).toHaveBeenCalledWith('videoinput', true);
  });

  it('keeps screen share pending until LiveKit applies the toggle', async () => {
    const client = createVoiceCallClient();
    const state = createPermittedCallState(client);
    await state.join('wss://livekit.example.test', 'R1');
    screenShareGate = deferredVoid();

    const toggle = state.toggleScreenShare();
    await flushPromises();

    expect(state.isScreenSharePending).toBe(true);
    expect(state.isScreenShareEnabled).toBe(false);
    expect(lastRoom?.localParticipant.createScreenTracks).toHaveBeenCalledWith(
      EXPECTED_SCREEN_CAPTURE
    );

    screenShareGate.resolve();
    await toggle;

    expect(state.isScreenSharePending).toBe(false);
    expect(state.isScreenShareEnabled).toBe(true);
  });

  it.each(['NotAllowedError', 'PermissionDeniedError'])(
    'silently handles a dismissed screen picker (%s) and permits retry',
    async (name) => {
      const state = createPermittedCallState(createVoiceCallClient());
      await state.join('wss://livekit.example.test', 'R1');
      toastMocks.error.mockClear();
      screenShareFailure = Object.assign(new Error('Permission denied'), { name });

      await state.toggleScreenShare();

      expect(state.isScreenSharePending).toBe(false);
      expect(state.isScreenShareEnabled).toBe(false);
      expect(state.isInAnyCall).toBe(true);
      expect(toastMocks.error).not.toHaveBeenCalled();

      screenShareFailure = null;
      await state.toggleScreenShare();

      expect(state.isScreenShareEnabled).toBe(true);
      expect(state.isScreenSharePending).toBe(false);
      expect(toastMocks.error).not.toHaveBeenCalled();
    }
  );

  it('keeps the call connected when screen capture fails', async () => {
    const client = createVoiceCallClient();
    const state = createPermittedCallState(client);
    await state.join('wss://livekit.example.test', 'R1');
    screenShareFailure = new Error('permission denied');

    await state.toggleScreenShare();

    expect(lastRoom?.localParticipant.createScreenTracks).toHaveBeenCalledWith(
      EXPECTED_SCREEN_CAPTURE
    );
    expect(state.isScreenShareEnabled).toBe(false);
    expect(state.isInAnyCall).toBe(true);
    expect(state.roomId).toBe('R1');
    expect(toastMocks.error).toHaveBeenCalledWith('Screen sharing was cancelled or blocked.');
    expect(toastMocks.error).toHaveBeenCalledOnce();
  });

  it('reports permission failures when enabling media devices', async () => {
    const client = createVoiceCallClient();
    const state = createPermittedCallState(client);
    await state.join('wss://livekit.example.test', 'R1');
    toastMocks.error.mockClear();

    microphoneFailure = Object.assign(new Error('Permission denied'), {
      name: 'NotAllowedError'
    });
    await state.toggleMute();
    expect(state.isMuted).toBe(true);
    expect(toastMocks.error).not.toHaveBeenCalled();

    await state.toggleMute();
    expect(state.isMuted).toBe(true);
    expect(toastMocks.error).toHaveBeenCalledWith(
      'Microphone access was denied. Check your browser permissions and try again.'
    );
    expect(toastMocks.error).toHaveBeenCalledOnce();

    cameraFailure = Object.assign(new Error('Device unavailable'), {
      name: 'NotReadableError'
    });
    toastMocks.error.mockClear();
    await state.toggleCamera();
    expect(state.isCameraEnabled).toBe(false);
    expect(toastMocks.error).toHaveBeenCalledWith('Your camera is already in use by another app.');
    expect(toastMocks.error).toHaveBeenCalledOnce();
  });

  it('reports LiveKit media device errors without disconnecting', async () => {
    const client = createVoiceCallClient();
    const state = createPermittedCallState(client);
    await state.join('wss://livekit.example.test', 'R1');
    toastMocks.error.mockClear();

    roomEventHandlers.get('MediaDevicesError')?.();

    expect(toastMocks.error).toHaveBeenCalledWith('Could not access a media device.');
    expect(toastMocks.error).toHaveBeenCalledOnce();
    expect(state.isInAnyCall).toBe(true);
  });

  it('keeps selected devices unchanged when device switching fails', async () => {
    const client = createVoiceCallClient();
    const state = createPermittedCallState(client);
    await state.join('wss://livekit.example.test', 'R1');
    toastMocks.error.mockClear();
    switchActiveDeviceFailure = Object.assign(new Error('device not found'), {
      name: 'NotFoundError'
    });

    await state.setAudioDevice('missing-mic');
    await state.setAudioOutputDevice('missing-speaker');
    await state.setVideoDevice('missing-camera');

    expect(state.selectedDeviceId).toBe('audio-input-1');
    expect(state.selectedOutputDeviceId).toBe('audio-output-1');
    expect(state.selectedVideoDeviceId).toBe('video-input-1');
    expect(toastMocks.error).toHaveBeenCalledWith(
      'No microphone was found. Choose another input device and try again.'
    );
    expect(toastMocks.error).toHaveBeenCalledWith(
      'Could not switch speakers. This browser or device may not support speaker selection.'
    );
    expect(toastMocks.error).toHaveBeenCalledWith(
      'No camera was found. Choose another camera and try again.'
    );
    expect(toastMocks.error).toHaveBeenCalledTimes(3);
    expect(toastMocks.error).not.toHaveBeenCalledWith('Could not access a media device.');
  });

  it('maps media device failures to specific user-facing messages', () => {
    expect(
      getVoiceCallMediaDeviceErrorMessage(
        'screen',
        Object.assign(new Error('permission denied'), { name: 'NotAllowedError' }),
        'enable'
      )
    ).toBe('Screen sharing was cancelled or blocked.');
    expect(
      getVoiceCallMediaDeviceErrorMessage(
        'microphone',
        Object.assign(new Error('already in use'), { name: 'NotReadableError' }),
        'join'
      )
    ).toBe('Your microphone is already in use by another app. You joined muted.');
  });

  it('keeps camera and screen-share tracks separate', async () => {
    const client = createVoiceCallClient();
    const state = createPermittedCallState(client);
    await state.join('wss://livekit.example.test', 'R1');

    await state.toggleCamera();
    const cameraTrack = localTrackPublications.find((pub) => pub.track.source === 'camera')!.track;
    await state.toggleScreenShare();
    const screenShareTrack = localTrackPublications.find(
      (pub) => pub.track.source === 'screen_share'
    )!.track;

    expect(state.participants[0]).toMatchObject({
      isCameraEnabled: true,
      isScreenShareEnabled: true
    });
    expect(state.participants[0].videoTrack).toMatchObject(cameraTrack);
    expect(state.participants[0].screenShareTrack).toMatchObject(screenShareTrack);
    expect(cameraTrack).not.toBe(screenShareTrack);
  });

  it('clears screen-share state on leave', async () => {
    const endVideo = vi.mocked(callPictureInPicture.endCallVideo).mockClear();
    const client = createVoiceCallClient();
    const state = createPermittedCallState(client);
    await state.join('wss://livekit.example.test', 'R1');
    await state.toggleScreenShare();

    const track = state.participants[0].screenShareTrack;

    await state.leave();

    expect(state.isScreenShareEnabled).toBe(false);
    expect(state.participants).toEqual([]);
    expect(endVideo).toHaveBeenCalledWith(track);
  });

  it('updates screen-share state when LiveKit reports local unpublish', async () => {
    const endVideo = vi.mocked(callPictureInPicture.endCallVideo).mockClear();
    const client = createVoiceCallClient();
    const state = createPermittedCallState(client);
    await state.join('wss://livekit.example.test', 'R1');
    await state.toggleScreenShare();
    expect(state.isScreenShareEnabled).toBe(true);

    const track = state.participants[0].screenShareTrack;

    localTrackPublications = [];
    roomEventHandlers.get('LocalTrackUnpublished')?.();

    expect(state.isScreenShareEnabled).toBe(false);
    expect(state.participants[0].screenShareTrack).toBeNull();
    expect(endVideo).toHaveBeenCalledWith(track);
  });

  it('attaches and detaches subscribed screen-share audio', async () => {
    const setVolume = vi.fn();
    mockRemoteParticipants.set('remote-user', {
      identity: 'remote-user',
      name: 'Remote User',
      metadata: '',
      connectionQuality: 'good',
      isSpeaking: false,
      audioLevel: 0,
      setVolume,
      trackPublications: new Map(),
      getTrackPublications: vi.fn(() => [{ isMuted: false, track: { source: 'microphone' } }])
    });
    const client = createVoiceCallClient();
    const state = createPermittedCallState(client);
    await state.join('wss://livekit.example.test', 'R1');
    state.toggleParticipantLocalMute('remote-user');
    setVolume.mockClear();
    const screenShareAudio = {
      kind: 'audio',
      source: 'screen_share_audio',
      attach: vi.fn(),
      detach: vi.fn()
    };

    roomEventHandlers.get('TrackSubscribed')?.(
      screenShareAudio,
      {},
      mockRemoteParticipants.get('remote-user')
    );

    expect(screenShareAudio.attach).toHaveBeenCalledOnce();
    expect(setVolume).toHaveBeenCalledWith(0, 'microphone');
    expect(setVolume).toHaveBeenCalledWith(0, 'screen_share_audio');

    roomEventHandlers.get('TrackUnsubscribed')?.(screenShareAudio, {});

    expect(screenShareAudio.detach).toHaveBeenCalledOnce();
  });

  it('uses SDK speaker selection and preserves the previous choice on failure', async () => {
    const state = createPermittedCallState(createVoiceCallClient());
    await state.join('wss://livekit.example.test', 'R1');
    const previous = state.selectedOutputDeviceId;
    switchActiveDeviceFailure = new DOMException('Unavailable', 'NotFoundError');
    await state.setAudioOutputDevice('missing');
    expect(lastRoom!.switchActiveDevice).toHaveBeenCalledWith('audiooutput', 'missing');
    expect(state.selectedOutputDeviceId).toBe(previous);
    expect(toastMocks.error).toHaveBeenCalled();
    await state.leave();
  });

  it('keeps basic playback and saved boost when Web Audio is unavailable', async () => {
    vi.stubGlobal(
      'AudioContext',
      class {
        constructor() {
          throw new Error('Unavailable');
        }
      }
    );
    const state = createPermittedCallState(createVoiceCallClient());
    await state.join('wss://livekit.example.test', 'R1');
    const setVolume = vi.fn();
    mockRemoteParticipants.set('remote-user', {
      identity: 'remote-user',
      setVolume,
      trackPublications: new Map()
    } as never);
    state.setParticipantVolume('remote-user', 'voiceVolume', 200);
    expect(state.audioBoostAvailable).toBe(false);
    expect(lastRoomOptions?.webAudioMix).toBe(false);
    expect(state.getParticipantAudio('remote-user').voiceVolume).toBe(200);
    expect(setVolume).toHaveBeenCalledWith(1, 'microphone');
    state.setParticipantVolume('remote-user', 'voiceVolume', 0);
    expect(setVolume).toHaveBeenCalledWith(0, 'microphone');
    await state.leave();
  });

  it('restores native voice and stream levels across mute, subscriptions, reconnects, and calls', async () => {
    const setVolume = vi.fn();
    const voiceEnabled = vi.fn();
    const streamEnabled = vi.fn();
    const videoEnabled = vi.fn();
    const participant = {
      identity: 'remote-user',
      name: 'Remote User',
      metadata: '',
      connectionQuality: 'good',
      isSpeaking: false,
      audioLevel: 0,
      setVolume,
      trackPublications: new Map([
        ['mic', { source: 'microphone', setEnabled: voiceEnabled }],
        ['stream', { source: 'screen_share_audio', setEnabled: streamEnabled }],
        ['camera', { source: 'camera', setEnabled: videoEnabled }]
      ]),
      getTrackPublications: vi.fn(() => [])
    };
    mockRemoteParticipants.set('remote-user', participant);
    const preferences = new CallPreferencesState('participant-volumes');
    preferences.setParticipantVolume('remote-user', 'voiceVolume', 175);
    preferences.setParticipantVolume('remote-user', 'streamVolume', 40);
    const state = new VoiceCallState(
      createVoiceCallClient(),
      () => ({ start: true, join: true, voice: true, camera: true, screenshare: true }),
      preferences
    );
    await state.join('wss://livekit.example.test', 'R1');
    expect(lastRoomOptions?.webAudioMix).toBe(false);
    expect(voiceEnabled).toHaveBeenLastCalledWith(true);
    expect(streamEnabled).toHaveBeenLastCalledWith(true);
    expect(videoEnabled).not.toHaveBeenCalled();
    expect(setVolume).toHaveBeenCalledWith(participantVolumeGain(175, false), 'microphone');
    expect(setVolume).toHaveBeenCalledWith(participantVolumeGain(40), 'screen_share_audio');
    state.toggleParticipantLocalMute('remote-user');
    expect(setVolume).toHaveBeenCalledWith(0, 'microphone');
    expect(voiceEnabled).toHaveBeenLastCalledWith(false);
    expect(streamEnabled).toHaveBeenLastCalledWith(false);
    state.setParticipantVolume('remote-user', 'voiceVolume', 150);
    expect(setVolume).toHaveBeenLastCalledWith(0, 'screen_share_audio');
    state.toggleParticipantLocalMute('remote-user');
    expect(setVolume).toHaveBeenCalledWith(participantVolumeGain(150, false), 'microphone');
    expect(voiceEnabled).toHaveBeenLastCalledWith(true);
    expect(streamEnabled).toHaveBeenLastCalledWith(true);
    state.setParticipantVolume('remote-user', 'voiceVolume', 0);
    expect(voiceEnabled).toHaveBeenLastCalledWith(false);
    expect(streamEnabled).toHaveBeenLastCalledWith(true);
    state.setParticipantVolume('remote-user', 'voiceVolume', 150);
    const companionVolume = vi.fn();
    const companion = {
      ...participant,
      identity: 'publisher',
      metadata: JSON.stringify({ ownerIdentity: 'remote-user' }),
      setVolume: companionVolume
    };
    mockRemoteParticipants.set('publisher', companion);
    roomEventHandlers.get('TrackSubscribed')?.({ kind: 'audio', attach: vi.fn() }, {}, companion);
    expect(companionVolume).toHaveBeenCalledWith(participantVolumeGain(40), 'screen_share_audio');
    setVolume.mockClear();
    roomEventHandlers.get('Reconnected')?.();
    expect(setVolume).toHaveBeenCalledWith(participantVolumeGain(150, false), 'microphone');
    await state.leave();
    await state.join('wss://livekit.example.test', 'R2');
    expect(state.getParticipantAudio('remote-user')).toEqual({
      voiceVolume: 150,
      streamVolume: 40
    });
    state.resetParticipantAudio('remote-user');
    expect(setVolume).toHaveBeenCalledWith(1, 'microphone');
    expect(companionVolume).toHaveBeenCalledWith(1, 'screen_share_audio');
    await state.leave();
  });

  it('locally mutes and unmutes remote participant audio for the current session only', async () => {
    const setVolume = vi.fn();
    mockRemoteParticipants.set('remote-user', {
      identity: 'remote-user',
      name: 'Remote User',
      metadata: '',
      connectionQuality: 'good',
      isSpeaking: false,
      audioLevel: 0,
      setVolume,
      trackPublications: new Map(),
      getTrackPublications: vi.fn(() => [{ isMuted: false, track: { source: 'microphone' } }])
    });
    const client = createVoiceCallClient();
    const state = createPermittedCallState(client);

    await state.join('wss://livekit.example.test', 'R1');
    setVolume.mockClear();

    state.toggleParticipantLocalMute('remote-user');

    expect(state.isParticipantLocallyMuted('remote-user')).toBe(true);
    expect(setVolume).toHaveBeenCalledWith(0, 'microphone');
    expect(setVolume).toHaveBeenCalledWith(0, 'screen_share_audio');
    expect(state.participants.find((p) => p.identity === 'remote-user')).toMatchObject({
      isLocallyMuted: true
    });

    state.toggleParticipantLocalMute('remote-user');

    expect(state.isParticipantLocallyMuted('remote-user')).toBe(false);
    expect(setVolume).toHaveBeenCalledWith(1, 'microphone');
    expect(setVolume).toHaveBeenCalledWith(1, 'screen_share_audio');

    state.toggleParticipantLocalMute('local-user');
    expect(state.isParticipantLocallyMuted('local-user')).toBe(false);

    state.toggleParticipantLocalMute('remote-user');
    expect(state.isParticipantLocallyMuted('remote-user')).toBe(true);

    await state.leave();

    expect(state.isParticipantLocallyMuted('remote-user')).toBe(false);
    expect(state.locallyMutedParticipantIds).toEqual({});
  });

  it('preserves bot identity from LiveKit participant metadata', async () => {
    mockRemoteParticipants.set('automation-bot', {
      identity: 'automation-bot',
      name: 'Automation Bot',
      metadata: `{"login":"automation_bot","isBot":true}`,
      connectionQuality: 'good',
      isSpeaking: false,
      audioLevel: 0,
      setVolume: vi.fn(),
      trackPublications: new Map(),
      getTrackPublications: vi.fn(() => [])
    });
    const state = createPermittedCallState(createVoiceCallClient());

    await state.join('wss://livekit.example.test', 'R1');

    expect(
      state.participants.find((participant) => participant.identity === 'automation-bot')
    ).toMatchObject({ login: 'automation_bot', isBot: true });
  });

  it('shows decoded activity and silence even while server speaker levels are stale', async () => {
    let level = 0.2;
    const sourceContext = new NativeAudioContext();
    const mediaStreamTrack = sourceContext
      .createMediaStreamDestination()
      .stream.getAudioTracks()[0];
    const capture = sourceContext.createMediaStreamDestination().stream;
    const processed = sourceContext.createMediaStreamDestination().stream;
    const analysedTracks: MediaStreamTrack[] = [];
    mockMicrophonePublication = {
      audioTrack: {
        getProcessor: vi.fn(),
        setProcessor: vi.fn(),
        mediaStream: capture,
        mediaStreamTrack: processed.getAudioTracks()[0]
      }
    };
    vi.stubGlobal(
      'AudioContext',
      class {
        state = 'running';
        resume = vi.fn().mockResolvedValue(undefined);
        close = vi.fn().mockResolvedValue(undefined);
        createMediaStreamSource = (stream: MediaStream) => {
          analysedTracks.push(stream.getAudioTracks()[0]);
          return { connect: vi.fn(), disconnect: vi.fn() };
        };
        createAnalyser = () => ({
          fftSize: 1024,
          getFloatTimeDomainData: (samples: Float32Array) => samples.fill(level),
          disconnect: vi.fn()
        });
      }
    );
    const audioTrack = {
      source: 'microphone',
      mediaStream: processed,
      mediaStreamTrack
    };
    const publication = { source: 'microphone', isMuted: false, track: audioTrack, audioTrack };
    const remote = {
      identity: 'meter-user',
      name: 'Remote',
      metadata: '{}',
      connectionQuality: 'good',
      isSpeaking: false,
      audioLevel: 0,
      setVolume: vi.fn(),
      trackPublications: new Map(),
      getTrackPublications: () => [publication]
    };
    mockRemoteParticipants.set(remote.identity, remote);
    const state = createPermittedCallState(createVoiceCallClient());
    try {
      await state.join('wss://livekit.example.test', 'R1');
      await expect.poll(() => state.getAudioLevel(remote.identity).audioLevel).toBeCloseTo(0.2);
      expect(analysedTracks).toContain(capture.getAudioTracks()[0]);
      expect(analysedTracks).toContain(mediaStreamTrack);
      expect(analysedTracks).not.toContain(processed.getAudioTracks()[0]);
      level = 0;
      remote.audioLevel = 0.9;
      await expect.poll(() => state.getAudioLevel(remote.identity).audioLevel).toBe(0);
      level = 0.2;
      state.toggleParticipantLocalMute(remote.identity);
      await expect.poll(() => state.getAudioLevel(remote.identity).audioLevel).toBe(0.9);
      state.toggleParticipantLocalMute(remote.identity);
      await expect.poll(() => state.getAudioLevel(remote.identity).audioLevel).toBeCloseTo(0.2);
      state.setParticipantVolume(remote.identity, 'voiceVolume', 0);
      await expect.poll(() => state.getAudioLevel(remote.identity).audioLevel).toBe(0.9);
      state.setParticipantVolume(remote.identity, 'voiceVolume', 100);
      publication.isMuted = true;
      await expect.poll(() => state.getAudioLevel(remote.identity).audioLevel).toBe(0);
      publication.isMuted = false;
      document.dispatchEvent(new Event('visibilitychange'));
      await expect.poll(() => state.getAudioLevel(remote.identity).audioLevel).toBeCloseTo(0.2);
      mockRemoteParticipants.delete(remote.identity);
      await expect.poll(() => state.getAudioLevel(remote.identity).audioLevel).toBe(0);
      mockRemoteParticipants.set(remote.identity, remote);
      await expect.poll(() => state.getAudioLevel(remote.identity).audioLevel).toBeCloseTo(0.2);
      vi.spyOn(document, 'hidden', 'get').mockReturnValue(true);
      document.dispatchEvent(new Event('visibilitychange'));
      expect(state.getAudioLevel(remote.identity).audioLevel).toBe(0);
    } finally {
      await state.leave();
      mediaStreamTrack.stop();
      capture.getTracks().forEach((track) => track.stop());
      processed.getTracks().forEach((track) => track.stop());
      await sourceContext.close();
      vi.restoreAllMocks();
    }
    expect(state.getAudioLevel(remote.identity).audioLevel).toBe(0);
  });

  it('uses SDK remote activity as a fallback when local measurement is unavailable', async () => {
    const remote = {
      identity: 'remote-user',
      name: 'Remote',
      metadata: '{}',
      connectionQuality: 'good',
      isSpeaking: true,
      audioLevel: 0.1,
      setVolume: vi.fn(),
      trackPublications: new Map(),
      getTrackPublications: () => [{ isMuted: false, track: { source: 'microphone' } }]
    };
    mockRemoteParticipants.set(remote.identity, remote);
    const state = createPermittedCallState(createVoiceCallClient());
    await state.join('wss://livekit.example.test', 'R1');
    try {
      await expect.poll(() => state.getAudioLevel(remote.identity).audioLevel).toBe(0.1);
      remote.audioLevel = 0;
      await expect.poll(() => state.getAudioLevel(remote.identity).audioLevel).toBe(0);
      expect(state.getScreenShareAudioLevel(remote.identity)).toBe(0);
    } finally {
      await state.leave();
    }
  });

  it('merges a companion screen-share publisher into its owning participant', async () => {
    const gameVideoTrack = { source: 'screen_share' };
    const ownerSetVolume = vi.fn();
    const companionSetVolume = vi.fn();
    mockRemoteParticipants.set('remote-user', {
      identity: 'remote-user',
      name: 'Remote User',
      metadata: '{"login":"remote"}',
      connectionQuality: 'good',
      isSpeaking: false,
      audioLevel: 0,
      setVolume: ownerSetVolume,
      trackPublications: new Map(),
      getTrackPublications: vi.fn(() => [{ isMuted: false, track: { source: 'microphone' } }])
    });
    mockRemoteParticipants.set('publisher-1', {
      identity: 'publisher-1',
      name: 'Remote User',
      metadata: '{"publisherKind":"game_share","ownerIdentity":"remote-user"}',
      connectionQuality: 'good',
      isSpeaking: false,
      audioLevel: 0,
      setVolume: companionSetVolume,
      trackPublications: new Map(),
      getTrackPublications: vi.fn(() => [{ isMuted: false, track: gameVideoTrack }])
    });

    const state = createPermittedCallState(createVoiceCallClient());
    await state.join('wss://livekit.example.test', 'R1');

    expect(state.participants.map((participant) => participant.identity)).toEqual([
      'local-user',
      'remote-user'
    ]);
    expect(state.participants[1]).toMatchObject({
      login: 'remote',
      isScreenShareEnabled: true,
      screenShareTrack: gameVideoTrack
    });

    state.toggleParticipantLocalMute('remote-user');
    expect(ownerSetVolume).toHaveBeenCalledWith(0, 'microphone');
    expect(companionSetVolume).toHaveBeenCalledWith(0, 'microphone');
  });

  it('does not attach native screen-share audio published by the local companion', async () => {
    const companion = {
      identity: 'publisher-1',
      name: 'Local User',
      metadata: '{"publisherKind":"game_share","ownerIdentity":"local-user"}',
      connectionQuality: 'good',
      isSpeaking: false,
      audioLevel: 0,
      setVolume: vi.fn(),
      trackPublications: new Map(),
      getTrackPublications: vi.fn(() => [])
    };
    mockRemoteParticipants.set('publisher-1', companion);
    const state = createPermittedCallState(createVoiceCallClient());
    await state.join('wss://livekit.example.test', 'R1');
    const gameAudio = { kind: 'audio', attach: vi.fn(), detach: vi.fn() };

    roomEventHandlers.get('TrackSubscribed')?.(gameAudio, {}, companion);

    expect(gameAudio.attach).not.toHaveBeenCalled();
    expect(companion.setVolume).toHaveBeenCalledWith(0, 'microphone');
    expect(companion.setVolume).toHaveBeenCalledWith(0, 'screen_share_audio');
  });
});
