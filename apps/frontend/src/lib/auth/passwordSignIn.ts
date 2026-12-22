import { browserCookieAuthenticationHeaders } from '@chatto/client/auth/authenticationMode';
import { postAuthRequest } from './authRequest';

/**
 * Sign in to the origin server with a password and set its session cookie.
 *
 * The caller completes the session with `completeOriginAuthentication`.
 * Throws an `Error` with the server message, or `fallbackMessage`, when the
 * server rejects the credentials. Network errors propagate unchanged.
 */
export async function signInWithPassword(
  identifier: string,
  password: string,
  fallbackMessage: string
): Promise<void> {
  await postAuthRequest(
    '/auth/browser/login',
    { identifier, password },
    fallbackMessage,
    browserCookieAuthenticationHeaders
  );
}
