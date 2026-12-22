---
type: fix
---

Deleting a message, adding or removing a reaction, and opening the notification list no longer wait for background notification work. Before, they could be slow or time out while that work was delayed or stuck.
