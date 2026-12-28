---
data:
  kind: preference
  tags:
    - rooms
    - permissions
id: 9ctzn
title: Private rooms limit joining but stay visible to managers and permission editors
---

Do not report private room metadata in management reads as a leak. The team decided that private only means that people cannot join a room on their own. `room.manage` in a room group or on the server includes its private and archived rooms. [FDR-019](../docs/fdr/FDR-019-room-lifecycle.md), Decision 20, records the rule.

- The [layout responses](../cli/internal/connectapi/admin_room_layout.go) contain every room of the group. The exception is `GetRoomGroup`, which omits all items. `GetRoomGroupLayout` returns them with a management decision for each room. Do not add a filter for each room, also not for a room-level deny of `room.manage`. That deny stops management of the room, but group authority still permits its reorder or move.
- The [permission matrices](../cli/internal/core/permission_management.go) for roles and human users list private rooms. Only the bot matrix filters by room visibility.
- The room directory stays filtered by visibility. A new member-facing read must keep that filter.

To verify, trace `apiAdminRoomLayoutGroup` and the `canSeeRoom` argument of `buildMatrixScopesVisibleTo`. `TestAdminRoomLayoutServiceGetRoomGroupLayout` in the [admin service tests](../cli/internal/connectapi/admin_services_test.go) checks the layout for a manager who is not a member and has a deny on some rooms.
