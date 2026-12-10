# Instructions for Agents Working in `apps/frontend/`

Frontend work uses SvelteKit, Svelte 5 runes, Tailwind 4, Translatto JSON i18n,
generated protobuf clients, Vitest browser tests, Playwright end-to-end tests,
and Storybook.

## Svelte Tooling

Use [svelte-code-writer](../../.agents/skills/svelte-code-writer/SKILL.md) for
Svelte documentation and code checks. It links to the shared Svelte patterns.
The rules below add frontend-specific requirements.

Do not generate playground links for code written into this repository.

## Frontend Review

**Inset Frame** is the canonical name for the raised rim and recessed content
used by menus, palettes, dialog trays, and previews. See `docs/GLOSSARY.md` at the repository
root and **Inset Frame** in `DESIGN_SYSTEM.md`. `inset-frame` and `inset-content`
own the shared geometry and finish. Menu and preview utilities compose them;
do not copy their border, radius, fill, or lighting into a feature component.
Use `ContextMenu`/`MenuSection` for menu behavior and preview utilities for
content. Keep both in the **UI/Inset Frame** Storybook comparison when changing
the shared treatment.

For images, files, embeds, composer thumbnails, and link hover cards, use the
preview primitives in `src/styles/content.css`. Read the **Preview surfaces** section in
`DESIGN_SYSTEM.md` and the **UI/Preview frames** Storybook collection before
adding a preview surface. Use `preview-frame` for the outer frame,
`preview-content` for inset content, and `preview-thumbnail` for compact media.
Do not introduce a separate border, outline, or card recipe for these surfaces.
Keep native link/button semantics, media sizing, consent, loading, and actions
with their existing owners. Full-size viewers and identity avatars are separate
primitives. The design-system check rejects the retired `embed-frame` utility.

Use [chatto-frontend-review](../../.agents/skills/chatto-frontend-review/SKILL.md)
for every review of frontend code, including self-review before completing a
change. It owns the review rules for side effects, reactivity, and lifecycle
behavior. Apply those rules when choosing an implementation too.

## Architecture

Use [chatto-experiments](../../.agents/skills/chatto-experiments/SKILL.md) when adding, reviewing, adopting, or retiring a client feature in App Preferences → Experiments.

- Prefer store classes and small components. Stores own the data lifecycle.
  Components render state and call named store methods.
- Server data lives in `@chatto/client` (`packages/chatto-client/`). Use the
  `chatto-client-placement` skill to decide whether code goes there or into
  `$lib`. Follow [its instructions](../../packages/chatto-client/AGENTS.md)
  when you change it. Import its modules as `@chatto/client/<path>`.
  `$lib/client` creates the frontend's one client and exports it with its
  parts: `serverRegistry`, `serverConnectionManager`, and `eventBusManager`.
  Import them from there. The frontend's server catalogue policy, such as
  origin discovery, the Server Directory join, and the choice of a server to
  show, lives in `$lib/serverCatalogue` on top of the registry (ADR-112).
  Each client read in a `$derived`, `$effect`, or template creates a small
  Svelte render effect; read a store value once before a loop.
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
- The room route `src/routes/chat/[serverId]/[roomId]/` has this layout.
  `Room.svelte` is the shell: room data, header, room sidebar, and navigation.
  `formats/` contains one directory for each Room Format.
  `formats/roomFormatView.ts` selects the main view for a format. Formats can
  share a view: Chat and Call rooms both use `formats/chat/ChatRoomView.svelte`,
  and `formats/call/` contains only the call-pane rules. Shared parts are in
  `timeline/`, `thread/`, `messages/`, and `sidebar/`. Put behavior that
  applies to only one format into that format's directory, not into the shell.
- Reusable leaf render components, especially timeline rows, must not acquire
  app-shell UI context solely to navigate or open sidebars. Accept callback
  props from the owning route or room component so app-shell responsibilities
  stay with the owner and the leaf remains independently mountable in tests and
  stories.
- Prefer SvelteKit and Vite's automatic route and dynamic-import chunking.
  Introduce custom Rolldown chunk groups only for a measured need, and verify
  that they do not pull lazy dependencies into representative initial route
  graphs; Rolldown groups matched modules' dependencies recursively by default.
