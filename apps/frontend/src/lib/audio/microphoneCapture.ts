import type { AudioCaptureOptions } from 'livekit-client';

export type MicrophoneMode = 'unprocessed' | 'standard' | 'boost';

/** Request the same browser processing on new and already published tracks. */
export function microphoneProcessingOptions(mode: MicrophoneMode) {
  const enabled = mode !== 'unprocessed';
  return {
    autoGainControl: enabled,
    echoCancellation: enabled,
    noiseSuppression: enabled,
    voiceIsolation: enabled
  };
}

/** Keep calls and local microphone recordings on the same browser capture settings. */
export function microphoneCaptureOptions(
  deviceId = '',
  mode: MicrophoneMode = 'standard'
): AudioCaptureOptions {
  return {
    // Prefer the saved input without failing when that device is unavailable.
    deviceId: { ideal: deviceId || 'default' },
    channelCount: { ideal: 1 },
    ...microphoneProcessingOptions(mode)
  };
}
