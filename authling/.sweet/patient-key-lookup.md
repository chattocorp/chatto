---
type: fix
---

Authling no longer stops when NATS does not answer for a short time while it reads the key of a new account or a changed email address. It logs a warning and tries again for up to one minute. If NATS still does not answer, Authling stops as before.
