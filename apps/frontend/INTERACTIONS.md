# Frontend interactions

## Scrolling and navigation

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
- For a submenu, put `MenuSubmenu` in a `MenuSection` inside `ContextMenu`.
  Supply the icon, label and child commands. The submenu opens beside the
  parent when space permits. In a sheet or a narrow window, it shows the
  commands in the same panel and supplies the Back button.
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

## Admin And Settings UI

- Management and settings share `Panel`. Check both when changing it.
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
  `layout="flush"` when rows or tables own that gutter. Free-standing page controls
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
- Treat undecodable realtime frames and unknown top-level frames as fatal for
  that socket. Protocol 4 makes additive semantic event variants
  skippable because the common cursor stays outside the event `oneof`.
- Application code must leave realtime transport ownership to the central
  coordinator: only the URL-active server keeps a persistent WebSocket, while
  inactive servers use serialized short-lived catch-ups over the same stream.
- Guard subscription creation on authentication/server availability to avoid
  reconnect loops.
- For virtualized lists (`virtua`), use real wheel interaction in e2e tests; raw
  `scrollTop` writes are unreliable.