- When a host can improve a browser operation, expose a narrow optional
  capability through a focused `$lib/desktop` adapter and feature-detect that
  capability at the point of use. Keep the browser implementation as the
  default path; do not branch shared behavior on user agents, URL schemes,
  platforms, or a general Desktop flag. Follow ADR-072.

## Svelte 5 Rules

- Choose the smallest lifecycle owner for reusable browser and DOM behavior:
  use a Svelte attachment when behavior belongs to one element; use a mountable,
  possibly headless component when behavior should follow conditional rendering
  or use Svelte markup lifecycle such as `<svelte:window>` or
  `<svelte:document>`; use a reactive class when behavior owns complex or shared
  state, has multiple consumers, or needs a lifecycle independent of the
  component tree. Prefer attachments and mountable components over a reactive
  class used only to arrange setup and cleanup.
- For a simple component-lifetime timer, render the headless
  `$lib/lifecycle/Interval.svelte` or `$lib/lifecycle/Deadline.svelte` component
  instead of repeating timer setup and cleanup in a feature `$effect`. Keep
  debounce timers, request timeouts, animation scheduling, and timers owned by
  stores or protocol lifecycles with those owners; the headless components are
  specifically for behavior whose lifetime follows conditional markup.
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

## ConnectRPC And Generated Types

- Use the per-server compatibility state in `@chatto/client/server/compatibility` for
  version-skew warnings and the supported-version check. The client has one
  derived `MINIMUM_SUPPORTED_SERVER_VERSION` for full feature support and a
  `MINIMUM_CONNECTABLE_SERVER_VERSION` for connection eligibility. Versions
  between them and unknown custom versions may connect with a warning. The
  origin bypasses version checks. Record optional feature requirements in
  `SERVER_FEATURE_REQUIREMENTS` and explain known limitations beside the feature.
  Do not raise the connection floor for an optional feature (FDR-031). Do not conflate
  version support with enabled server features or viewer permissions.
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
- Treat an intentionally dormant inactive-server transport as healthy retained
  state. An older server that can still connect has no version badge. Fade unreachable and fully incompatible
  servers to 30% opacity. Use an amber key for a required sign-in. Connection attempts in progress do not change the
  marker (FDR-031).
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
- Never add decorative one-sided accent borders or inset edge stripes to cards,
  rows, panels, or selected states. Use a uniform border when a real boundary is
  needed, and use fill plus the control's indicator to communicate selection.
- Prefer an established component, then a semantic utility from `src/app.css`,
  then raw Tailwind for local layout. Do not use `!` overrides to invent
  missing component variants; extend the component and its story instead.
- Svelte files use tabs; match local style.
- Use base text size by default. Reserve smaller text for metadata.
- Keep one text size within a compact surface such as a menu, popover, control,
  or nested row. Do not mix smaller metadata text with base-sized actions in
  the same surface; express hierarchy with color, weight, spacing, and icons.
- Use browser/platform default text rendering. Do not apply global font
  smoothing such as Tailwind `antialiased`, `-webkit-font-smoothing`, or
  `-moz-osx-font-smoothing`.
- Clickable controls need `cursor-pointer`.
- Use only colour tokens that `src/app.css` defines. Tailwind silently drops
  unknown utilities such as `bg-elevated` or `text-foreground`. Logical corner
  utilities are `rounded-ss`, `rounded-se`, `rounded-es`, and `rounded-ee`.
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
- Make a table row navigable with a real `data-table-row-link` in the row, as
  `DataTable` documents. Do not put click handlers on rows or cells, and do not
  stretch a link over a row with an absolutely positioned pseudo-element: Safari
  does not use a positioned table row as its containing block.
- Flex children with truncation or fixed-width media usually need `min-w-0`.
- Prefer native browser scrolling for scrollable regions and galleries; do not
  intercept wheel, touch, or pointer scrolling unless the interaction is
  explicitly custom and approved.
