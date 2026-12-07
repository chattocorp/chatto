import { describe, expect, it } from 'vitest';
import { TimelineEventKind, type TimelineEventView } from '@chatto/client/timeline/timelineEvents';
import { latestThreadRootCandidate } from './latestThreadRoot';

function root(
  id: string,
  overrides: {
    createdAt?: string;
    actorId?: string;
    roomId?: string;
    threadExists?: boolean;
    deletedAt?: string | null;
    threadRootEventId?: string;
  } = {}
): TimelineEventView {
  return {
    id,
    actorId: overrides.actorId ?? 'me',
    actor: null,
    createdAt: overrides.createdAt ?? '2026-11-09T12:00:00Z',
    event: {
      kind: TimelineEventKind.MessagePosted,
      roomId: overrides.roomId ?? 'room-1',
      body: id,
      attachments: [],
      reactions: [],
      threadExists: overrides.threadExists ?? true,
      replyCount: 0,
      threadParticipants: [],
      deletedAt: overrides.deletedAt ?? null,
      threadRootEventId: overrides.threadRootEventId
    }
  };
}

describe('latestThreadRootCandidate', () => {
  const expiresAt = Date.parse('2026-11-09T12:30:00Z');

  it('offers the newest root regardless of its author, even without replies', () => {
    const events = [root('mine'), root('someone-else', { actorId: 'other' })];
    expect(latestThreadRootCandidate(events, 'room-1')).toEqual({
      threadRootEventId: 'someone-else',
      expiresAt
    });
  });

  it('expires 30 minutes after the original posting time', () => {
    expect(latestThreadRootCandidate([root('thread')], 'room-1')?.expiresAt).toBe(expiresAt);
  });

  it('has no candidate when the posting time is invalid', () => {
    expect(
      latestThreadRootCandidate([root('thread', { createdAt: 'invalid' })], 'room-1')
    ).toBeNull();
  });

  it('does not extend the window for edits or new replies', () => {
    const event = root('old-thread');
    const activeThread = {
      ...event,
      event: {
        ...event.event,
        updatedAt: '2026-11-09T12:30:00Z',
        lastReplyAt: '2026-11-09T12:30:00Z'
      }
    };
    expect(latestThreadRootCandidate([activeThread], 'room-1')?.expiresAt).toBe(expiresAt);
  });

  it('does not skip a newer flat root to find an older thread', () => {
    expect(
      latestThreadRootCandidate([root('thread'), root('flat', { threadExists: false })], 'room-1')
    ).toBeNull();
  });

  it('does not skip a deleted latest root to find an older thread', () => {
    expect(
      latestThreadRootCandidate(
        [root('thread'), root('deleted', { deletedAt: '2026-11-09T12:00:00Z' })],
        'room-1'
      )
    ).toBeNull();
  });

  it('ignores other rooms and thread replies', () => {
    expect(
      latestThreadRootCandidate(
        [
          root('thread'),
          root('foreign', { roomId: 'room-2' }),
          root('reply', { threadRootEventId: 'thread' })
        ],
        'room-1'
      )
    ).toEqual({ threadRootEventId: 'thread', expiresAt });
  });

  it('has no candidate without a room or root', () => {
    expect(latestThreadRootCandidate([], 'room-1')).toBeNull();
    expect(latestThreadRootCandidate([root('thread')], '')).toBeNull();
  });
});
