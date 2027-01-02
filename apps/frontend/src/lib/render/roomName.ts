import { m } from '$lib/i18n/messages';
import { RoomKind } from '@chatto/client/api/roomDirectory';
import { roomDisplayName, type RoomLabels, type RoomListItem } from '@chatto/client/server/rooms';
import type { NavigationStore, RoomsListItem } from '$lib/state/servers/navigation';
import { directMessageLabels } from './directMessageLabels';

/** Returns the localized labels for rooms without a name of their own. */
export function roomLabels(): RoomLabels {
  return {
    ...directMessageLabels(),
    unnamedRoom: m('common.group_conversation'),
    membersAndOthers: (names, count) => m('common.members_and_others_count', { names, count })
  };
}

/**
 * Returns the text that names a room of the room list for the viewer: its
 * name, or the names of its members for a DM or a private room without a
 * name. See `roomDisplayName`.
 */
export function roomListName(
  room: Pick<RoomListItem, 'name' | 'type' | 'members' | 'memberCount'>,
  currentUserId: string | null | undefined,
  getDisplayName?: (userId: string, fallback: string) => string
): string {
  return roomDisplayName(room, currentUserId, roomLabels, getDisplayName);
}

/**
 * Room lists indexed by room ID. The navigation returns the same array until
 * the room list changes, so each list is indexed once, and rows of long lists
 * look up their room in constant time.
 */
const roomIndexes = new WeakMap<readonly RoomsListItem[], Map<string, RoomsListItem>>();

/** Returns the room of the room list with this ID, or undefined when the list does not have it. */
export function listedRoom(
  navigation: Pick<NavigationStore, 'rooms'>,
  roomId: string | null | undefined
): RoomsListItem | undefined {
  if (!roomId) return undefined;
  const rooms = navigation.rooms;
  let index = roomIndexes.get(rooms);
  if (!index) {
    index = new Map(rooms.map((room) => [room.id, room]));
    roomIndexes.set(rooms, index);
  }
  return index.get(roomId);
}

/**
 * Returns the text that names a channel room that a view knows by its ID and
 * name, for example from a search result or a notification. It uses the room
 * list entry when the viewer has one, so that a private room without a name
 * shows its members. Returns an empty string for a DM, which views name from
 * its participants.
 */
export function roomNameById(
  navigation: Pick<NavigationStore, 'rooms' | 'currentUserId'>,
  roomId: string | null | undefined,
  name: string | null | undefined,
  getDisplayName?: (userId: string, fallback: string) => string
): string {
  const room = listedRoom(navigation, roomId);
  if (room?.type === RoomKind.DM) return '';
  if (room) return roomListName(room, navigation.currentUserId, getDisplayName);
  return name || m('common.group_conversation');
}
