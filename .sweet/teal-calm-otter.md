---
type: performance
---

Chatto sends fewer requests to NATS when it validates sessions. A server process now confirms one time each minute that its copy of the account state is current for all users, and no longer one time for each active user. The time for which a revoked session can stay valid on a process that is behind does not change: at most 60 seconds. The new metric `chatto_auth_generation_replica_proofs_total` counts these confirmations.
