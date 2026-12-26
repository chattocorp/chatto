---
title: Work after the request
summary: How Chatto runs slow work as durable background jobs that survive a restart and stay visible when they fail.
icon: icon-[lucide--list-checks]
---

Some work is too slow for a request, or it needs a system that can fail. Examples are the conversion of a video, a call to the webhook of a bot, and a push notification. Chatto does not do this work in the request. It records the work as a job, and a worker does the job later.

A job survives a restart of the server. When an attempt fails, Chatto tries again after a delay. When a job fails permanently, it stays in a list. An operator can look at it, retry it, or delete it.

## A second, small log

Chatto keeps its data in NATS JetStream. A JetStream stream is an ordered log of messages that the server keeps on disk. The facts of the chat domain go to the `EVT` stream. The facts of jobs go to a different stream, `JOBS` (ADR-123).

Chatto does not keep one record for each job and then change it. It appends small facts. Each fact has a subject, which is the name that JetStream files the message under:

```text
jobs.{type}.{id}.queued
jobs.{type}.{id}.started
jobs.{type}.{id}.attempt_failed
jobs.{type}.{id}.succeeded
```

The other facts are `failed`, `retried`, and `deleted`. The state of a job is the result of its facts, read in order. Job facts are operational facts, not domain facts. `EVT` keeps its full history, but `JOBS` forgets facts.

Chatto appends `queued` only when the job has no facts. Thus, a repeated request to add the same job changes nothing.

## How a job runs

A durable consumer is a named read position on a stream. JetStream stores this position, so it continues to exist while no process reads from it. Each job pool has one durable consumer and its own workers. Thus, a slow pool cannot delay a different pool. Most job types have their own pool. The rare types for cleanup, key deletion, and failed notification updates share one pool, because each consumer adds work to every NATS server (ADR-123).

The queue has no claims or leases of its own. It uses the delivery rules of the consumer (ADR-123):

- A worker must acknowledge a delivered fact in a set time. This time is the claim on the job. The worker extends it every fifteen seconds while the job runs.
- For jobs without a scheduled start, the delivery count is the attempt number.
- A failed attempt returns the delivery with a delay. The delay doubles for each attempt, up to thirty minutes.
- After a crash, the time ends, and JetStream delivers the fact to a different process.

The worker writes `succeeded` or `failed` before it acknowledges the delivery. A restart does not reset the attempt count.

All processes share each consumer, so its position belongs to the deployment, not to one process (ADR-069). A worker never deletes its consumer when it stops, and JetStream does not remove an idle consumer. An incompatible change gets a new name with a version, such as `-v2`.

## What starts a job

Many jobs start from a fact that is already durable. Chatto calls this work a durable effect: a durable fact starts work in a different storage system or an external service. Because the fact is durable, Chatto can find unfinished work again after a crash.

Video is a good example. A user posts a message with a video. Chatto appends a processing-started fact in the same atomic write as the message. Thus, a rejected message cannot create work, and an accepted message cannot lose its work (ADR-066, FDR-008). A durable consumer on `EVT` reads that fact and adds a `media` job. It acknowledges the fact only after `JOBS` accepts the job. The media worker can run in the server process, or in a separate process that you start with `chatto asset-processing`. The same workers convert the animated GIF of a link preview to MP4 in a `link_preview_media` job (FDR-009).

Other effects use the same pattern, such as the deletion of the stored bytes of a deleted attachment. The same durable consumer on `EVT` also reads the facts of all cleanup and key-deletion effects. One fact can start more than one effect. For example, the request to destroy account keys starts two jobs. Account cleanup starts immediately. Key destruction can wait for the configured deadline. The account deletion fact then starts the cleanup of credentials and push subscriptions. The consumer adds one job for each effect (ADR-123). Each replicated consumer adds work to every NATS server, so one shared consumer costs less than one consumer for each effect.

For example, the report key deletion job uses the deadline in the case closure fact. Without a deadline, it can start immediately. It can finish even if no reviewer opens the inbox again.

Such a job stores only a reference to its source fact, never content or credentials. Each attempt reads the source fact again.

## Webhooks and push notifications

A bot can register an HTTP endpoint. When a user mentions the bot or sends it a direct message, Chatto adds a `webhook` job (ADR-097). ADR-123 replaces the queue of ADR-097. Its other rules stay: before each attempt, the handler checks the current endpoint, the access of the bot, and the state of the message. Chatto never follows a redirect.

Push notifications use two steps. First, a durable consumer on `EVT` writes notification facts to the `NOTIFICATIONS` stream (ADR-076). Then each new notification that permits a push becomes a `notification_alert` job. An alert expires two minutes after its source, so an old alert does not arrive late (FDR-013).

If one device accepts the alert, the job finishes. If a device gets HTTP 401 or 403 and another device needs a retry, the worker records the rejection in `MEMORY_CACHE`. Thus, a different replica can skip the rejected subscription for this alert. A new alert can try it again. HTTP 404 or 410 removes only the subscription that the worker used (FDR-013).

The consumer of the first step handles one fact at a time. A fact that fails three times becomes a `notification_update` job, so it does not block the notifications after it.

Delivery to an external system is at least once. If a process crashes after the other system accepted the request, the next attempt can send it again. Thus, a webhook request or a push can arrive twice.

## Failed jobs stay visible

A cleanup job can have an earliest start time. If the consumer receives it early, it requests another delivery at that time. The worker stays free for other jobs. Only jobs with unlimited retries use this option. For a scheduled job, the worker adds one to the last recorded attempt number. An early delivery does not count as an attempt.

The Jobs page in the server settings shows the jobs with their state and attempt count (FDR-056). The page reads a projection of the `JOBS` stream that each server process keeps in memory.

- A succeeded job leaves the list after three days.
- A failed job stays until an operator retries or deletes it. The setting `core.job_failed_retention` can remove failed jobs automatically.
- A retry applies only to the failure that the operator saw. Two operators cannot start two retries of the same failure.

Webhook, alert, and link-preview GIF conversion jobs have an attempt limit. If a GIF conversion fails, the link preview plays the GIF. Media, cleanup, and key-deletion jobs have none: an outage of a tool or a store must not leave keys undeleted.

## Read the code

- [pkg/jobs/queue.go](repo:pkg/jobs/queue.go): the queue, the worker, backoff, and manual retry.
- [pkg/jobs/fact.go](repo:pkg/jobs/fact.go): the job facts and their JSON form.
- [pkg/jobs/effect.go](repo:pkg/jobs/effect.go): the adapter that moves a durable effect onto the queue.
- [cli/internal/core/jobs.go](repo:cli/internal/core/jobs.go): the job types, consumers, and worker pools of Chatto.
- [cli/internal/core/bot_webhook_worker.go](repo:cli/internal/core/bot_webhook_worker.go): the source and the attempts of outbound webhooks.
- [docs/architecture/durable-effects.md](repo:docs/architecture/durable-effects.md): the list of durable effects and their known gaps.
