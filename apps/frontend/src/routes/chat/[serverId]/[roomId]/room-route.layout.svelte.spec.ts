import { RoomKind, RoomFormat } from '@chatto/api-types/api/v1/rooms_pb';

// Title composition has separate coverage; these fixtures model route access only.
// The store mock also carries the frontend UI state of its server.
vi.mock(
  '$lib/state/servers/serverUi',
  async () => (await import('$lib/test-utils/serverUiMock')).serverUiIsStore
);

vi.mock('$lib/client', async () => ({
  ...(await import('$lib/test-utils/clientMock')).clientMockDefaults,
  serverRegistry: {
    isOriginServer: () => true,
    getStore: () => ({
      accountId: mocks.currentUserId,
      get projection() {
        return {
          rooms: new Map(
            mocks.roomsStore.rooms.map((room) => [
              room.id,
              {
                room: { kind: room.type, format: room.format },
                viewerState: { isMember: room.viewerIsMember },
                memberUserIds: room.members.map((user) => user.id)
              }
            ])
          )
        };
      },
      serverInfo: { livekitUrl: 'wss://livekit.example.test' },
      voiceCall: {
        join: mocks.joinCall,
        get canAutoJoin() {
          return mocks.canAutoJoin;
        },
        permissionsFor: () => ({ join: true, start: true })
      },
      onUpdate(listener: () => void) {
        mocks.projectionUpdates.add(listener);
        return () => mocks.projectionUpdates.delete(listener);
      },
      realtimeSync: mocks.realtimeSync,
      pendingHighlights: { set: vi.fn() },
      navigation: {
        get rooms() {
          return mocks.roomsStore.rooms;
        },
        get isInitialLoading() {
          return mocks.roomsStore.isInitialLoading || !mocks.realtimeSync!.hasDisplayableView;
        },
        get roomGroups() {
          return mocks.roomsStore.roomGroups;
        },
        get currentUserId() {
          return mocks.roomsStore.currentUserId;
        }
      },
      currentUser: {
        get user() {
          return { id: mocks.currentUserId };
        }
      },
      get viewerId() {
        return mocks.currentUserId;
      },
      get projectionViewerId() {
        return mocks.roomsStore.currentUserId;
      },
      roomDirectory: {
        joinRoom: mocks.joinRoom,
        loadJoinPreview: mocks.loadJoinPreview
      }
    })
  }
}));

vi.mock('$lib/render/pageTitle', () => ({ formatPageTitle: () => 'Chatto' }));
import { PresenceStatus } from '@chatto/api-types/api/v1/presence_pb';
import { tick } from 'svelte';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import { render } from 'vitest-browser-svelte';
import { q, testSnippet } from '$lib/test-utils';

import type { RoomsListItem } from '$lib/state/servers/navigation';
import { RealtimeProjectionSyncState } from '@chatto/client/server/realtimeSync';
import { navigationVisits } from '$lib/navigation/mutationCompletion';

const { mocks } = vi.hoisted(() => ({
  mocks: {
    goto: vi.fn(),
    getMessage: vi.fn(),
    page: {
      params: { serverId: '-', roomId: 'room-1' } as Record<string, string | undefined>,
      route: { id: '/chat/[serverId]/[roomId]' as string | null },
      state: {},
      url: new URL('https://chat.example.test/chat/-/room-1')
    },
    roomsStore: {
      rooms: [] as RoomsListItem[],
      roomGroups: [] as Array<{ id: string; name: string; roomIds: string[] }>,
      isInitialLoading: false,
      currentUserId: 'viewer-1'
    },
    currentUserId: 'viewer-1',
    realtimeSync: null as RealtimeProjectionSyncState | null,
    joinRoom: vi.fn(),
    joinCall: vi.fn(),
    canAutoJoin: true,
    projectionUpdates: new Set<() => void>(),
    loadJoinPreview: vi.fn(),
    toastSuccess: vi.fn(),
    toastError: vi.fn()
  }
}));

