/** Resolve follow state for thread notifications outside the loaded room timelines. */
import { createMessageResourcesAPI } from '../api/messageResources.js';
import { createRoomTimelineAPI } from '../api/roomTimeline.js';
import { ReactiveMap, untrack } from '../reactivity/index.js';
import { TimelineEventKind } from '../timeline/timelineEvents.js';
import type { ServerStateStore } from './store.js';

type Target = { roomId: string; threadRootId: string };
type Entry = { roomId: string; following: boolean | null };

function key(roomId: string, root: string): string {
  return `${roomId}\u0000${root}`;
}

/**
 * A message notification can survive an unfollow or arrive without any follow.
 * Retain only the follow flags for the current unread targets. A realtime
 * change replaces the entry so that an earlier lookup cannot overwrite it.
 */
export class NotificationThreadFollows {
  readonly #entries = new ReactiveMap<string, Entry>();
  readonly #store: ServerStateStore;

  constructor(store: ServerStateStore) {
    this.#store = store;
  }

  /** Subscribe while the indicator is mounted. The returned function stops all updates. */
  connect(): () => void {
    const stop = this.#store.onUpdate(({ event }) => {
      if (event?.event.case !== 'threadViewerStateChanged') return;
      const { roomId, threadRootEventId, isFollowing } = event.event.value;
      const id = key(roomId, threadRootEventId);
      if (this.#entries.has(id)) this.#entries.set(id, { roomId, following: isFollowing });
    });
    const reset = this.#store.onReset(() => this.#entries.clear());
    const lost = this.#store.onRoomAccessLost(({ roomId }) => {
      for (const [id, entry] of this.#entries)
        if (entry.roomId === roomId) this.#entries.delete(id);
    });
    return () => {
      stop();
      reset();
      lost();
      this.#entries.clear();
    };
  }

  /** Track only the unloaded roots of the current unread notification window (at most 50). */
  sync(targets: readonly Target[]): void {
    untrack(() => {
      const current = new Set<string>();
      const rooms = new Map<string, Map<string, Entry>>();
      for (const { roomId, threadRootId } of targets) {
        const id = key(roomId, threadRootId);
        current.add(id);
        if (this.#entries.has(id)) continue;
        const entry = { roomId, following: null };
        this.#entries.set(id, entry);
        const roots = rooms.get(roomId) ?? new Map<string, Entry>();
        roots.set(threadRootId, entry);
        rooms.set(roomId, roots);
      }
      for (const id of this.#entries.keys()) if (!current.has(id)) this.#entries.delete(id);
      for (const [roomId, roots] of rooms) void this.#resolve(roomId, roots);
    });
  }

  /** True only after a read or a realtime event confirms a follow. */
  follows(roomId: string, root: string): boolean {
    return this.#entries.get(key(roomId, root))?.following === true;
  }

  async #resolve(roomId: string, roots: Map<string, Entry>): Promise<void> {
    const connection = this.#store.connection;
    const apply = (root: string, entry: Entry, following?: boolean | null) => {
      const id = key(roomId, root);
      if (this.#entries.get(id) !== entry) return;
      // Leave failures eligible for a retry on the next notification refresh.
      if (following == null) this.#entries.delete(id);
      else this.#entries.set(id, { roomId, following });
    };
    try {
      const resources = await connection
        .getAPI(createMessageResourcesAPI)
        .read(roomId, [...roots.keys()]);
      for (const { message } of resources) {
        const entry = roots.get(message.id);
        if (!entry) continue;
        apply(message.id, entry, message.thread?.viewerState?.isFollowing);
        roots.delete(message.id);
      }
    } catch {
      for (const [root, entry] of roots) apply(root, entry);
      return;
    }
    // BatchGetMessages omits deleted roots. A thread with visible replies still has a root.
    for (const [root, entry] of roots) {
      if (this.#entries.get(key(roomId, root)) !== entry) continue;
      try {
        const page = await connection.getAPI(createRoomTimelineAPI).getThreadEventsAround({
          roomId,
          threadRootEventId: root,
          eventId: root,
          limit: 1
        });
        const event = page.events.find((row) => row.id === root)?.event;
        apply(
          root,
          entry,
          event?.kind === TimelineEventKind.MessagePosted ? event.viewerIsFollowingThread : null
        );
      } catch {
        apply(root, entry);
      }
    }
  }
}
