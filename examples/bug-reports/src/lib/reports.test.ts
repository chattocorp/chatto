import type { TimelineEventView } from '@chatto/client/timeline/timelineEvents';
import { describe, expect, it } from 'vitest';
import { RoomKind } from '@chatto/client/api/roomDirectory';
import { RoomThreadingMode } from '@chatto/client/util/roomThreading';
import {
  selectRoom,
  reportRoot,
  reportList,
  messageBody,
  threadKey,
  splitLinks,
  newRows,
  ownText,
  forbidden,
  unavailable
} from './reports';

describe('report destination', () => {
  const room = {
    name: 'bugs',
    kind: RoomKind.CHANNEL,
    isPrivate: false,
    archived: false,
    isMember: false,
    canJoinRoom: true,
    threadingMode: RoomThreadingMode.ENABLED
  };
  it('requires exactly one active public channel by exact name', () => {
    const others = [
      { ...room, archived: true },
      { ...room, name: 'Bugs' },
      { ...room, isPrivate: true },
      { ...room, kind: RoomKind.DM }
    ];
    expect(selectRoom([...others, room], 'bugs')).toBe(room);
    expect(() => selectRoom(others, 'bugs')).toThrow(unavailable);
    expect(() => selectRoom([room, room], 'bugs')).toThrow(unavailable);
  });
  it('requires join permission only before joining', () => {
    const closed = { ...room, canJoinRoom: false };
    expect(() => selectRoom([closed], 'bugs')).toThrow(forbidden);
    expect(selectRoom([{ ...closed, isMember: true }], 'bugs').isMember).toBe(true);
  });
  it('scopes each pointer to an unambiguous tuple', () => {
    const key = threadKey('a', 'b:c', 'd');
    expect(key).not.toBe(threadKey('a:b', 'c', 'd'));
    expect(key).not.toBe(threadKey('a', 'b:c', 'e'));
  });
  it('addresses the canonical login once and preserves internal line breaks', () => {
    const body = messageBody('Bot', '  first\nsecond @Bot ');
    expect(body).toBe('@Bot first\nsecond @Bot');
    expect(ownText('Bot', body)).toBe('first\nsecond @Bot');
  });
});
it('links only parsed web URLs and keeps the original text', () => {
  const body =
    'a\nhttps://example.com/a?q=b <script> http://[bad javascript:alert(1) ftp://bad.test HTTP://example.org';
  const parts = splitLinks(body);
  expect(parts.map((p) => p.text).join('')).toBe(body);
  expect(parts.flatMap((p) => (p.href ? [p.href] : []))).toEqual([
    'https://example.com/a?q=b',
    'http://example.org/'
  ]);
});

it('resumes only a live root posted by this viewer in this room to this bot', () => {
  const row: TimelineEventView = {
    id: 'root',
    actorId: 'viewer',
    createdAt: '2026-01-03T10:00:00Z',
    event: {
      kind: 'messagePosted',
      roomId: 'room',
      body: '@Bot First line\nmore',
      threadExists: true,
      attachments: [],
      reactions: [],
      threadParticipants: [],
      replyCount: 0
    }
  };
  const lookup = (event: TimelineEventView) => reportRoot(event, 'room', 'viewer', 'Bot');
  expect(lookup(row)).toEqual({ id: 'root', title: 'First line', date: row.createdAt });
  expect(lookup({ ...row, actorId: 'someone-else' })).toBeNull();
  if (row.event.kind !== 'messagePosted') throw new Error();
  for (const change of [
    { roomId: 'different' },
    { threadRootEventId: 'another' },
    { body: '@Bot2 First line' },
    { deletedAt: row.createdAt },
    { threadExists: false }
  ]) {
    expect(lookup({ ...row, event: { ...row.event, ...change } })).toBeNull();
  }
});

it('lists only matching viewer reports by newest activity, including replies', () => {
  function thread(id: string, actorId = 'viewer', body = '@Bot Help\nMore', roomId = 'bugs') {
    const rootMessage: TimelineEventView = {
      id,
      actorId,
      createdAt: '2026-03-04T10:00:00Z',
      event: {
        roomId,
        threadExists: true,
        kind: 'messagePosted',
        body,
        attachments: [],
        reactions: [],
        threadParticipants: [],
        replyCount: 0
      }
    };
    return { roomId, threadRootEventId: id, rootMessage, lastReplyAt: null, latestReply: null };
  }
  const matches = reportList(
    [
      thread('older'),
      thread('other', 'someone'),
      thread('different', 'viewer', '@Other hello'),
      thread('elsewhere', 'viewer', '@Bot hi', 'other-room'),
      { ...thread('active'), lastReplyAt: '2026-05-04T10:00:00Z' },
      { ...thread('another'), lastReplyAt: '2026-04-04T10:00:00Z' }
    ],
    'bugs',
    'viewer',
    'Bot'
  );
  expect(matches.map((item) => item.id)).toEqual(['active', 'another', 'older']);
  expect(matches[0]).toMatchObject({ title: 'Help', date: '2026-05-04T10:00:00Z' });
});

it('leaves punctuation outside links and preserves balanced parentheses', () => {
  const text =
    '(https://example.org/a_(b)). http://example.org/x,;:!? https://example.org/inside(z)';
  const parts = splitLinks(text);
  expect(parts.map((part) => part.text).join('')).toBe(text);
  expect(parts.filter((part) => part.href).map((part) => part.text)).toEqual([
    'https://example.org/a_(b)',
    'http://example.org/x',
    'https://example.org/inside(z)'
  ]);
});
it('distinguishes arrivals from hydration, history and typing-only changes', () => {
  const old = { id: 'old', actorId: 'viewer' };
  const last = { id: 'last', actorId: 'bot' };
  const own = { id: 'own', actorId: 'viewer' };
  const reply = { id: 'reply', actorId: 'bot' };
  expect(newRows([last], undefined, 'viewer').initial).toBe(true);
  expect(newRows([last], 'last', 'viewer').added).toEqual([]);
  expect(newRows([old, last], 'last', 'viewer').added).toEqual([]);
  expect(newRows([last, own, reply], 'last', 'viewer')).toEqual({
    initial: false,
    added: [own, reply],
    mine: true,
    other: [reply]
  });
});
