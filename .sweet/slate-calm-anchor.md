---
type: fix
---

If Chatto cannot create a notification after three attempts, it moves the work to a **Notification update** job so later notifications can proceed. Operators can see the job on the Jobs page. If the worker cannot create the notification or queue the job for about five minutes, the system health page reports the worker as stalled.
