# Chatto storage

Use the section for the resource you change. Paths are relative to `cli/`.

## EVT records

Use [`evtstream.DecodeEvent`](internal/evtstream/codec.go) for records from
`EVT` and `live.evt.>`. Preserve the exact bytes in backups. Existing facts
contain a protobuf `Event`. Only local role assignments and revocations
have a prefix before the protobuf bytes. The first byte is zero. An unsigned
varint then gives the required reader version (currently 1).

Zero cannot start a protobuf field. This stops older projectors that would
otherwise ignore a role with a denial. Reject an unknown version, an absent
or unexpected prefix on these records, or an invalid assignment key.
When a reader cannot enforce the effects of a fact, it must also reject
snapshots with those effects. A new required reader version must invalidate
incompatible snapshot contracts, including the shared content view.

The publisher validates local assignments and revocations before it
writes them. Release readers that enforce all three local targets before
the first writer release (ADR-114). Readers must enforce thread decisions
and restore RBAC snapshot v3 and notification state from the same generation.

Stop all older replicas, upgrade every reader and take a backup before
you install a writer. After the first local assignment, even after
revocation, replay requires a compatible reader. You can return to the
reader release. To use an incompatible version, restore the pre-write
backup. This discards later changes.

## Key-value access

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
  the necessary key families, or a separate watcher for each family.
- Do not rewrite a `RUNTIME_STATE` key with an unchanged value, unless the
  write intentionally refreshes the key's TTL. Each write adds a stream
  sequence and deletes the previous one.

## Consumers and request cost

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

## Resource definitions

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

## Projection recovery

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
