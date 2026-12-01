---
type: performance
---

The seven cleanup and key-deletion job types now share one durable NATS consumer and one worker pool. Each server uses six fewer replicated consumers on the NATS cluster. `CHATTO_CORE_JOB_CONCURRENCY` now limits these job types together, not each type alone.
