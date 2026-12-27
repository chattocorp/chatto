/** Session-scoped reads for role assignment screens. Local events are private
 * to the assignee, so also recheck other managers' changes on focus. */
import { createLocalRoleAPI, type LocalRoleTarget } from '@chatto/client/api/localRoles';
import { createRoleAPI } from '@chatto/client/api/roles';
import { createQuery, queryClient } from './client';
import { adminQueryKeys } from './admin';
import type { ServerScope } from '$lib/state/server/scope.svelte';

export const localRead = {
  gcTime: 0,
  refetchOnMount: 'always',
  refetchOnWindowFocus: 'always',
  retry: false
} as const;

/** Probe only the target's assignment access. Management reads may be forbidden. */
export function localRoleAccess(scope: ServerScope, getTarget: () => LocalRoleTarget | null) {
  return createQuery(() => {
    const target = getTarget();
    return {
      ...localRead,
      queryKey: [...adminQueryKeys.localRoles(scope), 'access', target],
      enabled: !!target && !!scope.store.serverInfo?.supportsScopedRoleAssignments,
      queryFn: async ({ signal }) => {
        await scope.connection
          .getAPI(createLocalRoleAPI)
          .listLocalRoleAssignments({ target: target! }, { limit: 1, offset: 0 }, { signal });
        return true;
      }
    };
  });
}

/** Only public metadata, including for viewers without role.manage. */
export function localRoleCatalog(scope: ServerScope) {
  return createQuery(() => ({
    ...localRead,
    queryKey: [...adminQueryKeys.localRoles(scope), 'catalog'],
    queryFn: ({ signal }) => scope.connection.getAPI(createRoleAPI).listRoles({ signal })
  }));
}

/** Cancel pre-command reads even if the submitting component has closed. */
export async function refreshLocalRoles(scope: ServerScope) {
  const queryKey = adminQueryKeys.localRoles(scope);
  await queryClient.cancelQueries({ queryKey });
  await queryClient.invalidateQueries({ queryKey });
  void queryClient.invalidateQueries({ queryKey: adminQueryKeys.userPermissionsRoot(scope) });
}
