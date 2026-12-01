---
type: performance
---

Chatto now hands all cleanup, key-deletion, and media processing work to the job queue through one durable NATS consumer, `chatto-effect-handoff-v2`, instead of eight. Each server uses seven fewer replicated consumers on the NATS cluster.
