import { PresenceStatus } from '@chatto/api-types/api/v1/presence_pb';
import type { ServerPresence } from '../server/presence.js';
import { isDeniedOrMissing } from '../api/connect.js';
import { ReactiveMap, ReactiveSet, computed, signal } from '../reactivity/index.js';

import {
  createMemberDirectoryAPI,
  type DirectoryMember,
  type MemberDirectoryAPI,
  type MemberDirectoryPage
} from '../api/memberDirectory.js';
import type { ServerConnection } from '../server/serverConnection.js';
import type { UserAvatarUserView } from '../timeline/users.js';
import { getUserStore, type UserStore } from '../server/users.js';
import { MentionLookups } from './mentionLookups.js';

export const ROOM_MEMBERS_PAGE_SIZE = 250;
const MENTION_MEMBER_SEARCH_LIMIT = 10;

/** A member of a room: the shared avatar user view. */
export type RoomMember = UserAvatarUserView;

type MemberSearchCacheEntry = {
  ids: string[];
  complete: boolean;
};

type StandaloneProfile = { member: RoomMember; fromRealtime: boolean };

/** Match a directory profile against the member panel search. */
export function memberMatchesSearch(member: RoomMember, search: string): boolean {
  const query = search.trim().toLowerCase();
  if (!query) return true;
  return (
    member.login.toLowerCase().includes(query) || member.displayName.toLowerCase().includes(query)
  );
}

/** Exact, case-insensitive mention match against a live profile. */
function memberMatchesMention(member: RoomMember, handle: string): boolean {
  return (
    !member.deleted &&
    (member.login.toLowerCase() === handle || member.displayName.toLowerCase() === handle)
  );
}

function pageIds(page: MemberDirectoryPage): string[] {
  return page.memberIds ?? page.members.map((member) => member.id);
}

/** Optional collaborators of a {@link RoomMembersStore}. */
export type RoomMembersStoreOptions = {
  /** Read reactive access state: whether the viewer's room access is ready for mention reads. */
  canResolveMentions?: () => boolean;
  /** Keep authorized results visible while recovery defers new reads.
   * Defaults to the read gate when the host does not distinguish these states. */
  canDisplayMentions?: () => boolean;
  /** The server's presence owner, which receives fresh presence from preview reads. */
  presence?: ServerPresence | null;
  /**
   * The complete member IDs of the room from the realtime projection, or null
   * when the projection does not have them. Today only direct messages have them.
   */
  projectedMemberIds?: () => readonly string[] | null;
};

/**
 * The members of one room.
 *
 * The store publishes the first paginated Connect response immediately, then fills `members` with
 * the remaining pages in the background. `hasFirstPage` marks interactive readiness while
 * `hasLoadedAll` marks complete membership IDs; profile resolution can finish later.
 * Searches use a separate cache until their matching directory page enters canonical order.
 * When the realtime projection has the complete membership, the store shows that membership and
 * its loading state is complete.
 */
