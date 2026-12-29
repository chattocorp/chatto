/** Shared room-kind icons for names, navigation, links, and composer suggestions. */
import { RoomFormat } from '@chatto/api-types/api/v1/rooms_pb';
import { RoomKind } from '@chatto/client/api/roomDirectory';

/** Room metadata that determines the visible room icon. */
export type RoomIconInput = {
  type?: RoomKind;
  isUniversal?: boolean;
  isPrivate?: boolean;
  isConversation?: boolean;
  format?: RoomFormat;
};

/** Choose the room icon. Call and Forum formats take priority over membership settings. */
export function roomIcon(room: RoomIconInput): {
  className: string;
  text: string;
  labelKey?:
    | 'room.format.call'
    | 'room.format.forum'
    | 'common.group_conversation'
    | 'room.create.private_label'
    | 'room.directory.universal';
} {
  if (room.type === RoomKind.DM) return { className: 'iconify icon-[uil--comments]', text: '' };
  if (room.format === RoomFormat.CALL)
    return { className: 'iconify icon-[uil--phone]', text: '', labelKey: 'room.format.call' };
  if (room.format === RoomFormat.FORUM)
    return {
      className: 'iconify icon-[uil--comments-alt]',
      text: '',
      labelKey: 'room.format.forum'
    };
  if (room.isConversation)
    return {
      className: 'iconify icon-[ph--users-three]',
      text: '',
      labelKey: 'common.group_conversation'
    };
  if (room.isPrivate)
    return {
      className: 'iconify icon-[uil--lock]',
      text: '',
      labelKey: 'room.create.private_label'
    };
  if (room.isUniversal)
    return {
      className: 'iconify icon-[uil--globe]',
      text: '',
      labelKey: 'room.directory.universal'
    };
  return { className: '', text: '#' };
}

/** True when a room format has its own icon in place of the `#` sign: Call and Forum. */
export function hasFormatIcon(format: RoomFormat | undefined): boolean {
  return format === RoomFormat.CALL || format === RoomFormat.FORUM;
}
