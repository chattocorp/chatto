/** Shared room-kind icons for names, navigation, links, and composer suggestions. */
import { RoomKind } from '@chatto/client/api/roomDirectory';

/**
 * Return the room's icon classes and fallback text. Ordinary channels use the
 * text hash, private channels use a lock, universal channels use a globe,
 * and group DMs use speech bubbles.
 * Callers own sizing, accessible labels, and membership/action indicators.
 */
export function roomIcon(room: { type?: RoomKind; isUniversal?: boolean; isPrivate?: boolean }): {
  className: string;
  text: string;
} {
  if (room.type === RoomKind.DM) return { className: 'iconify icon-[uil--comments]', text: '' };
  if (room.isPrivate) return { className: 'iconify icon-[uil--lock]', text: '' };
  if (room.isUniversal) return { className: 'iconify icon-[uil--globe]', text: '' };
  return { className: '', text: '#' };
}
