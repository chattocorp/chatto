import { Timestamp } from '@bufbuild/protobuf';
import { Message } from '@chatto/api-types/api/v1/message_types_pb';
import {
  LinkPreview,
  SocialPostAuthor,
  SocialPostPreview
} from '@chatto/api-types/api/v1/link_previews_pb';
import { describe, expect, it } from 'vitest';
import {
  RoomTimelineEvent,
  RoomTimelineThreadingModeChangedEvent
} from '@chatto/api-types/api/v1/room_timeline_pb';
import { RoomThreadingMode } from '../util/roomThreading.js';
import { User } from '@chatto/api-types/api/v1/users_pb';
import { TimelineEventKind } from '../timeline/timelineEvents.js';
import {
  messagePostedPayload,
  messageToTimelineEvent,
  roomTimelineEventToView
} from './roomTimeline.js';

describe('roomTimelineEventToView', () => {
  it('keeps a missing author unresolved and preserves an explicit deleted reference', () => {
    const message = new Message({ id: 'message-1', actorId: 'author', roomId: 'room-1' });

    expect(messageToTimelineEvent(message, {})?.actor).toBeNull();
    expect(
      messageToTimelineEvent(message, {
        author: new User({ id: 'author', deleted: true })
      })?.actor?.deleted
    ).toBe(true);
  });

  it('maps a Threading Mode change into a renderable system event', () => {
    const event = new RoomTimelineEvent({
      id: 'mode-change',
      actorId: 'admin',
      event: {
        case: 'roomThreadingModeChanged',
        value: new RoomTimelineThreadingModeChangedEvent({
          roomId: 'room-1',
          threadingMode: RoomThreadingMode.ENCOURAGED
        })
      }
    });

    expect(roomTimelineEventToView(event, {})).toMatchObject({
      id: 'mode-change',
      actorId: 'admin',
      event: {
        kind: TimelineEventKind.RoomThreadingModeChanged,
        roomId: 'room-1',
        threadingMode: RoomThreadingMode.ENCOURAGED
      }
    });
  });
});

describe('messagePostedPayload', () => {
  it('preserves resolved reply authority and distinguishes absent authority', () => {
    for (const canReplyInThread of [true, false, undefined]) {
      expect(
        messagePostedPayload(new Message({ viewerState: { canReplyInThread } }), {})
          .canReplyInThread
      ).toBe(canReplyInThread);
    }
    expect(messagePostedPayload(new Message(), {}).canReplyInThread).toBeUndefined();
  });
  it('distinguishes message grants, denials, unknown keys and old servers', () => {
    const permissions = [
      { permission: 'message.manage', granted: true },
      { permission: 'message.react', granted: false },
      { permission: 'future', granted: true }
    ];
    expect(messagePostedPayload(new Message({ viewerState: { permissions } }), {})).toMatchObject({
      canManageMessage: true,
      canReact: false
    });
    expect(messagePostedPayload(new Message(), {}).canReact).toBeUndefined();
    expect(
      messagePostedPayload(new Message({ viewerState: { permissions: permissions.slice(2) } }), {})
        .canManageMessage
    ).toBeUndefined();
  });

  it('maps current pin state', () => {
    expect(messagePostedPayload(new Message({ pinned: true }), {}).pinned).toBe(true);
  });

  it('preserves an explicitly created empty thread', () => {
    const message = new Message({ thread: { replyCount: 0 } });

    expect(messagePostedPayload(message, {})).toMatchObject({
      threadExists: true,
      replyCount: 0
    });
  });

  it('maps deleted_at to the exact ISO timestamp', () => {
    const deletedAt = Timestamp.fromDate(new Date('2026-07-10T10:11:12.345Z'));

    expect(messagePostedPayload(new Message({ deletedAt }), {}).deletedAt).toBe(
      '2026-07-10T10:11:12.345Z'
    );
  });

  it('keeps deletedAt null when the server omits the metadata', () => {
    expect(messagePostedPayload(new Message(), {}).deletedAt).toBeNull();
  });

  it('maps one quoted social post', () => {
    const message = new Message({
      linkPreview: new LinkPreview({
        url: 'https://bsky.app/profile/outer.example/post/outer',
        socialPost: new SocialPostPreview({
          provider: 'bluesky',
          author: new SocialPostAuthor({ handle: 'outer.example' }),
          text: 'Outer words.',
          quotedPost: new SocialPostPreview({
            provider: 'bluesky',
            url: 'https://bsky.app/profile/quoted.example/post/quoted',
            author: new SocialPostAuthor({ handle: 'quoted.example' }),
            text: 'Quoted words.'
          })
        })
      })
    });

    expect(messagePostedPayload(message, {}).linkPreview?.socialPost?.quotedPost).toMatchObject({
      provider: 'bluesky',
      url: 'https://bsky.app/profile/quoted.example/post/quoted',
      text: 'Quoted words.'
    });
  });
});
