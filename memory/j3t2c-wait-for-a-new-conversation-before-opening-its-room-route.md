---
data:
  kind: gotcha
  tags:
    - rooms
    - client
    - realtime
id: j3t2c
title: Wait for a new conversation before opening its room route
---

A successful CreateRoom command can return before the realtime update reaches the client. If the client opens the room immediately, [Room.svelte](../apps/frontend/src/routes/chat/%5BserverId%5D/%5BroomId%5D/Room.svelte) can redirect to Overview because the room is absent from the current view. Before navigation, wait for [ensureRoomAvailable](../packages/chatto-client/src/server/store.ts) and check that the server scope is still current. To test this case, delay the room refresh and check that navigation waits for it, as in [RoomList.svelte.spec.ts](../apps/frontend/src/lib/RoomList.svelte.spec.ts).
