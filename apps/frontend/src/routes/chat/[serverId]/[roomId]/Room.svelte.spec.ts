import { page as browserPage } from 'vitest/browser';
import '../../../../app.css';
import type { MemberDirectoryAPI } from '@chatto/client/api/memberDirectory';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { render } from 'vitest-browser-svelte';
import { flushSync, tick } from 'svelte';
import { q, testSnippet } from '$lib/test-utils';
import FullscreenVideoOverlay from '$lib/components/chat/FullscreenVideoOverlay.svelte';
import { fullscreenVideo } from '$lib/state/globals.svelte';
import ContextMenu from '$lib/ui/ContextMenu.svelte';
import { RoomKind, RoomFormat } from '@chatto/api-types/api/v1/rooms_pb';
import { RoomWithViewerState } from '@chatto/api-types/api/v1/room_directory_pb';
import { RoomNoticeStore } from '@chatto/client/room/notice';
import { RoomThreadingMode } from '@chatto/client/util/roomThreading';
import { RealtimeProjectionUpdate } from '@chatto/client/realtime/eventBus';
import { MessagePostedEvent, UserJoinedRoomEvent } from '@chatto/api-types/realtime/v1/events_pb';
import { RealtimeEvent as PublicRealtimeEvent } from '@chatto/api-types/realtime/v1/realtime_pb';
import type { RoomTimelineAPI } from '@chatto/client/api/roomTimeline';
import { TimelineEventKind } from '@chatto/client/timeline/timelineEvents';
import { MessagesStore, RoomMembersStore } from '$lib/state/room';
import { MessageSearchState } from '$lib/state/servers/messageSearch';
import { userPreferences } from '$lib/state/userPreferences.svelte';
import { getToasts, toast } from '$lib/ui/toast';
import { createTestServerScope, type TestServerScope } from '$lib/test-utils/serverScope.svelte';
import { PendingHighlightStore } from '$lib/state/servers/pendingHighlight';
import { signal } from '@chatto/client/reactivity';
import { Timestamp } from '@bufbuild/protobuf';
import { ReadThroughTracker } from './timeline/readThroughTracker';

const mocks = vi.hoisted(() => ({
  goto: vi.fn(),
  pushState: vi.fn(),
  replaceState: vi.fn(),
  beforeNavigate: vi.fn(),
  pageUrl: new URL('https://chat.example.test/chat/-/room-1'),
  pageState: {} as App.PageState,
  markRoomAsRead: vi.fn(),
  clearUnreadMarker: vi.fn(),
  markArrivalWhileAway: vi.fn(),
  appState: { isFocused: true, isPresent: true },
  unreadMarkerEventId: null as string | null,
  projectionEventHandler: null as ((event: RealtimeProjectionUpdate) => void) | null,
  resetTypingDebounce: vi.fn(),
  timeline: {
    getRoomEvents: vi.fn(),
    getRoomEventsAround: vi.fn(),
    getMessage: vi.fn(),
    getThreadEvents: vi.fn(),
    getThreadEventsAround: vi.fn()
  },
  roomFilesRetain: vi.fn(),
  inviteesRetain: vi.fn(),
  livekitUrl: null as string | null,
  roomKind: 1,
  roomFormat: 0,
  dmParticipantIds: ['test-user', 'user-1'] as string[],
  deletedPartner: false,
  threadingMode: 3,
  canReadMessages: true as boolean | null,
  typingUserIds: [] as string[],
  canPostMessage: true,
  hasLimitedMessageAccess: false,
  canPostInThread: true,
  getAppUiState: vi.fn(),
  activeCallRoomIds: new Set<string>(),
  joinedCallRoomIds: new Set<string>(),
  roomSidebarModuleLoaded: vi.fn(),
  markOccurrenceRead: vi.fn().mockResolvedValue(undefined),
  roomMessages: vi.fn(),
  roomMembers: vi.fn(),
  restoreProjectedRoomWindow: vi.fn(),
  cancelProjectedRoomJump: vi.fn(),
  mentionRoles: {
    roles: [],
    refresh: vi.fn().mockResolvedValue(true)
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
    servers: [],
    getStore: () => server.scope.store,
    originServer: { id: 'server-1', url: 'https://chat.example.test' },
    getServer: () => ({ id: 'server-1', url: 'https://chat.example.test' })
  }
}));

vi.mock('$app/state', () => ({
  page: {
    params: { serverId: '-', roomId: 'room-1' },
    get state() {
      return mocks.pageState;
    },
    get url() {
      return mocks.pageUrl;
    }
  }
}));

vi.mock('$app/navigation', () => ({
  beforeNavigate: mocks.beforeNavigate,
  goto: mocks.goto,
  pushState: mocks.pushState,
  replaceState: mocks.replaceState
}));

vi.mock('$app/paths', async (importOriginal) => ({
  ...(await importOriginal<typeof import('$app/paths')>()),
  resolve: (path: string, params?: Record<string, string>) =>
    path
      .replace('[serverId]', params?.serverId ?? '')
      .replace('[roomId]', params?.roomId ?? '')
      .replace('[threadId]', params?.threadId ?? '')
}));

vi.mock('$lib/navigation', () => ({
  serverIdToSegment: () => '-',
  segmentToServerId: () => 'server-1'
}));

vi.mock('$lib/hooks', () => ({
  useRoomData: () => ({
    roomData: {
      room: {
        id: 'room-1',
        name: 'general',
        description: 'Room description',
        type: mocks.roomKind,
        isUniversal: false,
        format: mocks.roomFormat,
        threadingMode: mocks.threadingMode
      },
      spaceName: 'Test Space',
      canReadMessages: mocks.canReadMessages,
      canPostMessage: mocks.canPostMessage,
      hasLimitedMessageAccess: mocks.hasLimitedMessageAccess,
      canPostInThread: mocks.canPostInThread,
      canAttach: false,
      canReact: true,
      canManageOthersMessage: false,
      canEchoMessage: true,
      canManageRoom: false,
      canBanRoomMembers: false
    },
    dmData:
      mocks.roomKind === RoomKind.DM
        ? {
            participantIds: mocks.dmParticipantIds,
            participants: [
              {
                id: 'test-user',
                login: 'testuser',
                displayName: 'Test User',
                presenceStatus: 1
              },
              {
                id: 'user-1',
                login: 'userone',
                displayName: 'User One',
                deleted: mocks.deletedPartner,
                presenceStatus: 1
              }
            ].filter((participant) => mocks.dmParticipantIds.includes(participant.id)),
            currentUserId: 'test-user'
          }
        : null,
    isDM: mocks.roomKind === RoomKind.DM,
    isRoomLoading: false
  }),
  useRoomUnread: () => ({
    get unreadMarkerEventId() {
      return mocks.unreadMarkerEventId;
    },
    markAsRead: mocks.markRoomAsRead,
    markArrivalAsRead: mocks.markRoomAsRead,
    clearUnreadMarker: mocks.clearUnreadMarker,
    markArrivalWhileAway: mocks.markArrivalWhileAway
  }),
  useProjectionEvent: (handler: (event: RealtimeProjectionUpdate) => void) => {
    mocks.projectionEventHandler = handler;
  },
  // ConversationPane uses this only for thread timelines.
  useUnreadMarker: vi.fn(),
  createTypingIndicator: () => ({
    get userIds() {
      return mocks.typingUserIds;
    },
    sendTypingIndicator: vi.fn(),
    resetDebounce: mocks.resetTypingDebounce,
    removeTypingUser: vi.fn()
  })
}));

vi.mock(
  '$lib/state/servers/scope.svelte',
  async () => (await import('$lib/test-utils/serverScope.svelte')).serverScopeModule
);

let server: TestServerScope;
let highlights: PendingHighlightStore;
let recoveringSnapshot = signal(false);

vi.mock('@chatto/client/api/roomTimeline', async (importActual) => {
  const actual = await importActual<typeof import('@chatto/client/api/roomTimeline')>();
  return {
    ...actual,
    createRoomTimelineAPI: () => mocks.timeline
  };
});

vi.mock('$lib/state/activeServer.svelte', () => ({
  getActiveServer: () => 'wrong-server'
}));

vi.mock('$lib/state/globals.svelte', async (importActual) => ({
  ...(await importActual<typeof import('$lib/state/globals.svelte')>()),
  appState: mocks.appState
}));

vi.mock('$lib/state/userProfiles.svelte', () => ({
  getLiveAvatarUrl: (_userId: string, fallback: string | null) => fallback,
  getLiveAvatarUrlLarge: (_userId: string, fallback: string | null) => fallback,
  isCustomStatusActive: (status: unknown) => !!status,
  getLiveCustomStatus: (_userId: string, fallback: unknown) => fallback,
  getLiveBotOwnerUserId: (_userId: string, fallback: string | null) => fallback,
  getLiveDisplayName: (_userId: string, fallback: string) => fallback
}));

vi.mock('$lib/state/appUi.svelte', async (importActual) => {
  const actual = await importActual<typeof import('$lib/state/appUi.svelte')>();
  return {
    ...actual,
    getAppUiState: mocks.getAppUiState
  };
});

vi.mock('$lib/storage/lastRoom', () => ({
  clearLastRoom: vi.fn(),
  setLastRoom: vi.fn()
}));

vi.mock('$lib/dom/dropZone.svelte', () => ({
  dropZone: vi.fn()
}));

vi.mock('$lib/components/composer/MessageComposer.svelte', async () => {
  const { default: MessageComposerMock } =
    await import('./timeline/RoomLocalEchoMessageComposerMock.svelte');
  return { default: MessageComposerMock };
});

vi.mock('./timeline/EventList.svelte', async () => {
  const { default: EventListContractMock } =
    await import('./timeline/EventListContractMock.svelte');
  return { default: EventListContractMock };
});

vi.mock('./thread/ThreadPane.svelte', async () => {
  const { default: ThreadPaneMock } = await import('./thread/RoomThreadPaneMock.svelte');
  return { default: ThreadPaneMock };
});

vi.mock('./sidebar/RoomSidebar.svelte', async () => {
  mocks.roomSidebarModuleLoaded();
  const { default: RoomSidebarMock } =
    await import('./sidebar/RoomLocalEchoRoomSidebarMock.svelte');
  return { default: RoomSidebarMock };
});

vi.mock('./sidebar/RoomSidebarToggle.svelte', async () => {
  const { default: EmptyMock } = await import('./RoomLocalEchoEmptyMock.svelte');
  return { default: EmptyMock };
});

// The banner has its own browser tests; keep this room-layout fixture isolated
// from its Markdown renderer and editor dependencies, like the other panels.
vi.mock('./RoomNoticeBanner.svelte', async () => {
  const { default: EmptyMock } = await import('./RoomLocalEchoEmptyMock.svelte');
  return { default: EmptyMock };
});

vi.mock('$lib/dom/DropZoneOverlay.svelte', async () => {
  const { default: EmptyMock } = await import('./RoomLocalEchoEmptyMock.svelte');
  return { default: EmptyMock };
});

vi.mock('$lib/components/voice/VoiceCallPanel.svelte', async () => {
  const { default: EmptyMock } = await import('./RoomLocalEchoEmptyMock.svelte');
  return { default: EmptyMock };
});

vi.mock('$lib/ui/PageTitle.svelte', async () => {
  const { default: EmptyMock } = await import('./RoomLocalEchoEmptyMock.svelte');
  return { default: EmptyMock };
});

