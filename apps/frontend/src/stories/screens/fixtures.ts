import { page } from '$app/state';
import { PresenceStatus } from '@chatto/api-types/api/v1/presence_pb';
import { RoomFormat } from '@chatto/api-types/api/v1/rooms_pb';
import { RoomKind } from '@chatto/client/api/roomDirectory';
import { expect, waitFor, within } from 'storybook/test';
import { NO_SERVER_PERMISSIONS, type ServerPermissions } from '@chatto/client/server/permissions';
import type { RoomsListGroup, RoomsListItem } from '$lib/state/servers/navigation';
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

export function room(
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

/** Every permission flag, as an owner has them. */
export const ownerPermissions = Object.fromEntries(
  Object.keys(NO_SERVER_PERMISSIONS).map((permission) => [permission, true])
) as ServerPermissions;

/** Sidebar state over the shared rooms, for pages that read `serverUi(store).navigation`. */
export const navigation = {
  rooms,
  roomGroups,
  currentUserId: people.alice.id,
  isInitialLoading: false,
  isRoomMember: (id: string) => rooms.some((room) => room.id === id && room.viewerIsMember)
};

// Each screen needs its own SvelteKit route state on the docs page.
export const screenParameters = {
  layout: 'fullscreen',
  docs: { story: { inline: false } }
} as const;

/** Create a Storybook beforeEach hook that makes `$app/state` report the given route as the current page. */
export function mockRoute(id: string, params: Record<string, string> = {}) {
  const allParams = { ...(id.includes('[serverId]') && { serverId: '-' }), ...params };
  const path = Object.entries(allParams).reduce(
    (result, [name, value]) => result.replace(`[${name}]`, value),
    id
  );
  return () => {
    Object.assign(page, {
      url: new URL(path, 'https://chatto.example.test'),
      params: allParams,
      route: { id },
      state: {}
    });
  };
}

/** Play function that waits until the text editor on the page has loaded and its toolbar works. */
export async function waitForTextEditor({ canvasElement }: { canvasElement: HTMLElement }) {
  await waitFor(() => {
    for (const button of within(canvasElement).getAllByRole('button', { name: 'Bold' })) {
      expect(button).toBeEnabled();
    }
  });
}
