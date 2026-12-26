import { describe, it, expect, vi, beforeEach, afterEach } from 'vitest';
import { PresenceStatus } from '@chatto/api-types/api/v1/presence_pb';
import {
  NotificationStore,
  notificationAttentionForThread,
  notificationTarget
} from './notifications.js';
import {
  NotificationAttentionLevel,
  NotificationSignalKind,
  type NotificationAPI,
  type NotificationOccurrenceItem,
  type NotificationOccurrencePage
} from '../api/notifications.js';

type MockNotificationAPI = NotificationAPI & {
  listNotificationOccurrences: ReturnType<typeof vi.fn>;
  markNotificationRead: ReturnType<typeof vi.fn>;
  batchDeleteNotificationOccurrences: ReturnType<typeof vi.fn>;
  deleteAllNotificationOccurrences: ReturnType<typeof vi.fn>;
  getNotificationPolicy: ReturnType<typeof vi.fn>;
  updateNotificationPolicy: ReturnType<typeof vi.fn>;
};

type NotificationPageFixture = {
  items: NotificationOccurrenceItem[];
  totalCount: number;
  hasMore: boolean;
};

function page(
  items: NotificationOccurrenceItem[],
  totalCount = items.length
): NotificationPageFixture {
  return {
    items,
    totalCount,
    hasMore: false
  };
}

function notificationPage(source: NotificationPageFixture): NotificationOccurrencePage {
  const occurrences = source.items;
  const roomUnreadCounts: Record<string, number> = {};
  const roomImportantUnreadCounts: Record<string, number> = {};
  for (const occurrence of occurrences) {
    const roomId = occurrence.room?.id;
    if (!roomId || !occurrence.unread) continue;
    roomUnreadCounts[roomId] = (roomUnreadCounts[roomId] ?? 0) + 1;
    if (occurrence.attentionLevel === NotificationAttentionLevel.IMPORTANT) {
      roomImportantUnreadCounts[roomId] = (roomImportantUnreadCounts[roomId] ?? 0) + 1;
    }
  }
  return {
    occurrences,
    unreadCount: source.totalCount,
    importantUnreadCount: source.totalCount,
    roomUnreadCounts,
    roomImportantUnreadCounts,
    totalCount: source.totalCount,
    hasMore: source.hasMore
  };
}

function deferred<T>() {
  let resolve!: (value: T | PromiseLike<T>) => void;
  let reject!: (reason?: unknown) => void;
  const promise = new Promise<T>((res, rej) => {
    resolve = res;
    reject = rej;
  });
  return { promise, resolve, reject };
}

function makeAPI(
  options: {
    notifications?: NotificationPageFixture;
    notificationsError?: Error;
  } = {}
): MockNotificationAPI {
  return {
    listNotificationOccurrences: vi.fn().mockImplementation(async () => {
      if (options.notificationsError) throw options.notificationsError;
      return notificationPage(options.notifications ?? page([]));
    }),
    markNotificationRead: vi.fn().mockResolvedValue(undefined),
    batchDeleteNotificationOccurrences: vi.fn().mockResolvedValue(0),
    deleteAllNotificationOccurrences: vi.fn().mockResolvedValue(0),
    getNotificationPolicy: vi.fn().mockResolvedValue([]),
    updateNotificationPolicy: vi.fn().mockResolvedValue([]),
    getScopedNotificationPolicy: vi.fn().mockResolvedValue(undefined),
    batchGetNotificationPolicies: vi.fn().mockResolvedValue([]),
    updateScopedNotificationPolicy: vi.fn().mockResolvedValue(undefined)
  };
}

const mention = (id: string): NotificationOccurrenceItem => ({
  id,
  createdAt: new Date('2026-04-29T12:00:00Z').toISOString(),
  actor: {
    id: 'a',
    login: 'tester',
    displayName: 'Tester',
    deleted: false,
    avatarUrl: null,
    presenceStatus: PresenceStatus.OFFLINE,
    customStatus: null
  },
  room: { id: 'r1', name: 'general' },
  eventId: 'evt',
  threadRootId: null,
  signalKind: NotificationSignalKind.DIRECT_MENTION,
  targetSupported: true,
  attentionLevel: NotificationAttentionLevel.IMPORTANT,
  unread: true,
  reactionEmoji: null
});

describe('notificationAttentionForThread', () => {
  it('returns the strongest unread occurrence for the exact thread', () => {
    const ambient = {
      ...mention('ambient'),
      threadRootId: 'root-1',
      attentionLevel: NotificationAttentionLevel.AMBIENT
    };
    const important = {
      ...mention('important'),
      threadRootId: 'root-1',
      attentionLevel: NotificationAttentionLevel.IMPORTANT
    };
    const read = { ...important, id: 'read', unread: false };

    expect(notificationAttentionForThread([ambient, important], 'r1', 'root-1')).toBe(
      NotificationAttentionLevel.IMPORTANT
    );
    expect(notificationAttentionForThread([ambient], 'r1', 'root-1')).toBe(
      NotificationAttentionLevel.AMBIENT
    );
    expect(notificationAttentionForThread([read], 'r1', 'root-1')).toBe(
      NotificationAttentionLevel.UNSPECIFIED
    );
    expect(notificationAttentionForThread([important], 'r1', 'root-2')).toBe(
      NotificationAttentionLevel.UNSPECIFIED
    );
  });

  it('ignores an Important reaction when choosing the thread row marker', () => {
    const reply = {
      ...mention('reply'),
      threadRootId: 'root-1',
      signalKind: NotificationSignalKind.REPLY,
      attentionLevel: NotificationAttentionLevel.AMBIENT
    };
    const reaction = {
      ...reply,
      id: 'reaction',
      signalKind: NotificationSignalKind.REACTION,
      attentionLevel: NotificationAttentionLevel.IMPORTANT
    };

    expect(notificationAttentionForThread([reaction], 'r1', 'root-1')).toBe(
      NotificationAttentionLevel.UNSPECIFIED
    );
    expect(notificationAttentionForThread([reaction, reply], 'r1', 'root-1')).toBe(
      NotificationAttentionLevel.AMBIENT
    );
  });
});

