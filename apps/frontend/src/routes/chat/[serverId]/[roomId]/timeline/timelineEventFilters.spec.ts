import { describe, expect, it, vi } from 'vitest';
import { TimelineEventKind, type TimelineEventView } from '@chatto/client/timeline/timelineEvents';
import { messageEvent } from '../messages/messageEventFixture';
import { filterTimelineActivity, filterTimelineEvents } from './timelineEventFilters';

const root = messageEvent({ id: 'root' });
const reply = messageEvent({ id: 'reply', threadRootEventId: 'root' });
const echo = messageEvent({ id: 'echo', echoOfEventId: 'reply' });
const join: TimelineEventView = {
  ...root,
  id: 'join',
  event: { kind: TimelineEventKind.UserJoinedRoom, roomId: 'room-1' }
};

describe('filterTimelineEvents', () => {
  it('keeps roots and echoes in the room and keeps replies in the thread pane', () => {
    const events = [root, reply, echo, join];
    expect(filterTimelineEvents(events, () => true)).toEqual([root, echo, join]);
    expect(filterTimelineEvents(events, () => false)).toEqual(events);
  });

  it('reads the thread setting only when the window contains messages', () => {
    const filterReplies = vi.fn(() => true);
    expect(filterTimelineEvents([join], filterReplies)).toEqual([join]);
    expect(filterReplies).not.toHaveBeenCalled();
  });
});

describe('filterTimelineActivity', () => {
  it('keeps membership activity only for visible actors when enabled', () => {
    const leave: TimelineEventView = {
      ...join,
      id: 'leave',
      event: { kind: TimelineEventKind.UserLeftRoom, roomId: 'room-1' }
    };
    const events = [
      root,
      join,
      { ...join, id: 'missing', actor: null },
      { ...join, id: 'deleted', actor: { ...join.actor!, deleted: true } },
      leave
    ];
    expect(filterTimelineActivity(events, () => true)).toEqual([root, join, leave]);
    expect(filterTimelineActivity(events, () => false)).toEqual([root]);
  });

  it('omits room lifecycle events without reading the membership setting', () => {
    const showMembership = vi.fn(() => true);
    const events = [
      TimelineEventKind.RoomCreated,
      TimelineEventKind.RoomUpdated,
      TimelineEventKind.RoomDeleted
    ].map((kind): TimelineEventView => ({ ...root, id: kind, event: { kind, roomId: 'room-1' } }));
    expect(filterTimelineActivity([root, ...events], showMembership)).toEqual([root]);
    expect(showMembership).not.toHaveBeenCalled();
  });
});
