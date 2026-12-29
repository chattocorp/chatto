import { batch, signal } from '../reactivity/index.js';
import { createThreadAPI, ThreadOrder } from '../api/threads.js';
import type { ServerConnection } from '../server/serverConnection.js';
import {
  isMessagePostedEvent,
  type MessagePostedPayload,
  type TimelineEventView
} from '../timeline/timelineEvents.js';

/** Topics that one {@link RoomThreadsStore} page reads. */
export const ROOM_THREADS_PAGE_SIZE = 30;

/** The read that a {@link RoomThreadsStore} needs. */
type RoomThreadsAPI = Pick<ReturnType<typeof createThreadAPI>, 'listRoomThreads'>;

/** A root message whose thread is a topic of the list: a root with a thread. */
export type RoomThreadRoot = TimelineEventView & { event: MessagePostedPayload };

/**
 * The established threads of one room, for example the topics of a Forum
 * room. Each item is a root message with its thread summary: title, reply
 * count, last activity, participants, and the viewer's unread state.
 *
 * The list loads while a consumer retains it, in pages with
 * `ThreadService.ListRoomThreads`. Realtime message reads update known rows
 * in place, so a row does not move under the reader. A new topic and a row
 * whose sort position can change are counted in {@link pendingCount} until
 * the host calls {@link applyPending}, which reads the list again in server
 * order. While the host shows the top of the list ({@link setTopVisible}),
 * the store applies them at once. A deleted or retracted root leaves the
 * list at once.
 */
export class RoomThreadsStore {
  readonly roomId: string;
  readonly #api: RoomThreadsAPI;

  readonly #itemsSignal = signal<RoomThreadRoot[]>([]);
  /** Topics in display order. Realtime updates replace rows in place. */
  get items(): RoomThreadRoot[] {
    return this.#itemsSignal.get();
  }

  readonly #orderSignal = signal<ThreadOrder>(ThreadOrder.ACTIVITY);
  /** Sort order of the list: latest activity (default) or newest topic. */
  get order(): ThreadOrder {
    return this.#orderSignal.get();
  }

  readonly #hasMoreSignal = signal(false);
  /** The server has more topics after the loaded ones. */
  get hasMore(): boolean {
    return this.#hasMoreSignal.get();
  }

  readonly #isInitialLoadingSignal = signal(true);
  /** No page has loaded yet for the current order. */
  get isInitialLoading(): boolean {
    return this.#isInitialLoadingSignal.get();
  }

  readonly #isLoadingMoreSignal = signal(false);
  get isLoadingMore(): boolean {
    return this.#isLoadingMoreSignal.get();
  }

  readonly #errorSignal = signal<unknown>(null);
  /** The error of the last failed first-page read, or null. */
  get error(): unknown {
    return this.#errorSignal.get();
  }

  readonly #loadMoreErrorSignal = signal<unknown>(null);
  /** The error of the last failed next-page read, or null. */
  get loadMoreError(): unknown {
    return this.#loadMoreErrorSignal.get();
  }

  readonly #pendingIdsSignal = signal<ReadonlySet<string>>(new Set());
  /**
   * The number of new topics and of topics with new activity that the list
   * does not show in their sort position yet. {@link applyPending} shows them.
   */
  get pendingCount(): number {
    return this.#pendingIdsSignal.get().size;
  }

  #retainCount = 0;
  /** The host shows the top of the list, so a change cannot move rows away from the reader. */
  #topVisible = false;
  /** Incremented by each change that makes older reads stale. */
  #epoch = 0;
  #loaded = false;
  #loading: Promise<void> | null = null;
  /** A realtime change arrived while a first-page read was in flight. */
  #changedDuringLoad = false;
  /**
   * Roots that left the list while a next page was loading. The page can be
   * older than the removal, so these roots do not come back from it.
   */
  #removedDuringLoadMore = new Set<string>();
  /**
   * Authoritative reads of roots that arrived while a next page was loading.
   * They replace the page's copies, which can be older.
   */
  #updatedDuringLoadMore = new Map<string, RoomThreadRoot>();
  #accessBlocked = false;
  #disposed = false;

  constructor(connection: ServerConnection, roomId: string, api?: RoomThreadsAPI) {
    this.roomId = roomId;
    this.#api = api ?? connection.getAPI(createThreadAPI);
  }

