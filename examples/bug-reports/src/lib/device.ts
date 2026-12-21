/** Device lifetime of the single Chatto registration. The SDK owns token storage and renewal. */
import '@chatto/client/svelte';
import { createClient, type ChattoClient } from '@chatto/client';
import { emptyServerSession, type RegisteredServer } from '@chatto/client/server/sessions';
import { persistedBearerSession } from '@chatto/client/auth/bearerSession';
import { signOutServer } from '@chatto/client/auth/signOut';
import { serverStorageKey } from '@chatto/client/storage/serverStorage';
import { clientIdentity } from './oauth';
import { serverOrigin } from './config';
import type { Login } from './signIn';

/** Expired access tokens are renewable. Only the server can reject the refresh grant. */
export function restoreState(records: RegisteredServer[], clientId: string) {
  if (!records.length) return 'signedOut';
  const [record] = records;
  if (
    records.length !== 1 ||
    record.url !== serverOrigin ||
    record.oauthClientId !== clientId ||
    !record.token ||
    !record.refreshToken ||
    record.reauthRequiredAt !== null
  )
    return 'expired';
  return record;
}

/** Release credentials through the registry before removing its empty sign-out markers. */
function forget(client: ChattoClient, explicitSignOut: boolean) {
  const ids = client.registry.registrations.map((item) => item.id);
  client.registry.removeAll();
  try {
    if (localStorage.getItem('chatto:instances') === '[]') {
      localStorage.removeItem('chatto:instances');
      for (const id of ids) localStorage.removeItem(serverStorageKey(id, 'authentication'));
    }
    // Reauthentication can reopen the same conversation only for the same viewer.
    if (explicitSignOut) {
      for (const key of Object.keys(localStorage))
        if (key.startsWith('report:')) localStorage.removeItem(key);
    }
    sessionStorage.removeItem('sveltekit:snapshot');
    sessionStorage.removeItem('sveltekit:scroll');
  } catch {
    /* Storage can be disabled or cleared by the browser. */
  }
}

/** Only initialize a restored server after checking the exact configured origin and client ID. */
export function deviceSession(login?: Login) {
  const client = createClient({ storage: 'device' });
  try {
    let id: string;
    if (login) {
      if (client.registry.registrations.length) forget(client, false);
      id = crypto.randomUUID();
      const { info, user, credentials } = login;
      client.registry.addServer(
        { id, url: serverOrigin, name: info.name, iconUrl: null, addedAt: Date.now() },
        {
          ...emptyServerSession(),
          ...persistedBearerSession(credentials),
          userId: user.id,
          userLogin: user.login,
          userDisplayName: user.displayName,
          userAvatarUrl: user.avatarUrl
        },
        { serverInfo: info }
      );
    } else {
      const restored = restoreState(
        client.registry.servers,
        clientIdentity(location.origin).clientId
      );
      if (typeof restored === 'string') {
        if (restored === 'expired') forget(client, false);
        client.close();
        return restored;
      }
      id = restored.id;
      client.registry.init();
    }
    const server = client.server(id);
    const entry = client.registry.getServer(id);
    if (!server || !entry) throw new Error('Could not open the saved server.');
    client.start();
    return {
      server,
      user: {
        login: entry.userLogin,
        displayName: entry.userDisplayName,
        avatarUrl: entry.userAvatarUrl
      },
      close() {
        client.stop();
        client.close();
      },
      /** Start revocation before local removal. A network failure must not retain credentials. */
      signOut(revoke: boolean) {
        const current = client.registry.getServer(id);
        const result =
          revoke && current
            ? signOutServer(current, false).then(
                () => true,
                () => false
              )
            : Promise.resolve(true);
        client.stop();
        forget(client, revoke);
        client.close();
        return result;
      }
    };
  } catch (error) {
    client.close();
    throw error;
  }
}
export type DeviceSession = Exclude<ReturnType<typeof deviceSession>, string>;
