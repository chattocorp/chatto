import { afterEach, describe, it, expect, vi } from 'vitest';

import type { AdminRoomLayoutAPI } from '$lib/api/adminRoomLayout';

import { RoomThreadingMode } from '@chatto/client/util/roomThreading';
import { AdminRoomLayoutStore } from './adminRoomLayout';
import type { AdminRoomGroup, AdminRoomInfo } from '$lib/api/adminRoomLayout';

afterEach(() => {
  vi.useRealTimers();
});

function room(id: string, overrides: Partial<AdminRoomInfo> = {}): AdminRoomInfo {
  return {
    id,
    name: overrides.name ?? id,
    description: overrides.description ?? null,
    archived: overrides.archived ?? false,
    isUniversal: overrides.isUniversal ?? false,
    slowModeSeconds: overrides.slowModeSeconds ?? 0,
    threadingMode: overrides.threadingMode ?? RoomThreadingMode.ENABLED
  };
}

function group(id: string, rooms: AdminRoomInfo[], name = id): AdminRoomGroup {
  return {
    id,
    name,
    canCreateRoom: true,
    rooms,
    items: rooms.map((room) => ({ id: `room:${room.id}`, kind: 'room', room }))
  };
}

function queryData(groups: AdminRoomGroup[]): AdminRoomGroup[] {
  return groups;
}

type QueuedResult = {
  data?: unknown;
  error?: unknown;
};

function makeClient(
  opts: {
    queries?: QueuedResult[];
  } = {}
) {
  const queries = [...(opts.queries ?? [])];
  const query = vi.fn(async () => {
    const result = queries.shift();
    if (result?.error) throw result.error;
    return result?.data;
  });
  const client = { listRoomGroups: query } as unknown as AdminRoomLayoutAPI;
  return { client };
}
async function settle() {
  await Promise.resolve();
  await Promise.resolve();
}

describe('AdminRoomLayoutStore — loading', () => {
  it('maps server rooms plus roomGroups and preserves archived rooms', async () => {
    const archived = room('r2', { archived: true, description: 'hidden' });
    const { client } = makeClient({
      queries: [{ data: queryData([group('g1', [room('r1'), archived], 'Lobby')]) }]
    });
    const store = new AdminRoomLayoutStore(client);

    expect(store.loading).toBe(false);
    void store.refresh();
    expect(store.loading).toBe(true);
    await settle();

    expect(store.error).toBeNull();
    expect(store.groups).toEqual([
      {
        id: 'g1',
        name: 'Lobby',
        canCreateRoom: true,
        rooms: [room('r1'), archived],
        items: [
          { id: 'room:r1', kind: 'room', room: room('r1') },
          { id: 'room:r2', kind: 'room', room: archived }
        ]
      }
    ]);
    expect(store.initialized).toBe(true);
    expect(store.loading).toBe(false);
  });

  it('keeps groups empty when the API does not provide sidebar items', async () => {
    const { client } = makeClient({
      queries: [{ data: [{ id: 'g1', name: 'Lobby', canCreateRoom: false, rooms: [], items: [] }] }]
    });
    const store = new AdminRoomLayoutStore(client);

    await store.refresh();

    expect(store.error).toBeNull();
    expect(store.groups).toEqual([
      {
        id: 'g1',
        name: 'Lobby',
        canCreateRoom: false,
        rooms: [],
        items: []
      }
    ]);
  });

  it.each([false, true])(
    'only discards a failed refresh when reauthorizing: %s',
    async (reauthorize) => {
      const { client } = makeClient({
        queries: [
          { data: queryData([group('g1', [room('r1')], 'Lobby')]) },
          { error: new Error('offline') }
        ]
      });
      const store = new AdminRoomLayoutStore(client);

      await store.refresh();
      expect(store.groups.map((g) => g.name)).toEqual(['Lobby']);

      if (reauthorize) await store.refreshPermissions();
      else await store.refresh();
      expect(store.error).toMatchObject({ message: 'offline' });
      expect(store.groups.map((g) => g.name)).toEqual(reauthorize ? [] : ['Lobby']);
    }
  );

  it('discards stale out-of-order refresh responses', async () => {
    let resolveFirst!: (value: AdminRoomGroup[]) => void;
    let resolveSecond!: (value: AdminRoomGroup[]) => void;
    const listRoomGroups = vi
      .fn()
      .mockImplementationOnce(() => new Promise((resolve) => (resolveFirst = resolve)))
      .mockImplementationOnce(() => new Promise((resolve) => (resolveSecond = resolve)));
    const { client } = makeClient();
    const clientWithDelayedReads = {
      ...client,
      listRoomGroups
    } as unknown as AdminRoomLayoutAPI;
    const store = new AdminRoomLayoutStore(clientWithDelayedReads);

    void store.refresh();
    void store.refresh();

    resolveSecond(queryData([group('new', [room('new-room')])]));
    await settle();
    expect(store.groups.map((g) => g.id)).toEqual(['new']);

    resolveFirst(queryData([group('old', [room('old-room')])]));
    await settle();
    expect(store.groups.map((g) => g.id)).toEqual(['new']);
  });
});

it('ignores a move response after access to the snapshot ends', async () => {
  const { client } = makeClient();
  client.moveRoomGroup = vi.fn().mockResolvedValue([group('old', [])]);
  const store = new AdminRoomLayoutStore(client);
  const saving = store.move('old');
  store.resetProjectionState();
  await saving;
  expect(store.groups).toEqual([]);
});

it('waits for the replacing projection refresh before completing a create', async () => {
  const first = Promise.withResolvers<AdminRoomGroup[]>();
  const latest = Promise.withResolvers<AdminRoomGroup[]>();
  const created = group('new', []);
  const { client } = makeClient();
  client.createRoomGroup = vi.fn().mockResolvedValue(created);
  client.listRoomGroups = vi
    .fn()
    .mockReturnValueOnce(first.promise)
    .mockReturnValueOnce(latest.promise);
  const store = new AdminRoomLayoutStore(client);
  const complete = vi.fn();
  const creating = store.createGroup('new').then(complete);
  await settle();
  const refreshing = store.refresh();
  first.resolve([]);
  await settle();
  await settle();
  expect(complete).not.toHaveBeenCalled();
  latest.resolve([created]);
  await Promise.all([creating, refreshing]);
  expect(store.groups).toEqual([created]);
  expect(complete).toHaveBeenCalledWith(created);
});