describe('NotificationStore', () => {
  let consoleError: ReturnType<typeof vi.spyOn>;

  beforeEach(() => {
    consoleError = vi.spyOn(console, 'error').mockImplementation(() => {});
  });

  it('invalidates projection state during reset', () => {
    const store = new NotificationStore(makeAPI());
    store.replaceOccurrenceProjection(notificationPage(page([mention('n1')], 3)));

    store.resetProjectionState();

    expect(store.occurrences).toEqual([]);
    expect(store.unreadNotificationCount).toBe(0);
    expect(store.importantUnreadNotificationCount).toBe(0);
    expect(store.hasLoaded).toBe(true);
    expect(store.loading).toBe(true);
  });

  it('keeps a failed delete from loading notifications after release', async () => {
    const api = makeAPI();
    const deletion = deferred<number>();
    api.batchDeleteNotificationOccurrences.mockReturnValueOnce(deletion.promise);
    const store = new NotificationStore(api, () => {});
    const release = store.retain();
    store.replaceOccurrenceProjection(notificationPage(page([mention('n1')])));
    const pending = store.deleteOccurrences(['n1']);
    release();
    deletion.reject(new Error('delete failed'));
    await expect(pending).rejects.toThrow('delete failed');
    expect(api.listNotificationOccurrences).not.toHaveBeenCalled();
    expect(store.hasLoaded).toBe(false);
  });

  it('does not retry or install a page after release, even if retained again', async () => {
    const api = makeAPI();
    const result = deferred<NotificationOccurrencePage>();
    api.listNotificationOccurrences.mockReturnValueOnce(result.promise);
    const store = new NotificationStore(api, () => {});
    const release = store.retain();
    const pending = store.fetchPage(50);
    release();
    store.retain();
    result.resolve(notificationPage(page([mention('late')])));
    expect((await pending).occurrences).toEqual([]);
    expect(api.listNotificationOccurrences).toHaveBeenCalledTimes(1);
    expect(store.occurrences).toEqual([]);
  });

  it('scrubs deleted notification actors', () => {
    const store = new NotificationStore(makeAPI());
    store.replaceOccurrenceProjection(notificationPage(page([mention('n1')])));

    store.scrubUser('a');

    expect(store.occurrences[0]?.actor).toBeNull();
  });

  it('does not restore a scrubbed actor when a pending read fails', async () => {
    const mutation = deferred<NotificationOccurrenceItem>();
    const api = makeAPI({ notifications: page([mention('n1')]) });
    api.markNotificationRead.mockReturnValueOnce(mutation.promise);
    const store = new NotificationStore(api);
    store.replaceOccurrenceProjection(notificationPage(page([mention('n1')])));

    const marking = store.markRead('n1');
    store.scrubUser('a');
    mutation.reject(new Error('offline'));

    await expect(marking).resolves.toBe(false);
    expect(store.occurrences[0]?.actor).toBeNull();
  });

  it('allows only the active invitation through a revoked room boundary, including paginated lookup', async () => {
    const invitation = {
      ...mention('invite'),
      signalKind: NotificationSignalKind.ROOM_INVITATION,
      invitationId: 'active-invite',
      eventId: '',
      threadRootId: null
    };
    const staleInvite = { ...invitation, id: 'old', invitationId: 'old-invite' };
    const api = makeAPI({ notifications: page([mention('message'), staleInvite, invitation]) });
    const store = new NotificationStore(api);
    store.clearRoom('r1', 'active-invite');
    await store.fetch();
    expect(store.occurrences.map((item) => item.id)).toEqual(['invite']);
    expect(store.roomUnreadCounts).toEqual({ r1: 1 });
    expect(store.revokedRoomIds.has('r1')).toBe(true);
    expect((await store.fetchRoomNotification('r1')).notification?.id).toBe('invite');
    store.clearRoom('r1', 'active-invite');
    expect(store.occurrences.map((item) => item.id)).toEqual(['invite']);
    store.clearRoom('r1');
    expect(store.occurrences).toEqual([]);
    expect(store.roomUnreadCounts).toEqual({});
    await store.fetch();
    expect(store.occurrences).toEqual([]);
  });

  it('does not revive a read invitation badge from stale message counts', () => {
    const invitation = {
      ...mention('invite'),
      signalKind: NotificationSignalKind.ROOM_INVITATION,
      invitationId: 'active-invite',
      eventId: '',
      unread: false
    };
    const store = new NotificationStore(makeAPI());
    store.clearRoom('r1', 'active-invite');
    store.replaceOccurrenceProjection(
      notificationPage(page([invitation, mention('stale-message')]))
    );
    expect(store.roomUnreadCounts).toEqual({});
    expect(store.roomImportantUnreadCounts).toEqual({});
    expect(store.occurrences.map((item) => item.id)).toEqual(['invite']);
  });

  it('restores an off-page invitation badge when its optimistic read fails', async () => {
    const invitation = {
      ...mention('invite'),
      signalKind: NotificationSignalKind.ROOM_INVITATION,
      invitationId: 'active-invite',
      eventId: ''
    };
    const firstPage = notificationPage(
      page(
        Array.from({ length: 50 }, (_, index) => ({
          ...mention(`other-${index}`),
          room: { id: 'r2', name: 'Other room' }
        })),
        51
      )
    );
    firstPage.roomUnreadCounts.r1 = 1;
    firstPage.roomImportantUnreadCounts.r1 = 1;
    firstPage.hasMore = true;
    const api = makeAPI();
    api.listNotificationOccurrences.mockResolvedValue(firstPage);
    const mutation = deferred<NotificationOccurrenceItem>();
    api.markNotificationRead.mockReturnValueOnce(mutation.promise);
    const store = new NotificationStore(api);
    store.clearRoom('r1', 'active-invite');
    store.replaceOccurrenceProjection(notificationPage(page([invitation])));
    const reading = store.markRead('invite');
    expect(store.roomUnreadCounts.r1).toBeUndefined();
    // Directory updates must not turn this optimistic local read into authority.
    store.clearRoom('r1', 'active-invite');
    mutation.reject(new Error('offline'));
    await expect(reading).resolves.toBe(false);
    expect(store.occurrences.some((item) => item.id === 'invite')).toBe(false);
    expect(store.roomUnreadCounts.r1).toBe(1);
    expect(store.roomImportantUnreadCounts.r1).toBe(1);
    expect(store.unreadNotificationCount).toBe(51);
  });

  it('removes invitation-only authority on a projection reset', async () => {
    const invitation = {
      ...mention('invite'),
      signalKind: NotificationSignalKind.ROOM_INVITATION,
      invitationId: 'active-invite',
      eventId: ''
    };
    const store = new NotificationStore(makeAPI({ notifications: page([invitation]) }));
    store.clearRoom('r1', 'active-invite');
    store.resetProjectionState();
    await store.fetch();
    expect(store.occurrences).toEqual([]);
    expect(store.roomUnreadCounts).toEqual({});
  });

  it('clears room notification payloads at an authorization boundary', () => {
    const other = {
      ...mention('n2'),
      room: { id: 'r2', name: 'other' }
    } as NotificationOccurrenceItem;
    const store = new NotificationStore(makeAPI());
    store.replaceOccurrenceProjection(notificationPage(page([mention('n1'), other], 2)));

    store.clearRoom('r1');

    expect(store.occurrences.map(({ id }) => id)).toEqual(['n2']);
    expect(store.unreadNotificationCount).toBe(1);
    expect(store.importantUnreadNotificationCount).toBe(1);
    expect(store.roomUnreadCounts).toEqual({ r2: 1 });
    expect(store.roomImportantUnreadCounts).toEqual({ r2: 1 });
    expect(store.revokedRoomIds.has('r1')).toBe(true);
  });

  it('uses exact room totals when authorization loss affects rows outside the cached page', () => {
    const store = new NotificationStore(makeAPI());
    const response = notificationPage(page([mention('n1')], 6));
    response.unreadCount = 6;
    response.importantUnreadCount = 5;
    response.roomUnreadCounts = { r1: 5, r2: 1 };
    response.roomImportantUnreadCounts = { r1: 4, r2: 1 };
    store.replaceOccurrenceProjection(response);

    store.clearRoom('r1');

    expect(store.occurrences).toEqual([]);
    expect(store.unreadNotificationCount).toBe(1);
    expect(store.importantUnreadNotificationCount).toBe(1);
    expect(store.roomUnreadCounts).toEqual({ r2: 1 });
    expect(store.roomImportantUnreadCounts).toEqual({ r2: 1 });

    const stale = notificationPage(page([mention('stale')], 5));
    stale.roomUnreadCounts = { r1: 5 };
    stale.roomImportantUnreadCounts = { r1: 5 };
    store.replaceOccurrenceProjection(stale);
    expect(store.occurrences).toEqual([]);
    expect(store.unreadNotificationCount).toBe(0);

    store.restoreRoom('r1');
    expect(store.revokedRoomIds.has('r1')).toBe(false);
  });

  it('does not restore a failed read across an authorization boundary', async () => {
    const mutation = deferred<NotificationOccurrenceItem>();
    const api = makeAPI();
    api.markNotificationRead.mockReturnValueOnce(mutation.promise);
    const store = new NotificationStore(api);
    store.replaceOccurrenceProjection(notificationPage(page([mention('n1')])));

    const marking = store.markRead('n1');
    store.clearRoom('r1');
    mutation.reject(new Error('offline'));

    await expect(marking).resolves.toBe(false);
    expect(store.occurrences).toEqual([]);
    expect(store.unreadNotificationCount).toBe(0);
    expect(store.roomUnreadCounts).toEqual({});
  });

  it('reconciles an unrelated failed read when another room loses authorization', async () => {
    const mutation = deferred<NotificationOccurrenceItem>();
    const other = {
      ...mention('n2'),
      room: { id: 'r2', name: 'other' }
    } as NotificationOccurrenceItem;
    const api = makeAPI({ notifications: page([mention('n1'), other], 2) });
    api.markNotificationRead.mockReturnValueOnce(mutation.promise);
    const store = new NotificationStore(api);
    store.replaceOccurrenceProjection(notificationPage(page([mention('n1'), other], 2)));

    const marking = store.markRead('n2');
    store.clearRoom('r1');
    mutation.reject(new Error('offline'));

    await expect(marking).resolves.toBe(false);
    expect(store.occurrences.map(({ id }) => id)).toEqual(['n2']);
    expect(store.unreadNotificationCount).toBe(1);
    expect(store.roomUnreadCounts).toEqual({ r2: 1 });
  });

  it('reconciles an unrelated failed deletion when another room loses authorization', async () => {
    const mutation = deferred<number>();
    const other = {
      ...mention('n2'),
      room: { id: 'r2', name: 'other' }
    } as NotificationOccurrenceItem;
    const api = makeAPI({ notifications: page([mention('n1'), other], 2) });
    api.batchDeleteNotificationOccurrences.mockReturnValueOnce(mutation.promise);
    const store = new NotificationStore(api);
    store.replaceOccurrenceProjection(notificationPage(page([mention('n1'), other], 2)));

    const deletion = store.deleteOccurrences(['n2']);
    store.clearRoom('r1');
    mutation.reject(new Error('offline'));

    await expect(deletion).rejects.toThrow('offline');
    expect(store.occurrences.map(({ id }) => id)).toEqual(['n2']);
    expect(store.unreadNotificationCount).toBe(1);
    expect(store.roomUnreadCounts).toEqual({ r2: 1 });
  });

  it('reconciles only still-visible rooms when delete-all fails after authorization loss', async () => {
    const mutation = deferred<number>();
    const other = {
      ...mention('n2'),
      room: { id: 'r2', name: 'other' }
    } as NotificationOccurrenceItem;
    const api = makeAPI({ notifications: page([mention('n1'), other], 2) });
    api.deleteAllNotificationOccurrences.mockReturnValueOnce(mutation.promise);
    const store = new NotificationStore(api);
    store.replaceOccurrenceProjection(notificationPage(page([mention('n1'), other], 2)));

    const deletion = store.deleteAllOccurrences();
    store.clearRoom('r1');
    mutation.reject(new Error('offline'));

    await expect(deletion).rejects.toThrow('offline');
    expect(store.occurrences.map(({ id }) => id)).toEqual(['n2']);
    expect(store.unreadNotificationCount).toBe(1);
    expect(store.importantUnreadNotificationCount).toBe(1);
    expect(store.roomUnreadCounts).toEqual({ r2: 1 });
  });

  it('populates notifications on success', async () => {
    const store = new NotificationStore(
      makeAPI({ notifications: page([mention('n1'), mention('n2')]) })
    );
    await store.fetch();
    expect(store.occurrences).toHaveLength(2);
    expect(store.error).toBeNull();
    expect(store.hasLoaded).toBe(true);
  });

  it('keeps read occurrences without exposing them as unread room indicators', () => {
    const store = new NotificationStore(makeAPI());
    const response = notificationPage(page([mention('n1')]));
    response.occurrences[0]!.unread = false;
    response.unreadCount = 0;
    response.importantUnreadCount = 0;

    store.replaceOccurrenceProjection(response);

    expect(store.occurrences).toHaveLength(1);
    expect(store.occurrences[0]?.unread).toBe(false);
    expect(store.unreadNotificationCount).toBe(0);
    expect(store.importantUnreadNotificationCount).toBe(0);
  });

  it('discards an older full-list response that arrives after a newer response', async () => {
    const older = deferred<NotificationOccurrencePage>();
    const newer = deferred<NotificationOccurrencePage>();
    const api = makeAPI();
    api.listNotificationOccurrences
      .mockReturnValueOnce(older.promise)
      .mockReturnValueOnce(newer.promise);
    const store = new NotificationStore(api);

    const olderFetch = store.fetch();
    const newerFetch = store.fetch();

    newer.resolve(notificationPage(page([mention('newer')])));
    await newerFetch;
    older.resolve(notificationPage(page([mention('older')])));
    await olderFetch;

    expect(store.occurrences.map((notification) => notification.id)).toEqual(['newer']);
  });

  it('does not let an in-flight fetch restore an optimistically read notification', async () => {
    const response = deferred<NotificationOccurrencePage>();
    const api = makeAPI();
    api.listNotificationOccurrences.mockReturnValueOnce(response.promise);
    const store = new NotificationStore(api);
    store.occurrences = [mention('dismiss-me')];
    store.unreadNotificationCount = 1;

    const fetch = store.fetch();
    await store.markRead('dismiss-me');
    response.resolve(notificationPage(page([mention('dismiss-me')])));
    await fetch;

    expect(api.listNotificationOccurrences).toHaveBeenCalledTimes(1);
    expect(store.occurrences).toHaveLength(1);
    expect(store.occurrences[0]?.unread).toBe(false);
    expect(store.unreadNotificationCount).toBe(0);
  });

  it('fetchAllPages restarts after a realtime replacement during an append', async () => {
    const pending = deferred<NotificationOccurrencePage>();
    const api = makeAPI();
    const first = notificationPage(page([mention('first')]));
    first.hasMore = true;
    const middle = notificationPage(page([mention('middle')]));
    middle.hasMore = true;
    const last = notificationPage(page([mention('last')]));
    api.listNotificationOccurrences
      .mockReturnValueOnce(pending.promise)
      .mockImplementation(async (_limit: number, offset: number) => {
        if (offset === 0) return first;
        if (offset === 1) return middle;
        return last;
      });
    const store = new NotificationStore(api);
    store.replaceOccurrenceProjection({
      ...first,
      occurrences: [mention('first'), mention('middle')]
    });

    const loading = store.fetchAllPages();
    store.replaceOccurrenceProjection(first);
    pending.resolve(last);
    await loading;

    expect(store.occurrences.map((item) => item.id).sort()).toEqual(['first', 'last', 'middle']);
    expect(store.hasMore).toBe(false);
  });

  it.each(['success', 'failure'])('ignores a room lookup %s after release', async (outcome) => {
    const api = makeAPI();
    const response = deferred<NotificationOccurrencePage>();
    api.listNotificationOccurrences.mockReturnValueOnce(response.promise);
    const store = new NotificationStore(api, () => {});
    const release = store.retain();
    const lookup = store.fetchRoomNotification('r1');
    release();
    if (outcome === 'success') response.resolve(notificationPage(page([mention('late')])));
    else response.reject(new Error('late failure'));
    expect((await lookup).ok).toBe(false);
    expect(api.listNotificationOccurrences).toHaveBeenCalledTimes(1);
    expect(store.occurrences).toEqual([]);
    expect(store.error).toBeNull();
  });

  it('fetchRoomNotification returns the newest room-scoped notification and caches it', async () => {
    const roomMention = mention('room-mention');
    const store = new NotificationStore(makeAPI({ notifications: page([roomMention]) }));

    const result = await store.fetchRoomNotification('r1');

    expect(result).toMatchObject({
      ok: true,
      totalCount: 1,
      notification: { id: roomMention.id }
    });
    expect(store.occurrences.map((n) => n.id)).toEqual(['room-mention']);
    expect(store.occurrences.map((occurrence) => occurrence.id)).toEqual(['room-mention']);
  });

  it('fetchRoomNotification advances by raw rows past unsupported targets', async () => {
    const api = makeAPI();
    const later = notificationPage(page([mention('later')]));
    const unsupported: NotificationOccurrenceItem = {
      ...later.occurrences[0]!,
      id: 'future-target',
      targetSupported: false,
      room: null,
      eventId: ''
    };
    api.listNotificationOccurrences.mockImplementation(async (_limit: number, offset: number) =>
      offset === 0
        ? {
            ...later,
            occurrences: [unsupported],
            consumedCount: 50,
            hasMore: true
          }
        : later
    );
    const store = new NotificationStore(api);

    const result = await store.fetchRoomNotification('r1');

    expect(api.listNotificationOccurrences).toHaveBeenNthCalledWith(1, 50, 0);
    expect(api.listNotificationOccurrences).toHaveBeenNthCalledWith(2, 50, 50);
    expect(result).toMatchObject({
      ok: true,
      totalCount: 1,
      notification: { id: 'later' }
    });
  });

  it('does not cache or return a room lookup completed after authorization loss', async () => {
    const response = deferred<NotificationOccurrencePage>();
    const api = makeAPI();
    api.listNotificationOccurrences.mockReturnValueOnce(response.promise);
    const store = new NotificationStore(api);

    const lookup = store.fetchRoomNotification('r1');
    store.clearRoom('r1');
    response.resolve(notificationPage(page([mention('stale')])));

    await expect(lookup).resolves.toEqual({ ok: true, totalCount: 0, notification: null });
    expect(store.occurrences).toEqual([]);
  });

  it('fetchRoomNotification reports an empty room-scoped notification result', async () => {
    const store = new NotificationStore(makeAPI({ notifications: page([], 0) }));

    const result = await store.fetchRoomNotification('r1');

    expect(result).toEqual({
      ok: true,
      totalCount: 0,
      notification: null
    });
    expect(store.occurrences).toHaveLength(0);
  });

  it('fetchRoomNotification filters and counts by attention level', async () => {
    const reaction = { ...mention('reaction'), attentionLevel: NotificationAttentionLevel.AMBIENT };
    const store = new NotificationStore(
      makeAPI({ notifications: page([mention('mention'), reaction], 2) })
    );

    const result = await store.fetchRoomNotification('r1', {
      attentionLevel: NotificationAttentionLevel.AMBIENT
    });

    expect(result).toMatchObject({ ok: true, totalCount: 1, notification: { id: 'reaction' } });
  });

  it('returns one page for automatic UI pagination', async () => {
    const first = notificationPage(page([mention('first')], 2));
    first.hasMore = true;
    const api = makeAPI();
    api.listNotificationOccurrences.mockResolvedValueOnce(first);
    const store = new NotificationStore(api);

    const result = await store.fetchPage(50);

    expect(result.occurrences.map(({ id }) => id)).toEqual(['first']);
    expect(result.hasMore).toBe(true);
    expect(api.listNotificationOccurrences).toHaveBeenCalledWith(50, 50);
  });

  it('retains authoritative first-page pagination metadata', () => {
    const store = new NotificationStore(makeAPI());
    const first = notificationPage(page([mention('first')], 75));
    first.consumedCount = 50;
    first.hasMore = true;

    store.replaceOccurrenceProjection(first);

    expect(store.consumedCount).toBe(50);
    expect(store.totalCount).toBe(75);
    expect(store.hasMore).toBe(true);
  });

  it('appends an older page and advances its retained raw offset', async () => {
    const api = makeAPI();
    const older = notificationPage(page([mention('older')], 2));
    older.consumedCount = 1;
    api.listNotificationOccurrences.mockResolvedValueOnce(older);
    const store = new NotificationStore(api);
    const first = notificationPage(page([mention('first')], 2));
    first.consumedCount = 1;
    first.hasMore = true;
    store.replaceOccurrenceProjection(first);

    await store.fetchPage(1);

    expect(store.occurrences.map(({ id }) => id)).toEqual(['first', 'older']);
    expect(store.consumedCount).toBe(2);
    expect(store.totalCount).toBe(2);
    expect(store.hasMore).toBe(false);
  });

  it('retries an in-flight page response invalidated by a projection reset', async () => {
    const response = deferred<NotificationOccurrencePage>();
    const api = makeAPI();
    api.listNotificationOccurrences.mockReturnValueOnce(response.promise);
    const store = new NotificationStore(api);

    const fetch = store.fetchPage();
    store.resetProjectionState();
    response.resolve(notificationPage(page([mention('stale')])));

    await expect(fetch).resolves.toMatchObject({ occurrences: [] });
    expect(store.occurrences).toEqual([]);
    expect(store.consumedCount).toBe(0);
    expect(store.totalCount).toBe(0);
    expect(store.hasMore).toBe(false);
  });

  it('retries an in-flight room lookup invalidated by a projection reset', async () => {
    const response = deferred<NotificationOccurrencePage>();
    const api = makeAPI();
    api.listNotificationOccurrences.mockReturnValueOnce(response.promise);
    const store = new NotificationStore(api);

    const fetch = store.fetchRoomNotification('r1');
    store.resetProjectionState();
    response.resolve(notificationPage(page([mention('stale')])));

    await expect(fetch).resolves.toEqual({ ok: true, totalCount: 0, notification: null });
    expect(store.occurrences).toEqual([]);
  });

  it('retries an in-flight page response invalidated by an optimistic read', async () => {
    const response = deferred<NotificationOccurrencePage>();
    const api = makeAPI();
    api.listNotificationOccurrences.mockReturnValueOnce(response.promise);
    const store = new NotificationStore(api);
    store.replaceOccurrenceProjection(notificationPage(page([mention('n1')])));

    const fetch = store.fetchPage(50);
    await store.markRead('n1');
    response.resolve(notificationPage(page([mention('stale')])));

    await expect(fetch).resolves.toMatchObject({ occurrences: [] });
    expect(store.occurrences.map(({ id }) => id)).toEqual(['n1']);
    expect(store.occurrences[0]?.unread).toBe(false);
  });

  it('retries an in-flight room lookup invalidated by an optimistic delete', async () => {
    const response = deferred<NotificationOccurrencePage>();
    const api = makeAPI();
    api.listNotificationOccurrences.mockReturnValueOnce(response.promise);
    const store = new NotificationStore(api);
    store.replaceOccurrenceProjection(notificationPage(page([mention('n1')])));

    const fetch = store.fetchRoomNotification('r1');
    await store.deleteOccurrences(['n1']);
    response.resolve(notificationPage(page([mention('stale')])));

    await expect(fetch).resolves.toEqual({ ok: true, totalCount: 0, notification: null });
    expect(store.occurrences).toEqual([]);
  });

  it('queues page reads started while a mutation is pending', async () => {
    const mutation = deferred<NotificationOccurrenceItem>();
    const api = makeAPI();
    api.markNotificationRead.mockReturnValueOnce(mutation.promise);
    const store = new NotificationStore(api);
    store.replaceOccurrenceProjection(notificationPage(page([mention('n1')])));

    const marking = store.markRead('n1');
    const pageFetch = store.fetchPage();

    expect(api.listNotificationOccurrences).not.toHaveBeenCalled();
    expect(store.occurrences[0]?.unread).toBe(false);

    mutation.resolve(store.occurrences[0]!);
    await expect(marking).resolves.toBe(true);
    await expect(pageFetch).resolves.toBeDefined();
    expect(api.listNotificationOccurrences).toHaveBeenCalled();
  });

  it('coalesces page refreshes released after the same pending mutation', async () => {
    const mutation = deferred<NotificationOccurrenceItem>();
    const api = makeAPI();
    api.markNotificationRead.mockReturnValueOnce(mutation.promise);
    const store = new NotificationStore(api);
    store.replaceOccurrenceProjection(notificationPage(page([mention('n1')])));

    const marking = store.markRead('n1');
    const firstPage = store.fetchPage();
    const secondPage = store.fetchPage();
    expect(api.listNotificationOccurrences).not.toHaveBeenCalled();

    mutation.resolve(store.occurrences[0]!);
    await expect(marking).resolves.toBe(true);
    await Promise.all([firstPage, secondPage]);

    expect(api.listNotificationOccurrences).toHaveBeenCalledTimes(1);
  });

  it('retries a coalesced pre-grant page after room access is restored', async () => {
    const beforeGrant = deferred<NotificationOccurrencePage>();
    const afterGrant = notificationPage(page([mention('restored')]));
    const api = makeAPI();
    api.listNotificationOccurrences
      .mockReturnValueOnce(beforeGrant.promise)
      .mockResolvedValueOnce(afterGrant);
    const store = new NotificationStore(api);
    store.clearRoom('r1');

    const firstPage = store.fetchPage();
    store.restoreRoom('r1');
    const joinedPage = store.fetchPage();
    beforeGrant.resolve(notificationPage(page([])));

    await expect(firstPage).resolves.toMatchObject({
      occurrences: [{ id: 'restored' }]
    });
    await expect(joinedPage).resolves.toMatchObject({
      occurrences: [{ id: 'restored' }]
    });
    expect(api.listNotificationOccurrences).toHaveBeenCalledTimes(2);
  });

  it('queues room reads started while a mutation is pending', async () => {
    const mutation = deferred<NotificationOccurrenceItem>();
    const api = makeAPI();
    api.markNotificationRead.mockReturnValueOnce(mutation.promise);
    const store = new NotificationStore(api);
    store.replaceOccurrenceProjection(notificationPage(page([mention('n1')])));

    const marking = store.markRead('n1');
    const roomFetch = store.fetchRoomNotification('r1');

    expect(api.listNotificationOccurrences).not.toHaveBeenCalled();
    mutation.resolve(store.occurrences[0]!);
    await expect(marking).resolves.toBe(true);
    await expect(roomFetch).resolves.toMatchObject({ ok: true });
    expect(api.listNotificationOccurrences).toHaveBeenCalled();
  });

  it('sanitizes revoked-room metadata while preserving the raw consumed offset', async () => {
    const api = makeAPI();
    const store = new NotificationStore(api);
    store.clearRoom('r1');
    const visible = {
      ...mention('visible'),
      room: { id: 'r2', name: 'other' }
    } as NotificationOccurrenceItem;
    const response = notificationPage(page([mention('revoked'), visible], 4));
    response.unreadCount = 4;
    response.importantUnreadCount = 3;
    response.roomUnreadCounts = { r1: 3, r2: 1 };
    response.roomImportantUnreadCounts = { r1: 2, r2: 1 };
    api.listNotificationOccurrences.mockResolvedValueOnce(response);

    const result = await store.fetchPage(50);

    expect(result.occurrences.map(({ id }) => id)).toEqual(['visible']);
    expect(result.consumedCount).toBe(2);
    expect(result.unreadCount).toBe(1);
    expect(result.importantUnreadCount).toBe(1);
    expect(result.roomUnreadCounts).toEqual({ r2: 1 });
    expect(result.roomImportantUnreadCounts).toEqual({ r2: 1 });
  });

  it('leaves post-mutation list reconciliation to the realtime replacement', async () => {
    const api = makeAPI();
    const store = new NotificationStore(api);

    await store.deleteOccurrences(['notification-1']);
    await store.markOccurrenceRead('notification-1');

    expect(api.batchDeleteNotificationOccurrences).toHaveBeenCalledWith(['notification-1']);
    expect(api.markNotificationRead).toHaveBeenCalledWith('notification-1');
    expect(api.listNotificationOccurrences).not.toHaveBeenCalled();
  });

  it('reconciles an optimistic deletion when the server rejects the mutation', async () => {
    const mutation = deferred<number>();
    const api = makeAPI({ notifications: page([mention('n1')]) });
    api.batchDeleteNotificationOccurrences.mockReturnValueOnce(mutation.promise);
    const store = new NotificationStore(api);
    store.replaceOccurrenceProjection(notificationPage(page([mention('n1')])));

    const deletion = store.deleteOccurrences(['n1']);

    expect(store.occurrences).toEqual([]);
    expect(store.unreadNotificationCount).toBe(0);
    expect(store.roomUnreadCounts).toEqual({});

    mutation.reject(new Error('offline'));
    await expect(deletion).rejects.toThrow('offline');
    expect(api.listNotificationOccurrences).toHaveBeenCalledTimes(1);
    expect(store.occurrences.map(({ id }) => id)).toEqual(['n1']);
    expect(store.unreadNotificationCount).toBe(1);
    expect(store.roomUnreadCounts).toEqual({ r1: 1 });
  });

  it('does not resurrect a deletion that committed before its request failed', async () => {
    const mutation = deferred<number>();
    const api = makeAPI({ notifications: page([]) });
    api.batchDeleteNotificationOccurrences.mockReturnValueOnce(mutation.promise);
    const store = new NotificationStore(api);
    store.replaceOccurrenceProjection(notificationPage(page([mention('n1')])));

    const deletion = store.deleteOccurrences(['n1']);
    mutation.reject(new Error('response lost after commit'));

    await expect(deletion).rejects.toThrow('response lost after commit');
    expect(api.listNotificationOccurrences).toHaveBeenCalledTimes(1);
    expect(store.occurrences).toEqual([]);
    expect(store.unreadNotificationCount).toBe(0);
  });

  it('keeps optimistic deletion state when authoritative reconciliation also fails', async () => {
    const mutation = deferred<number>();
    const api = makeAPI({ notificationsError: new Error('still offline') });
    api.batchDeleteNotificationOccurrences.mockReturnValueOnce(mutation.promise);
    const store = new NotificationStore(api);
    store.replaceOccurrenceProjection(notificationPage(page([mention('n1')])));

    const deletion = store.deleteOccurrences(['n1']);
    mutation.reject(new Error('offline'));

    await expect(deletion).rejects.toThrow('offline');
    expect(store.occurrences).toEqual([]);
    expect(store.unreadNotificationCount).toBe(0);
  });

  it('keeps a read committed before its request failed', async () => {
    const mutation = deferred<NotificationOccurrenceItem>();
    const authoritative = notificationPage(page([mention('n1')]));
    authoritative.occurrences[0]!.unread = false;
    authoritative.unreadCount = 0;
    authoritative.importantUnreadCount = 0;
    authoritative.roomUnreadCounts = {};
    authoritative.roomImportantUnreadCounts = {};
    const api = makeAPI();
    api.listNotificationOccurrences.mockResolvedValue(authoritative);
    api.markNotificationRead.mockReturnValueOnce(mutation.promise);
    const store = new NotificationStore(api);
    store.replaceOccurrenceProjection(notificationPage(page([mention('n1')])));

    const marking = store.markRead('n1');
    mutation.reject(new Error('response lost after commit'));

    await expect(marking).resolves.toBe(false);
    expect(api.listNotificationOccurrences).toHaveBeenCalledTimes(1);
    expect(store.occurrences[0]?.unread).toBe(false);
    expect(store.unreadNotificationCount).toBe(0);
  });

  it('does not resurrect delete-all state that committed before its request failed', async () => {
    const mutation = deferred<number>();
    const api = makeAPI({ notifications: page([]) });
    api.deleteAllNotificationOccurrences.mockReturnValueOnce(mutation.promise);
    const store = new NotificationStore(api);
    store.replaceOccurrenceProjection(notificationPage(page([mention('n1')])));

    const deletion = store.deleteAllOccurrences();
    mutation.reject(new Error('response lost after commit'));

    await expect(deletion).rejects.toThrow('response lost after commit');
    expect(api.listNotificationOccurrences).toHaveBeenCalledTimes(1);
    expect(store.occurrences).toEqual([]);
    expect(store.unreadNotificationCount).toBe(0);
  });

  it('coalesces authoritative reconciliation when concurrent deletions fail', async () => {
    const firstMutation = deferred<number>();
    const secondMutation = deferred<number>();
    const api = makeAPI({ notifications: page([mention('n1'), mention('n2')], 2) });
    api.batchDeleteNotificationOccurrences
      .mockReturnValueOnce(firstMutation.promise)
      .mockReturnValueOnce(secondMutation.promise);
    const store = new NotificationStore(api);
    store.replaceOccurrenceProjection(notificationPage(page([mention('n1'), mention('n2')], 2)));

    const firstDeletion = store.deleteOccurrences(['n1']);
    const secondDeletion = store.deleteOccurrences(['n2']);
    expect(store.occurrences).toEqual([]);
    expect(store.unreadNotificationCount).toBe(0);

    secondMutation.reject(new Error('second offline'));
    firstMutation.reject(new Error('first offline'));
    await Promise.all([
      expect(firstDeletion).rejects.toThrow('first offline'),
      expect(secondDeletion).rejects.toThrow('second offline')
    ]);
    expect(api.listNotificationOccurrences).toHaveBeenCalledTimes(1);
    expect(store.occurrences.map(({ id }) => id).sort()).toEqual(['n1', 'n2']);
    expect(store.unreadNotificationCount).toBe(2);
  });

  it('reconciles the result when one of two concurrent optimistic deletions fails', async () => {
    const firstMutation = deferred<number>();
    const secondMutation = deferred<number>();
    const api = makeAPI({ notifications: page([mention('n2')]) });
    api.batchDeleteNotificationOccurrences
      .mockReturnValueOnce(firstMutation.promise)
      .mockReturnValueOnce(secondMutation.promise);
    const store = new NotificationStore(api);
    store.replaceOccurrenceProjection(notificationPage(page([mention('n1'), mention('n2')], 2)));

    const firstDeletion = store.deleteOccurrences(['n1']);
    const secondDeletion = store.deleteOccurrences(['n2']);
    firstMutation.resolve(1);
    secondMutation.reject(new Error('offline'));
    await Promise.all([
      expect(firstDeletion).resolves.toBeUndefined(),
      expect(secondDeletion).rejects.toThrow('offline')
    ]);

    expect(api.listNotificationOccurrences).toHaveBeenCalledTimes(1);
    expect(store.occurrences.map(({ id }) => id)).toEqual(['n2']);
    expect(store.unreadNotificationCount).toBe(1);
  });

  it('does not restore a deleted occurrence when an older read fails later', async () => {
    const readMutation = deferred<NotificationOccurrenceItem>();
    const api = makeAPI();
    api.markNotificationRead.mockReturnValueOnce(readMutation.promise);
    const store = new NotificationStore(api);
    store.replaceOccurrenceProjection(notificationPage(page([mention('n1')])));

    const marking = store.markRead('n1');
    const deletion = store.deleteOccurrences(['n1']);
    readMutation.reject(new Error('read offline'));

    await expect(marking).resolves.toBe(false);
    await expect(deletion).resolves.toBeUndefined();
    expect(store.occurrences).toEqual([]);
    expect(store.unreadNotificationCount).toBe(0);
  });

  it('does not roll a failed deletion back over a newer authoritative projection', async () => {
    const mutation = deferred<number>();
    const api = makeAPI();
    api.batchDeleteNotificationOccurrences.mockReturnValueOnce(mutation.promise);
    const store = new NotificationStore(api);
    store.replaceOccurrenceProjection(notificationPage(page([mention('n1')])));

    const deletion = store.deleteOccurrences(['n1']);
    store.replaceOccurrenceProjection(notificationPage(page([], 0)));
    mutation.reject(new Error('offline'));
    await expect(deletion).rejects.toThrow('offline');

    expect(store.occurrences).toEqual([]);
    expect(store.unreadNotificationCount).toBe(0);
  });

  it('optimistically decrements exact unread totals for occurrences outside the cached page', async () => {
    const api = makeAPI();
    const store = new NotificationStore(api);
    store.unreadNotificationCount = 5;
    store.importantUnreadNotificationCount = 4;
    store.roomUnreadCounts = { r1: 5 };
    store.roomImportantUnreadCounts = { r1: 4 };

    await store.deleteOccurrences(['older-1', 'older-2'], {
      unread: 2,
      importantUnread: 2,
      roomId: 'r1'
    });

    expect(store.unreadNotificationCount).toBe(3);
    expect(store.importantUnreadNotificationCount).toBe(2);
    expect(store.roomUnreadCounts).toEqual({ r1: 3 });
    expect(store.roomImportantUnreadCounts).toEqual({ r1: 2 });
  });

  it('updates exact room counts optimistically and reconciles them on failure', async () => {
    const mutation = deferred<NotificationOccurrenceItem>();
    const api = makeAPI({ notifications: page([mention('n1')]) });
    api.markNotificationRead.mockReturnValueOnce(mutation.promise);
    const store = new NotificationStore(api);
    store.replaceOccurrenceProjection(notificationPage(page([mention('n1')])));

    const marking = store.markRead('n1');

    expect(store.unreadNotificationCount).toBe(0);
    expect(store.importantUnreadNotificationCount).toBe(0);
    expect(store.roomUnreadCounts).toEqual({});
    expect(store.roomImportantUnreadCounts).toEqual({});

    mutation.reject(new Error('offline'));
    await expect(marking).resolves.toBe(false);
    expect(api.listNotificationOccurrences).toHaveBeenCalledTimes(1);
    expect(store.unreadNotificationCount).toBe(1);
    expect(store.importantUnreadNotificationCount).toBe(1);
    expect(store.roomUnreadCounts).toEqual({ r1: 1 });
    expect(store.roomImportantUnreadCounts).toEqual({ r1: 1 });
  });

  it('reads an occurrence found outside the cached page with exact room and attention updates', async () => {
    const api = makeAPI({ notifications: page([mention('older')]) });
    const mutation = deferred<NotificationOccurrenceItem>();
    api.markNotificationRead.mockReturnValueOnce(mutation.promise);
    const store = new NotificationStore(api);
    store.unreadNotificationCount = 1;
    store.importantUnreadNotificationCount = 1;
    store.roomUnreadCounts = { r1: 1 };
    store.roomImportantUnreadCounts = { r1: 1 };

    await expect(store.fetchRoomNotification('r1')).resolves.toMatchObject({
      notification: { id: 'older' }
    });
    const marking = store.markRead('older');

    expect(store.unreadNotificationCount).toBe(0);
    expect(store.importantUnreadNotificationCount).toBe(0);
    expect(store.roomUnreadCounts).toEqual({});
    expect(store.roomImportantUnreadCounts).toEqual({});

    mutation.resolve(store.occurrences[0]!);
    await expect(marking).resolves.toBe(true);
  });

  it('reconciles only the failed one of two concurrent reads', async () => {
    const firstMutation = deferred<NotificationOccurrenceItem>();
    const secondMutation = deferred<NotificationOccurrenceItem>();
    const api = makeAPI();
    const authoritative = notificationPage(page([mention('n1'), mention('n2')], 2));
    authoritative.occurrences[1]!.unread = false;
    authoritative.unreadCount = 1;
    authoritative.importantUnreadCount = 1;
    authoritative.roomUnreadCounts = { r1: 1 };
    authoritative.roomImportantUnreadCounts = { r1: 1 };
    api.listNotificationOccurrences.mockResolvedValue(authoritative);
    api.markNotificationRead
      .mockReturnValueOnce(firstMutation.promise)
      .mockReturnValueOnce(secondMutation.promise);
    const store = new NotificationStore(api);
    store.replaceOccurrenceProjection(notificationPage(page([mention('n1'), mention('n2')], 2)));

    const first = store.markRead('n1');
    const second = store.markRead('n2');
    secondMutation.resolve(store.occurrences.find(({ id }) => id === 'n2')!);
    await expect(second).resolves.toBe(true);
    firstMutation.reject(new Error('offline'));
    await expect(first).resolves.toBe(false);

    expect(store.occurrences.find(({ id }) => id === 'n1')?.unread).toBe(true);
    expect(store.occurrences.find(({ id }) => id === 'n2')?.unread).toBe(false);
    expect(store.occurrences.map(({ id }) => id)).toEqual(['n1', 'n2']);
    expect(store.unreadNotificationCount).toBe(1);
    expect(store.roomUnreadCounts).toEqual({ r1: 1 });
  });

  it('keeps a newer read request tracked when an older read finishes', async () => {
    const firstMutation = deferred<NotificationOccurrenceItem>();
    const secondMutation = deferred<NotificationOccurrenceItem>();
    const api = makeAPI();
    api.markNotificationRead
      .mockReturnValueOnce(firstMutation.promise)
      .mockReturnValueOnce(secondMutation.promise);
    const store = new NotificationStore(api);
    const response = notificationPage(page([mention('n1')]));
    store.replaceOccurrenceProjection(response);

    const first = store.markRead('n1');
    store.replaceOccurrenceProjection(response);
    const second = store.markRead('n1');
    firstMutation.resolve(response.occurrences[0]!);
    await expect(first).resolves.toBe(true);

    const deletion = store.deleteOccurrences(['n1']);
    const settled = vi.fn();
    void deletion.then(settled);
    await Promise.resolve();
    await Promise.resolve();
    expect(settled).not.toHaveBeenCalled();

    secondMutation.resolve(response.occurrences[0]!);
    await expect(second).resolves.toBe(true);
    await expect(deletion).resolves.toBeUndefined();
  });

  it('reconciles authoritatively when a read and following delete both fail', async () => {
    const readMutation = deferred<NotificationOccurrenceItem>();
    const deleteMutation = deferred<number>();
    const api = makeAPI({ notifications: page([mention('n1')]) });
    api.markNotificationRead.mockReturnValueOnce(readMutation.promise);
    api.batchDeleteNotificationOccurrences.mockReturnValueOnce(deleteMutation.promise);
    const store = new NotificationStore(api);
    store.replaceOccurrenceProjection(notificationPage(page([mention('n1')])));

    const marking = store.markRead('n1');
    const deletion = store.deleteOccurrences(['n1']);
    readMutation.reject(new Error('read offline'));
    deleteMutation.reject(new Error('delete offline'));
    await Promise.all([
      expect(marking).resolves.toBe(false),
      expect(deletion).rejects.toThrow('delete offline')
    ]);

    expect(store.occurrences.find(({ id }) => id === 'n1')?.unread).toBe(true);
    expect(store.occurrences.map(({ id }) => id)).toEqual(['n1']);
    expect(store.unreadNotificationCount).toBe(1);
    expect(store.roomUnreadCounts).toEqual({ r1: 1 });
  });

  it('reconciles authoritatively when a read and following delete-all both fail', async () => {
    const readMutation = deferred<NotificationOccurrenceItem>();
    const deleteMutation = deferred<number>();
    const api = makeAPI({ notifications: page([mention('n1')]) });
    api.markNotificationRead.mockReturnValueOnce(readMutation.promise);
    api.deleteAllNotificationOccurrences.mockReturnValueOnce(deleteMutation.promise);
    const store = new NotificationStore(api);
    store.replaceOccurrenceProjection(notificationPage(page([mention('n1')])));

    const marking = store.markRead('n1');
    const deletion = store.deleteAllOccurrences();
    readMutation.reject(new Error('read offline'));
    deleteMutation.reject(new Error('delete offline'));
    await Promise.all([
      expect(marking).resolves.toBe(false),
      expect(deletion).rejects.toThrow('delete offline')
    ]);

    expect(store.occurrences.find(({ id }) => id === 'n1')?.unread).toBe(true);
    expect(store.occurrences.map(({ id }) => id)).toEqual(['n1']);
    expect(store.unreadNotificationCount).toBe(1);
    expect(store.roomUnreadCounts).toEqual({ r1: 1 });
  });

  it('discards a list request invalidated by deleting occurrences', async () => {
    const list = deferred<NotificationOccurrencePage>();
    const mutation = deferred<number>();
    const api = makeAPI();
    api.listNotificationOccurrences.mockReturnValueOnce(list.promise);
    api.batchDeleteNotificationOccurrences.mockReturnValueOnce(mutation.promise);
    const store = new NotificationStore(api);
    store.replaceOccurrenceProjection(notificationPage(page([mention('n1')])));

    const fetch = store.fetch();
    const deletion = store.deleteOccurrences(['n1']);
    list.resolve(notificationPage(page([mention('n1')])));
    mutation.resolve(1);
    await Promise.all([fetch, deletion]);

    expect(api.listNotificationOccurrences).toHaveBeenCalledTimes(1);
    expect(store.occurrences).toEqual([]);
  });

  it('deletes all occurrences optimistically', async () => {
    const mutation = deferred<number>();
    const api = makeAPI();
    api.deleteAllNotificationOccurrences.mockReturnValueOnce(mutation.promise);
    const store = new NotificationStore(api);
    store.replaceOccurrenceProjection(notificationPage(page([mention('n1'), mention('n2')], 2)));

    const deletion = store.deleteAllOccurrences();

    expect(store.occurrences).toEqual([]);
    expect(store.unreadNotificationCount).toBe(0);
    expect(store.importantUnreadNotificationCount).toBe(0);

    mutation.resolve(2);
    await deletion;
    expect(api.deleteAllNotificationOccurrences).toHaveBeenCalledTimes(1);
  });

  it('updates ambient and important unread totals independently', async () => {
    const api = makeAPI();
    const store = new NotificationStore(api);
    const response = notificationPage(page([mention('ambient'), mention('important')], 2));
    response.occurrences[0]!.attentionLevel = NotificationAttentionLevel.AMBIENT;
    response.importantUnreadCount = 1;
    response.roomImportantUnreadCounts = { r1: 1 };
    store.replaceOccurrenceProjection(response);

    await store.deleteOccurrences(['ambient']);
    expect(store.unreadNotificationCount).toBe(1);
    expect(store.importantUnreadNotificationCount).toBe(1);
    expect(store.roomUnreadCounts).toEqual({ r1: 1 });
    expect(store.roomImportantUnreadCounts).toEqual({ r1: 1 });

    await store.markRead('important');
    expect(store.unreadNotificationCount).toBe(0);
    expect(store.importantUnreadNotificationCount).toBe(0);
    expect(store.roomUnreadCounts).toEqual({});
    expect(store.roomImportantUnreadCounts).toEqual({});
  });

  it('keeps an ambient-only room neutral after reading its last important occurrence', async () => {
    const api = makeAPI();
    const store = new NotificationStore(api);
    const response = notificationPage(page([mention('ambient'), mention('important')], 2));
    response.occurrences[0]!.attentionLevel = NotificationAttentionLevel.AMBIENT;
    response.importantUnreadCount = 1;
    response.roomImportantUnreadCounts = { r1: 1 };
    store.replaceOccurrenceProjection(response);

    await store.markRead('important');

    expect(store.unreadNotificationCount).toBe(1);
    expect(store.importantUnreadNotificationCount).toBe(0);
    expect(store.roomUnreadCounts).toEqual({ r1: 1 });
    expect(store.roomImportantUnreadCounts).toEqual({});
  });

  it('normalizes the room, thread, and event used by push payloads', () => {
    const threadMention = {
      ...mention('thread-mention'),
      room: { id: 'room-2', name: 'general' },
      eventId: 'mention-event',
      threadRootId: 'thread-root'
    };
    const threadReply = {
      ...mention('thread-reply'),
      signalKind: NotificationSignalKind.REPLY,
      room: { id: 'room-2', name: 'general' },
      eventId: 'reply-event',
      threadRootId: 'thread-root'
    };
    const roomMessage = {
      ...mention('room-message'),
      signalKind: NotificationSignalKind.FOLLOWED_ROOM,
      room: { id: 'room-news', name: 'news' },
      eventId: 'room-event',
      threadRootId: 'thread-root'
    };

    expect(notificationTarget(threadMention)).toMatchObject({
      roomId: 'room-2',
      eventId: 'mention-event',
      threadRootId: 'thread-root'
    });
    expect(notificationTarget(threadReply)).toMatchObject({
      roomId: 'room-2',
      eventId: 'reply-event',
      threadRootId: 'thread-root'
    });

    expect(notificationTarget(roomMessage)).toMatchObject({
      roomId: 'room-news',
      eventId: 'room-event',
      threadRootId: 'thread-root'
    });
  });

  it('routes notifications using their signal and target', () => {
    const threadReply = {
      ...mention('thread-reply-kind'),
      signalKind: NotificationSignalKind.REPLY,
      actor: null,
      room: { id: 'room-kind', name: 'general' },
      eventId: 'reply-event',
      threadRootId: 'thread-root'
    };
    const dm = {
      ...mention('dm-kind'),
      signalKind: NotificationSignalKind.DIRECT_MESSAGE,
      actor: null,
      room: { id: 'dm-room', name: '' }
    };

    expect(notificationTarget(dm).isDM).toBe(true);
    expect(notificationTarget(threadReply)).toMatchObject({
      isDM: false,
      roomId: 'room-kind',
      eventId: 'reply-event',
      threadRootId: 'thread-root'
    });
  });

  it('retains existing notifications when the server returns an API error', async () => {
    const store = new NotificationStore(
      makeAPI({
        notificationsError: new Error('Cannot query field "threadRootEventId"')
      })
    );
    // Pre-populate as if a previous fetch had succeeded.
    store.occurrences = [mention('original')];

    await store.fetch();

    expect(store.occurrences).toHaveLength(1);
    expect(store.occurrences[0].id).toBe('original');
    expect((store.error as Error).message).toContain('Cannot query field');
    expect(store.hasLoaded).toBe(false);
    expect(consoleError).toHaveBeenCalled();
  });

  it('does not throw on API error', async () => {
    const store = new NotificationStore(
      makeAPI({ notificationsError: new Error('something broke') })
    );
    await expect(store.fetch()).resolves.toBeUndefined();
    expect(store.error).toMatchObject({ message: 'something broke' });
  });

  it('does not throw on network/transport error', async () => {
    const store = new NotificationStore(makeAPI({ notificationsError: new Error('network down') }));
    store.occurrences = [mention('keepme')];
    await expect(store.fetch()).resolves.toBeUndefined();
    // Existing notifications survive a network blip too.
    expect(store.occurrences).toHaveLength(1);
    expect(store.error).toMatchObject({ message: 'network down' });
  });

  // Per-instance isolation: each instance has its own NotificationStore, and
  // an error in one must not affect notifications loaded on another.
  it('one store failing does not affect a sibling store', async () => {
    const homeStore = new NotificationStore(makeAPI({ notifications: page([mention('h1')]) }));
    const remoteStore = new NotificationStore(
      makeAPI({ notificationsError: new Error('Cannot query field "threadRootEventId"') })
    );

    await Promise.all([homeStore.fetch(), remoteStore.fetch()]);

    expect(homeStore.occurrences).toHaveLength(1);
    expect(homeStore.error).toBeNull();
    expect(remoteStore.occurrences).toHaveLength(0);
    expect((remoteStore.error as Error).message).toContain('Cannot query field');
  });
});

