import { describe, expect, it } from 'vitest';
import {
  hasHardwareH264Encoder,
  isScreenShareAudioSafe,
  screenShareCaptureOptions,
  screenSharePublishOptions
} from './screenShareMedia';

const track = (settings: Record<string, unknown>) =>
  ({ getSettings: () => settings }) as unknown as MediaStreamTrack;

describe('screenShareCaptureOptions', () => {
  it('turns off voice processing and excludes system audio without restrictOwnAudio', () => {
    expect(screenShareCaptureOptions(false, {})).toEqual({
      audio: {
        echoCancellation: false,
        noiseSuppression: false,
        autoGainControl: false,
        voiceIsolation: false
      },
      systemAudio: 'exclude'
    });
  });

  it('includes system audio without the page audio when restrictOwnAudio is supported', () => {
    expect(screenShareCaptureOptions(false, { restrictOwnAudio: true })).toMatchObject({
      audio: { restrictOwnAudio: true },
      systemAudio: 'include'
    });
  });
});

describe('isScreenShareAudioSafe', () => {
  it('accepts tab audio', () => {
    expect(isScreenShareAudioSafe(track({ displaySurface: 'browser' }), track({}))).toBe(true);
  });

  it('accepts other audio only when the browser applied restrictOwnAudio', () => {
    const screen = track({ displaySurface: 'monitor' });
    expect(isScreenShareAudioSafe(screen, track({ restrictOwnAudio: true }))).toBe(true);
    expect(isScreenShareAudioSafe(screen, track({ restrictOwnAudio: false }))).toBe(false);
    expect(isScreenShareAudioSafe(screen, track({}))).toBe(false);
    expect(isScreenShareAudioSafe(track({}), track({}))).toBe(false);
  });
});

describe('hardware H.264 screen shares', () => {
  const capabilities = (result: Partial<MediaCapabilitiesEncodingInfo> | Error) =>
    ({
      encodingInfo: async (config: MediaEncodingConfiguration) => {
        expect(config).toMatchObject({
          type: 'webrtc',
          video: { contentType: expect.stringContaining('profile-level-id=42e01f') }
        });
        if (result instanceof Error) throw result;
        return result;
      }
    }) as unknown as MediaCapabilities;

  it('uses H.264 only for a supported, power-efficient Constrained Baseline encoder', async () => {
    expect(
      await hasHardwareH264Encoder(capabilities({ supported: true, powerEfficient: true }))
    ).toBe(true);
    expect(
      await hasHardwareH264Encoder(capabilities({ supported: true, powerEfficient: false }))
    ).toBe(false);
    expect(
      await hasHardwareH264Encoder(capabilities({ supported: false, powerEfficient: false }))
    ).toBe(false);
    expect(await hasHardwareH264Encoder(capabilities(new TypeError('unsupported')))).toBe(false);
    expect(await hasHardwareH264Encoder(undefined)).toBe(false);
  });

  it('captures and publishes 1080p60 H.264 with a hardware encoder', () => {
    expect(screenShareCaptureOptions(true, {}).resolution).toEqual({
      width: 1920,
      height: 1080,
      frameRate: 60
    });
    expect(screenSharePublishOptions(true)).toMatchObject({
      videoCodec: 'h264',
      screenShareEncoding: { maxBitrate: 8_000_000, maxFramerate: 60 }
    });
  });

  it('keeps the default codec and capture without a hardware encoder', () => {
    expect(screenShareCaptureOptions(false, {})).not.toHaveProperty('resolution');
    expect(screenSharePublishOptions(false)).not.toHaveProperty('videoCodec');
    expect(screenSharePublishOptions(false)).not.toHaveProperty('screenShareEncoding');
  });
});
