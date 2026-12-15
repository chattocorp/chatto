import { describe, expect, it, vi } from 'vitest';

import { ThreadOrder, type createThreadAPI, type RoomThreadsPage } from '../api/threads.js';
import type { ServerConnection } from '../server/serverConnection.js';
import type { TimelineEventView } from '../timeline/timelineEvents.js';
import { RoomThreadsStore } from './roomThreads.js';

function root(
  id: string,
  options: {
    title?: string;
    replyCount?: number;
    lastReplyAt?: string | null;
    roomId?: string;
    threadExists?: boolean;
    threadRootEventId?: string;
    deletedAt?: string;
  } = {}
): TimelineEventView {
  return {
    id,
    createdAt: '2026-12-01T10:00:00.000Z',
    actorId: 'u1',
    event: {
      kind: 'messagePosted',
      roomId: options.roomId ?? 'R1',
      body: `body ${id}`,
      attachments: [],
      reactions: [],
      threadExists: options.threadExists ?? true,
      threadRootEventId: options.threadRootEventId ?? null,
      deletedAt: options.deletedAt ?? null,
      threadTitle: options.title ?? `Topic ${id}`,
      replyCount: options.replyCount ?? 0,
      lastReplyAt: options.lastReplyAt ?? null,
      threadParticipants: []
    }
  };
}

function page(roots: TimelineEventView[], hasMore = false): RoomThreadsPage {
  return { roots, totalCount: roots.length, hasMore };
}

type ListRoomThreads = ReturnType<typeof createThreadAPI>['listRoomThreads'];

function makeStore(listRoomThreads: ListRoomThreads) {
  return new RoomThreadsStore({} as ServerConnection, 'R1', { listRoomThreads });
}

