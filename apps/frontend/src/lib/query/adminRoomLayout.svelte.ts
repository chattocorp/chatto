import { onDestroy } from 'svelte';
import { createAdminRoomLayoutAPI } from '$lib/api/adminRoomLayout';
import type { ServerScope } from '$lib/state/servers/scope.svelte';
import { createSessionGuard } from '$lib/state/servers/sessionGuard.svelte';
import { adminQueryKeys } from './admin';
import { createQuery, queryClient } from './client';

/** Bind the complete management snapshot and its commands to one mounted server scope. */
export function adminRoomLayout(scope: ServerScope) {
  let mounted = true;
  onDestroy(() => {
    mounted = false;
  });
  const api = scope.connection.getAPI(createAdminRoomLayoutAPI);
  const session = createSessionGuard(scope);
  const filters = { queryKey: adminQueryKeys.roomGroups(scope), exact: true };
  const query = createQuery(() => ({
    ...filters,
    enabled: scope.store.permissions.canManageRooms,
    queryFn: ({ signal }) => api.listRoomGroups({ signal })
  }));

  /** A create must wait for the displayed snapshot, including a replacement event read. */
  async function refresh() {
    if (!mounted || !scope.isCurrent()) return;
    await queryClient.invalidateQueries(filters);
    while (queryClient.isFetching(filters)) {
      await queryClient.refetchQueries(filters, { cancelRefetch: false });
    }
  }

  return {
    get groups() {
      return query.data ?? [];
    },
    get initialized() {
      return query.data != null;
    },
    get error() {
      return query.error;
    },
    refresh,
    async move(groupId: string, beforeGroupId?: string) {
      const snapshot = session.snapshot();
      const groups = await api.moveRoomGroup({ groupId, beforeGroupId });
      if (!mounted || !session.isCurrent(snapshot)) return;
      await queryClient.cancelQueries(filters);
      if (mounted && session.isCurrent(snapshot))
        queryClient.setQueryData(filters.queryKey, groups);
    },
    async createGroup(name: string) {
      const snapshot = session.snapshot();
      const group = await api.createRoomGroup({ name });
      if (mounted && session.isCurrent(snapshot)) await refresh();
      return group;
    },
    async deleteGroup(id: string) {
      const snapshot = session.snapshot();
      await api.deleteRoomGroup(id);
      if (mounted && session.isCurrent(snapshot)) await refresh();
    }
  };
}

/** The editor reads query state and sends named commands through this adapter. */
export type AdminRoomLayout = ReturnType<typeof adminRoomLayout>;
