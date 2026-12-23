import { desktopBrowserAuthorization, DESKTOP_CALLBACK } from '$lib/desktop/browserAuthorization';
import { authorizationWindowOptions } from '$lib/oauth/authorizationWindow';
import { goto, invalidateAll } from '$app/navigation';
import { resolve } from '$app/paths';
import { getPublicServerInfo, type PublicServerInfo } from '@chatto/client/api/server';
import {
  openOAuthPopup,
  type OAuthPopup,
  requireAuthorizationCode
} from '@chatto/client/auth/oauthPopup';
import { serverRegistry } from '$lib/client';
import { findServerByUrl } from '$lib/serverCatalogue';
import { getActiveServer } from '$lib/state/activeServer.svelte';
import type { RegisteredServer } from '@chatto/client/server/registry';
import { serverIdToSegment } from '$lib/navigation';
import { isLoopbackHostname } from '@chatto/client/util/runtimeOrigin';
import { LOOPBACK_OAUTH_CLIENT_ID } from '$lib/auth/loopbackClient';
import { resumePushRegistrationAfterAuthentication } from '$lib/notifications/pushRegistrationCoordinator';
import { saveReturnUrl } from './returnNavigation';
import { persistedBearerSession } from '@chatto/client/auth/bearerSession';
import {
  exchangeAuthorizationCode,
  authorizationRequestUrl,
  randomOAuthValue
} from '@chatto/client/auth/oauth';
import {
  authorizeNatively,
  hasNativeAuthorization,
  MOBILE_CALLBACK,
  MOBILE_CLIENT_ID
} from '$lib/desktop/nativeAuthorization';

const DESKTOP_CLIENT_ID = 'chatto://desktop';
const FRONTEND_CIMD_PATH = '/oauth/frontend-client-metadata.json';

/** Sign-in completed for a server that is no longer registered. */
class ServerNotRegisteredError extends Error {
  constructor() {
    super('The server is no longer registered.');
  }
}

/**
 * Sign in to the registered server at `serverUrl` and open it. Call this
 * synchronously from the user's action: the browser opens the sign-in window
 * before `serverInfo` settles. A rejected `serverInfo` closes the window and
 * rejects the returned promise with the same error. If the browser blocks the
 * window, the returned promise rejects with that error instead.
 */
async function runServerOAuthFlow(
  serverUrl: string,
  serverInfo: Promise<Pick<PublicServerInfo, 'name' | 'authorizeUrl' | 'iconUrl'>>,
  providerId?: string,
  screenHint?: 'signup',
  loginHint?: string
): Promise<void> {
  const verifier = randomOAuthValue(64);
  const state = randomOAuthValue(32);
  const native = hasNativeAuthorization();
  const desktop = native ? undefined : desktopBrowserAuthorization(serverUrl, state);
  const redirectUri = native
    ? MOBILE_CALLBACK
    : desktop
      ? DESKTOP_CALLBACK
      : `${window.location.origin}/servers/callback?mode=popup`;
  const clientId = native
    ? MOBILE_CLIENT_ID
    : desktop
      ? DESKTOP_CLIENT_ID
      : oauthClientIdForLocation(window.location, serverUrl);
  const requestUrl = (authorizeUrl: string) =>
    authorizationRequestUrl({
      origin: serverUrl,
      authorizeUrl,
      clientId,
      redirectUri,
      state,
      verifier,
      providerId,
      loginHint,
      screenHint
    });
  const complete = async (info: Awaited<typeof serverInfo>, code: string) => {
    const serverId = await completeServerOAuthFlow(
      {
        verifier,
        clientId,
        remoteUrl: serverUrl,
        serverName: info.name,
        serverIconUrl: info.iconUrl ?? null
      },
      code,
      redirectUri
    );
    await openSignedInServer(serverId);
  };
  if (native) {
    const info = await serverInfo;
    if (!info.authorizeUrl) throw new Error('This server does not support OAuth sign-in.');
    const response = await authorizeNatively(await requestUrl(info.authorizeUrl), state);
    return complete(info, requireAuthorizationCode(response, serverUrl));
  }
  // Open synchronously from the user's click before hashing the PKCE verifier;
  // otherwise browsers may treat the secondary window as an unsolicited popup.
  let popup: OAuthPopup;
  try {
    popup = desktop ?? openOAuthPopup(state, authorizationWindowOptions());
  } catch (error) {
    // The blocked window replaces any later server-data error.
    serverInfo.catch(() => {});
    throw error;
  }
  abandonActiveFlows.set(serverUrl, popup.cancel);
  const forget = () => {
    if (abandonActiveFlows.get(serverUrl) === popup.cancel) abandonActiveFlows.delete(serverUrl);
  };
  popup.response.then(forget, forget);
  try {
    // A deliberate close must end the attempt even while discovery is pending.
    // Both promises stay observed, including a late discovery failure.
    const info = await Promise.race([serverInfo, popup.response.then(() => serverInfo)]);
    if (!info.authorizeUrl) {
      throw new Error('This server does not support OAuth sign-in.');
    }
    await popup.navigate(await requestUrl(info.authorizeUrl));
    const code = requireAuthorizationCode(await popup.response, serverUrl);
    await complete(info, code);
  } catch (err) {
    popup.cancel();
    throw err;
  }
}

