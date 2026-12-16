import { ReadStateStore } from '@chatto/client/server/readState';
import { beforeEach, describe, expect, it, vi } from 'vitest';

const { mocks } = vi.hoisted(() => ({
  mocks: {
    markRoomAsRead: vi.fn(),
    listRooms: vi.fn(),
    commit: vi.fn(),
    rollback: vi.fn(),
    beginOptimisticRead: vi.fn(),
    captureSnapshotRevision: vi.fn().mockReturnValue(7),
    updateRooms: vi.fn(),
    resolveUnknownUnread: vi.fn()
  }
}));

// The store mock also carries the frontend UI state of its server.
vi.mock(
  '$lib/state/server/serverUi',
  async () => (await import('$lib/test-utils/serverUiMock')).serverUiIsStore
);

vi.mock('$lib/client', async () => ({
  ...(await import('$lib/test-utils/clientMock')).clientMockDefaults,
  serverRegistry: {
    getStore: () => ({
      readState: new ReadStateStore(
        serverConnectionManager.getClient('remote'),
        () => 0,
        () => {}
      ),
      roomUnread: {
        beginOptimisticRead: mocks.beginOptimisticRead,
        captureSnapshotRevision: mocks.captureSnapshotRevision,
        updateRooms: mocks.updateRooms,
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
  createReadStateAPI: () => ({ markRoomAsRead: mocks.markRoomAsRead })
}));

vi.mock('@chatto/client/api/roomDirectory', () => ({
  RoomDirectoryScope: { ALL: 1 },
  createRoomDirectoryAPI: () => ({ listRooms: mocks.listRooms })
}));

import { serverConnectionManager } from '$lib/client';
import { markNavigationRoomAsRead, markNavigationServerAsRead } from './readActions';

beforeEach(() => {
  vi.clearAllMocks();
  mocks.beginOptimisticRead.mockReturnValue({
    commit: mocks.commit,
    rollback: mocks.rollback
  });
  mocks.markRoomAsRead.mockResolvedValue({ lastReadAt: null, previousLastReadAt: null });
  mocks.listRooms.mockResolvedValue([]);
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

  it('includes threads even without a room dot and skips inaccessible rooms', async () => {
    const rooms = [
      { id: 'room-1', isMember: true, hasUnread: true },
      { id: 'room-2', isMember: true, hasUnread: false },
      { id: 'room-3', isMember: false, hasUnread: true },
      { id: 'room-4', isMember: true, canReadMessages: false, hasUnread: true },
      { id: 'room-5', isMember: true, archived: true, hasUnread: true }
    ];
    mocks.listRooms.mockResolvedValue(rooms);

    await expect(markNavigationServerAsRead('remote')).resolves.toBe(true);

    expect(mocks.updateRooms).toHaveBeenCalledWith(rooms, 7);
    expect(mocks.resolveUnknownUnread).toHaveBeenCalledOnce();
    expect(mocks.markRoomAsRead).toHaveBeenCalledTimes(2);
    expect(mocks.markRoomAsRead).toHaveBeenCalledWith(
      { roomId: 'room-1', includeThreads: true },
      { signal: undefined }
    );
    expect(mocks.markRoomAsRead).toHaveBeenCalledWith(
      { roomId: 'room-2', includeThreads: true },
      { signal: undefined }
    );
  });

  it('continues with the remaining rooms after one read fails', async () => {
    const rooms = Array.from({ length: 8 }, (_, index) => ({ id: String(index), isMember: true }));
    mocks.listRooms.mockResolvedValue(rooms);
    mocks.markRoomAsRead.mockRejectedValueOnce(new Error('offline'));
    const consoleError = vi.spyOn(console, 'error').mockImplementation(() => undefined);
    try {
      await expect(markNavigationServerAsRead('remote')).resolves.toBe(false);
      expect(mocks.markRoomAsRead).toHaveBeenCalledTimes(rooms.length);
      expect(mocks.rollback).toHaveBeenCalledOnce();
      expect(mocks.commit).toHaveBeenCalledTimes(rooms.length - 1);
    } finally {
      consoleError.mockRestore();
    }
  });
});
