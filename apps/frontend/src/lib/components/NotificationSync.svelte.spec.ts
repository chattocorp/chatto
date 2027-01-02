import { beforeEach, describe, expect, it, vi } from 'vitest';
import { RealtimeProjectionUpdate } from '@chatto/client/realtime/eventBus';
import { render } from 'vitest-browser-svelte';
import NotificationSync from './NotificationSync.svelte';
import type { ProjectionHandler } from '@chatto/client/realtime/eventBus';
import { NotificationOccurrencesChangedEvent } from '@chatto/api-types/realtime/v1/events_pb';
import { RealtimeEvent } from '@chatto/api-types/realtime/v1/realtime_pb';
import { PresenceStatus } from '@chatto/api-types/api/v1/presence_pb';
import { NotificationAttentionLevel } from '@chatto/client/api/notifications';

const { mocks } = vi.hoisted(() => {
  const createBus = () => {
    const listeners = new Set<ProjectionHandler>();
    return {
      listeners,
      subscribe: (listener: ProjectionHandler) => {
        listeners.add(listener);
        return () => listeners.delete(listener);
      }
    };
  };
  const buses = {
    origin: createBus(),
    remote: createBus()
  };
  const createStore = () =>
    withAttention({
      isAuthenticated: true,
      currentUser: { user: { id: 'viewer' } },
      get viewerId(): string | null {
        return this.currentUser.user.id;
      },
      get accountId(): string | null {
        return this.currentUser.user.id;
      },
      waitForRealtimeResourceRefresh: vi.fn(async () => true),
      reconcileNotifications: vi.fn(async () => {}),
      notifications: {
        occurrences: [] as Array<{
          id?: string;
          unread: boolean;
          attentionLevel: NotificationAttentionLevel;
        }>,
        count: 0,
        unreadNotificationCount: 0,
        importantUnreadNotificationCount: 0,
        hasLoaded: true,
        nextExpiryAt: null as string | null,
        fetch: vi.fn(async () => {})
      },
      /** Notification attention over the notification mock. */
      attention: {
        notifications: null as unknown as {
          unreadNotificationCount: number;
          importantUnreadNotificationCount: number;
        },
        get counts() {
          return {
            unreadNotificationCount: this.notifications.unreadNotificationCount,
            importantUnreadNotificationCount: this.notifications.importantUnreadNotificationCount
          };
        },
        needsAttention: vi.fn((row: { unread: boolean }) => row.unread)
      }
    });
  function withAttention<
    T extends { notifications: object; attention: { notifications: unknown } }
  >(store: T): T {
    // Read the current notification mock; a test can replace it.
    Object.defineProperty(store.attention, 'notifications', { get: () => store.notifications });
    return store;
  }
  const stores = {
    origin: createStore(),
    remote: createStore()
  };

  return {
    mocks: {
      buses,
      servers: [{ id: 'origin' }],
      stores,
      badgeRefreshHandlers: new Set<() => void>(),
      playNotificationSound: vi.fn(),
      presencePreference: { status: 0 },
      remotePresencePreference: { status: 0 },
      updateAppBadge: vi.fn(async () => {}),
      soundPreferences: {
        origin: {
          notificationSound: 'soft',
          notificationSoundFilters: {
            volume: 1,
            highPassHz: 20,
            lowPassHz: 20000,
            echo: 0,
            reverb: 0,
            crunch: 0
          }
        },
        remote: {
          notificationSound: 'pop',
          notificationSoundFilters: {
            volume: 0.5,
            highPassHz: 20,
            lowPassHz: 20000,
            echo: 0,
            reverb: 0,
            crunch: 0
          }
        }
      }
    }
  };
});

// The store mock also carries the frontend UI state of its server.
vi.mock(
  '$lib/state/servers/serverUi',
  async () => (await import('$lib/test-utils/serverUiMock')).serverUiIsStore
);

vi.mock('$lib/client', async () => ({
  ...(await import('$lib/test-utils/clientMock')).clientMockDefaults,
  serverRegistry: {
    get servers() {
      return mocks.servers;
    },
    getStore: vi.fn((serverId: 'origin' | 'remote') => mocks.stores[serverId])
  },
  eventBusManager: {
    getBus: vi.fn((serverId: 'origin' | 'remote') => mocks.buses[serverId])
  }
}));

vi.mock('$lib/state/serverNotificationPreferences.svelte', () => ({
  getServerNotificationPreferences: (serverId: 'origin' | 'remote') =>
    mocks.soundPreferences[serverId]
}));