- Scrollable content must use the shared edge gradients. Use `ScrollFader` for
  Svelte viewports. Generated Markdown code blocks must use the same
  `scroll-edge-fade` styling and `trackScrollEdges` tracking. This includes
  Source panels and horizontally scrolling ANSI output. Show fades only at
  edges with more content, match the owning surface, and keep headers clear.
- Composer code blocks must never scroll internally. Expand them to fit their
  content and wrap long lines without changing the source. The composer owns
  scrolling and its edge fades; do not add a nested code viewport.
  In the visual composer, keep code-block headers limited to the language selector.
- App-wide pan gestures must yield to horizontal scrollers, form and media
  controls, custom drag surfaces, and browser top-layer UI such as dialogs,
  popovers, and fullscreen elements. Mark custom surfaces with the gesture's
  explicit opt-out and cover both pointer and touch paths in tests.
- Do not double-nest `Panel`.
- `PaneHeader` actions are icon affordances. Put primary actions such as Save,
  Cancel, and Create in the page body or form area.
- For a detail page with navigation in the sidebar, show its parent-route
  `PaneHeader` back link in the narrow drawer layout only. Use
  `sidebarNav.isMobile` to match the shared sidebar breakpoint, including narrow
  desktop windows. Omit the link when the sidebar and content are side by side.
  Check both layouts and click the narrow-layout back link before completing
  the change. Do not remove the link from both layouts to fix the desktop view.
- Use forms for input groups with submit buttons: real `<form>`, submit button,
  native validation, and Enter-to-submit.
- Keep modal footer actions visible, horizontal, and `justify-end gap-2`.

## Floating UI

- Tooltips, popovers, context menus, autocompletes, and dropdowns should use
  `FloatingPopover` or a wrapper such as `ContextMenu` or `HelpTooltip`.
- Do not hand-roll floating UI with fixed positioning and z-index; top-layer
  popovers avoid clipping/stacking issues.
- Use established `.menu`, `menu-section`, `btn`, dialog, toast, and chat overlay
  patterns before inventing new floating styles.
- Render a popover or picker that belongs to an open modal inside that modal.
  Content outside an open modal dialog is inert, so a popover rendered there
  does not accept pointer or keyboard input. In a `FormDialog`, use the
  `overlays` snippet.
- When an element supports both right-click actions and touch long-press
  actions, suppress touch-synthesized `contextmenu` events while the long-press
  gesture is active so only one action surface opens.

## Internationalization

- New or changed user-visible strings go through the British English (`en-GB`)
  source and every complete translated JSON catalog. Preserve message
  structure and placeholders. Add a sparse US English (`en-US`) override when
  spelling or terminology differs; do not duplicate identical base messages.
  Locale identifiers use BCP 47 tags such as `en-GB`. Follow ADR-065.
- German translations, including regional overlays, must address users with
  the informal `du`/`dein` forms rather than the formal `Sie`/`Ihr` forms.
- Use the form of address that each complete locale already uses:
  - Informal: Spanish (`tú`), Italian (`tu`), Polish (`ty`), Dutch (`je`),
    Swedish and Norwegian (`du`), Brazilian Portuguese (`você`), and Chinese
    (`你`).
  - Formal: French (`vous`), Czech (`vy`), Russian (`вы`), Ukrainian (`ви`),
    Estonian (`teie`), Latvian (`jūs`), Turkish (`-in` imperatives), and
    European Portuguese (third person without `você`).
  - Japanese uses polite `です`/`ます` forms. Arabic and Hebrew use the
    masculine singular imperative. Esperanto uses `vi`.
- `catalogs.spec.ts` fails when a complete locale copies British English text
  with two or more words. Translate the message. If the identical text is
  correct in that locale, add the key and locale to
  `src/lib/i18n/identicalTranslations.ts`.
- Server texts, such as transactional email, use the same catalogs in a
  `server/` subdirectory of each locale (ADR-129). The web app does not load
  them. Translate them for every complete locale with the same form of
  address, then run `mise sync-server-messages`. Requests that cause server
  text send the app locale as `Accept-Language`.
- Import product messages from `$lib/i18n/messages`; keep the framework-neutral
  JSON runtime in `packages/translatto` free of Chatto-specific catalogs and policy.