vi.mock('$app/state', () => ({
  page: mocks.page
}));

vi.mock('$app/navigation', () => ({
  pushState: vi.fn(),
  goto: mocks.goto
}));

vi.mock('$app/paths', async (importOriginal) => ({
  ...(await importOriginal<typeof import('$app/paths')>()),
  resolve: (path: string, params?: Record<string, string>) =>
    path
      .replace('[serverId]', params?.serverId ?? '')
      .replace('[userId]', params?.userId ?? '')
      .replace('[roomId]', params?.roomId ?? '')
      .replace('[threadId]', params?.threadId ?? '')
      .replace('[messageId]', params?.messageId ?? '')
}));

vi.mock('$lib/state/activeServer.svelte', () => ({
  getActiveServer: () => 'origin'
}));

vi.mock('$lib/state/userProfiles.svelte', () => ({
  getLiveBotOwnerUserId: (_userId: string, fallback: string | null) => fallback,
  getLiveBio: () => null,
  getLiveTimezone: () => null,
  getLiveDisplayName: (_userId: string, fallback: string) => fallback,
  getLiveLogin: (_userId: string, fallback: string) => fallback,
  getLiveAvatarUrl: (_userId: string, fallback: string | null) => fallback,
  getLiveAvatarUrlLarge: (_userId: string, fallback: string | null) => fallback,
  isCustomStatusActive: (status: unknown) => !!status,
  getLiveCustomStatus: (_userId: string, fallback: unknown) => fallback
}));

vi.mock('$lib/state/servers/scope.svelte', async () => {
  const { serverRegistry } = await import('$lib/client');
  return {
    hasServerScope: () => true,
    useServerScope: () => ({
      serverId: 'origin',
      connection: { getAPI: () => ({ getMessage: mocks.getMessage }) },
      get store() {
        return serverRegistry.getStore('origin');
      },
      isCurrent: () => true
    })
  };
});

vi.mock('$lib/ui/toast', () => ({
  toast: {
    success: mocks.toastSuccess,
    error: mocks.toastError
  }
}));

vi.mock('./Room.svelte', async () => {
  const { default: RoomMock } = await import('./RoomRouteLayoutRoomMock.svelte');
  return { default: RoomMock };
});

import Layout from './+layout.svelte';

/** Keep projection fixtures reactive, as the client adapter is in the application. */
class TestRoomList {
  rooms = $state<RoomsListItem[]>([]);
  roomGroups = $state<Array<{ id: string; name: string; roomIds: string[] }>>([]);
  isInitialLoading = $state(false);
  currentUserId = $state('viewer-1');
}

function room(overrides: Partial<RoomsListItem> = {}): RoomsListItem {
  return {
    id: 'room-1',
    name: 'development',
    type: RoomKind.CHANNEL,
    isUniversal: false,
    viewerIsMember: true,
    viewerCanJoinRoom: true,
    viewerCanManageRoom: false,
    viewerNotificationCount: 0,
    viewerImportantNotificationCount: 0,
    members: [],
    ...overrides
  };
}

function renderLayout() {
  return render(Layout, {
    props: {
      children: testSnippet('<div></div>'),
      data: {
        user: null,
        serverInfo: null,
        serverInfoLoaded: true,
        serverSegment: '-',
        roomId: 'room-1'
      }
    }
  });
}

function directRoom(): RoomsListItem {
  return room({
    type: RoomKind.DM,
    members: ['viewer-1', 'peer'].map((id) => ({
      id,
      login: id,
      displayName: id,
      avatarUrl: null,
      presenceStatus: PresenceStatus.ONLINE
    }))
  });
}

