# Durable Effect Inventory

This file lists the work that a durable fact starts in another storage system
or an external service, and the consumer or job that does it.

A durable trigger lets Chatto find unfinished work again after a crash. It does
not by itself prove that every path performs that recovery. The known gaps are
below.

## Effects

Each entry gives the trigger, the source consumer, and the job type or
executor. [`durableWorkerDiagnosticSpecs`](../../cli/internal/core/durable_worker_status.go)
lists every durable consumer for the owner-only diagnostics.

- Ended-call E2EE key shredding: `CallEndedEvent`;
  `chatto-call-key-cleanup-v1`; `call_key_cleanup` job.
- LiveKit participant eviction after membership loss: `UserLeftRoomEvent`; the
  request calls LiveKit, and [LiveKit reconciliation](../../cli/internal/core/call_model.go)
  repairs misses.
- Video derivative processing: the processing-started fact;
  `chatto-asset-processing-v1`; `media` job. Embedded and standalone media
  share the queue.
- Asset binary and transform-cache deletion: `AssetDeletedEvent`;
  `chatto-asset-cleanup-v1`; `asset_cleanup` job.
- Obsolete or retracted message-body erasure: room edit and retraction facts;
  `chatto-message-body-erasure-v1`; `message_body_erasure` job. A retraction
  also erases the bodies of linked echoes. The boot sweep covers older history.
- Server branding replacement cleanup: logo and banner facts;
  `chatto-branding-cleanup-v1`; `branding_cleanup` job.
- User content-key and KEK shredding: `UserKeyShreddingRequestedEvent`;
  `chatto-user-key-shredding-v1`; `user_key_shredding` job.
- Runtime credential cleanup: `UserAccountDeletedEvent`;
  `chatto-runtime-credential-cleanup-v1`; `runtime_credential_cleanup` job.
- Push credential cleanup: `UserAccountDeletedEvent`;
  `chatto-user-push-subscription-cleanup-v1`; `push_subscription_cleanup` job.
  The [push-subscription reconciliation](../../cli/internal/core/push_subscription_cleanup.go)
  repairs late writes.
- Notification materialization: message, policy, and membership facts;
  `chatto-notification-materializer-v1`. Further consumers of the
  [materializer](../../cli/internal/core/notification_materializer.go):
  `chatto-call-notifications-v1`, `chatto-invitation-notifications-v1`,
  `chatto-role-protection-notifications-v1`, and
  `chatto-configured-did-owners-v1`. They write to `NOTIFICATIONS` or `EVT`
  directly (ADR-076, ADR-109).
- Notification alert delivery: `notifications.signalled` on `NOTIFICATIONS`;
  `chatto-notification-alert-delivery-v1`; `notification_alert` job.
- Outbound bot webhook delivery: message-post facts;
  `chatto-bot-webhook-source-v1`; `webhook` job (FDR-038, ADR-097).
- Transactional email: an HTTP request accepts the job with an encrypted
  content record; `email` job ([`EmailJobs`](../../cli/internal/core/email_jobs.go)).
- Neighborhood directory refresh: a replica finds the directory due;
  `neighborhood_refresh` job ([`neighborhoodDiscovery`](../../cli/internal/core/neighborhood_discovery.go)).

## Durable background jobs

[`pkg/jobs`](../../pkg/jobs/README.md) owns job facts, the worker, retries, the
job view, and retention (ADR-123, FDR-056). The `JOBS` stream stores the facts
of each job on `jobs.{type}.{id}.{fact}`.
[`jobTypes`](../../cli/internal/core/jobs.go) lists the job types. Each has
the durable consumer `chatto-jobs-<type>-v1`, with each underscore of the
type replaced by a hyphen, and its own worker pool:

- `email`, `webhook`, `media`, `notification_alert`, `neighborhood_refresh`.
- Effect jobs from [`effectJobTypes`](../../cli/internal/core/effect_jobs.go):
  `asset_cleanup`, `branding_cleanup`, `message_body_erasure`,
  `call_key_cleanup`, `push_subscription_cleanup`,
  `runtime_credential_cleanup`, `user_key_shredding`.

## Known gaps

Follow-up work is tracked in
[#1377](https://github.com/chattocorp/chatto/issues/1377).

- Call-key and user-DEK creation: Chatto creates the key before the `EVT`
  append. After a failed append, the compensating shred is best-effort, and no
  durable fact names an orphan key.
- Uploads and branding: bytes are stored before the durable fact. A failed
  attachment cleanup is ignored. A branding upload that is abandoned before
  `SetServerLogo` or `SetServerBanner` has no owner.
- Asset deletion: beta room-scoped facts without a canonical creation aggregate
  are skipped. Derivatives of a failed generation without a deletion fact are
  best-effort.
- LiveKit eviction is recoverable only while LiveKit is observable.
- A crash after a provider accepts the work and before Chatto records
  completion can duplicate a Web Push alert, a webhook request, or an email.
- Live disconnect after credential revocation, local sound hints, and
  `live.sync.>` invalidations are not recovered.
- The message-body boot sweep and the compensation paths have no
  crash-and-restart tests.

## Key sources and decisions

- [`pkg/events/durable_worker.go`](../../pkg/events/durable_worker.go),
  [`cli/internal/evtstream/effects.go`](../../cli/internal/evtstream/effects.go),
  [`cli/internal/core/effect_jobs.go`](../../cli/internal/core/effect_jobs.go).
- [ADR-033](../adr/ADR-033-event-sourced-state-with-projections.md),
  [ADR-036](../adr/ADR-036-runtime-state-kv-boundary.md),
  [ADR-066](../adr/ADR-066-durable-asset-processing-runtime-unit.md),
  [ADR-069](../adr/ADR-069-explicit-durable-consumer-lifecycle.md),
  [ADR-076](../adr/ADR-076-deterministic-notification-occurrences.md), and
  [ADR-123](../adr/ADR-123-durable-background-jobs.md).
