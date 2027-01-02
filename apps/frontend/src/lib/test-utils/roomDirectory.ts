import { RoomKind } from '@chatto/client/api/roomDirectory';
import type { RoomsListItem } from '$lib/state/servers/navigation';
import { RoomDirectoryStore, type RoomDirectoryNavigation } from '$lib/state/servers/roomDirectory';

/** Exercise membership changes without a realtime transport. */
export function createTestRoomDirectory(navigation: RoomDirectoryNavigation) {
  const stubRoomAPI = {
    joinRoom: async () => null,
    leaveRoom: async () => true,
    joinGroup: async () => []
  };
  const stubMemberDirectoryAPI = {
    listRoomMembers: async () => ({ members: [], totalCount: 0, hasMore: false })
  };

  return new RoomDirectoryStore(navigation, stubMemberDirectoryAPI, stubRoomAPI);
}

export function previewRoom(id: string, overrides: Partial<RoomsListItem> = {}): RoomsListItem {
  return {
    id,
    name: id,
    type: RoomKind.CHANNEL,
    isUniversal: false,
    viewerCanJoinRoom: true,
    viewerIsMember: false,
    viewerCanManageRoom: false,
    viewerNotificationCount: 0,
    viewerImportantNotificationCount: 0,
    members: [],
    ...overrides
  };
}

export function previewDirectory(rooms: RoomsListItem[], isInitialLoading = false) {
  return createTestRoomDirectory({
    rooms,
    roomGroups: [],
    isInitialLoading,
    isRoomMember: (id) => rooms.some((room) => room.id === id && room.viewerIsMember)
  });
}
