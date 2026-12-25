/** Popup OAuth for one remote registration. Only the registry stores credentials. */
import { sha256 } from 'js-sha256';
import type { ChattoClient } from '../client.js';
import type { Server } from '../server/server.js';
import type { CurrentUser } from './currentUser.js';
import type { AuthorizationWindowOptions } from './authorizationWindow.js';
import { getPublicServerInfo, type PublicServerInfo } from '../api/server.js';
import { batch, computed, signal, subscribe } from '../reactivity/index.js';
import { parseServerUrl } from '../util/serverUrl.js';
import { isLoopbackHostname } from '../util/runtimeOrigin.js';
import { authorizationRequestUrl, exchangeAuthorizationCode, randomOAuthValue } from './oauth.js';
import { OAuthPopupError, openOAuthPopup, requireAuthorizationCode } from './oauthPopup.js';
import { persistedBearerSession } from './bearerSession.js';
import { ServerLogoutRejectedError, signOutServer } from './signOut.js';

export { OAuthPopupError };
export type { OAuthErrorCode } from './oauthPopup.js';
export { completeBrowserAuthCallback } from './browserCallback.js';

/** One app's OAuth configuration. URLs are absolute, except for same-origin page paths. */
export interface BrowserAuthOptions {
  serverUrl: string;
  /** Public OAuth client identifier, normally your HTTPS client metadata URL. */
  clientId: string;
  /** Exact registered callback on the app's origin. */
  redirectUri: string;
  /** Optional separate launch page. Defaults to the callback page. */
  launchUri?: string;
  /** Bind to an existing registration instead of the default app and server pair. */
  serverId?: string;
  /** Opt in only for development servers on trusted networks. HTTP exposes credentials. */
  allowInsecureServer?: boolean;
  /** A desktop host can report actual closure after the popup detaches its opener. */
  onWindowClosed?: AuthorizationWindowOptions['onWindowClosed'];
}

/** Optional server-configured provider and its login hint. */
export interface BrowserSignInOptions {
  providerId?: string;
  loginHint?: string;
  signal?: AbortSignal;
}

export type BrowserAuthStatus =
  'signed-out' | 'restoring' | 'signed-in' | 'reauthentication-required';

/** Only a verified viewer is signed in. Interactive work preserves the existing session. */
export interface BrowserAuthState {
  readonly status: BrowserAuthStatus;
  readonly signingIn: boolean;
  readonly signingOut: boolean;
  readonly server: Server | null;
  readonly user: CurrentUser | null;
  readonly error: Error | null;
}

/** Keep remote bearer credentials separate from the page's cookie session. */
function configuration(options: BrowserAuthOptions) {
  if (typeof window === 'undefined') throw new Error('Browser authentication requires a window.');
  const url = parseServerUrl(options.serverUrl);
  const local = window.location.origin;
  if (
    url.origin === local ||
    url.href !== url.origin + '/' ||
    (url.protocol !== 'https:' &&
      !isLoopbackHostname(url.hostname) &&
      !options.allowInsecureServer) ||
    !options.clientId.trim()
  )
    throw new Error('Expected a remote Chatto origin and OAuth client ID.');
  function page(value: string) {
    if (!value) throw new Error('Expected an OAuth page URL.');
    // Custom schemes can have a null URL.origin. Check the actual scheme and host.
    const owner = new URL(local);
    const target = new URL(value, owner);
    if (
      !owner.host ||
      target.protocol !== owner.protocol ||
      target.host !== owner.host ||
      target.username ||
      target.password ||
      target.href.includes('#')
    )
      throw new Error('Expected a same-origin OAuth page without a fragment.');
    if (['code', 'error', 'state', 'iss'].some((key) => target.searchParams.has(key)))
      throw new Error('Reserved OAuth parameter in OAuth page URL.');
    return target.href;
  }
  const redirectUri = page(options.redirectUri);
  const clientId = options.clientId;
  // Stable across sign-out, when the registry clears the session's OAuth client ID.
  const id =
    options.serverId ?? 'oauth-' + sha256(JSON.stringify([url.origin, clientId])).slice(0, 32);
  return {
    id,
    origin: url.origin,
    clientId,
    redirectUri,
    launchUrl: page(options.launchUri ?? redirectUri)
  };
}

