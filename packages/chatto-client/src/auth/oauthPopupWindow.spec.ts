import { afterEach, describe, expect, it, vi } from 'vitest';
import {
  OAUTH_POPUP_RESPONSE_TYPE,
  openOAuthPopup as openPopup,
  requireAuthorizationCode,
  deliverOAuthPopupResponse
} from './oauthPopup.js';
const openOAuthPopup = (state: string) => openPopup(state, { launchUrl: '/launch' });

const mocks = vi.hoisted(() => ({ open: vi.fn() }));
vi.mock('./authorizationWindow.js', () => ({
  openAuthorizationWindow: mocks.open,
  authorizationWindowFeatures: () => 'popup'
}));

afterEach(() => {
  vi.useRealTimers();
  vi.unstubAllGlobals();
});

describe('provider popup outcomes', () => {
  it('distinguishes the popup deadline from cancellation', async () => {
    vi.useFakeTimers();
    mocks.open.mockReturnValue({
      detachOpener: vi.fn(),
      close: vi.fn(),
      isClosed: async () => false,
      nativeClosed: new Promise(() => {})
    });
    const popup = openOAuthPopup('test');
    const result = expect(popup.response).rejects.toMatchObject({
      reason: 'failed',
      code: 'timeout'
    });
    await vi.advanceTimersByTimeAsync(300000);
    await result;
  });

  it.each([
    [{ iss: undefined, error: 'access_denied' }, 'issuer-mismatch'],
    [{ error: 'untrusted' }, 'authorization-failed'],
    [{ code: 'code', error: 'access_denied' }, 'invalid-callback'],
    [{}, 'invalid-callback']
  ] as const)('checks callback failures in order %o', (fields, code) => {
    const iss = 'https://chat.example';
    expect(() =>
      requireAuthorizationCode(
        { type: OAUTH_POPUP_RESPONSE_TYPE, state: 'test', iss, ...fields },
        iss
      )
    ).toThrow(expect.objectContaining({ reason: 'failed', code }));
  });
  it('identifies a blocked window', () => {
    mocks.open.mockReturnValue(null);
    expect(() => openOAuthPopup('blocked')).toThrowError(
      expect.objectContaining({ reason: 'blocked' })
    );
  });

  it('without a channel, identifies a closed window as cancellation and stops polling', async () => {
    vi.useFakeTimers();
    vi.stubGlobal('BroadcastChannel', undefined);
    const popupWindow = {
      detachOpener: vi.fn(),
      navigate: vi.fn(),
      close: vi.fn(),
      isClosed: vi.fn().mockResolvedValue(true),
      messageSource: null
    };
    mocks.open.mockReturnValue(popupWindow);
    const popup = openOAuthPopup('cancelled');
    const result = expect(popup.response).rejects.toMatchObject({ reason: 'cancelled' });
    await vi.advanceTimersByTimeAsync(250);
    await result;
    await vi.advanceTimersByTimeAsync(1000);
    expect(popupWindow.isClosed).toHaveBeenCalledOnce();
    expect(popupWindow.close).toHaveBeenCalledOnce();
  });

  it('detects closure on the launch page even with a callback channel', async () => {
    vi.useFakeTimers();
    mocks.open.mockReturnValue({
      detachOpener: vi.fn(),
      close: vi.fn(),
      isClosed: async () => true
    });
    const popup = openOAuthPopup('launch');
    const result = expect(popup.response).rejects.toMatchObject({ reason: 'cancelled' });
    await vi.advanceTimersByTimeAsync(250);
    await result;
  });

  it('uses the native closure of the matching desktop window after navigation', async () => {
    vi.useFakeTimers();
    const closed = Promise.withResolvers<void>();
    const isClosed = vi.fn();
    mocks.open.mockReturnValue({
      nativeClosed: closed.promise,
      isClosed,
      close: vi.fn(),
      navigate: vi.fn(),
      detachOpener: vi.fn()
    });
    const popup = openOAuthPopup('desktop');
    const result = expect(popup.response).rejects.toMatchObject({ reason: 'cancelled' });
    await popup.navigate('https://provider.example/');
    await vi.advanceTimersByTimeAsync(500);
    expect(isClosed).not.toHaveBeenCalled();
    closed.resolve();
    await result;
  });

  it('does not navigate when request preparation finishes after cancellation', async () => {
    const navigate = vi.fn();
    mocks.open.mockReturnValue({ navigate, detachOpener: vi.fn(), close: vi.fn() });
    const popup = openOAuthPopup('cancel');
    popup.cancel();
    await popup.navigate('https://provider.example/');
    await expect(popup.response).rejects.toMatchObject({ reason: 'cancelled' });
    expect(navigate).not.toHaveBeenCalled();
  });

  it('delivers only the matching response and ignores later closure', async () => {
    const closed = Promise.withResolvers<void>();
    const close = vi.fn();
    mocks.open.mockReturnValue({ nativeClosed: closed.promise, close, detachOpener: vi.fn() });
    const popup = openOAuthPopup('completed');
    const response = {
      type: OAUTH_POPUP_RESPONSE_TYPE,
      state: 'completed',
      code: 'test',
      iss: 'https://chat.example'
    } as const;
    expect(deliverOAuthPopupResponse(response)).toBe(true);
    expect(requireAuthorizationCode(await popup.response, response.iss)).toBe('test');
    closed.resolve();
    await closed.promise;
    expect(close).toHaveBeenCalledOnce();
  });

  it('delivers to the same-origin opener without a channel', () => {
    vi.stubGlobal('BroadcastChannel', undefined);
    const postMessage = vi.fn();
    vi.stubGlobal('opener', { postMessage });
    const response = {
      type: OAUTH_POPUP_RESPONSE_TYPE,
      state: 'test',
      error: 'access_denied',
      iss: 'https://chat.example'
    } as const;
    expect(deliverOAuthPopupResponse(response)).toBe(true);
    expect(postMessage).toHaveBeenCalledWith(response, window.location.origin);
    expect(() => requireAuthorizationCode(response, response.iss)).toThrow('denied');
    expect(() => requireAuthorizationCode(response, 'https://other.example')).toThrow(
      'different server'
    );
  });

  it('keeps waiting when an installed app loses its launch window handle', async () => {
    vi.useFakeTimers();
    vi.stubGlobal('matchMedia', (query: string) => ({
      matches: query === '(display-mode: standalone)'
    }));
    const close = vi.fn();
    mocks.open.mockReturnValue({ detachOpener: vi.fn(), close, isClosed: async () => true });
    const popup = openOAuthPopup('standalone');
    const result = expect(popup.response).rejects.toMatchObject({ reason: 'cancelled' });
    await vi.advanceTimersByTimeAsync(500);
    expect(close).not.toHaveBeenCalled();
    popup.cancel();
    await result;
  });

  it('keeps waiting when a provider page hides the window, until the user cancels', async () => {
    vi.useFakeTimers();
    const popupWindow = {
      detachOpener: vi.fn(),
      navigate: vi.fn(),
      close: vi.fn(),
      // A Cross-Origin-Opener-Policy page makes the handle report `closed`.
      isClosed: vi.fn().mockResolvedValue(true),
      messageSource: null
    };
    mocks.open.mockReturnValue(popupWindow);
    const popup = openOAuthPopup('severed');
    await popup.navigate('https://provider.example/');
    let settled = false;
    popup.response.then(
      () => (settled = true),
      () => (settled = true)
    );
    await vi.advanceTimersByTimeAsync(2000);
    expect(settled).toBe(false);
    expect(popupWindow.isClosed).toHaveBeenCalledOnce();

    const result = expect(popup.response).rejects.toMatchObject({ reason: 'cancelled' });
    popup.cancel();
    await result;
  });
});
