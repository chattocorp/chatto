import { onDestroy } from 'svelte';
import { Code, isConnectCode } from '@chatto/client/api/connect';
import { SvelteMap } from 'svelte/reactivity';
import { orderVisibleItems } from '$lib/utils/orderVisibleItems';
import {
  createRoomDirectoryAPI,
  RoomArchiveFilter,
  RoomDirectoryScope
} from '@chatto/client/api/roomDirectory';
import {
  createAdminRoomLayoutAPI,
  type AdminRoomGroup,
  type AdminRoomInfo,
  type AdminSidebarLinkInfo
} from '$lib/api/adminRoomLayout';
import { createQuery, queryClient } from '$lib/query/client';
import { adminQueryKeys } from '$lib/query/admin';
import { useProjectionEvent } from '$lib/hooks';
import { serverUi } from '$lib/state/servers/serverUi';
import type { ServerScope } from '$lib/state/servers/scope.svelte';
import { createSessionGuard } from '$lib/state/servers/sessionGuard.svelte';

type LayoutRoom = Pick<
  AdminRoomInfo,
  'name' | 'id' | 'description' | 'isUniversal' | 'isPrivate' | 'format'
>;
export type LayoutEntry =
  | { id: string; kind: 'room'; room: LayoutRoom; manageable: boolean }
  | { id: string; kind: 'link'; link: AdminSidebarLinkInfo };

function reference(entry: LayoutEntry) {
  return { kind: entry.kind, id: entry.kind === 'room' ? entry.room.id : entry.link.id };
}

type Snapshot = { group: AdminRoomGroup | null; legacy: boolean };

