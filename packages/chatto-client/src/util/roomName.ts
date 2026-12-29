export const ROOM_NAME_MAX_LENGTH = 30;

export function normalizeRoomName(name: string): string {
  return name.trim().normalize('NFC');
}

/** Comparison key for room names. Names do not identify rooms. */
export function canonicalRoomName(name: string): string {
  let key = '';
  const trimmed = name.replace(/^\p{White_Space}+|\p{White_Space}+$/gu, '');
  for (const char of trimmed.normalize('NFKC')) {
    // Match canonicalRoomName in core/rooms.go using the runtime's Unicode tables.
    // Fold one code point at a time to avoid context-sensitive final sigma.
    // Dotless i stays distinct and both sharp s forms expand to ss.
    if (char === 'ı') key += char;
    // The server's x/text cases.Fold swaps the two Cherokee cases.
    else if (/\p{Script=Cherokee}/u.test(char))
      key += char === char.toLowerCase() ? char.toUpperCase() : char.toLowerCase();
    else if (char === 'ẞ') key += 'ss';
    else key += char.toUpperCase().toLowerCase();
  }
  return key.normalize('NFKC');
}

export function roomNameCharacterCount(name: string): number {
  return [...name].length;
}

export type RoomNameValidationError = 'empty' | 'too_long' | 'invalid';

/**
 * Validates the user-visible room name using the same rules as the server.
 * Format characters remain available for scripts and emoji sequences, but do
 * not count as visible content by themselves. A private room can have no
 * name, so set `private` to accept an empty name.
 */
export function roomNameValidationError(
  name: string,
  options: { private?: boolean } = {}
): RoomNameValidationError | undefined {
  const normalized = normalizeRoomName(name);
  if (!normalized) return options.private ? undefined : 'empty';
  if (roomNameCharacterCount(normalized) > ROOM_NAME_MAX_LENGTH) return 'too_long';
  if (/[\p{Cc}\p{Zl}\p{Zp}]/u.test(normalized)) return 'invalid';
  if (!/[^\p{White_Space}\p{Cf}\p{Cc}]/u.test(normalized)) return 'empty';
  return undefined;
}

/** Compare a proposed name with visible, named rooms in the destination group.
 * For a rename, locate the group by room ID and exclude the room itself.
 */
export function hasDuplicateRoomName(
  list: {
    rooms: readonly { id: string; name: string }[];
    roomGroups: readonly { id: string; roomIds: readonly string[] }[];
  },
  name: string,
  target: { groupId: string } | { roomId: string }
): boolean {
  const key = (value: string) => canonicalRoomName(value.replace(/\p{Zs}+/gu, ' '));
  const proposed = key(name);
  if (!proposed) return false;
  const group = list.roomGroups.find((group) =>
    'groupId' in target ? group.id === target.groupId : group.roomIds.includes(target.roomId)
  );
  if (!group) return false;
  const ids = new Set(group.roomIds);
  if ('roomId' in target) ids.delete(target.roomId);
  return list.rooms.some((room) => ids.has(room.id) && key(room.name) === proposed);
}
