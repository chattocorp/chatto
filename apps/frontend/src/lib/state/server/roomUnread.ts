import { ReactiveMap, ReactiveSet, signal } from '@chatto/client/reactivity';
import { OptimisticMutationRegistry } from '@chatto/client/util/optimisticMutations';
import type { ServerProjectionStore } from '@chatto/client/server/projection';

export type OptimisticRoomReadHandle = {
  commit(): void;
  rollback(): void;
};

type ProjectedUnreadSource = Pick<ServerProjectionStore, 'rooms' | 'viewer'>;

/**
 * Optimistic overlays for projection-owned room Badge attention.
 *
 * Authoritative Badge answers are read directly from `ServerProjectionStore`.
 * Local posting and reading actions can temporarily override one room until
 * the next room viewer-state operation acknowledges that command. The message
 * read cursor is separate and continues to place the "New messages" divider.
 */
export class RoomUnreadStore {
  private roomOverrides = new ReactiveMap<string, boolean>();
  private optimisticReadRooms = new ReactiveSet<string>();
  private optimisticReads = new OptimisticMutationRegistry();
  readonly #unknownUnreadResolved = signal(false);

  constructor(private readonly getProjection?: () => ProjectedUnreadSource) {}

  private optimisticReadKey(roomId: string): string {
    return `room:${roomId}`;
  }

  private invalidateOptimisticRead(roomId: string): void {
    this.optimisticReads.clear(this.optimisticReadKey(roomId));
    this.optimisticReadRooms.delete(roomId);
  }

  /** A local update supersedes any pending read for this room. */
  setRoomUnread(roomId: string, unread: boolean): void {
    this.invalidateOptimisticRead(roomId);
    this.roomOverrides.set(roomId, unread);
  }

  /** Hide attention immediately. Only the latest pending read can settle. */
  beginOptimisticRead(roomId: string): OptimisticRoomReadHandle {
    const token = this.optimisticReads.createToken();
    const key = this.optimisticReadKey(roomId);

    this.optimisticReads.mark(key, token);
    this.optimisticReadRooms.add(roomId);

    return {
      commit: () => {
        if (!this.optimisticReads.isCurrent(key, token)) return;
        this.roomOverrides.set(roomId, false);
        this.invalidateOptimisticRead(roomId);
      },
      rollback: () => {
        if (!this.optimisticReads.isCurrent(key, token)) return;
        this.invalidateOptimisticRead(roomId);
      }
    };
  }

  get hasAnyUnread(): boolean {
    if (this.getFirstUnreadRoomId() !== null) return true;
    if (this.#unknownUnreadResolved.get()) return false;
    const projection = this.getProjection?.();
    return projection?.rooms.size === 0
      ? (projection.viewer?.viewerState?.hasUnreadRooms ?? false)
      : false;
  }

  getFirstUnreadRoomId(): string | null {
    const roomIds = new Set<string>(this.roomOverrides.keys());
    for (const roomId of this.getProjection?.().rooms.keys() ?? []) roomIds.add(roomId);
    for (const roomId of roomIds) if (this.roomIsUnread(roomId)) return roomId;
    return null;
  }

  roomIsUnread(roomId: string): boolean {
    if (this.optimisticReadRooms.has(roomId)) return false;
    const override = this.roomOverrides.get(roomId);
    if (override !== undefined) return override;
    return this.getProjection?.().rooms.get(roomId)?.viewerState?.hasUnread ?? false;
  }

  /** Hide the viewer fallback until the next viewer operation. */
  resolveUnknownUnread(): void {
    this.#unknownUnreadResolved.set(true);
  }

  /** Clear only local overlays confirmed by this projected unread value. */
  acknowledgeRoomProjection(roomId: string, hasUnread: boolean | undefined): void {
    if (hasUnread === undefined) return;
    if (hasUnread && this.optimisticReadRooms.has(roomId)) return;
    if (hasUnread === false) this.invalidateOptimisticRead(roomId);
    this.roomOverrides.delete(roomId);
  }

  /** Remove all local state when the projected room itself disappears. */
  removeRoomProjection(roomId: string): void {
    this.invalidateOptimisticRead(roomId);
    this.roomOverrides.delete(roomId);
  }

  /** A viewer operation supersedes the server-level fallback overlay. */
  acknowledgeViewerProjection(): void {
    this.#unknownUnreadResolved.set(false);
  }

  clear(): void {
    this.optimisticReads.clearAll();
    this.optimisticReadRooms.clear();
    this.roomOverrides.clear();
    this.#unknownUnreadResolved.set(false);
  }
}
