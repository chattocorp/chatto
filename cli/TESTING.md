# Backend test and profiling guide

Start in `cli/` for Go commands. Use the repository root for mise tasks.
For source debugging, map import paths with Delve's `substitute-path`
or use `-trimpath=false` for that debug build only.

## Test fixtures and concurrency

- Tests that use `setupTestCore` or `newConnectAPITestEnv` get their own embedded NATS
  server, but background workers still run concurrently with test code.
  Restore package state in `t.Cleanup`, including changes made through
  `log.SetDefault` or `linkpreview.AllowLocalhostForTesting`. A clean `-race`
  run of the whole package does not prove that tests are safe; run affected
  tests together with `-race -count=N`.
- A test helper that deletes a JetStream stream and then creates one with the
  same name on the same server must also remove the stream's directories.
  nats-server moves a deleted stream's directory aside and removes it in the
  background. When an earlier removal is still running, the move fails and
  the server ignores the error. The new stream then recovers the old
  messages. `testutil.ResetChattoJetStream` shows how to remove them.
- Prevent timing races in tests that use background work:
  - Use the smallest fixture that exercises the contract. Use
    `newRuntimeStateTestKV` for bucket-backed components and
    `newTestEventHarness` for individual projections. Use a complete core when
    the test exercises application integration.
  - Use `testutil.StartService` to own a service's readiness and shutdown. It
    reports early exits and shutdown errors, and waits for the service before
    earlier cleanup callbacks close its dependencies. Do not discard `Run`
    errors or cancel a worker without waiting for it to stop.
  - Install dependency replacements before workers start. Use `newTestCore`,
    configure the dependencies, then call `startCoreServices`. A test that
    needs faults during a run must install a synchronized fault provider
    before startup; do not replace live fields.
  - For a race fix, force the relevant ordering with channels, storage gates,
    or `testing/synctest` where applicable. Check both the immediate operation
    contract and the asynchronous completion contract. A fixed delay or a
    larger timeout does not establish either contract.
  - Wait for the condition that you assert, for example with `WaitCurrent` on
    the owning projection or materializer. Do not use `time.Sleep` to wait for
    background work.
  - A wait helper must return only on the expected result. Fail on every other
    error. A helper that accepts any error as success can hide a context
    deadline.
  - Start a `testContext(t)` deadline after slow fixture setup. Otherwise the
    setup uses the deadline of the operation under test.
  - Do not count all subscriptions on a connection. Durable workers open and
    close an inbox subscription for each JetStream pull. An idle worker keeps
    one pull open for up to 30 seconds. Count only the subjects that the test
    is about.
  - Give each simulated replica its own connection with `newReplicaConn` or
    `startReplica`, as in production. Replicas that share one connection seldom
    lag each other, and a stopped core's pull can stay open for a short time.
  - Wait until a replica has the setup facts before you send it a command. A
    first authorization check can read a projection that lags and return
    `ErrNotFound`.
  - Do not let a running worker and the test process the same facts. Use a
    core without that worker when the test does the work itself.
  - Do not poll an object store `List` while writers change the store. A
    concurrent replacement can stop the listing for 5 seconds.
- Treat fixture and setup errors as fatal before using returned values. Never
  discard an error from helpers such as `CreateRoom` or `CreateUser` and then
  dereference the result; fail the test at the setup call instead. In core
  tests, use `mustCreateUser`, `mustCreateRoom`, and `mustCreateRoomGroup`
  from `fixtures_test.go`.
- `JoinRoom` is a self-service operation. The actor must be the account that
  joins. Use `AddMember` when an authorized account adds a different account
  during test setup.
- Tests that mutate a projection wired into a running `ChattoCore` must append
  the fact through `EventPublisher` and wait for the owning projector. Reserve
  direct `Apply` calls for isolated projection tests, using monotonically
  increasing stream sequences.
