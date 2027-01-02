# Projection Inventory

This file links to the code that lists the projections of the Chatto server.
It records the projectors that this code does not register.

## Registered core projectors

[`initializeCoreProjections`](../../cli/internal/core/projection_wiring.go)
registers the core projectors. The code holds the list. This file does not
copy it.

- Each registration gives the key, the display name, the stream, and the
  snapshot policy (`sharedSnapshots` or `coldReplayOnly`). The key is the
  stable metric and diagnostics label.
- `Subjects()` of each projection gives the subjects that it reads.
- `ChattoCore.Run` starts one process-local ordered consumer for each
  registered projector. Boot waits until all of them are current.
- Registered projectors share stream metadata for periodic checks and
  [group waits](../../cli/internal/core/core.go). Each wait requires a
  fresh read per stream. Each projector checks its filters again when the
  stream changes.

## Server Content View components

The call to `newServerContentView` in
[`projection_wiring.go`](../../cli/internal/core/projection_wiring.go) gives
the components and their snapshot keys. Each component gives its contract
token as the first argument of its `snapshotContractID` call.

[Room invitations](../../cli/internal/core/room_invitation_projection.go) share the content-view projector and snapshot cohort; registration invitation capabilities remain independent (ADR-089).

Room Timeline, Threads, Reactions, [notification sources](../../cli/internal/core/notification_decision_projection.go), and Notifications
share one process-wide event ID table (ADR-110).

Room Timeline stores [retention deadlines](../../cli/internal/core/deletion_grace.go) by body event ID. The snapshot includes these deadlines. A key revocation only adds a deadline to a version that is still active.

## Moderation

The registered [Moderation projection](../../cli/internal/core/message_reports.go) replays all private report subjects without a snapshot. It indexes open cases by case ID and canonical message ID and keeps the order of first submission. It retains encrypted submissions for open cases and removes them on closure.

## Projectors outside the registry

- `asset_processing`: a private `AssetProjection` of the asset-processing
  runtime ([`asset_processing_runtime.go`](../../cli/internal/core/asset_processing_runtime.go)).
  It checks stream metadata independently of the registered projectors. No snapshots.
- `message_search`: the Bleve index of the search runtime unit
  ([`projection.go`](../../cli/internal/search/bleve/projection.go)). The
  [unit](../../cli/internal/search/bleve/unit.go) checks stream metadata
  independently of the registered projectors. Local
  checkpoint, contract `bleve-message-index-v12` plus a fingerprint of the
  analyzer set. The index directory is excluded from backups.
- Job view: the in-memory projection of `JOBS` in
  [`pkg/jobs`](../../pkg/jobs/view.go). `jobs.Queue` owns its consumer. No
  snapshots, and not part of boot readiness or projection diagnostics.

## Snapshot storage

- Switch: `core.projection_snapshots`.
- Payloads: the `PROJECTION_SNAPSHOTS` Object Store or the configured S3
  bucket.
- Pointers: encrypted records in `RUNTIME_STATE`, written with KV revision OCC.
- Publisher: [`projectionSnapshotWorker`](../../cli/internal/core/projection_snapshot_worker.go).
- Repository: [`internal/projectionsnapshot`](../../cli/internal/projectionsnapshot/repository.go).

## Key sources and decisions

- Framework: [`pkg/events/projector.go`](../../pkg/events/projector.go),
  [`pkg/events/component_projection.go`](../../pkg/events/component_projection.go),
  [`pkg/events/projection_checkpoint.go`](../../pkg/events/projection_checkpoint.go).
- Chatto adapter: [`cli/internal/evtstream`](../../cli/internal/evtstream/projector.go).
- Snapshot records: [`proto/chatto/core/projection/v1`](../../proto/chatto/core/projection/v1).
- Decisions: [ADR-033](../adr/ADR-033-event-sourced-state-with-projections.md),
  [ADR-050](../adr/ADR-050-ephemeral-encrypted-projection-snapshots.md),
  [ADR-054](../adr/ADR-054-optional-projection-persistence.md),
  [ADR-055](../adr/ADR-055-pluggable-message-search-over-nats.md),
  [ADR-056](../adr/ADR-056-extractable-nats-event-sourcing-framework.md),
  [ADR-088](../adr/ADR-088-componentized-projections-behind-one-apply-barrier.md),
  [ADR-089](../adr/ADR-089-server-content-view.md),
  [ADR-110](../adr/ADR-110-share-process-local-event-id-interning.md), and
  [ADR-127](../adr/ADR-127-bounded-staleness-for-credential-validation.md).
