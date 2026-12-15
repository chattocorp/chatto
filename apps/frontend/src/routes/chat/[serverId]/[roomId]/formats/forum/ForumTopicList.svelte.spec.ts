import '../../../../../../app.css';
import { createRawSnippet } from 'svelte';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import { page } from 'vitest/browser';
import { render } from 'vitest-browser-svelte';
import { PresenceStatus } from '@chatto/api-types/api/v1/presence_pb';
import { RoomService } from '@chatto/api-types/api/v1/rooms_connect';
import {
  ThreadOrder,
  type createThreadAPI,
  type RoomThreadsPage
} from '@chatto/client/api/threads';
import { RoomThreadsStore } from '@chatto/client/room/roomThreads';
import type { ServerConnection } from '@chatto/client/server/serverConnection';
import type { TimelineEventView } from '@chatto/client/timeline/timelineEvents';
import { mockService, receivedRequest } from '$lib/test-utils';
import { createTestServerScope } from '$lib/test-utils/serverScope.svelte';
import { forumTopicOrderSlot } from '$lib/storage/forumTopicOrder';
import ForumTopicList from './ForumTopicList.svelte';

vi.mock(
  '$lib/state/server/scope.svelte',
  async () => (await import('$lib/test-utils/serverScope.svelte')).serverScopeModule
);

// The route normally supplies live profiles. These rows use the listed author.
vi.mock('$lib/state/userProfiles.svelte', () => ({
  getLiveBotOwnerUserId: (_id: string, fallback: string | null) => fallback,
  getLiveBio: (_id: string, fallback: string | null) => fallback,
  getLiveTimezone: (_id: string, fallback: string | null) => fallback,
  getLiveDisplayName: (_id: string, fallback: string) => fallback,
  getLiveLogin: (_id: string, fallback: string) => fallback,
  getLiveAvatarUrl: (_id: string, fallback: string | null) => fallback,
  getLiveAvatarUrlLarge: (_id: string, fallback: string | null) => fallback,
  isCustomStatusActive: (status: unknown) => !!status,
  getLiveCustomStatus: (_id: string, fallback: unknown) => fallback
}));

// The browser in tests does not need focus: the window counts as present.
vi.mock('$lib/state/globals.svelte', async (importOriginal) => ({
  ...(await importOriginal<typeof import('$lib/state/globals.svelte')>()),
  appState: { isPresent: true, isVisible: true, foregroundRevision: 0, onlineRevision: 0 }
}));

const header = createRawSnippet(() => ({ render: () => '<div>Room header</div>' }));

function topic(
  id: string,
  options: { unread?: boolean; replies?: number; createdAt?: string } = {}
): TimelineEventView {
  return {
    id,
    createdAt: options.createdAt ?? '2026-12-01T10:00:00.000Z',
    actorId: 'u1',
    actor: {
      id: 'u1',
      login: 'alice',
      displayName: 'Alice',
      presenceStatus: PresenceStatus.UNSPECIFIED
    },
    event: {
      kind: 'messagePosted',
      roomId: 'R1',
      body: `Body ${id}`,
      attachments: [],
      reactions: [],
      threadExists: true,
      threadRootEventId: null,
      deletedAt: null,
      threadTitle: `Topic ${id}`,
      replyCount: options.replies ?? 0,
      lastReplyAt: null,
      threadParticipants: [],
      viewerHasUnreadThread: options.unread ?? false
    }
  } as TimelineEventView;
}

function threadsPage(roots: TimelineEventView[]): RoomThreadsPage {
  return { roots, totalCount: roots.length, hasMore: false };
}

let list: ReturnType<typeof vi.fn<ReturnType<typeof createThreadAPI>['listRoomThreads']>>;
let store: RoomThreadsStore;

beforeEach(() => {
  forumTopicOrderSlot.set('activity');
  list = vi
    .fn<ReturnType<typeof createThreadAPI>['listRoomThreads']>()
    .mockResolvedValue(threadsPage([]));
  store = new RoomThreadsStore({} as ServerConnection, 'R1', { listRoomThreads: list });
  createTestServerScope({
    store: { rooms: { roomThreads: () => store } },
    ui: {
      readViews: { register: () => () => {} },
      roomUnread: {
        roomIsUnread: () => false,
        beginOptimisticRead: () => ({ commit() {}, rollback() {} })
      }
    }
  });
});

