import { listAllDirectoryRooms } from './roomPages.js';
import { createChattoClient, type ConnectAPIConfig, minimumCursorHeaders } from './connect.js';
import { CustomEmojiService } from '@chatto/api-types/api/v1/custom_emojis_connect';
import { NotificationService } from '@chatto/api-types/api/v1/notifications_connect';
import { RoomDirectoryService } from '@chatto/api-types/api/v1/room_directory_connect';
import { ServerService } from '@chatto/api-types/api/v1/server_state_connect';
import { UserService } from '@chatto/api-types/api/v1/user_service_connect';
import { ViewerService } from '@chatto/api-types/api/v1/viewer_connect';
import { VoiceCallService } from '@chatto/api-types/api/v1/voice_calls_connect';
import type { DirectoryMember } from '@chatto/api-types/api/v1/member_directory_pb';
import type { PresenceStatus } from '@chatto/api-types/api/v1/presence_pb';
import {
  type ListRoomGroupsResponse,
  ListRoomsResponse
} from '@chatto/api-types/api/v1/room_directory_pb';
import type { ServerPublicProfile } from '@chatto/api-types/api/v1/server_pb';
import type {
  GetMotdResponse,
  GetRuntimeConfigResponse
} from '@chatto/api-types/api/v1/server_state_pb';
import type { GetViewerResponse } from '@chatto/api-types/api/v1/viewer_pb';
import type { ListActiveCallsResponse } from '@chatto/api-types/api/v1/voice_calls_pb';
import type { ListNotificationOccurrencesResponse } from '@chatto/api-types/api/v1/notifications_pb';

const REALTIME_RESOURCE_TIMEOUT_MS = 10_000;
const USER_BATCH_SIZE = 100;

export type RealtimeResourceFamily =
  | 'server'
  | 'motd'
  | 'runtimeConfig'
  | 'viewer'
  | 'rooms'
  | 'roomGroups'
  | 'notifications'
  | 'activeCalls';

export type RealtimeResource =
  | { case: 'server'; value: ServerPublicProfile }
  | { case: 'motd'; value: GetMotdResponse }
  | { case: 'runtimeConfig'; value: GetRuntimeConfigResponse }
  | { case: 'viewer'; value: GetViewerResponse }
  | { case: 'users'; value: { users: DirectoryMember[] } }
  | { case: 'rooms'; value: ListRoomsResponse }
  | { case: 'roomGroups'; value: ListRoomGroupsResponse }
  | { case: 'notifications'; value: ListNotificationOccurrencesResponse }
  | { case: 'activeCalls'; value: ListActiveCallsResponse };

/** One canonical ConnectRPC resource response applied to local server state. */
export class RealtimeResourceUpdate {
  readonly resource: RealtimeResource;
  /** Same server read tag on every page, if the whole response can be reused. */
  readonly readTag?: string;
  /** Replace the complete resource family instead of merging returned rows. */
  readonly replace: boolean;
  /** Requested room IDs omitted by an authoritative targeted read. */
  readonly removedRoomIds: readonly string[];

  constructor(init: {
    resource: RealtimeResource;
    readTag?: string;
    replace?: boolean;
    removedRoomIds?: readonly string[];
  }) {
    this.resource = init.resource;
    this.readTag = init.readTag;
    this.replace = init.replace ?? true;
    this.removedRoomIds = init.removedRoomIds ?? [];
  }
}

