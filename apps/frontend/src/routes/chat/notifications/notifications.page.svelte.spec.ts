import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { render } from 'vitest-browser-svelte';
import { page as browserPage } from 'vitest/browser';
import '../../../app.css';
import { q } from '$lib/test-utils';
import { loadLocaleMessages } from '$lib/i18n/messages';
import { setReactiveLocale } from '$lib/i18n/state.svelte';
import { desktopNotificationContent } from '$lib/desktop/notificationContent';
import type { ServerStateStore } from '@chatto/client/server/store';
import {
  NotificationAttentionLevel,
  NotificationSignalKind,
  type NotificationOccurrenceItem
} from '@chatto/client/api/notifications';
import { TimeFormat } from '@chatto/api-types/api/v1/viewer_pb';
import { getToasts, toast } from '$lib/ui/toast';
import { NotificationStore } from '@chatto/client/server/notifications';
import { page as routePage } from '$app/state';
import { SvelteURL } from 'svelte/reactivity';

vi.mock('$app/state', async () => {
  const { SvelteURL } = await import('svelte/reactivity');
  return { page: { url: new SvelteURL('https://chat.example.test/chat/notifications') } };
});

// Mutate only the reactive URL owned by this mock.
const routeUrl = routePage.url;
if (!(routeUrl instanceof SvelteURL)) throw new Error('Expected the mock route URL');

const { mocks } = vi.hoisted(() => ({
  mocks: {
    goto: vi.fn(),
    servers: [{ id: 'origin', url: 'https://chat.example.test' }],
    stores: new Map<string, unknown>(),
    appUi: { disableRoomCallWideFor: vi.fn() },
    occurrence: {
      id: 'mention-1',
      createdAt: new Date().toISOString(),
      actor: null,
      room: { id: 'room-1', name: 'general' },
      eventId: 'event-1',
      threadRootId: 'thread-1',
      signalKind: 'directMentionReceived' as const,
      targetSupported: true,
      attentionLevel: 2 as const,
      unread: true
    },
    store: {
      accountId: 'viewer',
      onSessionEnded: () => () => {},
      onReset: () => () => {},
      projection: { rooms: new Map() },
      isAuthenticated: true,
      serverInfo: { name: 'Example Chat', iconUrl: null as string | null },
      currentUser: {
        user: {
          settings: null as {
            timezone?: string | null;
            timeFormat: TimeFormat;
          } | null
        }
      },
      notifications: {
        revokedRoomIds: new Set<string>(),
        canDisplayOccurrence: (occurrence: NotificationOccurrenceItem) =>
          !occurrence.room || !mocks.store.notifications.revokedRoomIds.has(occurrence.room.id),
        scrubbedUserIds: new Set<string>(),
        occurrences: [] as NotificationOccurrenceItem[],
        consumedCount: 0,
        totalCount: 0,
        hasMore: false,
        hasLoaded: false,
        error: null as string | null,
        fetch: vi.fn(),
        fetchPage: vi.fn(),
        markOccurrenceRead: vi.fn().mockResolvedValue(undefined),
        deleteOccurrences: vi.fn().mockResolvedValue(undefined),
        deleteAllOccurrences: vi.fn().mockResolvedValue(undefined)
      },
      pendingHighlights: { set: vi.fn() },
      navigation: { rooms: [], currentUserId: null }
    }
  }
}));

// Page titles are tested separately from this page's partial route/server fixtures.
// The store mock also carries the frontend UI state of its server.
vi.mock(
  '$lib/state/servers/serverUi',
  async () => (await import('$lib/test-utils/serverUiMock')).serverUiIsStore
);

vi.mock('$lib/client', async () => ({
  ...(await import('$lib/test-utils/clientMock')).clientMockDefaults,
  serverRegistry: {
    tryGetStore: vi.fn((serverId: string) => mocks.stores.get(serverId)),
    servers: mocks.servers,
    getStore: vi.fn((serverId: string) => mocks.stores.get(serverId)),
    isOriginServer: vi.fn((serverId: string) => serverId === 'origin'),
    getServer: vi.fn((serverId: string) => mocks.servers.find((server) => server.id === serverId))
  }
}));

vi.mock('$lib/render/pageTitle', () => ({ formatPageTitle: () => 'Chatto' }));

vi.mock('$app/navigation', () => ({
  goto: mocks.goto,
  pushState: vi.fn(),
  replaceState: vi.fn()
}));

vi.mock('$lib/state/appUi.svelte', () => ({
  getAppUiState: () => mocks.appUi
}));

vi.mock('$lib/state/userProfiles.svelte', () => ({
  getLiveBotOwnerUserId: (_userId: string, fallback: string | null) => fallback,
  getLiveBio: () => null,
  getLiveTimezone: () => null,
  getLiveDisplayName: (_userId: string, fallback: string) => fallback,
  getLiveAvatarUrl: (_userId: string, fallback: string | null) => fallback,
  getLiveAvatarUrlLarge: (_userId: string, fallback: string | null) => fallback,
  isCustomStatusActive: (status: unknown) => !!status,
  getLiveCustomStatus: (_userId: string, fallback: unknown) => fallback
}));

import NotificationsPage from './+page.svelte';

function page(
  occurrences: NotificationOccurrenceItem[] = [mocks.occurrence as NotificationOccurrenceItem],
  hasMore = false
) {
  return {
    occurrences,
    unreadCount: occurrences.filter((candidate) => candidate.unread).length,
    importantUnreadCount: occurrences.filter(
      (candidate) =>
        candidate.unread && candidate.attentionLevel === NotificationAttentionLevel.IMPORTANT
    ).length,
    roomUnreadCounts: {},
    roomImportantUnreadCounts: {},
    totalCount: occurrences.length,
    hasMore,
    nextExpiryAt: null
  };
}

/** Hover titles of the multi-server markers, which name each row's server host. */
function serverHosts(container: HTMLElement): string {
  return [...container.querySelectorAll<HTMLElement>('[data-testid="activity-server"]')]
    .map((marker) => marker.title)
    .join(' ');
}

function retainProjection(
  occurrences: NotificationOccurrenceItem[] = [mocks.occurrence as NotificationOccurrenceItem],
  hasMore = false,
  consumedCount = occurrences.length
) {
  mocks.store.notifications.occurrences = occurrences;
  mocks.store.notifications.consumedCount = consumedCount;
  mocks.store.notifications.totalCount = occurrences.length;
  mocks.store.notifications.hasMore = hasMore;
  mocks.store.notifications.hasLoaded = true;
  mocks.store.notifications.error = null;
}

