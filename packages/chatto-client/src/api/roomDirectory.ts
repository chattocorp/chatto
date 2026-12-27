import { listAllDirectoryRooms } from './roomPages.js';
import { Code, ConnectError, createChattoClient, type ConnectAPIConfig } from './connect.js';
import { RoomDirectoryService } from '@chatto/api-types/api/v1/room_directory_connect';
import type {
  RoomGroup,
  RoomGroupItem,
  RoomGroupViewerState,
  RoomViewerState,
  RoomWithViewerState
} from '@chatto/api-types/api/v1/room_directory_pb';
import { RoomArchiveFilter, RoomDirectoryScope } from '@chatto/api-types/api/v1/room_directory_pb';
import { RoomKind } from '@chatto/api-types/api/v1/rooms_pb';
import { normalizeRoomThreadingMode, type RoomThreadingMode } from '../util/roomThreading.js';
import type { Room, RoomFormat } from '@chatto/api-types/api/v1/rooms_pb';

/** A pending invitation omits the sender's history choice and grants no room-content access. */
export type ViewerRoomInvitation = {
  id: string;
  senderId: string;
  expiresAt: Date;
  viewerCanAccept: boolean;
};

export type DirectoryRoomSummary = {
  /** Explicit notice-management grant for a current member of an active channel. */
  canManageNotice?: boolean;
  invitation?: ViewerRoomInvitation;
  canInvite?: boolean;
  /** Whether the viewer has durable authority to share the complete private-room history. */
  canShareHistory?: boolean;
  /** Owning group, including for archived channels outside the active layout. */
  groupId?: string;
  id: string;
  name: string;
  description: string | null;
  /** Original room creation time; absent on older servers. */
  createdAt?: string | null;
  kind: RoomKind;
  archived: boolean;
  isUniversal: boolean;
  /** Active members. Absent for Universal rooms, viewers without access, and older servers. */
  memberCount?: number;
  /** Member-only label data. All DM participants or up to ten active members of an unnamed private room. */
  memberUserIds?: readonly string[];
  /** True when access requires explicit membership. */
  isPrivate?: boolean;
  /** True for a private channel room without a room group (ADR-134). */
  isConversation: boolean;
  slowModeSeconds: number;
  /** Undefined for the legacy shared cooldown; zero disables thread cooldowns. */
  threadSlowModeSeconds?: number;
  threadingMode: RoomThreadingMode;
  /** Absent on older servers; clients then show join/leave activity. */
  showMembershipEvents?: boolean;
  /** New people join automatically. Absent on older servers. */
  defaultRoom?: boolean;
  /** Channel room format. Absent when the server does not report it. */
  format?: RoomFormat;
  slowModeNextPostAt: string | null;
  isMember: boolean;
  hasUnread: boolean;
  /** Latest readable DM or conversation post, including replies. Null when unavailable. */
  lastMessageAt?: string | null;
  /** Latest readable DM or conversation root post. Null when unavailable. */
  lastRootMessageAt?: string | null;
  canReadMessages: boolean | null;
  canJoinRoom: boolean;
  /** Joining authority without an invitation, including current members; absent on older servers. */
  canRejoin?: boolean;
  canManageRoom: boolean;
  /** Exact local role authority. Missing on older servers. */
  canAssignRoles?: boolean;
};

export type DirectoryRoomDetails = DirectoryRoomSummary & {
  /** True only when the server explicitly grants interaction-only message access. */
  hasLimitedMessageAccess: boolean;
  canPostMessage: boolean;
  canPostInThread: boolean;
  canAttach: boolean;
  canReact: boolean;
  canEchoMessage: boolean;
  /** Server-authorized pin mutations; pinning also requires access to the message. */
  canPinMessages: boolean;
  canManageOthersMessage: boolean;
  canBanRoomMembers: boolean;
};

export type DirectorySidebarLink = {
  id: string;
  label: string;
  url: string;
};

export type DirectoryRoomGroupItem =
  | {
      id: string;
      type: 'room';
      roomId: string;
      room: DirectoryRoomSummary;
    }
  | {
      id: string;
      type: 'link';
      link: DirectorySidebarLink;
    };

export type DirectoryRoomGroup = {
  id: string;
  name: string;
  canCreateRoom: boolean;
  canManageGroup: boolean;
  /** Exact local role authority. Missing on older servers. */
  canAssignRoles?: boolean;
  roomIds: string[];
  items: DirectoryRoomGroupItem[];
};

export { RoomArchiveFilter, RoomDirectoryScope };
export { RoomKind };

const RoomPermission = {
  Attach: 'message.attach',
  BanMember: 'room.remove-member',
  CreateRoom: 'room.create',
  EchoMessage: 'message.echo',
  PinMessages: 'message.pin',
  JoinRoom: 'room.join',
  ManageMessage: 'message.manage',
  ManageRoom: 'room.manage',
  ReadInteractions: 'message.read-interactions',
  ReadMessages: 'message.read',
  PostInThread: 'message.post-in-thread',
  PostMessage: 'message.post',
  React: 'message.react'
} as const;

