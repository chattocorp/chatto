---
data:
  kind: gotcha
  tags:
    - rooms
    - frontend
    - svelte
id: 37hk8
title: Resolve conversation titles before a menu click
---

A named room can hide a bug in a menu action. For an unnamed conversation, `roomListName` calls [getLiveDisplayName](../apps/frontend/src/lib/state/userProfiles.svelte.ts), which reads Svelte context. Calling it from a click handler can throw `lifecycle_outside_component` before the dialog opens. Compute the title in the template and pass it to the handler, as in [RoomList.svelte](../apps/frontend/src/lib/RoomList.svelte). The sidebar component tests mock profile lookups. Use the [conversation browser test](../apps/frontend/e2e/room-invitations.test.ts) to check the real context and the confirmation dialog.
