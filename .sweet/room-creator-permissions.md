---
type: feature
---

When you create a public or private room in a room group, you can manage it and invite people to it. Chatto gives you these permissions for your new room only. Administrators can remove them. Conversations and rooms that existed before the upgrade do not get them. To let members create and manage their own rooms, allow `room.create` in a room group.

To turn universal on or off, you now need permission to manage the server as well as the room. Change it in the room settings after you create the room. The `RoomService.CreateRoom` and `UpdateRoom` APIs apply the same rule.
