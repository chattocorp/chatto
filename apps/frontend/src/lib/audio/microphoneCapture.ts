import { microphoneEffectsForAmount } from './microphoneEffects';
import { GATE_OFF } from './noiseGate';
import type { AudioCaptureOptions } from 'livekit-client';

export type MicrophoneMode = 'unprocessed' | 'standard' | 'boost';

/** Resolve both browser capture and Chatto effects for a call or local recording. */
export function microphoneProcessing(mode: MicrophoneMode = 'standard', savedThreshold = GATE_OFF) {
  const enabled = mode !== 'unprocessed';
  const threshold = enabled ? savedThreshold : GATE_OFF;
  const boost = mode === 'boost';
  return {
    mode,
    capture: {
      autoGainControl: enabled,
      echoCancellation: enabled,
      noiseSuppression: enabled,
      voiceIsolation: enabled
    },
    threshold,
    effects: microphoneEffectsForAmount(boost ? 100 : 0),
    needsProcessor: boost || threshold > GATE_OFF
  };
}

export type MicrophoneProcessing = ReturnType<typeof microphoneProcessing>;

/** Keep calls and local microphone recordings on the same browser capture settings. */
export function microphoneCaptureOptions(
  deviceId = '',
  processing = microphoneProcessing()
): AudioCaptureOptions {
  return {
    // Prefer the saved input without failing when that device is unavailable.
    deviceId: { ideal: deviceId || 'default' },
    channelCount: { ideal: 1 },
    ...processing.capture
  };
}
