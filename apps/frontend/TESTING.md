# Frontend test guide

## Fixtures and browser tests

- Use `await` with `render`, `rerender`, and `unmount` in Svelte browser tests.
- Use `toHaveTextContent` for the whole text, including an empty string.
  Use `toMatchTextContent` for a substring or a regular expression.
- Do not give one call-order mock (`mockResolvedValueOnce` chains) to work
  that runs concurrently, such as registration on several servers. The order
  can change between runs. Give each caller its own mock, or select the result
  from the call arguments.
- Keep debounce assertions independent of browser-suite scheduling: use fake
  timers or dispatch the complete input value synchronously instead of timing
  multi-keystroke `userEvent.type` calls against the production delay.
- `vite.config.ts` sets the wait limit of `expect.poll` and `expect.element` for
  all component tests, and `vitest-setup-client.ts` sets the limit of
  `vi.waitFor`. Do not add a limit to a single assertion.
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
- In browser specs, mock the required `$app/navigation` exports explicitly.
  With SvelteKit 3, calling `importOriginal()` in this mock can stop Vitest
  before it collects any tests. Include exports used by child components.
- Mock the `/chat/[serverId]` scope with `createTestServerScope` from
  `$lib/test-utils/serverScope.svelte`. Replace the scope module with the
  `serverScopeModule` of that file, call `createTestServerScope` in
  `beforeEach`, and change the fixture's state in tests. Do not write a new
  `useServerScope` mock by hand. The fixture's store also serves as its
  `serverUi` state; add fake UI members, such as `voiceCall`, with the `ui`
  option. A spec with a hand-written store mock replaces
  `$lib/state/servers/serverUi` with `serverUiIsStore` from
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

## Performance

Run from the repository root. Compare the baseline and candidate on the same
machine with the same fixtures. The suite records five samples by default.

```sh
mkdir -p .context
CHATTO_E2E_PERF_RESULT_PATH="$PWD/.context/chatto-performance-base.json" \
  mise test-e2e-performance

# Make the performance change, then measure it with the same settings.
CHATTO_E2E_PERF_RESULT_PATH="$PWD/.context/chatto-performance-candidate.json" \
  mise test-e2e-performance

mise compare-e2e-performance -- \
  "$PWD/.context/chatto-performance-base.json" \
  "$PWD/.context/chatto-performance-candidate.json"
```

Do not compare results from different machines, fixture sizes, measurement
versions, or sample counts. Use `CHATTO_E2E_PERF_SAMPLES` only when both runs
use the same value. Inspect the raw samples and min/max statistics when a
median moves unexpectedly; do not optimize against a single observation.

## End-to-end tests

- Prefer targeted e2e runs before the full suite:

```sh
mise x -- pnpm --filter chatto-frontend exec playwright test e2e/dm.test.ts --retries=0
mise test-e2e
```

- Do not use raw `waitForTimeout`; use observable assertions or shared timeout
  constants. The only exception is documented wall-clock timing.
- Test realtime features from the receiver's perspective too, not only the actor.
- Permission tests need both allowed and denied cases.
- Use stable selectors (`data-testid` where needed) and unique message/body text.
- Monitor browser console/page errors in e2e when touching runtime behavior.

The bundled frontend uses `createOnDemandClient()` in the standard suite.
The reconnect tests check for `LIVE_ONLY` and zero snapshot frames on startup
and after cursor expiry. The protobuf tests also exercise `SNAPSHOT` clients.

## Storybook

- Add or update stories for reusable components in `src/lib/ui/`,
  `src/lib/ui/form/`, and `src/lib/components/admin/`.
- Update stories when component props, variants, or design tokens change.
- Use Storybook's built-in Svelte CSF. Import `defineMeta` from
  `@storybook/sveltekit`. Pass `asChild` on `<Story>` blocks that contain markup.
- If a story sets `$app` mocks, set `parameters.docs.story.inline` to `false` in
  `defineMeta` so each example on the docs page has its own mocks.
- Stories should document behavior through realistic variants, not long prose.
- `.storybook/preview.ts` sets the wait limit of `waitFor` and `findBy*` for all
  play functions. Do not add a limit to a single story.
- `Screens` stories render the real route page. Wrap a server page in
  `src/stories/screens/ServerScreen.svelte` and supply its data with the `api`,
  `routes`, `store`, or `ui` options of `createTestServerScope`. Set the current
  route with `beforeEach={mockRoute(id, params)}`. A screen must not send
  requests to a server.
  For a settings or administration page, use `SettingsScreen.svelte` and add its
  example data to `settingsServer.ts`.
  The room screen uses a real server store with a fake API from
  `src/stories/screens/roomServer.ts`. Use this method only for a page that
  needs the real store.
- Literal fixture copy local to a story is exempt from application catalogs.
  For production strings follow the [catalog conventions](../../.agents/skills/chatto-i18n-hygiene/catalogs.md).
- The app preview uses Chatto tokens; do not retint Storybook manager/docs chrome.
- Route accessibility coverage lives in `e2e/accessibility.test.ts`. Keep its
  representative public, authenticated, mobile, admin, overlay, right-to-left,
  and call scans free of blanket axe exclusions. Add a scan when you add a page
  or overlay. Overlay scans include only the overlay, because an open overlay
  can cover page controls that another scan covers.

## Local browser setup

- `mise dev` creates development bootstrap users. Sign in as `alice` (server
  owner) or `bob` with the password `foobar123`. `cli/chatto.toml` defines
  these users. Use `mise dev-full` for features that need email, LiveKit,
  Authling, or replies from TestBot.

## Client test shards

CI runs the Chromium client project on two runners. The sequencer in
`scripts/client-test-sequencer.ts` assigns the slowest files first, then fills
the lighter shard with other files. Every file gets a weight even if it is new.
To refresh the estimates, compare per-file times in both client job logs across
several runs. Use rounded seconds for consistently slow files. Do not use a
runner's local cache to assign files because the runners must agree on ownership.

## Selecting tests

- Unit and component specs live next to source. Route specs should not start
  with `+`; use descriptive names such as `members.page.svelte.spec.ts`.
- Pure functions/classes can use Node Vitest. Mounted Svelte components,
  DOM/CSS/localStorage/drag behavior, context, and `$effect` runtime behavior
  need browser/component tests.
