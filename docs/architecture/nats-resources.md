# NATS Resource Inventory

This file lists the JetStream streams, buckets, Object Stores, and durable
consumers of the Chatto server.

Key files: [`cli/internal/natsresources/natsresources.go`](../../cli/internal/natsresources/natsresources.go)
(names and backup policy), [`cli/internal/core/storage.go`](../../cli/internal/core/storage.go)
(configuration), [`cli/internal/core/durable_worker_status.go`](../../cli/internal/core/durable_worker_status.go)
(durable consumers), [`cli/internal/core/jobs.go`](../../cli/internal/core/jobs.go)
(job consumers), and [`cli/cmd/backup.go`](../../cli/cmd/backup.go).

Related decisions: [ADR-001](../adr/ADR-001-nats-jetstream-as-primary-data-store.md),
[ADR-034](../adr/ADR-034-single-event-stream.md),
[ADR-036](../adr/ADR-036-runtime-state-kv-boundary.md),
[ADR-069](../adr/ADR-069-explicit-durable-consumer-lifecycle.md),
[ADR-084](../adr/ADR-084-separate-internal-protobufs-by-storage-contract.md),
[ADR-114](../adr/ADR-114-jetstream-storage-conventions.md), and
[ADR-123](../adr/ADR-123-durable-background-jobs.md).

Key and subject shapes are in the [runtime state](runtime-state.md) and
[subject and event](subjects-and-events.md) inventories.

## Current resources

Format: name, kind, storage, backup policy, then contents.

<!-- inventory:current-resources -->

- `EVT`: stream, file, included. Durable `chatto.core.evt.v1.Event` facts on
  `evt.>`; republishes to `live.evt.>`.
- `NOTIFICATIONS`: stream, file, included. `chatto.core.notification.v1`
  lifecycle log; 90-day notification lifetime plus a 24-hour cleanup grace.
- `JOBS`: stream, file, included. JSON job facts on `jobs.>`; per-message TTLs
  and no maximum age.
- `LOG`: stream, file, skipped. `chatto.core.log.v1` records on `log.>`; age
  limit `core.log.retention` (default seven days).
- `RUNTIME_STATE`: KV, file, included. Persisted latest-value records.
- `MEMORY_CACHE`: KV, memory, skipped. Volatile shared records, leases, and
  counters.
- `ENCRYPTION_KEYS`: KV, file, skipped unless `chatto backup --include-keys`.
  Built-in KMS keys.
- `SERVER_ASSETS`: Object Store, file, included. NATS-backed asset binaries.
- `ASSET_CACHE`: Object Store, file, skipped. Resized and remote images;
  seven-day TTL.
- `PROJECTION_SNAPSHOTS`: Object Store, file, included. Optional encrypted
  projection snapshots; TTL `core.projection_snapshot_retention` (default seven
  days).

<!-- /inventory:current-resources -->

NATS Core subjects without storage: `live.sync.>` (pubsub) and `live.evt.>`
(EVT republish).

Legacy resources. Current binaries do not provision them, and backups always
skip them:

<!-- inventory:legacy-resources -->

- `NEIGHBORHOOD_IMAGES`
- `USER_PRESENCE`
- `CALL_STATE`
- `LINK_PREVIEW_CACHE`
- `AUTH_TOKENS`

<!-- /inventory:legacy-resources -->

## Stream identities

- `EVT`: metadata key `chatto.evt.incarnation`, format `evt-incarnation-v1:`
  ([`evtstream/identity.go`](../../cli/internal/evtstream/identity.go)).
- `NOTIFICATIONS`: metadata key `chatto.notifications.incarnation`, format
  `notifications-incarnation-v1:`
  ([`notificationstream/stream.go`](../../cli/internal/notificationstream/stream.go)).

## Projection consumers

Each projector run owns one ephemeral ordered consumer on `EVT`, named
`projection-<key>-<random>`. See the [projection inventory](projections.md).

## Durable consumers

All are file-backed and required. Cleanup, shredding, media, webhook, and alert
sources acknowledge a source message after `JOBS` accepts its job. The other
notification consumers write notification output. Format: consumer, filter,
deliver policy.

