# Instructions for Agents Working in `cli/`

## Data and security

- Chatto can run in more than one replica. Never use process-local
  serialization for correctness.
- When you add or tighten a rule for credentials or sessions, such as a
  lifetime, a renewal limit, or client acceptance, enforce it where Chatto
  validates the record, not only where it issues or renews the record. Records
  that an earlier version wrote stay in storage and do not obey the new rule.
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

## Ownership

- `cli/internal/core` is domain logic and service/projection code.
- `backgroundComponents` in `core/background_components.go` lists the
  background components that `ChattoCore.Run` starts. Add a new component
  there. Do not start a goroutine in `Run` for it.
- `cli/internal/connectapi` is the protobuf/ConnectRPC API.
- Keep Chatto event codecs, subjects and publisher wiring in
  `internal/evtstream`. Keep embedded NATS policy in `internal/embedded_nats`,
  encryption policy in `internal/encryption` and configuration policy in
  `internal/config` and `cmd`. Follow [shared rules](../pkg/AGENTS.md)
  when changing reusable mechanics.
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

- Use ConnectRPC and protobuf for public RPCs. Keep transport thin: authenticate, decode, build responses, and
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

Use `chatto-event-sourcing` for domain changes. Follow the relevant section
of [the storage guide](STORAGE.md) for KV access, durable consumers, resource
definitions or projection recovery.

- Keep new writes and delivery off the historical `SERVER_EVENTS` stream.
- Bind KV through `jetstreamutil.NewKeyValue`. Use `jetstreamutil.IsSequenceConflict`
  for conflicts. Never refresh shared handles. Use one filter per KV watcher.
- Treat subjects, keys, encodings and resource names as persisted contracts.
  Register new resources with backup policy and pin their configuration.
- Keep snapshots and local checkpoints disposable. Each projection has one
  restore authority. Keep credentials and auth state out of profile snapshots.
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
  override is effective only while the owner's session has selected the owner role in privileged mode. Without it, owners resolve through the rules above like other users.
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
- Owners/admins can see operational metadata, not user content. Message/file
  visibility for moderation must be an explicit audited feature.
- Implicit roles such as `everyone` must not be editable as normal assignments.

## Attachment URL Authorization

Follow [asset access rules](ASSETS.md) for storage, URL and delivery changes.
Only verified public assets can use public routes. Check signed tickets and
current membership for protected files.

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

- Use `new(value)` for pointers. Avoid helpers such as `stringPtr`.
- Run targeted Go tests from `cli/` with a timeout. Use `-tags test_endpoints`
  for test endpoints. Use `mise test-cli` for the full backend suite and
  `mise test-cli-stability` for concurrency or fixture changes. Run
  `mise lint-cli` before pushing backend changes. Use gofmt and fix lint findings.
- Locate fixtures from the working directory or embed them. Keep test helpers
  in test files or `internal/testutil`. Test allowed and denied access and
  include DMs for room, message or permission changes.
- Follow the [fixture guide](TESTING.md#test-fixtures-and-concurrency) when
  changing backend tests. Run a [multi-server smoke test](TESTING.md#multi-server-smoke-tests)
  when one server contacts another. For performance work use the
  [profiling guide](TESTING.md#local-profiling) and `writing-tests`.
