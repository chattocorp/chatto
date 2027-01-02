import { beforeEach, describe, expect, it, vi } from 'vitest';
import {
  NotificationAttentionLevel,
  NotificationSignalKind
} from '@chatto/client/api/notifications';
import { ThreadService } from '@chatto/api-types/api/v1/threads_connect';
import { MessageService } from '@chatto/api-types/api/v1/messages_connect';
import { UserService } from '@chatto/api-types/api/v1/user_service_connect';
import { mockService } from '@chatto/client/testing/fakeServer';
import { render } from 'vitest-browser-svelte';
import { loadLocaleMessages } from '$lib/i18n/messages';
import { setReactiveLocale } from '$lib/i18n/state.svelte';
import { createTestServerScope } from '$lib/test-utils/serverScope.svelte';

const messages = mockService(MessageService);
const threads = mockService(ThreadService);
const users = mockService(UserService);
const mocks = {
  unreadOccurrences: [] as ReturnType<typeof occurrence>[],
  threadFollowStates: new Map<string, boolean>()
};

vi.mock('$app/paths', async (importOriginal) => ({
  ...(await importOriginal<typeof import('$app/paths')>()),
  resolve: (path: string) => path
}));

vi.mock(
  '$lib/state/servers/scope.svelte',
  async () => (await import('$lib/test-utils/serverScope.svelte')).serverScopeModule
);

import MyThreadsNavItem from './MyThreadsNavItem.svelte';