On `EVT`:

<!-- inventory:durable-consumers-evt -->

- `chatto-asset-processing-v1`: `evt.asset.*.asset_processing_started` and
  `evt.room.*.asset_processing_started`; all.
- `chatto-asset-cleanup-v1`: `evt.asset.*.asset_deleted`; all.
- `chatto-branding-cleanup-v1`: logo and banner set and clear facts on
  `evt.config.server`; new.
- `chatto-message-body-erasure-v1`: `evt.room.*.message_edited`,
  `evt.room.*.message_retracted`; new.
- `chatto-call-key-cleanup-v1`: `evt.room.*.call_ended`; all.
- `chatto-user-key-shredding-v1`: `evt.user.*.user_key_shredding_requested`;
  all.
- `chatto-user-push-subscription-cleanup-v1`: `evt.user.*.account_deleted`;
  all.
- `chatto-runtime-credential-cleanup-v1`: `evt.user.*.account_deleted`; all.
- `chatto-bot-webhook-source-v1`: `evt.room.*.message_posted`; all.
- `chatto-notification-materializer-v1`: message, reaction, membership, room
  layout, RBAC, account, and configured-owner facts; new.
- `chatto-role-protection-notifications-v1`: `evt.rbac.*.role_protection_changed`;
  new.
- `chatto-call-notifications-v1`: `evt.room.*.call_started`,
  `evt.room.*.call_joined`, `evt.room.*.call_ended`; new.
- `chatto-invitation-notifications-v1`: `evt.room.*.room_invitation_created`,
  `_accepted`, `_declined`; new.
- `chatto-configured-did-owners-v1`: `evt.user.*.external_identity_linked`;
  new.

<!-- /inventory:durable-consumers-evt -->

On `NOTIFICATIONS`:

<!-- inventory:durable-consumers-notifications -->

- `chatto-notification-alert-delivery-v1`: `notifications.signalled`; all.

<!-- /inventory:durable-consumers-notifications -->

Retired durable consumers: none.

## Job consumers

Each job type has one durable consumer on `JOBS`, named `chatto-jobs-{type}-v1`
with `_` replaced by `-` (`JobsConsumerName`). The filter is
`jobs.{type}.*.queued` and `jobs.{type}.*.retried`. Configuration
(`JobsConsumerConfig`): explicit acknowledgement, unlimited deliveries, no
pending limit, and an acknowledgement wait of two minutes (one minute for
`notification_alert`). Worker diagnostics name each consumer `{type}_jobs`.

<!-- inventory:job-consumers -->

| Job type                     | Consumer                                    | Runs on                                       |
| ---------------------------- | ------------------------------------------- | --------------------------------------------- |
| `email`                      | `chatto-jobs-email-v1`                      | HTTP server replicas                          |
| `webhook`                    | `chatto-jobs-webhook-v1`                    | Server replicas                               |
| `media`                      | `chatto-jobs-media-v1`                      | Media-processing replicas and media processes |
| `notification_alert`         | `chatto-jobs-notification-alert-v1`         | Server replicas                               |
| `neighborhood_refresh`       | `chatto-jobs-neighborhood-refresh-v1`       | Server replicas                               |
| `message_body_erasure`       | `chatto-jobs-message-body-erasure-v1`       | Server replicas                               |
| `branding_cleanup`           | `chatto-jobs-branding-cleanup-v1`           | Server replicas                               |
| `asset_cleanup`              | `chatto-jobs-asset-cleanup-v1`              | Server replicas                               |
| `call_key_cleanup`           | `chatto-jobs-call-key-cleanup-v1`           | Server replicas                               |
| `runtime_credential_cleanup` | `chatto-jobs-runtime-credential-cleanup-v1` | Server replicas                               |
| `push_subscription_cleanup`  | `chatto-jobs-push-subscription-cleanup-v1`  | Server replicas                               |
| `user_key_shredding`         | `chatto-jobs-user-key-shredding-v1`         | Server replicas                               |

<!-- /inventory:job-consumers -->
