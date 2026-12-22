# Jobs

`github.com/chattocorp/chatto/pkg/jobs` runs durable background jobs on NATS
JetStream. Chatto and Authling use it.

The module is licensed under Apache-2.0. It is an unstable pre-1.0 incubation
surface with no API stability promise.

## Model

The queue follows the Loom architecture on a small scale: commands append
facts, a durable worker produces the outcomes, and a projection gives the
view.

- **Facts.** One job stream holds the facts of each job on
  `{SubjectPrefix}.{type}.{id}.{fact}`: `queued`, `started`, `attempt_failed`,
  `succeeded`, `failed`, `retried`, and `deleted`. Facts are JSON, in a form that this module
  owns; the module needs no protobuf. The state of a job is the fold of its facts. The stream must allow
  per-message TTLs and must not set a maximum age.
- **Enqueue.** `Queue.Enqueue` appends `queued` only when the job has no
  facts, so a repeated handoff accepts the job once.
- **Execution.** `Queue.Work` takes an application-owned durable consumer and
  one handler. The consumer filters to `Queue.FilterSubjects` of its job
  types, which are their `queued` and `retried` facts. The acknowledgement
  wait is the claim, renewed by a progress heartbeat. The delivery count is
  the attempt number for ordinary jobs. Scheduled jobs count recorded attempts
  to exclude deliveries before the start time. Several processes can share
  one consumer. Job types on one consumer share its capacity. Give a type
  its own consumer when one type must not delay another.
- **Retries.** A failed attempt returns its delivery with exponential backoff,
  capped at thirty minutes. The waiting job holds an unacknowledged delivery,
  so the consumer should not limit pending acknowledgements. A `*jobs.Failure`
  sets a safe category and can stop retries. `Queue.Retry` starts one new
  attempt budget for a failed job; `Version` fences stale operator actions.
- **Shutdown and crashes.** On shutdown, the worker returns the delivery, and
  another process takes the job over. After a crash, the acknowledgement wait
  ends first. The interrupted delivery counts as an attempt.
- **View.** `Queue.Run` keeps an in-memory projection of the stream: one
  summary per job, without the payload. `Queue.Get`, `Queue.List`,
  `Queue.Retry`, and `Queue.Delete` need it. `Queue.List` returns jobs newest update first, with an
  optional status filter and an opaque cursor. It reads no storage. Processes
  that only enqueue or work do not need `Queue.Run`.
- **Retention.** Unfinished jobs stay until they finish. When a job succeeds,
  the worker writes `succeeded` with a TTL of `SucceededRetention` (default
  three days) and purges the earlier facts of the job. When a job fails, the
  worker writes `failed` with a copy of the specification and purges the
  earlier facts; the fact has a TTL only when `FailedRetention` is set.
- **Delete.** `Queue.Delete` removes a failed job, for example one that can
  never succeed. `Version` fences it like a retry, so a retry and a delete of
  the same failure cannot both take effect.

## Effects

`NewEffect` runs an existing durable effect as a job type. `NewEffectSource`
hands the messages of one durable consumer to one or more effects of the same
stream. One consumer for several effects saves the replicated state of a
consumer for each further effect. For each message, the source enqueues a job
for each effect that selects it, with the source subject, sequence, and a
SHA-256 digest of the message, then acknowledges the message. Each attempt
reads the message again and runs the unchanged `events.DurableDeliveryHandler`.
A handler error from `events.TerminateDelivery` fails the job permanently.
`FilterSubjects` selects the subjects of an effect, and `Accept` skips further
messages that need no job. `EffectSourceOptions.Handoffs` adds custom
handoffs (`NewHandoff`) for jobs whose payload is not a reference to the source
message; each must accept its work once, before it returns. `SourceMayExpire` lets a job succeed when stream
limits have removed its source and another process owns that outcome.
An application that runs its own consumer can call `Effect.Enqueue` for one
message, for example to set aside a message that keeps failing.

## Application responsibilities

Applications own stream, bucket, and consumer names and configurations, job
types, attempt budgets, handlers, payload contents, and every user interface or
API over the queue. Payloads must not contain content, credentials, or other
data that a job listing must not reveal. Handlers must tolerate repeated
execution: a lost acknowledgement, an expired acknowledgement wait, or a failed
outcome write can run an attempt again. Job IDs must be unique across job
types.
