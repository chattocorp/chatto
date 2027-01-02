---
type: performance
---

Idle servers send fewer requests to JetStream. On each replica, projections share one periodic check per unchanged event stream. Idle projectors renew their requests for new events every two minutes. JetStream still delivers events as they arrive.

The bundled search index and realtime connections also send fewer requests when streams are quiet. Each connection checks current stream metadata before reusing a result. When a stream changes, the server reads its metadata in addition to checking the event filters.

When the app checks an inactive server, it requests `catch_up_only`. The server skips the live event queue and closes the WebSocket after `caught_up`. Older servers continue to work. Integrations can use the same option with realtime protocol 4.

The server makes fewer JetStream requests when the app connects for live updates, refreshes presence, or reads the signed-in user’s profile and account settings.

Notification reads and standalone asset workers also make fewer requests when their streams are quiet. When a stream changes, they make one extra metadata request before checking the event filters.

Prometheus now reports the highest event sequence each projection has seen. Check `chatto_projection_last_source_check_timestamp_seconds` and `chatto_ready` for stream health. The projection scrape error now reports a timeout shared with the readiness check. Entry counts and memory estimates can be up to five minutes old. The administration view still requests current values.
