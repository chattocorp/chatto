import { beforeNavigate } from '$app/navigation';
import { onDestroy } from 'svelte';
import type { ServerScope } from '$lib/state/servers/scope.svelte';
import type { ServerConnection } from '@chatto/client/server/serverConnection';

/** The server and viewer captured when an email operation begins. */
export type EmailActionScope = {
  serverId: string;
  connection: ServerConnection;
  userId: string;
  navigationGeneration: number;
};

/** Register the email action fence during component initialisation. */
export function createEmailActionGuard(
  serverScope: Pick<ServerScope, 'serverId' | 'connection' | 'isCurrent'>,
  getViewerUserId: () => string
) {
  let componentActive = true;
  let navigationGeneration = 0;

  beforeNavigate(() => {
    navigationGeneration += 1;
  });
  onDestroy(() => {
    componentActive = false;
    navigationGeneration += 1;
  });

  function emailActionScope(): EmailActionScope {
    return {
      serverId: serverScope.serverId,
      connection: serverScope.connection,
      userId: getViewerUserId(),
      navigationGeneration
    };
  }

  function isCurrentEmailScope(scope: EmailActionScope): boolean {
    return serverScope.isCurrent() && scope.userId !== '' && scope.userId === getViewerUserId();
  }

  function isCurrentEmailContext(scope: EmailActionScope): boolean {
    return componentActive && isCurrentEmailScope(scope);
  }

  function isCurrentEmailAction(scope: EmailActionScope): boolean {
    return isCurrentEmailContext(scope) && scope.navigationGeneration === navigationGeneration;
  }

  // Reconcile server data in the current scope, update local state while
  // mounted, and perform action feedback only before another navigation.
  return { emailActionScope, isCurrentEmailScope, isCurrentEmailContext, isCurrentEmailAction };
}
