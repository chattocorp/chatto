# FDR-056: Background Jobs

**Status:** Experimental
**Last reviewed:** 2026-12-03

## Overview

The Jobs page in server settings lets authorised users inspect background work,
retry failed jobs, and delete failed jobs. It covers outbound webhooks, media processing, file
cleanup, message-body erasure, server logo and banner cleanup, call-key deletion, push-subscription cleanup, runtime credential cleanup, account-key deletion,
notification alerts, and transactional email.

## Behavior

- A Jobs row appears after the queue accepts an item. For example, a
  notification alert has a row. The notification materializer has its own
  recovery path.
  Server owners can inspect durable consumer progress in diagnostics. Retry on
  the Jobs page applies to an individual failed job.
- Accepted jobs survive restart. An external effect can occur more than once.
- Jobs show scheduled, queued, running, succeeded, or failed state, attempt
  counts, times, and a safe failure category. Content and credentials are not
  shown.
- A job can wait for a start time. Its first attempt does not start before that
  time, also after a restart and on every replica. Until an attempt starts, the
  job is scheduled, and the page shows its start time. A scheduled job that
  waits for a free worker after its start time still shows as scheduled. A
  scheduled job cannot be retried, deleted, or cancelled.
- Temporary failures retry automatically with increasing delays. Delays are
  capped at thirty minutes. Exhausted or permanent failures remain visible.
- An attempt that a server restart interrupts counts as an attempt.
- Webhook and notification alert jobs have an attempt limit. Media, cleanup,
  key-deletion, and email jobs have no attempt limit; email still stops at its
  delivery deadline. The page shows only their attempt count.
- A failed, unexpired job can be retried manually. Retry keeps its identity and
  payload and starts a new attempt budget. A retry applies only to the failure
  that the operator viewed. Concurrent or stale actions cannot retry a later
  budget that has already failed again.
- An expired webhook or email job cannot be retried. Retry never extends its original
  delivery deadline. Current access and endpoint state still control delivery.
- Email jobs retry transport failures until the original code or reset-link expiry. They retain no addresses or mail content in the job history. See [FDR-041](FDR-041-transactional-email-delivery.md).
- Neighborhood refresh no longer runs as a job (ADR-106). The Jobs page still shows Neighborhood refresh jobs from earlier versions until they finish.
- A media job succeeds when processing reaches a terminal asset outcome. A
  failed conversion is shown on the attachment; retrying a worker failure does
  not restart an already completed conversion.
- A link-preview GIF conversion job succeeds when the MP4 is stored. It stops after 10 attempts or one day; the preview then keeps playing the GIF. See [FDR-009](FDR-009-link-previews.md).
- A cleanup or key-deletion job that keeps failing is unresolved work. It is
  not complete or abandoned. A manual retry of a permanently failed job repeats
  the idempotent deletion.
- A notification alert job also succeeds when the alert expired or is no longer
  eligible. Retry does not extend the alert delivery window.
- The list shows the most recently updated jobs first and can show all, failed,
  queued, or scheduled jobs. The scheduled filter shows the start time of each
  job in place of its update time. It appears only when the server advertises
  `scheduledJobs` in its feature catalog
  ([FDR-031](FDR-031-client-server-compatibility-discovery.md)). Earlier
  servers reject the scheduled status and cannot hold scheduled jobs. The selected filter is part of the page address, so it stays
  after the operator opens a job and goes back. The list refreshes every three
  seconds while it is visible, and loads more results as it scrolls. A job
  detail page refreshes until the job succeeds or fails. The pages have no
  cancellation of unfinished jobs, payload editing, or bulk controls.
- Servers older than `0.6.0-beta.0` have no job API. The settings navigation then omits
  Jobs, and the Jobs page shows a compatibility notice
  ([FDR-031](FDR-031-client-server-compatibility-discovery.md)).
- A failed job can be deleted, also when it cannot be retried. The page asks
  for confirmation. Delete abandons the work of the job; it cannot be retried
  later. A delete applies only to the failure that the operator viewed, so it
  cannot remove a job that another operator retried.
- Succeeded jobs leave the list three days after completion. Unfinished jobs
  stay until they finish. Failed jobs stay until someone retries or deletes
  them. A server operator can set `core.job_failed_retention` to remove failed
  jobs automatically after that time.

## Design Decisions

### 1. Use one execution model

**Decision:** Work accepted for asynchronous execution on another replica uses the shared Jobs queue.
Periodic reconciliation uses current state to find work. Notification materialization uses its durable EVT consumers so reads can wait for the resulting state.
**Why:** Common execution and recovery controls reduce separate worker rules.
See [ADR-123](../adr/ADR-123-durable-background-jobs.md#which-chatto-workers-stay-outside-jobs).
**Tradeoff:** Operators have one more stream to back up. Each job pool has its
own workers, so slow work of one pool does not delay another pool. The rare
cleanup and key-deletion job types share one pool (ADR-123).

### 2. Keep failed work available

**Decision:** Failed jobs stay in the list and can be retried where their
lifecycle permits it. They do not expire by default.
**Why:** Operators can recover work after fixing a tool or external service. A
failed cleanup or key-deletion job is unresolved work and must not disappear.
**Tradeoff:** Manual retry can repeat an external effect. Operators must check
its recipient when a duplicate matters. Failed jobs accumulate until someone
handles them.

### 3. Let operators delete failed jobs

**Decision:** An operator can delete a failed job after confirmation. Automatic
removal is an optional server setting, off by default.
**Why:** Some failures can never succeed, such as a delivery to an endpoint
that no longer exists. Without delete, these jobs would stay forever.
**Tradeoff:** Delete works on one job at a time. An operator with many dead
jobs must set the retention or delete them one by one.

### 4. Poll instead of realtime events

**Decision:** Visible job pages poll the job API. Job state has no realtime
event.
**Why:** Only authorised operators view jobs, and only while the page is open.
Polling needs no new realtime contract or delivery filter.
**Tradeoff:** Changes appear up to three seconds late, and each open page reads
the job list repeatedly.

### 5. Hold start times in JetStream

**Decision:** A job with a start time waits in a JetStream message schedule.
At the start time, NATS queues the job for its worker pool.
**Why:** Deletion grace periods last 30 to 90 days. The wait must survive
restarts and replica changes without a timer in a process. NATS is the primary
data store, so the schedule is stored with the other job facts. See
[ADR-123](../adr/ADR-123-durable-background-jobs.md#a-job-can-wait-for-a-start-time).
**Tradeoff:** An external NATS server must be version 2.12.0 or later. The
upgrade is one way: an earlier release cannot start after it. A start time has
whole seconds.

## Gates

- `server.manage`: view job summaries, retry eligible failed jobs, and delete
  failed jobs.
- `asset_processing.enabled`: process media in the server process. Standalone
  media processes remain available when embedded media processing is disabled.

## Related

- **ADRs:** ADR-123, ADR-069, ADR-114
- **FDRs:** FDR-008, FDR-031, FDR-038, FDR-046

## Open Questions

- Add a bulk delete for failed jobs when operators need it.
