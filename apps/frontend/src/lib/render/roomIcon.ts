/** Shared room-kind icons for names, navigation, links, and composer suggestions. */
import { RoomMode } from '@chatto/api-types/api/v1/rooms_pb';
import { RoomKind } from '@chatto/client/api/roomDirectory';

/** Room metadata that determines the visible room icon. */
export type RoomIconInput = {
  type?: RoomKind;
  isUniversal?: boolean;
  isPrivate?: boolean;
  mode?: RoomMode;
};

/** Choose the room icon. Call mode takes priority over membership settings. */
export function roomIcon(room: RoomIconInput): {
  className: string;
  text: string;
  labelKey?: 'room.mode.call' | 'room.create.private_label' | 'room.directory.universal';
} {
  if (room.type === RoomKind.DM) return { className: 'iconify icon-[uil--comments]', text: '' };
  if (room.mode === RoomMode.CALL)
    return { className: 'iconify icon-[uil--phone]', text: '', labelKey: 'room.mode.call' };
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
