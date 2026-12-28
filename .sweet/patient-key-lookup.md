---
type: fix
---

A server no longer stops when the key store does not answer for a short time after a user registers or changes a login name or email address. It logs a warning and tries again for up to one minute. During that time it does not show new changes, such as new messages. If the key store still does not answer, the server stops as before.
