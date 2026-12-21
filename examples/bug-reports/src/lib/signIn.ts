/** Popup ownership, cancellation and credential exchange. No secret leaves this window. */
import { getPublicServerInfo } from '@chatto/client/api/server';
import {
  randomOAuthValue,
  pkceCodeChallenge,
  exchangeAuthorizationCode
} from '@chatto/client/auth/oauth';
import { authorizationURL, callbackCode, clientIdentity } from './oauth';
import { appOrigin, serverOrigin, serverName } from './config';

/** Only messages created locally are safe to display. */
export class SignInError extends Error {}
const cancelled = 'Sign-in was cancelled.';

/** Open before the first await so the browser still sees the user gesture. */
export function signIn(handle?: string) {
  const identity = clientIdentity(location.origin);
  if (identity.clientId !== 'chatto://loopback' && location.origin !== appOrigin) {
    throw new SignInError('This site is not configured for sign-in.');
  }
  const state = randomOAuthValue(32);
  const verifier = randomOAuthValue(64);
  const popup = window.open('about:blank', '_blank', 'popup,width=540,height=720');
  if (!popup)
    throw new SignInError(
      'Your browser blocked the sign-in window. Allow pop-ups for this site, then try again.'
    );
  popup.opener = null;
  const controller = new AbortController();
  const { signal } = controller;
  const cancel = () => controller.abort(new SignInError(cancelled));
  const timeout = setTimeout(
    () => controller.abort(new SignInError('Sign-in took too long. Try again.')),
    300000
  );
  const closed = setInterval(() => {
    if (popup.closed) cancel();
  }, 500);
  const result = (async () => {
    let channel: BroadcastChannel | undefined;
    try {
      channel = new BroadcastChannel('bug-reports:' + state);
      const info = await getPublicServerInfo(serverOrigin, { signal });
      const flow = { ...identity, state };
      const url = authorizationURL(info, flow, await pkceCodeChallenge(verifier), handle);
      signal.throwIfAborted();
      const receiver = channel;
      const response = await new Promise<unknown>((resolve, reject) => {
        receiver.onmessage = (e) => resolve(e.data);
        signal.addEventListener('abort', () => reject(signal.reason), { once: true });
        // A provider can sever the opener with COOP. A live popup then
        // reports closed. After navigation only Cancel or timeout can decide.
        if (popup.closed) return cancel();
        clearInterval(closed);
        popup.location.replace(url);
      });
      const callback = callbackCode(flow, response);
      if (callback === 'denied') throw new SignInError(cancelled);
      if (!callback) throw new SignInError('We couldn’t verify the sign-in response. Try again.');
      const session = await exchangeAuthorizationCode({
        ...identity,
        ...callback,
        origin: serverOrigin,
        verifier,
        signal
      });
      signal.throwIfAborted();
      return { ...session, info };
    } catch (error) {
      signal.throwIfAborted();
      if (error instanceof SignInError) throw error;
      throw new SignInError(
        `We couldn’t reach ${serverName}. Check your connection and try again.`
      );
    } finally {
      clearTimeout(timeout);
      clearInterval(closed);
      channel?.close();
      // A detached cross-origin window cannot be closed by this page.
      // The callback closes itself. Cancel also invalidates any late result.
      try {
        if (!popup.closed && popup.document) popup.close();
      } catch {
        // The user must close a remote sign-in page in its own window.
      }
    }
  })();
  return { result, cancel, focus: () => popup.focus() };
}

export type Login = Awaited<ReturnType<typeof signIn>['result']>;
