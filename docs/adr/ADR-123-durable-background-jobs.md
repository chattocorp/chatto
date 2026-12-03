# ADR-123: Durable Background Jobs

**Date:** 2026-11-14

## Context

Media processing, outbound webhooks, and the existing durable effect workers
need common execution and recovery controls. Webhook handoff previously acknowledged source events before HTTP
completion and retained pending deliveries only in memory. Media processing, asset cleanup, call-key cleanup, push-subscription cleanup,
user-key shredding, and notification alerts each had their own worker pool.
Media and the cleanup and key-deletion workers retried without a limit.
Operators could not inspect or retry individual work items.

## Decision

Use one durable job queue in each application. The application-neutral
mechanics live in the shared, Apache-2.0 `pkg/jobs` module: job facts, the
worker, backoff, manual retry, the job view, retention, and the effect adapter.
Chatto and Authling use it; Authling's account erasure is the second consumer
that validates the shared boundary. Each application owns its resource names,
consumers, job types, policies, handlers, and user interfaces. The module owns
the format of its facts, which is JSON. This decision applies to the repository. For Chatto,
it replaces the execution and queue choices in ADR-066 and ADR-097. Their media
lifecycle, endpoint security, and source selection rules still apply.

### The job stream is an event log

The queue follows the Loom architecture on a small scale. One job stream holds
the facts of each job on `{prefix}.{type}.{id}.{fact}`. The state of a job is
the fold of its facts in stream order. The facts are:

| Fact             | Written by | Meaning                                                  |
| ---------------- | ---------- | -------------------------------------------------------- |
| `queued`         | Enqueue    | The job was accepted. It carries the payload and policy. |
| `started`        | Worker     | An attempt started.                                      |
| `attempt_failed` | Worker     | An attempt failed; the job waits for its next attempt.   |
| `succeeded`      | Worker     | The job is complete.                                     |
| `failed`         | Worker     | The job failed permanently, used its budget, or expired. |
| `retried`        | Retry      | An operator started a new attempt budget.                |
| `deleted`        | Delete     | An operator deleted a failed job.                        |

The job stream is a second log beside EVT, not a part of it. Job facts are
operational facts, not domain facts. EVT keeps the full history; the job stream
forgets facts by TTL and by purge. There is no job record in a key-value
bucket.

Chatto uses the file-backed `JOBS` stream on `jobs.>` with per-message TTLs and
no maximum age. Include the stream and its consumer positions
in backups.

### Enqueue and retry use OCC

Enqueue appends `queued` only when the job has no facts. A redelivered source
message then changes nothing. Source consumers acknowledge their message only
after enqueue returns.

A manual retry appends `retried` only when the `failed` fact that the operator
viewed is still the latest fact of the job. Concurrent or stale actions start
one new budget. `retried` carries a copy of the payload and policy. It never
extends an original deadline.

A delete appends `deleted` under the same condition, so a retry and a delete of
the same failure cannot both take effect. The public API exposes a job version
that is a digest of the job ID and the sequence of the latest fact, never the
broker position.

### A job can wait for a start time

