import { createRouterTransport, type ConnectRouter } from '@connectrpc/connect';
import type { ConnectAPIConfig } from '../api/connect.js';

// Keep this module free of Vitest, so that Storybook can also load it.

/** Service implementations of a fake Chatto server, registered with `router.service(...)`. */
export type FakeServerRoutes = (router: ConnectRouter) => void;

/**
 * An API config whose requests go to an in-memory fake server instead of HTTP.
 *
 * The real generated client, Chatto's interceptors, and protobuf serialization
 * all run. Handlers receive typed request messages and can return plain objects
 * or throw `ConnectError`s:
 *
 * ```ts
 * const api = createBotAPI(
 *   fakeServer((router) => router.service(BotService, { listBots: () => ({ bots: [] }) }))
 * );
 * ```
 */
export function fakeServer(
  routes: FakeServerRoutes,
  config: Partial<ConnectAPIConfig> = {}
): ConnectAPIConfig {
  return {
    baseUrl: 'https://chatto.test',
    bearerToken: null,
    ...config,
    transport: (interceptors) => createRouterTransport(routes, { transport: { interceptors } })
  };
}