/** Reads canonical public resources used by the retained server projection. */
export function createRealtimeResourceAPI(config: ConnectAPIConfig) {
  const emoji = createChattoClient(CustomEmojiService, config);
  const server = createChattoClient(ServerService, config);
  const viewer = createChattoClient(ViewerService, config);
  const users = createChattoClient(UserService, config);
  const rooms = createChattoClient(RoomDirectoryService, config);
  const notifications = createChattoClient(NotificationService, config);
  const calls = createChattoClient(VoiceCallService, config);

  const options = (minimumCursor?: string) => ({
    headers: minimumCursorHeaders(minimumCursor),
    timeoutMs: REALTIME_RESOURCE_TIMEOUT_MS
  });

  const read = async (
    family: RealtimeResourceFamily,
    minimumCursor?: string
  ): Promise<RealtimeResourceUpdate[]> => {
    let readTag: string | undefined;
    const tagged = () => ({
      ...options(minimumCursor),
      onHeader(headers: Headers) {
        const tag = headers.get('Chatto-Realtime-Read-Tag') ?? '';
        readTag = readTag === undefined || readTag === tag ? tag : '';
      }
    });
    switch (family) {
      case 'server': {
        const response = await server.getServerProfile({}, tagged());
        return response.profile
          ? [
              new RealtimeResourceUpdate({
                readTag,
                resource: { case: 'server', value: response.profile }
              })
            ]
          : [];
      }
      case 'motd': {
        const value = await server.getMotd({}, options(minimumCursor));
        return [new RealtimeResourceUpdate({ resource: { case: 'motd', value } })];
      }
      case 'runtimeConfig': {
        const value = await server.getRuntimeConfig({}, tagged());
        return [
          new RealtimeResourceUpdate({ readTag, resource: { case: 'runtimeConfig', value } })
        ];
      }
      case 'viewer': {
        const response = await viewer.getViewer({}, tagged());
        return [
          new RealtimeResourceUpdate({ readTag, resource: { case: 'viewer', value: response } })
        ];
      }
      case 'rooms': {
        const entries = await listAllDirectoryRooms((page) => rooms.listRooms({ page }, tagged()));
        const response = new ListRoomsResponse({ rooms: entries });
        return [
          new RealtimeResourceUpdate({ readTag, resource: { case: 'rooms', value: response } })
        ];
      }
      case 'roomGroups': {
        const response = await rooms.listRoomGroups({}, tagged());
        return [
          new RealtimeResourceUpdate({ readTag, resource: { case: 'roomGroups', value: response } })
        ];
      }
      case 'notifications': {
        const response = await notifications.listNotificationOccurrences(
          { page: { limit: 50 } },
          tagged()
        );
        return [
          new RealtimeResourceUpdate({
            readTag,
            resource: { case: 'notifications', value: response }
          })
        ];
      }
      case 'activeCalls': {
        const response = await calls.listActiveCalls({}, options(minimumCursor));
        return [new RealtimeResourceUpdate({ resource: { case: 'activeCalls', value: response } })];
      }
    }
  };

  const readUsers = async (
    userIds: Iterable<string>,
    minimumCursor?: string
  ): Promise<RealtimeResourceUpdate[]> => {
    const uniqueIds = [...new Set(userIds)].filter(Boolean);
    if (uniqueIds.length === 0) return [];
    const entries: DirectoryMember[] = [];
    for (let offset = 0; offset < uniqueIds.length; offset += USER_BATCH_SIZE) {
      const response = await users.batchGetUsers(
        { userIds: uniqueIds.slice(offset, offset + USER_BATCH_SIZE) },
        options(minimumCursor)
      );
      entries.push(...response.users);
    }
    return [
      new RealtimeResourceUpdate({
        resource: { case: 'users', value: { users: entries } },
        replace: false
      })
    ];
  };

  /** Read only named rooms. Missing IDs are unknown or hidden from the viewer. */
  const readRooms = async (roomIds: Iterable<string>, minimumCursor?: string) => {
    const ids = [...new Set(roomIds)].filter(Boolean);
    const response = new ListRoomsResponse();
    for (let offset = 0; offset < ids.length; offset += 100) {
      const page = await rooms.batchGetRooms(
        { roomIds: ids.slice(offset, offset + 100) },
        options(minimumCursor)
      );
      // Match ListRooms default active-room scope; direct reads can return archives.
      response.rooms.push(...page.rooms.filter((entry) => !entry.room?.archived));
    }
    return [
      new RealtimeResourceUpdate({
        resource: { case: 'rooms', value: response },
        replace: false,
        removedRoomIds: ids.filter((id) => !response.rooms.some((room) => room.room?.id === id))
      })
    ];
  };

  /**
   * Read one page of the complete user directory, in directory order. The
   * page is a partial user resource: it does not replace users outside it.
   */
  const readUserDirectoryPage = async (
    offset: number,
    limit: number,
    signal?: AbortSignal
  ): Promise<{
    update: RealtimeResourceUpdate;
    count: number;
    totalCount: number;
    hasMore: boolean;
  }> => {
    const response = await users.listUsers(
      { page: { limit, offset } },
      { timeoutMs: REALTIME_RESOURCE_TIMEOUT_MS, signal }
    );
    return {
      update: new RealtimeResourceUpdate({
        resource: { case: 'users', value: { users: response.users } },
        replace: false
      }),
      count: response.users.length,
      totalCount: Number(response.page?.totalCount ?? 0),
      hasMore: response.page?.hasMore ?? false
    };
  };

  /**
   * Read one part of a user directory sync: the complete directory when
   * `cursor` is empty, or the users that changed since the response that gave
   * the cursor. Live users are a partial user resource. Deleted accounts are
   * only IDs. Rejects with `Code.Unimplemented` on a server without this read.
   */
  const readUserSyncPage = async (
    cursor: string,
    limit: number,
    signal?: AbortSignal
  ): Promise<{
    update: RealtimeResourceUpdate;
    deletedUserIds: string[];
    nextCursor: string;
    hasMore: boolean;
    /** The cursor was not usable; this sync lists every user. */
    reset: boolean;
    totalCount: number;
  }> => {
    const response = await users.syncUsers(
      { cursor, limit },
      { timeoutMs: REALTIME_RESOURCE_TIMEOUT_MS, signal }
    );
    const live = response.users.filter((member) => member.user?.id && !member.user.deleted);
    return {
      update: new RealtimeResourceUpdate({
        resource: { case: 'users', value: { users: live } },
        replace: false
      }),
      deletedUserIds: response.users.flatMap((member) =>
        member.user?.id && member.user.deleted ? [member.user.id] : []
      ),
      nextCursor: response.nextCursor,
      hasMore: response.hasMore,
      reset: response.reset,
      totalCount: Number(response.directorySize)
    };
  };

  /**
   * Read the presence of every user who is not offline. A user who is not in
   * the result is offline. Rejects with `Code.Unimplemented` on a server
   * without this read.
   */
  const readPresences = async (signal?: AbortSignal): Promise<Array<[string, PresenceStatus]>> => {
    const response = await users.listPresences(
      {},
      { timeoutMs: REALTIME_RESOURCE_TIMEOUT_MS, signal }
    );
    return response.presences.flatMap((presence) =>
      presence.userId ? [[presence.userId, presence.status] as [string, PresenceStatus]] : []
    );
  };

  const readEmojiPage = (afterId: string, { minimumCursor, signal }: EmojiReadOptions) =>
    emoji.listCustomEmojis({ afterId }, { ...options(minimumCursor), signal });
  const readEmojis = (customEmojiIds: string[], { minimumCursor, signal }: EmojiReadOptions) =>
    emoji.batchGetCustomEmojis({ customEmojiIds }, { ...options(minimumCursor), signal });

  return {
    readEmojiPage,
    readEmojis,
    read,
    readUsers,
    readRooms,
    readUserDirectoryPage,
    readUserSyncPage,
    readPresences
  };
}

type EmojiReadOptions = { minimumCursor: string; signal: AbortSignal };

export type RealtimeResourceAPI = ReturnType<typeof createRealtimeResourceAPI>;
