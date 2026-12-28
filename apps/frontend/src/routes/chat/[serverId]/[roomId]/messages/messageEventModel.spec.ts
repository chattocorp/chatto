import { describe, expect, it } from 'vitest';
import { PresenceStatus } from '@chatto/api-types/api/v1/presence_pb';
import {
  TimelineEventKind,
  type MessagePostedPayload,
  type TimelineEventView
} from '@chatto/client/timeline/timelineEvents';
import type { UserAvatarUserView } from '@chatto/client/timeline/users';
import {
  buildMessageReplyPreview,
  canEditMessage,
  embeddedMessageLinks,
  isDeletedMessage,
  resolveMessageAuthor,
  type MessageAuthorProfiles,
  resolveMessageEventReferences
} from './messageEventModel';

function message(overrides: Partial<MessagePostedPayload> = {}): MessagePostedPayload {
  return {
    kind: TimelineEventKind.MessagePosted,
    roomId: 'room-1',
    body: 'Hello',
    attachments: [],
    reactions: [],
    replyCount: 0,
    threadParticipants: [],
    ...overrides
  };
}

describe('resolveMessageEventReferences', () => {
  it('uses the visible event for normal room messages', () => {
    expect(
      resolveMessageEventReferences(
        'event-1',
        message({ threadRootEventId: 'thread-1', channelEchoEventId: 'echo-1' })
      )
    ).toEqual({
      isEcho: false,
      editEventId: 'event-1',
      editThreadRootEventId: 'thread-1',
      editChannelEchoEventId: 'echo-1',
      threadRootEventId: 'event-1'
    });
  });

  it('maps channel echoes back to their source thread message', () => {
    expect(
      resolveMessageEventReferences(
        'echo-1',
        message({
          echoOfEventId: 'thread-message-1',
          echoFromThreadRootEventId: 'thread-1'
        })
      )
    ).toEqual({
      isEcho: true,
      editEventId: 'thread-message-1',
      editThreadRootEventId: 'thread-1',
      editChannelEchoEventId: 'echo-1',
      threadRootEventId: 'thread-1'
    });
  });
});

describe('canEditMessage', () => {
  it('allows authors inside the edit window and moderators outside it', () => {
    const createdAt = '2026-07-29T12:00:00.000Z';
    const now = new Date('2026-07-29T12:05:00.000Z').getTime();

    expect(
      canEditMessage({
        isAuthor: true,
        createdAt,
        now,
        editWindowSeconds: 600,
        canManageOthersMessage: false
      })
    ).toBe(true);
    expect(
      canEditMessage({
        isAuthor: true,
        createdAt,
        now,
        editWindowSeconds: 60,
        canManageOthersMessage: false
      })
    ).toBe(false);
    expect(
      canEditMessage({
        isAuthor: false,
        createdAt,
        now,
        editWindowSeconds: 60,
        canManageOthersMessage: true
      })
    ).toBe(true);
  });
});

describe('embeddedMessageLinks', () => {
  it('keeps only the first five Chatto message links', () => {
    const body = Array.from(
      { length: 7 },
      (_, index) => `https://chat.example.test/chat/server/R123456789abcde/m/E123456789abcd${index}`
    ).join(' ');

    expect(embeddedMessageLinks(body).map((link) => link.messageId)).toEqual([
      'E123456789abcd0',
      'E123456789abcd1',
      'E123456789abcd2',
      'E123456789abcd3',
      'E123456789abcd4'
    ]);
  });
});

describe('isDeletedMessage', () => {
  it('distinguishes a UI-only post from a retracted one', () => {
    expect(isDeletedMessage(message({ body: '', hasUI: true }))).toBe(false);
    expect(
      isDeletedMessage(message({ body: '', hasUI: true, deletedAt: '2026-07-10T10:00:00Z' }))
    ).toBe(true);
  });
  it('keeps attachment-only messages visible and tombstones empty messages', () => {
    expect(isDeletedMessage(message({ body: null }))).toBe(true);
    expect(
      isDeletedMessage(
        message({
          body: null,
          attachments: [{ id: 'attachment-1' } as MessagePostedPayload['attachments'][number]]
        })
      )
    ).toBe(false);
  });
});

