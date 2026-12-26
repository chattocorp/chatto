---
type: feature
---

`RoomService.JoinRoomGroup` now skips rooms that the caller cannot list and rooms with a pending invitation. `JoinRoom` still joins a room by its ID when `room.join` allows it.

For integrations, use `RoomService.AddMember` to add people to a conversation. `CreateRoomInvitation` only works for rooms in a group. Read `added_by_user_id` on timeline joins to show who added a person.

If you regenerate API clients, use `RoomTimelineUserJoinedEvent` for `user_joined_room` and `RoomTimelineUserLeftEvent` for `user_left_room`. These fields previously used `RoomTimelineRoomEvent`. The binary wire format remains compatible with existing clients and servers.
