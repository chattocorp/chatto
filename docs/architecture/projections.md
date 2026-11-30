# Projection Inventory

This file lists the projections of the Chatto server, the stream that each one
reads, and how each one restores its state.

## Registered core projectors

[`initializeCoreProjections`](../../cli/internal/core/projection_wiring.go)
registers eight projectors. `ChattoCore.Run` starts one process-local ordered
consumer for each, and boot waits until all eight are current. The key is the
stable metric and diagnostics label.

- `server_content_view` (Server Content View): reads `evt.>` from `EVT`. Shared
  snapshot cohort, contract token `v1` plus the component contracts below.
  See [`server_content_view.go`](../../cli/internal/core/server_content_view.go).
- `notification_decisions` (Notification Decisions): reads focused `EVT`
  subjects. Shared snapshots, token `v3`. See
  [`notification_decision_projection.go`](../../cli/internal/core/notification_decision_projection.go).
- `notifications` (Notifications): reads `notifications.signalled`,
  `notifications.read`, `notifications.removed`, and
  `notifications.alert_resolved` from `NOTIFICATIONS`. Shared snapshots, token
  `v2`, bound to the `NOTIFICATIONS` stream identity. See
  [`notification_projection.go`](../../cli/internal/core/notification_projection.go).
- `user_auth` (User Auth): reads focused user account, credential, session-revocation,
  external-identity, consent, deletion, and key-shredding facts. Cold replay
  only. See [`user_auth_projection.go`](../../cli/internal/core/user_auth_projection.go).
- `invitations` (Invitations): reads `evt.invitation.>`. Cold replay only. See
  [`invitation_projection.go`](../../cli/internal/core/invitation_projection.go).
- `room_invitations` (Room Invitations): reads `evt.room.>`. Cold replay only.
  See [`room_invitation_projection.go`](../../cli/internal/core/room_invitation_projection.go).
- `oauth_clients` (OAuth Clients): reads `evt.oauth_client.>`. Cold replay
  only. See [`oauth_client_projection.go`](../../cli/internal/core/oauth_client_projection.go).
- `bot_webhooks` (Bot Webhooks): reads the outbound webhook configured,
  updated, and revoked facts and account deletion. Cold replay only. See
  [`bot_webhook_projection.go`](../../cli/internal/core/bot_webhook_projection.go).

## Server Content View components

Each component has a snapshot key and a contract token. The token is the
first argument of its `snapshotContractID` call.

- `room_directory`: catalog and membership, token `v2`.
- `server_config`: server configuration, token `v3`.
- `room_group_layout`: Room Groups and sidebar layout, token `v1`.
- `room_timeline`: compact EVT references for timeline entries, token `v11`.
- `call_state`: active calls and participants, token `v1`.
- `assets`: asset lifecycle, token `v3`.
- `threads`: thread replies, follows, and relationships, token `v3`.
- `reactions`: active reactions, token `v2`.
- `users`: user profiles, token `v4`.
- `content_keys`: DEK epochs, token `v1`.
- `rbac`: roles, assignments, and permission decisions, token `v2`.
- `mentionables`: the mention-handle namespace, token `v2`.

Room Timeline, Threads, Reactions, Notification Decisions, and Notifications
share one process-wide event ID table (ADR-110).

## Projectors outside the registry

- `asset_processing`: a private `AssetProjection` of the asset-processing
  runtime ([`asset_processing_runtime.go`](../../cli/internal/core/asset_processing_runtime.go)).
  No snapshots.
- `message_search`: the Bleve index of the search runtime unit
  ([`projection.go`](../../cli/internal/search/bleve/projection.go)). Local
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
