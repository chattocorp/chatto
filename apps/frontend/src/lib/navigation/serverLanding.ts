import { resolve } from '$app/paths';
import { serverIdToSegment } from '$lib/navigation';
import { getLastRoom } from '$lib/storage/lastRoom';

/** Open the last room or Overview directly, even for a host named `servers` (FDR-026). */
export function serverLandingPath(id: string): string {
  const serverId = serverIdToSegment(id);
  const roomId = getLastRoom(id);
  return roomId
    ? resolve('/chat/[serverId]/[roomId]', { serverId, roomId })
    : resolve('/chat/[serverId]/overview', { serverId });
}
