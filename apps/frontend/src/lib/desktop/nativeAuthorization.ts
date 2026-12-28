import { Capacitor, registerPlugin } from '@capacitor/core';
import { oauthPopupResponseFromURL, type OAuthPopupResponse } from '@chatto/client/auth/oauthPopup';
import { OAuthPopupError } from '$lib/oauth/popupError';

/** The official mobile client has one exact OAuth identity and callback. */
export const MOBILE_CLIENT_ID = 'eu.chattocorp.chatto.mobile';
export const MOBILE_CALLBACK = 'eu.chattocorp.chatto.mobile:/oauth/callback';

/**
 * The error code with which the native plugins reject an attempt that the
 * person closed or left. Other rejections are failures.
 */
export const NATIVE_CANCELLED_CODE = 'CANCELLED';

const nativeAuthorization = registerPlugin<{
  authorize(options: { url: string }): Promise<{ url: string }>;
}>('ChattoAuthorization');

/** Detect the narrow authentication capability, independently of other host features. */
export function hasNativeAuthorization(): boolean {
  return Capacitor.isPluginAvailable('ChattoAuthorization');
}

/** Reject unrelated callbacks before an authorization code can reach the token endpoint. */
export function validateNativeCallback(callback: string, state: string): OAuthPopupResponse {
  const url = new URL(callback);
  if (
    `${url.protocol}${url.pathname}` !== MOBILE_CALLBACK ||
    url.host ||
    url.username ||
    url.password ||
    url.hash ||
    url.searchParams.getAll('state').length !== 1 ||
    url.searchParams.getAll('code').length > 1 ||
    url.searchParams.getAll('error').length > 1
  ) {
    throw new Error('Invalid sign-in callback.');
  }
  const response = oauthPopupResponseFromURL(url);
  if (!response || response.state !== state || (response.code && response.error)) {
    throw new Error('Invalid sign-in callback.');
  }
  return response;
}

/**
 * Native code owns presentation, cancellation, and the bounded session lifetime.
 *
 * @throws OAuthPopupError with reason `cancelled` when the person closes or
 *   leaves the sign-in page, so callers show no error for it.
 */
export async function authorizeNatively(url: string, state: string): Promise<OAuthPopupResponse> {
  let result: { url: string };
  try {
    result = await nativeAuthorization.authorize({ url });
  } catch (error) {
    if (isNativeCancellation(error)) {
      throw new OAuthPopupError('The sign-in attempt was cancelled.', 'cancelled');
    }
    throw error;
  }
  if (typeof result?.url !== 'string') throw new Error('Invalid sign-in callback.');
  return validateNativeCallback(result.url, state);
}

function isNativeCancellation(error: unknown): boolean {
  return (
    typeof error === 'object' &&
    error !== null &&
    'code' in error &&
    error.code === NATIVE_CANCELLED_CODE
  );
}
