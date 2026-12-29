/**
 * The shared TanStack Query cache for snapshot-style server reads (ADR-062).
 *
 * Importing this module registers its purge and refresh functions with
 * {@link queryCaches}, so that server stores can scrub query data without
 * loading TanStack Query themselves. UI adapters bind their query functions
 * to {@link queryClient}.
 */

import { Code, ConnectError } from '@connectrpc/connect';
import {
  QueryCache,
  QueryClient,
  type InfiniteData,
  type QueryFilters,
  type QueryKey
} from '@tanstack/svelte-query';
import type { RoomSuspensionList } from '@chatto/client/api/rooms';
import { queryCaches } from './cacheRegistry';
import { serverQueryRoot } from './keys';
import { clearUserStores } from '@chatto/client/server/users';

const SERVER_QUERY_STALE_TIME_MS = 30_000;
const SERVER_QUERY_GC_TIME_MS = 5 * 60_000;

/** Identify the current permission recheck so superseded reads cannot end it. */
const permissionRefreshes = new Map<string, symbol>();

function retryServerQuery(failureCount: number, error: Error): boolean {
  if (
    error instanceof ConnectError &&
    [
      Code.InvalidArgument,
      Code.NotFound,
      Code.FailedPrecondition,
      Code.PermissionDenied,
      Code.Unauthenticated
    ].includes(error.code)
  ) {
    return false;
  }
  return failureCount < 1;
}

/** Shared in-memory cache for snapshot-style server reads. */
export const queryClient = new QueryClient({
  queryCache: new QueryCache({
    onError: (error, query) => {
      const [kind, serverId] = query.queryKey;
      if (
        kind === 'server' &&
        typeof serverId === 'string' &&
        (permissionRefreshes.has(serverId) ||
          (error instanceof ConnectError &&
            [Code.PermissionDenied, Code.NotFound, Code.Unauthenticated].includes(error.code)))
      ) {
        // TanStack normally keeps the last successful response on a refetch
        // error. A failed permission recheck or denied read must clear it.
        query.setState({ data: undefined, dataUpdatedAt: 0 });
      }
    }
  }),
  defaultOptions: {
    queries: {
      staleTime: SERVER_QUERY_STALE_TIME_MS,
      gcTime: SERVER_QUERY_GC_TIME_MS,
      refetchOnWindowFocus: false,
      retry: retryServerQuery
    },
    mutations: {
      retry: false
    }
  }
});

/** Match every admin query of one server, in any session. */
function isAdminQueryForServer(key: QueryKey, serverId: string): boolean {
  return key[0] === 'server' && key[1] === serverId && key[4] === 'admin';
}

/**
 * Remove private data that the viewer can no longer read.
 *
 * Cancel the reads first, so a late response cannot restore the data. Set the
 * data to `null` for mounted observers, then remove the cache entries.
 */
export function purgeQueries(filters: QueryFilters): void {
  void queryClient.cancelQueries(filters);
  queryClient.setQueriesData(filters, null);
  queryClient.removeQueries(filters);
}

/** Remove cached private responses when a server session is disposed. */
export function removeServerQueries(serverId: string): void {
  clearUserStores(serverId);
  permissionRefreshes.delete(serverId);
  for (const query of queryClient.getQueryCache().findAll({ queryKey: serverQueryRoot(serverId) }))
    query.reset();
  queryClient.removeQueries({ queryKey: serverQueryRoot(serverId) });
}

/** Keep authorized active data visible while replacing it with a fresh response.
 * Cancel old reads, discard inactive snapshots, and clear failed or offline checks.
 */
