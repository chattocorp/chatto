import { describe, expect, it } from 'vitest';
import { isScreenShareAudioSafe, screenShareCaptureOptions } from './screenShareAudio';

const track = (settings: Record<string, unknown>) =>
  ({ getSettings: () => settings }) as unknown as MediaStreamTrack;

describe('screenShareCaptureOptions', () => {
  it('turns off voice processing and excludes system audio without restrictOwnAudio', () => {
    expect(screenShareCaptureOptions({})).toEqual({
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
    expect(screenShareCaptureOptions({ restrictOwnAudio: true })).toMatchObject({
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
