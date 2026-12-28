import type { FollowedThread } from '@chatto/client/api/threads';
/** Selection and formatting rules for this one public support channel. */
import { RoomKind, type DirectoryRoomSummary } from '@chatto/client/api/roomDirectory';
import { RoomThreadingMode } from '@chatto/client/util/roomThreading';
import type { TimelineEventView } from '@chatto/client/timeline/timelineEvents';
import { serverOrigin, roomName } from './config';

/** An actionable error that contains no server response text. */
export class ReportError extends Error {}
export const unavailable = `#${roomName} isn’t available right now, so you can’t send a report here.`;
export const forbidden = `This account can’t join #${roomName}. Sign out to use another account.`;

/** Never select a private, archived or ambiguous destination. */
export function selectRoom<
  T extends Pick<
    DirectoryRoomSummary,
    'kind' | 'isPrivate' | 'archived' | 'name' | 'isMember' | 'canJoinRoom' | 'threadingMode'
  >
>(rooms: T[], name: string) {
  const matches = rooms.filter(
    (room) =>
      room.kind === RoomKind.CHANNEL &&
      !room.archived &&
      room.isPrivate === false &&
      room.name === name
  );
  if (matches.length !== 1 || matches[0].threadingMode === RoomThreadingMode.DISABLED)
    throw new ReportError(unavailable);
  if (!matches[0].isMember && !matches[0].canJoinRoom) throw new ReportError(forbidden);
  return matches[0];
}

/** Explicitly address the bot even after its active thread has expired. */
export function messageBody(login: string, text: string) {
  return `@${login} ${text.trim()}`;
}

/** Strip only the app's leading address on the viewer's own messages. */
export function ownText(login: string, body: string) {
  const prefix = messageBody(login, '');
  return body.startsWith(prefix) ? body.slice(prefix.length) : body;
}

/** Recheck both the owner and destination, including for a local storage hit. */
export function reportRoot(
  row: TimelineEventView | null,
  roomId: string,
  viewerId: string,
  login: string
) {
  if (!row || row.actorId !== viewerId || row.event.kind !== 'messagePosted') return null;
  const event = row.event;
  if (
    event.roomId !== roomId ||
    event.deletedAt ||
    event.threadRootEventId ||
    !event.threadExists ||
    !event.body?.startsWith(messageBody(login, ''))
  )
    return null;
  return { id: row.id, title: ownText(login, event.body).split('\n')[0], date: row.createdAt };
}

export type Report = NonNullable<ReturnType<typeof reportRoot>>;

/** FDR-044. A reply updates a thread's activity without changing its title. */
export function reportList(
  threads: Pick<
    FollowedThread,
    'roomId' | 'threadRootEventId' | 'rootMessage' | 'lastReplyAt' | 'latestReply'
  >[],
  roomId: string,
  viewerId: string,
  login: string
): Report[] {
  return threads
    .flatMap((thread) => {
      if (thread.roomId !== roomId) return [];
      const root = reportRoot(thread.rootMessage, roomId, viewerId, login);
      if (!root || root.id !== thread.threadRootEventId) return [];
      return [{ ...root, date: thread.lastReplyAt || thread.latestReply?.createdAt || root.date }];
    })
    .sort((a, b) => Date.parse(b.date) - Date.parse(a.date));
}

const prefix = 'report:' + serverOrigin + ':';
/** A user, a room or a bot with a different ID starts with a different pointer. */
export function threadKey(viewerId: string, roomId: string, botId: string) {
  return prefix + JSON.stringify([viewerId, roomId, botId]);
}

export function savedRoot(key: string) {
  try {
    return localStorage.getItem(key);
  } catch {
    return null;
  }
}

export function remember(key: string, id: string | null) {
  try {
    if (id) localStorage.setItem(key, id);
    else localStorage.removeItem(key);
  } catch {
    /* The followed thread list still works when storage is blocked. */
  }
}

/** Exclude sentence punctuation and closing parentheses outside the URL. */
function linkEnd(text: string) {
  let balance = 0;
  for (const char of text) {
    if (char === '(') balance++;
    if (char === ')') balance--;
  }
  let end = text.length;
  while (end) {
    const char = text[end - 1];
    if (char === ')' && balance < 0) balance++;
    else if (!'.,;:!?'.includes(char)) break;
    end--;
  }
  return end;
}

/** Preserve every character and let the browser parse only explicit HTTP(S) links. */
export function splitLinks(body: string) {
  const parts: { text: string; href: string | null }[] = [];
  let start = 0;
  for (const match of body.matchAll(/https?:\/\/[^\s<>"']+/gi)) {
    const text = match[0].slice(0, linkEnd(match[0]));
    if (!URL.canParse(text)) continue;
    const url = new URL(text);
    if (url.protocol !== 'http:' && url.protocol !== 'https:') continue;
    if (match.index > start) parts.push({ text: body.slice(start, match.index), href: null });
    parts.push({ text, href: url.href });
    start = match.index + text.length;
  }
  if (start < body.length) parts.push({ text: body.slice(start), href: null });
  return parts;
}

/** Only messages following a known tail are arrivals. Earlier pages are history. */
export function newRows<T extends Pick<TimelineEventView, 'id' | 'actorId'>>(
  rows: T[],
  tail: string | undefined,
  viewerId: string
) {
  const index = rows.findIndex((row) => row.id === tail);
  const added = index < 0 ? [] : rows.slice(index + 1);
  return {
    initial: index < 0,
    added,
    mine: added.some((row) => row.actorId === viewerId),
    other: added.filter((row) => row.actorId !== viewerId)
  };
}
