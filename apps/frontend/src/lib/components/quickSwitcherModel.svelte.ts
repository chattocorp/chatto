import { hasFormatIcon } from '$lib/render/roomIcon';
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
import { useDebounce } from '$lib/hooks/useDebounce.svelte';
import { startDMWith } from '$lib/dm/startDM';
import { RoomFormat } from '@chatto/api-types/api/v1/rooms_pb';
import { openCallRoom } from '$lib/navigation/joinRoomCall';
import { conversationPath } from '$lib/navigation/conversationPath';
import { m } from '$lib/i18n/messages';
import { buildMessageLinkPath } from '$lib/chatLinks';
import { segmentToServerId, serverIdToSegment } from '$lib/navigation';
import {
  buildDirectMessagePresentation,
  type UserAvatarUserView
} from '@chatto/client/timeline/users';
import { directMessageLabels } from '$lib/render/directMessageLabels';
import { listedRoom, roomLabels, roomNameById } from '$lib/render/roomName';
import { roomDisplayName } from '@chatto/client/server/rooms';
import { quickSwitcher } from '$lib/state/globals.svelte';
import { recentQuickSwitcher } from '$lib/state/recentQuickSwitcher.svelte';
import { serverRegistry, serverConnectionManager } from '$lib/client';
import { isNavigationVisibleRoom } from '$lib/state/server/navigation';
import { page } from '$app/state';
import { getLocale } from '$lib/i18n/runtime';
import { searchName, type RoomMatch } from '$lib/roomSearch';
import {
  scoreItem,
  discoverRooms,
  indexDirectories,
  type SwitcherDirectory
} from './quickSwitcherSearch';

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
  /** Channel format of a room result or a message location. */
  roomFormat?: RoomFormat;
  /** Private rooms and conversations use distinct icons. */
  roomIsPrivate?: boolean;
  roomIsConversation?: boolean;
  participants?: QuickSwitcherAvatarUser[];
  currentUserId?: string;
  targetUserId?: string;
  /** Participant names and logins used for matching without changing the row label. */
  searchTerms?: string[];
  href?: string;
  icon?: string;
  message?: MessageSearchResult;
  discovery?: { match: RoomMatch; membership: string };
  roomSearch?: string;
  score: number;
};

// Sorting and headings must agree even when room and conversation names interleave.
function section(item: QuickSwitcherItem) {
  return item.roomIsConversation ? 'conversation' : item.kind;
}

