---
type: fix
---

Fixed Authling stopping when NATS did not answer during the regular signing-key check. Authling now logs a warning, keeps running, and tries again after one minute.
