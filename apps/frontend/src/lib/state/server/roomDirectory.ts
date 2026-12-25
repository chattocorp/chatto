import { ReactiveMap, ReactiveSet } from '@chatto/client/reactivity';
import { RoomKind } from '@chatto/client/api/roomDirectory';
import type { MemberDirectoryAPI } from '@chatto/client/api/memberDirectory';
import type { RoomCommandAPI } from '@chatto/client/api/rooms';
import type { UserAvatarUserView } from '@chatto/client/timeline/users';
import type { RoomsListGroup, RoomsListItem } from './navigation';

export type DirectoryVisit = {
  text: string;
  filter: 'all' | 'joined' | 'not_joined';
  heldIds: string[];
  top: number;
  roomId?: string;
};

/** Only the random key goes in the router snapshot. Search text stays in memory. */
export class DirectoryVisits {
  #entries = new Map<string, DirectoryVisit>();
  save(visit: DirectoryVisit, id: string = crypto.randomUUID()) {
    // Keep insertion order in sync with the most recent save of each visit.
    this.#entries.delete(id);
    this.#entries.set(id, visit);
    if (this.#entries.size > 20) this.#entries.delete(this.#entries.keys().next().value!);
    return id;
  }
  get(id: string) {
    return this.#entries.get(id);
  }
  clear() {
    this.#entries.clear();
  }
}

export type DirectoryRoom = {
  id: string;
  name: string;
  description?: string | null;
  memberCount?: number;
  archived: boolean;
  isUniversal: boolean;
  /** True when access requires explicit membership. */
  isPrivate?: boolean;
  isConversation?: boolean;
  /** Whether the displayed name lists participants. */
  usesMemberNames?: boolean;
  /** Default channel experience used to render the room icon. */
  format?: RoomsListItem['format'];
  viewerCanJoinRoom: boolean;
  /** Whether the viewer can join again after leaving; undefined when unknown. */
  viewerCanRejoin?: boolean;
  /** Pending invitation from the canonical room projection; cleared when handled or expired. */
  viewerInvitation?: RoomsListItem['viewerInvitation'];
  /** When the room was created, as an ISO 8601 timestamp; null when unknown. */
  createdAt?: string | null;
};

export type DirectoryRoomJoinPreview = {
  memberCount: number;
  sampleMembers: UserAvatarUserView[];
};

export type JoinResult = { ok: true; room?: DirectoryRoom } | { ok: false; error: Error };
export type LeaveResult = { ok: true; room?: DirectoryRoom } | { ok: false; error: Error };
export type JoinGroupResult = { ok: true; joinedRoomIds: string[] } | { ok: false; error: Error };

export type RoomDirectoryNavigation = {
  rooms: RoomsListItem[];
  roomGroups: RoomsListGroup[];
  isInitialLoading: boolean;
  isRoomMember(roomId: string): boolean;
};

/**
 * Command state for room membership changes.
 *
 * Directory rows and authoritative membership come directly from the
 * projection-backed navigation view. This store owns only in-flight and
 * just-completed optimistic state plus the explicit join-preview query.
 */
export class RoomDirectoryStore {
  joiningIds = new ReactiveSet<string>();
  leavingIds = new ReactiveSet<string>();
  justJoinedIds = new ReactiveSet<string>();
  justLeftIds = new ReactiveSet<string>();
  joiningGroupIds = new ReactiveSet<string>();

  #generation = 0;
  #commandToken = 0;
  #membershipRevisions = new ReactiveMap<string, number>();
  #joiningTokens = new ReactiveMap<string, number>();
  #leavingTokens = new ReactiveMap<string, number>();
  #joiningGroupTokens = new ReactiveMap<string, number>();

  constructor(
    private readonly navigation: RoomDirectoryNavigation,
    private readonly memberDirectoryAPI: Pick<MemberDirectoryAPI, 'listRoomMembers'>,
    private readonly roomAPI: Pick<RoomCommandAPI, 'joinRoom' | 'leaveRoom' | 'joinGroup'>,
    /** Returns the label of a room for the viewer. */
    private readonly nameOf: (room: RoomsListItem) => string = (room) => room.name
  ) {}

  get allRooms(): DirectoryRoom[] {
    return this.navigation.rooms
      .filter((room) => room.type === RoomKind.CHANNEL)
      .map((room) => ({
        id: room.id,
        name: this.nameOf(room),
        usesMemberNames:
          !!room.isConversation && !room.name && room.members.some((member) => !member.deleted),
        description: room.description,
        archived: false,
        memberCount: room.memberCount,
        isUniversal: room.isUniversal,
        isPrivate: room.isPrivate,
        isConversation: room.isConversation,
        format: room.format,
        // A projected member has canJoinRoom=false. Bridge a confirmed leave
        // until its membership update arrives using the server's rejoin decision.
        viewerCanJoinRoom:
          room.viewerCanJoinRoom ||
          (room.viewerCanRejoin === true && this.justLeftIds.has(room.id)),
        viewerCanRejoin: room.viewerCanRejoin,
        viewerInvitation: room.viewerInvitation,
        createdAt: room.createdAt
      }));
  }