/** Management snapshots can include private rooms outside navigation. Keep them route-local. */
export function roomGroupLayout(scope: ServerScope, groupId: () => string, enabled: () => boolean) {
  let mounted = true;
  onDestroy(() => {
    mounted = false;
  });
  const ui = serverUi(scope.store);
  const session = createSessionGuard(scope);
  const admin = $derived(scope.store.permissions.canManageRooms);
  const navigation = ui.navigation;
  const store = ui.adminRoomLayout;
  const directory = scope.connection.getAPI(createRoomDirectoryAPI);
  const api = scope.connection.getAPI(createAdminRoomLayoutAPI);
  const group = $derived(navigation.roomGroups.find((g) => g.id === groupId()));
  const layout = createQuery(() => {
    const id = groupId();
    const supported = scope.store.serverInfo.supportsRoomGroupLayout;
    return {
      queryKey: adminQueryKeys.roomGroupLayout(scope, id),
      enabled: enabled(),
      queryFn: async ({ signal }): Promise<Snapshot> => {
        if (supported !== false) {
          try {
            const group = await api.getRoomGroupLayout(id, {
              signal,
              minimumCursor: scope.store.latestEventCursor
            });
            return { group, legacy: false };
          } catch (error) {
            if (!isConnectCode(error, Code.Unimplemented)) throw error;
          }
        }
        // Only older servers use the directory or the server-wide management list.
        if (!admin) return { group: null, legacy: true };
        const group = (await api.listRoomGroups()).find((g) => g.id === id);
        if (!group) throw new Error('Room group missing from layout');
        return { group, legacy: true };
      },
      gcTime: 0,
      staleTime: 0,
      refetchOnMount: 'always' as const
    };
  });
  const complete = $derived(layout.data?.group);
  const legacy = $derived(layout.data?.legacy === true);
  const limited = $derived(legacy && !complete);
  const rooms = $derived(new SvelteMap(navigation.rooms.map((room) => [room.id, room])));
  const archives = createQuery(() => {
    const id = groupId();
    return {
      queryKey: [...adminQueryKeys.root(scope), 'archived-rooms', id],
      enabled: enabled() && legacy,
      queryFn: async ({ signal }) =>
        (
          await directory.listRooms(RoomDirectoryScope.CHANNELS, {
            archiveFilter: RoomArchiveFilter.ARCHIVED,
            signal
          })
        ).filter((room) => room.groupId === id),
      gcTime: 0,
      refetchOnMount: 'always' as const
    };
  });
  useProjectionEvent((event) => {
    if (
      enabled() &&
      legacy &&
      (event.resource?.case === 'roomGroups' || event.resource?.case === 'rooms')
    )
      void archives.refetch();
  });
  // Legacy navigation contains only active rooms. Even a server-wide list
  // needs the archived directory's explicit room permissions.
  const archiveHints = $derived(
    new SvelteMap(archives.data?.map((room) => [room.id, room.canManageRoom]))
  );
  function manageable(item: { room: AdminRoomInfo; manageable?: boolean }) {
    if (!legacy) return item.manageable === true;
    if (item.room.archived) return archiveHints.get(item.room.id) === true;
    return rooms.get(item.room.id)?.viewerCanManageRoom === true;
  }
  const archived = $derived.by(() => {
    const rows = limited
      ? (archives.data ?? []).map((room): LayoutEntry => ({
          kind: 'room',
          room,
          id: 'room:' + room.id,
          manageable: room.canManageRoom === true
        }))
      : (complete?.items ?? []).flatMap<LayoutEntry>((item) =>
          item.kind === 'room' && item.room.archived
            ? [{ ...item, manageable: manageable(item) }]
            : []
        );
    return rows.sort((a, b) =>
      a.kind === 'room' && b.kind === 'room' ? a.room.name.localeCompare(b.room.name) : 0
    );
  });
  // Bridge the interval between a completed move and the next realtime layout snapshot.
  let order = $state.raw<{ source: typeof group; ids: string[] }>();
  const items = $derived.by(() => {
    if (!limited)
      return (complete?.items ?? []).flatMap<LayoutEntry>((item) =>
        item.kind === 'link'
          ? [item]
          : item.room.archived
            ? []
            : [{ ...item, manageable: manageable(item) }]
      );
    const active = (group?.items ?? []).flatMap<LayoutEntry>((item) => {
      if (item.type === 'link') return [{ kind: 'link', link: item.link, id: item.id }];
      const room = rooms.get(item.roomId);
      return room
        ? [{ id: item.id, kind: 'room', room, manageable: room.viewerCanManageRoom }]
        : [];
    });
    if (!order || order.source !== group) return active;
    return orderVisibleItems(active, order.ids);
  });
  function refresh() {
    if (!enabled() || !mounted || !scope.isCurrent()) return;
    void layout.refetch();
    if (legacy) void archives.refetch();
  }
  return {
    get items() {
      return items;
    },
    get archived() {
      return archived;
    },
    get loading() {
      return (!layout.data && !layout.error) || (limited && navigation.isInitialLoading);
    },
    get error() {
      return layout.data ? null : layout.error;
    },
    get loadingArchives() {
      return limited && archives.isPending;
    },
    get archiveError() {
      return limited && archives.data === undefined && archives.error;
    },
    get canCreate() {
      return complete?.canCreateRoom ?? (limited && !!group?.viewerCanCreateRoom);
    },
    get destinations() {
      return navigation.roomGroups.filter((g) => g.id !== groupId() && g.viewerCanManageGroup);
    },
    refresh,
    retry: refresh,
    retryArchives: () => archives.refetch(),
    pendingMoves: store.pendingMoves,
    canSave(id: string) {
      return (
        scope.isCurrent() &&
        navigation.roomGroups.some((g) => g.id === id && g.viewerCanManageGroup)
      );
    },
    async move(id: string, item: LayoutEntry, before?: LayoutEntry, destination = id) {
      const snapshot = session.snapshot();
      const key = adminQueryKeys.roomGroupLayout(scope, id);
      const current = () => mounted && session.isCurrent(snapshot) && enabled() && groupId() === id;
      let ids: string[] | undefined;
      try {
        ids = await api.moveSidebarItem({
          item: reference(item),
          before: before ? reference(before) : undefined,
          groupId: destination
        });
      } catch (error) {
        if (current()) refresh();
        throw error;
      }
      if (!current()) return;
      if (destination !== id)
        void queryClient.invalidateQueries({
          queryKey: adminQueryKeys.roomGroupLayout(scope, destination)
        });
      if (limited) {
        const source = group;
        const saved = await directory.getRoomGroup(id).catch(() => null);
        if (current() && group === source && saved)
          order = { source, ids: saved.items.map((row) => row.id) };
        return;
      }
      // Only adopt order, never metadata or authority from a command. The layout
      // event refreshes both groups at its cursor even if the sidebar did not change.
      const interrupted = layout.isFetching;
      await queryClient.cancelQueries({ queryKey: key });
      if (!current()) return;
      queryClient.setQueryData<Snapshot>(key, (previous) => {
        if (!previous?.group) return previous;
        const items =
          destination !== id
            ? previous.group.items.filter((row) => row.id !== item.id)
            : orderVisibleItems(previous.group.items, ids ?? []);
        return {
          ...previous,
          group: {
            ...previous.group,
            items,
            rooms: items.flatMap((row) => (row.kind === 'room' ? [row.room] : []))
          }
        };
      });
      // A cursor-bound event read may already have started while the write was in flight.
      if (interrupted || !ids) refresh();
    }
  };
}
