import { toastError } from '$lib/utils/errorMessage';
import { serverUi } from '$lib/state/server/serverUi';
import { RoomKind } from '@chatto/api-types/api/v1/rooms_pb';
import { accountNameToken } from '@chatto/client/timeline/accountName';
import { goto } from '$app/navigation';
import { resolve } from '$app/paths';
import { onDestroy, tick, untrack } from 'svelte';
import { SvelteSet } from 'svelte/reactivity';
import {
  createMessageSearchAPI,
  MessageSearchOrder,
  type MessageSearchResult
} from '@chatto/client/api/messageSearch';
import { createMemberDirectoryAPI } from '@chatto/client/api/memberDirectory';
import { useDebounce } from '$lib/hooks/useDebounce.svelte';
import { startDMWith } from '$lib/dm/startDM';
import { conversationPath } from '$lib/navigation/conversationPath';
import { m } from '$lib/i18n/messages';
import { buildMessageLinkPath } from '$lib/chatLinks';
import { serverIdToSegment } from '$lib/navigation';
import {
  buildDirectMessagePresentation,
  type UserAvatarUserView
} from '@chatto/client/timeline/users';
import { directMessageLabels } from '$lib/render/directMessageLabels';
import { quickSwitcher } from '$lib/state/globals.svelte';
import { recentQuickSwitcher } from '$lib/state/recentQuickSwitcher.svelte';
import { serverRegistry, serverConnectionManager } from '$lib/client';
import { getActiveServer } from '$lib/state/activeServer.svelte';
import { isNavigationVisibleRoom } from '$lib/state/server/navigation';
import { scoreItem } from './quickSwitcherSearch';

export type QuickSwitcherAvatarUser = Pick<
  UserAvatarUserView,
  'id' | 'login' | 'displayName' | 'deleted' | 'isBot' | 'presenceStatus' | 'avatarUrl'
>;

type ServerLogo = { name: string; logoUrl?: string | null };

export type QuickSwitcherItem = {
  kind: 'room' | 'dm' | 'destination' | 'server' | 'user' | 'message';
  id: string;
  label: string;
  detail: string;
  serverId: string;
  serverName: string;
  serverLogo?: ServerLogo;
  participants?: QuickSwitcherAvatarUser[];
  currentUserId?: string;
  targetUserId?: string;
  /** Participant names and logins used for matching without changing the row label. */
  searchTerms?: string[];
  href?: string;
  icon?: string;
  message?: MessageSearchResult;
  score: number;
};

const SEARCH_DEBOUNCE_MS = 200;
/** The shortest search text that starts a user search on the servers. */
const USER_SEARCH_MIN_LENGTH = 2;
/** The number of users that the server returns for a search. */
const USER_SEARCH_LIMIT = 10;
/** The longest time that the palette waits for the user search. */
const USER_SEARCH_SERVER_TIMEOUT_MS = 3_000;
const MESSAGE_SEARCH_SERVER_TIMEOUT_MS = 3_000;

class SearchChannel<T> {
  items = $state.raw<T[]>([]);
  loading = $state(false);

  #requestId = 0;
  #debounce = useDebounce();

  schedule(query: string | null, load: (query: string, requestId: number) => void): void {
    this.#debounce.cancel();
    const requestId = ++this.#requestId;
    if (!query) {
      this.items = [];
      this.loading = false;
      return;
    }

    this.loading = true;
    this.#debounce.run(() => load(query, requestId), SEARCH_DEBOUNCE_MS);
  }

  replace(requestId: number, items: T[]): boolean {
    if (!this.isCurrent(requestId)) return false;
    this.items = items;
    return true;
  }

  finish(requestId: number): void {
    if (this.isCurrent(requestId)) this.loading = false;
  }

  isCurrent(requestId: number): boolean {
    return requestId === this.#requestId;
  }

  fence(): void {
    this.#debounce.cancel();
    this.#requestId++;
    this.items = [];
    this.loading = false;
  }
}

