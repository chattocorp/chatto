# NATS Resource Inventory

This file links to the code that lists the JetStream streams, buckets, Object
Stores, and durable consumers of the Chatto server. It records the facts that
this code does not hold in one place.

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

## Resources

The code holds the list of resources. This file does not copy it.

- [`natsresources.go`](../../cli/internal/natsresources/natsresources.go)
  gives each current resource with its kind and backup policy, and the legacy
  resources. Current binaries do not provision the legacy resources, and
  backups always skip them.
- The configuration functions in
  [`storage.go`](../../cli/internal/core/storage.go) give the storage,
  retention, and limits of each resource.

NATS Core subjects without storage: `live.sync.>` (pubsub) and `live.evt.>`
(EVT republish).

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

`durableWorkerDiagnosticSpecs` in
[`durable_worker_status.go`](../../cli/internal/core/durable_worker_status.go)
gives every durable consumer with its stream. The code that creates a consumer
gives its filter and deliver policy.

All durable consumers are file-backed and required. Cleanup, shredding, media,
webhook, and alert sources acknowledge a source message after `JOBS` accepts
its job. The notification materializer writes notification output, and
acknowledges a fact that keeps failing after `JOBS` accepts its job.

Retired durable consumers: `chatto-asset-cleanup-v1`,
`chatto-branding-cleanup-v1`, `chatto-call-key-cleanup-v1`,
`chatto-message-body-erasure-v1`, `chatto-runtime-credential-cleanup-v1`,
`chatto-user-key-shredding-v1`, `chatto-user-push-subscription-cleanup-v1`,
`chatto-effect-handoff-v1`, and `chatto-asset-processing-v1`.
`chatto-effect-handoff-v2` replaces them.
`chatto-notification-materializer-v4` replaces
`chatto-notification-materializer-v1`, `chatto-notification-materializer-v2`,
`chatto-notification-materializer-v3`,
`chatto-call-notifications-v1`,
`chatto-invitation-notifications-v1`,
`chatto-role-protection-notifications-v1`, and
`chatto-configured-did-owners-v1`. A replica deletes each one after it saw it
unused for fifteen minutes
([`consumer_retirement.go`](../../cli/internal/core/consumer_retirement.go), ADR-123).

## Job consumers

Each job pool of `jobPools` in [`jobs.go`](../../cli/internal/core/jobs.go)
has one durable consumer on `JOBS`. `jobPoolConsumerConfig` gives its
configuration. The cleanup job types and
`notification_update` share `chatto-jobs-cleanup-v1`.

Retired job consumers: `chatto-jobs-asset-cleanup-v1`,
`chatto-jobs-branding-cleanup-v1`, `chatto-jobs-call-key-cleanup-v1`,
`chatto-jobs-message-body-erasure-v1`,
`chatto-jobs-push-subscription-cleanup-v1`,
`chatto-jobs-runtime-credential-cleanup-v1`, and
`chatto-jobs-user-key-shredding-v1`. A replica deletes each one after it saw
it unused for fifteen minutes
([`consumer_retirement.go`](../../cli/internal/core/consumer_retirement.go)).
[Runtime components](runtime-components.md#background-jobs) says which
process runs each pool.
