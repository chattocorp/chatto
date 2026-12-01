---
type: performance
---

Chatto now hands all cleanup and key-deletion work to the job queue through one durable NATS consumer, `chatto-effect-handoff-v1`, instead of seven. Each server uses six fewer replicated consumers on the NATS cluster.