vi.mock('$lib/audio/notificationSounds', async (original) => ({
  ...(await original<typeof import('$lib/audio/notificationSounds')>()),
  playNotificationSound: mocks.playNotificationSound
}));

// Push cleanup has separate coverage; these tests exercise in-app sound and badges.
vi.mock('./PushNotificationSync.svelte', () => ({ default: () => {} }));

vi.mock('$lib/state/servers/presencePreference', () => ({
  presencePreferences: {
    get: ({ serverId }: { serverId: string }) =>
      serverId === 'remote' ? mocks.remotePresencePreference : mocks.presencePreference
  }
}));

vi.mock('$lib/notifications/appBadge', () => ({
  listenForAppBadgeRefresh: vi.fn((handler: () => void) => {
    mocks.badgeRefreshHandlers.add(handler);
    return () => mocks.badgeRefreshHandlers.delete(handler);
  }),
  updateAppBadge: mocks.updateAppBadge
}));

function dispatch(
  playNotificationSound = false,
  eventId = 'event-id',
  serverId: 'origin' | 'remote' = 'origin',
  notificationId = 'notification-id'
) {
  const event = new RealtimeProjectionUpdate({
    event: new RealtimeEvent({
      id: eventId,
      event: {
        case: 'notificationOccurrencesChanged',
        value: new NotificationOccurrencesChangedEvent({
          createdNotificationId: playNotificationSound ? notificationId : undefined
        })
      }
    })
  });

  for (const handler of mocks.buses[serverId].listeners) {
    handler(event);
  }
}

async function renderAndWaitForSubscription() {
  const result = await render(NotificationSync);
  const authenticatedServerCount = mocks.servers.filter(
    ({ id }) => mocks.stores[id as keyof typeof mocks.stores].isAuthenticated
  ).length;
  await vi.waitFor(() =>
    expect(Object.values(mocks.buses).reduce((count, bus) => count + bus.listeners.size, 0)).toBe(
      authenticatedServerCount
    )
  );
  await vi.waitFor(() => expect(mocks.badgeRefreshHandlers.size).toBe(1));
  return result;
}