  get isLoading(): boolean {
    return this.navigation.isInitialLoading;
  }

  get roomGroups() {
    return this.navigation.roomGroups;
  }

  async loadJoinPreview(roomId: string): Promise<DirectoryRoomJoinPreview | null> {
    try {
      const page = await this.memberDirectoryAPI.listRoomMembers(roomId, '', 5, 0);
      return {
        memberCount: page.totalCount,
        sampleMembers: page.members
      };
    } catch {
      return null;
    }
  }

  isJoined(roomId: string): boolean {
    if (this.justLeftIds.has(roomId)) return false;
    if (this.justJoinedIds.has(roomId)) return true;
    return this.navigation.isRoomMember(roomId);
  }

  async joinRoom(roomId: string): Promise<JoinResult> {
    const generation = this.#generation;
    const membershipRevision = this.membershipRevision(roomId);
    const commandToken = ++this.#commandToken;
    this.#joiningTokens.set(roomId, commandToken);
    this.joiningIds.add(roomId);
    try {
      await this.roomAPI.joinRoom(roomId);
      if (
        generation === this.#generation &&
        membershipRevision === this.membershipRevision(roomId)
      ) {
        this.justJoinedIds.add(roomId);
        this.justLeftIds.delete(roomId);
      }
      return { ok: true, room: this.allRooms.find((room) => room.id === roomId) };
    } catch (error) {
      return { ok: false, error: error instanceof Error ? error : new Error(String(error)) };
    } finally {
      if (this.#joiningTokens.get(roomId) === commandToken) {
        this.#joiningTokens.delete(roomId);
        this.joiningIds.delete(roomId);
      }
    }
  }

  async joinGroup(groupId: string): Promise<JoinGroupResult> {
    const generation = this.#generation;
    const membershipRevisions = new Map(
      this.navigation.rooms.map((room) => [room.id, this.membershipRevision(room.id)])
    );
    const commandToken = ++this.#commandToken;
    this.#joiningGroupTokens.set(groupId, commandToken);
    this.joiningGroupIds.add(groupId);
    try {
      const joined = await this.roomAPI.joinGroup(groupId);
      if (generation === this.#generation) {
        for (const id of joined) {
          if ((membershipRevisions.get(id) ?? 0) === this.membershipRevision(id)) {
            this.justJoinedIds.add(id);
            this.justLeftIds.delete(id);
          }
        }
      }
      return { ok: true, joinedRoomIds: joined };
    } catch (error) {
      return { ok: false, error: error instanceof Error ? error : new Error(String(error)) };
    } finally {
      if (this.#joiningGroupTokens.get(groupId) === commandToken) {
        this.#joiningGroupTokens.delete(groupId);
        this.joiningGroupIds.delete(groupId);
      }
    }
  }

  async leaveRoom(roomId: string): Promise<LeaveResult> {
    const generation = this.#generation;
    const membershipRevision = this.membershipRevision(roomId);
    const commandToken = ++this.#commandToken;
    this.#leavingTokens.set(roomId, commandToken);
    this.leavingIds.add(roomId);
    try {
      await this.roomAPI.leaveRoom(roomId);
      if (
        generation === this.#generation &&
        membershipRevision === this.membershipRevision(roomId)
      ) {
        this.justLeftIds.add(roomId);
        this.justJoinedIds.delete(roomId);
      }
      return { ok: true, room: this.allRooms.find((room) => room.id === roomId) };
    } catch (error) {
      return { ok: false, error: error instanceof Error ? error : new Error(String(error)) };
    } finally {
      if (this.#leavingTokens.get(roomId) === commandToken) {
        this.#leavingTokens.delete(roomId);
        this.leavingIds.delete(roomId);
      }
    }
  }

  /** Clear only the local overlay confirmed by this projected membership. */
  acknowledgeMembership(roomId: string, isMember: boolean | undefined): void {
    this.#membershipRevisions.set(roomId, this.membershipRevision(roomId) + 1);
    if (isMember === true) this.justJoinedIds.delete(roomId);
    if (isMember === false) this.justLeftIds.delete(roomId);
  }

  /** A removed room cannot retain either optimistic membership answer. */
  removeMembershipProjection(roomId: string): void {
    this.#membershipRevisions.set(roomId, this.membershipRevision(roomId) + 1);
    this.justJoinedIds.delete(roomId);
    this.justLeftIds.delete(roomId);
  }

  /** Fence late command responses and clear all optimistic state. */
  resetOptimisticState(): void {
    this.#generation++;
    this.#membershipRevisions.clear();
    this.#joiningTokens.clear();
    this.#leavingTokens.clear();
    this.#joiningGroupTokens.clear();
    this.joiningIds.clear();
    this.leavingIds.clear();
    this.justJoinedIds.clear();
    this.justLeftIds.clear();
    this.joiningGroupIds.clear();
  }

  private membershipRevision(roomId: string): number {
    return this.#membershipRevisions.get(roomId) ?? 0;
  }
}
