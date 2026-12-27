import { ReactiveMap, ReactiveSet, batch, computed, signal } from '../../reactivity/index.js';
import {
  isMessagePostedEvent,
  TimelineEventKind,
  timelineEventKind,
  type MessagePostedPayload,
  type TimelineEventPayload,
  type TimelineEventView
} from '../../timeline/timelineEvents.js';
import {
  createRoomTimelineAPI,
  type EventConnectionPage,
  type RoomTimelineAPI
} from '../../api/roomTimeline.js';
import { isRootRoomEvent } from './filters.js';
import type { ServerConnection } from '../../server/serverConnection.js';
import {
  Code,
  ConnectError,
  isConnectCode,
  isDeniedOrMissing,
  StaleResponseError
} from '../../api/connect.js';
import { MessageTimelineSource } from './MessageTimelineSource.js';
import { OptimisticMutationRegistry } from '../../util/optimisticMutations.js';
import {
  beginOptimisticReaction as beginOptimisticReactionPatch,
  clearOptimisticReactionsForEvent,
  type OptimisticReactionAction,
  type OptimisticReactionHandle
} from './optimisticReactions.js';
import {
  beginOptimisticThreadFollow as beginOptimisticThreadFollowPatch,
  clearOptimisticThreadFollowForEvent,
  type OptimisticThreadFollowHandle
} from './optimisticThreadFollow.js';
import { debugLog } from '../../util/debugLog.js';

/** Messages requested per timeline page. */
export const PAGE_SIZE = 50;
/** Messages to backfill before an initial room window is considered filled. */
const INITIAL_ROOM_MESSAGE_BACKFILL_TARGET = 10;
/**
 * A room window that follows the latest event drops its oldest rows when it
 * holds more events than this. Without a limit, a room that stays open for
 * days keeps every live event, and each change costs time per retained row.
 */
export const FOLLOWING_WINDOW_TRIM_THRESHOLD = 500;
/** Events that a trimmed following window keeps, at least. */
export const FOLLOWING_WINDOW_RETAINED = 300;
/** Retained messages that {@link MessagesStore.loadMore} tries as an anchor after a trim. */
const TRIM_ANCHOR_ATTEMPTS = 3;

export type {
  OptimisticReactionAction,
  OptimisticReactionHandle,
  OptimisticReactionServerSummary
} from './optimisticReactions.js';
export type { OptimisticThreadFollowHandle } from './optimisticThreadFollow.js';

type RoomDeletedPayload = Extract<
  TimelineEventPayload,
  { kind: typeof TimelineEventKind.RoomDeleted }
>;

/** The timeline that a {@link MessagesStore} owns: a room, or one thread in it. */
export type MessageTimelineTarget = {
  roomId: string;
  /** The thread root event ID, or null for the room timeline. */
  threadRootEventId?: string | null;
};

/** Where a host shows a timeline: the event at the top of its view. */
export type TimelineAnchor = {
  eventId: string;
  /** Whether newer events exist after the window that a reset loaded around the anchor. */
  hasNewer?: boolean;
};

/** The result of {@link MessagesStore.jumpToMessage}. */
export type JumpResult =
  /** The event is in the window. */
  | { status: 'shown' }
  /** The window was replaced with the page around the event. */
  | { status: 'loaded'; hasNewer: boolean; hasOlder: boolean }
  /** The event cannot be loaded. */
  | { status: 'missing' }
  /** A newer jump or a route boundary superseded this jump. */
  | { status: 'superseded' };

/** The result of {@link MessagesStore.loadNewer}. */
export type LoadNewerResult =
  /** A newer page was read. `hasNewer` tells whether another read can continue after it. */
  | { status: 'loaded'; hasNewer: boolean }
  /** The read failed; nothing changed. */
  | { status: 'failed' }
  /** Nothing was applied: no newer page exists, or the caller declined the result. */
  | { status: 'declined' }
  /** A jump or reset replaced the window during the read; nothing was applied. */
  | { status: 'superseded' };

export type RefreshCurrentWindowResult = {
  hasOlder: boolean;
  hasNewer: boolean;
  refreshed: boolean;
  changed: boolean;
};

function eventCacheKey(roomId: string, eventId: string): string {
  return `${roomId}\u0000${eventId}`;
}

function eventFingerprint(event: TimelineEventView): string {
  return JSON.stringify(event);
}

function sameEventList(a: readonly TimelineEventView[], b: readonly TimelineEventView[]): boolean {
  if (a.length !== b.length) return false;
  return a.every((event, i) => {
    const other = b[i];
    return (
      other !== undefined &&
      event.id === other.id &&
      eventFingerprint(event) === eventFingerprint(other)
    );
  });
}

/** Thread fields can refresh without replacing message content or reactions. */
function threadSummary(payload: MessagePostedPayload) {
  return {
    threadExists: payload.threadExists,
    replyCount: payload.replyCount,
    lastReplyAt: payload.lastReplyAt,
    threadParticipantCount: payload.threadParticipantCount,
    threadParticipants: payload.threadParticipants,
    viewerIsFollowingThread: payload.viewerIsFollowingThread,
    viewerHasUnreadThread: payload.viewerHasUnreadThread
  };
}

/**
 * Fingerprint events by ID. With `ids`, fingerprint only those events: a
 * realtime reconciliation must not serialize the whole retained timeline.
 */
function snapshotEventFingerprints(
  events: Iterable<TimelineEventView | null>,
  ids?: ReadonlySet<string>
): Map<string, string> {
  const fingerprints = new Map<string, string>();
  for (const event of events) {
    if (event && (!ids || ids.has(event.id))) fingerprints.set(event.id, eventFingerprint(event));
  }
  return fingerprints;
}

function skippedRefreshResult(): RefreshCurrentWindowResult {
  return { hasOlder: false, hasNewer: false, refreshed: false, changed: false };
}

/**
 * Remove the data of a deleted account from one timeline row. A message that
 * the account posted becomes a tombstone at `deletedAt`: the server deleted
 * its content, and the client must not keep a copy.
 */
function scrubUserFromEvent(
  event: TimelineEventView,
  userId: string,
  deletedAt: string
): TimelineEventView {
  const scrubActor = event.actorId === userId || event.actor?.id === userId;
  const payload = event.event;
  if (
    payload.kind === TimelineEventKind.RoomInvitationCreated &&
    payload.recipient?.id === userId
  ) {
    return { ...event, event: { ...payload, recipient: null } };
  }
  if (payload.kind === TimelineEventKind.UserJoinedRoom && payload.addedBy?.id === userId) {
    return { ...event, event: { ...payload, addedBy: null } };
  }
  if (payload.kind === TimelineEventKind.UserLeftRoom && payload.removedBy?.id === userId) {
    return { ...event, event: { ...payload, removedBy: null } };
  }
  if (!isMessagePostedEvent(payload)) {
    return scrubActor ? { ...event, actor: null, actorResolution: 'deleted' } : event;
  }
  if (scrubActor && !payload.deletedAt) {
    return scrubUserFromEvent(
      {
        ...event,
        event: { ...payload, body: null, attachments: [], linkPreview: null, deletedAt }
      },
      userId,
      deletedAt
    );
  }

  const threadParticipants = payload.threadParticipants.filter(
    (participant) => participant.id !== userId
  );
  let reactionsChanged = false;
  const reactions = payload.reactions.map((reaction) => {
    const users = reaction.users.filter((user) => user.id !== userId);
    if (users.length === reaction.users.length) return reaction;
    reactionsChanged = true;
    return { ...reaction, users };
  });
  const participantsChanged = threadParticipants.length !== payload.threadParticipants.length;
  if (!scrubActor && !participantsChanged && !reactionsChanged) return event;

  return {
    ...event,
    actor: scrubActor ? null : event.actor,
    actorResolution: scrubActor ? 'deleted' : event.actorResolution,
    event: {
      ...payload,
      threadParticipants,
      reactions
    }
  };
}

function isRoomDeletedPayload(event: TimelineEventView['event']): event is RoomDeletedPayload {
  return timelineEventKind(event) === TimelineEventKind.RoomDeleted;
}

function roomTimelineFromServerConnection(serverConnection: ServerConnection): RoomTimelineAPI {
  return serverConnection.getAPI(createRoomTimelineAPI);
}

/**
 * Message store for both the main room timeline and a single thread pane.
 * Room history uses the protobuf ConnectRPC timeline API when available;
 * thread history requires that path. Lifecycle, pagination, refetch, and
 * authoritative projection ingestion behavior stays shared across both scopes.
 */
export class MessagesStore {
  readonly #threadPermissions = signal<EventConnectionPage['threadPermissions']>(undefined);

  /** Summary-only responses omit grants and must not clear the last thread read. */
  get threadPermissions(): EventConnectionPage['threadPermissions'] {
    return this.#threadPermissions.get();
  }