beforeEach(() => {
  mocks.roomsStore = new TestRoomList();
  mocks.realtimeSync = new RealtimeProjectionSyncState();
  mocks.realtimeSync.markCaughtUp('initial');
  vi.clearAllMocks();
  mocks.getMessage.mockResolvedValue(null);
  mocks.page.params = { serverId: '-', roomId: 'room-1' };
  mocks.page.route.id = '/chat/[serverId]/[roomId]';
  mocks.page.state = {};
  mocks.page.url = new URL('https://chat.example.test/chat/-/room-1');
  mocks.roomsStore.rooms = [room()];
  mocks.roomsStore.roomGroups = [];
  mocks.roomsStore.isInitialLoading = false;
  mocks.roomsStore.currentUserId = 'viewer-1';
  mocks.currentUserId = 'viewer-1';
  mocks.loadJoinPreview.mockResolvedValue(null);
  mocks.joinRoom.mockResolvedValue({ ok: true, room: { id: 'room-1', name: 'development' } });
  mocks.joinCall.mockResolvedValue(undefined);
  mocks.canAutoJoin = true;
  mocks.projectionUpdates.clear();
});

describe('room route layout access handling', () => {
  it('keeps one lookup through room metadata updates and discards it after membership loss', async () => {
    let finish!: (result: null) => void;
    mocks.getMessage.mockReturnValueOnce(
      new Promise<null>((resolve) => {
        finish = resolve;
      })
    );
    mocks.page.route.id = '/chat/[serverId]/[roomId]/m/[messageId]';
    mocks.page.params.messageId = 'message';
    await renderLayout();
    await tick();
    expect(mocks.getMessage).toHaveBeenCalledOnce();
    mocks.roomsStore.rooms = [room({ name: 'renamed' })];
    await tick();
    expect(mocks.getMessage).toHaveBeenCalledOnce();
    mocks.roomsStore.rooms = [room({ viewerIsMember: false })];
    await tick();
    finish(null);
    await tick();
    expect(mocks.goto).not.toHaveBeenCalled();
  });

  it('resolves a pending message link when projected membership arrives without navigation', async () => {
    mocks.roomsStore.rooms = [room({ viewerIsMember: false })];
    mocks.page.route.id = '/chat/[serverId]/[roomId]/m/[messageId]';
    mocks.page.params.messageId = 'message';
    await renderLayout();
    await tick();
    expect(mocks.getMessage).not.toHaveBeenCalled();
    mocks.roomsStore.rooms = [room()];
    await tick();
    expect(mocks.getMessage).toHaveBeenCalledOnce();
    await vi.waitFor(() =>
      expect(mocks.goto).toHaveBeenCalledWith('/chat/-/room-1', { replace: true })
    );
  });

  it('lets a DM message link resolve directly instead of first redirecting to a user URL', async () => {
    mocks.roomsStore.rooms = [directRoom()];
    mocks.page.route.id = '/chat/[serverId]/[roomId]/m/[messageId]';
    mocks.page.params.messageId = 'message';
    await renderLayout();
    await tick();
    expect(mocks.getMessage).toHaveBeenCalledOnce();
    await vi.waitFor(() =>
      expect(mocks.goto).toHaveBeenCalledExactlyOnceWith('/chat/-/user/peer', {
        replace: true
      })
    );
  });

  it.each([false, true])(
    'waits for cold DM data and fences a departed visit: %s',
    async (leave) => {
      mocks.roomsStore.rooms = [directRoom()];
      mocks.realtimeSync!.reset();
      const view = await renderLayout();
      expect(mocks.goto).not.toHaveBeenCalled();
      if (leave) {
        navigationVisits.leave();
        await view.unmount();
      }
      mocks.realtimeSync!.markCaughtUp('later');
      await tick();
      if (leave) expect(mocks.goto).not.toHaveBeenCalled();
      else expect(mocks.goto).toHaveBeenCalledWith('/chat/-/user/peer', { replace: true });
    }
  );
  it('redirects a DM message link with query and fragment to its partner page', async () => {
    mocks.roomsStore.rooms = [
      room({
        type: RoomKind.DM,
        members: [
          {
            id: 'viewer-1',
            login: 'viewer',
            displayName: 'Viewer',
            avatarUrl: null,
            presenceStatus: PresenceStatus.ONLINE
          },
          {
            id: 'deleted-peer',
            presenceStatus: PresenceStatus.OFFLINE,
            login: '',
            displayName: '[deleted user]',
            avatarUrl: null,
            deleted: true
          }
        ]
      })
    ];
    mocks.page.params = {
      serverId: '-',
      roomId: 'room-1',
      threadId: 'thread',
      messageId: 'message'
    };
    mocks.page.url = new URL(
      'https://chat.example.test/chat/-/room-1/thread/m/message?from=bookmark#fragment'
    );
    await renderLayout();
    await vi.waitFor(() =>
      expect(mocks.goto).toHaveBeenCalledWith(
        '/chat/-/user/deleted-peer/thread/m/message?from=bookmark#fragment',
        { replace: true }
      )
    );
  });
  it('keeps the room instance mounted while the snapshot viewer is unavailable', async () => {
    const { container } = await renderLayout();
    const roomElement = q(container, '[data-testid="room-layout-room"]');
    mocks.realtimeSync!.acceptProjectionEvent(undefined, true);
    mocks.roomsStore.isInitialLoading = true;
    mocks.currentUserId = '';
    await tick();
    expect(q(container, '[data-testid="room-layout-room"]')).toBe(roomElement);
    mocks.roomsStore.isInitialLoading = false;
    mocks.currentUserId = 'viewer-1';
    mocks.realtimeSync!.markCaughtUp('replacement');
    await tick();
    expect(q(container, '[data-testid="room-layout-room"]')).toBe(roomElement);
  });
  it('waits for projected rooms to belong to the authenticated viewer', async () => {
    mocks.roomsStore.currentUserId = 'previous-viewer';

    const { container } = await renderLayout();
    await tick();

    expect(q(container, '[data-testid="room-layout-room"]')).toBeNull();
    expect(mocks.getMessage).not.toHaveBeenCalled();
  });

  it('renders the room without redirecting when the viewer is already a member', async () => {
    const { container } = await renderLayout();

    await tick();

    expect(mocks.goto).not.toHaveBeenCalled();
    expect(q(container, '[data-testid="room-layout-room"]')?.dataset.roomId).toBe('room-1');
  });

  it('renders an inline join screen for a room deep link when the viewer is not a member', async () => {
    mocks.roomsStore.rooms = [room({ viewerIsMember: false })];

    const { container } = await renderLayout();

    await expect.element(q(container, 'h1')).toMatchTextContent('#development');
    await expect
      .element(q(container, 'section'))
      .toMatchTextContent('Join this room to read and participate.');
    expect(q(container, '[data-testid="room-layout-room"]')).toBeNull();
    expect(mocks.goto).not.toHaveBeenCalled();
  });

  it('renders the inline join screen instead of the message resolver for nonmember message links', async () => {
    mocks.page.url = new URL('https://chat.example.test/chat/-/room-1/m/Eabc123DEF456gh');
    mocks.page.route.id = '/chat/[serverId]/[roomId]/m/[messageId]';
    mocks.page.params.messageId = 'Eabc123DEF456gh';
    mocks.roomsStore.rooms = [room({ viewerIsMember: false })];

    const { container } = await renderLayout();

    await expect.element(q(container, 'h1')).toMatchTextContent('#development');
    await expect
      .element(q(container, 'section'))
      .toMatchTextContent('Join this room to read and participate.');
    expect(mocks.getMessage).not.toHaveBeenCalled();
    expect(mocks.goto).not.toHaveBeenCalled();
  });

  it('does not resolve a message link until its room appears in the projection', async () => {
    mocks.page.route.id = '/chat/[serverId]/[roomId]/m/[messageId]';
    mocks.page.params.messageId = 'message-1';
    mocks.roomsStore.rooms = [];

    await renderLayout();
    await tick();

    expect(mocks.getMessage).not.toHaveBeenCalled();
    expect(mocks.goto).not.toHaveBeenCalled();
  });

  it('shows room context and a limited member preview before joining', async () => {
    mocks.roomsStore.rooms = [
      room({ viewerIsMember: false, description: 'Coordination for the launch.' })
    ];
    mocks.roomsStore.roomGroups = [{ id: 'group-1', name: 'Projects', roomIds: ['room-1'] }];
    mocks.loadJoinPreview.mockResolvedValue({
      memberCount: 6,
      sampleMembers: [
        {
          id: 'user-1',
          login: 'alice',
          displayName: 'Alice',
          deleted: false,
          avatarUrl: null,
          presenceStatus: PresenceStatus.OFFLINE,
          customStatus: null
        },
        {
          id: 'user-2',
          login: 'bob',
          displayName: 'Bob',
          deleted: false,
          avatarUrl: null,
          presenceStatus: PresenceStatus.ONLINE,
          customStatus: null
        }
      ]
    });

    const { container } = await renderLayout();

    await expect
      .element(q(container, '[data-testid="room-join-preview"]'))
      .toMatchTextContent('Coordination for the launch.');
    await expect
      .element(q(container, '[data-testid="room-join-preview"]'))
      .toMatchTextContent('In Projects');
    await vi.waitFor(() => {
      expect(q(container, '[aria-label="Room members"]')?.textContent).toContain('6 members');
      expect(q(container, '[aria-label="Room members"]')?.textContent).not.toContain('Alice');
      expect(q(container, '[aria-label="Room members"]')?.textContent).not.toContain('Bob');
      expect(
        q(container, '[aria-label="Room members"]')?.querySelectorAll('[role="img"]')
      ).toHaveLength(2);
    });
    expect(mocks.loadJoinPreview).toHaveBeenCalledWith('room-1');
  });

  it('renders an empty room preview without hiding the join action', async () => {
    mocks.roomsStore.rooms = [room({ viewerIsMember: false })];
    mocks.loadJoinPreview.mockResolvedValue({ memberCount: 0, sampleMembers: [] });

    const { container } = await renderLayout();

    await vi.waitFor(() => {
      expect(q(container, '[aria-label="Room members"]')?.textContent).toContain('0 members');
    });
    await expect.element(q(container, 'button')).toMatchTextContent('Join room');
  });

  it('clears the pending room preview after a best-effort miss', async () => {
    let resolvePreview!: (value: null) => void;
    mocks.roomsStore.rooms = [room({ viewerIsMember: false })];
    mocks.loadJoinPreview.mockReturnValue(
      new Promise<null>((resolve) => {
        resolvePreview = resolve;
      })
    );

    const { container } = await renderLayout();

    expect(q(container, '[aria-label="Room members"][aria-busy="true"]')).not.toBeNull();
    expect(q(container, '[aria-label="Room members"] .skeleton')).toBeNull();
    resolvePreview(null);
    await vi.waitFor(() => expect(q(container, '[aria-label="Room members"]')).toBeNull());
    await expect.element(q(container, 'button')).toMatchTextContent('Join room');
  });

  it('joins a nonmember room inline and waits for projected membership without changing URLs', async () => {
    mocks.roomsStore.rooms = [room({ viewerIsMember: false })];

    const { container } = await renderLayout();
    (q(container, 'button') as HTMLButtonElement).click();

    await vi.waitFor(() => {
      expect(mocks.joinRoom).toHaveBeenCalledWith('room-1');
      expect(mocks.toastSuccess).toHaveBeenCalledWith('Joined #development');
    });
    expect(mocks.goto).not.toHaveBeenCalled();
    expect(mocks.joinCall).not.toHaveBeenCalled();
  });

  it('joins the call after the preview Join action confirms Call room membership', async () => {
    mocks.roomsStore.rooms = [room({ format: RoomFormat.CALL, viewerIsMember: false })];

    const { container } = await renderLayout();
    (q(container, 'button') as HTMLButtonElement).click();

    await vi.waitFor(() => {
      expect(mocks.joinRoom).toHaveBeenCalledWith('room-1');
      expect(mocks.projectionUpdates.size).toBe(1);
    });
    expect(mocks.joinCall).not.toHaveBeenCalled();

    mocks.roomsStore.rooms = [room({ format: RoomFormat.CALL, viewerIsMember: true })];
    for (const update of mocks.projectionUpdates) update();

    await vi.waitFor(() =>
      expect(mocks.joinCall).toHaveBeenCalledExactlyOnceWith(
        'wss://livekit.example.test',
        'room-1',
        'automatic'
      )
    );
    expect(mocks.goto).not.toHaveBeenCalled();
  });

  it('joins room membership only when Join room is clicked during another call', async () => {
    mocks.roomsStore.rooms = [room({ format: RoomFormat.CALL, viewerIsMember: false })];
    mocks.canAutoJoin = false;

    const { container } = await renderLayout();
    (q(container, 'button') as HTMLButtonElement).click();
    // The existing call ends while the room join request is still in progress.
    mocks.canAutoJoin = true;

    await vi.waitFor(() => expect(mocks.toastSuccess).toHaveBeenCalled());
    expect(mocks.joinRoom).toHaveBeenCalledExactlyOnceWith('room-1');
    expect(mocks.projectionUpdates.size).toBe(0);
    expect(mocks.joinCall).not.toHaveBeenCalled();
  });

  it('renders inline access denial for restricted nonmember rooms', async () => {
    mocks.roomsStore.rooms = [
      room({
        viewerIsMember: false,
        viewerCanJoinRoom: false,
        description: 'Restricted description'
      })
    ];

    const { container } = await renderLayout();

    await expect
      .element(q(container, 'section'))
      .toMatchTextContent('You do not have permission to join this room.');
    await expect.element(q(container, 'a[href="/chat/-"]')).toMatchTextContent('Return to server');
    expect(q(container, 'button')).toBeNull();
    expect(container.textContent).not.toContain('Restricted description');
    expect(mocks.loadJoinPreview).not.toHaveBeenCalled();
    expect(mocks.joinRoom).not.toHaveBeenCalled();
    expect(mocks.goto).not.toHaveBeenCalled();
  });

  it('renders a nested thread message route with its thread and message targets', async () => {
    mocks.page.params = {
      serverId: '-',
      roomId: 'room-1',
      threadId: 'Ethread123ABC456',
      messageId: 'Ereply123ABC4567'
    };
    mocks.page.route.id = '/chat/[serverId]/[roomId]/[threadId]/m/[messageId]';
    mocks.page.url = new URL(
      'https://chat.example.test/chat/-/room-1/Ethread123ABC456/m/Ereply123ABC4567'
    );

    const { container } = await renderLayout();
    await tick();

    const renderedRoom = q(container, '[data-testid="room-layout-room"]') as HTMLElement;
    expect(renderedRoom?.dataset.threadId).toBe('Ethread123ABC456');
    expect(renderedRoom?.dataset.routeMessageId).toBe('Ereply123ABC4567');
    expect(mocks.getMessage).not.toHaveBeenCalled();
  });

  it('renders the target thread after joining has made the viewer a member', async () => {
    mocks.page.params = { serverId: '-', roomId: 'room-1', threadId: 'Ethread123ABC456' };
    mocks.page.url = new URL('https://chat.example.test/chat/-/room-1/Ethread123ABC456');
    mocks.roomsStore.rooms = [room()];

    const { container } = await renderLayout();

    await tick();

    const renderedRoom = q(container, '[data-testid="room-layout-room"]') as HTMLElement;
    expect(renderedRoom?.dataset.roomId).toBe('room-1');
    expect(renderedRoom?.dataset.threadId).toBe('Ethread123ABC456');
  });
});
