import { describe, expect, it } from 'vitest';
import { RoomFormat } from '@chatto/api-types/api/v1/rooms_pb';
import { isForumRoom, roomFormatView } from './roomFormatView';

describe('roomFormatView', () => {
  it('uses the chat view for chat, call, unknown, and DM rooms', () => {
    for (const format of [RoomFormat.CHAT, RoomFormat.CALL, RoomFormat.UNSPECIFIED, undefined]) {
      expect(roomFormatView(format, { forumAvailable: true })).toBe('chat');
    }
  });

  it('uses the forum view for Forum rooms on servers that support them', () => {
    expect(roomFormatView(RoomFormat.FORUM, { forumAvailable: true })).toBe('forum');
    expect(roomFormatView(RoomFormat.FORUM, { forumAvailable: false })).toBe('chat');
    expect(roomFormatView(RoomFormat.FORUM)).toBe('chat');
  });

  it('shows the chat timeline of a Forum room for view=chat', () => {
    expect(roomFormatView(RoomFormat.FORUM, { forumAvailable: true, viewParam: 'chat' })).toBe(
      'chat'
    );
  });

  it('identifies Forum rooms only with server support', () => {
    expect(isForumRoom(RoomFormat.FORUM, true)).toBe(true);
    expect(isForumRoom(RoomFormat.FORUM, false)).toBe(false);
    expect(isForumRoom(RoomFormat.CHAT, true)).toBe(false);
  });
});
