import { updateMask } from './updateMask.js';
import { isConversationRoom } from './roomDirectory.js';
import { Code, ConnectError, createChattoClient, type ConnectAPIConfig } from './connect.js';
import { Timestamp } from '@bufbuild/protobuf';
import { RoomService } from '@chatto/api-types/api/v1/rooms_connect';
import {
  RoomFormat,
  type Room,
  type RoomSuspension as APIRoomSuspension
} from '@chatto/api-types/api/v1/rooms_pb';

export { RoomFormat };
import { mapDirectoryMember, type DirectoryMember } from './memberDirectory.js';
import {
  normalizeRoomName,
  ROOM_NAME_MAX_LENGTH,
  roomNameCharacterCount
} from '../util/roomName.js';
import { normalizeRoomThreadingMode, type RoomThreadingMode } from '../util/roomThreading.js';
import {
  PRIVATE_ROOMS_MINIMUM_SERVER_VERSION,
  privateRoomCreationSupport
} from '../server/compatibility.js';
import { getPublicServerInfo, listServerFeatures } from './server.js';

export type { ConnectAPIConfig } from './connect.js';

export type PublicRoom = {
  id: string;
  name: string;
  description: string;
  archived: boolean;
  groupId: string;
  universal: boolean;
  /** True when access requires explicit membership. */
  isPrivate?: boolean;
  /** True for a private channel outside a room group. */
  isConversation?: boolean;
  slowModeSeconds: number;
  /** Undefined on servers with a shared channel cooldown. Zero means Off. */
  threadSlowModeSeconds?: number;
  threadingMode: RoomThreadingMode;
  /** Undefined on older servers; clients then show membership activity. */
  showMembershipEvents?: boolean;
  /** New people join automatically. Absent on older servers. */
  defaultRoom?: boolean;
  /** Channel room format. Absent for direct messages and older servers. */
  format?: RoomFormat;
};

export type RoomSuspensionSummary = {
  id: string;
  roomId: string;
  room: PublicRoom | null;
  userId: string;
  user: DirectoryMember | null;
  moderatorId: string;
  moderator: DirectoryMember | null;
  reason: string;
  createdAt: string | null;
  expiresAt: string | null;
};

export type RoomSuspensionList = {
  suspensions: RoomSuspensionSummary[];
  totalCount: number;
  hasMore: boolean;
};

export type RoomSuspensionChoice =
  { kind: 'none' } | { kind: 'indefinite' } | { kind: 'until'; expiresAt: string };

export type RoomCommandAPI = ReturnType<typeof createRoomCommandAPI>;

const ROOM_DESCRIPTION_MAX_LENGTH = 500;

function publicRoom(room: Room | undefined): PublicRoom | null {
  if (!room) return null;
  return {
    id: room.id,
    name: room.name,
    description: room.description,
    archived: room.archived,
    groupId: room.groupId,
    universal: room.universal,
    isPrivate: room.private,
    isConversation: isConversationRoom(room),
    slowModeSeconds: room.slowModeSeconds ?? 0,
    threadSlowModeSeconds: room.threadSlowModeSeconds,
    threadingMode: normalizeRoomThreadingMode(room.kind, room.threadingMode),
    showMembershipEvents: room.showMembershipEvents,
    defaultRoom: room.defaultRoom,
    format: room.format || undefined
  };
}

function roomSuspension(ban: APIRoomSuspension): RoomSuspensionSummary {
  return {
    id: ban.id,
    roomId: ban.roomId,
    room: publicRoom(ban.room),
    userId: ban.userId,
    user: ban.user ? mapDirectoryMember(ban.user) : null,
    moderatorId: ban.moderatorId,
    moderator: ban.moderator ? mapDirectoryMember(ban.moderator) : null,
    reason: ban.reason,
    createdAt: ban.createdAt?.toDate().toISOString() ?? null,
    expiresAt: ban.expiresAt?.toDate().toISOString() ?? null
  };
}

function roomValidationError(err: unknown, input: { name?: string; description?: string | null }) {
  if (!(err instanceof ConnectError) || err.code !== Code.InvalidArgument) return err;

  if (
    input.name !== undefined &&
    roomNameCharacterCount(normalizeRoomName(input.name)) > ROOM_NAME_MAX_LENGTH
  ) {
    return new Error(`room name must be ${ROOM_NAME_MAX_LENGTH} characters or less`);
  }
  if ((input.description ?? '').length > ROOM_DESCRIPTION_MAX_LENGTH) {
    return new Error(`room description must be ${ROOM_DESCRIPTION_MAX_LENGTH} characters or less`);
  }

  return err;
}

