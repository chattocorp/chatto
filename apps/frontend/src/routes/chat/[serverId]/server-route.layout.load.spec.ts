import { beforeEach, describe, expect, it, vi } from 'vitest';

const { mocks } = vi.hoisted(() => ({
  mocks: {
    saveReturnUrl: vi.fn(),
    serverId: 'origin' as string | null,
    origin: true,
    reauthRequiredAt: null as number | null,
    store: {
      currentUser: {
        loading: false,
        user: { id: 'viewer-1' } as { id: string } | undefined,
        load: vi.fn()
      }
    }
  }
}));

vi.mock('$lib/client', async () => ({
  ...(await import('$lib/test-utils/clientMock')).clientMockDefaults,
  serverRegistry: {
    tryGetStore: () => (mocks.serverId ? mocks.store : undefined),
    getServer: () =>
      mocks.serverId ? { id: mocks.serverId, reauthRequiredAt: mocks.reauthRequiredAt } : undefined,
    isOriginServer: () => mocks.origin
  }
}));

vi.mock('$app/paths', () => ({
  resolve: (path: string) => path
}));

vi.mock('$lib/auth/returnNavigation', () => ({
  saveReturnUrl: mocks.saveReturnUrl
}));

vi.mock('$lib/navigation', () => ({
  segmentToServerId: () => mocks.serverId
}));

import { load } from './+layout';

function routeLoad(
  user: { id: string } | null = { id: 'viewer-1' },
  setupRequired = false,
  path = '/chat/-/overview',
  roomId?: string,
  routeId = '/chat/[serverId]/overview'
) {
  return load({
    params: { serverId: '-', roomId },
    route: { id: routeId },
    parent: async () => ({ user, serverInfo: { setupRequired } }),
    url: new URL(path, 'https://chat.example.test')
  } as never);
}

describe('server route layout load', () => {
  beforeEach(() => {
    vi.clearAllMocks();
    mocks.serverId = 'origin';
    mocks.origin = true;
    mocks.reauthRequiredAt = null;
    mocks.store.currentUser.loading = false;
    mocks.store.currentUser.user = { id: 'viewer-1' };
    mocks.store.currentUser.load.mockResolvedValue(undefined);
  });

  it('allows the public report without replacing a guest return destination', async () => {
    await expect(
      routeLoad(null, false, '/chat/-/info#compatibility', undefined, '/chat/[serverId]/info')
    ).resolves.toEqual({ serverSegment: '-' });
    expect(mocks.saveReturnUrl).not.toHaveBeenCalled();
  });

  it('checks setup and registration before allowing public reports', async () => {
    const report = (setup: boolean) =>
      routeLoad(null, setup, '/chat/-/info', undefined, '/chat/[serverId]/info');
    await expect(report(true)).rejects.toMatchObject({ location: '/setup' });
    mocks.serverId = null;
    await expect(report(false)).rejects.toMatchObject({ location: '/login' });
  });

  it('still requires login for the origin overview', async () => {
    await expect(routeLoad(null)).rejects.toMatchObject({ location: '/login' });
    expect(mocks.saveReturnUrl).toHaveBeenCalledWith('/chat/-/overview');
  });

  it('opens setup for the origin before requiring authentication', async () => {
    await expect(routeLoad(null, true)).rejects.toMatchObject({ status: 302, location: '/setup' });
    expect(mocks.saveReturnUrl).not.toHaveBeenCalled();
  });

  it('allows an authenticated remote server while origin setup is pending', async () => {
    mocks.origin = false;
    mocks.serverId = 'remote';
    await expect(routeLoad(null, true)).resolves.toMatchObject({ serverSegment: '-' });
  });

  it('redirects an unresolved server before the layout component mounts', async () => {
    mocks.serverId = null;

    await expect(routeLoad()).rejects.toMatchObject({ status: 302, location: '/login' });
    expect(mocks.saveReturnUrl).toHaveBeenCalledWith('/chat/-/overview');
  });

  it('does not read the room param, so room switches do not re-run it', async () => {
    const params = new Proxy(
      { serverId: '-', roomId: 'room-1' },
      {
        get(target, key) {
          if (key === 'roomId') throw new Error('server layout load read params.roomId');
          return Reflect.get(target, key);
        }
      }
    );

    await expect(
      load({
        params,
        route: {
          get id() {
            throw new Error('signed-in load read route.id');
          }
        },
        parent: async () => ({ user: { id: 'viewer-1' }, serverInfo: { setupRequired: false } }),
        url: new URL('https://chat.example.test/chat/-/room-1')
      } as never)
    ).resolves.toEqual({ serverSegment: '-' });
  });

  it('uses the parent origin viewer without a second viewer request', async () => {
    await expect(routeLoad()).resolves.toMatchObject({ serverSegment: '-' });

    expect(mocks.store.currentUser.load).not.toHaveBeenCalled();
  });

  it.each(['/chat/-/room-1', '/chat/-/room-1/m/message-1?view=a%26b#reply'])(
    'keeps the guest destination %s through the login redirect',
    async (path) => {
      await expect(
        routeLoad(null, false, path, 'room-1', '/chat/[serverId]/[roomId]')
      ).rejects.toMatchObject({
        status: 302,
        location: '/login?' + new URLSearchParams({ redirect: path })
      });
      expect(mocks.saveReturnUrl).toHaveBeenCalledWith(path);
    }
  );

  it('waits for the initial remote viewer request before deciding access', async () => {
    mocks.serverId = 'remote';
    mocks.origin = false;
    mocks.store.currentUser.loading = true;
    mocks.store.currentUser.user = undefined;
    mocks.store.currentUser.load.mockImplementation(async () => {
      mocks.store.currentUser.loading = false;
      mocks.store.currentUser.user = { id: 'remote-viewer' };
    });

    await expect(routeLoad(null)).resolves.toMatchObject({ serverSegment: '-' });

    expect(mocks.store.currentUser.load).toHaveBeenCalledOnce();
    expect(mocks.saveReturnUrl).not.toHaveBeenCalled();
  });

  it('keeps a signed-out remote server on its route instead of the origin login', async () => {
    mocks.serverId = 'remote';
    mocks.origin = false;
    mocks.store.currentUser.loading = true;
    mocks.store.currentUser.user = undefined;

    await expect(routeLoad(null)).resolves.toMatchObject({ serverSegment: '-' });
    expect(mocks.store.currentUser.load).toHaveBeenCalledOnce();
    expect(mocks.saveReturnUrl).not.toHaveBeenCalled();
  });

  it('keeps the shell mounted for reauthentication recovery', async () => {
    mocks.reauthRequiredAt = Date.now();
    mocks.store.currentUser.user = undefined;

    await expect(routeLoad(null)).resolves.toMatchObject({ serverSegment: '-' });

    expect(mocks.saveReturnUrl).not.toHaveBeenCalled();
  });

  it('keeps the shell mounted when the initial remote viewer request requires reauthentication', async () => {
    mocks.serverId = 'remote';
    mocks.origin = false;
    mocks.store.currentUser.loading = true;
    mocks.store.currentUser.user = undefined;
    mocks.store.currentUser.load.mockImplementation(async () => {
      mocks.store.currentUser.loading = false;
      mocks.reauthRequiredAt = Date.now();
    });

    await expect(routeLoad(null)).resolves.toMatchObject({ serverSegment: '-' });

    expect(mocks.saveReturnUrl).not.toHaveBeenCalled();
  });
});
