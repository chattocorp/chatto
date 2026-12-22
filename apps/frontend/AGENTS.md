# Instructions for Agents Working in `apps/frontend/`

Use `svelte-code-writer` for Svelte and `chatto-frontend-review` for component
design and review. Do not generate playground links for repository code.
Use `chatto-experiments` for App Preferences experiments.

## Architecture

- Prefer store classes and small components. Stores own the data lifecycle.
  Components render state and call named store methods.
- Import the app client and its managers from `$lib/client`. Keep catalogue
  policy in `$lib/serverCatalogue`. Use `@chatto/client/<path>` for shared
  behavior. Read reactive store values once before a loop.
- Per-server UI state, such as navigation, notification attention, search
  sessions, and the voice call, lives in `serverUi(store)`
  (`$lib/state/server/serverUi`).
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
- Show a failed operation to users with `errorMessage()` or `toastError()` from
  `$lib/utils/errorMessage`, and pass a localized fallback for the operation.
  The helper localizes access, network, and conflict errors, shows server text
  only for validation and limit errors, and hides discarded stale responses.
  ESLint rejects inline `error instanceof Error ? error.message : ...`
  conversions.
- Query permissions/capability hints from the backend instead of duplicating
  authorization rules in UI code.
- Public ConnectRPC/protobuf clients live in the workspace package
  `@chatto/api-types`; keep generated files in sync with `mise codegen-proto`.
- Do not store chat data on the device. Projections, timelines, member lists,
  notification state, and the resume cursor exist only in memory, so a page
  load starts without a cursor and receives a fresh snapshot. Device storage
  holds only the server catalogue, authentication records, and UI preferences.
  See [ADR-107](../../docs/adr/ADR-107-keep-chat-data-out-of-device-storage.md).
- Treat authorization loss, message deletion, key shredding, and account
  deletion as asynchronous privacy boundaries. Clearing current render state
  is insufficient: invalidate or fence older reads and optimistic rollbacks,
  and apply the boundary to every response that can arrive later.

## UI And Styling

- Whatto Chatto (`apps/whatto-chatto/`) compiles the components in
  `src/lib/ui/` and the stylesheets for its design-system tour. A change to the
  properties of a component that the tour shows fails its type check; correct
  the demo in `apps/whatto-chatto/src/lib/design/demos/` in the same change.
- Read [DESIGN_SYSTEM.md](DESIGN_SYSTEM.md) before changing visible UI. It is
  the canonical guide for choosing components, semantic utilities, tokens, and
  Storybook coverage.
- Follow [Action labels](DESIGN_SYSTEM.md#action-labels) when adding or changing
  actions in menus, action sheets, or buttons.
- Use Tailwind 4 utilities and established components; avoid one-off CSS.
- Keep `src/app.css` scoped to Tailwind's `source('./')` detection root. Production
  CSS must not scan frontend E2E tests, scripts, or build configuration outside
  `src`; co-located unit tests and stories remain inside the application boundary.
- Use Iconify's dynamic utilities, for example `icon-[uil--check]`. Keep its Tailwind
  plugin in dynamic mode; configuring `prefixes` eagerly expands complete icon
  collections and materially increases production-build memory.
- Follow [Inset Frame](DESIGN_SYSTEM.md#inset-frame) and
  [Preview surfaces](DESIGN_SYSTEM.md#preview-surfaces) for menus and media.
  Keep the matching Storybook comparisons current.
- Use the relevant [interaction guide](INTERACTIONS.md) section for scrolling,
  navigation, floating UI, settings, pagination or realtime updates.
- Use base text for content and smaller text for metadata. Use existing
  color tokens. Tailwind silently drops unknown utilities such as `bg-elevated`.
  Avoid decorative edge stripes. Give controls a pointer cursor.
- Hide decorative Iconify spans with `aria-hidden="true"`. An icon that alone
  carries meaning needs `role="img"` and an `aria-label`; a `title` alone is not
  an accessible name.
- Give toggle buttons a stable accessible name and express their state with
  `aria-pressed`, rather than switching the label between two actions.
- Every `svelte-ignore a11y_*` comment needs a separate comment directly above
  it that states why the element stays accessible.
- Render loading, empty, and error states inside the panel or list area that
  they replace, with `LoadingDots`, `EmptyState`, and `Hint`. Do not leave a
  blank area while the first page loads. Use `LoadingFog` only for pending
  images, video, and other media.
- Do not use `{@html}` directly in feature components. Render trusted markdown
  HTML through `$lib/ui/MarkdownHtml.svelte`, which is the reviewed exception.
- Use `<SkeletonImg>` instead of `<img class="skeleton">`.
- Use `link` for inline links, not a hand-built `text-action` treatment.

## Internationalization

Use the [catalog conventions](../../.agents/skills/chatto-i18n-hygiene/catalogs.md)
for visible text, formatting and RTL layout. Update `en-GB` and all complete
translations together. Use `$lib/i18n/messages`. Keep user content untranslated.
Use `chatto-i18n-hygiene` for audits.

## Testing

- Review visible frontend changes with an available browser tool suited to
  the task, such as Playwright MCP or Chrome DevTools MCP. Also run the
  relevant automated tests. In a team, the roles in
  [.geordi.yml](../../.geordi.yml) decide who does the browser review.
- `mise dev` creates development bootstrap users. Sign in as `alice` (server
  owner) or `bob` with the password `foobar123`. `cli/chatto.toml` defines
  these users. Use `mise dev-full` for features that need email, LiveKit,
  Authling, or replies from TestBot.
- Format changed frontend files with Prettier.
- Run SvelteKit sync, checks, builds, tests and Playwright sequentially in
  one checkout. They share generated state. Lint can run separately.
- Run `mise x -- pnpm run check:frontend` for types and
  `mise eslint-frontend-changed` for lint. CI lints all files. Run the slow
  `mise lint-frontend` locally only after changes that can affect unchanged
  files: the ESLint configuration, custom rules or shared types.
  In a workspace that starts from a feature branch, `$GEORDI_BASE_SHA` is on
  that branch, so the task does not lint that branch's earlier changes.
- During implementation and fixes, run only the affected specs with
  `mise test-frontend-focused -- <spec>`. Run the full suite with
  `mise test-frontend` once, on the reviewed revision before the PR. In a
  team, only the developer runs it. Later fixes need only focused tests,
  because CI runs the full suite.
- Unit and component specs live next to source. Route specs should not start
  with `+`; use descriptive names such as `members.page.svelte.spec.ts`.
- Pure functions/classes can use Node Vitest. Mounted Svelte components,
  DOM/CSS/localStorage/drag behavior, context, and `$effect` runtime behavior
  need browser/component tests.
- Follow the [test guide](TESTING.md) when changing fixtures, browser tests,
  shared markup or RPC timing. Use its performance section for benchmarks.
- Add or update [stories](TESTING.md#storybook) for reusable UI changes.

## PWA And Assets

- PWA manifest/icons live under `static/`; regenerate icons with
  `scripts/generate-icons.mjs` when the source changes.
- The service worker shell should keep API/auth/live/uploaded-asset requests
  network-only unless an FDR/ADR says otherwise.
