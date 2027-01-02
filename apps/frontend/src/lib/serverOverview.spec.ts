import { describe, expect, it } from 'vitest';
import { RoomKind } from '@chatto/client/api/roomDirectory';
import type { DirectoryRoom } from '$lib/state/servers/roomDirectory';
import type { RoomsListItem } from '$lib/state/servers/navigation';
import {
  catchUpRooms,
  isNewRoom,
  missingProfileItems,
  recentDirectMessages,
  roomsToJoin
} from './serverOverview';

function listed(id: string, overrides: Partial<RoomsListItem> = {}): RoomsListItem {
  return {
    id,
    name: id,
    type: RoomKind.CHANNEL,
    isUniversal: false,
    viewerIsMember: true,
    viewerCanJoinRoom: true,
    viewerCanManageRoom: false,
    viewerNotificationCount: 0,
    viewerImportantNotificationCount: 0,
    members: [],
    ...overrides
  };
}

describe('missingProfileItems', () => {
  it('lists empty profile fields in settings order', () => {
    expect(missingProfileItems({ description: '  ' })).toEqual([
      'logo',
      'banner',
      'description',
      'welcome_message'
    ]);
  });

  it('returns nothing for a complete profile', () => {
    expect(
      missingProfileItems({
        logoUrl: '/logo.png',
        bannerUrl: '/banner.png',
        description: 'A server',
        welcomeMessage: 'Hello'
      })
    ).toEqual([]);
  });
});

describe('catchUpRooms', () => {
  it('lists joined channel rooms with activity, important notifications first', () => {
    const unread = new Set(['quiet']);
    const rooms = [
      listed('quiet'),
      listed('idle'),
      listed('busy', { viewerNotificationCount: 3 }),
      listed('mention', { viewerNotificationCount: 2, viewerImportantNotificationCount: 1 }),
      listed('dm', { type: RoomKind.DM, viewerNotificationCount: 5 }),
      listed('other', { viewerIsMember: false, viewerNotificationCount: 1 })
    ];

    expect(catchUpRooms(rooms, (id) => unread.has(id))).toEqual([
      { id: 'mention', name: 'mention', importantCount: 1, otherCount: 1 },
      { id: 'busy', name: 'busy', importantCount: 0, otherCount: 3 },
      { id: 'quiet', name: 'quiet', importantCount: 0, otherCount: 0 }
    ]);
  });

  it('keeps at most the limit', () => {
    const rooms = ['a', 'b', 'c'].map((id) => listed(id, { viewerNotificationCount: 1 }));
    expect(catchUpRooms(rooms, () => false, undefined, 2).map((room) => room.id)).toEqual([
      'a',
      'b'
    ]);
  });
});

describe('isNewRoom', () => {
  const now = Date.parse('2026-11-26T12:00:00Z');

  it('treats rooms from the last seven days as new', () => {
    expect(isNewRoom('2026-11-20T12:00:01Z', now)).toBe(true);
    expect(isNewRoom('2026-11-19T12:00:00Z', now)).toBe(false);
  });

  it('treats unknown or invalid creation times as not new', () => {
    expect(isNewRoom(null, now)).toBe(false);
    expect(isNewRoom('not a date', now)).toBe(false);
  });
});

describe('roomsToJoin', () => {
  const now = Date.parse('2026-11-26T12:00:00Z');
  function room(name: string, memberCount?: number, daysAgo = 10): DirectoryRoom {
    return {
      id: name,
      name,
      memberCount,
      createdAt: new Date(now - daysAgo * 86_400_000).toISOString(),
      archived: false,
      isUniversal: false,
      viewerCanJoinRoom: true
    };
  }
  function invited(name: string): DirectoryRoom {
    return {
      ...room(name, 0, 0),
      viewerInvitation: {
        id: name,
        senderId: 's',
        expiresAt: new Date(now + 1000),
        viewerCanAccept: true
      }
    };
  }
  function order(...rooms: DirectoryRoom[]) {
    return roomsToJoin(rooms, new Intl.Collator('en'), now).map((r) => r.name);
  }

  it('reserves only two places for new rooms after invitations', () => {
    expect(
      order(
        invited('gdpr'),
        room('team-10', 0, 2),
        room('team-11', 0, 1),
        room('team-12', 0, 0),
        room('launch', 30, 6),
        room('memes', 170),
        room('coffee', 155),
        room('chess', 4)
      )
    ).toEqual(['gdpr', 'team-12', 'team-11', 'memes', 'coffee']);
  });

  it('breaks time and count ties by name and ranks the other new rooms by size', () => {
    expect(
      order(room('z', 40, 1), room('b', 0, 1), room('a', 0, 1), room('y', 40), room('x', 30))
    ).toEqual(['a', 'b', 'y', 'z', 'x']);
  });

  it('treats an unknown count as zero and returns a short list as is', () => {
    expect(order(room('zero', 0), room('unknown'), room('small', 1))).toEqual([
      'small',
      'unknown',
      'zero'
    ]);
  });

  it('allows invitations to take the last place ahead of even the newest room', () => {
    const invitations = ['f', 'e', 'd', 'c', 'b', 'a'].map(invited);
    const latest = room('latest', 200, 0);
    expect(order(latest, ...invitations)).toEqual(['a', 'b', 'c', 'd', 'e']);
    expect(order(latest, ...invitations.slice(2))).toEqual(['a', 'b', 'c', 'd', 'latest']);
  });
});

describe('recentDirectMessages', () => {
  it('lists direct messages with history, newest first, up to the limit', () => {
    const rooms = [
      listed('channel'),
      listed('old', { type: RoomKind.DM, lastMessageAt: '2026-11-01T00:00:00Z' }),
      listed('new', { type: RoomKind.DM, lastMessageAt: '2026-11-25T00:00:00Z' }),
      listed('empty', { type: RoomKind.DM, hasMessageHistory: false }),
      listed('unknown', { type: RoomKind.DM }),
      listed('mid', { type: RoomKind.DM, lastMessageAt: '2026-11-10T00:00:00Z' })
    ];

    expect(recentDirectMessages(rooms, 3).map((room) => room.id)).toEqual(['new', 'mid', 'old']);
  });
});