- Catalogs are ordinary nested JSON and require no compilation. The British
  English source for shared sections is bundled as the synchronous fallback.
  Management-only sections (`admin`, `rbac`, and `server_settings`) load on
  entry to `/chat/[serverId]/manage/...`, including their English fallback.
  Keep messages used by chat in shared sections; permission descriptions used
  by bot profiles belong in `permissions`, not `rbac`.
  SvelteKit layout loads own the public, chat, and management catalog groups.
  Each layout loads its own group; do not track child routes in the chat load.
  The completed-navigation handler deactivates management catalogs on exit.
  Catalog loading must not block a global navigation hook. Production builds
  keep each locale's management payload separate from public and chat payloads.
  Keep the groups in `catalogSections.js` aligned with the literal Vite globs.
  Keys ending in
  `_count` or `.count` contain CLDR plural objects and receive `{ count }`. Keys
  ending in `_html` or `.html` are only rendered through the reviewed sanitizing
  HTML boundary.
- Use nested keys grouped by feature/surface; do not use English sentences as
  keys.
- Keep user-generated values untranslated.
- Prefer logical Tailwind layout utilities (`start`/`end`, `s`/`e`, `ps`/`pe`,
  `ms`/`me`, and `text-start`/`text-end`) when an edge follows reading
  direction. Keep physical left/right positioning only for coordinates,
  centring, media controls, and other deliberately physical behavior.
- Mirror directional icons and horizontal gestures in RTL. Arrows, chevrons,
  door arrows such as sign-in and sign-out, and undo and redo are directional:
  add `rtl:-scale-x-100`, or set `mirrorIconInRtl` on `MenuItem`. Isolate
  user-authored names and message content with `bdi`, `dir="auto"`, or an
  equivalent bidi boundary; keep code, identifiers, and URLs deliberately LTR
  where their syntax requires it.
- Do not product-qualify end-user accounts, users, members, or usernames in UI
  copy. Use "account", "user", "member", or "username"; in German, use forms
  such as "Konto", "Mitglied", and "Benutzername" without the product name as
  a prefix.

## Admin And Settings UI

- Management routes live under `/chat/[serverId]/manage/`: server-scoped pages
  under `manage/server/`, rooms under `manage/rooms/`, and room groups under
  `manage/room-groups/`.
- Server Configuration, server-scoped User Preferences, and App Preferences
  share the standard pane-page composition. Put their content in `PaneContent`
  and frame each page-level form or control group with a titled, padded `Panel`;
  use `FormSection` only to subdivide one panel, never instead of its frame.
- Below 768px viewport width, `PaneContent` makes its `Panel` sections flat
  automatically, for both touch and mouse input. Panels extend to the page
  edges; headings and padded bodies keep one 16px content gutter. Use
  `noPadding` when rows or tables own that gutter. Free-standing page controls
  keep the page gutter. Standalone panels, such as those in dialogs, keep
  their frames. Do not add per-page flags or repeat responsive frame styles.
- SvelteKit reuses resource pages when only a route parameter below the server
  changes. Tag async loads and saves with the resource ID, and add a load
  generation only when two loads for the same resource can race, so late
  responses cannot update the next resource's form state.
- Send sparse patches from settings forms: omit unchanged fields so stale form
  values cannot overwrite concurrent updates or emit misleading durable facts.
- When an interactive edit returns an OCC conflict, do not retry it silently or
  replace the user's draft. Keep the form state and show a localized,
  actionable conflict message explaining that the resource changed and must be
  reloaded before saving again.
- Destructive admin confirmations must confirm the target or effect. Do not use
  a password prompt as reauthentication unless the server provides an explicit,
  independently tested reauthentication contract.
- Checkboxes and similar binary controls in Server Admin should save immediately
  and confirm through toast.
- Use Save buttons only for multi-field forms that submit together; disable until
  dirty.
- Reuse admin/settings components from `$lib/components/admin`,
  `$lib/components/settings`, `$lib/components/rbac`, and `$lib/ui/form`.
- Implicit roles such as `everyone` should display as automatic/disabled, not as
  normal editable assignments.

## Pagination, Lists, And Realtime UI

