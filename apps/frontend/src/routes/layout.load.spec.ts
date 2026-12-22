import { beforeEach, describe, expect, it, vi } from 'vitest';

const { mocks } = vi.hoisted(() => ({
  mocks: {
    preloadPublicLocaleMessages: vi.fn(),
    getPublicServerInfo: vi.fn(),
    loadCurrentUser: vi.fn(),
    isBackendCapableOrigin: vi.fn(),
    init: vi.fn(),
    registerOriginServer: vi.fn(),
    settleOriginUnauthenticated: vi.fn()
  }
}));

vi.mock('$lib/client', async () => ({
  ...(await import('$lib/test-utils/clientMock')).clientMockDefaults,
  serverRegistry: {
    init: mocks.init,
    settleOriginUnauthenticated: mocks.settleOriginUnauthenticated
  }
}));

vi.mock('$lib/serverCatalogue', () => ({
  reconcilePreconfiguredServers: vi.fn(),
  registerOriginServer: mocks.registerOriginServer
}));

vi.mock('$lib/i18n/messages', () => ({
  preloadPublicLocaleMessages: mocks.preloadPublicLocaleMessages
}));

vi.mock('@chatto/client/api/server', () => ({
  getPublicServerInfo: mocks.getPublicServerInfo
}));

vi.mock('$lib/auth/loadAuth', () => ({
  loadCurrentUser: mocks.loadCurrentUser
}));

vi.mock('@chatto/client/util/runtimeOrigin', () => ({
  isBackendCapableOrigin: mocks.isBackendCapableOrigin
}));

import { load } from './+layout';

const serverInfo = {
  name: 'Example server',
  iconUrl: null
};

describe('root layout load', () => {
  beforeEach(() => {
    vi.clearAllMocks();
    mocks.preloadPublicLocaleMessages.mockResolvedValue(undefined);
    mocks.getPublicServerInfo.mockResolvedValue(serverInfo);
    mocks.loadCurrentUser.mockResolvedValue({ id: 'viewer-1' });
    mocks.isBackendCapableOrigin.mockReturnValue(true);
    mocks.registerOriginServer.mockResolvedValue(undefined);
  });

  it.each(['/setup', '/chat/servers', '/chat/remote/overview'])(
    'keeps %s available while the origin needs setup',
    async (path) => {
      const pending = { ...serverInfo, setupRequired: true };
      mocks.getPublicServerInfo.mockResolvedValue(pending);
      mocks.loadCurrentUser.mockResolvedValue(null);
      await expect(
        load({ depends: vi.fn(), url: new URL(path, 'https://chat.example.test') } as never)
      ).resolves.toMatchObject({ serverInfo: pending, user: null });
      expect(mocks.registerOriginServer).toHaveBeenCalledWith({ serverInfo: pending });
    }
  );

  it('initialises and settles the registry before child routes load', async () => {
    const result = await load({
      depends: vi.fn(),
      url: new URL('https://chat.example.test/chat/-')
    } as never);

    expect(mocks.init).toHaveBeenCalledOnce();
    expect(mocks.registerOriginServer).toHaveBeenCalledWith({ signedIn: true, serverInfo });
    expect(mocks.settleOriginUnauthenticated).not.toHaveBeenCalled();
    expect(result).toMatchObject({ serverInfo, user: { id: 'viewer-1' } });
  });

  it('settles an unauthenticated origin after the discovery result is available', async () => {
    mocks.loadCurrentUser.mockResolvedValue(null);

    await load({ depends: vi.fn(), url: new URL('https://chat.example.test/chat/-') } as never);

    expect(mocks.registerOriginServer).toHaveBeenCalledWith({ signedIn: false, serverInfo });
    expect(mocks.settleOriginUnauthenticated).not.toHaveBeenCalled();
  });

  it('keeps a second discovery probe available after an initial request fails', async () => {
    mocks.getPublicServerInfo.mockResolvedValue(null);
    mocks.loadCurrentUser.mockResolvedValue(null);

    await load({ depends: vi.fn(), url: new URL('https://chat.example.test/chat/-') } as never);

    expect(mocks.registerOriginServer).toHaveBeenCalledWith({ signedIn: false, serverInfo: null });
  });
});
