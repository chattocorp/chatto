# Instructions for Agents Working in `cli/`

This file applies to backend code: Go services, ConnectRPC, NATS/JetStream,
authorization, live events, backup and restore, and backend tests.

## Non-Negotiables

- Chatto can run in more than one replica. Never use process-local
  serialization for correctness.
- Replicas can run different versions during a rolling upgrade. When you add or
  tighten a rule for credentials or sessions, such as a lifetime, a renewal
  limit, or client acceptance, enforce it where Chatto validates the record, not
  only where it issues or renews the record. An older replica can still write a
  record that does not obey the new rule.
- NATS JetStream/KV is the primary data store. Use JetStream OCC or KV
  `Create`/revision `Update` for uniqueness and cross-replica invariants.
- Durable domain state belongs in `EVT`; latest-value runtime state belongs in
  `RUNTIME_STATE` only when it is truly runtime/latest-value state.
- Services own their domain state and projections. Do not bypass service
  boundaries to access JetStream, KV, or projections from unrelated code.
- Call access is generation-bound. Use one call-state snapshot whenever an
  operation combines call identity and participants. For access credentials,
  capture the call ID and E2EE key reference from the same projected session,
  resolve that key reference, then revalidate both values before issuing
  access; fail or retry if the generation changed. Never assemble one response
  or credential from independent call-state reads.
- Do not log PII. Use opaque IDs, counts, Boolean values, event names, and safe
  hashes.
- Projections must not retain decrypted PII when encrypted source fields can be
  retained and hydrated at read boundaries. Keep derived lookup state
  non-plaintext, and never turn KMS or decryption failures into apparent
  absence, deletion, or a free uniqueness claim.
- Required encryption dependencies and projected key state must fail closed.
  Never treat unavailable key state as ordinary absence: generation,
  decryption, and shredding must return an error before mutating key material.

## Architecture Touchpoints

- `cli/internal/core` is domain logic and service/projection code.
- `backgroundComponents` in `core/background_components.go` lists the
  background components that `ChattoCore.Run` starts. Add a new component
  there. Do not start a goroutine in `Run` for it.
- `cli/internal/connectapi` is the protobuf/ConnectRPC API.
- `proto/chatto/core` holds lifecycle-specific internal protobuf packages. Its
  package names distinguish EVT, notification-log, runtime-state, key-material,
  cache-state, projection-snapshot, and transient live contracts.
- `proto/chatto/api/v1` holds public ConnectRPC API protobufs.
- The relevant `docs/architecture/` inventories, FDRs, and ADRs should move
  with architectural changes.
- Use the `chatto-jobs-implementation` skill before you add, change, or
  remove a background job type.
- Translate server texts with `internal/i18n` (ADR-129). Put the catalogs in
  `apps/frontend/messages/<locale>/server/<section>.json`, never directly in
  `cli/internal/i18n/messages/`, and run `mise sync-server-messages`. For
  email, select the locale from the request's `Accept-Language` header with
  `i18n.Default().Match` and store it with queued work. `ListFeatures` uses its
  request's `locale` field and the fallback rules in FDR-031.
- Store what queued work must do, not its result. A queued record holds IDs,
  codes, tokens, and their lifetimes. The worker renders or derives all other
  data, such as email text and HTML, when it runs. This keeps records with
  secrets small and lets template and translation changes apply to waiting
  work.

## Public APIs

- Public RPC API surface lives in ConnectRPC/protobuf or the planned wire
  protocol.
- Keep ConnectRPC transport thin: authenticate, decode, build responses, and
  delegate policy/domain work to shared services.
- Handlers return core errors directly. A shared interceptor maps them to
  Connect codes through the `connectError` table; do not call `connectError`
  in handlers. Code or tests that call a handler directly and inspect the code
  must use `errorCode`, because direct calls skip the interceptor.