describe('notifications page', () => {
  beforeEach(async () => {
    vi.clearAllMocks();
    routeUrl.href = 'https://chat.example.test/chat/notifications';
    mocks.goto.mockImplementation(async (target: string) => {
      routeUrl.href = new URL(target, routeUrl).href;
    });
    toast.clear();
    await loadLocaleMessages('en-GB');
    setReactiveLocale('en-GB');
    mocks.store.notifications.revokedRoomIds.clear();
    mocks.store.notifications.scrubbedUserIds.clear();
    retainProjection();
    mocks.store.notifications.fetch.mockResolvedValue(undefined);
    mocks.store.notifications.fetchPage.mockResolvedValue(page());
    mocks.store.notifications.deleteOccurrences.mockResolvedValue(undefined);
    mocks.store.notifications.deleteAllOccurrences.mockResolvedValue(undefined);
    mocks.store.currentUser.user.settings = null;
    mocks.servers.splice(0, mocks.servers.length, {
      id: 'origin',
      url: 'https://chat.example.test'
    });
    mocks.stores.clear();
    mocks.stores.set('origin', mocks.store);
  });

  afterEach(() => {
    vi.useRealTimers();
    vi.unstubAllGlobals();
  });

  it('combines unread and type filters across servers', async () => {
    retainProjection([
      {
        ...mocks.occurrence,
        id: 'read-reaction',
        signalKind: NotificationSignalKind.REACTION,
        unread: false
      },
      {
        ...mocks.occurrence,
        id: 'reply',
        signalKind: NotificationSignalKind.FOLLOWED_THREAD,
        eventId: 'reply-event'
      }
    ]);
    mocks.servers.push({ id: 'remote', url: 'https://remote.example.test' });
    mocks.stores.set('remote', {
      ...mocks.store,
      notifications: {
        ...mocks.store.notifications,
        occurrences: [
          {
            ...mocks.occurrence,
            id: 'remote-reaction',
            signalKind: NotificationSignalKind.REACTION
          }
        ]
      }
    });
    const screen = await render(NotificationsPage);
    await expect
      .poll(() => screen.container.querySelectorAll('[data-testid="notification-group"]').length)
      .toBe(3);
    await screen.getByRole('radio', { name: 'Reactions', exact: true }).click();
    await expect
      .poll(() => screen.container.querySelectorAll('[data-testid="notification-group"]').length)
      .toBe(2);
    await screen.getByRole('radio', { name: 'Unread', exact: true }).click();
    await expect
      .poll(() => screen.container.querySelectorAll('[data-testid="notification-group"]').length)
      .toBe(1);
    expect(serverHosts(screen.container)).toContain('remote.example.test');
    await screen.getByRole('radio', { name: 'Replies', exact: true }).click();
    await expect
      .poll(() => screen.container.querySelectorAll('[data-testid="notification-group"]').length)
      .toBe(1);
    expect(serverHosts(screen.container)).toContain('chat.example.test');
    await screen.getByRole('radio', { name: 'Mentions', exact: true }).click();
    await expect.element(screen.getByText('No unread notifications')).toBeVisible();
  });

  it('reads direct-entry filters and preserves unrelated query parameters when changing them', async () => {
    routeUrl.href =
      'https://chat.example.test/chat/-/notifications?status=unread&type=mentions&other=keep';
    const screen = await render(NotificationsPage);
    await expect.element(screen.getByRole('radio', { name: 'Unread', exact: true })).toBeChecked();
    await expect
      .element(screen.getByRole('radio', { name: 'Mentions', exact: true }))
      .toBeChecked();
    await screen
      .getByRole('radiogroup', { name: 'Status' })
      .getByRole('radio', { name: 'All', exact: true })
      .click();
    expect(mocks.goto).toHaveBeenLastCalledWith('/chat/-/notifications?type=mentions&other=keep', {
      replace: true,
      reset: false
    });
    routeUrl.search = '?status=unknown&type=unknown';
    await expect
      .element(
        screen
          .getByRole('radiogroup', { name: 'Status' })
          .getByRole('radio', { name: 'All', exact: true })
      )
      .toBeChecked();
    await expect
      .element(
        screen
          .getByRole('radiogroup', { name: 'Type' })
          .getByRole('radio', { name: 'All', exact: true })
      )
      .toBeChecked();
  });

  it('queues an unread occurrence to be marked read after its target is displayed', async () => {
    const { container } = await render(NotificationsPage);
    const item = await vi.waitFor(() => {
      const element = q(container, '[data-testid="notification-group"] > button');
      expect(element).not.toBeNull();
      return element as HTMLButtonElement;
    });

    item.click();

    await vi.waitFor(() => {
      expect(mocks.appUi.disableRoomCallWideFor).toHaveBeenCalledWith('origin', 'room-1');
      expect(mocks.store.pendingHighlights.set).toHaveBeenCalledWith(
        'room-1',
        'thread-1',
        'event-1',
        'mention-1'
      );
      expect(mocks.goto).toHaveBeenCalledWith('/chat/-/room-1/thread-1');
    });
    expect(mocks.store.notifications.markOccurrenceRead).not.toHaveBeenCalled();
  });

  it('opens an invitation room without a highlight and reads only its notification', async () => {
    retainProjection([
      {
        ...mocks.occurrence,
        id: 'invitation-notification',
        eventId: '',
        threadRootId: null,
        signalKind: NotificationSignalKind.ROOM_INVITATION,
        actor: {
          id: 'sender',
          login: 'alice',
          displayName: 'Alice'
        } as NotificationOccurrenceItem['actor']
      }
    ]);
    const { container } = await render(NotificationsPage);
    const button = await vi.waitFor(() => {
      const element = q(container, '[data-testid="notification-group"] > button');
      expect(element?.textContent).toContain('invited you to a room');
      return element as HTMLButtonElement;
    });
    expect(q(button, '[class~="icon-[uil--envelope-alt]"]')).not.toBeNull();
    button.click();
    await vi.waitFor(() =>
      expect(mocks.store.notifications.markOccurrenceRead).toHaveBeenCalledExactlyOnceWith(
        'invitation-notification'
      )
    );
    expect(mocks.goto).toHaveBeenCalledWith('/chat/-/room-1');
    expect(mocks.store.pendingHighlights.set).not.toHaveBeenCalled();
  });

  it('keeps unread rows neutral and reveals a quiet delete action from the row', async () => {
    const { container } = await render(NotificationsPage);
    const row = await vi.waitFor(() => {
      const element = q(container, '[data-testid="notification-group"]');
      expect(element).not.toBeNull();
      return element as HTMLElement;
    });
    const rowTarget = q(row, ':scope > button') as HTMLButtonElement;
    const deleteButton = q(row, 'button[aria-label="Delete"]') as HTMLButtonElement;

    expect(row.classList.contains('cursor-pointer')).toBe(true);
    expect(row.classList.contains('bg-attention/5')).toBe(false);
    expect(q(row, '[data-testid="notification-unread-dot"]')).toBeNull();
    expect(rowTarget.classList.contains('cursor-pointer')).toBe(true);
    expect(deleteButton.classList.contains('icon-action')).toBe(true);
    expect(deleteButton.parentElement?.classList.contains('hover-reveal-action')).toBe(true);
    expect(row.querySelectorAll('button')).toHaveLength(2);
    expect(row.textContent).not.toContain('Move to inbox');
    expect(row.textContent).not.toContain('Mark done');
  });

  it('renders an unsupported future target as non-navigating but dismissible activity', async () => {
    const unsupported = {
      ...mocks.occurrence,
      id: 'future-target-1',
      targetSupported: false,
      room: null,
      eventId: ''
    } as NotificationOccurrenceItem;
    retainProjection([unsupported]);

    const { container } = await render(NotificationsPage);
    const row = await vi.waitFor(() => {
      const element = q(container, '[data-testid="notification-group"]');
      expect(element).not.toBeNull();
      return element as HTMLElement;
    });
    const rowTarget = q(row, ':scope > button') as HTMLButtonElement;
    const deleteButton = q(row, 'button[aria-label="Delete"]') as HTMLButtonElement;

    expect(rowTarget.disabled).toBe(true);
    expect(row.textContent).toContain('New activity');
    deleteButton.click();

    await vi.waitFor(() => {
      expect(mocks.store.notifications.deleteOccurrences).toHaveBeenCalledWith(
        ['future-target-1'],
        { unread: 1, importantUnread: 1, roomId: null }
      );
      expect(q(container, '[data-testid="notification-group"]')).toBeNull();
    });
    expect(mocks.goto).not.toHaveBeenCalled();
  });

  it.each([
    [NotificationSignalKind.DIRECT_MENTION, 'New activity'],
    [NotificationSignalKind.REACTION, '[deleted user] reacted with 👍']
  ] as const)(
    'shares the missing-actor summary with desktop for %s',
    async (signalKind, expected) => {
      const occurrence: NotificationOccurrenceItem = {
        ...mocks.occurrence,
        signalKind,
        actor: null,
        reactionEmoji: 'thumbsup'
      };
      retainProjection([occurrence]);
      const { container } = await render(NotificationsPage);
      const desktopStore = {
        notifications: mocks.store.notifications,
        navigation: mocks.store.navigation,
        knownMessage: () => undefined
      } as unknown as ServerStateStore;
      expect(desktopNotificationContent(desktopStore, occurrence).title).toBe(expected);
      await vi.waitFor(() =>
        expect(q(container, '[data-testid="notification-content"]')?.textContent).toContain(
          expected
        )
      );
    }
  );

  it('renders read and unread notifications in one list', async () => {
    const readOccurrence = {
      ...mocks.occurrence,
      id: 'read-1',
      unread: false,
      createdAt: new Date(Date.now() - 60_000).toISOString()
    };
    retainProjection([mocks.occurrence as NotificationOccurrenceItem, readOccurrence]);

    const { container } = await render(NotificationsPage);
    await vi.waitFor(() => {
      expect(container.querySelectorAll('[data-testid="notification-group"]')).toHaveLength(2);
    });

    expect(mocks.store.notifications.fetchPage).not.toHaveBeenCalled();
    const readRow = q(container, '[data-notification-state="read"]') as HTMLElement;
    const unreadRow = q(container, '[data-notification-state="unread"]') as HTMLElement;
    const readTarget = q(readRow, ':scope > button') as HTMLButtonElement;
    const unreadTarget = q(unreadRow, ':scope > button') as HTMLButtonElement;
    const readContent = q(readRow, '[data-testid="notification-content"]') as HTMLElement;
    const unreadContent = q(unreadRow, '[data-testid="notification-content"]') as HTMLElement;
    expect(readRow.classList.contains('bg-attention/5')).toBe(false);
    expect(q(readRow, '[data-testid="notification-unread-dot"]')).toBeNull();
    expect(q(unreadRow, '[data-testid="notification-unread-dot"]')).toBeNull();
    // Read rows stay readable; unread rows stand out through a bold summary.
    expect(readTarget.classList.contains('text-muted')).toBe(false);
    expect(unreadTarget.classList.contains('text-muted')).toBe(false);
    expect(q(readContent, 'bdi')?.classList.contains('font-semibold')).toBe(false);
    expect(q(readContent, 'bdi')?.classList.contains('text-muted')).toBe(true);
    expect(q(unreadContent, 'bdi')?.classList.contains('font-semibold')).toBe(true);
    expect(q(container, '[data-testid="activity-server"]')).toBeNull();
    expect(q(container, '[data-testid="notification-server-name"]')).toBeNull();
  });

  it('keeps long notifications on one line and restores timestamps only in wide rows', async () => {
    retainProjection([
      {
        ...mocks.occurrence,
        signalKind: NotificationSignalKind.REPLY,
        actor: {
          id: 'long-name',
          login: 'long-name',
          displayName: 'Alexandra Montgomery-Wellington',
          deleted: false,
          avatarUrl: null,
          presenceStatus: 1,
          customStatus: null
        }
      }
    ]);
    const { container } = await render(NotificationsPage);
    const row = await vi.waitFor(() => {
      const element = container.querySelector<HTMLElement>('[data-testid="notification-group"]');
      expect(element).not.toBeNull();
      return element!;
    });
    const content = row.querySelector<HTMLElement>('[data-testid="notification-content"]')!;
    const summary = content.querySelector<HTMLElement>(':scope > bdi')!;
    const timestamp = content.lastElementChild as HTMLElement;

    try {
      for (const width of [320, 393, 1024]) {
        await browserPage.viewport(width, 650);
        await document.fonts.ready;
        await vi.waitFor(() => {
          const style = getComputedStyle(summary);
          expect(summary.getBoundingClientRect().height).toBeCloseTo(parseFloat(style.lineHeight));
          expect(row.scrollWidth).toBeLessThanOrEqual(row.clientWidth);
          expect(document.documentElement.scrollWidth).toBeLessThanOrEqual(window.innerWidth);
          if (width < 576) {
            expect(summary.scrollWidth).toBeGreaterThan(summary.clientWidth);
            expect(style.textOverflow).toBe('ellipsis');
            expect(timestamp.getBoundingClientRect().width).toBeLessThanOrEqual(1);
            expect(getComputedStyle(timestamp).clipPath).toBe('inset(50%)');
          } else {
            expect(timestamp.getBoundingClientRect().width).toBeGreaterThan(20);
            expect(getComputedStyle(timestamp).clipPath).toBe('none');
          }
        });
      }
    } finally {
      await browserPage.viewport(1280, 720);
    }
  });

  it('renders a retained occurrence projection without refetching it', async () => {
    const rendered = await render(NotificationsPage);
    expect(rendered.container.querySelectorAll('[data-testid="notification-group"]')).toHaveLength(
      1
    );
    expect(rendered.container.textContent).not.toContain('Loading');
    await new Promise((resolve) => setTimeout(resolve, 80));
    expect(mocks.store.notifications.fetch).not.toHaveBeenCalled();
    expect(mocks.store.notifications.fetchPage).not.toHaveBeenCalled();
    await rendered.unmount();
  });

  it('renders a retained empty projection without flashing or refetching', async () => {
    retainProjection([]);

    const rendered = await render(NotificationsPage);
    expect(rendered.container.textContent).toContain('No notifications');
    expect(rendered.container.textContent).not.toContain('Loading');

    await new Promise((resolve) => setTimeout(resolve, 80));
    expect(mocks.store.notifications.fetch).not.toHaveBeenCalled();
    expect(mocks.store.notifications.fetchPage).not.toHaveBeenCalled();
    expect(rendered.container.textContent).toContain('No notifications');
    await rendered.unmount();
  });

  it('keeps initial hydration visually quiet', async () => {
    const originalStore = mocks.store.notifications;
    let resolveRefresh: ((value: ReturnType<typeof page>) => void) | undefined;
    const api = {
      listNotificationOccurrences: vi.fn(
        () =>
          new Promise<ReturnType<typeof page>>((resolve) => {
            resolveRefresh = resolve;
          })
      ),
      markNotificationRead: vi.fn(),
      batchDeleteNotificationOccurrences: vi.fn(),
      deleteAllNotificationOccurrences: vi.fn(),
      getNotificationPolicy: vi.fn(),
      updateNotificationPolicy: vi.fn()
    };
    const notificationStore = new NotificationStore(api as never);
    (mocks.store as { notifications: unknown }).notifications = notificationStore;

    const rendered = await render(NotificationsPage);
    expect(rendered.container.textContent).not.toContain('Loading');
    expect(rendered.container.textContent).not.toContain('No notifications');

    await vi.waitFor(() => expect(resolveRefresh).toEqual(expect.any(Function)));
    resolveRefresh!(page());
    await vi.waitFor(() => {
      expect(
        rendered.container.querySelectorAll('[data-testid="notification-group"]')
      ).toHaveLength(1);
    });
    await rendered.unmount();
    (mocks.store as { notifications: unknown }).notifications = originalStore;
  });

  it('renders a full-sentence summary and omits the single-occurrence counter', async () => {
    const actor = {
      id: 'alice',
      login: 'alice',
      displayName: 'Alice',
      deleted: false,
      avatarUrl: null,
      presenceStatus: 1,
      customStatus: null
    };
    const occurrence = {
      ...mocks.occurrence,
      actor,
      signalKind: NotificationSignalKind.FOLLOWED_THREAD
    };
    retainProjection([occurrence]);

    const { container } = await render(NotificationsPage);
    const row = await vi.waitFor(() => {
      const element = q(container, '[data-testid="notification-group"]');
      expect(element).not.toBeNull();
      return element as HTMLElement;
    });

    expect(row.textContent).toContain('Alice replied in a thread you follow');
    expect(row.textContent).not.toContain('Followed threads');
    expect(row.textContent).not.toMatch(/·\s*1\s*·/);
  });

  it('shows the shared badge for a bot in a notification summary', async () => {
    retainProjection([
      {
        ...mocks.occurrence,
        actor: {
          id: 'helper',
          login: 'helper',
          displayName: 'Helper',
          isBot: true,
          deleted: false,
          avatarUrl: null,
          presenceStatus: 1,
          customStatus: null
        },
        signalKind: NotificationSignalKind.FOLLOWED_THREAD
      }
    ]);

    const { container } = await render(NotificationsPage);
    const row = await vi.waitFor(() => {
      const element = q(container, '[data-testid="notification-group"]');
      expect(element).not.toBeNull();
      return element as HTMLElement;
    });
    expect(q(row, '[data-testid="notification-content"] [data-testid="bot-badge"]')).not.toBeNull();
    expect(row.textContent).not.toContain('(BOT)');
  });

  it('consolidates reactions to one target while showing their emoji and actors', async () => {
    const alice = {
      id: 'alice',
      login: 'alice',
      displayName: 'Alice',
      deleted: false,
      avatarUrl: null,
      presenceStatus: 1,
      customStatus: null
    };
    const bob = { ...alice, id: 'bob', login: 'bob', displayName: 'Bob' };
    const reaction = (id: string, actor: typeof alice, emoji: string) => ({
      ...mocks.occurrence,
      id,
      actor,
      eventId: 'reacted-to-message',
      threadRootId: null,
      signalKind: NotificationSignalKind.REACTION,
      attentionLevel: NotificationAttentionLevel.AMBIENT,
      reactionEmoji: emoji
    });
    retainProjection([
      reaction('reaction-alice', alice, 'thumbsup'),
      reaction('reaction-bob', bob, 'heart')
    ]);

    const { container } = await render(NotificationsPage);
    const row = await vi.waitFor(() => {
      const rows = container.querySelectorAll('[data-testid="notification-group"]');
      expect(rows).toHaveLength(1);
      return rows[0] as HTMLElement;
    });

    expect(row.textContent).toContain('Alice and others reacted with 👍 ❤️');
    expect(row.textContent?.match(/#general/g)).toHaveLength(1);
    expect(row.dataset.notificationAttention).toBe('ambient');
    expect(row.classList.contains('bg-attention/5')).toBe(false);
    expect(q(row, '[data-testid="notification-unread-dot"]')).toBeNull();
    expect(q(row, '[data-testid="activity-badge"]')?.textContent?.trim()).toBe('👍');
  });

  it('keeps the reaction glyph in the same badge position in right-to-left layouts', async () => {
    retainProjection([
      {
        ...mocks.occurrence,
        signalKind: NotificationSignalKind.REACTION,
        reactionEmoji: 'heart'
      }
    ]);

    const { container } = await render(NotificationsPage);
    const glyph = await vi.waitFor(() => {
      const element = container.querySelector<SVGTextElement>(
        '[data-testid="activity-badge"] text'
      );
      expect(element).not.toBeNull();
      return element!;
    });
    container.dir = 'ltr';
    const leftToRight = glyph.getBBox();
    container.dir = 'rtl';
    const rightToLeft = glyph.getBBox();

    expect(rightToLeft.x).toBeCloseTo(leftToRight.x);
    expect(rightToLeft.y).toBeCloseTo(leftToRight.y);
    expect(rightToLeft.width).toBeCloseTo(leftToRight.width);
  });

  it.each(['heart', 'Party_Parrot'])(
    'renders a single %s reaction as a sentence',
    async (emoji) => {
      const bob = {
        id: 'bob',
        login: 'bob',
        displayName: 'Bob',
        deleted: false,
        avatarUrl: null,
        presenceStatus: 1,
        customStatus: null
      };
      retainProjection([
        {
          ...mocks.occurrence,
          id: 'reaction-bob',
          actor: bob,
          signalKind: NotificationSignalKind.REACTION,
          attentionLevel: NotificationAttentionLevel.AMBIENT,
          reactionEmoji: emoji
        }
      ]);

      const { container } = await render(NotificationsPage);
      const row = await vi.waitFor(() => {
        const element = q(container, '[data-testid="notification-group"]');
        expect(element).not.toBeNull();
        return element as HTMLElement;
      });

      expect(row.textContent).toContain(
        `Bob reacted with ${emoji === 'heart' ? '❤️' : ':Party_Parrot:'}`
      );
      if (emoji !== 'heart') {
        expect(q(row, '[data-testid="activity-badge"]')?.textContent?.trim()).toBe('');
      }
      expect(row.textContent?.match(/#general/g)).toHaveLength(1);
    }
  );

  it('keeps a known reaction actor as the lead when another actor was deleted', async () => {
    const alice = {
      id: 'alice',
      login: 'alice',
      displayName: 'Alice',
      deleted: false,
      avatarUrl: null,
      presenceStatus: 1,
      customStatus: null
    };
    retainProjection([
      {
        ...mocks.occurrence,
        id: 'reaction-alice',
        createdAt: '2026-08-19T12:00:00.000Z',
        actor: alice,
        eventId: 'reacted-to-message',
        signalKind: NotificationSignalKind.REACTION,
        attentionLevel: NotificationAttentionLevel.AMBIENT,
        reactionEmoji: 'thumbsup'
      },
      {
        ...mocks.occurrence,
        id: 'reaction-deleted',
        createdAt: '2026-08-19T12:01:00.000Z',
        actor: null,
        eventId: 'reacted-to-message',
        signalKind: NotificationSignalKind.REACTION,
        attentionLevel: NotificationAttentionLevel.AMBIENT,
        reactionEmoji: 'heart'
      }
    ] as NotificationOccurrenceItem[]);

    const { container } = await render(NotificationsPage);
    const row = await vi.waitFor(() => {
      const element = q(container, '[data-testid="notification-group"]');
      expect(element).not.toBeNull();
      return element as HTMLElement;
    });

    expect(row.textContent).toContain('Alice and others reacted with ❤️ 👍');
    expect(row.textContent).not.toContain('[deleted user] and others');
  });

  it('preserves a healthy server result when another server fails', async () => {
    const remoteStore = {
      ...mocks.store,
      notifications: {
        ...mocks.store.notifications,
        occurrences: [],
        consumedCount: 0,
        totalCount: 0,
        hasMore: false,
        hasLoaded: false,
        error: 'remote offline',
        fetch: vi.fn().mockResolvedValue(undefined)
      }
    };
    mocks.servers.push({ id: 'remote', url: 'https://remote.example.test' });
    mocks.stores.set('remote', remoteStore);

    const { container } = await render(NotificationsPage);

    await vi.waitFor(() => {
      expect(container.querySelectorAll('[data-testid="notification-group"]')).toHaveLength(1);
      expect(container.querySelector('[role="alert"]')).not.toBeNull();
    });
    expect(container.textContent).toContain('Network error. Please try again.');
    const serverMarker = q(container, '[data-testid="activity-server"]') as HTMLElement;
    expect(serverMarker.title).toBe('Example Chat (chat.example.test)');
    const row = q(container, '[data-testid="notification-content"]') as HTMLElement;
    expect(row.textContent).toContain('#general');
    expect(row.textContent).not.toContain('Example Chat');
    expect(q(container, '[data-testid="notification-server-name"]')?.textContent).toBe(
      'Example Chat'
    );
  });

  it('does not render a stale notification page for a room behind a privacy boundary', async () => {
    mocks.store.notifications.revokedRoomIds.add('room-1');

    const { container } = await render(NotificationsPage);

    await vi.waitFor(() => {
      expect(mocks.store.notifications.fetchPage).not.toHaveBeenCalled();
      expect(container.querySelectorAll('[data-testid="notification-group"]')).toHaveLength(0);
    });
  });

  it('clears mounted notification rows immediately at a projection reset boundary', async () => {
    const originalStore = mocks.store.notifications;
    const api = {
      listNotificationOccurrences: vi.fn().mockResolvedValue(page()),
      markNotificationRead: vi.fn(),
      batchDeleteNotificationOccurrences: vi.fn(),
      deleteAllNotificationOccurrences: vi.fn(),
      getNotificationPolicy: vi.fn(),
      updateNotificationPolicy: vi.fn()
    };
    const notificationStore = new NotificationStore(api as never);
    (mocks.store as { notifications: unknown }).notifications = notificationStore;
    const rendered = await render(NotificationsPage);
    try {
      await vi.waitFor(() => {
        expect(
          rendered.container.querySelectorAll('[data-testid="notification-group"]')
        ).toHaveLength(1);
      });

      notificationStore.resetProjectionState();

      await vi.waitFor(() => {
        expect(
          rendered.container.querySelectorAll('[data-testid="notification-group"]')
        ).toHaveLength(0);
      });
    } finally {
      await rendered.unmount();
      (mocks.store as { notifications: unknown }).notifications = originalStore;
    }
  });

  it('scrubs a deleted actor from mounted notification rows immediately', async () => {
    const originalStore = mocks.store.notifications;
    const actorOccurrence = {
      ...mocks.occurrence,
      signalKind: NotificationSignalKind.REACTION,
      attentionLevel: NotificationAttentionLevel.AMBIENT,
      reactionEmoji: 'heart',
      actor: {
        id: 'alice',
        login: 'alice',
        displayName: 'Alice Example',
        avatarUrl: null,
        presenceStatus: 'OFFLINE',
        deleted: false
      }
    } as unknown as NotificationOccurrenceItem;
    const api = {
      listNotificationOccurrences: vi.fn().mockResolvedValue(page([actorOccurrence])),
      markNotificationRead: vi.fn(),
      batchDeleteNotificationOccurrences: vi.fn(),
      deleteAllNotificationOccurrences: vi.fn(),
      getNotificationPolicy: vi.fn(),
      updateNotificationPolicy: vi.fn()
    };
    const notificationStore = new NotificationStore(api as never);
    (mocks.store as { notifications: unknown }).notifications = notificationStore;
    const rendered = await render(NotificationsPage);
    try {
      await vi.waitFor(() => {
        expect(rendered.container.textContent).toContain('Alice Example');
      });

      notificationStore.scrubUser('alice');

      await vi.waitFor(() => {
        expect(rendered.container.textContent).not.toContain('Alice Example');
        expect(rendered.container.textContent).toContain('[deleted user] reacted with ❤️');
      });
    } finally {
      await rendered.unmount();
      (mocks.store as { notifications: unknown }).notifications = originalStore;
    }
  });

  it('applies an authoritative realtime replacement without a list request', async () => {
    const originalStore = mocks.store.notifications;
    const api = {
      listNotificationOccurrences: vi.fn(),
      markNotificationRead: vi.fn(),
      batchDeleteNotificationOccurrences: vi.fn(),
      deleteAllNotificationOccurrences: vi.fn(),
      getNotificationPolicy: vi.fn(),
      updateNotificationPolicy: vi.fn()
    };
    const notificationStore = new NotificationStore(api as never);
    notificationStore.replaceOccurrenceProjection(page());
    (mocks.store as { notifications: unknown }).notifications = notificationStore;
    const rendered = await render(NotificationsPage);
    try {
      await vi.waitFor(() => {
        expect(
          rendered.container.querySelectorAll('[data-testid="notification-group"]')
        ).toHaveLength(1);
      });

      notificationStore.replaceOccurrenceProjection(page([]));
      await vi.waitFor(() => {
        expect(
          rendered.container.querySelectorAll('[data-testid="notification-group"]')
        ).toHaveLength(0);
      });
      expect(api.listNotificationOccurrences).not.toHaveBeenCalled();
    } finally {
      await rendered.unmount();
      (mocks.store as { notifications: unknown }).notifications = originalStore;
    }
  });

  it('updates mounted rows after quiet reconciliation', async () => {
    const originalStore = mocks.store.notifications;
    const api = {
      listNotificationOccurrences: vi.fn().mockResolvedValue(page([])),
      markNotificationRead: vi.fn(),
      batchDeleteNotificationOccurrences: vi.fn(),
      deleteAllNotificationOccurrences: vi.fn(),
      getNotificationPolicy: vi.fn(),
      updateNotificationPolicy: vi.fn()
    };
    const notificationStore = new NotificationStore(api as never);
    notificationStore.replaceOccurrenceProjection(page());
    (mocks.store as { notifications: unknown }).notifications = notificationStore;
    const rendered = await render(NotificationsPage);
    try {
      await vi.waitFor(() => {
        expect(
          rendered.container.querySelectorAll('[data-testid="notification-group"]')
        ).toHaveLength(1);
      });

      await notificationStore.reconcile();
      await vi.waitFor(() => {
        expect(
          rendered.container.querySelectorAll('[data-testid="notification-group"]')
        ).toHaveLength(0);
      });
      expect(api.listNotificationOccurrences).toHaveBeenCalledTimes(1);
    } finally {
      await rendered.unmount();
      (mocks.store as { notifications: unknown }).notifications = originalStore;
    }
  });

  it('keeps a dismissed row absent when the request outcome is ambiguous', async () => {
    let rejectMutation: ((reason?: unknown) => void) | undefined;
    mocks.store.notifications.deleteOccurrences.mockImplementation(
      () =>
        new Promise((_, reject) => {
          rejectMutation = reject;
        })
    );
    const { container } = await render(NotificationsPage);
    const deleteButton = await vi.waitFor(() => {
      const element = q(container, 'button[aria-label="Delete"]');
      expect(element).not.toBeNull();
      return element as HTMLButtonElement;
    });
    deleteButton.click();
    await vi.waitFor(() => {
      expect(container.querySelector('[data-testid="notification-group"]')).toBeNull();
    });

    rejectMutation?.(new Error('offline'));
    await vi.waitFor(() => {
      expect(getToasts().at(-1)?.message).toBe('Network error. Please try again.');
      expect(container.querySelector('[data-testid="notification-group"]')).toBeNull();
    });
  });

  it('does not start Dismiss read while an exact dismissal is in flight', async () => {
    let resolveMutation: (() => void) | undefined;
    mocks.store.notifications.deleteOccurrences.mockImplementation(
      () => new Promise<void>((resolve) => (resolveMutation = resolve))
    );
    retainProjection([
      mocks.occurrence as NotificationOccurrenceItem,
      {
        ...mocks.occurrence,
        id: 'mention-2',
        eventId: 'event-2',
        createdAt: new Date(Date.now() - 1_000).toISOString(),
        unread: false
      }
    ]);

    const { container } = await render(NotificationsPage);
    const deleteButton = await vi.waitFor(() => {
      expect(container.querySelectorAll('[data-testid="notification-group"]')).toHaveLength(2);
      return q(
        container,
        '[data-notification-state="unread"] button[aria-label="Delete"]'
      ) as HTMLButtonElement;
    });
    deleteButton.click();

    const dismissRead = await vi.waitFor(() => {
      expect(container.querySelectorAll('[data-testid="notification-group"]')).toHaveLength(1);
      const button = q(container, 'button[aria-label="Dismiss read"]') as HTMLButtonElement;
      expect(button.disabled).toBe(true);
      return button;
    });
    dismissRead.click();
    expect(mocks.store.notifications.deleteOccurrences).toHaveBeenCalledTimes(1);

    resolveMutation?.();
    await vi.waitFor(() => expect(dismissRead.disabled).toBe(false));
  });

  it('groups rows by date in the viewer timezone', async () => {
    // Keep the 24-hour fixture interval away from daylight-saving changes.
    vi.setSystemTime(new Date('2026-07-15T12:00:00Z'));
    const now = new Date();
    const yesterday = new Date(now.getTime() - 24 * 60 * 60 * 1_000);
    const older = new Date(now);
    older.setUTCMonth(older.getUTCMonth() - 2);
    const occurrences = [
      { ...mocks.occurrence, id: 'today', createdAt: now.toISOString() },
      { ...mocks.occurrence, id: 'yesterday', createdAt: yesterday.toISOString() },
      { ...mocks.occurrence, id: 'older', createdAt: older.toISOString() }
    ];
    mocks.store.currentUser.user.settings = {
      timezone: 'Pacific/Auckland',
      timeFormat: TimeFormat.TIME_FORMAT_24_HOUR
    };
    retainProjection(occurrences);

    const { container } = await render(NotificationsPage);
    const headings = await vi.waitFor(() => {
      const elements = container.querySelectorAll('[data-testid="notification-date-heading"]');
      expect(elements.length).toBe(3);
      return [...elements].map((heading) => heading.textContent?.trim());
    });

    expect(headings[0]).toBe('Today');
    expect(container.querySelectorAll('[data-testid="notification-group"]')).toHaveLength(3);
    expect(headings).toContain('Yesterday');
    expect(headings.some((heading) => heading?.includes('2026'))).toBe(true);
    expect(
      [...container.querySelectorAll('[data-testid="notification-content"]')].map((row) =>
        row.lastElementChild?.textContent?.trim()
      )
    ).toEqual(['Just now', '00:00', '00:00']);
    const firstHeading = container.querySelector(
      '[data-testid="notification-date-heading"]'
    ) as HTMLElement;
    expect(firstHeading.classList.contains('sticky')).toBe(false);
    expect(firstHeading.classList.contains('w-full')).toBe(true);
    expect(firstHeading.classList.contains('px-4')).toBe(false);
    expect(firstHeading.querySelectorAll('.h-px.bg-border')).toHaveLength(2);
  });

  it('Dismiss read includes older pages when the loaded page is entirely unread', async () => {
    // Keep automatic pagination inactive so only the button can load older rows.
    vi.stubGlobal(
      'IntersectionObserver',
      class {
        observe() {}
        unobserve() {}
        disconnect() {}
      }
    );
    const unread = { ...mocks.occurrence, id: 'unread' };
    const olderRead = { ...mocks.occurrence, id: 'older-read', unread: false };
    const oldestRead = { ...mocks.occurrence, id: 'oldest-read', unread: false };
    const api = {
      listNotificationOccurrences: vi
        .fn()
        .mockResolvedValueOnce(page([olderRead], true))
        .mockResolvedValueOnce(page([oldestRead, { ...unread, id: 'older-unread' }], false)),
      batchDeleteNotificationOccurrences: vi.fn().mockResolvedValue(2)
    };
    const store = new NotificationStore(api as never);
    store.replaceOccurrenceProjection(page([unread], true));
    const previous = mocks.store.notifications;
    (mocks.store as { notifications: unknown }).notifications = store;
    const { container, unmount } = await render(NotificationsPage);
    try {
      const button = q(container, 'button[aria-label="Dismiss read"]') as HTMLButtonElement;
      expect(button).not.toBeNull();
      expect(api.listNotificationOccurrences).not.toHaveBeenCalled();
      button.click();
      await vi.waitFor(() => {
        expect(api.batchDeleteNotificationOccurrences).toHaveBeenCalledWith([
          'older-read',
          'oldest-read'
        ]);
      });
      expect(api.listNotificationOccurrences.mock.calls).toEqual([
        [50, 1],
        [50, 2]
      ]);
      expect(store.occurrences.map((item) => item.id).sort()).toEqual(['older-unread', 'unread']);
      expect(store.hasMore).toBe(false);
    } finally {
      await unmount();
      mocks.store.notifications = previous;
      vi.unstubAllGlobals();
    }
  });

  it('Dismiss read rechecks a server refreshed while another server is loading', async () => {
    vi.stubGlobal(
      'IntersectionObserver',
      class {
        observe() {}
        unobserve() {}
        disconnect() {}
      }
    );
    const read = { ...mocks.occurrence, id: 'older-read', unread: false };
    const incoming = { ...mocks.occurrence, id: 'incoming-unread' };
    const originAPI = {
      listNotificationOccurrences: vi.fn().mockResolvedValue(page([read])),
      batchDeleteNotificationOccurrences: vi.fn().mockResolvedValue(1)
    };
    let finishRemote!: (value: ReturnType<typeof page>) => void;
    const remoteAPI = {
      listNotificationOccurrences: vi.fn(
        () =>
          new Promise<ReturnType<typeof page>>((resolve) => {
            finishRemote = resolve;
          })
      ),
      batchDeleteNotificationOccurrences: vi.fn().mockResolvedValue(1)
    };
    const origin = new NotificationStore(originAPI as never);
    const remote = new NotificationStore(remoteAPI as never);
    origin.replaceOccurrenceProjection(page([mocks.occurrence], true));
    remote.replaceOccurrenceProjection(page([mocks.occurrence], true));
    const previous = mocks.store.notifications;
    (mocks.store as { notifications: unknown }).notifications = origin;
    mocks.servers.push({ id: 'remote', url: 'https://remote.example.test' });
    mocks.stores.set('remote', { ...mocks.store, notifications: remote });
    const { container, unmount } = await render(NotificationsPage);
    try {
      (q(container, 'button[aria-label="Dismiss read"]') as HTMLButtonElement).click();
      await vi.waitFor(() => {
        expect(origin.hasMore).toBe(false);
        expect(remoteAPI.listNotificationOccurrences).toHaveBeenCalled();
      });
      origin.replaceOccurrenceProjection(page([incoming], true));
      finishRemote(page([{ ...read, id: 'remote-read' }]));
      await vi.waitFor(() => {
        expect(originAPI.batchDeleteNotificationOccurrences).toHaveBeenCalledWith(['older-read']);
        expect(remoteAPI.batchDeleteNotificationOccurrences).toHaveBeenCalledWith(['remote-read']);
      });
      expect(originAPI.listNotificationOccurrences).toHaveBeenCalledTimes(2);
      expect(origin.occurrences.map((item) => item.id)).toEqual(['incoming-unread']);
    } finally {
      await unmount();
      mocks.store.notifications = previous;
      vi.unstubAllGlobals();
    }
  });

  it('Dismiss read does not delete a partial list when an older page fails', async () => {
    vi.stubGlobal(
      'IntersectionObserver',
      class {
        observe() {}
        unobserve() {}
        disconnect() {}
      }
    );
    const api = {
      listNotificationOccurrences: vi.fn().mockRejectedValue(new Error('offline')),
      batchDeleteNotificationOccurrences: vi.fn()
    };
    const store = new NotificationStore(api as never);
    store.replaceOccurrenceProjection(page([{ ...mocks.occurrence, unread: false }], true));
    const previous = mocks.store.notifications;
    (mocks.store as { notifications: unknown }).notifications = store;
    const { container, unmount } = await render(NotificationsPage);
    try {
      (q(container, 'button[aria-label="Dismiss read"]') as HTMLButtonElement).click();
      await vi.waitFor(() => {
        expect(getToasts().at(-1)?.message).toBe('Network error. Please try again.');
      });
      expect(api.batchDeleteNotificationOccurrences).not.toHaveBeenCalled();
      expect(store.occurrences).toHaveLength(1);
      expect(
        (q(container, 'button[aria-label="Dismiss read"]') as HTMLButtonElement).disabled
      ).toBe(false);
    } finally {
      await unmount();
      mocks.store.notifications = previous;
      vi.unstubAllGlobals();
    }
  });

  it('dismisses only the read snapshot with one exact request per server', async () => {
    let resolveOrigin: (() => void) | undefined;
    let resolveRemote: (() => void) | undefined;
    mocks.store.notifications.deleteOccurrences.mockImplementation(
      () => new Promise<void>((resolve) => (resolveOrigin = resolve))
    );
    retainProjection([
      { ...mocks.occurrence, id: 'origin-read', unread: false },
      { ...mocks.occurrence, id: 'shared-id', eventId: 'event-new', unread: true }
    ]);
    const remoteStore = {
      ...mocks.store,
      notifications: {
        ...mocks.store.notifications,
        occurrences: [{ ...mocks.occurrence, id: 'shared-id', unread: false }],
        consumedCount: 1,
        totalCount: 1,
        hasMore: false,
        hasLoaded: true,
        error: null,
        deleteOccurrences: vi.fn(() => new Promise<void>((resolve) => (resolveRemote = resolve)))
      }
    };
    mocks.servers.push({ id: 'remote', url: 'https://remote.example.test' });
    mocks.stores.set('remote', remoteStore);

    const { container } = await render(NotificationsPage);
    const dismissRead = await vi.waitFor(() => {
      expect(container.querySelectorAll('[data-testid="notification-group"]')).toHaveLength(3);
      const button = q(container, 'button[aria-label="Dismiss read"]');
      expect(button).not.toBeNull();
      return button as HTMLButtonElement;
    });

    dismissRead.click();
    await vi.waitFor(() => {
      expect(container.querySelectorAll('[data-testid="notification-group"]')).toHaveLength(1);
    });
    expect(serverHosts(container)).toContain('chat.example.test');
    expect(mocks.store.notifications.deleteOccurrences).toHaveBeenCalledWith(['origin-read'], {
      unread: 0,
      importantUnread: 0
    });
    expect(remoteStore.notifications.deleteOccurrences).toHaveBeenCalledWith(['shared-id'], {
      unread: 0,
      importantUnread: 0
    });

    resolveOrigin?.();
    resolveRemote?.();
  });

  it('keeps the exact read snapshot absent after an ambiguous Dismiss read', async () => {
    retainProjection([{ ...mocks.occurrence, unread: false }]);
    const remoteStore = {
      ...mocks.store,
      notifications: {
        ...mocks.store.notifications,
        occurrences: [{ ...mocks.occurrence, id: 'remote-notification', unread: false }],
        consumedCount: 1,
        totalCount: 1,
        hasMore: false,
        hasLoaded: true,
        error: null,
        deleteOccurrences: vi.fn().mockRejectedValue(new Error('remote offline'))
      }
    };
    mocks.servers.push({ id: 'remote', url: 'https://remote.example.test' });
    mocks.stores.set('remote', remoteStore);

    const { container } = await render(NotificationsPage);
    const dismissRead = await vi.waitFor(() => {
      expect(container.querySelectorAll('[data-testid="notification-group"]')).toHaveLength(2);
      return q(container, 'button[aria-label="Dismiss read"]') as HTMLButtonElement;
    });
    dismissRead.click();

    await vi.waitFor(() => {
      expect(container.querySelectorAll('[data-testid="notification-group"]')).toHaveLength(0);
      expect(getToasts().at(-1)?.message).toBe('Network error. Please try again.');
    });
    expect(container.textContent).not.toContain('remote.example.test');
    expect(container.textContent).not.toContain('chat.example.test');
    expect(mocks.store.notifications.deleteOccurrences).toHaveBeenCalledTimes(1);
    expect(remoteStore.notifications.deleteOccurrences).toHaveBeenCalledTimes(1);
  });

  it('does not restore the origin after an ambiguous optimistic Dismiss read', async () => {
    retainProjection([{ ...mocks.occurrence, unread: false }]);
    mocks.store.notifications.deleteOccurrences.mockRejectedValue(new Error('origin offline'));
    const remoteStore = {
      ...mocks.store,
      notifications: {
        ...mocks.store.notifications,
        occurrences: [{ ...mocks.occurrence, id: 'remote-notification', unread: false }],
        consumedCount: 1,
        totalCount: 1,
        hasMore: false,
        hasLoaded: true,
        error: null,
        deleteOccurrences: vi.fn().mockResolvedValue(undefined)
      }
    };
    mocks.servers.push({ id: 'remote', url: 'https://remote.example.test' });
    mocks.stores.set('remote', remoteStore);

    const { container } = await render(NotificationsPage);
    const dismissRead = await vi.waitFor(() => {
      expect(container.querySelectorAll('[data-testid="notification-group"]')).toHaveLength(2);
      return q(container, 'button[aria-label="Dismiss read"]') as HTMLButtonElement;
    });
    dismissRead.click();

    await vi.waitFor(() => {
      expect(container.querySelectorAll('[data-testid="notification-group"]')).toHaveLength(0);
      expect(getToasts().at(-1)?.message).toBe('Network error. Please try again.');
    });
    expect(container.textContent).not.toContain('chat.example.test');
    expect(container.textContent).not.toContain('remote.example.test');
  });

  it('loads the next page from each server independently', async () => {
    const originalStore = mocks.store.notifications;
    let intersectionCallback: IntersectionObserverCallback | undefined;
    vi.stubGlobal(
      'IntersectionObserver',
      class {
        constructor(callback: IntersectionObserverCallback) {
          intersectionCallback = callback;
        }
        observe() {}
        unobserve() {}
        disconnect() {}
        takeRecords() {
          return [];
        }
        root = null;
        rootMargin = '';
        thresholds = [];
      }
    );
    const api = {
      listNotificationOccurrences: vi.fn((_limit: number, offset = 0) => {
        const occurrence = {
          ...mocks.occurrence,
          id: `notification-${offset}`,
          createdAt: `2026-08-11T12:0${offset}:00Z`
        };
        return Promise.resolve(page([occurrence], false));
      }),
      markNotificationRead: vi.fn(),
      batchDeleteNotificationOccurrences: vi.fn(),
      deleteAllNotificationOccurrences: vi.fn(),
      getNotificationPolicy: vi.fn(),
      updateNotificationPolicy: vi.fn()
    };
    const notificationStore = new NotificationStore(api as never);
    const firstOccurrence = {
      ...mocks.occurrence,
      id: 'notification-0',
      createdAt: '2026-08-11T12:00:00Z'
    } as NotificationOccurrenceItem;
    notificationStore.replaceOccurrenceProjection(page([firstOccurrence], true));
    const fetchPage = vi.spyOn(notificationStore, 'fetchPage');
    (mocks.store as { notifications: unknown }).notifications = notificationStore;

    const { container, unmount } = await render(NotificationsPage);
    try {
      await vi.waitFor(() => {
        expect(container.querySelectorAll('[data-testid="notification-group"]')).toHaveLength(1);
      });
      intersectionCallback?.(
        [{ isIntersecting: true } as IntersectionObserverEntry],
        {} as IntersectionObserver
      );
      await vi.waitFor(() => {
        expect(fetchPage).toHaveBeenCalledWith(1);
        expect(container.querySelectorAll('[data-testid="notification-group"]')).toHaveLength(2);
      });
    } finally {
      await unmount();
      (mocks.store as { notifications: unknown }).notifications = originalStore;
    }
  });

  it.each(['privacy', 'unread'] as const)(
    'continues past an empty %s-filtered page using its raw consumed offset',
    async (filter) => {
      const originalStore = mocks.store.notifications;
      const api = {
        listNotificationOccurrences: vi.fn((_limit: number, offset = 0) => {
          return Promise.resolve(
            offset === 50
              ? { ...page([mocks.occurrence as NotificationOccurrenceItem]), consumedCount: 1 }
              : page([])
          );
        }),
        markNotificationRead: vi.fn(),
        batchDeleteNotificationOccurrences: vi.fn(),
        deleteAllNotificationOccurrences: vi.fn(),
        getNotificationPolicy: vi.fn(),
        updateNotificationPolicy: vi.fn()
      };
      const notificationStore = new NotificationStore(api as never);
      notificationStore.replaceOccurrenceProjection({
        ...page(
          filter === 'unread'
            ? [{ ...mocks.occurrence, id: 'read', unread: false } as NotificationOccurrenceItem]
            : [],
          true
        ),
        consumedCount: 50
      });
      const fetchPage = vi.spyOn(notificationStore, 'fetchPage');
      (mocks.store as { notifications: unknown }).notifications = notificationStore;

      const { container, unmount, getByRole } = await render(NotificationsPage);
      try {
        if (filter === 'unread') await getByRole('radio', { name: 'Unread', exact: true }).click();
        await vi.waitFor(() => {
          expect(fetchPage).toHaveBeenCalledWith(50);
          expect(container.querySelectorAll('[data-testid="notification-group"]')).toHaveLength(1);
        });
      } finally {
        await unmount();
        (mocks.store as { notifications: unknown }).notifications = originalStore;
      }
    }
  );

  it('consolidates one direct-message group across loaded pages and dismisses every member', async () => {
    const originalStore = mocks.store.notifications;
    let intersectionCallback: IntersectionObserverCallback | undefined;
    let resolveSecondPage: (() => void) | undefined;
    vi.stubGlobal(
      'IntersectionObserver',
      class {
        constructor(callback: IntersectionObserverCallback) {
          intersectionCallback = callback;
        }
        observe() {}
        unobserve() {}
        disconnect() {}
        takeRecords() {
          return [];
        }
        root = null;
        rootMargin = '';
        thresholds = [];
      }
    );
    const occurrenceAt = (offset: number) =>
      ({
        ...mocks.occurrence,
        id: `dm-${offset}`,
        eventId: `dm-event-${offset}`,
        threadRootId: null,
        signalKind: NotificationSignalKind.DIRECT_MESSAGE,
        createdAt: new Date(Date.UTC(2026, 7, 11, 12, 0, offset)).toISOString()
      }) as NotificationOccurrenceItem;
    const api = {
      listNotificationOccurrences: vi.fn(async (_limit: number, offset = 0) => {
        if (offset === 1) {
          await new Promise<void>((resolve) => {
            resolveSecondPage = resolve;
          });
        }
        return page([occurrenceAt(offset)], false);
      }),
      markNotificationRead: vi.fn(),
      batchDeleteNotificationOccurrences: vi.fn().mockResolvedValue(0),
      deleteAllNotificationOccurrences: vi.fn(),
      getNotificationPolicy: vi.fn(),
      updateNotificationPolicy: vi.fn()
    };
    const notificationStore = new NotificationStore(api as never);
    notificationStore.replaceOccurrenceProjection(page([occurrenceAt(0)], true));
    const fetchPage = vi.spyOn(notificationStore, 'fetchPage');
    const deleteOccurrences = vi.spyOn(notificationStore, 'deleteOccurrences');
    (mocks.store as { notifications: unknown }).notifications = notificationStore;

    const { container, unmount } = await render(NotificationsPage);
    try {
      await vi.waitFor(() => {
        expect(container.querySelectorAll('[data-testid="notification-group"]')).toHaveLength(1);
      });
      intersectionCallback?.(
        [{ isIntersecting: true } as IntersectionObserverEntry],
        {} as IntersectionObserver
      );
      await vi.waitFor(() => {
        expect(fetchPage).toHaveBeenCalledWith(1);
        expect(resolveSecondPage).toEqual(expect.any(Function));
        expect(q(container, '.selectable-list')?.getAttribute('aria-busy')).toBe('true');
        expect(container.textContent).not.toContain('Loading');
      });
      resolveSecondPage!();
      await vi.waitFor(() => {
        expect(container.textContent).not.toContain('Loading');
        expect(q(container, '.selectable-list')?.getAttribute('aria-busy')).toBe('false');
        expect(container.querySelectorAll('[data-testid="notification-group"]')).toHaveLength(1);
      });

      (q(container, 'button[aria-label="Delete"]') as HTMLButtonElement).click();
      await vi.waitFor(() => {
        expect(deleteOccurrences).toHaveBeenCalledWith(expect.arrayContaining(['dm-0', 'dm-1']), {
          unread: 2,
          importantUnread: 2,
          roomId: 'room-1'
        });
      });
      expect(deleteOccurrences.mock.calls[0]?.[0]).toHaveLength(2);
    } finally {
      await unmount();
      (mocks.store as { notifications: unknown }).notifications = originalStore;
    }
  });
});
