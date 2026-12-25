---
data:
  kind: gotcha
  tags:
    - rooms
    - frontend
    - svelte
id: 5rjfg
title: Keep room settings drafts across unrelated saves
---

A save in one room settings panel replaces the room object. A writable `$derived` that reads a field on that object directly can then lose an unsaved edit in a different panel. Derive the saved primitive first. Let the draft depend on that primitive and the permission to edit. See [RoomVisibilitySettingsPanel](../apps/frontend/src/routes/chat/%5BserverId%5D/manage/rooms/%5BroomId%5D/RoomVisibilitySettingsPanel.svelte). Verify with the [room management test](../apps/frontend/src/routes/chat/%5BserverId%5D/manage/rooms/%5BroomId%5D/room-management.page.svelte.spec.ts) that changes Default room, saves the name, and then saves the pending choice.
