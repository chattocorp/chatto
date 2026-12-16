import { createReadStateAPI } from '../api/readState.js';
import {
  createRoomDirectoryAPI,
  RoomDirectoryScope,
  type DirectoryRoomSummary
} from '../api/roomDirectory.js';
import { mapWithConcurrency } from '../util/mapWithConcurrency.js';
import type { ServerConnection } from './serverConnection.js';

/** The views to refresh after a successful read or a realtime viewer-state hint. */
export type ReadStateChange =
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

  /**
   * Mark each active, readable joined room, including rooms with only unread replies.
   * Report the snapshot before writes for optimistic views. Return the IDs of
   * failed rooms. A change of viewer or projection stops the operation.
   */
  async markServerAsRead(
    onSnapshot?: (rooms: DirectoryRoomSummary[], targets: string[]) => void
  ): Promise<string[]> {
    const check = this.captureSession();
    const rooms = await this.connection
      .getAPI(createRoomDirectoryAPI)
      .listRooms(RoomDirectoryScope.ALL);
    check();
    const targets = rooms
      .filter((room) => !room.archived && room.isMember && room.canReadMessages !== false)
      .map((room) => room.id);
    onSnapshot?.(rooms, targets);
    const results = await mapWithConcurrency(targets, 6, async (roomId) => {
      check();
      try {
        await this.markRoomAndThreadsAsRead(roomId);
        return true;
      } catch {
        return false;
      }
    });
    check();
    return targets.filter((_, index) => !results[index]);
  }

  private async mark(change: ReadStateChange, { upToEventId, signal }: ReadOptions) {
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
