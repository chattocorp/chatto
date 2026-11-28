---
type: fix
---

Realtime resume no longer sends room invitation events to room members who are not the sender or the recipient of the invitation. Before this fix, a member who reconnected within the resume window could learn who sent, accepted, or declined an invitation to that room.
