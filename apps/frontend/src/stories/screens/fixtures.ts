import { PresenceStatus } from '@chatto/api-types/api/v1/presence_pb';
import { RoomFormat } from '@chatto/api-types/api/v1/rooms_pb';
import { RoomKind } from '@chatto/client/api/roomDirectory';
import type { RoomsListGroup, RoomsListItem } from '$lib/state/server/navigation';
import type { UserAvatarUserView } from '@chatto/client/timeline/users';

/** Deterministic people and rooms that all screen stories share. */
function person(
  login: string,
  displayName: string,
  presenceStatus = PresenceStatus.OFFLINE
): UserAvatarUserView {
  return { id: login, login, displayName, deleted: false, avatarUrl: null, presenceStatus };
}

export const people = {
  alice: person('alice', 'Alice Winter', PresenceStatus.ONLINE),
  bob: person('bob', 'Bob Keller', PresenceStatus.ONLINE),
  amara: person('amara', 'Amara Okafor', PresenceStatus.AWAY),
  haruka: person('haruka', 'Haruka Sato', PresenceStatus.DO_NOT_DISTURB),
  priya: person('priya', 'Priya Raman'),
  ingrid: person('ingrid', 'Ingrid Halvorsen')
};

function room(
  id: string,
  description: string,
  memberCount: number,
  overrides: Partial<RoomsListItem> = {}
) {
  return {
    id,
    name: id,
    description,
    memberCount,
    archived: false,
    type: RoomKind.CHANNEL,
    isUniversal: false,
    viewerCanJoinRoom: true,
    viewerIsMember: true,
    viewerCanManageRoom: false,
    viewerNotificationCount: 0,
    viewerImportantNotificationCount: 0,
    members: [],
    ...overrides
  };
}

export const rooms = [
  room('announcements', 'Announcements and news', 27, { isUniversal: true }),
  room('general', 'General discussion', 24),
  room('engineering', 'Day-to-day engineering chat, reviews, and incidents.', 17),
  room('design', 'Design reviews, the design system, and pretty pictures.', 8),
  room('support', 'Customer issues, escalations, and the occasional fire.', 7),
  room('voice-lounge', 'Drop in for a call.', 4, {
    format: RoomFormat.CALL,
    viewerIsMember: false
  }),
  room('community-chat', 'Start a conversation here.', 12)
];

export const roomGroups: RoomsListGroup[] = [
  {
    id: 'lobby',
    name: 'Lobby',
    roomIds: rooms.slice(0, 6).map(({ id }) => id),
    viewerCanCreateRoom: false,
    viewerCanManageGroup: false
  },
  {
    id: 'community',
    name: 'Community Rooms',
    roomIds: ['community-chat'],
    viewerCanCreateRoom: true,
    viewerCanManageGroup: false
  }
];
