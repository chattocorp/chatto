import { ReadStateStore } from '@chatto/client/server/readState';
import { beforeEach, describe, expect, it, vi } from 'vitest';

const { mocks } = vi.hoisted(() => ({
  mocks: {
    markRoomAsRead: vi.fn(),
    markServerAsRead: vi.fn(),
    serverInfo: { supportsMarkServerRead: true },
    commit: vi.fn(),
    rollback: vi.fn(),
    beginOptimisticRead: vi.fn(),
    resolveUnknownUnread: vi.fn()
  }
}));

// The store mock also carries the frontend UI state of its server.
vi.mock(
  '$lib/state/servers/serverUi',
  async () => (await import('$lib/test-utils/serverUiMock')).serverUiIsStore
);

vi.mock('$lib/client', async () => ({
  ...(await import('$lib/test-utils/clientMock')).clientMockDefaults,
  serverRegistry: {
    getStore: () => ({
      serverInfo: mocks.serverInfo,
      readState: new ReadStateStore(
        serverConnectionManager.getClient('remote'),
        () => 0,
        () => {}
      ),
      roomUnread: {
        beginOptimisticRead: mocks.beginOptimisticRead,
        resolveUnknownUnread: mocks.resolveUnknownUnread
      }
    })
  },
  serverConnectionManager: {
    getClient: () => ({
      serverId: 'remote',
      connectBaseUrl: 'https://remote.example.test/api/connect',
      bearerToken: 'token',
      getAPI: (factory: (config: unknown) => unknown) => factory({})
    })
  }
}));

vi.mock('@chatto/client/api/readState', () => ({
  createReadStateAPI: () => ({
    markRoomAsRead: mocks.markRoomAsRead,
    markServerAsRead: mocks.markServerAsRead
  })
}));

import { serverConnectionManager } from '$lib/client';
import { markNavigationRoomAsRead, markNavigationServerAsRead } from './readActions';

beforeEach(() => {
  mocks.serverInfo.supportsMarkServerRead = true;
  vi.clearAllMocks();
  mocks.beginOptimisticRead.mockReturnValue({
    commit: mocks.commit,
    rollback: mocks.rollback
  });
  mocks.markRoomAsRead.mockResolvedValue({ lastReadAt: null, previousLastReadAt: null });
});

describe('navigation read actions', () => {
  it('commits an optimistic room read after the API succeeds', async () => {
    await expect(markNavigationRoomAsRead('remote', 'room-1')).resolves.toBe(true);

    expect(mocks.beginOptimisticRead).toHaveBeenCalledWith('room-1');
    expect(mocks.markRoomAsRead).toHaveBeenCalledWith(
      { roomId: 'room-1', includeThreads: true },
      { signal: undefined }
    );
    expect(mocks.commit).toHaveBeenCalledOnce();
    expect(mocks.rollback).not.toHaveBeenCalled();
  });

  it('rolls an optimistic room read back after the API fails', async () => {
    const consoleError = vi.spyOn(console, 'error').mockImplementation(() => undefined);
    mocks.markRoomAsRead.mockRejectedValue(new Error('offline'));

    await expect(markNavigationRoomAsRead('remote', 'room-1')).resolves.toBe(false);

    expect(mocks.rollback).toHaveBeenCalledOnce();
    expect(mocks.commit).not.toHaveBeenCalled();
    consoleError.mockRestore();
  });

  it('does not send a command or fall back to room reads without support', async () => {
    mocks.serverInfo.supportsMarkServerRead = false;
    await expect(markNavigationServerAsRead('remote')).resolves.toBe(false);
    expect(mocks.markServerAsRead).not.toHaveBeenCalled();
    expect(mocks.markRoomAsRead).not.toHaveBeenCalled();
    expect(mocks.resolveUnknownUnread).not.toHaveBeenCalled();
  });

  it('uses one server command without listing or mutating individual rooms', async () => {
    await expect(markNavigationServerAsRead('remote')).resolves.toBe(true);
    expect(mocks.markServerAsRead).toHaveBeenCalledOnce();
    expect(mocks.markRoomAsRead).not.toHaveBeenCalled();
    expect(mocks.resolveUnknownUnread).toHaveBeenCalledOnce();
  });

  it('keeps unread state when the server command fails', async () => {
    mocks.markServerAsRead.mockRejectedValueOnce(new Error('offline'));
    const consoleError = vi.spyOn(console, 'error').mockImplementation(() => undefined);
    try {
      await expect(markNavigationServerAsRead('remote')).resolves.toBe(false);
      expect(mocks.resolveUnknownUnread).not.toHaveBeenCalled();
    } finally {
      consoleError.mockRestore();
    }
  });
});
