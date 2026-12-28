/** Open the report room and resolve the selected thread after authentication. */
import '@chatto/client/svelte';
import type { Server } from '@chatto/client';
import { Code, isConnectCode } from '@chatto/client/api/connect';
import { createMemberDirectoryAPI } from '@chatto/client/api/memberDirectory';
import { createRoomDirectoryAPI, RoomDirectoryScope } from '@chatto/client/api/roomDirectory';
import { createRoomCommandAPI } from '@chatto/client/api/rooms';
import { createRoomTimelineAPI } from '@chatto/client/api/roomTimeline';
import { createThreadAPI, ThreadRootAuthorFilter, ThreadOrder } from '@chatto/client/api/threads';
import { effect } from '@chatto/client/reactivity';
import { roomName, botName } from './config';
import {
  ReportError,
  reportRoot,
  reportList,
  selectRoom,
  threadKey,
  savedRoot,
  forbidden
} from './reports';

/** Wait for the SDK's live state without polling or leaving a subscription behind. */
async function waitForProjection(signal: AbortSignal, matches: () => boolean) {
  signal.throwIfAborted();
  const ready = Promise.withResolvers<void>();
  const stop = effect(() => {
    if (matches()) ready.resolve();
  });
  const abort = () => ready.reject(signal.reason);
  signal.addEventListener('abort', abort);
  try {
    await ready.promise;
  } finally {
    stop();
    signal.removeEventListener('abort', abort);
  }
}

/** Resolve IDs from current authority before accessing any remembered thread. */
export async function openRoom(server: Server, cancel: AbortSignal) {
  const signal = AbortSignal.any([cancel, AbortSignal.timeout(30000)]);
  // The initial snapshot can invalidate viewer and directory reads that
  // started before it arrived. Wait for catch-up before checking the viewer.
  await waitForProjection(signal, () => server.realtimeSync.phase === 'ready');
  const { viewerId } = await server.ready({ signal });
  const connection = server.connection;
  const rooms = await connection
    .getAPI(createRoomDirectoryAPI)
    .listRooms(RoomDirectoryScope.CHANNELS, { signal });
  const room = selectRoom(rooms, roomName);
  if (!room.isMember) {
    signal.throwIfAborted();
    try {
      await connection.getAPI(createRoomCommandAPI).joinRoom(room.id);
    } catch (error) {
      if (isConnectCode(error, Code.PermissionDenied)) throw new ReportError(forbidden);
      throw error;
    }
  }
  // Join can return before membership reaches the realtime projection.
  await waitForProjection(
    signal,
    () => server.projection.rooms.get(room.id)?.viewerState?.isMember === true
  );
  const members = connection.getAPI(createMemberDirectoryAPI);
  const bot = await members.getUserByLogin(botName);
  if (
    !bot?.isBot ||
    bot.deleted ||
    bot.deactivated ||
    !(await members.getRoomMember(room.id, bot.id))
  ) {
    throw new ReportError(`${botName} isn’t available right now. Try again later.`);
  }
  signal.throwIfAborted();
  const key = threadKey(viewerId, room.id, bot.id);
  return { server, roomId: room.id, viewerId, bot, key };
}
export type ReportRoom = Awaited<ReturnType<typeof openRoom>>;
/** Read in server activity order. Skip pages with no reports for this room and bot. */
export async function listReports(
  { server, roomId, viewerId, bot }: ReportRoom,
  signal: AbortSignal,
  offset = 0
) {
  const api = server.connection.getAPI(createThreadAPI);
  for (;;) {
    const page = await api.listFollowedThreads(
      {
        rootAuthorFilter: ThreadRootAuthorFilter.VIEWER,
        order: ThreadOrder.ACTIVITY,
        limit: 50,
        offset
      },
      { signal }
    );
    signal.throwIfAborted();
    const items = reportList(page.threads, roomId, viewerId, bot.login);
    offset += page.threads.length;
    const more = page.hasMore && page.threads.length > 0;
    if (items.length || !more) return { items, next: more ? offset : null };
  }
}

/** Only an authoritative absence invalidates a stored pointer. */
export async function resume(room: ReportRoom, signal: AbortSignal) {
  const { key, server, roomId, viewerId, bot } = room;
  const eventId = savedRoot(key);
  if (eventId) {
    const row = await server.connection
      .getAPI(createRoomTimelineAPI)
      .getMessage({ roomId, eventId, signal })
      .catch((error) => {
        if (isConnectCode(error, Code.NotFound)) return null;
        throw error;
      });
    const root = reportRoot(row, roomId, viewerId, bot.login);
    if (root && root.id === eventId) return { rootId: eventId, gone: false };
  }
  if (eventId) return { rootId: null, gone: true };
  const page = await listReports(room, signal);
  return { rootId: page.items[0]?.id ?? null, gone: false };
}
