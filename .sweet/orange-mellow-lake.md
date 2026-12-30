---
type: fix
---

After a NATS reconnect, a server replica can finish rebuilding its indexes even when the work takes more than five seconds.
