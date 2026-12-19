---
type: upgrade
---

Stop all old replicas before you [start the new version](/guides/operations/server-operations/#upgrade-practice). Earlier versions can keep a removed user in a room and apply ordinary room permissions to private rooms and conversations. They also do not give room creators their room permissions, and they let a person without `server.manage` make a room universal. After a removal or the creation of a private room, use the backup from before the upgrade if you must return to an earlier version.

To make a room universal, a person now needs `server.manage` in addition to `room.manage` for the room. Room and room-group managers without `server.manage` can no longer turn universal on. They can still turn it off.
