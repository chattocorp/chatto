---
data:
  kind: gotcha
  tags:
    - timeline
    - frontend
id: jfxz2
title: A missing message jump can leave the timeline in history
---
Jump to an older message, then try to jump to a message that cannot load. The second jump clears the scroll target but keeps the older window. Use [MessagesStore.isCurrent](../packages/chatto-client/src/room/messages/MessagesStore.ts) to decide if scrolling to the last row can reach the present. The same check covers a historical read that has started but has not replaced the window yet. See the missing target and pending read cases in [EventList tests](../apps/frontend/src/routes/chat/%5BserverId%5D/%5BroomId%5D/timeline/EventList.svelte.spec.ts).