  /** Load the list while retained. Returns a function that ends the retention. */
  retain(): () => void {
    this.#retainCount++;
    if (this.#retainCount === 1 && !this.#loaded) void this.#reload();
    let retained = true;
    return () => {
      if (!retained) return;
      retained = false;
      this.#retainCount = Math.max(0, this.#retainCount - 1);
    };
  }

  /** Change the sort order and read the list again from the start. */
  setOrder(order: ThreadOrder): void {
    if (order === this.order) return;
    batch(() => {
      this.#orderSignal.set(order);
      this.#clear();
    });
    if (this.#retainCount > 0) void this.#reload();
  }

  /** Read the next page. Does nothing while a read is in progress or at the end. */
  async loadMore(): Promise<void> {
    if (!this.#loaded || this.#loading || this.isLoadingMore || !this.hasMore) return;
    if (this.#accessBlocked) return;
    const epoch = this.#epoch;
    this.#removedDuringLoadMore = new Set();
    this.#updatedDuringLoadMore = new Map();
    batch(() => {
      this.#isLoadingMoreSignal.set(true);
      this.#loadMoreErrorSignal.set(null);
    });
    try {
      const page = await this.#api.listRoomThreads({
        roomId: this.roomId,
        order: this.order,
        limit: ROOM_THREADS_PAGE_SIZE,
        offset: this.items.length
      });
      if (epoch !== this.#epoch) return;
      // Activity can reorder threads between offset reads. Keep each topic once.
      const known = new Set(this.items.map((item) => item.id));
      const removed = this.#removedDuringLoadMore;
      const updated = this.#updatedDuringLoadMore;
      const added = threadRoots(page.roots, this.roomId)
        .filter((root) => !known.has(root.id) && !removed.has(root.id))
        .map((root) => updated.get(root.id) ?? root);
      batch(() => {
        this.#itemsSignal.set([...this.items, ...added]);
        this.#hasMoreSignal.set(page.hasMore);
      });
    } catch (error) {
      if (epoch === this.#epoch) this.#loadMoreErrorSignal.set(error);
    } finally {
      if (epoch === this.#epoch) this.#isLoadingMoreSignal.set(false);
    }
  }

  /**
   * Show the pending topics in their sort position: read the loaded part of
   * the list again from the start.
   */
  applyPending(): Promise<void> {
    if (this.pendingCount === 0) return Promise.resolve();
    return this.#reload(Math.max(this.items.length, ROOM_THREADS_PAGE_SIZE));
  }

  /**
   * Tell the store whether the host shows the top of the list. While it does,
   * a change cannot move rows away from the reader, so the store shows
   * pending topics at once.
   */
  setTopVisible(visible: boolean): void {
    this.#topVisible = visible;
    if (visible) void this.applyPending();
  }

  /** Read the list again after a failure. */
  retry(): Promise<void> {
    return this.#reload(Math.max(this.items.length, ROOM_THREADS_PAGE_SIZE));
  }

  /**
   * Apply an authoritative read of one message of this room. `timeline` is
   * null when the message is not readable or was deleted.
   */
  applyMessageUpdate(id: string, timeline: TimelineEventView | null): void {
    if (this.#accessBlocked || this.#disposed) return;
    if (this.#loading) this.#changedDuringLoad = true;
    const index = this.items.findIndex((item) => item.id === id);
    const root = timeline && isThreadRoot(timeline, this.roomId) ? timeline : null;
    if (!root) {
      this.#remove(id);
      return;
    }
    if (this.isLoadingMore) this.#updatedDuringLoadMore.set(id, root);
    if (index < 0) {
      // A new titled root of this room is a new topic.
      if (this.#loaded) this.#markPending(id);
      return;
    }
    const previous = this.items[index];
    if (!previous) return;
    const next = [...this.items];
    next[index] = root;
    batch(() => {
      this.#itemsSignal.set(next);
      if (movesInList(next, index, sortKey(previous, this.order), this.order)) {
        this.#markPending(id);
      }
    });
  }

  /** Remove a retracted root from the list. */
  applyMessageRetraction(id: string): void {
    if (this.#loading) this.#changedDuringLoad = true;
    this.#remove(id);
  }

  /**
   * Clear the list. With `accessRevoked`, stop reading until
   * {@link restoreAfterAccessGrant}. With `rehydrateRetained`, read the list
   * again when a consumer retains it.
   */
  reset(options: { rehydrateRetained?: boolean; accessRevoked?: boolean } = {}): void {
    if (options.accessRevoked) this.#accessBlocked = true;
    this.#clear();
    if (options.rehydrateRetained && this.#retainCount > 0 && !this.#accessBlocked) {
      void this.#reload();
    }
  }

  /** Read again after access to the room's messages returned. */
  restoreAfterAccessGrant(): void {
    this.#accessBlocked = false;
    if (this.#retainCount > 0 && !this.#loaded) void this.#reload();
  }

  /** Stop all reads and clear the list. The store is not used again. */
  dispose(): void {
    this.#disposed = true;
    this.#accessBlocked = true;
    this.#retainCount = 0;
    this.#clear();
  }

  get isDisposed(): boolean {
    return this.#disposed;
  }

  #clear(): void {
    this.#epoch++;
    this.#loaded = false;
    this.#loading = null;
    this.#changedDuringLoad = false;
    batch(() => {
      this.#itemsSignal.set([]);
      this.#hasMoreSignal.set(false);
      this.#isInitialLoadingSignal.set(true);
      this.#isLoadingMoreSignal.set(false);
      this.#errorSignal.set(null);
      this.#loadMoreErrorSignal.set(null);
      this.#pendingIdsSignal.set(new Set());
    });
  }

  #reload(limit = ROOM_THREADS_PAGE_SIZE): Promise<void> {
    if (this.#accessBlocked) return Promise.resolve();
    const epoch = ++this.#epoch;
    this.#changedDuringLoad = false;
    this.#isLoadingMoreSignal.set(false);
    const load = (async () => {
      try {
        const page = await this.#api.listRoomThreads({
          roomId: this.roomId,
          order: this.order,
          limit: Math.min(limit, 100),
          offset: 0
        });
        if (epoch !== this.#epoch) return;
        batch(() => {
          this.#itemsSignal.set(threadRoots(page.roots, this.roomId));
          this.#hasMoreSignal.set(page.hasMore);
          this.#pendingIdsSignal.set(new Set());
          this.#errorSignal.set(null);
          this.#loaded = true;
        });
      } catch (error) {
        if (epoch === this.#epoch) this.#errorSignal.set(error);
      } finally {
        if (epoch === this.#epoch) {
          this.#loading = null;
          this.#isInitialLoadingSignal.set(false);
        }
      }
      // A change during the read can be missing from its result. Read once more.
      if (epoch === this.#epoch && this.#loaded && this.#changedDuringLoad) {
        await this.#reload(limit);
      }
    })();
    this.#loading = load;
    return load;
  }

  #markPending(id: string): void {
    const pending = this.#pendingIdsSignal.get();
    if (pending.has(id)) return;
    this.#pendingIdsSignal.set(new Set([...pending, id]));
    if (this.#topVisible) void this.applyPending();
  }

  #remove(id: string): void {
    if (this.isLoadingMore) this.#removedDuringLoadMore.add(id);
    const next = this.items.filter((item) => item.id !== id);
    batch(() => {
      if (next.length !== this.items.length) this.#itemsSignal.set(next);
      const pending = this.#pendingIdsSignal.get();
      if (pending.has(id)) {
        const remaining = new Set(pending);
        remaining.delete(id);
        this.#pendingIdsSignal.set(remaining);
      }
    });
  }
}

/** A readable root message of `roomId` that has a thread. */
function isThreadRoot(event: TimelineEventView, roomId: string): event is RoomThreadRoot {
  return (
    isMessagePostedEvent(event.event) &&
    event.event.roomId === roomId &&
    !event.event.threadRootEventId &&
    !event.event.deletedAt &&
    event.event.threadExists === true
  );
}

function threadRoots(roots: TimelineEventView[], roomId: string): RoomThreadRoot[] {
  return roots.filter((root): root is RoomThreadRoot => isThreadRoot(root, roomId));
}

/**
 * True when the row at `index` can need another position after its sort key
 * changed from `previousKey`. The first row keeps its position when its key
 * grows, because the list is in descending order; it moves only when its key
 * falls below the key of the next row, for example after its latest reply
 * is deleted.
 */
function movesInList(
  items: RoomThreadRoot[],
  index: number,
  previousKey: string,
  order: ThreadOrder
): boolean {
  const item = items[index];
  if (!item) return false;
  const key = sortKey(item, order);
  if (key === previousKey) return false;
  if (index > 0) return true;
  const following = items[1];
  return following !== undefined && key < sortKey(following, order);
}

/** The value that places a topic in the list for an order. */
function sortKey(root: RoomThreadRoot, order: ThreadOrder): string {
  return order === ThreadOrder.CREATED
    ? root.createdAt
    : (root.event.lastReplyAt ?? root.createdAt);
}
