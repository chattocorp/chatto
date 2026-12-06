import type { ScreenShareCaptureOptions, TrackPublishOptions } from 'livekit-client';

/**
 * H.264 profile that LiveKit negotiates: Constrained Baseline. Chromium offers
 * a hardware encoder for it only on some platforms and behind host features
 * (see `apps/desktop/video_encoding.mjs`). Otherwise H.264 uses a
 * single-threaded software encoder that is slower than VP8.
 */
const H264_CONSTRAINED_BASELINE = 'video/H264;profile-level-id=42e01f;packetization-mode=1';

/** Capture and encoding limits for a screen share with a hardware H.264 encoder. */
const HARDWARE_H264_SHARE = Object.freeze({
  width: 1920,
  height: 1080,
  frameRate: 60,
  maxBitrate: 8_000_000
});

/**
 * Report whether this device can encode a 1080p60 H.264 Constrained Baseline
 * screen share in hardware. A software encoder, a missing API, or a failed
 * probe returns false, and the share keeps LiveKit's default codec (VP8).
 */
export async function hasHardwareH264Encoder(
  capabilities: MediaCapabilities | undefined = globalThis.navigator?.mediaCapabilities
): Promise<boolean> {
  if (!capabilities?.encodingInfo) return false;
  try {
    const info = await capabilities.encodingInfo({
      type: 'webrtc',
      video: {
        contentType: H264_CONSTRAINED_BASELINE,
        width: HARDWARE_H264_SHARE.width,
        height: HARDWARE_H264_SHARE.height,
        framerate: HARDWARE_H264_SHARE.frameRate,
        bitrate: HARDWARE_H264_SHARE.maxBitrate
      }
    });
    return info.supported && info.powerEfficient;
  } catch {
    return false;
  }
}

/**
 * Return publish settings for screen-share tracks.
 *
 * Shared media is often music or game audio, so it gets a high stereo bitrate
 * without speech-only DTX or RED. With a hardware H.264 encoder, video uses
 * H.264 at up to 60 fps, like Chatto Desktop's native macOS publisher. Every
 * supported receiver can decode H.264.
 */
export function screenSharePublishOptions(hardwareH264: boolean): TrackPublishOptions {
  return {
    audioPreset: { maxBitrate: 192_000 },
    forceStereo: true,
    dtx: false,
    red: false,
    ...(hardwareH264
      ? {
          videoCodec: 'h264',
          screenShareEncoding: {
            maxBitrate: HARDWARE_H264_SHARE.maxBitrate,
            maxFramerate: HARDWARE_H264_SHARE.frameRate
          }
        }
      : {})
  };
}

/**
 * Return browser capture options for a screen share.
 *
 * Shared audio is media, not speech, so capture turns off voice processing.
 * Whole-system audio also contains this page's remote call playback. Chatto
 * requests it only when the browser can remove the page's own audio with
 * `restrictOwnAudio`. Otherwise the browser offers tab audio only. With a
 * hardware H.264 encoder, capture asks for 1080p at 60 fps; otherwise LiveKit
 * uses its 1080p, 30 fps default.
 */
export function screenShareCaptureOptions(
  hardwareH264: boolean,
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
    systemAudio: restrictOwnAudio ? 'include' : 'exclude',
    ...(hardwareH264
      ? {
          resolution: {
            width: HARDWARE_H264_SHARE.width,
            height: HARDWARE_H264_SHARE.height,
            frameRate: HARDWARE_H264_SHARE.frameRate
          }
        }
      : {})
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