/**
 * Owns the Quick Switcher's per-mount catalog, search, privacy, selection, and
 * navigation lifecycle. DOM focus and dialog behavior remain in the component.
 */
export class QuickSwitcherModel {
  query = $state('');
  selectedIndex = $state(0);

  #allItems = $state.raw<QuickSwitcherItem[]>([]);
  #catalogLoading = $state(false);
  #messageSearch = new SearchChannel<QuickSwitcherItem>();
  #messageSearchServerKey = '';
  #userSearchDebounce = useDebounce();
  #userSearchAbort: AbortController | null = null;
  /** Whether a user search waits for its delay or for a server. */
  #userSearchPending = $state(false);

  constructor(private readonly onNextUnread?: () => Promise<void> | undefined) {
    onDestroy(() => this.deactivate());
  }

  kindLabels = $derived<Record<QuickSwitcherItem['kind'], string>>({
    destination: m('quick_switcher.kind.destination'),
    server: m('quick_switcher.kind.server'),
    room: m('quick_switcher.kind.room'),
    dm: m('quick_switcher.kind.dm'),
    user: m('quick_switcher.kind.user'),
    message: m('quick_switcher.kind.message')
  });

  filtered = $derived.by(() => {
    const raw = this.query.trim();
    const recentUrls = recentQuickSwitcher.urls;
    const recentSet = new SvelteSet(recentUrls);

    if (raw.startsWith('?')) return this.#messageSearch.items;

    if (!raw) {
      const recent: QuickSwitcherItem[] = [];
      const rest: QuickSwitcherItem[] = [];
      for (const item of this.#allItems) {
        if (item.kind === 'user') continue;
        const url = this.#itemUrl(item);
        (url && recentSet.has(url) ? recent : rest).push(item);
      }
      recent.sort(
        (a, b) => recentUrls.indexOf(this.#itemUrl(a)!) - recentUrls.indexOf(this.#itemUrl(b)!)
      );
      const kindOrder: Record<QuickSwitcherItem['kind'], number> = {
        destination: 0,
        server: 1,
        room: 2,
        dm: 3,
        user: 4,
        message: 5
      };
      rest.sort((a, b) => kindOrder[a.kind] - kindOrder[b.kind] || a.label.localeCompare(b.label));
      return [...recent, ...rest];
    }

    const isChannelFilter = raw.startsWith('#');
    const query = isChannelFilter ? raw.slice(1) : raw;
    const pool = isChannelFilter
      ? this.#allItems.filter((item) => item.kind === 'room')
      : this.#allItems;
    if (isChannelFilter && !query) {
      return [...pool].sort((a, b) => a.label.localeCompare(b.label));
    }

    const scored: QuickSwitcherItem[] = [];
    for (const item of pool) {
      const matchScore = scoreItem(query, item);
      if (matchScore === null) continue;
      const recentIndex = recentUrls.indexOf(this.#itemUrl(item) ?? '');
      scored.push({
        ...item,
        score: matchScore + (recentIndex === -1 ? 0 : 300 - recentIndex * 20)
      });
    }
    // Known users supplement navigation; even an exact user match follows conversations.
    return scored.sort(
      (a, b) => Number(a.kind === 'user') - Number(b.kind === 'user') || b.score - a.score
    );
  });

  get loading(): boolean {
    return this.query.trim().startsWith('?')
      ? this.#messageSearch.loading
      : this.#catalogLoading || this.#userSearchPending;
  }

  activate(): void {
    this.query = '';
    this.selectedIndex = 0;
    this.#allItems = [];
    this.#catalogLoading = false;
    this.#messageSearch.fence();
    this.#cancelUserSearch();
  }

  deactivate(): void {
    this.#allItems = [];
    this.#catalogLoading = false;
    this.#messageSearch.fence();
    this.#cancelUserSearch();
  }

  setQuery(raw: string): void {
    this.query = raw;
    this.selectedIndex = 0;

    this.#scheduleMessageSearch(raw);
    this.#scheduleUserSearch(raw);
  }

  moveSelection(delta: number): void {
    this.selectedIndex = Math.max(
      0,
      Math.min(this.selectedIndex + delta, this.filtered.length - 1)
    );
  }

  selectIndex(index: number): void {
    this.selectedIndex = index;
  }

  selectCurrent(): void {
    const item = this.filtered[this.selectedIndex];
    if (item) void this.select(item);
  }

  async select(item: QuickSwitcherItem): Promise<void> {
    if (item.kind === 'destination' && item.id === 'next-unread') {
      quickSwitcher.close();
      await tick();
      await this.onNextUnread?.();
      return;
    }
    if (item.kind === 'user') {
      const store = serverRegistry.tryGetStore(item.serverId);
      // Recheck the live scope before an action from a row that may have become stale.
      if (
        !store?.isAuthenticated ||
        !store.realtimeSync.hasUsableProjection ||
        !store.permissions.canStartDMs
      )
        return;
      const user = item.targetUserId
        ? store.projection.users.get(item.targetUserId)?.user
        : undefined;
      if (!user || user.deleted || user.deactivated) return;
      quickSwitcher.close();
      try {
        await startDMWith(item.serverId, user.id);
      } catch (error) {
        toastError(error, m('quick_switcher.start_dm_failed'));
      }
      return;
    }
    quickSwitcher.close();

    const url = this.#itemUrl(item);
    if (!url) return;
    if (item.kind !== 'message') recentQuickSwitcher.record(url);
    await goto(resolve(url as '/'));
  }

  groupHeader(index: number): string | null {
    const item = this.filtered[index];
    if (!item) return null;
    const previous = index > 0 ? this.filtered[index - 1] : null;
    if (this.query.trim()) {
      return item.kind === 'user' && previous?.kind !== 'user' ? this.kindLabels.user : null;
    }
    const recent = this.#isRecent(item);
    const previousRecent = previous ? this.#isRecent(previous) : false;

    if (!recent && (index === 0 || previousRecent)) return this.kindLabels[item.kind];
    if (recent && (index === 0 || !previousRecent)) return m('quick_switcher.recent');
    if (!recent && previous && previous.kind !== item.kind) return this.kindLabels[item.kind];
    return null;
  }

  /** Track the canonical cross-server navigation inputs and rebuild the local catalog. */
  syncCatalog(): void {
    if (!quickSwitcher.visible) return;
    void serverRegistry.servers;
    for (const instance of serverRegistry.servers) {
      const store = serverRegistry.tryGetStore(instance.id);
      void store?.isAuthenticated;
      void store?.realtimeSync.hasUsableProjection;
      void store?.permissions.canStartDMs;
      if (store) for (const member of store.projection.users.values()) void member;
      void (store && serverUi(store).navigation.rooms);
      void (store && serverUi(store).navigation.isInitialLoading);
    }
    untrack(() => this.#loadCatalog());
  }

  /** Subscribe to each server's message-search privacy boundary for this open palette. */
  syncPrivacy(): (() => void) | undefined {
    if (!quickSwitcher.visible) return;
    const instances = serverRegistry.servers;
    const serverKey = instances.map((instance) => instance.id).join('\0');
    const stores = instances.flatMap((instance) => {
      const store = serverRegistry.tryGetStore(instance.id);
      return store ? [{ serverId: instance.id, store }] : [];
    });

    return untrack(() => {
      if (this.#messageSearchServerKey && this.#messageSearchServerKey !== serverKey) {
        this.#restartMessageSearch(true);
      }
      this.#messageSearchServerKey = serverKey;
      const unsubscribes = stores.map(({ serverId, store }) =>
        serverUi(store).messageSearch.subscribePrivacyInvalidation((matches, force) => {
          if (!quickSwitcher.visible) return;
          const affected = this.#messageSearch.items.some(
            (item) => item.serverId === serverId && item.message && matches(item.message)
          );
          this.#restartMessageSearch(force || affected);
        })
      );
      return () => unsubscribes.forEach((unsubscribe) => unsubscribe());
    });
  }

  #restartMessageSearch(clearResults: boolean): void {
    if (clearResults) this.#messageSearch.fence();
    this.#scheduleMessageSearch(this.query);
  }

  #scheduleMessageSearch(raw: string): void {
    const trimmed = raw.trim();
    const query = trimmed.startsWith('?') ? trimmed.slice(1).trim() : '';
    this.#messageSearch.schedule(
      quickSwitcher.visible && query ? query : null,
      (search, requestId) => void this.#loadMessageResults(search, requestId)
    );
  }

  #cancelUserSearch(): void {
    this.#userSearchDebounce.cancel();
    this.#userSearchAbort?.abort();
    this.#userSearchAbort = null;
    this.#userSearchPending = false;
  }

  /**
   * Search the user directory of the server in view for the typed text. The
   * catalog has only the users that this client already knows, so it cannot
   * find a user that the viewer shares no room or conversation with. The
   * results go into the server's shared user store, and `syncCatalog` then
   * adds them to the catalog. Local results stay visible while the search is
   * in progress. `loading` stays true until the server answers, so the palette
   * does not report "no results" before the search ends.
   */
  #scheduleUserSearch(raw: string): void {
    this.#cancelUserSearch();
    const query = raw.trim();
    if (
      !quickSwitcher.visible ||
      query.length < USER_SEARCH_MIN_LENGTH ||
      query.startsWith('?') ||
      query.startsWith('#')
    )
      return;
    const serverId = this.#userSearchServerId();
    if (!serverId) return;
    this.#userSearchPending = true;
    this.#userSearchDebounce.run(() => void this.#searchUsers(query, serverId), SEARCH_DEBOUNCE_MS);
  }

  /**
   * The server that the user search asks: the server in view, when the viewer
   * can start a DM there. On a route without a server, this is the origin
   * server. The typed text is often a room name or other navigation text, so
   * it does not go to the other registered servers.
   */
  #userSearchServerId(): string | null {
    const serverId = getActiveServer();
    const store = serverRegistry.tryGetStore(serverId);
    return store?.isAuthenticated &&
      store.realtimeSync.hasUsableProjection &&
      store.permissions.canStartDMs
      ? serverId
      : null;
  }

  /** Search `serverId`, the server that was in view when the user typed `query`. */
  async #searchUsers(query: string, serverId: string): Promise<void> {
    const abort = new AbortController();
    this.#userSearchAbort = abort;
    // A slow server must not keep the palette in its loading state.
    const signal = AbortSignal.any([
      abort.signal,
      AbortSignal.timeout(USER_SEARCH_SERVER_TIMEOUT_MS)
    ]);
    try {
      // Check the server again: the viewer can change the server, sign out,
      // or lose the DM permission during the delay. The text was typed for
      // the first server, so a different server in view gets no request.
      if (this.#userSearchServerId() === serverId)
        await serverConnectionManager
          .getClient(serverId)
          .getAPI(createMemberDirectoryAPI)
          .listUsers(query, USER_SEARCH_LIMIT, 0, { signal });
    } catch {
      // The search only adds users. After a failed request, the known users
      // stay available, so the palette shows no error.
    } finally {
      // A newer search or a closed palette owns the state now.
      if (this.#userSearchAbort === abort) this.#userSearchPending = false;
    }
  }

  #loadCatalog(): void {
    const instances = serverRegistry.servers;
    const multiInstance = instances.length > 1;
    const items: QuickSwitcherItem[] = [];
    this.#catalogLoading = instances.some((instance) => {
      const store = serverRegistry.tryGetStore(instance.id);
      return store?.isAuthenticated && serverUi(store).navigation.isInitialLoading;
    });

    for (const instance of instances) {
      const store = serverRegistry.tryGetStore(instance.id);
      const serverName = store?.serverInfo.name || instance.name || getHostname(instance.url);
      const serverLabel = multiInstance ? serverName : '';
      const currentUserId = store?.viewerId ?? undefined;
      const logo: ServerLogo = { name: serverName, logoUrl: store?.serverInfo.iconUrl ?? null };
      const directMessageUserIds = new SvelteSet<string>();

      items.push({
        kind: 'server',
        id: `server-${instance.id}`,
        label: logo.name,
        detail: '',
        serverId: instance.id,
        serverName: logo.name,
        serverLogo: logo,
        href: resolve('/chat/[serverId]/overview', { serverId: serverIdToSegment(instance.id) }),
        score: 0
      });

      for (const room of store ? serverUi(store).navigation.rooms : []) {
        if (room.type === RoomKind.DM) {
          if (!isNavigationVisibleRoom(room)) continue;
          const participants = room.members;
          const presentation = buildDirectMessagePresentation(
            participants,
            currentUserId,
            directMessageLabels()
          );
          // Count full membership, not visible avatars: a group can lose profile data.
          const memberIds =
            store?.projection.rooms.get(room.id)?.memberUserIds ??
            room.members.map((user) => user.id);
          if (currentUserId && memberIds.includes(currentUserId) && memberIds.length <= 2) {
            for (const userId of memberIds) {
              if (userId !== currentUserId || memberIds.length === 1)
                directMessageUserIds.add(userId);
            }
          }
          items.push({
            kind: 'dm',
            id: room.id,
            label: presentation.label,
            detail: serverLabel,
            serverId: instance.id,
            serverName,
            participants: presentation.visibleParticipants,
            searchTerms: presentation.visibleParticipants.flatMap((user) => [
              user.displayName,
              user.login
            ]),
            currentUserId,
            score: 0
          });
          continue;
        }

        if (!room.viewerIsMember) continue;
        items.push({
          kind: 'room',
          id: room.id,
          label: room.name,
          detail: serverLabel || logo.name,
          serverId: instance.id,
          serverName,
          serverLogo: logo,
          score: 0
        });
      }

      if (
        store?.isAuthenticated &&
        store.realtimeSync.hasUsableProjection &&
        store.permissions.canStartDMs
      ) {
        for (const id of store.projection.users.keys()) {
          const user = store.projection.users.view(id);
          if (!user?.id || user.deleted || user.deactivated || directMessageUserIds.has(user.id))
            continue;
          items.push({
            kind: 'user',
            id: user.id,
            targetUserId: user.id,
            label: user.displayName || user.login,
            detail: [user.login ? `@${user.login}` : '', serverLabel].filter(Boolean).join(' · '),
            serverId: instance.id,
            serverName,
            participants: [user],
            searchTerms: [user.displayName, user.login],
            score: 0
          });
        }
      }
    }

    if (this.onNextUnread)
      items.push({
        kind: 'destination',
        id: 'next-unread',
        label: m('chat.notifications.next_unread_source'),
        detail: '',
        serverId: '',
        serverName: '',
        icon: 'icon-[uil--bell]',
        score: 0
      });
    items.push({
      kind: 'destination',
      id: 'notifications',
      label: m('ui.notifications'),
      detail: '',
      serverId: '',
      serverName: '',
      href: resolve('/chat/notifications'),
      icon: 'icon-[uil--bell]',
      score: 0
    });
    // Catalogue updates must not move keyboard selection to a different destination.
    const selected = this.filtered[this.selectedIndex];
    this.#allItems = items;
    const selectedIndex = selected
      ? this.filtered.findIndex(
          (item) =>
            item.serverId === selected.serverId &&
            item.kind === selected.kind &&
            item.id === selected.id
        )
      : -1;
    this.selectedIndex = selectedIndex >= 0 ? selectedIndex : 0;
  }

  async #loadMessageResults(search: string, requestId: number): Promise<void> {
    const instances = [...serverRegistry.servers];
    const resultsByServer: Record<string, QuickSwitcherItem[]> = {};
    const publish = (serverId: string, items: QuickSwitcherItem[]) => {
      if (!this.#messageSearch.isCurrent(requestId)) return;
      if (!serverRegistry.servers.some((instance) => instance.id === serverId)) return;
      const selected = this.#messageSearch.items[this.selectedIndex];
      resultsByServer[serverId] = items;
      const accumulated = Object.values(resultsByServer)
        .flat()
        .sort(
          (a, b) =>
            b.score - a.score ||
            (b.message?.createdAt ?? '').localeCompare(a.message?.createdAt ?? '') ||
            a.id.localeCompare(b.id)
        );
      if (!this.#messageSearch.replace(requestId, accumulated)) return;
      const preservedIndex = selected
        ? accumulated.findIndex(
            (item) => item.serverId === selected.serverId && item.id === selected.id
          )
        : -1;
      this.selectedIndex = preservedIndex >= 0 ? preservedIndex : 0;
    };

    const searches = instances.map(async (instance): Promise<QuickSwitcherItem[]> => {
      const store = serverRegistry.tryGetStore(instance.id);
      if (!store?.serverInfo.canConnect) return [];
      await serverUi(store).messageSearch.availability.ensureStatus();
      if (!serverUi(store).messageSearch.availability.available) return [];

      const serverName = store.serverInfo.name || instance.name || getHostname(instance.url);
      try {
        const page = await serverConnectionManager
          .getClient(instance.id)
          .getAPI(createMessageSearchAPI)
          .searchMessages({
            query: search,
            order: MessageSearchOrder.RELEVANCE,
            pageSize: 10
          });
        return page.results.map((message) => ({
          kind: 'message',
          id: message.id,
          label: message.body,
          detail: [
            message.actor ? accountNameToken(0) : undefined,
            message.roomName ? `#${message.roomName}` : null,
            serverName
          ]
            .filter(Boolean)
            .join(' · '),
          serverId: instance.id,
          serverName,
          message,
          score: message.relevanceScore
        }));
      } catch {
        return [];
      }
    });
    const boundedSearches = searches.map((promise) =>
      resolveWithin(promise, MESSAGE_SEARCH_SERVER_TIMEOUT_MS, [])
    );
    boundedSearches.forEach((promise, index) => {
      const serverId = instances[index]!.id;
      void promise.then(
        (items) => publish(serverId, items),
        () => publish(serverId, [])
      );
    });
    await Promise.all(boundedSearches);
    this.#messageSearch.finish(requestId);
  }

  #itemUrl(item: QuickSwitcherItem): string | undefined {
    if ((item.kind === 'destination' || item.kind === 'server') && item.href) return item.href;
    if (item.kind === 'dm' || item.kind === 'room') {
      return conversationPath(item.serverId, item.id);
    }
    if (item.kind === 'message' && item.message) {
      return buildMessageLinkPath(
        item.serverId,
        item.message.roomId,
        item.message.id,
        item.message.threadRootEventId
      );
    }
  }

  #isRecent(item: QuickSwitcherItem): boolean {
    const url = this.#itemUrl(item);
    return url !== undefined && recentQuickSwitcher.urls.includes(url);
  }
}

function getHostname(url: string): string {
  try {
    return new URL(url).hostname;
  } catch {
    return url;
  }
}

function resolveWithin<T>(promise: Promise<T>, timeoutMs: number, fallback: T): Promise<T> {
  return new Promise((resolve) => {
    let settled = false;
    const timeout = setTimeout(() => {
      settled = true;
      resolve(fallback);
    }, timeoutMs);
    void promise.then(
      (value) => {
        if (settled) return;
        settled = true;
        clearTimeout(timeout);
        resolve(value);
      },
      () => {
        if (settled) return;
        settled = true;
        clearTimeout(timeout);
        resolve(fallback);
      }
    );
  });
}
