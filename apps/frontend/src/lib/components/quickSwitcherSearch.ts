import {
  createRoomIndex,
  directoryCandidates,
  matchRoom,
  normalizeSearch,
  roomQuery
} from '$lib/roomSearch';
import type { DirectoryRoom } from '$lib/state/servers/roomDirectory';
import { fuzzyMatch, fuzzyMatchAny } from '$lib/fuzzyMatch';

export type Searchable = {
  label: string;
  detail: string;
  serverName: string;
  /** Additional identity fields, such as DM participant names and logins. */
  searchTerms?: readonly string[];
};

const DETAIL_WEIGHT = 0.5;
const INSTANCE_WEIGHT = 0.4;

/**
 * Score a Quick Switcher item against a multi-token query.
 *
 * Whitespace-separated tokens are matched independently; each token must
 * match the label, an identity field, detail, or server name. Identity fields
 * have label weight. All tokens must match for the item to be a candidate, and the
 * total score is the sum of per-token best matches.
 *
 * Returns `null` when the query is empty or any token fails to match.
 */
export function scoreItem(query: string, item: Searchable): number | null {
  // Split first so folding hyphens and underscores preserves exact and prefix scores.
  const tokens = query.split(/\s+/).map(normalizeSearch).filter(Boolean);
  if (tokens.length === 0) return null;

  const identities = [item.label, ...(item.searchTerms ?? [])].map(normalizeSearch);
  const detail = normalizeSearch(item.detail);
  const serverName = normalizeSearch(item.serverName);
  let total = 0;
  for (const token of tokens) {
    const identityScore = fuzzyMatchAny(token, identities) ?? 0;
    const detailScore = (fuzzyMatch(token, detail) ?? 0) * DETAIL_WEIGHT;
    const serverScore = (fuzzyMatch(token, serverName) ?? 0) * INSTANCE_WEIGHT;
    const tokenBest = Math.max(identityScore, detailScore, serverScore);
    if (tokenBest === 0) return null;
    total += tokenBest;
  }
  return total;
}

export type SwitcherDirectory = {
  serverId: string;
  logo: { name: string; logoUrl?: string | null };
  rooms: (DirectoryRoom & { viewerIsMember: boolean | null })[];
  groups: { name: string; roomIds: string[] }[];
};

export function indexDirectories(directories: SwitcherDirectory[]) {
  const index = createRoomIndex();
  return directories.map(({ serverId, logo, rooms, groups }, order) => ({
    serverId,
    logo,
    order,
    rows: index(directoryCandidates(rooms, groups))
  }));
}

/** Descriptions and restricted rooms can justify the shortcut, never a join suggestion. */
export function discoverRooms(
  text: string,
  directories: ReturnType<typeof indexDirectories>,
  current: string | null,
  listed: { serverId: string; id: string }[],
  collator: Intl.Collator
) {
  const query = roomQuery(text);
  if (!query) return { suggestions: [], more: undefined };
  const suggestions = directories
    .flatMap((server) =>
      server.rows.flatMap(({ room, name, group }) => {
        if (
          room.viewerIsMember !== false ||
          room.isUniversal ||
          !(room.viewerCanJoinRoom || room.viewerInvitation)
        )
          return [];
        const match = matchRoom(query, name, group);
        return match ? [{ server, room, match }] : [];
      })
    )
    .sort(
      (a, b) =>
        a.match.rank - b.match.rank ||
        Number(b.server.serverId === current) - Number(a.server.serverId === current) ||
        collator.compare(a.room.name, b.room.name) ||
        a.server.order - b.server.order ||
        a.room.id.localeCompare(b.room.id)
    )
    .slice(0, 5);
  // On global pages without suggestions, try ready servers in directory order.
  const targetId = current ?? suggestions[0]?.server.serverId;
  const more = directories.find((target) => {
    if (targetId !== undefined && target.serverId !== targetId) return false;
    const shown = new Set(
      listed.filter((item) => item.serverId === target.serverId).map((item) => item.id)
    );
    for (const { server, room } of suggestions) if (server === target) shown.add(room.id);
    return target.rows.some(
      ({ room, name, group, description }) =>
        !shown.has(room.id) && matchRoom(query, name, group, description)
    );
  });
  return { suggestions, more };
}
