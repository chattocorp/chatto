---
data:
  kind: gotcha
  tags:
    - rooms
    - projections
    - snapshots
id: bp8ny
title: Room IDs and sidebar entries can have different orders after a repeated room addition
---

In the [room group projection](../cli/internal/core/room_group_projection.go), apply a group creation and three RoomAddedToGroup events for A, B and A in the same group. Read the group. Its room IDs are A, B. The room entries are B, A because addEntry moves an existing entry to the end. Adding only A twice does not show the difference.

Compare both lists before and after a [layout snapshot](../cli/internal/core/room_group_layout_projection_snapshot.go) restore. Deriving one from the other would change the result of replay for this history.
