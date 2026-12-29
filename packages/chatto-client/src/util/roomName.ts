export const ROOM_NAME_MAX_LENGTH = 30;

export function normalizeRoomName(name: string): string {
  return name.trim().normalize('NFC');
}

/** Comparison key for public room names. The server decides uniqueness. */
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
  // Fold space separators for the stored length, but keep controls invalid.
  const normalized = normalizeRoomName(name).replace(/\p{Zs}+/gu, ' ');
  if (!normalized) return options.private ? undefined : 'empty';
  if (roomNameCharacterCount(normalized) > ROOM_NAME_MAX_LENGTH) return 'too_long';
  if (/[\p{Cc}\p{Zl}\p{Zp}]/u.test(normalized)) return 'invalid';
  if (!/[^\p{White_Space}\p{Cf}\p{Cc}]/u.test(normalized)) return 'empty';
  return undefined;
}
