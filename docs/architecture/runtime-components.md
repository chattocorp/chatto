# Runtime Component Inventory

This file lists the server-side components of the Chatto process and the files
that own them. Client runtimes and development tools are not in this file.

[`ChattoCore`](../../cli/internal/core/core.go) is the application facade and
composition root. [`ChattoCore.Run`](../../cli/internal/core/core.go) starts the
background components that
[`backgroundComponents`](../../cli/internal/core/background_components.go)
lists.

Core and the Bleve search unit each use
[`kms.NewProviders`](../../cli/internal/kms/builtin.go) to select their key
providers (ADR-141). Both read `core.root_key_file` at startup for optional
protection of new built-in keys (ADR-142).

## Process and runtime units

- `chatto run` ([`run.go`](../../cli/cmd/run.go)): starts core, the HTTP
  server, and the optional units of `runtimeUnitRegistrations`. The
  [runtime-unit supervisor](../../cli/cmd/run.go)
  restarts a failed embedded unit with capped backoff (ADR-041).
- [`exporter.Unit`](../../cli/internal/exporter/unit.go): optional export
  runtime. Enabled by `[exporter].enabled`, or run as `chatto exporter`.
- [`bleve.Unit`](../../cli/internal/search/bleve/unit.go): bundled
  message-search provider. Enabled by `[search_provider].enabled`, or run as
  `chatto search-provider`.
- [Search provider health listener](../../cli/internal/search/bleve/health.go):
  HTTP listener of `chatto search-provider` only, enabled by
  `[search_provider.health].enabled`.
- [`video.Unit`](../../cli/internal/video/unit.go): standalone media and
  link-preview GIF conversion job worker,
  run as `chatto asset-processing`. It is not in the `chatto run` catalogue.
  With `[asset_processing].enabled`, core runs the same handler in its media
  job pool.
- [`video.Service`](../../cli/internal/video/service.go): video and
  animated-GIF processing attempts for both media paths.
- [Embedded NATS runtime](../../cli/internal/embedded_nats/nats_server.go):
  maps Chatto configuration onto [`pkg/natsruntime`](../../pkg/natsruntime/server.go)
  (ADR-058). `chatto restore` uses the same lifecycle.
- [NATS recovery gate](../../cli/internal/core/nats_recovery.go): makes the
  replica unready across NATS continuity gaps until projections catch up.
- [HTTP server](../../cli/internal/http_server/server.go): serves the embedded
  frontend, ConnectRPC, realtime, and asset routes. It owns the process-local
  [image transform coordinator](../../cli/internal/http_server/image_transforms.go)
  and uses the shared
  [ConnectRPC gzip writer list](../../cli/internal/connectapi/compression.go).

## Event-sourcing framework and adapters

- [`events.EncodedEventLog`](../../pkg/events/encoded_event_log.go): opaque-byte
  JetStream reads and OCC-guarded writes.
- [`events.StreamMessageReader`](../../pkg/events/stream_message_reader.go):
  exact-sequence stream reads with an optional process-local cache.
- [`events.Projector`, `events.ProjectionHandle`, and `events.ComponentizedProjection`](../../pkg/events/projector.go):
  ordered replay, readiness, snapshots, and checkpoints.
- [`events.DurableWorker`](../../pkg/events/durable_worker.go): at-least-once
  execution from an application-owned pull consumer.
- [`evtstream.Publisher`](../../cli/internal/evtstream/publisher.go): Chatto EVT
  envelope and subject vocabulary over `EncodedEventLog`.
- [`evtstream.Reader`](../../cli/internal/evtstream/reader.go): typed EVT reads
  over `StreamMessageReader`.
- [`evtstream` projector constructors](../../cli/internal/evtstream/projector.go):
  the Chatto event decoder for the framework projector.
- [`evtstream` effect adapter](../../cli/internal/evtstream/effects.go): Chatto
  consumer creation and `DurableWorker` wiring.

## Core models

[`ModelKeys`](../../cli/internal/core/model_inventory.go) lists the stable keys
that the `chatto_model_info` metric exposes. Each model below states its
ownership in its Go doc comment.

- [`ServerContentView`](../../cli/internal/core/server_content_view.go): one
  apply barrier for the client-readable `EVT` components.
- [`ConfigModel`](../../cli/internal/core/config_model.go): server and user
  configuration, Neighbors and the [custom emoji catalogue](../../cli/internal/core/custom_emojis.go).
