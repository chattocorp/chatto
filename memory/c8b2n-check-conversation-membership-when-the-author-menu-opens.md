---
data:
  kind: gotcha
  tags:
    - rooms
    - frontend
    - membership
id: c8b2n
title: Check conversation membership when the author menu opens
---

On a narrow screen, a user can open a message author's menu before the member list loads. A missing entry in `mentionMembers` can mean that the client has yet to request the member list. The message itself can also outlive its author's membership. When a participant opens the menu for an unknown author, request the directory with [loadRoomMembers](../packages/chatto-client/src/server/store.ts) and let the menu react to current membership, as in [EventList.svelte](../apps/frontend/src/routes/chat/%5BserverId%5D/%5BroomId%5D/timeline/EventList.svelte). To verify this, reload a conversation at phone width, open the author's menu before the member list, then try the same message after the author leaves.
