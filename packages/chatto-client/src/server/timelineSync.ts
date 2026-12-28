import { resolveEmoji } from '../messaging/emojiShortcodes.js';
import type { MessageResource } from '../api/messageResources.js';
import type { UserAvatarUserView } from '../timeline/users.js';
import { messagePostedPayload } from '../api/roomTimeline.js';
import { TimelineEventKind, type TimelineEventView } from '../timeline/timelineEvents.js';
import { Message } from '@chatto/api-types/api/v1/message_types_pb';
import type { MessagesStore } from '../room/messages/MessagesStore.js';
import type { RealtimeEvent } from '@chatto/api-types/realtime/v1/realtime_pb';
import { MESSAGE_BATCH_SIZE, MessageReconciler } from './messageReconciler.js';
import type { RoomStores } from './roomStores.js';

/** A message change that this client made, from {@link TimelineSync.applyLocalMutation}. */
export type LocalMessageMutation =
  | 'message-deleted'
  | 'attachment-deleted'
  | 'attachment-description-updated'
  | 'link-preview-deleted';

/** One bounded timeline read. Different anchors or directions need separate reads. */
type WindowRefresh = {
  anchorEventId: string | null;
  forward: boolean;
  minimumCursor?: string;
  generation: number;
};

/** What {@link TimelineSync} needs from its server store. */
export type TimelineSyncOptions = {
  rooms: RoomStores;
  /** Read the current resources of messages, at or after a cursor. */
  readMessages: (roomId: string, ids: string[], cursor?: string) => Promise<MessageResource[]>;
  /** Read a root through its thread timeline, which also retains deleted roots. */
  readThreadRoot: (
    roomId: string,
    rootId: string,
    cursor?: string
  ) => Promise<TimelineEventView | null>;
  /** The projection generation. A reset starts a new one and makes older reads stale. */
  generation: () => number;
  /** The cursor of the event that is being applied. Reads for it must reach this cursor. */
  eventCursor: () => string | undefined;
  /**
   * Keep the realtime cursor behind a read until it settles. The read can
   * reject; `track` must handle the failure. The server store reports it only
   * when the read belongs to the current generation.
   */
  track: (read: Promise<unknown>, generation: number) => void;
  /** The author of a posted message: a profile, or none while it loads or after deletion. */
  actor: (userId: string) => { user: UserAvatarUserView | null; deleted: boolean };
};

/**
 * Keeps the loaded room and thread timelines, file lists, and pin lists of one
 * server in step with realtime message events.
 *
 * A message change reads the affected messages once for all loaded views of
 * the room. A room or membership change reloads the window that each loaded
 * timeline shows. Every read for a realtime event goes to `track`, so the
 * realtime cursor does not move past the event before its reads are complete.
 */
export class TimelineSync {
  readonly #options: TimelineSyncOptions;
  readonly #reconciler: MessageReconciler;
  /** Timelines with a window read in progress, and the reads that wait for it. */
  readonly #windowQueues = new WeakMap<MessagesStore, WindowRefresh[]>();
  /** One current summary refresh per room; newer changes supersede older reads. */
  readonly #threadSummaryReads = new Map<string, symbol>();

