# Chatto Architecture: System Map and Inventory

This directory holds the system map of the Chatto server and the inventory of
its runtime. The inventory answers two questions: what exists, and where is it
in the source. It does not record history, reasons, or how a component works.

- Decisions and their reasons are in the
  [Architecture Decision Records](../adr/INDEX.md).
- Feature behavior is in the [Feature Decision Records](../fdr/INDEX.md).
- Invariants, lifecycle rules, and tuning values are in comments on the code
  that keeps them.
- Canonical terms are in the [glossary](../GLOSSARY.md).
- RPC methods, messages, and method behavior are in the generated
  [ConnectRPC API reference](../../apps/docs-website/src/content/docs/reference/connectrpc-api/index.mdx).
  The reference is authoritative for them.
- The realtime protocol is in the comments of
  [`realtime.proto`](../../proto/chatto/realtime/v1/realtime.proto) and
  [`events.proto`](../../proto/chatto/realtime/v1/events.proto), and in the
  public
  [realtime protocol guide](../../apps/docs-website/src/content/docs/guides/integrations/realtime-protocol.mdx).
- Client runtimes are not in this directory. The realtime behavior of
  `@chatto/client` and the bundled frontend is in
  [the client realtime document](../../packages/chatto-client/docs/realtime.md).

## System map

Chatto is a realtime chat application with a ConnectRPC public API, a protobuf
realtime WebSocket, and NATS JetStream as its primary data store.

1. API handlers authenticate the caller and delegate domain decisions to core
   operation models.
2. Durable domain writes append protobuf facts to the `EVT` stream with
   JetStream optimistic concurrency control.
3. In-memory projections build read models from `EVT`. A writer waits for the
   relevant projection sequence, which gives local read-your-writes.
4. `RUNTIME_STATE` stores persisted latest-value operational records that are
   not part of durable domain history.
5. JetStream republishes committed facts on `live.evt.>`. Transient activity
   uses `live.sync.>`. Realtime delivery waits for the local projections and
   authorizes each event before it maps the event to a public frame.

Chatto supports more than one replica on the same NATS account. Cross-replica
correctness comes from JetStream and key-value atomicity, not from
process-local locks or singleton goroutines.

Core domain operations use direct Go calls
([ADR-115](../adr/ADR-115-in-process-domain-services.md)).
[`ChattoCore`](../../cli/internal/core/core.go) is the composition root.

Related decisions: [ADR-033](../adr/ADR-033-event-sourced-state-with-projections.md),
[ADR-034](../adr/ADR-034-single-event-stream.md),
[ADR-036](../adr/ADR-036-runtime-state-kv-boundary.md), and
[ADR-045](../adr/ADR-045-public-api-stability-tiers.md).

### Where data goes

- Durable domain history goes to the `EVT` stream.
- Persisted latest-value state goes to `RUNTIME_STATE`
  ([ADR-036](../adr/ADR-036-runtime-state-kv-boundary.md)).
- Volatile shared state goes to `MEMORY_CACHE`.
- Key encryption keys go to `ENCRYPTION_KEYS`.
- Permanent assets go to `SERVER_ASSETS` or to S3. Chatto stores temporary
  upload chunks in `UPLOAD_CHUNKS` ([ADR-021](../adr/ADR-021-dual-asset-storage.md)).
- Disposable derived data goes to `ASSET_CACHE` and `PROJECTION_SNAPSHOTS`.
- The notification lifecycle goes to `NOTIFICATIONS`, background job facts go
  to `JOBS`, and retained operational records go to `LOG`.
- Each storage contract has its own internal protobuf package
  ([ADR-084](../adr/ADR-084-separate-internal-protobufs-by-storage-contract.md)).

[Subjects and events](subjects-and-events.md) lists the subject roots.
[NATS resources](nats-resources.md) lists every resource.

### Realtime delivery

- JetStream republishes each committed `EVT` fact on `live.evt.>`. Only the
  server reads this feed. Activity that is not durable uses `live.sync.>`
  ([ADR-094](../adr/ADR-094-separate-durable-and-pubsub-event-envelopes.md)).
- One hub in each process receives both feeds
  ([ADR-049](../adr/ADR-049-process-wide-realtime-event-hub.md)).
- `StreamMyEvents` waits for the projections and authorizes each event for
  each connection.
- The HTTP server maps authorized events to public frames
  ([ADR-093](../adr/ADR-093-use-a-public-realtime-event-union.md)) and serves
  bounded resume
  ([ADR-091](../adr/ADR-091-semantic-realtime-events-with-bounded-resume.md)).
- Feature behavior is in
  [FDR-045](../fdr/FDR-045-realtime-event-stream.md).

Key files: [`realtime.go`](../../cli/internal/http_server/realtime.go),
[`realtime_consistency.go`](../../cli/internal/connectapi/realtime_consistency.go),
and [`my_events_hub.go`](../../cli/internal/core/my_events_hub.go).

## Inventories

- [Runtime components](runtime-components.md): runtime units, core models,
  workers, and job pools.
- [Projections](projections.md): where the code registers the projectors and
  their components; projectors outside the registry; snapshot storage.
- [NATS resources](nats-resources.md): where the code lists the resources and
  the durable consumers; stream identities.
- [Subjects and events](subjects-and-events.md): subject roots, aggregates,
  transient subjects, and where the code lists the durable events.
- [Runtime state](runtime-state.md): key families, encodings, and TTLs.
- [Durable effects](durable-effects.md): external effects, their durable
  triggers, and known gaps.
- [Interfaces](interfaces.md): where the code lists the mounted services; HTTP
  routes and access rules.

## Inventory rules

- An entry is one row or one line: the name, a source link, and a short
  clause.
- Do not copy a list that the code holds in one place, such as the EVT events
  in the `Event` oneof, the resources in `natsresources.go`, the projectors in
  `initializeCoreProjections`, or the services in `Handlers()`. Link to that code. A copy becomes incorrect when the code
  changes.
- Keep a list here only when the code does not hold it in one place. Such a
  list contains every item. Add an entry when you add the item to the code.
  Remove the entry when you remove the item.
- Do not add paragraphs. Do not record how a component works, tuning values,
  history, or reasons. The list at the top of this file gives the correct
  home for each of these.
- Record the server runtime only. Do not add client runtimes, browser
  behavior, or development tools.
- Add an entry to the section that it fits. Do not add a new section for one
  feature.
- Keep a compatibility fact only while it constrains current reads, writes,
  cleanup, mixed-version operation, or stored data.
- Keep retired resources out of the inventory.
