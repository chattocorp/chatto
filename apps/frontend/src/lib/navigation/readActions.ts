import { serverUi } from '$lib/state/servers/serverUi';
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

/** Let the server set the cutoff. The client refreshes the viewer's projections. */
export async function markNavigationServerAsRead(serverId: string): Promise<boolean> {
  const store = serverRegistry.getStore(serverId);
  if (!store.serverInfo.supportsMarkServerRead) return false;
  try {
    await store.readState.markServerAsRead();
    serverUi(store).roomUnread.resolveUnknownUnread();
    return true;
  } catch (error) {
    console.error('Failed to mark server as read:', error);
    return false;
  }
}