- Core reports a missing resource with `core.ErrNotFound` or a more specific
  core sentinel. Do not return a JetStream error such as
  `jetstream.ErrKeyNotFound` for a missing resource. Check for
  `jetstream.ErrKeyNotFound` only in the code that reads the key-value bucket.
- Keep projected read hydration out of ConnectRPC handlers. Put per-response
  batching, bounded concurrency, include-map construction, and protobuf response
  assembly in small `*_assembler.go` helpers near the service that owns the
  response shape.
- Do not create a generic ConnectRPC loader package until multiple assemblers
  share the same non-trivial loading semantics. Prefer concrete assemblers plus
  small generic mechanics such as `internal/parallel`.
- Put operation-specific authorization in the core operation model for that
  behavior. Low-level `ChattoCore` helpers are not public transport entry
  points and may assume their caller already performed the appropriate gate.
- REST endpoints are acceptable for OAuth callbacks, webhooks, health checks,
  and uploaded assets. Public server discovery belongs to
  `ServerDiscoveryService.GetServer` in the ConnectRPC API. The public
  `GET /.well-known/chatto` JSON alias uses that same handler.
- `ServerDiscoveryService.GetServer` is compatibility-sensitive. Preserve its
  public CORS behavior, required JSON/protobuf fields, and OAuth discovery
  fields unless there is a rollout plan.

## Event-Sourced State And NATS

- `EVT` is the durable event-sourced stream. `SERVER_EVENTS` is historical and
  should not receive new runtime writes or live delivery paths.
- `RUNTIME_STATE` stores sessions, auth/workflow tokens, notification state,
  push subscriptions, cached previews, wrapped DEK records, and similar
  latest-value runtime data.
- For hot, high-fanout latest-value KV reads, let the owning model maintain one
  process-wide filtered watcher with an explicit initial-sync readiness
  barrier. Serve detached reads from that in-memory index, keep KV authoritative
  with `Create`/revision `Update`, and wait for the successful KV revision to
  reach the local watcher before returning when read-your-writes matters.
  Watchers belong to the process lifecycle, never to a request, user, or
  WebSocket goroutine.
- Bind every key-value bucket handle through `jetstreamutil.NewKeyValue`, and
  pass the bound handle in production wiring. A model can accept the
  `jetstream.KeyValue` interface only so that tests can inject faults.
  Chatto's buckets allow direct gets, so a plain `KeyValue.Get` can come from
  a lagging replica with an older revision or no entry. The bound `Get` reads
  through the stream leader. A hot path can read with `GetAnyReplica` to accept
  a result quickly. It must decide a miss or a rejection again with `Get`,
  unless a wrong negative result is harmless. Give the reason in a comment.
- Never refresh a shared stream, consumer, key-value, or Object Store handle.
  nats.go writes the cached information of a handle without a lock in
  `Stream.Info`, `Consumer.Info`, `KeyValue.Status`, and `ObjectStore.Status`
  or `Seal`. Reads through the same handle, including `GetMsg`, key reads,
  and `CachedInfo`, read that cache. To get fresh information, use
  `currentStreamInfo` or `currentConsumerInfo` in `core/storage.go`. They open
  a private handle for the same cost of one JetStream API request.
  `TestNoRefreshOfSharedStorageHandles` finds such calls on `storage` fields.
- Classify an OCC conflict with `jetstreamutil.IsSequenceConflict`, not with
  `errors.Is(err, jetstream.ErrKeyExists)`. A replicated stream reports a
  conflict with a write in progress as code 10164. nats.go reports that code as
  `ErrKeyExists` only from `Create`. Errors from `Update`, a revision-checked
  `Delete`, and raw publishes do not match it. A conflict does not prove that
  the other write is stored, because a write in progress can still fail.
  Thus, after `ErrKeyExists` from `Create`, read the key again before you use
  the stored record. A raw create-once publish
  (`WithExpectLastSequencePerSubject(0)`) can accept only `ErrKeyExists` as a
  stored duplicate.