describe('ForumTopicList', () => {
  it('shows topics with their unread state and links to the topics', async () => {
    list.mockResolvedValue(threadsPage([topic('T1', { unread: true, replies: 2 }), topic('T2')]));
    render(ForumTopicList, { roomId: 'R1', canPost: true, header, onNewTopic: vi.fn() });

    const rows = page.getByTestId('forum-topic-row');
    await expect.element(rows.first()).toHaveAttribute('data-topic-state', 'unread');
    await expect.element(rows.nth(1)).toHaveAttribute('data-topic-state', 'read');
    await expect.element(rows.first()).toHaveAttribute('href', expect.stringContaining('/R1/T1'));
    await expect.element(rows.first().getByTestId('forum-topic-replies')).toHaveTextContent('2');
    expect(list).toHaveBeenCalledWith(
      expect.objectContaining({ roomId: 'R1', order: ThreadOrder.ACTIVITY, offset: 0 })
    );
  });

  it('marks the topic that the thread pane shows as current', async () => {
    list.mockResolvedValue(threadsPage([topic('T1'), topic('T2')]));
    const view = render(ForumTopicList, {
      roomId: 'R1',
      canPost: true,
      selectedTopicId: 'T2',
      header,
      onNewTopic: vi.fn()
    });

    const rows = page.getByTestId('forum-topic-row');
    await expect.element(rows.nth(1)).toHaveAttribute('aria-current', 'page');
    await expect.element(rows.first()).not.toHaveAttribute('aria-current');
    await view.rerender({ selectedTopicId: undefined });
    await expect.element(rows.nth(1)).not.toHaveAttribute('aria-current');
  });

  it('reads again in the selected order and keeps the choice on the device', async () => {
    render(ForumTopicList, { roomId: 'R1', canPost: true, header, onNewTopic: vi.fn() });
    await expect.element(page.getByText('No topics yet')).toBeVisible();

    await page.getByRole('radio', { name: 'Newest topics' }).click();

    await vi.waitFor(() =>
      expect(list).toHaveBeenLastCalledWith(
        expect.objectContaining({ order: ThreadOrder.CREATED, offset: 0 })
      )
    );
    expect(forumTopicOrderSlot.get()).toBe('created');
  });

  it('offers New topic only to members who may post', async () => {
    const onNewTopic = vi.fn();
    const view = render(ForumTopicList, { roomId: 'R1', canPost: true, header, onNewTopic });
    await expect.element(page.getByText('Start the first topic in this forum.')).toBeVisible();
    await page.getByRole('button', { name: 'New topic' }).first().click();
    expect(onNewTopic).toHaveBeenCalled();

    await view.rerender({ canPost: false });
    await expect.element(page.getByRole('button', { name: 'New topic' })).not.toBeInTheDocument();
    await expect.element(page.getByText('You cannot start topics in this forum.')).toBeVisible();
  });

  it('marks the room read up to the newest topic while the top of the list shows', async () => {
    const rooms = mockService(RoomService);
    rooms.markRoomAsRead.mockReturnValue({});
    createTestServerScope({
      store: { rooms: { roomThreads: () => store } },
      ui: {
        readViews: { register: () => () => {} },
        roomUnread: {
          roomIsUnread: () => true,
          beginOptimisticRead: () => ({ commit() {}, rollback() {} })
        }
      },
      routes: (router) => router.service(RoomService, rooms)
    });
    list.mockResolvedValue(
      threadsPage([
        topic('T1', { createdAt: '2026-12-01T10:00:00.000Z' }),
        topic('T2', { createdAt: '2026-12-02T10:00:00.000Z' })
      ])
    );
    render(ForumTopicList, { roomId: 'R1', canPost: true, header, onNewTopic: vi.fn() });

    await vi.waitFor(() => expect(rooms.markRoomAsRead).toHaveBeenCalledOnce());
    expect(receivedRequest(rooms.markRoomAsRead)).toMatchObject({
      roomId: 'R1',
      upToEventId: 'T2'
    });
  });

  it('shows a new topic at once while the top of the list shows', async () => {
    list
      .mockResolvedValueOnce(threadsPage([topic('T1')]))
      .mockResolvedValueOnce(threadsPage([topic('T2'), topic('T1')]));
    render(ForumTopicList, { roomId: 'R1', canPost: true, header, onNewTopic: vi.fn() });
    const rows = page.getByTestId('forum-topic-row');
    await expect.element(rows.first()).toHaveAttribute('href', expect.stringContaining('/R1/T1'));

    store.applyMessageUpdate('T2', topic('T2'));

    await expect.element(rows.first()).toHaveAttribute('href', expect.stringContaining('/R1/T2'));
    expect(store.pendingCount).toBe(0);
    await expect.element(page.getByTestId('forum-updated-topics')).not.toBeInTheDocument();
  });
});
