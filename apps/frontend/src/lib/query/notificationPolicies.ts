/** Shared policy snapshots and partial writes for the matrix and room shortcuts. */
import {
  createNotificationAPI,
  notificationPolicyScopeKey,
  type NotificationPolicyScope,
  type NotificationPolicyPatch,
  type ScopedNotificationPolicy
} from '@chatto/client/api/notifications';
import type { ServerScope } from '$lib/state/servers/scope.svelte';
import { createQuery, queryClient } from '$lib/query/client';
import { settingsQueryKeys } from '$lib/query/settings';

/** Read only the visible scopes. Keep the cache scoped to this server and session. */
export function createNotificationPoliciesQuery(
  serverScope: ServerScope,
  getScopes: () => NotificationPolicyScope[]
) {
  return createQuery(() => {
    const connection = serverScope.connection;
    const scopes = getScopes();
    return {
      queryKey: settingsQueryKeys.notificationPolicies(
        serverScope,
        scopes.map(notificationPolicyScopeKey)
      ),
      queryFn: async ({ signal }) => {
        const policies = await connection
          .getAPI(createNotificationAPI)
          .batchGetNotificationPolicies(scopes, { signal });
        return Object.fromEntries(
          policies.map((policy) => [notificationPolicyScopeKey(policy.scope), policy])
        ) as Record<string, ScopedNotificationPolicy>;
      },
      refetchOnMount: 'always' as const,
      // A changed visible scope list must not retain policies for lost rooms.
      gcTime: 0
    };
  });
}

/** A reset while saving must never repopulate the cleared cache. */
export async function saveNotificationPolicy(
  serverScope: ServerScope,
  scope: NotificationPolicyScope,
  patch: NotificationPolicyPatch,
  isCurrent: () => boolean
): Promise<void> {
  const connection = serverScope.connection;
  const queryRoot = settingsQueryKeys.notificationPoliciesRoot(serverScope);
  const updated = await connection
    .getAPI(createNotificationAPI)
    .updateScopedNotificationPolicy(scope, patch);
  if (!isCurrent()) return;
  // An older read cannot replace the updated cell or its inherited values.
  await queryClient.cancelQueries({ queryKey: queryRoot });
  if (!isCurrent()) return;
  const key = notificationPolicyScopeKey(updated.scope);
  queryClient.setQueriesData<Record<string, ScopedNotificationPolicy>>(
    { queryKey: queryRoot },
    (current) => (current?.[key] ? { ...current, [key]: updated } : current)
  );
  await queryClient.invalidateQueries(
    { queryKey: queryRoot, refetchType: 'active' },
    { cancelRefetch: false }
  );
}
