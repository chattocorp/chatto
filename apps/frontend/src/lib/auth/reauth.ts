import { desktopBrowserAuthorization, DESKTOP_CALLBACK } from '$lib/desktop/browserAuthorization';
import { authorizationWindowOptions } from '$lib/oauth/authorizationWindow';
import { goto, invalidateAll } from '$app/navigation';
import { resolve } from '$app/paths';
import { getPublicServerInfo } from '@chatto/client/api/server';
import { createBrowserAuth } from '@chatto/client/auth/browser';
import { requireAuthorizationCode, type OAuthPopup } from '@chatto/client/auth/oauthPopup';
import { client, serverRegistry } from '$lib/client';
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

/** Installed hosts use their own registered callback schemes. */
async function authorizeInstalled(
  server: RegisteredServer,
  state: string,
  desktop: OAuthPopup | undefined,
  providerId?: string,
  screenHint?: 'signup',
  loginHint?: string
): Promise<string> {
  const verifier = randomOAuthValue(64);
  const clientId = desktop ? DESKTOP_CLIENT_ID : MOBILE_CLIENT_ID;
  const redirectUri = desktop ? DESKTOP_CALLBACK : MOBILE_CALLBACK;
  if (desktop) abandonActiveFlows.set(server.url, desktop.cancel);
  try {
    const discovery = getPublicServerInfo(server.url, { signal: AbortSignal.timeout(10000) });
    const info = await (desktop
      ? Promise.race([discovery, desktop.response.then(() => discovery)])
      : discovery);
    const url = await authorizationRequestUrl({
      origin: server.url,
      authorizeUrl: info.authorizeUrl,
      clientId,
      redirectUri,
      state,
      verifier,
      providerId,
      loginHint,
      screenHint
    });
    if (desktop) await desktop.navigate(url);
    const response = desktop ? await desktop.response : await authorizeNatively(url, state);
    return completeServerOAuthFlow(
      { verifier, clientId, remoteUrl: server.url },
      requireAuthorizationCode(response, server.url),
      redirectUri
    );
  } catch (error) {
    desktop?.cancel();
    throw error;
  } finally {
    if (desktop && abandonActiveFlows.get(server.url) === desktop.cancel)
      abandonActiveFlows.delete(server.url);
  }
}

/** Bind only to the selected catalogue entry. Open before leaving the click handler. */
async function authorizeBrowser(
  server: RegisteredServer,
  providerId?: string,
  screenHint?: 'signup',
  loginHint?: string
): Promise<string> {
  const { launchUrl, onWindowClosed } = authorizationWindowOptions();
  const origin = new URL(server.url).origin;
  const auth = createBrowserAuth(client, {
    serverUrl: origin,
    serverId: server.id,
    clientId: oauthClientIdForLocation(window.location, origin),
    redirectUri: '/servers/callback?mode=popup',
    launchUri: launchUrl,
    onWindowClosed,
    // Preserve existing HTTP registrations on local development networks.
    allowInsecureServer: true
  });
  abandonActiveFlows.set(server.url, auth.cancel);
  try {
    const hints = { providerId, loginHint };
    const store = await (screenHint === 'signup' ? auth.signUp(hints) : auth.signIn(hints));
    return store.serverId;
  } finally {
    if (abandonActiveFlows.get(server.url) === auth.cancel) abandonActiveFlows.delete(server.url);
    auth.dispose();
  }
}

/**
 * Open a server after sign-in completes. When the current route already shows
 * the server, refresh its route data in place so the deep link uses the new session.
 */
async function openSignedInServer(serverId: string): Promise<void> {
  const store = serverRegistry.tryGetStore(serverId);
  if (!store) return;
  resumePushRegistrationAfterAuthentication(serverId);
  // Complete discovery before routing so the first transition includes the projection stream.
  await store.serverInfo.init();
  const server = serverRegistry.getServer(serverId);
  if (!server || serverRegistry.tryGetStore(serverId) !== store) return;
  const info = store.serverInfo.discovery;
  if (info)
    serverRegistry.updateRegistration(serverId, {
      name: info.name || server.name,
      iconUrl: info.iconUrl ?? server.iconUrl
    });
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
  serverRegistry.replaceServerAuthentication(server.id, {
    ...persistedCredentials,
    userId: user.id,
    userLogin: user.login,
    userDisplayName: user.displayName,
    userAvatarUrl: user.avatarUrl,
    reauthRequiredAt: null
  });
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
 * Sign in to `server` in its OAuth window. `providerId` starts that provider
 * directly; `loginHint` is the identity to use there, such as a known AT
 * Protocol handle (FDR-058).
 */
export async function startRemoteReauthentication(
  server: RegisteredServer,
  providerId?: string,
  screenHint?: 'signup',
  loginHint?: string
): Promise<void> {
  let id: string;
  const native = hasNativeAuthorization();
  if (native || window.chattoDesktop?.browserAuthorization) {
    const state = randomOAuthValue(32);
    const desktop = native ? undefined : desktopBrowserAuthorization(server.url, state);
    id = await authorizeInstalled(server, state, desktop, providerId, screenHint, loginHint);
  } else {
    id = await authorizeBrowser(server, providerId, screenHint, loginHint);
  }
  await openSignedInServer(id);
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