  readonly #threadSlowModeDeadline = signal<string | null | undefined>(undefined);
  /** Current viewer deadline from a thread read or an authorized live row. */
  get threadSlowModeNextPostAt(): string | null | undefined {
    return this.#threadSlowModeDeadline.get();
  }
  readonly #eventsSignal = signal<TimelineEventView[]>([]);
  /**
   * The loaded rows in display order. Observers track the array reference:
   * every change assigns a new array, and rows are never mutated in place.
   */
  get events(): TimelineEventView[] {
    return this.#eventsSignal.get();
  }
  set events(value: TimelineEventView[]) {
    this.#eventsSignal.set(value);
  }
  readonly #isInitialLoadingSignal = signal(true);
  get isInitialLoading() {
    return this.#isInitialLoadingSignal.get();
  }
  set isInitialLoading(value) {
    this.#isInitialLoadingSignal.set(value);
  }
  readonly #isLoadingMoreSignal = signal(false);
  get isLoadingMore() {
    return this.#isLoadingMoreSignal.get();
  }
  set isLoadingMore(value) {
    this.#isLoadingMoreSignal.set(value);
  }
  readonly #hasReachedStartSignal = signal(false);
  get hasReachedStart() {
    return this.#hasReachedStartSignal.get();
  }
  set hasReachedStart(value) {
    this.#hasReachedStartSignal.set(value);
    // No older page is missing.
    if (value) this.#olderPageErrorSignal.set(null);
  }
  /**
   * The anchor that a reset or a failed jump kept. After a reset, the
   * replacement window loads around it. The host restores its view there and
   * then calls {@link completeRecovery}.
   * Only the event ID is kept, never message content. Reactive.
   */
  readonly #recoveryAnchorSignal = signal<TimelineAnchor | null>(null);
  get recoveryAnchor(): TimelineAnchor | null {
    return this.#recoveryAnchorSignal.get();
  }
  #anchor: string | null = null;

  /**
   * Report the event at the top of the host's view, or null when the view
   * follows the latest event. A reset reloads the window around it. Returns
   * false, and keeps the previous anchor, while the store loads or recovers.
   */
  setAnchor(eventId: string | null): boolean {
    if (this.isInitialLoading || this.recoveryAnchor) return false;
    this.#anchor = eventId;
    return true;
  }

  /** Forget the anchor, for example when the host's view unmounts. */
  clearAnchor(): void {
    this.#anchor = null;
    this.#recoveryAnchorSignal.set(null);
  }