export async function refreshServerQueries(serverId: string): Promise<void> {
  const generation = Symbol();
  permissionRefreshes.set(serverId, generation);
  const filters = { queryKey: serverQueryRoot(serverId) };
  await queryClient.cancelQueries(filters);
  if (permissionRefreshes.get(serverId) !== generation) return;
  const queries = queryClient.getQueryCache().findAll(filters);
  // Active queries can load inactive row snapshots through fetchQuery. Clear
  // those dependencies first, so fresh loads cannot reuse or lose stale rows.
  for (const query of queries) if (!query.isActive()) query.reset();
  try {
    // Invalidate all keys before any read can reuse a cached dependency. Older
    // reads were cancelled above; share new reads started by other queries.
    await queryClient.invalidateQueries(
      { ...filters, refetchType: 'active' },
      { cancelRefetch: false }
    );
    if (permissionRefreshes.get(serverId) !== generation) return;
    // Invalidation does not wait for offline reads. Hide their unchecked data;
    // TanStack resumes the existing requests when the client reconnects.
    for (const query of queryClient.getQueryCache().findAll(filters)) {
      if (query.state.fetchStatus === 'paused') {
        query.setState({ data: undefined, dataUpdatedAt: 0 });
      }
    }
  } finally {
    if (permissionRefreshes.get(serverId) === generation) permissionRefreshes.delete(serverId);
  }
}

/** Refresh role and member snapshots after a public role event; retain other data. */
export function refreshRoleQueries(serverId: string): void {
  const filters = {
    predicate: (query: { queryKey: QueryKey }) => {
      const key = query.queryKey;
      return (
        key[0] === 'server' &&
        key[1] === serverId &&
        [
          'roles',
          'role',
          'role-members',
          'role-assignments',
          'role-permissions',
          'members',
          'member',
          'permission-tier'
        ].includes(String(key[5]))
      );
    }
  };
  // An event can arrive during the first query load. Cancel that older read
  // before invalidating so it cannot satisfy the refresh with pre-event data.
  void queryClient.cancelQueries(filters).then(() => queryClient.invalidateQueries(filters));
}

export function removeAdminQueries(serverId: string): void {
  void queryClient.resetQueries({
    predicate: (query) => isAdminQueryForServer(query.queryKey, serverId)
  });
}

/** Refresh active admin snapshots after effective privilege state changes. */
export function refreshAdminQueries(serverId: string): void {
  const filters = {
    predicate: (query: { queryKey: QueryKey }) => isAdminQueryForServer(query.queryKey, serverId)
  };
  // Cancel first loads too: invalidation alone can reuse a pending response
  // from before the privilege change.
  void queryClient
    .cancelQueries(filters)
    .then(() => queryClient.invalidateQueries({ ...filters, refetchType: 'active' }));
}

export function removeAdminUserQueries(serverId: string, userId: string): void {
  resetRoleAssignments(serverId);
  const isAdminUserQuery = (key: QueryKey): boolean =>
    isAdminQueryForServer(key, serverId) &&
    (key[5] === 'members' ||
      key[5] === 'role-members' ||
      (key[5] === 'member' && key[6] === userId) ||
      (key[5] === 'user-permissions' && key[6] === userId));
  const isMemberListQuery = (key: QueryKey): boolean =>
    isAdminUserQuery(key) &&
    ((key[5] === 'members' && key[6] !== 'row') || key[5] === 'role-members');
  const isDeletedUserSnapshot = (key: QueryKey): boolean =>
    isAdminUserQuery(key) &&
    (key[5] === 'member' ||
      key[5] === 'user-permissions' ||
      (key[5] === 'members' && key[6] === 'row' && key[7] === userId));

  queryClient.setQueriesData<InfiniteData<RoomSuspensionList, number>>(
    {
      predicate: (query) =>
        isAdminQueryForServer(query.queryKey, serverId) && query.queryKey[5] === 'suspensions'
    },
    (data) =>
      data
        ? {
            ...data,
            pages: data.pages.map((page) => ({
              ...page,
              suspensions: page.suspensions.map((ban) => ({
                ...ban,
                user: ban.userId === userId || ban.user?.id === userId ? null : ban.user,
                moderator:
                  ban.moderatorId === userId || ban.moderator?.id === userId ? null : ban.moderator
              }))
            }))
          }
        : data
  );

  // Cancel older pages before scrubbing; a late response must not restore PII.
  void queryClient.cancelQueries({ predicate: (query) => isMemberListQuery(query.queryKey) });
  queryClient.setQueriesData<{
    pages: Array<{ users: Array<{ id: string }> }>;
    pageParams: unknown[];
  }>({ predicate: (query) => isMemberListQuery(query.queryKey) }, (data) =>
    data
      ? {
          ...data,
          pages: data.pages.map((page) => ({
            ...page,
            users: page.users.filter((user) => user.id !== userId)
          }))
        }
      : data
  );
  queryClient.setQueriesData({ predicate: (query) => isDeletedUserSnapshot(query.queryKey) }, null);
  queryClient.removeQueries({
    predicate: (query) => isDeletedUserSnapshot(query.queryKey)
  });
  void queryClient.invalidateQueries({
    predicate: (query) => isMemberListQuery(query.queryKey)
  });
}

