# Frontend implementation

## Architecture

- Per-server UI state, such as navigation, notification attention, search
  sessions, and the voice call, lives in `serverUi(store)`
  (`$lib/state/servers/serverUi`).
  Derive it from the store where you can. A copy of server data is the
  frontend's to clear: subscribe it to the store's boundary events
  (`onReset`, `onRoomAccessLost`, `onUserDeleted`, and the others in
  `@chatto/client/server/storeEvents`). Client stores keep error objects;
  format them with `errorMessage()` where you show them.
- Component-local `$state` is fine for UI-only state such as open/closed, hover,
  focus, draft text, and drag position.
- Component render DTOs live in focused modules under `$lib/render`, or in the
  client's `src/timeline/` directory when client stores produce them; keep them narrow
  and normalize generated protobuf data at API boundaries.
- The URL is the source of truth for the active server. Pass explicit `serverId`
  values through helpers rather than relying on a global current server.
- Descendants of a `[serverId]` route should obtain that server's store and
  connection from `ServerScope`. Reserve `serverRegistry` for providers and
  genuinely cross-server surfaces, and pass explicit server or viewer identity
  into reusable render components.
- A `ServerScope` does not change while its subtree is mounted. A change of
  server, account, or session remounts the subtree with a new scope. Read
  `serverId`, `connection`, and `connection.queryScope` as constants: do not
  wrap them in `$derived`, and do not fence async work against a server or
  session change. Use `createSessionGuard` for privacy resets inside a session,
  and tag async state with the route IDs below the server. Specs must not
  switch the server or session of a mounted scope; render a new component
  instead.
- Use Svelte `createContext` for context APIs, and prefer context over mutable
  singletons for URL-derived state.
- Keep room format behavior in the room route's `formats/` directory.
  Give leaf components callbacks for navigation and sidebar actions.
- Use automatic route chunking unless measurements justify custom groups.
  Rolldown groups dependencies recursively. Check that lazy dependencies
  stay out of initial route bundles.
- When a host can improve a browser operation, expose a narrow optional
  capability through a focused `$lib/desktop` adapter and feature-detect that
  capability at the point of use. Keep the browser implementation as the
  default path; do not branch shared behavior on user agents, URL schemes,
  platforms, or a general Desktop flag. Follow ADR-072.

## Svelte 5 Rules

- Use event handlers for actions and derived state for computed values.
  Use attachments for individual elements, conditional components for
  markup lifetimes and reactive classes for shared state. For timers tied
  to markup use `Interval.svelte` or `Deadline.svelte` in `$lib/lifecycle`.
- The ESLint rule `chatto/no-reactive-escape-hatches` rejects new `$effect`,
  `$effect.pre`, `$effect.root`, and `untrack` calls. Existing uses are in the
  baseline `eslint/reactive-escape-hatches.json`. When a new use is necessary,
  put `// reactive-escape-hatch: <reason>` directly before it. Do not use
  `eslint-disable` for this rule, and do not add new uses to the baseline.
  `pnpm lint` fails when the baseline does not match the real count; after you
  remove uses, run `pnpm lint:ratchet --update` and commit the baseline.
- Do not mirror SvelteKit `load` data into stores from component `$effect`; set
  the store in the owner that already has the data.
- Wrap async/context getters in `$derived` when their result must update.
- Pass reactive values as getter functions to hooks that read them inside an
  effect; never suppress `state_referenced_locally`.
- Keep long-lived module state in `<script module>`, not instance `<script>`.
- Document a component for Svelte Language Server hover text with a markup
  `<!-- @component ... -->` comment. JSDoc inside `<script>` documents the
  adjacent JavaScript declaration, not the component itself.
- Use `Snippet<[Args]>` for reusable layout/render snippets.
- Reserve imperative event listeners for reusable attachments, subscriptions,
  and external libraries. Use the shared Svelte event patterns in components.
- Svelte delegates events such as `click` to the application root. When an
  attachment's DOM listener must see the result of Svelte handlers on its
  descendants, for example `defaultPrevented` or `stopPropagation`, register it
  with `on` from `svelte/events`. A plain `addEventListener` runs before those
  handlers.

## Routing And Navigation

- Use SvelteKit SPA routes under `src/routes/`.
- Use `resolve()` from `$app/paths` for internal links and `goto()` targets.
- For signed asset URLs and third-party URLs, use a purpose-built helper/control
  rather than disabling navigation lint rules.
- Modals use shallow routing via `pushState('', { modal: ... })`; close with
  history navigation.

## Connections and privacy

- Use per-server compatibility in `@chatto/client/server/compatibility`.
  Add optional requirements to `SERVER_FEATURE_REQUIREMENTS`. Keep versions,
  enabled features and viewer permissions separate (FDR-031).
- Use the app's connection surface from
  `@chatto/client/server/serverConnection` for Connect base URLs,
  `/api/realtime` URLs, bearer tokens, auth-required handling, and
  reconnect/status UI state.
- Keep the known-server catalogue and per-server sessions device-local and as
  separate state owners. Server IDs and origins are immutable after
  registration. Never serialize Chatto bearer tokens, user summaries, or
  reauthentication state into a public or shared catalogue.
- `StorageSlot.set` intentionally treats unavailable/full browser storage as a
  best-effort no-op. When protocol correctness or security requires state to
  survive a reload or lost response, persist it before the external effect and
  read it back successfully before sending the request.
- Persist rotating credentials and other security-sensitive cross-tab state in
  independently keyed, versioned per-server records. Never let an ordinary
  metadata write replace them from a whole-registry in-memory snapshot; merge
  authoritative security fields at compatibility-adapter boundaries.
- `@chatto/client/timeline/timelineEvents` contains the hand-owned timeline presentation
  model. Realtime handlers consume the generated public `RealtimeEvent`
  catalogue directly. Do not add a second frontend event taxonomy or calls for
  the retired legacy API.
- Query permissions/capability hints from the backend instead of duplicating
  authorization rules in UI code.
- Public ConnectRPC/protobuf clients live in the workspace package
  `@chatto/api-types`; keep generated files in sync with `mise codegen-proto`.

## PWA And Assets

- PWA manifest/icons live under `static/`; regenerate icons with
  `scripts/generate-icons.mjs` when the source changes.
- The service worker shell should keep API/auth/live/uploaded-asset requests
  network-only unless an FDR/ADR says otherwise.
