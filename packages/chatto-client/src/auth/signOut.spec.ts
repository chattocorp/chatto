import { afterEach, describe, expect, it, vi } from 'vitest';
import type { RegisteredServer } from '../server/registry.js';
import {
  beginExplicitSignOutRedirect,
  cancelExplicitSignOutRedirect,
  isExplicitSignOutRedirectInProgress,
  ServerLogoutRejectedError,
  SIGN_OUT_TIMEOUT_MS,
  signOutServer,
  signOutServers
} from './signOut.js';

const remoteServer: RegisteredServer = {
  id: 'remote',
  url: 'https://remote.example.test',
  name: 'Remote',
  iconUrl: null,
  token: 'remote-token',
  userId: 'user-1',
  userLogin: 'alice',
  userDisplayName: 'Alice',
  userAvatarUrl: null,
  reauthRequiredAt: null,
  addedAt: 1
};

afterEach(() => {
  vi.useRealTimers();
  vi.unstubAllGlobals();
});

describe('signOutServer', () => {
  it('uses the guarded browser route for origin cookie logout', async () => {
    const fetchMock = vi.fn().mockResolvedValue(new Response('{}', { status: 200 }));
    vi.stubGlobal('fetch', fetchMock);

    await signOutServer({ ...remoteServer, token: null }, true);

    expect(fetchMock).toHaveBeenCalledWith('/auth/browser/logout', {
      method: 'POST',
      headers: expect.any(Headers),
      body: '{}',
      signal: expect.any(AbortSignal)
    });
    const headers = fetchMock.mock.calls[0]?.[1]?.headers as Headers;
    expect(headers.get('Content-Type')).toBe('application/json');
    expect(headers.get('X-Chatto-Authentication-Mode')).toBe('cookie');
  });

  it('sends the remote bearer and refresh credentials for session revocation', async () => {
    const fetchMock = vi.fn().mockResolvedValue(new Response('{}', { status: 200 }));
    vi.stubGlobal('fetch', fetchMock);

    await signOutServer({ ...remoteServer, refreshToken: 'remote-refresh-token' }, false);

    expect(fetchMock).toHaveBeenCalledWith('https://remote.example.test/auth/logout', {
      method: 'POST',
      redirect: 'error',
      credentials: 'omit',
      headers: {
        Authorization: 'Bearer remote-token',
        'Content-Type': 'application/json'
      },
      body: JSON.stringify({ refreshToken: 'remote-refresh-token' }),
      signal: expect.any(AbortSignal)
    });
  });

  it('aborts stale remote logout requests', async () => {
    vi.useFakeTimers();

    const fetchMock = vi.fn(
      (_url: string | URL | Request, init?: RequestInit) =>
        new Promise<Response>((_resolve, reject) => {
          init?.signal?.addEventListener('abort', () => {
            reject(new DOMException('The operation was aborted.', 'AbortError'));
          });
        })
    );
    vi.stubGlobal('fetch', fetchMock);

    const logoutError = signOutServer(remoteServer, false).catch((error) => error);
    await vi.advanceTimersByTimeAsync(SIGN_OUT_TIMEOUT_MS);

    await expect(logoutError).resolves.toMatchObject({ name: 'AbortError' });
    expect(fetchMock).toHaveBeenCalledWith(
      'https://remote.example.test/auth/logout',
      expect.objectContaining({
        method: 'POST',
        headers: { Authorization: 'Bearer remote-token' },
        signal: expect.any(AbortSignal)
      })
    );
  });

  it('rejects when the server cannot confirm revocation', async () => {
    vi.stubGlobal('fetch', vi.fn().mockResolvedValue(new Response('{}', { status: 503 })));

    await expect(signOutServer(remoteServer, false)).rejects.toEqual(
      new ServerLogoutRejectedError(503)
    );
  });
});

describe('signOutServer at the origin', () => {
  it('rejects when the origin cannot confirm the logout', async () => {
    vi.stubGlobal('fetch', vi.fn().mockResolvedValue(new Response('{}', { status: 500 })));
    await expect(signOutServer({ ...remoteServer, token: null }, true)).rejects.toBeInstanceOf(
      ServerLogoutRejectedError
    );
  });

  it('sends the refresh token of an origin bearer session in the body', async () => {
    const fetchMock = vi.fn().mockResolvedValue(new Response('{}', { status: 200 }));
    vi.stubGlobal('fetch', fetchMock);
    await signOutServer({ ...remoteServer, refreshToken: 'refresh' }, true);
    expect(fetchMock.mock.calls[0]?.[1]?.body).toBe(JSON.stringify({ refreshToken: 'refresh' }));
  });
});

describe('signOutServers', () => {
  it('signs out every server and ignores single failures', async () => {
    const fetchMock = vi
      .fn()
      .mockRejectedValueOnce(new Error('offline'))
      .mockResolvedValue(new Response('{}', { status: 200 }));
    vi.stubGlobal('fetch', fetchMock);
    await expect(
      signOutServers(
        [remoteServer, { ...remoteServer, id: 'origin', token: null }],
        (id) => id === 'origin'
      )
    ).resolves.toBeUndefined();
    expect(fetchMock).toHaveBeenCalledTimes(2);
    expect(fetchMock.mock.calls.map(([url]) => url)).toContain('/auth/browser/logout');
  });
});

describe('explicit sign-out redirect', () => {
  it('reports a redirect between its start and its cancellation', () => {
    expect(isExplicitSignOutRedirectInProgress()).toBe(false);
    beginExplicitSignOutRedirect();
    expect(isExplicitSignOutRedirectInProgress()).toBe(true);
    cancelExplicitSignOutRedirect();
    expect(isExplicitSignOutRedirectInProgress()).toBe(false);
  });
});

it.each([false, true])('sends allSessions only when requested (origin=%s)', async (origin) => {
  const fetchMock = vi.fn().mockResolvedValue(new Response('{}', { status: 200 }));
  vi.stubGlobal('fetch', fetchMock);
  await signOutServer(remoteServer, origin, { allSessions: true });
  expect(JSON.parse(fetchMock.mock.calls.at(-1)![1].body)).toEqual({ allSessions: true });
  fetchMock.mockClear();
  await signOutServer(remoteServer, origin);
  expect(fetchMock.mock.calls.at(-1)![1].body).toBe(origin ? '{}' : undefined);
});

it.each([false, true])('rejects unauthorized global sign-out (origin=%s)', async (origin) => {
  vi.stubGlobal('fetch', vi.fn().mockResolvedValue(new Response('{}', { status: 401 })));
  await expect(signOutServer(remoteServer, origin, { allSessions: true })).rejects.toEqual(
    new ServerLogoutRejectedError(401)
  );
});
