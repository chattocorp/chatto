---
type: performance
---

Chatto sends fewer requests to NATS when it validates sessions. A server process now confirms one time each minute that its copy of the account state is current for all users, and no longer one time for each active user. Open realtime connections now use the same confirmation, and no longer send a request to NATS for each connection each minute. The time for which a revoked session can stay valid on a process that is behind does not change for requests: at most 60 seconds. An open realtime connection on such a process can stay open for approximately two minutes; before, the limit was one minute. The new metric `chatto_auth_generation_replica_proofs_total` counts these confirmations.
