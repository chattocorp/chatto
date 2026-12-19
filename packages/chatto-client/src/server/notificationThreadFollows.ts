/** Resolve follow state for thread notifications outside the loaded room timelines. */
import { MessageService } from '@chatto/api-types/api/v1/messages_connect';
import { ThreadService } from '@chatto/api-types/api/v1/threads_connect';
import type { CallOptions } from '@connectrpc/connect';
import {
  createChattoClient,
  isNetworkError,
  skipNetworkRetry,
  type ConnectAPIConfig
} from '../api/connect.js';
import { ReactiveMap, untrack } from '../reactivity/index.js';
import type { ServerStateStore } from './store.js';

type Target = { roomId: string; threadRootId: string };
type Entry = { roomId: string; following: boolean | null };
type FollowRead<T extends object> = T | 'retryLater' | 'aborted';

// Follow checks need only the root's viewer state, without author hydration.
function followClients(config: ConnectAPIConfig) {
  return {
    messages: createChattoClient(MessageService, config),
    threads: createChattoClient(ThreadService, config)
  };
}

/** End backoff immediately when the lookup loses its owner or access. */
function waitForRetry(delay: number, signal: AbortSignal): Promise<void> {
  return new Promise((resolve) => {
    const finish = () => {
      clearTimeout(timer);
      signal.removeEventListener('abort', finish);
      resolve();
    };
    const timer = setTimeout(finish, delay);
    signal.addEventListener('abort', finish);
  });
}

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
  readonly #pending = new Map<AbortController, string>();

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
    const reset = this.#store.onReset(() => this.#clear());
    const lost = this.#store.onRoomAccessLost(({ roomId }) => this.#clear(roomId));
    return () => {
      stop();
      reset();
      lost();
      this.#clear();
    };
  }

  #clear(roomId?: string): void {
    for (const [controller, room] of this.#pending) {
      if (roomId === undefined || roomId === room) controller.abort();
    }
    for (const [id, entry] of this.#entries) {
      if (roomId === undefined || roomId === entry.roomId) this.#entries.delete(id);
    }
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

  /** Retry only network failures. Each attempt needs a fresh deadline, including after a timeout. */
  async #read<T extends object>(
    roomId: string,
    read: (options: CallOptions) => Promise<T>
  ): Promise<FollowRead<T>> {
    const controller = new AbortController();
    const { signal } = controller;
    this.#pending.set(controller, roomId);
    try {
      for (const delay of [0, 500, 1500]) {
        if (delay) await waitForRetry(delay, signal);
        if (signal.aborted) return 'aborted';
        try {
          // The transport's own retries would multiply the attempt limit.
          return await read({ signal, timeoutMs: 10000, ...skipNetworkRetry() });
        } catch (error) {
          if (signal.aborted) return 'aborted';
          if (!isNetworkError(error)) break;
        }
      }
      // #clear removes canceled entries. Release other failed lookups for the next sync.
      return 'retryLater';
    } finally {
      this.#pending.delete(controller);
    }
  }

  async #resolve(roomId: string, roots: Map<string, Entry>): Promise<void> {
    const { messages, threads } = this.#store.connection.getAPI(followClients);
    const apply = (root: string, entry: Entry, following?: boolean | null) => {
      const id = key(roomId, root);
      if (this.#entries.get(id) !== entry) return;
      if (following == null) this.#entries.delete(id);
      else this.#entries.set(id, { roomId, following });
    };
    const batch = await this.#read(roomId, (options) =>
      messages.batchGetMessages({ roomId, eventIds: [...roots.keys()] }, options)
    );
    if (batch === 'aborted') return;
    if (batch === 'retryLater') {
      for (const [root, entry] of roots) apply(root, entry);
      return;
    }
    for (const message of batch.messages) {
      const entry = roots.get(message.id);
      if (!entry) continue;
      apply(message.id, entry, message.thread?.viewerState?.isFollowing);
      roots.delete(message.id);
    }
    // BatchGetMessages omits deleted roots. A thread with visible replies still has a root.
    for (const [root, entry] of roots) {
      if (this.#entries.get(key(roomId, root)) !== entry) continue;
      const response = await this.#read(roomId, (options) =>
        threads.getThreadEventsAround(
          {
            roomId,
            threadRootEventId: root,
            eventId: root,
            limit: 1
          },
          options
        )
      );
      if (response === 'aborted') continue;
      const event =
        response === 'retryLater'
          ? undefined
          : response.page?.events.find((row) => row.id === root)?.event;
      apply(
        root,
        entry,
        event?.case === 'messagePosted'
          ? event.value.message?.thread?.viewerState?.isFollowing
          : null
      );
    }
  }
}