- Give each KV watcher on `RUNTIME_STATE` exactly one key filter. JetStream
  scans every message block for a watcher with more than one filter. The
  bucket gets many writes and has thousands of sparse blocks. Thus, a
  multi-filter watcher can delay startup by seconds. Use one wildcard for all
  the necessary key families. Alternatively, use `watchKeyFilters`, which
  merges one single-filter watcher for each family.
- Do not rewrite a `RUNTIME_STATE` key with an unchanged value, unless the
  write intentionally refreshes the key's TTL. Each write adds a stream
  sequence and deletes the previous one.
- Projection-backed decisions need OCC tokens for the same event-log prefix as
  the projected state. Do not decide from a projection and publish against an
  unrelated stream tail.
- Treat OCC conflicts according to command semantics. For interactive
  replacement-style edits, do not replay precomputed events after a conflict.
  Either return a conflict so the client can preserve the draft and ask the
  user to reload, or re-read state and rerun authorization, validation,
  uniqueness checks, no-op detection, and event construction from the original
  command intent. Retry an unchanged event only when its meaning is proven to
  remain valid after intervening writes. Sparse patches avoid overwriting
  untouched fields, but detecting a stale edit to the same field requires a
  client-supplied revision.
- Publish a fact without an OCC guard only when its records and the
  permission to write them do not depend on state that a concurrent write can
  change. Use `AppendEventually` or `events.Unguarded()` for such facts. Every
  decision that reads state keeps its guard (ADR-033).
- Defaults required for a newly created aggregate must commit with its creation
  facts in the same atomic EVT batch. Do not reconstruct creation-time defaults
  later by scanning projections during startup.
- When a committed EVT fact requires a KMS, LiveKit, object-store, or other
  external side effect, that fact must provide a durable recovery path. Verify
  crash recovery, multi-replica discovery, lease handover, and bounded
  request-path cost.
- Treat a named durable consumer as a persisted, deployment-wide resource
  contract. Required effect consumers must not use inactivity cleanup, delete
  themselves on worker shutdown, or be deleted by one replica. Keep consumer
  creation, versioned names, rollout, and retirement application-owned rather
  than adding them to `events.DurableWorker`.
- Removing or incompatibly changing a durable consumer requires ADR-069's
  staged migration: stop its producers or overlap an idempotent replacement,
  exclude old binaries that can recreate it, then prove a stable drain or
  replacement cutoff before idempotent deletion. Treat skipped work as an
  explicit abandonment decision and update the NATS inventory. Never
  garbage-collect unknown `chatto-*` consumers merely because the current
  binary does not declare them.
- Match distributed lease ownership to the work lifecycle. Continuous polling
  workers may hold and renew a lease while running; periodic workers should
  attempt one lease acquisition per pass and wait outside the lease. Treat the
  lease as duplicate-work reduction rather than fencing, and log ownership
  changes or failures rather than every successful renewal. Enforce a
  cluster-wide periodic rate with shared expiring state, not a per-replica
  timer; retain cooldowns only after successful work so failures can retry.
- A periodic pass over a stream or a key-value bucket is not free: its cost
  grows with the data and continues for as long as the server runs. Give each
  pass a named interval constant, and write in its comment what one pass reads
  and how many requests that is for a given number of records. Read records in
  the listing where that is possible; do not get each record through the
  stream leader in a loop. Use a long interval for a safety net behind a
  durable job. After a pass that failed, use a shorter retry delay.
- Do not add a read through the stream leader to a path that runs for each
  request before you count the reads. Wait only for the subjects that the next
  read depends on, read their positions concurrently, and keep the list of
  subjects next to the read that it protects.
- Subject/key shapes are part of the storage contract. When changing them,
  update constructors, parsers, tests, architecture docs, and e2e coverage.
