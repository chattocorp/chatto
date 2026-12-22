---
type: fix
---

A notification that cannot be created no longer blocks the notifications after it. Chatto tries it three times, then continues it as a **Notification update** job, which operators can see on the Jobs page. Items that can never produce a valid notification are dropped. The system health page reports the notification worker as stalled if it can do neither for about five minutes.