- When adapting canonical users or members for avatar-bearing UI, preserve
  identity fields such as `isBot`; prefer the shared `UserAvatar` and
  `UserAvatarUserView` shapes over surface-local copies. Read a server's user
  profiles through `UserStore.view(id)`, which converts each stored profile once
  and shares the result; do not map or copy stored profiles per render.

- Use automatic "load more" pagination when a scroll/container edge is reached.
- Use TanStack Query for snapshot-style ConnectRPC reads. Import
  `createQuery`, `createInfiniteQuery`, and `createMutation` from
  `$lib/query/client`, which binds them to the shared client in
  `$lib/query/queryClient`. Scope private query
  keys by server and connection session, and keep the cache memory-only.
  `connectQueryCaches` in `$lib/query/cacheRegistry` purges it at the
  store's authentication and privacy boundaries. Keep realtime projections,
  timelines, notifications, and presence in the client's per-server stores,
  and calls and message search in `serverUi`; see ADR-062.
- Use event-driven updates from the per-server event bus and explicit projected
  refetches rather than assuming a normalized client cache.
- When a snapshot query also reconciles a realtime-owned store, do not replay a
  cached mount snapshot into that store; wait for a successful fresh response.
  If a mutation cancels an in-flight refresh, serialize related mutations and
  resume authoritative reconciliation after both success and failure.
- For paginated caches reconciled from realtime snapshots, queue relevant
  updates during first hydration instead of restarting it, fence and retry
  stale append reads, and version per-resource async refreshes so older
  responses cannot restore deleted or superseded data.
- Keep the realtime resume cursor owned by the exact per-server projection it
  advances. Socket teardown must not discard the retained projection or its
  cursor.
- Do not store chat data on the device. Projections, timelines, member lists,
  notification state, and the resume cursor exist only in memory, so a page
  load starts without a cursor and receives a fresh snapshot. Device storage
  holds only the server catalogue, authentication records, and UI preferences.
  See [ADR-107](../../docs/adr/ADR-107-keep-chat-data-out-of-device-storage.md).
- Treat undecodable realtime frames and unknown top-level frames as fatal for
  that socket. Protocol 4 makes additive semantic event variants
  skippable because the common cursor stays outside the event `oneof`.
- Treat authorization loss, message deletion, key shredding, and account
  deletion as asynchronous privacy boundaries. Clearing current render state
  is insufficient: invalidate or fence older reads and optimistic rollbacks,
  and apply the boundary to every response that can arrive later.
- Application code must leave realtime transport ownership to the central
  coordinator: only the URL-active server keeps a persistent WebSocket, while
  inactive servers use serialized short-lived catch-ups over the same stream.
- Guard subscription creation on authentication/server availability to avoid
  reconnect loops.
- For virtualized lists (`virtua`), use real wheel interaction in e2e tests; raw
  `scrollTop` writes are unreliable.

## Testing

- Review visible frontend changes with an available browser tool suited to
  the task, such as Playwright MCP or Chrome DevTools MCP. Also run the
  relevant automated tests.
- `mise dev` creates development bootstrap users. Sign in as `alice` (server
  owner) or `bob` with the password `foobar123`. `cli/chatto.toml` defines
  these users. Use `mise dev-full` for features that need email, LiveKit,
  Authling, or replies from TestBot.
- Format every frontend file that you change with Prettier. Claude Code and
  Codex hooks format each file after an edit. If you change files in a different
  way, run `mise x -- pnpm exec prettier --write <paths>` from the repository
  root before you finish.
- Do not run frontend checks, tests, builds, or other commands that invoke
  SvelteKit sync concurrently in the same checkout. They share generated
  `.svelte-kit` state. Concurrent commands can cause missing-type failures or
  produce a broken SPA whose HTML and JavaScript use different startup
  identifiers. Run these commands in sequence. The build checks the adapted
  HTML and client payload identifiers before it can be cached or embedded.
  This includes Playwright runs: their global setup can rebuild the frontend
  before tests start. Wait for the run to finish before starting frontend
  type checks. If commands overlap and generated types are missing, run the
  checks again after the build finishes; do not suppress the diagnostics.
