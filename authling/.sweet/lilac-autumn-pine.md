---
type: fix
---

Authling sends fewer requests to JetStream while idle. Each projector can wait up to two minutes on one request. JetStream still delivers new events as they arrive.