export class RoomMembersStore {
  readonly #mentions: MentionLookups;
  readonly #canDisplayMentions: () => boolean;
  readonly #mentionMembersComputed = computed(() => {
    // Keep the data dependencies even while access is deferred. Snapshot
    // recovery can complete between reads without a reactive access flag.
    const ids = [...new Set([...(this.#projected ?? this.#memberIds), ...this.#mentions.ids])];
    return this.#canDisplayMentions() ? this.resolveIds(ids) : [];
  });

  /** Known directory members plus users resolved for visible mentions. */
  get mentionMembers(): RoomMember[] {
    return this.#mentionMembersComputed.get();
  }

  /** Retain only the handles in visible content; does not request the directory. */
  retainMentions(handles: readonly string[]): () => void {
    return this.#mentions.retain(handles);
  }

  /** Resume visible mention reads after access or recovery checks finish. */
  resumeMentions(): void {
    this.#mentions.resume();
  }

  /** Recheck retained handles after a recovery gap without removing their display. */
  refreshMentions(minimumCursor?: string): void {
    this.#minimumCursor = minimumCursor ?? this.#minimumCursor;
    this.#mentions.invalidate({ retainResults: true });
    this.#mentions.resume();
  }
  /** Membership IDs include members whose profiles have not loaded yet. @internal */
  get loadedMemberIds(): readonly string[] {
    return this.#projected ?? this.#memberIds;
  }

  /** Membership can arrive before the corresponding shared profile. */
  needsProfile(id: string): boolean {
    return this.loadedMemberIds.includes(id) || this.#mentions.ids.includes(id);
  }

  #listRequested = false;
  /** A full list was requested, independently of bounded mention searches. Survives recovery. */
  get hasRequestedList(): boolean {
    return this.#listRequested;
  }
  readonly #projectedMemberIds: () => readonly string[] | null;
  /**
   * The complete membership from the realtime projection, or null when the
   * projection has none for this room. While it is set, it replaces the
   * membership that this store reads from the server.
   */
  readonly #projectedComputed = computed(() => this.#projectedMemberIds());
  get #projected() {
    return this.#projectedComputed.get();
  }
  readonly #memberIdsSignal = signal<string[]>([]);
  get #memberIds(): string[] {
    return this.#memberIdsSignal.get();
  }
  set #memberIds(value: string[]) {
    this.#memberIdsSignal.set(value);
  }
  readonly #standaloneProfiles = new ReactiveMap<string, StandaloneProfile>();
  readonly #users?: UserStore;
  readonly #resolvedMembersComputed = computed(() =>
    this.resolveIds(this.#projected ?? this.#memberIds)
  );
  get #resolvedMembers() {
    return this.#resolvedMembersComputed.get();
  }
  /** Membership retains IDs. Connected rooms read current profiles from the shared owner. */
  get members(): RoomMember[] {
    return this.#resolvedMembers;
  }
  /** Set the members of a standalone fixture store. A projected membership still wins. */
  set members(members: RoomMember[]) {
    this.#memberIds = members.map((member) => member.id);
    if (!this.#users) {
      this.#standaloneProfiles.clear();
      for (const member of members) {
        this.#standaloneProfiles.set(member.id, { member, fromRealtime: false });
      }
    }
  }
  readonly #totalCountSignal = signal(0);
  get #totalCount() {
    return this.#totalCountSignal.get();
  }
  set #totalCount(value) {
    this.#totalCountSignal.set(value);
  }
  readonly #hasFirstPageSignal = signal(false);
  get #hasFirstPage() {
    return this.#hasFirstPageSignal.get();
  }
  set #hasFirstPage(value) {
    this.#hasFirstPageSignal.set(value);
  }
  readonly #hasLoadedAllSignal = signal(false);
  get #hasLoadedAll() {
    return this.#hasLoadedAllSignal.get();
  }
  set #hasLoadedAll(value) {
    this.#hasLoadedAllSignal.set(value);
  }
  readonly #isInitialLoadingSignal = signal(false);
  get #isInitialLoading() {
    return this.#isInitialLoadingSignal.get();
  }
  set #isInitialLoading(value) {
    this.#isInitialLoadingSignal.set(value);
  }
  readonly #isBackgroundLoadingSignal = signal(false);
  get #isBackgroundLoading() {
    return this.#isBackgroundLoadingSignal.get();
  }
  set #isBackgroundLoading(value) {
    this.#isBackgroundLoadingSignal.set(value);
  }
  readonly #loadErrorSignal = signal<unknown>(null);
  get #loadError(): unknown {
    return this.#loadErrorSignal.get();
  }
  set #loadError(value: unknown) {
    this.#loadErrorSignal.set(value);
  }
  readonly #searchInputSignal = signal('');
  get searchInput() {
    return this.#searchInputSignal.get();
  }
  set searchInput(value) {
    this.#searchInputSignal.set(value);
  }
  readonly #activeSearchSignal = signal('');
  get activeSearch() {
    return this.#activeSearchSignal.get();
  }
  set activeSearch(value) {
    this.#activeSearchSignal.set(value);
  }

  /** The number of members, including members whose profiles did not load yet. */
  get totalCount(): number {
    return this.#projected?.length ?? this.#totalCount;
  }
  /** Whether some members are known, so that the list can show them. */
  get hasFirstPage(): boolean {
    return this.#projected !== null || this.#hasFirstPage;
  }
  /** Whether all member IDs are known. Profiles can still load later. */
  get hasLoadedAll(): boolean {
    return this.#projected !== null || this.#hasLoadedAll;
  }
  // While the projection has the membership, nothing loads and no load error shows.
  /** Whether the first read is in progress and no member is known yet. */
  get isInitialLoading(): boolean {
    return this.#projected === null && this.#isInitialLoading;
  }
  /** Whether more pages load after the first one. */
  get isBackgroundLoading(): boolean {
    return this.#projected === null && this.#isBackgroundLoading;
  }
  /** The error of the latest failed member load or refresh, or null. */
  get loadError(): unknown {
    return this.#projected === null ? this.#loadError : null;
  }

  private readonly api: MemberDirectoryAPI | null;
  private readonly roomId: string;
  #loadId = 0;
  #disposed = false;
  #searchCache = new ReactiveMap<string, MemberSearchCacheEntry>();
  #membershipChanges = new ReactiveMap<string, boolean>();
  #minimumCursor: string | undefined;
  #previewIds = new ReactiveSet<string>();
  #fullScanFinished = false;

  /** The server's presence owner, which receives fresh presence from preview reads. */
  readonly #presence: ServerPresence | null;

  constructor(
    roomId: string,
    source?: ServerConnection | MemberDirectoryAPI | null,
    options: RoomMembersStoreOptions = {}
  ) {
    this.roomId = roomId;
    this.#presence = options.presence ?? null;
    this.#projectedMemberIds = options.projectedMemberIds ?? (() => null);
    const canResolveMentions = options.canResolveMentions ?? (() => true);
    this.#canDisplayMentions = options.canDisplayMentions ?? canResolveMentions;
    this.#mentions = new MentionLookups(
      (handle, signal) => this.lookupMention(handle, signal),
      canResolveMentions
    );
    if (!source) {
      this.api = null;
    } else if ('listRoomMembers' in source) {
      this.api = source;
    } else {
      this.api = source.getAPI(createMemberDirectoryAPI);
      if (source.serverId) this.#users = getUserStore(source.serverId, source.queryScope);
    }
  }

  /** Search only matching pages; a substring match is not itself a valid mention. */
  private async lookupMention(handle: string, signal: AbortSignal): Promise<string | null> {
    const matches = (member: RoomMember) =>
      this.#membershipChanges.get(member.id) !== false && memberMatchesMention(member, handle);
    const known = this.members.find(matches);
    if (known) return known.id;
    if (this.hasLoadedAll || !this.api || !this.roomId) return null;
    let offset = 0;
    while (!signal.aborted) {
      let page: MemberDirectoryPage;
      try {
        page = await this.api.listRoomMembers(this.roomId, handle, ROOM_MEMBERS_PAGE_SIZE, offset, {
          signal,
          minimumCursor: this.#minimumCursor
        });
      } catch (error) {
        // An access denial removes a retained match. A transport failure keeps
        // the last authorized result until the next recovery can recheck it.
        if (isDeniedOrMissing(error)) return null;
        throw error;
      }
      signal.throwIfAborted();
      this.recordPageProfiles(page.members);
      const match = this.resolveIds(pageIds(page)).find(matches);
      if (match) return match.id;
      const consumed = page.consumedCount ?? pageIds(page).length;
      if (!page.hasMore || !consumed) return null;
      offset += consumed;
    }
    return null;
  }

  get filteredMembers(): RoomMember[] {
    const query = this.activeSearch.trim().toLowerCase();
    if (query && !this.hasLoadedAll) {
      const searched = this.#searchCache.get(query);
      if (searched) return this.resolveIds(searched.ids);
    }
    return this.filterLoadedMembers(this.activeSearch);
  }

  /** Resolve current profiles without adding empty rows for pending identities. */
  private resolveIds(ids: readonly string[]): RoomMember[] {
    return ids.flatMap((id) => this.resolveProfile(id) ?? []);
  }

  private resolveProfile(id: string): RoomMember | undefined {
    if (!this.#users) return this.#standaloneProfiles.get(id)?.member;
    const member = this.#users.view(id);
    if (member) return member;
    if (this.#users.isDeleted(id)) {
      return {
        id,
        login: '',
        displayName: '',
        deleted: true,
        avatarUrl: null,
        presenceStatus: PresenceStatus.OFFLINE
      };
    }
    return undefined;
  }

  /** Standalone fixtures own page profiles locally; realtime updates win over stale pages. */
  private recordPageProfiles(profiles: DirectoryMember[]): void {
    if (this.#users) return;
    for (const profile of profiles) {
      if (this.#standaloneProfiles.get(profile.id)?.fromRealtime) continue;
      this.#standaloneProfiles.set(profile.id, {
        member: profile,
        fromRealtime: false
      });
    }
  }

  /** Request the directory; defer its read while the server verifies access. */
  ensureLoaded({ defer = false }: { defer?: boolean } = {}): void {
    this.#listRequested = true;
    if (
      defer ||
      !this.roomId ||
      this.isInitialLoading ||
      this.isBackgroundLoading ||
      this.hasLoadedAll ||
      this.loadError
    )
      return;
    void this.loadInitial();
  }

  async setSearch(search: string): Promise<void> {
    const nextSearch = search.trim();
    this.searchInput = search;
    if (nextSearch === this.activeSearch) return;
    this.activeSearch = nextSearch;
    if (nextSearch && !this.hasLoadedAll) {
      await this.searchAllMembers(nextSearch);
    }
  }

  /** Load or retry the list, keeping an existing first page visible during the read. */
  loadInitial(): Promise<void> {
    return this.refresh();
  }

  /** Recheck membership after a projection change, at or beyond its cursor. */
  async refresh({
    reauthorize = false,
    minimumCursor
  }: {
    reauthorize?: boolean;
    minimumCursor?: string;
  } = {}): Promise<void> {
    this.#listRequested = true;
    if (this.#disposed || !this.roomId || !this.api || this.#projected !== null) return;
    this.#mentions.invalidate({ retainResults: !reauthorize });
    this.#minimumCursor = minimumCursor ?? this.#minimumCursor;
    const loadId = ++this.#loadId;
    this.#isInitialLoading = !this.#hasFirstPage;
    this.#fullScanFinished = false;
    this.#previewIds.clear();
    this.#isBackgroundLoading = this.#hasFirstPage;
    this.#hasLoadedAll = false;
    this.#loadError = null;
    this.#searchCache.clear();
    if (!this.#hasFirstPage) this.loadOnlinePreview(loadId);
    try {
      await this.loadPages(loadId, this.#hasFirstPage);
    } catch (error) {
      if (loadId === this.#loadId) {
        this.#loadError = error;
        if (reauthorize || isDeniedOrMissing(error)) {
          this.#memberIds = [];
          this.#standaloneProfiles.clear();
          this.#totalCount = 0;
          this.#searchCache.clear();
        }
        console.error('Failed to refresh room members:', error);
      }
    } finally {
      if (loadId === this.#loadId) {
        this.#fullScanFinished = true;
        this.#isInitialLoading = false;
        this.#isBackgroundLoading = false;
        this.#mentions.resume();
      }
    }
  }

  /** Search a bounded page without requesting the directory. Empty text supplies bare-@ suggestions. */
  async searchMembers(search: string, limit = MENTION_MEMBER_SEARCH_LIMIT): Promise<RoomMember[]> {
    const normalizedSearch = search.trim();
    if (this.hasLoadedAll || this.#disposed || !this.roomId || !this.api) {
      return this.filteredLoadedMembers(normalizedSearch, limit);
    }

    const loadId = this.#loadId;
    const cached = this.#searchCache.get(normalizedSearch.toLowerCase());
    if (cached && (cached.complete || cached.ids.length >= limit)) {
      return this.resolveIds(cached.ids).slice(0, limit);
    }
    let page: MemberDirectoryPage;
    try {
      page = await this.fetchPage(0, limit, normalizedSearch);
    } catch (error) {
      console.error('Failed to search room members:', error);
      return this.filteredLoadedMembers(normalizedSearch, limit);
    }
    if (loadId !== this.#loadId) return [];
    this.recordPageProfiles(page.members);
    const ids = pageIds(page);
    this.#searchCache.set(normalizedSearch.toLowerCase(), {
      ids,
      complete: !page.hasMore
    });
    return this.resolveIds(ids).slice(0, limit);
  }

  private async searchAllMembers(search: string): Promise<void> {
    if (this.#disposed) return;
    const query = search.trim().toLowerCase();
    const loadId = this.#loadId;
    let ids: string[] = [];
    let offset = 0;
    let hasMore = true;

    while (hasMore) {
      let page: MemberDirectoryPage;
      try {
        page = await this.fetchPage(offset, ROOM_MEMBERS_PAGE_SIZE, search);
      } catch (error) {
        console.error('Failed to search room members:', error);
        return;
      }
      if (loadId !== this.#loadId || query !== this.activeSearch.trim().toLowerCase()) return;

      this.recordPageProfiles(page.members);
      const pageMemberIds = pageIds(page);
      ids = appendPageIds(ids, pageMemberIds);
      const consumed = page.consumedCount ?? pageMemberIds.length;
      hasMore = page.hasMore && consumed > 0;
      offset += consumed;
      this.#searchCache.set(query, { ids, complete: !hasMore });
    }
  }

  /** Profiles already live in UserStore for connected rooms. Only changed handle
   * matches need new lookups; presence and unrelated profiles keep their results. */
  updateUsers(users: DirectoryMember[]): void {
    this.#searchCache.clear();
    const byId = new Map(users.map((user) => [user.id, user]));
    const handles = new Set(
      users
        .filter((user) => !user.deleted)
        .flatMap((user) => [user.login.toLowerCase(), user.displayName.toLowerCase()])
    );
    this.#mentions.invalidate({
      affected: (handle, result) => {
        const user = result ? byId.get(result) : undefined;
        return user ? !memberMatchesMention(user, handle) : !result && handles.has(handle);
      }
    });
    if (!this.#users) {
      for (const user of users) {
        this.#standaloneProfiles.set(user.id, { member: user, fromRealtime: true });
        if (
          this.#hasLoadedAll &&
          this.#membershipChanges.get(user.id) &&
          !this.#memberIds.includes(user.id)
        ) {
          this.#memberIds = [...this.#memberIds, user.id];
          this.#totalCount++;
        }
      }
    }
    this.#mentions.resume();
  }

  /** Apply membership deltas even while this room is not mounted. A delta
   * during offset pagination restarts that read to avoid skipped rows. */
  async applyMembership(userId: string, joined: boolean, minimumCursor?: string): Promise<void> {
    if (!userId || this.#disposed || !this.api) return;
    this.#minimumCursor = minimumCursor ?? this.#minimumCursor;
    this.#membershipChanges.set(userId, joined);
    if (!joined && !this.#users) this.#standaloneProfiles.delete(userId);
    this.#searchCache.clear();
    this.#mentions.invalidate();
    if (this.#isInitialLoading || this.#isBackgroundLoading) {
      await this.refresh();
      return;
    }
    const exists = this.#memberIds.includes(userId);
    if (!joined) {
      this.#memberIds = this.#memberIds.filter((id) => id !== userId);
      if (exists) this.#totalCount = Math.max(0, this.#totalCount - 1);
      this.#mentions.resume();
      return;
    }
    this.#mentions.resume();
    if (exists || !this.#hasFirstPage) return;
    if (this.#users) {
      // Realtime owns profile hydration. Membership can publish its ID now.
      this.#memberIds = [...this.#memberIds, userId];
      this.#totalCount++;
      return;
    }
    const loadId = this.#loadId;
    let users: DirectoryMember[];
    try {
      users = await this.api.batchGetUsers([userId]);
    } catch {
      // An old request must not invalidate a newer snapshot after a reset.
      if (loadId === this.#loadId) this.reset();
      return;
    }
    if (loadId !== this.#loadId || !this.#membershipChanges.get(userId)) return;
    const user = users[0];
    if (user && !this.#memberIds.includes(userId)) {
      this.recordPageProfiles([user]);
      this.#memberIds = [...this.#memberIds, userId];
      this.#totalCount++;
    }
  }

  /** Discard snapshots after a recovery gap or an authorization boundary. */
  resetProjectionState(minimumCursor?: string): void {
    this.reset();
    this.#minimumCursor = minimumCursor;
  }

  /**
   * Stop the store: discard reads in progress and start no new ones. The
   * loaded members stay readable. Idempotent.
   */
  dispose(): void {
    this.#disposed = true;
    this.#mentions.dispose();
    this.#loadId++;
  }

  /** Publish connected members without waiting for unrelated profile batches.
   * This is a best-effort preview; the full scan owns counts and completion. */
  private loadOnlinePreview(loadId: number): void {
    for (const status of [
      PresenceStatus.ONLINE,
      PresenceStatus.AWAY,
      PresenceStatus.DO_NOT_DISTURB
    ]) {
      void this.loadOnlinePages(loadId, status);
    }
  }

  private async loadOnlinePages(loadId: number, status: PresenceStatus): Promise<void> {
    if (!this.api) return;
    let offset = 0;
    try {
      while (loadId === this.#loadId && !this.#hasLoadedAll && !this.#fullScanFinished) {
        const presenceVersion = this.#presence?.version ?? 0;
        const page = await this.api.listOnlineRoomMembers(
          this.roomId,
          status,
          ROOM_MEMBERS_PAGE_SIZE,
          offset,
          this.#minimumCursor ? { minimumCursor: this.#minimumCursor } : {}
        );
        if (loadId !== this.#loadId || this.#hasLoadedAll || this.#fullScanFinished) return;
        this.recordPageProfiles(page.members);
        const ids = pageIds(page);
        // The filter gives fresh presence even when the profile came from cache.
        // A realtime change received during this request takes precedence.
        for (const id of ids) {
          this.#previewIds.add(id);
          this.#presence?.applyRead(id, status, presenceVersion);
        }
        this.#memberIds = appendPageIds(this.#memberIds, ids);
        if (ids.length > 0) {
          this.#hasFirstPage = true;
          this.#isInitialLoading = false;
          this.#isBackgroundLoading = true;
          this.#totalCount = Math.max(this.#totalCount, this.#memberIds.length);
        }
        const consumed = page.consumedCount ?? ids.length;
        if (!page.hasMore || consumed === 0) return;
        offset += consumed;
      }
    } catch {
      // The full scan and mention search remain available if the preview fails.
    }
  }

  private async loadPages(loadId: number, retainUntilComplete = false): Promise<void> {
    let nextOffset = 0;
    let hasMore = true;
    let firstPage = true;
    let fullIds: string[] = [];
    let totalCount = this.#totalCount;

    while (hasMore) {
      const page = await this.fetchPage(nextOffset, ROOM_MEMBERS_PAGE_SIZE, '');
      if (loadId !== this.#loadId) return;

      this.recordPageProfiles(page.members);
      const ids = pageIds(page);
      fullIds = appendPageIds(fullIds, ids);
      if (!retainUntilComplete)
        this.#memberIds = appendPageIds(
          firstPage ? this.#memberIds.filter((id) => this.#previewIds.has(id)) : this.#memberIds,
          ids
        );
      totalCount = page.totalCount;
      if (!retainUntilComplete) this.#totalCount = totalCount;
      hasMore = page.hasMore;
      const consumed = page.consumedCount ?? ids.length;
      nextOffset += consumed;

      if (firstPage) {
        firstPage = false;
        this.#hasFirstPage = true;
        if (!retainUntilComplete) this.#hasLoadedAll = !hasMore;
        this.#isInitialLoading = false;
        this.#isBackgroundLoading = hasMore;
      }

      if (consumed === 0) break;
    }

    if (loadId === this.#loadId) {
      this.#memberIds = fullIds;
      this.#totalCount = totalCount;
      this.#hasLoadedAll = true;
      this.#isBackgroundLoading = false;
    }
  }

  private async fetchPage(
    offset: number,
    limit: number,
    search: string
  ): Promise<MemberDirectoryPage> {
    if (!this.api) return { members: [], totalCount: 0, hasMore: false };
    const normalizedSearch = search.trim();
    return this.#minimumCursor
      ? this.api.listRoomMembers(this.roomId, normalizedSearch, limit, offset, {
          minimumCursor: this.#minimumCursor
        })
      : this.api.listRoomMembers(this.roomId, normalizedSearch, limit, offset);
  }

  private filterLoadedMembers(search: string): RoomMember[] {
    return this.members.filter((member) => memberMatchesSearch(member, search));
  }

  private filteredLoadedMembers(search: string, limit: number): RoomMember[] {
    return this.filterLoadedMembers(search).slice(0, limit);
  }

  private reset(): void {
    this.#mentions.invalidate();
    this.#loadId++;
    this.#memberIds = [];
    this.#standaloneProfiles.clear();
    this.#totalCount = 0;
    this.#hasFirstPage = false;
    this.#hasLoadedAll = false;
    this.#isInitialLoading = false;
    this.#isBackgroundLoading = false;
    this.#loadError = null;
    this.searchInput = '';
    this.activeSearch = '';
    this.#searchCache.clear();
    this.#membershipChanges.clear();
    this.#minimumCursor = undefined;
    this.#previewIds.clear();
    this.#fullScanFinished = true;
  }
}

function appendPageIds(current: string[], incoming: string[]): string[] {
  if (incoming.length === 0) return current;
  const incomingIds = new Set(incoming);
  return [...current.filter((id) => !incomingIds.has(id)), ...incoming];
}
