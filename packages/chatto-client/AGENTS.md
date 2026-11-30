# Instructions for Agents Working in `packages/chatto-client/`

`@chatto/client` is the Chatto client: isolated client instances with their
servers, realtime transports, and runtime; server data and its boundary
events; ConnectRPC facades and sessions; and the request helpers and message
loop for bots. The bundled frontend, ChattoBot, and the Runling
examples use it. See
[ADR-111](../../docs/adr/ADR-111-move-client-state-into-chatto-client.md).

[docs/realtime.md](docs/realtime.md) records how the client and the bundled
frontend use the realtime protocol. Keep it current when you change the
transport, the projection, recovery, or resource reads. The server side is in
[FDR-045](../../docs/fdr/FDR-045-realtime-event-stream.md).

## Boundary

- Use the `chatto-client-placement` skill to decide whether code goes here or
  into the frontend.
- Keep the package framework-neutral. Only `src/svelte/` may import Svelte.
  Do not use runes, `svelte/reactivity`, or `$lib`/`$app` imports anywhere
  else. `src/reactivity/boundary.test.ts` enforces this.
- Stores keep error objects and report outcomes. Hosts turn them into
  messages.
- Keep client state in the client instance (`src/client.ts`): its registry,
  connection manager, realtime manager, and runtime. Do not add module-level
  state that one client could change for another. Process-wide state, such
  as the user stores, must be keyed by server ID; server IDs
  are unique in a process (`src/server/serverIds.ts`).
- Keep the frontend's server catalogue policy out of the package (ADR-112):
  origin discovery, the Server Directory join, and the choice of a server to
  show. The registry keeps the servers of a client, their sessions, and their
  stores. The frontend builds its catalogue on the public registry API in
  `$lib/serverCatalogue`. Until phase 2 of ADR-112, the registry still stores
  the device-local server list; do not add new catalogue policy to it.
- Do not call into host state from a store. Hosts derive from store state,
  and hosts that copy server data subscribe to the store's boundary events
  (`src/server/storeEvents.ts`). When a store crosses a new privacy or
  authorization boundary, emit the matching event.
- Guard every use of `window`, `document`, `navigator`, and `localStorage`.
  Node hosts, such as bots, do not have them or have only part of them.
- Do not add a dependency on Runling, Authling, or an application package.
- Request helpers take an options object with `signal` as their last
  argument. `MessagingRequests` holds them for connections and `Api`.

## Reactivity

- Use `src/reactivity/`: `signal`, `computed`, `effect`, `effectRoot`,
  `batch`, `untrack`, `subscribe`, `ReactiveMap`, and `ReactiveSet`.
- Expose store state as a private signal with a getter (and a setter when
  consumers write it) of the same name:

  ```ts
  readonly #statusSignal = signal<ConnectionStatus>('connecting');
  get status(): ConnectionStatus {
    return this.#statusSignal.get();
  }
  ```

- Use `computed` for derived state. Use `ReactiveMap` and `ReactiveSet` only
  for state that UI or computed values read. Use plain `Map` and `Set` for
  local scratch collections and listener sets.
- Signals compare values by reference. Replace an object or array to publish a
  change, or call `notify()` after an in-place mutation. ADR-010 applies: keep
  high-frequency data out of collections that render.
- Effects run synchronously when the outermost write or `batch` ends. Wrap a
  method that writes several signals in `batch`, so effects never observe a
  half-applied change. An effect error is logged and does not reach the writer.

## Modules And Exports

- Relative imports use `.js` extensions (NodeNext).
- The `exports` map in `package.json` lists the public modules
  ([ADR-130](../../docs/adr/ADR-130-declare-the-public-modules-of-the-client.md)).
  A consumer imports a public module as `@chatto/client/<path>`. A module
  without a line in the map is private to the package. Add a line when code
  outside the package needs the module. The removal of a line is a breaking
  change for npm consumers. The release build makes the npm exports from the
  same map, without the `./testing/` helpers.
- The exports point to TypeScript source in the workspace (ADR-116).
  Workspace consumers load it
  through a compiling tool; plain Node cannot load it. Consumers type-check
  the source with their own settings. `tsconfig.strict.json` applies
  ChattoBot's stricter settings, such as `noUncheckedIndexedAccess`, to the
  production source; the package check runs it.
- npm releases contain compiled JavaScript and declarations. `build` includes
  the private API types and rewrites their imports in the output. `prepack`
  builds the publication directory. `test:package` checks the tarball outside
  the workspace. See `MAINTAINING.md` for release instructions.
- Consumers and how they load the source:

  | Consumer                                | Loader              |
  | --------------------------------------- | ------------------- |
  | `apps/frontend`: app, Vitest, Storybook | Vite                |
  | `apps/frontend`: type checks            | svelte-check        |
  | `apps/frontend/e2e`: Node bot test      | `node --import tsx` |
  | Client package tests                    | Vitest              |
  | ChattoBot: `runling serve`              | jiti                |
  | ChattoBot: tests                        | Vitest              |
  | Runling bot example: `runling serve`    | jiti                |
  | Runling bot example: tests              | `node --import tsx` |

  Before you add a consumer, make sure that it uses a tool that compiles
  TypeScript.
- The root entry has the public API: `createClient`, `Server`,
  `createApi`, the request helpers, and their types. `src/types.ts` and
  `src/types/admin.ts` re-export `@chatto/api-types`; regenerate them with
  `node scripts/generate-types.mjs`.

## Tests

- Run `mise test-chatto-client` for type checks, lint, and tests.
- The tests measure coverage. `vitest.config.ts` sets a floor just under the
  measured values, and the test run fails below it. Add tests for new code.
  Raise the floor when coverage increases. Do not lower it to make a change
  pass.
- Tests use happy-dom by default, with in-memory `Storage` and Web Locks from
  `src/testing/setup.ts`. Add `// @vitest-environment node` for tests of Node
  hosts.
- Use `fakeServer` from `src/testing/fakeServer.ts` for API tests. It runs the
  real generated clients and interceptors against an in-memory Connect router.
- Create the clients that a test needs. `createAppClient` from
  `src/testing/appClient.ts` creates a client configured like the frontend.
  Close clients after the test.
- After a change that frontend code depends on, also run the frontend checks
  and tests; see [apps/frontend/AGENTS.md](../../apps/frontend/AGENTS.md).
