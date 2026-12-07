import { describe, expect, it } from 'vitest';
import { RoomFormat } from '@chatto/api-types/api/v1/rooms_pb';
import { callRoomConversationView, callRoomRoute } from './callRoomRoute';

const callRoom = {
  format: RoomFormat.CALL,
  callsAvailable: true,
  isMember: true,
  viewParam: null,
  hasRouteTarget: false,
  hasOpenProfile: false
};

describe('callRoomRoute', () => {
  it('opens the wide call by default for a member of a Call room', () => {
    expect(callRoomRoute(callRoom)).toEqual({
      isCallRoom: true,
      chatView: undefined,
      defaultToWideCall: true
    });
  });

  it.each([
    ['a chat room', { format: RoomFormat.CHAT }],
    ['a server without calls', { callsAvailable: false }],
    ['a non-member', { isMember: false }]
  ])('uses the chat presentation for %s', (_, override) => {
    expect(callRoomRoute({ ...callRoom, ...override })).toEqual({
      isCallRoom: false,
      chatView: undefined,
      defaultToWideCall: false
    });
  });

  it.each([
    ['view=chat', { viewParam: 'chat' }],
    ['a route target', { hasRouteTarget: true }],
    ['an open profile', { hasOpenProfile: true }]
  ])('shows the timeline for %s', (_, override) => {
    expect(callRoomRoute({ ...callRoom, ...override }).defaultToWideCall).toBe(false);
  });

  it('keeps view=chat only for Call rooms', () => {
    expect(callRoomRoute({ ...callRoom, viewParam: 'chat' }).chatView).toBe('chat');
    expect(
      callRoomRoute({ ...callRoom, format: RoomFormat.CHAT, viewParam: 'chat' }).chatView
    ).toBeUndefined();
  });
});

describe('callRoomConversationView', () => {
  it('keeps the timeline visible for room targets in a Call room', () => {
    expect(callRoomConversationView(callRoomRoute(callRoom), undefined)).toBe('chat');
  });

  it('keeps the current choice for thread targets', () => {
    expect(callRoomConversationView(callRoomRoute(callRoom), 'thread-1')).toBeUndefined();
    expect(
      callRoomConversationView(callRoomRoute({ ...callRoom, viewParam: 'chat' }), 'thread-1')
    ).toBe('chat');
  });

  it('adds no view for other rooms', () => {
    const route = callRoomRoute({ ...callRoom, format: RoomFormat.CHAT });
    expect(callRoomConversationView(route, undefined)).toBeUndefined();
  });
});