vi.mock('$lib/ui/PaneHeader.svelte', async () => {
  const { default: PaneHeaderMock } = await import('./RoomPaneHeaderMock.svelte');
  return { default: PaneHeaderMock };
});

import Room from './Room.svelte';
import { AppUiState } from '$lib/state/appUi.svelte';

let appUi: AppUiState;

function emptyTimelinePage() {
  return {
    events: [],
    startCursor: null,
    endCursor: null,
    hasOlder: false,
    hasNewer: false
  };
}

function roomMessageEvent(id: string) {
  return {
    id,
    createdAt: '2026-06-17T10:47:00Z',
    actorId: 'test-user',
    actor: null,
    event: {
      kind: TimelineEventKind.MessagePosted,
      roomId: 'room-1',
      body: id,
      attachments: [],
      linkPreview: null,
      reactions: [],
      updatedAt: null,
      inReplyTo: null,
      threadRootEventId: null,
      echoOfEventId: null,
      echoFromThreadRootEventId: null,
      channelEchoEventId: null,
      replyCount: 0,
      lastReplyAt: null,
      threadParticipants: [],
      viewerIsFollowingThread: true
    }
  };
}

function stubMatchMedia(matches: boolean): (nextMatches: boolean) => void {
  const listeners = new Set<(event: MediaQueryListEvent) => void>();
  const mediaQueryList = {
    matches,
    media: '(min-width: 1024px)',
    onchange: null,
    addEventListener: (type: string, listener: EventListenerOrEventListenerObject) => {
      if (type !== 'change' || typeof listener !== 'function') return;
      listeners.add(listener as (event: MediaQueryListEvent) => void);
    },
    removeEventListener: (type: string, listener: EventListenerOrEventListenerObject) => {
      if (type !== 'change' || typeof listener !== 'function') return;
      listeners.delete(listener as (event: MediaQueryListEvent) => void);
    },
    addListener: (listener: (event: MediaQueryListEvent) => void) => listeners.add(listener),
    removeListener: (listener: (event: MediaQueryListEvent) => void) => listeners.delete(listener),
    dispatchEvent: vi.fn(() => true)
  };
  vi.stubGlobal(
    'matchMedia',
    vi.fn(() => mediaQueryList)
  );
  return (nextMatches: boolean) => {
    mediaQueryList.matches = nextMatches;
    const event = new Event('change') as MediaQueryListEvent;
    Object.defineProperties(event, {
      matches: { value: nextMatches },
      media: { value: mediaQueryList.media }
    });
    for (const listener of listeners) listener(event);
  };
}

async function waitForElement<T extends Element>(
  container: HTMLElement,
  selector: string
): Promise<T> {
  let element: T | null = null;
  await vi.waitFor(() => {
    element = container.querySelector<T>(selector);
    expect(element).not.toBeNull();
  });
  return element!;
}

beforeEach(() => {
  vi.clearAllMocks();
  mocks.pageUrl = new URL('https://chat.example.test/chat/-/room-1');
  localStorage.clear();
  userPreferences.threadPanePresentation = 'overlay';
  sessionStorage.clear();
  mocks.timeline.getRoomEvents.mockResolvedValue(emptyTimelinePage());
  mocks.timeline.getRoomEventsAround.mockResolvedValue(emptyTimelinePage());
  mocks.timeline.getMessage.mockResolvedValue(null);
  mocks.timeline.getThreadEvents.mockResolvedValue(emptyTimelinePage());
  mocks.timeline.getThreadEventsAround.mockResolvedValue(emptyTimelinePage());
  mocks.projectionEventHandler = null;
  mocks.inviteesRetain.mockReset().mockReturnValue(vi.fn());
  mocks.roomFilesRetain.mockReset();
  mocks.roomFilesRetain.mockReturnValue(vi.fn());
  // Like the server store, create one timeline per room.
  const messagesByRoom: Record<string, MessagesStore> = Object.create(null);
  mocks.roomMessages.mockImplementation(
    (roomId: string) =>
      (messagesByRoom[roomId] ??= new MessagesStore(
        {} as never,
        () => 'test-user',
        { roomId },
        mocks.timeline
      ))
  );
  mocks.livekitUrl = null;
  highlights = new PendingHighlightStore();
  recoveringSnapshot = signal(false);
  server = createTestServerScope({
    viewer: { id: 'test-user', login: 'testuser' },
    serverInfo: {
      get livekitUrl() {
        return mocks.livekitUrl;
      },
      videoProcessingEnabled: false,
      maxUploadSize: 25 * 1024 * 1024,
      maxVideoUploadSize: 25 * 1024 * 1024
    },
    store: {
      realtimeSync: {
        get isRecoveringSnapshot() {
          return recoveringSnapshot.get();
        }
      },
      messageSearch: {
        availability: {
          showSearchControls: true,
          statusLoading: false,
          statusError: false,
          statusLoaded: true,
          status: { state: MessageSearchState.READY },
          ensureStatus: vi.fn()
        }
      },
      pendingHighlights: highlights,
      navigation: { rooms: [], currentUserId: null },
      notifications: {
        markOccurrenceRead: mocks.markOccurrenceRead
      },
      activeCallRooms: {
        getParticipants: () => [],
        has: vi.fn((roomId: string) => mocks.activeCallRoomIds.has(roomId))
      },
      voiceCall: {
        permissionsFor: () => ({ join: true }),
        isInCall: vi.fn((roomId: string) => mocks.joinedCallRoomIds.has(roomId))
      },
      mentionRoles: mocks.mentionRoles,
      rooms: {
        messages: mocks.roomMessages,
        members: mocks.roomMembers,
        pendingInvitees: () => ({ retain: mocks.inviteesRetain, filtered: () => [] }),
        files: () => ({ retain: mocks.roomFilesRetain }),
        pins: () => ({ retain: () => () => {}, markSeen: () => {}, hasUnseen: false })
      },
      roomSearch: () => ({}),
      restoreProjectedRoomWindow: mocks.restoreProjectedRoomWindow,
      cancelProjectedRoomJump: mocks.cancelProjectedRoomJump
    }
  });
  mocks.roomKind = RoomKind.CHANNEL;
  mocks.roomFormat = RoomFormat.CHAT;
  const membersByRoom: Record<string, RoomMembersStore> = Object.create(null);
  mocks.roomMembers.mockImplementation((roomId: string) => {
    let store = membersByRoom[roomId];
    if (!store) {
      store = new RoomMembersStore(roomId);
      membersByRoom[roomId] = store;
    }
    return store;
  });
  mocks.dmParticipantIds = ['test-user', 'user-1'];
  mocks.deletedPartner = false;
  mocks.threadingMode = RoomThreadingMode.ENABLED;
  mocks.canReadMessages = true;
  mocks.typingUserIds = [];
  mocks.canPostMessage = true;
  mocks.hasLimitedMessageAccess = false;
  mocks.canPostInThread = true;
  mocks.unreadMarkerEventId = null;
  mocks.clearUnreadMarker.mockClear();
  mocks.markRoomAsRead.mockClear();
  mocks.markArrivalWhileAway.mockClear();
  mocks.appState.isPresent = true;
  toast.clear();
  mocks.markOccurrenceRead.mockReset();
  mocks.markOccurrenceRead.mockResolvedValue(undefined);
  appUi = new AppUiState();
  appUi.setActiveRoomScope('server-1', 'room-1');
  mocks.getAppUiState.mockReturnValue(appUi);
  mocks.activeCallRoomIds.clear();
  mocks.joinedCallRoomIds.clear();
  stubMatchMedia(true);
});

afterEach(async () => {
  // Default Members can start an import that outlives a membership-only assertion.
  // Finish it before the next test clears and checks the module-load spies.
  await vi.dynamicImportSettled();
  fullscreenVideo.close();
  vi.restoreAllMocks();
});

