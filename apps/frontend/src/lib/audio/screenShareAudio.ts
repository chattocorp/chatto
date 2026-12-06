import type { ScreenShareCaptureOptions, TrackPublishOptions } from 'livekit-client';

/**
 * Publish settings for screen-share tracks. Shared media is often music or
 * game audio, so it gets a high stereo bitrate without speech-only DTX or RED.
 */
export const SCREEN_SHARE_PUBLISH_OPTIONS: TrackPublishOptions = Object.freeze({
  audioPreset: { maxBitrate: 192_000 },
  forceStereo: true,
  dtx: false,
  red: false
});

/**
 * Return browser capture options for a screen share.
 *
 * Shared audio is media, not speech, so capture turns off voice processing.
 * Whole-system audio also contains this page's remote call playback. Chatto
 * requests it only when the browser can remove the page's own audio with
 * `restrictOwnAudio`. Otherwise the browser offers tab audio only.
 */
export function screenShareCaptureOptions(
  supported: Record<string, boolean | undefined> = supportedConstraints()
): ScreenShareCaptureOptions {
  const restrictOwnAudio = supported.restrictOwnAudio === true;
  return {
    audio: {
      echoCancellation: false,
      noiseSuppression: false,
      autoGainControl: false,
      voiceIsolation: false,
      ...(restrictOwnAudio ? { restrictOwnAudio: true } : {})
    },
    systemAudio: restrictOwnAudio ? 'include' : 'exclude'
  };
}

/**
 * Report whether captured screen-share audio cannot contain this page's call
 * playback. Tab audio is safe. Any other surface is safe only when the browser
 * confirms that it applied `restrictOwnAudio`. A host can supply system audio
 * without the restriction, so Chatto checks the result and not the request.
 */
export function isScreenShareAudioSafe(video: MediaStreamTrack, audio: MediaStreamTrack): boolean {
  const { displaySurface } = video.getSettings() as { displaySurface?: string };
  if (displaySurface === 'browser') return true;
  const { restrictOwnAudio } = audio.getSettings() as { restrictOwnAudio?: boolean };
  return restrictOwnAudio === true;
}

function supportedConstraints(): Record<string, boolean | undefined> {
  if (typeof navigator === 'undefined') return {};
  return (navigator.mediaDevices?.getSupportedConstraints?.() ?? {}) as Record<
    string,
    boolean | undefined
  >;
}