function permissionTierScope(key: QueryKey): { roomId?: unknown; groupId?: unknown } | null {
  if (key[5] !== 'permission-tier') return null;
  const scope = key[6];
  return scope && typeof scope === 'object' ? scope : null;
}

/** Refresh group details and matrix scope order; purge groups removed from the viewer projection. */
export function reconcileAdminRoomGroupQueries(
  serverId: string,
  visibleGroupIds: readonly string[]
): void {
  // Matrices and the management list follow group order. Cancel older reads,
  // including pending first loads, and start their replacements in the same turn.
  const groupLists = {
    predicate: (query: { queryKey: QueryKey }) =>
      isAdminQueryForServer(query.queryKey, serverId) &&
      ['user-permissions', 'role-permissions', 'room-groups'].includes(String(query.queryKey[5]))
  };
  void queryClient.cancelQueries(groupLists);
  void queryClient.invalidateQueries(groupLists);

  const visible = new Set(visibleGroupIds);
  const isRemovedGroupPermissions = (key: QueryKey): boolean => {
    if (!isAdminQueryForServer(key, serverId)) return false;
    const groupId = permissionTierScope(key)?.groupId;
    return typeof groupId === 'string' && !visible.has(groupId);
  };
  const groupQueries = queryClient.getQueryCache().findAll({
    predicate: (query) =>
      isAdminQueryForServer(query.queryKey, serverId) &&
      (query.queryKey[5] === 'room-group' ||
        (query.queryKey[5] === 'room-group-layout' && !visible.has(String(query.queryKey[6]))))
  });

  for (const query of groupQueries) {
    const groupId = query.queryKey[6];
    if (typeof groupId !== 'string') continue;
    if (visible.has(groupId)) {
      void queryClient.invalidateQueries({ queryKey: query.queryKey, exact: true });
      continue;
    }

    void queryClient.cancelQueries({ queryKey: query.queryKey, exact: true });
    queryClient.setQueryData(query.queryKey, null);
    void queryClient.invalidateQueries({ queryKey: query.queryKey, exact: true });
  }

  // Permission matrices can outlive their detail query, so scrub them independently.
  purgeQueries({ predicate: (query) => isRemovedGroupPermissions(query.queryKey) });
}

// A viewer can lose just one assignment scope without losing server authority.
// Do not keep a cached roster visible during the recheck, even when offline.
export function resetRoleAssignments(serverId: string): void {
  void queryClient.resetQueries({
    predicate: ({ queryKey }) =>
      isAdminQueryForServer(queryKey, serverId) && queryKey[5] === 'role-assignments'
  });
}

queryCaches.server = {
  resetRoleAssignments,
  remove: removeServerQueries,
  refresh: refreshServerQueries,
  removeAdmin: removeAdminQueries,
  refreshAdmin: refreshAdminQueries,
  refreshRoles: refreshRoleQueries,
  removeProfile(serverId, userId) {
    purgeQueries({
      queryKey: serverQueryRoot(serverId),
      predicate: ({ queryKey }) => queryKey[4] === 'user' && queryKey[5] === userId
    });
  },
  removeAdminUser: removeAdminUserQueries,
  refreshRoomLayouts(serverId) {
    const filters = {
      predicate: (query: { queryKey: QueryKey }) =>
        isAdminQueryForServer(query.queryKey, serverId) &&
        ['room-group-layout', 'room-groups'].includes(String(query.queryKey[5]))
    };
    // Cancel even a pending first load. It can predate the event cursor.
    // Start the replacement in the same turn so waiting saves can join it.
    void queryClient.cancelQueries(filters);
    void queryClient.invalidateQueries(filters);
  },
  reconcileAdminRoomGroups: reconcileAdminRoomGroupQueries
};
