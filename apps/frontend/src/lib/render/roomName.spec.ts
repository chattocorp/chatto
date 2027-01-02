import { describe, expect, it } from 'vitest';
import { PresenceStatus } from '@chatto/api-types/api/v1/presence_pb';
import { RoomKind } from '@chatto/client/api/roomDirectory';
import type { RoomsListItem } from '$lib/state/servers/navigation';
import { roomNameById } from './roomName';

function room(id: string, overrides: Partial<RoomsListItem> = {}): RoomsListItem {
  return {
    id,
    name: '',
    type: RoomKind.CHANNEL,
    isUniversal: false,
    viewerIsMember: true,
    viewerCanJoinRoom: false,
    viewerCanManageRoom: false,
    members: [],
    viewerNotificationCount: 0,
    viewerImportantNotificationCount: 0,
    ...overrides
  };
}

const member = (id: string, displayName: string) => ({
  id,
  login: id,
  displayName,
  presenceStatus: PresenceStatus.UNSPECIFIED
});

describe('roomNameById', () => {
  const navigation = {
    currentUserId: 'self',
    rooms: [
      room('named', { name: 'Book club', isPrivate: true }),
      room('unnamed', {
        isPrivate: true,
        members: [member('self', 'Self'), member('ana', 'Ana'), member('ben', 'Ben')]
      }),
      room('dm', { type: RoomKind.DM, members: [member('self', 'Self'), member('ana', 'Ana')] })
    ]
  };

  it('uses the room list entry for a known room', () => {
    expect(roomNameById(navigation, 'named', 'stale')).toBe('Book club');
    expect(roomNameById(navigation, 'unnamed', '')).toBe('Ana, Ben');
  });

  it('leaves DM names to their participant views', () => {
    expect(roomNameById(navigation, 'dm', '')).toBe('');
  });

  it('uses the given name or the fallback for an unknown room', () => {
    expect(roomNameById(navigation, 'other', 'General')).toBe('General');
    expect(roomNameById(navigation, 'other', '')).toBe('Group conversation');
  });
});