- [`NotificationPolicyModel`](../../cli/internal/core/notification_policy.go):
  notification policy for each signal class.
- [`NotificationOccurrenceModel`](../../cli/internal/core/notification_occurrence_model.go):
  stored notification occurrences and read boundaries.
- [`NotificationMaterializer`](../../cli/internal/core/notification_materializer.go):
  derives notification output from `EVT` facts.
- [`notificationAlertDelivery`](../../cli/internal/core/notification_alert_delivery.go):
  Web Push alerts.
- [`MessageModel`](../../cli/internal/core/message_model.go): message posting
  and mutation.
- [`MessageSearchReadModel`](../../cli/internal/core/message_search_read_model.go):
  re-authorizes search provider hits.
- [`ReactionModel`](../../cli/internal/core/reaction_model.go): reaction
  mutations.
- [`RoomCommandModel`](../../cli/internal/core/room_command_model.go): room
  lifecycle, DM, and pin commands.
- [`RoomMembershipModel`](../../cli/internal/core/room_service_models.go):
  membership reads, join, leave, and moderation.
- [`RoomLayoutModel`](../../cli/internal/core/room_groups.go): Room Group and
  sidebar mutations.
- [`AuthorizationModel`](../../cli/internal/core/authorization_model.go):
  shared permission decisions, with
  [`PermissionResolver`](../../cli/internal/core/permission_resolver.go).
- [`RoomDirectoryReadModel`](../../cli/internal/core/room_directory_read_model.go):
  room directory and sidebar reads.
- [`RoomTimelineReadModel`](../../cli/internal/core/room_timeline_read_model.go):
  room and thread timeline reads, with
  [`RoomTimelineHydrator`](../../cli/internal/core/room_timeline_hydrator.go).
- [`ReadStateModel`](../../cli/internal/core/read_state_model.go): Message Read
  Cursors and unread state.
- [`ThreadFollowModel`](../../cli/internal/core/thread_follow_model.go): thread
  follow state.
- [`RoomModel`](../../cli/internal/core/room_model.go): room-derived projection
  reads.
- [`UserModel`](../../cli/internal/core/user_model.go): user profile,
  authentication, and content-key projection reads.
- [`InvitationModel`](../../cli/internal/core/invitations.go): invitation codes.
- [`OAuthClientModel`](../../cli/internal/core/oauth_clients.go): OAuth client
  authorizations and policy.
- [`UserKeyShreddingModel`](../../cli/internal/core/user_key_shredding.go):
  crypto-shredding of user keys.
- [`RBACModel`](../../cli/internal/core/rbac_model.go): roles, assignments, and
  permission writes.
- [`MentionablesModel`](../../cli/internal/core/mentionables_projection.go):
  mention-handle lookups.
- [`PresenceModel`](../../cli/internal/core/presence_model.go): presence state
  and the presence hub.
- [`CallModel`](../../cli/internal/core/call_model.go): calls and LiveKit
  reconciliation.
- [`MediaModel`](../../cli/internal/core/media_model.go): attachment bytes,
  URLs, and transforms.
- [`AssetModel`](../../cli/internal/core/asset_model.go): asset lifecycle facts.
- [`AssetUploadModel`](../../cli/internal/core/asset_uploads.go): chunked
  upload sessions and [direct S3 uploads](../../cli/internal/core/asset_uploads_direct.go)
  (ADR-138).
- [`RoomInvitationModel`](../../cli/internal/core/room_invitations.go): room
  invitations (FDR-051).

## Realtime

- [`MyEventsModel`](../../cli/internal/core/my_events_model.go): authorized
  live delivery for subscriptions that continue after catch-up.