  constructor(options: TimelineSyncOptions) {
    this.#options = options;
    this.#reconciler = new MessageReconciler(options.readMessages, (roomId, ids, cursor) => {
      const timelines = options.rooms
        .timelines(roomId)
        .map((store) => store.captureMessageReconciliation(ids));
      const { files, pins } = options.rooms.loaded(roomId) ?? {};
      return (id, resource, insert) => {
        for (const apply of timelines) apply(id, resource?.timeline ?? null, insert);
        files?.applyMessageUpdate(id, resource?.message ?? null, insert, cursor);
        pins?.applyMessageUpdate(id, resource?.message ?? null, cursor);
      };
    });
  }

  /** Show an authorized public post in the loaded timelines while its read runs. */
  ingestPost(event: RealtimeEvent): void {
    const posted = event.event.case === 'messagePosted' ? event.event.value : null;
    if (!posted || posted.bodyPlaintext === undefined || !event.id) return;
    const { user: actor, deleted: actorDeleted } = event.actorId
      ? this.#options.actor(event.actorId)
      : { user: null, deleted: false };
    const timelineEvent: TimelineEventView = {
      id: event.id,
      createdAt: event.createdAt?.toDate().toISOString() ?? new Date().toISOString(),
      actorId: event.actorId || null,
      actor,
      actorResolution: actorDeleted ? 'deleted' : actor ? undefined : 'loading',
      // The event has only the posted fields. The resource read fills the rest.
      event: messagePostedPayload(
        new Message({
          roomId: posted.roomId,
          body: posted.bodyPlaintext,
          inReplyTo: posted.inReplyTo,
          threadRootEventId: posted.threadRootEventId,
          echoOfEventId: posted.echoOfEventId,
          echoFromThreadRootEventId: posted.echoFromThreadRootEventId
        }),
        {}
      )
    };
    for (const store of this.#options.rooms.timelines(posted.roomId)) {
      store.ingestEvent(timelineEvent);
    }
  }

  /**
   * Reload the window of each loaded timeline of a room, or of all rooms when
   * `roomId` is empty. Thread timelines read the window around `anchorEventId`.
   * Room timelines do the same, or with `roomForward` read the events after
   * their newest loaded event.
   * An explicit cursor also supports authorization refreshes outside event application.
   */
  refreshWindows(
    roomId: string,
    anchorEventId: string | null,
    roomForward = false,
    minimumCursor = this.#options.eventCursor()
  ): void {
    const refresh = (store: MessagesStore, anchor: string | null, forward: boolean) => {
      const visibleAnchor = anchor
        ? (store.refreshAnchorForMessageMutation(anchor) ?? anchor)
        : null;
      this.#refreshWindow(store, visibleAnchor, forward, minimumCursor);
    };
    for (const [candidateRoomId, room] of this.#options.rooms.entries()) {
      if (roomId && candidateRoomId !== roomId) continue;
      if (room.messages) refresh(room.messages, anchorEventId, roomForward);
      for (const store of Object.values(room.threads)) refresh(store, anchorEventId, false);
    }
  }

  /** Invitation activity appears only in the room. A generic hint can also
   * refer to a response, which has no timeline row to anchor a read. */
  refreshInvitation(roomId: string, anchor: string | null): void {
    const store = this.#options.rooms.loaded(roomId)?.messages;
    if (store) this.#refreshWindow(store, anchor, false, this.#options.eventCursor());
  }

  /**
   * Read a changed message, and the messages that show it, once for every
   * loaded view of its room, including the file lists of closed threads.
   */
  reconcile(
    roomId: string,
    id: string,
    insert = false,
    threadRootEventId?: string,
    cursor = this.#options.eventCursor()
  ): void {
    if (!roomId || !id) return;
    const rooms = this.#options.rooms;
    const stores = rooms.timelines(roomId);
    const { files, pins } = rooms.loaded(roomId) ?? {};
    if (!stores.length && !files && !pins) return;
    const ids = new Set([id, ...stores.flatMap((store) => store.relatedMessageIds(id))]);
    for (const related of files?.relatedMessageIds(id) ?? []) ids.add(related);
    if (threadRootEventId) ids.add(threadRootEventId);
    const generation = this.#options.generation();
    let read: Promise<void> | undefined;
    for (const target of ids) {
      read = this.#reconciler.enqueue(roomId, target, target === id && insert, cursor);
    }
    if (read) this.#options.track(read, generation);
  }

  /** Reconcile retained messages in batches without replacing pages or scroll anchors. */
  refreshUIAccess(cursor: string): void {
    const generation = this.#options.generation();
    for (const [roomId, room] of this.#options.rooms.entries()) {
      const ids = new Set<string>();
      for (const store of this.#options.rooms.timelines(roomId)) {
        for (const { id, event } of store.events)
          if (event.kind === TimelineEventKind.MessagePosted && !event.deletedAt) ids.add(id);
      }
      for (const pin of room.pins?.items ?? []) if (pin.message) ids.add(pin.message.id);
      let read: Promise<void> | undefined;
      for (const id of ids) read = this.#reconciler.enqueue(roomId, id, false, cursor);
      if (read) this.#options.track(read, generation);
    }
  }

  /** Counts and previews cannot be merged locally. A missing name means an unseen deletion. */
  refreshEmojiReactions(names: ReadonlySet<string> | null, cursor: string): void {
    const affected = (r: { emoji: string }) =>
      names ? names.has(r.emoji.toLowerCase()) : resolveEmoji(r.emoji).kind === 'unknown';
    for (const [roomId, room] of this.#options.rooms.entries()) {
      const ids = new Set<string>();
      for (const store of this.#options.rooms.timelines(roomId)) {
        for (const { id, event } of store.events)
          if ('reactions' in event && event.reactions.some(affected)) ids.add(id);
      }
      for (const pin of room.pins?.items ?? [])
        if (pin.message?.reactions.some(affected)) ids.add(pin.message.id);
      for (const id of ids) this.reconcile(roomId, id, false, undefined, cursor);
    }
  }

  /** Remove a retracted message from the loaded views. Without a room, from every timeline. */
  retract(roomId: string, messageEventId: string, retractedAt: string): void {
    if (!messageEventId) return;
    const { files, pins } = this.#options.rooms.loaded(roomId) ?? {};
    files?.applyMessageUpdate(messageEventId, null, false);
    pins?.applyMessageRetraction(messageEventId);
    for (const store of this.#options.rooms.timelines(roomId || undefined)) {
      store.applyMessageRetraction(messageEventId, retractedAt);
    }
    for (const [id] of this.#options.rooms.entries()) {
      if (!roomId || id === roomId) this.refreshThreadSummaries(id);
    }
  }

  /**
   * Show a message change that this client made before its realtime event
   * arrives. Every loaded timeline of the room gets it, including closed
   * threads. A deletion applies at once; another change reloads the window
   * around the message when a timeline contains it.
   */
  applyLocalMutation(roomId: string, eventId: string, kind: LocalMessageMutation): void {
    // Capture the original before clearing its echo link. A removed echo
    // restores thread authority and the refreshed reply carries those grants.
    if (kind === 'message-deleted') this.reconcile(roomId, eventId);
    for (const store of this.#options.rooms.timelines(roomId)) {
      if (kind === 'message-deleted') {
        store.applyLocalMessageDeletion(eventId);
        continue;
      }
      const anchorEventId = store.refreshAnchorForMessageMutation(eventId);
      if (anchorEventId) void store.refreshCurrentWindow(anchorEventId);
    }
  }

  /** Apply the viewer's follow state of a thread without restarting a thread read. */
  setThreadFollowState(roomId: string, threadRootEventId: string, isFollowing: boolean): void {
    if (!roomId || !threadRootEventId) return;
    const room = this.#options.rooms.loaded(roomId);
    room?.messages?.setThreadRootFollowState(threadRootEventId, isFollowing);
    room?.threads[threadRootEventId]?.setThreadRootFollowState(threadRootEventId, isFollowing);
  }

  /** Discard the queued message reads of a room, for example when access to it ends. */
  invalidateRoom(roomId: string): void {
    this.#reconciler.invalidateRoom(roomId);
    this.#threadSummaryReads.delete(roomId);
  }

  /** Discard all queued message reads, for example at a projection reset. */
  reset(): void {
    this.#reconciler.reset();
    this.#threadSummaryReads.clear();
  }

  /**
   * Refresh loaded thread summaries without changing the timeline windows.
   * A deleted root is absent from batch reads but stays in its thread timeline.
   */
  refreshThreadSummaries(roomId: string): void {
    const roots = new Map<string, ((root: TimelineEventView) => void)[]>();
    for (const store of this.#options.rooms.timelines(roomId)) {
      for (const [id, apply] of store.captureThreadSummaries()) {
        const callbacks = roots.get(id) ?? [];
        callbacks.push(apply);
        roots.set(id, callbacks);
      }
    }
    const owner = Symbol();
    this.#threadSummaryReads.set(roomId, owner);
    const generation = this.#options.generation();
    const cursor = this.#options.eventCursor();
    const current = () =>
      this.#threadSummaryReads.get(roomId) === owner && generation === this.#options.generation();
    const read = async () => {
      try {
        const ids = [...roots.keys()];
        for (let start = 0; start < ids.length; start += MESSAGE_BATCH_SIZE) {
          if (!current()) return;
          const batch = ids.slice(start, start + MESSAGE_BATCH_SIZE);
          // A single thread read also covers a deleted root in one request.
          const resources =
            batch.length === 1 ? [] : await this.#options.readMessages(roomId, batch, cursor);
          const messages = new Map(
            resources.map(({ message, timeline }) => [message.id, timeline])
          );
          for (const id of batch) {
            if (!current()) return;
            const root =
              messages.get(id) ?? (await this.#options.readThreadRoot(roomId, id, cursor));
            if (!current()) return;
            if (root) for (const apply of roots.get(id)!) apply(root);
          }
        }
      } catch (error) {
        if (current()) throw error;
      } finally {
        if (this.#threadSummaryReads.get(roomId) === owner) this.#threadSummaryReads.delete(roomId);
      }
    };
    this.#options.track(read(), generation);
  }

  /**
   * Run one window read at a time for each timeline. Keep every distinct
   * request of the current generation that arrives while a read runs.
   */
  #refreshWindow(
    store: MessagesStore,
    anchorEventId: string | null,
    forward: boolean,
    minimumCursor: string | undefined
  ): void {
    const generation = this.#options.generation();
    const waiting = this.#windowQueues.get(store);
    if (waiting) {
      // Opaque cursors cannot be sorted. Only identical requests can be dropped.
      const duplicate = waiting.some(
        (request) =>
          request.generation === generation &&
          request.anchorEventId === anchorEventId &&
          request.forward === forward &&
          request.minimumCursor === minimumCursor
      );
      if (!duplicate) waiting.push({ anchorEventId, forward, minimumCursor, generation });
      return;
    }
    this.#windowQueues.set(store, []);
    const read = store
      .refreshCurrentWindow(
        anchorEventId,
        forward,
        minimumCursor,
        () => generation === this.#options.generation()
      )
      .finally(() => {
        // A reset makes the requests of older generations stale.
        const [next, ...rest] = (this.#windowQueues.get(store) ?? []).filter(
          (request) => request.generation === this.#options.generation()
        );
        this.#windowQueues.delete(store);
        if (!next) return;
        this.#refreshWindow(store, next.anchorEventId, next.forward, next.minimumCursor);
        this.#windowQueues.get(store)?.push(...rest);
      });
    this.#options.track(read, generation);
  }
}