const SEARCH_DEBOUNCE_MS = 200;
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
  #directories = $state.raw<SwitcherDirectory[]>([]);
  // Lazy: the empty palette, # alone and message searches do not build a room index.
  #indexed = $derived(indexDirectories(this.#directories));
  #collator = $derived(new Intl.Collator(getLocale()));
  #catalogLoading = $state(false);
  #messageSearch = new SearchChannel<QuickSwitcherItem>();
  #messageSearchServerKey = '';

  constructor(private readonly onNextUnread?: () => Promise<void> | undefined) {
    onDestroy(() => this.deactivate());
  }

  kindLabels = $derived<Record<ReturnType<typeof section>, string>>({
    conversation: m('common.group_conversation'),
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
      const kindOrder: Record<ReturnType<typeof section>, number> = {
        destination: 0,
        server: 1,
        room: 2,
        conversation: 3,
        dm: 4,
        user: 5,
        message: 6
      };
      rest.sort(
        (a, b) => kindOrder[section(a)] - kindOrder[section(b)] || a.label.localeCompare(b.label)
      );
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
    scored.sort((a, b) => b.score - a.score);
    const own = scored.filter((item) => item.kind !== 'user');
    const current = page.params.serverId ? segmentToServerId(page.params.serverId) : null;
    const { suggestions, more } = discoverRooms(
      query,
      this.#indexed,
      current,
      own.filter((item) => item.kind === 'room'),
      this.#collator
    );
    const multiple = serverRegistry.servers.length > 1;
    for (const { server, room, match } of suggestions) {
      own.push({
        kind: 'room',
        id: room.id,
        label: room.name,
        roomFormat: room.format,
        roomIsPrivate: room.isPrivate,
        serverId: server.serverId,
        serverName: server.logo.name,
        serverLogo: server.logo,
        detail: multiple ? server.logo.name : '',
        score: 0,
        discovery: {
          match,
          membership: room.viewerInvitation
            ? m('room.directory.invited')
            : room.memberCount !== undefined
              ? m('room.join.member_count', { count: room.memberCount })
              : ''
        }
      });
    }
    if (more) {
      own.push({
        kind: 'destination',
        id: 'room-search',
        icon: 'icon-[uil--search]',
        serverId: more.serverId,
        serverName: more.logo.name,
        detail: multiple ? more.logo.name : '',
        score: 0,
        label: multiple
          ? m('quick_switcher.show_all_in_rooms_server', { server: '{name}' })
          : m('quick_switcher.show_all_in_rooms'),
        roomSearch: searchName(raw)
      });
    }
    return [...own, ...scored.filter((item) => item.kind === 'user')];
  });

  get loading(): boolean {
    return this.query.trim().startsWith('?') ? this.#messageSearch.loading : this.#catalogLoading;
  }

  activate(): void {
    this.query = '';
    this.selectedIndex = 0;
    this.#allItems = [];
    this.#directories = [];
    this.#catalogLoading = false;
    this.#messageSearch.fence();
  }

  deactivate(): void {
    this.#allItems = [];
    this.#directories = [];
    this.#catalogLoading = false;
    this.#messageSearch.fence();
  }

  setQuery(raw: string): void {
    this.query = raw;
    this.selectedIndex = 0;

    this.#scheduleMessageSearch(raw);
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

    if (item.roomSearch) {
      await goto(
        resolve('/chat/[serverId]/rooms', { serverId: serverIdToSegment(item.serverId) }),
        { state: { roomSearch: item.roomSearch } }
      );
      return;
    }
    const url = this.#itemUrl(item);
    if (!url) return;
    if (item.kind !== 'message') recentQuickSwitcher.record(url);
    if (item.kind === 'room' && !item.discovery) {
      const store = serverRegistry.tryGetStore(item.serverId);
      const entry = store?.projection.rooms.get(item.id);
      if (
        store?.isAuthenticated &&
        entry?.viewerState?.isMember &&
        entry.room?.format === RoomFormat.CALL
      ) {
        await openCallRoom(
          {
            serverId: item.serverId,
            store,
            isCurrent: () => serverRegistry.tryGetStore(item.serverId) === store
          },
          item.id
        );
        return;
      }
    }
    await goto(resolve(url as '/'));
  }

  sections = $derived.by(() => {
    const sections: { title: string | null; start: number; items: QuickSwitcherItem[] }[] = [];
    for (const [index, item] of this.filtered.entries()) {
      const title = this.#groupHeader(index);
      if (!index || title || item.roomSearch) sections.push({ title, start: index, items: [] });
      sections.at(-1)!.items.push(item);
    }
    return sections;
  });

  #groupHeader(index: number): string | null {
    const item = this.filtered[index];
    if (!item) return null;
    const previous = index > 0 ? this.filtered[index - 1] : null;
    if (this.query.trim()) {
      if (item.discovery && !previous?.discovery) return m('chat.overview.rooms_to_join');
      return item.kind === 'user' && previous?.kind !== 'user' ? this.kindLabels.user : null;
    }
    const recent = this.#isRecent(item);
    const previousRecent = previous ? this.#isRecent(previous) : false;

    if (recent) return previousRecent ? null : m('quick_switcher.recent');
    if (previous && !previousRecent && section(previous) === section(item)) return null;
    return this.kindLabels[section(item)];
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
      void (store && serverUi(store).navigation.roomGroups);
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

  #loadCatalog(): void {
    const instances = serverRegistry.servers;
    const multiInstance = instances.length > 1;
    const items: QuickSwitcherItem[] = [];
    const directories: SwitcherDirectory[] = [];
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

      const navigation = store && serverUi(store).navigation;
      const rooms = navigation?.rooms ?? [];
      if (
        store?.isAuthenticated &&
        store.realtimeSync.hasUsableProjection &&
        navigation &&
        !navigation.isInitialLoading
      ) {
        directories.push({
          serverId: instance.id,
          logo,
          groups: navigation.roomGroups,
          get rooms() {
            return rooms
              .filter((room) => room.type === RoomKind.CHANNEL)
              .map((room) => ({
                ...room,
                archived: false,
                name: roomDisplayName(room, currentUserId, roomLabels)
              }));
          }
        });
      }
      for (const room of rooms) {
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
          roomFormat: room.format,
          roomIsPrivate: room.isPrivate,
          roomIsConversation: room.isConversation,
          kind: 'room',
          id: room.id,
          label: roomDisplayName(room, currentUserId, roomLabels),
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
    this.#directories = directories;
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
        return page.results.map((message) => {
          const roomFormat = store.projection.rooms.get(message.roomId)?.room?.format;
          const roomEntry = listedRoom(serverUi(store).navigation, message.roomId);
          const roomName =
            message.roomName || roomEntry
              ? roomNameById(serverUi(store).navigation, message.roomId, message.roomName)
              : '';
          return {
            kind: 'message',
            roomFormat,
            id: message.id,
            label: message.body,
            detail: [
              message.actor ? accountNameToken(0) : undefined,
              roomName && !hasFormatIcon(roomFormat)
                ? roomEntry?.isPrivate
                  ? roomName
                  : `#${roomName}`
                : null,
              serverName
            ]
              .filter(Boolean)
              .join(' · '),
            serverId: instance.id,
            serverName,
            message,
            score: message.relevanceScore
          };
        });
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
