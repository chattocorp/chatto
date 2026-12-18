---
data:
  kind: gotcha
  tags:
    - frontend
    - svelte
    - rooms
id: vyace
title: Keep a sidebar store retained across unrelated room updates
---

[RoomSidebarPane](../apps/frontend/src/routes/chat/%5BserverId%5D/%5BroomId%5D/sidebar/RoomSidebarPane.svelte) spreads a props object that can change on each message. An attachment that reads a store directly from these props can release and retain the same store again. The last release clears pending invitees, so the next retain sends another `ListPendingInvitees` request. Derive the store by identity before the attachment reads it, as in [RoomSidebar](../apps/frontend/src/routes/chat/%5BserverId%5D/%5BroomId%5D/sidebar/RoomSidebar.svelte). The [warm room post test](../apps/frontend/e2e/message-request-count.test.ts) checks the request count through the real pane. A client store test alone cannot detect this extra read.