- Permission tests need positive and negative cases.
- DM behavior needs explicit coverage when touching room/message/permission logic.
- Endpoint tests for `/auth/test/*` or `/webhooks/test/*` require
  `//go:build test_endpoints`.
- Use `go-smtp-mock` with `MultipleMessageReceiving: true` and
  `WaitForMessages` to avoid email-test races.

## Multi-Server Smoke Tests

Unit tests with `httptest` can miss integration faults between real servers,
such as the ConnectRPC `/api/connect` mount prefix. When a feature makes one
Chatto server contact another, run a local smoke test with more than one
server.

- Build a test binary from `cli/`. The `bootstrap` tag seeds accounts. The
  `test_endpoints` tag lets the SSRF-guarded outbound client connect to
  loopback addresses:

  ```sh
  mkdir -p ../.context/e2e
  CGO_ENABLED=0 mise x -- go build -tags 'bootstrap nomsgpack test_endpoints' \
    -o ../.context/e2e/chatto .
  ```

  To test the bundled client in a browser, run `mise build-frontend` first.
  The binary embeds the frontend build.

- Give each server its own directory under `.context/e2e/`. Run
  `../chatto init -c chatto.toml` there. Then set a unique `webserver.port`,
  the matching `webserver.url` with a free workspace port, and
  `nats.embedded.http_port = 0` so that the monitoring ports do not collide.
- Add a `[bootstrap]` section with one human user and one bot. Do not use a
  reserved login such as `owner`. Give the bot the permissions that the
  scenario needs and a `credential_file`. The bot's API key authenticates
  admin RPCs without privileged mode. From `.context/e2e/`, use the URLs of
  the two running servers in `SERVER_A` and `SERVER_B`.

  ```sh
  curl -s -X POST -H 'Content-Type: application/json' \
    -H "Authorization: Bearer $(cat a/bot.key)" \
    -d "{\"origin\":\"$SERVER_B\"}" \
    "$SERVER_A/api/connect/chatto.admin.v1.AdminServerService/CreateNeighbor"
  ```

- Start a server only after the servers that it contacts at boot are
  listening. Otherwise its first background pass can fail.
- Sign in as the bootstrap user with an available browser tool suited to the
  task, such as Playwright MCP or Chrome DevTools MCP, to verify client
  behavior. Inspect network requests to verify which origins the client
  contacts.
- Stop every server process before you hand control back to the user.

## Local Profiling

- Store local benchmark/profiling artifacts under `.context/bench/`.
- From `cli/`, run
  `mise x -- go test -timeout 2m ./internal/core -run '^$' -bench '^Benchmark(NATSRecovery|PendingUploadScan|IdleUploadCleanup)$' -benchmem`.
  Recovery measures the work after reconnection with up to 10,000 read markers.
  Allocation counts include the embedded NATS server. The outgoing message
  count includes background work on the same connection. The upload benchmark
  measures candidate selection with no pending uploads and up to 100,000
  attached assets. The idle cleanup benchmark uses up to 1,000 stored objects
  and 1,000 live sessions. The pass should send no requests to JetStream.
  It excludes lease renewal and the one-time check for legacy chunks.
- Run `mise bench-projections` for projection replay throughput, allocations,
  and retained Go heap. It uses a versioned deterministic protobuf fixture and
  reports room timeline, threads, and combined results at multiple history
  sizes. Benchmarks are explicit and do not run as part of `mise test`;
  ordinary tests only run the small fixture-validation test.
- Compare projection changes with repeated before/after runs on the same
  machine and Go version. Keep the fixture version constant, check both 10,000
  and 50,000-message retained-heap results, and reject memory improvements that
  cause an unacceptable replay-throughput regression.
- Run `mise bench-projections-profile` for exact retained-heap attribution.
  Profiles are written under `.context/bench/projections/`; exact allocation
  sampling is intentionally slower than the normal benchmark.
- Treat the synthetic projection benchmark as a regression and attribution
  tool, not a production RSS model. Confirm meaningful wins against a restored
  real EVT history before shipping them. If the fixture event mix changes,
  bump its version so results from different workloads are not compared.
