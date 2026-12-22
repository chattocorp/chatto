---
type: fix
---

The system health page now reports the notification worker as stalled when one item keeps failing for about five minutes, because all later notifications wait for it. Items that can never produce a valid notification no longer block the ones after them.
