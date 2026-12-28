// Display ranking for room discovery. Omit the description in name-only surfaces.
const folds: Record<string, string> = {
  ß: 'ss',
  ı: 'i',
  ł: 'l',
  ø: 'o',
  đ: 'd',
  æ: 'ae',
  œ: 'oe',
  ς: 'σ'
};
const boundary = /[^\p{L}\p{N}\p{M}\p{S}]+/u;
const graphemes = new Intl.Segmenter(undefined, { granularity: 'grapheme' });

function fold(text: string) {
  return text
    .normalize('NFKD')
    .toLowerCase()
    .normalize('NFKD')
    .replace(
      /([\p{Script=Latin}\p{Script=Greek}\p{Script=Cyrillic}\p{Script=Arabic}\p{Script=Hebrew}])\p{M}+/gu,
      '$1'
    )
    .replace(/[ßıłøđæœς]/g, (c) => folds[c])
    .normalize('NFC')
    .replace(/[\p{Pd}\p{Pc}\p{White_Space}]+/gu, ' ')
    .replace(/[\u200b\u200e\u200f]|\ufe0f/g, '');
}

export function searchName(text: string) {
  return text.trim().replace(/^#\s*/, '');
}
export function normalizeSearch(text: string) {
  return fold(searchName(text)).trim();
}
export function roomQuery(text: string) {
  const normalized = normalizeSearch(text);
  const terms = normalized.split(boundary).filter(Boolean);
  return terms.length ? { normalized, terms } : null;
}

export type Range = { start: number; end: number };
export function searchField(text: string) {
  const value = normalizeSearch(text);
  // Build offsets only for displayed matches. Each folded code unit maps to
  // its entire original grapheme, including expansions such as ß to ss.
  let offsets: Range[] | undefined;
  function mapping() {
    if (offsets) return offsets;
    const source = searchName(text);
    const base = text.indexOf(source);
    const map: Range[] = [];
    let built = '';
    for (const { segment, index } of graphemes.segment(source)) {
      const part = fold(segment);
      if (part === ' ' && (!built || built.endsWith(' '))) continue;
      built += part;
      const start = base + index;
      for (let i = 0; i < part.length; i++) map.push({ start, end: start + segment.length });
    }
    return (offsets = built.trim() === value ? map : []);
  }
  function ranges(terms: string[]) {
    const hits: Range[] = [];
    for (const term of terms) {
      for (let i = value.indexOf(term); i !== -1; i = value.indexOf(term, i + 1)) {
        if (value.length === text.length && /^[\x20-\x7e]*$/.test(text)) {
          hits.push({ start: i, end: i + term.length });
          continue;
        }
        const map = mapping();
        if (!map.length) return [];
        hits.push({ start: map[i].start, end: map[i + term.length - 1].end });
      }
    }
    const merged: Range[] = [];
    for (const hit of hits.sort((a, b) => a.start - b.start)) {
      const last = merged.at(-1);
      if (last && last.end >= hit.start) last.end = Math.max(hit.end, last.end);
      else merged.push(hit);
    }
    return merged;
  }
  return { text, value, ranges };
}

type Field = ReturnType<typeof searchField>;
export function matchRoom(
  query: NonNullable<ReturnType<typeof roomQuery>>,
  name: Field,
  group: Field,
  description?: Field
) {
  const { terms, normalized } = query;
  const n = name.value;
  const outside = terms.filter((t) => !n.includes(t));
  const remaining = outside.filter((t) => !group.value.includes(t));
  if (!remaining.every((t) => description?.value.includes(t))) return null;
  const words = n.split(boundary);
  const rank =
    n === normalized
      ? 1
      : n.startsWith(normalized)
        ? 2
        : remaining.length
          ? 6
          : outside.length
            ? 5
            : terms.every((t) => words.some((w) => w.startsWith(t)))
              ? 3
              : 4;
  let excerpt = description?.text ?? '';
  let matches = description?.ranges(terms) ?? [];
  const start = remaining.length ? description?.ranges(remaining)[0]?.start : undefined;
  if (start !== undefined && start > 24) {
    // Leave space for the matching words even on a phone.
    const from = excerpt.lastIndexOf(' ', start - 1) + 1;
    excerpt = '…' + excerpt.slice(from);
    matches = matches
      .filter((r) => r.end > from)
      .map((r) => ({ start: Math.max(0, r.start - from) + 1, end: r.end - from + 1 }));
  }
  return {
    rank,
    name: name.ranges(terms),
    group: group.ranges(terms),
    groupName: group.text,
    excerpt,
    description: matches
  };
}
export type RoomMatch = NonNullable<ReturnType<typeof matchRoom>>;

/** The same visible channel set backs both the directory and its switcher shortcut. */
export function directoryCandidates<
  R extends { id: string; isConversation?: boolean; archived?: boolean }
>(rooms: R[], groups: { name: string; roomIds: string[] }[]) {
  const byRoom = new Map(
    groups.flatMap((g, index) => g.roomIds.map((id) => [id, { name: g.name, index }] as const))
  );
  return rooms
    .filter((r) => !r.archived && !r.isConversation && (!groups.length || byRoom.has(r.id)))
    .map((room) => ({ room, group: byRoom.get(room.id) }));
}

// Memoize folded fields across membership updates, dropping text that has
// left the current directory. Each page owns a separate cache.
export function createRoomIndex() {
  let previous = new Map<string, Field>();
  return function indexRooms<R extends { name: string; description?: string | null }>(
    items: { room: R; group?: { name: string; index: number } }[]
  ) {
    const fields = new Map<string, Field>();
    function field(text: string) {
      const value = fields.get(text) ?? previous.get(text) ?? searchField(text);
      fields.set(text, value);
      return value;
    }
    const rows = items.map(({ room, group }) => ({
      room,
      order: group?.index ?? 0,
      name: field(room.name),
      group: field(group?.name ?? ''),
      description: field(room.description ?? '')
    }));
    previous = fields;
    return rows;
  };
}
