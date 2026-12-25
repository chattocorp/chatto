/**
 * The frontend's Chatto client: the servers in device storage, the origin
 * server with its cookie session, and one live server at a time, the server
 * in the URL (see `ServerRuntimeCoordinator`).
 *
 * The frontend has exactly one client. Import it, or its parts, from here.
 */

import { createClient, createOnDemandClient } from '@chatto/client';
import { createIndexedDbUserDirectoryStorage } from '$lib/storage/userDirectoryStorage';
import { connectQueryCaches } from '$lib/query/cacheRegistry';
import { serverUi } from '$lib/state/server/serverUi';

// Playwright sets this flag before app startup in its on-demand project only.
const onDemand = (globalThis as { __chattoTestOnDemand?: boolean }).__chattoTestOnDemand === true;
const create = onDemand ? createOnDemandClient : createClient;
export const client = create({
  storage: 'device',
  originServer: true,
  liveServers: 'selected',
  discoverFeatures: true,
  loadUserDirectory: true,
  userDirectoryStorage: createIndexedDbUserDirectoryStorage()
});

// Create each store's UI state when the registry creates the store, outside
// reactive reads, so that Svelte tracks the voice call's `$state`. Keep the
// cached reads of each store within its privacy boundaries.
client.registry.watchStores((store) => {
  serverUi(store);
  const detach = connectQueryCaches(store);
  if (!onDemand) return detach;

  // The bundled UI expects these resources for the lifetime of the server.
  const releases = [
    store.roomList.retain(),
    store.notifications.retain(),
    store.activeCalls.retain(),
    store.serverState.retain(),
    store.customEmojis.retain()
  ];
  return () => {
    detach();
    for (const release of releases) release();
  };
});

// A module replacement creates a new client; release the old one first, so
// that it gives up the device storage and the origin server.
if (import.meta.hot) import.meta.hot.dispose(() => client.close());

/** The client's servers, sessions, and stores. */
export const serverRegistry = client.registry;
/** Explicit discovery sources, without sidebar registration or authentication. */
export const knownServers = client.knownServers;
/** The client's server connections. */
export const serverConnectionManager = client.connections;
/** The client's event buses and realtime transports. */
export const eventBusManager = client.realtime;
