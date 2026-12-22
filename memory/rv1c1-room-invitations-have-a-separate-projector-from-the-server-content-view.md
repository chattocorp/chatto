---
data:
  kind: knowledge
id: rv1c1
title: Room invitations have a separate projector from the server content view
---

A server content view cursor does not guarantee that pending room invitations are current. [Projection wiring](../cli/internal/core/projection_wiring.go) registers room invitations separately. For a directory read that uses invitations, wait for the invitation projector once before reading the rooms. Keep that wait outside [ReadServerContentView](../cli/internal/core/server_content_view.go), which permits only bounded in-memory work. To verify the order, trace `ListRoomGroups` through `visibleChannelLookup` to `canSeeRoom` in the [room directory](../cli/internal/core/room_directory_read_model.go).
