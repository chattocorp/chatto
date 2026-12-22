import { describe, expect, it, vi } from 'vitest';
import { Timestamp } from '@bufbuild/protobuf';
import { DirectoryMember } from '@chatto/api-types/api/v1/member_directory_pb';
import { PermissionGrant } from '@chatto/api-types/api/v1/permissions_pb';
import {
  RoomGroup,
  RoomGroupItem,
  RoomGroupViewerState,
  RoomViewerState,
  RoomWithViewerState
} from '@chatto/api-types/api/v1/room_directory_pb';
import { Room, RoomKind } from '@chatto/api-types/api/v1/rooms_pb';
import { User } from '@chatto/api-types/api/v1/users_pb';
import { GetViewerResponse, ViewerUser } from '@chatto/api-types/api/v1/viewer_pb';
import { ServerProjectionStore } from './projection.js';
import { RealtimeProjectionSyncState } from './realtimeSync.js';
import { RoomListView, roomDisplayName, type RoomLabels } from './rooms.js';
import { PresenceStatus } from '@chatto/api-types/api/v1/presence_pb';

function roomListFor(
  projection: ServerProjectionStore,
  sync = new RealtimeProjectionSyncState()
): { roomList: RoomListView; sync: RealtimeProjectionSyncState } {
  sync.markCaughtUp(undefined);
  return { roomList: new RoomListView(projection, sync), sync };
}

function projectedRoom(
  id: string,
  {
    kind = RoomKind.CHANNEL,
    member = true,
    memberUserIds = [],
    hasMessageHistory,
    canReadMessages = true
  }: {
    kind?: RoomKind;
    member?: boolean;
    memberUserIds?: string[];
    hasMessageHistory?: boolean;
    canReadMessages?: boolean;
  } = {}
): RoomWithViewerState {
  return new RoomWithViewerState({
    room: new Room({ id, name: id, kind }),
    viewerState: new RoomViewerState({
      isMember: member,
      permissions: [
        new PermissionGrant({ permission: 'room.join', granted: true }),
        new PermissionGrant({ permission: 'room.manage', granted: id === 'managed' }),
        new PermissionGrant({ permission: 'message.read', granted: canReadMessages })
      ]
    }),
    memberUserIds,
    hasMessageHistory
  });
}