**Updated 2026-12-03 (#3969):** A job specification can have a start time
(`Spec.NotBefore`). The first attempt does not start before that time. The
moderation features need waits of 30 to 90 days (FDR-065, FDR-066, FDR-068,
FDR-069). Such a wait must survive restarts and must work on all replicas.
Thus the queue does not use a timer in a process, and it does not use the
redelivery delay of the consumer. It uses JetStream message schedules:

- Enqueue writes the `queued` fact on `{prefix}.{type}.{id}.schedule`, with
  the header `Nats-Schedule: @at <start time>` and the target subject
  `{prefix}.{type}.{id}.queued`. The OCC guard of enqueue applies: the write
  succeeds only when the job has no facts. `schedule` is not a fact name, and
  no worker consumer receives it.
- At the start time, the stream leader copies the message to the target
  subject and removes the schedule message. The worker consumer receives the
  copy as an ordinary `queued` fact. The stream stores the schedule, so it
  survives restarts of NATS and of the application, and a change of the
  stream leader. When the start time passes while NATS is stopped, the
  schedule fires when the stream starts again.
- A schedule has whole seconds. The queue rounds the time of the schedule up to
  the next second, so a job can start up to one second after its start time.
  The fact keeps the exact start time. A start time must be before the
  deadline of the job.
- A start time that is not in the future by the clock of the enqueuing process
  queues the job at once. The fact still holds the start time.
- NATS fires the schedule by the clock of the NATS server. The worker also
  compares the start time with the clock of its process. When the job is early
  by that clock, the worker returns the delivery until the start time. That
  delivery counts as an attempt. Thus a process with a fast clock cannot make
  a job start early on a worker with a slower clock.
- The view shows the job as scheduled, with its start time, until an attempt
  starts. The schedule message and its copy hold the same fact, so the view
  cannot see when the schedule fired. A job that waits for a free worker after
  its start time thus still shows as scheduled. We accept this quirk; it needs
  no more state.
- `retried` and `failed` keep the start time in their copy of the policy. The
  start time has no effect after the first attempt, so a manual retry starts at
  once.
- Retention and TTLs do not change. The schedule message has no TTL. Until it
  fires, it is the only fact of the job. A backup contains it. A restore puts
  the schedule back, and a start time that passed fires after the restore.
- There is no cancellation of a scheduled job.

Message schedules need NATS Server 2.12.0 or later, and roll-ups. The server
adds a subject roll-up header to each schedule message. On the schedule
subject, that header removes only an earlier schedule message of the same job.
`pkg/jobs.New` rejects a job stream without message schedules. Thus an external
NATS server that is too old stops startup with a clear error. Chatto's `JOBS`
stream and Authling's `AUTHLING_JOBS` stream set `AllowMsgSchedules` and
`AllowRollup` at startup. JetStream applies them to an existing stream in
place, and the stream keeps its facts.

**This upgrade is one way.** NATS does not let a stream update disable message
schedules. An earlier Chatto or Authling release updates its job stream at
startup without the flag, and thus it does not start against the same NATS
data. A standalone media process (`chatto asset-processing`) does not update
`JOBS`. A standalone media process of this release thus starts only after a
server process of this release has updated the stream.

### A durable consumer runs the jobs

Each job pool has one durable consumer, filtered to the `queued` and `retried`
facts of its job types, with its own worker pool. A slow or blocked pool cannot
delay another pool. A job type with a deadline, a different policy, or heavy
work has its own pool. The consumer gives the queue its execution rules:

- The acknowledgement wait is the claim. The worker renews it with a progress
  heartbeat every fifteen seconds while the handler runs.
- The delivery count is the attempt number.
- A failed attempt returns the delivery with a delay. The delay doubles from
  the initial delay of the type, up to thirty minutes.
- After a crash, the acknowledgement wait ends and JetStream delivers the fact
  to another replica. On shutdown, the worker returns the delivery immediately.

A job that waits for a retry holds an unacknowledged delivery. The consumers
therefore do not limit pending acknowledgements; the worker pool bounds
running jobs.

The worker writes `succeeded` or `failed` before it acknowledges. `started` and
`attempt_failed` only feed the view; a failed write of these facts does not
stop or repeat the attempt. External effects remain at least once: a lost HTTP
response or a failed outcome write can cause a duplicate.

An attempt that a shutdown or a crash interrupted counts against the attempt
budget, because it was a delivery. A delivery that returns before the handler
runs, because the worker cannot read the job stream, also counts. A handler that finished before shutdown
keeps its success. A failure during shutdown is not recorded, because the
cancellation can be its cause; the next delivery runs the job again.

A delivery can repeat. Before an attempt, the worker reads the latest fact of
the job. When the job already has an outcome, or an operator retried it after
the delivered fact, the worker only finishes the purge and acknowledges. When
earlier deliveries ended without a stored outcome, their result is unknown:
the job runs again, also beyond the attempt budget. When the purge after an
outcome fails, the delivery returns, and the next delivery finishes the purge.

### Retention

The stream has no maximum age. Each job state has its own rule:

- **Unfinished:** The facts stay until the job finishes. Work that must
  finish, such as key deletion, never leaves the stream by age.
- **Succeeded:** The worker writes `succeeded` with a per-message TTL of three
  days and then purges the earlier facts of that job. A succeeded job leaves
  one small fact for three days.
- **Failed:** The worker writes `failed` with a copy of the payload and policy
  and then purges the earlier facts of that job. A failed job is one fact. By
  default it has no TTL: it stays until an operator retries or deletes it.
  `core.job_failed_retention` sets a TTL for operators who prefer automatic
  removal.
- **Deleted:** Delete writes `deleted` with a TTL of one hour and purges the
  earlier facts. The fact tells the view of each replica to drop the job.

If the purge after an outcome fails, the delivery returns and the next delivery
finishes the purge.

Failed jobs are the only state that can accumulate. Operators delete failed
jobs that can never succeed, such as deliveries to an endpoint that no longer
exists.

### The job view is a projection

Each server replica runs an in-memory projection of the job stream: one
summary per job, without the payload. Listing and detail requests read the
view, never storage. After a retry, the queue waits until the view has applied
the new fact. The view drops a job when the stream no longer retains it. It is
derived state and is built again from the retained facts on each start.

Processes that only run jobs, such as a standalone media process, do not run
the view.

### Effects

An effect source is a durable consumer. For each source message, it enqueues
one job for each effect that selects the message, before it acknowledges the
message. The job stores only the source subject, sequence, and message digest.
Each attempt reads the source message again and runs the unchanged effect
handler. A handler termination fails the job permanently. A missing source
fails the job, except for notification alerts, where expiry reconciliation
owns the outcome.

**Updated 2026-12-01 (NATS Diet, #3950, #3956):** One durable EVT consumer,
`chatto-effect-handoff-v2`, is the source of all EVT effect jobs and of media
jobs. Its filter is the union of the effect and handoff filters, and each
effect selects its own subjects. The media handoff keeps its job payload, the
asset and message IDs, because standalone media processes decode it; the
source runs it as a custom handoff (`jobs.Handoff`). A consumer delivers a
subject that is added to its filter only from its current position. So adding
the media handoff needed a new version: `-v2` starts from the positions of
`chatto-effect-handoff-v1` and `chatto-asset-processing-v1` and retires both
like the consumers below. The webhook handoff keeps its own consumer: it reads
every posted message and can wait for its projection, so on the shared
consumer it could hold up privacy cleanups.
Each replicated consumer holds a Raft group on every NATS server, so one
consumer instead of one for each effect makes an idle server cheaper to host.
The notification alert source on NOTIFICATIONS stays separate.

There was one source consumer for each effect for historical reasons. Before
this queue, each effect consumer ran its effect and acknowledged after the
work was complete (ADR-069). Thus each effect needed its own consumer for its
retries, acknowledgement wait, concurrency, and diagnostics. When this decision
moved execution to JOBS, the source consumers kept their names to avoid a
consumer migration and to let older replicas run effects directly from them
during the rolling upgrade. Later effects followed that pattern. Isolation of
execution stays with the job pools.

This consumer replaces the seven consumers that each handed off one effect. A
new handoff consumer starts after the lowest position of the retired
consumers that still exist, or at the start of EVT when none exists. The
position of a retired consumer is its acknowledgement floor. A retired
consumer with no pending and no unacknowledged facts is at the stream tail
instead: a filtered consumer that never received a fact keeps floor zero, and
that floor would replay all of EVT. The new consumer hands off some facts
again. Those handoffs make no new job while JOBS keeps the job, and the
handlers are idempotent.

A replica deletes a retired consumer when its checks, five minutes apart, saw
the consumer unused for fifteen minutes: no open pull and no unacknowledged
delivery. A replica of an earlier version keeps a pull open on its consumer
almost all the time, and it fails when the consumer disappears. Thus each check
that sees the consumer in use starts the fifteen minutes again. This also holds
after a rollback and a new upgrade, when the replacement consumer is already
old. Chatto cannot prove at run time that no older replica runs: a check
cannot tell a stopped replica from one that lost its NATS connection for more
than fifteen minutes. The grace period is a practical limit, not a proof. This skips the rollback window of
ADR-069 on purpose. An earlier version creates the retired consumers again at
their configured start, and its idempotent handlers repeat the work of
retained facts.

The asset cleanup status counts the pending facts of the shared handoff
consumer. Thus its pending count also includes facts of the other EVT effects.

### Chatto policies

| Job type                                                                                                                                           | Attempts                    | Initial delay | Pool size per replica                  |
| -------------------------------------------------------------------------------------------------------------------------------------------------- | --------------------------- | ------------- | -------------------------------------- |
| Webhook                                                                                                                                            | Configured (`bot_webhooks`) | Configured    | `core.job_concurrency` (default 8)     |
| Notification alert                                                                                                                                 | 5                           | 15 seconds    | 16                                     |
| Email                                                                                                                                              | Unlimited until expiry      | 5 seconds     | 8 (HTTP server replicas)               |
| Media                                                                                                                                              | Unlimited                   | 30 seconds    | `asset_processing.max_concurrent_jobs` |
| Link-preview GIF conversion                                                                                                                        | 10 until 24-hour expiry     | 1 minute      | 1                                      |
| Neighborhood refresh (jobs of earlier versions only, see ADR-106)                                                                                  | Unlimited                   | 1 minute      | 1 per replica                          |
| Asset cleanup, branding cleanup, message-body erasure, call-key cleanup, push-subscription cleanup, runtime credential cleanup, user-key shredding | Unlimited                   | 30 seconds    | `core.job_concurrency`, shared         |

Media, cleanup, and key deletion keep the unlimited retries of the workers that
they replace. A long tool, KMS, or object-store outage must not leave
attachments unprocessed or keys undeleted. Their timing changes: the workers
that they replace retried every thirty seconds, and each cleanup and
key-deletion worker ran sixteen attempts at a time. The jobs now retry with
delays that double from thirty seconds to thirty minutes, and these types
together run `core.job_concurrency` attempts at a time (see below). After a long outage ends, a waiting
job can therefore start up to thirty minutes later. An operator cannot start a
waiting job early.

**Updated 2026-12-01 (NATS Diet, #3951):** The seven cleanup and key-deletion
job types share one pool with the consumer `chatto-jobs-cleanup-v1` and
`core.job_concurrency` workers. The pool runs each job with the handler of its
type. A replica without the handler of a type returns the job, so that a newer
replica runs it. These types are rare and have the same policy, and each
separate consumer is a Raft group on every NATS server. Before, each type had
its own consumer and pool. Now a backlog or a slow attempt of one cleanup type
can delay the others. A waiting retry holds no worker, so only running
attempts take capacity.

The shared consumer starts at the start of JOBS. A finished job keeps only its
outcome fact, so the consumer receives exactly the unfinished jobs of these
types. Their attempt count starts again, and their attempt budget is
unlimited. During a rolling upgrade, a replica of the earlier version and a
new replica can run the same job at the same time; the handlers are
idempotent. The seven earlier consumers are retired like the effect source
consumers above: a replica deletes each one after it saw it unused for
fifteen minutes.

A notification alert expires two minutes after its source. Its attempts start
0, 15, 45, and 105 seconds after the first one, so four attempts fit into that
time; the alert worker before ran four attempts at a fixed thirty seconds. The
alert consumer has a one-minute acknowledgement wait, so an alert that a
crashed replica held can still be delivered. The other job consumers wait two
minutes. Unprocessable media records a
terminal asset failure instead. The admin API omits the maximum for an
unlimited budget. Server replicas with media processing and standalone media
processes share the media consumer. The same processes run the
`link_preview_media` consumer, which converts the animated GIF of a media link
preview to MP4 (FDR-009). Its job ID is the content-derived source asset ID, so
repeated previews of one GIF queue it once. It expires after a day: the GIF
plays without the MP4.

Keep domain completion rules in handlers. Media handlers confirm a terminal
asset outcome, including a failed conversion or deletion. Webhook handlers check
current endpoint configuration, access, message state, and expiry before HTTP.
Jobs store opaque references and policy, never content or endpoint credentials.
The public API exposes an explicit safe summary and action availability.

### Which Chatto workers stay outside JOBS

Use a job when Chatto accepts a distinct piece of work that another replica
must be able to finish. Give that work a stable identity and check its domain
completion condition on retry. A source consumer can hand off the work and
acknowledge after JOBS accepts it. Its acknowledgement then proves acceptance.

Keep the following execution contracts for the Chatto server:

- **Notification materialization.** The message and policy, invitation, and
  role-protection consumers acknowledge EVT after writing their derived state.
  Reads that wait for materialization depend on that progress. A crash before
  acknowledgement replays the source against idempotent output. Once an alert
  signal exists, Web Push is a separate delivery with a deadline and a job.
- **Reconciliation and backfill.** A pass discovers work by comparing current
  state. LiveKit observations, upload expiry, read boundaries, pending alerts,
  orphan push records, and snapshot eligibility can all change between passes.
  After an interruption, read the state again. Keep a durable handoff when the
  pass identifies a distinct effect, as media backfill does.
- **Replica and connection state.** Each serving process needs its own current
  projections, KV watches, search index or connection health. Recovery belongs
  to the process that serves the read. Realtime heartbeats and presence belong
  to the active connection. A disconnected client can reconnect and read again.
- **Request results, caches, and telemetry.** Link previews and image transforms
  supply the current request. A later request can fetch or generate a missing
  cache entry. Credential-use observations and exporter samples are best effort.
  A later observation supplies a new value.
- **Pre-commit compensation.** If a key or binary was created but its domain
  write never committed, there may be no durable reference from which to
  recover it. The creating command attempts cleanup where possible. Closing the
  orphan window would require a creation or discovery protocol. The
  [durable effect inventory](../architecture/durable-effects.md) records these limits.

The [worker inventory](../architecture/runtime-components.md#background-workers)
identifies the owner and recovery path for each of these cases.

## Consequences

Operators can inspect and retry failed work through one settings page. Webhook
work survives restart. Media can run inside server replicas or in standalone
processes without changing its domain facts. The queue has no claims, leases,
or repair pass of its own; JetStream consumer semantics do this work.

V1 has no cancellation of unfinished jobs, priorities, repeating schedules,
bulk actions, or separate dead-letter stream. A job can wait for one start
time (see above). Job state has no realtime event; the Jobs page polls.

- Failed jobs accumulate until an operator retries or deletes them, or until
  `core.job_failed_retention` when it is set. There is no bulk delete.
- A deleted job is gone. Its work is abandoned. One hour later, when the
  `deleted` fact has expired, a handoff of the same source can accept it again
  as a new job.
- A replica whose view misses the `deleted` fact for more than one hour shows
  the deleted job until it restarts.
- A deploy or a crash during an attempt uses one attempt of a limited budget.
- Each process that runs the view holds a summary of every retained job in
  memory, and replays the retained facts on start.
- A restore that rewinds a source consumer past an expired succeeded fact can
  repeat an idempotent effect.
- Effect source consumer diagnostics show handoff progress, not job
  completion. Each job pool consumer appears in worker diagnostics.
- Rolling back to a server version without the queue leaves accepted,
  unfinished jobs in the stream; their sources are already acknowledged. Roll
  forward again to run them.
- After the upgrade that enables message schedules on the job stream, an
  earlier release cannot start. A rollback past that release is not possible.
- A scheduled job shows as scheduled until its first attempt starts, also
  after its start time.

Authling keeps job facts in a dedicated `AUTHLING_JOBS` stream with the same
retention rules for erasure. Email uses its own consumer and pool; failed mail
facts expire after three days. Code jobs expire with their workflow; old-address
security notices expire after 24 hours. SMTP failures retry within that deadline.
Its erasure source acknowledges unrelated account events without a job through
the effect `Accept` filter. Erasure jobs use the unlimited attempt budget,
because Authling has no manual retry. Authling shows no jobs and does not run
the job view.