describe('RoomThreadsStore', () => {
  it('loads while retained and keeps only thread roots of its room', async () => {
    const list = vi
      .fn()
      .mockResolvedValue(
        page([
          root('T1'),
          root('flat', { threadExists: false }),
          root('other', { roomId: 'R2' }),
          root('T2')
        ])
      );
    const store = makeStore(list);
    expect(list).not.toHaveBeenCalled();
    store.retain();
    await vi.waitFor(() => expect(store.isInitialLoading).toBe(false));
    expect(store.items.map((item) => item.id)).toEqual(['T1', 'T2']);
    expect(list).toHaveBeenCalledWith(
      expect.objectContaining({ roomId: 'R1', order: ThreadOrder.ACTIVITY, offset: 0 })
    );
  });

  it('loads more pages without duplicates and reports the end', async () => {
    const list = vi
      .fn()
      .mockResolvedValueOnce(page([root('T1'), root('T2')], true))
      .mockResolvedValueOnce(page([root('T2'), root('T3')], false));
    const store = makeStore(list);
    store.retain();
    await vi.waitFor(() => expect(store.items).toHaveLength(2));
    await store.loadMore();
    expect(store.items.map((item) => item.id)).toEqual(['T1', 'T2', 'T3']);
    expect(store.hasMore).toBe(false);
    expect(list).toHaveBeenLastCalledWith(expect.objectContaining({ offset: 2 }));
  });

  it('does not restore a root from a next page that it left while the page loaded', async () => {
    let finishPage!: (value: RoomThreadsPage) => void;
    const list = vi
      .fn<ListRoomThreads>()
      .mockResolvedValueOnce(page([root('T1')], true))
      .mockReturnValueOnce(new Promise((resolve) => (finishPage = resolve)));
    const store = makeStore(list);
    store.retain();
    await vi.waitFor(() => expect(store.items).toHaveLength(1));

    const loading = store.loadMore();
    store.applyMessageRetraction('T2');
    store.applyMessageUpdate('T3', null);
    finishPage(page([root('T2'), root('T3'), root('T4')]));
    await loading;

    expect(store.items.map((item) => item.id)).toEqual(['T1', 'T4']);
  });

  it('applies realtime updates that arrive while a next page loads', async () => {
    let finishPage!: (value: RoomThreadsPage) => void;
    const list = vi
      .fn<ListRoomThreads>()
      .mockResolvedValueOnce(page([root('T1')], true))
      .mockReturnValueOnce(new Promise((resolve) => (finishPage = resolve)));
    const store = makeStore(list);
    store.retain();
    await vi.waitFor(() => expect(store.items).toHaveLength(1));

    const loading = store.loadMore();
    store.applyMessageUpdate('T2', root('T2', { title: 'Renamed' }));
    finishPage(page([root('T2', { title: 'Old title' })]));
    await loading;

    expect(store.items.map((item) => item.event.threadTitle)).toEqual(['Topic T1', 'Renamed']);
  });

  it('counts the first topic as pending when it falls below the next topic', async () => {
    const list = vi
      .fn()
      .mockResolvedValueOnce(
        page([
          root('T1', { lastReplyAt: '2026-12-03T10:00:00.000Z' }),
          root('T2', { lastReplyAt: '2026-12-02T10:00:00.000Z' })
        ])
      );
    const store = makeStore(list);
    store.retain();
    await vi.waitFor(() => expect(store.items).toHaveLength(2));

    // Newer activity on the first topic keeps it first.
    store.applyMessageUpdate('T1', root('T1', { lastReplyAt: '2026-12-04T10:00:00.000Z' }));
    expect(store.pendingCount).toBe(0);

    // Its latest reply is deleted: its activity is now older than the next topic's.
    store.applyMessageUpdate('T1', root('T1', { lastReplyAt: null }));
    expect(store.pendingCount).toBe(1);
  });

  it('updates rows in place and counts moved and new topics as pending', async () => {
    const list = vi
      .fn()
      .mockResolvedValueOnce(page([root('T1'), root('T2')]))
      .mockResolvedValueOnce(page([root('T3'), root('T2'), root('T1')]));
    const store = makeStore(list);
    store.retain();
    await vi.waitFor(() => expect(store.items).toHaveLength(2));

    // The first row does not move: no pending change.
    store.applyMessageUpdate('T1', root('T1', { title: 'Renamed' }));
    expect(store.items[0].event.threadTitle).toBe('Renamed');
    expect(store.pendingCount).toBe(0);

    // New activity on a lower row: the row updates, but stays in place.
    store.applyMessageUpdate(
      'T2',
      root('T2', { replyCount: 1, lastReplyAt: '2026-12-02T10:00:00.000Z' })
    );
    expect(store.items.map((item) => item.id)).toEqual(['T1', 'T2']);
    expect(store.items[1].event.replyCount).toBe(1);
    expect(store.pendingCount).toBe(1);

    // A new topic and a reply in a thread.
    store.applyMessageUpdate('T3', root('T3'));
    store.applyMessageUpdate('reply', root('reply', { threadRootEventId: 'T1' }));
    expect(store.pendingCount).toBe(2);

    await store.applyPending();
    expect(store.items.map((item) => item.id)).toEqual(['T3', 'T2', 'T1']);
    expect(store.pendingCount).toBe(0);
  });

  it('shows pending topics at once while the top of the list is visible', async () => {
    const list = vi
      .fn()
      .mockResolvedValueOnce(page([root('T1')]))
      .mockResolvedValueOnce(page([root('T2'), root('T1')]))
      .mockResolvedValueOnce(page([root('T3'), root('T2'), root('T1')]));
    const store = makeStore(list);
    store.retain();
    await vi.waitFor(() => expect(store.items).toHaveLength(1));

    // Out of view, a new topic waits.
    store.applyMessageUpdate('T2', root('T2'));
    expect(store.pendingCount).toBe(1);

    // The top comes into view: the store shows the waiting topic.
    store.setTopVisible(true);
    await vi.waitFor(() => expect(store.items.map((item) => item.id)).toEqual(['T2', 'T1']));
    expect(store.pendingCount).toBe(0);

    // While the top is visible, the next topic shows at once.
    store.applyMessageUpdate('T3', root('T3'));
    await vi.waitFor(() => expect(store.items).toHaveLength(3));
    expect(store.pendingCount).toBe(0);

    // Out of view again, changes wait.
    store.setTopVisible(false);
    store.applyMessageUpdate('T1', root('T1', { lastReplyAt: '2026-12-02T10:00:00.000Z' }));
    expect(store.pendingCount).toBe(1);
    expect(list).toHaveBeenCalledTimes(3);
  });

  it('removes deleted and retracted roots', async () => {
    const list = vi
      .fn<ListRoomThreads>()
      .mockResolvedValue(page([root('T1'), root('T2'), root('T3')]));
    const store = makeStore(list);
    store.retain();
    await vi.waitFor(() => expect(store.items).toHaveLength(3));
    store.applyMessageUpdate('T1', null);
    store.applyMessageUpdate('T2', root('T2', { deletedAt: '2026-12-02T10:00:00.000Z' }));
    store.applyMessageRetraction('T3');
    expect(store.items).toEqual([]);
  });

  it('reads again from the start when the order changes', async () => {
    const list = vi
      .fn()
      .mockResolvedValueOnce(page([root('T1')]))
      .mockResolvedValueOnce(page([root('T2'), root('T1')]));
    const store = makeStore(list);
    store.retain();
    await vi.waitFor(() => expect(store.items).toHaveLength(1));
    store.setOrder(ThreadOrder.CREATED);
    expect(store.items).toEqual([]);
    await vi.waitFor(() => expect(store.items).toHaveLength(2));
    expect(list).toHaveBeenLastCalledWith(
      expect.objectContaining({ order: ThreadOrder.CREATED, offset: 0 })
    );
  });

  it('ignores a stale page after the order changed', async () => {
    let resolveFirst!: (value: RoomThreadsPage) => void;
    const list = vi
      .fn()
      .mockReturnValueOnce(new Promise((resolve) => (resolveFirst = resolve)))
      .mockResolvedValueOnce(page([root('T2')]));
    const store = makeStore(list);
    store.retain();
    store.setOrder(ThreadOrder.CREATED);
    await vi.waitFor(() => expect(store.items.map((item) => item.id)).toEqual(['T2']));
    resolveFirst(page([root('stale')]));
    await Promise.resolve();
    expect(store.items.map((item) => item.id)).toEqual(['T2']);
  });

  it('reads again when a change arrives during the first read', async () => {
    let resolveFirst!: (value: RoomThreadsPage) => void;
    const list = vi
      .fn()
      .mockReturnValueOnce(new Promise((resolve) => (resolveFirst = resolve)))
      .mockResolvedValueOnce(page([root('T2'), root('T1')]));
    const store = makeStore(list);
    store.retain();
    store.applyMessageUpdate('T2', root('T2'));
    resolveFirst(page([root('T1')]));
    await vi.waitFor(() => expect(store.items.map((item) => item.id)).toEqual(['T2', 'T1']));
    expect(list).toHaveBeenCalledTimes(2);
  });

  it('keeps the error of a failed read and recovers on retry', async () => {
    const failure = new Error('offline');
    const list = vi
      .fn()
      .mockRejectedValueOnce(failure)
      .mockResolvedValueOnce(page([root('T1')]));
    const store = makeStore(list);
    store.retain();
    await vi.waitFor(() => expect(store.error).toBe(failure));
    expect(store.isInitialLoading).toBe(false);
    await store.retry();
    expect(store.error).toBeNull();
    expect(store.items).toHaveLength(1);
  });

  it('clears and stops at an access boundary until access returns', async () => {
    const list = vi.fn<ListRoomThreads>().mockResolvedValue(page([root('T1')]));
    const store = makeStore(list);
    store.retain();
    await vi.waitFor(() => expect(store.items).toHaveLength(1));
    store.reset({ accessRevoked: true });
    expect(store.items).toEqual([]);
    store.applyMessageUpdate('T1', root('T1'));
    expect(store.items).toEqual([]);
    store.restoreAfterAccessGrant();
    await vi.waitFor(() => expect(store.items).toHaveLength(1));
    expect(list).toHaveBeenCalledTimes(2);
  });

  it('reads again after a projection reset only while retained', async () => {
    const list = vi.fn<ListRoomThreads>().mockResolvedValue(page([root('T1')]));
    const store = makeStore(list);
    const release = store.retain();
    await vi.waitFor(() => expect(store.items).toHaveLength(1));
    release();
    store.reset({ rehydrateRetained: true });
    expect(list).toHaveBeenCalledTimes(1);
    store.dispose();
    expect(store.isDisposed).toBe(true);
  });
});
