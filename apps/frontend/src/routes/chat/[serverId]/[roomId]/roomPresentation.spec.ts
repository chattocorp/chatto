import { describe, expect, it, vi } from 'vitest';
import { RoomFormat } from '@chatto/api-types/api/v1/rooms_pb';
import { roomIcon } from '$lib/render/roomIcon';
import { RoomKind } from '@chatto/client/api/roomDirectory';
import type { DMData, RoomData } from '$lib/hooks/useRoomData.svelte';
import { RoomThreadingMode } from '@chatto/client/util/roomThreading';
import { buildRoomPresentation } from './roomPresentation';
import { deletedDirectMessageParticipant } from '@chatto/client/timeline/users';

function roomData(overrides: Partial<RoomData> = {}): RoomData {
  return {
    room: {
      id: 'room-1',
      name: 'general',
      type: RoomKind.CHANNEL,
      description: ' Room description ',
      isUniversal: false,
      slowModeSeconds: 0,
      threadingMode: RoomThreadingMode.ENABLED
    },
    spaceName: 'Test Space',
    canReadMessages: true,
    hasLimitedMessageAccess: false,
    canPostMessage: true,
    canPostInThread: true,
    canAttach: true,
    canReact: true,
    canManageOthersMessage: false,
    canEchoMessage: true,
    canPinMessages: false,
    canManageRoom: false,
    canBanRoomMembers: false,
    slowModeNextPostAt: null,
    ...overrides
  };
}

function build(room: RoomData | null | undefined, isDM = false, dmData: DMData | null = null) {
  return buildRoomPresentation({
    roomData: room,
    roomName: room?.room.name ?? '',
    isDM,
    dmData,
    directMessageLabel: 'Direct message',
    participantLabels: { currentUser: 'You', deletedUser: '[deleted user]' },
    getDisplayName: (_userId, fallback) => `Live ${fallback}`
  });
}

describe('buildRoomPresentation', () => {
  it('builds channel header, description, and page title', () => {
    expect(build(roomData())).toEqual({
      title: '# general',
      description: 'Room description',
      pageTitle: '#general'
    });
  });

  it('keeps the channel titles for a Universal Chat room', () => {
    const room = { ...roomData().room, isUniversal: true, format: RoomFormat.CHAT };
    expect(build(roomData({ room }))).toMatchObject({
      title: '# general',
      pageTitle: '#general'
    });
  });

  it('distinguishes a conversation from an unnamed private room in a group', () => {
    const room = { ...roomData().room, name: '', isPrivate: true };
    expect(roomIcon({ ...room, isConversation: true })).toEqual({
      className: 'iconify icon-[ph--users-three]',
      text: '',
      labelKey: 'common.group_conversation'
    });
    expect(roomIcon({ ...room, isConversation: false })).toEqual({
      className: 'iconify icon-[uil--lock]',
      text: '',
      labelKey: 'room.create.private_label'
    });
  });

  it.each([{ isPrivate: true }, { isUniversal: true }, { isPrivate: true, isConversation: true }])(
    'uses the phone icon for a Call room with %o',
    (membership) => {
      const room = { ...roomData().room, ...membership, format: RoomFormat.CALL };
      expect(roomIcon(room)).toMatchObject({ className: 'iconify icon-[uil--phone]', text: '' });
      expect(build(roomData({ room })).pageTitle).toBe('general');
    }
  );

  it('omits blank channel descriptions and uses the header title without a space name', () => {
    const room = roomData({
      room: {
        id: 'room-1',
        name: 'general',
        type: RoomKind.CHANNEL,
        description: ' ',
        isUniversal: false,
        slowModeSeconds: 0,
        threadingMode: RoomThreadingMode.ENABLED
      },
      spaceName: null
    });

    expect(build(room)).toEqual({
      title: '# general',
      description: undefined,
      pageTitle: '#general'
    });
  });

  it('builds a direct-message title from the other participants', () => {
    const getDisplayName = vi.fn((_userId: string, fallback: string) => `Live ${fallback}`);
    const presentation = buildRoomPresentation({
      roomData: roomData(),
      roomName: 'general',
      isDM: true,
      dmData: {
        currentUserId: 'self',
        participantIds: ['self', 'other'],
        participants: [
          {
            id: 'self',
            login: 'me',
            displayName: 'Me',
            presenceStatus: 0
          },
          {
            id: 'other',
            login: 'friend',
            displayName: 'Friend',
            presenceStatus: 0
          }
        ]
      },
      directMessageLabel: 'Direct message',
      participantLabels: { currentUser: 'You', deletedUser: '[deleted user]' },
      getDisplayName
    });

    expect(presentation).toEqual({
      title: 'Live Friend',
      description: undefined,
      pageTitle: 'Live Friend'
    });
    expect(getDisplayName).toHaveBeenCalledWith('other', 'Friend');
  });

  it('uses the live name and localized current-user suffix for a self direct message', () => {
    expect(
      build(roomData(), true, {
        currentUserId: 'self',
        participantIds: ['self'],
        participants: [
          {
            id: 'self',
            login: 'me',
            displayName: 'Me',
            presenceStatus: 0
          }
        ]
      })
    ).toEqual({
      title: 'Live Me (You)',
      description: undefined,
      pageTitle: 'Live Me (You)'
    });
  });

  it('names a deleted partner instead of presenting a self direct message', () => {
    expect(
      build(roomData(), true, {
        currentUserId: 'self',
        participantIds: ['self', 'gone'],
        participants: [
          { id: 'self', login: 'me', displayName: 'Me', presenceStatus: 0 },
          deletedDirectMessageParticipant('gone')
        ]
      })
    ).toEqual({
      title: '[deleted user]',
      description: undefined,
      pageTitle: '[deleted user]'
    });
  });

  it('uses the direct-message label while participant data is empty', () => {
    expect(
      build(roomData(), true, {
        currentUserId: 'self',
        participantIds: [],
        participants: []
      })
    ).toEqual({
      title: 'Direct message',
      description: undefined,
      pageTitle: 'Direct message'
    });
  });

  it('returns an empty loading presentation without room data', () => {
    expect(build(undefined)).toEqual({
      title: '',
      description: undefined,
      pageTitle: ''
    });
    expect(build(null)).toEqual({
      title: '',
      description: undefined,
      pageTitle: ''
    });
  });
});