export function createRoomDirectoryAPI(config: ConnectAPIConfig) {
  const directory = createChattoClient(RoomDirectoryService, config);

  return {
    async listRooms(
      scope: RoomDirectoryScope,
      options: { archiveFilter?: RoomArchiveFilter; signal?: AbortSignal } = {}
    ): Promise<DirectoryRoomSummary[]> {
      const rooms = await listAllDirectoryRooms((page) =>
        directory.listRooms(
          { scope, page, archiveFilter: options.archiveFilter },
          { signal: options.signal }
        )
      );
      return rooms.flatMap((entry) => mapDirectoryRoom(entry) ?? []);
    },

    async getRoom(roomId: string): Promise<DirectoryRoomDetails | null> {
      try {
        const response = await directory.getRoom({ roomId });
        return mapDirectoryRoomDetails(response.room);
      } catch (err) {
        if (err instanceof ConnectError && err.code === Code.NotFound) {
          return null;
        }
        throw err;
      }
    },

    async batchGetRooms(
      roomIds: string[],
      options: { signal?: AbortSignal } = {}
    ): Promise<DirectoryRoomDetails[]> {
      const response = await directory.batchGetRooms({ roomIds }, { signal: options.signal });
      return response.rooms.flatMap((entry) => {
        const mapped = mapDirectoryRoomDetails(entry);
        return mapped ? [mapped] : [];
      });
    },

    async listRoomGroups(): Promise<DirectoryRoomGroup[]> {
      const response = await directory.listRoomGroups({});
      return response.groups.map(mapRoomGroup);
    },

    async getRoomGroup(groupId: string): Promise<DirectoryRoomGroup | null> {
      try {
        const response = await directory.getRoomGroup({ groupId });
        return response.group ? mapRoomGroup(response.group) : null;
      } catch (err) {
        if (err instanceof ConnectError && err.code === Code.NotFound) {
          return null;
        }
        throw err;
      }
    },

    async batchGetRoomGroups(groupIds: string[]): Promise<DirectoryRoomGroup[]> {
      const response = await directory.batchGetRoomGroups({ groupIds });
      return response.groups.map(mapRoomGroup);
    }
  };
}

export type RoomDirectoryAPI = ReturnType<typeof createRoomDirectoryAPI>;

export function mapDirectoryRoomDetails(
  entry: RoomWithViewerState | undefined
): DirectoryRoomDetails | null {
  if (!entry) return null;

  const summary = mapDirectoryRoom(entry);
  if (!summary) return null;

  return {
    ...summary,
    hasLimitedMessageAccess:
      roomPermissionDecision(entry.viewerState, RoomPermission.ReadMessages) === false &&
      (hasRoomPermission(entry.viewerState, RoomPermission.ReadInteractions) ||
        !!entry.viewerState?.canReadAssignedThreads),
    canPostMessage: hasRoomPermission(entry.viewerState, RoomPermission.PostMessage),
    canPostInThread: hasRoomPermission(entry.viewerState, RoomPermission.PostInThread),
    canAttach: hasRoomPermission(entry.viewerState, RoomPermission.Attach),
    canReact: hasRoomPermission(entry.viewerState, RoomPermission.React),
    canEchoMessage: hasRoomPermission(entry.viewerState, RoomPermission.EchoMessage),
    canPinMessages: hasRoomPermission(entry.viewerState, RoomPermission.PinMessages),
    canManageOthersMessage: hasRoomPermission(entry.viewerState, RoomPermission.ManageMessage),
    canManageRoom: hasRoomPermission(entry.viewerState, RoomPermission.ManageRoom),
    canBanRoomMembers: hasRoomPermission(entry.viewerState, RoomPermission.BanMember)
  };
}

/** Conversations are private channels without a group. DMs also have no group. */
export function isConversationRoom(room: Room): boolean {
  return room.kind === RoomKind.CHANNEL && room.private && !room.groupId;
}

/** Only members with broad access can advance sidebar activity from a post
 * alone. For related threads the server resolves the latest readable times. */
export function roomActivityAccess(entry: RoomWithViewerState): 'broad' | 'interactions' | null {
  const { room, viewerState } = entry;
  if (!viewerState?.isMember || !room || (room.kind !== RoomKind.DM && !isConversationRoom(room))) {
    return null;
  }
  if (hasRoomPermission(viewerState, RoomPermission.ReadMessages)) return 'broad';
  return hasRoomPermission(viewerState, RoomPermission.ReadInteractions) ? 'interactions' : null;
}