- For mixed records in one stream or KV bucket, encode discriminators in the key
  prefix so reads can filter by subject/prefix without deserializing everything.
- Follow ADR-114 when you add or change storage. Resource names,
  configurations, subjects, key shapes, value encodings, and durable consumer
  names are persisted contracts. Never change them as a refactor. Checklist:
  - Use an existing resource if possible. For a new stream, bucket, or Object
    Store, add it to `internal/natsresources` with its backup policy, add a
    configuration function in `core/storage.go`, and extend
    `TestStorageConfigsArePinned`.
  - Use names from `natsresources`, not string literals.
  - Encode a new record type as protobuf in the package for its storage
    contract. Do not add JSON record types or import public API protobufs.
  - Give each key family one builder and a snake_case prefix. Derive watcher
    filters from the same prefix. Hash secret key input with the HMAC helpers
    in `core/runtime_token_keys.go`.
  - Check for a missing key with `errors.Is(err, jetstream.ErrKeyNotFound)`.
    Reads never return `jetstream.ErrKeyDeleted`.
  - Add each new durable consumer to `durableWorkerDiagnosticSpecs`.
- Projection snapshots are disposable acceleration data, never recovery data.
  Bind them to the durable EVT incarnation identity in stream metadata as well
  as the stream name and cutoff sequence; reject missing, corrupt,
  incompatible, or future snapshots by replaying EVT. Do not use
  `StreamInfo.Created` as a persisted identity.
- Keep Chatto's EVT incarnation metadata key, generation, format validation,
  and lookup in `internal/evtstream` or application composition. Reusable
  projector restore mechanics receive an application resolver and treat its
  result as an opaque, non-empty value. Resolve identity from the same fresh
  `StreamInfo` as restore sequence bounds; framework code must not impose
  Chatto's metadata key or identity syntax. Bind the resolved identity to the
  projector run, capture it with snapshot state and cutoff, and publish that
  captured value rather than caching an identity separately in worker wiring.
  Check identity immediately before and after the capture barrier; never hold
  the projection apply barrier across NATS or other external I/O.
- Keep the package dependency direction application/core code ->
  `internal/evtstream` -> the `github.com/chattocorp/chatto/pkg/events` shared
  module. Chatto's `evtv1.Event` codec,
  aggregate subjects, event tokens, typed publisher/projector constructors, and
  envelope-aware effect consumers belong in `internal/evtstream`.
  The framework lives in the independently versioned `../pkg/events` module.
  It remains an unstable incubation surface and must not import Chatto
  protobufs or `internal/evtstream`. Keep its production imports within the
  reviewed allowlist in `../pkg/events/AGENTS.md`; application-wide helpers
  must not become hidden extraction dependencies. Keep its tests portable too:
  test infrastructure may add `nats-server/v2`, but must not borrow other
  Chatto packages or unrelated third-party helpers.
- Drive reusable framework API changes from external-package consumer
  contracts with non-Chatto envelopes. Do not add generic framework surface
  merely to shorten Chatto wiring.
- Keep embedded NATS process mechanics behind the independently versioned
  `github.com/chattocorp/chatto/pkg/natsruntime` module from ADR-058. Chatto
  retains its configuration, listener, authentication, monitoring, logging,
  storage, and deployment policy in `internal/embedded_nats`; the shared module
  must not import Chatto packages.
- Keep raw XChaCha20-Poly1305 and 256-bit key-wrapping primitives behind the
  independently versioned `github.com/chattocorp/chatto/pkg/datacrypto` module
  from ADR-060. Chatto retains its associated-data formats, legacy cipher path,
  key references and hierarchy, envelope serialization, storage, KMS, cache,
  rotation, and cryptographic-erasure policy in `internal/encryption`; the
  shared module must not import Chatto packages.
