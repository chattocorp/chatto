---
type: performance
---

Idle servers send fewer requests to JetStream. On each replica, projections share one periodic check per unchanged event stream. Idle projectors renew their requests for new events every two minutes. JetStream still delivers events as they arrive.

The bundled search index and realtime connections also send fewer requests when streams are quiet. Each connection checks current stream metadata before reusing a result. When a stream changes, the server reads its metadata in addition to checking the event filters.

When the app checks an inactive server, it requests `catch_up_only`. The server skips the live event queue and closes the WebSocket after `caught_up`. Older servers continue to work. Integrations can use the same option with realtime protocol 4.

The server makes fewer JetStream requests when the app connects for live updates, refreshes presence, or reads the signed-in user’s profile and account settings.

If the local content view has already applied a realtime cursor, the server can satisfy the minimum cursor on a resource request without asking JetStream for the stream bounds. Realtime replay still checks the current stream.

Servers with LiveKit enabled send fewer requests and make fewer replicated writes while idle. Standby replicas check for the reconciliation lease every 15 seconds instead of every 5 seconds. After a crash, another replica can normally take over within 60 seconds instead of 50. The 30-second reconciliation interval stays the same.

Notification reads and standalone asset workers also make fewer requests when their streams are quiet. When a stream changes, they make one extra metadata request before checking the event filters.

The server checks one event stream position for a batch of notification policies and one for notification visibility. It still checks access and delivery settings again before sending a push notification.

The hourly Web Push cleanup reads subscriptions and endpoint owners in bulk. It makes extra JetStream requests only for possible account deletions and mismatched records.

The server batches JetStream reads for `@here` mentions, Web Push subscriptions, and room invitations. The optional Prometheus exporter reads live presence in one pass and no longer reports a scrape error when the listing has already stopped.

Prometheus now reports the highest event sequence each projection has seen. Check `chatto_projection_last_source_check_timestamp_seconds` and `chatto_ready` for stream health. The projection scrape error now reports a timeout shared with the readiness check. Entry counts and memory estimates can be up to five minutes old. The administration view still requests current values.