describe('native push reconciliation', () => {
  it('uses a fresh read instead of optimistic or reset state', async () => {
    const api = makeAPI({ notifications: page([mention('unread')]) });
    const store = new NotificationStore(api);
    store.resetProjectionState();
    expect(await store.handledPushNotificationIds(['unread', 'deleted'])).toEqual(
      new Set(['deleted'])
    );
  });

  it('keeps unknown IDs in partial pages while closing explicit read rows', async () => {
    const api = makeAPI({
      notifications: {
        items: [{ ...mention('read'), unread: false }, mention('unread')],
        totalCount: 100,
        hasMore: true
      }
    });
    const store = new NotificationStore(api);
    expect(await store.handledPushNotificationIds(['read', 'unread', 'older'])).toEqual(
      new Set(['read'])
    );
  });

  it('closes unknown IDs when the fresh total has no unread occurrences', async () => {
    const api = makeAPI();
    api.listNotificationOccurrences.mockResolvedValue({
      ...notificationPage(page([])),
      hasMore: true,
      unreadCount: 0
    });
    const store = new NotificationStore(api);
    expect(await store.handledPushNotificationIds(['older'])).toEqual(new Set(['older']));
  });

  it('waits for confirmed deletion and retains exact IDs outside the first page', async () => {
    const api = makeAPI({ notifications: { items: [], totalCount: 100, hasMore: true } });
    const deletion = deferred<number>();
    api.batchDeleteNotificationOccurrences.mockReturnValue(deletion.promise);
    const store = new NotificationStore(api);
    const pending = store.deleteOccurrences(['older']);
    expect(await store.handledPushNotificationIds(['older'])).toEqual(new Set());
    expect(api.listNotificationOccurrences).not.toHaveBeenCalled();
    deletion.resolve(1);
    await pending;
    expect(await store.handledPushNotificationIds(['older'])).toEqual(new Set(['older']));
  });

  it('does not close an occurrence after a failed optimistic deletion', async () => {
    const api = makeAPI({ notifications: page([mention('kept')]) });
    api.batchDeleteNotificationOccurrences.mockRejectedValue(new Error('failed'));
    const store = new NotificationStore(api);
    await expect(store.deleteOccurrences(['kept'])).rejects.toThrow('failed');
    expect(await store.handledPushNotificationIds(['kept'])).toEqual(new Set());
  });

  it('remembers confirmed reads even outside the retained page', async () => {
    const api = makeAPI({ notifications: { items: [], totalCount: 100, hasMore: true } });
    const store = new NotificationStore(api);
    await store.markRead('older');
    expect(await store.handledPushNotificationIds(['older'])).toEqual(new Set(['older']));
  });

  it('keeps confirmed handling usable when another notification cannot be queried', async () => {
    const api = makeAPI();
    const store = new NotificationStore(api);
    await store.markRead('confirmed');
    api.listNotificationOccurrences.mockRejectedValue(new Error('offline'));
    expect(await store.handledPushNotificationIds(['confirmed', 'unknown'])).toEqual(
      new Set(['confirmed'])
    );
  });

  it('discards a stale server read after an authoritative replacement', async () => {
    const api = makeAPI();
    const read = deferred<NotificationOccurrencePage>();
    api.listNotificationOccurrences.mockReturnValue(read.promise);
    const store = new NotificationStore(api);
    const pending = store.handledPushNotificationIds(['new']);
    store.replaceOccurrenceProjection(notificationPage(page([mention('new')])));
    read.resolve(notificationPage(page([])));
    expect(await pending).toEqual(new Set());
  });
});