- Keep TOML file loading and struct-tagged environment overrides behind the
  independently versioned `github.com/chattocorp/chatto/pkg/appconfig` module
  from ADR-061. Chatto retains its configuration schema, environment names,
  compatibility aliases, defaults, normalization, validation, generated
  examples, and CLI flag policy in `internal/config` and `cmd`; the shared
  module must not import Chatto packages or tighten existing configuration
  compatibility implicitly.
- Snapshot restore codecs must be transactional on error and must account for
  compatibility state preloaded before projector startup. Privacy-review every
  persisted field: do not snapshot decrypted bodies, raw PII, credentials,
  unwrapped keys, or state that would weaken crypto-shredding.
- Give every snapshotted projection one opaque, projection-scoped contract ID.
  The contract covers serialized state, replay semantics, consumed event
  families, and cutoff meaning. If restoring an existing snapshot would no
  longer equal replaying EVT through its cutoff, bump the contract ID. Treat
  IDs only as bounded path-safe equality tokens, never as ordered versions.
  Scope both generation paths and pointer keys by projection and contract so
  different contracts never read or overwrite each other. Keep pointers on a
  durable revisioned store and publish them with OCC; a process lease is not
  fencing. Capture the contract once during projector configuration and use
  that same value for restore and publication; do not duplicate it in wiring.
  Carry cutoff, creation time, EVT incarnation, and contract metadata in
  the pointer.
  Allow same-cutoff refreshes for retention, but do not republish a fresh,
  unchanged generation merely because a process restarted. Reject regressing
  captures, and use pointer revision OCC to prevent concurrent writers from
  replacing newer history.
  Scope generation object paths by encryption-key epoch. NATS Object Store TTL
  and marker-verified S3 age expiry may remove referenced generations; loaders
  must treat absence as a normal cold-replay condition.
- Snapshot contract IDs combine a manual restore-semantics token with a
  fingerprint of the codec's reachable protobuf schema. Keep only the current
  snapshot message: a schema change automatically selects a new
  contract-scoped generation, while an old binary retains its own schema and
  namespace. Bump the manual token when `Apply`, replay, cutoff, or restore
  semantics change without a schema change.
- Each codec declares its semantic token in its `snapshotContractID("vN", ...)`
  call. Read the current token there before you bump it. Keep password
  verifiers, auth generations, external identity subjects, and OAuth consent in
  the independently cold-replayed `UserAuthProjection`; never add them to a
  profile snapshot schema or codec.
- Every projection owns its ordered EVT consumer, snapshot restore, and replay
  frontier. A usable snapshot starts only that consumer after its cutoff; a
  missing snapshot cold-replays only its owning projection. Keep global boot
  readiness gated on every required projection becoming current. Release
  boot-time sequence waiters when installing a restored cutoff, and test
  all-restored, partial, corrupt, future, tail-replay, and restore-in-flight
  waiter interleavings.
- Keep projection `Subjects()` precise as the logical application and readiness
  contract. Prefer one physical replay filter where practical. In particular,
  benchmark a broad wildcard combined with sparse extra families against one
  broader `ReplaySubjects()` filter on real EVT history: JetStream multi-filter
  scanning can cost more than delivering extra envelopes, and the projector
  rejects non-logical subjects before protobuf decoding.
- Projection snapshot methods are optional. Locally checkpointed projections
  own disposable derived state and must bind it to a stable projection key,
  contract ID, EVT stream incarnation, and retained sequence bounds. A
  successful `Apply` must atomically persist both its materialized changes and
  the supplied logical EVT sequence.
- Give each projection exactly one restore authority: shared snapshots or a
  local checkpoint, never both. Missing, corrupt, incompatible, future, or
  retention-gapped local state may be reset and replayed; transient filesystem
  and volume failures must fail startup without destructively resetting a
  potentially valid checkpoint. Define backup exclusion, deletion, and
  plaintext/privacy behavior for each checkpointed feature.

## Realtime Event Sources

- Durable facts publish to `evt.>` through `EventPublisher`; JetStream republish
  exposes committed facts on `live.evt.>`.