describe('MyThreadsNavItem', () => {
  beforeEach(async () => {
    mocks.unreadOccurrences = [];
    mocks.threadFollowStates.clear();
    messages.batchGetMessages.mockReset();
    threads.getThreadEventsAround.mockReset();
    users.batchGetUsers.mockReset().mockReturnValue({});
    createTestServerScope({
      routes: (router) =>
        router
          .service(MessageService, messages)
          .service(ThreadService, threads)
          .service(UserService, users),
      store: {
        loadedThreadFollowState: (roomId: string, threadRootEventId: string) =>
          mocks.threadFollowStates.get(`${roomId}\u0000${threadRootEventId}`) ?? null
      },
      ui: {
        attention: {
          get occurrences() {
            return mocks.unreadOccurrences;
          }
        }
      }
    });
    await loadLocaleMessages('en-GB');
    setReactiveLocale('en-GB');
  });

  it('shows an Important count badge for a followed-thread notification', async () => {
    mocks.threadFollowStates.set('room-1\u0000root-1', true);
    mocks.unreadOccurrences = [
      occurrence('reply-1', 'root-1', NotificationAttentionLevel.IMPORTANT)
    ];

    const { container } = await render(MyThreadsNavItem, { props: { active: false } });

    const badge = await waitForTestId(container, 'my-threads-notification-badge');
    expect(badge.textContent).toBe('1');
    expect(badge.classList).toContain('bg-attention');
    expect(container.querySelector('a')?.textContent).toContain('1 notification');
    expect(container.querySelector('a')?.textContent).not.toContain('1 notifications');
  });

  it('counts only the Ambient reply when an Important reaction targets the same thread', async () => {
    mocks.threadFollowStates.set('room-1\u0000root-1', true);
    mocks.unreadOccurrences = [
      occurrence('reply-1', 'root-1', NotificationAttentionLevel.AMBIENT),
      occurrence(
        'reaction',
        'root-1',
        NotificationAttentionLevel.IMPORTANT,
        NotificationSignalKind.REACTION
      )
    ];

    const { container } = await render(MyThreadsNavItem, { props: { active: false } });

    const badge = await waitForTestId(container, 'my-threads-notification-badge');
    expect(badge.textContent).toBe('1');
    expect(badge.classList).toContain('bg-text');
  });

  it('hides the badge when a reaction is the only followed-thread notification', async () => {
    mocks.threadFollowStates.set('room-1\u0000root-1', true);
    mocks.unreadOccurrences = [
      occurrence(
        'reaction',
        'root-1',
        NotificationAttentionLevel.AMBIENT,
        NotificationSignalKind.REACTION
      )
    ];

    const { container } = await render(MyThreadsNavItem, { props: { active: false } });

    expect(container.querySelector('[data-testid="my-threads-notification-badge"]')).toBeNull();
  });

  it('counts notification occurrences across followed threads only', async () => {
    mocks.threadFollowStates.set('room-1\u0000root-1', true);
    mocks.threadFollowStates.set('room-1\u0000root-2', true);
    mocks.threadFollowStates.set('room-1\u0000root-3', false);
    mocks.unreadOccurrences = [
      occurrence('reply-1', 'root-1', NotificationAttentionLevel.AMBIENT),
      occurrence('reply-2', 'root-1', NotificationAttentionLevel.AMBIENT),
      occurrence('reply-3', 'root-2', NotificationAttentionLevel.IMPORTANT),
      occurrence('reply-4', 'root-3', NotificationAttentionLevel.IMPORTANT)
    ];

    const { container } = await render(MyThreadsNavItem, { props: { active: false } });

    const badge = await waitForTestId(container, 'my-threads-notification-badge');
    expect(badge.textContent).toBe('3');
    expect(badge.classList).toContain('bg-attention');
    expect(container.querySelector('a')?.textContent).toContain('3 notifications');
  });

  it('ignores notification attention for a thread that is not followed', async () => {
    mocks.threadFollowStates.set('room-1\u0000root-1', false);
    mocks.unreadOccurrences = [
      occurrence('reply-1', 'root-1', NotificationAttentionLevel.IMPORTANT)
    ];

    const { container } = await render(MyThreadsNavItem, { props: { active: false } });

    expect(container.querySelector('[data-testid="my-threads-notification-badge"]')).toBeNull();
  });

  it('checks unloaded thread roots before counting mentions, even for read replies', async () => {
    messages.batchGetMessages.mockReturnValue({
      messages: [
        { id: 'out', roomId: 'room-1', thread: { viewerState: { isFollowing: false } } },
        {
          id: 'in',
          actorId: 'writer',
          roomId: 'room-1',
          thread: { viewerState: { isFollowing: true, hasUnreadReplies: false } }
        }
      ]
    });
    mocks.unreadOccurrences = [
      occurrence(
        'room',
        null,
        NotificationAttentionLevel.AMBIENT,
        NotificationSignalKind.ROOM_MESSAGE
      ),
      occurrence(
        'root',
        null,
        NotificationAttentionLevel.IMPORTANT,
        NotificationSignalKind.DIRECT_MENTION
      ),
      occurrence(
        'a',
        'out',
        NotificationAttentionLevel.IMPORTANT,
        NotificationSignalKind.DIRECT_MENTION
      ),
      occurrence('b', 'in', NotificationAttentionLevel.AMBIENT),
      occurrence('c', 'in', NotificationAttentionLevel.AMBIENT)
    ];
    const { container } = await render(MyThreadsNavItem, { props: { active: false } });
    const badge = await waitForTestId(container, 'my-threads-notification-badge');
    expect(badge.textContent).toBe('2');
    expect(badge.classList).toContain('bg-text');
    expect(messages.batchGetMessages).toHaveBeenCalledTimes(1);
    expect(users.batchGetUsers).not.toHaveBeenCalled();
  });

  it('checks a deleted root through its thread when the room omits it', async () => {
    messages.batchGetMessages.mockReturnValue({});
    threads.getThreadEventsAround.mockImplementation(({ threadRootEventId }) => ({
      page: {
        events: [
          {
            id: threadRootEventId,
            event: {
              case: 'messagePosted',
              value: {
                message: {
                  id: threadRootEventId,
                  roomId: 'room-1',
                  deletedAt: { seconds: 1n },
                  thread: { viewerState: { isFollowing: threadRootEventId === 'followed' } }
                }
              }
            }
          }
        ]
      }
    }));
    mocks.unreadOccurrences = [
      occurrence('reply-a', 'unfollowed', NotificationAttentionLevel.IMPORTANT),
      occurrence('reply-b', 'followed', NotificationAttentionLevel.AMBIENT)
    ];
    const { container } = await render(MyThreadsNavItem, { props: { active: false } });
    const badge = await waitForTestId(container, 'my-threads-notification-badge');
    expect(badge.textContent).toBe('1');
  });

  it('does not show a badge without unread notifications', async () => {
    const { container } = await render(MyThreadsNavItem, { props: { active: false } });

    expect(container.querySelector('[data-testid="my-threads-notification-badge"]')).toBeNull();
  });

  it('marks the active route semantically for the shared sidebar item treatment', async () => {
    const { container } = await render(MyThreadsNavItem, { props: { active: true } });

    const link = container.querySelector('a');
    await expect.element(link).toHaveAttribute('aria-current', 'page');
    expect(link?.classList.contains('sidebar-item')).toBe(true);
    expect(link?.classList.contains('bg-surface')).toBe(false);
  });
});

function occurrence(
  eventId: string,
  threadRootId: string | null,
  attentionLevel: NotificationAttentionLevel,
  signalKind: NotificationSignalKind = NotificationSignalKind.REPLY
) {
  return { room: { id: 'room-1' }, eventId, threadRootId, attentionLevel, signalKind };
}

async function waitForTestId(container: HTMLElement, testid: string): Promise<Element> {
  let element: Element | null = null;
  await vi.waitFor(() => {
    element = container.querySelector(`[data-testid="${testid}"]`);
    expect(element).not.toBeNull();
  });
  return element!;
}