describe('notification fallback freshness and retained alert evidence', () => {
  afterEach(() => {
    vi.useRealTimers();
  });

  it('reuses a recent projection read, then recovers a missed hint when its age limit expires', async () => {
    vi.useFakeTimers();
    const api = makeAPI();
    const store = new NotificationStore(api);
    store.replaceOccurrenceProjection(notificationPage(page([mention('one')])));
    await store.reconcile(60_000);
    expect(api.listNotificationOccurrences).not.toHaveBeenCalled();
    vi.advanceTimersByTime(60_000);
    await store.reconcile(60_000);
    expect(api.listNotificationOccurrences).toHaveBeenCalledOnce();
    await store.reconcile();
    expect(api.listNotificationOccurrences).toHaveBeenCalledTimes(2);
  });

  it('shares overlapping fallback reads and allows immediate retries after failure', async () => {
    const api = makeAPI();
    const store = new NotificationStore(api);
    const read = deferred<NotificationOccurrencePage>();
    api.listNotificationOccurrences.mockReturnValueOnce(read.promise);
    const first = store.reconcile(60_000);
    const second = store.reconcile(60_000);
    expect(api.listNotificationOccurrences).toHaveBeenCalledOnce();
    read.reject(new Error('offline'));
    await Promise.all([first, second]);
    await store.reconcile(60_000);
    expect(api.listNotificationOccurrences).toHaveBeenCalledTimes(2);
  });

  it('does not reuse a read invalidated by a projection reset', async () => {
    const api = makeAPI();
    const store = new NotificationStore(api);
    const read = deferred<NotificationOccurrencePage>();
    api.listNotificationOccurrences.mockReturnValueOnce(read.promise);
    const stale = store.reconcile(60_000);
    store.resetProjectionState();
    await store.reconcile(60_000);
    expect(api.listNotificationOccurrences).toHaveBeenCalledTimes(2);
    read.resolve(notificationPage(page([mention('stale')])));
    await stale;
    expect(store.occurrences).toEqual([]);
  });

  it('keeps missing IDs on partial pages and clears them only with authoritative evidence', () => {
    const store = new NotificationStore(makeAPI());
    expect(store.knownHandledNotificationIds(['older'])).toEqual(new Set());
    const partial = { ...notificationPage(page([mention('newer')])), hasMore: true };
    store.replaceOccurrenceProjection(partial);
    expect(store.knownHandledNotificationIds(['older', 'newer'])).toEqual(new Set());
    store.replaceOccurrenceProjection({
      ...partial,
      occurrences: [{ ...mention('newer'), unread: false }]
    });
    expect(store.knownHandledNotificationIds(['older', 'newer'])).toEqual(new Set(['newer']));
    store.replaceOccurrenceProjection({ ...partial, occurrences: [], unreadCount: 0 });
    expect(store.knownHandledNotificationIds(['older'])).toEqual(new Set(['older']));
    store.resetProjectionState();
    expect(store.knownHandledNotificationIds(['older'])).toEqual(new Set());
    store.replaceOccurrenceProjection(notificationPage(page([])));
    expect(store.knownHandledNotificationIds(['older'])).toEqual(new Set(['older']));
  });

  it('does not treat optimistic deletion as confirmed handling', async () => {
    const api = makeAPI();
    const store = new NotificationStore(api);
    store.replaceOccurrenceProjection(notificationPage(page([mention('one')])));
    const deletion = deferred<number>();
    api.batchDeleteNotificationOccurrences.mockReturnValueOnce(deletion.promise);
    const pending = store.deleteOccurrences(['one']);
    expect(store.knownHandledNotificationIds(['one'])).toEqual(new Set());
    deletion.resolve(1);
    await pending;
    expect(store.knownHandledNotificationIds(['one'])).toEqual(new Set(['one']));
    await store.reconcile(60_000);
    expect(api.listNotificationOccurrences).toHaveBeenCalledOnce();
  });
});