- Non-durable pubsub activity publishes `pubsubv1.PubSubEvent` values on
  `live.sync.>` through `publishUserPubSubEvent`,
  `publishRoomPubSubEvent`, or a typed batch of the same scopes. Do not let a
  caller supply an arbitrary pubsub subject. The publisher must derive the
  subject from the payload type and verify all scope IDs.
- A `live.sync.>` consumer must verify that the subject family, scope, suffix,
  and payload IDs agree before it performs authorization. Reject wildcards,
  extra tokens, unknown suffixes, and cross-user or cross-room mismatches.
- Pick one delivery path per conceptual update. Do not double-publish both a
  durable event and a pubsub event for the same UI change.
- Do not publish from projector `Apply` methods; every replica runs projectors.
- Do not use a locally published NATS message as a global ordering fence for
  JetStream republish or messages from other replicas. Tie projection snapshots
  and stale-event suppression to authoritative EVT stream sequences.
- `StreamMyEvents` is the authorized gate for realtime delivery. It waits for
  projection readiness and filters per subscriber before publishing events.
- New client-visible event types require a dedicated payload in
  `proto/chatto/realtime/v1/events.proto`, a matching `RealtimeEvent` union
  member, authorization and mapping coverage, frontend subscription handling,
  generated clients, documentation, and tests. Public names and compact field
  numbers must not expose whether the source is `Event` or `PubSubEvent`.
  Client-facing `PubSubEvent` variants must reference the public payload
  directly, while the explicit mapper keeps the private union as the allow-list
  for cursorless events. If a visible room timeline event is added, also update
  the Connect timeline assembler and mapping tests.

## Authorization And RBAC

- Core authorization source of truth lives around `cli/internal/core/permissions.go`,
  `permission_resolver.go`, `can.go`, FDR-001, ADR-040, ADR-096, and ADR-105.
- Users are server-scoped. Spaces and rooms may be discoverable, but room
  message access requires room membership.
- Each direct-user or explicitly assigned role contributes its nearest
  room/group/server decision. Denies win across those subjects. The implicit
  `everyone` role supplies the scoped baseline: a named allow overrides an
  everyone deny only at the same or a nearer scope.
- Effective owner means durable `owner` role or verified email matching
  `owners.emails`. Owners are entitled to every permission, but the owner
  override is effective only while the owner's session has selected the owner role in Shield Mode. Without it, owners resolve through the rules above like other users.
  Entitlement paths (bot owner ceilings, delegation, privileged-mode
  availability) keep the override.
- Every transport that authorizes a human must attach the verified runtime
  credential with `authctx.WithCredential` before it calls core. A context
  without a credential counts as internal work and gets entitlement semantics,
  including the owner override and grants from protected roles.
- Work that outlives its request, such as realtime fan-out, call connections,
  notifications, and alerts, must choose its privileged-mode state explicitly.
  Use the state of the receiving session, or the unprivileged view when no
  single session applies. Use `withPrivilegedModeEvaluation` for a fixed state.
- DM membership is mandatory for all DM access. The DM scope then controls all
  `message.*` permissions. Owners do not bypass membership. Operators who are
  not participants cannot read or manage a DM.
- Humans and bots can create a DM through `RoomService.StartDM` with
  `message.post` at DM scope. Bots need an explicit grant within their owner's
  current authority. Participants can fetch an existing DM without posting
  permission. DM access still requires membership.
- Permission strings are opaque, stable identifiers. Punctuation helps humans
  recognize current identifiers, but it does not define authorization.
- Define permission inclusion explicitly in the Go permission catalog. Validate
  that each included permission exists and has compatible category and scope
  metadata. Currently, `message.read` includes
  `message.read-interactions`.
- Add permissions in Go first, regenerate frontend mirrors, and test scope and
  DM-scope behavior.
