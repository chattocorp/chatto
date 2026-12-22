import { describe, expect, it } from 'vitest';
import { TimelineEventKind, type TimelineEventView } from '@chatto/client/timeline/timelineEvents';
import { messageEvent } from '../messages/messageEventFixture';
import type { VirtualItem } from './virtualItems';
import { findFirstVisibleDate, findReadPosition, findViewportAnchor } from './virtualItemPositions';

const date = '2026-07-10T09:00:00.000Z';
const root = { ...messageEvent({ id: 'root' }), createdAt: date };
const reply = { ...messageEvent({ id: 'reply', threadRootEventId: root.id }), createdAt: date };
const echo = messageEvent({ id: 'echo', echoOfEventId: reply.id });
const join: TimelineEventView = {
  ...root,
  id: 'join',
  createdAt: '2026-07-09T08:00:00.000Z',
  event: { kind: TimelineEventKind.UserJoinedRoom, roomId: 'room-1' }
};
const group: VirtualItem = {
  type: 'system-group',
  key: 'group',
  kind: 'join',
  events: [join, { ...join, id: 'join-later' }]
};
const day: VirtualItem = { type: 'day-separator', key: 'day', label: 'July 10' };
const unread: VirtualItem = { type: 'unread-separator', key: 'unread' };
const eventRow = (event: TimelineEventView): VirtualItem => ({
  type: 'event',
  key: event.id,
  event,
  isFirstInGroup: true
});

describe('findReadPosition', () => {
  const items = [group, eventRow(root), unread, eventRow(reply), eventRow(echo)];
  const createdAtMs = Date.parse(date);

  it('skips separators, membership groups, echoes and hidden replies in the room', () => {
    expect(findReadPosition(items, 4, true, true)).toEqual({
      eventId: root.id,
      createdAtMs,
      latest: true
    });
    expect(findReadPosition(items, 0, true, false)).toBeNull();
  });

  it('counts replies in the thread but stops at the last visible row', () => {
    expect(findReadPosition(items, 4, false, false)).toEqual({
      eventId: reply.id,
      createdAtMs,
      latest: false
    });
    expect(findReadPosition(items, 2, false, false)?.eventId).toBe(root.id);
  });
});

describe('visible row positions', () => {
  const items = [day, group, unread, eventRow(root), day];

  it('skips groups and separators when finding the date', () => {
    expect(findFirstVisibleDate(items, 0)).toBe(date);
    expect(findFirstVisibleDate(items, 4)).toBeNull();
  });

  it('uses the first event of a group and skips separators when anchoring', () => {
    expect(findViewportAnchor(items, 0)).toEqual({ index: 1, event: join });
    expect(findViewportAnchor(items, 2)).toEqual({ index: 3, event: root });
    expect(findViewportAnchor(items, 4)).toBeNull();
  });
});
