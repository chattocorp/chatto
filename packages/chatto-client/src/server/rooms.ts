import { ProjectionDemand } from './demand.js';
import { computed } from '../reactivity/index.js';
import { RoomKind } from '../api/roomDirectory.js';
import type { RoomFormat } from '../api/rooms.js';
import { roomKindOrChannel } from '../api/enumDefaults.js';
import { mapDirectoryRoom, mapRoomGroup } from '../api/roomDirectory.js';
import {
  buildDirectMessagePresentation,
  deletedDirectMessageParticipant,
  participantName,
  type DirectMessageLabels,
  type UserAvatarUserView
} from '../timeline/users.js';
import type { ServerProjectionStore } from './projection.js';

type ProjectionReadiness = {
  hasUsableProjection: boolean;
  isRecoveringSnapshot?: boolean;
};

/** A room of the projection with the viewer's membership and permissions. */
export type RoomListItem = {
  /** Pending invitation; membership and content permissions remain independent. */
  viewerInvitation?: import('../api/roomDirectory.js').ViewerRoomInvitation;
  /** Whether this member can invite human accounts. */
  viewerCanInvite?: boolean;
  /** Whether the viewer can share all earlier conversations in a private room. */
  viewerCanShareHistory?: boolean;
  id: string;
  name: string;
  description?: string | null;
  type: RoomKind;
  isUniversal: boolean;
  /** True when access requires explicit membership. */
  isPrivate?: boolean;
  /**
   * True for a conversation: a private channel room without a room group
   * (ADR-134). Clients list conversations with the DMs.
   */
  isConversation?: boolean;
  /** Channel room format reported by the server. */
  format?: RoomFormat;
  /** Displayed membership. The connection verifies the session before allowing commands. */
  viewerIsMember: boolean | null;
  viewerCanReadMessages?: boolean | null;
  viewerCanJoinRoom: boolean;
  /** Whether current authority permits joining again without an invitation. */
  viewerCanRejoin?: boolean;
  viewerCanManageRoom: boolean;
  /** True only for a current local role assignment grant. */
  viewerCanAssignRoles?: boolean;
  /** For a direct message: whether it has messages. Null for other rooms. */
  hasMessageHistory?: boolean | null;
  /** When the room was created, as an ISO 8601 timestamp; null when unknown. */
  createdAt?: string | null;
  /** Latest readable DM or conversation post, including replies. Null when unavailable. */
  lastMessageAt?: string | null;
  /** Latest readable DM or conversation root post. Null when unavailable. */
  lastRootMessageAt?: string | null;
  /** Active members when the viewer belongs to the room or can join it directly, except Universal rooms. */
  memberCount?: number;
  /**
   * Members that the room label names: the participants of a DM, with a
   * deleted placeholder for each deleted account, or the active members of a
   * private room without a name. Empty for other rooms.
   */
  members: UserAvatarUserView[];
};

/** Localized labels for rooms without a name of their own. */
export type RoomLabels = DirectMessageLabels & {
  /** Names a private room without a name whose members are not known, for example "Group conversation". */
  unnamedRoom: string;
  /** Formats a short list of names and the number of other members, excluding the viewer. */
  membersAndOthers?: (names: string, count: number) => string;
};

/**
 * Returns the text that names a room for the viewer.
 *
 * A room with a name shows its name. A DM and a private room without a name
 * show the names of their members, as in a DM. A private room leaves out
 * members whose accounts were deleted. Above ten members, the server sends
 * a sample. Show two names and count the remaining people other than the viewer.
 * When no members are known, for example for an invitee, a DM shows nothing
 * and other rooms show `labels.unnamedRoom`.
 * `labels` is read only when the room has no name, so callers can pass a
 * function that builds the labels on demand.
 */
export function roomDisplayName(...args: Parameters<typeof roomDisplayNameParts>): string {
  return roomDisplayNameParts(...args).label;
}

/** Also return the names in a counted label so a narrow view can truncate just those names. */
export function roomDisplayNameParts(
  room: Pick<RoomListItem, 'name' | 'type' | 'members' | 'memberCount'>,
  currentUserId: string | null | undefined,
  labels: RoomLabels | (() => RoomLabels),
  getDisplayName?: (userId: string, fallback: string) => string
): { label: string; memberNames?: { id: string; name: string }[]; suffix?: string } {
  const isDM = room.type === RoomKind.DM;
  if (!isDM && room.name) return { label: room.name };
  const resolved = typeof labels === 'function' ? labels() : labels;
  const members = isDM ? room.members : room.members.filter((member) => !member.deleted);
  if (
    !isDM &&
    currentUserId &&
    room.memberCount != null &&
    room.memberCount > 10 &&
    resolved.membersAndOthers
  ) {
    const shown = members.filter((member) => member.id !== currentUserId).slice(0, 2);
    if (!shown.length) return { label: resolved.unnamedRoom };
    const memberNames = shown.map((person) => ({
      id: person.id,
      name: participantName(person, resolved, getDisplayName)
    }));
    const names = memberNames.map((member) => member.name).join(', ');
    // The viewer counts towards the total even when absent from the sample.
    const label = resolved.membersAndOthers(names, room.memberCount - 1 - shown.length);
    return label.startsWith(names)
      ? { label, memberNames, suffix: label.slice(names.length) }
      : { label };
  }
  if (members.length > 0) {
    const { label } = buildDirectMessagePresentation(
      members,
      currentUserId,
      resolved,
      getDisplayName
    );
    return { label };
  }
  return { label: isDM ? '' : resolved.unnamedRoom };
}