export function mapDirectoryRoom(entry: RoomWithViewerState): DirectoryRoomSummary | null {
  if (!entry.room) return null;
  return {
    invitation: entry.viewerState?.invitation?.expiresAt
      ? {
          id: entry.viewerState.invitation.id,
          senderId: entry.viewerState.invitation.senderId,
          expiresAt: entry.viewerState.invitation.expiresAt.toDate(),
          viewerCanAccept: entry.viewerState.invitation.canAccept
        }
      : undefined,
    canInvite:
      entry.viewerState?.permissions.some((p) => p.permission === 'room.invite' && p.granted) ??
      false,
    canShareHistory: entry.viewerState?.canShareHistory ?? false,
    canManageNotice: hasRoomPermission(entry.viewerState, 'room.manage-notice'),
    id: entry.room.id,
    groupId: entry.room.groupId || undefined,
    name: entry.room.name,
    description: entry.room.description || null,
    createdAt: entry.room.createdAt?.toDate().toISOString() ?? null,
    kind: entry.room.kind,
    archived: entry.room.archived,
    isUniversal: entry.room.universal,
    memberCount: entry.memberCount,
    memberUserIds: entry.memberUserIds?.length ? entry.memberUserIds.slice() : undefined,
    isPrivate: entry.room.private,
    isConversation: isConversationRoom(entry.room),
    slowModeSeconds: entry.room.slowModeSeconds ?? 0,
    threadSlowModeSeconds: entry.room.threadSlowModeSeconds,
    threadingMode: normalizeRoomThreadingMode(entry.room.kind, entry.room.threadingMode),
    showMembershipEvents: entry.room.showMembershipEvents,
    defaultRoom: entry.room.defaultRoom,
    format: entry.room.format || undefined,
    slowModeNextPostAt: entry.viewerState?.slowModeNextPostAt?.toDate().toISOString() ?? null,
    isMember: entry.viewerState?.isMember ?? false,
    hasUnread: entry.viewerState?.hasUnread ?? false,
    lastMessageAt: entry.lastMessageAt?.toDate().toISOString() ?? null,
    lastRootMessageAt: entry.lastRootMessageAt?.toDate().toISOString() ?? null,
    canReadMessages:
      entry.viewerState?.canReadAssignedThreads ||
      anyRoomPermissionDecision(entry.viewerState, [
        RoomPermission.ReadMessages,
        RoomPermission.ReadInteractions
      ]),
    canJoinRoom: hasRoomPermission(entry.viewerState, RoomPermission.JoinRoom),
    canRejoin: entry.viewerState?.canRejoin,
    canManageRoom: hasRoomPermission(entry.viewerState, RoomPermission.ManageRoom),
    canAssignRoles:
      entry.room.kind === RoomKind.CHANNEL && entry.room.groupId
        ? (roomPermissionDecision(entry.viewerState, 'role.assign') ?? undefined)
        : undefined
  };
}

export function mapRoomGroup(group: RoomGroup): DirectoryRoomGroup {
  return {
    id: group.id,
    name: group.name,
    canCreateRoom: hasRoomGroupPermission(group.viewerState, RoomPermission.CreateRoom),
    canAssignRoles: group.viewerState?.permissions.find(
      (grant) => grant.permission === 'role.assign'
    )?.granted,
    canManageGroup: hasRoomGroupPermission(group.viewerState, RoomPermission.ManageRoom),
    roomIds: uniqueRoomIds(group.items),
    items: sidebarItemsFromAPI(group)
  };
}

function hasRoomPermission(state: RoomViewerState | undefined, permission: string): boolean {
  return roomPermissionDecision(state, permission) ?? false;
}

function roomPermissionDecision(
  state: RoomViewerState | undefined,
  permission: string
): boolean | null {
  const grant = state?.permissions.find((candidate) => candidate.permission === permission);
  return grant ? grant.granted : null;
}

function anyRoomPermissionDecision(
  state: RoomViewerState | undefined,
  permissions: readonly string[]
): boolean | null {
  const decisions = permissions.map((permission) => roomPermissionDecision(state, permission));
  if (decisions.some((decision) => decision === true)) return true;
  if (decisions.some((decision) => decision === false)) return false;
  return null;
}

function hasRoomGroupPermission(
  state: RoomGroupViewerState | undefined,
  permission: string
): boolean {
  return (
    state?.permissions.some((grant) => grant.permission === permission && grant.granted) ?? false
  );
}

function uniqueRoomIds(items: readonly RoomGroupItem[]): string[] {
  const seen: Record<string, true> = Object.create(null);
  return items.flatMap((item) => {
    if (item.item.case !== 'room') return [];
    const id = item.item.value.room?.id;
    if (!id || seen[id]) return [];
    seen[id] = true;
    return [id];
  });
}

function sidebarItemsFromAPI(group: RoomGroup): DirectoryRoomGroupItem[] {
  return group.items.flatMap((item) => mapRoomGroupItem(item) ?? []);
}

function mapRoomGroupItem(item: RoomGroupItem): DirectoryRoomGroupItem | null {
  if (item.item.case === 'room') {
    const roomId = item.item.value.room?.id;
    const room = mapDirectoryRoom(item.item.value);
    return roomId && room ? { id: `room:${roomId}`, type: 'room', roomId, room } : null;
  }
  if (item.item.case === 'sidebarLink') {
    return {
      id: `link:${item.item.value.id}`,
      type: 'link',
      link: {
        id: item.item.value.id,
        label: item.item.value.label,
        url: item.item.value.url
      }
    };
  }
  return null;
}
