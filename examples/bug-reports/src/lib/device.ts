/** Device lifetime of the single Chatto registration. The SDK owns token storage and renewal. */
import '@chatto/client/svelte';
import { restorePersistedServerState } from '@chatto/client/server/registry';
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

const catalogue = 'chatto:instances';

/** An expired tab must never persist its old catalogue over a newer sign-in. */
function forget(
  client: ChattoClient,
  explicitSignOut: boolean,
  ids = client.registry.registrations.map((item) => item.id)
) {
  try {
    const stored = restorePersistedServerState().registrations;
    if (explicitSignOut || (stored.length > 0 && stored.every((item) => ids.includes(item.id)))) {
      client.registry.removeAll();
      if (localStorage.getItem(catalogue) === '[]') localStorage.removeItem(catalogue);
    }
    for (const id of ids) localStorage.removeItem(serverStorageKey(id, 'authentication'));
    if (explicitSignOut) {
      // A previous tab may have left credentials without a registration.
      for (const key of Object.keys(localStorage))
        if (key.startsWith('report:') || /^chatto:i:.*:authentication$/.test(key))
          localStorage.removeItem(key);
    }
    sessionStorage.removeItem('sveltekit:snapshot');
    sessionStorage.removeItem('sveltekit:scroll');
  } catch {
    /* Storage can be disabled or cleared by the browser. */
  }
}

function revokeSession(record: RegisteredServer) {
  return signOutServer(record, false).then(
    () => true,
    () => false
  );
}

/** Only initialize a restored server after checking the exact configured origin and client ID. */
export function deviceSession(login?: Login) {
  // The SDK tolerates unavailable storage, but this page requires a renewable session.
  try {
    localStorage.setItem('report:probe', '1');
    localStorage.removeItem('report:probe');
  } catch {
    return 'storageBlocked' as const;
  }
  const client = createClient({ storage: 'device' });
  try {
    let id: string;
    if (login) {
      if (client.registry.registrations.length) {
        // A second tab could have signed in while the popup was open.
        for (const record of client.registry.servers)
          if (record.url === serverOrigin && (record.token || record.refreshToken))
            void revokeSession(record);
        forget(client, false);
      }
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
      onStorage(event: Pick<StorageEvent, 'key'>, leave: (reason: 'expiredElsewhere') => void) {
        if (event.key !== catalogue && event.key !== null) return;
        // The catalogue does not say why the other tab removed our session.
        // Preserve drafts until the next viewer and destination are known.
        if (!restorePersistedServerState().registrations.some((item) => item.id === id))
          leave('expiredElsewhere');
      },
      close() {
        client.stop();
        client.close();
      },
      /** Start revocation before local removal. A network failure must not retain credentials. */
      signOut(revoke: boolean) {
        const current = client.registry.getServer(id);
        const result = revoke && current ? revokeSession(current) : Promise.resolve(true);
        client.stop();
        forget(client, revoke, [id]);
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