export function createRoomCommandAPI(config: ConnectAPIConfig) {
  const rooms = createChattoClient(RoomService, config);

  return {
    /**
     * Create a channel. Private creation checks server support before sending
     * the write. Without a `groupId`, the room must be private: it is then a
     * conversation (ADR-134). Pass an empty name for a conversation.
     */
    async createRoom(input: {
      name: string;
      description?: string | null;
      /** The room group of the new room. Omit it for a conversation. */
      groupId?: string;
      universal?: boolean;
      /** Require explicit membership and add the caller as the first member. */
      private?: boolean;
      threadingMode?: RoomThreadingMode;
      format?: RoomFormat;
    }): Promise<PublicRoom | null> {
      if (!input.groupId && !input.private) {
        throw new ConnectError('A public room requires a room group.', Code.InvalidArgument);
      }
      if (!input.groupId && normalizeRoomName(input.name)) {
        throw new ConnectError('Conversations cannot have a name.', Code.InvalidArgument);
      }
      if (input.private) {
        const { version } = await getPublicServerInfo(config.baseUrl);
        const support = privateRoomCreationSupport(version);
        const supported =
          support === 'supported' ||
          (support === 'development' &&
            (await listServerFeatures(config.baseUrl)).some(
              (feature) => feature.id === 'privateRooms'
            ));
        if (!supported) {
          throw new ConnectError(
            `Private rooms require Chatto ${PRIVATE_ROOMS_MINIMUM_SERVER_VERSION} or later.`,
            Code.FailedPrecondition
          );
        }
      }

      try {
        const response = await rooms.createRoom({
          name: input.name,
          description: input.description ?? '',
          groupId: input.groupId ?? '',
          universal: input.universal ?? false,
          private: input.private ?? false,
          threadingMode: input.threadingMode,
          format: input.format
        });
        if (input.private && !response.room?.private) {
          throw new ConnectError(
            'The server did not confirm private room creation.',
            Code.FailedPrecondition
          );
        }
        return publicRoom(response.room);
      } catch (err) {
        throw roomValidationError(err, input);
      }
    },

    async updateRoom(input: {
      roomId: string;
      name?: string;
      description?: string | null;
      universal?: boolean;
      slowModeSeconds?: number;
      threadSlowModeSeconds?: number;
      threadingMode?: RoomThreadingMode;
      format?: RoomFormat;
      /** Controls join/leave rows only; membership events still arrive. */
      showMembershipEvents?: boolean;
      defaultRoom?: boolean;
    }): Promise<PublicRoom | null> {
      try {
        const response = await rooms.updateRoom({
          roomId: input.roomId,
          name: input.name,
          description: input.description === undefined ? undefined : (input.description ?? ''),
          universal: input.universal,
          slowModeSeconds: input.slowModeSeconds,
          threadSlowModeSeconds: input.threadSlowModeSeconds,
          threadingMode: input.threadingMode,
          showMembershipEvents: input.showMembershipEvents,
          defaultRoom: input.defaultRoom,
          format: input.format,
          updateMask: updateMask(input, [
            'name',
            'description',
            'universal',
            'slowModeSeconds',
            'threadSlowModeSeconds',
            'threadingMode',
            'showMembershipEvents',
            'defaultRoom',
            'format'
          ])
        });
        return publicRoom(response.room);
      } catch (err) {
        throw roomValidationError(err, input);
      }
    },

    async archiveRoom(roomId: string): Promise<PublicRoom | null> {
      const response = await rooms.archiveRoom({ roomId });
      return publicRoom(response.room);
    },

    async unarchiveRoom(roomId: string): Promise<PublicRoom | null> {
      const response = await rooms.unarchiveRoom({ roomId });
      return publicRoom(response.room);
    },

    async joinRoom(roomId: string): Promise<PublicRoom | null> {
      const response = await rooms.joinRoom({ roomId });
      return publicRoom(response.room);
    },

    async startDM(participantIds: string[]): Promise<PublicRoom | null> {
      const response = await rooms.startDM({ participantIds });
      return publicRoom(response.room);
    },

    async leaveRoom(roomId: string): Promise<boolean> {
      await rooms.leaveRoom({ roomId });
      return true;
    },

    /** Add a member immediately. Conversation members can add other people. */
    async addMember(input: {
      roomId: string;
      userId: string;
      includeHistory?: boolean;
    }): Promise<DirectoryMember | null> {
      const response = await rooms.addMember(input);
      return response.member ? mapDirectoryMember(response.member) : null;
    },

    /** Remove a member without a suspension. Human conversation members can remove each other. */
    async removeMember(input: { roomId: string; userId: string }): Promise<boolean> {
      const response = await rooms.removeMember(input);
      return response.removed;
    },

    async listSuspensions(
      input: { roomId?: string; limit?: number; offset?: number } = {},
      options: { signal?: AbortSignal } = {}
    ): Promise<RoomSuspensionList> {
      const response = await rooms.listSuspensions(
        {
          roomId: input.roomId ?? '',
          page: { limit: input.limit ?? 100, offset: input.offset ?? 0 }
        },
        { signal: options.signal }
      );
      return {
        suspensions: response.suspensions.map(roomSuspension),
        totalCount: Number(response.page?.totalCount ?? 0),
        hasMore: response.page?.hasMore ?? false
      };
    },

    async joinGroup(groupId: string): Promise<string[]> {
      const response = await rooms.joinRoomGroup({ groupId });
      return response.joinedRoomIds;
    },

    async refreshTypingIndicator(
      roomId: string,
      threadRootEventId?: string | null
    ): Promise<boolean> {
      await rooms.refreshTypingIndicator({
        roomId,
        threadRootEventId: threadRootEventId ?? ''
      });
      return true;
    },

    async removeUser(input: {
      roomId: string;
      userId: string;
      reason: string;
      suspension: RoomSuspensionChoice;
    }): Promise<boolean> {
      await rooms.removeUser({
        roomId: input.roomId,
        userId: input.userId,
        reason: input.reason,
        suspension:
          input.suspension.kind === 'none'
            ? { case: undefined }
            : input.suspension.kind === 'indefinite'
              ? { case: 'suspendIndefinitely', value: true }
              : {
                  case: 'suspensionExpiresAt',
                  value: Timestamp.fromDate(new Date(input.suspension.expiresAt))
                }
      });
      return true;
    },

    async liftSuspension(input: {
      roomId: string;
      userId: string;
      reason: string;
    }): Promise<boolean> {
      await rooms.liftSuspension(input);
      return true;
    }
  };
}
