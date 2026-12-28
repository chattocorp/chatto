---
type: fix
---

Fixed event history reads that could return only a part of the history when NATS did not deliver all of it. Such a read now fails with an error.
