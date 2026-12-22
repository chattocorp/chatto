import { describe, expect, it } from 'vitest';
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
    expect(filterTimelineEvents(events, true)).toEqual([root, echo, join]);
    expect(filterTimelineEvents(events, false)).toEqual(events);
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
    expect(filterTimelineActivity(events, true)).toEqual([root, join, leave]);
    expect(filterTimelineActivity(events, false)).toEqual([root]);
  });

  it('filters invitations before grouping when disabled or either profile is unavailable', () => {
    const invitation = (recipient: TimelineEventView['actor']): TimelineEventView => ({
      ...join,
      id: 'invite',
      event: {
        kind: TimelineEventKind.RoomInvitationCreated,
        roomId: 'room-1',
        recipient: recipient ?? null
      }
    });
    const row = invitation({ ...join.actor!, id: 'recipient' });
    const rows = [
      row,
      { ...row, actor: null },
      { ...row, actor: { ...join.actor!, deleted: true } },
      invitation(null),
      invitation({ ...join.actor!, deleted: true })
    ];
    expect(filterTimelineActivity(rows, true)).toEqual([row]);
    expect(filterTimelineActivity(rows, false)).toEqual([]);
  });

  it('omits room lifecycle events', () => {
    const events = [
      TimelineEventKind.RoomCreated,
      TimelineEventKind.RoomUpdated,
      TimelineEventKind.RoomDeleted
    ].map((kind): TimelineEventView => ({ ...root, id: kind, event: { kind, roomId: 'room-1' } }));
    expect(filterTimelineActivity([root, ...events], true)).toEqual([root]);
  });
});
