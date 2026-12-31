---
type: performance
---

Idle servers send fewer requests to JetStream. On each replica, projections share one periodic check per unchanged event stream. Idle projectors renew their requests for new events every two minutes. JetStream still delivers events as they arrive.

Prometheus now reports the highest event sequence each projection has seen. Check `chatto_projection_last_source_check_timestamp_seconds` and `chatto_ready` for stream health. The projection scrape error now reports a timeout shared with the readiness check. Entry counts and memory estimates can be up to five minutes old. The administration view still requests current values.
