import { onDestroy } from 'svelte';
import { SvelteMap } from 'svelte/reactivity';
import { orderVisibleItems } from '$lib/utils/orderVisibleItems';
import {
  createRoomDirectoryAPI,
  RoomArchiveFilter,
  RoomDirectoryScope
} from '@chatto/client/api/roomDirectory';
import {
  createAdminRoomLayoutAPI,
  type AdminRoomInfo,
  type AdminSidebarLinkInfo
} from '$lib/api/adminRoomLayout';
import { createQuery } from '$lib/query/client';
import { adminQueryKeys } from '$lib/query/admin';
import { useProjectionEvent } from '$lib/hooks';
import { serverUi } from '$lib/state/server/serverUi';
import type { ServerScope } from '$lib/state/server/scope.svelte';
import { createSessionGuard } from '$lib/state/server/sessionGuard.svelte';

type LayoutRoom = Pick<
  AdminRoomInfo,
  'name' | 'id' | 'description' | 'isUniversal' | 'isPrivate' | 'format'
>;
export type LayoutEntry =
  | { id: string; kind: 'room'; room: LayoutRoom; manageable: boolean }
  | { id: string; kind: 'link'; link: AdminSidebarLinkInfo };

export function reference(entry: LayoutEntry) {
  return { kind: entry.kind, id: entry.kind === 'room' ? entry.room.id : entry.link.id };
}

/** Group managers only see rooms in their own directory. Never install an admin mutation response in that view. */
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
  // reactive-escape-hatch: subscribe to the server-wide projection only while this editor needs it.
  $effect(() => {
    if (admin && enabled()) return ui.activateAdminRoomLayout();
  });
  const directory = scope.connection.getAPI(createRoomDirectoryAPI);
  const api = scope.connection.getAPI(createAdminRoomLayoutAPI);
  const group = $derived(navigation.roomGroups.find((g) => g.id === groupId()));
  const complete = $derived(store.groups.find((g) => g.id === groupId()));
  const archives = createQuery(() => {
    const id = groupId();
    return {
      queryKey: [...adminQueryKeys.root(scope), 'archived-rooms', id],
      enabled: enabled() && !admin,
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
      !admin &&
      (event.resource?.case === 'roomGroups' || event.resource?.case === 'rooms')
    )
      void archives.refetch();
  });
  const archived = $derived.by(() => {
    const rooms = admin ? complete?.rooms.filter((r) => r.archived) : archives.data;
    return (rooms ?? [])
      .map((room): LayoutEntry => ({
        kind: 'room',
        room,
        id: 'room:' + room.id,
        manageable: admin || ('canManageRoom' in room && room.canManageRoom === true)
      }))
      .sort((a, b) =>
        a.kind === 'room' && b.kind === 'room' ? a.room.name.localeCompare(b.room.name) : 0
      );
  });
  // Bridge the interval between a completed move and the next realtime layout snapshot.
  let order = $state.raw<{ source: typeof group; ids: string[] }>();
  const items = $derived.by(() => {
    if (admin)
      return (complete?.items ?? []).flatMap<LayoutEntry>((item) =>
        item.kind === 'link' ? [item] : item.room.archived ? [] : [{ ...item, manageable: true }]
      );
    const rooms = new SvelteMap(navigation.rooms.map((room) => [room.id, room]));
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
  async function refreshOrder() {
    if (admin) return store.refresh();
    const snapshot = session.snapshot(),
      id = groupId(),
      source = group;
    // A follow-up read is best effort. The projection still supplies the order.
    const current = await directory.getRoomGroup(id).catch(() => null);
    if (session.isCurrent(snapshot) && group === source && id === groupId() && current)
      order = { source, ids: current.items.map((item) => item.id) };
  }
  return {
    get items() {
      return items;
    },
    get archived() {
      return archived;
    },
    get loading() {
      return admin ? !store.initialized && !store.error : navigation.isInitialLoading;
    },
    get error() {
      return admin && !store.initialized ? store.error : null;
    },
    get loadingArchives() {
      return !admin && archives.isPending;
    },
    get archiveError() {
      return !admin && archives.data === undefined && archives.error;
    },
    get canCreate() {
      return !!group?.viewerCanCreateRoom;
    },
    get destinations() {
      return navigation.roomGroups.filter((g) => g.id !== groupId() && g.viewerCanManageGroup);
    },
    retry: () => store.refresh(),
    retryArchives: () => archives.refetch(),
    pendingMoves: store.pendingMoves,
    canSave(id: string) {
      return (
        scope.isCurrent() &&
        navigation.roomGroups.some((g) => g.id === id && g.viewerCanManageGroup)
      );
    },
    async move(id: string, item: LayoutEntry, before?: LayoutEntry) {
      try {
        await api.moveSidebarItem({
          item: reference(item),
          before: before ? reference(before) : undefined,
          groupId: id
        });
      } finally {
        if (mounted && scope.isCurrent() && enabled() && groupId() === id) await refreshOrder();
      }
    },
    refreshArchives() {
      if (!admin) void archives.refetch();
    }
  };
}