describe('RoomListView', () => {
  it('keeps the total member count even before the sampled profiles load', () => {
    const projection = new ServerProjectionStore();
    const room = projectedRoom('group');
    room.memberCount = 12;
    projection.rooms.set('group', room);
    const { roomList } = roomListFor(projection);
    expect(roomList.rooms[0]).toMatchObject({ memberCount: 12, members: [] });
  });

  it('exposes authoritative DM activity and keeps unknown activity absent', () => {
    const projection = new ServerProjectionStore();
    const room = projectedRoom('dm', { kind: RoomKind.DM });
    room.lastMessageAt = Timestamp.fromDate(new Date('2026-10-20T12:00:00Z'));
    room.lastRootMessageAt = Timestamp.fromDate(new Date('2026-10-10T12:00:00Z'));
    projection.rooms.set('dm', room);
    projection.rooms.set('legacy', projectedRoom('legacy', { kind: RoomKind.DM }));
    const { roomList } = roomListFor(projection);
    expect(roomList.rooms).toMatchObject([
      {
        id: 'dm',
        lastMessageAt: '2026-10-20T12:00:00.000Z',
        lastRootMessageAt: '2026-10-10T12:00:00.000Z'
      },
      { id: 'legacy', lastMessageAt: null, lastRootMessageAt: null }
    ]);
  });

  it('resolves a deleted DM participant to a deleted placeholder', () => {
    const projection = new ServerProjectionStore();
    projection.viewer = new GetViewerResponse({
      user: new ViewerUser({ profile: new User({ id: 'U1' }) })
    });
    projection.users.set(
      'gone',
      new DirectoryMember({ user: new User({ id: 'gone', deleted: true }) })
    );
    projection.rooms.set(
      'dm',
      projectedRoom('dm', {
        kind: RoomKind.DM,
        memberUserIds: ['U1', 'gone', 'pending'],
        hasMessageHistory: true
      })
    );

    const { roomList } = roomListFor(projection);
    const members = roomList.rooms.find((room) => room.id === 'dm')?.members ?? [];

    // The viewer and the pending profile are unresolved; the deleted one is a placeholder.
    expect(members).toEqual([expect.objectContaining({ id: 'gone', deleted: true })]);
  });

  it('selects rooms, members, permissions, and viewer identity from the projection', () => {
    const projection = new ServerProjectionStore();
    projection.viewer = new GetViewerResponse({
      user: new ViewerUser({ profile: new User({ id: 'U1' }) })
    });
    projection.users.set(
      'U2',
      new DirectoryMember({
        user: new User({ id: 'U2', login: 'ada', displayName: 'Ada' })
      })
    );
    projection.rooms.set(
      'dm',
      projectedRoom('dm', {
        kind: RoomKind.DM,
        memberUserIds: ['U2'],
        hasMessageHistory: true
      })
    );
    projection.rooms.set('managed', projectedRoom('managed'));

    const { roomList } = roomListFor(projection);

    expect(roomList.viewerId).toBe('U1');
    expect(roomList.isLoading).toBe(false);
    expect(roomList.isMember('managed')).toBe(true);
    expect(roomList.rooms).toMatchObject([
      {
        id: 'dm',
        type: RoomKind.DM,
        hasMessageHistory: true,
        members: [{ id: 'U2', displayName: 'Ada' }]
      },
      {
        id: 'managed',
        viewerCanJoinRoom: true,
        viewerCanManageRoom: true
      }
    ]);
  });

  it('preserves projection ordering and derives room groups without retaining copies', () => {
    const projection = new ServerProjectionStore();
    projection.rooms.set('older', projectedRoom('older'));
    projection.rooms.set('newer', projectedRoom('newer'));
    projection.roomGroups = [
      new RoomGroup({
        id: 'G1',
        name: 'Projects',
        viewerState: new RoomGroupViewerState({
          permissions: [new PermissionGrant({ permission: 'room.create', granted: true })]
        }),
        items: [
          new RoomGroupItem({
            item: { case: 'room', value: projectedRoom('newer') }
          })
        ]
      })
    ];
    const { roomList } = roomListFor(projection);

    expect(roomList.rooms.map((room) => room.id)).toEqual(['older', 'newer']);
    expect(roomList.roomGroups).toMatchObject([
      { id: 'G1', name: 'Projects', roomIds: ['newer'], viewerCanCreateRoom: true }
    ]);

    projection.rooms.delete('older');
    expect(roomList.rooms.map((room) => room.id)).toEqual(['newer']);
  });

  it('becomes empty immediately when the canonical projection resets', () => {
    const projection = new ServerProjectionStore();
    projection.viewer = new GetViewerResponse();
    projection.rooms.set('R1', projectedRoom('R1'));
    const { roomList, sync } = roomListFor(projection);

    projection.reset();
    sync.acceptProjectionEvent(undefined, true);

    expect(roomList.rooms).toEqual([]);
    expect(roomList.roomGroups).toEqual([]);
    expect(roomList.isLoading).toBe(true);
  });

  it('hides a snapshot prefix until caught up while retaining stale state', () => {
    const projection = new ServerProjectionStore();
    const sync = new RealtimeProjectionSyncState();
    sync.beginCatchUp();
    projection.viewer = new GetViewerResponse({
      user: new ViewerUser({ profile: new User({ id: 'U1' }) })
    });
    projection.rooms.set('R1', projectedRoom('R1'));
    const roomList = new RoomListView(projection, sync);

    expect(roomList.isLoading).toBe(true);
    expect(roomList.viewerId).toBeNull();
    expect(roomList.rooms).toEqual([]);

    sync.markCaughtUp('cursor');

    expect(roomList.isLoading).toBe(false);
    expect(roomList.viewerId).toBe('U1');
    expect(roomList.rooms.map((room) => room.id)).toEqual(['R1']);

    sync.markStale();

    expect(roomList.isLoading).toBe(false);
    expect(roomList.rooms.map((room) => room.id)).toEqual(['R1']);
  });
});