- Run `mise bench-projections-store` to measure retained heap, request-path
  reads, and replay against a real EVT history. Set
  `CHATTO_BENCH_EVT_STORE_DIR` to a copy of a NATS data directory under
  `.context/bench/`. Use an absolute path or a path relative to `cli/`. Never
  use a live server's directory. The copy holds real user data; delete it
  after use.
- A projection memory change must not make request-path reads or replay
  noticeably slower. Before you ship one, run `mise bench-projections-store`
  on the target base and on the branch with the same data. Alternate the runs
  and compare them with `benchstat`. Check read latency and allocations, not
  only retained heap. Use a temporary `git worktree` for the base checkout.
- Run `mise bench-realtime-fanout` for the CPU cost of one message post in
  realtime delivery. It reports hub fanout for a fixed room audience with
  different numbers of other connections, and the mapping and encoding cost
  for each viewer. Compare changes with `benchstat` on the same machine.
- For realtime connection-memory work, negotiate production WebSocket
  compression and use an external load generator so client allocations do not
  enter the server profile.
- Validate connection-scaled memory with server RSS/runtime `Sys` deltas and
  active-connection heap profiles. Treat in-process `HeapAlloc` benchmarks as
  regression signals, not production RSS models.
- A development server with seed data does not show a cost that grows with
  the data. To find or confirm such a cost, restore a backup into a scratch
  data directory with `chatto restore`, and start one local server on it. Use
  a configuration without `[bootstrap]` sections, with `CHATTO_PUSH_ENABLED=false`
  and with email off, so the server does not contact push services or send
  mail. A message that you post in a room with a bot can call the outbound
  webhook of that bot. The restored data is real user data, with encryption
  keys if the backup includes them; delete it after use.
- To see what a server sends to NATS, subscribe to all subjects of the
  embedded NATS server for a fixed time, for example
  `nats sub '>' --server nats://<token>@localhost:<port> --subjects-only`, and
  count the subjects by family. Compare an idle server with a server that has
  one connected client. The NATS servers also exchange messages for
  replication that this method does not show.
- `tools/canary-metrics.sh` prints the health and NATS load signals of one
  deployment from Prometheus. Run it before and after a deploy.
- Startup CPU profile:
  `CHATTO_DIAGNOSTICS_STARTUP_CPU_PROFILE=.context/bench/startup.pprof`.
- Runtime pprof: set `CHATTO_METRICS_ENABLED=true`,
  `CHATTO_METRICS_PPROF=true`, and bind metrics to localhost.

## Idle community benchmark

From `cli/`, run:

```sh
mise x -- go test -timeout 12m -trimpath -tags test_endpoints -run '^$' -bench '^BenchmarkIdleCommunity$' -benchtime=1x ./internal/http_server
```

Compare an empty community with one that has 1,000 messages. Two replicas
share one embedded NATS server. The third case configures both replicas to
use the same local LiveKit simulator with no active calls. It reports room
list requests per minute. To run only this case, use
`-bench '^BenchmarkIdleCommunity$/^0_messages_livekit$'`. A 35-second warm-up lets the first periodic
source check establish the exact target of each projector. Use the same
warm-up and measurement window on both revisions. Each iteration measures
two idle minutes across both replicas to cover one full projector pull.
It reports per-minute averages and separate costs for two metrics scrapes
per replica. With `-benchtime=1x` the first scrape has a cold estimate cache
and the repeat scrape has a warm cache. Server API totals exclude direct gets. Outgoing
messages and payload bytes include background traffic on both connections.
KV sequence changes count committed writes. A separate observer counts
lease renewal attempts. The sample does not cover the 15-minute message UI
cleanup, hourly push reconciliation or traffic between NATS servers. It
also excludes the cost of checking an active stream. When a stream changes,
each replica reads its metadata once in addition to the per-filter lookups.
