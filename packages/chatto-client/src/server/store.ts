/**
 * Bundles all server-scoped stores into a single class per server.
 * Created and managed by the ServerRegistry — do not instantiate directly.
 */

import { Demand, ProjectionDemand, type ResourceHandle } from './demand.js';
import { ReadStateStore, type ReadStateChange } from './readState.js';
import { TimelineSync, type LocalMessageMutation } from './timelineSync.js';
import { createMessageResourcesAPI } from '../api/messageResources.js';
import { createRoomTimelineAPI } from '../api/roomTimeline.js';
import { affectsViewerPermissions } from './permissionEvents.js';
import { Code, isConnectCode } from '../api/connect.js';
import { runResetHandlers } from './resetHandlers.js';
import {
  StoreEvents,
  type AuthorityChange,
  type ProjectionReset,
  type RoomAccessLoss
} from './storeEvents.js';
import { CurrentUserState, type CurrentUser } from '../auth/currentUser.js';
import { ServerInfoState } from './state.js';
import type { PublicServerInfo } from '../api/server.js';
import {
  NO_SERVER_PERMISSIONS,
  serverPermissionsFromViewer,
  type ServerPermissions
} from './permissions.js';
import {
  NOTIFICATION_LIVE_SAFETY_READ_MS,
  NOTIFICATION_RECENT_READ_MS,
  NotificationStore
} from './notifications.js';
import { ServerPresence } from './presence.js';
import { RoomListView } from './rooms.js';
import { createNotificationAPI } from '../api/notifications.js';
import { createRoleAPI } from '../api/roles.js';
import {
  createRealtimeResourceAPI,
  RealtimeResourceUpdate,
  type RealtimeResourceAPI,
  type RealtimeResourceFamily
} from '../api/realtimeResources.js';
import type { EventBusManager } from './realtimeTransport.js';
import { RealtimeProjectionUpdate, type ProjectionHandler } from '../realtime/eventBus.js';
import type { ServerConnection } from './serverConnection.js';
import type { ServerRegistration } from './catalog.js';
import type { ServerSession } from './sessions.js';
import { ReactiveMap, ReactiveSet, batch, computed, signal, untrack } from '../reactivity/index.js';
import { ServerProjectionStore } from './projection.js';
import { clearUserStores, getUserStore } from './users.js';
import {
  USER_DIRECTORY_LOAD_LIMIT,
  USER_DIRECTORY_PAGE_SIZE,
  UserDirectoryLoad,
  type UserDirectoryOutcome,
  type UserDirectoryPage
} from './userDirectory.js';
import type { RoomMember } from '../room/members.js';
import { RoomStores, type KeepRecent, type RoomStoreAccess } from './roomStores.js';
import { RoomWithViewerState } from '@chatto/api-types/api/v1/room_directory_pb';
import { GetViewerResponse } from '@chatto/api-types/api/v1/viewer_pb';
import type { RealtimeEvent } from '@chatto/api-types/realtime/v1/realtime_pb';
import { roomActivityAccess, RoomKind } from '../api/roomDirectory.js';
import { mapDirectoryMember } from '../api/memberDirectory.js';
import { DirectoryMember } from '@chatto/api-types/api/v1/member_directory_pb';
import { PresenceStatus } from '@chatto/api-types/api/v1/presence_pb';
import type {
  UserDirectorySession,
  UserDirectoryStorage,
  UserDirectoryWrite
} from '../storage/userDirectoryStorage.js';
import {
  createPrivilegedModeAPI,
  viewerAuthorizationFromAPI,
  viewerResponseToState,
  type PrivilegedModeAPI
} from '../api/viewer.js';
import { asRoleAssignment, type RoleAssignment } from '../api/roleAssignment.js';
import { directMessageParticipant } from './rooms.js';
import { mapNotificationOccurrencePage } from '../api/notifications.js';
import { RealtimeProjectionSyncState } from './realtimeSync.js';
import {
  PrivilegedModeState,
  PrivilegedPermissionPreview_Basis
} from '@chatto/api-types/api/v1/viewer_pb';
import { CustomEmojiStore } from './customEmojis.js';
import { MentionRolesStore } from './mentionRoles.js';
import { TimelineEventKind } from '../timeline/timelineEvents.js';

function viewerAuthorizationLost(
  previous: GetViewerResponse | null,
  current: GetViewerResponse
): boolean {
  if (!previous) return false;
  if (previous.user?.profile?.id !== current.user?.profile?.id) return true;

  const currentGrants = new Set([
    ...(current.capabilities?.grants ?? [])
      .filter((grant) => grant.granted)
      .map((grant) => `capability:${grant.capability}`),
    ...(current.viewerPermissions?.permissions ?? [])
      .filter((grant) => grant.granted)
      .map((grant) => `permission:${grant.permission}`)
  ]);
  return [
    ...(previous.capabilities?.grants ?? [])
      .filter((grant) => grant.granted)
      .map((grant) => `capability:${grant.capability}`),
    ...(previous.viewerPermissions?.permissions ?? [])
      .filter((grant) => grant.granted)
      .map((grant) => `permission:${grant.permission}`)
  ].some((grant) => !currentGrants.has(grant));
}

/** The parts of a client that a server store uses. */
export interface ServerStoreContext {
  /** The client's realtime transports. */
  readonly realtime: EventBusManager;
  /** The number of recently used rooms and threads to keep; see {@link KeepRecent}. */
  readonly keepRecent?: KeepRecent;
  /** When to load optional resources. Default: eager. */
  readonly loading?: 'eager' | 'on-demand';
  /** Whether the host needs the public feature catalog. Default: false. */
  readonly discoverFeatures?: boolean;
  /** Whether each live server loads its complete user directory. Default: false. */
  readonly loadUserDirectory?: boolean;
  /** Device storage for the user directory copy, or none for memory only. */
  readonly userDirectoryStorage?: UserDirectoryStorage | null;
}

export class ServerStateStore {
  readonly serverId: string;
  readonly currentUser: CurrentUserState;
  readonly serverInfo: ServerInfoState;
  /** The viewer's notification occurrences and the server's counts. */
  readonly notifications: NotificationStore;
  /** The rooms and room groups of the projection. */
  readonly roomList: RoomListView;
  /** Controls projection.activeCalls. */
  readonly activeCalls: ResourceHandle;
  /** Controls projection.serverState (message of the day and runtime settings). */
  readonly serverState: ResourceHandle;
  readonly #onDemand: boolean;
  readonly #directory: ProjectionDemand;
  readonly #calls: ProjectionDemand;
  readonly #runtime: ProjectionDemand;
  readonly #emojiDemand: Demand;
  readonly #requestedRooms = new Set<string>();
  readonly #failedRoomReads = new Set<string>();
  readonly #readingProfiles = new Set<string>();
  readonly customEmojis: CustomEmojiStore;
  readonly mentionRoles: MentionRolesStore;
  readonly projection: ServerProjectionStore;
  /** Readiness and opaque resume position for this retained projection. */
  readonly realtimeSync = new RealtimeProjectionSyncState();
  /**
   * The viewer's user ID for display and device-local keys: own-message
   * styling, "is this me" checks, and local storage names. Before the account
   * loads it falls back to the ID saved with this device's session. Never use
   * it to scope private data or requests; use {@link accountId} instead.
   */
  get viewerId(): string | null {
    return this.accountId ?? this.#getSession().userId ?? null;
  }

  /**
   * The account that `currentUser` accepted for this server, or null before it
   * loads. It stays set while the session reauthenticates. Use it to scope
   * private queries and requests, and to check that a response still belongs
   * to the same account. It never falls back to the saved session ID.
   */
  get accountId(): string | null {
    return this.currentUser.user?.id ?? null;
  }

  /**
   * The viewer of the realtime projection, or null until the projection is
   * readable. Compare it with projection rows, such as room members.
   */
  get projectionViewerId(): string | null {
    return this.roomList.viewerId;
  }

  /** Viewer display data; authentication must use currentUser.verifiedUserId instead. */
  get viewerUser(): CurrentUser | undefined {
    return (
      this.currentUser.user ??
      (this.projection.viewer ? viewerResponseToState(this.projection.viewer).user : undefined)
    );
  }
  #privacyCleanupFailed = false;
  /** Set by {@link dispose}; the store then reads no session. */
  #disposed = false;
  #invitationExpiryTimer: ReturnType<typeof setTimeout> | undefined;
  readonly #realtime: EventBusManager;
  #latestEventCursor: string | undefined;
  /** Minimum read boundary from the latest event or caught_up frame. */
  get latestEventCursor(): string | undefined {
    return this.#latestEventCursor;
  }