/** A room group of the projection, with the viewer's permissions in it. */
export type RoomListGroup = {
  id: string;
  name: string;
  viewerCanCreateRoom?: boolean;
  viewerCanManageGroup: boolean;
  /** True only for a current local role assignment grant. */
  viewerCanAssignRoles?: boolean;
  roomIds: string[];
  items?: RoomListGroupItem[];
};

export type SidebarLinkListItem = {
  id: string;
  label: string;
  url: string;
};

export type RoomListGroupItem =
  | {
      id: string;
      type: 'room';
      roomId: string;
    }
  | {
      id: string;
      type: 'link';
      link: SidebarLinkListItem;
    };

/**
 * Resolves one DM participant for presentation. Deleted accounts stay DM
 * participants and resolve to a deleted placeholder; unresolved profiles are
 * omitted until they load.
 */
export function directMessageParticipant(
  projection: ServerProjectionStore,
  userId: string
): UserAvatarUserView[] {
  const view = projection.users.view(userId);
  if (view) return [view];
  return projection.users.isDeleted(userId) ? [deletedDirectMessageParticipant(userId)] : [];
}

/**
 * The rooms and room groups of the retained projection, as plain values.
 *
 * The view owns no state: its getters translate the current protobuf
 * projection. It is empty until the projection is readable.
 */
export class RoomListView {
  get #readable(): boolean {
    return (
      this.readiness.hasUsableProjection ||
      (this.readiness.isRecoveringSnapshot === true &&
        (this.projection.viewer !== null || this.projection.rooms.size > 0))
    );
  }

  readonly #roomsComputed = computed((): RoomListItem[] => {
    if (!this.#readable || !this.demand.ready) return [];
    const live = [...this.projection.rooms.values()].flatMap((entry) => {
      const room = entry.room ? mapDirectoryRoom(entry) : null;
      if (!room || room.archived) return [];
      const members = entry.memberUserIds.flatMap((userId) =>
        directMessageParticipant(this.projection, userId)
      );
      return [
        {
          id: room.id,
          name: room.name,
          description: room.description,
          type: roomKindOrChannel(room.kind),
          isUniversal: room.isUniversal,
          isPrivate: room.isPrivate,
          isConversation: room.isConversation,
          format: room.format,
          viewerIsMember: room.isMember,
          viewerCanReadMessages: room.canReadMessages,
          viewerCanJoinRoom: room.canJoinRoom,
          viewerCanRejoin: room.canRejoin,
          viewerInvitation: room.invitation,
          viewerCanInvite: room.canInvite,
          viewerCanShareHistory: room.canShareHistory,
          viewerCanManageRoom: room.canManageRoom,
          viewerCanAssignRoles: room.canAssignRoles,
          hasMessageHistory: room.kind === RoomKind.DM ? (entry.hasMessageHistory ?? null) : null,
          createdAt: room.createdAt,
          lastMessageAt: room.lastMessageAt,
          lastRootMessageAt: room.lastRootMessageAt,
          memberCount: room.memberCount,
          members
        }
      ];
    });
    return live;
  });
  get #rooms() {
    return this.#roomsComputed.get();
  }

  readonly #roomGroupsComputed = computed((): RoomListGroup[] => {
    if (!this.#readable || !this.demand.ready) return [];
    return this.projection.roomGroups.map((group) => {
      const mapped = mapRoomGroup(group);
      return {
        id: mapped.id,
        name: mapped.name,
        viewerCanCreateRoom: mapped.canCreateRoom,
        viewerCanManageGroup: mapped.canManageGroup,
        viewerCanAssignRoles: mapped.canAssignRoles,
        roomIds: mapped.roomIds,
        items: mapped.items.map((item) =>
          item.type === 'room'
            ? { id: item.id, type: 'room' as const, roomId: item.roomId }
            : { id: item.id, type: 'link' as const, link: item.link }
        )
      };
    });
  });
  get #roomGroups() {
    return this.#roomGroupsComputed.get();
  }

  readonly #memberRoomIdsComputed = computed(
    () => new Set(this.#rooms.filter((room) => room.viewerIsMember).map((room) => room.id))
  );
  get #memberRoomIds() {
    return this.#memberRoomIdsComputed.get();
  }

  constructor(
    private readonly projection: ServerProjectionStore,
    private readonly readiness: ProjectionReadiness,
    private readonly demand = new ProjectionDemand([])
  ) {}

  /** Keep rooms and groups current until release. A no-op with createClient(). */
  retain() {
    return this.demand.retain();
  }
  /** Most recent directory read failure, or null. */
  get error() {
    return this.demand.error;
  }
  /** Whether both rooms and groups are readable. */
  get hasLoaded() {
    return this.demand.ready && this.#readable;
  }

  /** Rooms that are not archived. Reactive. */
  get rooms(): RoomListItem[] {
    return this.#rooms;
  }

  /** Room groups in their configured order. Reactive. */
  get roomGroups(): RoomListGroup[] {
    return this.#roomGroups;
  }

  /** The viewer of the projection, or null until it is readable. Reactive. */
  get viewerId(): string | null {
    if (!this.#readable) return null;
    return this.projection.viewer?.user?.profile?.id ?? null;
  }

  /** Whether the projection is not readable yet. Reactive. */
  get isLoading(): boolean {
    return this.demand.ready ? !this.#readable : this.demand.loading;
  }

  /** Whether the viewer is a member of the room. Reactive. */
  isMember(roomId: string): boolean {
    return this.#memberRoomIds.has(roomId);
  }
}