describe('roomDisplayName', () => {
  const labels: RoomLabels = {
    currentUser: 'you',
    deletedUser: 'Deleted user',
    unnamedRoom: 'Group conversation',
    membersAndOthers: (names, count) => `${names} and ${count} others`
  };
  const member = (id: string, displayName: string) => ({
    id,
    login: id,
    displayName,
    presenceStatus: PresenceStatus.UNSPECIFIED
  });
  const members = [member('self', 'Self'), member('ana', 'Ana'), member('ben', 'Ben')];

  it('shows the name of a room that has one', () => {
    expect(
      roomDisplayName({ name: 'Book club', type: RoomKind.CHANNEL, members }, 'self', labels)
    ).toBe('Book club');
  });

  it('names the other members of a private room without a name', () => {
    expect(roomDisplayName({ name: '', type: RoomKind.CHANNEL, members }, 'self', labels)).toBe(
      'Ana, Ben'
    );
  });

  it('counts everyone except the viewer and the displayed names, even if the viewer is outside the sample', () => {
    const others = Array.from({ length: 8 }, (_, i) => member(String(i), `Other ${i}`));
    const room = { name: '', type: RoomKind.CHANNEL, memberCount: 12 };
    for (const sample of [members, members.slice(1)]) {
      expect(
        roomDisplayName({ ...room, members: [...sample, ...others].slice(0, 10) }, 'self', labels)
      ).toBe('Ana, Ben and 9 others');
    }
  });

  it('counts people whose profiles are still loading and skips deleted profiles', () => {
    const room = { name: '', type: RoomKind.CHANNEL, memberCount: 11 };
    const partial = [members[0], { ...members[1], deleted: true }, members[2]];
    expect(roomDisplayName({ ...room, members: partial }, 'self', labels)).toBe('Ben and 9 others');
    expect(roomDisplayName({ ...room, members: [members[0]] }, 'self', labels)).toBe(
      'Group conversation'
    );
  });

  it('preserves the full list at ten members or when an older server sends no count', () => {
    const sample = [...members, ...Array.from({ length: 7 }, (_, i) => member(String(i), `P${i}`))];
    for (const memberCount of [10, undefined]) {
      expect(
        roomDisplayName(
          { name: '', type: RoomKind.CHANNEL, members: sample, memberCount },
          'self',
          labels
        )
      ).toBe('Ana, Ben, P0, P1, P2, P3, P4, P5, P6');
    }
  });

  it('leaves deleted accounts out of the label of a private room', () => {
    const deleted = { ...member('gone', ''), deleted: true };
    expect(
      roomDisplayName(
        { name: '', type: RoomKind.CHANNEL, members: [...members, deleted] },
        'self',
        labels
      )
    ).toBe('Ana, Ben');
    expect(
      roomDisplayName({ name: '', type: RoomKind.CHANNEL, members: [deleted] }, 'self', labels)
    ).toBe('Group conversation');
  });

  it('builds the labels only for a room without a name', () => {
    const lazy = vi.fn(() => labels);
    expect(
      roomDisplayName({ name: 'Book club', type: RoomKind.CHANNEL, members }, 'self', lazy)
    ).toBe('Book club');
    expect(lazy).not.toHaveBeenCalled();
    roomDisplayName({ name: '', type: RoomKind.CHANNEL, members }, 'self', lazy);
    expect(lazy).toHaveBeenCalledOnce();
  });

  it('uses the fallback label when the members are not known', () => {
    expect(roomDisplayName({ name: '', type: RoomKind.CHANNEL, members: [] }, 'self', labels)).toBe(
      'Group conversation'
    );
  });

  it('names the participants of a DM and ignores its name', () => {
    expect(
      roomDisplayName({ name: 'dm-ana', type: RoomKind.DM, members }, 'self', labels, (id, f) =>
        id === 'ana' ? 'Ana (local)' : f
      )
    ).toBe('Ana (local), Ben');
    expect(roomDisplayName({ name: '', type: RoomKind.DM, members: [] }, 'self', labels)).toBe('');
  });
});