  /** Stable canonical reducer installed before a projection transport starts. */
  readonly realtimeProjectionHandler: ProjectionHandler = (update) => {
    if (update.reset) this.#latestEventCursor = undefined;
    if (update.event && update.cursor) {
      this.#latestEventCursor = update.cursor;
      this.customEmojis.observeCursor(update.cursor);
    }
    // Even if a server sends a snapshot, on-demand catch-up reads
    // authorized rows at its boundary, including the viewer's own roles.
    if (this.#onDemand && update.resource && update.resource.case !== 'server') return;
    const applied = this.ingestProjectionEvent(update);
    const event = update.event;
    if (event?.event.case === 'presenceChanged' && event.actorId) {
      this.presence.set(event.actorId, event.event.value.status);
    }
    if (applied) this.#events.update.emit(update);
  };

  readonly #events = new StoreEvents();
  /** Read actions for this viewer on this server. */
  readonly readState: ReadStateStore;

  /** Refresh host caches after a local read or a realtime read or follow change. */
  onReadStateChanged(listener: (change: ReadStateChange) => void): () => void {
    return this.#events.readStateChanged.subscribe(listener);
  }

  /**
   * Receive each realtime event and resource response after the store
   * applied it, in order. The store does not report a viewer response for an
   * account that it did not accept. Returns a function that removes the
   * listener.
   */
  onUpdate(listener: (update: RealtimeProjectionUpdate) => void): () => void {
    return this.#events.update.subscribe(listener);
  }

  /**
   * Receive each projection reset, after the store cleared its own state.
   * Clear copies of server data here; see {@link ProjectionReset}. A listener
   * that throws fails the private-data cleanup: the store then does not
   * report the projection as current until the next reset succeeds.
   */
  onReset(listener: (reset: ProjectionReset) => void): () => void {
    return this.#events.reset.subscribe(listener);
  }

  /**
   * Receive each loss of access to a room, after the store removed its own
   * copies. The store reports a loss again for each room update that still
   * denies access, so a listener must accept repeated calls.
   */
  onRoomAccessLost(listener: (loss: RoomAccessLoss) => void): () => void {
    return this.#events.roomAccessLost.subscribe(listener);
  }

  /**
   * Receive the room ID when the projection grants access to a room again,
   * also repeatedly while access continues.
   */
  onRoomAccessRestored(listener: (roomId: string) => void): () => void {
    return this.#events.roomAccessRestored.subscribe(listener);
  }

  /** Receive the ID of a deleted account; remove copies of its profile and messages. */
  onUserDeleted(listener: (userId: string) => void): () => void {
    return this.#events.userDeleted.subscribe(listener);
  }

  /** Receive changes of the viewer's server authority; see {@link AuthorityChange}. */
  onAuthorityChanged(listener: (change: AuthorityChange) => void): () => void {
    return this.#events.authorityChanged.subscribe(listener);
  }

  /**
   * Receive a change of the viewer's permissions, before the store reads its
   * resources again. Check copied data against the new permissions. The
   * store waits for a returned promise before it reports the projection as
   * current; a rejection makes the store read again later.
   */
  onPermissionsChanged(listener: () => void | Promise<unknown>): () => void {
    return this.#events.permissionsChanged.subscribe(listener);
  }

  /**
   * Receive the end of the viewer's session, for example because the server
   * rejected or revoked it. Remove all private data of the server. The store
   * stays until the session is renewed or the server is removed.
   */
  onSessionEnded(listener: () => void): () => void {
    return this.#events.sessionEnded.subscribe(listener);
  }

  /**
   * Report that the viewer's session ended; the registry calls it. Clears the
   * server's user profiles and the room member stores that resolve IDs through
   * them, and notifies {@link onSessionEnded} listeners.
   */
  endSession(): void {
    clearUserStores(this.serverId);
    this.forgetUserDirectory();
    // The reconnect after reauthentication can keep the view, so no projection
    // reset clears these stores. Cached member IDs whose profiles are gone
    // would otherwise hide every mention suggestion until a reload.
    for (const members of this.#rooms.all('members')) members.resetProjectionState();
    if (!this.#events.sessionEnded.emit().complete) this.#privacyCleanupFailed = true;
  }

  /** Receive the disposal of this store, before it clears its own state. */
  onDispose(listener: () => void): () => void {
    return this.#events.dispose.subscribe(listener);
  }

  /**
   * What the viewer may do on this server, derived from the viewer projection.
   * A projection for an account that `currentUser` did not accept grants
   * nothing, so the value stays unloaded until the accepted viewer arrives.
   */
  readonly #permissionsComputed = computed<ServerPermissions>(() => {
    const response = this.projection.viewer;
    const accountId = this.accountId;
    if (!response || !accountId || response.user?.profile?.id !== accountId) {
      return NO_SERVER_PERMISSIONS;
    }
    return serverPermissionsFromViewer(viewerResponseToState(response));
  });
  get permissions(): ServerPermissions {
    return this.#permissionsComputed.get();
  }

  readonly #privilegedPermissionPreview = computed(() => {
    const mode = this.projection.viewer?.privilegedMode;
    const preview = mode?.roleSelection?.permissionPreview;
    if (!this.permissions.loaded || !mode?.available || !preview) return undefined;
    const expectedBasis = mode.active
      ? PrivilegedPermissionPreview_Basis.NO_PROTECTED_ROLES_ACTIVE
      : PrivilegedPermissionPreview_Basis.ALL_PROTECTED_ROLES_ACTIVE;
    if (preview.basis !== expectedBasis) return undefined;
    return {
      active: mode.active,
      permissions: serverPermissionsFromViewer(
        viewerAuthorizationFromAPI(preview.grants, preview.viewerPermissions)
      )
    };
  });
  /** Server decisions for Settings discovery. The preview describes all protected roles while inactive, or ordinary access while active. */
  get privilegedPermissionPreview():
    { active: boolean; permissions: ServerPermissions } | undefined {
    return this.#privilegedPermissionPreview.get();
  }

  /**
   * Live reference to the registered server. Reads pick up `updateServer`
   * mutations (e.g. token refresh, name change) because the registry keeps
   * sessions in reactive state.
   */
  readonly #getSession: () => ServerSession;
  readonly #originServer: boolean;
  readonly #serverConnection: ServerConnection;
  /** Observed presence of this server's users. Every presence reader uses it. */
  readonly presence = new ServerPresence();
  /**
   * The load of the complete user directory into `projection.users`. It runs
   * only when the host enables `loadUserDirectory`, and only while this
   * server is live. Without it, `projection.users` has only the users that
   * other reads supplied.
   */
  readonly userDirectory: UserDirectoryLoad;
  readonly #loadUserDirectory: boolean;
  /**
   * Whether a completed directory load supplied the users in
   * `projection.users`. Then most of these users are not on screen, and a
   * catch-up does not read them again. False again when the users are cleared.
   */
  #directorySuppliedUsers = false;
  /** The users that were known when the current directory load started. */
  #knownBeforeDirectoryLoad = new Set<string>();
  /** The users that the current directory load returned. */
  readonly #directoryLoadUserIds = new Set<string>();
  /**
   * Known users that the last directory load did not return, and whose state
   * no read by ID confirmed yet. Each catch-up reads them until one succeeds.
   */
  readonly #unconfirmedDirectoryUserIds = new Set<string>();
  /**
   * The sync cursor that belongs to the users in memory, after a complete
   * directory sync. With it, the next load asks only for the users that
   * changed. It is null when the users are cleared, and on a server without
   * the sync read.
   */
  #userSyncCursor: string | null = null;
  /** The cursor of the last published page of the load in progress. */
  #pendingUserSyncCursor: string | null = null;
  /** The server has no sync read, so the load uses offset pages. */
  #userSyncUnsupported = false;
  /** The server has no presence read. */
  #presenceReadUnsupported = false;
  /**
   * Whether the load in progress lists every user. Such a load can find
   * deleted accounts only by what it does not return, so it needs the check
   * in {@link settleUserDirectoryLoad}. A load of changes names them.
   */
  #directoryLoadListsAllUsers = true;
  readonly #userDirectoryStorage: UserDirectoryStorage | null;
  /** Exclusive access to the device copy during the load that restored it. */
  #userDirectorySession: UserDirectorySession | null = null;
  /** The writes of the load in progress to the device copy, in page order. */
  #userDirectoryWrites: Promise<void> = Promise.resolve();
  /** Number of the newest complete presence read. See `refreshPresence`. */
  #presenceReadSerial = 0;
  /**
   * The users of a complete listing in progress, as the device copy stores
   * them. The load writes them in one change when the listing ends.
   */
  #userDirectoryListing: Map<string, Uint8Array> | null = null;
  /** Sessions with a failed write, or of a stopped load. They get no later write. */
  readonly #failedUserDirectorySessions = new WeakSet<UserDirectorySession>();
  readonly #rooms: RoomStores;
  /**
   * The room-scoped stores: timelines, file lists, pins, members, and room
   * search. Access changes and resets go through this store, which also
   * updates the other owners of room data.
   */
  get rooms(): RoomStoreAccess {
    return this.#rooms;
  }
  /** The server's connection: endpoints, authentication, and request APIs. */
  get connection(): ServerConnection {
    return this.#serverConnection;
  }

  readonly #privilegedModeAPI: PrivilegedModeAPI;
  /** Serialize mutation responses while allowing authorization recovery to overlap. */
  #privilegedModeChanges: Promise<void> = Promise.resolve();
  readonly #realtimeResources: RealtimeResourceAPI;
  #realtimeProjectionGeneration = 0;
  #realtimeSnapshotPending = false;
  // Only an authoritative empty result can survive a resume. A local leave
  // or an access cleanup can also empty the array, but replaces its identity.
  #confirmedEmptyCalls?: ServerProjectionStore['activeCalls'];
  #emptyCalls?: {
    livekitUrl?: string;
    memberRooms: Set<string>;
  };
  /** Catch-up reads can replace retained state while live hints arrive. */
  #catchUpResourceReads = 0;
  #permissionCheckGeneration = 0;
  /** Block edits while authoritative permission reads are pending; retain the visible view. */
  readonly #checkingPermissionsSignal = signal(false);
  get checkingPermissions() {
    return this.#checkingPermissionsSignal.get();
  }
  set checkingPermissions(value) {
    this.#checkingPermissionsSignal.set(value);
  }
  /** Deletions stay authoritative until the next exact snapshot resets this projection. */
  readonly #deletedRealtimeUserIds = new ReactiveSet<string>();
  readonly #resourceRefreshes = new ReactiveMap<RealtimeResourceFamily, Promise<boolean>>();
  readonly #pendingResourceRefreshes = new ReactiveMap<
    RealtimeResourceFamily,
    { minimumCursor?: string; generation: number; roomIds?: Set<string>; optional: boolean }
  >();
  #currentEventMinimumCursor: string | undefined;
  #userRefresh: Promise<void> | null = null;
  readonly #pendingUserRefreshIds = new ReactiveSet<string>();
  #pendingUserRefreshCursor: string | undefined;
  #pendingUserRefreshGeneration = 0;
  #reconciliationError: unknown = null;
  readonly #projectionReconciliations = new ReactiveSet<Promise<void>>();
  readonly #timelines: TimelineSync;

  constructor(
    registration: ServerRegistration,
    getSession: () => ServerSession,
    originServer: boolean,
    serverConnection: ServerConnection,
    context: ServerStoreContext,
    publicServerInfoLoader?: (baseUrl: string) => Promise<PublicServerInfo>,
    onAuthenticationRequired?: () => void,
    onViewerLoaded?: (user: CurrentUser) => void
  ) {
    this.serverId = registration.id;
    this.#getSession = getSession;
    this.#originServer = originServer;
    this.#serverConnection = serverConnection;
    this.readState = new ReadStateStore(
      serverConnection,
      () => this.#realtimeProjectionGeneration,
      (change) => this.reconcileReadState(change)
    );
    this.#realtime = context.realtime;
    this.projection = new ServerProjectionStore(
      getUserStore(this.serverId, serverConnection.queryScope)
    );

    const notificationAPI = serverConnection.getAPI(createNotificationAPI);
    this.#realtimeResources = serverConnection.getAPI(createRealtimeResourceAPI);
    this.#loadUserDirectory = context.loadUserDirectory ?? false;
    this.#userDirectoryStorage = context.userDirectoryStorage ?? null;
    this.userDirectory = new UserDirectoryLoad(
      async (next, signal) => {
        if (this.#userSyncUnsupported) return this.readUserDirectoryOffsetPage(next, signal);
        try {
          return await this.readUserDirectorySyncPage(next, signal);
        } catch (error) {
          // An older server has no sync read. It can fail only on the first
          // page: later pages follow a page that the sync read answered.
          if (next !== null || !isConnectCode(error, Code.Unimplemented)) throw error;
          this.#userSyncUnsupported = true;
          this.closeUserDirectorySession();
          return this.readUserDirectoryOffsetPage(null, signal);
        }
      },
      (outcome) => this.settleUserDirectoryLoad(outcome)
    );
    const roleAPI = serverConnection.getAPI(createRoleAPI);
    this.#privilegedModeAPI = serverConnection.getAPI(createPrivilegedModeAPI);
    this.currentUser = new CurrentUserState(
      originServer,
      serverConnection.apiConfig,
      undefined,
      onAuthenticationRequired,
      onViewerLoaded
    );
    this.serverInfo = new ServerInfoState(
      registration.url,
      publicServerInfoLoader,
      () => this.projection.serverState,
      originServer,
      context.discoverFeatures
    );
    this.#onDemand = context.loading === 'on-demand';
    const handle = (families: RealtimeResourceFamily[], clear: () => void) =>
      new ProjectionDemand(
        families,
        this.#onDemand
          ? () => {
              if (this.#latestEventCursor)
                for (const family of families)
                  this.refreshRealtimeResource(family, this.#latestEventCursor, undefined, true);
            }
          : undefined,
        clear
      );
    this.#calls = handle(['activeCalls'], () => {
      this.#emptyCalls = undefined;
      this.projection.activeCalls = [];
    });
    this.activeCalls = this.#calls;
    this.#runtime = handle(['motd', 'runtimeConfig'], () => {
      this.#emptyCalls = undefined;
      this.projection.serverState = null;
    });
    this.serverState = this.#runtime;
    this.#directory = handle(['rooms', 'roomGroups'], () => {
      this.#emptyCalls = undefined;
      // Releasing the directory is not a revocation. Keep individual access rows.
      this.projection.roomGroups = [];
      for (const id of this.projection.rooms.keys())
        if (!this.ownsRoom(id)) this.projection.rooms.delete(id);
      this.scheduleInvitationExpiry();
      if (this.#resourceRefreshes.has('rooms'))
        this.refreshRealtimeResource('rooms', this.#latestEventCursor);
    });
    this.#emojiDemand = new Demand(
      this.#onDemand
        ? () => {
            if (this.#latestEventCursor)
              this.customEmojis.catchUp(this.#latestEventCursor, this.projection.server?.version);
          }
        : undefined,
      () => this.customEmojis.reset()
    );
    this.notifications = new NotificationStore(
      notificationAPI,
      context.loading === 'on-demand'
        ? () => {
            // Before the first boundary, catch-up owns the initial read.
            if (!this.#disposed && this.#latestEventCursor)
              this.refreshRealtimeResource(
                'notifications',
                this.#latestEventCursor,
                undefined,
                true
              );
          }
        : undefined
    );
    this.roomList = new RoomListView(this.projection, this.realtimeSync, this.#directory);
    this.customEmojis = new CustomEmojiStore(
      this.#realtimeResources,
      (id) => this.#deletedRealtimeUserIds.has(id),
      (names, cursor) => this.#timelines.refreshEmojiReactions(names, cursor),
      this.#emojiDemand
    );
    this.mentionRoles = new MentionRolesStore(roleAPI, () => this.isAuthenticated);
    this.#rooms = new RoomStores({
      onUse: (id, first) => {
        if (!this.#onDemand || (!this.#failedRoomReads.delete(id) && !first)) return;
        this.#requestedRooms.delete(id);
        untrack(() => {
          if (this.#latestEventCursor && !this.#directory.ready && !this.projection.rooms.has(id))
            this.refreshRealtimeResource('rooms', this.#latestEventCursor, new Set([id]), true);
        });
      },
      onEvict: (id) => {
        this.#failedRoomReads.delete(id);
        if (this.#directory.generation === undefined) this.projection.rooms.delete(id);
      },
      serverId: this.serverId,
      connection: serverConnection,
      presence: this.presence,
      realtimeViewerId: () => this.realtimeViewerId(),
      viewerId: () => this.viewerId,
      canResolveMentions: (roomId) =>
        !this.#realtimeSnapshotPending &&
        !this.checkingPermissions &&
        Boolean(this.projection.rooms.get(roomId)?.viewerState?.isMember),
      canDisplayMentions: (roomId) =>
        !this.checkingPermissions &&
        Boolean(this.projection.rooms.get(roomId)?.viewerState?.isMember),
      projectedMemberIds: (roomId) => {
        // Only a DM projection lists every member of its room.
        const room = this.projection.rooms.get(roomId);
        return room?.room?.kind === RoomKind.DM ? room.memberUserIds : null;
      },
      keepRecent: context.keepRecent
    });
    const threadTimelineAPI = serverConnection.getAPI(createRoomTimelineAPI);
    this.#timelines = new TimelineSync({
      rooms: this.#rooms,
      readMessages: (roomId, ids, cursor) =>
        serverConnection.getAPI(createMessageResourcesAPI).read(roomId, ids, cursor),
      readThreadRoot: async (roomId, rootId, minimumCursor) => {
        const page = await threadTimelineAPI.getThreadEventsAround({
          roomId,
          threadRootEventId: rootId,
          eventId: rootId,
          limit: 1,
          minimumCursor
        });
        return page.events.find((event) => event.id === rootId) ?? null;
      },
      generation: () => this.#realtimeProjectionGeneration,
      eventCursor: () => this.#currentEventMinimumCursor,
      track: (read, generation) => this.trackProjectionReconciliation(read, generation),
      actor: (userId) => {
        if (this.#deletedRealtimeUserIds.has(userId)) return { user: null, deleted: true };
        return { user: this.projection.users.view(userId) ?? null, deleted: false };
      }
    });
  }

  /** Change privilege activation and reconcile effective viewer permissions in
   * place. Pass exact assignments or protected server role names when activating. Omit them
   * to use the server's legacy activation behavior. Mutations run in call order; deactivation can proceed while an earlier
   * projection refresh is pending. Each caller waits for recovery for up to
   * 30 seconds. A recovery timeout keeps sync stale but does not undo a committed
   * mutation or report that the mutation failed. */
  async setPrivilegedMode(active: boolean, selection?: RoleAssignment[] | string[]): Promise<void> {
    const selected = selection && structuredClone(selection.map(asRoleAssignment));
    const change = this.#privilegedModeChanges.then(() =>
      this.changePrivilegedMode(active, selected)
    );
    // The caller receives this change's error. A failed change must not block
    // a later deactivation or retry in the queue.
    this.#privilegedModeChanges = change.then(
      () => undefined,
      () => undefined
    );
    const { projectionRefreshed } = await change;
    await projectionRefreshed;
  }

  private async changePrivilegedMode(
    active: boolean,
    selection?: RoleAssignment[]
  ): Promise<{
    projectionRefreshed: Promise<boolean>;
  }> {
    if (this.#disposed) throw new Error('privileged-mode update has no active server store');
    const update = active
      ? await this.#privilegedModeAPI.activate(selection)
      : await this.#privilegedModeAPI.deactivate();
    if (this.#disposed) throw new Error('privileged-mode update has no active server store');
    const viewer = this.projection.viewer?.clone();
    if (!viewer) throw new Error('privileged-mode update has no viewer projection');
    if (
      viewer.privilegedMode?.activeAssignments?.some((a) => a.scope !== undefined) ||
      update.privilegedMode?.activeAssignments?.some((a) => a.scope !== undefined)
    )
      this.invalidateLocalMessageAccess();
    viewer.privilegedMode = update.privilegedMode;
    viewer.capabilities = update.capabilities;
    viewer.viewerPermissions = update.viewerPermissions;
    this.applyViewerSnapshot(viewer);
    const authorizationRefreshGeneration = this.realtimeSync.invalidateAuthorization();
    const projectionRefreshed = this.realtimeSync.waitForAuthorizationRefresh(
      authorizationRefreshGeneration
    );
    this.#serverConnection.forceReconnect('privileged mode changed', {
      authorizationRefreshGeneration
    });
    return { projectionRefreshed };
  }

  /** Reflect local expiry immediately; the reconnect obtains authoritative
   * effective permissions and catches role changes made during activation. */
  async expirePrivilegedMode(): Promise<void> {
    if (
      this.projection.viewer?.privilegedMode?.activeAssignments?.some((a) => a.scope !== undefined)
    )
      this.invalidateLocalMessageAccess();
    this.applyPrivilegedModeState(
      new PrivilegedModeState({
        available: this.projection.viewer?.privilegedMode?.available ?? false,
        roleSelection: this.projection.viewer?.privilegedMode?.roleSelection,
        active: false
      })
    );
    try {
      this.applyViewerSnapshot(await this.#privilegedModeAPI.refresh());
    } catch (error) {
      console.warn('[privileged-mode] failed to refresh effective permissions after expiry', error);
      // Reads must still recheck server authority when the viewer refresh fails.
      this.#emitAuthorityChanged({ lost: false });
    } finally {
      this.realtimeSync.invalidateAuthorization();
      this.#serverConnection.forceReconnect('privileged mode expired');
    }
  }

  private applyPrivilegedModeState(state: PrivilegedModeState): void {
    this.#permissionCheckGeneration++;
    this.checkingPermissions = false;
    const viewer = this.projection.viewer?.clone();
    if (!viewer) return;
    viewer.privilegedMode = state;
    this.projection.viewer = viewer;
  }

  private applyViewerSnapshot(response: GetViewerResponse): void {
    // An explicit privilege response supersedes pending event-driven checks.
    this.#permissionCheckGeneration++;
    this.checkingPermissions = false;
    const previousViewer = this.projection.viewer;
    this.projection.viewer = response;
    if (!this.currentUser.apply(viewerResponseToState(response).user)) return;
    // Mutation and expiry responses are authoritative. Refresh snapshots now,
    // including room-only grants, without waiting for the realtime reconnect.
    this.#emitAuthorityChanged({ lost: viewerAuthorizationLost(previousViewer, response) });
  }

  /** Reject work from an older resource boundary or, for catch-up reads, an
   * older transport. Event-driven reads can belong to successive transports. */
  private requireCurrentRealtimeProjection(generation: number, transportGeneration?: number): void {
    if (generation !== this.#realtimeProjectionGeneration) {
      throw new Error('realtime projection read was superseded by a newer reset');
    }
    if (
      transportGeneration !== undefined &&
      transportGeneration !== this.realtimeSync.transportGeneration
    ) {
      throw new Error('realtime catch-up was superseded by a newer transport');
    }
  }

  /** Complete auxiliary reads and event reconciliation through `cursor`.
   * The optional authorization generation reuses a privilege mutation's viewer
   * response on confirmed resume. Snapshot fallback always reads full state.
   * Room-group permissions can change without a durable room-layout event.
   * The catch-up of an inactive server's poll (`inactivePoll`) does not read
   * users again after a resumed stream.
   *
   * Every full catch-up also reads the public server profile. A server upgrade
   * restarts the server but emits no event, so a resumed stream alone would
   * keep the old version and its compatibility warning until a reload. */
  async completeRealtimeCatchUp(
    cursor: string,
    authorizationRefreshGeneration?: number,
    inactivePoll = false
  ): Promise<void> {
    if (this.#privacyCleanupFailed) throw new Error('Private data cleanup did not complete');
    this.#latestEventCursor = cursor;
    if (authorizationRefreshGeneration !== undefined && !this.#realtimeSnapshotPending) {
      await this.completePrivilegedModeRefresh(cursor, authorizationRefreshGeneration);
      if (this.#emojiDemand.generation !== undefined)
        this.customEmojis.catchUp(cursor, this.projection.server?.version, true, inactivePoll);
      return;
    }
    const generation = this.#realtimeProjectionGeneration;
    const transportGeneration = this.realtimeSync.transportGeneration;
    const resumed = !this.#realtimeSnapshotPending && this.realtimeSync.hasUsableProjection;
    // Replay carries profile changes but not presence. Start the complete
    // presence read alongside other resume reads, before collecting missing IDs.
    const resumedPresence =
      this.#loadUserDirectory && !inactivePoll && resumed
        ? this.refreshPresence(transportGeneration)
        : undefined;
    const emptyCalls =
      resumed &&
      this.#calls.ready &&
      !this.#calls.error &&
      this.#confirmedEmptyCalls === this.projection.activeCalls
        ? this.#emptyCalls
        : undefined;
    if (this.#onDemand) {
      // Replay already refreshed changed announcements and call state.
      // Deployment settings and viewer-specific layout can change silently.
      for (const family of ['rooms', 'roomGroups', 'runtimeConfig', 'notifications'] as const)
        this.refreshRealtimeResource(family, cursor);
      if (
        !resumed ||
        !this.#runtime.ready ||
        this.#runtime.error ||
        !('motd' in (this.projection.serverState ?? {}))
      )
        this.refreshRealtimeResource('motd', cursor);
      if (!emptyCalls) this.refreshRealtimeResource('activeCalls', cursor);
    }
    this.#catchUpResourceReads++;
    const batches = await Promise.all(
      (
        [
          'server',
          'motd',
          'runtimeConfig',
          'viewer',
          'rooms',
          'roomGroups',
          'notifications'
        ] as RealtimeResourceFamily[]
      )
        .filter((family) => !this.#onDemand || family === 'viewer' || family === 'server')
        .map((family) => this.#realtimeResources.read(family, cursor))
    ).finally(() => {
      this.#catchUpResourceReads--;
    });
    this.requireCurrentRealtimeProjection(generation, transportGeneration);
    batch(() => {
      for (const resource of batches.flat()) {
        this.publishProjectionUpdate(new RealtimeProjectionUpdate({ resource }));
      }
    });

    if (this.#onDemand) {
      await this.waitForRealtimeResourceRefresh('rooms');
      this.requireCurrentRealtimeProjection(generation, transportGeneration);
      if (this.#reconciliationError) await this.waitForRealtimeReconciliation(transportGeneration);
    }

    if (!inactivePoll || this.#realtimeSnapshotPending) {
      const currentPresence = resumedPresence && (await resumedPresence);
      this.requireCurrentRealtimeProjection(generation, transportGeneration);
      // Older servers supply presence only in profile rows. Without a complete
      // directory, refresh every cached profile in that case. Always verify
      // unconfirmed accounts: absence from ListPresences only means offline.
      const userIds = new Set(this.#unconfirmedDirectoryUserIds);
      const users = this.projection.users;
      if (!currentPresence && !this.#directorySuppliedUsers) {
        for (const id of users.keys()) userIds.add(id);
      }
      const include = (id: string) => {
        if (!currentPresence || (!users.has(id) && !users.isDeleted(id))) userIds.add(id);
      };
      for (const store of this.#rooms.all('members')) {
        if (currentPresence) {
          for (const id of store.loadedMemberIds) include(id);
        } else {
          for (const member of store.members) include(member.id);
        }
      }
      const viewerId = this.realtimeViewerId();
      if (viewerId) include(viewerId);
      for (const room of this.projection.rooms.values()) {
        for (const id of room.memberUserIds) include(id);
      }
      if (!currentPresence || userIds.size) {
        const requestedCachedUsers = this.knownUsers(userIds);
        const presenceReadVersion = this.presence.version;
        const userResources = await this.#realtimeResources.readUsers(userIds, cursor);
        this.requireCurrentRealtimeProjection(generation, transportGeneration);
        this.applyKnownUserRead(requestedCachedUsers, userResources, presenceReadVersion);
        for (const id of userIds) this.#unconfirmedDirectoryUserIds.delete(id);
      }
    }
    if (this.#realtimeSnapshotPending) {
      await Promise.all(
        this.#rooms
          .timelines()
          .map((store) =>
            store.hydrateRealtimeProjection(
              cursor,
              () =>
                generation === this.#realtimeProjectionGeneration &&
                transportGeneration === this.realtimeSync.transportGeneration,
              true
            )
          )
      );
      this.requireCurrentRealtimeProjection(generation, transportGeneration);
      // Recheck retained membership before declaring an existing view current.
      // On cold entry, navigation can already have created member stores. Their
      // full scans must not delay the room's first message read. refresh owns
      // read errors and reset/disposal discards results from an obsolete scan.
      const memberRefreshes = this.accessibleMemberStores().map((store) =>
        store.refresh({ minimumCursor: cursor })
      );
      if (this.realtimeSync.hasDisplayableView) await Promise.all(memberRefreshes);
      this.requireCurrentRealtimeProjection(generation, transportGeneration);
      for (const members of this.#rooms.all('members')) members.refreshMentions(cursor);
      if (this.#onDemand && this.realtimeSync.hasDisplayableView) {
        // Replay could not cover the gap. Recheck mounted room resources
        // after access reconciliation, even when membership did not change.
        for (const [id, entry] of this.#rooms.entries()) {
          if (!this.projection.rooms.get(id)?.viewerState?.isMember) continue;
          entry.files?.refreshRetained();
          entry.pins?.reset({ rehydrateRetained: true });
          entry.notice?.invalidate(cursor);
        }
      }
      this.#realtimeSnapshotPending = false;
      this.loadPendingRoomMembers();
    }
    await this.waitForRealtimeReconciliation(transportGeneration);
    this.requireCurrentRealtimeProjection(generation, transportGeneration);
    if (this.#onDemand && this.#calls.generation !== undefined) {
      const runtime = this.projection.serverState?.runtime;
      const rooms = this.projection.rooms;
      const memberRooms = new Set<string>();
      if (this.#directory.ready) {
        for (const [id, row] of rooms) if (row.viewerState?.isMember) memberRooms.add(id);
      }
      // A ban can expire or LiveKit can be enabled without a call event.
      // Compare with the last successful catch-up, not a partially updated view.
      if (
        emptyCalls &&
        (!runtime ||
          !this.#directory.ready ||
          runtime.livekitUrl !== emptyCalls.livekitUrl ||
          [...memberRooms].some((id) => !emptyCalls.memberRooms.has(id)))
      ) {
        this.refreshRealtimeResource('activeCalls', cursor);
        await this.waitForRealtimeReconciliation(transportGeneration);
        this.requireCurrentRealtimeProjection(generation, transportGeneration);
      }
      this.#emptyCalls =
        runtime &&
        this.#directory.ready &&
        this.#calls.ready &&
        this.#confirmedEmptyCalls === this.projection.activeCalls
          ? { livekitUrl: runtime.livekitUrl, memberRooms }
          : undefined;
    }
    if (this.#emojiDemand.generation !== undefined)
      this.customEmojis.catchUp(
        cursor,
        this.projection.server?.version,
        this.realtimeSync.authorizationRefreshRequired,
        inactivePoll
      );
    // Runtime UI presence can change without advancing the replay cursor.
    // Include messages that did not have a view before disconnection.
    if (resumed && !inactivePoll) this.#timelines.refreshUIAccess(cursor);
    // A resumed stream may have no events. Reconcile retained lists at its boundary too.
    for (const store of this.#rooms.all('pendingInvitees')) store.invalidate(cursor);
    // The directory load does not delay catch-up. A polled server does not
    // load it: its users are not shown, and its presence is not current.
    if (this.#loadUserDirectory && !inactivePoll) {
      if (!resumedPresence) void this.refreshPresence();
      if (this.userDirectory.start()) {
        this.#knownBeforeDirectoryLoad = new Set(this.projection.users.keys());
        this.#directoryLoadUserIds.clear();
      }
    }
  }

  /** True only when this read applied a complete presence list. On resume
   * a failed or unsupported read falls back to cursor-bounded profile reads. */
  private async refreshPresence(transport?: number): Promise<boolean> {
    if (this.#presenceReadUnsupported) return false;
    const generation = this.#realtimeProjectionGeneration;
    const readVersion = this.presence.version;
    const serial = ++this.#presenceReadSerial;
    // Background reads survive a privilege-only reconnect, which does not
    // start a replacement read. A resume read belongs to its transport.
    const current = () =>
      generation === this.#realtimeProjectionGeneration &&
      (transport === undefined || transport === this.realtimeSync.transportGeneration) &&
      serial === this.#presenceReadSerial;
    try {
      const statuses = await this.#realtimeResources.readPresences();
      if (!current()) return false;
      this.presence.applyComplete(
        statuses.filter(([userId]) => !this.#deletedRealtimeUserIds.has(userId)),
        readVersion
      );
      return true;
    } catch (error) {
      if (!current()) return false;
      if (isConnectCode(error, Code.Unimplemented)) this.#presenceReadUnsupported = true;
      else console.error(`[server:${this.serverId}] presence read failed`, error);
      return false;
    }
  }

  /**
   * Read one offset page of the complete directory, for a server without the
   * sync read. `next` is the offset as a string.
   */
  private async readUserDirectoryOffsetPage(
    next: string | null,
    signal: AbortSignal
  ): Promise<UserDirectoryPage> {
    const offset = next === null ? 0 : Number(next);
    const generation = this.#realtimeProjectionGeneration;
    const presenceReadVersion = this.presence.version;
    const profileRevision = this.projection.users.revision;
    const page = await this.#realtimeResources.readUserDirectoryPage(
      offset,
      USER_DIRECTORY_PAGE_SIZE,
      signal
    );
    // The server omits accounts without a readable profile, so a page can be
    // empty before the end. The offset then cannot advance, and the directory
    // is not complete.
    if (page.hasMore && page.count === 0) {
      throw new Error('user directory page is empty before the end');
    }
    return {
      tooLarge: page.totalCount > USER_DIRECTORY_LOAD_LIMIT,
      hasMore: page.hasMore,
      next: String(offset + page.count),
      publish: () => {
        this.requireCurrentRealtimeProjection(generation);
        this.#directoryLoadListsAllUsers = true;
        this.publishUserDirectoryRows(page.update, profileRevision, presenceReadVersion);
      }
    };
  }

  /**
   * Read one part of a directory sync. The first page of a load uses the
   * cursor of the users in memory. Without one, it restores the device copy
   * and uses that cursor. Without a copy, the sync lists every user.
   */
  private async readUserDirectorySyncPage(
    next: string | null,
    signal: AbortSignal
  ): Promise<UserDirectoryPage> {
    const generation = this.#realtimeProjectionGeneration;
    const first = next === null;
    let cursor = next ?? this.#userSyncCursor ?? '';
    if (first) {
      this.#pendingUserSyncCursor = null;
      if (!cursor) cursor = (await this.restoreUserDirectoryCopy(generation, signal)) ?? '';
    }
    const presenceReadVersion = this.presence.version;
    const profileRevision = this.projection.users.revision;
    const page = await this.#realtimeResources.readUserSyncPage(
      cursor,
      USER_DIRECTORY_PAGE_SIZE,
      signal
    );
    return {
      // A sync has no size limit: after the first load, it brings only changes.
      tooLarge: false,
      hasMore: page.hasMore,
      next: page.nextCursor,
      publish: () => {
        this.requireCurrentRealtimeProjection(generation);
        if (first) {
          // A sync without a usable cursor lists every user. A sync of
          // changes names the deleted accounts, so it needs no check of the
          // users that it does not return.
          this.#directoryLoadListsAllUsers = !cursor || page.reset;
          if (!this.#directoryLoadListsAllUsers) this.#knownBeforeDirectoryLoad = new Set();
        }
        this.publishUserDirectoryRows(page.update, profileRevision, presenceReadVersion);
        for (const userId of page.deletedUserIds) this.removeDeletedUser(userId);
        this.#pendingUserSyncCursor = page.nextCursor;
        const upserts = storedUserDirectoryRows(page.update);
        if (!this.#directoryLoadListsAllUsers) {
          this.writeUserDirectoryCopy({
            clear: false,
            upserts,
            deletes: page.deletedUserIds,
            cursor: page.nextCursor
          });
          return;
        }
        // A complete listing replaces the copy in one write, at its end. The
        // cursor of a part of a listing continues that listing only. A copy
        // with such a cursor and a part of the users cannot be completed
        // after a page load, so the copy keeps its earlier state until then.
        if (!this.#userDirectorySession) return;
        if (first) this.#userDirectoryListing = new Map();
        for (const [userId, bytes] of upserts) this.#userDirectoryListing?.set(userId, bytes);
        for (const userId of page.deletedUserIds) this.#userDirectoryListing?.delete(userId);
      }
    };
  }

  /** Publish the live users of one directory page and record that the load returned them. */
  private publishUserDirectoryRows(
    update: RealtimeResourceUpdate,
    profileRevision: number,
    presenceReadVersion: number
  ): void {
    if (update.resource.case !== 'users') return;
    for (const member of update.resource.value.users) {
      if (member.user?.id) this.#directoryLoadUserIds.add(member.user.id);
    }
    // A page has no realtime cursor. A profile that changed after the request
    // started is newer than the page, so the page must not replace it.
    this.publishProjectionUpdate(
      new RealtimeProjectionUpdate({
        resource: this.withoutChangedUsers(update, profileRevision)
      }),
      presenceReadVersion
    );
  }

  /** Apply the deletion of an account, from a realtime event or a directory sync. */
  private removeDeletedUser(userId: string): void {
    this.#deletedRealtimeUserIds.add(userId);
    this.customEmojis.removeCreator(userId);
    this.#pendingUserRefreshIds.delete(userId);
    this.projection.removeUser(userId);
    this.scrubRemovedUser(userId);
  }

  /**
   * Put the device copy of the directory into memory and return its sync
   * cursor, or null when there is no usable copy. The session stays open
   * until the load ends, so that no other tab changes the copy between this
   * read and the writes of the load.
   *
   * The copy is as old as its cursor. The sync that follows brings each
   * change since then, also the deletions. Until that sync ends, a stored
   * user can be out of date. A stored user never replaces a profile that
   * memory already has, and it carries no presence.
   */
  private async restoreUserDirectoryCopy(
    generation: number,
    signal: AbortSignal
  ): Promise<string | null> {
    const viewerId = this.realtimeViewerId();
    if (!this.#userDirectoryStorage || !viewerId) return null;
    try {
      const session = await this.#userDirectoryStorage.open(
        { serverId: this.serverId, viewerId },
        signal
      );
      if (signal.aborted || generation !== this.#realtimeProjectionGeneration) {
        session.close();
        return null;
      }
      this.#userDirectorySession = session;
      this.#userDirectoryWrites = Promise.resolve();
      const stored = await session.load();
      if (!stored || signal.aborted || generation !== this.#realtimeProjectionGeneration) {
        return null;
      }
      const users = stored.users.flatMap((bytes) => {
        try {
          const member = DirectoryMember.fromBinary(bytes);
          const id = member.user?.id;
          return id && !this.projection.users.has(id) && !this.projection.users.isDeleted(id)
            ? [member]
            : [];
        } catch {
          // An unreadable row is not a user. The sync does not bring it back,
          // so on-demand reads supply that user.
          return [];
        }
      });
      this.publishProjectionUpdate(
        new RealtimeProjectionUpdate({
          resource: new RealtimeResourceUpdate({
            resource: { case: 'users', value: { users } },
            replace: false
          })
        })
      );
      // If the server does not accept the cursor, the sync lists every user,
      // and the check after it must cover the restored users too.
      for (const member of users) this.#knownBeforeDirectoryLoad.add(member.user!.id);
      return stored.cursor;
    } catch (error) {
      if (!signal.aborted) {
        console.error(`[server:${this.serverId}] user directory copy was not read`, error);
      }
      this.closeUserDirectorySession();
      return null;
    }
  }

  /** Queue one change to the device copy. A failed write ends the use of the copy for this load. */
  private writeUserDirectoryCopy(change: UserDirectoryWrite): void {
    const session = this.#userDirectorySession;
    if (!session) return;
    // Each queued write runs, also after the load ended: the session closes
    // only after the queue. A failed write stops the later writes of this
    // session, because a copy must not miss a page that its cursor covers.
    this.#userDirectoryWrites = this.#userDirectoryWrites.then(async () => {
      if (this.#failedUserDirectorySessions.has(session)) return;
      try {
        await session.write(change);
      } catch (error) {
        this.#failedUserDirectorySessions.add(session);
        console.error(`[server:${this.serverId}] user directory copy was not written`, error);
      }
    });
  }

  /**
   * Release the device copy after its queued writes. With `discardWrites`,
   * the queued writes that did not start are dropped: a load that was stopped
   * must not write after its stop, for example after a sign-out that deletes
   * the copy. The copy then has an earlier cursor and stays consistent.
   */
  private closeUserDirectorySession(discardWrites = false): void {
    const session = this.#userDirectorySession;
    if (!session) return;
    this.#userDirectorySession = null;
    this.#userDirectoryListing = null;
    if (discardWrites) this.#failedUserDirectorySessions.add(session);
    void this.#userDirectoryWrites.finally(() => session.close());
  }

  /** Stop the directory load and forget what it supplied, after the users are cleared. */
  private forgetUserDirectory(): void {
    this.userDirectory.reset();
    this.closeUserDirectorySession(true);
    this.#directorySuppliedUsers = false;
    this.#unconfirmedDirectoryUserIds.clear();
    this.#userSyncCursor = null;
    this.#pendingUserSyncCursor = null;
  }

  /** The stored profiles of the given users, to compare after a read of these users. */
  private knownUsers(userIds: Iterable<string>): Map<string, DirectoryMember> {
    return new Map(
      [...userIds].flatMap((id) => {
        const member = this.projection.users.get(id);
        return member ? [[id, member] as const] : [];
      })
    );
  }

  /**
   * Apply a read of known users and remove those that the server did not
   * return. Only an ID that the read requested can confirm an account
   * removal, and a write that arrived during the read takes precedence.
   * `requested` is the result of {@link knownUsers} from before the read.
   * Give `profileRevision`, the revision of the user store from before the
   * read, for a read without a realtime cursor: such a read can return data
   * that is older than a profile that changed during the read.
   */
  private applyKnownUserRead(
    requested: Map<string, DirectoryMember>,
    userResources: RealtimeResourceUpdate[],
    presenceReadVersion: number,
    profileRevision?: number
  ): void {
    const returnedUserIds = new Set(
      userResources.flatMap((resource) =>
        resource.resource.case === 'users'
          ? resource.resource.value.users.flatMap((member) =>
              member.user?.id ? [member.user.id] : []
            )
          : []
      )
    );
    batch(() => {
      for (const resource of userResources) {
        this.publishProjectionUpdate(
          new RealtimeProjectionUpdate({
            resource:
              profileRevision === undefined
                ? resource
                : this.withoutChangedUsers(resource, profileRevision)
          }),
          presenceReadVersion
        );
      }
      for (const [userId, member] of requested) {
        if (returnedUserIds.has(userId) || this.projection.users.get(userId) !== member) continue;
        this.removeDeletedUser(userId);
      }
    });
  }

  /**
   * A copy of a partial user resource without the profiles that changed after
   * the user store had `profileRevision`. Other resources are returned as is.
   */
  private withoutChangedUsers(
    resource: RealtimeResourceUpdate,
    profileRevision: number
  ): RealtimeResourceUpdate {
    if (resource.resource.case !== 'users') return resource;
    return new RealtimeResourceUpdate({
      resource: {
        case: 'users',
        value: {
          users: resource.resource.value.users.filter(
            (member) =>
              member.user?.id &&
              !this.projection.users.changedSince(member.user.id, profileRevision)
          )
        }
      },
      replace: false
    });
  }

  /**
   * Handle the end of a directory load. A user that was known before the load
   * and that the load did not return is deleted, or a concurrent change moved
   * it across a page boundary. Read these users by ID to find out which. If
   * the read fails, the next catch-up reads them again.
   *
   * A complete load without such a change has no such user and makes no
   * request. A load that did not complete checks the known users only when an
   * earlier load supplied them: a catch-up has not read those users again.
   */
  private settleUserDirectoryLoad(outcome: UserDirectoryOutcome): void {
    const listing = this.#userDirectoryListing;
    this.#userDirectoryListing = null;
    if (outcome === 'complete' && this.#pendingUserSyncCursor) {
      this.#userSyncCursor = this.#pendingUserSyncCursor;
      if (listing) {
        this.writeUserDirectoryCopy({
          clear: true,
          upserts: [...listing],
          deletes: [],
          cursor: this.#pendingUserSyncCursor
        });
      }
    }
    this.closeUserDirectorySession();
    this.#pendingUserSyncCursor = null;
    const suppliedBefore = this.#directorySuppliedUsers;
    this.#directorySuppliedUsers = outcome === 'complete';
    const unconfirmed = new Set(
      (outcome === 'complete' && this.#directoryLoadListsAllUsers) ||
        (outcome !== 'complete' && suppliedBefore)
        ? [...this.#knownBeforeDirectoryLoad].filter(
            (id) => !this.#directoryLoadUserIds.has(id) && this.projection.users.has(id)
          )
        : []
    );
    this.#knownBeforeDirectoryLoad = new Set();
    this.#directoryLoadUserIds.clear();
    if (unconfirmed.size === 0) return;
    for (const id of unconfirmed) this.#unconfirmedDirectoryUserIds.add(id);
    const generation = this.#realtimeProjectionGeneration;
    const requested = this.knownUsers(unconfirmed);
    const presenceReadVersion = this.presence.version;
    const profileRevision = this.projection.users.revision;
    this.#realtimeResources
      .readUsers(unconfirmed)
      .then((userResources) => {
        this.requireCurrentRealtimeProjection(generation);
        this.applyKnownUserRead(requested, userResources, presenceReadVersion, profileRevision);
        for (const id of unconfirmed) this.#unconfirmedDirectoryUserIds.delete(id);
      })
      .catch((error) => {
        if (generation !== this.#realtimeProjectionGeneration) return;
        console.error(`[server:${this.serverId}] user directory check failed`, error);
      });
  }

  /** Reuse the mutation's viewer permissions and refresh only access-dependent
   * state. Durable replay and queued event reads update existing user profiles. */
  private async completePrivilegedModeRefresh(
    cursor: string,
    authorizationRefreshGeneration: number
  ): Promise<void> {
    const generation = this.#realtimeProjectionGeneration;
    const transportGeneration = this.realtimeSync.transportGeneration;
    const requireCurrent = () => {
      this.requireCurrentRealtimeProjection(generation, transportGeneration);
      if (
        authorizationRefreshGeneration !== this.realtimeSync.pendingAuthorizationRefreshGeneration
      ) {
        throw new Error('privileged-mode refresh was superseded by a newer authorization change');
      }
    };
    requireCurrent();
    if (this.#onDemand) {
      this.refreshRealtimeResource('rooms', cursor);
      this.refreshRealtimeResource('roomGroups', cursor);
    }
    this.#catchUpResourceReads++;
    const batches = await Promise.all(
      (['rooms', 'roomGroups'] as const)
        .filter(() => !this.#onDemand)
        .map((family) => this.#realtimeResources.read(family, cursor))
    ).finally(() => {
      this.#catchUpResourceReads--;
    });
    requireCurrent();
    batch(() => {
      for (const resource of batches.flat()) {
        this.publishProjectionUpdate(new RealtimeProjectionUpdate({ resource, cursor }));
      }
    });
    await this.hydrateProjectedDMUsers(cursor, generation, requireCurrent);
    await this.waitForRealtimeReconciliation(transportGeneration);
    requireCurrent();
  }

  /**
   * Wait for queued event reads without starting catch-up resource reads.
   * Only the current transport may consume a failure. Catch-up callers keep
   * the generation from before their auxiliary reads, since a reconnect can
   * replace their transport during those reads. An obsolete waiter returns
   * without granting its transport permission to advance the cursor.
   */
  async waitForRealtimeReconciliation(
    transportGeneration = this.realtimeSync.transportGeneration
  ): Promise<void> {
    const generation = this.#realtimeProjectionGeneration;
    while (
      this.#resourceRefreshes.size > 0 ||
      this.#userRefresh ||
      this.#projectionReconciliations.size > 0
    ) {
      if (transportGeneration !== this.realtimeSync.transportGeneration) return;
      await Promise.all([
        ...this.#resourceRefreshes.values(),
        ...(this.#userRefresh ? [this.#userRefresh] : []),
        // Window refreshes are tracked reconciliations for their whole life.
        ...this.#projectionReconciliations
      ]);
      this.requireCurrentRealtimeProjection(generation);
    }
    if (transportGeneration !== this.realtimeSync.transportGeneration) return;
    if (this.#reconciliationError) {
      const error = this.#reconciliationError;
      this.#reconciliationError = null;
      throw error;
    }
  }

  /**
   * Reconcile a call notification with active calls. The creation hint and
   * call-start event use different deliveries and can arrive in either order.
   */
  async refreshNotificationCalls(): Promise<boolean> {
    if (this.#calls.generation === undefined) return false;
    this.refreshRealtimeResource('activeCalls');
    return this.waitForRealtimeResourceRefresh('activeCalls');
  }

  /** Wait for this family's queued reads without consuming cursor-owner errors.
   * Returns false if a read failed. Does not start another resource request.
   */
  async waitForRealtimeResourceRefresh(family: RealtimeResourceFamily): Promise<boolean> {
    const generation = this.#realtimeProjectionGeneration;
    let succeeded = true;
    let refresh: Promise<boolean> | undefined;
    while ((refresh = this.#resourceRefreshes.get(family))) {
      const result = await refresh;
      this.requireCurrentRealtimeProjection(generation);
      succeeded = succeeded && result;
    }
    return succeeded;
  }

  /**
   * Recover notification changes whose cursorless hint did not arrive. Hosts
   * call this every `NOTIFICATION_RECONCILIATION_INTERVAL_MS`.
   *
   * While the live socket is caught up with current authority, live hints
   * keep the notification list current. Then the call reads only when no
   * notification read succeeded for {@link NOTIFICATION_LIVE_SAFETY_READ_MS}.
   * In every other state, including a dormant server, the call reads unless a
   * read succeeded in the last {@link NOTIFICATION_RECENT_READ_MS}. A dormant
   * server gets no hints, and its inactive polls run one server at a time, so
   * a slow poll of another server can delay them.
   * Failed reads and resets never postpone a read.
   */
  reconcileNotifications(): Promise<void> {
    if (this.notifications.demandGeneration === undefined) return Promise.resolve();
    const live =
      this.#serverConnection.status === 'connected' && this.realtimeSync.phase === 'ready';
    return this.notifications.reconcile(
      live ? NOTIFICATION_LIVE_SAFETY_READ_MS : NOTIFICATION_RECENT_READ_MS
    );
  }

  /**
   * Make a command's room destination readable before mounting the room UI.
   * A successful command can precede its realtime event. Refresh missing rooms
   * through the canonical pipeline, which also hydrates DM users and fences resets.
   */
  async ensureRoomAvailable(roomId: string): Promise<void> {
    const generation = this.#realtimeProjectionGeneration;
    if (!this.projection.rooms.get(roomId)?.room) {
      if (this.#onDemand && !this.#rooms.loaded(roomId)) this.#requestedRooms.add(roomId);
      if (this.#directory.generation === undefined || this.#directory.error) {
        this.refreshRealtimeResource('rooms', this.#latestEventCursor, new Set([roomId]), true);
      } else this.refreshRealtimeResource('rooms');
    }
    const refreshed = await this.waitForRealtimeResourceRefresh('rooms');
    this.requireCurrentRealtimeProjection(generation);
    if (!refreshed) {
      this.#requestedRooms.delete(roomId);
      throw new Error('Could not load the conversation');
    }
    const room = this.projection.rooms.get(roomId)?.room;
    if (!room || room.archived) {
      this.#requestedRooms.delete(roomId);
      throw new Error('Conversation is unavailable');
    }
  }

  /** Read a message from existing timelines without creating stores or making requests. */
  knownMessage(roomId: string, messageId: string) {
    for (const timeline of this.#rooms.timelines(roomId)) {
      const event = timeline.getEventById(messageId);
      if (event) return event;
    }
    return undefined;
  }

  /** Return known follow state from a loaded canonical room timeline. */
  loadedThreadFollowState(roomId: string, threadRootEventId: string): boolean | null {
    // Off-window message previews do not receive thread follow changes.
    const event = this.#rooms
      .loaded(roomId)
      ?.messages?.events.find((row) => row.id === threadRootEventId);
    if (event?.event.kind !== TimelineEventKind.MessagePosted) return null;
    return event.event.viewerIsFollowingThread ?? null;
  }

  /** Reconcile a successful thread read even when its realtime hint is absent or a no-op. */
  reconcileThreadRead(roomId: string, threadRootEventId: string): void {
    this.reconcileReadState({ scope: 'thread', roomId, threadRootEventId });
  }

  private reconcileReadState(change: ReadStateChange): void {
    if (change.scope === 'server') {
      this.refreshRealtimeResource('rooms');
      this.refreshRealtimeResource('notifications');
      for (const [id] of this.#rooms.entries()) this.#timelines.refreshThreadSummaries(id);
      this.#events.readStateChanged.emit(change);
      return;
    }
    const { roomId } = change;
    if (change.scope === 'roomAndThreads' && this.#rooms.loaded(roomId))
      this.#timelines.refreshThreadSummaries(roomId);
    if (change.scope === 'thread') this.#timelines.reconcile(roomId, change.threadRootEventId);
    if (this.roomAttentionMayChange(roomId)) this.refreshRealtimeRooms(roomId);
    this.#events.readStateChanged.emit(change);
    if (change.scope === 'room') return;
    if (
      !this.notifications.hasLoaded ||
      this.notifications.loading ||
      this.notifications.error ||
      (this.notifications.roomUnreadCounts[roomId] ?? 0) > 0 ||
      this.resourceReadMayChange('notifications')
    ) {
      this.refreshRealtimeResource('notifications');
    }
  }

  /** Do not skip a read based on state that an outstanding response can replace. */
  private resourceReadMayChange(family: RealtimeResourceFamily): boolean {
    return (
      this.#resourceRefreshes.has(family) ||
      this.#catchUpResourceReads > 0 ||
      this.#realtimeSnapshotPending ||
      this.checkingPermissions ||
      this.#reconciliationError !== null
    );
  }

  /** Reading an already-read room cannot clear more Badge attention. Unknown state must be read. */
  private roomAttentionMayChange(roomId: string): boolean {
    return (
      this.projection.rooms.get(roomId)?.viewerState?.hasUnread !== false ||
      this.resourceReadMayChange('rooms')
    );
  }

  /**
   * Load the latest room window at a route boundary when retained data needs
   * it. A room without a timeline needs nothing: a new timeline reads the
   * latest window.
   */
  restoreProjectedRoomWindow(roomId: string): void {
    void this.#rooms.loaded(roomId)?.messages?.restoreLatestWindow();
  }

  /** Cancel a room's pending historical jump without creating a timeline or fetching messages. */
  cancelProjectedRoomJump(roomId: string): void {
    this.#rooms.loaded(roomId)?.messages?.cancelPendingHistoricalJump();
  }

  private updateRoomMembership(roomId: string, userId: string, joined: boolean): void {
    const store = this.#rooms.loaded(roomId)?.members;
    if (!store) return;
    this.trackProjectionReconciliation(
      store.applyMembership(userId, joined, this.#currentEventMinimumCursor),
      this.#realtimeProjectionGeneration
    );
  }

  /** Request a directory for a consumer; recovery can complete the load later. */
  loadRoomMembers(roomId: string): void {
    const members = this.#rooms.members(roomId);
    members.ensureLoaded({
      defer:
        this.#realtimeSnapshotPending ||
        this.checkingPermissions ||
        !this.projection.rooms.get(roomId)?.viewerState?.isMember
    });
  }

  /** Consumers can request a directory while recovery awaits its earlier reads. */
  private loadPendingRoomMembers(): void {
    if (this.#realtimeSnapshotPending || this.checkingPermissions) return;
    for (const members of this.#rooms.all('members')) members.resumeMentions();
    for (const members of this.accessibleMemberStores()) members.ensureLoaded();
  }

  /** Only requested directories need refreshes; a request does not grant room access. */
  private accessibleMemberStores() {
    return this.#rooms
      .entries()
      .flatMap(([roomId, { members }]) =>
        members &&
        members.hasRequestedList &&
        this.projection.rooms.get(roomId)?.viewerState?.isMember
          ? [members]
          : []
      );
  }

  /** Recovery owns its refresh; ordinary membership changes refresh the cached list. */
  private invalidateRoomMembership(roomId: string): void {
    const members = this.#rooms.loaded(roomId)?.members;
    if (!members) return;
    members.resetProjectionState(this.#currentEventMinimumCursor);
    members.resumeMentions();
    if (!members.hasRequestedList) return;
    if (this.#realtimeSnapshotPending || this.checkingPermissions) return;
    if (!this.projection.rooms.get(roomId)?.viewerState?.isMember) return;
    this.trackProjectionReconciliation(
      members.refresh({ minimumCursor: this.#currentEventMinimumCursor }),
      this.#realtimeProjectionGeneration
    );
  }

  /** Universal membership depends on server authorization, not only join facts. */
  private invalidateUniversalMembership(): void {
    for (const [id, room] of this.projection.rooms) {
      if (room.room?.universal) this.invalidateRoomMembership(id);
    }
  }

  /** Scrub every plaintext timeline mirror for a room at an authorization boundary. */
  private clearRoomAccess(roomId: string, forgetStores = false, invitationId?: string): void {
    this.#rooms.loaded(roomId)?.pendingInvitees?.reset(true);
    this.#rooms.loaded(roomId)?.notice?.reset(true);
    this.#rooms.loaded(roomId)?.members?.resetProjectionState();
    // A call can start while this room is hidden and survive a timed ban.
    this.#emptyCalls?.memberRooms.delete(roomId);
    this.projection.removeRoomCalls(roomId);
    if (this.notifications.clearRoom(roomId, invitationId)) {
      // Its creation hint may have arrived before the invitation directory row.
      this.refreshRealtimeResource('notifications');
    }
    this.clearRoomMessageAccess(roomId, forgetStores);
    this.#emitRoomAccessLost({ roomId, messagesOnly: false, removed: forgetStores });
  }

  #emitRoomAccessLost(loss: RoomAccessLoss): void {
    if (!this.#events.roomAccessLost.emit(loss).complete) this.#privacyCleanupFailed = true;
  }

  #emitAuthorityChanged(change: AuthorityChange): void {
    if (!this.#events.authorityChanged.emit(change).complete && change.lost) {
      this.#privacyCleanupFailed = true;
    }
  }

  /** Message-read loss does not imply loss of voice or room membership. */
  private clearRoomMessageAccess(roomId: string, forgetStores = false): void {
    this.#timelines.invalidateRoom(roomId);
    this.#rooms.clearMessageAccess(roomId, forgetStores);
  }

  /** A private change can revoke just one thread. The event deliberately
   * omits hidden targets, and room grants cannot describe thread access.
   * Fence in-flight plaintext reads before the cursor-bounded refresh. */
  private invalidateLocalMessageAccess(): void {
    for (const roomId of this.#rooms.roomIds()) {
      this.clearRoomMessageAccess(roomId);
      this.#emitRoomAccessLost({ roomId, messagesOnly: true, removed: false });
    }
  }

  /** Reacquire cached members and mounted resources after access returns. */
  private restoreRoomAccess(roomId: string): void {
    const members = this.#rooms.loaded(roomId)?.members;
    members?.resumeMentions();
    if (members?.hasRequestedList) this.loadRoomMembers(roomId);
    this.#rooms.loaded(roomId)?.pendingInvitees?.restoreAccess(this.#currentEventMinimumCursor);
    this.#rooms.loaded(roomId)?.notice?.restoreAccess();
    this.notifications.restoreRoom(roomId);
    this.#rooms.restoreAccess(roomId);
    this.#events.roomAccessRestored.emit(roomId);
  }

  /**
   * Apply one projection update. `presenceReadVersion` marks a user resource
   * that this client read itself; see {@link ServerPresence.applySnapshot}.
   */
  private ingestProjectionEvent(
    update: RealtimeProjectionUpdate,
    presenceReadVersion?: number
  ): boolean {
    if (
      update.event &&
      affectsViewerPermissions(
        update.event,
        this.realtimeViewerId(),
        this.projection.users.get(this.realtimeViewerId() ?? '')?.roles
      )
    ) {
      const kind = update.event.event.case;
      if (kind === 'viewerPermissionsChanged' || kind === 'roleDeleted') {
        this.invalidateLocalMessageAccess();
      }
      this.customEmojis.permissionsChanged(update.cursor ?? undefined);
      this.refreshViewerPermissions(update);
      return true;
    }
    const previousViewer = this.projection.viewer;
    const previousRoomIds = new Set(this.projection.rooms.keys());
    const sourceEvent = update.event;

    if (update.reset) {
      this.#emptyCalls = undefined;
      if (this.#onDemand && !update.retainView) {
        this.#directory.reset();
        this.#calls.reset();
        this.#runtime.reset();
        this.#requestedRooms.clear();
        this.#failedRoomReads.clear();
      }
      this.customEmojis.reset(update.retainView && !update.privacyReset);
      for (const store of this.#rooms.all('pendingInvitees')) store.reset(update.privacyReset);
      this.#timelines.reset();
      this.#permissionCheckGeneration++;
      this.checkingPermissions = false;
      if (update.privacyReset) {
        this.#serverConnection.invalidatePrivateData();
        // Clear authority first; optional mirrors must not prevent this boundary.
        this.projection.reset();
      }
      const generation = ++this.#realtimeProjectionGeneration;
      this.#realtimeSnapshotPending = true;
      // A reset can remove users, so a completed load is no longer complete.
      // The next full catch-up starts it again. A reset that keeps the view
      // keeps the users and their sync cursor, so that load asks for changes.
      this.userDirectory.reset();
      this.closeUserDirectorySession(true);
      this.#pendingUserSyncCursor = null;
      if (update.privacyReset) {
        this.#directorySuppliedUsers = false;
        this.#unconfirmedDirectoryUserIds.clear();
        this.#userSyncCursor = null;
      }
      if (!update.retainView) this.#deletedRealtimeUserIds.clear();
      this.#reconciliationError = null;
      this.#pendingResourceRefreshes.clear();
      this.#pendingUserRefreshIds.clear();
      this.#pendingUserRefreshCursor = undefined;
      this.#pendingUserRefreshGeneration = generation;
      this.#privacyCleanupFailed = !runResetHandlers([
        () => {
          if (update.privacyReset) clearUserStores(this.serverId);
        },
        () => {
          if (!update.retainView && !this.resetProjectionMirrors())
            throw new Error('Mirror cleanup incomplete');
        },
        () => {
          const reset = { privacy: update.privacyReset, retainView: update.retainView };
          if (!this.#events.reset.emit(reset).complete) throw new Error('Listener cleanup failed');
        }
      ]);
    }

    if (update.resource?.case === 'rooms') {
      for (const id of update.removedRoomIds) {
        if (!this.projection.rooms.has(id) && !this.#rooms.loaded(id)) continue;
        this.projection.removeRoom(id);
        this.scrubRemovedRoom(id);
        previousRoomIds.delete(id);
      }
      this.reconcileRoomPermissions(
        update.resource.value.rooms,
        update.cursor ?? undefined,
        update.replaceResource
      );
    }
    this.projection.apply(update);
    const resource = update.resource;
    if (resource) {
      switch (resource.case) {
        case 'server':
          this.serverInfo.applyProjectionProfile(resource.value);
          break;
        case 'viewer': {
          const response = resource.value;
          if (!this.checkingPermissions && viewerAuthorizationLost(previousViewer, response)) {
            this.#emitAuthorityChanged({ lost: true });
          }
          if (!this.currentUser.apply(viewerResponseToState(response).user)) return false;
          break;
        }
        case 'users': {
          // A partial read without presence keeps the known status. A complete
          // replacement, such as the snapshot, which never carries presence,
          // forgets all presence until catch-up reads the users again.
          this.presence.applySnapshot(
            resource.value.users.flatMap((member) =>
              member.user?.id ? [[member.user.id, member.user.presenceStatus] as const] : []
            ),
            update.replaceResource,
            presenceReadVersion
          );
          const members = resource.value.users.map(mapDirectoryMember);
          for (const store of this.#rooms.all('members')) store.updateUsers(members);
          break;
        }
        case 'rooms':
          this.scheduleInvitationExpiry();
          // A partial response cannot restore other rooms that are waiting
          // for a permission check, even if they were previously visible.
          for (const room of resource.value.rooms) {
            const roomId = room.room?.id;
            if (!roomId) continue;
            if (room.viewerState?.isMember === false)
              this.clearRoomAccess(roomId, false, room.viewerState.invitation?.id);
            else if (room.viewerState?.isMember === true) this.restoreRoomAccess(roomId);
          }
          for (const roomId of previousRoomIds) {
            if (!this.projection.rooms.has(roomId)) this.scrubRemovedRoom(roomId);
          }
          break;
        case 'activeCalls':
          this.#confirmedEmptyCalls = this.projection.activeCalls.length
            ? undefined
            : this.projection.activeCalls;
          break;
        case 'roomGroups':
          break;
        case 'notifications':
          this.notifications.replaceOccurrenceProjection(
            mapNotificationOccurrencePage(resource.value)
          );
          break;
        case undefined:
          break;
      }
    }

    if (sourceEvent?.event.case === 'messagePinned') {
      const pin = sourceEvent.event.value;
      this.#rooms.loaded(pin.roomId)?.pins?.applyRealtimeChange(pin, true, sourceEvent.id);
    } else if (sourceEvent?.event.case === 'messageUnpinned') {
      const pin = sourceEvent.event.value;
      this.#rooms.loaded(pin.roomId)?.pins?.applyRealtimeChange(pin, false, sourceEvent.id);
    }
    if (sourceEvent) {
      this.#currentEventMinimumCursor = update.cursor ?? undefined;
      try {
        this.invalidateRealtimeEvent(sourceEvent);
      } finally {
        this.#currentEventMinimumCursor = undefined;
      }
    }
    return true;
  }

  /** Reauthorize retained resources in place. Permission events do not discard
   * the projection or its cursor. Individual resource owners remove denied data;
   * query observers and permitted route components retain their lifetime.
   */
  private refreshViewerPermissions(update: RealtimeProjectionUpdate): void {
    const check = ++this.#permissionCheckGeneration;
    const generation = this.#realtimeProjectionGeneration;
    this.checkingPermissions = true;
    // Mention-only caches have no directory to reauthorize, but their searches
    // and in-flight responses must still cross this permission boundary.
    for (const members of this.#rooms.all('members')) {
      if (!members.hasRequestedList) members.resetProjectionState();
    }
    const current = () =>
      check === this.#permissionCheckGeneration &&
      generation === this.#realtimeProjectionGeneration;
    // Hosts check their copies, such as cached reads, against the new
    // permissions. Each check completes on its own; see the failure below.
    const listeners = Promise.allSettled(this.#events.permissionsChanged.emit().results);
    // Apply every semantic change before a later check can supersede this one.
    this.#currentEventMinimumCursor = update.cursor ?? undefined;
    try {
      if (update.event) this.invalidateRealtimeEvent(update.event);
    } finally {
      this.#currentEventMinimumCursor = undefined;
    }
    const refresh = (async () => {
      // Drain queued follow-up reads too. Waiting only for the current promises
      // lets a queued, older read overwrite the new authority later.
      await Promise.all(
        [...this.#resourceRefreshes.keys()].map((family) =>
          this.waitForRealtimeResourceRefresh(family)
        )
      );
      if (!current()) return;
      const families = [
        'viewer',
        'rooms',
        'roomGroups',
        'motd',
        'runtimeConfig',
        'notifications',
        'activeCalls'
      ] as const;
      const reads = await Promise.allSettled(
        families.map(async (family) => {
          // A directory can be released while its individual rooms still
          // need authorization. Retry with the new scope before committing.
          while (current()) {
            const demand = this.resourceGeneration(family);
            if (demand === undefined) return;
            const valid = () => current() && demand === this.resourceGeneration(family);
            try {
              const ids =
                family === 'rooms' && this.#directory.generation === undefined
                  ? this.accessRoomIds()
                  : undefined;
              const resources = ids
                ? await this.#realtimeResources.readRooms(ids, update.cursor ?? undefined)
                : await this.#realtimeResources.read(family, update.cursor ?? undefined);
              if (!valid()) {
                if (family === 'rooms') continue;
                return;
              }
              batch(() => {
                for (const resource of resources) {
                  this.publishProjectionUpdate(
                    new RealtimeProjectionUpdate({
                      resource: this.limitRoomRows(resource),
                      cursor: update.cursor
                    })
                  );
                }
              });
              return;
            } catch (error) {
              if (!valid()) {
                if (family === 'rooms') continue;
                return;
              }
              this.clearFailedPermissionResource(family);
              throw error;
            }
          }
        })
      );
      if (!current()) return;
      const listenerResults = await listeners;
      if (!current()) return;
      this.invalidateUniversalMembership();
      await Promise.all(
        this.accessibleMemberStores().map((store) => store.refresh({ reauthorize: true }))
      );
      // Each cache must complete its own check before a partial failure is
      // reported to the cursor owner for retry.
      const failure = [...reads, ...listenerResults].find((result) => result.status === 'rejected');
      if (failure?.status === 'rejected') throw failure.reason;
    })()
      .catch((error) => {
        // A failed read retries through normal cursor reconciliation. Retain the
        // shell and unaffected data; never request a new permission snapshot.
        if (current()) this.#reconciliationError ??= error;
      })
      .finally(() => {
        if (current()) {
          this.checkingPermissions = false;
          this.loadPendingRoomMembers();
        }
        this.#projectionReconciliations.delete(refresh);
      });
    this.#projectionReconciliations.add(refresh);
  }

  /** Read and posting changes require fresh message content and reply capabilities. */
  private reconcileRoomPermissions(
    rooms: RoomWithViewerState[],
    cursor?: string,
    replace = true
  ): void {
    const nextRooms = new Map(rooms.map((room) => [room.room?.id, room]));
    const ids = replace
      ? new Set([...this.#rooms.roomIds(), ...this.projection.rooms.keys()])
      : new Set(rooms.flatMap((room) => (room.room?.id ? [room.room.id] : [])));
    for (const roomId of ids) {
      const next = nextRooms.get(roomId);
      if (!next?.viewerState?.isMember) {
        this.clearRoomAccess(roomId, false, next?.viewerState?.invitation?.id);
        continue;
      }
      const previous = this.projection.rooms.get(roomId);
      const messageAccess = (room: RoomWithViewerState | undefined) =>
        [
          'message.read',
          'message.read-interactions',
          'message.post',
          'message.post-in-thread',
          'message.post-in-interactions'
        ]
          .map(
            (permission) =>
              room?.viewerState?.permissions.some(
                (grant) => grant.permission === permission && grant.granted
              ) ?? false
          )
          .concat(!!room?.viewerState?.canReadAssignedThreads)
          .join(',');
      const canReadAllMessages = next.viewerState.permissions.some(
        (grant) => grant.permission === 'message.read' && grant.granted
      );
      // Snapshot catch-up owns the first full-access timeline read.
      if (
        !previous &&
        canReadAllMessages &&
        (this.#realtimeSnapshotPending ||
          (this.#onDemand &&
            !this.#directory.ready &&
            !this.#rooms.timelines(roomId).some((timeline) => timeline.needsAccessRestore)))
      )
        continue;
      const cleared = this.#rooms.timelines(roomId).some((timeline) => timeline.needsAccessRestore);
      if (
        previous &&
        !cleared &&
        previous.room?.groupId === next.room?.groupId &&
        messageAccess(previous) === messageAccess(next)
      ) {
        const bypassesSlowMode = (room: RoomWithViewerState) =>
          room.viewerState?.permissions.some(
            (grant) =>
              grant.granted &&
              (grant.permission === 'room.manage' || grant.permission === 'message.manage')
          ) ?? false;
        if (bypassesSlowMode(previous) !== bypassesSlowMode(next)) {
          // Losing an exemption activates the last successful post in each
          // thread. Refresh deadlines without clearing readable messages.
          this.#timelines.refreshWindows(roomId, null, false, cursor);
        }
        continue;
      }
      // Rebuild only affected plaintext stores. Their owners and surrounding
      // page stay mounted, and their request generations fence old responses.
      if (!cleared) {
        this.clearRoomMessageAccess(roomId);
        this.#emitRoomAccessLost({ roomId, messagesOnly: true, removed: false });
      }
      this.restoreRoomAccess(roomId);
      const generation = this.#realtimeProjectionGeneration;
      for (const store of this.#rooms.timelines(roomId)) {
        this.trackProjectionReconciliation(
          store.hydrateRealtimeProjection(
            cursor ?? '',
            () => generation === this.#realtimeProjectionGeneration
          ),
          generation
        );
      }
    }
  }

  /** Refresh invitation visibility at its deadline, including while the room is idle. */
  private scheduleInvitationExpiry(): void {
    clearTimeout(this.#invitationExpiryTimer);
    this.#invitationExpiryTimer = undefined;
    if (this.#disposed) return;
    let deadline = Infinity;
    for (const room of this.projection.rooms.values()) {
      const expiry = room.viewerState?.invitation?.expiresAt?.toDate().getTime();
      if (expiry !== undefined) deadline = Math.min(deadline, expiry);
    }
    if (!Number.isFinite(deadline)) return;
    const generation = this.#realtimeProjectionGeneration;
    this.#invitationExpiryTimer = setTimeout(
      () => {
        this.#invitationExpiryTimer = undefined;
        if (this.#disposed || generation !== this.#realtimeProjectionGeneration) return;
        for (const [roomId, room] of this.projection.rooms) {
          const expiry = room.viewerState?.invitation?.expiresAt?.toDate().getTime();
          if (!room.viewerState?.isMember && expiry !== undefined && expiry <= Date.now()) {
            this.notifications.clearRoom(roomId);
          }
        }
        // Expiry can change directory and layout visibility without an event.
        this.refreshRealtimeResource('rooms');
        this.refreshRealtimeResource('roomGroups');
      },
      Math.min(2_147_483_647, Math.max(1000, deadline - Date.now() + 50))
    );
  }

  /** Fail closed at the failed resource, without discarding unrelated state. */
  private clearFailedPermissionResource(family: RealtimeResourceFamily): void {
    switch (family) {
      case 'viewer':
        this.projection.viewer = null;
        break;
      case 'rooms':
        this.reconcileRoomPermissions([]);
        this.projection.rooms.clear();
        break;
      case 'roomGroups':
        this.projection.roomGroups = [];
        break;
      case 'motd':
      case 'runtimeConfig': {
        const state = { ...this.projection.serverState };
        delete state[family === 'motd' ? 'motd' : 'runtime'];
        this.projection.serverState = state;
        break;
      }
      case 'notifications':
        this.notifications.resetProjectionState();
        break;
      case 'activeCalls':
        this.projection.activeCalls = [];
        break;
    }
  }
  /**
   * Discard every copy of a deleted account's data. The server does not close
   * the connection for an account deletion, so this is the only purge: profile
   * data, and the messages, files, and pins that the account posted.
   */
  private scrubRemovedUser(userId: string): void {
    this.projection.users.delete(userId);
    for (const [roomId, { members }] of this.#rooms.entries())
      if (members) this.updateRoomMembership(roomId, userId, false);
    for (const store of this.#rooms.all('pendingInvitees'))
      store.remove(userId, this.#currentEventMinimumCursor);
    this.notifications.scrubUser(userId);
    // Each timeline makes the account's messages tombstones at once.
    for (const store of this.#rooms.timelines()) store.scrubUserReferences(userId);
    // File and pin lists have no author IDs. Clear them; an open panel loads again.
    for (const store of this.#rooms.all('files')) store.reset({ rehydrateRetained: true });
    for (const store of this.#rooms.all('pins')) store.reset({ rehydrateRetained: true });
    // Read the loaded timelines again for the server's state: it omits a
    // deleted message that has no replies and keeps others as tombstones.
    this.#timelines.refreshWindows('', null);
    if (!this.#events.userDeleted.emit(userId).complete) this.#privacyCleanupFailed = true;
  }

  private scrubRemovedRoom(roomId: string): void {
    this.clearRoomAccess(roomId, true);
  }

  private ownsRoom(id: string) {
    return !!this.#rooms.loaded(id) || this.#requestedRooms.has(id);
  }

  private accessRoomIds() {
    return new Set([...this.#rooms.roomIds(), ...this.#requestedRooms]);
  }

  /** An eviction or directory release can occur during the RPC. */
  private limitRoomRows(update: RealtimeResourceUpdate) {
    if (update.resource.case !== 'rooms' || this.#directory.generation !== undefined) return update;
    const value = update.resource.value.clone();
    value.rooms = value.rooms.filter((row) => this.ownsRoom(row.room?.id ?? ''));
    return new RealtimeResourceUpdate({
      resource: { case: 'rooms', value },
      replace: update.replace,
      removedRoomIds: update.removedRoomIds.filter((id) => this.ownsRoom(id))
    });
  }

  private projectionDemand(family: RealtimeResourceFamily) {
    switch (family) {
      case 'rooms':
      case 'roomGroups':
        return this.#directory;
      case 'activeCalls':
        return this.#calls;
      case 'motd':
      case 'runtimeConfig':
        return this.#runtime;
    }
  }

  private resourceGeneration(family: RealtimeResourceFamily) {
    if (family === 'notifications') return this.notifications.demandGeneration;
    // Directory generations are nonnegative. Individual room reads use
    // a separate scope and filter evicted IDs when the result arrives.
    if (family === 'rooms' && this.#directory.generation === undefined)
      return this.accessRoomIds().size ? -1 : undefined;
    const handle = this.projectionDemand(family);
    return handle ? handle.generation : 0;
  }

  /** Full reads and targeted room reads share one queue, so responses cannot race.
   * A full read supersedes pending room IDs; later hints queue a follow-up read.
   */
  private refreshRealtimeResource(
    family: RealtimeResourceFamily,
    minimumCursor?: string,
    roomIds?: Set<string>,
    optional = false
  ): void {
    if (family === 'rooms' && this.#directory.generation === undefined) {
      roomIds ??= this.accessRoomIds();
      if (!roomIds.size) return;
    } else if (this.resourceGeneration(family) === undefined) return;
    minimumCursor ??= this.#currentEventMinimumCursor;
    const generation = this.#realtimeProjectionGeneration;
    const pending = this.#pendingResourceRefreshes.get(family);
    this.#pendingResourceRefreshes.set(family, {
      minimumCursor:
        minimumCursor ?? (pending?.generation === generation ? pending.minimumCursor : undefined),
      generation,
      // An event that joins a first load still owns cursor reconciliation.
      optional: optional && (pending?.optional ?? true),
      roomIds:
        pending?.generation === generation
          ? pending.roomIds && roomIds
            ? new Set([...pending.roomIds, ...roomIds])
            : undefined
          : roomIds
    });
    if (this.#resourceRefreshes.has(family)) return;
    // Collect adjacent event frames before reading. Once a read starts, later
    // hints stay pending for a follow-up read at their own minimum boundary.
    let demand: number | undefined;
    let authority: number;
    const refresh = new Promise<void>((resolve) => setTimeout(resolve, 10))
      .then(() => {
        this.requireCurrentRealtimeProjection(generation);
        const queued = this.#pendingResourceRefreshes.get(family);
        authority = this.#permissionCheckGeneration;
        minimumCursor = queued?.minimumCursor;
        if (family === 'rooms' && this.checkingPermissions)
          minimumCursor = this.#latestEventCursor ?? minimumCursor;
        roomIds = queued?.roomIds;
        optional = queued?.optional ?? false;
        demand = this.resourceGeneration(family);
        this.#pendingResourceRefreshes.delete(family);
        if (demand === undefined) return [];
        if (family === 'rooms' && this.#directory.generation === undefined) {
          roomIds = roomIds
            ? new Set([...roomIds].filter((id) => this.ownsRoom(id)))
            : this.accessRoomIds();
          if (!roomIds.size) return [];
        }
        return roomIds
          ? this.#realtimeResources.readRooms(roomIds, minimumCursor)
          : this.#realtimeResources.read(family, minimumCursor);
      })
      .then(async (resources) => {
        this.requireCurrentRealtimeProjection(generation);
        if (demand === undefined || demand !== this.resourceGeneration(family)) {
          // A destination can change scope while loading. Let the queued
          // replacement determine whether the read succeeded.
          return family === 'rooms' && this.#pendingResourceRefreshes.has(family);
        }
        if (family === 'rooms' && authority !== this.#permissionCheckGeneration) {
          // A stale response must not restore cleared messages. Retry through
          // the same queue so directory loads and destination waiters finish.
          this.refreshRealtimeResource(family, this.#latestEventCursor, roomIds, optional);
          return this.#pendingResourceRefreshes.has(family);
        }
        batch(() => {
          for (const resource of resources) {
            this.publishProjectionUpdate(
              new RealtimeProjectionUpdate({
                resource: this.limitRoomRows(resource),
                cursor: minimumCursor
              })
            );
          }
        });
        if (family === 'rooms') {
          await this.hydrateProjectedDMUsers(minimumCursor, generation);
        }
        if (this.#onDemand && !roomIds && demand === this.resourceGeneration(family)) {
          this.projectionDemand(family)?.finish(family);
        }
        return true;
      })
      .catch((error) => {
        if (generation !== this.#realtimeProjectionGeneration) return false;
        if (demand !== this.resourceGeneration(family))
          return family === 'rooms' && this.#pendingResourceRefreshes.has(family);
        if (family === 'rooms' && this.#onDemand) {
          // A full directory read may have absorbed individual lookups.
          for (const id of roomIds ?? this.accessRoomIds()) {
            if (this.#rooms.loaded(id) && !this.projection.rooms.has(id))
              this.#failedRoomReads.add(id);
          }
          if (roomIds && optional)
            console.error('Room access read failed. The next use will retry.');
        }
        if (this.#onDemand && !roomIds) this.projectionDemand(family)?.finish(family, error);
        if (family === 'notifications' && this.notifications.onDemand) {
          this.notifications.loading = false;
          this.notifications.error = error;
        }
        if (optional) return false;
        this.#reconciliationError ??= error;
        console.error(`[server:${this.serverId}] resource refresh failed`, family, error);
        return false;
      })
      .finally(() => {
        this.#resourceRefreshes.delete(family);
        const pending = this.#pendingResourceRefreshes.get(family);
        if (!pending) return;
        this.#pendingResourceRefreshes.delete(family);
        if (pending.generation !== this.#realtimeProjectionGeneration) return;
        this.refreshRealtimeResource(
          family,
          pending.minimumCursor,
          pending.roomIds,
          pending.optional
        );
      });
    this.#resourceRefreshes.set(family, refresh);
  }

  private refreshRealtimeRooms(roomId: string): void {
    if (this.#directory.generation === undefined && !this.ownsRoom(roomId)) return;
    if (roomId) this.refreshRealtimeResource('rooms', undefined, new Set([roomId]));
  }

  private async hydrateProjectedDMUsers(
    minimumCursor?: string,
    generation = this.#realtimeProjectionGeneration,
    requireCurrent = () => this.requireCurrentRealtimeProjection(generation)
  ): Promise<void> {
    requireCurrent();
    const userIds = [...this.projection.rooms.values()].flatMap((room) => room.memberUserIds);
    const missingIds = userIds.filter((userId) => !this.projection.users.has(userId));
    if (missingIds.length === 0) return;
    const presenceReadVersion = this.presence.version;
    // A profile event can finish before this initial participant read.
    const revision = this.projection.users.revision;
    const resources = await this.#realtimeResources.readUsers(missingIds, minimumCursor);
    requireCurrent();
    batch(() => {
      for (const resource of resources) {
        this.publishProjectionUpdate(
          new RealtimeProjectionUpdate({
            resource: this.#onDemand ? this.withoutChangedUsers(resource, revision) : resource
          }),
          presenceReadVersion
        );
      }
    });
  }

  private needsProfile(id: string) {
    return (
      !this.#onDemand ||
      this.#loadUserDirectory ||
      id === this.realtimeViewerId() ||
      this.projection.users.has(id) ||
      this.#pendingUserRefreshIds.has(id) ||
      this.#readingProfiles.has(id) ||
      [...this.projection.rooms.values()].some((room) => room.memberUserIds.includes(id)) ||
      this.#rooms.all('members').some((store) => store.needsProfile(id))
    );
  }

  private refreshRealtimeUsers(
    userIds: Iterable<string>,
    minimumCursor?: string,
    wasCached = false
  ): void {
    for (const userId of userIds)
      if (userId && (wasCached || this.needsProfile(userId)))
        this.#pendingUserRefreshIds.add(userId);
    if (this.#pendingUserRefreshIds.size === 0) return;
    const nextCursor = minimumCursor ?? this.#currentEventMinimumCursor;
    const generation = this.#realtimeProjectionGeneration;
    if (this.#pendingUserRefreshGeneration !== generation) {
      this.#pendingUserRefreshCursor = undefined;
    }
    this.#pendingUserRefreshGeneration = generation;
    if (nextCursor || !this.#pendingUserRefreshCursor) {
      this.#pendingUserRefreshCursor = nextCursor;
    }
    if (this.#userRefresh) return;
    let failedGeneration = generation;
    this.#userRefresh = (async () => {
      while (this.#pendingUserRefreshIds.size > 0) {
        const ids = [...this.#pendingUserRefreshIds];
        this.#pendingUserRefreshIds.clear();
        const cursor = this.#pendingUserRefreshCursor;
        const readGeneration = this.#pendingUserRefreshGeneration;
        this.#pendingUserRefreshCursor = undefined;
        failedGeneration = readGeneration;
        const presenceReadVersion = this.presence.version;
        for (const id of ids) this.#readingProfiles.add(id);
        const resources = await this.#realtimeResources
          .readUsers(ids, cursor)
          .finally(() => this.#readingProfiles.clear());
        this.requireCurrentRealtimeProjection(readGeneration);
        batch(() => {
          for (const resource of resources) {
            this.publishProjectionUpdate(
              new RealtimeProjectionUpdate({ resource }),
              presenceReadVersion
            );
          }
        });
      }
    })()
      .catch((error) => {
        if (failedGeneration !== this.#realtimeProjectionGeneration) return;
        this.#reconciliationError ??= error;
        console.error(`[server:${this.serverId}] user resource refresh failed`, error);
      })
      .finally(() => {
        this.#userRefresh = null;
        if (this.#pendingUserRefreshIds.size > 0) this.refreshRealtimeUsers([]);
      });
  }

  /**
   * Apply a resource that this client read and notify every consumer of the
   * server bus. Give the presence version from before a user read, so a
   * presence change that arrived during the read is kept.
   */
  private publishProjectionUpdate(
    update: RealtimeProjectionUpdate,
    presenceReadVersion?: number
  ): void {
    // Filter before both the local reducer and bus consumers see the response.
    // This covers profile refreshes, DM hydration, and catch-up user batches.
    if (update.resource?.case === 'users' && this.#deletedRealtimeUserIds.size > 0) {
      update = new RealtimeProjectionUpdate({
        resource: new RealtimeResourceUpdate({
          resource: {
            case: 'users',
            value: {
              users: update.resource.value.users.filter(
                (member) => !this.#deletedRealtimeUserIds.has(member.user?.id ?? '')
              )
            }
          },
          replace: update.replaceResource
        })
      });
    }
    // Effects run once, after the update applied, as for transport publishes.
    batch(() => {
      if (this.ingestProjectionEvent(update, presenceReadVersion)) this.#events.update.emit(update);
      this.#realtime.getBus(this.serverId)?.notify(update);
    });
  }

  private invalidateRealtimeEvent(event: RealtimeEvent): void {
    const payload = event.event;
    // Only application listeners consume private clicks. Never cache their documents.
    if (payload.case === 'messageUiInteractionRequested') return;
    if (payload.case === 'messageUiChanged') {
      if (payload.value.presenceChanged)
        this.#timelines.reconcile(payload.value.roomId, payload.value.messageEventId);
      return;
    }
    const rawValue = payload.value as
      { eventId?: string; messageEventId?: string; roomId?: string; userId?: string } | undefined;
    const roomId = rawValue?.roomId ?? '';

    if (payload.case === 'roomInvitationCreated' || payload.case === 'pendingInviteesChanged') {
      const viewer = this.projection.rooms.get(roomId)?.viewerState;
      if (
        viewer?.isMember &&
        viewer.permissions.some((grant) => grant.permission === 'message.read' && grant.granted)
      ) {
        this.#timelines.refreshInvitation(
          roomId,
          payload.case === 'roomInvitationCreated' ? event.id || null : null
        );
      }
    }

    switch (payload.case) {
      case 'roleAssigned':
      case 'roleRevoked': {
        this.invalidateUniversalMembership();
        this.setProjectedUserRole(
          payload.value.userId,
          payload.value.roleName,
          payload.case === 'roleAssigned'
        );
        this.refreshRealtimeUsers([payload.value.userId]);
        return;
      }
      case 'roleDeleted':
        this.invalidateUniversalMembership();
        for (const [userId, member] of this.projection.users) {
          if (member.roles.includes(payload.value.roleName)) {
            this.setProjectedUserRole(userId, payload.value.roleName, false);
          }
        }
        if (!this.#onDemand || this.mentionRoles.status !== 'idle') {
          this.mentionRoles.invalidate();
          void this.mentionRoles.load();
        }
        return;
      case 'roleCreated':
      case 'roleUpdated':
      case 'rolesReordered':
        if (!this.#onDemand || this.mentionRoles.status !== 'idle') {
          this.mentionRoles.invalidate();
          void this.mentionRoles.load();
        }
        return;
      case 'rolePermissionsChanged':
        this.invalidateUniversalMembership();
        return;
      case 'customEmojiCreated':
      case 'customEmojiImageReplaced':
      case 'customEmojiDeleted': {
        if (this.#emojiDemand.generation === undefined) {
          if (this.#currentEventMinimumCursor)
            this.#timelines.refreshEmojiReactions(null, this.#currentEventMinimumCursor);
          return;
        }
        const read = this.customEmojis.change(
          payload.value.customEmojiId,
          this.#currentEventMinimumCursor,
          payload.case === 'customEmojiDeleted' ? payload.value.name : undefined
        );
        if (read) this.trackProjectionReconciliation(read, this.#realtimeProjectionGeneration);
        return;
      }
      case 'userAccountDeleted':
        this.removeDeletedUser(payload.value.userId);
        return;
      case 'userAccountDeactivationChanged':
        this.projection.users.setDeactivated(payload.value.userId, payload.value.deactivated);
        // Deactivation invalidates an outstanding first participant read.
        if (this.#onDemand && !this.projection.users.has(payload.value.userId))
          this.refreshRealtimeUsers([payload.value.userId]);
        return;
      case 'roomDeleted':
        this.projection.removeRoom(payload.value.roomId);
        this.scrubRemovedRoom(payload.value.roomId);
        // A queued read reconciles any older response still in flight.
        this.refreshRealtimeRooms(roomId);
        this.refreshRealtimeResource('roomGroups');
        return;
      case 'userLeftRoom':
        if (event.actorId !== this.realtimeViewerId())
          this.#rooms.loaded(roomId)?.pendingInvitees?.invalidate(event.cursor);
        if (roomId && event.actorId) this.updateRoomMembership(roomId, event.actorId, false);
        if (event.actorId === this.realtimeViewerId() && roomId) {
          // A departing viewer loses access. Do not fetch the leave row after
          // clearing their timeline, even if the room is still mounted.
          this.clearRoomAccess(roomId);
        } else {
          this.#timelines.refreshWindows(roomId, event.id || null);
        }
        // Leaving can retain a visible directory entry with new viewer state.
        this.refreshRealtimeRooms(roomId);
        if (event.actorId === this.realtimeViewerId()) this.refreshRealtimeResource('roomGroups');
        return;
      case 'pendingInviteesChanged':
        this.#rooms.loaded(payload.value.roomId)?.pendingInvitees?.invalidate(event.cursor);
        return;
      case 'roomNoticeChanged':
        this.#rooms.loaded(payload.value.roomId)?.notice?.invalidate(event.cursor);
        return;
      case 'messagePosted':
      case 'messageEdited':
      case 'messageRetracted':
      case 'reactionAdded':
      case 'reactionRemoved':
      case 'messagePinned':
      case 'messageUnpinned':
      case 'assetDeleted': {
        const anchorEventId =
          rawValue?.messageEventId ?? (payload.case === 'messagePosted' ? event.id : null);
        if (payload.case === 'messagePosted') this.#timelines.ingestPost(event);
        if (anchorEventId)
          this.#timelines.reconcile(
            roomId,
            anchorEventId,
            payload.case === 'messagePosted',
            payload.case === 'messagePosted' ? payload.value.threadRootEventId : undefined
          );
        if (payload.case === 'messageRetracted') {
          this.#timelines.retract(
            roomId,
            payload.value.messageEventId,
            event.createdAt?.toDate().toISOString() ?? new Date().toISOString()
          );
        }
        if (payload.case === 'messagePosted') {
          // Posts do not establish viewer attention. Its user-scoped hints arrive
          // after the server applies Badge decisions. Views report reads separately.
          // The projection updates broad reads locally. Only the server knows
          // which threads count toward interaction-only activity.
          const room = this.projection.rooms.get(roomId);
          if (!room || roomActivityAccess(room) === 'interactions')
            this.refreshRealtimeRooms(roomId);
        }
        return;
      }
      case 'assetProcessingStarted':
      case 'assetProcessingSucceeded':
      case 'assetProcessingFailed':
        if (rawValue?.messageEventId) this.#timelines.reconcile(roomId, rawValue.messageEventId);
        return;
      case 'voiceCallParticipantJoined':
      case 'voiceCallParticipantLeft':
        this.refreshRealtimeResource('activeCalls');
        return;
      case 'voiceCallEnded':
        this.#timelines.refreshWindows(payload.value.roomId, event.id || null, true);
        this.refreshRealtimeResource('activeCalls');
        return;
      case 'voiceCallStarted':
        this.#timelines.refreshWindows(payload.value.roomId, event.id || null, true);
        this.refreshRealtimeResource('activeCalls');
        return;
      case 'notificationOccurrencesChanged':
        this.refreshRealtimeResource('notifications');
        return;
      case 'notificationUnreadStateChanged':
        // A self-authored hint can clear existing attention but cannot create it.
        // Post-commit hints also carry the invalidation for Slow Mode deadlines.
        // Occurrence changes have their own hint and must not be inferred here.
        if (
          !event.actorId ||
          event.actorId !== this.realtimeViewerId() ||
          this.roomAttentionMayChange(payload.value.roomId) ||
          (this.projection.rooms.get(payload.value.roomId)?.room?.slowModeSeconds ?? 0) > 0
        ) {
          this.refreshRealtimeRooms(roomId);
        }
        return;
      case 'roomInvitationCreated':
      case 'roomInvitationAccepted':
      case 'roomInvitationDeclined':
      case 'roomCreated':
      case 'roomUpdated':
      case 'roomArchived':
      case 'roomUnarchived':
      case 'roomUniversalChanged':
      case 'roomSlowModeChanged':
      case 'roomThreadingModeChanged':
      case 'roomMembershipEventsVisibilityChanged':
      case 'roomDefaultChanged':
      case 'roomFormatChanged':
      case 'userJoinedRoom': {
        const invitees = this.#rooms.loaded(roomId)?.pendingInvitees;
        if (payload.case === 'userJoinedRoom' && event.actorId) {
          invitees?.remove(event.actorId, event.cursor);
        } else if (
          payload.case === 'roomArchived' ||
          (payload.case === 'roomUniversalChanged' && payload.value.universal)
        ) {
          invitees?.reset();
        } else if (
          payload.case === 'roomInvitationCreated' ||
          payload.case === 'roomInvitationAccepted' ||
          payload.case === 'roomInvitationDeclined' ||
          payload.case === 'roomUnarchived' ||
          payload.case === 'roomUniversalChanged'
        ) {
          invitees?.invalidate(event.cursor);
        }
        if (payload.case === 'roomUniversalChanged' && roomId) {
          this.invalidateRoomMembership(roomId);
          // Effective membership can expose a call that started before access,
          // and hide or show stored notifications.
          this.refreshRealtimeResource('activeCalls');
          this.refreshRealtimeResource('notifications');
        }
        if (payload.case === 'userJoinedRoom') {
          if (roomId && event.actorId) {
            this.updateRoomMembership(roomId, event.actorId, true);
            this.refreshRealtimeUsers([event.actorId]);
            if (event.actorId === this.realtimeViewerId()) {
              this.refreshRealtimeResource('activeCalls');
            }
          }
          this.#timelines.refreshWindows(roomId, event.id || null);
        }
        if (payload.case === 'roomThreadingModeChanged') {
          this.#timelines.refreshWindows(roomId, event.id || null);
        }
        if (payload.case === 'roomSlowModeChanged') {
          // A settings event is not an anchor in any thread timeline.
          this.#timelines.refreshWindows(roomId, null);
        }
        if (payload.case === 'roomCreated' || payload.case === 'roomUniversalChanged') {
          // Membership and initial layout discovery still use a complete snapshot.
          this.refreshRealtimeResource('rooms');
        } else this.refreshRealtimeRooms(roomId);
        if (
          [
            'roomCreated',
            'roomUniversalChanged',
            'roomArchived',
            'roomUnarchived',
            'roomInvitationCreated',
            'roomInvitationAccepted',
            'roomInvitationDeclined'
          ].includes(payload.case) ||
          (payload.case === 'userJoinedRoom' && event.actorId === this.realtimeViewerId())
        ) {
          // These events can change which entries are visible in the layout.
          this.refreshRealtimeResource('roomGroups');
        }
        return;
      }
      case 'roomLayoutChanged':
        // A move changes the group of a room, and thus its inherited permissions.
        // The event has no room ID, so read everything that these can change.
        this.refreshRealtimeResource('roomGroups');
        this.refreshRealtimeResource('rooms');
        this.refreshRealtimeResource('notifications');
        return;
      case 'serverProfileChanged':
        this.refreshRealtimeResource('server');
        return;
      case 'serverMotdChanged':
        this.refreshRealtimeResource('motd');
        return;
      case 'userProfileChanged':
      case 'userAccountCreated':
        if (rawValue?.userId) {
          const needed = this.needsProfile(rawValue.userId);
          this.projection.users.invalidate(rawValue.userId);
          if (needed) this.refreshRealtimeUsers([rawValue.userId], undefined, true);
        }
        if (payload.case === 'userAccountCreated' && rawValue?.userId) {
          this.invalidateUniversalMembership();
        }
        return;
      case 'viewerPreferencesChanged':
        this.refreshRealtimeResource('viewer');
        // Viewer preferences can affect every room.
        this.refreshRealtimeResource('rooms');
        if (this.accountId) this.refreshRealtimeUsers([this.accountId]);
        return;
      case 'roomReadStateChanged':
        if (payload.value.serverWide) {
          this.reconcileReadState({ scope: 'server' });
          return;
        }
        this.reconcileReadState({
          roomId,
          scope: payload.value.includesThreads ? 'roomAndThreads' : 'room'
        });
        return;
      case 'threadCreated':
        this.#timelines.reconcile(roomId, payload.value.threadRootEventId);
        return;
      case 'threadViewerStateChanged': {
        this.#timelines.setThreadFollowState(
          roomId,
          payload.value.threadRootEventId,
          payload.value.isFollowing
        );
        this.reconcileThreadRead(roomId, payload.value.threadRootEventId);
        return;
      }
      default:
        return;
    }
  }

  /** Replace a projected user with a copy that has, or does not have, one role. */
  private setProjectedUserRole(userId: string, roleName: string, assigned: boolean): void {
    const member = this.projection.users.get(userId);
    if (!member) return;
    const updated = member.clone();
    updated.roles = updated.roles.filter((role) => role !== roleName);
    if (assigned) updated.roles.push(roleName);
    this.projection.users.set(userId, updated);
  }

  /**
   * Show a message change that this client made before its realtime event
   * arrives. See {@link TimelineSync.applyLocalMutation}.
   */
  applyLocalMessageMutation(roomId: string, eventId: string, kind: LocalMessageMutation): void {
    this.#timelines.applyLocalMutation(roomId, eventId, kind);
  }

  /** Keep the durable cursor behind every ConnectRPC read caused by its event. */
  private trackProjectionReconciliation(refresh: Promise<unknown>, generation: number): void {
    const tracked = refresh
      .then(() => undefined)
      .catch((error) => {
        if (generation !== this.#realtimeProjectionGeneration) return;
        this.#reconciliationError ??= error;
      })
      .finally(() => {
        this.#projectionReconciliations.delete(tracked);
      });
    this.#projectionReconciliations.add(tracked);
  }

  /** Clear every mirror whose authority was invalidated by a reset frame. */
  private resetProjectionMirrors(): boolean {
    this.#directorySuppliedUsers = false;
    this.#unconfirmedDirectoryUserIds.clear();
    this.#userSyncCursor = null;
    const complete = runResetHandlers([
      () => this.projection.users.clear(),
      () => this.presence.clear(),
      ...this.#rooms.resetHandlers(),
      () => this.mentionRoles.invalidate(),
      () => this.notifications.resetProjectionState()
    ]);
    return complete;
  }

  /**
   * Resolved member rows for DM presentation outside the room member store.
   * Deleted participants resolve to deleted placeholders.
   */
  projectedMembersForRoom(roomId: string): RoomMember[] {
    const memberIds = this.projection.rooms.get(roomId)?.memberUserIds ?? [];
    return memberIds.flatMap((userId) => directMessageParticipant(this.projection, userId));
  }

  /**
   * Whether the server ended the viewer's session, for example because it
   * rejected or revoked the token. Reactive.
   */
  get sessionEnded(): boolean {
    if (this.#disposed) return false;
    return this.#getSession().reauthRequiredAt !== null;
  }

  /**
   * Whether this server uses cookie auth (origin) vs bearer auth (remote).
   * Read from the live registered server so it stays correct if the token
   * field is ever updated.
   */
  get #cookieAuth(): boolean {
    return this.#originServer && this.#getSession().token === null;
  }

  /**
   * Whether this server currently has an authenticated user.
   * - Cookie auth (origin): true when the current account is verified.
   * - Bearer auth (remote): true when an access token is registered.
   */
  get isAuthenticated(): boolean {
    if (this.#getSession().reauthRequiredAt !== null) return false;
    if (this.#cookieAuth) {
      return (
        this.currentUser.user != null &&
        this.currentUser.verifiedUserId === this.currentUser.user.id
      );
    }
    return this.#getSession().token != null;
  }

  /**
   * The viewer to use when this store interprets realtime events: the
   * projection viewer, then the accepted account, then the saved session ID.
   */
  private realtimeViewerId(): string | null {
    return this.projectionViewerId ?? this.viewerId;
  }

  /**
   * Remove the viewer from a room's projected call after this client's join
   * attempt failed, before the server reports it.
   */
  handleVoiceCallJoinFailed(roomId: string): void {
    const currentUserId = this.projectionViewerId;
    if (currentUserId) this.projection.removeCallParticipant(roomId, currentUserId);
  }

  /** Clean up resources. */
  dispose(): void {
    this.#emptyCalls = undefined;
    // Listeners release their copies and media first; a failing listener
    // does not stop the privacy cleanup below.
    this.#events.dispose.emit();
    this.#disposed = true;
    this.notifications.dispose();
    for (const demand of [this.#directory, this.#runtime, this.#calls, this.#emojiDemand])
      demand.dispose();
    if (this.#onDemand) {
      this.projection.reset();
      this.#directory.reset();
      this.#runtime.reset();
      this.#calls.reset();
    }
    clearTimeout(this.#invitationExpiryTimer);
    this.#realtime.getBus(this.serverId)?.clearReducer(this.realtimeProjectionHandler);
    this.customEmojis.reset();
    this.currentUser.reset();
    this.#timelines.reset();
    this.forgetUserDirectory();
    this.projection.users.clear();
    // In-flight destination and realtime reads must not revive a retired store.
    this.#realtimeProjectionGeneration++;
    this.#permissionCheckGeneration++;
    this.checkingPermissions = false;
    this.#serverConnection.invalidatePrivateData();
    clearUserStores(this.serverId);
    this.#rooms.dispose();
    this.presence.clear();
    this.realtimeSync.reset();
    this.#events.clear();
  }
}

/**
 * The rows of a user resource in the form of the device copy: user ID and
 * serialized row. A stored row has no presence, because presence is not
 * current when the copy is read again.
 */
function storedUserDirectoryRows(
  update: RealtimeResourceUpdate
): Array<readonly [string, Uint8Array]> {
  if (update.resource.case !== 'users') return [];
  return update.resource.value.users.flatMap((member) => {
    if (!member.user?.id) return [];
    const stored = member.clone();
    stored.user!.presenceStatus = PresenceStatus.UNSPECIFIED;
    return [[member.user.id, stored.toBinary()] as const];
  });
}
