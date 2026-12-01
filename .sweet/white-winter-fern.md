---
type: performance
---

Chatto now hands all cleanup and key-deletion work from EVT to the job queue through one durable NATS consumer, `chatto-effect-handoff-v1`, instead of seven. Each server now uses six fewer replicated consumers on the NATS cluster. The server deletes the seven replaced consumers when no replica of an earlier version uses them any more. If you roll back to an earlier version, that version creates them again and repeats past cleanup work. The work is safe to repeat, but it can take some time on a large server.
