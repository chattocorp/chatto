/** Browser OAuth response delivery and the lifetime of a single popup. */
import { isExpectedOAuthIssuer } from './oauth.js';
import {
  authorizationWindowFeatures,
  openAuthorizationWindow,
  type AuthorizationWindow,
  type AuthorizationWindowOptions
} from './authorizationWindow.js';

export const OAUTH_POPUP_RESPONSE_TYPE = 'chatto:oauth-popup-response';

const OAUTH_POPUP_CHANNEL_PREFIX = 'chatto:oauth-popup:';
const POPUP_POLL_INTERVAL_MS = 250;
const POPUP_TIMEOUT_MS = 5 * 60 * 1000;

/** A callback envelope. Check the state and issuer before using the code. */
export type OAuthPopupResponse = {
  type: typeof OAUTH_POPUP_RESPONSE_TYPE;
  state: string;
  code?: string;
  error?: string;
  /** Untrusted server text. Never display or log it directly. */
  errorDescription?: string;
  /** The `iss` parameter of the callback: the server that sent the response. */
  iss?: string;
};

/** Return the same-origin channel used by one popup authorization transaction. */
export function oauthPopupChannelName(state: string): string {
  return OAUTH_POPUP_CHANNEL_PREFIX + state;
}

/** Narrow an untrusted cross-window message to the popup response envelope. */
export function isOAuthPopupResponse(value: unknown): value is OAuthPopupResponse {
  if (!value || typeof value !== 'object') return false;
  const candidate = value as Partial<OAuthPopupResponse>;
  return candidate.type === OAUTH_POPUP_RESPONSE_TYPE && typeof candidate.state === 'string';
}

/** Build the response envelope from an OAuth callback URL. */
export function oauthPopupResponseFromURL(url: URL): OAuthPopupResponse | null {
  const state = url.searchParams.get('state');
  // More than one issuer makes the source of the response ambiguous.
  if (!state || url.searchParams.getAll('iss').length > 1) return null;

  const code = url.searchParams.get('code') ?? undefined;
  const error = url.searchParams.get('error') ?? undefined;
  if (!code && !error) return null;

  return {
    type: OAUTH_POPUP_RESPONSE_TYPE,
    state,
    code,
    error,
    errorDescription: url.searchParams.get('error_description') ?? undefined,
    iss: url.searchParams.get('iss') ?? undefined
  };
}

/** Details for failed popup attempts. Handle unknown or absent codes with a fallback. */
export type OAuthErrorCode =
  | 'access-denied'
  | 'authorization-failed'
  | 'issuer-mismatch'
  | 'invalid-callback'
  | 'timeout'
  | 'discovery-failed'
  | 'request-failed'
  | 'exchange-failed';

/** Typed popup outcomes distinguish a deliberate close from a failed sign-in. */
export class OAuthPopupError extends Error {
  constructor(
    message: string,
    readonly reason: 'failed' | 'blocked' | 'cancelled' = 'failed',
    readonly code?: OAuthErrorCode
  ) {
    super(message);
    this.name = 'OAuthPopupError';
  }
}

/** Post the result to the waiting client. Success means sent, not acknowledged. */
export function deliverOAuthPopupResponse(response: OAuthPopupResponse): boolean {
  if (typeof window === 'undefined') return false;
  let delivered = false;

  if (typeof BroadcastChannel !== 'undefined') {
    const channel = new BroadcastChannel(oauthPopupChannelName(response.state));
    channel.postMessage(response);
    window.setTimeout(() => channel.close(), 100);
    delivered = true;
  }

  if (window.opener && !window.opener.closed) {
    window.opener.postMessage(response, window.location.origin);
    delivered = true;
  }

  return delivered;
}

/** Validate the issuing server before exchanging the code of a state-matched response. */
export function requireAuthorizationCode(
  response: OAuthPopupResponse,
  serverOrigin: string
): string {
  if (!isExpectedOAuthIssuer(response.iss, serverOrigin))
    throw new OAuthPopupError(
      'A different server sent the sign-in response. Check serverUrl against webserver.url.',
      'failed',
      'issuer-mismatch'
    );
  // Never propagate an error description or an arbitrary error value into diagnostics.
  if (response.error && !response.code) {
    if (response.error === 'access_denied')
      throw new OAuthPopupError('Access was denied.', 'failed', 'access-denied');
    throw new OAuthPopupError('Authorization failed.', 'failed', 'authorization-failed');
  }
  if (!response.code || response.error)
    throw new OAuthPopupError('Invalid authorization response.', 'failed', 'invalid-callback');
  return response.code;
}

