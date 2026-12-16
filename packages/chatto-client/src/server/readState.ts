import { createReadStateAPI } from '../api/readState.js';
import type { ServerConnection } from './serverConnection.js';

/** The views to refresh after a successful read or a realtime viewer-state hint. */
export type ReadStateChange =
  | { scope: 'server' }
  | { scope: 'room' | 'roomAndThreads'; roomId: string }
  | { scope: 'thread'; roomId: string; threadRootEventId: string; upToEventId?: string };

type ReadOptions = { upToEventId?: string; signal?: AbortSignal };

/** Read actions for one server. The server projections remain the source of unread state. */
export class ReadStateStore {
  constructor(
    private readonly connection: ServerConnection,
    private readonly generation: () => number,
    private readonly reconcile: (change: ReadStateChange) => void
  ) {}

  /** Advance the room timeline only, optionally through a visible message. */
  markRoomAsRead(roomId: string, options: ReadOptions = {}) {
    return this.mark({ scope: 'room', roomId }, options);
  }

  /** Advance a single thread, optionally through a visible reply. */
  markThreadAsRead(roomId: string, threadRootEventId: string, options: ReadOptions = {}) {
    return this.mark(
      { scope: 'thread', roomId, threadRootEventId, upToEventId: options.upToEventId },
      options
    );
  }

  /** Explicitly cover the room and all replies that exist at the time of the read. */
  markRoomAndThreadsAsRead(roomId: string) {
    return this.mark({ scope: 'roomAndThreads', roomId }, {});
  }

  /** Apply one server-wide cutoff without listing rooms or sending per-room commands. */
  async markServerAsRead(): Promise<void> {
    const check = this.captureSession();
    await this.connection.getAPI(createReadStateAPI).markServerAsRead();
    check();
    this.reconcile({ scope: 'server' });
  }

  private async mark(
    change: Exclude<ReadStateChange, { scope: 'server' }>,
    { upToEventId, signal }: ReadOptions
  ) {
    const check = this.captureSession();
    const api = this.connection.getAPI(createReadStateAPI);
    const { roomId } = change;
    const result =
      change.scope === 'thread'
        ? await api.markThreadAsRead(
            { roomId, threadRootEventId: change.threadRootEventId, upToEventId },
            { signal }
          )
        : await api.markRoomAsRead(
            { roomId, upToEventId, includeThreads: change.scope === 'roomAndThreads' },
            { signal }
          );
    signal?.throwIfAborted();
    check();
    this.reconcile(change);
    return result;
  }

  private captureSession() {
    const generation = this.generation();
    const viewer = this.connection.dataGeneration;
    return () => {
      if (generation !== this.generation() || viewer !== this.connection.dataGeneration) {
        throw new DOMException('Read superseded by a session reset', 'AbortError');
      }
    };
  }
}
