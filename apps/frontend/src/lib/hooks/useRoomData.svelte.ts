import type { DirectoryMember } from '@chatto/client/api/memberDirectory';
import { mapDirectoryRoomDetails, RoomKind } from '@chatto/client/api/roomDirectory';
import { RoomThreadingMode } from '@chatto/client/util/roomThreading';
import { roomKindOrChannel } from '@chatto/client/api/enumDefaults';
import { useServerScope } from '$lib/state/servers/scope.svelte';

export type RoomData = {
  room: {
    id: string;
    name: string;
    type: RoomKind;
    description?: string | null;
    /** Creation provenance, when reported by the server. */
    createdAt?: string | null;
    isUniversal: boolean;
    /** True when access requires explicit membership. */
    isPrivate?: boolean;
    /** This private room is outside all room groups, regardless of membership. */
    isConversation?: boolean;
    /** Channel room format reported by the server. */
    format?: import('@chatto/client/api/rooms').RoomFormat;
    slowModeSeconds: number;
    threadSlowModeSeconds?: number;
    threadingMode: RoomThreadingMode;
    archived?: boolean;
  };
  spaceName: string | null;
  canReadMessages: boolean | null;
  hasLimitedMessageAccess: boolean;
  canPostMessage: boolean;
  canPostInThread: boolean;
  canAttach: boolean;
  canReact: boolean;
  canManageOthersMessage: boolean;
  canEchoMessage: boolean;
  canPinMessages: boolean;
  canManageNotice?: boolean;
  canInvite?: boolean;
  canShareHistory?: boolean;
  canManageRoom: boolean;
  canBanRoomMembers: boolean;
  /** Active conversation membership permits simple removal without moderation. */
  isConversationMember?: boolean;
  slowModeNextPostAt: string | null;
};

export type DMData = {
  /** Stable member IDs from the room projection, including unresolved users. */
  participantIds: string[];
  /** Resolved participants, with a deleted placeholder for each deleted account. */
  participants: Array<{
    id: string;
    login: string;
    displayName: string;
    isBot?: boolean;
    deleted?: boolean;
    avatarUrl?: string | null;
    presenceStatus: DirectoryMember['presenceStatus'];
  }>;
  currentUserId: string | null;
};

/**
 * Select room metadata and complete membership from the retained server
 * projection. Room switches are synchronous once the server has hydrated.
 *
 * `undefined` means the server projection is genuinely cold, `null` means a
 * ready projection contains no visible room, and an object is renderable data.
 */
export function useRoomData(getProps: () => { roomId: string }) {
  const serverScope = useServerScope();
  const store = serverScope.store;

  const roomData = $derived.by<RoomData | null | undefined>(() => {
    const currentStore = store;
    if (!currentStore.realtimeSync.hasDisplayableView) return undefined;
    const projectedRoom = currentStore.projection.rooms.get(getProps().roomId);
    const room = mapDirectoryRoomDetails(projectedRoom);
    // A stale projection can render known rooms immediately, but absence is
    // not authoritative until the activation catch-up reaches caught_up.
    if (!room) return currentStore.realtimeSync.phase === 'ready' ? null : undefined;
    return {
      room: {
        id: room.id,
        name: room.name,
        description: room.description ?? undefined,
        createdAt: room.createdAt,
        type: roomKindOrChannel(room.kind ?? RoomKind.CHANNEL),
        isUniversal: room.isUniversal,
        isPrivate: room.isPrivate,
        isConversation: room.isConversation,
        format: room.format,
        slowModeSeconds: room.slowModeSeconds,
        threadSlowModeSeconds: room.threadSlowModeSeconds,
        threadingMode: room.threadingMode,
        archived: room.archived
      },
      spaceName: currentStore.serverInfo.name ?? null,
      canReadMessages: room.canReadMessages,
      hasLimitedMessageAccess: room.hasLimitedMessageAccess,
      canPostMessage: room.canPostMessage,
      canPostInThread: room.canPostInThread,
      canAttach: room.canAttach,
      canReact: room.canReact,
      canManageOthersMessage: room.canManageOthersMessage,
      canEchoMessage: room.canEchoMessage,
      canPinMessages: room.canPinMessages,
      canManageNotice: room.canManageNotice,
      canInvite: room.canInvite,
      canShareHistory: room.canShareHistory,
      canManageRoom: room.canManageRoom,
      canBanRoomMembers: room.canBanRoomMembers,
      isConversationMember: room.isConversation && room.isMember && !room.archived,
      slowModeNextPostAt: room.slowModeNextPostAt
    };
  });

  const isDM = $derived(roomData?.room.type === RoomKind.DM);
  const dmData = $derived.by<DMData | null>(() => {
    const currentStore = store;
    if (!isDM || !currentStore.realtimeSync.hasDisplayableView) return null;
    const projectedRoom = currentStore.projection.rooms.get(getProps().roomId);
    return {
      participantIds: projectedRoom?.memberUserIds ?? [],
      participants: currentStore.projectedMembersForRoom(getProps().roomId),
      currentUserId: currentStore.viewerId
    };
  });

  return {
    get roomData() {
      return roomData;
    },
    get dmData() {
      return dmData;
    },
    get isDM() {
      return isDM;
    },
    get isRoomLoading() {
      return roomData === undefined;
    }
  };
}
