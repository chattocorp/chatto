import { describe, expect, it } from 'vitest';
import { RoomViewerState, RoomWithViewerState } from '@chatto/api-types/api/v1/room_directory_pb';
import { Room } from '@chatto/api-types/api/v1/rooms_pb';
import { GetViewerResponse, ServerViewerState } from '@chatto/api-types/api/v1/viewer_pb';
import { ServerProjectionStore } from '@chatto/client/server/projection';
import { RoomUnreadStore } from './roomUnread';

describe('RoomUnreadStore', () => {
  it('reads authoritative room and aggregate unread state directly from the projection', () => {
    const projection = new ServerProjectionStore();
    projection.viewer = new GetViewerResponse({
      viewerState: new ServerViewerState({ hasUnreadRooms: true })
    });
    projection.rooms.set(
      'room-1',
      new RoomWithViewerState({
        room: new Room({ id: 'room-1' }),
        viewerState: new RoomViewerState({ hasUnread: true })
      })
    );
    const store = new RoomUnreadStore(() => projection);

    expect(store.roomIsUnread('room-1')).toBe(true);
    expect(store.hasAnyUnread).toBe(true);

    projection.rooms.get('room-1')!.viewerState = new RoomViewerState({ hasUnread: false });
    projection.viewer.viewerState = new ServerViewerState({ hasUnreadRooms: false });

    expect(store.roomIsUnread('room-1')).toBe(false);
    expect(store.hasAnyUnread).toBe(false);
  });

  it('lets concrete projected room state supersede a stale viewer aggregate', () => {
    const projection = new ServerProjectionStore();
    projection.viewer = new GetViewerResponse({
      viewerState: new ServerViewerState({ hasUnreadRooms: true })
    });
    projection.rooms.set(
      'room-1',
      new RoomWithViewerState({
        room: new Room({ id: 'room-1' }),
        viewerState: new RoomViewerState({ hasUnread: false })
      })
    );
    const store = new RoomUnreadStore(() => projection);

    expect(store.hasAnyUnread).toBe(false);
  });

  it('finds the next unread room when the first read is pending', () => {
    const projection = new ServerProjectionStore();
    for (const id of ['channel', 'dm']) {
      projection.rooms.set(
        id,
        new RoomWithViewerState({
          room: new Room({ id }),
          viewerState: new RoomViewerState({ hasUnread: true })
        })
      );
    }
    const store = new RoomUnreadStore(() => projection);

    expect(store.getFirstUnreadRoomId()).toBe('channel');
    const read = store.beginOptimisticRead('channel');
    expect(store.getFirstUnreadRoomId()).toBe('dm');
    read.rollback();
    expect(store.getFirstUnreadRoomId()).toBe('channel');
  });

  it('hides unread state immediately and restores it on rollback', () => {
    const store = new RoomUnreadStore();
    store.setRoomUnread('room-1', true);

    const read = store.beginOptimisticRead('room-1');

    expect(store.roomIsUnread('room-1')).toBe(false);
    expect(store.hasAnyUnread).toBe(false);

    read.rollback();

    expect(store.roomIsUnread('room-1')).toBe(true);
    expect(store.hasAnyUnread).toBe(true);
  });

  it('reveals the latest projected attention when a read fails', () => {
    const projection = new ServerProjectionStore();
    const store = new RoomUnreadStore(() => projection);
    const read = store.beginOptimisticRead('room-1');
    projection.rooms.set(
      'room-1',
      new RoomWithViewerState({
        room: new Room({ id: 'room-1' }),
        viewerState: new RoomViewerState({ hasUnread: true })
      })
    );
    store.acknowledgeRoomProjection('room-1', true);
    expect(store.hasAnyUnread).toBe(false);
    read.rollback();
    expect(store.hasAnyUnread).toBe(true);
  });

  it('ignores a late commit after newer local attention', () => {
    const store = new RoomUnreadStore();
    const read = store.beginOptimisticRead('room-1');
    store.setRoomUnread('room-1', true);
    read.commit();
    expect(store.roomIsUnread('room-1')).toBe(true);
  });

  it.each(['remove', 'reset', 'projected read'])('ignores an old read after %s', (action) => {
    const projection = new ServerProjectionStore();
    const store = new RoomUnreadStore(() => projection);
    const read = store.beginOptimisticRead('room-1');
    if (action === 'remove') store.removeRoomProjection('room-1');
    else if (action === 'projected read') store.acknowledgeRoomProjection('room-1', false);
    else store.clear();
    projection.rooms.set(
      'room-1',
      new RoomWithViewerState({
        room: new Room({ id: 'room-1' }),
        viewerState: new RoomViewerState({ hasUnread: true })
      })
    );
    read.commit();
    expect(store.roomIsUnread('room-1')).toBe(true);
  });

  it('does not let rollback erase a newer unread message', () => {
    const store = new RoomUnreadStore();
    store.setRoomUnread('room-1', true);

    const read = store.beginOptimisticRead('room-1');
    store.setRoomUnread('room-1', true);
    read.rollback();

    expect(store.roomIsUnread('room-1')).toBe(true);
  });

  it('does not let rollback restore unread after an authoritative read event', () => {
    const store = new RoomUnreadStore();
    store.setRoomUnread('room-1', true);

    const read = store.beginOptimisticRead('room-1');
    store.setRoomUnread('room-1', false);
    read.rollback();

    expect(store.roomIsUnread('room-1')).toBe(false);
  });

  it('lets only the latest overlapping read settle the optimistic state', () => {
    const store = new RoomUnreadStore();
    store.setRoomUnread('room-1', true);

    const first = store.beginOptimisticRead('room-1');
    const second = store.beginOptimisticRead('room-1');
    first.commit();
    second.rollback();

    expect(store.roomIsUnread('room-1')).toBe(true);

    const latest = store.beginOptimisticRead('room-1');
    latest.commit();

    expect(store.roomIsUnread('room-1')).toBe(false);
  });

  it('uses the viewer fallback until resolved and accepts a new viewer operation', () => {
    const projection = new ServerProjectionStore();
    projection.viewer = new GetViewerResponse({
      viewerState: new ServerViewerState({ hasUnreadRooms: true })
    });
    const store = new RoomUnreadStore(() => projection);

    expect(store.hasAnyUnread).toBe(true);
    store.beginOptimisticRead('room-1').commit();
    expect(store.hasAnyUnread).toBe(true);
    store.resolveUnknownUnread();
    expect(store.hasAnyUnread).toBe(false);
    store.acknowledgeViewerProjection();
    expect(store.hasAnyUnread).toBe(true);
  });

  it('keeps an optimistic read until the projection confirms the room is read', () => {
    const projection = new ServerProjectionStore();
    projection.rooms.set(
      'room-1',
      new RoomWithViewerState({
        room: new Room({ id: 'room-1' }),
        viewerState: new RoomViewerState({ hasUnread: true })
      })
    );
    const store = new RoomUnreadStore(() => projection);
    const read = store.beginOptimisticRead('room-1');

    store.acknowledgeRoomProjection('room-1', true);
    expect(store.roomIsUnread('room-1')).toBe(false);

    read.commit();
    expect(store.roomIsUnread('room-1')).toBe(false);

    store.acknowledgeRoomProjection('room-1', true);
    expect(store.roomIsUnread('room-1')).toBe(true);

    const nextRead = store.beginOptimisticRead('room-1');
    store.acknowledgeRoomProjection('room-1', false);
    projection.rooms.get('room-1')!.viewerState = new RoomViewerState({ hasUnread: false });
    nextRead.commit();
    expect(store.roomIsUnread('room-1')).toBe(false);
  });
});
