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

Follow the relevant [implementation rules](IMPLEMENTATION.md) before editing.

| When changing                                                         | Read                                                                 |
| --------------------------------------------------------------------- | -------------------------------------------------------------------- |
| State, stores, rendering, server scope, chunks or desktop integration | [Architecture](IMPLEMENTATION.md#architecture)                       |
| Routes, links or modals                                               | [Routing](IMPLEMENTATION.md#routing-and-navigation)                  |
| Connections, sessions, storage, permissions, API or realtime          | [Connections and privacy](IMPLEMENTATION.md#connections-and-privacy) |
| Service worker, manifest or icons                                     | [PWA and assets](IMPLEMENTATION.md#pwa-and-assets)                   |

The URL selects the server. A mounted `ServerScope` has a fixed identity.
Clear copies of server data at store boundaries. Keep credentials private
and separate from catalogue metadata.

- Do not store chat data on the device. Projections, timelines, member lists,
  notification state, and the resume cursor exist only in memory, so a page
  load starts without a cursor and reads fresh state at catch-up. Device storage
  holds only the server catalogue, authentication records, and UI preferences.
  See [ADR-107](../../docs/adr/ADR-107-keep-chat-data-out-of-device-storage.md).
- Treat authorization loss, message deletion, key shredding, and account
  deletion as asynchronous privacy boundaries. Clearing current render state
  is insufficient: invalidate or fence older reads and optimistic rollbacks,
  and apply the boundary to every response that can arrive later.

## Svelte 5 Rules

For Svelte changes follow the [Svelte rules](IMPLEMENTATION.md#svelte-5-rules),
including the reactive escape hatch policy. Use event handlers for actions
and derived state for computed values.

## UI And Styling

- Whatto Chatto (`apps/whatto-chatto/`) compiles the components in
  `src/lib/ui/` and the stylesheets for its design-system tour. A change to the
  properties of a component that the tour shows fails its type check; correct
  the demo in `apps/whatto-chatto/src/lib/design/demos/` in the same change.
- Read [DESIGN_SYSTEM.md](DESIGN_SYSTEM.md) before changing visible UI, stylesheets,
  or Tailwind and Iconify configuration. It is
  the canonical guide for choosing components, semantic utilities, tokens, and
  Storybook coverage.
- Follow [Action labels](DESIGN_SYSTEM.md#action-labels) when adding or changing
  actions in menus, action sheets, or buttons.
- Use the relevant [interaction guide](INTERACTIONS.md) section for scrolling,
  navigation, floating UI, settings, pagination or realtime updates.
- Show a failed operation to users with `errorMessage()` or `toastError()` from
  `$lib/utils/errorMessage`, and pass a localized fallback for the operation.
  The helper localizes access, network, and conflict errors, shows server text
  only for validation and limit errors, and hides discarded stale responses.
  ESLint rejects inline `error instanceof Error ? error.message : ...`
  conversions.

## Internationalization

Use the [catalog conventions](../../.agents/skills/chatto-i18n-hygiene/catalogs.md)
for visible text, formatting and RTL layout. Update `en-GB` and all complete
translations together. Use `$lib/i18n/messages`. Keep user content untranslated.
Use `chatto-i18n-hygiene` for audits.

## Testing

- The developer verifies visible changes in a browser (for example with
  Playwright MCP or Chrome DevTools MCP) and runs relevant automated tests.
  Check usability, accessibility, mobile layouts, dark mode and RTL where
  applicable. See [local browser setup](TESTING.md#local-browser-setup).
- Follow [test selection](TESTING.md#selecting-tests) for specs.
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
- Follow the [test guide](TESTING.md) when changing fixtures, browser tests,
  shared markup or RPC timing. Use its performance section for benchmarks.
- Add or update [stories](TESTING.md#storybook) for reusable UI changes.
