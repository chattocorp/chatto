import { MessageService } from '@chatto/api-types/api/v1/messages_connect';
import { ThreadService } from '@chatto/api-types/api/v1/threads_connect';
import { RoomDirectoryService } from '@chatto/api-types/api/v1/room_directory_connect';
import { RoomInvitationService } from '@chatto/api-types/api/v1/room_invitations_connect';
import {
  fakeServer,
  mockService,
  receivedContext,
  receivedRequest
} from '../testing/fakeServer.js';
import { Code, ConnectError } from '@connectrpc/connect';
import { Timestamp } from '@bufbuild/protobuf';
import { PresenceStatus } from '@chatto/api-types/api/v1/presence_pb';
import { resetUserStoresForTests } from './users.js';
import { userProfileFixture } from '../testing/userProfile.js';
import { RealtimeProjectionUpdate } from '../realtime/eventBus.js';
import { describe, it, expect, vi, afterEach, beforeEach } from 'vitest';
import type { PublicServerInfo } from '../api/server.js';
import type { AuthenticatedServerState } from '../api/serverState.js';
import type { RoomFileItem } from '../api/attachments.js';
import type { MemberDirectoryPage } from '../api/memberDirectory.js';
import { createRoomTimelineAPI } from '../api/roomTimeline.js';
import { MessagesStore } from '../room/messages/MessagesStore.js';
import type { MessageResource } from '../api/messageResources.js';
import {
  Message,
  MessageAttachment,
  ThreadSummary
} from '@chatto/api-types/api/v1/message_types_pb';
import { messageToTimelineEvent } from '../api/roomTimeline.js';
import { TimelineEventKind, type TimelineEventView } from '../timeline/timelineEvents.js';
import { ServerPublicProfile } from '@chatto/api-types/api/v1/server_pb';
import { MINIMUM_SUPPORTED_SERVER_VERSION } from './compatibility.js';
import {
  GetMotdResponse,
  GetRuntimeConfigResponse,
  ServerRuntimeConfig
} from '@chatto/api-types/api/v1/server_state_pb';
import {
  ActiveCall,
  CallParticipant,
  ListActiveCallsResponse
} from '@chatto/api-types/api/v1/voice_calls_pb';
import { User } from '@chatto/api-types/api/v1/users_pb';
import { ListNotificationOccurrencesResponse } from '@chatto/api-types/api/v1/notifications_pb';
import { DirectoryMember } from '@chatto/api-types/api/v1/member_directory_pb';
import { Room, RoomKind, PinnedMessage, RoomSummary } from '@chatto/api-types/api/v1/rooms_pb';
import {
  ListRoomsResponse,
  ListRoomGroupsResponse,
  RoomGroup,
  RoomGroupViewerState,
  RoomViewerState,
  RoomWithViewerState
} from '@chatto/api-types/api/v1/room_directory_pb';
import {
  GetViewerResponse,
  PrivilegedModeState,
  PrivilegedPermissionPreview_Basis,
  ServerViewerPermissions,
  ViewerCapabilities,
  ViewerUser
} from '@chatto/api-types/api/v1/viewer_pb';
import { CapabilityGrant, PermissionGrant } from '@chatto/api-types/api/v1/permissions_pb';
import { RealtimeResourceUpdate, type RealtimeResourceFamily } from '../api/realtimeResources.js';
import { ListUsersResponse } from '@chatto/api-types/api/v1/user_service_pb';
import {
  AssetProcessingStartedEvent,
  AssetProcessingSucceededEvent,
  AssetProcessingFailedEvent,
  AssetDeletedEvent,
  VoiceCallParticipantJoinedEvent,
  RoomThreadingModeChangedEvent,
  UserJoinedRoomEvent,
  UserLeftRoomEvent,
  MessagePostedEvent,
  MessageEditedEvent,
  MessageRetractedEvent,
  ReactionAddedEvent,
  UserAccountDeletedEvent,
  UserAccountDeactivationChangedEvent,
  UserProfileChangedEvent,
  PresenceChangedEvent,
  NotificationUnreadStateChangedEvent,
  NotificationOccurrencesChangedEvent,
  ThreadViewerStateChangedEvent
} from '@chatto/api-types/realtime/v1/events_pb';
import {
  RealtimeEvent,
  RealtimeServerFrame,
  RealtimeCaughtUp,
  RealtimeRecovery,
  RealtimeSubscribe
} from '@chatto/api-types/realtime/v1/realtime_pb';
import type { RoomAccessLoss } from './storeEvents.js';
import { NotificationThreadFollows } from './notificationThreadFollows.js';
import { effect, effectRoot } from '../reactivity/index.js';
const { apiMocks, eventMocks } = vi.hoisted(() => ({
  eventMocks: {
    authorityChanged: vi.fn(),
    permissionsChanged: vi.fn(),
    userDeleted: vi.fn()
  },
  apiMocks: {
    markServerAsRead: vi.fn(async () => {}),
    markRoomAsRead: vi.fn(async () => ({ lastReadAt: null, previousLastReadAt: null })),
    markThreadAsRead: vi.fn(async () => ({ lastReadAt: null, previousLastReadAt: null })),
    listPins: vi.fn(),
    readMessages: vi.fn<
      (roomId: string, ids: string[], cursor?: string) => Promise<MessageResource[]>
    >(() => Promise.resolve([])),
    readRealtimeResource: vi.fn<
      (family: RealtimeResourceFamily, cursor?: string) => Promise<RealtimeResourceUpdate[]>
    >(() => Promise.resolve([])),
    readRealtimeRooms: vi.fn<
      (ids: Iterable<string>, cursor?: string) => Promise<RealtimeResourceUpdate[]>
    >(() => Promise.resolve([])),
    readRealtimeUsers: vi.fn<
      (userIds: Iterable<string>, cursor?: string) => Promise<RealtimeResourceUpdate[]>
    >(() => Promise.resolve([])),
    readUserSyncPage: vi.fn<
      (
        cursor: string,
        limit: number,
        signal?: AbortSignal
      ) => Promise<{
        update: RealtimeResourceUpdate;
        deletedUserIds: string[];
        nextCursor: string;
        hasMore: boolean;
        reset: boolean;
        totalCount: number;
      }>
    >(),
    readEmojiPage: vi.fn(async () => ({ emojis: [], nextAfterId: '' })),
    readEmojis: vi.fn(async () => ({ emojis: [] })),
    readPresences: vi.fn<(signal?: AbortSignal) => Promise<Array<[string, PresenceStatus]>>>(),
    readUserDirectoryPage: vi.fn<
      (
        offset: number,
        limit: number,
        signal?: AbortSignal
      ) => Promise<{
        update: RealtimeResourceUpdate;
        count: number;
        totalCount: number;
        hasMore: boolean;
      }>
    >(),
    listRooms: vi.fn(() => Promise.resolve([])),
    listRoomGroups: vi.fn(() => Promise.resolve([])),
    listRoomMembers: vi.fn((): Promise<MemberDirectoryPage> =>
      Promise.resolve({
        members: [],
        totalCount: 0,
        hasMore: false
      })
    ),
    activatePrivilegedMode: vi.fn(() =>
      Promise.resolve({
        privilegedMode: new PrivilegedModeState({ available: true, active: true }),
        capabilities: new ViewerCapabilities(),
        viewerPermissions: new ServerViewerPermissions()
      })
    ),
    deactivatePrivilegedMode: vi.fn(() =>
      Promise.resolve({
        privilegedMode: new PrivilegedModeState({ available: true, active: false }),
        capabilities: new ViewerCapabilities(),
        viewerPermissions: new ServerViewerPermissions()
      })
    ),
    refreshPrivilegedMode: vi.fn(() => Promise.resolve(new GetViewerResponse())),
    getAuthenticatedServerState: vi.fn<() => Promise<AuthenticatedServerState>>(() =>
      Promise.resolve({
        name: 'Store Event Test',
        version: 'test',
        logoUrl: null,
        bannerUrl: null,
        welcomeMessage: null,
        description: null,
        motd: null,
        pushNotificationsEnabled: false,
        vapidPublicKey: null,
        livekitUrl: null,
        videoProcessingEnabled: false,
        maxUploadSize: 25,
        maxVideoUploadSize: 25,
        messageEditWindowSeconds: 3600,
        viewerPermissions: {},
        viewerCanManageServer: false,
        viewerCanCreateRooms: false,
        viewerCanJoinRooms: false,
        viewerCanListRooms: false,
        viewerCanManageRooms: false,
        viewerCanBanRoomMembers: false,
        viewerCanPostMessages: false,
        viewerCanPostInThreads: false,
        viewerCanAttachFiles: false,
        viewerCanManageMessages: false,
        viewerCanReactToMessages: false,
        viewerCanEchoMessages: false,
        viewerCanManageRoles: false,
        viewerCanAssignRoles: false,
        viewerCanViewAdminUsers: false,
        viewerCanViewAdminSystem: false,
        viewerCanViewAdminAudit: false,
        viewerCanDeleteAnyUser: false,
        viewerCanDeleteSelf: false,
        viewerCanManageUserPermissions: false,
        viewerHasUnreadRooms: false
      })
    ),
    getViewerStateViaConnect: vi.fn(() =>
      Promise.resolve({
        user: {
          id: 'U1',
          login: 'alice',
          displayName: 'Alice',
          avatarUrl: null,
          customStatus: null,
          presenceStatus: 'ONLINE',
          hasVerifiedEmail: true,
          viewerCanDeleteAccount: true,
          lastLoginChange: null,
          settings: null
        },
        canViewAdmin: false,
        canStartDMs: true,
        canAdminViewUsers: false,
        canAdminManageAccounts: false,
        canAssignRoles: false,
        canAdminViewRoles: false,
        canAdminManageRoles: false,
        canAdminViewSystem: false,
        canAdminViewAudit: false,
        canManageUserPermissions: false
      })
    ),
    getCurrentUserViaConnect: vi.fn(() =>
      Promise.resolve({
        id: 'U1',
        login: 'alice',
        displayName: 'Alice',
        avatarUrl: null,
        customStatus: null,
        presenceStatus: 'ONLINE',
        hasVerifiedEmail: true,
        viewerCanDeleteAccount: true,
        lastLoginChange: null,
        settings: null
      })
    ),
    listRoomAttachments: vi.fn<
      () => Promise<{ items: RoomFileItem[]; totalCount: number; hasMore: boolean }>
    >(() => Promise.resolve({ items: [], totalCount: 0, hasMore: false })),
    refreshAssetUrls: vi.fn(() => Promise.resolve(new Map())),
    listRoles: vi.fn(() =>
      Promise.resolve({
        roles: [],
        viewerCanManageRoles: false,
        viewerCanAssignRoles: false
      })
    )
  }
}));

vi.mock('../api/readState.js', () => ({ createReadStateAPI: () => apiMocks }));

vi.mock('../api/roomDirectory.js', async (importActual) => {
  const actual = await importActual<typeof import('../api/roomDirectory.js')>();
  return {
    ...actual,
    createRoomDirectoryAPI: vi.fn(() => ({
      listRooms: apiMocks.listRooms,
      listRoomGroups: apiMocks.listRoomGroups
    }))
  };
});

vi.mock('../api/memberDirectory.js', async (importOriginal) => ({
  mapDirectoryMember: (await importOriginal<typeof import('../api/memberDirectory.js')>())
    .mapDirectoryMember,
  createMemberDirectoryAPI: vi.fn(() => ({
    listRoomMembers: apiMocks.listRoomMembers
  }))
}));

vi.mock('../api/notifications.js', async (importActual) => {
  const actual = await importActual<typeof import('../api/notifications.js')>();
  return {
    ...actual,
    createNotificationAPI: vi.fn(() => ({
      listNotificationOccurrences: vi.fn(() =>
        Promise.resolve({
          occurrences: [],
          totalCount: 0,
          hasMore: false,
          unreadCount: 0,
          importantUnreadCount: 0,
          roomUnreadCounts: {},
          roomImportantUnreadCounts: {}
        })
      ),
      markNotificationRead: vi.fn(),
      deleteNotificationOccurrence: vi.fn(),
      batchDeleteNotificationOccurrences: vi.fn(),
      getNotificationPolicy: vi.fn(() => Promise.resolve([])),
      updateNotificationPolicy: vi.fn(() => Promise.resolve([]))
    }))
  };
});

vi.mock('../api/roles.js', () => ({
  createRoleAPI: vi.fn(() => ({
    listRoles: apiMocks.listRoles
  }))
}));

vi.mock('../api/realtimeResources.js', async (importActual) => {
  const actual = await importActual<typeof import('../api/realtimeResources.js')>();
  return {
    ...actual,
    createRealtimeResourceAPI: vi.fn(() => ({
      read: apiMocks.readRealtimeResource,
      readRooms: apiMocks.readRealtimeRooms,
      readUsers: apiMocks.readRealtimeUsers,
      readUserDirectoryPage: apiMocks.readUserDirectoryPage,
      readUserSyncPage: apiMocks.readUserSyncPage,
      readEmojiPage: apiMocks.readEmojiPage,
      readEmojis: apiMocks.readEmojis,
      readPresences: apiMocks.readPresences
    }))
  };
});

vi.mock('../api/messageResources.js', () => ({
  createMessageResourcesAPI: () => ({ read: apiMocks.readMessages })
}));

vi.mock('../api/pinnedMessages.js', () => ({
  createPinnedMessagesAPI: () => ({ list: apiMocks.listPins, create: vi.fn(), remove: vi.fn() })
}));

vi.mock('../api/roomTimeline.js', async (importActual) => {
  const actual = await importActual<typeof import('../api/roomTimeline.js')>();
  const emptyPage = {
    events: [],
    includes: { users: {}, rooms: {} },
    startCursor: null,
    endCursor: null,
    hasOlder: false,
    hasNewer: false
  };
  return {
    ...actual,
    createRoomTimelineAPI: vi.fn(() => ({
      getRoomEvents: vi.fn(() => Promise.resolve(emptyPage)),
      getRoomEventsAround: vi.fn(() => Promise.resolve(emptyPage)),
      getMessage: vi.fn(() => Promise.resolve(null)),
      getThreadEvents: vi.fn(() => Promise.resolve(emptyPage)),
      getThreadEventsAround: vi.fn(() => Promise.resolve(emptyPage))
    }))
  };
});

vi.mock('../api/serverState.js', () => ({
  getAuthenticatedServerState: apiMocks.getAuthenticatedServerState
}));

vi.mock('../api/viewer.js', async (importActual) => {
  const actual = await importActual<typeof import('../api/viewer.js')>();
  return {
    ...actual,
    createPrivilegedModeAPI: vi.fn(() => ({
      activate: apiMocks.activatePrivilegedMode,
      deactivate: apiMocks.deactivatePrivilegedMode,
      refresh: apiMocks.refreshPrivilegedMode
    })),
    getViewerStateViaConnect: apiMocks.getViewerStateViaConnect,
    getCurrentUserViaConnect: apiMocks.getCurrentUserViaConnect
  };
});

vi.mock('../api/attachments.js', async (importActual) => {
  const actual = await importActual<typeof import('../api/attachments.js')>();
  return {
    ...actual,
    createAttachmentAPI: vi.fn(() => ({
      listRoomAttachments: apiMocks.listRoomAttachments,
      refreshAssetUrls: apiMocks.refreshAssetUrls
    }))
  };
});

import { ServerStateStore, type ServerStoreContext } from './store.js';
import type { UserDirectoryStorage, UserDirectoryWrite } from '../storage/userDirectoryStorage.js';
import {
  EventBusManager,
  setRealtimeSocketFactoryForTests,
  setRealtimeReconnectRandomForTests
} from './realtimeTransport.js';

/** The realtime transports of the stores that {@link makeStore} creates. */
const eventBusManager = new EventBusManager({ liveServers: 'selected' });
import { ServerConnection, type ConnectionStatus } from './serverConnection.js';
import { createNotificationAPI } from '../api/notifications.js';
import type { RegisteredServer } from './registry.js';

class FakeServerConnection {
  dataGeneration = 0;
  invalidatePrivateData = vi.fn();
  serverId = 'store-event-test';
  connectBaseUrl = 'https://store-event.test';
  reconnectCount = 0;
  realtimeUrl = 'ws://store-event.test/api/realtime';
  bearerToken: string | null = 'remote-token';
  renewBearerToken = vi.fn(async () => 'renewed-token');
  get apiConfig() {
    return {
      serverId: this.serverId,
      baseUrl: this.connectBaseUrl,
      bearerToken: this.bearerToken,
      renewBearerToken: this.renewBearerToken
    };
  }
  status: ConnectionStatus = 'connecting';
  setRealtimeConnectionStatus = vi.fn();
  registerRealtimeReconnect = vi.fn<ServerConnection['registerRealtimeReconnect']>(() => () => {});
  handleAuthenticationRequired = vi.fn();
  forceReconnect = vi.fn();
  query = vi.fn();
  results: unknown[];

  constructor(results: unknown[]) {
    this.results = results;
    this.query.mockImplementation(() => {
      const data = this.results.shift() ?? null;
      return {
        toPromise: vi.fn().mockResolvedValue({ data, error: null })
      };
    });
  }

  getAPI<T>(factory: (config: never) => T): T {
    return factory({} as never);
  }
}

const registered: RegisteredServer = {
  id: 'store-event-test',
  url: 'https://store-event.test',
  name: 'Store Event Test',
  iconUrl: null,
  token: 'remote-token',
  userId: 'U1',
  userLogin: 'alice',
  userDisplayName: 'Alice',
  userAvatarUrl: null,
  reauthRequiredAt: null,
  addedAt: 1
};

const stores: ServerStateStore[] = [];

function connectUnavailable() {
  return vi
    .fn<(baseUrl: string) => Promise<PublicServerInfo>>()
    .mockRejectedValue(new Error('connect unavailable'));
}

/** A realtime presence change of one user. */
function presenceChanged(userId: string, status: PresenceStatus) {
  return new RealtimeProjectionUpdate({
    event: new RealtimeEvent({
      actorId: userId,
      event: { case: 'presenceChanged', value: new PresenceChangedEvent({ status }) }
    })
  });
}

/** A users resource update; `replace` marks a complete replacement of the family. */
function usersResource(users: User[], replace: boolean) {
  return new RealtimeProjectionUpdate({
    resource: new RealtimeResourceUpdate({
      resource: {
        case: 'users',
        value: { users: users.map((user) => new DirectoryMember({ user })) }
      },
      replace
    })
  });
}

function makeStore(
  fake: FakeServerConnection | ServerConnection,
  server: RegisteredServer = registered,
  publicServerInfoLoader = connectUnavailable(),
  onAuthenticationRequired?: () => void,
  context: Omit<ServerStoreContext, 'realtime'> = {}
): ServerStateStore {
  const store = new ServerStateStore(
    {
      id: server.id,
      url: server.url,
      name: server.name,
      iconUrl: server.iconUrl,
      addedAt: server.addedAt
    },
    () => ({
      token: server.token,
      userId: server.userId,
      userLogin: server.userLogin,
      userDisplayName: server.userDisplayName,
      userAvatarUrl: server.userAvatarUrl,
      reauthRequiredAt: server.reauthRequiredAt
    }),
    false,
    fake as unknown as ServerConnection,
    { ...context, realtime: eventBusManager },
    publicServerInfoLoader,
    onAuthenticationRequired
  );
  stores.push(store);
  store.onAuthorityChanged(eventMocks.authorityChanged);
  store.onPermissionsChanged(eventMocks.permissionsChanged);
  store.onUserDeleted(eventMocks.userDeleted);
  return store;
}

async function flushPromises(times = 5): Promise<void> {
  for (let i = 0; i < times; i++) {
    await Promise.resolve();
  }
}

function deferred<T>() {
  let resolve!: (value: T) => void;
  let reject!: (reason?: unknown) => void;
  const promise = new Promise<T>((resolvePromise, rejectPromise) => {
    resolve = resolvePromise;
    reject = rejectPromise;
  });
  return { promise, resolve, reject };
}

function roomResource(rooms: RoomWithViewerState[]): RealtimeResourceUpdate {
  return new RealtimeResourceUpdate({
    resource: { case: 'rooms', value: new ListRoomsResponse({ rooms }) }
  });
}

function userDeleted(userId: string): RealtimeProjectionUpdate {
  return new RealtimeProjectionUpdate({
    event: new RealtimeEvent({
      event: { case: 'userAccountDeleted', value: new UserAccountDeletedEvent({ userId }) }
    })
  });
}

function userLeftRoom(roomId: string, actorId: string, eventId = ''): RealtimeProjectionUpdate {
  return new RealtimeProjectionUpdate({
    event: new RealtimeEvent({
      id: eventId,
      actorId,
      event: { case: 'userLeftRoom', value: new UserLeftRoomEvent({ roomId }) }
    })
  });
}

beforeEach(() => {
  apiMocks.listPins
    .mockReset()
    .mockResolvedValue({ items: [], totalCount: 0, hasMore: false, latestPinMarker: '' });
  apiMocks.readMessages.mockReset().mockResolvedValue([]);
  resetUserStoresForTests();
  for (const mock of Object.values(eventMocks)) mock.mockReset();
  apiMocks.listRooms.mockResolvedValue([]);
  apiMocks.listRoomGroups.mockResolvedValue([]);
  apiMocks.listRoomMembers.mockResolvedValue({
    members: [],
    totalCount: 0,
    hasMore: false
  });
  apiMocks.readRealtimeRooms.mockReset().mockResolvedValue([]);
  apiMocks.readRealtimeResource.mockReset();
  apiMocks.readRealtimeResource.mockResolvedValue([]);
  apiMocks.readRealtimeUsers.mockReset();
  apiMocks.readRealtimeUsers.mockResolvedValue([]);
  apiMocks.readUserDirectoryPage.mockReset();
  // By default the server is an older one without the sync and presence reads.
  apiMocks.readUserSyncPage
    .mockReset()
    .mockRejectedValue(new ConnectError('unimplemented', Code.Unimplemented));
  apiMocks.readPresences
    .mockReset()
    .mockRejectedValue(new ConnectError('unimplemented', Code.Unimplemented));
  apiMocks.listRoomAttachments.mockReset();
  apiMocks.listRoomAttachments.mockResolvedValue({ items: [], totalCount: 0, hasMore: false });
  apiMocks.refreshAssetUrls.mockReset();
  apiMocks.refreshAssetUrls.mockResolvedValue(new Map());
  apiMocks.activatePrivilegedMode.mockReset();
  apiMocks.activatePrivilegedMode.mockResolvedValue({
    privilegedMode: new PrivilegedModeState({ available: true, active: true }),
    capabilities: new ViewerCapabilities(),
    viewerPermissions: new ServerViewerPermissions()
  });
  apiMocks.deactivatePrivilegedMode.mockReset();
  apiMocks.deactivatePrivilegedMode.mockResolvedValue({
    privilegedMode: new PrivilegedModeState({ available: true, active: false }),
    capabilities: new ViewerCapabilities(),
    viewerPermissions: new ServerViewerPermissions()
  });
  apiMocks.refreshPrivilegedMode.mockReset();
  apiMocks.refreshPrivilegedMode.mockResolvedValue(new GetViewerResponse());
  apiMocks.getAuthenticatedServerState.mockResolvedValue({
    name: 'Store Event Test',
    version: 'test',
    logoUrl: null,
    bannerUrl: null,
    welcomeMessage: null,
    description: null,
    motd: null,
    pushNotificationsEnabled: false,
    vapidPublicKey: null,
    livekitUrl: null,
    videoProcessingEnabled: false,
    maxUploadSize: 25,
    maxVideoUploadSize: 25,
    messageEditWindowSeconds: 3600,
    viewerPermissions: {},
    viewerCanManageServer: false,
    viewerCanCreateRooms: false,
    viewerCanJoinRooms: false,
    viewerCanListRooms: false,
    viewerCanManageRooms: false,
    viewerCanBanRoomMembers: false,
    viewerCanPostMessages: false,
    viewerCanPostInThreads: false,
    viewerCanAttachFiles: false,
    viewerCanManageMessages: false,
    viewerCanReactToMessages: false,
    viewerCanEchoMessages: false,
    viewerCanManageRoles: false,
    viewerCanAssignRoles: false,
    viewerCanViewAdminUsers: false,
    viewerCanViewAdminSystem: false,
    viewerCanViewAdminAudit: false,
    viewerCanDeleteAnyUser: false,
    viewerCanDeleteSelf: false,
    viewerCanManageUserPermissions: false,
    viewerHasUnreadRooms: false
  });
  apiMocks.getViewerStateViaConnect.mockResolvedValue({
    user: {
      id: 'U1',
      login: 'alice',
      displayName: 'Alice',
      avatarUrl: null,
      customStatus: null,
      presenceStatus: 'ONLINE',
      hasVerifiedEmail: true,
      viewerCanDeleteAccount: true,
      lastLoginChange: null,
      settings: null
    },
    canViewAdmin: false,
    canStartDMs: true,
    canAdminViewUsers: false,
    canAdminManageAccounts: false,
    canAssignRoles: false,
    canAdminViewRoles: false,
    canAdminManageRoles: false,
    canAdminViewSystem: false,
    canAdminViewAudit: false,
    canManageUserPermissions: false
  });
  apiMocks.getCurrentUserViaConnect.mockResolvedValue({
    id: 'U1',
    login: 'alice',
    displayName: 'Alice',
    avatarUrl: null,
    customStatus: null,
    presenceStatus: 'ONLINE',
    hasVerifiedEmail: true,
    viewerCanDeleteAccount: true,
    lastLoginChange: null,
    settings: null
  });
  setRealtimeSocketFactoryForTests(() => ({
    binaryType: 'arraybuffer',
    readyState: 0,
    onopen: null,
    onmessage: null,
    onerror: null,
    onclose: null,
    send: vi.fn(),
    close: vi.fn()
  }));
});

afterEach(() => {
  for (const store of stores.splice(0)) {
    store.dispose();
  }
  eventBusManager.stopBus(registered.id);
  setRealtimeSocketFactoryForTests(null);
  setRealtimeReconnectRandomForTests(null);
  vi.restoreAllMocks();
  vi.useRealTimers();
});

describe('ServerStateStore disposal', () => {
  it('continues its cleanup when a dispose listener throws', () => {
    const store = makeStore(new FakeServerConnection([]));
    store.onDispose(() => {
      throw new Error('media failure');
    });
    const logged = vi.spyOn(console, 'error').mockImplementation(() => {});
    const reset = vi.spyOn(store.currentUser, 'reset');
    expect(() => store.dispose()).not.toThrow();
    expect(reset).toHaveBeenCalled();
    expect(logged).toHaveBeenCalled();
  });
});

describe('Pending invitee reconciliation', () => {
  it.each(['U1', 'U2'])(
    'keeps the invitee list and room window warm on a post by %s',
    async (actorId) => {
      const invitations = mockService(RoomInvitationService);
      invitations.listPendingInvitees.mockReturnValue({ invitees: [] });
      const config = fakeServer((router) => router.service(RoomInvitationService, invitations));
      const connection = new FakeServerConnection([]);
      connection.getAPI = (factory) => factory(config as never);
      const store = makeStore(connection);
      store.projection.rooms.set(
        'R1',
        new RoomWithViewerState({
          room: { id: 'R1' },
          viewerState: {
            isMember: true,
            permissions: [{ permission: 'message.read', granted: true }]
          }
        })
      );
      const room = store.rooms.messages('R1');
      const release = store.rooms.pendingInvitees('R1').retain();
      await vi.waitFor(() => expect(invitations.listPendingInvitees).toHaveBeenCalledOnce());
      const refresh = vi.spyOn(room, 'refreshCurrentWindow');
      store.realtimeProjectionHandler(
        new RealtimeProjectionUpdate({
          cursor: 'post',
          event: new RealtimeEvent({
            id: 'POST',
            actorId,
            event: { case: 'messagePosted', value: { roomId: 'R1' } }
          })
        })
      );
      await store.waitForRealtimeReconciliation();
      expect(apiMocks.readMessages).toHaveBeenCalledExactlyOnceWith('R1', ['POST'], 'post');
      expect(invitations.listPendingInvitees).toHaveBeenCalledOnce();
      expect(refresh).not.toHaveBeenCalled();
      release();
    }
  );

  it.each(['roomInvitationCreated', 'pendingInviteesChanged'] as const)(
    'refreshes only the loaded root window for %s without an open member panel',
    async (kind) => {
      const store = makeStore(new FakeServerConnection([]));
      store.projection.rooms.set(
        'R1',
        new RoomWithViewerState({
          room: { id: 'R1' },
          viewerState: {
            isMember: true,
            permissions: [{ permission: 'message.read', granted: true }]
          }
        })
      );
      const room = store.rooms.messages('R1');
      const thread = store.rooms.thread('R1', 'ROOT');
      await flushPromises(20);
      const settled = { hasOlder: false, hasNewer: false, refreshed: true, changed: true };
      const refresh = vi.spyOn(room, 'refreshCurrentWindow').mockResolvedValue(settled);
      const other = vi.spyOn(thread, 'refreshCurrentWindow').mockResolvedValue(settled);
      store.realtimeProjectionHandler(
        new RealtimeProjectionUpdate({
          cursor: 'boundary',
          event: new RealtimeEvent({
            id: 'creation',
            event: { case: kind, value: { roomId: 'R1' } } as RealtimeEvent['event']
          })
        })
      );
      await store.waitForRealtimeReconciliation();
      expect(refresh).toHaveBeenCalledWith(
        kind === 'roomInvitationCreated' ? 'creation' : null,
        false,
        'boundary',
        expect.any(Function)
      );
      expect(other).not.toHaveBeenCalled();
    }
  );

  it('uses the cursor for both event shapes and reconnect, and scrubs on room deletion', async () => {
    const store = makeStore(new FakeServerConnection([]));
    const invitees = store.rooms.pendingInvitees('R1');
    const invalidate = vi.spyOn(invitees, 'invalidate');
    const reset = vi.spyOn(invitees, 'reset');
    for (const kind of [
      'pendingInviteesChanged',
      'roomInvitationCreated',
      'roomInvitationAccepted',
      'roomInvitationDeclined'
    ] as const) {
      store.realtimeProjectionHandler(
        new RealtimeProjectionUpdate({
          cursor: kind,
          event: new RealtimeEvent({
            cursor: kind,
            event: { case: kind, value: { roomId: 'R1' } } as RealtimeEvent['event']
          })
        })
      );
      expect(invalidate).toHaveBeenLastCalledWith(kind);
    }
    await store.completeRealtimeCatchUp('reconnected');
    expect(invalidate).toHaveBeenLastCalledWith('reconnected');
    store.realtimeProjectionHandler(
      new RealtimeProjectionUpdate({
        event: new RealtimeEvent({ event: { case: 'roomDeleted', value: { roomId: 'R1' } } })
      })
    );
    expect(reset).toHaveBeenCalledWith(true);
  });
});

describe('ServerStateStore invitation expiry', () => {
  it('refreshes room and group visibility when an idle invitation expires', async () => {
    vi.useFakeTimers();
    const store = makeStore(new FakeServerConnection([]));
    store.realtimeProjectionHandler(
      new RealtimeProjectionUpdate({
        resource: roomResource([
          new RoomWithViewerState({
            room: { id: 'invited' },
            viewerState: {
              isMember: false,
              invitation: {
                id: 'invitation',
                expiresAt: Timestamp.fromDate(new Date(Date.now() + 5000))
              }
            }
          })
        ])
      })
    );
    const notification = {
      id: 'notification',
      signalKind: 'roomInvitationReceived' as const,
      invitationId: 'invitation',
      room: { id: 'invited', name: 'Room' }
    } as import('../api/notifications.js').NotificationOccurrenceItem;
    expect(store.notifications.canDisplayOccurrence(notification)).toBe(true);
    expect(
      store.notifications.canDisplayOccurrence({
        ...notification,
        signalKind: 'roomMessageReceived'
      })
    ).toBe(false);
    await vi.advanceTimersByTimeAsync(100);
    expect(apiMocks.readRealtimeResource.mock.calls.map(([family]) => family)).toContain(
      'notifications'
    );
    apiMocks.readRealtimeResource.mockClear();
    await vi.advanceTimersByTimeAsync(4899);
    expect(apiMocks.readRealtimeResource).not.toHaveBeenCalled();
    await vi.advanceTimersByTimeAsync(101);
    expect(apiMocks.readRealtimeResource.mock.calls.map(([family]) => family)).toEqual([
      'rooms',
      'roomGroups'
    ]);
    expect(store.notifications.canDisplayOccurrence(notification)).toBe(false);
    store.dispose();
  });
});

describe('ServerStateStore catch-up', () => {
  it('applies the resources of a catch-up before effects run', async () => {
    const store = makeStore(new FakeServerConnection([]));
    apiMocks.readRealtimeResource.mockImplementation(async (family) =>
      family === 'rooms'
        ? [roomResource([new RoomWithViewerState({ room: { id: 'R1', name: 'general' } })])]
        : family === 'roomGroups'
          ? [
              new RealtimeResourceUpdate({
                resource: {
                  case: 'roomGroups',
                  value: new ListRoomGroupsResponse({ groups: [{ id: 'G1', name: 'Group' }] })
                }
              })
            ]
          : []
    );
    const observed: string[] = [];
    const stop = effect(() => {
      observed.push(`${store.projection.rooms.has('R1')}:${store.projection.roomGroups.length}`);
    });
    try {
      await store.completeRealtimeCatchUp('cursor');
      expect(observed).toEqual(['false:0', 'true:1']);
    } finally {
      stop();
      apiMocks.readRealtimeResource.mockReset().mockResolvedValue([]);
    }
  });
});

describe('On-demand resources', () => {
  function createStore() {
    return makeStore(new FakeServerConnection([]), registered, undefined, undefined, {
      loading: 'on-demand'
    });
  }

  const room = (id: string) =>
    new RoomWithViewerState({
      room: { id, name: id },
      viewerState: { isMember: true, permissions: [{ permission: 'message.read', granted: true }] }
    });
  const calls = (id: string) => [
    new RealtimeResourceUpdate({
      resource: {
        case: 'activeCalls',
        value: new ListActiveCallsResponse({ calls: [{ callId: id }] })
      }
    })
  ];
  const permission = (store: ServerStateStore) =>
    store.realtimeProjectionHandler(
      new RealtimeProjectionUpdate({
        cursor: 'authority',
        event: new RealtimeEvent({ event: { case: 'viewerPermissionsChanged', value: {} } })
      })
    );

  const access = (id: string) => [
    new RealtimeResourceUpdate({ resource: roomResource([room(id)]).resource, replace: false })
  ];
  const profile = (id: string, displayName = id) =>
    new DirectoryMember({ user: { id, login: id, displayName } });
  const profiles = (user: DirectoryMember) => [
    new RealtimeResourceUpdate({
      resource: { case: 'users', value: { users: [user] } },
      replace: false
    })
  ];

  it.each([
    'rooms',
    'roomGroups',
    'activeCalls',
    'motd',
    'runtimeConfig',
    'notifications'
  ] as const)('retries a failed retained %s read before completing catch-up', async (failed) => {
    const store = createStore();
    store.roomList.retain();
    store.activeCalls.retain();
    store.serverState.retain();
    store.notifications.retain();
    apiMocks.readRealtimeResource.mockImplementation(async (family, cursor) => {
      if (family === failed && cursor === 'first') throw new Error('unavailable');
      return [];
    });

    await expect(store.completeRealtimeCatchUp('first')).rejects.toThrow('unavailable');
    await store.completeRealtimeCatchUp('retry');
    store.realtimeSync.markCaughtUp('retry');
    expect(apiMocks.readRealtimeResource).toHaveBeenCalledWith(failed, 'retry');
    expect(store.roomList.hasLoaded).toBe(true);
  });

  it('reloads an open timeline when an already loaded directory grants access', async () => {
    const store = createStore();
    store.roomList.retain();
    await store.completeRealtimeCatchUp('first');
    store.realtimeSync.markCaughtUp('first');
    const timeline = store.rooms.messages('new');
    const hydrate = vi.spyOn(timeline, 'hydrateRealtimeProjection');
    apiMocks.readRealtimeResource.mockImplementation(async (family) =>
      family === 'rooms' ? [roomResource([room('new')])] : []
    );
    store.realtimeProjectionHandler(
      new RealtimeProjectionUpdate({
        cursor: 'grant',
        event: new RealtimeEvent({ event: { case: 'roomCreated', value: { roomId: 'new' } } })
      })
    );
    await store.waitForRealtimeReconciliation();
    expect(hydrate).toHaveBeenCalledOnce();
  });

  it('refreshes only the directory on a confirmed privilege resume', async () => {
    const store = createStore();
    store.roomList.retain();
    store.activeCalls.retain();
    store.serverState.retain();
    await store.completeRealtimeCatchUp('ready');
    store.realtimeSync.markCaughtUp('ready');
    apiMocks.readRealtimeResource.mockClear();

    await store.completeRealtimeCatchUp('shield', store.realtimeSync.invalidateAuthorization());
    expect(apiMocks.readRealtimeResource.mock.calls).toEqual([
      ['rooms', 'shield'],
      ['roomGroups', 'shield']
    ]);
  });

  it('still checks open rooms on a privilege resume without a directory', async () => {
    const store = createStore();
    await store.completeRealtimeCatchUp('ready');
    store.realtimeSync.markCaughtUp('ready');
    apiMocks.readRealtimeRooms.mockResolvedValue(access('A'));
    store.rooms.messages('A');
    await store.waitForRealtimeReconciliation();
    apiMocks.readRealtimeResource.mockClear();
    apiMocks.readRealtimeRooms.mockRejectedValueOnce(new Error('timeout'));

    await expect(
      store.completeRealtimeCatchUp('shield', store.realtimeSync.invalidateAuthorization())
    ).rejects.toThrow('timeout');
    expect(apiMocks.readRealtimeResource).not.toHaveBeenCalled();
    expect(store.realtimeSync.authorizationRefreshRequired).toBe(true);
    expect(store.realtimeSync.phase).toBe('stale');
    apiMocks.readRealtimeRooms.mockClear();
    await store.completeRealtimeCatchUp('recovered');
    expect(apiMocks.readRealtimeRooms).toHaveBeenCalledOnce();
    expect(store.projection.rooms.has('A')).toBe(true);
  });

  it('reloads a cleared timeline when a permission check succeeds on retry', async () => {
    const store = createStore();
    await store.completeRealtimeCatchUp('ready');
    store.realtimeSync.markCaughtUp('ready');
    apiMocks.readRealtimeRooms.mockResolvedValue(access('A'));
    const timeline = store.rooms.messages('A');
    await store.waitForRealtimeReconciliation();
    const hydrate = vi.spyOn(timeline, 'hydrateRealtimeProjection');
    apiMocks.readRealtimeRooms.mockRejectedValueOnce(new Error('timeout'));
    permission(store);
    await expect(store.waitForRealtimeReconciliation()).rejects.toThrow('timeout');
    expect(store.projection.rooms.has('A')).toBe(false);
    await store.completeRealtimeCatchUp('recovered');
    expect(hydrate).toHaveBeenCalledOnce();
    expect(timeline.isInitialLoading).toBe(false);
  });

  it('hydrates a new member of a loaded list without fetching unrelated profiles', async () => {
    const store = createStore();
    await store.completeRealtimeCatchUp('ready');
    store.projection.users.set('alice', profile('alice'));
    apiMocks.readRealtimeRooms.mockResolvedValue(access('A'));
    apiMocks.listRoomMembers.mockResolvedValue({
      members: [],
      memberIds: ['alice'],
      totalCount: 1,
      hasMore: false
    });
    store.loadRoomMembers('A');
    await store.waitForRealtimeReconciliation();
    const members = store.rooms.members('A');
    await vi.waitFor(() => expect(members.members.map((row) => row.id)).toEqual(['alice']));
    apiMocks.readRealtimeUsers.mockClear().mockResolvedValue(profiles(profile('bob')));
    for (const [roomId, actorId] of [
      ['A', 'bob'],
      ['B', 'charlie']
    ])
      store.realtimeProjectionHandler(
        new RealtimeProjectionUpdate({
          cursor: 'join',
          event: new RealtimeEvent({
            actorId,
            event: { case: 'userJoinedRoom', value: { roomId } }
          })
        })
      );
    await store.waitForRealtimeReconciliation();
    expect(apiMocks.readRealtimeUsers).toHaveBeenCalledExactlyOnceWith(['bob'], 'join');
    expect(members.members.map((row) => row.id)).toEqual(['alice', 'bob']);
  });

  it('retries individual access after its request merged into a failed directory load', async () => {
    const store = createStore();
    await store.completeRealtimeCatchUp('ready');
    apiMocks.readRealtimeResource.mockRejectedValueOnce(new Error('directory failed'));
    apiMocks.readRealtimeRooms.mockResolvedValue(access('A'));
    store.roomList.retain();
    store.loadRoomMembers('A');
    await store.waitForRealtimeReconciliation();
    expect(apiMocks.readRealtimeRooms).not.toHaveBeenCalled();
    store.loadRoomMembers('A');
    await store.waitForRealtimeReconciliation();
    expect(apiMocks.readRealtimeRooms).toHaveBeenCalledExactlyOnceWith(new Set(['A']), 'ready');
    expect(store.projection.rooms.has('A')).toBe(true);
    expect(store.roomList.hasLoaded).toBe(false);
  });

  it.each([false, true])(
    'keeps a DM profile change during initial hydration (deactivation %s)',
    async (deactivation) => {
      const store = createStore();
      await store.completeRealtimeCatchUp('ready');
      const dm = room('D');
      dm.memberUserIds = ['bob'];
      apiMocks.readRealtimeResource.mockImplementation(async (family) =>
        family === 'rooms' ? [roomResource([dm])] : []
      );
      const first = deferred<RealtimeResourceUpdate[]>();
      apiMocks.readRealtimeUsers
        .mockClear()
        .mockReturnValueOnce(first.promise)
        .mockResolvedValueOnce(profiles(profile('bob', 'new')));
      store.roomList.retain();
      await vi.waitFor(() => expect(apiMocks.readRealtimeUsers).toHaveBeenCalledOnce());
      store.realtimeProjectionHandler(
        new RealtimeProjectionUpdate({
          cursor: 'edit',
          event: new RealtimeEvent({
            event: deactivation
              ? {
                  case: 'userAccountDeactivationChanged',
                  value: { userId: 'bob', deactivated: true }
                }
              : { case: 'userProfileChanged', value: { userId: 'bob' } }
          })
        })
      );
      await flushPromises(10);
      first.resolve(profiles(profile('bob', 'old')));
      await store.waitForRealtimeReconciliation();
      expect(apiMocks.readRealtimeUsers).toHaveBeenLastCalledWith(['bob'], 'edit');
      expect(store.projection.users.get('bob')?.user?.displayName).toBe('new');
      expect(store.projection.users.isDeactivated('bob')).toBe(deactivation);
    }
  );

  it('records presence during the first profile read without requesting another profile', async () => {
    const store = createStore();
    const read = deferred<RealtimeResourceUpdate[]>();
    apiMocks.readRealtimeUsers.mockReturnValueOnce(read.promise);
    const ready = store.completeRealtimeCatchUp('ready');
    await vi.waitFor(() => expect(apiMocks.readRealtimeUsers).toHaveBeenCalledOnce());
    store.realtimeProjectionHandler(presenceChanged('new', PresenceStatus.AWAY));
    read.resolve(
      profiles(new DirectoryMember({ user: { id: 'new', presenceStatus: PresenceStatus.ONLINE } }))
    );
    await ready;
    expect(store.presence.get('new')).toBe(PresenceStatus.AWAY);
    expect(apiMocks.readRealtimeUsers).toHaveBeenCalledOnce();
  });

  it('queues a second profile change while the first read has invalidated the cache', async () => {
    const store = createStore();
    await store.completeRealtimeCatchUp('ready');
    store.projection.users.set('alice', profile('alice'));
    const first = deferred<RealtimeResourceUpdate[]>();
    apiMocks.readRealtimeUsers
      .mockReturnValueOnce(first.promise)
      .mockResolvedValueOnce(profiles(profile('alice', 'latest')));
    for (const cursor of ['first', 'second'])
      store.realtimeProjectionHandler(
        new RealtimeProjectionUpdate({
          cursor,
          event: new RealtimeEvent({
            event: { case: 'userProfileChanged', value: { userId: 'alice' } }
          })
        })
      );
    first.resolve(profiles(profile('alice', 'old')));
    await store.waitForRealtimeReconciliation();
    expect(apiMocks.readRealtimeUsers).toHaveBeenLastCalledWith(['alice'], 'second');
    expect(store.projection.users.get('alice')?.user?.displayName).toBe('latest');
  });

  it.each([false, true])(
    'retries missing access on use after a read failure (directory %s)',
    async (directory) => {
      const store = createStore();
      await store.completeRealtimeCatchUp('ready');
      const error = new Error('timeout');
      const log = vi.spyOn(console, 'error').mockImplementation(() => {});
      apiMocks.readRealtimeRooms.mockResolvedValue(access('A'));
      if (directory) {
        apiMocks.readRealtimeResource.mockRejectedValueOnce(error);
        store.roomList.retain();
      } else {
        apiMocks.readRealtimeRooms.mockRejectedValueOnce(error);
        store.loadRoomMembers('A');
      }
      await store.waitForRealtimeReconciliation();
      if (directory) expect(store.roomList.error).toBe(error);
      else expect(log).toHaveBeenCalled();
      store.loadRoomMembers('A');
      await store.waitForRealtimeReconciliation();
      expect(store.projection.rooms.has('A')).toBe(true);
      expect(apiMocks.readRealtimeRooms).toHaveBeenCalledTimes(directory ? 1 : 2);
    }
  );

  it.each([false, true])(
    'finishes a destination read across a permission change (directory %s)',
    async (directory) => {
      const store = createStore();
      await store.completeRealtimeCatchUp('ready');
      store.realtimeSync.markCaughtUp('ready');
      const first = deferred<RealtimeResourceUpdate[]>();
      apiMocks.readRealtimeResource.mockImplementation(async (family) =>
        family === 'rooms' ? [roomResource([room('A')])] : []
      );
      apiMocks.readRealtimeRooms.mockResolvedValue(access('A'));
      if (directory) apiMocks.readRealtimeResource.mockReturnValueOnce(first.promise);
      else apiMocks.readRealtimeRooms.mockReturnValueOnce(first.promise);
      const release = directory ? store.roomList.retain() : undefined;
      const pending = store.ensureRoomAvailable('A');
      await vi.waitFor(() =>
        expect(
          directory ? apiMocks.readRealtimeResource : apiMocks.readRealtimeRooms
        ).toHaveBeenCalledWith(directory ? 'rooms' : new Set(['A']), 'ready')
      );
      permission(store);
      first.resolve(access('stale'));
      await expect(pending).resolves.toBeUndefined();
      await store.waitForRealtimeReconciliation();
      expect(store.projection.rooms.has('stale')).toBe(false);
      if (directory) expect(store.roomList.hasLoaded).toBe(true);
      release?.();
    }
  );

  it.each([false, true])(
    'finishes destination reads when directory demand changes (initially retained %s)',
    async (retained) => {
      const store = createStore();
      await store.completeRealtimeCatchUp('ready');
      const first = deferred<RealtimeResourceUpdate[]>();
      apiMocks.readRealtimeRooms.mockResolvedValue(access('A'));
      apiMocks.readRealtimeResource.mockImplementation(async (family) =>
        family === 'rooms' ? [roomResource([room('A')])] : []
      );
      if (retained) apiMocks.readRealtimeResource.mockReturnValueOnce(first.promise);
      else apiMocks.readRealtimeRooms.mockReturnValueOnce(first.promise);
      const release = retained ? store.roomList.retain() : undefined;
      const pending = store.ensureRoomAvailable('A');
      await vi.waitFor(() =>
        expect(
          retained ? apiMocks.readRealtimeResource : apiMocks.readRealtimeRooms
        ).toHaveBeenCalledWith(retained ? 'rooms' : new Set(['A']), 'ready')
      );
      if (release) release();
      else store.roomList.retain();
      first.resolve(access('A'));
      await expect(pending).resolves.toBeUndefined();
      expect(store.projection.rooms.has('A')).toBe(true);
    }
  );

  it('uses the access row to resolve mentions without a directory, then drops it on eviction', async () => {
    const store = makeStore(new FakeServerConnection([]), registered, undefined, undefined, {
      loading: 'on-demand',
      keepRecent: { rooms: 1, threads: 1 }
    });
    await store.completeRealtimeCatchUp('ready');
    apiMocks.readRealtimeRooms.mockImplementation(async (ids) => [
      new RealtimeResourceUpdate({
        resource: roomResource([...ids].map(room)).resource,
        replace: false
      })
    ]);
    apiMocks.listRoomMembers.mockClear();
    apiMocks.listRoomMembers.mockResolvedValue({
      members: [],
      memberIds: ['alice'],
      totalCount: 1,
      hasMore: false
    });
    store.projection.users.set(
      'alice',
      new DirectoryMember({ user: { id: 'alice', login: 'alice' } })
    );
    const members = store.rooms.members('one');
    const release = members.retainMentions(['alice']);
    expect(apiMocks.listRoomMembers).not.toHaveBeenCalled();
    await store.waitForRealtimeReconciliation();
    await vi.waitFor(() => expect(members.mentionMembers.map((row) => row.id)).toEqual(['alice']));
    release();
    store.loadRoomMembers('two');
    await store.waitForRealtimeReconciliation();
    expect([...store.projection.rooms.keys()]).toEqual(['two']);
    expect(store.rooms.members('two').hasRequestedList).toBe(true);
    await store.ensureRoomAvailable('three');
    expect(apiMocks.readRealtimeRooms).toHaveBeenLastCalledWith(new Set(['three']), 'ready');
  });

  it('rechecks open rooms when the directory is released during a permission read', async () => {
    const store = createStore();
    const release = store.roomList.retain();
    await store.completeRealtimeCatchUp('ready');
    store.rooms.members('open');
    const list = deferred<RealtimeResourceUpdate[]>();
    apiMocks.readRealtimeResource.mockImplementation(async (family) =>
      family === 'rooms' ? list.promise : []
    );
    permission(store);
    await vi.waitFor(() =>
      expect(apiMocks.readRealtimeResource).toHaveBeenCalledWith('rooms', 'authority')
    );
    release();
    apiMocks.readRealtimeRooms.mockResolvedValue([roomResource([room('open')])]);
    list.resolve([roomResource([room('other')])]);
    await store.waitForRealtimeReconciliation();
    expect(apiMocks.readRealtimeRooms).toHaveBeenCalledWith(new Set(['open']), 'authority');
    expect([...store.projection.rooms.keys()]).toEqual(['open']);
  });

  it('loads the emoji catalogue on retain and drops it on release', async () => {
    const store = createStore();
    await store.completeRealtimeCatchUp('ready');
    expect(store.customEmojis.status).toBe('idle');
    const release = store.customEmojis.retain();
    await vi.waitFor(() => expect(store.customEmojis.status).toBe('complete'));
    release();
    expect(store.customEmojis.status).toBe('idle');
  });

  it('repairs retained room resources across a warm snapshot', async () => {
    const store = createStore();
    const files = vi.spyOn(store.rooms.files('R1'), 'refreshRetained');
    const pins = vi.spyOn(store.rooms.pins('R1'), 'reset');
    const notice = vi.spyOn(store.rooms.notice('R1'), 'invalidate');
    store.projection.rooms.set('R1', room('R1'));
    apiMocks.readRealtimeRooms.mockResolvedValue([roomResource([room('R1')])]);
    store.realtimeSync.markCaughtUp('live');
    store.realtimeProjectionHandler(
      new RealtimeProjectionUpdate({ reset: true, retainView: true })
    );
    await store.completeRealtimeCatchUp('gap');
    expect(files).toHaveBeenCalledOnce();
    expect(pins).toHaveBeenCalledWith({ rehydrateRetained: true });
    expect(notice).toHaveBeenCalledWith('gap');
  });

  it('skips unused snapshot rows, lists and unrelated hints even during permission checks', async () => {
    const store = createStore();
    store.realtimeProjectionHandler(
      new RealtimeProjectionUpdate({ reset: true, privacyReset: true })
    );
    store.realtimeProjectionHandler(
      new RealtimeProjectionUpdate({ resource: roomResource([room('other')]) })
    );
    store.realtimeProjectionHandler(new RealtimeProjectionUpdate({ resource: calls('hidden')[0] }));
    await store.completeRealtimeCatchUp('cold');
    expect(store.projection.rooms.size).toBe(0);
    expect(store.projection.activeCalls).toEqual([]);
    expect(store.roomList.isLoading).toBe(false);
    expect(store.roomList.hasLoaded).toBe(false);
    expect(apiMocks.readRealtimeResource.mock.calls.map(([family]) => family)).toEqual([
      'server',
      'viewer'
    ]);
    apiMocks.readRealtimeResource.mockClear();
    apiMocks.readRealtimeUsers.mockClear();
    for (const event of [
      new RealtimeEvent({ event: { case: 'messagePosted', value: { roomId: 'other' } } }),
      new RealtimeEvent({ event: { case: 'userProfileChanged', value: { userId: 'other' } } }),
      new RealtimeEvent({ event: { case: 'customEmojiDeleted', value: { name: 'gone' } } }),
      new RealtimeEvent({ event: { case: 'serverMotdChanged', value: {} } }),
      new RealtimeEvent({ event: { case: 'roleCreated', value: {} } })
    ])
      store.realtimeProjectionHandler(new RealtimeProjectionUpdate({ event, cursor: 'post' }));
    permission(store);
    await store.waitForRealtimeReconciliation();
    expect(apiMocks.readRealtimeResource.mock.calls.map(([family]) => family)).toEqual(['viewer']);
    expect(apiMocks.readRealtimeRooms).not.toHaveBeenCalled();
    expect(apiMocks.readRealtimeUsers).not.toHaveBeenCalled();
    expect(store.mentionRoles.status).toBe('idle');
  });

  async function connectedRoom() {
    const store = createStore();
    const state = {
      motd: 'Welcome',
      livekitUrl: 'wss://calls.example.test',
      rooms: [room('A')],
      call: ''
    };
    apiMocks.readRealtimeResource.mockImplementation(async (family) => {
      switch (family) {
        case 'rooms':
          return [roomResource(state.rooms)];
        case 'motd':
          return [
            new RealtimeResourceUpdate({
              resource: { case: 'motd', value: new GetMotdResponse({ motd: state.motd }) }
            })
          ];
        case 'runtimeConfig':
          return [
            new RealtimeResourceUpdate({
              resource: {
                case: 'runtimeConfig',
                value: new GetRuntimeConfigResponse({ runtime: { livekitUrl: state.livekitUrl } })
              }
            })
          ];
        case 'activeCalls':
          return state.call
            ? calls(state.call)
            : [
                new RealtimeResourceUpdate({
                  resource: { case: 'activeCalls', value: new ListActiveCallsResponse() }
                })
              ];
        default:
          return [];
      }
    });
    store.roomList.retain();
    const releaseCalls = store.activeCalls.retain();
    const releaseState = store.serverState.retain();
    await store.completeRealtimeCatchUp('first');
    store.realtimeSync.markCaughtUp('first');
    apiMocks.readRealtimeResource.mockClear();
    const reads = () => apiMocks.readRealtimeResource.mock.calls.map(([family]) => family);
    return { store, state, reads, releaseCalls, releaseState };
  }

  it.each([false, true])(
    'reuses the MOTD and empty call list only on resume (poll %s)',
    async (poll) => {
      const { store, state, reads } = await connectedRoom();
      const other = room('not-joined');
      other.viewerState!.isMember = false;
      state.rooms.push(other);
      await refreshLayout(store);
      expect(store.projection.rooms.has('not-joined')).toBe(true);
      apiMocks.readRealtimeResource.mockClear();
      await store.completeRealtimeCatchUp('resume', undefined, poll);
      expect(reads().sort()).toEqual(['roomGroups', 'rooms', 'runtimeConfig', 'server', 'viewer']);
      expect(store.projection.serverState?.motd).toBe('Welcome');
      store.realtimeProjectionHandler(
        new RealtimeProjectionUpdate({ reset: true, retainView: true })
      );
      await store.completeRealtimeCatchUp('gap');
      expect(reads()).toContain('motd');
      expect(reads()).toContain('activeCalls');
    }
  );

  async function refreshLayout(store: ServerStateStore) {
    store.realtimeProjectionHandler(
      new RealtimeProjectionUpdate({
        cursor: 'layout',
        event: new RealtimeEvent({ event: { case: 'roomLayoutChanged', value: {} } })
      })
    );
    await store.waitForRealtimeReconciliation();
  }

  it('checks for calls started while access was lost between catch-ups', async () => {
    const { store, state, reads } = await connectedRoom();
    state.rooms = [];
    await refreshLayout(store);
    expect(store.projection.rooms.has('A')).toBe(false);
    state.rooms = [room('A')];
    state.call = 'started-while-hidden';
    apiMocks.readRealtimeResource.mockClear();
    await store.completeRealtimeCatchUp('resume');
    expect(reads()).toContain('activeCalls');
    expect(store.projection.activeCalls[0]?.callId).toBe(state.call);
  });

  it('reads a replayed announcement once and keeps runtime settings independent', async () => {
    const { store, state, reads } = await connectedRoom();
    state.motd = 'New announcement';
    store.realtimeProjectionHandler(
      new RealtimeProjectionUpdate({
        cursor: 'change',
        event: new RealtimeEvent({ event: { case: 'serverMotdChanged', value: {} } })
      })
    );
    await store.waitForRealtimeReconciliation();
    expect(reads()).toEqual(['motd']);
    await store.completeRealtimeCatchUp('resume');
    expect(reads().filter((f) => f === 'motd')).toHaveLength(1);
    expect(store.projection.serverState?.motd).toBe(state.motd);
  });

  it('replays a call start and rechecks a populated list on resume', async () => {
    const { store, state, reads } = await connectedRoom();
    state.call = 'started';
    store.realtimeProjectionHandler(
      new RealtimeProjectionUpdate({
        cursor: 'start',
        event: new RealtimeEvent({
          event: { case: 'voiceCallStarted', value: { roomId: 'A', callId: state.call } }
        })
      })
    );
    await store.waitForRealtimeReconciliation();
    expect(store.projection.activeCalls[0]?.callId).toBe(state.call);
    state.call = '';
    await store.completeRealtimeCatchUp('resume');
    expect(reads().filter((f) => f === 'activeCalls')).toHaveLength(2);
    expect(store.projection.activeCalls).toEqual([]);
  });

  it.each(['membership', 'deployment', 'local change'])(
    'reloads calls after a silent %s change',
    async (change) => {
      const { store, state, reads } = await connectedRoom();
      if (change === 'membership') state.rooms.push(room('B'));
      if (change === 'deployment') state.livekitUrl = 'wss://other.example.test';
      if (change === 'local change') store.projection.activeCalls = [];
      state.call = 'already-active';
      await store.completeRealtimeCatchUp('resume');
      expect(reads()).toContain('activeCalls');
      expect(store.projection.activeCalls[0]?.callId).toBe(state.call);
      expect(store.projection.serverState?.runtime?.livekitUrl).toBe(state.livekitUrl);
    }
  );

  it('does not treat a local removal during catch-up as an empty server response', async () => {
    const { store, state, reads } = await connectedRoom();
    const held = deferred<RealtimeResourceUpdate[]>();
    const read = apiMocks.readRealtimeResource.getMockImplementation()!;
    apiMocks.readRealtimeResource.mockImplementation((family, cursor) =>
      family === 'viewer' ? held.promise : read(family, cursor)
    );
    const resumed = store.completeRealtimeCatchUp('resume');
    store.projection.activeCalls = [];
    held.resolve([]);
    await resumed;
    state.call = 'still-active';
    await store.completeRealtimeCatchUp('retry');
    expect(reads()).toContain('activeCalls');
    expect(store.projection.activeCalls[0]?.callId).toBe(state.call);
  });

  it('retries a failed runtime read without losing the loaded announcement', async () => {
    const { store } = await connectedRoom();
    const read = apiMocks.readRealtimeResource.getMockImplementation()!;
    const failure = new Error('runtime unavailable');
    apiMocks.readRealtimeResource.mockImplementation(async (family, cursor) => {
      if (family === 'runtimeConfig') throw failure;
      return read(family, cursor);
    });
    await expect(store.completeRealtimeCatchUp('resume')).rejects.toThrow(failure);
    expect(store.serverState.error).toBe(failure);
    expect(store.projection.serverState?.motd).toBe('Welcome');
    apiMocks.readRealtimeResource.mockImplementation(read);
    await store.completeRealtimeCatchUp('retry');
    expect(store.serverState.error).toBeNull();
  });

  it('does not commit a newly visible room until its calls are verified', async () => {
    const { store, state } = await connectedRoom();
    state.rooms.push(room('B'));
    const read = apiMocks.readRealtimeResource.getMockImplementation()!;
    apiMocks.readRealtimeResource.mockImplementation(async (family, cursor) => {
      if (family === 'activeCalls') throw new Error('call check failed');
      return read(family, cursor);
    });
    await expect(store.completeRealtimeCatchUp('resume')).rejects.toThrow('call check failed');
    expect(store.realtimeSync.resumeCursor).toBe('first');
    apiMocks.readRealtimeResource.mockImplementation(read);
    state.call = 'restored';
    await store.completeRealtimeCatchUp('retry');
    expect(store.projection.activeCalls[0]?.callId).toBe('restored');
  });

  it('loads both server resources and calls again after release', async () => {
    const { store, releaseCalls, releaseState, reads } = await connectedRoom();
    releaseCalls();
    releaseState();
    store.serverState.retain();
    store.activeCalls.retain();
    await store.waitForRealtimeReconciliation();
    expect(reads().sort()).toEqual(['activeCalls', 'motd', 'runtimeConfig']);
  });

  it('shares calls and runtime settings, refreshes across a gap and stops on last release', async () => {
    const store = createStore();
    let id = 'first';
    apiMocks.readRealtimeResource.mockImplementation(async (family) =>
      family === 'activeCalls'
        ? calls(id)
        : family === 'motd'
          ? [
              new RealtimeResourceUpdate({
                resource: { case: 'motd', value: new GetMotdResponse() }
              })
            ]
          : []
    );
    const a = store.activeCalls.retain(),
      b = store.activeCalls.retain(),
      state = store.serverState.retain();
    expect(store.activeCalls.loading).toBe(true);
    await store.completeRealtimeCatchUp('first');
    expect(store.activeCalls.loading).toBe(false);
    expect(store.projection.activeCalls[0].callId).toBe('first');
    expect(store.projection.serverState).not.toBeNull();
    a();
    a();
    state();
    expect(store.projection.serverState).toBeNull();
    id = 'second';
    store.realtimeProjectionHandler(
      new RealtimeProjectionUpdate({ reset: true, retainView: true })
    );
    await store.completeRealtimeCatchUp('second');
    expect(store.projection.activeCalls[0].callId).toBe('second');
    b();
    expect(store.projection.activeCalls).toEqual([]);
    store.dispose();
    store.activeCalls.retain();
    expect(store.activeCalls.loading).toBe(false);
  });

  it('discards late calls and isolates a failed first read from cursor reconciliation', async () => {
    const store = createStore();
    await store.completeRealtimeCatchUp('first');
    const list = deferred<RealtimeResourceUpdate[]>();
    apiMocks.readRealtimeResource.mockReturnValueOnce(list.promise);
    const release = store.activeCalls.retain();
    await vi.waitFor(() =>
      expect(apiMocks.readRealtimeResource).toHaveBeenCalledWith('activeCalls', 'first')
    );
    release();
    const error = new Error('unavailable');
    apiMocks.readRealtimeResource.mockRejectedValueOnce(error);
    store.activeCalls.retain();
    list.resolve(calls('late'));
    await store.waitForRealtimeReconciliation();
    expect(store.activeCalls.error).toBe(error);
    expect(store.projection.activeCalls).toEqual([]);
    expect(store.activeCalls.loading).toBe(false);
  });

  it('keeps individual access after directory release and rechecks it on resume', async () => {
    const store = createStore();
    apiMocks.readRealtimeResource.mockImplementation(async (family) =>
      family === 'rooms' ? [roomResource([room('A'), room('B')])] : []
    );
    const release = store.roomList.retain();
    expect(store.roomList.isLoading).toBe(true);
    await store.completeRealtimeCatchUp('one');
    store.realtimeSync.markCaughtUp('one');
    expect(store.roomList.rooms.map((row) => row.id)).toEqual(['A', 'B']);
    const timeline = store.rooms.messages('A');
    const lost = vi.fn();
    store.onRoomAccessLost(lost);
    release();
    expect(lost).not.toHaveBeenCalled();
    expect(store.rooms.messages('A')).toBe(timeline);
    expect([...store.projection.rooms.keys()]).toEqual(['A']);
    expect(store.roomList.rooms).toEqual([]);
    apiMocks.readRealtimeRooms.mockResolvedValue([
      new RealtimeResourceUpdate({
        resource: { case: 'rooms', value: new ListRoomsResponse() },
        replace: false,
        removedRoomIds: ['A']
      })
    ]);
    await store.completeRealtimeCatchUp('two');
    expect(apiMocks.readRealtimeRooms).toHaveBeenCalledWith(new Set(['A']), 'two');
    expect(lost).toHaveBeenCalled();
    expect(store.projection.rooms.size).toBe(0);
  });

  it('batches opened rooms including thread-only access, then fails closed on a permission error', async () => {
    const store = createStore();
    await store.completeRealtimeCatchUp('one');
    apiMocks.readRealtimeRooms.mockResolvedValue([roomResource([room('A'), room('B')])]);
    store.rooms.members('A');
    store.rooms.thread('B', 'root');
    await store.waitForRealtimeReconciliation();
    expect(apiMocks.readRealtimeRooms).toHaveBeenCalledExactlyOnceWith(new Set(['A', 'B']), 'one');
    expect(store.projection.rooms.get('A')?.viewerState?.isMember).toBe(true);
    expect(store.roomList.rooms).toEqual([]);
    apiMocks.readRealtimeRooms.mockRejectedValueOnce(new Error('access check'));
    permission(store);
    await expect(store.waitForRealtimeReconciliation()).rejects.toThrow('access check');
    expect(store.projection.rooms.size).toBe(0);
  });

  const page = (unreadCount: number) => [
    new RealtimeResourceUpdate({
      resource: {
        case: 'notifications',
        value: new ListNotificationOccurrencesResponse({ unreadCount })
      }
    })
  ];
  const hint = (store: ServerStateStore) =>
    store.realtimeProjectionHandler(
      new RealtimeProjectionUpdate({
        event: new RealtimeEvent({ event: { case: 'notificationOccurrencesChanged', value: {} } })
      })
    );
  const reads = () =>
    apiMocks.readRealtimeResource.mock.calls.filter(([family]) => family === 'notifications');

  it('stops loading on disposal even with outstanding consumers', () => {
    const store = createStore();
    const release = store.notifications.retain();
    store.dispose();
    expect(store.notifications.loading).toBe(false);
    release();
    store.notifications.retain();
    expect(store.notifications.loading).toBe(false);
  });

  it('discards a permission read after the last release', async () => {
    const store = createStore();
    const release = store.notifications.retain();
    const list = deferred<RealtimeResourceUpdate[]>();
    apiMocks.readRealtimeResource.mockImplementation(async (family) =>
      family === 'notifications' ? list.promise : []
    );
    store.realtimeProjectionHandler(
      new RealtimeProjectionUpdate({
        event: new RealtimeEvent({ event: { case: 'viewerPermissionsChanged', value: {} } })
      })
    );
    await vi.waitFor(() => expect(reads()).toHaveLength(1));
    release();
    list.resolve(page(9));
    await store.waitForRealtimeReconciliation();
    expect(store.notifications.unreadNotificationCount).toBe(0);
    expect(store.notifications.hasLoaded).toBe(false);
  });

  it('still blocks cursor advancement when an event read fails', async () => {
    const store = createStore();
    store.notifications.retain();
    apiMocks.readRealtimeResource.mockImplementation(async (family) =>
      family === 'notifications' ? page(1) : []
    );
    await store.completeRealtimeCatchUp('ready');
    vi.spyOn(console, 'error').mockImplementation(() => {});
    apiMocks.readRealtimeResource.mockRejectedValueOnce(new Error('hint failed'));
    hint(store);
    await expect(store.waitForRealtimeReconciliation()).rejects.toThrow('hint failed');
  });

  it('skips catch-up, hints and safety reads until retained and shares demand across consumers', async () => {
    const store = createStore();
    const safety = vi.mocked(createNotificationAPI).mock.results.at(-1)!.value
      .listNotificationOccurrences;
    apiMocks.readRealtimeResource.mockImplementation(async (family) =>
      family === 'notifications' ? page(3) : []
    );
    await store.completeRealtimeCatchUp('quiet');
    hint(store);
    await store.reconcileNotifications();
    await store.waitForRealtimeReconciliation();
    expect(safety).not.toHaveBeenCalled();
    expect(reads()).toEqual([]);
    const release = store.notifications.retain();
    const other = store.notifications.retain();
    expect(store.notifications.loading).toBe(true);
    await store.waitForRealtimeReconciliation();
    expect(reads()).toEqual([['notifications', 'quiet']]);
    expect(store.notifications.unreadNotificationCount).toBe(3);
    release();
    release();
    await store.completeRealtimeCatchUp('resume');
    expect(reads().at(-1)).toEqual(['notifications', 'resume']);
    other();
    expect(store.notifications.hasLoaded).toBe(false);
    expect(store.notifications.loading).toBe(false);
    expect(store.notifications.unreadNotificationCount).toBe(0);
    hint(store);
    await store.completeRealtimeCatchUp('again');
    expect(reads()).toHaveLength(2);
  });

  it('waits for the first boundary, then follows a hint received during the load', async () => {
    const store = createStore();
    const first = deferred<RealtimeResourceUpdate[]>();
    store.notifications.retain();
    expect(reads()).toEqual([]);
    apiMocks.readRealtimeResource.mockImplementation(async (family) =>
      family !== 'notifications' ? [] : reads().length === 1 ? first.promise : page(4)
    );
    const caughtUp = store.completeRealtimeCatchUp('start');
    await vi.waitFor(() => expect(reads()).toHaveLength(1));
    hint(store);
    first.resolve(page(2));
    await caughtUp;
    expect(reads()).toHaveLength(2);
    expect(store.notifications.unreadNotificationCount).toBe(4);
  });

  it('loads at the current boundary when retained during catch-up', async () => {
    const store = createStore();
    const other = deferred<RealtimeResourceUpdate[]>();
    apiMocks.readRealtimeResource.mockImplementation(async (family) =>
      family === 'server' ? other.promise : family === 'notifications' ? page(2) : []
    );
    const caughtUp = store.completeRealtimeCatchUp('during');
    store.notifications.retain();
    other.resolve([]);
    await caughtUp;
    expect(reads()).toEqual([['notifications', 'during']]);
    expect(store.notifications.unreadNotificationCount).toBe(2);
  });

  it('discards obsolete reads after release and isolates a failed first load', async () => {
    const store = createStore();
    await store.completeRealtimeCatchUp('ready');
    const first = deferred<RealtimeResourceUpdate[]>();
    const error = new Error('unavailable');
    apiMocks.readRealtimeResource.mockReturnValueOnce(first.promise).mockRejectedValueOnce(error);
    const release = store.notifications.retain();
    await vi.waitFor(() => expect(reads()).toHaveLength(1));
    release();
    store.notifications.retain();
    first.resolve(page(42));
    await store.waitForRealtimeReconciliation();
    expect(store.notifications.unreadNotificationCount).toBe(0);
    expect(store.notifications.error).toBe(error);
    expect(store.notifications.loading).toBe(false);
    apiMocks.readRealtimeResource.mockResolvedValueOnce(page(5));
    hint(store);
    await store.waitForRealtimeReconciliation();
    expect(store.notifications.unreadNotificationCount).toBe(5);
    expect(store.notifications.error).toBeNull();
  });
});

describe('ServerStateStore notification reconciliation', () => {
  const minute = 60_000;

  /** A store whose last notification read just succeeded, and its list-read mock. */
  function reconcilingStore(status: ConnectionStatus) {
    vi.useFakeTimers();
    const connection = new FakeServerConnection([]);
    connection.status = status;
    const store = makeStore(connection);
    const listReads = vi.mocked(createNotificationAPI).mock.results.at(-1)!.value
      .listNotificationOccurrences as ReturnType<typeof vi.fn>;
    store.realtimeProjectionHandler(
      new RealtimeProjectionUpdate({
        resource: new RealtimeResourceUpdate({
          resource: { case: 'notifications', value: new ListNotificationOccurrencesResponse() }
        })
      })
    );
    return { connection, store, listReads };
  }

  /** Run the host's interval for `minutes` ticks. */
  async function tick(store: ServerStateStore, minutes: number) {
    for (let index = 0; index < minutes; index++) {
      await vi.advanceTimersByTimeAsync(minute);
      await store.reconcileNotifications();
    }
  }

  it('does not read while the live socket is caught up, until the safety interval', async () => {
    const { store, listReads } = reconcilingStore('connected');
    store.realtimeSync.markCaughtUp('cursor');

    await tick(store, 4);
    expect(listReads).not.toHaveBeenCalled();

    await tick(store, 1);
    expect(listReads).toHaveBeenCalledOnce();

    // The safety read starts the next interval.
    await tick(store, 4);
    expect(listReads).toHaveBeenCalledOnce();
    await tick(store, 1);
    expect(listReads).toHaveBeenCalledTimes(2);
  });

  it('restarts the safety interval after each realtime notification read', async () => {
    const { store, listReads } = reconcilingStore('connected');
    store.realtimeSync.markCaughtUp('cursor');
    apiMocks.readRealtimeResource.mockImplementation(async (family) =>
      family === 'notifications'
        ? [
            new RealtimeResourceUpdate({
              resource: { case: 'notifications', value: new ListNotificationOccurrencesResponse() }
            })
          ]
        : []
    );
    try {
      await tick(store, 4);
      // A reconnect reads the list immediately at its caught_up.
      await store.completeRealtimeCatchUp('cursor-2');
      expect(apiMocks.readRealtimeResource).toHaveBeenCalledWith('notifications', 'cursor-2');
      store.realtimeSync.markCaughtUp('cursor-2');
      await tick(store, 4);
      expect(listReads).not.toHaveBeenCalled();
      await tick(store, 1);
      expect(listReads).toHaveBeenCalledOnce();
    } finally {
      apiMocks.readRealtimeResource.mockReset().mockResolvedValue([]);
    }
  });

  it('reads on the next tick when the socket leaves the caught-up state', async () => {
    const { connection, store, listReads } = reconcilingStore('connected');
    store.realtimeSync.markCaughtUp('cursor');
    await tick(store, 2);
    expect(listReads).not.toHaveBeenCalled();

    connection.status = 'connecting';
    await tick(store, 1);
    expect(listReads).toHaveBeenCalledOnce();
  });

  it('reads on the next tick while authority is stale on a connected socket', async () => {
    const { store, listReads } = reconcilingStore('connected');
    store.realtimeSync.markCaughtUp('cursor');
    store.realtimeSync.markStale();
    await tick(store, 1);
    expect(listReads).toHaveBeenCalledOnce();
  });

  it.each(['disconnected', 'connecting'] as const)(
    'reads on every tick while %s',
    async (status) => {
      const { store, listReads } = reconcilingStore(status);
      await tick(store, 3);
      expect(listReads).toHaveBeenCalledTimes(3);
    }
  );

  it('still skips a read that is only seconds old while disconnected', async () => {
    const { store, listReads } = reconcilingStore('disconnected');
    await vi.advanceTimersByTimeAsync(4_000);
    await store.reconcileNotifications();
    expect(listReads).not.toHaveBeenCalled();
  });

  it('reads on every tick while the server is dormant', async () => {
    // Inactive polls run one server at a time and carry no hints.
    const { store, listReads } = reconcilingStore('dormant');
    await tick(store, 3);
    expect(listReads).toHaveBeenCalledTimes(3);
  });

  it('reads at once after a failed read, even while live', async () => {
    const { store, listReads } = reconcilingStore('connected');
    store.realtimeSync.markCaughtUp('cursor');
    listReads.mockRejectedValueOnce(new Error('unavailable'));
    vi.spyOn(console, 'error').mockImplementation(() => {});
    await store.notifications.reconcile();
    expect(listReads).toHaveBeenCalledOnce();
    await tick(store, 1);
    expect(listReads).toHaveBeenCalledTimes(2);
  });
});

describe('ServerStateStore viewer', () => {
  it('loads the viewer with the connection renewal hook', async () => {
    const connection = new FakeServerConnection([]);
    const store = makeStore(connection);

    await store.currentUser.load();

    expect(apiMocks.getCurrentUserViaConnect).toHaveBeenCalledWith(
      expect.objectContaining({
        serverId: registered.id,
        renewBearerToken: connection.renewBearerToken
      })
    );
  });

  it('falls back to the saved session ID for display before the account loads', () => {
    const store = makeStore(new FakeServerConnection([]));

    expect(store.viewerId).toBe('U1');
    expect(store.accountId).toBeNull();
  });

  it('keeps the accepted account while verification is invalidated for reauthentication', () => {
    const store = makeStore(new FakeServerConnection([]), { ...registered, userId: null });
    store.currentUser.accept({ id: 'U1', login: 'alice' } as NonNullable<
      typeof store.currentUser.user
    >);

    store.currentUser.invalidateVerification();

    expect(store.currentUser.verifiedUserId).toBeNull();
    expect(store.accountId).toBe('U1');
    expect(store.viewerId).toBe('U1');
  });
});

describe('ServerStateStore projected server state', () => {
  it('reads runtime settings and active calls from realtime resources', () => {
    const store = makeStore(new FakeServerConnection([]));
    const publish = (resource: RealtimeResourceUpdate['resource']) =>
      store.realtimeProjectionHandler(
        new RealtimeProjectionUpdate({ resource: new RealtimeResourceUpdate({ resource }) })
      );

    publish({
      case: 'runtimeConfig',
      value: new GetRuntimeConfigResponse({
        runtime: new ServerRuntimeConfig({ livekitUrl: 'wss://livekit.example.test' })
      })
    });
    publish({
      case: 'activeCalls',
      value: new ListActiveCallsResponse({
        calls: [
          new ActiveCall({
            room: new RoomSummary({ id: 'R1' }),
            callId: 'call-1',
            participants: [new CallParticipant({ user: new User({ id: 'U1' }) })]
          })
        ]
      })
    });

    expect(store.serverInfo.livekitUrl).toBe('wss://livekit.example.test');
    expect(store.projection.activeCalls.map((call) => call.room?.id)).toEqual(['R1']);
    expect(
      store.projection.activeCalls[0]?.participants.map((participant) => participant.user?.id)
    ).toEqual(['U1']);

    publish({ case: 'activeCalls', value: new ListActiveCallsResponse({ calls: [] }) });

    expect(store.projection.activeCalls).toEqual([]);
  });
});

describe('ServerStateStore permissions', () => {
  function adminViewer(userId: string): GetViewerResponse {
    return new GetViewerResponse({
      user: new ViewerUser({ profile: new User({ id: userId }) }),
      capabilities: new ViewerCapabilities({
        grants: [new CapabilityGrant({ capability: 'admin.view-system', granted: true })]
      }),
      viewerPermissions: new ServerViewerPermissions({
        permissions: [new PermissionGrant({ permission: 'server.manage', granted: true })]
      })
    });
  }

  it('stays unloaded while the viewer projection belongs to another account', () => {
    const store = makeStore(new FakeServerConnection([]));
    store.currentUser.user = { id: 'U1' } as typeof store.currentUser.user;
    store.projection.viewer = adminViewer('U2');

    expect(store.permissions.loaded).toBe(false);
    expect(store.permissions.canAdminViewSystem).toBe(false);
    expect(store.permissions.canManageServer).toBe(false);
  });

  it('loads from the viewer projection of the accepted account', () => {
    const store = makeStore(new FakeServerConnection([]));
    store.projection.viewer = adminViewer('U1');
    expect(store.permissions.loaded).toBe(false);

    store.currentUser.user = { id: 'U1' } as typeof store.currentUser.user;

    expect(store.permissions.loaded).toBe(true);
    expect(store.permissions.canAdminViewSystem).toBe(true);
    expect(store.permissions.canManageServer).toBe(true);
    expect(store.permissions.canManageRooms).toBe(false);
  });

  it('reuses the preview until the viewer or accepted account changes', () => {
    const store = makeStore(new FakeServerConnection([]));
    store.currentUser.user = { id: 'U1' } as typeof store.currentUser.user;
    const viewer = adminViewer('U1');
    viewer.privilegedMode = new PrivilegedModeState({
      available: true,
      roleSelection: {
        permissionPreview: {
          basis: PrivilegedPermissionPreview_Basis.ALL_PROTECTED_ROLES_ACTIVE,
          viewerPermissions: viewer.viewerPermissions
        }
      }
    });
    store.projection.viewer = viewer;
    const preview = store.privilegedPermissionPreview;
    expect(preview?.permissions.canManageServer).toBe(true);
    expect(store.privilegedPermissionPreview).toBe(preview);
    const active = viewer.clone();
    active.privilegedMode = new PrivilegedModeState({
      active: true,
      available: true,
      roleSelection: {
        permissionPreview: { basis: PrivilegedPermissionPreview_Basis.NO_PROTECTED_ROLES_ACTIVE }
      }
    });
    store.projection.viewer = active;
    expect(store.privilegedPermissionPreview?.active).toBe(true);
    expect(store.privilegedPermissionPreview?.permissions.canManageServer).toBe(false);
    store.currentUser.user = { id: 'U2' } as typeof store.currentUser.user;
    expect(store.privilegedPermissionPreview).toBeUndefined();
  });

  it.each([
    PrivilegedPermissionPreview_Basis.UNSPECIFIED,
    999 as PrivilegedPermissionPreview_Basis,
    PrivilegedPermissionPreview_Basis.NO_PROTECTED_ROLES_ACTIVE
  ])('ignores preview basis %i while Shield Mode is off', (basis) => {
    const store = makeStore(new FakeServerConnection([]));
    store.currentUser.user = { id: 'U1' } as typeof store.currentUser.user;
    const viewer = adminViewer('U1');
    viewer.privilegedMode = new PrivilegedModeState({
      available: true,
      roleSelection: { permissionPreview: { basis, viewerPermissions: viewer.viewerPermissions } }
    });
    store.projection.viewer = viewer;
    expect(store.privilegedPermissionPreview).toBeUndefined();
    expect(store.permissions.canManageServer).toBe(true);
  });

  it('resets to unloaded when a privacy reset clears the viewer projection', () => {
    const store = makeStore(new FakeServerConnection([]));
    store.currentUser.user = { id: 'U1' } as typeof store.currentUser.user;
    store.projection.viewer = adminViewer('U1');
    expect(store.permissions.loaded).toBe(true);

    store.realtimeProjectionHandler(
      new RealtimeProjectionUpdate({ reset: true, privacyReset: true })
    );

    expect(store.projection.viewer).toBeNull();
    expect(store.permissions.loaded).toBe(false);
    expect(store.permissions.canAdminViewSystem).toBe(false);
    expect(store.permissions.canManageServer).toBe(false);
  });
});

describe('ServerStateStore privileged mode', () => {
  // Only server responses and socket delivery are simulated; the connection,
  // transport, and store must agree on which authority generation owns recovery.
  it.each([
    { overlap: false, fullRecovery: false, sequence: 'sequential' },
    { overlap: true, fullRecovery: false, sequence: 'overlapping' },
    { overlap: true, fullRecovery: true, sequence: 'overlapping during full recovery' }
  ])(
    'keeps realtime delivery after $sequence privilege changes',
    async ({ overlap, fullRecovery }) => {
      vi.useFakeTimers();
      const errors = vi.spyOn(console, 'error').mockImplementation(() => {});
      vi.spyOn(console, 'warn').mockImplementation(() => {});
      vi.spyOn(console, 'debug').mockImplementation(() => {});
      type Socket = ReturnType<NonNullable<Parameters<typeof setRealtimeSocketFactoryForTests>[0]>>;
      const sockets: Socket[] = [];
      setRealtimeReconnectRandomForTests(() => 0);
      const closes: Array<{ code?: number; reason?: string }> = [];
      setRealtimeSocketFactoryForTests(() => {
        const socket: Socket = {
          binaryType: 'arraybuffer',
          readyState: 1,
          onopen: null,
          onmessage: null,
          onerror: null,
          onclose: null,
          send: vi.fn(),
          close: (code, reason) => {
            socket.readyState = 3;
            closes.push({ code, reason });
            socket.onclose?.({ code, reason });
          }
        };
        sockets.push(socket);
        return socket;
      });
      const receive = async (socket: Socket, frame: RealtimeServerFrame['frame']) => {
        socket.onmessage?.({ data: new RealtimeServerFrame({ frame }).toBinary() });
        await flushPromises(50);
      };
      const catchUp = (socket: Socket, cursor: string) =>
        receive(socket, {
          case: 'caughtUp',
          value: new RealtimeCaughtUp({ cursor, recovery: RealtimeRecovery.RESUMED })
        });
      const connection = new ServerConnection({
        serverId: registered.id,
        serverUrl: registered.url,
        token: registered.token
      });
      const store = makeStore(connection);
      try {
        store.projection.viewer = new GetViewerResponse({
          user: { profile: { id: 'U1' } },
          privilegedMode: { available: true, active: false }
        });
        const sync = store.realtimeSync;
        sync.markCaughtUp('before');
        const controller = eventBusManager.ensureBus({
          serverId: store.serverId,
          connection,
          projectionSupported: true,
          sync,
          projectionHandler: store.realtimeProjectionHandler,
          completeProjectionCatchUp: (cursor, generation, inactivePoll) =>
            store.completeRealtimeCatchUp(cursor, generation, inactivePoll),
          waitForProjectionReconciliation: () => store.waitForRealtimeReconciliation()
        });
        controller.setMode('live');
        sockets[0].onopen?.();
        await catchUp(sockets[0], 'before');
        expect(connection.status).toBe('connected');

        const heldRooms = deferred<RealtimeResourceUpdate[]>();
        apiMocks.readRealtimeResource.mockImplementation((family, cursor) => {
          if (family === 'rooms' && cursor === 'activation') return heldRooms.promise;
          if (family === 'viewer') {
            return Promise.resolve([
              new RealtimeResourceUpdate({
                resource: { case: 'viewer', value: store.projection.viewer!.clone() }
              })
            ]);
          }
          return Promise.resolve([]);
        });
        if (fullRecovery) connection.forceReconnect('network recovery');
        let activationFinished = false;
        let deactivationFinished = false;
        const activating = store.setPrivilegedMode(true).then(() => {
          activationFinished = true;
        });
        await vi.advanceTimersByTimeAsync(0);
        expect(sockets).toHaveLength(2);
        sockets[1].onopen?.();
        await catchUp(sockets[1], 'activation');
        expect(apiMocks.readRealtimeResource).toHaveBeenCalledWith('rooms', 'activation');
        expect(connection.status).toBe('connecting');
        expect(activationFinished).toBe(false);

        const deactivate = () =>
          store.setPrivilegedMode(false).then(() => {
            deactivationFinished = true;
          });
        const deactivating = overlap ? deactivate() : undefined;
        await flushPromises(50);
        if (overlap) {
          expect(apiMocks.deactivatePrivilegedMode).toHaveBeenCalledOnce();
          expect(store.projection.viewer?.privilegedMode?.active).toBe(false);
          // Replacement detaches the obsolete socket before the old read ends.
          expect(sockets).toHaveLength(2);
          expect(sockets[1].readyState).toBe(3);
        }
        heldRooms.resolve([]);
        await flushPromises(50);

        if (overlap) {
          expect(store.projection.viewer?.privilegedMode?.active).toBe(false);
          expect(connection.status).toBe('connecting');
          expect(connection.showConnectionLostIcon).toBe(false);
          expect(sync.resumeCursor).toBe('before');
          expect(activationFinished).toBe(false);
          expect(deactivationFinished).toBe(false);
        } else {
          await activating;
          expect(connection.status).toBe('connected');
          expect(errors).not.toHaveBeenCalled();
        }

        const finalDeactivation = deactivating ?? deactivate();
        await vi.advanceTimersByTimeAsync(0);
        sockets[2].onopen?.();
        await catchUp(sockets[2], 'deactivation');
        await Promise.all([activating, finalDeactivation]);
        // No stale read failure or queued reconnect may replace this transport.
        await vi.advanceTimersByTimeAsync(0);
        expect(sockets).toHaveLength(3);
        expect(errors).not.toHaveBeenCalled();
        expect(closes.some(({ code }) => code === 4000)).toBe(false);
        expect(connection.status).toBe('connected');
        expect(sync.phase).toBe('ready');
        expect(sync.authorizationRefreshRequired).toBe(false);
        expect(store.projection.viewer?.privilegedMode?.active).toBe(false);
        // Check real reducer delivery and cursor advancement after recovery.
        await receive(sockets.at(-1)!, {
          case: 'event',
          value: new RealtimeEvent({
            cursor: 'live-after-recovery',
            actorId: 'U1',
            event: {
              case: 'presenceChanged',
              value: new PresenceChangedEvent({ status: PresenceStatus.AWAY })
            }
          })
        });
        expect(store.presence.get('U1')).toBe(PresenceStatus.AWAY);
        expect(sync.resumeCursor).toBe('live-after-recovery');
      } finally {
        store.dispose();
        connection.dispose();
      }
    }
  );

  it('characterizes successful mutation completion after authorization recovery times out', async () => {
    vi.useFakeTimers();
    const store = makeStore(new FakeServerConnection([]));
    store.projection.viewer = new GetViewerResponse({
      user: { profile: { id: 'U1' } },
      privilegedMode: { available: true, active: false }
    });
    store.realtimeSync.markCaughtUp('before');
    const finished = vi.fn();
    const activating = store.setPrivilegedMode(true).then(finished);
    await vi.advanceTimersByTimeAsync(29_999);
    expect(finished).not.toHaveBeenCalled();
    expect(store.projection.viewer?.privilegedMode?.active).toBe(true);
    await vi.advanceTimersByTimeAsync(1);
    await activating;
    expect(finished).toHaveBeenCalledOnce();
    expect(store.realtimeSync.phase).toBe('stale');
    expect(store.realtimeSync.authorizationRefreshRequired).toBe(true);
  });

  it('reads snapshots with current permissions while reconnect is still pending', async () => {
    const fake = new FakeServerConnection([]);
    const store = makeStore(fake);
    store.projection.viewer = new GetViewerResponse({
      user: new ViewerUser({ profile: new User({ id: 'U1' }) }),
      privilegedMode: new PrivilegedModeState({ available: true, active: false })
    });
    const readPermissions = vi.fn();
    eventMocks.authorityChanged.mockImplementationOnce(() => {
      readPermissions(store.projection.viewer?.privilegedMode?.active);
    });
    const changing = store.setPrivilegedMode(true);
    await vi.waitFor(() => expect(fake.forceReconnect).toHaveBeenCalled());
    expect(store.realtimeSync.authorizationRefreshRequired).toBe(true);
    expect(readPermissions).toHaveBeenCalledWith(true);

    store.realtimeSync.markCaughtUp(
      'cursor-after',
      store.realtimeSync.pendingAuthorizationRefreshGeneration
    );
    await changing;

    expect(store.realtimeSync.authorizationRefreshRequired).toBe(false);
  });

  it('applies the activation result and refreshes realtime projections', async () => {
    const fake = new FakeServerConnection([]);
    const store = makeStore(fake);
    store.projection.viewer = new GetViewerResponse({
      user: new ViewerUser({ profile: new User({ id: 'U1' }) }),
      privilegedMode: new PrivilegedModeState({ available: true, active: false })
    });
    store.currentUser.user = { id: 'U1' } as typeof store.currentUser.user;
    store.realtimeSync.markCaughtUp('cursor-before');
    apiMocks.activatePrivilegedMode.mockResolvedValueOnce({
      privilegedMode: new PrivilegedModeState({ available: true, active: true }),
      capabilities: new ViewerCapabilities({
        grants: [new CapabilityGrant({ capability: 'admin.view-system', granted: true })]
      }),
      viewerPermissions: new ServerViewerPermissions()
    });
    fake.forceReconnect.mockImplementationOnce(() =>
      store.realtimeSync.markCaughtUp(
        'cursor-after',
        store.realtimeSync.pendingAuthorizationRefreshGeneration
      )
    );

    await store.setPrivilegedMode(true);

    expect(apiMocks.activatePrivilegedMode).toHaveBeenCalledOnce();
    expect(store.projection.viewer?.privilegedMode?.active).toBe(true);
    expect(store.permissions.canAdminViewSystem).toBe(true);
    expect(store.realtimeSync.resumeCursor).toBe('cursor-after');
    expect(store.realtimeSync.authorizationRefreshRequired).toBe(false);
    expect(fake.forceReconnect).toHaveBeenCalledWith('privileged mode changed', {
      authorizationRefreshGeneration: 1
    });
    expect(eventMocks.authorityChanged).toHaveBeenCalledWith({ lost: false });
  });

  it('removes admin queries when deactivation drops only an effective permission', async () => {
    const fake = new FakeServerConnection([]);
    const store = makeStore(fake);
    store.projection.viewer = new GetViewerResponse({
      user: new ViewerUser({ profile: new User({ id: 'U1' }) }),
      viewerPermissions: new ServerViewerPermissions({
        permissions: [new PermissionGrant({ permission: 'room.manage', granted: true })]
      }),
      privilegedMode: new PrivilegedModeState({ available: true, active: true })
    });
    store.currentUser.user = { id: 'U1' } as typeof store.currentUser.user;
    expect(store.permissions.canManageRooms).toBe(true);
    apiMocks.deactivatePrivilegedMode.mockResolvedValueOnce({
      privilegedMode: new PrivilegedModeState({ available: true, active: false }),
      capabilities: new ViewerCapabilities(),
      viewerPermissions: new ServerViewerPermissions()
    });
    fake.forceReconnect.mockImplementationOnce(() =>
      store.realtimeSync.markCaughtUp(
        'cursor-after',
        store.realtimeSync.pendingAuthorizationRefreshGeneration
      )
    );

    await store.setPrivilegedMode(false);

    // Losing a permission fails closed, like losing an admin capability.
    expect(store.permissions.canManageRooms).toBe(false);
    expect(eventMocks.authorityChanged).toHaveBeenCalledWith({ lost: true });
    expect(eventMocks.authorityChanged).not.toHaveBeenCalledWith({ lost: false });
  });

  it('applies deactivation permissions before completing the projection refresh', async () => {
    const fake = new FakeServerConnection([]);
    const store = makeStore(fake);
    store.projection.viewer = new GetViewerResponse({
      user: new ViewerUser({ profile: new User({ id: 'U1' }) }),
      capabilities: new ViewerCapabilities({
        grants: [new CapabilityGrant({ capability: 'admin.view-system', granted: true })]
      }),
      privilegedMode: new PrivilegedModeState({ available: true, active: true })
    });
    store.currentUser.user = { id: 'U1' } as typeof store.currentUser.user;
    store.realtimeSync.markCaughtUp('cursor-before');
    apiMocks.deactivatePrivilegedMode.mockResolvedValueOnce({
      privilegedMode: new PrivilegedModeState({ available: true, active: false }),
      capabilities: new ViewerCapabilities({
        grants: [new CapabilityGrant({ capability: 'admin.view-system', granted: false })]
      }),
      viewerPermissions: new ServerViewerPermissions()
    });
    fake.forceReconnect.mockImplementationOnce(() =>
      store.realtimeSync.markCaughtUp(
        'cursor-after',
        store.realtimeSync.pendingAuthorizationRefreshGeneration
      )
    );

    await store.setPrivilegedMode(false);

    expect(store.projection.viewer?.privilegedMode?.active).toBe(false);
    expect(store.permissions.canAdminViewSystem).toBe(false);
    expect(store.realtimeSync.resumeCursor).toBe('cursor-after');
    expect(store.realtimeSync.authorizationRefreshRequired).toBe(false);
    expect(fake.forceReconnect).toHaveBeenCalledWith('privileged mode changed', {
      authorizationRefreshGeneration: 1
    });
    expect(eventMocks.authorityChanged).toHaveBeenCalledWith({ lost: true });
  });

  it('refreshes navigation group permissions on activation and deactivation without a layout event', async () => {
    const fake = new FakeServerConnection([]);
    const store = makeStore(fake);
    store.projection.viewer = new GetViewerResponse({
      user: new ViewerUser({ profile: new User({ id: 'U1' }) }),
      privilegedMode: new PrivilegedModeState({ available: true, active: false })
    });
    store.realtimeSync.markCaughtUp('cursor-before');
    const group = (granted: boolean) =>
      new RoomGroup({
        id: 'G1',
        name: 'Lobby',
        viewerState: new RoomGroupViewerState({
          permissions: [
            new PermissionGrant({ permission: 'room.create', granted }),
            new PermissionGrant({ permission: 'room.manage', granted })
          ]
        })
      });
    store.projection.roomGroups = [group(false)];
    apiMocks.readRealtimeResource.mockImplementation(async (family) =>
      family === 'roomGroups'
        ? [
            new RealtimeResourceUpdate({
              resource: {
                case: 'roomGroups',
                value: new ListRoomGroupsResponse({
                  groups: [group(store.projection.viewer?.privilegedMode?.active ?? false)]
                })
              }
            })
          ]
        : []
    );
    fake.forceReconnect.mockImplementation(() => {
      const generation = store.realtimeSync.pendingAuthorizationRefreshGeneration;
      void store
        .completeRealtimeCatchUp('cursor-after', generation)
        .then(() => store.realtimeSync.markCaughtUp('cursor-after', generation));
    });

    for (const active of [true, false]) {
      eventMocks.authorityChanged.mockClear();
      await store.setPrivilegedMode(active);
      expect(eventMocks.authorityChanged).toHaveBeenCalledWith({ lost: false });
      expect(apiMocks.readRealtimeResource).toHaveBeenCalledWith('roomGroups', 'cursor-after');
      expect(store.roomList.roomGroups).toMatchObject([
        {
          id: 'G1',
          viewerCanCreateRoom: active,
          viewerCanManageGroup: active
        }
      ]);
    }
  });

  it('adds and removes rooms whose visibility follows privileged mode', async () => {
    const fake = new FakeServerConnection([]);
    const store = makeStore(fake);
    store.projection.viewer = new GetViewerResponse({
      user: new ViewerUser({ profile: new User({ id: 'U1' }) }),
      privilegedMode: new PrivilegedModeState({ available: true, active: false })
    });
    store.realtimeSync.markCaughtUp('cursor-before');
    const room = (id: string, name: string) =>
      new RoomWithViewerState({
        room: { id, name },
        viewerState: {
          isMember: false,
          permissions: [
            { permission: 'room.list', granted: true },
            { permission: 'room.join', granted: true }
          ]
        }
      });
    store.realtimeProjectionHandler(
      new RealtimeProjectionUpdate({ resource: roomResource([room('R1', 'general')]) })
    );
    apiMocks.readRealtimeResource.mockImplementation(async (family) => {
      if (family !== 'rooms') return [];
      const rooms = [room('R1', 'general')];
      // Owners see restricted rooms only while privileged mode is active.
      if (store.projection.viewer?.privilegedMode?.active) rooms.push(room('R2', 'restricted'));
      return [roomResource(rooms)];
    });
    fake.forceReconnect.mockImplementation(() => {
      const generation = store.realtimeSync.pendingAuthorizationRefreshGeneration;
      void store
        .completeRealtimeCatchUp('cursor-after', generation)
        .then(() => store.realtimeSync.markCaughtUp('cursor-after', generation));
    });

    await store.setPrivilegedMode(true);
    expect(apiMocks.readRealtimeResource).toHaveBeenCalledWith('rooms', 'cursor-after');
    expect(store.roomList.rooms.map((entry) => entry.id).sort()).toEqual(['R1', 'R2']);

    await store.setPrivilegedMode(false);
    expect(store.roomList.rooms.map((entry) => entry.id)).toEqual(['R1']);
  });

  it.each([true, false])(
    'skips cached profiles and unrelated reads on a resumed privilege change (active=%s)',
    async (active) => {
      const fake = new FakeServerConnection([]);
      const store = makeStore(fake);
      store.projection.viewer = new GetViewerResponse({
        user: new ViewerUser({ profile: new User({ id: 'U1' }) }),
        privilegedMode: new PrivilegedModeState({ available: true, active: !active })
      });
      // A large retained directory must not add requests to a privilege change.
      for (let index = 0; index < 100_000; index++) {
        const id = `cached-${index}`;
        store.projection.users.set(id, new DirectoryMember({ user: new User({ id }) }));
      }
      const viewer = store.projection.viewer.user;
      fake.forceReconnect.mockImplementation(() => {
        const generation = store.realtimeSync.pendingAuthorizationRefreshGeneration;
        void store
          .completeRealtimeCatchUp('privilege-cursor', generation)
          .then(() => store.realtimeSync.markCaughtUp('privilege-cursor', generation));
      });

      await store.setPrivilegedMode(active);

      expect(apiMocks.readRealtimeResource.mock.calls).toEqual([
        ['rooms', 'privilege-cursor'],
        ['roomGroups', 'privilege-cursor']
      ]);
      expect(apiMocks.readRealtimeUsers).not.toHaveBeenCalled();
      expect(store.projection.users.size).toBe(100_000);
      expect(store.projection.viewer?.user).toEqual(viewer);
      expect(store.projection.viewer?.privilegedMode?.active).toBe(active);
    }
  );

  it('serializes concurrent privilege mutation responses', async () => {
    const fake = new FakeServerConnection([]);
    const store = makeStore(fake);
    store.projection.viewer = new GetViewerResponse({
      user: new ViewerUser({ profile: new User({ id: 'U1' }) })
    });
    const activation = {
      privilegedMode: new PrivilegedModeState({ available: true, active: true }),
      capabilities: new ViewerCapabilities(),
      viewerPermissions: new ServerViewerPermissions()
    };
    let finish!: (value: typeof activation) => void;
    apiMocks.activatePrivilegedMode.mockImplementationOnce(
      () =>
        new Promise((resolve) => {
          finish = resolve;
        })
    );
    fake.forceReconnect.mockImplementation(() =>
      store.realtimeSync.markCaughtUp(
        'after',
        store.realtimeSync.pendingAuthorizationRefreshGeneration
      )
    );
    const activating = store.setPrivilegedMode(true);
    await vi.waitFor(() => expect(apiMocks.activatePrivilegedMode).toHaveBeenCalledOnce());
    const deactivating = store.setPrivilegedMode(false);
    try {
      await flushPromises();
      expect(apiMocks.deactivatePrivilegedMode).not.toHaveBeenCalled();
    } finally {
      finish(activation);
      await Promise.all([activating, deactivating]);
    }
    expect(apiMocks.deactivatePrivilegedMode).toHaveBeenCalledOnce();
    expect(store.projection.viewer?.privilegedMode?.active).toBe(false);
  });

  it('deactivates without waiting for an earlier authorization recovery', async () => {
    const fake = new FakeServerConnection([]);
    const store = makeStore(fake);
    store.projection.viewer = new GetViewerResponse({
      user: new ViewerUser({ profile: new User({ id: 'U1' }) })
    });
    fake.forceReconnect.mockImplementation(() => {
      if (fake.forceReconnect.mock.calls.length > 1) {
        store.realtimeSync.markCaughtUp(
          'after',
          store.realtimeSync.pendingAuthorizationRefreshGeneration
        );
      }
    });
    const activating = store.setPrivilegedMode(true);
    await vi.waitFor(() => expect(fake.forceReconnect).toHaveBeenCalledOnce());
    const deactivating = store.setPrivilegedMode(false);
    try {
      await vi.waitFor(() => expect(apiMocks.deactivatePrivilegedMode).toHaveBeenCalledOnce(), {
        timeout: 100
      });
    } finally {
      store.realtimeSync.markCaughtUp(
        'after',
        store.realtimeSync.pendingAuthorizationRefreshGeneration
      );
      await Promise.all([activating, deactivating]);
    }
    expect(store.projection.viewer?.privilegedMode?.active).toBe(false);
  });

  it('continues queued privilege changes after a failed mutation', async () => {
    const fake = new FakeServerConnection([]);
    const store = makeStore(fake);
    store.projection.viewer = new GetViewerResponse({
      user: new ViewerUser({ profile: new User({ id: 'U1' }) })
    });
    apiMocks.activatePrivilegedMode.mockRejectedValueOnce(new Error('activation failed'));
    fake.forceReconnect.mockImplementation(() =>
      store.realtimeSync.markCaughtUp(
        'after',
        store.realtimeSync.pendingAuthorizationRefreshGeneration
      )
    );
    const activating = expect(store.setPrivilegedMode(true)).rejects.toThrow('activation failed');
    const deactivating = store.setPrivilegedMode(false);

    await activating;
    await deactivating;

    expect(apiMocks.deactivatePrivilegedMode).toHaveBeenCalledOnce();
    expect(store.projection.viewer?.privilegedMode?.active).toBe(false);
  });

  it('rejects queued privilege changes after the store is disposed', async () => {
    const store = makeStore(new FakeServerConnection([]));
    const changing = store.setPrivilegedMode(true);
    store.dispose();

    await expect(changing).rejects.toThrow('no active server store');

    expect(apiMocks.activatePrivilegedMode).not.toHaveBeenCalled();
  });

  it('hydrates only newly referenced DM profiles after a privilege refresh', async () => {
    const store = makeStore(new FakeServerConnection([]));
    store.projection.users.set('cached', new DirectoryMember({ user: new User({ id: 'cached' }) }));
    apiMocks.readRealtimeResource.mockImplementation(async (family) =>
      family === 'rooms'
        ? [
            roomResource([
              new RoomWithViewerState({
                room: new Room({ id: 'DM1', kind: RoomKind.DM }),
                memberUserIds: ['cached', 'new-member']
              })
            ])
          ]
        : []
    );
    apiMocks.readRealtimeUsers.mockResolvedValueOnce([
      new RealtimeResourceUpdate({
        resource: {
          case: 'users',
          value: { users: [new DirectoryMember({ user: new User({ id: 'new-member' }) })] }
        }
      })
    ]);
    const generation = store.realtimeSync.invalidateAuthorization();

    await store.completeRealtimeCatchUp('privilege-cursor', generation);

    expect(apiMocks.readRealtimeUsers).toHaveBeenCalledOnce();
    expect(apiMocks.readRealtimeUsers).toHaveBeenCalledWith(['new-member'], 'privilege-cursor');
    expect(store.projection.users.has('new-member')).toBe(true);
    expect(store.projection.users.has('cached')).toBe(true);
  });

  it('rejects late privilege reads when a newer authorization change supersedes them', async () => {
    const store = makeStore(new FakeServerConnection([]));
    let finish!: (resources: RealtimeResourceUpdate[]) => void;
    apiMocks.readRealtimeResource.mockImplementation((family) =>
      family === 'rooms'
        ? new Promise((resolve) => {
            finish = resolve;
          })
        : Promise.resolve([])
    );
    const generation = store.realtimeSync.invalidateAuthorization();
    const completion = store.completeRealtimeCatchUp('old-cursor', generation);
    const rejected = expect(completion).rejects.toThrow('newer authorization change');
    store.realtimeSync.invalidateAuthorization();
    finish([roomResource([new RoomWithViewerState({ room: new Room({ id: 'stale' }) })])]);

    await rejected;

    expect(store.projection.rooms.has('stale')).toBe(false);
    expect(store.realtimeSync.authorizationRefreshRequired).toBe(true);
    expect(apiMocks.readRealtimeUsers).not.toHaveBeenCalled();
  });

  it('reloads only timelines whose message permissions changed at the privilege cursor', async () => {
    const store = makeStore(new FakeServerConnection([]));
    const room = (id: string, read: boolean) =>
      new RoomWithViewerState({
        room: new Room({ id }),
        viewerState: {
          isMember: true,
          permissions: [
            { permission: 'message.read', granted: read },
            { permission: 'message.post', granted: true }
          ]
        }
      });
    store.projection.rooms.set('changed', room('changed', true));
    store.projection.rooms.set('unchanged', room('unchanged', true));
    const changed = store.rooms.messages('changed');
    const unchanged = store.rooms.messages('unchanged');
    await flushPromises();
    const reloadChanged = vi.spyOn(changed, 'hydrateRealtimeProjection').mockResolvedValue(true);
    const reloadUnchanged = vi
      .spyOn(unchanged, 'hydrateRealtimeProjection')
      .mockResolvedValue(true);
    apiMocks.readRealtimeResource.mockImplementation(async (family) =>
      family === 'rooms' ? [roomResource([room('changed', false), room('unchanged', true)])] : []
    );
    const generation = store.realtimeSync.invalidateAuthorization();

    await store.completeRealtimeCatchUp('privilege-cursor', generation);

    expect(reloadChanged).toHaveBeenCalledOnce();
    expect(reloadChanged).toHaveBeenCalledWith('privilege-cursor', expect.any(Function));
    expect(reloadUnchanged).not.toHaveBeenCalled();
  });

  it('restores or cancels only a room timeline that exists', async () => {
    const store = makeStore(new FakeServerConnection([]));
    const restore = vi.spyOn(MessagesStore.prototype, 'restoreLatestWindow');
    const cancel = vi.spyOn(MessagesStore.prototype, 'cancelPendingHistoricalJump');
    // A new timeline reads the latest window itself, so nothing is created.
    store.restoreProjectedRoomWindow('R1');
    store.cancelProjectedRoomJump('R1');
    expect(restore).not.toHaveBeenCalled();
    expect(cancel).not.toHaveBeenCalled();

    const timeline = store.rooms.messages('R1');
    await flushPromises();
    store.cancelProjectedRoomJump('R1');
    expect(cancel).toHaveBeenCalledOnce();
    expect(cancel.mock.contexts[0]).toBe(timeline);
    expect(restore).not.toHaveBeenCalled();
    store.restoreProjectedRoomWindow('R1');
    expect(restore).toHaveBeenCalledOnce();
    restore.mockRestore();
    cancel.mockRestore();
    store.dispose();
  });

  it('refreshes thread cooldowns after an exemption is lost without clearing readable messages', async () => {
    const store = makeStore(new FakeServerConnection([]));
    const room = (bypass: boolean) =>
      new RoomWithViewerState({
        room: { id: 'R1', slowModeSeconds: 30, threadSlowModeSeconds: 60 },
        viewerState: {
          isMember: true,
          permissions: [
            { permission: 'message.read', granted: true },
            { permission: 'message.post', granted: true },
            { permission: 'room.manage', granted: bypass }
          ]
        }
      });
    store.projection.rooms.set('R1', room(true));
    const thread = store.rooms.thread('R1', 'ROOT');
    await flushPromises();
    const clear = vi.spyOn(thread, 'clearForAccessRevocation');
    const refresh = vi.spyOn(thread, 'refreshCurrentWindow').mockResolvedValue({
      hasOlder: false,
      hasNewer: false,
      refreshed: true,
      changed: true
    });
    apiMocks.readRealtimeResource.mockImplementation(async (family) =>
      family === 'rooms' ? [roomResource([room(false)])] : []
    );
    const generation = store.realtimeSync.invalidateAuthorization();
    await store.completeRealtimeCatchUp('privilege-cursor', generation);
    expect(refresh).toHaveBeenCalledWith(null, false, 'privilege-cursor', expect.any(Function));
    expect(clear).not.toHaveBeenCalled();
  });

  it('uses full current-value recovery when a snapshot replaces a privilege resume', async () => {
    const store = makeStore(new FakeServerConnection([]));
    store.realtimeProjectionHandler(
      new RealtimeProjectionUpdate({ reset: true, retainView: true })
    );
    store.projection.users.set('cached', new DirectoryMember({ user: new User({ id: 'cached' }) }));
    const generation = store.realtimeSync.invalidateAuthorization();

    await store.completeRealtimeCatchUp('snapshot-cursor', generation);

    expect(apiMocks.readRealtimeResource.mock.calls.map(([family]) => family)).toEqual([
      'server',
      'motd',
      'runtimeConfig',
      'viewer',
      'rooms',
      'roomGroups',
      'notifications'
    ]);
    expect([...apiMocks.readRealtimeUsers.mock.calls[0][0]]).toEqual(['cached', 'U1']);
  });

  it('keeps authorization stale after a failed privilege read', async () => {
    const store = makeStore(new FakeServerConnection([]));
    apiMocks.readRealtimeResource.mockRejectedValueOnce(new Error('room read failed'));
    const generation = store.realtimeSync.invalidateAuthorization();

    await expect(store.completeRealtimeCatchUp('privilege-cursor', generation)).rejects.toThrow(
      'room read failed'
    );

    expect(store.realtimeSync.authorizationRefreshRequired).toBe(true);
    // A normal reconnect can retry with full current-value recovery.
    apiMocks.readRealtimeResource.mockClear();
    await store.completeRealtimeCatchUp('retry-cursor');
    expect(apiMocks.readRealtimeResource.mock.calls.map(([family]) => family)).toEqual([
      'server',
      'motd',
      'runtimeConfig',
      'viewer',
      'rooms',
      'roomGroups',
      'notifications'
    ]);
  });

  it('clears expired activation and refreshes effective permissions', async () => {
    const fake = new FakeServerConnection([]);
    const store = makeStore(fake);
    store.projection.viewer = new GetViewerResponse({
      user: new ViewerUser({ profile: new User({ id: 'U1' }) }),
      capabilities: new ViewerCapabilities({
        grants: [new CapabilityGrant({ capability: 'admin.view-system', granted: true })]
      }),
      privilegedMode: new PrivilegedModeState({ available: true, active: true })
    });
    store.currentUser.user = { id: 'U1' } as typeof store.currentUser.user;
    apiMocks.refreshPrivilegedMode.mockResolvedValueOnce({
      user: new ViewerUser({ profile: new User({ id: 'U1' }) }),
      privilegedMode: new PrivilegedModeState({ available: true, active: false }),
      capabilities: new ViewerCapabilities({
        grants: [new CapabilityGrant({ capability: 'admin.view-system', granted: false })]
      })
    } as GetViewerResponse);

    await store.expirePrivilegedMode();

    expect(store.projection.viewer?.privilegedMode?.available).toBe(true);
    expect(store.projection.viewer?.privilegedMode?.active).toBe(false);
    expect(store.permissions.canAdminViewSystem).toBe(false);
    expect(apiMocks.refreshPrivilegedMode).toHaveBeenCalledOnce();
    expect(fake.forceReconnect).toHaveBeenCalledWith('privileged mode expired');
    expect(eventMocks.authorityChanged).toHaveBeenCalledWith({ lost: true });
  });

  it('refreshes expired room-scoped grants without a server capability change', async () => {
    const fake = new FakeServerConnection([]);
    const store = makeStore(fake);
    store.projection.viewer = new GetViewerResponse({
      user: new ViewerUser({ profile: new User({ id: 'U1' }) }),
      privilegedMode: new PrivilegedModeState({ available: true, active: true })
    });
    apiMocks.refreshPrivilegedMode.mockResolvedValueOnce(
      new GetViewerResponse({
        user: new ViewerUser({ profile: new User({ id: 'U1' }) }),
        privilegedMode: new PrivilegedModeState({ available: true, active: false })
      })
    );

    await store.expirePrivilegedMode();

    expect(eventMocks.authorityChanged).toHaveBeenCalledWith({ lost: false });
  });

  it('rechecks admin reads and reconnects when the expiry viewer refresh fails', async () => {
    const fake = new FakeServerConnection([]);
    const store = makeStore(fake);
    store.projection.viewer = new GetViewerResponse({
      user: new ViewerUser({ profile: new User({ id: 'U1' }) }),
      privilegedMode: new PrivilegedModeState({ available: true, active: true })
    });
    const warning = vi.spyOn(console, 'warn').mockImplementation(() => {});
    apiMocks.refreshPrivilegedMode.mockRejectedValueOnce(new Error('viewer unavailable'));

    await store.expirePrivilegedMode();

    expect(store.projection.viewer?.privilegedMode?.active).toBe(false);
    expect(eventMocks.authorityChanged).toHaveBeenCalledWith({ lost: false });
    expect(fake.forceReconnect).toHaveBeenCalledWith('privileged mode expired');
    expect(warning).toHaveBeenCalled();
  });
});

describe('ServerStateStore authentication state', () => {
  it('treats reauth-required servers as unauthenticated without clearing user data', () => {
    const fake = new FakeServerConnection([]);
    const store = makeStore(fake, {
      ...registered,
      reauthRequiredAt: 123
    });
    store.currentUser.user = {
      id: 'U1',
      login: 'alice',
      displayName: 'Alice'
    } as typeof store.currentUser.user;

    expect(store.isAuthenticated).toBe(false);
    expect(store.currentUser.user).toMatchObject({ id: 'U1' });
  });
});

describe('ServerStateStore room search state', () => {
  it('searches room members again after an ended session reconnects with a retained view', async () => {
    const store = makeStore(new FakeServerConnection([]));
    const room = new RoomWithViewerState({
      room: { id: 'room' },
      viewerState: { isMember: true }
    });
    store.projection.rooms.set('room', room);
    const profile = new User({ id: 'alice', login: 'alice', displayName: 'Alice' });
    store.realtimeProjectionHandler(usersResource([profile], false));
    apiMocks.listRoomMembers.mockClear();
    apiMocks.listRoomMembers.mockResolvedValue({
      members: [],
      memberIds: ['alice'],
      totalCount: 1,
      hasMore: false
    });
    const members = store.rooms.members('room');
    expect((await members.searchMembers('ali')).map((member) => member.id)).toEqual(['alice']);

    // Authentication is required: the registry ends the session, which clears
    // the shared profiles. After reauthentication, recovery keeps the view.
    store.endSession();
    store.realtimeSync.markCaughtUp('live');
    store.realtimeSync.acceptProjectionEvent(undefined, true);
    store.realtimeProjectionHandler(
      new RealtimeProjectionUpdate({ reset: true, retainView: true })
    );
    apiMocks.readRealtimeResource.mockImplementation(async (family) =>
      family === 'rooms' ? [roomResource([room])] : []
    );
    await store.completeRealtimeCatchUp('recovery-cursor');
    await flushPromises();
    expect(apiMocks.listRoomMembers).toHaveBeenCalledTimes(1);

    apiMocks.listRoomMembers.mockImplementationOnce(async () => {
      store.realtimeProjectionHandler(usersResource([profile], false));
      return { members: [], memberIds: ['alice'], totalCount: 1, hasMore: false };
    });
    expect((await members.searchMembers('ali')).map((member) => member.id)).toEqual(['alice']);
    expect(apiMocks.listRoomMembers).toHaveBeenCalledTimes(2);
    store.dispose();
  });
  it('keeps resolved mentions during warm recovery and rechecks them at the recovery cursor', async () => {
    const store = makeStore(new FakeServerConnection([]));
    const room = new RoomWithViewerState({
      room: { id: 'room' },
      viewerState: { isMember: true }
    });
    store.projection.rooms.set('room', room);
    const profile = new User({ id: 'alice', login: 'alice', displayName: 'Alice' });
    store.realtimeProjectionHandler(usersResource([profile], false));
    apiMocks.listRoomMembers.mockClear();
    apiMocks.listRoomMembers.mockResolvedValue({
      members: [],
      memberIds: ['alice'],
      totalCount: 1,
      hasMore: false
    });
    const members = store.rooms.members('room');
    members.retainMentions(['alice']);
    await flushPromises();
    expect(members.mentionMembers.map((member) => member.id)).toEqual(['alice']);
    store.realtimeProjectionHandler(usersResource([profile], false));
    expect(members.mentionMembers.map((member) => member.id)).toEqual(['alice']);
    expect(apiMocks.listRoomMembers).toHaveBeenCalledTimes(1);

    store.realtimeSync.markCaughtUp('live');
    store.realtimeSync.acceptProjectionEvent(undefined, true);
    store.realtimeProjectionHandler(
      new RealtimeProjectionUpdate({ reset: true, retainView: true })
    );
    expect(members.mentionMembers.map((member) => member.id)).toEqual(['alice']);
    const refresh = deferred<MemberDirectoryPage>();
    apiMocks.listRoomMembers.mockReturnValueOnce(refresh.promise);
    apiMocks.readRealtimeResource.mockImplementation(async (family) =>
      family === 'rooms' ? [roomResource([room])] : []
    );
    apiMocks.readRealtimeUsers.mockResolvedValue([
      new RealtimeResourceUpdate({
        resource: { case: 'users', value: { users: [new DirectoryMember({ user: profile })] } }
      })
    ]);
    await store.completeRealtimeCatchUp('recovery-cursor');
    await flushPromises();
    expect(members.mentionMembers.map((member) => member.id)).toEqual(['alice']);
    expect(apiMocks.listRoomMembers).toHaveBeenCalledTimes(2);
    expect(apiMocks.listRoomMembers).toHaveBeenLastCalledWith(
      'room',
      'alice',
      250,
      0,
      expect.objectContaining({ minimumCursor: 'recovery-cursor' })
    );
    refresh.resolve({ members: [], memberIds: [], totalCount: 0, hasMore: false });
    await flushPromises();
    expect(members.mentionMembers).toEqual([]);
    store.dispose();
  });

  it('resumes retained mention lookups after cold recovery and access restoration without a directory scan', async () => {
    const store = makeStore(new FakeServerConnection([]));
    const room = new RoomWithViewerState({
      room: new Room({ id: 'room' }),
      viewerState: { isMember: true }
    });
    apiMocks.readRealtimeResource.mockImplementation(async (family) =>
      family === 'rooms' ? [roomResource([room])] : []
    );
    apiMocks.listRoomMembers.mockClear();
    apiMocks.listRoomMembers.mockResolvedValue({
      members: [],
      memberIds: ['alice'],
      totalCount: 1,
      hasMore: false
    });
    apiMocks.readRealtimeUsers.mockResolvedValue([
      new RealtimeResourceUpdate({
        resource: {
          case: 'users',
          value: {
            users: [
              new DirectoryMember({ user: { id: 'alice', login: 'alice', displayName: 'Alice' } })
            ]
          }
        }
      })
    ]);
    store.realtimeSync.beginCatchUp();
    store.realtimeProjectionHandler(new RealtimeProjectionUpdate({ reset: true }));
    store.projection.users.set(
      'alice',
      new DirectoryMember({ user: { id: 'alice', login: 'alice', displayName: 'Alice' } })
    );
    const members = store.rooms.members('room');
    const release = members.retainMentions(['alice']);
    expect(members.mentionMembers).toEqual([]);
    expect(apiMocks.listRoomMembers).not.toHaveBeenCalled();
    await store.completeRealtimeCatchUp('snapshot-cursor');
    store.realtimeSync.markCaughtUp('snapshot-cursor');
    await flushPromises();
    expect(members.mentionMembers.map((member) => member.id)).toEqual(['alice']);
    expect(apiMocks.listRoomMembers).toHaveBeenCalledTimes(1);
    expect(apiMocks.listRoomMembers.mock.calls[0]?.slice(0, 4)).toEqual(['room', 'alice', 250, 0]);
    for (const isMember of [false, true]) {
      store.realtimeProjectionHandler(
        new RealtimeProjectionUpdate({
          resource: roomResource([
            new RoomWithViewerState({ room: room.room, viewerState: { isMember } })
          ])
        })
      );
      await flushPromises();
      expect(apiMocks.listRoomMembers).toHaveBeenCalledTimes(isMember ? 2 : 1);
    }
    expect(members.hasRequestedList).toBe(false);
    release();
    store.dispose();
  });
  it.each([true, false])(
    'refreshes emoji rights after privilege expiry (inactive poll %s)',
    async (inactive) => {
      const store = makeStore(new FakeServerConnection([]));
      await store.completeRealtimeCatchUp('start');
      await vi.waitFor(() => expect(store.customEmojis.status).toBe('complete'));
      apiMocks.readEmojiPage.mockClear();
      const generation = store.realtimeSync.invalidateAuthorization();
      await store.completeRealtimeCatchUp('expiry', undefined, inactive);
      store.realtimeSync.markCaughtUp('expiry', generation);
      if (inactive) {
        expect(apiMocks.readEmojiPage).not.toHaveBeenCalled();
        await store.completeRealtimeCatchUp('active');
      }
      await vi.waitFor(() => expect(store.customEmojis.status).toBe('complete'));
      expect(apiMocks.readEmojiPage).toHaveBeenCalledTimes(1);
      store.dispose();
    }
  );
  it('starts the emoji catalogue on active catch-up and hydrates live IDs at the event cursor', async () => {
    const store = makeStore(new FakeServerConnection([]));
    apiMocks.readEmojiPage.mockClear();
    await store.completeRealtimeCatchUp('poll', undefined, true);
    expect(apiMocks.readEmojiPage).not.toHaveBeenCalled();
    await store.completeRealtimeCatchUp('start');
    await vi.waitFor(() => expect(store.customEmojis.status).toBe('complete'));
    store.realtimeProjectionHandler(
      new RealtimeProjectionUpdate({
        cursor: 'next',
        event: new RealtimeEvent({
          event: { case: 'customEmojiCreated', value: { customEmojiId: 'id' } }
        })
      })
    );
    await store.waitForRealtimeReconciliation();
    expect(apiMocks.readEmojis).toHaveBeenCalledWith(
      ['id'],
      expect.objectContaining({ minimumCursor: 'next' })
    );
    store.dispose();
    expect(store.customEmojis.status).toBe('idle');
  });
  it('discards mention-only reads at a permission boundary without starting a scan', async () => {
    apiMocks.listRoomMembers.mockClear();
    const store = makeStore(new FakeServerConnection([]));
    const members = store.rooms.members('room');
    const gate = deferred<MemberDirectoryPage>();
    apiMocks.listRoomMembers.mockReturnValueOnce(gate.promise);
    const search = members.searchMembers('alice');
    const refresh = vi.spyOn(members, 'refresh');
    store.realtimeProjectionHandler(
      new RealtimeProjectionUpdate({
        event: new RealtimeEvent({ event: { case: 'viewerPermissionsChanged', value: {} } })
      })
    );
    gate.resolve({ members: [], memberIds: ['late'], totalCount: 1, hasMore: false });
    expect(await search).toEqual([]);
    await store.waitForRealtimeReconciliation();
    await members.searchMembers('alice');
    expect(apiMocks.listRoomMembers).toHaveBeenCalledTimes(2);
    expect(refresh).not.toHaveBeenCalled();
    expect(members.hasRequestedList).toBe(false);
    store.dispose();
  });
  it('does not scan a mention-only member store during snapshot recovery or access restoration', async () => {
    const store = makeStore(new FakeServerConnection([]));
    const room = new RoomWithViewerState({
      room: new Room({ id: 'room' }),
      viewerState: { isMember: true }
    });
    apiMocks.readRealtimeResource.mockImplementation(async (family) =>
      family === 'rooms' ? [roomResource([room])] : []
    );
    const members = store.rooms.members('room');
    await members.searchMembers('alice');
    apiMocks.listRoomMembers.mockClear();
    store.realtimeSync.beginCatchUp();
    store.realtimeProjectionHandler(new RealtimeProjectionUpdate({ reset: true }));
    await store.completeRealtimeCatchUp('snapshot-cursor');
    store.realtimeSync.markCaughtUp('snapshot-cursor');
    expect(apiMocks.listRoomMembers).not.toHaveBeenCalled();
    for (const isMember of [false, true]) {
      store.realtimeProjectionHandler(
        new RealtimeProjectionUpdate({
          resource: roomResource([
            new RoomWithViewerState({ room: room.room, viewerState: { isMember } })
          ])
        })
      );
    }
    await flushPromises();
    expect(apiMocks.listRoomMembers).not.toHaveBeenCalled();
    store.loadRoomMembers('room');
    await flushPromises();
    expect(apiMocks.listRoomMembers).toHaveBeenCalledOnce();
    store.dispose();
  });
  it.each(['reset', 'access loss', 'dispose'] as const)(
    'discards a cold member read completed after %s',
    async (boundary) => {
      const store = makeStore(new FakeServerConnection([]));
      const room = new RoomWithViewerState({
        room: new Room({ id: 'room' }),
        viewerState: { isMember: true }
      });
      apiMocks.readRealtimeResource.mockImplementation(async (family) =>
        family === 'rooms' ? [roomResource([room])] : []
      );
      const gate = deferred<MemberDirectoryPage>();
      apiMocks.listRoomMembers.mockReturnValueOnce(gate.promise);
      store.realtimeSync.beginCatchUp();
      store.realtimeProjectionHandler(new RealtimeProjectionUpdate({ reset: true }));
      store.loadRoomMembers('room');
      const members = store.rooms.members('room');
      await store.completeRealtimeCatchUp('snapshot-cursor');
      store.realtimeSync.markCaughtUp('snapshot-cursor');
      expect(members.isInitialLoading).toBe(true);

      if (boundary === 'dispose') store.dispose();
      else if (boundary === 'reset') {
        store.realtimeProjectionHandler(new RealtimeProjectionUpdate({ reset: true }));
      } else {
        store.realtimeProjectionHandler(
          new RealtimeProjectionUpdate({
            resource: roomResource([
              new RoomWithViewerState({
                room: room.room,
                viewerState: { isMember: false }
              })
            ])
          })
        );
      }
      gate.resolve({ members: [], memberIds: ['late-member'], totalCount: 1, hasMore: false });
      await flushPromises();
      expect(members.hasFirstPage).toBe(false);
      expect(members.totalCount).toBe(0);
      store.dispose();
    }
  );

  it.each(['first', 'later'] as const)(
    'completes cold catch-up while the %s member page is pending',
    async (pendingPage) => {
      const store = makeStore(new FakeServerConnection([]));
      const room = new RoomWithViewerState({
        room: new Room({ id: 'room' }),
        viewerState: { isMember: true }
      });
      apiMocks.readRealtimeResource.mockImplementation(async (family) =>
        family === 'rooms' ? [roomResource([room])] : []
      );
      const gate = deferred<MemberDirectoryPage>();
      apiMocks.listRoomMembers.mockClear();
      if (pendingPage === 'later') {
        apiMocks.listRoomMembers.mockResolvedValueOnce({
          members: [],
          memberIds: ['first-member'],
          consumedCount: 1,
          totalCount: 2,
          hasMore: true
        });
      }
      apiMocks.listRoomMembers.mockReturnValueOnce(gate.promise);
      store.realtimeSync.beginCatchUp();
      store.realtimeProjectionHandler(new RealtimeProjectionUpdate({ reset: true }));
      store.loadRoomMembers('room');
      store.loadRoomMembers('inaccessible');
      const catchUp = store.completeRealtimeCatchUp('snapshot-cursor').then(() => {
        store.realtimeSync.markCaughtUp('snapshot-cursor');
      });
      try {
        await vi.waitFor(() => expect(store.realtimeSync.hasDisplayableView).toBe(true));
        expect(store.rooms.members('room').hasLoadedAll).toBe(false);
        expect(store.rooms.members('inaccessible').hasFirstPage).toBe(false);
        expect(apiMocks.listRoomMembers).toHaveBeenCalledTimes(pendingPage === 'first' ? 1 : 2);
        expect(apiMocks.listRoomMembers).toHaveBeenLastCalledWith(
          'room',
          '',
          250,
          pendingPage === 'first' ? 0 : 1,
          { minimumCursor: 'snapshot-cursor' }
        );
        gate.resolve({ members: [], totalCount: 2, hasMore: false });
        await vi.waitFor(() => expect(store.rooms.members('room').hasLoadedAll).toBe(true));
      } finally {
        gate.resolve({ members: [], totalCount: 0, hasMore: false });
        await catchUp;
        store.dispose();
      }
    }
  );

  it.each([true, false])(
    'loads a new member store once, with room access already known: %s',
    async (known) => {
      apiMocks.listRoomMembers.mockClear();
      const store = makeStore(new FakeServerConnection([]));
      const room = new RoomWithViewerState({
        room: new Room({ id: 'room' }),
        viewerState: { isMember: true }
      });
      if (known) store.projection.rooms.set('room', room);
      store.loadRoomMembers('room');
      if (!known) {
        expect(apiMocks.listRoomMembers).not.toHaveBeenCalled();
        store.realtimeProjectionHandler(
          new RealtimeProjectionUpdate({ resource: roomResource([room]) })
        );
      }
      await flushPromises();
      expect(store.rooms.members('room').hasLoadedAll).toBe(true);
      store.loadRoomMembers('room');
      store.loadRoomMembers('room');
      expect(apiMocks.listRoomMembers).toHaveBeenCalledOnce();
      store.dispose();
    }
  );

  it.each(['snapshot', 'permission check'] as const)(
    'does not start a navigation or membership read during a %s',
    async (phase) => {
      apiMocks.listRoomMembers.mockClear();
      const store = makeStore(new FakeServerConnection([]));
      const room = new RoomWithViewerState({
        room: new Room({ id: 'room', universal: true }),
        viewerState: { isMember: true }
      });
      const invited = new RoomWithViewerState({
        room: new Room({ id: 'invited' }),
        viewerState: { isMember: false }
      });
      store.loadRoomMembers('invited');
      store.projection.rooms.set('room', room);
      await store.rooms.members('room').loadInitial();
      const gate = deferred<void>();
      apiMocks.readRealtimeResource.mockImplementation(async (family) => {
        await gate.promise;
        return family === 'rooms' ? [roomResource([room, invited])] : [];
      });
      store.realtimeProjectionHandler(
        new RealtimeProjectionUpdate(
          phase === 'snapshot'
            ? { reset: true }
            : {
                event: new RealtimeEvent({ event: { case: 'viewerPermissionsChanged', value: {} } })
              }
        )
      );
      store.realtimeProjectionHandler(
        new RealtimeProjectionUpdate({
          cursor: 'role-change',
          event: new RealtimeEvent({
            event: { case: 'roleAssigned', value: { userId: 'U2', roleName: 'helper' } }
          })
        })
      );
      store.loadRoomMembers('room');
      expect(apiMocks.listRoomMembers).toHaveBeenCalledOnce();
      gate.resolve();
      if (phase === 'snapshot') await store.completeRealtimeCatchUp('snapshot-cursor');
      else await store.waitForRealtimeReconciliation();
      expect(apiMocks.listRoomMembers).toHaveBeenCalledTimes(2);
      store.dispose();
    }
  );

  it.each(['snapshot', 'permission check'] as const)(
    'loads members requested while a %s awaits an earlier member list',
    async (phase) => {
      const store = makeStore(new FakeServerConnection([]));
      store.realtimeSync.markCaughtUp('previous-cursor');
      const rooms = ['first', 'late'].map(
        (id) => new RoomWithViewerState({ room: new Room({ id }), viewerState: { isMember: true } })
      );
      for (const room of rooms) store.projection.rooms.set(room.room?.id ?? '', room);
      await store.rooms.members('first').loadInitial();
      const gate = deferred<MemberDirectoryPage>();
      apiMocks.listRoomMembers.mockClear();
      apiMocks.listRoomMembers.mockReturnValueOnce(gate.promise);
      apiMocks.readRealtimeResource.mockImplementation(async (family) =>
        family === 'rooms' ? [roomResource(rooms)] : []
      );
      store.realtimeProjectionHandler(
        new RealtimeProjectionUpdate(
          phase === 'snapshot'
            ? { reset: true }
            : {
                event: new RealtimeEvent({ event: { case: 'viewerPermissionsChanged', value: {} } })
              }
        )
      );
      const recovery =
        phase === 'snapshot'
          ? store.completeRealtimeCatchUp('snapshot-cursor')
          : store.waitForRealtimeReconciliation();
      await vi.waitFor(() => expect(apiMocks.listRoomMembers).toHaveBeenCalledOnce());
      store.loadRoomMembers('late');
      expect(apiMocks.listRoomMembers).toHaveBeenCalledOnce();
      gate.resolve({ members: [], totalCount: 0, hasMore: false });
      await recovery;
      await flushPromises();
      expect(store.rooms.members('late').hasLoadedAll).toBe(true);
      expect(apiMocks.listRoomMembers).toHaveBeenCalledTimes(2);
      store.dispose();
    }
  );

  it('refreshes cached universal membership at the event cursor', async () => {
    apiMocks.listRoomMembers.mockClear();
    const store = makeStore(new FakeServerConnection([]));
    for (const id of ['first', 'second']) {
      store.projection.rooms.set(
        id,
        new RoomWithViewerState({
          room: new Room({ id, universal: true }),
          viewerState: { isMember: true }
        })
      );
      await store.rooms.members(id).loadInitial();
    }
    apiMocks.listRoomMembers.mockClear();
    store.realtimeProjectionHandler(
      new RealtimeProjectionUpdate({
        cursor: 'role-change',
        event: new RealtimeEvent({
          event: { case: 'roleAssigned', value: { userId: 'U2', roleName: 'helper' } }
        })
      })
    );
    await store.waitForRealtimeReconciliation();
    expect(apiMocks.listRoomMembers).toHaveBeenCalledTimes(2);
    for (const id of ['first', 'second']) {
      expect(apiMocks.listRoomMembers).toHaveBeenCalledWith(id, '', 250, 0, {
        minimumCursor: 'role-change'
      });
    }
    store.dispose();
  });

  it('keeps projected DM member IDs before their shared profiles arrive', () => {
    const store = makeStore(new FakeServerConnection([]));
    store.projection.rooms.set(
      'dm',
      new RoomWithViewerState({
        room: new Room({ id: 'dm', kind: RoomKind.DM }),
        memberUserIds: ['U2', 'U3']
      })
    );

    const requests = apiMocks.listRoomMembers.mock.calls.length;
    const members = store.rooms.members('dm');
    expect(members.totalCount).toBe(2);
    expect(members.hasLoadedAll).toBe(true);
    expect(members.members).toEqual([]);
    members.ensureLoaded();
    expect(apiMocks.listRoomMembers).toHaveBeenCalledTimes(requests);

    store.projection.users.set(
      'U2',
      new DirectoryMember({
        user: { id: 'U2', login: 'alice', displayName: 'Alice' }
      })
    );
    expect(members.members.map((member) => member.displayName)).toEqual(['Alice']);
    store.projection.users.set(
      'U3',
      new DirectoryMember({
        user: { id: 'U3', login: 'bob', displayName: 'Bob' }
      })
    );
    expect(members.members.map((member) => member.displayName)).toEqual(['Alice', 'Bob']);
    store.dispose();
  });

  it('keeps retained room members reactive after the route that created them closes', () => {
    const store = makeStore(new FakeServerConnection([]));
    let members!: ReturnType<typeof store.rooms.members>;
    const closeRoute = effectRoot(() => {
      effect(() => {
        members = store.rooms.members('a');
        expect(members.members).toEqual([]);
      });
    });

    closeRoute();
    store.projection.users.set(
      'U2',
      new DirectoryMember({
        user: { id: 'U2', login: 'two', displayName: 'Two' }
      })
    );
    store.projection.rooms.set(
      'a',
      new RoomWithViewerState({
        room: new Room({ id: 'a', kind: RoomKind.DM }),
        memberUserIds: ['U2']
      })
    );

    expect(members.members.map((member) => member.id)).toEqual(['U2']);
    store.dispose();
  });

  it('keeps presence for the whole server without a room or mounted component', () => {
    const store = makeStore(new FakeServerConnection([]));
    store.realtimeProjectionHandler(presenceChanged('U2', PresenceStatus.AWAY));

    expect(store.presence.get('U2')).toBe(PresenceStatus.AWAY);
    const version = store.presence.version;
    store.realtimeProjectionHandler(presenceChanged('U2', PresenceStatus.OFFLINE));
    expect(store.presence.get('U2')).toBe(PresenceStatus.OFFLINE);
    expect(store.presence.version).toBeGreaterThan(version);

    store.realtimeProjectionHandler(new RealtimeProjectionUpdate({ reset: true }));
    expect(store.presence.get('U2')).toBeUndefined();
    store.dispose();
  });

  it('does not overwrite known presence with users that omit presence', () => {
    const store = makeStore(new FakeServerConnection([]));
    store.realtimeProjectionHandler(presenceChanged('U2', PresenceStatus.AWAY));

    store.realtimeProjectionHandler(
      usersResource([new User({ id: 'U2', displayName: 'Two' })], false)
    );
    expect(store.presence.get('U2')).toBe(PresenceStatus.AWAY);

    store.realtimeProjectionHandler(
      usersResource(
        [new User({ id: 'U2', displayName: 'Two', presenceStatus: PresenceStatus.ONLINE })],
        false
      )
    );
    expect(store.presence.get('U2')).toBe(PresenceStatus.ONLINE);
    store.dispose();
  });

  it('replaces all presence with a complete users resource', () => {
    const store = makeStore(new FakeServerConnection([]));
    store.realtimeProjectionHandler(presenceChanged('U2', PresenceStatus.AWAY));
    store.realtimeProjectionHandler(presenceChanged('U3', PresenceStatus.AWAY));

    store.realtimeProjectionHandler(
      usersResource(
        [
          new User({ id: 'U3', presenceStatus: PresenceStatus.DO_NOT_DISTURB }),
          new User({ id: 'U4' })
        ],
        true
      )
    );

    expect(store.presence.get('U2')).toBeUndefined();
    expect(store.presence.get('U3')).toBe(PresenceStatus.DO_NOT_DISTURB);
    expect(store.presence.get('U4')).toBeUndefined();
    store.dispose();
  });

  it('forgets presence when the server store is disposed', () => {
    const store = makeStore(new FakeServerConnection([]));
    store.realtimeProjectionHandler(presenceChanged('U2', PresenceStatus.AWAY));

    store.dispose();

    expect(store.presence.get('U2')).toBeUndefined();
  });

  it('retains member lists across A to B to A navigation and clears them on reset', async () => {
    const store = makeStore(new FakeServerConnection([]));
    const a = store.rooms.members('a');
    await a.loadInitial();
    await store.rooms.members('b').loadInitial();
    const requests = apiMocks.listRoomMembers.mock.calls.length;
    expect(store.rooms.members('a')).toBe(a);
    store.rooms.members('a').ensureLoaded();
    await flushPromises();
    expect(apiMocks.listRoomMembers).toHaveBeenCalledTimes(requests);
    store.realtimeProjectionHandler(new RealtimeProjectionUpdate({ reset: true }));
    expect(a.hasFirstPage).toBe(false);
    a.ensureLoaded();
    await flushPromises();
    expect(apiMocks.listRoomMembers).toHaveBeenCalledTimes(requests + 1);
  });

  it('applies a leave to an inactive retained room without relisting', async () => {
    const store = makeStore(new FakeServerConnection([]));
    const a = store.rooms.members('a');
    apiMocks.listRoomMembers.mockResolvedValueOnce({
      members: [],
      memberIds: ['U2'],
      totalCount: 1,
      hasMore: false
    });
    await a.loadInitial();
    expect(a.totalCount).toBe(1);
    await store.rooms.members('b').loadInitial();
    const requests = apiMocks.listRoomMembers.mock.calls.length;
    store.realtimeProjectionHandler(
      new RealtimeProjectionUpdate({
        event: new RealtimeEvent({
          id: 'leave-a',
          actorId: 'U2',
          event: { case: 'userLeftRoom', value: new UserLeftRoomEvent({ roomId: 'a' }) }
        })
      })
    );
    expect(a.members).toEqual([]);
    expect(a.totalCount).toBe(0);
    expect(apiMocks.listRoomMembers).toHaveBeenCalledTimes(requests);
  });
});

describe('ServerStateStore unified realtime resources', () => {
  it.each(['full read', 'limited read', 'no read', 'not a member', 'removed'] as const)(
    'reconciles a retained timeline against live room access after a warm snapshot: %s',
    async (access) => {
      const store = makeStore(new FakeServerConnection([]));
      const grants = (read: boolean, interactions: boolean) => [
        { permission: 'message.read', granted: read },
        { permission: 'message.read-interactions', granted: interactions },
        { permission: 'message.post', granted: true }
      ];
      store.projection.rooms.set(
        'R1',
        new RoomWithViewerState({
          room: { id: 'R1', name: 'general' },
          viewerState: { isMember: true, permissions: grants(true, true) }
        })
      );
      const messages = store.rooms.messages('R1');
      await flushPromises();
      messages.ingestEvent({
        id: 'M1',
        createdAt: '2026-09-23T00:00:00Z',
        actorId: 'U2',
        event: {
          kind: TimelineEventKind.MessagePosted,
          roomId: 'R1',
          body: 'Retained message',
          attachments: [],
          replyCount: 0,
          threadParticipants: [],
          reactions: []
        }
      });
      const retained = messages.rootEvents;
      expect(retained).toHaveLength(1);
      store.realtimeSync.markCaughtUp('live');

      store.realtimeSync.acceptProjectionEvent(undefined, true);
      store.realtimeProjectionHandler(
        new RealtimeProjectionUpdate({ reset: true, retainView: true })
      );
      store.realtimeProjectionHandler(
        new RealtimeProjectionUpdate({
          resource: roomResource(
            access === 'removed'
              ? []
              : [
                  new RoomWithViewerState({
                    room: { id: 'R1', name: 'general' },
                    viewerState: {
                      isMember: access !== 'not a member',
                      permissions: grants(access === 'full read', access !== 'no read')
                    }
                  })
                ]
          )
        })
      );

      if (access === 'full read') {
        expect(messages.rootEvents).toEqual(retained);
        expect(messages.isInitialLoading).toBe(false);
      } else {
        expect(messages.rootEvents).toEqual([]);
        store.realtimeProjectionHandler(
          new RealtimeProjectionUpdate({ reset: true, retainView: true })
        );
        expect(messages.rootEvents).toEqual([]);
        if (access === 'removed') expect(store.roomList.rooms).toEqual([]);
      }
    }
  );

  it('keeps retained rows through a failed warm snapshot read and replaces them on retry', async () => {
    const store = makeStore(new FakeServerConnection([]));
    const room = new RoomWithViewerState({
      room: { id: 'R1', name: 'Live room' },
      viewerState: {
        isMember: true,
        permissions: [
          { permission: 'message.read', granted: true },
          { permission: 'message.read-interactions', granted: true },
          { permission: 'message.post', granted: true }
        ]
      }
    });
    store.projection.rooms.set('R1', room);
    const messages = store.rooms.messages('R1');
    await flushPromises();
    messages.ingestEvent({
      id: 'retained',
      createdAt: '2026-09-23T00:00:00Z',
      actorId: 'U2',
      event: {
        kind: TimelineEventKind.MessagePosted,
        roomId: 'R1',
        body: 'Retained text',
        attachments: [],
        replyCount: 0,
        threadParticipants: [],
        reactions: []
      }
    });
    store.realtimeSync.markCaughtUp('live');
    const api = vi.mocked(createRoomTimelineAPI).mock.results.at(-1)!.value;
    const read = vi.mocked(api.getRoomEvents);
    const freshPage = await api.getRoomEvents('R1');
    read.mockClear();
    read.mockRejectedValueOnce(new Error('offline')).mockResolvedValueOnce(freshPage);

    store.realtimeSync.acceptProjectionEvent(undefined, true);
    store.realtimeProjectionHandler(
      new RealtimeProjectionUpdate({ reset: true, retainView: true })
    );
    store.realtimeProjectionHandler(
      new RealtimeProjectionUpdate({ resource: roomResource([room]) })
    );
    const error = vi.spyOn(console, 'error').mockImplementation(() => {});
    try {
      await expect(store.completeRealtimeCatchUp('first')).rejects.toThrow('offline');
      expect(messages.rootEvents[0]?.event).toMatchObject({ body: 'Retained text' });
      await store.completeRealtimeCatchUp('retry');
      expect(store.rooms.messages('R1')).toBe(messages);
      // An authoritative empty page must replace the retained rows too.
      expect(messages.rootEvents).toEqual([]);
      expect(read).toHaveBeenCalledTimes(2);
    } finally {
      error.mockRestore();
    }
  });

  it('keeps the normal room projection and timeline during a warm snapshot', () => {
    const fake = new FakeServerConnection([]);
    const store = makeStore(fake);
    const viewer = new GetViewerResponse({ user: { profile: { id: 'U1' } } });
    store.projection.viewer = viewer;
    store.projection.rooms.set(
      'R1',
      new RoomWithViewerState({
        room: { id: 'R1' },
        viewerState: {
          isMember: true,
          permissions: [{ permission: 'message.read', granted: true }]
        }
      })
    );
    const messages = store.rooms.messages('R1');
    const resetMessages = vi.spyOn(messages, 'resetProjectionState');

    store.realtimeProjectionHandler(
      new RealtimeProjectionUpdate({
        reset: true,
        retainView: true
      })
    );

    expect(store.projection.viewer).toBe(viewer);
    expect(store.projection.rooms.has('R1')).toBe(true);
    expect(resetMessages).not.toHaveBeenCalled();
    expect(fake.invalidatePrivateData).not.toHaveBeenCalled();
  });

  it('keeps room access across a reset until a room update denies it', () => {
    const store = makeStore(new FakeServerConnection([]));
    const losses: RoomAccessLoss[] = [];
    store.onRoomAccessLost((loss) => losses.push(loss));

    store.realtimeProjectionHandler(
      new RealtimeProjectionUpdate({ reset: true, privacyReset: true })
    );
    expect(losses).toEqual([]);

    store.realtimeProjectionHandler(
      new RealtimeProjectionUpdate({
        resource: roomResource([
          new RoomWithViewerState({
            room: new Room({ id: 'R1' }),
            viewerState: new RoomViewerState({ isMember: false })
          })
        ])
      })
    );
    expect(losses).toContainEqual({ roomId: 'R1', messagesOnly: false, removed: false });
  });

  it.each([
    'unchanged owner',
    'unchanged member',
    'revoked',
    'room revoked',
    'read narrowed',
    'posting granted',
    'posting revoked',
    'failed',
    'privilege expired',
    'reset while pending'
  ])('reconciles permission changes without resetting the view: %s', async (change) => {
    const fake = new FakeServerConnection([]);
    const store = makeStore(fake);
    const viewer = new GetViewerResponse({
      user: { profile: { id: 'U1' } },
      privilegedMode: { active: true },
      capabilities: {
        grants: [{ capability: 'admin.view-system', granted: change === 'unchanged owner' }]
      },
      viewerPermissions: { permissions: [{ permission: 'role.manage', granted: true }] }
    });
    store.projection.viewer = viewer;
    store.projection.rooms.set(
      'R1',
      new RoomWithViewerState({
        room: { id: 'R1' },
        viewerState: {
          isMember: true,
          permissions: [
            { permission: 'message.read', granted: true },
            { permission: 'message.post-in-interactions', granted: change === 'posting revoked' }
          ]
        }
      })
    );
    store.realtimeSync.markCaughtUp('retained');
    const resetMessages = vi.spyOn(store.rooms.messages('R1'), 'resetProjectionState');
    const revokeMessages = vi.spyOn(store.rooms.messages('R1'), 'clearForAccessRevocation');
    const revokeCall = vi.fn((loss: RoomAccessLoss) => loss.messagesOnly);
    store.onRoomAccessLost((loss) => {
      if (!loss.messagesOnly) revokeCall(loss);
    });
    let release!: () => void;
    const gate = new Promise<void>((resolve) => {
      release = resolve;
    });
    apiMocks.readRealtimeResource.mockImplementation(async (family) => {
      await gate;
      if (change === 'failed') throw new Error('offline');
      if (family === 'viewer')
        return [
          new RealtimeResourceUpdate({
            resource: {
              case: 'viewer',
              value:
                change === 'revoked'
                  ? new GetViewerResponse({ user: viewer.user })
                  : change === 'privilege expired'
                    ? new GetViewerResponse({ ...viewer, privilegedMode: { active: false } })
                    : viewer
            }
          })
        ];
      if (family === 'rooms')
        return [
          roomResource(
            change === 'room revoked'
              ? []
              : [
                  new RoomWithViewerState({
                    room: { id: 'R1' },
                    viewerState: {
                      isMember: true,
                      permissions: [
                        { permission: 'message.read', granted: change !== 'read narrowed' },
                        {
                          permission: 'message.post-in-interactions',
                          granted: change === 'posting granted'
                        }
                      ]
                    }
                  })
                ]
          )
        ];
      if (family === 'roomGroups')
        return [
          new RealtimeResourceUpdate({
            resource: {
              case: 'roomGroups',
              value: new ListRoomGroupsResponse()
            }
          })
        ];
      return [];
    });
    store.realtimeProjectionHandler(
      new RealtimeProjectionUpdate({
        cursor: 'permission-event',
        event: new RealtimeEvent({
          event: {
            case: 'rolePermissionsChanged',
            value: { roleName: 'everyone' }
          }
        })
      })
    );
    expect(store.checkingPermissions).toBe(true);
    expect(store.projection.viewer).toBe(viewer);
    expect(resetMessages).not.toHaveBeenCalled();
    await vi.waitFor(() =>
      expect(apiMocks.readRealtimeResource).toHaveBeenCalledWith('viewer', 'permission-event')
    );
    if (change === 'reset while pending') {
      store.realtimeProjectionHandler(
        new RealtimeProjectionUpdate({ reset: true, privacyReset: true })
      );
    }
    release();
    if (change === 'reset while pending') await store.waitForRealtimeReconciliation();
    await vi.waitFor(() => expect(store.checkingPermissions).toBe(false));
    expect(apiMocks.readRealtimeResource).toHaveBeenCalledWith('viewer', 'permission-event');
    expect(fake.forceReconnect).not.toHaveBeenCalled();
    expect(store.realtimeSync.resumeCursor).toBe('retained');
    expect(store.realtimeSync.hasUsableProjection).toBe(true);
    expect(eventMocks.permissionsChanged).toHaveBeenCalled();
    if (change !== 'reset while pending') {
      expect(fake.invalidatePrivateData).not.toHaveBeenCalled();
      expect(resetMessages).not.toHaveBeenCalled();
    } else {
      expect(fake.invalidatePrivateData).toHaveBeenCalledOnce();
      expect(resetMessages).toHaveBeenCalledOnce();
      expect(store.projection.viewer).toBeNull();
    }
    if (
      ['room revoked', 'read narrowed', 'posting granted', 'posting revoked', 'failed'].includes(
        change
      )
    ) {
      expect(revokeMessages).toHaveBeenCalled();
    } else expect(revokeMessages).not.toHaveBeenCalled();
    if (change === 'failed') {
      expect(store.projection.viewer).toBeNull();
      await expect(store.waitForRealtimeReconciliation()).rejects.toThrow('offline');
    }
    if (change === 'read narrowed') expect(revokeCall).not.toHaveBeenCalled();
  });

  it.each(['localRoleAssigned', 'localRoleRevoked'] as const)(
    'fences older room reads on %s without changing server badges',
    async (change) => {
      const store = makeStore(new FakeServerConnection([]));
      const room = new RoomWithViewerState({
        room: { id: 'R1', groupId: 'G1' },
        viewerState: {
          isMember: true,
          permissions: [{ permission: 'message.read', granted: true }]
        }
      });
      store.projection.rooms.set('R1', room);
      store.projection.users.set(
        'U1',
        new DirectoryMember({ user: { id: 'U1' }, roles: ['server'] })
      );
      const thread = store.rooms.thread('R1', 'root');
      await flushPromises();
      const hydrate = vi.spyOn(thread, 'hydrateRealtimeProjection').mockResolvedValue(true);
      let release!: () => void;
      const earlier = new Promise<void>((resolve) => {
        release = resolve;
      });
      apiMocks.readRealtimeResource.mockImplementation(async (family, cursor) => {
        if (family !== 'rooms') return [];
        if (cursor === 'old') await earlier;
        return [roomResource([room])];
      });
      store.realtimeProjectionHandler(
        new RealtimeProjectionUpdate({
          cursor: 'old',
          event: new RealtimeEvent({ event: { case: 'roomLayoutChanged', value: {} } })
        })
      );
      await vi.waitFor(() =>
        expect(apiMocks.readRealtimeResource).toHaveBeenCalledWith('rooms', 'old')
      );
      store.realtimeProjectionHandler(
        new RealtimeProjectionUpdate({
          cursor: 'current',
          event: new RealtimeEvent({
            event: {
              case: 'viewerPermissionsChanged',
              value: { change: { case: change, value: {} } }
            }
          })
        })
      );
      expect(thread.needsAccessRestore).toBe(true);
      release();
      await store.waitForRealtimeReconciliation();
      expect(hydrate).toHaveBeenCalledOnce();
      expect(hydrate).toHaveBeenCalledWith('current', expect.any(Function));
      expect(store.projection.users.get('U1')?.roles).toEqual(['server']);
      expect(apiMocks.readRealtimeResource).toHaveBeenCalledWith('notifications', 'current');
    }
  );

  it('restores only rooms covered by a partial read during a private refresh', async () => {
    const store = makeStore(new FakeServerConnection([]));
    const rooms = ['A', 'B', 'C'].map(
      (id) =>
        new RoomWithViewerState({
          room: { id },
          viewerState: {
            isMember: true,
            permissions: [{ permission: 'message.read', granted: true }]
          }
        })
    );
    for (const room of rooms) store.projection.rooms.set(room.room?.id ?? '', room);
    const messages = store.rooms.messages('B');
    const hydrate = vi.spyOn(messages, 'hydrateRealtimeProjection').mockResolvedValue(true);
    const pins = vi.spyOn(store.rooms.pins('C'), 'restoreAfterAccessGrant');
    const files = vi.spyOn(store.rooms.files('C'), 'restoreAfterAccessGrant');
    const full = deferred<RealtimeResourceUpdate[]>();
    apiMocks.readRealtimeResource.mockImplementation(async (family) =>
      family === 'rooms' ? full.promise : []
    );
    store.realtimeProjectionHandler(
      new RealtimeProjectionUpdate({
        cursor: 'delete',
        event: new RealtimeEvent({ event: { case: 'roleDeleted', value: { roleName: 'helper' } } })
      })
    );
    store.realtimeProjectionHandler(
      new RealtimeProjectionUpdate({
        resource: new RealtimeResourceUpdate({
          resource: roomResource([rooms[0]]).resource,
          replace: false
        })
      })
    );
    expect(messages.needsAccessRestore).toBe(true);
    expect(pins).not.toHaveBeenCalled();
    expect(files).not.toHaveBeenCalled();
    full.resolve([roomResource(rooms)]);
    await store.waitForRealtimeReconciliation();
    expect(hydrate).toHaveBeenCalledWith('delete', expect.any(Function));
    expect(pins).toHaveBeenCalled();
    expect(files).toHaveBeenCalled();
  });

  it('clears local thread access when privileged mode expires', async () => {
    const store = makeStore(new FakeServerConnection([]));
    store.projection.viewer = new GetViewerResponse({
      user: { profile: { id: 'U1' } },
      privilegedMode: {
        active: true,
        activeSelection: {
          localAssignments: [
            {
              roleName: 'owner',
              target: {
                target: { case: 'thread', value: { roomId: 'R1', threadRootEventId: 'root' } }
              }
            }
          ]
        }
      }
    });
    const thread = store.rooms.thread('R1', 'root');
    const expire = store.expirePrivilegedMode();
    expect(thread.needsAccessRestore).toBe(true);
    await expire;
  });

  it('drains queued resource reads before replacing their authority', async () => {
    const store = makeStore(new FakeServerConnection([]));
    const releases: Array<() => void> = [];
    apiMocks.readRealtimeRooms.mockImplementation(async () => {
      await new Promise<void>((resolve) => {
        releases.push(resolve);
      });
      return [];
    });
    for (const cursor of ['first', 'queued']) {
      store.realtimeProjectionHandler(
        new RealtimeProjectionUpdate({
          cursor,
          event: new RealtimeEvent({
            event: { case: 'roomReadStateChanged', value: { roomId: 'R1' } }
          })
        })
      );
      if (cursor === 'first') await vi.waitFor(() => expect(releases).toHaveLength(1));
    }
    store.realtimeProjectionHandler(
      new RealtimeProjectionUpdate({
        cursor: 'permission',
        event: new RealtimeEvent({
          event: { case: 'viewerPermissionsChanged', value: {} }
        })
      })
    );
    releases[0]();
    await vi.waitFor(() => expect(releases).toHaveLength(2));
    expect(apiMocks.readRealtimeRooms).toHaveBeenLastCalledWith(new Set(['R1']), 'permission');
    expect(apiMocks.readRealtimeResource).not.toHaveBeenCalledWith('viewer', 'permission');
    releases[1]();
    await store.waitForRealtimeReconciliation();
    expect(apiMocks.readRealtimeResource).toHaveBeenCalledWith('viewer', 'permission');
  });

  it('restores the same room store after a failed authority read is retried', async () => {
    const fake = new FakeServerConnection([]);
    const store = makeStore(fake);
    const room = new RoomWithViewerState({
      room: { id: 'R1' },
      viewerState: {
        isMember: true,
        permissions: [{ permission: 'message.read', granted: true }]
      }
    });
    store.projection.rooms.set('R1', room);
    store.realtimeSync.markCaughtUp('retained');
    const messages = store.rooms.messages('R1');
    const hydrate = vi.spyOn(messages, 'hydrateRealtimeProjection').mockResolvedValue(true);
    let fail = true;
    apiMocks.readRealtimeResource.mockImplementation(async (family) => {
      if (family !== 'rooms') return [];
      if (fail) throw new Error('room offline');
      return [roomResource([room])];
    });
    const event = new RealtimeProjectionUpdate({
      cursor: 'retry',
      event: new RealtimeEvent({
        event: { case: 'viewerPermissionsChanged', value: {} }
      })
    });
    store.realtimeProjectionHandler(event);
    await expect(store.waitForRealtimeReconciliation()).rejects.toThrow('room offline');
    expect(store.projection.rooms.has('R1')).toBe(false);
    fail = false;
    store.realtimeProjectionHandler(event);
    await store.waitForRealtimeReconciliation();
    expect(store.rooms.messages('R1')).toBe(messages);
    expect(store.projection.rooms.get('R1')).toBe(room);
    expect(hydrate).toHaveBeenCalledWith('retry', expect.any(Function));
    expect(fake.forceReconnect).not.toHaveBeenCalled();
    expect(store.realtimeSync.hasUsableProjection).toBe(true);
  });

  it.each(['deactivate', 'dispose'])('fences a pending permission check on %s', async (action) => {
    const fake = new FakeServerConnection([]);
    const store = makeStore(fake);
    store.projection.viewer = new GetViewerResponse({
      user: { profile: { id: 'U1' } },
      privilegedMode: { active: true }
    });
    let release!: () => void;
    const gate = new Promise<void>((resolve) => {
      release = resolve;
    });
    apiMocks.readRealtimeResource.mockImplementation(async (family) => {
      await gate;
      return family === 'viewer'
        ? [
            new RealtimeResourceUpdate({
              resource: {
                case: 'viewer',
                value: new GetViewerResponse({
                  user: { profile: { id: 'U1' } },
                  privilegedMode: { active: true }
                })
              }
            })
          ]
        : [];
    });
    store.realtimeProjectionHandler(
      new RealtimeProjectionUpdate({
        event: new RealtimeEvent({
          event: { case: 'viewerPermissionsChanged', value: {} }
        })
      })
    );
    await vi.waitFor(() => expect(apiMocks.readRealtimeResource).toHaveBeenCalled());
    if (action === 'deactivate') {
      fake.forceReconnect.mockImplementationOnce(() =>
        store.realtimeSync.markCaughtUp(
          'fresh',
          store.realtimeSync.pendingAuthorizationRefreshGeneration
        )
      );
      await store.setPrivilegedMode(false);
    } else store.dispose();
    const viewer = store.projection.viewer;
    release();
    await store.waitForRealtimeReconciliation();
    expect(store.projection.viewer).toBe(viewer);
    expect(store.checkingPermissions).toBe(false);
  });

  it('ignores stale authority responses after a newer check finishes', async () => {
    const store = makeStore(new FakeServerConnection([]));
    let release!: () => void;
    const gate = new Promise<void>((resolve) => {
      release = resolve;
    });
    apiMocks.readRealtimeResource.mockImplementation(async (family, cursor) => {
      if (cursor === 'older') await gate;
      if (family !== 'viewer') return [];
      return [
        new RealtimeResourceUpdate({
          resource: {
            case: 'viewer',
            value: new GetViewerResponse({
              user: { profile: { id: 'U1' } },
              viewerPermissions: {
                permissions: [{ permission: 'role.manage', granted: cursor === 'older' }]
              }
            })
          }
        })
      ];
    });
    const change = (cursor: string) =>
      store.realtimeProjectionHandler(
        new RealtimeProjectionUpdate({
          cursor,
          event: new RealtimeEvent({ event: { case: 'viewerPermissionsChanged', value: {} } })
        })
      );
    change('older');
    await vi.waitFor(() =>
      expect(apiMocks.readRealtimeResource).toHaveBeenCalledWith('viewer', 'older')
    );
    change('newer');
    await vi.waitFor(() => expect(store.checkingPermissions).toBe(false));
    release();
    await store.waitForRealtimeReconciliation();
    expect(store.projection.viewer?.viewerPermissions?.permissions[0].granted).toBe(false);
  });

  it('retains every role change when a newer permission check supersedes an older check', async () => {
    const store = makeStore(new FakeServerConnection([]));
    store.projection.users.set(
      'U1',
      new DirectoryMember({ user: { id: 'U1' }, roles: ['first', 'second'] })
    );
    let release!: () => void;
    const gate = new Promise<void>((resolve) => {
      release = resolve;
    });
    apiMocks.readRealtimeResource.mockImplementation(async () => {
      await gate;
      return [];
    });
    for (const roleName of ['first', 'second']) {
      store.realtimeProjectionHandler(
        new RealtimeProjectionUpdate({
          cursor: roleName,
          event: new RealtimeEvent({ event: { case: 'roleDeleted', value: { roleName } } })
        })
      );
    }
    release();
    await store.waitForRealtimeReconciliation();
    expect(store.projection.users.get('U1')?.roles).toEqual([]);
    expect(store.checkingPermissions).toBe(false);
  });

  it('reauthorizes independent caches even when one authority read fails', async () => {
    const store = makeStore(new FakeServerConnection([]));
    const search = vi.fn();
    store.onPermissionsChanged(search);
    const members = vi.spyOn(store.rooms.members('R1'), 'refresh').mockResolvedValue();
    store.loadRoomMembers('R1');
    apiMocks.readRealtimeResource.mockImplementation(async (family) => {
      if (family === 'viewer') throw new Error('viewer offline');
      if (family === 'rooms')
        return [
          roomResource([
            new RoomWithViewerState({ room: { id: 'R1' }, viewerState: { isMember: true } })
          ])
        ];
      return [];
    });
    store.realtimeProjectionHandler(
      new RealtimeProjectionUpdate({
        cursor: 'permission-event',
        event: new RealtimeEvent({
          event: {
            case: 'rolePermissionsChanged',
            value: { roleName: 'everyone' }
          }
        })
      })
    );
    await expect(store.waitForRealtimeReconciliation()).rejects.toThrow('viewer offline');
    expect(search).toHaveBeenCalledOnce();
    expect(members).toHaveBeenCalledWith({ reauthorize: true });
    expect(store.checkingPermissions).toBe(false);
  });

  it('keeps its cursor and messages when another user receives a role', () => {
    const fake = new FakeServerConnection([]);
    const store = makeStore(fake);
    store.realtimeSync.markCaughtUp('retained');
    const resetMessages = vi.spyOn(store.rooms.messages('room'), 'resetProjectionState');
    store.realtimeProjectionHandler(
      new RealtimeProjectionUpdate({
        event: new RealtimeEvent({
          event: { case: 'roleAssigned', value: { userId: 'U2', roleName: 'helper' } }
        })
      })
    );
    expect(fake.invalidatePrivateData).not.toHaveBeenCalled();
    expect(resetMessages).not.toHaveBeenCalled();
    expect(store.realtimeSync.resumeCursor).toBe('retained');
  });
  it('applies canonical room resources without a realtime-specific room shape', () => {
    const store = makeStore(new FakeServerConnection([]));

    store.realtimeProjectionHandler(
      new RealtimeProjectionUpdate({
        resource: roomResource([
          new RoomWithViewerState({
            room: new Room({ id: 'R1', name: 'General' }),
            viewerState: new RoomViewerState({ isMember: true }),
            memberUserIds: ['U1', 'U2'],
            hasMessageHistory: true
          })
        ])
      })
    );

    expect(store.projection.rooms.get('R1')).toMatchObject({
      memberUserIds: ['U1', 'U2'],
      hasMessageHistory: true
    });
  });

  it('applies the canonical public server resource', () => {
    const store = makeStore(new FakeServerConnection([]));

    store.realtimeProjectionHandler(
      new RealtimeProjectionUpdate({
        resource: new RealtimeResourceUpdate({
          resource: {
            case: 'server',
            value: new ServerPublicProfile({ name: 'Canonical Server', version: '0.5.0' })
          }
        })
      })
    );

    expect(store.serverInfo.name).toBe('Canonical Server');
    expect(store.serverInfo.version).toBe('0.5.0');
  });

  it('applies deactivation and reactivation events without removing the profile', () => {
    const store = makeStore(new FakeServerConnection([]));
    store.projection.users.set(
      'U2',
      new DirectoryMember({ user: new User({ id: 'U2', login: 'bob' }) })
    );
    for (const deactivated of [true, false]) {
      store.realtimeProjectionHandler(
        new RealtimeProjectionUpdate({
          event: new RealtimeEvent({
            event: {
              case: 'userAccountDeactivationChanged',
              value: new UserAccountDeactivationChangedEvent({ userId: 'U2', deactivated })
            }
          })
        })
      );
      expect(store.projection.users.isDeactivated('U2')).toBe(deactivated);
      expect(store.projection.users.view('U2')?.login).toBe('bob');
    }
  });

  it('scrubs a removed user before its authoritative resource refresh completes', () => {
    const store = makeStore(new FakeServerConnection([]));
    store.projection.users.set(
      'U2',
      new DirectoryMember({ user: new User({ id: 'U2', login: 'bob' }) })
    );

    store.realtimeProjectionHandler(userDeleted('U2'));

    expect(store.projection.users.has('U2')).toBe(false);
    expect(eventMocks.userDeleted).toHaveBeenCalledWith('U2');
  });

  it('purges loaded message views of a deleted user without a reconnect', async () => {
    const store = makeStore(new FakeServerConnection([]));
    const messages = store.rooms.messages('R1');
    const files = store.rooms.files('R1');
    const pins = store.rooms.pins('R1');
    await flushPromises(20);
    const scrub = vi.spyOn(messages, 'scrubUserReferences');
    const refreshWindow = vi.spyOn(messages, 'refreshCurrentWindow');
    const resetFiles = vi.spyOn(files, 'reset');
    const resetPins = vi.spyOn(pins, 'reset');
    const resetGeneration = store.realtimeSync.resetGeneration;

    store.realtimeProjectionHandler(
      new RealtimeProjectionUpdate({
        cursor: 'deleted-cursor',
        event: new RealtimeEvent({
          cursor: 'deleted-cursor',
          event: {
            case: 'userAccountDeleted',
            value: new UserAccountDeletedEvent({ userId: 'U2' })
          }
        })
      })
    );
    await store.waitForRealtimeReconciliation();

    expect(scrub).toHaveBeenCalledWith('U2');
    expect(resetFiles).toHaveBeenCalledWith({ rehydrateRetained: true });
    expect(resetPins).toHaveBeenCalledWith({ rehydrateRetained: true });
    // The loaded window is read again at the cursor of the deletion event.
    expect(refreshWindow.mock.calls[0]?.[2]).toBe('deleted-cursor');
    // The projection and its resume cursor stay: no snapshot is necessary.
    expect(store.realtimeSync.resetGeneration).toBe(resetGeneration);
  });

  it.each([true, false])(
    'reads conversation activity from the server only for interaction-only access (broad read %s)',
    async (broad) => {
      const store = makeStore(new FakeServerConnection([]));
      const room = new RoomWithViewerState({
        room: { id: 'R1', kind: RoomKind.CHANNEL, private: true },
        viewerState: {
          isMember: true,
          permissions: [
            { permission: 'message.read', granted: broad },
            { permission: 'message.read-interactions', granted: true }
          ]
        }
      });
      store.projection.rooms.set('R1', room);
      const createdAt = Timestamp.fromDate(new Date('2026-10-23T12:00:00Z'));
      if (!broad) {
        const updated = room.clone();
        updated.lastMessageAt = createdAt;
        apiMocks.readRealtimeRooms.mockResolvedValueOnce([roomResource([updated])]);
      }
      store.realtimeProjectionHandler(
        new RealtimeProjectionUpdate({
          cursor: 'post',
          event: new RealtimeEvent({
            id: 'REPLY',
            createdAt,
            event: { case: 'messagePosted', value: { roomId: 'R1', threadRootEventId: 'ROOT' } }
          })
        })
      );
      await store.waitForRealtimeReconciliation();
      if (broad) expect(apiMocks.readRealtimeRooms).not.toHaveBeenCalled();
      else
        expect(apiMocks.readRealtimeRooms).toHaveBeenCalledExactlyOnceWith(new Set(['R1']), 'post');
      expect(store.projection.rooms.get('R1')?.lastMessageAt).toEqual(createdAt);
    }
  );

  it('coalesces the resource hints from a post before starting reads', async () => {
    const store = makeStore(new FakeServerConnection([]));
    store.rooms.messages('R1');
    await flushPromises(20);
    apiMocks.readRealtimeRooms.mockClear();
    store.realtimeProjectionHandler(
      new RealtimeProjectionUpdate({
        cursor: 'z-post',
        event: new RealtimeEvent({
          id: 'POST',
          event: {
            case: 'messagePosted',
            value: { roomId: 'R1' }
          }
        })
      })
    );
    store.realtimeProjectionHandler(
      new RealtimeProjectionUpdate({
        cursor: 'n-notification',
        event: new RealtimeEvent({
          event: {
            case: 'notificationUnreadStateChanged',
            value: { roomId: 'R1' }
          }
        })
      })
    );
    store.realtimeProjectionHandler(
      new RealtimeProjectionUpdate({
        cursor: 'a-read',
        event: new RealtimeEvent({
          event: {
            case: 'roomReadStateChanged',
            value: { roomId: 'R1' }
          }
        })
      })
    );
    await store.waitForRealtimeReconciliation();
    expect(apiMocks.readRealtimeRooms.mock.calls).toEqual([[new Set(['R1']), 'a-read']]);
    expect(apiMocks.readMessages).toHaveBeenCalledExactlyOnceWith('R1', ['POST'], 'z-post');
    expect(apiMocks.readRealtimeUsers.mock.calls.every(([ids]) => [...ids].length === 0)).toBe(
      true
    );
  });

  it.each(['', 'ROOT'])(
    'does not reload attention for a warm self-post in scope "%s"',
    async (threadRootEventId) => {
      const store = makeStore(new FakeServerConnection([]));
      store.projection.rooms.set(
        'R1',
        new RoomWithViewerState({
          room: { id: 'R1' },
          viewerState: { isMember: true, hasUnread: false }
        })
      );
      store.realtimeProjectionHandler(
        new RealtimeProjectionUpdate({
          event: new RealtimeEvent({
            id: 'POST',
            actorId: 'U1',
            event: {
              case: 'messagePosted',
              value: { roomId: 'R1', threadRootEventId }
            }
          })
        })
      );
      for (const hint of ['notificationUnreadStateChanged', 'roomReadStateChanged'] as const) {
        store.realtimeProjectionHandler(
          new RealtimeProjectionUpdate({
            event: new RealtimeEvent({
              actorId: 'U1',
              event: { case: hint, value: { roomId: 'R1' } }
            })
          })
        );
      }
      await store.waitForRealtimeReconciliation();
      expect(apiMocks.readRealtimeResource).not.toHaveBeenCalled();
    }
  );

  it.each(['unread', 'unknown', 'slow mode', 'other actor', 'unknown actor'])(
    'retains room reads for an unread hint with %s state',
    async (state) => {
      const store = makeStore(new FakeServerConnection([]));
      if (state !== 'unknown')
        store.projection.rooms.set(
          'R1',
          new RoomWithViewerState({
            room: { id: 'R1', slowModeSeconds: state === 'slow mode' ? 30 : 0 },
            viewerState: { isMember: true, hasUnread: state === 'unread' }
          })
        );
      store.realtimeProjectionHandler(
        new RealtimeProjectionUpdate({
          event: new RealtimeEvent({
            actorId: state === 'other actor' ? 'U2' : state === 'unknown actor' ? '' : 'U1',
            event: { case: 'notificationUnreadStateChanged', value: { roomId: 'R1' } }
          })
        })
      );
      await store.waitForRealtimeReconciliation();
      expect(apiMocks.readRealtimeRooms.mock.calls).toEqual([[new Set(['R1']), undefined]]);
    }
  );

  it('coalesces occurrence changes without reading rooms or filtering by actor', async () => {
    const store = makeStore(new FakeServerConnection([]));
    for (const actorId of ['U1', 'U2', '']) {
      store.realtimeProjectionHandler(
        new RealtimeProjectionUpdate({
          event: new RealtimeEvent({
            actorId,
            event: {
              case: 'notificationOccurrencesChanged',
              value: {}
            }
          })
        })
      );
    }
    await store.waitForRealtimeReconciliation();
    expect(apiMocks.readRealtimeResource.mock.calls).toEqual([['notifications', undefined]]);
  });

  it('follows an in-flight room read when a self-read hint arrives', async () => {
    const store = makeStore(new FakeServerConnection([]));
    const row = (hasUnread: boolean) =>
      new RoomWithViewerState({
        room: { id: 'R1' },
        viewerState: { isMember: true, hasUnread }
      });
    store.projection.rooms.set('R1', row(false));
    const stale = deferred<RealtimeResourceUpdate[]>();
    apiMocks.readRealtimeRooms
      .mockReturnValueOnce(stale.promise)
      .mockResolvedValueOnce([roomResource([row(false)])]);
    const hint = (actorId: string) =>
      new RealtimeProjectionUpdate({
        event: new RealtimeEvent({
          actorId,
          event: {
            case: 'notificationUnreadStateChanged',
            value: { roomId: 'R1' }
          }
        })
      });
    store.realtimeProjectionHandler(hint('U2'));
    await vi.waitFor(() => expect(apiMocks.readRealtimeRooms).toHaveBeenCalledOnce());
    store.realtimeProjectionHandler(hint('U1'));
    stale.resolve([roomResource([row(true)])]);
    await store.waitForRealtimeReconciliation();
    expect(apiMocks.readRealtimeRooms.mock.calls).toEqual([
      [new Set(['R1']), undefined],
      [new Set(['R1']), undefined]
    ]);
    expect(store.projection.rooms.get('R1')?.viewerState?.hasUnread).toBe(false);
  });

  it.each([false, true])(
    'thread-read recovery only reloads known attention when unread=%s',
    async (unread) => {
      const store = makeStore(new FakeServerConnection([]));
      store.projection.rooms.set(
        'R1',
        new RoomWithViewerState({
          room: { id: 'R1' },
          viewerState: { isMember: true, hasUnread: unread }
        })
      );
      store.realtimeProjectionHandler(
        new RealtimeProjectionUpdate({
          resource: new RealtimeResourceUpdate({
            resource: {
              case: 'notifications',
              value: new ListNotificationOccurrencesResponse({
                unreadCount: unread ? 1 : 0,
                roomUnreadCounts: unread ? [{ roomId: 'R1', unreadCount: 1 }] : []
              })
            }
          })
        })
      );
      store.reconcileThreadRead('R1', 'ROOT');
      await store.waitForRealtimeReconciliation();
      expect(apiMocks.readRealtimeResource.mock.calls).toEqual(
        unread ? [['notifications', undefined]] : []
      );
      expect(apiMocks.readRealtimeRooms).toHaveBeenCalledTimes(unread ? 1 : 0);
    }
  );

  it('invalidates a cached author as soon as a profile change arrives', async () => {
    const store = makeStore(new FakeServerConnection([]));
    store.projection.users.set(
      'U2',
      userProfileFixture({
        id: 'U2',
        login: 'old',
        displayName: 'old',
        deleted: false,
        avatarUrl: null
      })
    );
    store.realtimeProjectionHandler(
      new RealtimeProjectionUpdate({
        event: new RealtimeEvent({ event: { case: 'userProfileChanged', value: { userId: 'U2' } } })
      })
    );
    expect(store.projection.users.has('U2')).toBe(false);
    await store.waitForRealtimeReconciliation();
  });

  it('clears cached authors when the server store is disposed', () => {
    const store = makeStore(new FakeServerConnection([]));
    store.projection.users.set(
      'U2',
      userProfileFixture({
        id: 'U2',
        login: 'cached',
        displayName: 'cached',
        deleted: false,
        avatarUrl: null
      })
    );
    store.dispose();
    expect(store.projection.users.has('U2')).toBe(false);
  });

  it.each(['reset', 'dispose'])(
    'does not send queued resource reads after %s',
    async (boundary) => {
      const store = makeStore(new FakeServerConnection([]));
      const changed = (cursor: string) =>
        store.realtimeProjectionHandler(
          new RealtimeProjectionUpdate({
            cursor,
            event: new RealtimeEvent({
              event: { case: 'roomReadStateChanged', value: { roomId: 'R1' } }
            })
          })
        );
      changed('old');
      if (boundary === 'reset') {
        store.realtimeProjectionHandler(
          new RealtimeProjectionUpdate({ reset: true, privacyReset: true })
        );
        changed('new');
      } else store.dispose();
      await store.waitForRealtimeReconciliation();
      expect(apiMocks.readRealtimeRooms.mock.calls).toEqual(
        boundary === 'reset' ? [[new Set(['R1']), 'new']] : []
      );
    }
  );

  it('runs one follow-up read when the same resource changes during an active refresh', async () => {
    const first = deferred<RealtimeResourceUpdate[]>();
    apiMocks.readRealtimeUsers.mockReturnValueOnce(first.promise).mockResolvedValueOnce([]);
    const store = makeStore(new FakeServerConnection([]));

    for (const userId of ['U2', 'U3']) {
      store.realtimeProjectionHandler(
        new RealtimeProjectionUpdate({
          event: new RealtimeEvent({
            event: {
              case: 'userProfileChanged',
              value: new UserProfileChangedEvent({ userId })
            }
          })
        })
      );
    }

    expect(apiMocks.readRealtimeUsers).toHaveBeenCalledTimes(1);
    first.resolve([]);
    await flushPromises();

    expect(apiMocks.readRealtimeUsers).toHaveBeenCalledTimes(2);
    expect(apiMocks.readRealtimeUsers).toHaveBeenNthCalledWith(2, ['U3'], undefined);
  });

  it('retains omitted snapshot profiles until a cursor-bound batch confirms removal', async () => {
    const response = deferred<RealtimeResourceUpdate[]>();
    apiMocks.readRealtimeUsers.mockReturnValueOnce(response.promise);
    const store = makeStore(new FakeServerConnection([]));
    const cached = new DirectoryMember({
      user: new User({ id: 'U2', displayName: 'Cached name' })
    });
    store.projection.users.set('U2', cached);
    store.realtimeProjectionHandler(
      new RealtimeProjectionUpdate({
        resource: new RealtimeResourceUpdate({
          resource: {
            case: 'users',
            value: {
              users: [new DirectoryMember({ user: new User({ id: 'U1', displayName: 'Viewer' }) })]
            }
          }
        })
      })
    );
    expect(store.projection.users.get('U2')?.user?.displayName).toBe('Cached name');
    expect(store.projection.users.isDeleted('U2')).toBe(false);

    const catchUp = store.completeRealtimeCatchUp('cursor-current');
    await vi.waitFor(() => expect(apiMocks.readRealtimeUsers).toHaveBeenCalledOnce());
    expect(store.projection.users.get('U2')?.user?.displayName).toBe('Cached name');
    response.resolve([
      new RealtimeResourceUpdate({
        resource: {
          case: 'users',
          value: {
            users: [new DirectoryMember({ user: new User({ id: 'U1', displayName: 'Viewer' }) })]
          }
        },
        replace: false
      })
    ]);
    await catchUp;

    expect([...apiMocks.readRealtimeUsers.mock.calls[0][0]]).toContain('U2');
    expect(apiMocks.readRealtimeUsers.mock.calls[0][1]).toBe('cursor-current');
    expect(store.projection.users.isDeleted('U2')).toBe(true);
  });

  it('does not tombstone a profile updated during the removal check', async () => {
    const response = deferred<RealtimeResourceUpdate[]>();
    apiMocks.readRealtimeUsers.mockReturnValueOnce(response.promise);
    const store = makeStore(new FakeServerConnection([]));
    store.projection.users.set(
      'U2',
      new DirectoryMember({
        user: new User({ id: 'U2', displayName: 'Old name' })
      })
    );
    const catchUp = store.completeRealtimeCatchUp('cursor-current');
    await vi.waitFor(() => expect(apiMocks.readRealtimeUsers).toHaveBeenCalledOnce());
    store.realtimeProjectionHandler(
      new RealtimeProjectionUpdate({
        resource: new RealtimeResourceUpdate({
          resource: {
            case: 'users',
            value: {
              users: [
                new DirectoryMember({ user: new User({ id: 'U2', displayName: 'New name' }) })
              ]
            }
          },
          replace: false
        })
      })
    );
    response.resolve([]);
    await catchUp;

    expect(store.projection.users.get('U2')?.user?.displayName).toBe('New name');
    expect(store.projection.users.isDeleted('U2')).toBe(false);
  });

  it.each(['profile', 'dm', 'catch-up'] as const)(
    'does not restore a deleted profile from a late %s read or publish it to consumers',
    async (path) => {
      const response = deferred<RealtimeResourceUpdate[]>();
      apiMocks.readRealtimeUsers.mockReturnValueOnce(response.promise);
      const fake = new FakeServerConnection([]);
      const store = makeStore(fake);
      eventBusManager.ensureBus({
        serverId: store.serverId,
        connection: fake as unknown as ServerConnection,
        projectionSupported: true,
        sync: store.realtimeSync,
        projectionHandler: store.realtimeProjectionHandler
      });
      const observer = vi.fn<(update: RealtimeProjectionUpdate) => void>();
      eventBusManager.getBus(store.serverId)!.subscribe(observer);
      const deleted = new DirectoryMember({
        user: new User({ id: 'U2', displayName: 'Old profile' })
      });
      const retained = new DirectoryMember({ user: new User({ id: 'U3' }) });
      let completion: Promise<void> | undefined;
      if (path === 'catch-up') {
        store.projection.users.set('U2', deleted);
        completion = store.completeRealtimeCatchUp('before-deletion');
      } else if (path === 'dm') {
        apiMocks.readRealtimeRooms.mockResolvedValueOnce([
          roomResource([
            new RoomWithViewerState({ room: new Room({ id: 'DM1' }), memberUserIds: ['U2', 'U3'] })
          ])
        ]);
        store.realtimeProjectionHandler(userLeftRoom('R1', 'U3'));
      } else {
        store.realtimeProjectionHandler(
          new RealtimeProjectionUpdate({
            event: new RealtimeEvent({
              event: {
                case: 'userProfileChanged',
                value: new UserProfileChangedEvent({ userId: 'U2' })
              }
            })
          })
        );
      }
      await vi.waitFor(() => expect(apiMocks.readRealtimeUsers).toHaveBeenCalledTimes(1));
      store.realtimeProjectionHandler(userDeleted('U2'));
      response.resolve([
        new RealtimeResourceUpdate({
          resource: { case: 'users', value: { users: [deleted, retained] } },
          replace: false
        })
      ]);
      await completion;
      await flushPromises(20);
      expect(store.projection.users.has('U2')).toBe(false);
      expect(store.projection.users.get('U3')).toEqual(retained);
      const publishedUsers = observer.mock.calls.flatMap(([update]) =>
        update.resource?.case === 'users' ? update.resource.value.users : []
      );
      expect(publishedUsers.map((member) => member.user?.id)).toEqual(['U3']);
      expect(deleted.user?.displayName).toBe('Old profile');
    }
  );

  it.each(['profile', 'dm', 'catch-up'] as const)(
    'keeps presence that changed during a late %s user read',
    async (path) => {
      const response = deferred<RealtimeResourceUpdate[]>();
      apiMocks.readRealtimeUsers.mockReturnValueOnce(response.promise);
      const store = makeStore(new FakeServerConnection([]));
      const member = (id: string, presenceStatus: PresenceStatus) =>
        new DirectoryMember({ user: new User({ id, presenceStatus }) });
      let completion: Promise<void> | undefined;
      if (path === 'catch-up') {
        store.projection.users.set('U2', member('U2', PresenceStatus.ONLINE));
        completion = store.completeRealtimeCatchUp('before-change');
      } else if (path === 'dm') {
        apiMocks.readRealtimeRooms.mockResolvedValueOnce([
          roomResource([
            new RoomWithViewerState({ room: new Room({ id: 'DM1' }), memberUserIds: ['U2', 'U3'] })
          ])
        ]);
        store.realtimeProjectionHandler(userLeftRoom('R1', 'U3'));
      } else {
        store.realtimeProjectionHandler(
          new RealtimeProjectionUpdate({
            event: new RealtimeEvent({
              event: {
                case: 'userProfileChanged',
                value: new UserProfileChangedEvent({ userId: 'U2' })
              }
            })
          })
        );
      }
      await vi.waitFor(() => expect(apiMocks.readRealtimeUsers).toHaveBeenCalledTimes(1));

      // U2 goes offline while the read that still says Online is in flight.
      store.realtimeProjectionHandler(presenceChanged('U2', PresenceStatus.OFFLINE));
      response.resolve([
        new RealtimeResourceUpdate({
          resource: {
            case: 'users',
            value: {
              users: [member('U2', PresenceStatus.ONLINE), member('U3', PresenceStatus.AWAY)]
            }
          },
          replace: false
        })
      ]);
      await completion;
      await flushPromises(20);

      expect(store.presence.get('U2')).toBe(PresenceStatus.OFFLINE);
      expect(store.presence.get('U3')).toBe(PresenceStatus.AWAY);
    }
  );

  it.each(['room', 'thread'] as const)(
    'batches edits and reactions across the loaded %s window',
    async (scope) => {
      const store = makeStore(new FakeServerConnection([]));
      const messages =
        scope === 'room' ? store.rooms.messages('R1') : store.rooms.thread('R1', 'ROOT');
      await flushPromises(20);
      const row = (id: number, updated = false): TimelineEventView => ({
        id: `M${id}`,
        createdAt: new Date(Date.UTC(2026, 0, 1, 0, 0, id)).toISOString(),
        event: {
          kind: TimelineEventKind.MessagePosted,
          roomId: 'R1',
          threadRootEventId: scope === 'thread' ? 'ROOT' : null,
          body: updated ? 'edited' : 'original',
          attachments: [],
          replyCount: 0,
          threadParticipants: [],
          reactions: updated ? [{ emoji: 'ok', count: 1, hasReacted: false, users: [] }] : []
        }
      });
      for (let id = 1; id <= 140; id++) messages.ingestEvent(row(id));
      const api: ReturnType<typeof createRoomTimelineAPI> = vi
        .mocked(createRoomTimelineAPI)
        .mock.results.at(-1)!.value;
      const read = vi.mocked(
        scope === 'room' ? api.getRoomEventsAround : api.getThreadEventsAround
      );
      apiMocks.readMessages.mockImplementation(async (_roomId, ids) =>
        ids.map((id) => ({
          message: new Message({ id, roomId: 'R1' }),
          timeline: id === 'ROOT' ? null : row(Number(id.slice(1)), true)
        }))
      );
      for (const id of [1, 70, 140]) {
        store.realtimeProjectionHandler(
          new RealtimeProjectionUpdate({
            cursor: `cursor-${id}`,
            event: new RealtimeEvent({
              event:
                id === 140
                  ? {
                      case: 'reactionAdded',
                      value: new ReactionAddedEvent({ roomId: 'R1', messageEventId: `M${id}` })
                    }
                  : {
                      case: 'messageEdited',
                      value: new MessageEditedEvent({ roomId: 'R1', messageEventId: `M${id}` })
                    }
            })
          })
        );
      }
      await store.waitForRealtimeReconciliation();
      expect(read).not.toHaveBeenCalled();
      expect(apiMocks.readMessages).toHaveBeenCalledExactlyOnceWith(
        'R1',
        scope === 'room' ? ['M1', 'M70', 'M140'] : ['M1', 'ROOT', 'M70', 'M140'],
        'cursor-140'
      );
      expect(messages.getEventById('M70')?.event).toMatchObject({ body: 'edited' });
      expect(messages.getEventById('M140')?.event).toMatchObject({
        reactions: [{ emoji: 'ok', count: 1 }]
      });
      expect(messages.events).toHaveLength(140);
    }
  );

  it('converges after join, leave, and join overlap one room resource read', async () => {
    const firstRooms = deferred<RealtimeResourceUpdate[]>();
    const finalRooms = roomResource([
      new RoomWithViewerState({
        room: new Room({ id: 'R1' }),
        memberUserIds: ['U1', 'U2']
      })
    ]);
    let roomReads = 0;
    apiMocks.readRealtimeRooms.mockImplementation(() => {
      roomReads++;
      return roomReads === 1 ? firstRooms.promise : Promise.resolve([finalRooms]);
    });
    const store = makeStore(new FakeServerConnection([]));
    const membership = (joined: boolean, cursor: string) =>
      new RealtimeProjectionUpdate({
        cursor,
        event: joined
          ? new RealtimeEvent({
              actorId: 'U2',
              event: {
                case: 'userJoinedRoom',
                value: new UserJoinedRoomEvent({ roomId: 'R1' })
              }
            })
          : new RealtimeEvent({
              actorId: 'U2',
              event: {
                case: 'userLeftRoom',
                value: new UserLeftRoomEvent({ roomId: 'R1' })
              }
            })
      });

    store.realtimeProjectionHandler(membership(true, 'cursor-join-1'));
    await vi.waitFor(() => expect(roomReads).toBe(1));
    store.realtimeProjectionHandler(membership(false, 'cursor-leave'));
    store.realtimeProjectionHandler(membership(true, 'cursor-join-2'));
    store.realtimeProjectionHandler(
      new RealtimeProjectionUpdate({
        event: new RealtimeEvent({
          event: {
            case: 'notificationUnreadStateChanged',
            value: new NotificationUnreadStateChangedEvent({ roomId: 'R1' })
          }
        })
      })
    );
    firstRooms.resolve([]);
    await store.completeRealtimeCatchUp('cursor-final');

    const roomCalls = apiMocks.readRealtimeRooms.mock.calls;
    expect(roomCalls).toEqual([
      [new Set(['R1']), 'cursor-join-1'],
      [new Set(['R1']), 'cursor-join-2']
    ]);
    expect(store.projection.rooms.get('R1')?.memberUserIds).toEqual(['U1', 'U2']);
  });

  it('loads a joining user at the event cursor without a retained room store', async () => {
    const store = makeStore(new FakeServerConnection([]));
    const profile = new DirectoryMember({
      user: new User({ id: 'U2', login: 'newcomer', displayName: 'Newcomer' })
    });
    apiMocks.readRealtimeUsers.mockResolvedValueOnce([
      new RealtimeResourceUpdate({
        resource: { case: 'users', value: { users: [profile] } },
        replace: false
      })
    ]);

    store.realtimeProjectionHandler(
      new RealtimeProjectionUpdate({
        cursor: 'join-cursor',
        event: new RealtimeEvent({
          actorId: 'U2',
          event: { case: 'userJoinedRoom', value: new UserJoinedRoomEvent({ roomId: 'R1' }) }
        })
      })
    );
    await store.waitForRealtimeReconciliation();

    expect(apiMocks.readRealtimeUsers).toHaveBeenCalledWith(['U2'], 'join-cursor');
    expect(store.projection.users.get('U2')).toEqual(profile);
  });

  it('does not restore a joining user deleted before their profile read finishes', async () => {
    const response = deferred<RealtimeResourceUpdate[]>();
    apiMocks.readRealtimeUsers.mockReturnValueOnce(response.promise);
    const store = makeStore(new FakeServerConnection([]));

    store.realtimeProjectionHandler(
      new RealtimeProjectionUpdate({
        cursor: 'join-cursor',
        event: new RealtimeEvent({
          actorId: 'U2',
          event: { case: 'userJoinedRoom', value: new UserJoinedRoomEvent({ roomId: 'R1' }) }
        })
      })
    );
    await vi.waitFor(() =>
      expect(apiMocks.readRealtimeUsers).toHaveBeenCalledWith(['U2'], 'join-cursor')
    );
    store.realtimeProjectionHandler(userDeleted('U2'));
    response.resolve([
      new RealtimeResourceUpdate({
        resource: {
          case: 'users',
          value: {
            users: [
              new DirectoryMember({
                user: new User({ id: 'U2', login: 'removed' })
              })
            ]
          }
        },
        replace: false
      })
    ]);
    await store.waitForRealtimeReconciliation();

    expect(store.projection.users.has('U2')).toBe(false);
    expect(store.projection.users.isDeleted('U2')).toBe(true);
  });

  it('discards resource responses from a superseded reset generation', async () => {
    const oldState = deferred<RealtimeResourceUpdate[]>();
    const stateResource = (motd: string) =>
      new RealtimeResourceUpdate({
        resource: { case: 'motd', value: new GetMotdResponse({ motd }) }
      });
    apiMocks.readRealtimeResource.mockImplementation((family, cursor) => {
      if (family !== 'motd') return Promise.resolve([]);
      return cursor === 'cursor-old'
        ? oldState.promise
        : Promise.resolve([stateResource('Current MOTD')]);
    });
    const store = makeStore(new FakeServerConnection([]));

    store.realtimeProjectionHandler(new RealtimeProjectionUpdate({ reset: true }));
    const obsoleteCompletion = store.completeRealtimeCatchUp('cursor-old');
    await flushPromises();
    store.realtimeProjectionHandler(new RealtimeProjectionUpdate({ reset: true }));
    await store.completeRealtimeCatchUp('cursor-current');
    expect(store.projection.serverState?.motd).toBe('Current MOTD');

    oldState.resolve([stateResource('Obsolete MOTD')]);
    await expect(obsoleteCompletion).rejects.toThrow('superseded by a newer reset');
    expect(store.projection.serverState?.motd).toBe('Current MOTD');
  });

  it('skips the user read in the poll of an inactive server after a resumed stream', async () => {
    const store = makeStore(new FakeServerConnection([]));
    await store.completeRealtimeCatchUp('poll-cursor', undefined, true);
    expect(apiMocks.readRealtimeResource).toHaveBeenCalledWith('rooms', 'poll-cursor');
    expect(apiMocks.readRealtimeUsers).not.toHaveBeenCalled();

    await store.completeRealtimeCatchUp('live-cursor');
    expect(apiMocks.readRealtimeUsers).toHaveBeenCalledOnce();
    store.dispose();
  });

  it('reads the server version again when a resumed stream catches up', async () => {
    // An upgrade restarts the server without an event. Only this read clears
    // the compatibility warning of the older version without a reload.
    const store = makeStore(new FakeServerConnection([]));
    const profile = (version: string) =>
      new RealtimeResourceUpdate({
        resource: { case: 'server', value: new ServerPublicProfile({ name: 'Remote', version }) }
      });
    apiMocks.readRealtimeResource.mockImplementation(async (family) =>
      family === 'server' ? [profile('0.5.0-beta.9')] : []
    );
    await store.completeRealtimeCatchUp('before-upgrade', undefined, true);
    expect(store.serverInfo.compatibility).toEqual({
      status: 'limited',
      reason: 'server-too-old'
    });

    apiMocks.readRealtimeResource.mockImplementation(async (family) =>
      family === 'server' ? [profile(MINIMUM_SUPPORTED_SERVER_VERSION)] : []
    );
    await store.completeRealtimeCatchUp('after-upgrade', undefined, true);
    expect(apiMocks.readRealtimeResource).toHaveBeenCalledWith('server', 'after-upgrade');
    expect(store.serverInfo.version).toBe(MINIMUM_SUPPORTED_SERVER_VERSION);
    expect(store.serverInfo.compatibilityProblem).toBeNull();
    store.dispose();
  });

  it('reads users in the poll of an inactive server after a snapshot', async () => {
    // Only this read can detect accounts that were deleted during the gap.
    const store = makeStore(new FakeServerConnection([]));
    store.realtimeProjectionHandler(new RealtimeProjectionUpdate({ reset: true }));
    await store.completeRealtimeCatchUp('snapshot-cursor', undefined, true);
    expect(apiMocks.readRealtimeUsers).toHaveBeenCalledOnce();
    store.dispose();
  });

  it('reconciles latest-value resources and snapshot timelines at catch-up', async () => {
    const store = makeStore(new FakeServerConnection([]));
    store.realtimeSync.markCaughtUp('previous-cursor');
    apiMocks.readRealtimeResource.mockImplementation(async (family) =>
      family === 'rooms'
        ? [
            roomResource([
              new RoomWithViewerState({ room: { id: 'R1' }, viewerState: { isMember: true } })
            ])
          ]
        : []
    );
    const messages = store.rooms.messages('R1');
    const members = store.rooms.members('R1');
    const timelineRead = deferred<boolean>();
    const membershipRead = deferred<void>();
    const hydrate = vi
      .spyOn(messages, 'hydrateRealtimeProjection')
      .mockReturnValue(timelineRead.promise);
    const refreshMembers = vi.spyOn(members, 'refresh').mockReturnValue(membershipRead.promise);
    store.loadRoomMembers('R1');
    await flushPromises();
    store.realtimeProjectionHandler(new RealtimeProjectionUpdate({ reset: true }));
    store.projection.users.set(
      'U2',
      new DirectoryMember({ user: new User({ id: 'U2', login: 'bob' }) })
    );

    const bootstrap = store.completeRealtimeCatchUp('opaque-reset-cursor');
    await flushPromises();
    expect(apiMocks.readRealtimeResource).toHaveBeenCalledWith('motd', 'opaque-reset-cursor');
    expect(apiMocks.readRealtimeResource).toHaveBeenCalledWith('viewer', 'opaque-reset-cursor');
    expect(apiMocks.readRealtimeResource).toHaveBeenCalledWith('rooms', 'opaque-reset-cursor');
    expect(apiMocks.readRealtimeResource).toHaveBeenCalledWith(
      'notifications',
      'opaque-reset-cursor'
    );
    const [catchUpUserIds, catchUpUserCursor] = apiMocks.readRealtimeUsers.mock.calls[0];
    expect([...catchUpUserIds]).toEqual(['U2', 'U1']);
    expect(catchUpUserCursor).toBe('opaque-reset-cursor');
    expect(hydrate).toHaveBeenCalledWith('opaque-reset-cursor', expect.any(Function), true);

    let completed = false;
    void bootstrap.then(() => {
      completed = true;
    });
    await flushPromises();
    expect(completed).toBe(false);

    timelineRead.resolve(true);
    await flushPromises();
    expect(refreshMembers).toHaveBeenCalledWith({ minimumCursor: 'opaque-reset-cursor' });
    expect(completed).toBe(false);
    membershipRead.resolve();
    await bootstrap;
  });

  it('does not replace mounted timelines after an ordinary resume', async () => {
    const store = makeStore(new FakeServerConnection([]));
    const messages = store.rooms.messages('R1');
    const hydrate = vi.spyOn(messages, 'hydrateRealtimeProjection');
    await flushPromises();

    await store.completeRealtimeCatchUp('opaque-resume-cursor');

    expect(apiMocks.readRealtimeResource).toHaveBeenCalledWith(
      'notifications',
      'opaque-resume-cursor'
    );
    expect(hydrate).not.toHaveBeenCalled();
  });

  it('lets sound observers wait for queued notification reads without consuming cursor errors', async () => {
    const store = makeStore(new FakeServerConnection([]));
    await flushPromises();
    const first = deferred<RealtimeResourceUpdate[]>();
    const second = deferred<RealtimeResourceUpdate[]>();
    apiMocks.readRealtimeResource
      .mockReturnValueOnce(first.promise)
      .mockReturnValueOnce(second.promise);
    const changed = () =>
      store.realtimeProjectionHandler(
        new RealtimeProjectionUpdate({
          event: new RealtimeEvent({
            event: {
              case: 'notificationOccurrencesChanged',
              value: new NotificationOccurrencesChangedEvent({ createdNotificationId: 'N1' })
            }
          })
        })
      );
    changed();
    await vi.waitFor(() => expect(apiMocks.readRealtimeResource).toHaveBeenCalledTimes(1));
    const observed = store.waitForRealtimeResourceRefresh('notifications');
    let completed = false;
    void observed.then(() => {
      completed = true;
    });
    changed();
    first.resolve([]);
    await vi.waitFor(() => expect(apiMocks.readRealtimeResource).toHaveBeenCalledTimes(2));
    expect(completed).toBe(false);
    const failure = new Error('notification read failed');
    second.reject(failure);
    await expect(observed).resolves.toBe(false);
    await expect(store.waitForRealtimeReconciliation()).rejects.toBe(failure);
    expect(apiMocks.readRealtimeResource).toHaveBeenCalledTimes(2);
  });

  it.each([
    { threadLoaded: false, rootDeleted: false },
    { threadLoaded: true, rootDeleted: false },
    { threadLoaded: false, rootDeleted: true },
    { threadLoaded: true, rootDeleted: true }
  ])(
    'refreshes thread summaries after a reply retraction (loaded: $threadLoaded, deleted root: $rootDeleted)',
    async ({ threadLoaded, rootDeleted }) => {
      const store = makeStore(new FakeServerConnection([]));
      const messages = store.rooms.messages('R1');
      const thread = threadLoaded ? store.rooms.thread('R1', 'ROOT') : null;
      await flushPromises();
      const postedAt = Timestamp.fromDate(new Date('2026-10-23T12:00:00Z'));
      const root = new Message({
        id: 'ROOT',
        roomId: 'R1',
        body: 'Root',
        createdAt: postedAt,
        thread: {
          threadRootEventId: 'ROOT',
          replyCount: 1,
          lastReplyAt: postedAt,
          participantCount: 1,
          participantPreviewUserIds: ['U1']
        }
      });
      const reply = new Message({
        id: 'REPLY',
        roomId: 'R1',
        body: 'Reply',
        createdAt: postedAt,
        threadRootEventId: 'ROOT'
      });
      if (rootDeleted) {
        root.body = undefined;
        root.deletedAt = postedAt;
      }
      const users = { U1: new User({ id: 'U1', login: 'test-user' }) };
      messages.ingestEvent(messageToTimelineEvent(root, users)!);
      if (thread) {
        const timeline = vi.mocked(createRoomTimelineAPI).mock.results.at(-1)!.value;
        vi.mocked(timeline.getThreadEvents).mockResolvedValue({
          events: [messageToTimelineEvent(root, users)!, messageToTimelineEvent(reply, users)!],
          hasOlder: false,
          hasNewer: false
        });
        await thread.refreshCurrentWindow();
      }

      const deletedAt = Timestamp.fromDate(new Date('2026-10-23T12:01:00Z'));
      reply.body = undefined;
      reply.deletedAt = deletedAt;
      root.thread = new ThreadSummary({ threadRootEventId: 'ROOT' });
      apiMocks.readMessages.mockImplementation(async (_roomId, ids) =>
        (rootDeleted ? [] : [root])
          .filter((message) => ids.includes(message.id))
          .map((message) => ({ message, timeline: messageToTimelineEvent(message, {}) }))
      );
      for (const result of vi.mocked(createRoomTimelineAPI).mock.results) {
        vi.mocked(result.value.getThreadEventsAround).mockResolvedValue({
          events: [messageToTimelineEvent(root, {})!],
          hasOlder: false,
          hasNewer: false
        });
      }
      const retraction = new RealtimeProjectionUpdate({
        cursor: 'after-retraction',
        event: new RealtimeEvent({
          id: 'RETRACTION',
          createdAt: deletedAt,
          event: {
            case: 'messageRetracted',
            value: new MessageRetractedEvent({ roomId: 'R1', messageEventId: 'REPLY' })
          }
        })
      });

      // A duplicate delivery must use the summary, not decrement the count again.
      for (let delivery = 0; delivery < 2; delivery++) {
        store.realtimeProjectionHandler(retraction);
        await store.waitForRealtimeReconciliation();
        for (const timeline of [messages, ...(thread ? [thread] : [])]) {
          expect(timeline.getEventById('ROOT')?.event).toMatchObject({
            body: rootDeleted ? null : 'Root',
            replyCount: 0,
            lastReplyAt: null,
            threadParticipantCount: 0,
            threadParticipants: []
          });
        }
      }
      if (thread) {
        expect(thread.getEventById('REPLY')?.event).toMatchObject({
          body: null,
          deletedAt: expect.any(String)
        });
      }
    }
  );

  it('does not complete a durable cursor when message hydration fails', async () => {
    const messageRead = deferred<MessageResource[]>();
    const store = makeStore(new FakeServerConnection([]));
    store.rooms.messages('R1');
    apiMocks.readMessages.mockReturnValueOnce(messageRead.promise);
    await flushPromises();

    store.realtimeProjectionHandler(
      new RealtimeProjectionUpdate({
        cursor: 'opaque-message-cursor',
        event: new RealtimeEvent({
          id: 'E-POST',
          event: {
            case: 'messagePosted',
            value: new MessagePostedEvent({ roomId: 'R1', bodyPlaintext: 'new body' })
          }
        })
      })
    );
    await vi.waitFor(() =>
      expect(apiMocks.readMessages).toHaveBeenCalledWith('R1', ['E-POST'], 'opaque-message-cursor')
    );

    const completion = store.waitForRealtimeReconciliation();
    let completed = false;
    void completion.then(
      () => {
        completed = true;
      },
      () => undefined
    );
    await flushPromises();
    expect(completed).toBe(false);

    const failure = new Error('message read failed');
    messageRead.reject(failure);
    await expect(completion).rejects.toBe(failure);
  });

  it.each(['before replacement', 'after replacement'] as const)(
    'retains the cursor when a shared read fails %s, then repairs the thread on replay',
    async (failureTiming) => {
      vi.useFakeTimers();
      type Socket = ReturnType<NonNullable<Parameters<typeof setRealtimeSocketFactoryForTests>[0]>>;
      const sockets: Socket[] = [];
      setRealtimeReconnectRandomForTests(() => 0);
      setRealtimeSocketFactoryForTests(() => {
        const socket: Socket = {
          binaryType: 'arraybuffer',
          readyState: 1,
          onopen: null,
          onmessage: null,
          onerror: null,
          onclose: null,
          send: vi.fn(),
          close: vi.fn((code, reason) => socket.onclose?.({ code, reason }))
        };
        sockets.push(socket);
        return socket;
      });
      const receive = async (socket: Socket, frame: RealtimeServerFrame['frame']) => {
        socket.onmessage?.({ data: new RealtimeServerFrame({ frame }).toBinary() });
        await flushPromises(30);
      };
      const fake = new FakeServerConnection([]);
      const store = makeStore(fake);
      store.realtimeProjectionHandler(
        new RealtimeProjectionUpdate({
          resource: roomResource([
            new RoomWithViewerState({
              room: { id: 'R1', name: 'Room' },
              viewerState: {
                isMember: true,
                permissions: [{ permission: 'message.read', granted: true }]
              }
            })
          ])
        })
      );
      const messages = store.rooms.messages('R1');
      await flushPromises(20);
      const root = new Message({ id: 'ROOT', roomId: 'R1', body: 'Root message' });
      const initialRoot = messageToTimelineEvent(root, {});
      expect(initialRoot).not.toBeNull();
      messages.ingestEvent(initialRoot!);
      const pending = deferred<MessageResource[]>();
      apiMocks.readMessages.mockReturnValueOnce(pending.promise);
      const sync = store.realtimeSync;
      sync.markCaughtUp('before-thread');
      const controller = eventBusManager.ensureBus({
        serverId: store.serverId,
        connection: fake as unknown as ServerConnection,
        projectionSupported: true,
        sync,
        projectionHandler: store.realtimeProjectionHandler,
        waitForProjectionReconciliation: () => store.waitForRealtimeReconciliation(),
        completeProjectionCatchUp: (cursor) => store.completeRealtimeCatchUp(cursor)
      });
      const event = new RealtimeEvent({
        id: 'REPLY',
        cursor: 'after-thread',
        event: {
          case: 'messagePosted',
          value: new MessagePostedEvent({ roomId: 'R1', threadRootEventId: 'ROOT' })
        }
      });
      controller.setMode('live');
      sockets[0].onopen?.();
      await receive(sockets[0], { case: 'event', value: event });
      await vi.advanceTimersByTimeAsync(10);
      expect(apiMocks.readMessages).toHaveBeenCalledTimes(1);

      fake.registerRealtimeReconnect.mock.calls[0][0]('tab wake');
      if (failureTiming === 'before replacement') {
        pending.reject(new Error('message read failed during wake'));
        await flushPromises(30);
        expect(sockets).toHaveLength(1);
      }
      await vi.advanceTimersByTimeAsync(0);
      sockets[1].onopen?.();
      await receive(sockets[1], { case: 'event', value: event });
      if (failureTiming === 'after replacement') {
        pending.reject(new Error('message read failed during wake'));
      } else {
        await vi.advanceTimersByTimeAsync(10);
      }
      await vi.advanceTimersByTimeAsync(0);

      expect(sockets[1].close).toHaveBeenCalledWith(4000, 'resource reconciliation failed');
      expect(sync.resumeCursor).toBe('before-thread');
      expect(sync.phase).toBe('stale');

      root.thread = new ThreadSummary({ threadRootEventId: 'ROOT', replyCount: 1 });
      apiMocks.readMessages.mockResolvedValue([
        { message: root, timeline: messageToTimelineEvent(root, {}) }
      ]);
      // A zero-delay retry scheduled inside the message batch timer runs on the next tick.
      await vi.advanceTimersByTimeAsync(1);
      expect(sockets).toHaveLength(3);
      sockets[2].onopen?.();
      expect(
        RealtimeSubscribe.fromBinary(vi.mocked(sockets[2].send).mock.calls[0][0]).resumeCursor
      ).toBe('before-thread');
      await receive(sockets[2], { case: 'event', value: event });
      await vi.advanceTimersByTimeAsync(10);
      await receive(sockets[2], {
        case: 'caughtUp',
        value: new RealtimeCaughtUp({ cursor: 'after-thread', recovery: RealtimeRecovery.RESUMED })
      });
      expect(messages.getEventById('ROOT')?.event).toMatchObject({
        threadExists: true,
        replyCount: 1
      });
      expect(sync.resumeCursor).toBe('after-thread');
      expect(sync.phase).toBe('ready');
      expect(fake.setRealtimeConnectionStatus).toHaveBeenLastCalledWith('connected');
    }
  );

  it.each(['full', 'privileged'] as const)(
    'keeps errors for the new transport when an old %s catch-up finishes its auxiliary reads',
    async (kind) => {
      vi.useFakeTimers();
      const store = makeStore(new FakeServerConnection([]));
      store.rooms.messages('R1');
      await flushPromises(20);
      const auxiliaryRead = deferred<RealtimeResourceUpdate[]>();
      const messageRead = deferred<MessageResource[]>();
      apiMocks.readRealtimeResource.mockImplementation((family) =>
        family === 'rooms' ? auxiliaryRead.promise : Promise.resolve([])
      );
      apiMocks.readMessages.mockReturnValueOnce(messageRead.promise);
      const sync = store.realtimeSync;
      sync.beginCatchUp();
      const authorizationGeneration =
        kind === 'privileged' ? sync.invalidateAuthorization() : undefined;
      const oldCatchUp = store.completeRealtimeCatchUp('before', authorizationGeneration);
      store.realtimeProjectionHandler(
        new RealtimeProjectionUpdate({
          cursor: 'after',
          event: new RealtimeEvent({
            event: {
              case: 'messageEdited',
              value: new MessageEditedEvent({ roomId: 'R1', messageEventId: 'ROOT' })
            }
          })
        })
      );
      await vi.advanceTimersByTimeAsync(10);
      expect(apiMocks.readMessages).toHaveBeenCalledOnce();

      sync.beginCatchUp();
      const failure = new Error('shared message read failed');
      messageRead.reject(failure);
      await vi.advanceTimersByTimeAsync(0);
      const superseded = expect(oldCatchUp).rejects.toThrow('superseded by a newer transport');
      auxiliaryRead.resolve([]);
      await superseded;

      await expect(store.waitForRealtimeReconciliation()).rejects.toBe(failure);
    }
  );

  it('waits for cursorless window reads and shared message reads without auxiliary RPCs', async () => {
    const store = makeStore(new FakeServerConnection([]));
    const messages = store.rooms.messages('R1');
    await flushPromises(20);
    const first = deferred<Awaited<ReturnType<typeof messages.refreshCurrentWindow>>>();
    const last = deferred<MessageResource[]>();
    const result = { hasOlder: false, hasNewer: false, refreshed: true, changed: true };
    const refresh = vi
      .spyOn(messages, 'refreshCurrentWindow')
      .mockResolvedValue(result)
      .mockReturnValueOnce(first.promise);
    store.realtimeProjectionHandler(userLeftRoom('R1', 'U2', 'FIRST'));
    await Promise.all(
      ['rooms', 'roomGroups'].map((family) =>
        store.waitForRealtimeResourceRefresh(family as 'rooms' | 'roomGroups')
      )
    );
    apiMocks.readRealtimeResource.mockClear();
    apiMocks.readRealtimeUsers.mockClear();
    store.realtimeProjectionHandler(
      new RealtimeProjectionUpdate({
        cursor: 'post-cursor',
        event: new RealtimeEvent({
          id: 'POST',
          event: {
            case: 'messagePosted',
            value: new MessagePostedEvent({ roomId: 'R1' })
          }
        })
      })
    );
    const edit = new RealtimeProjectionUpdate({
      cursor: 'edit-cursor',
      event: new RealtimeEvent({
        event: {
          case: 'messageEdited',
          value: new MessageEditedEvent({ roomId: 'R1', messageEventId: 'POST' })
        }
      })
    });
    store.realtimeProjectionHandler(edit);
    store.realtimeProjectionHandler(edit);
    apiMocks.readMessages.mockReturnValueOnce(last.promise);
    await store.waitForRealtimeResourceRefresh('rooms');
    apiMocks.readRealtimeResource.mockClear();
    apiMocks.readRealtimeUsers.mockClear();
    const complete = vi.fn();
    const completion = store.waitForRealtimeReconciliation().then(complete);
    await flushPromises(20);
    expect(complete).not.toHaveBeenCalled();
    first.resolve(result);
    await vi.waitFor(() => expect(apiMocks.readMessages).toHaveBeenCalled());
    expect(
      refresh.mock.calls.map(([anchor, forward, cursor]) => [anchor, forward, cursor])
    ).toEqual([['FIRST', false, undefined]]);
    expect(complete).not.toHaveBeenCalled();
    last.resolve([]);
    await completion;
    expect(apiMocks.readRealtimeResource).not.toHaveBeenCalled();
    expect(apiMocks.readRealtimeUsers).not.toHaveBeenCalled();
    await store.waitForRealtimeReconciliation();
    expect(apiMocks.readRealtimeResource).not.toHaveBeenCalled();
    expect(apiMocks.readRealtimeUsers).not.toHaveBeenCalled();
  });

  it('waits for a queued window read and reports its failure', async () => {
    const store = makeStore(new FakeServerConnection([]));
    const messages = store.rooms.messages('R1');
    await flushPromises(20);
    const result = { hasOlder: false, hasNewer: false, refreshed: true, changed: true };
    const first = deferred<typeof result>();
    const second = deferred<typeof result>();
    const refresh = vi
      .spyOn(messages, 'refreshCurrentWindow')
      .mockReturnValueOnce(first.promise)
      .mockReturnValueOnce(second.promise);
    store.realtimeProjectionHandler(userLeftRoom('R1', 'U2', 'FIRST'));
    store.realtimeProjectionHandler(userLeftRoom('R1', 'U3', 'SECOND'));
    await Promise.all(
      ['rooms', 'roomGroups'].map((family) =>
        store.waitForRealtimeResourceRefresh(family as 'rooms' | 'roomGroups')
      )
    );
    const settled = vi.fn();
    const completion = store.waitForRealtimeReconciliation().then(settled, settled);

    first.resolve(result);
    await vi.waitFor(() => expect(refresh).toHaveBeenCalledTimes(2));
    await flushPromises(20);
    expect(settled).not.toHaveBeenCalled();
    const error = new Error('window read failed');
    second.reject(error);
    await completion;

    expect(refresh.mock.calls.map(([anchor]) => anchor)).toEqual(['FIRST', 'SECOND']);
    expect(settled).toHaveBeenCalledExactlyOnceWith(error);
  });

  it('discards queued message reads when a snapshot replaces the projection', async () => {
    const store = makeStore(new FakeServerConnection([]));
    const messages = store.rooms.messages('R1');
    await flushPromises(20);
    const first = deferred<Awaited<ReturnType<typeof messages.refreshCurrentWindow>>>();
    const refresh = vi.spyOn(messages, 'refreshCurrentWindow').mockReturnValue(first.promise);
    store.realtimeProjectionHandler(userLeftRoom('R1', 'U2', 'OLD-1'));
    store.realtimeProjectionHandler(userLeftRoom('R1', 'U2', 'OLD-2'));
    store.realtimeProjectionHandler(new RealtimeProjectionUpdate({ reset: true }));
    first.resolve({ hasOlder: false, hasNewer: false, refreshed: false, changed: false });
    await flushPromises(20);
    expect(refresh).toHaveBeenCalledTimes(1);
    expect(refresh.mock.calls[0][3]!()).toBe(false);
  });

  it('publishes refreshed canonical resources to every projection consumer', async () => {
    const users = new RealtimeResourceUpdate({
      resource: {
        case: 'users',
        value: new ListUsersResponse({
          users: [
            new DirectoryMember({
              user: new User({ id: 'U2', login: 'bob', displayName: 'Robert' })
            })
          ]
        })
      }
    });
    apiMocks.readRealtimeUsers.mockResolvedValueOnce([users]);
    const fake = new FakeServerConnection([]);
    const store = makeStore(fake);
    eventBusManager.ensureBus({
      serverId: store.serverId,
      connection: fake as unknown as ServerConnection,
      projectionSupported: true,
      sync: store.realtimeSync,
      projectionHandler: store.realtimeProjectionHandler
    });
    const observer = vi.fn();
    eventBusManager.getBus(store.serverId)!.subscribe(observer);

    store.realtimeProjectionHandler(
      new RealtimeProjectionUpdate({
        event: new RealtimeEvent({
          event: {
            case: 'userProfileChanged',
            value: new UserProfileChangedEvent({ userId: 'U2' })
          }
        })
      })
    );
    await flushPromises();

    expect(store.projection.users.get('U2')?.user?.displayName).toBe('Robert');
    expect(observer).toHaveBeenCalledWith(
      expect.objectContaining({ resource: users.resource, replaceResource: true })
    );
  });

  it('applies a local message deletion to every loaded timeline of that room only', async () => {
    const store = makeStore(new FakeServerConnection([]));
    const room = store.rooms.messages('R1');
    const thread = store.rooms.thread('R1', 'ROOT');
    const otherRoom = store.rooms.messages('R2');
    await flushPromises(20);
    const deleteInRoom = vi.spyOn(room, 'applyLocalMessageDeletion');
    const deleteInThread = vi.spyOn(thread, 'applyLocalMessageDeletion');
    const deleteInOtherRoom = vi.spyOn(otherRoom, 'applyLocalMessageDeletion');
    const refreshRoom = vi.spyOn(room, 'refreshCurrentWindow');

    store.applyLocalMessageMutation('R1', 'M1', 'message-deleted');

    expect(deleteInRoom).toHaveBeenCalledExactlyOnceWith('M1');
    expect(deleteInThread).toHaveBeenCalledExactlyOnceWith('M1');
    expect(deleteInOtherRoom).not.toHaveBeenCalled();
    expect(refreshRoom).not.toHaveBeenCalled();
  });

  function postedRow(id: string, echoOfEventId: string | null = null): TimelineEventView {
    return {
      id,
      createdAt: new Date(Date.UTC(2026, 0, 1)).toISOString(),
      event: {
        kind: TimelineEventKind.MessagePosted,
        roomId: 'R1',
        threadRootEventId: null,
        echoOfEventId,
        body: id,
        attachments: [],
        replyCount: 0,
        threadParticipants: [],
        reactions: []
      }
    };
  }

  it('reads known messages across loaded room and thread timelines without creating stores', async () => {
    const store = makeStore(new FakeServerConnection([]));
    const createRoom = vi.spyOn(store.rooms, 'messages');
    expect(store.knownMessage('unopened', 'M1')).toBeUndefined();
    expect(createRoom).not.toHaveBeenCalled();
    const room = store.rooms.messages('R1');
    const thread = store.rooms.thread('R1', 'ROOT');
    await flushPromises(20);
    room.ingestEvent(postedRow('M1'));
    thread.events = [postedRow('ROOT')];
    expect(store.knownMessage('R1', 'M1')?.id).toBe('M1');
    expect(store.knownMessage('R1', 'ROOT')?.id).toBe('ROOT');
    expect(store.knownMessage('other-room', 'M1')).toBeUndefined();
    room.clearForAccessRevocation();
    thread.clearForAccessRevocation();
    expect(store.knownMessage('R1', 'M1')).toBeUndefined();
    expect(store.knownMessage('R1', 'ROOT')).toBeUndefined();
  });

  it('refreshes the window around a loaded message after another local message change', async () => {
    const store = makeStore(new FakeServerConnection([]));
    const room = store.rooms.messages('R1');
    const thread = store.rooms.thread('R1', 'ROOT');
    await flushPromises(20);
    room.ingestEvent(postedRow('M1'));
    room.ingestEvent(postedRow('ECHO', 'ORIGINAL'));
    const settled = { hasOlder: false, hasNewer: false, refreshed: true, changed: true };
    const refreshRoom = vi.spyOn(room, 'refreshCurrentWindow').mockResolvedValue(settled);
    const refreshThread = vi.spyOn(thread, 'refreshCurrentWindow').mockResolvedValue(settled);
    const deleteInRoom = vi.spyOn(room, 'applyLocalMessageDeletion');

    for (const kind of [
      'attachment-deleted',
      'attachment-description-updated',
      'link-preview-deleted'
    ] as const) {
      refreshRoom.mockClear();
      store.applyLocalMessageMutation('R1', 'M1', kind);
      expect(refreshRoom).toHaveBeenCalledExactlyOnceWith('M1');
    }

    // A channel echo refers to its original message; refresh around the loaded echo row.
    refreshRoom.mockClear();
    store.applyLocalMessageMutation('R1', 'ORIGINAL', 'attachment-deleted');
    expect(refreshRoom).toHaveBeenCalledExactlyOnceWith('ECHO');

    refreshRoom.mockClear();
    store.applyLocalMessageMutation('R1', 'NOT-LOADED', 'attachment-deleted');
    expect(refreshRoom).not.toHaveBeenCalled();
    expect(refreshThread).not.toHaveBeenCalled();
    expect(deleteInRoom).not.toHaveBeenCalled();
  });

  it('removes a locally deleted channel echo without refreshing around it', async () => {
    const store = makeStore(new FakeServerConnection([]));
    const room = store.rooms.messages('R1');
    await flushPromises(20);
    room.ingestEvent(postedRow('ECHO', 'ORIGINAL'));
    const refreshRoom = vi.spyOn(room, 'refreshCurrentWindow');
    expect(room.rootEvents.map((event) => event.id)).toEqual(['ECHO']);

    store.applyLocalMessageMutation('R1', 'ECHO', 'message-deleted');

    expect(room.rootEvents).toEqual([]);
    expect(refreshRoom).not.toHaveBeenCalled();
  });

  it('does not revoke viewer room access when another user leaves', async () => {
    const store = makeStore(new FakeServerConnection([]));
    store.currentUser.user = { id: 'U1' } as typeof store.currentUser.user;
    const messages = store.rooms.messages('R1');
    const clear = vi.spyOn(messages, 'clearForAccessRevocation');
    await flushPromises();
    clear.mockClear();

    store.realtimeProjectionHandler(userLeftRoom('R1', 'U2'));

    expect(clear).not.toHaveBeenCalled();
  });

  it('revokes viewer room access synchronously when the viewer leaves', async () => {
    const store = makeStore(new FakeServerConnection([]));
    store.currentUser.user = { id: 'U1' } as typeof store.currentUser.user;
    const messages = store.rooms.messages('R1');
    const clear = vi.spyOn(messages, 'clearForAccessRevocation');
    await flushPromises();
    clear.mockClear();

    store.realtimeProjectionHandler(userLeftRoom('R1', 'U1'));

    expect(clear).toHaveBeenCalledOnce();
  });

  it('revokes room access when the projection viewer leaves before the account loads', async () => {
    const store = makeStore(new FakeServerConnection([]), { ...registered, userId: null });
    store.projection.viewer = new GetViewerResponse({
      user: new ViewerUser({ profile: new User({ id: 'U1' }) })
    });
    store.realtimeSync.markCaughtUp(undefined);
    expect(store.accountId).toBeNull();
    expect(store.projectionViewerId).toBe('U1');
    const messages = store.rooms.messages('R1');
    const clear = vi.spyOn(messages, 'clearForAccessRevocation');
    await flushPromises();
    clear.mockClear();

    store.realtimeProjectionHandler(userLeftRoom('R1', 'U1'));

    expect(clear).toHaveBeenCalledOnce();
  });

  it.each([
    {
      case: 'assetProcessingStarted',
      value: new AssetProcessingStartedEvent({ assetId: 'A1', roomId: 'R1', messageEventId: 'M1' })
    },
    {
      case: 'assetProcessingSucceeded',
      value: new AssetProcessingSucceededEvent({
        assetId: 'A1',
        roomId: 'R1',
        messageEventId: 'M1'
      })
    },
    {
      case: 'assetProcessingFailed',
      value: new AssetProcessingFailedEvent({ assetId: 'A1', roomId: 'R1', messageEventId: 'M1' })
    },
    {
      case: 'assetDeleted',
      value: new AssetDeletedEvent({ assetId: 'A1', roomId: 'R1', messageEventId: 'M1' })
    }
  ] as const)('scopes $case reads to the affected room and message', async (event) => {
    const store = makeStore(new FakeServerConnection([]));
    const rooms = ['R1', 'R2'].map((id) => ({
      room: store.rooms.messages(id),
      thread: store.rooms.thread(id, 'ROOT'),
      files: store.rooms.files(id),
      pins: store.rooms.pins(id)
    }));
    await flushPromises(20);
    const refreshes = rooms.map(({ room, thread, files, pins }) => ({
      room: vi.spyOn(room, 'refreshCurrentWindow').mockResolvedValue({
        hasOlder: false,
        hasNewer: false,
        refreshed: true,
        changed: true
      }),
      thread: vi.spyOn(thread, 'refreshCurrentWindow').mockResolvedValue({
        hasOlder: false,
        hasNewer: false,
        refreshed: true,
        changed: true
      }),
      files: vi.spyOn(files, 'refreshRetained').mockImplementation(() => {}),
      pins: vi.spyOn(pins, 'retry').mockImplementation(() => {})
    }));
    store.realtimeProjectionHandler(
      new RealtimeProjectionUpdate({
        cursor: 'asset-cursor',
        event: new RealtimeEvent({ id: 'asset-event', event })
      })
    );
    await store.waitForRealtimeReconciliation();
    expect(apiMocks.readMessages).toHaveBeenCalledExactlyOnceWith('R1', ['M1'], 'asset-cursor');
    for (const room of refreshes)
      for (const read of Object.values(room)) expect(read).not.toHaveBeenCalled();
  });

  it('refreshes membership rows only while the viewer still has access', async () => {
    const store = makeStore(new FakeServerConnection([]));
    store.currentUser.user = { id: 'U1' } as typeof store.currentUser.user;
    const messages = store.rooms.messages('R1');
    const refresh = vi.spyOn(messages, 'refreshCurrentWindow').mockResolvedValue({
      hasOlder: false,
      hasNewer: false,
      refreshed: true,
      changed: true
    });
    await flushPromises();
    refresh.mockClear();

    store.realtimeProjectionHandler(
      new RealtimeProjectionUpdate({
        event: new RealtimeEvent({
          id: 'E-JOIN',
          actorId: 'U2',
          event: {
            case: 'userJoinedRoom',
            value: new UserJoinedRoomEvent({ roomId: 'R1' })
          }
        })
      })
    );
    store.realtimeProjectionHandler(userLeftRoom('R1', 'U2', 'E-LEAVE'));
    await flushPromises();

    expect(refresh).toHaveBeenCalledWith('E-JOIN', false, undefined, expect.any(Function));
    expect(refresh).toHaveBeenCalledWith('E-LEAVE', false, undefined, expect.any(Function));

    refresh.mockClear();
    store.realtimeProjectionHandler(userLeftRoom('R1', 'U1', 'E-SELF'));
    await flushPromises();
    expect(refresh).not.toHaveBeenCalled();
  });

  it('refreshes a mounted room timeline for a threading-mode row', async () => {
    const store = makeStore(new FakeServerConnection([]));
    const messages = store.rooms.messages('R1');
    const refresh = vi.spyOn(messages, 'refreshCurrentWindow').mockResolvedValue({
      hasOlder: false,
      hasNewer: false,
      refreshed: true,
      changed: true
    });
    await flushPromises();
    refresh.mockClear();

    store.realtimeProjectionHandler(
      new RealtimeProjectionUpdate({
        event: new RealtimeEvent({
          id: 'E-THREADING-MODE',
          event: {
            case: 'roomThreadingModeChanged',
            value: new RoomThreadingModeChangedEvent({ roomId: 'R1' })
          }
        })
      })
    );
    await flushPromises();

    expect(refresh).toHaveBeenCalledWith(
      'E-THREADING-MODE',
      false,
      undefined,
      expect.any(Function)
    );
  });

  it('refreshes room state for membership display changes without treating them as timeline rows', async () => {
    const store = makeStore(new FakeServerConnection([]));
    const refresh = apiMocks.readRealtimeRooms;
    const messages = store.rooms.messages('R1');
    const refreshWindow = vi.spyOn(messages, 'refreshCurrentWindow');
    await flushPromises();
    refresh.mockClear();
    refreshWindow.mockClear();
    store.realtimeProjectionHandler(
      new RealtimeProjectionUpdate({
        event: new RealtimeEvent({
          id: 'DISPLAY',
          event: {
            case: 'roomMembershipEventsVisibilityChanged',
            value: { roomId: 'R1', showMembershipEvents: false }
          }
        })
      })
    );
    await store.waitForRealtimeReconciliation();
    expect(refresh).toHaveBeenCalledWith(new Set(['R1']), undefined);
    expect(refreshWindow).not.toHaveBeenCalled();
  });

  it('refreshes independent thread deadlines without using the settings event as a message anchor', async () => {
    const store = makeStore(new FakeServerConnection([]));
    const messages = store.rooms.messages('R1');
    const thread = store.rooms.thread('R1', 'ROOT');
    const result = { hasOlder: false, hasNewer: false, refreshed: true, changed: true };
    const refreshRoom = vi.spyOn(messages, 'refreshCurrentWindow').mockResolvedValue(result);
    const refreshThread = vi.spyOn(thread, 'refreshCurrentWindow').mockResolvedValue(result);
    await flushPromises();
    refreshRoom.mockClear();
    refreshThread.mockClear();
    store.realtimeProjectionHandler(
      new RealtimeProjectionUpdate({
        cursor: 'settings-cursor',
        event: new RealtimeEvent({
          id: 'SETTINGS',
          event: {
            case: 'roomSlowModeChanged',
            value: { roomId: 'R1', slowModeSeconds: 30, threadSlowModeSeconds: 0 }
          }
        })
      })
    );
    await flushPromises();
    expect(refreshRoom).toHaveBeenCalledWith(null, false, 'settings-cursor', expect.any(Function));
    expect(refreshThread).toHaveBeenCalledWith(
      null,
      false,
      'settings-cursor',
      expect.any(Function)
    );
  });

  it('batches thread roots and replies without refreshing timeline windows', async () => {
    const store = makeStore(new FakeServerConnection([]));
    const messages = store.rooms.messages('R1');
    const threadMessages = store.rooms.thread('R1', 'E-ROOT');
    const refresh = vi.spyOn(messages, 'refreshCurrentWindow').mockResolvedValue({
      hasOlder: false,
      hasNewer: false,
      refreshed: true,
      changed: true
    });
    const refreshThread = vi.spyOn(threadMessages, 'refreshCurrentWindow').mockResolvedValue({
      hasOlder: false,
      hasNewer: false,
      refreshed: true,
      changed: true
    });
    const setThreadFollow = vi.spyOn(threadMessages, 'setThreadRootFollowState');
    await flushPromises();
    refresh.mockClear();
    refreshThread.mockClear();

    store.realtimeProjectionHandler(
      new RealtimeProjectionUpdate({
        event: new RealtimeEvent({
          event: {
            case: 'threadViewerStateChanged',
            value: new ThreadViewerStateChangedEvent({
              roomId: 'R1',
              threadRootEventId: 'E-ROOT',
              isFollowing: true
            })
          }
        })
      })
    );

    expect(setThreadFollow).toHaveBeenCalledWith('E-ROOT', true);
    expect(refreshThread).not.toHaveBeenCalled();

    store.realtimeProjectionHandler(
      new RealtimeProjectionUpdate({
        event: new RealtimeEvent({
          id: 'E-REPLY',
          event: {
            case: 'messagePosted',
            value: new MessagePostedEvent({ roomId: 'R1', threadRootEventId: 'E-ROOT' })
          }
        })
      })
    );
    await store.waitForRealtimeReconciliation();

    expect(apiMocks.readMessages).toHaveBeenCalledExactlyOnceWith(
      'R1',
      ['E-ROOT', 'E-REPLY'],
      undefined
    );
    expect(refresh).not.toHaveBeenCalled();
    expect(refreshThread).not.toHaveBeenCalled();
  });

  it.each(['local', 'realtime'] as const)(
    'refreshes only loaded thread summaries for a %s room read',
    async (source) => {
      const store = makeStore(new FakeServerConnection([]));
      const room = store.rooms.messages('R1');
      await flushPromises();
      const changed = vi.fn();
      store.onReadStateChanged(changed);
      const refresh = vi.spyOn(room, 'refreshCurrentWindow');
      const roots = ['A', 'B'].map(
        (id) =>
          new Message({
            id,
            roomId: 'R1',
            body: id,
            createdAt: Timestamp.fromDate(new Date()),
            thread: {
              threadRootEventId: id,
              replyCount: 1,
              viewerState: { isFollowing: true, hasUnreadReplies: true }
            }
          })
      );
      for (const root of roots) {
        room.ingestEvent(messageToTimelineEvent(root, {})!);
        root.thread!.viewerState!.hasUnreadReplies = false;
      }
      await store.readState.markRoomAsRead('R1', { upToEventId: 'A' });
      await store.waitForRealtimeReconciliation();
      expect(apiMocks.readMessages).not.toHaveBeenCalled();
      expect(room.getEventById('A')?.event).toMatchObject({ viewerHasUnreadThread: true });
      apiMocks.readMessages.mockResolvedValueOnce(
        roots.map((message) => ({ message, timeline: messageToTimelineEvent(message, {}) }))
      );
      if (source === 'local') await store.readState.markRoomAndThreadsAsRead('R1');
      else
        store.realtimeProjectionHandler(
          new RealtimeProjectionUpdate({
            event: new RealtimeEvent({
              event: {
                case: 'roomReadStateChanged',
                value: { roomId: 'R1', includesThreads: true }
              }
            })
          })
        );
      await store.waitForRealtimeReconciliation();
      expect(changed).toHaveBeenLastCalledWith({ roomId: 'R1', scope: 'roomAndThreads' });
      expect(apiMocks.readMessages).toHaveBeenCalledTimes(1);
      expect(apiMocks.readMessages.mock.calls[0]?.[1].sort()).toEqual(['A', 'B']);
      for (const root of roots)
        expect(room.getEventById(root.id)?.event).toMatchObject({ viewerHasUnreadThread: false });
      expect(refresh).not.toHaveBeenCalled();
    }
  );

  it('reconciles one server read and its realtime hint without per-room mutations', async () => {
    const store = makeStore(new FakeServerConnection([]));
    const changed = vi.fn();
    store.onReadStateChanged(changed);
    apiMocks.markRoomAsRead.mockClear();
    apiMocks.markServerAsRead.mockClear();
    await store.readState.markServerAsRead();
    expect(apiMocks.markServerAsRead).toHaveBeenCalledOnce();
    expect(apiMocks.markRoomAsRead).not.toHaveBeenCalled();
    expect(changed).toHaveBeenCalledWith({ scope: 'server' });
    changed.mockClear();
    store.realtimeProjectionHandler(
      new RealtimeProjectionUpdate({
        event: new RealtimeEvent({
          event: {
            case: 'roomReadStateChanged',
            value: { serverWide: true, includesThreads: true }
          }
        })
      })
    );
    expect(changed).toHaveBeenCalledWith({ scope: 'server' });
    await store.waitForRealtimeReconciliation();
  });

  it('ignores a server read response for a previous viewer', async () => {
    const connection = new FakeServerConnection([]);
    const store = makeStore(connection);
    const pending = store.readState.markServerAsRead();
    connection.dataGeneration++;
    await expect(pending).rejects.toMatchObject({ name: 'AbortError' });
  });

  it('keeps a long thread window when reconciling a successful read', async () => {
    const store = makeStore(new FakeServerConnection([]));
    const thread = store.rooms.thread('R1', 'ROOT');
    await flushPromises();
    const row = (index: number): TimelineEventView => ({
      id: index === 0 ? 'ROOT' : `REPLY-${index}`,
      createdAt: new Date(Date.UTC(2026, 0, 1, 0, 0, index)).toISOString(),
      event: {
        kind: TimelineEventKind.MessagePosted,
        roomId: 'R1',
        threadRootEventId: index === 0 ? null : 'ROOT',
        body: `Message ${index}`,
        attachments: [],
        replyCount: 0,
        threadParticipants: [],
        reactions: []
      }
    });
    const loaded = Array.from({ length: 121 }, (_, index) => row(index));
    for (const event of loaded) thread.ingestEvent(event);
    const beforeRead = thread.threadEvents.map((event) => event.id);
    expect(beforeRead).toHaveLength(120);
    const api: ReturnType<typeof createRoomTimelineAPI> = vi
      .mocked(createRoomTimelineAPI)
      .mock.results.at(-1)!.value;
    vi.mocked(api.getThreadEventsAround).mockResolvedValue({
      events: loaded.slice(0, 50),
      startCursor: 'first-reply',
      endCursor: 'reply-49',
      hasOlder: false,
      hasNewer: true
    });

    store.reconcileThreadRead('R1', 'ROOT');
    await flushPromises();

    expect(thread.threadEvents.map((event) => event.id)).toEqual(beforeRead);
  });

  it('reconciles every successful thread read without a realtime hint', async () => {
    const store = makeStore(new FakeServerConnection([]));
    const room = store.rooms.messages('R1');
    const thread = store.rooms.thread('R1', 'E-ROOT');
    const result = { hasOlder: false, hasNewer: false, refreshed: true, changed: true };
    const refreshRoom = vi.spyOn(room, 'refreshCurrentWindow').mockResolvedValue(result);
    const refreshThread = vi.spyOn(thread, 'refreshCurrentWindow').mockResolvedValue(result);
    await flushPromises();
    refreshRoom.mockClear();
    refreshThread.mockClear();

    await store.readState.markThreadAsRead('R1', 'E-ROOT');
    await store.waitForRealtimeReconciliation();
    await store.readState.markThreadAsRead('R1', 'E-ROOT');
    await store.waitForRealtimeReconciliation();

    expect(apiMocks.readMessages).toHaveBeenCalledTimes(2);
    expect(apiMocks.readMessages).toHaveBeenLastCalledWith('R1', ['E-ROOT'], undefined);
    expect(refreshRoom).not.toHaveBeenCalled();
    expect(refreshThread).not.toHaveBeenCalled();
  });

  it.each([false, true])('uses cached realtime authors (bot: %s)', async (isBot) => {
    const store = makeStore(new FakeServerConnection([]));
    const messages = store.rooms.messages('R1');
    await flushPromises();
    const ingest = vi.spyOn(messages, 'ingestEvent');
    store.projection.users.set(
      'cached-author',
      userProfileFixture({
        id: 'cached-author',
        login: 'cached',
        displayName: 'Cached author',
        avatarUrl: null,
        deleted: false,
        isBot
      })
    );
    const post = () =>
      store.realtimeProjectionHandler(
        new RealtimeProjectionUpdate({
          event: new RealtimeEvent({
            id: 'cached-post',
            actorId: 'cached-author',
            event: {
              case: 'messagePosted',
              value: new MessagePostedEvent({ roomId: 'R1', bodyPlaintext: 'hello' })
            }
          })
        })
      );
    expect(store.projection.users.has('cached-author')).toBe(true);
    post();
    expect(ingest).toHaveBeenLastCalledWith(
      expect.objectContaining({
        actor: expect.objectContaining({
          id: 'cached-author',
          displayName: 'Cached author',
          isBot
        }),
        actorResolution: undefined
      })
    );
    store.realtimeProjectionHandler(userDeleted('cached-author'));
    // Even a late cache response must not restore a deleted account.
    store.projection.users.seed(
      userProfileFixture({
        id: 'cached-author',
        login: 'stale',
        displayName: 'Stale author',
        avatarUrl: null,
        deleted: false,
        isBot
      })
    );
    post();
    expect(ingest).toHaveBeenLastCalledWith(
      expect.objectContaining({
        actor: null,
        actorResolution: 'deleted'
      })
    );
  });

  it.each([false, true])(
    'shares one reply read across Files, pins and timelines (thread open: %s)',
    async (openThread) => {
      const store = makeStore(new FakeServerConnection([]));
      const room = store.rooms.messages('R1');
      const thread = openThread ? store.rooms.thread('R1', 'ROOT') : null;
      const unrelated = store.rooms.thread('R1', 'OTHER');
      const files = store.rooms.files('R1');
      const pins = store.rooms.pins('R1');
      const message = new Message({
        id: 'REPLY',
        roomId: 'R1',
        threadRootEventId: 'ROOT',
        body: 'file',
        attachments: [
          new MessageAttachment({ id: 'ASSET', filename: 'file.txt', contentType: 'text/plain' })
        ]
      });
      apiMocks.listPins.mockResolvedValue({
        items: [new PinnedMessage({ message })],
        totalCount: 1,
        hasMore: false,
        latestPinMarker: 'PIN'
      });
      await Promise.all([files.hydrate(), pins.hydrate()]);
      await flushPromises(20);
      const roomRefresh = vi.spyOn(room, 'refreshCurrentWindow');
      const unrelatedRefresh = vi.spyOn(unrelated, 'refreshCurrentWindow');
      const resource = (value: Message): MessageResource => ({
        message: value,
        timeline: messageToTimelineEvent(value, {})
      });
      apiMocks.readMessages.mockResolvedValue([resource(message)]);
      store.realtimeProjectionHandler(
        new RealtimeProjectionUpdate({
          cursor: 'post',
          event: new RealtimeEvent({
            id: 'REPLY',
            event: {
              case: 'messagePosted',
              value: new MessagePostedEvent({
                roomId: 'R1',
                threadRootEventId: 'ROOT',
                bodyPlaintext: 'file'
              })
            }
          })
        })
      );
      await store.waitForRealtimeReconciliation();
      expect(apiMocks.readMessages).toHaveBeenCalledExactlyOnceWith(
        'R1',
        ['REPLY', 'ROOT'],
        'post'
      );
      expect(files.items.map((item) => item.attachment.id)).toEqual(['ASSET']);
      if (thread)
        expect(thread.getEventById('REPLY')?.event).toMatchObject({
          attachments: [{ id: 'ASSET' }]
        });
      expect(unrelated.threadEvents).toHaveLength(0);
      expect(roomRefresh).not.toHaveBeenCalled();
      expect(unrelatedRefresh).not.toHaveBeenCalled();
      const existingRows = files.items;

      apiMocks.readMessages.mockResolvedValue([
        resource(new Message({ id: 'TEXT', roomId: 'R1', body: 'text only' }))
      ]);
      store.realtimeProjectionHandler(
        new RealtimeProjectionUpdate({
          cursor: 'text',
          event: new RealtimeEvent({
            id: 'TEXT',
            event: {
              case: 'messagePosted',
              value: new MessagePostedEvent({ roomId: 'R1', bodyPlaintext: 'text only' })
            }
          })
        })
      );
      await store.waitForRealtimeReconciliation();
      expect(files.items).toBe(existingRows);
      expect(files.isInitialLoading).toBe(false);

      const edited = message.clone();
      edited.body = 'edited';
      edited.attachments = [];
      apiMocks.readMessages.mockResolvedValue([resource(edited)]);
      store.realtimeProjectionHandler(
        new RealtimeProjectionUpdate({
          cursor: 'edit',
          event: new RealtimeEvent({
            event: {
              case: 'messageEdited',
              value: new MessageEditedEvent({ roomId: 'R1', messageEventId: 'REPLY' })
            }
          })
        })
      );
      await store.waitForRealtimeReconciliation();
      expect(files.items).toEqual([]);
      expect(pins.items[0].message?.body).toBe('edited');
      expect(apiMocks.listRoomAttachments).toHaveBeenCalledOnce();
      expect(apiMocks.listPins).toHaveBeenCalledOnce();
    }
  );

  it('does not restore files from a message read after room access is revoked', async () => {
    const store = makeStore(new FakeServerConnection([]));
    store.currentUser.user = { id: 'U1' } as typeof store.currentUser.user;
    store.rooms.messages('R1');
    const files = store.rooms.files('R1');
    await files.hydrate();
    const pending = deferred<MessageResource[]>();
    apiMocks.readMessages.mockReturnValue(pending.promise);
    store.realtimeProjectionHandler(
      new RealtimeProjectionUpdate({
        cursor: 'post',
        event: new RealtimeEvent({
          id: 'POST',
          event: {
            case: 'messagePosted',
            value: new MessagePostedEvent({ roomId: 'R1' })
          }
        })
      })
    );
    await vi.waitFor(() => expect(apiMocks.readMessages).toHaveBeenCalledOnce());
    store.realtimeProjectionHandler(userLeftRoom('R1', 'U1'));
    const message = new Message({
      id: 'POST',
      roomId: 'R1',
      attachments: [new MessageAttachment({ id: 'SECRET' })]
    });
    pending.resolve([{ message, timeline: messageToTimelineEvent(message, {}) }]);
    await store.waitForRealtimeReconciliation();
    expect(files.items).toEqual([]);
  });

  it('hydrates a new room post through the shared batch without a window read', async () => {
    const store = makeStore(new FakeServerConnection([]));
    const messages = store.rooms.messages('R1');
    const ingest = vi.spyOn(messages, 'ingestEvent');
    const refresh = vi.spyOn(messages, 'refreshCurrentWindow').mockResolvedValue({
      hasOlder: false,
      hasNewer: false,
      refreshed: true,
      changed: true
    });
    await flushPromises();
    ingest.mockClear();
    refresh.mockClear();

    store.realtimeProjectionHandler(
      new RealtimeProjectionUpdate({
        event: new RealtimeEvent({
          id: 'E-POST',
          event: {
            case: 'messagePosted',
            value: new MessagePostedEvent({ roomId: 'R1', bodyPlaintext: 'new body' })
          }
        })
      })
    );

    expect(ingest).toHaveBeenCalledWith(
      expect.objectContaining({
        id: 'E-POST',
        actor: null,
        actorResolution: 'loading',
        event: expect.objectContaining({
          body: 'new body',
          roomId: 'R1',
          attachments: [],
          linkPreview: null,
          reactions: [],
          pinned: false,
          threadExists: false,
          replyCount: 0,
          threadParticipants: []
        })
      })
    );
    expect(refresh).not.toHaveBeenCalled();
    await store.waitForRealtimeReconciliation();
    expect(apiMocks.readMessages).toHaveBeenCalledExactlyOnceWith('R1', ['E-POST'], undefined);
    expect(refresh).not.toHaveBeenCalled();
  });

  it('reads active calls again after a participant event and reports the event', async () => {
    const store = makeStore(new FakeServerConnection([]));
    const events: string[] = [];
    store.onUpdate((update) => events.push(update.event?.event.case ?? 'none'));

    store.realtimeProjectionHandler(
      new RealtimeProjectionUpdate({
        event: new RealtimeEvent({
          id: 'E-CALL-JOIN',
          actorId: 'U2',
          event: {
            case: 'voiceCallParticipantJoined',
            value: new VoiceCallParticipantJoinedEvent({ roomId: 'R1', callId: 'CALL-1' })
          }
        })
      })
    );

    expect(events).toEqual(['voiceCallParticipantJoined']);
    await store.waitForRealtimeReconciliation();
    expect(apiMocks.readRealtimeResource).toHaveBeenCalledWith('activeCalls', undefined);
  });

  it('prepares a missing room destination and waits for its participant hydration', async () => {
    const store = makeStore(new FakeServerConnection([]));
    const rooms = deferred<RealtimeResourceUpdate[]>();
    const users = deferred<RealtimeResourceUpdate[]>();
    apiMocks.readRealtimeResource.mockReturnValueOnce(rooms.promise);
    apiMocks.readRealtimeUsers.mockReturnValueOnce(users.promise);
    const ready = vi.fn();
    const pending = store.ensureRoomAvailable('DM1').then(ready);
    await vi.waitFor(() =>
      expect(apiMocks.readRealtimeResource).toHaveBeenCalledWith('rooms', undefined)
    );
    rooms.resolve([
      roomResource([
        new RoomWithViewerState({
          room: { id: 'DM1' },
          memberUserIds: ['U2'],
          viewerState: { isMember: true }
        })
      ])
    ]);
    await flushPromises();
    expect(apiMocks.readRealtimeUsers).toHaveBeenCalledWith(['U2'], undefined);
    expect(ready).not.toHaveBeenCalled();
    users.resolve([]);
    await pending;
    expect(store.projection.rooms.has('DM1')).toBe(true);
    expect(ready).toHaveBeenCalledOnce();
    apiMocks.readRealtimeResource.mockClear();
    await store.ensureRoomAvailable('DM1');
    expect(apiMocks.readRealtimeResource).not.toHaveBeenCalled();
  });

  it.each(['missing', 'failed', 'reset', 'disposed'])(
    'rejects an unavailable room destination: %s',
    async (failure) => {
      const store = makeStore(new FakeServerConnection([]));
      const rooms = deferred<RealtimeResourceUpdate[]>();
      apiMocks.readRealtimeResource.mockReturnValueOnce(rooms.promise);
      const rejected = expect(store.ensureRoomAvailable('DM1')).rejects.toThrow();
      await vi.waitFor(() => expect(apiMocks.readRealtimeResource).toHaveBeenCalled());
      if (failure === 'reset')
        store.realtimeProjectionHandler(
          new RealtimeProjectionUpdate({ reset: true, privacyReset: true })
        );
      if (failure === 'disposed') store.dispose();
      if (failure === 'failed') rooms.reject(new Error('offline'));
      else
        rooms.resolve(
          failure === 'missing'
            ? [roomResource([])]
            : [
                roomResource([
                  new RoomWithViewerState({ room: { id: 'DM1' }, viewerState: { isMember: true } })
                ])
              ]
        );
      await rejected;
      expect(store.projection.rooms.has('DM1')).toBe(false);
    }
  );

  it('refreshes canonical rooms after a neutral unread invalidation', async () => {
    const store = makeStore(new FakeServerConnection([]));
    apiMocks.readRealtimeRooms.mockClear();

    store.realtimeProjectionHandler(
      new RealtimeProjectionUpdate({
        event: new RealtimeEvent({
          event: {
            case: 'notificationUnreadStateChanged',
            value: new NotificationUnreadStateChangedEvent({ roomId: 'R1' })
          }
        })
      })
    );

    await store.waitForRealtimeReconciliation();
    expect(apiMocks.readRealtimeResource).not.toHaveBeenCalledWith('notifications', undefined);
    expect(apiMocks.readRealtimeRooms).toHaveBeenCalledWith(new Set(['R1']), undefined);
  });
});

describe('ServerStateStore boundary events', () => {
  /** A room that the viewer is a member of, with or without message reading. */
  function memberRoom(roomId: string, read: boolean): RoomWithViewerState {
    return new RoomWithViewerState({
      room: { id: roomId, name: roomId },
      viewerState: {
        isMember: true,
        permissions: [{ permission: 'message.read', granted: read }]
      }
    });
  }

  it('reports each reset with its privacy and view flags', () => {
    const store = makeStore(new FakeServerConnection([]));
    const resets: unknown[] = [];
    store.onReset((reset) => resets.push(reset));
    store.realtimeProjectionHandler(
      new RealtimeProjectionUpdate({ reset: true, privacyReset: true })
    );
    store.realtimeProjectionHandler(
      new RealtimeProjectionUpdate({ reset: true, retainView: true })
    );
    expect(resets).toEqual([
      { privacy: true, retainView: false },
      { privacy: false, retainView: true }
    ]);
  });

  it('fails the private-data cleanup when a reset listener throws', async () => {
    const store = makeStore(new FakeServerConnection([]));
    vi.spyOn(console, 'error').mockImplementation(() => {});
    const other = vi.fn();
    store.onReset(() => {
      throw new Error('copy not cleared');
    });
    store.onReset(other);
    store.realtimeProjectionHandler(new RealtimeProjectionUpdate({ reset: true }));
    expect(other).toHaveBeenCalledOnce();
    await expect(store.completeRealtimeCatchUp('cursor')).rejects.toThrow(
      'Private data cleanup did not complete'
    );
  });

  it('reports room access losses: membership, removal, and message reading only', () => {
    const store = makeStore(new FakeServerConnection([]));
    store.currentUser.user = { id: 'U1' } as typeof store.currentUser.user;
    const losses: unknown[] = [];
    const restored: string[] = [];
    store.onRoomAccessLost((loss) => losses.push(loss));
    store.onRoomAccessRestored((roomId) => restored.push(roomId));

    store.realtimeProjectionHandler(userLeftRoom('R1', 'U1'));
    expect(losses).toEqual([{ roomId: 'R1', messagesOnly: false, removed: false }]);

    losses.length = 0;
    store.projection.rooms.set('R2', memberRoom('R2', true));
    store.realtimeProjectionHandler(
      new RealtimeProjectionUpdate({
        event: new RealtimeEvent({ event: { case: 'roomDeleted', value: { roomId: 'R2' } } })
      })
    );
    expect(losses).toContainEqual({ roomId: 'R2', messagesOnly: false, removed: true });

    losses.length = 0;
    store.projection.rooms.set('R3', memberRoom('R3', true));
    store.realtimeProjectionHandler(
      new RealtimeProjectionUpdate({ resource: roomResource([memberRoom('R3', false)]) })
    );
    expect(losses).toContainEqual({ roomId: 'R3', messagesOnly: true, removed: false });
    expect(restored).toContain('R3');
  });

  it('reports a deleted account after the store removed its profile', () => {
    const store = makeStore(new FakeServerConnection([]));
    store.projection.users.set('U2', new DirectoryMember({ user: { id: 'U2' } }));
    const deleted: [string, boolean][] = [];
    store.onUserDeleted((userId) => deleted.push([userId, store.projection.users.has(userId)]));
    store.realtimeProjectionHandler(userDeleted('U2'));
    expect(deleted).toEqual([['U2', false]]);
  });

  it('waits for permission listeners and reads again when one rejects', async () => {
    const store = makeStore(new FakeServerConnection([]));
    const listener = vi.fn(() => Promise.reject(new Error('copy check failed')));
    store.onPermissionsChanged(listener);
    store.realtimeProjectionHandler(
      new RealtimeProjectionUpdate({
        cursor: 'permission-event',
        event: new RealtimeEvent({
          event: { case: 'rolePermissionsChanged', value: { roleName: 'everyone' } }
        })
      })
    );
    expect(listener).toHaveBeenCalledOnce();
    await expect(store.waitForRealtimeReconciliation()).rejects.toThrow('copy check failed');
  });

  it('reports updates after the store applied them', () => {
    const store = makeStore(new FakeServerConnection([]));
    const seen: number[] = [];
    store.onUpdate((update) => {
      if (update.resource?.case === 'rooms') seen.push(store.projection.rooms.size);
    });
    store.realtimeProjectionHandler(
      new RealtimeProjectionUpdate({ resource: roomResource([memberRoom('R1', true)]) })
    );
    expect(seen).toEqual([1]);
  });

  it('reports an authority recheck when the viewer refresh after expiry fails', async () => {
    const store = makeStore(new FakeServerConnection([]));
    vi.spyOn(console, 'warn').mockImplementation(() => {});
    apiMocks.refreshPrivilegedMode.mockRejectedValue(new Error('offline'));
    const changes: unknown[] = [];
    store.onAuthorityChanged((change) => changes.push(change));
    await store.expirePrivilegedMode();
    expect(changes).toEqual([{ lost: false }]);
  });

  it('reports disposal first and then forgets its listeners', () => {
    const store = makeStore(new FakeServerConnection([]));
    const order: string[] = [];
    store.onDispose(() => order.push(`dispose:${store.currentUser.user?.id ?? 'none'}`));
    const reset = vi.fn();
    store.onReset(reset);
    store.currentUser.user = { id: 'U1' } as typeof store.currentUser.user;
    store.dispose();
    expect(order).toEqual(['dispose:U1']);
    store.realtimeProjectionHandler(new RealtimeProjectionUpdate({ reset: true }));
    expect(reset).not.toHaveBeenCalled();
  });
});

describe('ServerStateStore realtime resource hints', () => {
  it.each(['join', 'universal', 'rejoin'] as const)(
    'discovers an existing call after gaining room membership through %s',
    async (transition) => {
      const store = makeStore(new FakeServerConnection([]));
      const room = new Room({ id: 'R1', kind: RoomKind.CHANNEL });
      const call = new ActiveCall({
        room,
        callId: 'existing-call',
        participants: [new CallParticipant({ user: new User({ id: 'U2' }) })]
      });
      let isMember = transition === 'rejoin';
      const rooms = () =>
        roomResource([
          new RoomWithViewerState({ room, viewerState: new RoomViewerState({ isMember }) })
        ]);
      store.realtimeProjectionHandler(new RealtimeProjectionUpdate({ resource: rooms() }));
      apiMocks.readRealtimeResource.mockImplementation(async (family) => {
        if (family === 'rooms') return [rooms()];
        if (family === 'activeCalls')
          return [
            new RealtimeResourceUpdate({
              resource: {
                case: 'activeCalls',
                value: new ListActiveCallsResponse({ calls: [call] })
              }
            })
          ];
        return [];
      });
      if (transition === 'rejoin') {
        store.projection.activeCalls = [call];
        isMember = false;
        store.realtimeProjectionHandler(userLeftRoom('R1', 'U1'));
        await store.waitForRealtimeReconciliation();
      }
      expect(store.projection.activeCalls).toEqual([]);
      isMember = true;
      store.realtimeProjectionHandler(
        new RealtimeProjectionUpdate({
          cursor: 'membership-cursor',
          event: new RealtimeEvent({
            actorId: transition === 'universal' ? 'U2' : 'U1',
            event:
              transition === 'universal'
                ? { case: 'roomUniversalChanged', value: { roomId: 'R1', universal: true } }
                : { case: 'userJoinedRoom', value: { roomId: 'R1' } }
          })
        })
      );
      await store.waitForRealtimeReconciliation();
      expect(store.projection.activeCalls).toEqual([call]);
      expect(apiMocks.readRealtimeResource).toHaveBeenCalledWith(
        'activeCalls',
        'membership-cursor'
      );
    }
  );

  it('keeps the current call when another user joins the room', async () => {
    const store = makeStore(new FakeServerConnection([]));
    const call = new ActiveCall({
      room: new Room({ id: 'R1' }),
      callId: 'existing-call',
      participants: [new CallParticipant({ user: new User({ id: 'U3' }) })]
    });
    store.projection.activeCalls = [call];
    store.realtimeProjectionHandler(
      new RealtimeProjectionUpdate({
        event: new RealtimeEvent({
          actorId: 'U2',
          event: { case: 'userJoinedRoom', value: { roomId: 'R1' } }
        })
      })
    );
    await store.waitForRealtimeReconciliation();
    expect(store.projection.activeCalls).toEqual([call]);
    expect(apiMocks.readRealtimeResource.mock.calls.map(([family]) => family)).not.toContain(
      'activeCalls'
    );
  });

  it.each([
    ['voiceCallParticipantJoined', { roomId: 'R1' }, ['activeCalls']],
    ['voiceCallParticipantLeft', { roomId: 'R1' }, ['activeCalls']],
    ['voiceCallStarted', { roomId: 'R1' }, ['activeCalls']],
    ['voiceCallEnded', { roomId: 'R1' }, ['activeCalls']],
    ['roomCreated', { roomId: 'R1' }, ['rooms', 'roomGroups']],
    [
      'roomUniversalChanged',
      { roomId: 'R1' },
      ['rooms', 'roomGroups', 'activeCalls', 'notifications']
    ],
    ['roomInvitationCreated', { roomId: 'R1', invitationId: 'I1' }, ['roomGroups']],
    ['roomInvitationAccepted', { roomId: 'R1', invitationId: 'I1' }, ['roomGroups']],
    ['roomInvitationDeclined', { roomId: 'R1', invitationId: 'I1' }, ['roomGroups']],
    ['roomThreadingModeChanged', { roomId: 'R1' }, []],
    ['roomDeleted', { roomId: 'R1' }, ['roomGroups']],
    ['roomLayoutChanged', {}, ['rooms', 'roomGroups', 'notifications']],
    ['serverProfileChanged', {}, ['server']],
    ['serverMotdChanged', {}, ['motd']],
    ['viewerPreferencesChanged', {}, ['viewer', 'rooms']]
  ] as const)('reads the resources that a %s event changes', async (kind, value, families) => {
    const store = makeStore(new FakeServerConnection([]));
    store.rooms.members('R1');
    store.realtimeProjectionHandler(
      new RealtimeProjectionUpdate({
        event: new RealtimeEvent({
          id: 'E1',
          event: { case: kind, value } as RealtimeEvent['event']
        })
      })
    );
    await store.waitForRealtimeReconciliation();
    expect(apiMocks.readRealtimeResource.mock.calls.map(([family]) => family).sort()).toEqual(
      [...families].sort()
    );
  });

  it('reads everything a room move can change at the position of the layout event', async () => {
    const store = makeStore(new FakeServerConnection([]));
    store.realtimeProjectionHandler(
      new RealtimeProjectionUpdate({
        cursor: 'layout-cursor',
        event: new RealtimeEvent({ id: 'E1', event: { case: 'roomLayoutChanged', value: {} } })
      })
    );
    await store.waitForRealtimeReconciliation();
    expect(store.latestEventCursor).toBe('layout-cursor');
    for (const family of ['rooms', 'roomGroups', 'notifications']) {
      expect(apiMocks.readRealtimeResource).toHaveBeenCalledWith(family, 'layout-cursor');
    }
  });

  it('reloads mention roles when roles change', async () => {
    const store = makeStore(new FakeServerConnection([]));
    for (const kind of ['roleCreated', 'roleUpdated', 'rolesReordered', 'roleDeleted'] as const) {
      apiMocks.listRoles.mockClear();
      store.realtimeProjectionHandler(
        new RealtimeProjectionUpdate({
          event: new RealtimeEvent({
            event: { case: kind, value: { roleName: 'helpers' } } as RealtimeEvent['event']
          })
        })
      );
      await flushPromises();
      expect(apiMocks.listRoles).toHaveBeenCalled();
    }
  });

  it('removes a deleted role from every projected user', () => {
    const store = makeStore(new FakeServerConnection([]));
    store.realtimeProjectionHandler(
      usersResource(
        [new User({ id: 'U2', login: 'bob' }), new User({ id: 'U3', login: 'carol' })],
        true
      )
    );
    for (const [userId, roleName] of [
      ['U2', 'helpers'],
      ['U3', 'helpers'],
      ['U3', 'staff']
    ]) {
      store.realtimeProjectionHandler(
        new RealtimeProjectionUpdate({
          event: new RealtimeEvent({
            event: { case: 'roleAssigned', value: { userId, roleName } }
          })
        })
      );
    }
    store.realtimeProjectionHandler(
      new RealtimeProjectionUpdate({
        event: new RealtimeEvent({
          event: { case: 'roleDeleted', value: { roleName: 'helpers' } }
        })
      })
    );
    expect(store.projection.users.get('U2')?.roles).toEqual([]);
    expect(store.projection.users.get('U3')?.roles).toEqual(['staff']);
  });

  it('refreshes a created or changed user profile', async () => {
    const store = makeStore(new FakeServerConnection([]));
    for (const kind of ['userProfileChanged', 'userAccountCreated'] as const) {
      store.realtimeProjectionHandler(
        new RealtimeProjectionUpdate({
          event: new RealtimeEvent({ event: { case: kind, value: { userId: 'U9' } } })
        })
      );
    }
    await store.waitForRealtimeReconciliation();
    expect(apiMocks.readRealtimeUsers.mock.calls.flatMap(([ids]) => [...ids])).toContain('U9');
  });

  it('replaces notification occurrences from a notifications resource', () => {
    const store = makeStore(new FakeServerConnection([]));
    store.realtimeProjectionHandler(
      new RealtimeProjectionUpdate({
        resource: new RealtimeResourceUpdate({
          resource: {
            case: 'notifications',
            value: new ListNotificationOccurrencesResponse({
              occurrences: [{ id: 'N1', unread: true }],
              unreadCount: 1
            })
          },
          replace: true
        })
      })
    );
    expect(store.notifications.occurrences.map((occurrence) => occurrence.id)).toEqual(['N1']);
  });
});

describe('ServerStateStore loaded thread state', () => {
  const target = { roomId: 'R1', threadRootId: 'root' };
  const root = new Message({
    id: 'root',
    roomId: 'R1',
    thread: { viewerState: { isFollowing: true } }
  });
  function changeFollow(store: ServerStateStore, isFollowing: boolean) {
    store.realtimeProjectionHandler(
      new RealtimeProjectionUpdate({
        event: new RealtimeEvent({
          event: {
            case: 'threadViewerStateChanged',
            value: {
              roomId: 'R1',
              threadRootEventId: 'root',
              isFollowing
            }
          }
        })
      })
    );
  }

  it('does not use a stale off-window message preview as canonical follow state', async () => {
    const store = makeStore(new FakeServerConnection([]));
    const messages = store.rooms.messages('R1');
    const api: ReturnType<typeof createRoomTimelineAPI> = vi
      .mocked(createRoomTimelineAPI)
      .mock.results.at(-1)!.value;
    vi.mocked(api.getMessage).mockResolvedValue(messageToTimelineEvent(root, {}));
    await messages.ensureEvent('root');
    expect(messages.getEventById('root')).toBeTruthy();
    changeFollow(store, false);
    expect(store.loadedThreadFollowState('R1', 'root')).toBeNull();
    await store.waitForRealtimeReconciliation();
  });

  function setupFollows() {
    vi.useFakeTimers();
    const messages = mockService(MessageService);
    const threads = mockService(ThreadService);
    const config = fakeServer((router) =>
      router.service(MessageService, messages).service(ThreadService, threads)
    );
    const connection = new FakeServerConnection([]);
    connection.getAPI = (factory) => factory(config as never);
    const store = makeStore(connection);
    const follows = new NotificationThreadFollows(store);
    const stop = follows.connect();
    return {
      store,
      follows,
      stop,
      batch: messages.batchGetMessages,
      around: threads.getThreadEventsAround
    };
  }

  it('batches distinct notification roots once per room', async () => {
    const { follows, stop, batch } = setupFollows();
    batch.mockImplementation(({ roomId, eventIds }) => ({
      messages: eventIds.map((id) => ({
        id,
        roomId,
        actorId: 'writer',
        thread: { viewerState: { isFollowing: true } }
      }))
    }));
    follows.sync([
      target,
      target,
      { ...target, threadRootId: 'other' },
      { ...target, roomId: 'R2' }
    ]);
    await vi.advanceTimersByTimeAsync(0);
    expect(batch).toHaveBeenCalledTimes(2);
    expect(receivedRequest(batch)).toMatchObject({ roomId: 'R1', eventIds: ['root', 'other'] });
    expect(receivedRequest(batch, 1)).toMatchObject({ roomId: 'R2', eventIds: ['root'] });
    expect(follows.follows('R2', 'root')).toBe(true);
    expect(follows.follows('R1', 'root')).toBe(true);
    expect(follows.follows('R1', 'other')).toBe(true);
    stop();
  });

  it.each([
    Code.Unavailable,
    Code.Internal,
    Code.ResourceExhausted,
    Code.Aborted,
    Code.NotFound,
    Code.PermissionDenied
  ])('releases a failed follow lookup for the next sync after error %s', async (code) => {
    const { follows, stop, batch } = setupFollows();
    batch.mockRejectedValue(new ConnectError('failed', code));
    follows.sync([target]);
    await vi.advanceTimersByTimeAsync(60000);
    expect(batch).toHaveBeenCalled();
    expect(follows.follows('R1', 'root')).toBe(false);
    batch.mockReset().mockReturnValue({ messages: [root] });
    follows.sync([target]);
    await vi.advanceTimersByTimeAsync(0);
    expect(batch).toHaveBeenCalledOnce();
    expect(follows.follows('R1', 'root')).toBe(true);
    stop();
  });

  function waitForAbort(signal: AbortSignal): Promise<never> {
    return new Promise((_, reject) =>
      signal.addEventListener('abort', () => reject(signal.reason))
    );
  }

  it('waits for the next sync after the transport deadline expires', async () => {
    const { follows, stop, batch } = setupFollows();
    batch.mockImplementation((_, { signal }) => waitForAbort(signal));
    follows.sync([target]);
    await vi.advanceTimersByTimeAsync(60000);
    expect(batch).toHaveBeenCalledOnce();
    expect(follows.follows('R1', 'root')).toBe(false);

    batch.mockReturnValue({ messages: [root] });
    follows.sync([target]);
    await vi.advanceTimersByTimeAsync(0);
    expect(follows.follows('R1', 'root')).toBe(true);
    stop();
  });

  it.each(['unmount', 'reset', 'access loss'])(
    'aborts pending follow reads on %s',
    async (boundary) => {
      const { store, follows, stop, batch } = setupFollows();
      batch.mockImplementation((_, { signal }) => waitForAbort(signal));
      follows.sync([target]);
      await vi.advanceTimersByTimeAsync(0);
      const signal = receivedContext(batch)?.signal;
      expect(signal?.aborted).toBe(false);
      if (boundary === 'unmount') stop();
      if (boundary === 'reset')
        store.realtimeProjectionHandler(new RealtimeProjectionUpdate({ reset: true }));
      if (boundary === 'access loss') {
        store.projection.rooms.set(
          'R1',
          new RoomWithViewerState({ room: { id: 'R1' }, viewerState: { isMember: true } })
        );
        store.realtimeProjectionHandler(
          new RealtimeProjectionUpdate({
            event: new RealtimeEvent({ event: { case: 'roomDeleted', value: { roomId: 'R1' } } })
          })
        );
      }
      await vi.advanceTimersByTimeAsync(0);
      expect(signal?.aborted).toBe(true);
      expect(batch).toHaveBeenCalledOnce();
      stop();
    }
  );

  it('keeps realtime follow changes ahead of a late response', async () => {
    const { store, follows, stop, batch } = setupFollows();
    const pending = deferred<{ messages: Message[] }>();
    batch.mockReturnValueOnce(pending.promise);
    follows.sync([target]);
    await vi.advanceTimersByTimeAsync(0);
    expect(batch).toHaveBeenCalledOnce();
    changeFollow(store, false);
    pending.resolve({ messages: [root] });
    await vi.advanceTimersByTimeAsync(100);
    expect(follows.follows('R1', 'root')).toBe(false);
    changeFollow(store, true);
    expect(follows.follows('R1', 'root')).toBe(true);
    follows.sync([]);
    expect(follows.follows('R1', 'root')).toBe(false);
    stop();
    await vi.advanceTimersByTimeAsync(100);
    await store.waitForRealtimeReconciliation();
  });

  it('lets the transport recover both reads for a deleted root without another sync', async () => {
    const { follows, stop, batch, around } = setupFollows();
    const offline = new ConnectError('offline', Code.Unavailable);
    batch.mockRejectedValueOnce(offline).mockReturnValue({ messages: [] });
    around.mockRejectedValueOnce(offline).mockReturnValue({
      page: {
        events: [{ id: 'root', event: { case: 'messagePosted', value: { message: root } } }]
      }
    });
    follows.sync([target]);
    await vi.advanceTimersByTimeAsync(60000);
    expect(follows.follows('R1', 'root')).toBe(true);
    stop();
  });

  it('releases an omitted root after a server error so the next sync can resolve it', async () => {
    const { follows, stop, batch, around } = setupFollows();
    batch.mockReturnValue({ messages: [] });
    around.mockRejectedValue(new ConnectError('failed', Code.Internal));
    follows.sync([target]);
    await vi.advanceTimersByTimeAsync(60000);
    expect(around).toHaveBeenCalledOnce();
    expect(follows.follows('R1', 'root')).toBe(false);

    around.mockReturnValue({
      page: {
        events: [{ id: 'root', event: { case: 'messagePosted', value: { message: root } } }]
      }
    });
    follows.sync([target]);
    await vi.advanceTimersByTimeAsync(0);
    expect(around).toHaveBeenCalledTimes(2);
    expect(follows.follows('R1', 'root')).toBe(true);
    stop();
  });

  it('reads follow state from loaded room timelines', async () => {
    const store = makeStore(new FakeServerConnection([]));
    const messages = store.rooms.messages('R1');
    await flushPromises();
    const root = (id: string, following: boolean | null, unread: boolean) =>
      messages.ingestEvent({
        id,
        createdAt: '2026-09-23T00:00:00Z',
        actorId: 'U2',
        event: {
          kind: TimelineEventKind.MessagePosted,
          roomId: 'R1',
          body: id,
          attachments: [],
          replyCount: 1,
          threadParticipants: [],
          reactions: [],
          viewerIsFollowingThread: following,
          viewerHasUnreadThread: unread
        }
      });
    root('followed-unread', true, true);
    root('followed-read', true, false);
    root('unfollowed', false, true);
    root('unknown', null, false);

    expect(store.loadedThreadFollowState('R1', 'followed-unread')).toBe(true);
    expect(store.loadedThreadFollowState('R1', 'followed-read')).toBe(true);
    expect(store.loadedThreadFollowState('R1', 'unfollowed')).toBe(false);
    expect(store.loadedThreadFollowState('R1', 'unknown')).toBeNull();
    expect(store.loadedThreadFollowState('R1', 'missing')).toBeNull();
    expect(store.loadedThreadFollowState('R2', 'followed-read')).toBeNull();
  });
});

describe('targeted room reconciliation with ConnectRPC', () => {
  const room = (id: string) =>
    new RoomWithViewerState({ room: { id }, viewerState: { isMember: true } });
  const changed = (store: ServerStateStore, id: string, cursor = 'room-cursor') =>
    store.realtimeProjectionHandler(
      new RealtimeProjectionUpdate({
        cursor,
        event: new RealtimeEvent({ event: { case: 'roomUpdated', value: { roomId: id } } })
      })
    );

  async function setup() {
    const handlers = mockService(RoomDirectoryService);
    handlers.batchGetRooms.mockImplementation(async (request) => ({
      rooms: request.roomIds.map(room)
    }));
    const actual = await vi.importActual<typeof import('../api/realtimeResources.js')>(
      '../api/realtimeResources.js'
    );
    const api = actual.createRealtimeResourceAPI(
      fakeServer((router) => router.service(RoomDirectoryService, handlers))
    );
    apiMocks.readRealtimeRooms.mockImplementation(api.readRooms);
    apiMocks.readRealtimeResource.mockImplementation(api.read);
    const store = makeStore(new FakeServerConnection([]));
    return { store, handlers };
  }

  it('batches named rooms at the latest cursor and preserves unrelated rooms and access', async () => {
    const { store, handlers } = await setup();
    store.projection.rooms.set('other', room('other'));
    const lost = vi.fn();
    store.onRoomAccessLost(lost);
    changed(store, 'one', 'first');
    changed(store, 'two', 'last');
    changed(store, 'one', 'last');
    await store.waitForRealtimeReconciliation();
    expect(handlers.batchGetRooms).toHaveBeenCalledOnce();
    expect(receivedRequest(handlers.batchGetRooms)?.roomIds).toEqual(['one', 'two']);
    expect(
      receivedContext(handlers.batchGetRooms)?.requestHeader.get('Chatto-Realtime-Minimum-Cursor')
    ).toBe('last');
    expect(handlers.listRooms).not.toHaveBeenCalled();
    expect([...store.projection.rooms.keys()]).toEqual(['other', 'one', 'two']);
    expect(lost.mock.calls.some(([loss]) => loss.roomId === 'other')).toBe(false);
  });

  it.each(['omitted', 'archived'])(
    'removes an %s room through the access-loss boundary',
    async (state) => {
      const { store, handlers } = await setup();
      store.projection.rooms.set('one', room('one'));
      store.projection.rooms.set('other', room('other'));
      const lost = vi.fn();
      store.onRoomAccessLost(lost);
      handlers.batchGetRooms.mockResolvedValue({
        rooms: state === 'omitted' ? [] : [{ room: { id: 'one', archived: true } }]
      });
      changed(store, 'one');
      await store.waitForRealtimeReconciliation();
      expect(store.projection.rooms.has('one')).toBe(false);
      expect(store.projection.rooms.has('other')).toBe(true);
      expect(lost).toHaveBeenCalledWith({ roomId: 'one', messagesOnly: false, removed: true });
    }
  );

  it('collects a follow-up batch while the first read is pending', async () => {
    const { store, handlers } = await setup();
    const first = deferred<{ rooms: RoomWithViewerState[] }>();
    handlers.batchGetRooms.mockReturnValueOnce(first.promise);
    changed(store, 'one', 'first');
    await vi.waitFor(() => expect(handlers.batchGetRooms).toHaveBeenCalledOnce());
    changed(store, 'one', 'second');
    changed(store, 'two', 'third');
    first.resolve({ rooms: [room('one')] });
    await store.waitForRealtimeReconciliation();
    expect(handlers.batchGetRooms).toHaveBeenCalledTimes(2);
    expect(receivedRequest(handlers.batchGetRooms, 1)?.roomIds).toEqual(['one', 'two']);
    expect(
      receivedContext(handlers.batchGetRooms, 1)?.requestHeader.get(
        'Chatto-Realtime-Minimum-Cursor'
      )
    ).toBe('third');
  });

  it('removes a deleted room after an older pending read and its follow-up', async () => {
    const { store, handlers } = await setup();
    const first = deferred<{ rooms: RoomWithViewerState[] }>();
    handlers.batchGetRooms.mockReturnValueOnce(first.promise).mockResolvedValueOnce({ rooms: [] });
    handlers.listRoomGroups.mockResolvedValue({ groups: [] });
    changed(store, 'one');
    await vi.waitFor(() => expect(handlers.batchGetRooms).toHaveBeenCalledOnce());
    store.realtimeProjectionHandler(
      new RealtimeProjectionUpdate({
        event: new RealtimeEvent({ event: { case: 'roomDeleted', value: { roomId: 'one' } } })
      })
    );
    first.resolve({ rooms: [room('one')] });
    await store.waitForRealtimeReconciliation();
    expect(store.projection.rooms.has('one')).toBe(false);
    expect(handlers.batchGetRooms).toHaveBeenCalledTimes(2);
    expect(handlers.listRooms).not.toHaveBeenCalled();
  });

  it.each([false, true])(
    'only removes an omitted room when retained stores exist: %s',
    async (retained) => {
      const { store, handlers } = await setup();
      if (retained) store.rooms.members('one');
      const lost = vi.fn();
      store.onRoomAccessLost(lost);
      handlers.batchGetRooms.mockResolvedValue({ rooms: [] });
      changed(store, 'one');
      await store.waitForRealtimeReconciliation();
      expect(lost).toHaveBeenCalledTimes(retained ? 1 : 0);
    }
  );

  it.each(['userJoinedRoom', 'userLeftRoom'] as const)(
    'reads layout only for the viewer membership: %s',
    async (kind) => {
      const { store, handlers } = await setup();
      handlers.listRoomGroups.mockResolvedValue({ groups: [] });
      // Keep unrelated active-call reads on the existing stub for self joins.
      const read = apiMocks.readRealtimeResource.getMockImplementation()!;
      apiMocks.readRealtimeResource.mockImplementation((family, cursor) =>
        family === 'activeCalls' ? Promise.resolve([]) : read(family, cursor)
      );
      for (const actorId of ['U2', 'U1']) {
        store.realtimeProjectionHandler(
          new RealtimeProjectionUpdate({
            event: new RealtimeEvent({ actorId, event: { case: kind, value: { roomId: 'one' } } })
          })
        );
        await store.waitForRealtimeReconciliation();
        expect(handlers.listRoomGroups).toHaveBeenCalledTimes(actorId === 'U1' ? 1 : 0);
      }
      expect(handlers.batchGetRooms).toHaveBeenCalledTimes(2);
      expect(handlers.listRooms).not.toHaveBeenCalled();
    }
  );

  it('rejects cursor reconciliation when the targeted read fails', async () => {
    const { store, handlers } = await setup();
    handlers.batchGetRooms.mockRejectedValue(new ConnectError('offline', Code.Unavailable));
    changed(store, 'one');
    await expect(store.waitForRealtimeReconciliation()).rejects.toThrow('offline');
    expect(handlers.listRooms).not.toHaveBeenCalled();
  });
});

/** An in-memory device storage for the user directory copy. */
class MemoryUserDirectoryStorage implements UserDirectoryStorage {
  readonly copies = new Map<string, { cursor: string; users: Map<string, Uint8Array> }>();
  readonly opened: string[] = [];
  openSessions = 0;
  failWrites = false;
  /** When set, each write waits for this promise before it applies. */
  writeGate: Promise<void> | null = null;

  static key(serverId: string, viewerId: string): string {
    return `${serverId}/${viewerId}`;
  }

  async open(scope: { serverId: string; viewerId: string }) {
    const key = MemoryUserDirectoryStorage.key(scope.serverId, scope.viewerId);
    for (const other of [...this.copies.keys()]) {
      if (other.startsWith(`${scope.serverId}/`) && other !== key) this.copies.delete(other);
    }
    this.opened.push(key);
    this.openSessions++;
    let closed = false;
    return {
      load: async () => {
        const copy = this.copies.get(key);
        return copy ? { cursor: copy.cursor, users: [...copy.users.values()] } : null;
      },
      write: async (change: UserDirectoryWrite) => {
        if (this.writeGate) await this.writeGate;
        if (this.failWrites) throw new Error('quota exceeded');
        const copy = this.copies.get(key) ?? { cursor: '', users: new Map<string, Uint8Array>() };
        if (change.clear) copy.users.clear();
        for (const id of change.deletes) copy.users.delete(id);
        for (const [id, bytes] of change.upserts) copy.users.set(id, bytes);
        copy.cursor = change.cursor;
        this.copies.set(key, copy);
      },
      close: () => {
        if (closed) return;
        closed = true;
        this.openSessions--;
      }
    };
  }

  async deleteServer(serverId: string): Promise<void> {
    for (const key of [...this.copies.keys()]) {
      if (key.startsWith(`${serverId}/`)) this.copies.delete(key);
    }
  }

  storedLogins(serverId: string, viewerId: string): string[] {
    const copy = this.copies.get(MemoryUserDirectoryStorage.key(serverId, viewerId));
    return [...(copy?.users.values() ?? [])]
      .map((bytes) => DirectoryMember.fromBinary(bytes).user?.login ?? '')
      .sort();
  }
}

describe('ServerStateStore user directory sync', () => {
  /** One part of a sync with the given live users. */
  function syncPage(
    users: User[],
    options: {
      next: string;
      hasMore?: boolean;
      reset?: boolean;
      deleted?: string[];
      totalCount?: number;
    }
  ) {
    return {
      update: new RealtimeResourceUpdate({
        resource: {
          case: 'users' as const,
          value: { users: users.map((user) => new DirectoryMember({ user })) }
        },
        replace: false
      }),
      deletedUserIds: options.deleted ?? [],
      nextCursor: options.next,
      hasMore: options.hasMore ?? false,
      reset: options.reset ?? false,
      totalCount: options.totalCount ?? users.length
    };
  }

  /** The viewer is U1: the store needs a viewer to choose a device copy. */
  function syncStore(storage?: MemoryUserDirectoryStorage, onDemand = false) {
    const store = makeStore(
      new FakeServerConnection([]),
      registered,
      connectUnavailable(),
      undefined,
      {
        loadUserDirectory: true,
        ...(onDemand ? { loading: 'on-demand' as const } : {}),
        userDirectoryStorage: storage ?? null
      }
    );
    store.realtimeProjectionHandler(
      new RealtimeProjectionUpdate({
        resource: new RealtimeResourceUpdate({
          resource: {
            case: 'viewer',
            value: new GetViewerResponse({
              user: new ViewerUser({ profile: new User({ id: 'U1', login: 'alice' }) })
            })
          }
        })
      })
    );
    return store;
  }

  /** The server answers reads by ID for each requested user. */
  function answerUserReads() {
    apiMocks.readRealtimeUsers.mockImplementation(async (ids) => [
      new RealtimeResourceUpdate({
        resource: {
          case: 'users',
          value: {
            users: [...ids].map((id) => new DirectoryMember({ user: new User({ id, login: id }) }))
          }
        },
        replace: false
      })
    ]);
  }

  it('lists every user with an empty cursor and follows the cursors of the pages', async () => {
    const store = syncStore();
    answerUserReads();
    apiMocks.readUserSyncPage
      .mockReset()
      .mockResolvedValueOnce(
        syncPage([new User({ id: 'U1', login: 'alice' })], { next: 'c1', hasMore: true })
      )
      .mockResolvedValueOnce(syncPage([new User({ id: 'U2', login: 'bob' })], { next: 'c2' }));

    await store.completeRealtimeCatchUp('cursor');
    await vi.waitFor(() => expect(store.userDirectory.status).toBe('complete'));

    expect(apiMocks.readUserSyncPage.mock.calls.map(([cursor, limit]) => [cursor, limit])).toEqual([
      ['', 500],
      ['c1', 500]
    ]);
    expect(apiMocks.readUserDirectoryPage).not.toHaveBeenCalled();
    expect(store.projection.users.get('U2')?.user?.login).toBe('bob');
  });

  it('loads a directory of any size with the sync read', async () => {
    const store = syncStore();
    answerUserReads();
    apiMocks.readUserSyncPage
      .mockReset()
      .mockResolvedValueOnce(
        syncPage([new User({ id: 'U2', login: 'bob' })], { next: 'c1', totalCount: 100_000 })
      );

    await store.completeRealtimeCatchUp('cursor');
    await vi.waitFor(() => expect(store.userDirectory.status).toBe('complete'));

    expect(store.projection.users.get('U2')?.user?.login).toBe('bob');
  });

  it('asks only for changes after a snapshot that keeps the view, and applies deletions', async () => {
    const store = syncStore();
    answerUserReads();
    apiMocks.readUserSyncPage
      .mockReset()
      .mockResolvedValueOnce(
        syncPage(
          [
            new User({ id: 'U1', login: 'alice' }),
            new User({ id: 'U2', login: 'bob' }),
            new User({ id: 'U3', login: 'carol' })
          ],
          { next: 'c1' }
        )
      );
    await store.completeRealtimeCatchUp('cursor');
    await vi.waitFor(() => expect(store.userDirectory.status).toBe('complete'));

    store.realtimeProjectionHandler(
      new RealtimeProjectionUpdate({ reset: true, retainView: true })
    );
    apiMocks.readRealtimeUsers.mockClear();
    apiMocks.readUserSyncPage.mockResolvedValueOnce(
      syncPage([new User({ id: 'U2', login: 'bob', displayName: 'Bob Renamed' })], {
        next: 'c2',
        deleted: ['U3'],
        totalCount: 2
      })
    );
    await store.completeRealtimeCatchUp('cursor-2');
    await vi.waitFor(() => expect(store.userDirectory.status).toBe('complete'));
    await flushPromises(20);

    expect(apiMocks.readUserSyncPage.mock.calls.at(-1)?.[0]).toBe('c1');
    expect(store.projection.users.get('U2')?.user?.displayName).toBe('Bob Renamed');
    expect(store.projection.users.has('U3')).toBe(false);
    expect(store.projection.users.isDeleted('U3')).toBe(true);
    expect(eventMocks.userDeleted).toHaveBeenCalledWith('U3');
    // A sync of changes names the deleted accounts: no read by ID checks the others.
    const requested = apiMocks.readRealtimeUsers.mock.calls.flatMap(([ids]) => [...ids]);
    expect(requested).not.toContain('U2');
    expect(requested).not.toContain('U3');
  });

  it('checks the users that a reset listing does not return', async () => {
    const store = syncStore();
    answerUserReads();
    apiMocks.readUserSyncPage.mockReset().mockResolvedValueOnce(
      syncPage(
        [new User({ id: 'U1', login: 'alice' }), new User({ id: 'U-gone', login: 'gone' })],
        {
          next: 'c1'
        }
      )
    );
    await store.completeRealtimeCatchUp('cursor');
    await vi.waitFor(() => expect(store.userDirectory.status).toBe('complete'));

    store.realtimeProjectionHandler(
      new RealtimeProjectionUpdate({ reset: true, retainView: true })
    );
    // The server does not accept the cursor and lists every user.
    apiMocks.readUserSyncPage.mockResolvedValueOnce(
      syncPage([new User({ id: 'U1', login: 'alice' })], { next: 'c2', reset: true })
    );
    apiMocks.readRealtimeUsers.mockImplementation(async (ids) => [
      new RealtimeResourceUpdate({
        resource: {
          case: 'users',
          value: {
            users: [...ids]
              .filter((id) => id !== 'U-gone')
              .map((id) => new DirectoryMember({ user: new User({ id, login: id }) }))
          }
        },
        replace: false
      })
    ]);
    await store.completeRealtimeCatchUp('cursor-2');
    await vi.waitFor(() => expect(store.projection.users.has('U-gone')).toBe(false));
    expect(store.projection.users.has('U1')).toBe(true);
  });

  it('forgets the cursor when the users are cleared', async () => {
    const store = syncStore();
    answerUserReads();
    apiMocks.readUserSyncPage
      .mockReset()
      .mockResolvedValue(syncPage([new User({ id: 'U1', login: 'alice' })], { next: 'c1' }));
    await store.completeRealtimeCatchUp('cursor');
    await vi.waitFor(() => expect(store.userDirectory.status).toBe('complete'));

    store.realtimeProjectionHandler(new RealtimeProjectionUpdate({ reset: true }));
    await store.completeRealtimeCatchUp('cursor-2');
    await vi.waitFor(() => expect(store.userDirectory.status).toBe('complete'));

    expect(apiMocks.readUserSyncPage.mock.calls.map(([cursor]) => cursor)).toEqual(['', '']);
  });

  it('uses offset pages on a server without the sync read and does not ask again', async () => {
    const store = syncStore();
    answerUserReads();
    apiMocks.readUserDirectoryPage.mockResolvedValue({
      update: new RealtimeResourceUpdate({
        resource: {
          case: 'users',
          value: { users: [new DirectoryMember({ user: new User({ id: 'U1', login: 'alice' }) })] }
        },
        replace: false
      }),
      count: 1,
      totalCount: 1,
      hasMore: false
    });

    await store.completeRealtimeCatchUp('cursor');
    await vi.waitFor(() => expect(store.userDirectory.status).toBe('complete'));
    store.realtimeProjectionHandler(new RealtimeProjectionUpdate({ reset: true }));
    await store.completeRealtimeCatchUp('cursor-2');
    await vi.waitFor(() => expect(store.userDirectory.status).toBe('complete'));

    expect(apiMocks.readUserSyncPage).toHaveBeenCalledOnce();
    expect(apiMocks.readUserDirectoryPage).toHaveBeenCalledTimes(2);
  });

  it('reports a failed sync and keeps the cursor for the next load', async () => {
    const store = syncStore();
    answerUserReads();
    apiMocks.readUserSyncPage
      .mockReset()
      .mockResolvedValueOnce(syncPage([new User({ id: 'U1', login: 'alice' })], { next: 'c1' }));
    await store.completeRealtimeCatchUp('cursor');
    await vi.waitFor(() => expect(store.userDirectory.status).toBe('complete'));

    store.realtimeProjectionHandler(
      new RealtimeProjectionUpdate({ reset: true, retainView: true })
    );
    const errorLog = vi.spyOn(console, 'error').mockImplementation(() => {});
    try {
      apiMocks.readUserSyncPage.mockRejectedValueOnce(
        new ConnectError('offline', Code.Unavailable)
      );
      await store.completeRealtimeCatchUp('cursor-2');
      await vi.waitFor(() => expect(store.userDirectory.status).toBe('failed'));

      apiMocks.readUserSyncPage.mockResolvedValueOnce(syncPage([], { next: 'c2' }));
      await store.completeRealtimeCatchUp('cursor-3');
      await vi.waitFor(() => expect(store.userDirectory.status).toBe('complete'));
      expect(apiMocks.readUserSyncPage.mock.calls.map(([cursor]) => cursor)).toEqual([
        '',
        'c1',
        'c1'
      ]);
    } finally {
      errorLog.mockRestore();
    }
  });

  async function connectedDirectory(onDemand = true) {
    const store = syncStore(undefined, onDemand);
    answerUserReads();
    const rows = ['U1', 'U2', 'U3', 'U4'].map((id) => new User({ id, login: id }));
    apiMocks.readUserSyncPage.mockResolvedValue(syncPage(rows, { next: 'c1' }));
    apiMocks.readPresences.mockResolvedValue([['U2', PresenceStatus.ONLINE]]);
    await store.completeRealtimeCatchUp('first');
    store.realtimeSync.markCaughtUp('first');
    await vi.waitFor(() => expect(store.userDirectory.status).toBe('complete'));
    apiMocks.readPresences.mockClear();
    apiMocks.readRealtimeUsers.mockClear();
    return store;
  }

  it.each([false, true])(
    'resumes with one presence read and no cached profile reads (on demand %s)',
    async (onDemand) => {
      const store = await connectedDirectory(onDemand);
      const read = deferred<Array<[string, PresenceStatus]>>();
      apiMocks.readPresences.mockReturnValueOnce(read.promise);
      const resumed = store.completeRealtimeCatchUp('resume');
      expect(apiMocks.readPresences).toHaveBeenCalledOnce();
      store.realtimeProjectionHandler(presenceChanged('U3', PresenceStatus.AWAY));
      read.resolve([
        ['U3', PresenceStatus.ONLINE],
        ['U4', PresenceStatus.ONLINE]
      ]);
      await resumed;
      expect(store.presence.get('U2')).toBe(PresenceStatus.OFFLINE);
      expect(store.presence.get('U3')).toBe(PresenceStatus.AWAY);
      expect(store.presence.get('U4')).toBe(PresenceStatus.ONLINE);
      expect(apiMocks.readPresences).toHaveBeenCalledOnce();
      expect(apiMocks.readRealtimeUsers).not.toHaveBeenCalled();
      expect(apiMocks.readUserSyncPage).toHaveBeenCalledOnce();
    }
  );

  it('reads only missing members when presence is complete', async () => {
    const store = await connectedDirectory();
    apiMocks.readRealtimeRooms.mockResolvedValue([
      roomResource([
        new RoomWithViewerState({
          room: { id: 'A', name: 'room' },
          viewerState: { isMember: true }
        })
      ])
    ]);
    apiMocks.listRoomMembers.mockResolvedValue({
      members: [],
      memberIds: ['U1', 'U2'],
      totalCount: 2,
      hasMore: false
    });
    store.loadRoomMembers('A');
    await store.waitForRealtimeReconciliation();
    const members = store.rooms.members('A');
    await vi.waitFor(() => expect(members.members).toHaveLength(2));
    store.projection.users.invalidate('U2');
    apiMocks.readRealtimeUsers.mockClear();
    await store.completeRealtimeCatchUp('resume');
    expect(apiMocks.readRealtimeUsers).toHaveBeenCalledExactlyOnceWith(new Set(['U2']), 'resume');
    expect(members.members).toHaveLength(2);
  });

  it('matches a fresh directory after replaying creation, rename, deactivation and deletion', async () => {
    const store = await connectedDirectory();
    const fresh = [
      new User({ id: 'U1', login: 'U1' }),
      new User({ id: 'U2', login: 'renamed' }),
      new User({ id: 'U3', login: 'U3', deactivated: true }),
      new User({ id: 'U5', login: 'new' })
    ];
    apiMocks.readRealtimeUsers.mockImplementation(async (ids) => {
      const requested = new Set(ids);
      return [
        syncPage(
          fresh.filter((user) => requested.has(user.id)),
          { next: 'unused' }
        ).update
      ];
    });
    for (const event of [
      { case: 'userAccountCreated', value: { userId: 'U5' } },
      { case: 'userProfileChanged', value: { userId: 'U2' } },
      { case: 'userAccountDeactivationChanged', value: { userId: 'U3', deactivated: true } }
    ] as const) {
      store.realtimeProjectionHandler(
        new RealtimeProjectionUpdate({ cursor: event.case, event: new RealtimeEvent({ event }) })
      );
    }
    store.realtimeProjectionHandler(userDeleted('U4'));
    await store.waitForRealtimeReconciliation();
    apiMocks.readPresences.mockResolvedValue([['U4', PresenceStatus.ONLINE]]);
    await store.completeRealtimeCatchUp('resume');
    const users = store.projection.users;
    expect(
      [...users.keys()]
        .sort()
        .map((id) => [id, users.get(id)?.user?.login, users.isDeactivated(id)])
    ).toEqual(fresh.map((user) => [user.id, user.login, user.deactivated]));
    expect(store.presence.get('U4')).toBe(PresenceStatus.OFFLINE);
    expect(apiMocks.readRealtimeUsers.mock.calls.flatMap(([ids]) => [...ids]).sort()).toEqual([
      'U2',
      'U5'
    ]);
  });

  it.each([Code.Unimplemented, Code.Unavailable])(
    'falls back to profile rows on presence error %s',
    async (code) => {
      const store = await connectedDirectory();
      const log = vi.spyOn(console, 'error').mockImplementation(() => {});
      try {
        apiMocks.readPresences.mockRejectedValueOnce(new ConnectError('failed', code));
        await store.completeRealtimeCatchUp('resume');
        expect(apiMocks.readRealtimeUsers).toHaveBeenCalledExactlyOnceWith(
          new Set(['U1']),
          'resume'
        );
        await store.completeRealtimeCatchUp('again');
        expect(apiMocks.readPresences).toHaveBeenCalledTimes(code === Code.Unimplemented ? 1 : 2);
        expect(apiMocks.readRealtimeUsers).toHaveBeenCalledTimes(
          code === Code.Unimplemented ? 2 : 1
        );
      } finally {
        log.mockRestore();
      }
    }
  );

  it('rejects a failed fallback and keeps the previous cursor', async () => {
    const store = await connectedDirectory();
    apiMocks.readPresences.mockRejectedValueOnce(
      new ConnectError('unsupported', Code.Unimplemented)
    );
    apiMocks.readRealtimeUsers.mockRejectedValueOnce(new Error('profiles failed'));
    await expect(store.completeRealtimeCatchUp('resume')).rejects.toThrow('profiles failed');
    expect(store.realtimeSync.resumeCursor).toBe('first');
  });

  it('keeps a background presence read when the next transport does not replace it', async () => {
    const store = syncStore();
    answerUserReads();
    apiMocks.readUserSyncPage.mockResolvedValue(syncPage([], { next: 'c1' }));
    const read = deferred<Array<[string, PresenceStatus]>>();
    apiMocks.readPresences.mockReturnValueOnce(read.promise);
    await store.completeRealtimeCatchUp('first');
    store.realtimeSync.markCaughtUp('first');
    store.realtimeSync.beginCatchUp();
    read.resolve([['U2', PresenceStatus.ONLINE]]);
    await vi.waitFor(() => expect(store.presence.get('U2')).toBe(PresenceStatus.ONLINE));
  });

  it('does not start fallback reads on a replaced transport', async () => {
    const store = await connectedDirectory();
    const read = deferred<Array<[string, PresenceStatus]>>();
    apiMocks.readPresences.mockReturnValueOnce(read.promise);
    const resumed = store.completeRealtimeCatchUp('resume');
    await flushPromises(20);
    store.realtimeSync.beginCatchUp();
    read.resolve([]);
    await expect(resumed).rejects.toThrow();
    expect(apiMocks.readRealtimeUsers).not.toHaveBeenCalled();
    expect(store.presence.get('U2')).toBe(PresenceStatus.ONLINE);
  });

  it('reads presence at each full catch-up and treats users that are not listed as offline', async () => {
    const store = syncStore();
    answerUserReads();
    apiMocks.readUserSyncPage.mockReset().mockResolvedValue(
      syncPage([new User({ id: 'U1', login: 'alice' }), new User({ id: 'U2', login: 'bob' })], {
        next: 'c1'
      })
    );
    apiMocks.readPresences.mockReset().mockResolvedValue([['U2', PresenceStatus.AWAY]]);
    store.realtimeProjectionHandler(presenceChanged('U3', PresenceStatus.ONLINE));

    await store.completeRealtimeCatchUp('cursor');
    await vi.waitFor(() => expect(store.presence.complete).toBe(true));

    expect(store.presence.get('U2')).toBe(PresenceStatus.AWAY);
    expect(store.presence.get('U3')).toBe(PresenceStatus.OFFLINE);
    expect(store.presence.get('U-unknown')).toBe(PresenceStatus.OFFLINE);

    await store.completeRealtimeCatchUp('cursor-2');
    await vi.waitFor(() => expect(apiMocks.readPresences).toHaveBeenCalledTimes(2));
  });

  it('keeps a presence change that arrives during the presence read', async () => {
    const store = syncStore();
    answerUserReads();
    apiMocks.readUserSyncPage.mockReset().mockResolvedValue(syncPage([], { next: 'c1' }));
    const read = deferred<Array<[string, PresenceStatus]>>();
    apiMocks.readPresences.mockReset().mockReturnValue(read.promise);

    await store.completeRealtimeCatchUp('cursor');
    store.realtimeProjectionHandler(presenceChanged('U2', PresenceStatus.DO_NOT_DISTURB));
    store.realtimeProjectionHandler(presenceChanged('U3', PresenceStatus.ONLINE));
    read.resolve([['U2', PresenceStatus.ONLINE]]);
    await vi.waitFor(() => expect(store.presence.complete).toBe(true));

    expect(store.presence.get('U2')).toBe(PresenceStatus.DO_NOT_DISTURB);
    expect(store.presence.get('U3')).toBe(PresenceStatus.ONLINE);
  });

  it('ignores a presence read that ends after a newer one', async () => {
    const store = syncStore();
    answerUserReads();
    apiMocks.readUserSyncPage.mockReset().mockResolvedValue(syncPage([], { next: 'c1' }));
    const older = deferred<Array<[string, PresenceStatus]>>();
    const newer = deferred<Array<[string, PresenceStatus]>>();
    apiMocks.readPresences
      .mockReset()
      .mockReturnValueOnce(older.promise)
      .mockReturnValueOnce(newer.promise);

    await store.completeRealtimeCatchUp('cursor');
    await store.completeRealtimeCatchUp('cursor-2');
    // U2 went offline between the two reads.
    newer.resolve([]);
    await vi.waitFor(() => expect(store.presence.complete).toBe(true));
    older.resolve([['U2', PresenceStatus.ONLINE]]);
    await older.promise;
    await Promise.resolve();

    expect(store.presence.get('U2')).toBe(PresenceStatus.OFFLINE);
  });

  it('does not read presence for the poll of an inactive server or without the option', async () => {
    const polled = syncStore();
    await polled.completeRealtimeCatchUp('cursor', undefined, true);
    const plain = makeStore(new FakeServerConnection([]));
    await plain.completeRealtimeCatchUp('cursor');
    await flushPromises(20);

    expect(apiMocks.readPresences).not.toHaveBeenCalled();
  });

  it('stores a listing and later changes, and restores the copy in a new store', async () => {
    const storage = new MemoryUserDirectoryStorage();
    const first = syncStore(storage);
    answerUserReads();
    apiMocks.readUserSyncPage
      .mockReset()
      .mockResolvedValueOnce(
        syncPage(
          [
            new User({ id: 'U1', login: 'alice', presenceStatus: PresenceStatus.ONLINE }),
            new User({ id: 'U2', login: 'bob', presenceStatus: PresenceStatus.AWAY })
          ],
          { next: 'c1', hasMore: true }
        )
      )
      .mockResolvedValueOnce(
        syncPage([new User({ id: 'U3', login: 'carol' }), new User({ id: 'U4', login: 'dave' })], {
          next: 'c2'
        })
      );
    await first.completeRealtimeCatchUp('cursor');
    await vi.waitFor(() => expect(first.userDirectory.status).toBe('complete'));
    await vi.waitFor(() => expect(storage.openSessions).toBe(0));

    expect(storage.storedLogins('store-event-test', 'U1')).toEqual([
      'alice',
      'bob',
      'carol',
      'dave'
    ]);
    expect(storage.copies.get('store-event-test/U1')?.cursor).toBe('c2');
    const storedBob = DirectoryMember.fromBinary(
      storage.copies.get('store-event-test/U1')!.users.get('U2')!
    );
    expect(storedBob.user?.presenceStatus).toBe(PresenceStatus.UNSPECIFIED);

    // A new store, as after a page load: it has no users and no cursor in memory.
    first.dispose();
    resetUserStoresForTests();
    const second = syncStore(storage);
    apiMocks.readUserSyncPage.mockResolvedValueOnce(
      syncPage([new User({ id: 'U2', login: 'bob', displayName: 'Bob Renamed' })], {
        next: 'c3',
        deleted: ['U3']
      })
    );
    await second.completeRealtimeCatchUp('cursor');
    await vi.waitFor(() => expect(second.userDirectory.status).toBe('complete'));
    await vi.waitFor(() => expect(storage.openSessions).toBe(0));

    expect(apiMocks.readUserSyncPage.mock.calls.at(-1)?.[0]).toBe('c2');
    // U4 did not change: only the device copy supplies it.
    expect(second.projection.users.get('U4')?.user?.login).toBe('dave');
    expect(second.projection.users.get('U2')?.user?.displayName).toBe('Bob Renamed');
    expect(second.projection.users.has('U3')).toBe(false);
    expect(storage.storedLogins('store-event-test', 'U1')).toEqual(['alice', 'bob', 'dave']);
    expect(storage.copies.get('store-event-test/U1')?.cursor).toBe('c3');
  });

  it('replaces the copy when the server does not accept its cursor', async () => {
    const storage = new MemoryUserDirectoryStorage();
    storage.copies.set('store-event-test/U1', {
      cursor: 'old',
      users: new Map([
        [
          'U-gone',
          new DirectoryMember({ user: new User({ id: 'U-gone', login: 'gone' }) }).toBinary()
        ]
      ])
    });
    const store = syncStore(storage);
    apiMocks.readRealtimeUsers.mockImplementation(async (ids) => [
      new RealtimeResourceUpdate({
        resource: {
          case: 'users',
          value: {
            users: [...ids]
              .filter((id) => id !== 'U-gone')
              .map((id) => new DirectoryMember({ user: new User({ id, login: id }) }))
          }
        },
        replace: false
      })
    ]);
    apiMocks.readUserSyncPage
      .mockReset()
      .mockResolvedValueOnce(
        syncPage([new User({ id: 'U1', login: 'alice' })], { next: 'new', reset: true })
      );

    await store.completeRealtimeCatchUp('cursor');
    await vi.waitFor(() => expect(store.userDirectory.status).toBe('complete'));
    await vi.waitFor(() => expect(storage.openSessions).toBe(0));

    expect(apiMocks.readUserSyncPage.mock.calls[0]?.[0]).toBe('old');
    expect(storage.storedLogins('store-event-test', 'U1')).toEqual(['alice']);
    expect(storage.copies.get('store-event-test/U1')?.cursor).toBe('new');
    // The restored user that the listing did not return is checked and removed.
    await vi.waitFor(() => expect(store.projection.users.has('U-gone')).toBe(false));
  });

  it('keeps the earlier copy when a complete listing does not end', async () => {
    const storage = new MemoryUserDirectoryStorage();
    storage.copies.set('store-event-test/U1', {
      cursor: 'old',
      users: new Map([
        ['U2', new DirectoryMember({ user: new User({ id: 'U2', login: 'bob' }) }).toBinary()]
      ])
    });
    const store = syncStore(storage);
    answerUserReads();
    // The server does not accept the cursor and lists every user. The tab
    // loses the second part of the listing.
    apiMocks.readUserSyncPage
      .mockReset()
      .mockResolvedValueOnce(
        syncPage([new User({ id: 'U1', login: 'alice' })], {
          next: 'part',
          hasMore: true,
          reset: true
        })
      )
      .mockRejectedValueOnce(new Error('offline'));

    await store.completeRealtimeCatchUp('cursor');
    await vi.waitFor(() => expect(store.userDirectory.status).toBe('failed'));
    await vi.waitFor(() => expect(storage.openSessions).toBe(0));

    // The cursor of a part of a listing is never stored with a part of the users.
    expect(storage.copies.get('store-event-test/U1')?.cursor).toBe('old');
    expect(storage.storedLogins('store-event-test', 'U1')).toEqual(['bob']);
  });

  it('does not let a stored user replace a profile that memory already has', async () => {
    const storage = new MemoryUserDirectoryStorage();
    storage.copies.set('store-event-test/U1', {
      cursor: 'c1',
      users: new Map([
        [
          'U2',
          new DirectoryMember({
            user: new User({ id: 'U2', login: 'bob', displayName: 'Stored Name' })
          }).toBinary()
        ]
      ])
    });
    const store = syncStore(storage);
    const current = new User({ id: 'U2', login: 'bob', displayName: 'Current Name' });
    apiMocks.readRealtimeUsers.mockImplementation(async (ids) => [
      new RealtimeResourceUpdate({
        resource: {
          case: 'users',
          value: {
            users: [...ids].map(
              (id) =>
                new DirectoryMember({ user: id === 'U2' ? current : new User({ id, login: id }) })
            )
          }
        },
        replace: false
      })
    ]);
    store.realtimeProjectionHandler(usersResource([current], false));
    apiMocks.readUserSyncPage.mockReset().mockResolvedValueOnce(syncPage([], { next: 'c2' }));

    await store.completeRealtimeCatchUp('cursor');
    await vi.waitFor(() => expect(store.userDirectory.status).toBe('complete'));

    expect(store.projection.users.get('U2')?.user?.displayName).toBe('Current Name');
  });

  it('continues in memory when the device copy cannot be written', async () => {
    const storage = new MemoryUserDirectoryStorage();
    storage.failWrites = true;
    const store = syncStore(storage);
    answerUserReads();
    apiMocks.readUserSyncPage
      .mockReset()
      .mockResolvedValueOnce(syncPage([new User({ id: 'U2', login: 'bob' })], { next: 'c1' }));
    const errorLog = vi.spyOn(console, 'error').mockImplementation(() => {});
    try {
      await store.completeRealtimeCatchUp('cursor');
      await vi.waitFor(() => expect(store.userDirectory.status).toBe('complete'));
      await vi.waitFor(() => expect(storage.openSessions).toBe(0));
    } finally {
      errorLog.mockRestore();
    }

    expect(store.projection.users.has('U2')).toBe(true);
    expect(storage.copies.size).toBe(0);
  });

  it('drops the queued writes of a load that a session end stops', async () => {
    const storage = new MemoryUserDirectoryStorage();
    const gate = deferred<void>();
    storage.writeGate = gate.promise;
    const store = syncStore(storage);
    answerUserReads();
    const second = deferred<ReturnType<typeof syncPage>>();
    apiMocks.readUserSyncPage
      .mockReset()
      .mockResolvedValueOnce(
        syncPage([new User({ id: 'U2', login: 'bob' })], { next: 'c1', hasMore: true })
      )
      .mockResolvedValueOnce(
        syncPage([new User({ id: 'U3', login: 'carol' })], { next: 'c2', hasMore: true })
      )
      .mockReturnValueOnce(second.promise);

    await store.completeRealtimeCatchUp('cursor');
    // Two pages are published: the first write waits at the gate, the second is queued.
    await vi.waitFor(() => expect(apiMocks.readUserSyncPage).toHaveBeenCalledTimes(3));

    store.endSession();
    await storage.deleteServer('store-event-test');
    gate.resolve();
    await vi.waitFor(() => expect(storage.openSessions).toBe(0));

    // The write in progress finished before the deletion took effect in a
    // real storage. The queued write did not run.
    expect(storage.storedLogins('store-event-test', 'U1')).not.toContain('carol');
    expect(store.userDirectory.status).toBe('idle');
  });

  it('releases the device copy when a reset stops the load', async () => {
    const storage = new MemoryUserDirectoryStorage();
    const store = syncStore(storage);
    const page = deferred<ReturnType<typeof syncPage>>();
    apiMocks.readUserSyncPage.mockReset().mockReturnValueOnce(page.promise);

    await store.completeRealtimeCatchUp('cursor');
    await vi.waitFor(() => expect(storage.openSessions).toBe(1));
    store.realtimeProjectionHandler(new RealtimeProjectionUpdate({ reset: true }));
    await vi.waitFor(() => expect(storage.openSessions).toBe(0));

    page.resolve(syncPage([new User({ id: 'U-late', login: 'late' })], { next: 'c1' }));
    await flushPromises(20);
    expect(store.projection.users.has('U-late')).toBe(false);
    expect(storage.copies.size).toBe(0);
  });
});

describe('ServerStateStore user directory load', () => {
  /** One directory page with the given users. */
  function directoryPage(users: User[], totalCount: number, hasMore: boolean) {
    return {
      update: new RealtimeResourceUpdate({
        resource: {
          case: 'users' as const,
          value: { users: users.map((user) => new DirectoryMember({ user })) }
        },
        replace: false
      }),
      count: users.length,
      totalCount,
      hasMore
    };
  }

  function directoryStore() {
    return makeStore(new FakeServerConnection([]), registered, connectUnavailable(), undefined, {
      loadUserDirectory: true
    });
  }

  it('loads every page after a complete catch-up and keeps the presence of each user', async () => {
    const store = directoryStore();
    apiMocks.readUserDirectoryPage
      .mockResolvedValueOnce(
        directoryPage(
          [new User({ id: 'U1', login: 'alice', presenceStatus: PresenceStatus.ONLINE })],
          2,
          true
        )
      )
      .mockResolvedValueOnce(
        directoryPage(
          [new User({ id: 'U2', login: 'bob', presenceStatus: PresenceStatus.AWAY })],
          2,
          false
        )
      );

    await store.completeRealtimeCatchUp('cursor');
    await flushPromises(20);

    expect(
      apiMocks.readUserDirectoryPage.mock.calls.map(([offset, limit]) => [offset, limit])
    ).toEqual([
      [0, 500],
      [1, 500]
    ]);
    expect(store.userDirectory.status).toBe('complete');
    expect(store.projection.users.get('U1')?.user?.login).toBe('alice');
    expect(store.projection.users.get('U2')?.user?.login).toBe('bob');
    expect(store.presence.get('U2')).toBe(PresenceStatus.AWAY);
  });

  it('does not load the directory when the host did not enable it', async () => {
    const store = makeStore(new FakeServerConnection([]));

    await store.completeRealtimeCatchUp('cursor');
    await flushPromises(20);

    expect(apiMocks.readUserDirectoryPage).not.toHaveBeenCalled();
    expect(store.userDirectory.status).toBe('idle');
  });

  it('does not load the directory for the poll of an inactive server', async () => {
    const store = directoryStore();

    await store.completeRealtimeCatchUp('cursor', undefined, true);
    await flushPromises(20);

    expect(apiMocks.readUserDirectoryPage).not.toHaveBeenCalled();
  });

  it('does not read the directory again at a later catch-up without a reset', async () => {
    const store = directoryStore();
    apiMocks.readUserDirectoryPage.mockResolvedValue(
      directoryPage([new User({ id: 'U1', login: 'alice' })], 1, false)
    );

    await store.completeRealtimeCatchUp('cursor');
    await flushPromises(20);
    await store.completeRealtimeCatchUp('cursor-2');
    await flushPromises(20);

    expect(apiMocks.readUserDirectoryPage).toHaveBeenCalledOnce();
  });

  it('does not read the directory users again at a later catch-up', async () => {
    const store = directoryStore();
    apiMocks.readUserDirectoryPage.mockResolvedValue(
      directoryPage(
        [new User({ id: 'U1', login: 'alice' }), new User({ id: 'U-far', login: 'far' })],
        2,
        false
      )
    );
    await store.completeRealtimeCatchUp('cursor');
    await flushPromises(20);
    expect(store.userDirectory.status).toBe('complete');
    apiMocks.readRealtimeUsers.mockClear();

    await store.completeRealtimeCatchUp('cursor-2');

    const requested = apiMocks.readRealtimeUsers.mock.calls.flatMap(([ids]) => [...ids]);
    expect(requested).not.toContain('U-far');
    expect(store.projection.users.has('U-far')).toBe(true);
  });

  it('reads every known user again at a catch-up when no directory load completed', async () => {
    const store = makeStore(new FakeServerConnection([]));
    store.realtimeProjectionHandler(
      usersResource([new User({ id: 'U-met', login: 'met' })], false)
    );
    apiMocks.readRealtimeUsers.mockClear();

    await store.completeRealtimeCatchUp('cursor');

    const requested = apiMocks.readRealtimeUsers.mock.calls.flatMap(([ids]) => [...ids]);
    expect(requested).toContain('U-met');
  });

  it('removes a retained user that a reload and a read by ID no longer return', async () => {
    const store = directoryStore();
    apiMocks.readUserDirectoryPage.mockResolvedValue(
      directoryPage(
        [new User({ id: 'U1', login: 'alice' }), new User({ id: 'U-gone', login: 'gone' })],
        2,
        false
      )
    );
    await store.completeRealtimeCatchUp('cursor');
    await flushPromises(20);
    expect(store.projection.users.has('U-gone')).toBe(true);

    // A snapshot that keeps the view also keeps the known users.
    store.realtimeProjectionHandler(
      new RealtimeProjectionUpdate({ reset: true, retainView: true })
    );
    expect(store.projection.users.has('U-gone')).toBe(true);
    apiMocks.readUserDirectoryPage.mockResolvedValue(
      directoryPage([new User({ id: 'U1', login: 'alice' })], 1, false)
    );
    apiMocks.readRealtimeUsers.mockClear();
    // The server returns every requested user except the deleted one.
    apiMocks.readRealtimeUsers.mockImplementation(async (ids) => [
      new RealtimeResourceUpdate({
        resource: {
          case: 'users',
          value: {
            users: [...ids]
              .filter((id) => id !== 'U-gone')
              .map((id) => new DirectoryMember({ user: new User({ id, login: id }) }))
          }
        },
        replace: false
      })
    ]);

    await store.completeRealtimeCatchUp('cursor-2');
    await flushPromises(20);

    const requested = apiMocks.readRealtimeUsers.mock.calls.map(([ids]) => [...ids]);
    expect(requested).toContainEqual(['U-gone']);
    expect(store.projection.users.has('U-gone')).toBe(false);
    expect(store.projection.users.has('U1')).toBe(true);
    expect(eventMocks.userDeleted).toHaveBeenCalledWith('U-gone');
  });

  it('keeps a profile that changed while a directory page was in flight', async () => {
    const store = directoryStore();
    const page = deferred<ReturnType<typeof directoryPage>>();
    apiMocks.readUserDirectoryPage.mockReturnValueOnce(page.promise);
    await store.completeRealtimeCatchUp('cursor');
    // The page request starts after the sync read reported that it is absent.
    await vi.waitFor(() => expect(apiMocks.readUserDirectoryPage).toHaveBeenCalled());

    // A realtime refresh installs the new name before the page arrives.
    store.realtimeProjectionHandler(
      usersResource([new User({ id: 'U1', login: 'alice', displayName: 'New Name' })], false)
    );
    page.resolve(
      directoryPage(
        [
          new User({ id: 'U1', login: 'alice', displayName: 'Old Name' }),
          new User({ id: 'U2', login: 'bob', displayName: 'Bob' })
        ],
        2,
        false
      )
    );
    await flushPromises(20);

    expect(store.userDirectory.status).toBe('complete');
    expect(store.projection.users.get('U1')?.user?.displayName).toBe('New Name');
    expect(store.projection.users.get('U2')?.user?.displayName).toBe('Bob');
  });

  it('reads an unconfirmed user again at the next catch-up when the check failed', async () => {
    const store = directoryStore();
    apiMocks.readPresences.mockResolvedValue([]);
    apiMocks.readUserDirectoryPage.mockResolvedValue(
      directoryPage(
        [new User({ id: 'U1', login: 'alice' }), new User({ id: 'U-gone', login: 'gone' })],
        2,
        false
      )
    );
    await store.completeRealtimeCatchUp('cursor');
    await flushPromises(20);

    store.realtimeProjectionHandler(
      new RealtimeProjectionUpdate({ reset: true, retainView: true })
    );
    apiMocks.readUserDirectoryPage.mockResolvedValue(
      directoryPage([new User({ id: 'U1', login: 'alice' })], 1, false)
    );
    // The server returns every requested user except the deleted one, but the
    // check after the load fails.
    const answer = async (ids: Iterable<string>) => [
      new RealtimeResourceUpdate({
        resource: {
          case: 'users' as const,
          value: {
            users: [...ids]
              .filter((id) => id !== 'U-gone')
              .map((id) => new DirectoryMember({ user: new User({ id, login: id }) }))
          }
        },
        replace: false
      })
    ];
    const errorLog = vi.spyOn(console, 'error').mockImplementation(() => {});
    try {
      apiMocks.readRealtimeUsers.mockImplementation(async (ids) => {
        if ([...ids].includes('U-gone')) throw new Error('offline');
        return answer(ids);
      });
      await store.completeRealtimeCatchUp('cursor-2');
      await flushPromises(20);
      expect(store.userDirectory.status).toBe('complete');
      expect(store.projection.users.has('U-gone')).toBe(true);

      apiMocks.readRealtimeUsers.mockImplementation(answer);
      store.realtimeSync.markCaughtUp('cursor-2');
      await store.completeRealtimeCatchUp('cursor-3');
      await flushPromises(20);
      expect(store.projection.users.has('U-gone')).toBe(false);
      expect(store.projection.users.has('U1')).toBe(true);
    } finally {
      errorLog.mockRestore();
    }
  });

  it('keeps a profile that changed while the check after a load was in flight', async () => {
    const store = directoryStore();
    // The client knows U-moved before the load, and the load does not return it.
    store.realtimeProjectionHandler(
      usersResource([new User({ id: 'U-moved', login: 'moved', displayName: 'Old Name' })], false)
    );
    apiMocks.readUserDirectoryPage.mockResolvedValue(
      directoryPage([new User({ id: 'U1', login: 'alice' })], 1, false)
    );
    const check = deferred<RealtimeResourceUpdate[]>();
    apiMocks.readRealtimeUsers.mockImplementation((ids) =>
      [...ids].length === 1 && [...ids][0] === 'U-moved'
        ? check.promise
        : Promise.resolve([
            new RealtimeResourceUpdate({
              resource: {
                case: 'users',
                value: {
                  users: [...ids].map(
                    (id) => new DirectoryMember({ user: new User({ id, login: id }) })
                  )
                }
              },
              replace: false
            })
          ])
    );
    await store.completeRealtimeCatchUp('cursor');
    await flushPromises(20);
    expect(store.userDirectory.status).toBe('complete');

    store.realtimeProjectionHandler(
      usersResource([new User({ id: 'U-moved', login: 'moved', displayName: 'New Name' })], false)
    );
    check.resolve([
      new RealtimeResourceUpdate({
        resource: {
          case: 'users',
          value: {
            users: [
              new DirectoryMember({
                user: new User({ id: 'U-moved', login: 'moved', displayName: 'Old Name' })
              })
            ]
          }
        },
        replace: false
      })
    ]);
    await flushPromises(20);

    expect(store.projection.users.get('U-moved')?.user?.displayName).toBe('New Name');
  });

  it('loads a directory at the limit from a server without the sync read', async () => {
    const store = directoryStore();
    apiMocks.readUserDirectoryPage.mockResolvedValue(
      directoryPage([new User({ id: 'U1', login: 'alice' })], 20_000, false)
    );

    await store.completeRealtimeCatchUp('cursor');
    await flushPromises(20);

    expect(store.userDirectory.status).toBe('complete');
  });

  it('checks the retained users when the load after a retained view is skipped', async () => {
    const store = directoryStore();
    apiMocks.readUserDirectoryPage.mockResolvedValue(
      directoryPage(
        [new User({ id: 'U1', login: 'alice' }), new User({ id: 'U-gone', login: 'gone' })],
        2,
        false
      )
    );
    await store.completeRealtimeCatchUp('cursor');
    await flushPromises(20);

    // During the gap, the account is deleted and the directory grows above the limit.
    store.realtimeProjectionHandler(
      new RealtimeProjectionUpdate({ reset: true, retainView: true })
    );
    apiMocks.readUserDirectoryPage.mockResolvedValue(
      directoryPage([new User({ id: 'U1', login: 'alice' })], 20_001, true)
    );
    apiMocks.readRealtimeUsers.mockImplementation(async (ids) => [
      new RealtimeResourceUpdate({
        resource: {
          case: 'users',
          value: {
            users: [...ids]
              .filter((id) => id !== 'U-gone')
              .map((id) => new DirectoryMember({ user: new User({ id, login: id }) }))
          }
        },
        replace: false
      })
    ]);

    await store.completeRealtimeCatchUp('cursor-2');
    await flushPromises(20);

    expect(store.userDirectory.status).toBe('skipped');
    expect(store.projection.users.has('U-gone')).toBe(false);
    expect(store.projection.users.has('U1')).toBe(true);
  });

  it('drops a page that arrives after a reset and loads again at the next catch-up', async () => {
    const store = directoryStore();
    const stale = deferred<ReturnType<typeof directoryPage>>();
    apiMocks.readUserDirectoryPage.mockReturnValueOnce(stale.promise);

    await store.completeRealtimeCatchUp('cursor');
    expect(store.userDirectory.status).toBe('loading');

    store.realtimeProjectionHandler(new RealtimeProjectionUpdate({ reset: true }));
    expect(store.userDirectory.status).toBe('idle');
    stale.resolve(directoryPage([new User({ id: 'U-stale', login: 'stale' })], 1, false));
    await flushPromises(20);
    expect(store.projection.users.has('U-stale')).toBe(false);

    apiMocks.readUserDirectoryPage.mockResolvedValue(
      directoryPage([new User({ id: 'U1', login: 'alice' })], 1, false)
    );
    await store.completeRealtimeCatchUp('cursor-2');
    await flushPromises(20);
    expect(store.userDirectory.status).toBe('complete');
    expect(store.projection.users.has('U1')).toBe(true);
  });
});