/** Bind to one server and start discovery. Call client.start() for recovery and realtime. */
export function createBrowserAuth(client: ChattoClient, options: BrowserAuthOptions) {
  const { id, origin, clientId, redirectUri, launchUrl } = configuration(options);
  const { registry } = client;
  const { onWindowClosed } = options;
  // Older device sessions can have no client ID. Allow a new sign-in, but
  // never expose or revoke another OAuth client's session.
  const matchesClient = (session: { oauthClientId?: string | null }) =>
    session.oauthClientId === clientId;
  // Recheck the binding on every read. A host may replace or remove a registration.
  const registration = () => {
    const server = registry.getServer(id);
    if (!server || registry.hasFixedToken(id) || parseServerUrl(server.url).origin !== origin)
      return;
    return server;
  };
  if (registry.getServer(id)) {
    if (!registration()) throw new Error('Incompatible OAuth registration.');
    registry.initServer(id);
  } else {
    if (options.serverId !== undefined) throw new Error('Unknown Chatto registration.');
    registry.addServer({
      id,
      url: origin,
      name: new URL(origin).host,
      iconUrl: null,
      addedAt: Date.now()
    });
  }
  const disposed = new AbortController();
  const signingIn = signal(false);
  const signingOut = signal(false);
  const failure = signal<Error | null>(null);
  const subscriptions = new Set<() => void>();
  let attempt: AbortController | undefined;
  function current() {
    if (disposed.signal.aborted) throw new Error('Browser authentication was disposed.');
    const server = client.server(id);
    if (!server || !registration()) throw new Error('Chatto registration changed.');
    return server;
  }
  current();

  const state = computed<BrowserAuthState>(() => {
    const session = registration();
    const store = session && client.server(id);
    const viewer = session && matchesClient(session) ? store?.currentUser : undefined;
    const user =
      session?.token &&
      session.reauthRequiredAt === null &&
      viewer?.verifiedUserId &&
      viewer.user?.id === viewer.verifiedUserId
        ? viewer.user
        : null;
    const status = !session?.token
      ? 'signed-out'
      : !matchesClient(session) || session.reauthRequiredAt !== null
        ? 'reauthentication-required'
        : user
          ? 'signed-in'
          : 'restoring';
    const error = failure.get() ?? viewer?.loadError ?? store?.serverInfo.error;
    return {
      status,
      signingIn: signingIn.get(),
      signingOut: signingOut.get(),
      user,
      server: user && store ? store : null,
      error: error instanceof Error ? error : null
    };
  });

  /** Public server profile and authProviders, shared with the server store. */
  async function discover(): Promise<PublicServerInfo> {
    const server = current();
    if (!server.serverInfo.discovery) await server.serverInfo.init();
    if (server !== current() || !server.serverInfo.discovery)
      throw new Error('Chatto discovery failed.', { cause: server.serverInfo.error });
    return server.serverInfo.discovery;
  }

  /** Wait for the saved viewer, without starting interactive authorization. */
  async function ready({ signal: external }: { signal?: AbortSignal } = {}): Promise<void> {
    const signal = external ? AbortSignal.any([external, disposed.signal]) : disposed.signal;
    signal.throwIfAborted();
    const server = current();
    if (state.get().status !== 'restoring') return;
    // A replacement may finish before the stale viewer request.
    const changed = Promise.withResolvers<void>();
    const abort = () => changed.reject(signal.reason);
    const detach = server.onDispose(changed.resolve);
    signal.addEventListener('abort', abort, { once: true });
    try {
      await Promise.race([server.currentUser.load(), changed.promise]);
    } finally {
      detach();
      signal.removeEventListener('abort', abort);
    }
    if (current() !== server) return ready({ signal });
    if (state.get().status === 'restoring') throw new Error('Could not restore the Chatto viewer.');
  }

  /** Cancel only an unfinished authorization. An installed session stays active. */
  function cancel() {
    attempt?.abort();
  }

  /** Open synchronously. A popup rejection must end even a pending discovery. */
  async function requestCode(
    options: BrowserSignInOptions,
    signal: AbortSignal,
    screenHint?: 'signup'
  ) {
    const state = randomOAuthValue(32);
    const verifier = randomOAuthValue(64);
    const popup = openOAuthPopup(state, { launchUrl, onWindowClosed });
    signal.addEventListener('abort', popup.cancel, { once: true });
    try {
      const prepare = async () => {
        // A cached endpoint may be offline. Fail while the popup can still be closed.
        const { authorizeUrl } = await getPublicServerInfo(origin, { signal }).catch(() => {
          throw new OAuthPopupError(
            'Chatto discovery failed. Check serverUrl and connectivity.',
            'failed',
            'discovery-failed'
          );
        });
        signal.throwIfAborted();
        const url = await authorizationRequestUrl({
          origin,
          clientId,
          redirectUri,
          state,
          verifier,
          authorizeUrl,
          screenHint,
          providerId: options.providerId,
          loginHint: options.loginHint
        }).catch(() => {
          throw new OAuthPopupError(
            'Could not prepare sign-in. Check the authorization endpoint and browser support for PKCE.',
            'failed',
            'request-failed'
          );
        });
        signal.throwIfAborted();
        await popup.navigate(url);
        return popup.response;
      };
      const response = await Promise.race([prepare(), popup.response]);
      signal.throwIfAborted();
      const code = requireAuthorizationCode(response, origin);
      return { code, verifier };
    } finally {
      signal.removeEventListener('abort', popup.cancel);
      popup.cancel();
    }
  }

  async function authorize(options: BrowserSignInOptions, screenHint?: 'signup'): Promise<Server> {
    const owner = current();
    if (signingOut.get()) throw new Error('Sign-out is in progress.');
    cancel();
    const original = registry.catalog.get(id)!;
    const operation = new AbortController();
    attempt = operation;
    const signal = options.signal
      ? AbortSignal.any([operation.signal, options.signal])
      : operation.signal;
    // Session termination replaces the store with a signed-out one. Keep
    // waiting in that case, but never overwrite a newer sign-in.
    const valid = computed(() => {
      const session = registration();
      const store = client.server(id);
      return !!session && !!store && (store === owner || !session.token);
    });
    const detach = subscribe(valid, () => {
      if (!valid.get()) operation.abort();
    });
    batch(() => {
      failure.set(null);
      signingIn.set(true);
    });
    try {
      signal.throwIfAborted();
      const { code, verifier } = await requestCode(options, signal, screenHint);
      signal.throwIfAborted();
      const { credentials, user } = await exchangeAuthorizationCode({
        origin,
        clientId,
        redirectUri,
        verifier,
        code,
        signal
      }).catch(() => {
        throw new OAuthPopupError(
          'Could not exchange the authorization code. Start a new sign-in.',
          'failed',
          'exchange-failed'
        );
      });
      const session = {
        ...persistedBearerSession(credentials),
        userId: user.id,
        userLogin: user.login,
        userDisplayName: user.displayName,
        userAvatarUrl: user.avatarUrl,
        reauthRequiredAt: null
      };
      // Replacement disposes the old store synchronously. Stop observing it first.
      detach();
      if (signal.aborted || !valid.get()) {
        void signOutServer({ ...original, ...session }, false).catch(() => {});
        throw new OAuthPopupError('Sign-in cancelled.', 'cancelled');
      }
      attempt = undefined;
      if (!registry.replaceServerAuthentication(id, session))
        throw new Error('Chatto registration changed.');
      return current();
    } catch (error) {
      if (signal.aborted) throw new OAuthPopupError('Sign-in cancelled.', 'cancelled');
      if (
        !(error instanceof OAuthPopupError && error.reason === 'cancelled') &&
        error instanceof Error
      )
        failure.set(error);
      throw error;
    } finally {
      detach();
      if (attempt === operation) attempt = undefined;
      if (!attempt) signingIn.set(false);
    }
  }

  return {
    get status() {
      return state.get().status;
    },
    get signingIn() {
      return signingIn.get();
    },
    get signingOut() {
      return signingOut.get();
    },
    get server() {
      return state.get().server;
    },
    get user() {
      return state.get().user;
    },
    get error() {
      return state.get().error;
    },
    ready,
    discover,
    cancel,
    /** Call from a user gesture. Returns the new store. Await server.ready() for the viewer. */
    signIn(options: BrowserSignInOptions = {}) {
      return authorize(options);
    },
    /** Request account creation through the same popup flow. */
    signUp(options: BrowserSignInOptions = {}) {
      return authorize(options, 'signup');
    },
    /** Clear this tab’s session even when offline. revoked reports confirmed server logout. */
    async signOut(options: { allSessions?: boolean } = {}) {
      const owner = current();
      if (signingOut.get()) throw new Error('Sign-out is in progress.');
      if (options.allSessions && !owner.serverInfo.supportsAllSessionsSignOut)
        throw new Error('Global sign-out is unavailable.');
      cancel();
      const session = registration();
      if (!session?.token) return { revoked: false };
      if (!matchesClient(session)) throw new Error('Session belongs to a different OAuth client.');
      batch(() => {
        failure.set(null);
        signingOut.set(true);
      });
      try {
        const response = await signOutServer(session, false, options).catch((error: unknown) => {
          if (options.allSessions || error instanceof ServerLogoutRejectedError) throw error;
          return null;
        });
        if (client.server(id) === owner) registry.clearServerAuthentication(id);
        return { revoked: response !== null };
      } catch (error) {
        if (error instanceof Error) failure.set(error);
        throw error;
      } finally {
        signingOut.set(false);
      }
    },
    /** Emit immediately and on updates. Values can repeat. Returns an unsubscribe function. */
    subscribe(listener: (value: BrowserAuthState) => void) {
      current();
      const stop = subscribe(state, () => listener(state.get()));
      const unsubscribe = () => {
        stop();
        subscriptions.delete(unsubscribe);
      };
      subscriptions.add(unsubscribe);
      try {
        listener(state.get());
      } catch (error) {
        unsubscribe();
        throw error;
      }
      return unsubscribe;
    },
    /** Stop listeners and cancel pending sign-in. Keep the client's session. */
    dispose() {
      for (const stop of subscriptions) stop();
      disposed.abort();
      cancel();
    }
  };
}

/** A browser auth controller bound to one Chatto client and remote server. */
export type BrowserAuth = ReturnType<typeof createBrowserAuth>;
