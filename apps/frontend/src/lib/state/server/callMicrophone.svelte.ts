import type { AudioCaptureOptions, LocalAudioTrack, Room, Track } from 'livekit-client';
import type { MicrophoneMode, MicrophoneProcessing } from '$lib/audio/microphoneCapture';
import type { MicrophoneProcessor } from '$lib/audio/microphoneProcessor';
import { m } from '$lib/i18n/messages';
import { toastError } from '$lib/utils/errorMessage';
import type { CallPreferencesState } from './callPreferences.svelte';

const processingKeys = [
  'autoGainControl',
  'echoCancellation',
  'noiseSuppression',
  'voiceIsolation'
] as const;

/** A pending unmute can produce a track with earlier settings than the room defaults.
 * LiveKit also accepts voiceIsolation where the browser supports it. */
function captureSnapshot(
  defaults: AudioCaptureOptions,
  constraints?: MediaTrackConstraints & { voiceIsolation?: boolean }
): AudioCaptureOptions {
  const snapshot = { ...defaults };
  for (const key of processingKeys) {
    const value = constraints?.[key];
    if (typeof value === 'boolean') snapshot[key] = value;
  }
  return snapshot;
}

/** Owns capture changes and optional effects for one LiveKit room. */
export class CallMicrophone {
  #processor?: MicrophoneProcessor;
  #pending = Promise.resolve(true);
  #disposed = false;
  #appliedMode: MicrophoneMode;
  unavailable = $state(false);

  constructor(
    private readonly room: Room,
    private readonly source: Track.Source,
    private readonly preferences: CallPreferencesState,
    private readonly onCaptureLost: (error: unknown) => void
  ) {
    this.#appliedMode = preferences.microphoneMode;
  }

  /** Refresh late processor failures when the call samples its input meter. */
  sampleLevel() {
    if (this.#processor) this.unavailable = this.#processor.unavailable;
    return this.#processor?.level;
  }

  /** Serialize changes with capture, device switches and reconnects. */
  apply(mode?: MicrophoneMode): Promise<boolean> {
    this.#pending = this.#pending
      .then(() => this.#apply(mode))
      .catch((error) => {
        if (!this.#disposed) {
          if (mode) toastError(error, m('voice.media_device_failed'));
          if (this.#processor) this.#processor.unavailable = true;
          this.unavailable = true;
        }
        return false;
      });
    return this.#pending;
  }

  async #apply(mode?: MicrophoneMode): Promise<boolean> {
    if (this.#disposed) return false;
    const target = mode ?? this.preferences.microphoneMode;
    const processing = this.preferences.processingFor(target);
    const track = this.room.localParticipant.getTrackPublication(this.source)?.audioTrack;
    const defaults = (this.room.options.audioCaptureDefaults ??= {});
    const previous = captureSnapshot(defaults, track?.constraints);
    const restart = processingKeys.some((key) => previous[key] !== processing.capture[key]);

    if (restart && track) {
      try {
        // Chromium can accept applyConstraints without changing the audio processing.
        await track.restartTrack({ ...defaults, ...processing.capture });
      } catch (error) {
        if (this.#disposed) return false;
        toastError(error, m('voice.media_device_failed'));
        await this.#restoreCapture(track, previous);
        if (!this.#disposed && !mode && this.preferences.microphoneMode === target)
          this.preferences.setMicrophoneMode(this.#appliedMode);
        return false;
      }
    }
    if (this.#disposed) return false;
    try {
      await this.#applyProcessor(track, processing);
    } catch (error) {
      if (this.#disposed) return false;
      if (mode && restart && track) await this.#restoreCapture(track, previous);
      if (
        mode &&
        !this.#disposed &&
        !this.preferences.microphoneProcessing.needsProcessor &&
        !track?.getProcessor()
      ) {
        this.#releaseProcessor();
        toastError(error, m('voice.media_device_failed'));
        return false;
      }
      throw error;
    }
    if (this.#disposed) return false;
    Object.assign(defaults, processing.capture);
    this.#appliedMode = target;
    if (mode) this.preferences.setMicrophoneMode(mode);
    return true;
  }

  /** LiveKit stops the original track before acquiring its replacement. */
  async #restoreCapture(track: LocalAudioTrack, previous: AudioCaptureOptions) {
    try {
      await track.restartTrack(previous);
    } catch (error) {
      if (this.#disposed) return;
      this.onCaptureLost(error);
      await this.room.localParticipant.setMicrophoneEnabled(false);
    }
  }

  async #applyProcessor(track: LocalAudioTrack | undefined, processing: MicrophoneProcessing) {
    if (!processing.needsProcessor) {
      if (track?.getProcessor()) await track.stopProcessor();
      this.#releaseProcessor();
      return;
    }
    if (!track) return;
    if (!this.#processor) {
      const { MicrophoneProcessor } = await import('$lib/audio/microphoneProcessor');
      if (this.#disposed) return;
      this.#processor = new MicrophoneProcessor(processing.threshold);
    }
    const processor = this.#processor;
    processor.setThreshold(processing.threshold);
    processor.setEffects(processing.effects);
    if (track.getProcessor() !== processor) await track.setProcessor(processor);
    if (!this.#disposed) this.unavailable = processor.unavailable;
  }

  #releaseProcessor() {
    this.#processor?.dispose();
    this.#processor = undefined;
    this.unavailable = false;
  }

  /** Fence pending work so a later room never waits for this room's queue. */
  dispose() {
    this.#disposed = true;
    this.#releaseProcessor();
  }
}
