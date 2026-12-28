import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { createBrowserAuth, type BrowserAuth } from './browser.js';
import { createClient, type ChattoClient } from '../client.js';
import {
  OAUTH_POPUP_RESPONSE_TYPE,
  OAuthPopupError,
  type OAuthPopupResponse
} from './oauthPopup.js';
import { emptyServerSession } from '../server/sessions.js';

const mocks = vi.hoisted(() => ({ discover: vi.fn(), viewer: vi.fn(), open: vi.fn() }));
vi.mock('../api/server.js', async (original) => ({
  ...(await original<typeof import('../api/server.js')>()),
  getPublicServerInfo: mocks.discover
}));
vi.mock('../api/viewer.js', async (original) => ({
  ...(await original<typeof import('../api/viewer.js')>()),
  getCurrentUserViaConnect: mocks.viewer
}));
vi.mock('./oauthPopup.js', async (original) => ({
  ...(await original<typeof import('./oauthPopup.js')>()),
  openOAuthPopup: mocks.open
}));

const config = {
  serverUrl: 'https://chat.example',
  clientId: 'https://app.example/client.json',
  redirectUri: '/callback?mode=popup'
};
const profile = {
  name: 'Example',
  version: '0.6.0',
  authorizeUrl: '/oauth/authorize',
  authProviders: [{ id: 'example' }]
};
const viewer = { id: 'viewer', login: 'test', displayName: 'Test' };
function tokens(token = 'token') {
  return Response.json({
    access_token: token,
    refresh_token: 'refresh-' + token,
    expires_in: 900,
    refresh_token_expires_in: 3600,
    user: viewer
  });
}

let client: ChattoClient;
let auth: BrowserAuth;
const request = vi.fn();
const navigate = vi.fn();
beforeEach(() => {
  localStorage.clear();
  client = createClient({ storage: 'device' });
  mocks.discover.mockReset().mockResolvedValue(profile);
  mocks.viewer.mockReset().mockResolvedValue(viewer);
  request.mockReset().mockImplementation(() => Promise.resolve(tokens()));
  vi.stubGlobal('fetch', request);
  navigate.mockReset();
  mocks.open.mockReset().mockImplementation((state: string) => {
    const reply = Promise.withResolvers<OAuthPopupResponse>();
    return {
      response: reply.promise,
      cancel: () => reply.reject(new OAuthPopupError('Cancelled', 'cancelled')),
      navigate: async (url: string) => {
        navigate(new URL(url));
        reply.resolve({
          state,
          type: OAUTH_POPUP_RESPONSE_TYPE,
          code: 'code',
          iss: config.serverUrl
        });
      }
    };
  });
});
afterEach(() => {
  auth?.dispose();
  client.close();
  vi.unstubAllGlobals();
  vi.restoreAllMocks();
  localStorage.clear();
});
function reload() {
  auth.dispose();
  client.close();
  client = createClient({ storage: 'device' });
  auth = createBrowserAuth(client, config);
}