describe('buildMessageReplyPreview', () => {
  it('distinguishes missing, active, and deleted reply targets', () => {
    expect(
      buildMessageReplyPreview({
        target: undefined,
        missingName: 'a message',
        deletedName: 'Deleted user',
        getDisplayName: (actor) => actor.displayName
      })
    ).toEqual({
      name: 'a message',
      body: null,
      attachmentSummary: null,
      actor: null,
      deleted: false
    });

    const activeActor = {
      id: 'user-1',
      login: 'ada',
      displayName: 'Ada',
      avatarUrl: '',
      deleted: false,
      presenceStatus: PresenceStatus.ONLINE
    };
    expect(
      buildMessageReplyPreview({
        target: {
          id: 'reply-1',
          createdAt: '2026-07-29T12:00:00.000Z',
          actor: activeActor,
          event: message({ body: 'Original' })
        },
        missingName: 'a message',
        deletedName: 'Deleted user',
        getDisplayName: (actor) => actor.displayName
      })
    ).toEqual({
      name: 'Ada',
      body: 'Original',
      attachmentSummary: null,
      actor: activeActor,
      deleted: false
    });

    expect(
      buildMessageReplyPreview({
        target: {
          id: 'reply-2',
          createdAt: '2026-07-29T12:00:00.000Z',
          actor: { ...activeActor, deleted: true },
          event: message({ body: null })
        },
        missingName: 'a message',
        deletedName: 'Deleted user',
        getDisplayName: (actor) => actor.displayName
      })
    ).toEqual({
      name: 'Deleted user',
      body: null,
      attachmentSummary: null,
      actor: null,
      deleted: true
    });
  });

  const attachment = (contentType: string, id = 'attachment-1') => ({
    id,
    filename: 'upload',
    contentType,
    width: 0,
    height: 0
  });
  const preview = (overrides: Partial<MessagePostedPayload>) =>
    buildMessageReplyPreview({
      target: { id: 'reply', createdAt: '2026-07-29T12:00:00.000Z', event: message(overrides) },
      missingName: 'a message',
      deletedName: 'Deleted user',
      getDisplayName: (actor) => actor.displayName
    });

  it('uses the interactive label only for a live UI-only reply', () => {
    const uiOnly = { body: '', hasUI: true };
    expect(preview(uiOnly).body).toBe('Interactive message');
    expect(preview({ ...uiOnly, body: 'Lunch?' }).body).toBe('Lunch?');
    expect(preview({ ...uiOnly, attachments: [attachment('image/png')] }).body).toBeNull();
    expect(preview({ ...uiOnly, deletedAt: '2026-07-10T10:00:00Z' }).body).toBeNull();
  });

  it.each([null, '', ' \n\t '])('uses attachments when the body is %j', (body) => {
    expect(preview({ body, attachments: [attachment('image/png')] })).toMatchObject({
      body: null,
      attachmentSummary: { kind: 'image', count: 1 }
    });
    expect(preview({ body, attachments: [] })).toMatchObject({
      body: null,
      attachmentSummary: null
    });
  });

  it.each([
    ['image/gif', 'image'],
    ['video/mp4', 'video'],
    ['audio/ogg', 'audio'],
    ['application/pdf', 'file'],
    ['', 'file']
  ])('summarises one %s attachment as %s', (contentType, kind) => {
    expect(preview({ body: '', attachments: [attachment(contentType)] }).attachmentSummary).toEqual(
      { kind, count: 1 }
    );
  });

  it('counts multiple attachments, including mixed types', () => {
    expect(
      preview({
        body: '',
        attachments: [attachment('image/png'), attachment('video/mp4', 'attachment-2')]
      }).attachmentSummary
    ).toEqual({ kind: 'attachments', count: 2 });
  });

  it('preserves original text and gives it priority over attachments', () => {
    expect(
      preview({ body: '  A caption  ', attachments: [attachment('image/png')] })
    ).toMatchObject({ body: '  A caption  ', attachmentSummary: null });
  });
});

describe('resolveMessageAuthor', () => {
  const profile = (id: string, displayName: string): UserAvatarUserView => ({
    id,
    login: id,
    displayName,
    presenceStatus: PresenceStatus.OFFLINE
  });
  const users = (
    profiles: Record<string, UserAvatarUserView>,
    deleted: string[] = []
  ): MessageAuthorProfiles => ({
    view: (id) => profiles[id],
    isDeleted: (id) => deleted.includes(id)
  });
  const event = (overrides: Partial<TimelineEventView> = {}) =>
    ({ id: 'E1', actorId: 'u1', ...overrides }) as TimelineEventView;

  it('prefers the live profile over the copy the event carried', () => {
    const author = resolveMessageAuthor(
      event({ actor: profile('u1', 'Old name') }),
      users({ u1: profile('u1', 'New name') })
    );
    expect(author).toEqual({ user: profile('u1', 'New name'), deleted: false });
  });

  it('falls back to the copy the event carried', () => {
    const carried = profile('u1', 'Carried');
    expect(resolveMessageAuthor(event({ actor: carried }), users({}))).toEqual({
      user: carried,
      deleted: false
    });
  });

  it('shows no profile for a deleted author, even when the event carried one', () => {
    const carried = profile('u1', 'Carried');
    expect(resolveMessageAuthor(event({ actor: carried }), users({}, ['u1']))).toEqual({
      user: null,
      deleted: true
    });
    expect(
      resolveMessageAuthor(event({ actor: carried, actorResolution: 'deleted' }), users({}))
    ).toEqual({ user: null, deleted: true });
  });

  it('reports an unknown author without a profile', () => {
    expect(resolveMessageAuthor(event({ actorId: '' }), users({}))).toEqual({
      user: null,
      deleted: false
    });
  });
});
