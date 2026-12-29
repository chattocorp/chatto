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

- Private report key deletion starts on the closed variant of `ModerationCaseChangedEvent`. The `chatto-effect-handoff-v2` consumer starts the `report_key_erasure` job. This job retries until key removal succeeds.
- Ended-call E2EE key shredding: `CallEndedEvent`;
  `chatto-effect-handoff-v2`; `call_key_cleanup` job.
- A [room departure](../../cli/internal/core/room_membership.go) triggers LiveKit
  participant eviction. [LiveKit reconciliation](../../cli/internal/core/call_model.go)
  repairs misses.
- Video derivative processing: the processing-started fact;
  `chatto-effect-handoff-v2`; `media` job. Embedded and standalone media
  share the queue.
- Link-preview GIF conversion: a media link preview of an animated GIF;
  [`attachLinkPreviewVideo`](../../cli/internal/core/link_preview_media.go);
  `link_preview_media` job. It runs where media jobs run.
- Asset binary and transform-cache deletion: `AssetDeletedEvent`;
  `chatto-effect-handoff-v2`; `asset_cleanup` job.
- Obsolete or retracted message-body erasure: room edit and retraction facts;
  `chatto-effect-handoff-v2`; `message_body_erasure` job. A retraction
  also erases the bodies of linked echoes. The boot sweep covers older history.
- Replaced or retracted thread-title erasure: room title and retraction facts;
  `chatto-effect-handoff-v2`; `thread_title_erasure` job.
- Custom emoji replacement or deletion hands the retired image and still to
  `emoji_cleanup` through `chatto-effect-handoff-v2`. Before each upload,
  [emoji storage](../../cli/internal/core/emoji_storage.go) schedules
  `emoji_upload_check` to remove abandoned objects.
- Abandoned direct uploads: before each S3 multipart upload,
  [direct uploads](../../cli/internal/core/asset_uploads_direct.go) schedule
  `direct_upload_check`, which removes the parts and an unrecorded object
  (ADR-138).
- Server branding replacement cleanup: logo and banner facts;
  `chatto-effect-handoff-v2`; `branding_cleanup` job.
- User content-key and KEK shredding: `UserKeyShreddingRequestedEvent`;
  `chatto-effect-handoff-v2`; `user_key_shredding` job.
  This job, report key deletion, message body erasure and asset cleanup use the optional source
  deadline as the earliest job start (FDR-066, FDR-068 and FDR-069).
- [Account deletion cleanup](../../cli/internal/core/user_deletion.go):
  `UserKeyShreddingRequestedEvent` through `chatto-effect-handoff-v2` starts
  `account_deletion_cleanup` without a delay (ADR-123).
- Runtime credential cleanup: `UserAccountDeletedEvent`;
  `chatto-effect-handoff-v2`; `runtime_credential_cleanup` job.
- Push credential cleanup: `UserAccountDeletedEvent`;
  `chatto-effect-handoff-v2`; `push_subscription_cleanup` job.
  The [push-subscription reconciliation](../../cli/internal/core/push_subscription_cleanup.go)
  repairs late writes.
- Notification materialization: message, reaction, departure, deletion,
  call, and invitation facts; `chatto-notification-materializer-v4`. The
  [materializer](../../cli/internal/core/notification_materializer.go) writes
  to `NOTIFICATIONS` directly (ADR-076, ADR-109). It hands a fact that keeps
  failing to a `notification_update` job.
- Notification alert delivery: `notifications.signalled` on `NOTIFICATIONS`;
  `chatto-notification-alert-delivery-v1`; `notification_alert` job.
- Outbound bot webhook delivery: message-post facts;
  `chatto-bot-webhook-source-v1`; `webhook` job (FDR-038, ADR-097).
- Transactional email: an HTTP request accepts the job with an encrypted
  content record; `email` job ([`EmailJobs`](../../cli/internal/core/email_jobs.go)).

## Durable background jobs

[`pkg/jobs`](../../pkg/jobs/README.md) owns job facts, the worker, retries, the
job view, and retention (ADR-123, FDR-056). The `JOBS` stream stores the facts
of each job on `jobs.{type}.{id}.{fact}`.
[`jobPools`](../../cli/internal/core/jobs.go) gives the job pools and their
job types. Each pool has one durable consumer and worker pool; the cleanup
effects share one. Each effect above names its effect
job ([`effectJobTypes`](../../cli/internal/core/effect_jobs.go)).

## Known gaps

Follow-up work is tracked in
[#1377](https://github.com/chattocorp/chatto/issues/1377).

- [Message UI interactions](../../cli/internal/core/message_ui_action.go) have no durable job or replay. Disconnects can lose clicks. The application deduplicates retries by interaction ID.
- Message UI publication commits the ordinary post before the initial runtime
  snapshot. Only the producer can recover a missing view. The writer sends
  transient invalidations after the conditional write. A crash can delay a
  refresh until the next notice, reload or reconnect. Cleanup retries from
  durable facts on startup and every 15 minutes.
- Report-key, call-key and user-DEK creation: Chatto creates the key before the `EVT`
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