- `mise test-frontend` runs the frontend suite.
- The server, browser-component, and Storybook Vitest projects run sequentially
  to bound peak memory while still executing the complete suite.
- `mise lint-frontend` and `mise test-frontend` may run independently; neither
  rewrites generated internationalisation code.
- Unit and component specs live next to source. Route specs should not start
  with `+`; use descriptive names such as `members.page.svelte.spec.ts`.
- Pure functions/classes can use Node Vitest. Mounted Svelte components,
  DOM/CSS/localStorage/drag behavior, context, and `$effect` runtime behavior
  need browser/component tests.
- Do not give one call-order mock (`mockResolvedValueOnce` chains) to work
  that runs concurrently, such as registration on several servers. The order
  can change between runs. Give each caller its own mock, or select the result
  from the call arguments.
- Keep debounce assertions independent of browser-suite scheduling: use fake
  timers or dispatch the complete input value synchronously instead of timing
  multi-keystroke `userEvent.type` calls against the production delay.
- Before you change the classes or markup of a shared component or utility,
  search all specs, including route and e2e specs, for the old class names,
  test IDs, and labels. Specs of other components often assert on them.
- Before you change when the app sends a request, search all specs, including
  `e2e/`, for the name of that RPC. Some tests assert that a screen does not
  send a request, for example `UserService/ListUsers`. Such a test keeps a
  design rule; find the FDR or ADR for the rule before you change the test.
- Hover styles only apply where `(hover: hover)` matches, and the headless
  browser in CI reports no hover support. Test hover styles with
  `it.skipIf(!matchMedia('(hover: hover)').matches)`, and test keyboard focus
  styles without that condition.
- Pin the clock with `vi.useFakeTimers({ toFake: ['Date'] })` and
  `vi.setSystemTime` in tests that group or label dates, such as Today,
  Yesterday, or a month. Relative instants such as "now minus 24 hours" land on
  the wrong calendar day around daylight-saving changes. Restore real timers in
  `afterEach`.
- E2E is for real backend/NATS/WebSocket/multi-user/cross-route behavior.
- A cold `page.goto` or `page.reload` starts without a resume cursor and loads
  fresh data from the server. To test resume or catch-up behavior, keep the
  page loaded and force a reconnect, for example by closing the socket from a
  `page.routeWebSocket` handler (see `e2e/early-commands.test.ts`).
- Page objects that open a canonical entry route must model its actual landing
  page. If a method promises a child page, first open the entry route, then
  select and wait for that child page. When an entry route changes, inspect all
  page-object methods and callers that depend on its landing page.
- When changing multi-server authentication or shared chat providers, cover an
  authenticated remote server with an anonymous origin server.
- Use helpers from `$lib/test-utils` rather than re-rolling connection/context
  mocks.
- Test code that calls the ConnectRPC API against an in-memory fake server
  rather than mocking `@connectrpc/connect`, `@connectrpc/connect-web`, or an
  API module. `fakeServer(routes)` gives an API config for an API factory, and
  `createTestServerScope({ routes })` serves a component. Register handlers from
  `mockService(Service)`: they keep the method types, so wrong fixture shapes
  fail type checking, while the real client, interceptors, and mapping run.
  Assert on `receivedRequest(handler)` and `receivedContext(handler)` (headers,
  timeout). Test cancellation with `AbortSignal.abort()` and expect
  `Code.Canceled`. Throw a `ConnectError` from a handler to test an error.
- To replace parts of the frontend client in a spec, mock `$lib/client` and
  spread `clientMockDefaults` from `$lib/test-utils/clientMock` first, so the
  mocked module keeps every export. Do not import the original module in the
  mock factory: in browser specs, that import can hang.
- Mock the `/chat/[serverId]` scope with `createTestServerScope` from
  `$lib/test-utils/serverScope.svelte`. Replace the scope module with the
  `serverScopeModule` of that file, call `createTestServerScope` in
  `beforeEach`, and change the fixture's state in tests. Do not write a new
  `useServerScope` mock by hand. The fixture's store also serves as its
  `serverUi` state; add fake UI members, such as `voiceCall`, with the `ui`
  option. A spec with a hand-written store mock replaces
  `$lib/state/server/serverUi` with `serverUiIsStore` from
  `$lib/test-utils/serverUiMock`.