- Targeted operations are permission-gated, not rank-gated: role assignment uses
  `role.assign`, direct user permissions use `user.manage-permissions`, room
  bans use `room.ban-member`. A non-owner's role assignment authority is bounded
  by the target role's explicit scoped permission decisions; assigning requires
  every allow, revoking requires every allow and deny, and the `owner` role is
  owner-only.
- Authorization-sensitive event writes must evaluate authorization inside the
  target aggregate's OCC retry. Request-time authorization is the default. For
  cross-aggregate inputs, capture their authoritative tails, wait for the
  related projections, evaluate the complete decision, and confirm that the
  tails did not change during that decision. A conflict-free command may finish
  after a later concurrent revocation. Use ADR-068's whole-EVT boundary only
  for a genuine stream-wide invariant whose cost is worth contention with
  unrelated `evt.>` traffic. Record exceptional consistency choices in the
  relevant ADR or FDR. Do not add an authorization fence, epoch, or marker.

## Admin Interface

- Owners/admins can see operational metadata, not user content. Message/file
  visibility for moderation must be an explicit audited feature.
- Management routes live under `/chat/[serverId]/manage/`, with server-only
  pages under `manage/server/` and delegated room/group pages beside it.
- The shared admin `Panel` component is used in both management and settings
  surfaces; changes affect both.
- Implicit roles such as `everyone` must not be editable as normal assignments.

## Attachment URL Authorization

- `/assets/server/*` is unauthenticated and may serve only positively
  classified public server assets: current/historical avatars, server branding,
  and server-fetched link-preview images. Classification must happen before
  transform-signature parsing, resize-cache lookup, object reads, or transforms.
- New NATS public objects and URLs use `public/{assetId}`. Keep canonical
  `{assetId}` aliases and the positive compatibility classifier for historical
  flat-key public objects; never migrate content during an unauthenticated read.
- `SERVER_ASSETS` is a mixed store. Never treat an opaque key, missing private
  metadata, or a valid transform signature as proof that an object is public.
  Deny room-asset declarations and tombstones, `Room-Id`/`Upload-Id` metadata,
  reserved namespaces, and unknown object classes with the same 404 response.
- Stable asset URLs use `/assets/files/{assetId}` and image transform variants.
- Browser-facing ConnectRPC attachment URL fields append a signed per-user
  `access` ticket and expose expiry in the API asset URL object.
- The ticket is the browser capability: it carries asset/user/expiry/transform
  claims and is accepted without cookies or bearer headers.
- Asset serving still checks that the signed user remains a member of the asset's
  room, so kick/leave revokes future fetches.
- URLs are per-user and intentionally not shared/CDN-cacheable. Treat leaked URLs
  as usable until expiry or membership loss.
- Chatto streams protected asset bytes by default. It may redirect heavy passive
  originals such as video, audio, and large passive files to short-lived
  presigned S3 URLs after the same authorization check.
- Original attachment responses use a CSP sandbox for every type outside a
  passive allowlist. Never classify them with a denylist of active types. Send
  only canonical content types, so that browsers and Go cannot read one type
  differently.
- The legacy `/assets/attachments/{signedLocator}` route has been removed; do
  not add new callers for signed locator URLs.

## Backup, Restore, And Keys

- `chatto backup` snapshots JetStream streams/KV and writes a manifested
  `.tar.gz`, optionally age-encrypted.
- `chatto restore` restores snapshots into embedded or external NATS and supports
  conflict modes `error`, `skip`, and `overwrite`.
- `KV_ENCRYPTION_KEYS`/KEK material is intentionally separate from data backups.
  Use `chatto keys export`/`import` for built-in KMS key records.
- When adding streams, KV buckets, or Object Stores, decide whether backup should
  include or skip them and record that policy in `internal/natsresources`.

## Backend Tests

