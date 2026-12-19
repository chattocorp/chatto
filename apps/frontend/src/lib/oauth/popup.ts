import { isOAuthCallback, randomOAuthValue, type OAuthFlow } from '@chatto/client/auth/oauth';
import { OAuthPopupError } from '$lib/oauth/popupError';
import {
  authorizationWindowFeatures,
  openAuthorizationWindow,
  type AuthorizationWindow
} from './authorizationWindow';

export const OAUTH_POPUP_RESPONSE_TYPE = 'chatto:oauth-popup-response';

const OAUTH_POPUP_CHANNEL_PREFIX = 'chatto:oauth-popup:';
const POPUP_POLL_INTERVAL_MS = 250;
/** Bound the wait on both sides if the browser severs the window handle. */
export const POPUP_TIMEOUT_MS = 5 * 60 * 1000;

type PopupFlow = Pick<OAuthFlow, 'origin' | 'redirectUri' | 'state'>;

// A dot cannot occur in a random base64url state. The suffix tells the
// callback to leave the window open without changing the registered URI.
const POLL_SUFFIX = '.poll';

/** Keep the full random state for both callback delivery methods. */
export function oauthPopupState(): string {
  const state = randomOAuthValue(32);
  return window.self !== window.top || typeof BroadcastChannel === 'undefined'
    ? state + POLL_SUFFIX
    : state;
}

/** The opening client reads this callback and owns closing the popup. */
export function isPolledPopup(state: string): boolean {
  return state.endsWith(POLL_SUFFIX);
}

export type OAuthPopupResponse = {
  type: typeof OAUTH_POPUP_RESPONSE_TYPE;
  state: string;
  code?: string;
  error?: string;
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

export { OAuthPopupError } from './popupError';

export type OAuthPopup = {
  /**
   * The callback response of this transaction. Rejects with `OAuthPopupError`
   * when the person closes the window (`cancelled`) or the attempt times out.
   */
  response: Promise<OAuthPopupResponse>;
  /** Send the window to the authorization URL. */
  navigate(url: string): Promise<void>;
  /** Close the window. A pending `response` then rejects as `cancelled`. */
  close(): void;
  /** Stop waiting and reject `response` as cancelled. */
  cancel(): void;
};

/**
 * Open an OAuth popup while a user gesture is active, and wait for the
 * callback response of the transaction `flow`. Call it before any `await`,
 * or the browser can block the window.
 *
 * @throws OAuthPopupError with reason `blocked` when the browser blocks the window.
 */
export function openOAuthPopup(flow: PopupFlow): OAuthPopup {
  const { state } = flow;
  const poll = isPolledPopup(state);
  const frameName = `chatto-oauth-${state.slice(0, 12)}`;
  const authorizationWindow = openAuthorizationWindow(
    frameName,
    authorizationWindowFeatures(window),
    poll ? 'direct' : 'storage'
  );
  if (!authorizationWindow)
    throw new OAuthPopupError('The sign-in window could not be opened.', 'blocked');

  // The remote server must never have a handle to the client or its parent.
  authorizationWindow.detachOpener();
  const channel =
    poll || typeof BroadcastChannel === 'undefined'
      ? null
      : new BroadcastChannel(oauthPopupChannelName(state));

  return waitForPopupResponse(authorizationWindow, flow, channel, frameName);
}

/** Only inspect the window we opened. Its location is unreadable on remote pages. */
function readPopupCallback(popup: Window, flow: PopupFlow): OAuthPopupResponse | null {
  let href: string;
  try {
    href = popup.location.href;
  } catch {
    return null;
  }
  if (!isOAuthCallback(flow, href)) return null;
  return oauthPopupResponseFromURL(new URL(href));
}

function waitForPopupResponse(
  authorizationWindow: AuthorizationWindow,
  flow: PopupFlow,
  channel: BroadcastChannel | null,
  frameName: string
): OAuthPopup {
  const { state } = flow;
  // An installed web app can launch an independent browser tab. Its window
  // handle can report closed even while the launch page is still visible.
  const standalone = window.matchMedia?.('(display-mode: standalone)').matches;
  let navigationStarted = false;
  let cancel = () => {};
  const response = new Promise<OAuthPopupResponse>((resolve, reject) => {
    let settled = false;

    const cleanup = () => {
      window.removeEventListener('message', handleWindowMessage);
      unsubscribeClosed?.();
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

    const fail = (message: string, reason: 'failed' | 'cancelled' = 'failed') => {
      if (settled) return;
      settled = true;
      cleanup();
      void closeAuthorizationWindow(authorizationWindow);
      reject(new OAuthPopupError(message, reason));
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

    if (channel) {
      window.addEventListener('message', handleWindowMessage);
      channel.onmessage = (event) => {
        if (isOAuthPopupResponse(event.data)) settle(event.data);
      };
    }

    cancel = () => fail('The sign-in attempt was cancelled.', 'cancelled');

    const unsubscribeClosed = window.chattoDesktop?.onAuthorizationWindowClosed?.((closedName) => {
      if (closedName === frameName) cancel();
    });

    let polling = false;
    const closePoll = unsubscribeClosed
      ? undefined
      : window.setInterval(async () => {
          if (polling || settled) return;
          polling = true;
          try {
            if (!(await authorizationWindow.isClosed())) {
              if (!channel && navigationStarted && authorizationWindow.messageSource) {
                const callback = readPopupCallback(authorizationWindow.messageSource, flow);
                if (callback) settle(callback);
              }
              return;
            }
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
      () => fail('The sign-in attempt timed out.'),
      POPUP_TIMEOUT_MS
    );
  });
  return {
    response,
    cancel,
    close: cancel,
    navigate(url) {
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