describe('Room interaction bundles', () => {
  it.each([
    [RoomKind.DM, true, ['test-user', 'user-1'], true],
    [RoomKind.DM, false, ['test-user', 'user-1'], false],
    [RoomKind.CHANNEL, true, ['test-user', 'user-1'], false],
    [RoomKind.DM, true, ['test-user'], false],
    [RoomKind.DM, true, ['test-user', 'unresolved'], false]
  ])(
    'shows deleted-partner state only in a deleted-user DM (%s, %s)',
    async (kind, deleted, participants, visible) => {
      mocks.roomKind = kind;
      mocks.deletedPartner = deleted;
      mocks.dmParticipantIds = participants;
      const view = await render(Room, { props: { roomId: 'room-1' } });
      await expect
        .element(view.getByTestId('event-list-show-tombstones'))
        .toMatchTextContent(String(visible));
      const notice = view.getByText('The other user has been deleted.', { exact: true });
      if (visible) await expect.element(notice).toBeVisible();
      else await expect.element(notice).not.toBeInTheDocument();
    }
  );

  it('leaves channel membership loading to navigation', async () => {
    const ensureLoaded = vi
      .spyOn(RoomMembersStore.prototype, 'ensureLoaded')
      .mockImplementation(() => {});

    await render(Room, { props: { roomId: 'room-1' } });

    await tick();
    expect(ensureLoaded).not.toHaveBeenCalled();
  });

  it.each(['pending', 'failed'])(
    'leaves recovery of a %s member load to the client',
    async (state) => {
      vi.spyOn(console, 'error').mockImplementation(() => {});
      let reads = 0;
      const api = {
        listRoomMembers: vi.fn(() =>
          state === 'failed' && ++reads === 1
            ? Promise.reject(new Error('offline'))
            : new Promise<never>(() => {})
        ),
        listOnlineRoomMembers: vi.fn(() => new Promise<never>(() => {}))
      };
      const store = new RoomMembersStore('room-1', api as unknown as MemberDirectoryAPI);
      mocks.roomMembers.mockReturnValue(store);

      store.ensureLoaded();
      await render(Room, { props: { roomId: 'room-1' } });
      await vi.waitFor(() => expect(api.listRoomMembers).toHaveBeenCalledOnce());
      if (state === 'failed')
        await vi.waitFor(() => expect(store.loadError).toMatchObject({ message: 'offline' }));

      store.resetProjectionState();
      await tick();
      expect(api.listRoomMembers).toHaveBeenCalledOnce();
      void store.refresh({ minimumCursor: 'recovered' });
      await vi.waitFor(() => expect(api.listRoomMembers).toHaveBeenCalledTimes(2));
    }
  );

  it('leaves membership event handling to the session store without a component reload', async () => {
    vi.spyOn(RoomMembersStore.prototype, 'ensureLoaded').mockImplementation(() => {});
    const refresh = vi.spyOn(RoomMembersStore.prototype, 'refresh').mockResolvedValue();
    await render(Room, { props: { roomId: 'room-1' } });
    await tick();

    mocks.projectionEventHandler?.(
      new RealtimeProjectionUpdate({
        event: new PublicRealtimeEvent({
          event: {
            case: 'userJoinedRoom',
            value: new UserJoinedRoomEvent({ roomId: 'room-1' })
          }
        })
      })
    );

    expect(refresh).not.toHaveBeenCalled();
  });

  it('restores rooms on entry and cancels on departure without loading the hidden room', async () => {
    const rendered = await render(Room, { props: { roomId: 'room-1' } });

    await vi.waitFor(() => expect(mocks.restoreProjectedRoomWindow).toHaveBeenCalledOnce());

    await rendered.rerender({ roomId: 'room-2' });
    expect(mocks.restoreProjectedRoomWindow).toHaveBeenCalledTimes(2);
    expect(mocks.restoreProjectedRoomWindow).toHaveBeenLastCalledWith('room-2');
    expect(mocks.cancelProjectedRoomJump).toHaveBeenCalledExactlyOnceWith('room-1');

    await rendered.unmount();
    expect(mocks.restoreProjectedRoomWindow).toHaveBeenCalledTimes(2);
    expect(mocks.cancelProjectedRoomJump).toHaveBeenLastCalledWith('room-2');

    await render(Room, { props: { roomId: 'room-1' } });
    await vi.waitFor(() => expect(mocks.restoreProjectedRoomWindow).toHaveBeenCalledTimes(3));
  });

  it('does not mount a thread or load the closed sidebar on a room route', async () => {
    appUi.closeDesktopRoomSidebarPanel();
    const { container } = await render(Room, { props: { roomId: 'room-1' } });

    await tick();
    await Promise.resolve();

    expect(container.querySelector('[data-testid="thread-pane-root-id"]')).toBeNull();
    expect(mocks.roomSidebarModuleLoaded).not.toHaveBeenCalled();
  });

  it('explains when the viewer cannot read messages and keeps the composer available', async () => {
    mocks.canReadMessages = false;

    const { container } = await render(Room, { props: { roomId: 'room-1' } });

    await expect
      .element(container)
      .toMatchTextContent('You do not have permission to read messages in this room.');
    await expect.element(q(container, '[data-testid="room-event-ids"]')).not.toBeInTheDocument();
    await expect.element(q(container, '[data-testid="emit-returned-post"]')).toBeInTheDocument();
    expect(mocks.restoreProjectedRoomWindow).not.toHaveBeenCalled();
  });

  it('shows typing users on the composer only when the viewer can read messages', async () => {
    mocks.typingUserIds = ['user-1'];

    const readable = await render(Room, { props: { roomId: 'room-1' } });
    await expect
      .element(q(readable.container, '[data-testid="typing-indicator"]'))
      .toBeInTheDocument();
    await readable.unmount();

    mocks.canReadMessages = false;
    const unreadable = await render(Room, { props: { roomId: 'room-1' } });
    await expect
      .element(unreadable.container)
      .toMatchTextContent('You do not have permission to read messages in this room.');
    expect(q(unreadable.container, '[data-testid="typing-indicator"]')).toBeNull();
    expect(q(unreadable.container, '[role="status"][aria-live="polite"]')).toBeNull();
  });

  it('shows the limited-access timeline without a conversation start marker', async () => {
    mocks.hasLimitedMessageAccess = true;
    mocks.timeline.getRoomEvents.mockResolvedValue(emptyTimelinePage());

    const { container } = await render(Room, { props: { roomId: 'room-1' } });

    await vi.waitFor(() =>
      expect(q(container, '[data-testid="event-list-empty-message"]')).toMatchTextContent(
        'No conversations you can read yet.'
      )
    );
    expect(q(container, '[data-testid="event-list-start-marker"]')).toMatchTextContent('false');
  });

  it('forwards the unread marker and clears it at the bottom of the timeline', async () => {
    mocks.unreadMarkerEventId = 'room-unread';

    const { container } = await render(Room, { props: { roomId: 'room-1' } });

    await expect
      .element(q(container, '[data-testid="event-list-unread-after"]'))
      .toMatchTextContent('room-unread');
    (q(container, '[data-testid="event-list-reached-bottom"]') as HTMLButtonElement).click();
    expect(mocks.clearUnreadMarker).toHaveBeenCalledOnce();
  });

  it('renders messages when an older server does not report the read permission', async () => {
    mocks.canReadMessages = null;

    const { container } = await render(Room, { props: { roomId: 'room-1' } });

    await expect.element(q(container, '[data-testid="room-event-ids"]')).toBeInTheDocument();
  });

  it('mounts a direct-entry thread without an intermediate chunk loading screen', async () => {
    appUi.closeDesktopRoomSidebarPanel();
    const { container } = await render(Room, {
      props: { roomId: 'room-1', threadId: 'thread-root' }
    });

    expect(q(container, '[data-testid="thread-pane-root-id"]')).toMatchTextContent('thread-root');
    expect(mocks.roomSidebarModuleLoaded).not.toHaveBeenCalled();
  });

  it('does not refresh the server role catalogue when returning to a room', async () => {
    const first = await render(Room, { props: { roomId: 'room-1' } });
    await tick();
    await first.unmount();
    await render(Room, { props: { roomId: 'room-1' } });
    await tick();
    expect(mocks.mentionRoles.refresh).not.toHaveBeenCalled();
  });

  it('loads the room sidebar when a desktop panel is active', async () => {
    appUi.openDesktopRoomSidebarPanel('files');

    const { container } = await render(Room, { props: { roomId: 'room-1' } });

    await expect
      .element(q(container, '[data-testid="room-sidebar-desktop-pane"]'))
      .toBeInTheDocument();
  });

  it('opens the sidebar by default in a desktop channel and allows closing it', async () => {
    const { container } = await render(Room, { props: { roomId: 'room-1' } });
    await expect
      .element(q(container, '[data-testid="room-sidebar-desktop-pane"]'))
      .toBeInTheDocument();
    const close = await waitForElement<HTMLButtonElement>(
      container,
      '[data-testid="close-room-sidebar"]'
    );
    close.click();
    await expect
      .element(q(container, '[data-testid="room-sidebar-desktop-pane"]'))
      .not.toBeInTheDocument();
  });

  it('loads the desktop room sidebar for a transient profile view', async () => {
    appUi.openRoomSidebarProfile('user-1');
    expect(appUi.activeRoomSidebarProfileUserId).toBe('user-1');

    const { container } = await render(Room, { props: { roomId: 'room-1' } });

    await expect
      .element(q(container, '[data-testid="room-sidebar-desktop-pane"]'))
      .toBeInTheDocument();
  });

  it('opens a desktop DM profile by default and remembers closing it', async () => {
    mocks.roomKind = RoomKind.DM;
    const { container } = await render(Room, { props: { roomId: 'room-1' } });
    const close = await waitForElement<HTMLButtonElement>(
      container,
      '[data-testid="close-room-sidebar"]'
    );
    expect(appUi.desktopRoomSidebarProfileUserId('user-1')).toBe('user-1');
    close.click();
    await tick();
    await expect
      .element(q(container, '[data-testid="room-sidebar-desktop-pane"]'))
      .not.toBeInTheDocument();
    const restored = new AppUiState();
    restored.setActiveRoomScope('server-1', 'room-1');
    expect(restored.desktopRoomSidebarProfileUserId('user-1')).toBeNull();
  });

  it('hides the desktop sidebar when closing a Members profile', async () => {
    appUi.openMemberProfile('user-1', 'desktop');
    const { container } = await render(Room, { props: { roomId: 'room-1' } });
    const close = await waitForElement<HTMLButtonElement>(
      container,
      '[data-testid="close-room-sidebar"]'
    );
    close.click();
    await tick();
    expect(appUi.activeRoomSidebarProfileUserId).toBeNull();
    expect(appUi.activeDesktopRoomSidebarPanel).toBeNull();
    expect(mocks.goto).not.toHaveBeenCalled();
    await expect
      .element(q(container, '[data-testid="room-sidebar-desktop-pane"]'))
      .not.toBeInTheDocument();
  });

  it('hides the mobile sidebar when dismissing a Members profile', async () => {
    stubMatchMedia(false);
    appUi.openMemberProfile('user-1', 'mobile');
    const { container } = await render(Room, { props: { roomId: 'room-1' } });
    await waitForElement(container, '[data-testid="room-sidebar-mobile-pane"]');
    window.dispatchEvent(new KeyboardEvent('keydown', { key: 'Escape', bubbles: true }));
    await tick();
    expect(appUi.activeRoomSidebarProfileUserId).toBeNull();
    expect(appUi.mobileRoomSidebarPanel).toBeNull();
    expect(mocks.goto).not.toHaveBeenCalled();
    await expect
      .element(q(container, '[data-testid="room-sidebar-mobile-pane"]'))
      .not.toBeInTheDocument();
  });

  it('does not move a default DM profile into the mobile overlay', async () => {
    mocks.roomKind = RoomKind.DM;
    const resize = stubMatchMedia(false);
    const { container } = await render(Room, { props: { roomId: 'room-1' } });
    await tick();
    await expect
      .element(q(container, '[data-testid="room-sidebar-mobile-pane"]'))
      .not.toBeInTheDocument();
    resize(true);
    await waitForElement(container, '[data-testid="room-sidebar-desktop-pane"]');
    await expect
      .element(q(container, '[data-testid="room-sidebar-desktop-pane"]'))
      .toBeInTheDocument();
    resize(false);
    await tick();
    await expect
      .element(q(container, '[data-testid="room-sidebar-mobile-pane"]'))
      .not.toBeInTheDocument();
  });

  it('shows the selected extras panel instead of the default DM profile', async () => {
    mocks.roomKind = RoomKind.DM;
    appUi.openDesktopRoomSidebarPanel('files');
    const { container } = await render(Room, { props: { roomId: 'room-1' } });
    await expect
      .element(q(container, '[data-testid="room-sidebar-desktop-pane"]'))
      .toBeInTheDocument();
    expect(appUi.desktopRoomSidebarProfileUserId('user-1')).toBeNull();
    expect(appUi.activeDesktopRoomSidebarPanel).toBe('files');
  });

  it('opens the other direct-message participant information from the header', async () => {
    mocks.roomKind = RoomKind.DM;
    const { container } = await render(Room, { props: { roomId: 'room-1' } });

    const profileButton = await waitForElement<HTMLButtonElement>(
      container,
      'button[aria-label="Profile"]'
    );
    profileButton.click();

    expect(appUi.activeRoomSidebarProfileUserId).toBe('user-1');
  });

  it('opens the current user profile from a self-DM header', async () => {
    mocks.roomKind = RoomKind.DM;
    mocks.dmParticipantIds = ['test-user'];
    const { container } = await render(Room, { props: { roomId: 'room-1' } });

    const profileButton = await waitForElement<HTMLButtonElement>(
      container,
      'button[aria-label="Profile"]'
    );
    profileButton.click();

    expect(appUi.activeRoomSidebarProfileUserId).toBe('test-user');
  });

  it('keeps a thread pane open beside a desktop profile view', async () => {
    appUi.openRoomSidebarProfile('user-1');

    const { container } = await render(Room, {
      props: { roomId: 'room-1', threadId: 'thread-root' }
    });

    await expect
      .element(q(container, '[data-testid="thread-pane-root-id"]'))
      .toMatchTextContent('thread-root');
    await expect
      .element(q(container, '[data-testid="room-sidebar-desktop-pane"]'))
      .toBeInTheDocument();
  });

  it('opens the desktop room search sidebar with Cmd+/', async () => {
    const { container } = await render(Room, { props: { roomId: 'room-1' } });
    const event = new KeyboardEvent('keydown', {
      key: '/',
      metaKey: true,
      bubbles: true,
      cancelable: true
    });

    window.dispatchEvent(event);

    expect(event.defaultPrevented).toBe(true);
    expect(appUi.activeDesktopRoomSidebarPanel).toBe('search');
    expect(
      await waitForElement(container, '[data-testid="room-sidebar-desktop-pane"]')
    ).toBeTruthy();
  });

  it('opens the mobile room search sidebar with Ctrl+/', async () => {
    stubMatchMedia(false);
    const { container } = await render(Room, { props: { roomId: 'room-1' } });
    const event = new KeyboardEvent('keydown', {
      key: '/',
      ctrlKey: true,
      bubbles: true,
      cancelable: true
    });

    window.dispatchEvent(event);

    expect(event.defaultPrevented).toBe(true);
    expect(appUi.mobileRoomSidebarPanel).toBe('search');
    expect(
      await waitForElement(container, '[data-testid="room-sidebar-mobile-pane"]')
    ).toBeTruthy();
  });

  it('closes a mobile profile with Escape and restores its room-extras panel', async () => {
    stubMatchMedia(false);
    appUi.openMobileRoomSidebarPanel('files');
    appUi.openRoomSidebarProfile('user-1');
    const { container } = await render(Room, { props: { roomId: 'room-1' } });

    await expect
      .element(q(container, '[data-testid="room-sidebar-mobile-pane"]'))
      .toBeInTheDocument();

    window.dispatchEvent(new KeyboardEvent('keydown', { key: 'Escape', bubbles: true }));
    await tick();

    expect(appUi.activeRoomSidebarProfileUserId).toBe(null);
    expect(appUi.mobileRoomSidebarPanel).toBe('files');
    await expect
      .element(q(container, '[data-testid="room-sidebar-mobile-pane"]'))
      .toBeInTheDocument();
  });

  it('keeps an open profile visible while the viewport crosses the layout breakpoint', async () => {
    const setMatchMedia = stubMatchMedia(true);
    appUi.openRoomSidebarProfile('user-1');
    const { container } = await render(Room, { props: { roomId: 'room-1' } });

    await expect
      .element(q(container, '[data-testid="room-sidebar-desktop-pane"]'))
      .toBeInTheDocument();

    setMatchMedia(false);
    await tick();
    expect(appUi.activeRoomSidebarProfileUserId).toBe('user-1');
    await expect
      .element(q(container, '[data-testid="room-sidebar-mobile-pane"]'))
      .toBeInTheDocument();
    await expect
      .element(q(container, '[data-testid="room-sidebar-desktop-pane"]'))
      .not.toBeInTheDocument();

    setMatchMedia(true);
    await tick();
    await expect
      .element(q(container, '[data-testid="room-sidebar-desktop-pane"]'))
      .toBeInTheDocument();
    await expect
      .element(q(container, '[data-testid="room-sidebar-mobile-pane"]'))
      .not.toBeInTheDocument();
  });

  it('keeps the room interactive while a mobile panel is hidden by the desktop layout', async () => {
    const setMatchMedia = stubMatchMedia(false);
    appUi.openMobileRoomSidebarPanel('files');
    const { container } = await render(Room, { props: { roomId: 'room-1' } });
    const roomMainPane = q(container, '[data-testid="room-main-pane"]')!;

    await waitForElement(container, '[data-testid="room-sidebar-mobile-pane"]');
    expect(roomMainPane.hasAttribute('inert')).toBe(true);

    setMatchMedia(true);
    await tick();
    expect(roomMainPane.hasAttribute('inert')).toBe(false);
    await expect
      .element(q(container, '[data-testid="room-sidebar-mobile-pane"]'))
      .not.toBeInTheDocument();
    document.body.dispatchEvent(new PointerEvent('pointerdown', { bubbles: true, button: 0 }));
    expect(appUi.mobileRoomSidebarPanel).toBe('files');

    setMatchMedia(false);
    await tick();
    expect(roomMainPane.hasAttribute('inert')).toBe(true);
    await waitForElement(container, '[data-testid="room-sidebar-mobile-pane"]');
  });
});