- [Realtime boundary](../../cli/internal/http_server/realtime.go): snapshots,
  public event mapping, and bounded replay. See
  [realtime delivery](INDEX.md#realtime-delivery).

## Background workers

[ADR-123](../adr/ADR-123-durable-background-jobs.md#which-chatto-workers-stay-outside-jobs)
defines which workers stay outside the job queue. These run next to the job
pools:

- [Notification materializer](../../cli/internal/core/notification_materializer.go):
  one durable `EVT` consumer for messages, reactions, calls, invitations, and
  the facts that end them.
- [Notification occurrence maintenance](../../cli/internal/core/notification_occurrence_model.go):
  read-boundary reconciliation and expiry.
- [Alert expiry loop](../../cli/internal/core/notification_alert_delivery.go):
  resolves pending alerts past their deadline.
- [LiveKit reconciliation](../../cli/internal/core/call_model.go): the elected
  replica repairs calls and media permissions.
- [Upload expiry](../../cli/internal/core/asset_uploads.go): the lease holder
  removes expired pending assets. JetStream expires sessions and temporary chunks.
- [Legacy upload cleanup](../../cli/internal/core/asset_uploads_legacy.go):
  the same lease holder removes abandoned chunks from `SERVER_ASSETS` once.
- [Push-subscription reconciliation](../../cli/internal/core/push_subscription_cleanup.go):
  each replica checks the lease at startup and once a minute. One replica
  scans for late subscriptions and orphan endpoint claims. It renews the lease
  only during the scan. Success starts a shared one-hour cooldown.
- [Message body sweep](../../cli/internal/core/message_body_cleanup.go): each
  replica checks obsolete versions after boot and retries failed erasures.
- [Boot repair](../../cli/internal/core/core.go): configuration and
  layout repairs, and the [media startup scan](../../cli/internal/core/asset_model.go).
- [`neighborhoodDiscovery`](../../cli/internal/core/neighborhood_discovery.go):
  runs a Neighborhood discovery pass when a read finds the directory due
  (ADR-106).
- [`projectionSnapshotWorker`](../../cli/internal/core/projection_snapshot_worker.go):
  elected snapshot publication and S3 expiry.
- [Credential usage recorder](../../cli/internal/core/credential_usage.go):
  best-effort credential last-use timestamps.
- [Link previews](../../cli/internal/core/link_previews.go) and
  [image transforms](../../cli/internal/http_server/assets.go): work on a cache
  miss, not a worker.

- [Message UI index](../../cli/internal/core/message_ui_index.go) watches runtime key metadata on each replica and rebuilds on NATS recovery.
- [Message UI cleanup](../../cli/internal/core/message_ui_cleanup.go) checks
  the local index at startup and every 15 minutes. An empty index needs no
  broker request. Each replica takes a copy, waits for current deletion facts,
  then deletes obsolete records only at the revisions in that copy.

## Background jobs

- [`jobs.Queue`](../../pkg/jobs/queue.go): the `JOBS` queue, with one durable
  consumer and worker pool for each job pool. See
  [durable effects](durable-effects.md#durable-background-jobs).
- [Job pools](../../cli/internal/core/jobs.go): core runs the webhook,
  cleanup, notification alert, embedded media, and embedded link-preview GIF
  conversion pools, and a pool that
  completes Neighborhood refresh jobs of earlier versions.
- [`EmailJobs`](../../cli/internal/core/email_jobs.go): the HTTP runtime runs
  the email pool.
- [`newEffectJob`](../../cli/internal/core/effect_jobs.go): registers an
  effect job with the queue.
- [Effect handoff](../../cli/internal/core/effect_handoff.go): one durable
  `EVT` consumer hands the facts of all `EVT` effect jobs to `JOBS`.
- [`botWebhookModel`](../../cli/internal/core/bot_webhook_worker.go): outbound
  bot webhook source and attempts.

## Other core components

- [Operational log](../../cli/internal/core/operational_log.go): typed `LOG`
  publication and reads. It has no worker, projection, or KV index.
- [First-run setup](../../cli/internal/core/server_setup.go): a core
  operation, not a runtime unit (FDR-047).
- [Call authorization](../../cli/internal/core/call_permissions.go): call
  permission checks and LiveKit grants (FDR-016).
- [Historical operations](../../cli/internal/core/operator_history.go) and
  [operation receipts](../../cli/internal/core/operator_operations.go):
  operator history import (FDR-053). They add no worker or runtime unit.

## Decisions

[ADR-033](../adr/ADR-033-event-sourced-state-with-projections.md),
[ADR-041](../adr/ADR-041-runtime-units.md),
[ADR-049](../adr/ADR-049-process-wide-realtime-event-hub.md),
[ADR-056](../adr/ADR-056-extractable-nats-event-sourcing-framework.md),
[ADR-058](../adr/ADR-058-application-neutral-embedded-nats-runtime.md),
[ADR-066](../adr/ADR-066-durable-asset-processing-runtime-unit.md),
[ADR-115](../adr/ADR-115-in-process-domain-services.md), and
[ADR-123](../adr/ADR-123-durable-background-jobs.md).
