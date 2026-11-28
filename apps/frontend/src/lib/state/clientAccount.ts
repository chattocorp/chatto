import {
  beginExplicitSignOutRedirect,
  cancelExplicitSignOutRedirect,
  ServerLogoutRejectedError,
  signOutServer
} from '@chatto/client/auth/signOut';
import { notifyLogout } from '$lib/auth/sessionChannel';
import { clearLastRoom } from '$lib/storage/lastRoom';
import { serverRegistry } from '$lib/client';

/**
 * Removes a server's push delivery to this device before leaving it. Loaded on
 * demand, so Web Push registration code stays out of the initial bundle.
 */
async function unsubscribePushBeforeLeaving(serverId: string): Promise<void> {
  const { unsubscribeBeforeLeaving } = await import('$lib/notifications/pushNotifications');
  await unsubscribeBeforeLeaving(serverId);
}

export interface ClientAccountNavigation {
  kind: 'hard' | 'soft';
  serverId?: string;
}

/** Coordinates user commands that cross the device-local catalogue and sessions. */
class ClientAccountCoordinator {
  /** Clear one session and return to that server's signed-out view. */
  async signOutCurrentServer(
    serverId: string,
    options?: { allSessions?: boolean }
  ): Promise<ClientAccountNavigation | null> {
    const server = serverRegistry.getServer(serverId);
    if (!server) return null;

    const origin = serverRegistry.isOriginServer(serverId);
    await unsubscribePushBeforeLeaving(serverId);
    if (origin) beginExplicitSignOutRedirect();
    try {
      if (options?.allSessions) await signOutServer(server, origin, options);
      else await signOutServer(server, origin);
    } catch (error) {
      if (options?.allSessions || error instanceof ServerLogoutRejectedError) {
        if (origin) cancelExplicitSignOutRedirect();
        throw error;
      }
      // A client can still discard local state when the server is unreachable.
    }
    clearLastRoom(serverId);

    if (origin) {
      serverRegistry.clearServerAuthentication(serverId);
      notifyLogout();
      return {
        kind: 'hard',
        serverId
      };
    }

    serverRegistry.clearServerAuthentication(serverId);
    return {
      kind: 'soft',
      serverId
    };
  }
}

export const clientAccount = new ClientAccountCoordinator();