- Use `mise test-cli` for full backend checkpoints. It includes the
  `test_endpoints` build tag and shuffled test order. Tests in each package
  run one at a time. Different packages can run concurrently.
- Use `mise test-cli-stability` after changing concurrency or test fixtures.
  This local command repeats the core, Connect API, HTTP, MCP, and test-helper
  packages three times with the race detector, with one test at a time in
  each package and four Go scheduler threads per package. Different packages
  can run concurrently. Reproduce a reported shuffle seed with
  `CHATTO_GO_TEST_SHUFFLE=<seed>`. `CHATTO_GO_STABILITY_COUNT` sets the repeat
  count. Each package gets a total timeout of 15 minutes multiplied by this
  count. Go applies that timeout to all repetitions in the package, which run
  in one process to expose state leaks. A passing repeat run is supporting
  evidence, not proof of a race fix.
- Mise enables `-trimpath`. Locate test fixtures from the working directory
  or embed them; `runtime.Caller` no longer gives absolute source paths.
- Iterate with targeted tests:

```sh
mise x -- go test ./internal/core -run TestName -timeout 30s
mise x -- go test -tags test_endpoints ./internal/http_server -run TestName -timeout 30s
```

- For source debugging, map import paths with Delve's `substitute-path` or
  pass `-trimpath=false` to the Go command for that debug build.
- Always set a timeout for targeted Go tests.
- Run `mise lint-cli` before you push backend changes. CI runs it. It runs
  `go vet` and a staticcheck U1000 check over every build tag set. Delete
  unused code; do not silence the check.
- `mise lint-cli` also runs the Go `modernize` analyzer. When it reports
  findings, run the `-fix` command that it prints from `cli/`. Use the
  modernize version that `mise.toml` pins, for example:
  `GOFLAGS='-trimpath -tags=bootstrap,test_endpoints,integration' mise x
  'go:golang.org/x/tools/go/analysis/passes/modernize/cmd/modernize@0.51.0'
  -- modernize -fix ./...`. Do not add pointer helpers such as `stringPtr`;
  use `new(value)`.
- Do not keep production code that only tests call. The U1000 check counts
  test usage, so it does not find this code. `mise lint-cli` also runs
  `tools/go-deadcode-check.sh`. It reports each function that the `chatto`
  binary cannot reach in the default build and in the build with all tags. Delete the function, or move a
  helper that only tests use into a `_test.go` file. If a test of a different
  package uses the helper, change the test to use production code, or move
  the helper into `internal/testutil`.
- Format Go code with `gofmt`. `mise lint-cli` fails when `gofmt -l` reports a
  file.
- Use table-driven tests where practical.
- Do not use `t.Parallel()`. Tests in each package run one at a time; let Go
  build and test different packages with its default concurrency. Tests that
  use `setupTestCore` or `newConnectAPITestEnv` get their own embedded NATS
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
  CGO_ENABLED=0 mise x -- go build -tags 'bootstrap nomsgpack test_endpoints' \
    -o ../.context/e2e/chatto .
  ```

  To test the bundled client in a browser, run `mise build-frontend` first.
  The binary embeds the frontend build.
- Give each server its own directory under `.context/e2e/`. Run
  `../chatto init -c chatto.toml` there. Then set a unique `webserver.port`,
  the matching `webserver.url` such as `http://localhost:4510`, and
  `nats.embedded.http_port = 0` so that the monitoring ports do not collide.
- Add a `[bootstrap]` section with one human user and one bot. Do not use a
  reserved login such as `owner`. Give the bot the permissions that the
  scenario needs and a `credential_file`. The bot's API key authenticates
  admin RPCs without privileged mode:

  ```sh
  curl -s -X POST -H 'Content-Type: application/json' \
    -H "Authorization: Bearer $(cat a/bot.key)" \
    -d '{"origin":"http://localhost:4520"}' \
    http://localhost:4510/api/connect/chatto.admin.v1.AdminServerService/CreateNeighbor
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
