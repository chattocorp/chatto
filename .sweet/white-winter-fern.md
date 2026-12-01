---
type: performance
---

Chatto now hands all cleanup and key-deletion work from EVT to the job queue through one durable NATS consumer, `chatto-effect-handoff-v1`, instead of seven. The seven replaced consumers stay unused in this release, so that a rollback continues where it stopped. A later release deletes them; each server then uses six fewer replicated consumers on the NATS cluster.
