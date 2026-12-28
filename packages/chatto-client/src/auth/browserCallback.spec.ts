import { afterEach, beforeEach, describe, it, expect, vi } from 'vitest';
import { completeBrowserAuthCallback } from './browserCallback.js';
import { authorizationLaunchStorageKey } from './authorizationWindow.js';

const replace = vi.fn();
const scrub = vi.fn();
const postMessage = vi.fn();
const close = vi.fn();
function page(suffix: string) {
  vi.stubGlobal('window', {
    location: {
      href: 'https://app.example/callback' + suffix,
      origin: 'https://app.example',
      replace
    },
    history: { replaceState: scrub },
    opener: { postMessage },
    close,
    setTimeout
  });
}
beforeEach(() => {
  vi.useFakeTimers();
  vi.stubGlobal('BroadcastChannel', undefined);
  localStorage.clear();
});
afterEach(() => {
  vi.useRealTimers();
  vi.unstubAllGlobals();
  vi.clearAllMocks();
  localStorage.clear();
});
describe('popup launch and return page', () => {
  it('ignores a plain visit', async () => {
    page('');
    expect(await completeBrowserAuthCallback()).toBe('none');
  });
  it('scrubs the callback before returning the result and closing', async () => {
    page('?code=fixture&iss=https://chat.example&state=test#unrelated');
    const returned = completeBrowserAuthCallback();
    expect(scrub).toHaveBeenCalledWith(null, '', '/callback');
    expect(postMessage).toHaveBeenCalledWith(
      expect.objectContaining({ state: 'test', code: 'fixture' }),
      'https://app.example'
    );
    expect(close).not.toHaveBeenCalled();
    await vi.advanceTimersByTimeAsync(100);
    expect(await returned).toBe('complete');
    expect(close).toHaveBeenCalledOnce();
  });
  it.each(['?state=s&code=c&error=error', '?state=s&state=x&code=c', '?code=c'])(
    'refuses ambiguous or incomplete callbacks %s',
    async (suffix) => {
      page(suffix);
      await expect(completeBrowserAuthCallback()).rejects.toThrow('callback');
      expect(postMessage).not.toHaveBeenCalled();
    }
  );
  it('waits for visibility and a fresh launch record', async () => {
    page('#launch');
    const tab = { visibilityState: 'hidden' };
    vi.stubGlobal('document', tab);
    const result = completeBrowserAuthCallback();
    await vi.advanceTimersByTimeAsync(100);
    tab.visibilityState = 'visible';
    await vi.advanceTimersByTimeAsync(100);
    expect(replace).not.toHaveBeenCalled();
    localStorage.setItem(
      authorizationLaunchStorageKey('launch'),
      JSON.stringify({ url: 'https://chat.example/authorize', createdAt: Date.now() })
    );
    await vi.advanceTimersByTimeAsync(100);
    expect(await result).toBe('launched');
    expect(replace).toHaveBeenCalledWith('https://chat.example/authorize');
  });
  it('bounds the launch wait', async () => {
    page('#missing');
    const result = expect(completeBrowserAuthCallback()).rejects.toThrow('timed out');
    await vi.advanceTimersByTimeAsync(30_000);
    await result;
  });
});
