/** A small, standalone entry point for the app's same-origin popup page. */
import { readAuthorizationLaunchTarget } from './authorizationWindow.js';
import { deliverOAuthPopupResponse, oauthPopupResponseFromURL } from './oauthPopup.js';

/**
 * Run on the popup route before starting a client. The launch URL carries an
 * opaque fragment. The callback carries a code or denial. Only the opening
 * window has the verifier. Show a close-window hint if 'complete' returns.
 */
export async function completeBrowserAuthCallback({
  signal
}: { signal?: AbortSignal } = {}): Promise<'launched' | 'complete' | 'none'> {
  if (typeof window === 'undefined' || typeof document === 'undefined') return 'none';
  signal?.throwIfAborted();
  const url = new URL(window.location.href);
  const params = url.searchParams;
  if (params.has('code') || params.has('error')) {
    const response = oauthPopupResponseFromURL(url);
    window.history.replaceState(null, '', url.pathname);
    if (
      !response ||
      params.getAll('state').length !== 1 ||
      params.getAll('code').length + params.getAll('error').length !== 1 ||
      !deliverOAuthPopupResponse(response)
    )
      throw new Error('Invalid or undeliverable OAuth callback.');
    await new Promise((resolve) => window.setTimeout(resolve, 100));
    window.close();
    return 'complete';
  }
  const id = url.hash.slice(1);
  if (!id) return 'none';
  const deadline = Date.now() + 30_000;
  while (Date.now() < deadline) {
    signal?.throwIfAborted();
    // Android may open a hidden duplicate that must not start another flow.
    if (document.visibilityState === 'visible') {
      const target = readAuthorizationLaunchTarget(id);
      if (target) {
        window.location.replace(target);
        return 'launched';
      }
    }
    await new Promise((resolve) => window.setTimeout(resolve, 100));
  }
  throw new Error('The authorization launch timed out.');
}