/** One in-memory popup transaction, owned by its opening window. */
export type OAuthPopup = {
  /**
   * State-matched response. Verify its issuer with requireAuthorizationCode. Rejects with `OAuthPopupError`
   * when the person closes the window (`cancelled`) or the attempt times out.
   */
  response: Promise<OAuthPopupResponse>;
  /** Send the window to the authorization URL. */
  navigate(url: string): Promise<void>;
  /** Stop waiting and reject `response` as cancelled. */
  cancel(): void;
};

/**
 * Open an OAuth popup while a user gesture is active, and wait for the
 * callback response of the transaction `state`. Call it before any `await`,
 * or the browser can block the window.
 *
 * @throws OAuthPopupError with reason `blocked` when the browser blocks the window.
 */
export function openOAuthPopup(state: string, options: AuthorizationWindowOptions): OAuthPopup {
  if (typeof window === 'undefined') throw new Error('A browser window is required.');
  const frameName = `chatto-oauth-${state.slice(0, 12)}`;
  const authorizationWindow = openAuthorizationWindow(
    frameName,
    authorizationWindowFeatures(window),
    options
  );
  if (!authorizationWindow)
    throw new OAuthPopupError('The sign-in window could not be opened.', 'blocked');

  const channel =
    typeof BroadcastChannel === 'undefined'
      ? null
      : new BroadcastChannel(oauthPopupChannelName(state));
  // The callback returns through BroadcastChannel, so the untrusted remote
  // page does not need a reference capable of navigating the main client.
  if (channel) authorizationWindow.detachOpener();

  return waitForPopupResponse(authorizationWindow, state, channel);
}

function waitForPopupResponse(
  authorizationWindow: AuthorizationWindow,
  state: string,
  channel: BroadcastChannel | null
): OAuthPopup {
  // An installed web app can launch an independent browser tab. Its window
  // handle can report closed even while the launch page is still visible.
  const standalone = window.matchMedia?.('(display-mode: standalone)').matches;
  let settled = false;
  let navigationStarted = false;
  let cancel = () => {};
  const response = new Promise<OAuthPopupResponse>((resolve, reject) => {
    const cleanup = () => {
      window.removeEventListener('message', handleWindowMessage);
      channel?.close();
      window.clearInterval(closePoll);
      window.clearTimeout(timeout);
    };

    const settle = (response: OAuthPopupResponse) => {
      if (settled || response.state !== state) return;
      settled = true;
      cleanup();
      void closeAuthorizationWindow(authorizationWindow);
      resolve(response);
    };

    const fail = (
      message: string,
      reason: 'failed' | 'cancelled' = 'failed',
      code?: OAuthErrorCode
    ) => {
      if (settled) return;
      settled = true;
      cleanup();
      void closeAuthorizationWindow(authorizationWindow);
      reject(new OAuthPopupError(message, reason, code));
    };

    const handleWindowMessage = (event: MessageEvent) => {
      if (
        event.origin !== window.location.origin ||
        !authorizationWindow.messageSource ||
        event.source !== authorizationWindow.messageSource
      )
        return;
      if (isOAuthPopupResponse(event.data)) settle(event.data);
    };

    window.addEventListener('message', handleWindowMessage);
    if (channel) {
      channel.onmessage = (event) => {
        if (isOAuthPopupResponse(event.data)) settle(event.data);
      };
    }

    cancel = () => fail('The sign-in attempt was cancelled.', 'cancelled');

    void authorizationWindow.nativeClosed?.then(cancel);

    let polling = false;
    const closePoll = authorizationWindow.nativeClosed
      ? undefined
      : window.setInterval(async () => {
          if (polling || settled) return;
          polling = true;
          try {
            if (!(await authorizationWindow.isClosed())) return;
            if (channel && (navigationStarted || standalone)) {
              // A provider page with `Cross-Origin-Opener-Policy: same-origin`, such as
              // Bluesky's, cuts the link to this window. The window handle then reports
              // `closed` although the user is still signing in. With a channel, keep
              // waiting for the result; the user can cancel the wait instead.
              window.clearInterval(closePoll);
              return;
            }
            fail('The sign-in window was closed before authorization completed.', 'cancelled');
          } catch {
            fail('The sign-in window could not be inspected.');
          } finally {
            polling = false;
          }
        }, POPUP_POLL_INTERVAL_MS);
    const timeout = window.setTimeout(
      () => fail('The sign-in attempt timed out.', 'failed', 'timeout'),
      POPUP_TIMEOUT_MS
    );
  });
  // A close can precede the caller awaiting discovery or PKCE.
  response.catch(() => {});
  return {
    response,
    cancel,
    navigate(url) {
      if (settled) return Promise.resolve();
      navigationStarted = true;
      return authorizationWindow.navigate(url);
    }
  };
}

async function closeAuthorizationWindow(authorizationWindow: AuthorizationWindow): Promise<void> {
  try {
    await authorizationWindow.close();
  } catch {
    // Closing is best-effort after the flow has already completed or failed.
  }
}
