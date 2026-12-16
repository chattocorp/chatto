import { serverUi } from '$lib/state/server/serverUi';
import type { OptimisticRoomReadHandle } from '$lib/state/server/roomUnread';
import { serverRegistry } from '$lib/client';

/** Mark one room read while keeping the local unread indicator optimistic and race-safe. */
export async function markNavigationRoomAsRead(serverId: string, roomId: string): Promise<boolean> {
  const store = serverRegistry.getStore(serverId);
  const optimisticRead = serverUi(store).roomUnread.beginOptimisticRead(roomId);
  try {
    await store.readState.markRoomAndThreadsAsRead(roomId);
    optimisticRead.commit();
    return true;
  } catch (error) {
    optimisticRead.rollback();
    console.error('Failed to mark room as read:', error);
    return false;
  }
}

/** Keep the optimistic room indicators in step with the server-wide action. */
export async function markNavigationServerAsRead(serverId: string): Promise<boolean> {
  const store = serverRegistry.getStore(serverId);
  const unread = serverUi(store).roomUnread;
  const revision = unread.captureSnapshotRevision();
  const reads = new Map<string, OptimisticRoomReadHandle>();
  try {
    const failed = new Set(
      await store.readState.markServerAsRead((rooms, targets) => {
        unread.updateRooms(rooms, revision);
        unread.resolveUnknownUnread();
        for (const id of targets) reads.set(id, unread.beginOptimisticRead(id));
      })
    );
    for (const [id, read] of reads) {
      if (failed.has(id)) read.rollback();
      else read.commit();
    }
    return failed.size === 0;
  } catch (error) {
    for (const read of reads.values()) read.rollback();
    console.error('Failed to mark server as read:', error);
    return false;
  }
}