describe('NotificationSync', () => {
  beforeEach(() => {
    for (const bus of Object.values(mocks.buses)) bus.listeners.clear();
    mocks.badgeRefreshHandlers.clear();
    vi.clearAllMocks();
    mocks.presencePreference.status = PresenceStatus.ONLINE;
    mocks.remotePresencePreference.status = PresenceStatus.ONLINE;

    mocks.servers.splice(0, mocks.servers.length, { id: 'origin' });
    for (const store of Object.values(mocks.stores)) {
      store.isAuthenticated = true;
      store.notifications.occurrences = [
        {
          id: 'notification-id',
          unread: true,
          attentionLevel: NotificationAttentionLevel.IMPORTANT
        }
      ];
      store.waitForRealtimeResourceRefresh.mockReset().mockResolvedValue(true);
      store.notifications.count = 0;
      store.notifications.unreadNotificationCount = 0;
      store.notifications.importantUnreadNotificationCount = 0;
      store.notifications.hasLoaded = true;
      store.notifications.nextExpiryAt = null;
      store.notifications.fetch.mockClear();
      store.reconcileNotifications.mockClear();
      store.attention.needsAttention.mockReset().mockImplementation((row) => row.unread);
    }
  });

  it('plays a sound for an eligible live in-app notification creation', async () => {
    await renderAndWaitForSubscription();

    dispatch(true);

    await vi.waitFor(() => expect(mocks.playNotificationSound).toHaveBeenCalledOnce());
  });

  it('keeps a viewed thread silent even while its server occurrence is unread', async () => {
    mocks.stores.origin.attention.needsAttention.mockReturnValue(false);
    await renderAndWaitForSubscription();
    dispatch(true);
    await vi.waitFor(() => expect(mocks.stores.origin.attention.needsAttention).toHaveBeenCalled());
    expect(mocks.playNotificationSound).not.toHaveBeenCalled();
    expect(mocks.stores.origin.notifications.occurrences[0].unread).toBe(true);
  });

  it('keeps a new Ambient notification silent despite existing Important notifications', async () => {
    mocks.stores.origin.notifications.occurrences.push({
      id: 'ambient-notification',
      unread: true,
      attentionLevel: NotificationAttentionLevel.AMBIENT
    });
    await renderAndWaitForSubscription();

    dispatch(true, 'ambient-event', 'origin', 'ambient-notification');
    await Promise.resolve();

    expect(mocks.playNotificationSound).not.toHaveBeenCalled();
  });

  it.each([
    { name: 'Ambient-only', secondLevel: NotificationAttentionLevel.AMBIENT, sounds: 0 },
    { name: 'mixed-attention', secondLevel: NotificationAttentionLevel.IMPORTANT, sounds: 1 }
  ])('plays $sounds sounds for an unread $name creation batch', async ({ secondLevel, sounds }) => {
    const read = Promise.withResolvers<boolean>();
    mocks.stores.origin.waitForRealtimeResourceRefresh.mockReturnValue(read.promise);
    await renderAndWaitForSubscription();

    dispatch(true);
    dispatch(true, 'second-event', 'origin', 'second-notification');
    // Attention must come from the completed resource read, not the retained row.
    mocks.stores.origin.notifications.occurrences = [
      { id: 'notification-id', unread: true, attentionLevel: NotificationAttentionLevel.AMBIENT },
      { id: 'second-notification', unread: true, attentionLevel: secondLevel }
    ];
    read.resolve(true);
    await read.promise;

    expect(mocks.playNotificationSound).toHaveBeenCalledTimes(sounds);
    expect(mocks.stores.origin.waitForRealtimeResourceRefresh).toHaveBeenCalledOnce();
  });

  it('uses the sound preference for the server that produced the event', async () => {
    mocks.servers.push({ id: 'remote' });
    await renderAndWaitForSubscription();

    dispatch(true, 'origin-event', 'origin');
    dispatch(true, 'remote-event', 'remote');

    await vi.waitFor(() => expect(mocks.playNotificationSound).toHaveBeenCalledTimes(2));

    expect(mocks.playNotificationSound).toHaveBeenNthCalledWith(
      1,
      'soft',
      mocks.soundPreferences.origin.notificationSoundFilters
    );
    expect(mocks.playNotificationSound).toHaveBeenNthCalledWith(
      2,
      'pop',
      mocks.soundPreferences.remote.notificationSoundFilters
    );
  });

  it('plays a repeated creation only once, even with different event IDs', async () => {
    await renderAndWaitForSubscription();

    dispatch(true, 'duplicate-sound-event');
    dispatch(true, 'another-envelope-for-the-same-notification');

    await vi.waitFor(() => expect(mocks.playNotificationSound).toHaveBeenCalledOnce());
  });

  it('waits for the resource read before it checks unread state', async () => {
    const read = Promise.withResolvers<boolean>();
    mocks.stores.origin.waitForRealtimeResourceRefresh.mockReturnValue(read.promise);
    mocks.stores.origin.notifications.occurrences = [];
    await renderAndWaitForSubscription();
    dispatch(true);
    expect(mocks.playNotificationSound).not.toHaveBeenCalled();
    mocks.stores.origin.notifications.occurrences = [
      {
        id: 'notification-id',
        unread: true,
        attentionLevel: NotificationAttentionLevel.IMPORTANT
      }
    ];
    read.resolve(true);
    await vi.waitFor(() => expect(mocks.playNotificationSound).toHaveBeenCalledOnce());
  });

  it.each(['read', 'missing', 'failed', 'dnd', 'signed-out'])(
    'does not sound when the resource read completes with %s state',
    async (state) => {
      const read = Promise.withResolvers<boolean>();
      mocks.stores.origin.waitForRealtimeResourceRefresh.mockReturnValue(read.promise);
      await renderAndWaitForSubscription();
      dispatch(true);
      if (state === 'read') mocks.stores.origin.notifications.occurrences[0].unread = false;
      if (state === 'missing') mocks.stores.origin.notifications.occurrences = [];
      if (state === 'dnd') mocks.presencePreference.status = PresenceStatus.DO_NOT_DISTURB;
      if (state === 'signed-out') mocks.stores.origin.isAuthenticated = false;
      if (state === 'failed') read.reject(new Error('Read failed'));
      else read.resolve(true);
      await read.promise.catch(() => {});
      await Promise.resolve();
      expect(mocks.playNotificationSound).not.toHaveBeenCalled();
    }
  );

  it('does not play suppressed creations when DND ends', async () => {
    await renderAndWaitForSubscription();
    mocks.presencePreference.status = PresenceStatus.DO_NOT_DISTURB;
    dispatch(true);
    mocks.presencePreference.status = PresenceStatus.ONLINE;
    dispatch(true, 'duplicate-after-dnd');
    await Promise.resolve();
    expect(mocks.stores.origin.waitForRealtimeResourceRefresh).not.toHaveBeenCalled();
    expect(mocks.playNotificationSound).not.toHaveBeenCalled();
  });

  it('suppresses DND sounds only on that server', async () => {
    mocks.servers.push({ id: 'remote' });
    mocks.presencePreference.status = PresenceStatus.DO_NOT_DISTURB;
    await renderAndWaitForSubscription();
    dispatch(true, 'origin-event', 'origin');
    dispatch(true, 'remote-event', 'remote');
    await vi.waitFor(() => expect(mocks.playNotificationSound).toHaveBeenCalledOnce());
    expect(mocks.stores.origin.waitForRealtimeResourceRefresh).not.toHaveBeenCalled();
    expect(mocks.stores.remote.waitForRealtimeResourceRefresh).toHaveBeenCalledOnce();
  });

  it('plays once for several creations in the same reconciliation batch', async () => {
    const read = Promise.withResolvers<boolean>();
    mocks.stores.origin.waitForRealtimeResourceRefresh.mockReturnValue(read.promise);
    mocks.stores.origin.notifications.occurrences.push({
      id: 'second-notification',
      unread: true,
      attentionLevel: NotificationAttentionLevel.IMPORTANT
    });
    await renderAndWaitForSubscription();
    dispatch(true);
    dispatch(true, 'second-event', 'origin', 'second-notification');
    read.resolve(true);
    await vi.waitFor(() => expect(mocks.playNotificationSound).toHaveBeenCalledOnce());
    expect(mocks.stores.origin.waitForRealtimeResourceRefresh).toHaveBeenCalledOnce();
  });

  it('stays silent when a queued resource read failed', async () => {
    mocks.stores.origin.waitForRealtimeResourceRefresh.mockResolvedValue(false);
    await renderAndWaitForSubscription();
    dispatch(true);
    await Promise.resolve();
    expect(mocks.playNotificationSound).not.toHaveBeenCalled();
  });

  it('does not sound after the component is removed', async () => {
    const read = Promise.withResolvers<boolean>();
    mocks.stores.origin.waitForRealtimeResourceRefresh.mockReturnValue(read.promise);
    const component = await renderAndWaitForSubscription();
    dispatch(true);
    await component.unmount();
    read.resolve(true);
    await read.promise;
    expect(mocks.playNotificationSound).not.toHaveBeenCalled();
  });

  it('does not borrow notification state from another server', async () => {
    mocks.servers.push({ id: 'remote' });
    mocks.stores.remote.notifications.occurrences = [];
    await renderAndWaitForSubscription();
    dispatch(true, 'remote-event', 'remote');
    await Promise.resolve();
    expect(mocks.playNotificationSound).not.toHaveBeenCalled();
  });

  it('periodically reconciles notification state after missed live hints', async () => {
    vi.useFakeTimers();
    try {
      await renderAndWaitForSubscription();
      await vi.advanceTimersByTimeAsync(60_000);
      // The store decides from the realtime state whether the tick reads.
      expect(mocks.stores.origin.reconcileNotifications).toHaveBeenCalledOnce();
    } finally {
      vi.useRealTimers();
    }
  });

  it('does not play a sound when the replacement does not request one', async () => {
    await renderAndWaitForSubscription();

    dispatch(false);

    expect(mocks.playNotificationSound).not.toHaveBeenCalled();
  });

  it('does not play a sound for reconciliation', async () => {
    await renderAndWaitForSubscription();

    dispatch();

    expect(mocks.playNotificationSound).not.toHaveBeenCalled();
  });

  it('refreshes authoritative notification state at the next expiry boundary', async () => {
    mocks.stores.origin.notifications.nextExpiryAt = new Date().toISOString();
    await renderAndWaitForSubscription();

    await vi.waitFor(() => expect(mocks.stores.origin.notifications.fetch).toHaveBeenCalledOnce());
  });

  it('uses an unnumbered badge for important unread notifications', async () => {
    mocks.stores.origin.notifications.unreadNotificationCount = 2;
    mocks.stores.origin.notifications.importantUnreadNotificationCount = 2;

    await renderAndWaitForSubscription();

    await vi.waitFor(() => expect(mocks.updateAppBadge).toHaveBeenCalledWith({ kind: 'flag' }));
  });

  it('clears the badge when only ambient notifications are unread', async () => {
    mocks.stores.origin.notifications.unreadNotificationCount = 1;

    await renderAndWaitForSubscription();

    await vi.waitFor(() => expect(mocks.updateAppBadge).toHaveBeenCalledWith({ kind: 'clear' }));
  });

  it('uses the server aggregate independently of the bounded group page', async () => {
    mocks.stores.origin.notifications.unreadNotificationCount = 3;
    mocks.stores.origin.notifications.importantUnreadNotificationCount = 1;
    mocks.stores.origin.notifications.occurrences = [];

    await renderAndWaitForSubscription();

    await vi.waitFor(() => expect(mocks.updateAppBadge).toHaveBeenCalledWith({ kind: 'flag' }));
  });

  it('includes important attention from another authenticated server', async () => {
    mocks.servers.push({ id: 'remote' });
    mocks.stores.origin.notifications.unreadNotificationCount = 1;
    mocks.stores.remote.notifications.unreadNotificationCount = 2;
    mocks.stores.remote.notifications.importantUnreadNotificationCount = 1;

    await renderAndWaitForSubscription();

    await vi.waitFor(() => expect(mocks.updateAppBadge).toHaveBeenCalledWith({ kind: 'flag' }));
  });

  it('ignores important attention from signed-out servers', async () => {
    mocks.servers.push({ id: 'remote' });
    mocks.stores.remote.isAuthenticated = false;
    mocks.stores.remote.notifications.importantUnreadNotificationCount = 3;

    await renderAndWaitForSubscription();

    await vi.waitFor(() => expect(mocks.updateAppBadge).toHaveBeenCalledWith({ kind: 'clear' }));
  });

  it('reasserts the unchanged aggregate badge after a regular push', async () => {
    mocks.stores.origin.notifications.unreadNotificationCount = 1;
    mocks.stores.origin.notifications.importantUnreadNotificationCount = 1;
    await renderAndWaitForSubscription();
    await vi.waitFor(() => expect(mocks.updateAppBadge).toHaveBeenCalledWith({ kind: 'flag' }));
    mocks.updateAppBadge.mockClear();

    for (const refresh of mocks.badgeRefreshHandlers) refresh();

    await vi.waitFor(() => expect(mocks.updateAppBadge).toHaveBeenCalledWith({ kind: 'flag' }));
  });

  it('clears the flag after the last important notification is read with ambient activity remaining', async () => {
    const notifications = $state(mocks.stores.origin.notifications);
    mocks.stores.origin.notifications = notifications;
    mocks.stores.origin.notifications.unreadNotificationCount = 2;
    mocks.stores.origin.notifications.importantUnreadNotificationCount = 1;
    await renderAndWaitForSubscription();
    expect(mocks.updateAppBadge).toHaveBeenLastCalledWith({ kind: 'flag' });

    mocks.stores.origin.notifications.unreadNotificationCount = 1;
    mocks.stores.origin.notifications.importantUnreadNotificationCount = 0;
    await vi.waitFor(() =>
      expect(mocks.updateAppBadge).toHaveBeenLastCalledWith({ kind: 'clear' })
    );
  });

  it('clears an existing app badge once empty notification stores have loaded', async () => {
    await renderAndWaitForSubscription();

    await vi.waitFor(() => expect(mocks.updateAppBadge).toHaveBeenCalledWith({ kind: 'clear' }));
  });

  it('clears the app badge when the notification list contains only read notifications', async () => {
    mocks.stores.origin.notifications.occurrences = [
      {
        unread: false,
        attentionLevel: NotificationAttentionLevel.IMPORTANT
      }
    ];

    await renderAndWaitForSubscription();

    await vi.waitFor(() => expect(mocks.updateAppBadge).toHaveBeenCalledWith({ kind: 'clear' }));
  });

  it('owns a zero badge while signed out and reasserts it after a push', async () => {
    mocks.stores.origin.isAuthenticated = false;
    await render(NotificationSync);
    await vi.waitFor(() => expect(mocks.badgeRefreshHandlers.size).toBe(1));
    await vi.waitFor(() => expect(mocks.updateAppBadge).toHaveBeenCalledWith({ kind: 'clear' }));
    mocks.updateAppBadge.mockClear();

    for (const refresh of mocks.badgeRefreshHandlers) refresh();

    await vi.waitFor(() => expect(mocks.updateAppBadge).toHaveBeenCalledWith({ kind: 'clear' }));
  });

  it('does not clear the app badge before notifications have loaded', async () => {
    mocks.stores.origin.notifications.hasLoaded = false;

    await renderAndWaitForSubscription();

    expect(mocks.updateAppBadge).not.toHaveBeenCalled();
  });
});
