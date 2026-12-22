---
type: performance
---

Chatto now processes all notification work through one durable NATS consumer, `chatto-notification-materializer-v3`, instead of five. Each server uses four fewer replicated consumers on the NATS cluster. The worker diagnostics show one notification materializer entry in place of five.