- `vitest-setup-server.ts` replaces `fetch` in the Node specs. A request that
  a spec does not stub fails immediately, so no spec reaches the network.
  Stub `fetch`, or the client module that sends the request, in each spec
  that needs a response.
- `vitest-setup-client.ts` imports `@chatto/client/svelte` and
  `$lib/query/client` before each browser spec. Because of this, `vi.mock` of
  `$lib/query/client`, `$lib/query/queryClient`, or
  `@tanstack/svelte-query` in a browser spec has no effect. Keep the setup
  imports small: a module that the setup file imports cannot be mocked by a
  spec. Test against the
  real `queryClient`: control the reads through the mocked API, and let the
  setup file clear the cache after each test.
- Use `expect.element(...)` for DOM assertions and flush after Svelte state
  mutations when needed.
- For focused component tests, filter to the relevant test instead of initially
  running the entire spec. Use a plain substring without regular-expression
  characters such as `+`:

```sh
mise x -- pnpm --filter chatto-frontend exec vitest --run \
  src/path/Component.svelte.spec.ts -t 'plain substring'
```

- If Vite reloads after first-run dependency optimization and then stops making
  progress, terminate the test and rerun it once with the warmed cache.
- E2E runs locally without Docker/Tilt/OrbStack; Playwright starts its own
  embedded-NATS Chatto binary.
- For performance work, capture a baseline before changing code and compare it
  with the candidate on the same machine and under the same fixture settings.
  The performance suite records five samples by default, compares their
  medians, and retains every raw sample in the result file:

```sh
CHATTO_E2E_PERF_RESULT_PATH=/tmp/chatto-performance-base.json \
  mise test-e2e-performance

# Make the performance change, then measure it with the same settings.
CHATTO_E2E_PERF_RESULT_PATH=/tmp/chatto-performance-candidate.json \
  mise test-e2e-performance

mise compare-e2e-performance -- \
  /tmp/chatto-performance-base.json \
  /tmp/chatto-performance-candidate.json
```

Do not compare results from different machines, fixture sizes, measurement
versions, or sample counts. Use `CHATTO_E2E_PERF_SAMPLES` only when both runs
use the same value. Inspect the raw samples and min/max statistics when a
median moves unexpectedly; do not optimize against a single observation.

- Prefer targeted e2e runs before the full suite:

```sh
mise x -- pnpm exec playwright test e2e/dm.test.ts --retries=0
mise test-e2e
```

- Do not use raw `waitForTimeout`; use observable assertions or shared timeout
  constants. The only exception is documented wall-clock timing.
- Test realtime features from the receiver's perspective too, not only the actor.
- Permission tests need both allowed and denied cases.
- Use stable selectors (`data-testid` where needed) and unique message/body text.
- Monitor browser console/page errors in e2e when touching runtime behavior.

## Storybook

- Add or update stories for reusable components in `src/lib/ui/`,
  `src/lib/ui/form/`, and `src/lib/components/admin/`.
- Update stories when component props, variants, or design tokens change.
- Use addon-svelte-csf v5 conventions; pass `asChild` on `<Story>` blocks that
  contain markup.
- Stories should document behavior through realistic variants, not long prose.
- Literal fixture copy local to a story is exempt from application catalogs.
  Production component and route strings still require British English and
  German, plus US English overrides where wording differs.
- The app preview uses Chatto tokens; do not retint Storybook manager/docs chrome.
- Route accessibility coverage lives in `e2e/accessibility.test.ts`. Keep its
  representative public, authenticated, mobile, admin, overlay, right-to-left,
  and call scans free of blanket axe exclusions. Add a scan when you add a page
  or overlay. Overlay scans include only the overlay, because an open overlay
  can cover page controls that another scan covers.

## PWA And Assets

- PWA manifest/icons live under `static/`; regenerate icons with
  `scripts/generate-icons.mjs` when the source changes.
- The service worker shell should keep API/auth/live/uploaded-asset requests
  network-only unless an FDR/ADR says otherwise.
