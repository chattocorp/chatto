import { createUserAPI } from '@chatto/client/api/users';
import { createQuery } from '$lib/query/client';
import { profileDetailsKey } from '$lib/query/keys';
import { useServerScope } from '$lib/state/servers/scope.svelte';

/**
 * Shared read of a profile's roles, account age, and verified identities. The
 * Profile Card and Profile View use one cache entry per user and session, and
 * stale data stays visible during a refresh.
 */
export function useProfileDetails(getUserId: () => string) {
  const scope = useServerScope();
  return createQuery(() => {
    const userId = getUserId();
    return {
      queryKey: profileDetailsKey(scope, userId),
      queryFn: ({ signal }) =>
        scope.connection.getAPI(createUserAPI).getProfileDetails(userId, signal),
      enabled: !!userId,
      retry: false
    };
  });
}
