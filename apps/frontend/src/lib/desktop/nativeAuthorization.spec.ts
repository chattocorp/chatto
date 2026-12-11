import { describe, expect, it, vi } from 'vitest';
import { OAuthPopupError } from '$lib/oauth/popupError';
import {
  authorizeNatively,
  MOBILE_CALLBACK,
  NATIVE_CANCELLED_CODE,
  validateNativeCallback
} from './nativeAuthorization';

const authorize = vi.hoisted(() => vi.fn());
vi.mock('@capacitor/core', () => ({
  Capacitor: { isPluginAvailable: () => true },
  registerPlugin: () => ({ authorize })
}));

/** Capacitor rejects plugin calls with an error that carries the native code. */
function nativeRejection(code?: string): Error {
  return Object.assign(new Error('native rejection'), code ? { code } : {});
}

describe('native authorization callback boundary', () => {
  it('accepts a code only for the current attempt and exact callback', () => {
    expect(
      validateNativeCallback(`${MOBILE_CALLBACK}?state=current&code=code`, 'current').code
    ).toBe('code');
  });

  it('preserves an OAuth error for the current attempt', () => {
    expect(
      validateNativeCallback(`${MOBILE_CALLBACK}?state=current&error=access_denied`, 'current')
        .error
    ).toBe('access_denied');
  });

  it.each([
    'eu.chattocorp.chatto.mobile:/other?state=current&code=code',
    'eu.chattocorp.chatto.mobile://attacker/oauth/callback?state=current&code=code',
    'https://attacker/oauth/callback?state=current&code=code',
    `${MOBILE_CALLBACK}?state=old&code=code`,
    `${MOBILE_CALLBACK}?state=current&state=other&code=code`,
    `${MOBILE_CALLBACK}?state=current&code=one&code=two`,
    `${MOBILE_CALLBACK}?state=current&code=code&error=access_denied`,
    `${MOBILE_CALLBACK}?state=current`,
    `${MOBILE_CALLBACK}?state=current&code=code#fragment`
  ])('rejects an unrelated or ambiguous callback: %s', (callback) => {
    expect(() => validateNativeCallback(callback, 'current')).toThrow();
  });
});

describe('native authorization outcome', () => {
  it('reports a closed sign-in page as a cancellation', async () => {
    authorize.mockRejectedValue(nativeRejection(NATIVE_CANCELLED_CODE));
    const attempt = authorizeNatively('https://chat.example/oauth/authorize', 'current');
    await expect(attempt).rejects.toBeInstanceOf(OAuthPopupError);
    await expect(attempt).rejects.toMatchObject({ reason: 'cancelled' });
  });

  it('keeps other native rejections as failures', async () => {
    const failure = nativeRejection();
    authorize.mockRejectedValue(failure);
    await expect(authorizeNatively('https://chat.example/oauth/authorize', 'current')).rejects.toBe(
      failure
    );
  });

  it('returns the validated callback', async () => {
    authorize.mockResolvedValue({ url: `${MOBILE_CALLBACK}?state=current&code=code` });
    await expect(
      authorizeNatively('https://chat.example/oauth/authorize', 'current')
    ).resolves.toMatchObject({ code: 'code' });
  });
});
