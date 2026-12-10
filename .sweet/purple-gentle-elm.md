---
type: feature
---

API: a channel room can now be outside every room group. `RoomService.CreateRoom` creates such a room when `group_id` is empty; the caller needs `room.create` at server scope. The new `RoomLayoutService.RemoveRoomFromGroup` takes a room out of its group; the caller needs `room.manage` in the group and at server scope. Without a group, permissions and notification settings come from the server. The server no longer moves rooms without a group into the first group at startup. If you roll back to an earlier version, that version moves such rooms into the first group when it starts.