describe('Room local message echo', () => {
  it('retains notices without requesting the member directory while Members is closed', async () => {
    const loadMembers = vi.fn();
    const release = vi.fn();
    server.scope.store.loadRoomMembers = loadMembers;
    server.scope.store.projection.rooms.set(
      'room-1',
      new RoomWithViewerState({ viewerState: { isMember: true } })
    );
    const notice = new RoomNoticeStore(server.scope.connection, 'room-1');
    const retain = vi.spyOn(notice, 'retain').mockReturnValue(release);
    server.scope.store.rooms.notice = () => notice;
    appUi.closeDesktopRoomSidebarPanel();
    const view = await render(Room, { props: { roomId: 'room-1' } });
    await tick();
    expect(retain).toHaveBeenCalledOnce();
    expect(loadMembers).not.toHaveBeenCalled();
    expect(mocks.inviteesRetain).not.toHaveBeenCalled();
    await view.unmount();
    expect(release).toHaveBeenCalledOnce();
  });
  it.each(['system', 'test-user'])(
    'marks a visible arrival by %s read through its event ID',
    async (actorId) => {
      await render(Room, { props: { roomId: 'room-1' } });
      await tick();

      mocks.projectionEventHandler?.(
        new RealtimeProjectionUpdate({
          event: new PublicRealtimeEvent({
            id: 'message-event-id',
            actorId,
            event: {
              case: 'messagePosted',
              value: new MessagePostedEvent({ roomId: 'room-1' })
            }
          })
        })
      );

      expect(mocks.markRoomAsRead).toHaveBeenCalledWith('room-1', 'message-event-id');
    }
  );

  it.each(['user-1', 'test-user'])(
    'leaves an arrival by %s unread while viewing older history',
    async (actorId) => {
      const { container } = await render(Room, { props: { roomId: 'room-1' } });
      await tick();
      (q(container, '[data-testid="report-history-position"]') as HTMLButtonElement).click();
      await tick();

      mocks.projectionEventHandler?.(
        new RealtimeProjectionUpdate({
          event: new PublicRealtimeEvent({
            id: 'newer-event-id',
            actorId,
            event: {
              case: 'messagePosted',
              value: new MessagePostedEvent({ roomId: 'room-1' })
            }
          })
        })
      );

      expect(mocks.markRoomAsRead).not.toHaveBeenCalled();
      expect(mocks.markArrivalWhileAway).not.toHaveBeenCalled();
    }
  );

  it('places the unread separator for a message that arrives while the viewer is away', async () => {
    mocks.appState.isPresent = false;
    await render(Room, { props: { roomId: 'room-1' } });
    await tick();

    mocks.projectionEventHandler?.(
      new RealtimeProjectionUpdate({
        event: new PublicRealtimeEvent({
          id: 'away-event-id',
          actorId: 'user-1',
          event: {
            case: 'messagePosted',
            value: new MessagePostedEvent({ roomId: 'room-1' })
          }
        })
      })
    );

    expect(mocks.markArrivalWhileAway).toHaveBeenCalledWith('away-event-id');
    expect(mocks.markRoomAsRead).not.toHaveBeenCalled();
  });

  it('does not place the unread separator for the viewer own message while away', async () => {
    const noteArrival = vi.spyOn(ReadThroughTracker.prototype, 'noteUnreadArrival');
    mocks.appState.isPresent = false;
    await render(Room, { props: { roomId: 'room-1' } });
    await tick();

    mocks.projectionEventHandler?.(
      new RealtimeProjectionUpdate({
        event: new PublicRealtimeEvent({
          id: 'own-event-id',
          actorId: 'test-user',
          createdAt: Timestamp.fromDate(new Date('2026-10-08T10:00:00Z')),
          event: {
            case: 'messagePosted',
            value: new MessagePostedEvent({ roomId: 'room-1' })
          }
        })
      })
    );

    expect(mocks.markArrivalWhileAway).not.toHaveBeenCalled();
    expect(mocks.markRoomAsRead).not.toHaveBeenCalled();
    expect(noteArrival).toHaveBeenCalledWith(Date.parse('2026-10-08T10:00:00Z'));
    noteArrival.mockRestore();
  });

  it('does not place the room unread separator for a thread reply while away', async () => {
    mocks.appState.isPresent = false;
    await render(Room, { props: { roomId: 'room-1' } });
    await tick();

    mocks.projectionEventHandler?.(
      new RealtimeProjectionUpdate({
        event: new PublicRealtimeEvent({
          id: 'reply-event-id',
          actorId: 'user-1',
          event: {
            case: 'messagePosted',
            value: new MessagePostedEvent({ roomId: 'room-1', threadRootEventId: 'root-1' })
          }
        })
      })
    );

    expect(mocks.markArrivalWhileAway).not.toHaveBeenCalled();
  });

  it('does not place the unread separator for a message in another room', async () => {
    mocks.appState.isPresent = false;
    await render(Room, { props: { roomId: 'room-1' } });
    await tick();

    mocks.projectionEventHandler?.(
      new RealtimeProjectionUpdate({
        event: new PublicRealtimeEvent({
          id: 'other-room-event-id',
          actorId: 'user-1',
          event: {
            case: 'messagePosted',
            value: new MessagePostedEvent({ roomId: 'room-2' })
          }
        })
      })
    );

    expect(mocks.markArrivalWhileAway).not.toHaveBeenCalled();
  });

  it('opens and highlights the explicit message from a nested thread route', async () => {
    const { container } = await render(Room, {
      props: {
        roomId: 'room-1',
        threadId: 'thread-root',
        routeMessageId: 'thread-message'
      }
    });

    expect(
      (await waitForElement(container, '[data-testid="thread-pane-root-id"]')).textContent
    ).toBe('thread-root');
    expect(
      (await waitForElement(container, '[data-testid="thread-pane-highlight-id"]')).textContent
    ).toBe('thread-message');
    expect(highlights.peek('room-1', 'thread-root')?.eventId).toBe('thread-message');
  });

  it('activates a new nested thread target without repeating a completed route', async () => {
    const rendered = await render(Room, {
      props: {
        roomId: 'room-1',
        threadId: 'thread-root',
        routeMessageId: 'thread-message-1'
      }
    });
    const output = await waitForElement<HTMLElement>(
      rendered.container,
      '[data-testid="thread-pane-highlight-id"]'
    );
    await expect.element(output).toMatchTextContent('thread-message-1');
    highlights.complete(highlights.current!);
    await expect.element(output).toMatchTextContent(/^$/);

    await rendered.rerender({ routeMessageId: 'thread-message-2' });

    await expect.element(output).toMatchTextContent('thread-message-2');
    expect(highlights.current?.eventId).toBe('thread-message-2');
  });

  describe('?highlight= permalinks', () => {
    afterEach(() => {
      mocks.pageUrl = new URL('https://chat.example.test/chat/-/room-1');
      mocks.pageState = {};
      mocks.replaceState.mockReset();
    });

    it('highlights the target when the router rejects the early URL update', async () => {
      // A cold load runs this before SvelteKit's router starts.
      mocks.pageUrl = new URL('https://chat.example.test/chat/-/room-1?highlight=msg-linked');
      mocks.replaceState.mockRejectedValueOnce(new Error('Router is not initialized'));
      const warn = vi.spyOn(console, 'warn').mockImplementation(() => {});

      try {
        const { container } = await render(Room, { props: { roomId: 'room-1' } });

        await expect
          .element(q(container, '[data-testid="pending-highlight-id"]'))
          .toMatchTextContent('msg-linked');
        await vi.waitFor(() => {
          expect(warn).toHaveBeenCalledWith('Failed to remove the highlight parameter');
        });
      } finally {
        warn.mockRestore();
      }
    });

    it('highlights once and removes the parameter without dropping page state', async () => {
      mocks.pageUrl = new URL('https://chat.example.test/chat/-/room-1?highlight=msg-linked');
      const openModalState = { modal: { type: 'image-viewer' } } as unknown as App.PageState;
      mocks.pageState = openModalState;

      const { container } = await render(Room, { props: { roomId: 'room-1' } });

      await expect
        .element(q(container, '[data-testid="pending-highlight-id"]'))
        .toMatchTextContent('msg-linked');
      await vi.waitFor(() => {
        expect(mocks.replaceState).toHaveBeenCalledWith('/chat/-/room-1', openModalState);
      });
      expect(mocks.replaceState).toHaveBeenCalledOnce();
      expect(mocks.timeline.getRoomEventsAround).toHaveBeenCalledOnce();
    });
  });

  it('offers the latest thread only while the room timeline is current', async () => {
    const thread = (id: string) => {
      const event = roomMessageEvent(id);
      return {
        ...event,
        createdAt: new Date().toISOString(),
        event: { ...event.event, threadExists: true }
      };
    };
    mocks.timeline.getRoomEvents.mockResolvedValue({
      ...emptyTimelinePage(),
      events: [thread('latest-thread')]
    });
    mocks.timeline.getRoomEventsAround.mockResolvedValue({
      events: [thread('historical-thread')],
      startCursor: 'tl:historical',
      endCursor: 'tl:historical',
      hasOlder: true,
      hasNewer: true
    });
    const { container } = await render(Room, { props: { roomId: 'room-1' } });
    const messages = mocks.roomMessages('room-1') as MessagesStore;
    await vi.waitFor(() => expect(messages.isCurrent).toBe(true));

    const checkCandidate = () =>
      (q(container, '[data-testid="check-thread-candidate"]') as HTMLButtonElement).click();
    const candidate = () => q(container, '[data-testid="thread-candidate-id"]');
    checkCandidate();
    await expect.element(candidate()).toMatchTextContent('latest-thread');

    await messages.jumpToMessage('historical-thread');
    expect(messages.isCurrent).toBe(false);
    expect(messages.rootEvents.at(-1)?.id).toBe('historical-thread');
    checkCandidate();
    await expect.element(candidate()).toHaveTextContent('');

    await messages.jumpToLatest();
    expect(messages.isCurrent).toBe(true);
    checkCandidate();
    await expect.element(candidate()).toMatchTextContent('latest-thread');
  });

  it('keeps root message-link highlights pending until the jump completes', async () => {
    highlights.set('room-1', null, 'msg-linked', 'notification-linked');
    mocks.timeline.getRoomEventsAround.mockResolvedValue({
      events: [roomMessageEvent('msg-before'), roomMessageEvent('msg-linked')],
      startCursor: 'tl:before',
      endCursor: 'tl:linked',
      hasOlder: true,
      hasNewer: true
    });

    const { container } = await render(Room, { props: { roomId: 'room-1' } });

    await vi.waitFor(() => {
      expect(mocks.timeline.getRoomEventsAround).toHaveBeenCalledWith({
        roomId: 'room-1',
        eventId: 'msg-linked',
        limit: 50
      });
    });
    await expect
      .element(q(container, '[data-testid="pending-highlight-id"]'))
      .toMatchTextContent('msg-linked');
    await expect
      .element(q(container, '[data-testid="room-event-ids"]'))
      .toMatchTextContent('msg-before,msg-linked');
    expect(mocks.markOccurrenceRead).not.toHaveBeenCalled();

    (q(container, '[data-testid="complete-highlight"]') as HTMLButtonElement).click();

    await expect
      .element(q(container, '[data-testid="pending-highlight-id"]'))
      .toHaveTextContent('');
    await vi.waitFor(() => {
      expect(mocks.markOccurrenceRead).toHaveBeenCalledWith('notification-linked');
    });
  });

  it('lets a reply quote replace a pending notification highlight without reading it', async () => {
    highlights.set('room-1', null, 'msg-linked', 'notification-linked');
    mocks.timeline.getRoomEventsAround.mockResolvedValue({
      events: [roomMessageEvent('msg-linked'), roomMessageEvent('msg-quoted')],
      startCursor: 'tl:linked',
      endCursor: 'tl:quoted',
      hasOlder: true,
      hasNewer: true
    });
    const { container } = await render(Room, { props: { roomId: 'room-1' } });
    await expect.element(q(container, '[data-testid="complete-highlight"]')).toBeEnabled();

    (q(container, '[data-testid="reply-quote-jump"]') as HTMLButtonElement).click();

    await expect
      .element(q(container, '[data-testid="pending-highlight-id"]'))
      .toMatchTextContent(/^$/);
    await expect
      .element(q(container, '[data-testid="scroll-target-id"]'))
      .toMatchTextContent('msg-quoted');
    expect(highlights.current).toBeNull();
    expect(mocks.markOccurrenceRead).not.toHaveBeenCalled();

    (q(container, '[data-testid="complete-scroll"]') as HTMLButtonElement).click();
    await expect.element(q(container, '[data-testid="scroll-target-id"]')).toMatchTextContent(/^$/);
    expect(mocks.markOccurrenceRead).not.toHaveBeenCalled();
    expect(getToasts()).toHaveLength(0);
  });

  it('lets jump to present cancel a pending notification highlight without reading it', async () => {
    highlights.set('room-1', null, 'msg-linked', 'notification-linked');
    mocks.timeline.getRoomEventsAround.mockResolvedValue({
      events: [roomMessageEvent('msg-linked')],
      startCursor: 'tl:linked',
      endCursor: 'tl:linked',
      hasOlder: true,
      hasNewer: true
    });
    const { container } = await render(Room, { props: { roomId: 'room-1' } });
    await expect.element(q(container, '[data-testid="complete-highlight"]')).toBeEnabled();

    (q(container, '[data-testid="request-present"]') as HTMLButtonElement).click();

    await expect
      .element(q(container, '[data-testid="pending-highlight-id"]'))
      .toMatchTextContent(/^$/);
    expect(highlights.current).toBeNull();
    expect(mocks.markOccurrenceRead).not.toHaveBeenCalled();
    expect(getToasts()).toHaveLength(0);
  });

  it('retries an interrupted root notification jump after the room remounts', async () => {
    highlights.set('room-1', null, 'msg-linked', 'notification-linked');
    mocks.timeline.getRoomEventsAround.mockResolvedValue({
      events: [roomMessageEvent('msg-linked')],
      startCursor: 'tl:linked',
      endCursor: 'tl:linked',
      hasOlder: true,
      hasNewer: true
    });

    const first = await render(Room, { props: { roomId: 'room-1' } });
    await expect
      .element(q(first.container, '[data-testid="room-event-ids"]'))
      .toMatchTextContent('msg-linked');
    await first.unmount();
    const second = await render(Room, { props: { roomId: 'room-1' } });

    await expect
      .element(q(second.container, '[data-testid="pending-highlight-id"]'))
      .toMatchTextContent('msg-linked');
    expect(mocks.markOccurrenceRead).not.toHaveBeenCalled();
    expect(mocks.restoreProjectedRoomWindow).not.toHaveBeenCalled();

    await expect.element(q(second.container, '[data-testid="complete-highlight"]')).toBeEnabled();
    (q(second.container, '[data-testid="complete-highlight"]') as HTMLButtonElement).click();
    await vi.waitFor(() =>
      expect(mocks.markOccurrenceRead).toHaveBeenCalledExactlyOnceWith('notification-linked')
    );
    expect(highlights.has('room-1', null)).toBe(false);
  });

  it('clears an unresolved root highlight after switching rooms', async () => {
    type AroundPage = Awaited<ReturnType<RoomTimelineAPI['getRoomEventsAround']>>;
    let resolveAround: ((page: AroundPage) => void) | undefined;
    highlights.set('room-1', null, 'msg-linked', 'notification-linked');
    mocks.timeline.getRoomEventsAround.mockReturnValue(
      new Promise((resolve) => {
        resolveAround = resolve;
      })
    );
    const rendered = await render(Room, { props: { roomId: 'room-1' } });

    await vi.waitFor(() => expect(mocks.timeline.getRoomEventsAround).toHaveBeenCalledOnce());
    await rendered.rerender({ roomId: 'room-2' });

    await expect
      .element(q(rendered.container, '[data-testid="pending-highlight-id"]'))
      .toHaveTextContent('');
    expect(mocks.markOccurrenceRead).not.toHaveBeenCalled();

    resolveAround?.({
      events: [roomMessageEvent('msg-linked')],
      startCursor: 'tl:linked',
      endCursor: 'tl:linked',
      hasOlder: true,
      hasNewer: true
    });

    await expect
      .element(q(rendered.container, '[data-testid="pending-highlight-id"]'))
      .toHaveTextContent('');
  });

  it('retains a root notification jump while hydration interrupts its load', async () => {
    type AroundPage = Awaited<ReturnType<RoomTimelineAPI['getRoomEventsAround']>>;
    let resolveFirst!: (page: AroundPage) => void;
    const page: AroundPage = {
      events: [roomMessageEvent('msg-linked')],
      startCursor: 'tl:linked',
      endCursor: 'tl:linked',
      hasOlder: true,
      hasNewer: true
    };
    mocks.timeline.getRoomEventsAround
      .mockReturnValueOnce(new Promise<AroundPage>((resolve) => (resolveFirst = resolve)))
      .mockResolvedValue(page);
    highlights.set('room-1', null, 'msg-linked', 'notification-linked');
    const request = highlights.current;
    const { container } = await render(Room, { props: { roomId: 'room-1' } });
    await vi.waitFor(() => expect(mocks.timeline.getRoomEventsAround).toHaveBeenCalledOnce());

    recoveringSnapshot.set(true);
    await tick();
    expect(highlights.current).toBe(request);
    expect(mocks.restoreProjectedRoomWindow).not.toHaveBeenCalled();
    expect(mocks.cancelProjectedRoomJump).not.toHaveBeenCalled();
    recoveringSnapshot.set(false);
    await vi.waitFor(() => expect(mocks.timeline.getRoomEventsAround).toHaveBeenCalledTimes(2));
    resolveFirst(page);
    await expect.element(q(container, '[data-testid="complete-highlight"]')).toBeEnabled();
    expect(mocks.markOccurrenceRead).not.toHaveBeenCalled();
    (q(container, '[data-testid="complete-highlight"]') as HTMLButtonElement).click();
    await vi.waitFor(() =>
      expect(mocks.markOccurrenceRead).toHaveBeenCalledExactlyOnceWith('notification-linked')
    );
  });

  it('ignores a late root jump response after a newer notification click', async () => {
    type AroundPage = Awaited<ReturnType<RoomTimelineAPI['getRoomEventsAround']>>;
    let resolveFirst!: (page: AroundPage) => void;
    mocks.timeline.getRoomEventsAround
      .mockReturnValueOnce(new Promise<AroundPage>((resolve) => (resolveFirst = resolve)))
      .mockResolvedValue({
        events: [roomMessageEvent('msg-new')],
        startCursor: 'tl:new',
        endCursor: 'tl:new',
        hasOlder: true,
        hasNewer: true
      });
    highlights.set('room-1', null, 'msg-old', 'notification-old');
    const { container } = await render(Room, { props: { roomId: 'room-1' } });
    await vi.waitFor(() => expect(mocks.timeline.getRoomEventsAround).toHaveBeenCalledOnce());
    highlights.set('room-1', null, 'msg-new', 'notification-new');
    await vi.waitFor(() => expect(mocks.timeline.getRoomEventsAround).toHaveBeenCalledTimes(2));
    resolveFirst({
      events: [roomMessageEvent('msg-old')],
      startCursor: 'tl:old',
      endCursor: 'tl:old',
      hasOlder: true,
      hasNewer: true
    });

    await expect.element(q(container, '[data-testid="complete-highlight"]')).toBeEnabled();
    expect(highlights.current?.eventId).toBe('msg-new');
    expect(mocks.markOccurrenceRead).not.toHaveBeenCalled();
    (q(container, '[data-testid="complete-highlight"]') as HTMLButtonElement).click();
    await vi.waitFor(() =>
      expect(mocks.markOccurrenceRead).toHaveBeenCalledExactlyOnceWith('notification-new')
    );
  });

  it('cancels a root notification request when navigation leaves its destination', async () => {
    mocks.timeline.getRoomEventsAround.mockReturnValue(new Promise(() => {}));
    highlights.set('room-1', null, 'msg-linked', 'notification-linked');
    await render(Room, { props: { roomId: 'room-1' } });
    await vi.waitFor(() => expect(mocks.beforeNavigate).toHaveBeenCalled());

    const beforeNavigate = mocks.beforeNavigate.mock.calls.at(-1)![0];
    beforeNavigate({ to: { params: { serverId: '-', roomId: 'room-2' } } });

    expect(highlights.current).toBeNull();
    expect(mocks.markOccurrenceRead).not.toHaveBeenCalled();
  });

  it.each([
    [undefined, 'thread-root'],
    ['thread-root', 'thread-other'],
    ['thread-root', undefined]
  ])('retains a pending root jump when the thread changes from %s to %s', async (from, to) => {
    type AroundPage = Awaited<ReturnType<RoomTimelineAPI['getRoomEventsAround']>>;
    let resolveAround!: (page: AroundPage) => void;
    mocks.timeline.getRoomEventsAround.mockReturnValue(
      new Promise<AroundPage>((resolve) => (resolveAround = resolve))
    );
    highlights.set('room-1', null, 'msg-linked', 'notification-linked');
    const request = highlights.current;
    const rendered = await render(Room, { props: { roomId: 'room-1', threadId: from } });
    await vi.waitFor(() => expect(mocks.timeline.getRoomEventsAround).toHaveBeenCalledOnce());

    const beforeNavigate = mocks.beforeNavigate.mock.calls.at(-1)![0];
    beforeNavigate({ to: { params: { serverId: '-', roomId: 'room-1', threadId: to } } });
    await rendered.rerender({ threadId: to });

    expect(highlights.current).toBe(request);
    expect(mocks.markOccurrenceRead).not.toHaveBeenCalled();
    resolveAround({
      events: [roomMessageEvent('msg-linked')],
      startCursor: 'tl:linked',
      endCursor: 'tl:linked',
      hasOlder: true,
      hasNewer: true
    });
    const complete = q(
      rendered.container,
      '[data-testid="complete-highlight"]'
    ) as HTMLButtonElement;
    await expect.element(complete).toBeEnabled();
    expect(mocks.markOccurrenceRead).not.toHaveBeenCalled();
    complete.click();
    await vi.waitFor(() =>
      expect(mocks.markOccurrenceRead).toHaveBeenCalledExactlyOnceWith('notification-linked')
    );
    expect(highlights.current).toBeNull();
  });

  it.each([undefined, 'thread-other'])(
    'cancels a thread notification request when its destination thread changes to %s',
    async (threadId) => {
      highlights.set('room-1', 'thread-root', 'thread-message', 'notification-thread');
      await render(Room, { props: { roomId: 'room-1', threadId: 'thread-root' } });
      await vi.waitFor(() => expect(mocks.beforeNavigate).toHaveBeenCalled());

      const beforeNavigate = mocks.beforeNavigate.mock.calls.at(-1)![0];
      beforeNavigate({ to: { params: { serverId: '-', roomId: 'room-1', threadId } } });

      expect(highlights.current).toBeNull();
      expect(mocks.markOccurrenceRead).not.toHaveBeenCalled();
    }
  );

  it('keeps a request queued for the next room when navigation leaves the current room', async () => {
    await render(Room, { props: { roomId: 'room-1' } });
    await vi.waitFor(() => expect(mocks.beforeNavigate).toHaveBeenCalled());
    highlights.set('room-2', null, 'msg-next', 'notification-next');
    const next = highlights.current;

    const beforeNavigate = mocks.beforeNavigate.mock.calls.at(-1)![0];
    beforeNavigate({ to: { params: { serverId: '-', roomId: 'room-2' } } });

    expect(highlights.current).toBe(next);
  });

  it('clears root message-link highlights when the jump target cannot be loaded', async () => {
    highlights.set('room-1', null, 'msg-missing-from-window', 'notification-missing');
    mocks.timeline.getRoomEventsAround.mockResolvedValue({
      events: [roomMessageEvent('msg-other')],
      startCursor: 'tl:other',
      endCursor: 'tl:other',
      hasOlder: false,
      hasNewer: false
    });

    const { container } = await render(Room, { props: { roomId: 'room-1' } });

    await vi.waitFor(() => {
      expect(mocks.timeline.getRoomEventsAround).toHaveBeenCalledWith({
        roomId: 'room-1',
        eventId: 'msg-missing-from-window',
        limit: 50
      });
    });
    await expect
      .element(q(container, '[data-testid="pending-highlight-id"]'))
      .toHaveTextContent('');
    expect(mocks.markOccurrenceRead).not.toHaveBeenCalled();
  });

  it('inserts a returned main-room post into the same store rendered by the room timeline', async () => {
    const { container } = await render(Room, { props: { roomId: 'room-1' } });

    await expect.element(q(container, '[data-testid="room-event-ids"]')).toHaveTextContent('');

    (q(container, '[data-testid="emit-returned-post"]') as HTMLButtonElement).click();

    await expect
      .element(q(container, '[data-testid="room-event-ids"]'))
      .toMatchTextContent('msg-local');
    expect(mocks.resetTypingDebounce).toHaveBeenCalledOnce();
  });

  it.each([RoomThreadingMode.ENABLED, RoomThreadingMode.REQUIRED])(
    'keeps the room open after adding a new thread root in mode %s',
    async (threadingMode) => {
      mocks.threadingMode = threadingMode;
      const { container } = await render(Room, { props: { roomId: 'room-1' } });

      await expect
        .element(q(container, '[data-testid="composer-can-create-thread"]'))
        .toMatchTextContent('true');
      (q(container, '[data-testid="emit-created-thread"]') as HTMLButtonElement).click();

      await expect
        .element(q(container, '[data-testid="room-event-ids"]'))
        .toMatchTextContent('msg-local');
      expect(mocks.goto).not.toHaveBeenCalled();
    }
  );

  it('offers thread creation in DMs with thread-post permission', async () => {
    mocks.roomKind = RoomKind.DM;
    const { container } = await render(Room, { props: { roomId: 'room-1' } });

    await expect
      .element(q(container, '[data-testid="composer-can-create-thread"]'))
      .toMatchTextContent('true');
  });

  it('does not offer thread creation without permission to post in threads', async () => {
    mocks.canPostInThread = false;
    const { container } = await render(Room, { props: { roomId: 'room-1' } });

    await expect
      .element(q(container, '[data-testid="composer-can-create-thread"]'))
      .toMatchTextContent('false');
  });

  it('does not offer thread creation without permission to post root messages', async () => {
    mocks.canPostMessage = false;
    const { container } = await render(Room, { props: { roomId: 'room-1' } });

    await expect
      .element(q(container, '[data-testid="composer-can-create-thread"]'))
      .toMatchTextContent('false');
  });

  it('keeps Required thread creation visible and locked on without thread-post permission', async () => {
    mocks.threadingMode = RoomThreadingMode.REQUIRED;
    mocks.canPostInThread = false;
    const { container } = await render(Room, { props: { roomId: 'room-1' } });

    await expect
      .element(q(container, '[data-testid="composer-can-create-thread"]'))
      .toMatchTextContent('true');
    await expect
      .element(q(container, '[data-testid="composer-requires-thread"]'))
      .toMatchTextContent('true');
  });

  it('does not advance the current room read cursor for a stale returned post from another room', async () => {
    const { container } = await render(Room, { props: { roomId: 'room-2' } });

    await expect.element(q(container, '[data-testid="room-event-ids"]')).toHaveTextContent('');

    (q(container, '[data-testid="emit-returned-post"]') as HTMLButtonElement).click();

    await expect.element(q(container, '[data-testid="room-event-ids"]')).toHaveTextContent('');
    expect(mocks.resetTypingDebounce).toHaveBeenCalledOnce();
  });

  it('shows an error when a room highlight cannot land on its message', async () => {
    highlights.set('room-1', null, 'msg-linked', 'notification-linked');
    mocks.timeline.getRoomEventsAround.mockResolvedValue({
      events: [roomMessageEvent('msg-linked')],
      startCursor: 'tl:linked',
      endCursor: 'tl:linked',
      hasOlder: false,
      hasNewer: false
    });
    const { container } = await render(Room, { props: { roomId: 'room-1' } });
    await expect
      .element(q(container, '[data-testid="pending-highlight-id"]'))
      .toMatchTextContent('msg-linked');
    expect(getToasts()).toHaveLength(0);

    await expect.element(q(container, '[data-testid="fail-highlight"]')).toBeEnabled();
    (q(container, '[data-testid="fail-highlight"]') as HTMLButtonElement).click();

    await expect
      .element(q(container, '[data-testid="pending-highlight-id"]'))
      .toHaveTextContent('');
    expect(getToasts().some((toast) => toast.tone === 'error')).toBe(true);
    expect(mocks.markOccurrenceRead).not.toHaveBeenCalled();
  });

  it('highlights a file message from the room sidebar in the room timeline', async () => {
    appUi.openDesktopRoomSidebarPanel('files');
    mocks.timeline.getRoomEventsAround.mockResolvedValue({
      events: [roomMessageEvent('msg-linked')],
      startCursor: 'tl:linked',
      endCursor: 'tl:linked',
      hasOlder: false,
      hasNewer: false
    });
    const { container } = await render(Room, { props: { roomId: 'room-1' } });

    (
      await waitForElement<HTMLButtonElement>(container, '[data-testid="open-file-message"]')
    ).click();

    await expect
      .element(q(container, '[data-testid="pending-highlight-id"]'))
      .toMatchTextContent('msg-linked');
    await vi.waitFor(() =>
      expect(mocks.timeline.getRoomEventsAround).toHaveBeenCalledWith({
        roomId: 'room-1',
        eventId: 'msg-linked',
        limit: 50
      })
    );
  });

  it('restores each room draft reply target when the room changes', async () => {
    const rendered = await render(Room, { props: { roomId: 'room-1' } });
    const { container } = rendered;

    await expect
      .element(q(container, '[data-testid="composer-in-reply-to"]'))
      .toMatchTextContent(/^$/);

    (q(container, '[data-testid="start-composer-reply"]') as HTMLButtonElement).click();
    await expect
      .element(q(container, '[data-testid="composer-in-reply-to"]'))
      .toMatchTextContent('reply-target');

    await rendered.rerender({ roomId: 'room-2' });

    await expect
      .element(q(container, '[data-testid="composer-in-reply-to"]'))
      .toMatchTextContent(/^$/);

    await rendered.rerender({ roomId: 'room-1' });

    await expect
      .element(q(container, '[data-testid="composer-in-reply-to"]'))
      .toMatchTextContent('reply-target');
  });

  it('opens a pending call panel request as a mobile sidebar after navigation', async () => {
    mocks.livekitUrl = 'wss://livekit.example.test';
    stubMatchMedia(false);
    appUi.requestRoomSidebarPanel('server-1', 'room-1', 'call', 'mobile');

    const { container } = await render(Room, { props: { roomId: 'room-1' } });

    await expect
      .element(q(container, '[data-testid="room-sidebar-mobile-pane"]'))
      .toBeInTheDocument();
    await expect
      .element(q(container, '[data-testid="room-sidebar-mobile-pane"]'))
      .toHaveClass('end-0', 'border-s');
  });

  it('removes the mobile sidebar immediately when closed', async () => {
    mocks.livekitUrl = 'wss://livekit.example.test';
    stubMatchMedia(false);
    appUi.requestRoomSidebarPanel('server-1', 'room-1', 'call', 'mobile');

    const { container } = await render(Room, { props: { roomId: 'room-1' } });
    const pane = q(container, '[data-testid="room-sidebar-mobile-pane"]') as HTMLElement;
    await expect.element(pane).toBeInTheDocument();

    appUi.closeMobileRoomSidebarPanel();
    await tick();

    expect(pane.isConnected).toBe(false);
    await expect.element(pane).not.toBeInTheDocument();
  });

  it('restores an explicitly closed desktop room sidebar', async () => {
    appUi.closeDesktopRoomSidebarPanel();
    const { container } = await render(Room, { props: { roomId: 'room-1' } });

    await tick();

    await expect
      .element(q(container, '[data-testid="room-sidebar-desktop-pane"]'))
      .not.toBeInTheDocument();
  });

  it('does not load files selected only in the hidden mobile layout', async () => {
    appUi.openMobileRoomSidebarPanel('files');

    await render(Room, { props: { roomId: 'room-1' } });
    await tick();

    expect(mocks.roomFilesRetain).not.toHaveBeenCalled();
  });

  it('does not load files selected only in the hidden desktop layout', async () => {
    stubMatchMedia(false);
    appUi.openDesktopRoomSidebarPanel('files');

    await render(Room, { props: { roomId: 'room-1' } });
    await tick();

    expect(mocks.roomFilesRetain).not.toHaveBeenCalled();
  });

  it('loads files selected in the visible desktop layout', async () => {
    appUi.openDesktopRoomSidebarPanel('files');

    await render(Room, { props: { roomId: 'room-1' } });

    await vi.waitFor(() => {
      expect(mocks.roomFilesRetain).toHaveBeenCalledOnce();
    });
  });

  it('releases Files when its panel closes and retains it again when reopened', async () => {
    const release = vi.fn();
    mocks.roomFilesRetain.mockReturnValue(release);
    appUi.openDesktopRoomSidebarPanel('files');
    const rendered = await render(Room, { props: { roomId: 'room-1' } });
    await vi.waitFor(() => expect(mocks.roomFilesRetain).toHaveBeenCalledOnce());
    appUi.closeDesktopRoomSidebarPanel();
    await vi.waitFor(() => expect(release).toHaveBeenCalledOnce());
    appUi.openDesktopRoomSidebarPanel('files');
    await vi.waitFor(() => expect(mocks.roomFilesRetain).toHaveBeenCalledTimes(2));
    await rendered.unmount();
    expect(release).toHaveBeenCalledTimes(2);
  });

  it.each(['desktop', 'mobile'] as const)(
    'reopens the loaded %s sidebar without mounting a loading placeholder',
    async (presentation) => {
      stubMatchMedia(presentation === 'desktop');
      const open = () =>
        presentation === 'desktop'
          ? appUi.openDesktopRoomSidebarPanel('files')
          : appUi.openMobileRoomSidebarPanel('files');
      const close = () =>
        presentation === 'desktop'
          ? appUi.closeDesktopRoomSidebarPanel()
          : appUi.closeMobileRoomSidebarPanel();
      const selector = `[data-testid="room-sidebar-${presentation}-pane"]`;
      open();
      const { container } = await render(Room, { props: { roomId: 'room-1' } });
      await vi.waitFor(() =>
        expect(container.querySelector('[data-testid="close-room-sidebar"]')).not.toBeNull()
      );

      flushSync(close);
      expect(container.querySelector(selector)).toBeNull();
      flushSync(open);

      const pane = container.querySelector(selector);
      expect(pane).not.toBeNull();
      expect(pane?.querySelector('[data-loading-dots]')).toBeNull();
      expect(pane?.querySelector('[data-testid="close-room-sidebar"]')).not.toBeNull();
    }
  );

  it('closes the thread when pressing inside the app sidebar or server gutter', async () => {
    await render(Room, { props: { roomId: 'room-1', threadId: 'thread-root' } });
    await tick();
    mocks.goto.mockClear();

    const appSidebar = document.createElement('div');
    appSidebar.dataset.appSidebar = 'true';
    const control = document.createElement('button');
    appSidebar.append(control);
    document.body.append(appSidebar);

    try {
      control.dispatchEvent(
        new PointerEvent('pointerdown', {
          bubbles: true,
          button: 0
        })
      );

      expect(mocks.goto).toHaveBeenCalledWith('/chat/-/room-1');
    } finally {
      appSidebar.remove();
    }
  });

  it('dismisses fullscreen video before closing the thread with Escape', async () => {
    const { container } = await render(Room, {
      props: { roomId: 'room-1', threadId: 'thread-root' }
    });
    // Native fullscreen needs user activation. Exercise the full-window fallback.
    vi.spyOn(HTMLElement.prototype, 'requestFullscreen').mockRejectedValue(
      new Error('Unavailable')
    );
    await render(FullscreenVideoOverlay);
    fullscreenVideo.open('/test-video.mp4', null, 0);
    await expect
      .element(browserPage.getByRole('dialog', { name: 'Fullscreen video', exact: true }))
      .toBeVisible();
    mocks.goto.mockClear();

    document.body.dispatchEvent(
      new KeyboardEvent('keydown', { key: 'Escape', bubbles: true, cancelable: true })
    );
    expect(mocks.goto).not.toHaveBeenCalled();
    await expect
      .element(browserPage.getByRole('dialog', { name: 'Fullscreen video', exact: true }))
      .not.toBeInTheDocument();
    expect(fullscreenVideo.isOpen).toBe(false);
    expect(q(container, '[data-testid="thread-pane-root-id"]')).toMatchTextContent('thread-root');

    document.body.dispatchEvent(
      new KeyboardEvent('keydown', { key: 'Escape', bubbles: true, cancelable: true })
    );
    expect(mocks.goto).toHaveBeenCalledWith('/chat/-/room-1');
  });

  it('dismisses the user menu with Escape before closing the thread', async () => {
    await render(Room, { props: { roomId: 'room-1', threadId: 'thread-root' } });
    const onclose = vi.fn();
    const menu = await render(ContextMenu, {
      position: { x: 20, y: 20 },
      presentation: 'floating',
      role: 'dialog',
      ariaLabel: 'User profile',
      onclose,
      children: testSnippet('<button>View profile</button>')
    });
    await tick();
    await new Promise(requestAnimationFrame);
    mocks.goto.mockClear();
    document.body.dispatchEvent(
      new KeyboardEvent('keydown', { key: 'Escape', bubbles: true, cancelable: true })
    );
    expect(onclose).toHaveBeenCalledOnce();
    expect(mocks.goto).not.toHaveBeenCalled();
    await menu.unmount();
    document.body.dispatchEvent(
      new KeyboardEvent('keydown', { key: 'Escape', bubbles: true, cancelable: true })
    );
    expect(mocks.goto).toHaveBeenCalledWith('/chat/-/room-1');
  });

  it.each([
    { surface: 'room', role: 'menu' },
    { surface: 'sidebar', role: 'menu' },
    { surface: 'room', role: 'dialog' },
    { surface: 'sidebar', role: 'dialog' }
  ])(
    'dismisses only the context menu with role $role on the first $surface press',
    async ({ surface, role }) => {
      const { container } = await render(Room, {
        props: { roomId: 'room-1', threadId: 'thread-root' }
      });
      const onclose = vi.fn();
      const menu = await render(ContextMenu, {
        position: { x: 20, y: 20 },
        presentation: 'floating',
        role,
        onclose,
        children: testSnippet('<button role="menuitem">Menu action</button>')
      });
      await tick();
      await new Promise(requestAnimationFrame);
      mocks.goto.mockClear();

      const sidebar = document.createElement('div');
      sidebar.dataset.appSidebar = 'true';
      document.body.append(sidebar);
      const target =
        surface === 'sidebar' ? sidebar : q(container, '[data-testid="room-view-region"]')!;
      try {
        target.dispatchEvent(new PointerEvent('pointerdown', { bubbles: true, button: 0 }));
        expect(onclose).toHaveBeenCalledOnce();
        expect(mocks.goto).not.toHaveBeenCalled();

        await menu.unmount();
        target.dispatchEvent(new PointerEvent('pointerdown', { bubbles: true, button: 0 }));
        expect(mocks.goto).toHaveBeenCalledWith('/chat/-/room-1');
      } finally {
        sidebar.remove();
      }
    }
  );

  it('closes the thread when pressing the room view behind it', async () => {
    const { container } = await render(Room, {
      props: { roomId: 'room-1', threadId: 'thread-root' }
    });
    container.style.width = '768px';
    await tick();
    mocks.goto.mockClear();

    const roomRegion = q(container, '[data-testid="room-view-region"]')!;
    const roomMainPane = q(container, '[data-testid="room-main-pane"]')!;
    await expect.element(roomRegion).toHaveAttribute('data-thread-presentation', 'overlay');
    expect(roomMainPane.hasAttribute('inert')).toBe(true);
    expect(roomMainPane.className).toContain('opacity-30');

    roomRegion.dispatchEvent(new PointerEvent('pointerdown', { bubbles: true, button: 0 }));

    expect(mocks.goto).toHaveBeenCalledWith('/chat/-/room-1');
  });

  it('keeps both panes interactive at the split-layout cutoff', async () => {
    userPreferences.threadPanePresentation = 'split';
    const { container } = await render(Room, {
      props: { roomId: 'room-1', threadId: 'thread-root' }
    });
    container.style.width = '768px';

    const roomRegion = q(container, '[data-testid="room-view-region"]')!;
    const roomMainPane = q(container, '[data-testid="room-main-pane"]')!;
    await expect.element(roomRegion).toHaveAttribute('data-thread-presentation', 'split');
    expect(roomMainPane.hasAttribute('inert')).toBe(false);

    mocks.goto.mockClear();
    roomRegion.dispatchEvent(new PointerEvent('pointerdown', { bubbles: true, button: 0 }));
    expect(mocks.goto).not.toHaveBeenCalled();
    document.body.dispatchEvent(
      new KeyboardEvent('keydown', { key: 'Escape', bubbles: true, cancelable: true })
    );
    expect(mocks.goto).not.toHaveBeenCalled();
  });

  it('returns to the inert dismissible overlay when the room container narrows', async () => {
    userPreferences.threadPanePresentation = 'split';
    const { container } = await render(Room, {
      props: { roomId: 'room-1', threadId: 'thread-root' }
    });
    container.style.width = '768px';

    const roomRegion = q(container, '[data-testid="room-view-region"]')!;
    const roomMainPane = q(container, '[data-testid="room-main-pane"]')!;
    await expect.element(roomRegion).toHaveAttribute('data-thread-presentation', 'split');

    container.style.width = '767px';
    await expect.element(roomRegion).toHaveAttribute('data-thread-presentation', 'overlay');
    expect(roomMainPane.hasAttribute('inert')).toBe(true);

    mocks.goto.mockClear();
    roomRegion.dispatchEvent(new PointerEvent('pointerdown', { bubbles: true, button: 0 }));
    expect(mocks.goto).toHaveBeenCalledWith('/chat/-/room-1');
  });

  it('closes the desktop members sidebar without closing the thread', async () => {
    appUi.openDesktopRoomSidebarPanel('members');
    const { container } = await render(Room, {
      props: { roomId: 'room-1', threadId: 'thread-root' }
    });
    await tick();
    mocks.goto.mockClear();

    const closeSidebar = await waitForElement<HTMLButtonElement>(
      container,
      '[data-testid="close-room-sidebar"]'
    );
    closeSidebar.dispatchEvent(new PointerEvent('pointerdown', { bubbles: true, button: 0 }));
    closeSidebar.click();

    await expect
      .element(q(container, '[data-testid="room-sidebar-desktop-pane"]'))
      .not.toBeInTheDocument();
    expect(mocks.goto).not.toHaveBeenCalled();
  });

  it('opens the wide stage of an empty Call room on a narrow screen', async () => {
    stubMatchMedia(false);
    mocks.roomFormat = RoomFormat.CALL;
    mocks.livekitUrl = 'wss://livekit.example.test';
    server.scope.store.projection.rooms.set(
      'room-1',
      new RoomWithViewerState({ viewerState: { isMember: true } })
    );
    const notice = new RoomNoticeStore(server.scope.connection, 'room-1');
    vi.spyOn(notice, 'retain').mockReturnValue(() => {});
    server.scope.store.rooms.notice = () => notice;

    const { container } = await render(Room, { props: { roomId: 'room-1' } });

    expect(q(container, '[data-room-call-wide]')).not.toBeNull();
    expect(q(container, '[data-testid="room-view-region"]')?.classList.contains('hidden')).toBe(
      true
    );
    expect(
      q(container, '[data-testid="room-sidebar-desktop-pane"]')?.classList.contains('flex-1')
    ).toBe(true);
  });

  it('uses the normal minimize action to open the call sidebar in a Call room', async () => {
    mocks.roomFormat = RoomFormat.CALL;
    mocks.livekitUrl = 'wss://livekit.example.test';
    mocks.activeCallRoomIds.add('room-1');
    server.scope.store.projection.rooms.set(
      'room-1',
      new RoomWithViewerState({ viewerState: { isMember: true } })
    );
    const notice = new RoomNoticeStore(server.scope.connection, 'room-1');
    vi.spyOn(notice, 'retain').mockReturnValue(() => {});
    server.scope.store.rooms.notice = () => notice;

    const { container } = await render(Room, { props: { roomId: 'room-1' } });
    const minimize = await waitForElement<HTMLButtonElement>(
      container,
      '[data-testid="toggle-maximized-call"]'
    );
    await expect.element(minimize).toHaveAttribute('data-maximized', 'true');
    minimize.click();

    expect(mocks.goto).toHaveBeenLastCalledWith('/chat/-/room-1?view=chat');
    expect(appUi.desktopRoomSidebarPanel('members')).toBe('call');
    expect(appUi.isRoomCallWideFor('server-1', 'room-1')).toBe(false);
  });

  it('keeps the explicit chat view of a Call room when opening and closing a thread', async () => {
    mocks.roomFormat = RoomFormat.CALL;
    mocks.livekitUrl = 'wss://livekit.example.test';
    mocks.pageUrl.searchParams.set('view', 'chat');
    server.scope.store.projection.rooms.set(
      'room-1',
      new RoomWithViewerState({ viewerState: { isMember: true } })
    );
    const notice = new RoomNoticeStore(server.scope.connection, 'room-1');
    vi.spyOn(notice, 'retain').mockReturnValue(() => {});
    server.scope.store.rooms.notice = () => notice;

    const { container, rerender } = await render(Room, { props: { roomId: 'room-1' } });

    expect(q(container, '[data-room-call-wide]')).toBeNull();
    expect(q(container, '[data-testid="room-view-region"]')?.classList.contains('hidden')).toBe(
      false
    );
    expect(
      q(container, '[role="img"][aria-label="Call"]')?.classList.contains('icon-[uil--phone]')
    ).toBe(true);

    await browserPage.getByRole('button', { name: 'Open thread', exact: true }).click();
    expect(mocks.goto).toHaveBeenLastCalledWith('/chat/-/room-1/thread-root?view=chat');

    mocks.pageUrl = new URL(mocks.goto.mock.lastCall![0], mocks.pageUrl);
    await rerender({ threadId: 'thread-root' });
    document.body.dispatchEvent(new KeyboardEvent('keydown', { key: 'Escape', bubbles: true }));
    expect(mocks.goto).toHaveBeenLastCalledWith('/chat/-/room-1?view=chat');

    mocks.pageUrl = new URL(mocks.goto.mock.lastCall![0], mocks.pageUrl);
    await rerender({ threadId: undefined });
    expect(q(container, '[data-room-call-wide]')).toBeNull();
  });

  it('lets a maximized desktop call sidebar fill the room route content area', async () => {
    mocks.livekitUrl = 'wss://livekit.example.test';
    mocks.activeCallRoomIds.add('room-1');
    appUi.requestRoomSidebarPanel('server-1', 'room-1', 'call', 'desktop');

    const { container } = await render(Room, { props: { roomId: 'room-1' } });

    const roomRegion = q(container, '[data-testid="room-view-region"]')!;
    const desktopSidebarPane = q(container, '[data-testid="room-sidebar-desktop-pane"]')!;
    const maximizeButton = await waitForElement<HTMLButtonElement>(
      container,
      '[data-testid="toggle-maximized-call"]'
    );

    await expect.element(desktopSidebarPane).toBeInTheDocument();
    expect(roomRegion.classList.contains('hidden')).toBe(false);
    expect(desktopSidebarPane.className).toContain('shrink-0');

    maximizeButton.click();

    await expect.element(maximizeButton).toHaveAttribute('data-maximized', 'true');
    await expect.element(desktopSidebarPane).toHaveAttribute('data-room-call-wide');
    expect(roomRegion.classList.contains('hidden')).toBe(true);
    expect(desktopSidebarPane.className).toContain('flex-1');
    expect(desktopSidebarPane.className).not.toContain('shrink-0');
  });

  it('keeps a wide call visible across breakpoints without a second mobile pane', async () => {
    const previousViewport = { width: window.innerWidth, height: window.innerHeight };
    const setMatchMedia = stubMatchMedia(true);
    mocks.livekitUrl = 'wss://livekit.example.test';
    mocks.activeCallRoomIds.add('room-1');
    appUi.openMobileRoomSidebarPanel('call');
    appUi.requestRoomSidebarPanel('server-1', 'room-1', 'call', 'desktop');
    const { container } = await render(Room, { props: { roomId: 'room-1' } });
    const maximizeButton = await waitForElement<HTMLButtonElement>(
      container,
      '[data-testid="toggle-maximized-call"]'
    );
    maximizeButton.click();
    await expect.element(maximizeButton).toHaveAttribute('data-maximized', 'true');

    try {
      for (const width of [1440, 1024, 1023, 800, 390, 1440]) {
        await browserPage.viewport(width, 480);
        setMatchMedia(width >= 1024);
        await tick();
        await expect.element(q(container, '[data-testid="room-view-region"]')).not.toBeVisible();
        await expect
          .element(q(container, '[data-testid="room-sidebar-desktop-pane"]'))
          .toBeVisible();
        await expect
          .element(q(container, '[data-testid="room-sidebar-mobile-pane"]'))
          .not.toBeInTheDocument();
        await expect.element(maximizeButton).toBeVisible();
      }

      await browserPage.viewport(390, 480);
      setMatchMedia(false);
      maximizeButton.click();
      await tick();
      await expect.element(q(container, '[data-testid="room-sidebar-mobile-pane"]')).toBeVisible();
      expect(appUi.mobileRoomSidebarPanel).toBe('call');
    } finally {
      await browserPage.viewport(previousViewport.width, previousViewport.height);
    }
  });

  it('restores the room view when a maximized desktop call ends', async () => {
    mocks.livekitUrl = 'wss://livekit.example.test';
    mocks.activeCallRoomIds.add('room-1');
    appUi.requestRoomSidebarPanel('server-1', 'room-1', 'call', 'desktop');

    const rendered = await render(Room, { props: { roomId: 'room-1' } });
    const { container } = rendered;

    const roomRegion = q(container, '[data-testid="room-view-region"]')!;
    const desktopSidebarPane = q(container, '[data-testid="room-sidebar-desktop-pane"]')!;
    const maximizeButton = await waitForElement<HTMLButtonElement>(
      container,
      '[data-testid="toggle-maximized-call"]'
    );

    maximizeButton.click();

    await expect.element(maximizeButton).toHaveAttribute('data-maximized', 'true');
    expect(roomRegion.classList.contains('hidden')).toBe(true);
    expect(desktopSidebarPane.className).toContain('flex-1');

    mocks.activeCallRoomIds.clear();
    await rendered.rerender({ roomId: 'room-1' });

    await expect.element(maximizeButton).toHaveAttribute('data-maximized', 'false');
    expect(roomRegion.classList.contains('hidden')).toBe(false);
    expect(desktopSidebarPane.className).toContain('shrink-0');
    expect(desktopSidebarPane.className).not.toContain('flex-1');
  });

  it('reveals the room view when call wide mode is disabled for the current room', async () => {
    mocks.livekitUrl = 'wss://livekit.example.test';
    mocks.activeCallRoomIds.add('room-1');
    appUi.requestRoomSidebarPanel('server-1', 'room-1', 'call', 'desktop');

    const { container } = await render(Room, { props: { roomId: 'room-1' } });

    const roomRegion = q(container, '[data-testid="room-view-region"]')!;
    const desktopSidebarPane = q(container, '[data-testid="room-sidebar-desktop-pane"]')!;
    const maximizeButton = await waitForElement<HTMLButtonElement>(
      container,
      '[data-testid="toggle-maximized-call"]'
    );

    maximizeButton.click();

    await expect.element(maximizeButton).toHaveAttribute('data-maximized', 'true');
    expect(roomRegion.classList.contains('hidden')).toBe(true);
    expect(desktopSidebarPane.className).toContain('flex-1');

    appUi.disableRoomCallWideFor('server-1', 'room-1');
    await tick();

    await expect.element(maximizeButton).toHaveAttribute('data-maximized', 'false');
    expect(roomRegion.classList.contains('hidden')).toBe(false);
    expect(desktopSidebarPane.className).toContain('shrink-0');
    expect(desktopSidebarPane.className).not.toContain('flex-1');
  });

  it('keeps the call maximized when call wide mode is disabled for another room', async () => {
    mocks.livekitUrl = 'wss://livekit.example.test';
    mocks.activeCallRoomIds.add('room-1');
    appUi.requestRoomSidebarPanel('server-1', 'room-1', 'call', 'desktop');

    const { container } = await render(Room, { props: { roomId: 'room-1' } });

    const roomRegion = q(container, '[data-testid="room-view-region"]')!;
    const desktopSidebarPane = q(container, '[data-testid="room-sidebar-desktop-pane"]')!;
    const maximizeButton = await waitForElement<HTMLButtonElement>(
      container,
      '[data-testid="toggle-maximized-call"]'
    );

    maximizeButton.click();

    await expect.element(maximizeButton).toHaveAttribute('data-maximized', 'true');

    appUi.disableRoomCallWideFor('server-1', 'room-2');
    await tick();

    await expect.element(maximizeButton).toHaveAttribute('data-maximized', 'true');
    expect(roomRegion.classList.contains('hidden')).toBe(true);
    expect(desktopSidebarPane.className).toContain('flex-1');
  });
});