/**
 * Open a server after sign-in completes. When the current route already shows
 * the server, refresh its route data in place so the deep link uses the new session.
 */
async function openSignedInServer(serverId: string): Promise<void> {
  if (getActiveServer() === serverId) return invalidateAll();
  await goto(resolve('/chat/[serverId]', { serverId: serverIdToSegment(serverId) }));
}

/** Cancels the waiting popup flow of each server URL that has one. */
const abandonActiveFlows = new Map<string, () => void>();

/**
 * Stop waiting for the sign-in window of `serverUrl`. The user may have
 * closed it while the window handle could not report this.
 */
export function cancelServerOAuthFlow(serverUrl: string): void {
  abandonActiveFlows.get(serverUrl)?.();
}

/**
 * Exchange an authorization code for a bearer session and store the session
 * for the registered server at `flow.remoteUrl`. Returns the server's ID.
 * Sign-in starts only for a registered server, so this never registers one.
 *
 * @throws Error when no registered server matches `flow.remoteUrl`, for
 *   example because the user removed it while sign-in was open.
 */
export async function completeServerOAuthFlow(
  flow: {
    remoteUrl: string;
    serverName: string;
    serverIconUrl: string | null;
    verifier: string;
    clientId: string;
  },
  code: string,
  redirectUri: string
): Promise<string> {
  // Check before the exchange, so that no session is created for a server
  // that this client no longer knows.
  if (!findServerByUrl(flow.remoteUrl)) throw new ServerNotRegisteredError();

  const { credentials, user } = await exchangeAuthorizationCode({
    origin: flow.remoteUrl,
    code,
    verifier: flow.verifier,
    redirectUri,
    clientId: flow.clientId
  });
  const persistedCredentials = persistedBearerSession(credentials);

  // The user can remove the server while the exchange runs.
  const server = findServerByUrl(flow.remoteUrl);
  if (!server) throw new ServerNotRegisteredError();
  serverRegistry.updateRegistration(server.id, {
    name: flow.serverName || server.name,
    iconUrl: flow.serverIconUrl ?? server.iconUrl
  });
  serverRegistry.replaceServerAuthentication(server.id, {
    ...persistedCredentials,
    userId: user.id,
    userLogin: user.login,
    userDisplayName: user.displayName,
    userAvatarUrl: user.avatarUrl,
    reauthRequiredAt: null
  });
  resumePushRegistrationAfterAuthentication(server.id);
  // Complete discovery before routing to the server so the transport
  // coordinator can include its projection stream on the first route
  // transition.
  await serverRegistry.getStore(server.id).serverInfo.init();
  return server.id;
}

function isLoopbackServerUrl(serverUrl: string): boolean {
  try {
    return isLoopbackHostname(new URL(serverUrl).hostname);
  } catch {
    return false;
  }
}

/**
 * Choose the OAuth client identity that this frontend presents to `serverUrl`.
 * A loopback frontend uses the built-in loopback client only for a server that
 * is not local, because a local server can still fetch the frontend's CIMD
 * document. This keeps local servers without the built-in client working.
 */
export function oauthClientIdForLocation(
  location: Pick<Location, 'origin' | 'protocol' | 'host' | 'hostname'>,
  serverUrl: string
): string {
  if (location.protocol === 'chatto:' && location.host === 'desktop') {
    return DESKTOP_CLIENT_ID;
  }
  if (
    (location.protocol === 'http:' || location.protocol === 'https:') &&
    isLoopbackHostname(location.hostname) &&
    !isLoopbackServerUrl(serverUrl)
  ) {
    return LOOPBACK_OAUTH_CLIENT_ID;
  }
  return `${location.origin}${FRONTEND_CIMD_PATH}`;
}

/**
 * Sign in to a registered remote server in a separate window and open the
 * server when sign-in completes. Call this synchronously from the user's
 * action, so the browser allows the window. An optional provider ID hints at
 * one of the server's configured providers; the server validates the hint.
 * The signup screen hint opens registration on servers that support it.
 */
/**
 * Sign in to `server` in its OAuth window. `providerId` starts that provider
 * directly; `loginHint` is the identity to use there, such as a known AT
 * Protocol handle (FDR-058).
 */
export function startRemoteReauthentication(
  server: RegisteredServer,
  providerId?: string,
  screenHint?: 'signup',
  loginHint?: string
): Promise<void> {
  const serverInfo = getPublicServerInfo(server.url, { signal: AbortSignal.timeout(10000) }).then(
    (info) => ({
      name: info.name || server.name,
      authorizeUrl: info.authorizeUrl,
      iconUrl: info.iconUrl ?? server.iconUrl
    })
  );
  return runServerOAuthFlow(server.url, serverInfo, providerId, screenHint, loginHint);
}

export function beginOriginReauthentication(returnPath?: string): void {
  const path = returnPath ?? window.location.pathname + window.location.search;
  saveReturnUrl(path);
  serverRegistry.clearOriginAuthentication();

  const redirect =
    resolve('/login') +
    '?' +
    new URLSearchParams({
      redirect: path
    });
  // eslint-disable-next-line svelte/no-navigation-without-resolve -- base route is resolved above; query parameters preserve the current app path
  void goto(redirect, { invalidateAll: true });
}