  /** Ask the host to return its view to the anchor, unless it already recovers one. */
  #recoverAnchor(): void {
    if (!this.recoveryAnchor && this.#anchor) {
      this.#recoveryAnchorSignal.set({ eventId: this.#anchor });
    }
  }

  /** The host restored its view at the {@link recoveryAnchor}. */
  completeRecovery(): void {
    this.#recoveryAnchorSignal.set(null);
  }

  private readonly roomTimeline: RoomTimelineAPI;
  /** The room or thread timeline that this store owns for its whole lifetime. */
  private readonly source: MessageTimelineSource;
  private seenIds = new Set<string>();
  private previewEvents = new ReactiveMap<string, TimelineEventView | null>();
  private pendingPreviewFetches = new ReactiveMap<string, Promise<void>>();
  /** Deleted accounts, with the time at which this store learned of the deletion. */
  private scrubbedUserIds = new ReactiveMap<string, string>();
  private messageTombstones = new ReactiveMap<string, string>();
  private removedMessageEventIds = new ReactiveSet<string>();
  private oldestCursor: string | undefined;
  private newestCursor: string | undefined;
  /**
   * The oldest message that a trim kept. Page cursors are opaque, so a trim
   * cannot make a cursor for the new start of the window. The next
   * {@link loadMore} reads around this message instead, and continues with
   * the cursor of that read. Null when the window was not trimmed.
   */
  #trimAnchor: string | null = null;
  private optimisticReactions = new OptimisticMutationRegistry();
  private optimisticThreadFollows = new OptimisticMutationRegistry();

  /** Increments on every load kickoff. Async callbacks compare against
   *  it via {@link isStale} to discard results from superseded loads. */
  #loadId = 0;
  /** The latest {@link refreshCurrentWindow} read and the load that it started. */
  #refreshRead: { loadId: number; read: Promise<RefreshCurrentWindowResult> } | null = null;
  #jumpId = 0;
  #windowId = 0;
  #previewGeneration = 0;

  // `isCurrent` derives from the signals below. Store methods read them with
  // `peek()`, so a host that creates a store inside a reactive read does not
  // subscribe to internal state that the same call then writes.
  readonly #pendingAuthoritativeLoadIdSignal = signal<number | null>(null);
  get #pendingAuthoritativeLoadId(): number | null {
    return this.#pendingAuthoritativeLoadIdSignal.peek();
  }
  set #pendingAuthoritativeLoadId(value: number | null) {
    this.#pendingAuthoritativeLoadIdSignal.set(value);
  }
  readonly #pendingJumpIdSignal = signal<number | null>(null);
  get #pendingJumpId(): number | null {
    return this.#pendingJumpIdSignal.peek();
  }
  set #pendingJumpId(value: number | null) {
    this.#pendingJumpIdSignal.set(value);
  }
  /** True when the retained window is historical or its latest window read failed. */
  readonly #needsLatestWindowSignal = signal(false);
  get #needsLatestWindow(): boolean {
    return this.#needsLatestWindowSignal.peek();
  }
  set #needsLatestWindow(value: boolean) {
    this.#needsLatestWindowSignal.set(value);
  }
  readonly #projectionAccessRevokedSignal = signal(false);
  get #projectionAccessRevoked(): boolean {
    return this.#projectionAccessRevokedSignal.peek();
  }
  set #projectionAccessRevoked(value: boolean) {
    this.#projectionAccessRevokedSignal.set(value);
  }
  readonly #disposedSignal = signal(false);
  /** The read of the latest authoritative load; see {@link refreshCurrentWindow}. */
  #authoritativeRead: { loadId: number; read: Promise<boolean>; anchored: boolean } | null = null;

  readonly #loadErrorSignal = signal<unknown>(null);
  /**
   * The error of the latest failed window read, or null. A read fails, for
   * example, when the server is unreachable, the viewer cannot read the
   * timeline, or the thread root does not exist. Loss of room access sets a
   * `PermissionDenied` error without a read. The next latest-window read, or
   * a jump that replaces the window, clears it.
   * Call {@link restoreLatestWindow} to read again after a failed read; after
   * access loss, the store reads again when access returns. Reactive.
   */
  get loadError(): unknown {
    return this.#loadErrorSignal.get();
  }

  readonly #olderPageErrorSignal = signal<unknown>(null);
  /**
   * The error of the latest failed {@link loadMore}, or null. It stays during
   * another attempt. It clears when its page is no longer the next one: that
   * page loaded, or the edge of the window changed. Reactive.
   */
  get olderPageError(): unknown {
    return this.#olderPageErrorSignal.get();
  }

  readonly #newerPageErrorSignal = signal<unknown>(null);
  /** The error of the latest failed {@link loadNewer}, or null; see {@link olderPageError}. */
  get newerPageError(): unknown {
    return this.#newerPageErrorSignal.get();
  }

  /** Page errors belong to the edges of one window. */
  #clearPageErrors(): void {
    this.#olderPageErrorSignal.set(null);
    this.#newerPageErrorSignal.set(null);
  }

  /**
   * True when the retained window is historical or its latest read failed.
   * A pending jump or reconnect read alone does not change this value.
   * Use {@link isCurrent} to wait until the latest window is ready. Reactive.
   */
  get needsLatestWindow(): boolean {
    return this.#needsLatestWindowSignal.get();
  }

  readonly #isCurrent = computed(
    () =>
      !this.#disposedSignal.get() &&
      !this.isInitialLoading &&
      this.loadError === null &&
      this.#pendingAuthoritativeLoadIdSignal.get() === null &&
      this.#pendingJumpIdSignal.get() === null &&
      !this.needsLatestWindow &&
      !this.#projectionAccessRevokedSignal.get()
  );
  /**
   * True when the window shows the latest events and realtime delivery keeps
   * it current: its latest window read succeeded, and no read, reconnect
   * reload, or jump is pending. While the realtime connection is down, the
   * window shows the state of the last delivered event. False while the store
   * loads, after a read fails ({@link loadError}), while it shows a historical
   * window, after room access is lost, and after {@link dispose}. Older pages
   * can still be missing; see {@link hasReachedStart}. Reactive.
   */
  get isCurrent(): boolean {
    return this.#isCurrent.get();
  }

  /**
   * Create the store for one room or thread timeline and start its first read.
   * The timeline cannot change later; each room and thread gets its own store.
   */
  constructor(
    serverConnection: ServerConnection,
    private readonly getCurrentUserId: () => string | null,
    target: MessageTimelineTarget,
    roomTimeline?: RoomTimelineAPI
  ) {
    this.roomTimeline = roomTimeline ?? roomTimelineFromServerConnection(serverConnection);
    this.source = target.threadRootEventId
      ? MessageTimelineSource.thread(this.roomTimeline, target.roomId, target.threadRootEventId)
      : MessageTimelineSource.room(this.roomTimeline, target.roomId);
    void this.resetAndFetchLatest();
  }

  private get scope() {
    return this.source.scope;
  }

  private get roomId() {
    return this.source.roomId;
  }

  private get threadRootEventId() {
    return this.source.threadRootEventId ?? '';
  }

  /**
   * True after {@link dispose}. A disposed store gets no more realtime updates,
   * and it is never current. A host that keeps a store across a long wait, for
   * example a wait for {@link isCurrent}, gets a new store from its registry
   * when this becomes true. Reactive.
   */
  get isDisposed(): boolean {
    return this.#disposedSignal.get();
  }

  /** Tear down lifecycle listeners. Idempotent. A disposed store is never current. */
  dispose(): void {
    this.#disposedSignal.set(true);
    // Invalidate every outstanding async read before its owner drops the
    // store. Server-event replay itself is managed by the singleton event bus.
    this.startLoad();
    this.invalidatePendingPreviewFetches();
  }

  /** Root-level events only (excludes thread replies). */
  get rootEvents(): TimelineEventView[] {
    const events = this.events;
    return this.source.rootEventsFrom(events);
  }

  /** Events that belong to this thread (root + replies). */
  get threadEvents(): TimelineEventView[] {
    const events = this.events;
    return this.source.threadEventsFrom(events);
  }

  /** Look up an event already known to this room, including off-window preview targets. */
  getEventById(eventId: string): TimelineEventView | null | undefined {
    return (
      this.events.find((e) => e.id === eventId) ?? this.previewEvents.get(this.previewKey(eventId))
    );
  }

  /** Find the visible event to anchor a refresh for a message mutation.
   * Mutations from channel echoes use the original message ID, while the
   * rendered room timeline contains the echo wrapper event.
   */
  refreshAnchorForMessageMutation(messageEventId: string): string | null {
    for (const event of [...this.events, ...this.previewEvents.values()]) {
      if (event && this.isLinkedToMessage(event, messageEventId)) return event.id;
    }
    return null;
  }

  /** Apply a successful local message delete without querying around a now-hidden echo. */
  applyLocalMessageDeletion(messageEventId: string): void {
    // The committed realtime retraction replaces this client timestamp with
    // the server event time. This provisional value marks a confirmed local
    // deletion so context-free filtering applies as soon as the mutation succeeds.
    this.applyDeletion(messageEventId, new Date().toISOString());
  }

  /** Fold a canonical retraction into every loaded original or echo row immediately. */
  applyMessageRetraction(messageEventId: string, retractedAt: string): void {
    this.applyDeletion(messageEventId, retractedAt);
  }

  /** Include loaded echo wrappers and thread roots in the shared message read. */
  relatedMessageIds(messageEventId: string): string[] {
    const ids = new Set<string>();
    for (const row of [...this.events, ...this.previewEvents.values()]) {
      if (!row || !isMessagePostedEvent(row.event)) continue;
      if (!this.isLinkedToMessage(row, messageEventId)) continue;
      ids.add(row.id);
      if (row.event.threadRootEventId) ids.add(row.event.threadRootEventId);
      if (row.event.echoOfEventId) ids.add(row.event.echoOfEventId);
      if (row.event.channelEchoEventId) ids.add(row.event.channelEchoEventId);
    }
    return [...ids];
  }

  /**
   * Capture loaded roots for a shared summary read. Each callback updates only
   * unchanged summary fields in this view. Content edits remain intact, and a
   * reset, disposal, or access loss makes the captured callbacks stale.
   */
  captureThreadSummaries(): Map<string, (root: TimelineEventView) => void> {
    const loadId = this.#loadId;
    const capture = (rows: Iterable<TimelineEventView | null>) => {
      const summaries = new Map<string, string>();
      for (const row of rows) {
        if (row && isMessagePostedEvent(row.event) && row.event.threadExists) {
          summaries.set(row.id, JSON.stringify(threadSummary(row.event)));
        }
      }
      return summaries;
    };
    const rowsBefore = capture(this.events);
    const previewsBefore = capture(this.previewEvents.values());
    const callbacks = new Map<string, (root: TimelineEventView) => void>();
    for (const rootId of new Set([...rowsBefore.keys(), ...previewsBefore.keys()])) {
      callbacks.set(rootId, (event) => {
        if (this.isStale(loadId) || this.#projectionAccessRevoked || event.id !== rootId) return;
        const root = this.unmaskEvents([event])[0];
        if (!root || !isMessagePostedEvent(root.event)) return;
        const summary = threadSummary(root.event);
        const apply = (row: TimelineEventView, before: string | undefined): TimelineEventView =>
          row.id === rootId &&
          isMessagePostedEvent(row.event) &&
          JSON.stringify(threadSummary(row.event)) === before
            ? { ...row, event: { ...row.event, ...summary } }
            : row;
        batch(() => {
          this.updateEvents((row) => apply(row, rowsBefore.get(rootId)));
          const preview = this.previewEvents.get(rootId);
          if (preview) this.previewEvents.set(rootId, apply(preview, previewsBefore.get(rootId)));
        });
      });
    }
    return callbacks;
  }

  /**
   * Capture this timeline before a shared read. A local edit or a newer page
   * response wins over that read. Only new posts may insert off-window rows;
   * resource updates do not change pagination cursors or loaded continuity.
   * Only the rows and previews of `ids` are captured; call the returned
   * callback only for those IDs.
   */
  captureMessageReconciliation(
    ids: ReadonlySet<string>
  ): (id: string, event: TimelineEventView | null, insert: boolean) => void {
    const before = snapshotEventFingerprints(this.events, ids);
    const previews = snapshotEventFingerprints(this.previewEvents.values(), ids);
    return (id, event, insert) => {
      if (this.#projectionAccessRevoked) return;
      if (!event) {
        this.applyMessageRetraction(id, new Date().toISOString());
        return;
      }
      const hydrated = this.unmaskEvents([event])[0];
      if (!hydrated) return;
      const index = this.events.findIndex((row) => row.id === id);
      const current = this.events[index];
      if (current) {
        if (eventFingerprint(current) !== before.get(id)) return;
        this.applyThreadDeadlineFromMessage(hydrated);
        this.clearOptimisticVersionForEvent(id);
        this.events = this.source.sort(this.events.with(index, hydrated));
      } else if (insert) this.ingestEvent(hydrated);
      const preview = this.previewEvents.get(id);
      if (preview && eventFingerprint(preview) === previews.get(id))
        this.previewEvents.set(id, hydrated);
    };
  }

  /**
   * Apply a provisional local reaction update. The returned handle can
   * reconcile the touched emoji from the RPC response or roll back if the
   * request fails. Projected server rows remain authoritative and clear the
   * optimistic version before a stale rollback can restore old state.
   */
  beginOptimisticReaction(input: {
    messageEventId: string;
    emoji: string;
    action: OptimisticReactionAction;
  }): OptimisticReactionHandle {
    return beginOptimisticReactionPatch({
      ...input,
      getEvents: () => this.events,
      previews: this.previewEvents,
      registry: this.optimisticReactions,
      setEvent: (eventId, event) => {
        const index = this.events.findIndex((candidate) => candidate.id === eventId);
        if (index !== -1) this.events = this.events.with(index, event);
      },
      setPreview: (key, event) => {
        this.previewEvents.set(key, event);
      }
    });
  }

  /**
   * Apply a provisional local thread follow-state update on a known thread root.
   * Projected server rows and live follow events remain authoritative and clear
   * the pending optimistic mutation for the affected root row.
   */
  beginOptimisticThreadFollow(
    threadRootEventId: string,
    isFollowing: boolean
  ): OptimisticThreadFollowHandle {
    return beginOptimisticThreadFollowPatch({
      threadRootEventId,
      isFollowing,
      getEvents: () => this.events,
      registry: this.optimisticThreadFollows,
      setEvent: (eventId, event) => {
        const index = this.events.findIndex((candidate) => candidate.id === eventId);
        if (index !== -1) this.events = this.events.with(index, event);
      }
    });
  }

  /** Update the viewer's thread follow state on a known thread root event. */
  setThreadRootFollowState(threadRootEventId: string, isFollowing: boolean): void {
    clearOptimisticThreadFollowForEvent(this.optimisticThreadFollows, threadRootEventId);
    const idx = this.events.findIndex((e) => e.id === threadRootEventId);
    const rootEvent = this.events[idx];
    if (!rootEvent || !isMessagePostedEvent(rootEvent.event)) return;
    if (rootEvent.event.viewerIsFollowingThread === isFollowing) return;

    this.events = this.events.with(idx, {
      ...rootEvent,
      event: {
        ...rootEvent.event,
        viewerIsFollowingThread: isFollowing
      }
    });
  }

  /** Fetch an off-window event for previews. Transient errors are not cached. */
  ensureEvent(eventId: string): Promise<void> | undefined {
    if (!this.roomId) return undefined;
    if (this.#projectionAccessRevoked) return undefined;
    if (this.events.some((e) => e.id === eventId)) return undefined;

    const key = this.previewKey(eventId);
    if (this.previewEvents.has(key)) return undefined;

    const existing = this.pendingPreviewFetches.get(key);
    if (existing) return existing;

    const previewGeneration = this.#previewGeneration;
    const roomId = this.roomId;
    // A reply target can belong to an unopened thread. Room timeline reads
    // exclude those messages, so previews use the message resource directly.
    const promise = this.roomTimeline
      .getMessage({ roomId, eventId })
      .then((result) => {
        if (this.#previewGeneration !== previewGeneration || this.roomId !== roomId) return;
        const event = result ? (this.unmaskEvents([result])[0] ?? null) : null;
        if (event) this.clearOptimisticVersionForEvent(event.id);
        this.previewEvents.set(key, event);
      })
      .catch((error: unknown) => {
        if (isDeniedOrMissing(error)) {
          // An unavailable target stays absent until the preview cache is reset.
          if (this.#previewGeneration !== previewGeneration || this.roomId !== roomId) return;
          this.previewEvents.set(key, null);
          return;
        }
        console.error('MessagesStore: ensureEvent failed:', error);
      })
      .finally(() => {
        if (this.pendingPreviewFetches.get(key) === promise) {
          this.pendingPreviewFetches.delete(key);
        }
      });

    this.pendingPreviewFetches.set(key, promise);
    return promise;
  }

  /** Allocate a new load id; pair with {@link isStale} in async callbacks. */
  private startLoad(): number {
    // A superseded loadMore cannot clear its own flag, so clear it here.
    this.isLoadingMore = false;
    if (this.#pendingAuthoritativeLoadId !== null) {
      this.#pendingAuthoritativeLoadId = null;
      this.isInitialLoading = false;
    }
    return ++this.#loadId;
  }

  /** True if a newer load has started; caller should discard its result. */
  private isStale(thisLoad: number): boolean {
    return this.#loadId !== thisLoad;
  }

  private previewKey(eventId: string): string {
    return eventCacheKey(this.roomId, eventId);
  }

  private clearOptimisticVersionForEvent(eventId: string): void {
    clearOptimisticReactionsForEvent(this.optimisticReactions, eventId, this.previewKey(eventId));
    clearOptimisticThreadFollowForEvent(this.optimisticThreadFollows, eventId);
  }

  /** Discard a pending jump and every pending read of a page after this window. */
  #supersedeJump(): void {
    this.#jumpId++;
    this.#windowId++;
    this.#pendingJumpId = null;
  }

  /** Supersede a historical jump when this room crosses a route boundary. */
  cancelPendingHistoricalJump(): void {
    this.#supersedeJump();
    if (this.#pendingAuthoritativeLoadId === null) this.isInitialLoading = false;
  }

  /**
   * Cancel a pending jump and load the latest window at a route boundary, when
   * a jump left the retained window on older events or the latest window read
   * failed. Resolves to whether this call loaded the latest window; it does
   * not start a read when the window is already current or a read is pending.
   */
  restoreLatestWindow(): Promise<boolean> {
    if (this.recoveryAnchor) return Promise.resolve(false);
    this.cancelPendingHistoricalJump();
    if (this.#pendingAuthoritativeLoadId !== null || !this.#needsLatestWindow) {
      return Promise.resolve(false);
    }
    return this.resetAndFetchLatest();
  }

  /** Purge retained rows without starting a read outside a realtime boundary. */
  resetProjectionState(): void {
    batch(() => {
      this.#recoverAnchor();
      const thisLoad = this.startLoad();
      this.#supersedeJump();
      this.#pendingAuthoritativeLoadId = thisLoad;
      this.resetState();
      this.isInitialLoading = true;
    });
  }

  /** Reload this mounted timeline at the resource boundary for a reset. */
  hydrateRealtimeProjection(
    minimumCursor: string,
    acceptResult: () => boolean,
    replaceWindow = false
  ): Promise<boolean> {
    const thisLoad = batch(() => {
      const thisLoad = this.startLoad();
      this.#pendingAuthoritativeLoadId = thisLoad;
      // Keep the retained timeline visible until its replacement read settles.
      this.isInitialLoading = this.events.length === 0;
      return thisLoad;
    });
    const anchorEventId = this.recoveryAnchor?.eventId;
    return this.trackAuthoritativeRead(
      thisLoad,
      this.fetchCurrent(thisLoad, minimumCursor, acceptResult, anchorEventId, replaceWindow),
      anchorEventId !== undefined
    );
  }

  /**
   * Purge plaintext after projected room access is revoked.
   *
   * Unlike a transport reset, this must not issue a replacement read. The
   * incremented load generation also prevents an older room/thread response
   * from reinstalling data after the authorization transition.
   */
  clearForAccessRevocation(): void {
    batch(() => {
      this.clearAnchor();
      this.startLoad();
      this.#supersedeJump();
      this.#projectionAccessRevoked = true;
      this.resetState();
      this.isInitialLoading = false;
      this.#loadErrorSignal.set(
        new ConnectError('access to the room timeline was revoked', Code.PermissionDenied)
      );
    });
  }

  /** Whether access loss cleared this timeline and a new grant must reload it. */
  get needsAccessRestore(): boolean {
    return this.#projectionAccessRevoked;
  }

  /** Reload an open thread only when it was previously scrubbed for access loss. */
  restoreAfterAccessGrant(): void {
    if (!this.#projectionAccessRevoked) return;
    const thisLoad = batch(() => {
      this.#projectionAccessRevoked = false;
      this.isInitialLoading = true;
      if (this.scope !== 'thread' || !this.roomId || !this.threadRootEventId) return null;
      const thisLoad = this.startLoad();
      this.#pendingAuthoritativeLoadId = thisLoad;
      return thisLoad;
    });
    if (thisLoad !== null) void this.trackAuthoritativeRead(thisLoad, this.fetchCurrent(thisLoad));
  }

  /**
   * Remove copied render data for a deleted account while preserving stable
   * actor and participant IDs on historical facts. Messages that the account
   * posted become tombstones in this store at once. Later rows of that account
   * get the same treatment, so a late read cannot restore deleted content.
   */
  scrubUserReferences(userId: string): void {
    this.invalidatePendingPreviewFetches();
    this.optimisticReactions.clearAll();
    if (!this.scrubbedUserIds.has(userId)) {
      this.scrubbedUserIds.set(userId, new Date().toISOString());
    }
    const events = this.events.map((event) => this.scrubKnownUserReferences(event));
    if (events.some((event, index) => event !== this.events[index])) this.events = events;

    for (const [key, event] of this.previewEvents) {
      if (!event) continue;
      const scrubbed = this.scrubKnownUserReferences(event);
      if (scrubbed !== event) this.previewEvents.set(key, scrubbed);
    }
  }

  /**
   * Route an already-renderable event into the store. Used for historical
   * pages and read-your-writes after mutations that return the posted event.
   */
  ingestEvent(spaceEvent: TimelineEventView): void {
    const sanitisedEvent = this.applyPrivacyBoundaries(spaceEvent);
    if (!sanitisedEvent) return;
    spaceEvent = sanitisedEvent;
    const eventData = spaceEvent.event;

    if (isRoomDeletedPayload(eventData)) {
      if (eventData.roomId === this.roomId) this.resetState();
      return;
    }

    // From here on, only events scoped to this room are interesting.
    if (eventData.roomId !== this.roomId) return;

    if (isMessagePostedEvent(eventData)) {
      this.onMessagePosted(spaceEvent, eventData);
      return;
    }

    if (timelineEventKind(eventData) !== null) this.onSystemEvent(spaceEvent);
  }

  /**
   * Read the next older page. Resolves to whether the page was applied: it
   * added rows, moved the cursor, or reached the start. False means that the
   * window did not move, for example because the read failed or another window
   * superseded it, so an immediate repeat would not help. A refresh keeps the
   * window: a read that it superseded starts again when the refresh settles.
   */
  async loadMore(): Promise<boolean> {
    const jumpId = this.#jumpId;
    for (;;) {
      const result = await this.#loadOlderPage();
      if (result !== 'superseded') return result === 'loaded';
      if (!(await this.#refreshSettled()) || this.#jumpId !== jumpId) return false;
    }
  }

  /** Wait while the current load is a refresh. False when another load is current. */
  async #refreshSettled(): Promise<boolean> {
    while (this.#refreshRead?.loadId === this.#loadId) {
      const { loadId, read } = this.#refreshRead;
      await read.catch(() => {});
      if (this.#loadId === loadId) return true;
    }
    return false;
  }

  async #loadOlderPage(): Promise<'loaded' | 'unchanged' | 'superseded'> {
    const source = this.source;
    const trimAnchor = this.#currentTrimAnchor();
    if (
      this.#disposedSignal.peek() ||
      this.#projectionAccessRevoked ||
      this.isLoadingMore ||
      this.hasReachedStart ||
      (!trimAnchor && !this.oldestCursor)
    )
      return 'unchanged';

    const before = trimAnchor ? undefined : this.oldestCursor;
    const loadId = this.#loadId;
    this.isLoadingMore = true;

    try {
      const page = trimAnchor
        ? await this.#fetchBeforeTrimAnchor(trimAnchor, loadId)
        : await source.fetchPage({ limit: PAGE_SIZE, before });

      // A reset, access revocation, or owner disposal may have happened while
      // this page was in flight. Never let an older
      // authorization context reinstall plaintext or overwrite new cursors.
      if (this.isStale(loadId)) return 'superseded';
      if (!page || this.#projectionAccessRevoked) return 'unchanged';
      // Observers see one change: a thread first prepends, then sorts its root back.
      batch(() => {
        this.#olderPageErrorSignal.set(null);
        // The read gave a cursor for the start of the trimmed window.
        if (trimAnchor) this.#trimAnchor = null;

        if (page.startCursor) this.oldestCursor = page.startCursor;
        const added = this.prependEvents(this.unmaskEvents(page.events));
        if (source.scope === 'thread') this.events = source.sort(this.events);
        const cursorMoved = !!page.startCursor && page.startCursor !== before;
        if (!page.hasOlder || (added === 0 && !cursorMoved)) this.hasReachedStart = true;
      });
      return 'loaded';
    } catch (error) {
      if (this.isStale(loadId)) return 'superseded';
      if (error instanceof StaleResponseError) return 'unchanged';
      console.error('MessagesStore: loadMore failed:', error);
      this.#olderPageErrorSignal.set(error);
      return 'unchanged';
    } finally {
      if (!this.isStale(loadId)) {
        this.isLoadingMore = false;
      }
    }
  }

  /** A message of this timeline that a read can use as its center. */
  #isReadAnchor(event: TimelineEventView): boolean {
    return (
      (this.scope === 'room' ? isRootRoomEvent(event) : this.source.isContinuityEvent(event)) &&
      isMessagePostedEvent(event.event) &&
      !event.event.echoOfEventId &&
      !event.event.deletedAt
    );
  }

  /** The next loaded message that can replace `eventId` as an anchor when that message is gone. */
  #nextReadAnchor(eventId: string): TimelineEventView | undefined {
    const index = this.events.findIndex((event) => event.id === eventId);
    return this.events.slice(index + 1).find((event) => this.#isReadAnchor(event));
  }

  /** The trim anchor while the window still holds it; a replaced window forgets it. */
  #currentTrimAnchor(): string | null {
    const anchor = this.#trimAnchor;
    if (anchor !== null && !this.events.some((event) => event.id === anchor)) {
      this.#trimAnchor = null;
    }
    return this.#trimAnchor;
  }

  /**
   * Read the page before a trimmed window. Reads around the trim anchor and
   * keeps only the events before it. When the anchor message is gone, tries
   * the next retained messages. Returns null when the load became stale.
   */
  async #fetchBeforeTrimAnchor(
    trimAnchor: string,
    loadId: number
  ): Promise<EventConnectionPage | null> {
    let anchor = trimAnchor;
    for (let attempt = 1; ; attempt++) {
      try {
        const page = await this.source.fetchAround(anchor, PAGE_SIZE);
        // A window that lost the anchor meanwhile has its own start.
        const retained = this.events.find((event) => event.id === anchor);
        if (!retained) return null;
        const anchorIndex = page.events.findIndex((event) => event.id === anchor);
        const anchorTime = Date.parse(retained.createdAt);
        const events =
          anchorIndex >= 0
            ? page.events.slice(0, anchorIndex)
            : page.events.filter((event) => Date.parse(event.createdAt) < anchorTime);
        return { ...page, events };
      } catch (error) {
        if (this.isStale(loadId)) return null;
        const next = this.#nextReadAnchor(anchor);
        if (!isConnectCode(error, Code.NotFound) || !next || attempt >= TRIM_ANCHOR_ATTEMPTS) {
          throw error;
        }
        anchor = next.id;
      }
    }
  }

  /**
   * Drop the oldest rows of a room window that follows the latest event, when
   * it holds more than {@link FOLLOWING_WINDOW_TRIM_THRESHOLD} events. The
   * window keeps at least {@link FOLLOWING_WINDOW_RETAINED} events and starts
   * at a message, which anchors the next {@link loadMore}. Dropped reply
   * targets of kept rows stay available as previews.
   */
  #trimFollowingWindow(): void {
    const events = this.events;
    if (
      this.scope !== 'room' ||
      events.length <= FOLLOWING_WINDOW_TRIM_THRESHOLD ||
      this.#anchor !== null ||
      this.isLoadingMore ||
      !this.#isCurrent.peek()
    ) {
      return;
    }
    let start = events.length - FOLLOWING_WINDOW_RETAINED;
    while (start > 0 && !this.#isReadAnchor(events[start]!)) start--;
    if (start === 0) return;

    const kept = events.slice(start);
    const dropped = events.slice(0, start);
    const replyTargets = new Set<string>();
    for (const event of kept) {
      if (isMessagePostedEvent(event.event) && event.event.inReplyTo) {
        replyTargets.add(event.event.inReplyTo);
      }
    }
    batch(() => {
      for (const event of dropped) {
        this.seenIds.delete(event.id);
        if (replyTargets.has(event.id)) this.previewEvents.set(this.previewKey(event.id), event);
      }
      this.events = kept;
      this.oldestCursor = undefined;
      this.hasReachedStart = false;
      this.#olderPageErrorSignal.set(null);
      this.#trimAnchor = kept[0]!.id;
    });
  }

  private roomWindowMessageCount(): number {
    return this.rootEvents.filter((event) => isMessagePostedEvent(event.event)).length;
  }

  private async backfillInitialRoomWindow(thisLoad: number): Promise<void> {
    while (
      !this.isStale(thisLoad) &&
      !this.hasReachedStart &&
      this.oldestCursor &&
      this.roomWindowMessageCount() < INITIAL_ROOM_MESSAGE_BACKFILL_TARGET
    ) {
      // Without progress the next read would fail too. Show the loaded rows.
      if (!(await this.loadMore())) return;
    }
  }

  /** Whether the window has a cursor to read newer events after it. */
  get canLoadNewer(): boolean {
    return this.newestCursor !== undefined;
  }

  /**
   * Read the next newer page after a historical window and append it.
   * `accept` is checked before the page is applied, for example whether the
   * host still shows the historical window.
   */
  async loadNewer(accept: () => boolean = () => true): Promise<LoadNewerResult> {
    const source = this.source;
    if (!this.newestCursor) return { status: 'declined' };

    const windowId = this.#windowId;
    try {
      const page = await source.fetchPage({
        limit: PAGE_SIZE,
        after: this.newestCursor
      });

      if (this.#windowId !== windowId) return { status: 'superseded' };
      if (!accept()) return { status: 'declined' };

      this.#newerPageErrorSignal.set(null);
      // A page can have a cursor but no rows, when every event in it is hidden.
      const cursorMoved = !!page.endCursor && page.endCursor !== this.newestCursor;
      if (page.endCursor) this.newestCursor = page.endCursor;
      this.appendMany(this.unmaskEvents(page.events));

      if (!page.hasNewer) this.#needsLatestWindow = false;
      return { status: 'loaded', hasNewer: page.hasNewer && cursorMoved };
    } catch (error) {
      if (this.#windowId !== windowId || error instanceof StaleResponseError) {
        return { status: 'superseded' };
      }
      console.error('MessagesStore: loadNewer failed:', error);
      this.#newerPageErrorSignal.set(error);
      return { status: 'failed' };
    }
  }

  /**
   * Show a message: when the window does not contain it, replace the window
   * with the page around it. See {@link JumpResult}. When the message cannot be
   * loaded, the window stays and {@link recoveryAnchor} returns the host to the
   * event that it reported with {@link setAnchor}.
   */
  async jumpToMessage(eventId: string): Promise<JumpResult> {
    const source = this.source;
    const jumpId = ++this.#jumpId;
    if (this.events.some((e) => e.id === eventId)) {
      if (this.#pendingJumpId !== null) {
        this.#pendingJumpId = null;
        if (this.#pendingAuthoritativeLoadId === null) this.isInitialLoading = false;
      }
      return { status: 'shown' };
    }

    this.#windowId++;
    this.#pendingJumpId = jumpId;
    this.isInitialLoading = true;
    const deadlineBeforeFetch = this.#threadSlowModeDeadline.get();
    const existingBeforeFetch = snapshotEventFingerprints(this.events);
    try {
      const around = await source.fetchAround(eventId, PAGE_SIZE);

      if (this.#jumpId !== jumpId) return { status: 'superseded' };

      const { events: rawEvents, hasOlder, hasNewer, startCursor, endCursor } = around;
      const parsed = this.unmaskEvents(rawEvents).map((event) => {
        const current = this.events.find((row) => row.id === event.id);
        return current && eventFingerprint(current) !== existingBeforeFetch.get(event.id)
          ? current
          : event;
      });
      if (!parsed.some((event) => event.id === eventId)) {
        if (this.events.some((event) => event.id === eventId)) return { status: 'shown' };
        this.#recoverAnchor();
        return { status: 'missing' };
      }

      // This replacement becomes the authoritative room window. Cancel any
      // older latest-page load before installing it.
      this.startLoad();
      this.clearAnchor();
      for (const event of parsed) this.clearOptimisticVersionForEvent(event.id);
      this.events = [...parsed];
      if (around.threadPermissions) this.#threadPermissions.set(around.threadPermissions);
      this.applyThreadDeadlineFromSnapshot(around.threadSlowModeNextPostAt, deadlineBeforeFetch);
      this.seenIds = new Set(parsed.map((e) => e.id));
      this.oldestCursor = startCursor ?? undefined;
      this.newestCursor = endCursor ?? undefined;
      this.hasReachedStart = !hasOlder;
      this.#needsLatestWindow = hasNewer;
      this.#loadErrorSignal.set(null);
      this.#clearPageErrors();
      return { status: 'loaded', hasNewer, hasOlder };
    } catch (error) {
      if (this.#jumpId !== jumpId) return { status: 'superseded' };
      if (this.events.some((event) => event.id === eventId)) return { status: 'shown' };
      console.error('MessagesStore: jumpToMessage failed:', error);
      this.#recoverAnchor();
      return { status: 'missing' };
    } finally {
      if (this.#jumpId === jumpId) {
        this.#pendingJumpId = null;
        this.isInitialLoading = this.#pendingAuthoritativeLoadId !== null;
      }
    }
  }

  /**
   * Show the latest window: forget the anchor and cancel a pending jump. This
   * reads the window again only when the retained window is historical, or when
   * a pending read around an anchor can make it historical. Otherwise the
   * retained rows and a pending read of the latest window stay.
   */
  showLatest(): void {
    const pending = this.#authoritativeRead;
    const anchoredReadPending =
      pending?.anchored === true && pending.loadId === this.#pendingAuthoritativeLoadId;
    if (this.#needsLatestWindow || anchoredReadPending) {
      void this.jumpToLatest();
      return;
    }
    this.clearAnchor();
    this.cancelPendingHistoricalJump();
  }

  /** Forget the anchor and load the latest window, also when the window is already current. */
  jumpToLatest(): Promise<boolean> {
    this.clearAnchor();
    this.#supersedeJump();
    return this.resetAndFetchLatest();
  }

  /**
   * Refresh the currently displayed message window from projected state without
   * clearing the buffer. Used after tab wake / reconnect when the client may
   * have missed subscription events. While a read that replaces the window is
   * pending, the refresh waits for it; see {@link isCurrent}. Without
   * `anchorEventId`, it reads the latest page, but a historical window with a
   * host anchor stays in place and reads around that anchor.
   */
  async refreshCurrentWindow(
    anchorEventId?: string | null,
    forward = false,
    minimumCursor?: string,
    acceptResult: () => boolean = () => true
  ): Promise<RefreshCurrentWindowResult> {
    // A refresh that superseded a pending read that replaces the window would
    // leave the store current without a window. The refresh waits for that
    // read instead. After a reset, the realtime reload reads the window.
    while (this.#pendingAuthoritativeLoadId !== null) {
      const pending = this.#authoritativeRead;
      if (pending?.loadId !== this.#pendingAuthoritativeLoadId) return skippedRefreshResult();
      await pending.read.catch(() => {});
      // A rejected result keeps its load pending until a later read.
      if (this.#pendingAuthoritativeLoadId === pending.loadId) return skippedRefreshResult();
    }

    const loadId = this.startLoad();
    const read = this.#refreshWindow(loadId, anchorEventId, forward, minimumCursor, acceptResult);
    this.#refreshRead = { loadId, read };
    return read;
  }

  async #refreshWindow(
    thisLoad: number,
    anchorEventId: string | null | undefined,
    forward: boolean,
    minimumCursor: string | undefined,
    acceptResult: () => boolean
  ): Promise<RefreshCurrentWindowResult> {
    const source = this.source;
    const deadlineBeforeFetch = this.#threadSlowModeDeadline.get();
    const existingBeforeFetch = snapshotEventFingerprints(this.events);
    const anchor = anchorEventId ?? (this.#needsLatestWindow ? this.#anchor : null);
    const forwardCursor = forward && anchor ? (this.newestCursor ?? null) : null;
    debugLog('[room-refresh] store refresh started', {
      roomId: source.roomId,
      scope: source.scope,
      anchorEventId: anchor,
      existingCount: this.events.length
    });

    try {
      const page = forwardCursor
        ? await source.fetchPage({ limit: PAGE_SIZE, after: forwardCursor, minimumCursor })
        : anchor
          ? await source.fetchAround(anchor, PAGE_SIZE, minimumCursor)
          : await source.fetchPage({ limit: PAGE_SIZE, minimumCursor });
      if (this.isStale(thisLoad) || !acceptResult()) {
        return skippedRefreshResult();
      }
      const changed = this.replaceWithSnapshotAndUpdateCursors(page, existingBeforeFetch, {
        deadlineBeforeFetch,
        preserveExistingWindow:
          source.scope === 'room' || !anchorEventId || anchorEventId !== source.threadRootEventId,
        latestSnapshot: anchor === null,
        forwardSnapshot: forwardCursor !== null,
        reconciledEventId: forwardCursor === null ? anchor : null
      });
      if (forwardCursor !== null) this.#newerPageErrorSignal.set(null);
      if (anchor === null && this.#needsLatestWindow && this.loadError === null) {
        // The latest page joined or replaced the historical window. Discard a
        // pending read of the page after the old window.
        this.#windowId++;
        this.#needsLatestWindow = false;
        this.#newerPageErrorSignal.set(null);
      }
      const result = {
        hasOlder: page.hasOlder,
        hasNewer: page.hasNewer,
        refreshed: true,
        changed
      };
      debugLog('[room-refresh] store refresh finished', {
        roomId: source.roomId,
        scope: source.scope,
        forward: forwardCursor !== null,
        anchorEventId: anchor,
        result,
        eventCount: this.events.length
      });
      return result;
    } catch (error) {
      if (this.isStale(thisLoad) || !acceptResult()) return skippedRefreshResult();
      if (!anchorEventId && anchor && isConnectCode(error, Code.NotFound)) {
        // The event at the top of the host's view is gone. Read around the next message.
        const next = this.#nextReadAnchor(anchor);
        if (next) return this.refreshCurrentWindow(next.id, false, minimumCursor, acceptResult);
      }
      if (isDeniedOrMissing(error)) {
        return skippedRefreshResult();
      }
      console.error('MessagesStore: refreshCurrentWindow failed:', error);
      if (minimumCursor) throw error;
      return skippedRefreshResult();
    }
  }

  private onMessagePosted(spaceEvent: TimelineEventView, eventData: MessagePostedPayload): void {
    if (this.scope === 'thread') {
      if (
        eventData.echoOfEventId &&
        eventData.echoFromThreadRootEventId === this.threadRootEventId
      ) {
        this.applyChannelEchoLink(eventData.echoOfEventId, spaceEvent.id);
        return;
      }

      if (eventData.threadRootEventId === this.threadRootEventId) {
        this.applyThreadDeadlineFromMessage(spaceEvent);
        this.addEvent(spaceEvent);
      }
      return;
    }

    // Thread replies don't enter the room timeline; instead, update
    // metadata on the root message (replyCount, lastReplyAt, participants,
    // viewerIsFollowingThread auto-follow).
    if (eventData.threadRootEventId) {
      if (this.seenIds.has(spaceEvent.id)) return;
      this.seenIds.add(spaceEvent.id);
      this.applyThreadReplyToRoot(spaceEvent, eventData);
      return;
    }
    this.addEvent(spaceEvent);
  }

  private onSystemEvent(spaceEvent: TimelineEventView): void {
    if (this.scope === 'room') {
      this.addEvent(spaceEvent);
    }
  }

  /**
   * Apply a deletion locally. Direct echo retractions hide only the echo
   * artifact; original-message retractions tombstone the original and any
   * visible echoes that point at it.
   * Reactions and reply metadata are left intact so the tombstone row keeps
   * its existing engagement visible alongside the placeholder.
   */
  private applyDeletion(messageEventId: string, deletedAt: string): void {
    this.invalidatePendingPreviewFetches();
    this.clearChannelEchoLink(messageEventId);

    const targetIndex = this.events.findIndex((e) => e.id === messageEventId);
    const target = targetIndex === -1 ? null : this.events[targetIndex];
    const targetPayload = target?.event;
    if (isMessagePostedEvent(targetPayload) && targetPayload.echoOfEventId) {
      this.removedMessageEventIds.add(messageEventId);
      this.events = this.events.toSpliced(targetIndex, 1);
      this.seenIds.delete(messageEventId);
      this.previewEvents.delete(this.previewKey(messageEventId));
      return;
    }

    this.messageTombstones.set(messageEventId, deletedAt);

    this.updateEvents((e) => {
      const evt = e.event;
      if (!isMessagePostedEvent(evt)) return e;
      if (e.id !== messageEventId && evt.echoOfEventId !== messageEventId) return e;
      return {
        ...e,
        // No later read replaces a tombstone, so its author must not stay loading.
        actorResolution: e.actorResolution === 'loading' ? undefined : e.actorResolution,
        event: { ...evt, body: null, attachments: [], linkPreview: null, deletedAt }
      };
    });

    this.applyPrivacyBoundariesToPreviews();
  }

  private applyChannelEchoLink(originalEventId: string, echoEventId: string): void {
    this.updateEvents((e) => {
      const evt = e.event;
      if (e.id !== originalEventId || !isMessagePostedEvent(evt)) return e;
      return {
        ...e,
        event: {
          ...evt,
          channelEchoEventId: echoEventId,
          canManageMessage: undefined,
          canReact: undefined
        }
      };
    });

    const previewKey = this.previewKey(originalEventId);
    const preview = this.previewEvents.get(previewKey);
    if (isMessagePostedEvent(preview?.event)) {
      this.previewEvents.set(previewKey, {
        ...preview,
        event: {
          ...preview.event,
          channelEchoEventId: echoEventId,
          canManageMessage: undefined,
          canReact: undefined
        }
      });
    }
  }

  private clearChannelEchoLink(echoEventId: string): void {
    this.updateEvents((e) => {
      const evt = e.event;
      if (!isMessagePostedEvent(evt) || evt.channelEchoEventId !== echoEventId) return e;
      return { ...e, event: { ...evt, channelEchoEventId: null } };
    });

    for (const [key, preview] of this.previewEvents) {
      if (!isMessagePostedEvent(preview?.event)) continue;
      if (preview.event.channelEchoEventId !== echoEventId) continue;
      this.previewEvents.set(key, {
        ...preview,
        event: { ...preview.event, channelEchoEventId: null }
      });
    }
  }

  private addEvent(event: TimelineEventView): void {
    if (this.seenIds.has(event.id)) return;
    this.seenIds.add(event.id);
    this.events = this.source.sort([...this.events, event]);
    this.#trimFollowingWindow();
  }

  private appendMany(events: TimelineEventView[]): void {
    const added: TimelineEventView[] = [];
    for (const e of events) {
      this.clearOptimisticVersionForEvent(e.id);
      if (this.seenIds.has(e.id)) continue;
      this.seenIds.add(e.id);
      added.push(e);
    }
    // A live event can arrive before an older page of newer events.
    if (added.length > 0) {
      this.events = this.source.sort([...this.events, ...added]);
      this.#trimFollowingWindow();
    }
  }

  private prependEvents(olderEvents: TimelineEventView[]): number {
    const newOnes = olderEvents.filter((e) => !this.seenIds.has(e.id));
    for (const e of newOnes) this.clearOptimisticVersionForEvent(e.id);
    for (const e of newOnes) this.seenIds.add(e.id);
    if (newOnes.length > 0) this.events = [...newOnes, ...this.events];
    return newOnes.length;
  }

  /** Only hydrated messages in this canonical thread can update its deadline. */
  private applyThreadDeadlineFromMessage(view: TimelineEventView): void {
    if (
      this.scope === 'thread' &&
      isMessagePostedEvent(view.event) &&
      (view.event.threadRootEventId === this.threadRootEventId ||
        view.id === this.threadRootEventId) &&
      view.event.threadSlowModeNextPostAt !== undefined
    ) {
      this.#threadSlowModeDeadline.set(view.event.threadSlowModeNextPostAt);
    }
  }

  /** Preserve live state received while the snapshot request was in flight. */
  private applyThreadDeadlineFromSnapshot(
    deadline: string | null | undefined,
    deadlineBeforeFetch: string | null | undefined
  ): void {
    if (this.#threadSlowModeDeadline.get() === deadlineBeforeFetch) {
      this.#threadSlowModeDeadline.set(deadline);
    }
  }

  private resetState(): void {
    batch(() => {
      this.#threadPermissions.set(undefined);
      this.#threadSlowModeDeadline.set(undefined);
      this.events = [];
      this.seenIds = new Set();
      this.#needsLatestWindow = false;
      this.#loadErrorSignal.set(null);
      this.#clearPageErrors();
      this.previewEvents.clear();
      this.invalidatePendingPreviewFetches();
      this.optimisticReactions.clearAll();
      this.optimisticThreadFollows.clearAll();
      this.oldestCursor = undefined;
      this.newestCursor = undefined;
      this.#trimAnchor = null;
      this.hasReachedStart = false;
      this.isLoadingMore = false;
    });
  }

  /** Discard preview responses captured before a plaintext-clearing boundary. */
  private invalidatePendingPreviewFetches(): void {
    this.#previewGeneration++;
    this.pendingPreviewFetches.clear();
  }

  /** Remove render-only data for every account deleted during this store's lifetime. */
  private scrubKnownUserReferences(event: TimelineEventView): TimelineEventView {
    for (const [userId, deletedAt] of this.scrubbedUserIds) {
      event = scrubUserFromEvent(event, userId, deletedAt);
    }
    return event;
  }

  /** Apply persistent deletion and account-removal fences to a timeline row. */
  private applyPrivacyBoundaries(event: TimelineEventView): TimelineEventView | null {
    if (this.#projectionAccessRevoked) return null;
    if (this.removedMessageEventIds.has(event.id)) return null;
    event = this.scrubKnownUserReferences(event);
    const payload = event.event;
    if (!isMessagePostedEvent(payload)) return event;

    const deletedAt =
      this.messageTombstones.get(event.id) ??
      (payload.echoOfEventId ? this.messageTombstones.get(payload.echoOfEventId) : undefined);
    if (!deletedAt) return event;
    return {
      ...event,
      event: { ...payload, body: null, attachments: [], linkPreview: null, deletedAt }
    };
  }

  private applyPrivacyBoundariesToPreviews(): void {
    for (const [key, event] of this.previewEvents) {
      if (!event) continue;
      const sanitised = this.applyPrivacyBoundaries(event);
      if (sanitised) this.previewEvents.set(key, sanitised);
      else this.previewEvents.delete(key);
    }
  }

  private unmaskEvents(events: readonly TimelineEventView[]): TimelineEventView[] {
    return events.flatMap((event) => {
      const sanitised = this.applyPrivacyBoundaries(event);
      return sanitised ? [sanitised] : [];
    });
  }

  private replaceWithSnapshotAndUpdateCursors(
    connection: {
      threadPermissions?: EventConnectionPage['threadPermissions'];
      threadSlowModeNextPostAt?: string | null;
      events: readonly TimelineEventView[];
      startCursor?: string | null;
      endCursor?: string | null;
      hasOlder?: boolean;
    },
    existingBeforeFetch: ReadonlyMap<string, string>,
    options: {
      deadlineBeforeFetch?: string | null;
      preserveExistingWindow?: boolean;
      latestSnapshot?: boolean;
      forwardSnapshot?: boolean;
      reconciledEventId?: string | null;
    } = {}
  ): boolean {
    if (connection.threadPermissions) this.#threadPermissions.set(connection.threadPermissions);
    this.applyThreadDeadlineFromSnapshot(
      connection.threadSlowModeNextPostAt,
      options.deadlineBeforeFetch
    );
    const fetched = this.unmaskEvents(connection.events);
    const newSeen = new Set<string>();
    const merged: TimelineEventView[] = [];
    const mergedIndexByID = new Map<string, number>();
    const previousOldestCursor = this.oldestCursor;
    const previousNewestCursor = this.newestCursor;
    const previousHasReachedStart = this.hasReachedStart;
    const hasExistingContinuityEvents = this.events.some(
      (event) => existingBeforeFetch.has(event.id) && this.source.isContinuityEvent(event)
    );
    const hasFetchedOverlap = fetched.some(
      (event) => existingBeforeFetch.has(event.id) && this.source.isContinuityEvent(event)
    );
    const discontinuousLatestSnapshot =
      !!options.preserveExistingWindow &&
      !!options.latestSnapshot &&
      !!connection.hasOlder &&
      hasExistingContinuityEvents &&
      !hasFetchedOverlap;

    for (const e of fetched) {
      if (newSeen.has(e.id)) continue;
      this.clearOptimisticVersionForEvent(e.id);
      newSeen.add(e.id);
      mergedIndexByID.set(e.id, merged.length);
      merged.push(e);
    }

    // Preserve subscription events that arrived while the refresh query was in
    // flight. Anchored refreshes also preserve already-loaded rows outside the
    // fetched window so returning from another tab does not visually collapse a
    // long scrolled buffer.
    for (const e of this.events) {
      const priorFingerprint = existingBeforeFetch.get(e.id);
      const changedDuringFetch =
        priorFingerprint === undefined || priorFingerprint !== eventFingerprint(e);
      const fetchedIndex = mergedIndexByID.get(e.id);
      if (changedDuringFetch && fetchedIndex !== undefined) {
        // A projection upsert can refresh an existing row while the snapshot
        // query is in flight (for example, thread follow state on the root).
        // The later local version is authoritative over the older query row.
        merged[fetchedIndex] = e;
        continue;
      }
      if (
        (!options.preserveExistingWindow || discontinuousLatestSnapshot) &&
        existingBeforeFetch.has(e.id)
      ) {
        continue;
      }
      if (
        options.reconciledEventId &&
        existingBeforeFetch.has(e.id) &&
        this.isLinkedToMessage(e, options.reconciledEventId)
      ) {
        // An around read is authoritative for its message family. If the
        // projection no longer returns a linked echo, do not retain that echo
        // merely because the rest of the scrolled window is merge-preserved.
        continue;
      }
      if (newSeen.has(e.id)) continue;
      newSeen.add(e.id);
      mergedIndexByID.set(e.id, merged.length);
      merged.push(e);
    }

    const nextEvents = this.source.sort(merged);
    const changed = !sameEventList(this.events, nextEvents);

    if (changed) {
      this.events = nextEvents;
      this.seenIds = newSeen;
    }

    if (options.preserveExistingWindow && !discontinuousLatestSnapshot) {
      this.oldestCursor = previousOldestCursor ?? connection.startCursor ?? undefined;
      this.newestCursor =
        options.latestSnapshot || options.forwardSnapshot
          ? (connection.endCursor ?? previousNewestCursor ?? undefined)
          : (previousNewestCursor ?? connection.endCursor ?? undefined);
      // A page without older events reaches the start only when it joins the
      // loaded window. A separate older page leaves a gap that paging must fill.
      const continuesWindow = hasFetchedOverlap || !hasExistingContinuityEvents;
      this.hasReachedStart =
        previousHasReachedStart || (continuesWindow && !(connection.hasOlder ?? false));
    } else {
      this.#clearPageErrors();
      this.oldestCursor = connection.startCursor ?? undefined;
      this.newestCursor = connection.endCursor ?? undefined;
      this.hasReachedStart = !(connection.hasOlder ?? false);
    }
    debugLog('[room-refresh] snapshot applied', {
      fetchedCount: fetched.length,
      preservedExistingCount: nextEvents.length - fetched.length,
      changed,
      discontinuousLatestSnapshot,
      eventCount: this.events.length,
      hasOlder: connection.hasOlder ?? false,
      hasReachedStart: this.hasReachedStart
    });
    return changed;
  }

  private isLinkedToMessage(event: TimelineEventView, eventId: string): boolean {
    if (event.id === eventId) return true;
    const payload = event.event;
    return (
      isMessagePostedEvent(payload) &&
      (payload.echoOfEventId === eventId || payload.channelEchoEventId === eventId)
    );
  }

  /** Replace the window with the latest one. A thread keeps its root row during the read. */
  private async resetAndFetchLatest(): Promise<boolean> {
    const thisLoad = batch(() => {
      // Untracked: a host can create the store inside a reactive read.
      const root = this.#eventsSignal.peek().find((event) => !this.source.isContinuityEvent(event));
      const thisLoad = this.startLoad();
      this.#pendingAuthoritativeLoadId = thisLoad;
      this.resetState();
      if (root) this.addEvent(root);
      this.isInitialLoading = true;
      return thisLoad;
    });
    const loaded = await this.trackAuthoritativeRead(thisLoad, this.fetchCurrent(thisLoad));
    if (!this.isStale(thisLoad)) this.#needsLatestWindow = !loaded;
    return loaded;
  }

  /**
   * Record the read of the pending authoritative load `loadId`. An `anchored`
   * read is around an event, so its window can be historical.
   */
  private trackAuthoritativeRead(
    loadId: number,
    read: Promise<boolean>,
    anchored = false
  ): Promise<boolean> {
    this.#authoritativeRead = { loadId, read, anchored };
    return read;
  }

  private async fetchCurrent(
    thisLoad: number,
    minimumCursor?: string,
    acceptResult: () => boolean = () => true,
    anchorEventId?: string,
    replaceWindow = false
  ): Promise<boolean> {
    const source = this.source;
    const deadlineBeforeFetch = this.#threadSlowModeDeadline.get();
    const existingBeforeFetch = snapshotEventFingerprints(this.events);
    this.#loadErrorSignal.set(null);
    try {
      // A removed anchor cannot prevent recovery. Only NotFound falls back;
      // permission and transient failures keep their normal handling below.
      let page;
      try {
        page = anchorEventId
          ? await source.fetchAround(anchorEventId, PAGE_SIZE, minimumCursor)
          : await source.fetchPage({ limit: PAGE_SIZE, minimumCursor });
      } catch (error) {
        if (!anchorEventId || !isConnectCode(error, Code.NotFound)) throw error;
        if (this.isStale(thisLoad) || !acceptResult()) return false;
        page = await source.fetchPage({ limit: PAGE_SIZE, minimumCursor });
      }
      if (this.isStale(thisLoad) || !acceptResult()) return false;
      // Keep live events that arrived during the read, such as the viewer's own reply.
      this.replaceWithSnapshotAndUpdateCursors(page, existingBeforeFetch, {
        deadlineBeforeFetch,
        preserveExistingWindow: source.scope === 'room' && !replaceWindow
      });
      this.hasReachedStart = !page.hasOlder;
      if (source.scope === 'room' && !minimumCursor) await this.backfillInitialRoomWindow(thisLoad);
      if (this.isStale(thisLoad) || !acceptResult()) return false;
      this.#pendingAuthoritativeLoadId = null;
      // A concurrent historical jump still owns its loading state.
      this.isInitialLoading = this.#pendingJumpId !== null;
      // A read without an anchor installs the latest page, also after an
      // earlier read failed.
      this.#needsLatestWindow = anchorEventId ? page.hasNewer : false;
      if (anchorEventId) {
        const recovery = this.recoveryAnchor;
        if (recovery) this.#recoveryAnchorSignal.set({ ...recovery, hasNewer: page.hasNewer });
      }
      return true;
    } catch (error: unknown) {
      if (this.isStale(thisLoad) || !acceptResult()) return false;
      const accessLost = isDeniedOrMissing(error);
      if (!(error instanceof StaleResponseError) && !accessLost) {
        console.error('MessagesStore: fetchCurrent failed:', error);
      }
      batch(() => {
        this.#pendingAuthoritativeLoadId = null;
        this.isInitialLoading = false;
        if (accessLost && minimumCursor) {
          this.clearForAccessRevocation();
          return;
        }
        if (accessLost) {
          // The server denied the content, so also drop a retained thread root.
          this.clearAnchor();
          this.resetState();
        }
        this.#loadErrorSignal.set(error);
        this.#needsLatestWindow = true;
      });
      if (minimumCursor && !accessLost) throw error;
      return false;
    }
  }

  /**
   * Mirror the backend's auto-follow behavior on the root message when a
   * thread reply arrives, so the UI updates instantly without refetching.
   */
  private applyThreadReplyToRoot(
    spaceEvent: TimelineEventView,
    eventData: MessagePostedPayload
  ): void {
    const rootIdx = this.events.findIndex((e) => e.id === eventData.threadRootEventId);
    const rootEvent = this.events[rootIdx];
    if (!rootEvent || !isMessagePostedEvent(rootEvent.event)) return;

    const actorId = spaceEvent.actor?.id;
    const existingParticipants = rootEvent.event.threadParticipants;
    const isNewParticipant = !!actorId && !existingParticipants.some((p) => p.id === actorId);

    const isFirstReply = rootEvent.event.replyCount === 0;
    const currentUserId = this.getCurrentUserId();
    const viewerIsRootAuthor = currentUserId !== null && rootEvent.actorId === currentUserId;
    const viewerIsReplier = currentUserId !== null && actorId === currentUserId;
    const viewerIsFollowingThread =
      viewerIsReplier || (isFirstReply && viewerIsRootAuthor)
        ? true
        : rootEvent.event.viewerIsFollowingThread;

    this.events = this.events.with(rootIdx, {
      ...rootEvent,
      event: {
        ...rootEvent.event,
        replyCount: rootEvent.event.replyCount + 1,
        lastReplyAt: spaceEvent.createdAt,
        viewerIsFollowingThread,
        threadParticipants:
          isNewParticipant && spaceEvent.actor
            ? actorId === rootEvent.actorId
              ? [spaceEvent.actor, ...existingParticipants]
              : [...existingParticipants, spaceEvent.actor]
            : existingParticipants
      }
    });
  }

  /**
   * Replace rows through `update`, which returns the same row when it does not
   * change it. Publishes one new array, and only when a row changed.
   */
  private updateEvents(update: (event: TimelineEventView) => TimelineEventView): void {
    let changed = false;
    const next = this.events.map((event) => {
      const updated = update(event);
      if (updated !== event) changed = true;
      return updated;
    });
    if (changed) this.events = next;
  }
}