describe('browser OAuth controller', () => {
  it('opens synchronously, forwards signup hints, and restores only a verified viewer', async () => {
    auth = createBrowserAuth(client, config);
    await auth.ready();
    expect(auth.status).toBe('signed-out');
    expect(mocks.open).not.toHaveBeenCalled();
    expect((await auth.discover()).authProviders).toEqual(profile.authProviders);
    const progress: string[] = [];
    const stop = auth.subscribe((s) => progress.push(s.signingIn ? 'pending' : s.status));
    const result = auth.signUp({ providerId: 'example', loginHint: 'test' });
    expect(mocks.open).toHaveBeenCalledWith(expect.any(String), {
      launchUrl: window.location.origin + config.redirectUri
    });
    const server = await result;
    await auth.ready();
    expect(auth.server).toBe(server);
    expect(auth.user?.id).toBe(viewer.id);
    expect(progress).toContain('pending');
    expect(progress.at(-1)).toBe('signed-in');
    const url = navigate.mock.calls[0][0] as URL;
    expect(url.searchParams.get('screen_hint')).toBe('signup');
    expect(url.searchParams.get('provider_id')).toBe('example');
    expect(url.searchParams.get('login_hint')).toBe('test');
    expect(url.searchParams.get('redirect_uri')).toBe(window.location.origin + config.redirectUri);
    expect(client.registry.getServer(server.serverId)?.oauthClientId).toBe(config.clientId);
    stop();
    const pending = Promise.withResolvers<typeof viewer>();
    mocks.viewer.mockReturnValueOnce(pending.promise);
    reload();
    expect(auth.status).toBe('restoring');
    expect(auth.user).toBeNull();
    const wait = auth.ready();
    pending.resolve(viewer);
    await wait;
    expect(auth.status).toBe('signed-in');
    expect(mocks.open).toHaveBeenCalledTimes(1);
    expect(await auth.signOut()).toEqual({ revoked: true });
    expect(request.mock.calls.at(-1)?.[0]).toBe(config.serverUrl + '/auth/logout');
    expect(auth.status).toBe('signed-out');
    reload();
    expect(client.registry.servers).toHaveLength(1);
    expect(auth.status).toBe('signed-out');
  });

  it('keeps other persisted registrations dormant and isolates client IDs', async () => {
    auth = createBrowserAuth(client, config);
    const first = await auth.signIn();
    await auth.ready();
    auth.dispose();
    client.close();
    client = createClient({ storage: 'device' });
    mocks.viewer.mockClear();
    auth = createBrowserAuth(client, { ...config, clientId: 'https://app.example/second.json' });
    expect(auth.status).toBe('signed-out');
    expect(client.server(first.serverId)).toBeUndefined();
    expect(mocks.viewer).not.toHaveBeenCalled();
  });

  it.each([null, 'different'])(
    'allows reauthentication for saved client ID %s',
    async (oauthClientId) => {
      client.registry.addServer({
        id: 'saved',
        url: config.serverUrl + '/',
        name: 'Saved',
        iconUrl: null,
        addedAt: 0
      });
      client.registry.replaceServerAuthentication('saved', {
        ...emptyServerSession(),
        token: 'previous',
        oauthClientId
      });
      auth = createBrowserAuth(client, { ...config, serverId: 'saved' });
      await auth.ready();
      expect(auth.status).toBe('reauthentication-required');
      expect(auth.server).toBeNull();
      expect(auth.user).toBeNull();
      await expect(auth.signOut()).rejects.toThrow('different OAuth client');
      mocks.discover.mockRejectedValueOnce(new Error('offline'));
      await expect(auth.signIn()).rejects.toMatchObject({
        reason: 'failed',
        code: 'discovery-failed'
      });
      expect(client.registry.getServer('saved')?.token).toBe('previous');
      await auth.signIn();
      await auth.ready();
      expect(auth.status).toBe('signed-in');
    }
  );

  it('checks live discovery even with a cached profile', async () => {
    auth = createBrowserAuth(client, config);
    await auth.discover();
    mocks.discover.mockRejectedValueOnce(new Error('offline'));
    await expect(auth.signIn()).rejects.toMatchObject({
      reason: 'failed',
      code: 'discovery-failed'
    });
    expect(navigate).not.toHaveBeenCalled();
  });

  it('distinguishes request preparation and exchange failures without exposing response text', async () => {
    auth = createBrowserAuth(client, config);
    await auth.discover();
    mocks.discover.mockResolvedValueOnce({
      ...profile,
      authorizeUrl: 'https://other.example/authorize'
    });
    await expect(auth.signUp()).rejects.toMatchObject({ code: 'request-failed' });
    expect(navigate).not.toHaveBeenCalled();
    request.mockResolvedValueOnce(new Response('private response', { status: 400 }));
    await expect(auth.signIn()).rejects.toMatchObject({
      reason: 'failed',
      code: 'exchange-failed'
    });
    expect(auth.error?.message).not.toContain('private response');
    expect(auth.error?.cause).toBeUndefined();
  });

  it('keeps untrusted callback text out of the stored error', async () => {
    auth = createBrowserAuth(client, config);
    mocks.open.mockImplementationOnce((state: string) => ({
      response: Promise.resolve({
        state,
        type: OAUTH_POPUP_RESPONSE_TYPE,
        iss: config.serverUrl,
        error: 'access_denied',
        errorDescription: 'private description'
      }),
      navigate: vi.fn(),
      cancel: vi.fn()
    }));
    await expect(auth.signIn()).rejects.toMatchObject({ reason: 'failed', code: 'access-denied' });
    expect(auth.error?.message).not.toContain('private description');
    expect(auth.error?.cause).toBeUndefined();
    expect(request).not.toHaveBeenCalled();
  });

  it('supports opt-in HTTP and desktop window events on a custom scheme', async () => {
    vi.stubGlobal(
      'window',
      Object.assign(new EventTarget(), { location: { origin: 'chatto://desktop' } })
    );
    const onWindowClosed = vi.fn();
    auth = createBrowserAuth(client, {
      ...config,
      serverUrl: 'http://chat.example',
      allowInsecureServer: true,
      onWindowClosed
    });
    mocks.open.mockImplementationOnce(() => {
      throw new Error('blocked');
    });
    await expect(auth.signIn()).rejects.toThrow('blocked');
    expect(mocks.open).toHaveBeenCalledWith(expect.any(String), {
      launchUrl: 'chatto://desktop/callback?mode=popup',
      onWindowClosed
    });
    expect(() =>
      createBrowserAuth(client, { ...config, redirectUri: 'chatto://other/callback' })
    ).toThrow('same-origin');
  });

  it('does not overwrite a newer sign-in when the exchange finishes late', async () => {
    auth = createBrowserAuth(client, config);
    const server = await auth.signIn();
    const pending = Promise.withResolvers<Response>();
    request.mockReturnValueOnce(pending.promise);
    const result = auth.signIn();
    await vi.waitFor(() => expect(request).toHaveBeenCalledTimes(2));
    client.registry.replaceServerAuthentication(server.serverId, {
      ...emptyServerSession(),
      token: 'newer',
      oauthClientId: config.clientId
    });
    pending.resolve(tokens('late'));
    await expect(result).rejects.toMatchObject({ reason: 'cancelled' });
    expect(client.registry.getServer(server.serverId)?.token).toBe('newer');
    expect(request.mock.calls[2][0]).toBe(config.serverUrl + '/auth/logout');
  });

  it('keeps waiting through session termination but stops on removal', async () => {
    auth = createBrowserAuth(client, config);
    const first = await auth.signIn();
    const next = auth.signIn();
    client.registry.clearServerAuthentication(first.serverId);
    expect((await next).serverId).toBe(first.serverId);
    const last = auth.signIn();
    client.registry.removeServer(first.serverId);
    await expect(last).rejects.toMatchObject({ reason: 'cancelled' });
    expect(request).toHaveBeenCalledTimes(2);
  });

  it('replaces the server on reauthentication and preserves it when sign-in fails', async () => {
    auth = createBrowserAuth(client, config);
    const first = await auth.signIn();
    await auth.ready();
    mocks.open.mockImplementationOnce(() => {
      throw new OAuthPopupError('blocked', 'blocked');
    });
    await expect(auth.signIn()).rejects.toMatchObject({ reason: 'blocked' });
    expect(auth.server).toBe(first);
    expect(auth.error).toBeInstanceOf(OAuthPopupError);
    client.registry.handleAuthenticationRequired(first.serverId);
    expect(auth.status).toBe('reauthentication-required');
    expect(auth.user).toBeNull();
    const next = await auth.signIn();
    await auth.ready();
    expect(first.closed).toBe(true);
    expect(auth.server).toBe(next);
    expect(auth.error).toBeNull();
    client.registry.clearServerAuthentication(next.serverId);
    expect(auth.status).toBe('signed-out');
  });

  it('cancels during discovery and ignores late completion', async () => {
    const pending = Promise.withResolvers<typeof profile>();
    auth = createBrowserAuth(client, config);
    await auth.discover();
    mocks.discover.mockReturnValueOnce(pending.promise);
    const first = auth.signIn();
    const second = auth.signIn();
    await expect(first).rejects.toMatchObject({ reason: 'cancelled' });
    expect(auth.signingIn).toBe(true);
    pending.resolve(profile);
    await second;
    expect(navigate).toHaveBeenCalledOnce();
    expect(request).toHaveBeenCalledOnce();
  });

  it.each(['cancel', 'dispose', 'abort', 'close'] as const)(
    'fences an exchange that resolves after %s',
    async (action) => {
      auth = createBrowserAuth(client, config);
      const pending = Promise.withResolvers<Response>();
      request.mockReturnValueOnce(pending.promise);
      const controller = new AbortController();
      const result = auth.signIn({ signal: controller.signal });
      await vi.waitFor(() => expect(request).toHaveBeenCalledOnce());
      if (action === 'close') client.close();
      else if (action === 'abort') controller.abort();
      else auth[action]();
      pending.resolve(tokens());
      await expect(result).rejects.toMatchObject({ reason: 'cancelled' });
      expect(auth.server).toBeNull();
      expect(request.mock.calls[1][0]).toBe(config.serverUrl + '/auth/logout');
    }
  );

  it('leaves a replacement session intact when logout finishes late', async () => {
    auth = createBrowserAuth(client, config);
    const server = await auth.signIn();
    await auth.ready();
    const pending = Promise.withResolvers<Response>();
    request.mockReturnValueOnce(pending.promise);
    const result = auth.signOut();
    expect(auth.signingOut).toBe(true);
    client.registry.replaceServerAuthentication(server.serverId, {
      ...emptyServerSession(),
      token: 'new',
      refreshToken: 'new-refresh',
      oauthClientId: config.clientId
    });
    pending.resolve(new Response());
    await result;
    expect(client.registry.getServer(server.serverId)?.token).toBe('new');
  });

  it('clears saved credentials when offline without claiming server revocation', async () => {
    auth = createBrowserAuth(client, config);
    await auth.signIn();
    await auth.ready();
    request.mockRejectedValueOnce(new TypeError('offline'));
    expect(await auth.signOut()).toEqual({ revoked: false });
    expect(auth.status).toBe('signed-out');
    reload();
    expect(auth.status).toBe('signed-out');
  });

  it('does not silently downgrade global logout or clear a rejected logout', async () => {
    auth = createBrowserAuth(client, config);
    await auth.signIn();
    await auth.ready();
    await expect(auth.signOut({ allSessions: true })).rejects.toThrow('unavailable');
    request.mockResolvedValueOnce(new Response(null, { status: 503 }));
    await expect(auth.signOut()).rejects.toThrow('503');
    expect(auth.status).toBe('signed-in');
  });

  it('keeps a transient viewer failure retryable', async () => {
    vi.spyOn(console, 'error').mockImplementation(() => {});
    mocks.viewer.mockRejectedValue(new Error('offline'));
    auth = createBrowserAuth(client, config);
    await auth.signIn();
    await expect(auth.ready()).rejects.toThrow('restore');
    expect(auth.status).toBe('restoring');
    expect(auth.error?.message).toBe('offline');
    mocks.viewer.mockResolvedValue(viewer);
    await auth.ready();
    expect(auth.status).toBe('signed-in');
    expect(auth.error).toBeNull();
  });

  it('lets sign-out settle a pending restoration without accepting a stale viewer', async () => {
    auth = createBrowserAuth(client, config);
    const pending = Promise.withResolvers<typeof viewer>();
    mocks.viewer.mockReturnValueOnce(pending.promise);
    await auth.signIn();
    const ready = auth.ready();
    await auth.signOut();
    await ready;
    pending.resolve(viewer);
    await pending.promise;
    expect(auth.status).toBe('signed-out');
    expect(auth.user).toBeNull();
  });

  it('keeps a late renewal from restoring a signed-out session', async () => {
    auth = createBrowserAuth(client, config);
    const server = await auth.signIn();
    await auth.ready();
    const pending = Promise.withResolvers<Response>();
    request.mockReturnValueOnce(pending.promise);
    const renewal = client.registry.renewServerAuthentication(server.serverId, true);
    await vi.waitFor(() => expect(request).toHaveBeenCalledTimes(2));
    await auth.signOut();
    pending.resolve(tokens('rotated'));
    await renewal;
    reload();
    expect(auth.status).toBe('signed-out');
  });

  it('releases subscriptions without ending the session', async () => {
    auth = createBrowserAuth(client, config);
    await auth.signIn();
    await auth.ready();
    const listener = vi.fn();
    auth.subscribe(listener);
    auth.dispose();
    expect(client.registry.servers[0].token).toBe('token');
    await expect(auth.signIn()).rejects.toThrow('disposed');
    client.close();
    expect(listener).toHaveBeenCalledOnce();
  });

  it.each([
    { serverUrl: window.location.origin },
    { serverUrl: 'http://chat.example' },
    { serverUrl: 'https://chat.example/path' },
    { clientId: '' },
    { redirectUri: 'https://other.example/callback' },
    { launchUri: '/launch#fragment' },
    { launchUri: '/launch?code=x' },
    { redirectUri: '/callback?state=x' },
    { serverId: 'absent' }
  ])('rejects invalid configuration before discovery %o', (patch) => {
    expect(() => createBrowserAuth(client, { ...config, ...patch })).toThrow();
    expect(mocks.discover).not.toHaveBeenCalled();
  });
});
