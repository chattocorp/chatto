---
type: fix
---

When a JetStream request times out during projector startup, `Err`, `WaitForStartup` and pending sequence waits now report the failure. Previously, waiters could block indefinitely.
