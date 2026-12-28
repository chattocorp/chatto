# Subject and Event Inventory

This file lists the NATS subjects, event envelopes, and aggregates of the
Chatto server. It links to the code that lists the durable events.

Key files: [`cli/internal/evtstream/subjects.go`](../../cli/internal/evtstream/subjects.go),
[`cli/internal/notificationstream/stream.go`](../../cli/internal/notificationstream/stream.go),
[`cli/internal/core/event_publishing.go`](../../cli/internal/core/event_publishing.go),
[`cli/internal/core/jobs.go`](../../cli/internal/core/jobs.go),
[`cli/internal/search/contract.go`](../../cli/internal/search/contract.go),
[`proto/chatto/core/evt/v1/event.proto`](../../proto/chatto/core/evt/v1/event.proto),
[`proto/chatto/core/notification/v1/notification.proto`](../../proto/chatto/core/notification/v1/notification.proto), and
[`proto/chatto/core/pubsub/v1/event.proto`](../../proto/chatto/core/pubsub/v1/event.proto).

Related decisions: [ADR-033](../adr/ADR-033-event-sourced-state-with-projections.md),
[ADR-034](../adr/ADR-034-single-event-stream.md),
[ADR-053](../adr/ADR-053-versioned-nats-service-namespaces.md),
[ADR-084](../adr/ADR-084-separate-internal-protobufs-by-storage-contract.md),
[ADR-087](../adr/ADR-087-request-time-authorization-with-aggregate-occ.md),
[ADR-094](../adr/ADR-094-separate-durable-and-pubsub-event-envelopes.md),
[ADR-098](../adr/ADR-098-retained-operational-log.md),
[ADR-119](../adr/ADR-119-portable-history-interchange.md), and
[ADR-123](../adr/ADR-123-durable-background-jobs.md).

## Subject roots and envelopes

- `evt.>` in `EVT`: `chatto.core.evt.v1.Event`. Wrapper fields: `id`,
  `created_at`, `actor_id`, optional `import_context`, and the `event` oneof.
  [The EVT codec](../../cli/internal/evtstream/codec.go) reads a version prefix on local role assignment records.
- `live.evt.>`: JetStream republish of each committed `EVT` fact. Server-side
  feed only.
- `live.sync.>`: `chatto.core.pubsub.v1.PubSubEvent` on NATS Core, not stored.
- `notifications.*` in `NOTIFICATIONS`: `chatto.core.notification.v1.NotificationEvent`.
- `jobs.{type}.{jobId}.{fact}` in `JOBS`: JSON job facts that `pkg/jobs` owns.
- `log.>` in `LOG`: `chatto.core.log.v1` entries.
- `svc.chatto.>` and `svc.chatto_ext.>`: request/reply services.

## EVT subject patterns

Subject shape: `evt.{aggregateType}.{aggregateId}.{eventType}`. Each aggregate
type has an `evt.{aggregateType}.>` filter.

- `room`: `{roomId}`.
- `asset`: `{assetId}`. Room scope is in `AssetCreatedEvent`, not in the subject.
- `group`: `{groupId}`.
- `layout`: singleton `default`.
- `config`: `server` (including custom emoji), a user ID, or another configurable subject.
- `user`: `{userId}`.
- `rbac`: `server`, `dm`, or a room or group ID. A thread assignment uses the [room ID](../../cli/internal/core/rbac_events.go).
- `reports`: one aggregate per canonical message in the [private message inbox](../../cli/internal/core/message_reports.go). The audit view hides the message ID in the subject. Private submissions reference body events. They contain no message text or file bytes.
- `auth`: singleton `server`.
- `authorization`: singleton `server`; retired, historical replay only.
- `invitation`: `{invitationId}`.
- `oauth_client`: SHA-256 hex of the client ID.
- `setup`: singleton `server`.
- `import`: singleton `server` (string literal in `ImportAggregate`).
- `operator_operation`: operation UUID (string literal in
  [`operator_operations.go`](../../cli/internal/core/operator_operations.go)).

## Durable EVT events

The code holds the list of events. This file does not copy it.

- The events are the variants of the `event` oneof of `Event` in
  [`event.proto`](../../proto/chatto/core/evt/v1/event.proto). A comment on the
  payload message or on its projection handler says when an event is only for
  the replay of older history.
- `EventTypeOf` in
  [`subjects.go`](../../cli/internal/evtstream/subjects.go) gives the subject
  token of each variant. The variant `server_member_deleted` has no token.
- The code that publishes an event selects its aggregate. See
  [EVT subject patterns](#evt-subject-patterns) for the aggregates.

## Notification subjects

`Subjects` in
[`notificationstream/stream.go`](../../cli/internal/notificationstream/stream.go)
gives the fixed subjects of `NOTIFICATIONS`.

## Pubsub subjects

Publishers derive these subjects in
[`event_publishing.go`](../../cli/internal/core/event_publishing.go).
`MyEventsModel` parses them.

- `live.sync.user.{userId}.notification_v2`
- `live.sync.user.{userId}.notification_unread`
- `live.sync.user.{userId}.thread_viewer_state`
- `live.sync.user.{userId}.room_read`
- `live.sync.user.{userId}.session_terminated`
- `live.sync.user.{userId}.presence_preference`
- `live.sync.room.{kind}.{roomId}.user_typing`

- `live.sync.user.{userId}.message_ui` for personal views
- `live.sync.room.{kind}.{roomId}.message_ui` for shared views

Both carry a message and room reference. Room notices also indicate when UI appears or disappears. Neither has a replay cursor.

- [`live.sync.user.{userId}.message_ui_interaction`](../../cli/internal/core/message_ui_action.go) carries a private, cursorless activation with the accepted view, action data and any submitted fields to the original author.

## NATS service subjects

Queue group `svc.chatto_ext.search.v1`. Payloads are `chatto.search.v1`
protobufs.

- `svc.chatto_ext.search.v1.query`: `QueryRequest` / `QueryResponse`.
- `svc.chatto_ext.search.v1.status`: `GetStatusRequest` / `GetStatusResponse`.
- `svc.chatto_ext.search.v1.status.startup`: same messages; Chatto asks it only
  when no ready provider answers `status`.

## LOG subjects

- `log.bot_webhook.{botId}.{webhookId}.delivery_failed.{deliveryId}`: terminal
  webhook delivery failure
  ([`operational_log.go`](../../cli/internal/core/operational_log.go)).

## Background job facts

Subject: `jobs.{type}.{jobId}.{fact}` in `JOBS`.

- Facts: `queued`, `started`, `attempt_failed`, `succeeded`, `failed`,
  `retried`, `deleted` ([`pkg/jobs/queue.go`](../../pkg/jobs/queue.go)).
- Job types: `jobTypes` in [`jobs.go`](../../cli/internal/core/jobs.go) gives
  the list.
- The `webhook` job payload is `chatto.core.job.v1.WebhookJob`.
