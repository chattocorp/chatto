/** Each authorization owns one in-memory Chatto client and one public report room. */
import '@chatto/client/svelte';
import { createClient, type Server } from '@chatto/client';
import { emptyServerSession } from '@chatto/client/server/sessions';
import { persistedBearerSession } from '@chatto/client/auth/bearerSession';
import { signOutServer } from '@chatto/client/auth/signOut';
import { Code, isConnectCode } from '@chatto/client/api/connect';
import { createMemberDirectoryAPI } from '@chatto/client/api/memberDirectory';
import { createRoomDirectoryAPI, RoomDirectoryScope } from '@chatto/client/api/roomDirectory';
import { createRoomCommandAPI } from '@chatto/client/api/rooms';
import { createRoomTimelineAPI } from '@chatto/client/api/roomTimeline';
import { createThreadAPI, ThreadRootAuthorFilter } from '@chatto/client/api/threads';
import { effect } from '@chatto/client/reactivity';
import type { Login } from './signIn';
import { serverOrigin, roomName, botName } from './config';
import { ReportError, reportRoot, selectRoom, threadKey, savedRoot, forbidden } from './reports';

/** The session owns realtime and renewal until the page closes or signs out. */
export function connect({ info, user, credentials }: Login) {
  const client = createClient();
  const id = crypto.randomUUID();
  client.start();
  client.registry.addServer(
    { id, url: serverOrigin, name: info.name, iconUrl: null, addedAt: Date.now() },
    {
      ...emptyServerSession(),
      ...persistedBearerSession(credentials),
      userId: user.id,
      userLogin: user.login,
      userDisplayName: user.displayName,
      userAvatarUrl: user.avatarUrl
    },
    { serverInfo: info }
  );
  const server = client.server(id);
  if (!server) {
    client.close();
    throw new ReportError('We couldn’t open your conversation.');
  }
  return {
    server,
    user,
    close(revoke = false) {
      const entry = client.registry.getServer(id);
      // Always release local credentials, even when remote revocation is offline.
      if (revoke && entry) void signOutServer(entry, false).catch(() => undefined);
      client.stop();
      client.close();
    }
  };
}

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
export type Report = NonNullable<ReturnType<typeof reportRoot>>;

/** Scan the viewer's followed roots until there are three choices or no more pages. */
export async function earlierReports(
  { server, roomId, viewerId, bot }: ReportRoom,
  signal: AbortSignal
) {
  const threads = server.connection.getAPI(createThreadAPI);
  const matches = new Map<string, Report>();
  let offset = 0;
  while (matches.size < 3) {
    const page = await threads.listFollowedThreads(
      { rootAuthorFilter: ThreadRootAuthorFilter.VIEWER, limit: 50, offset },
      { signal }
    );
    for (const thread of page.threads) {
      if (thread.roomId !== roomId) continue;
      const root = reportRoot(thread.rootMessage, roomId, viewerId, bot.login);
      if (root && root.id === thread.threadRootEventId) matches.set(root.id, root);
      if (matches.size === 3) break;
    }
    if (!page.hasMore || !page.threads.length) break;
    offset += page.threads.length;
  }
  return [...matches.values()];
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
    if (root && root.id === eventId) return { rootId: eventId, choices: [], gone: false };
  }
  const choices = await earlierReports(room, signal).catch(() => []);
  return {
    rootId: !eventId && choices.length === 1 ? choices[0].id : null,
    choices,
    gone: !!eventId
  };
}
