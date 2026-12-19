---
type: fix
---

Fixed slow server restarts after account deletion. Chatto can now restore a projection snapshot taken before the account’s keys were destroyed without replaying the entire event log.
