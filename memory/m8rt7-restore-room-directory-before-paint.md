---
data:
  kind: gotcha
  tags:
    - frontend
    - scrolling
id: m8rt7
title: SvelteKit snapshots can restore the Rooms list after paint
---

In the bundled frontend, SvelteKit can paint a new pane before it restores the navigation snapshot. With Svelte async mode, even one `tick()` can yield a frame. Restoring a long list then can show the top first and leave rows with `content-visibility: auto` blank for another frame.

The [Rooms page](../apps/frontend/src/routes/chat/[serverId]/rooms/+page.svelte) reads the visit key from page state during render. The [directory](../apps/frontend/src/lib/RoomDirectory.svelte) sets the scroll position in a microtask once the rows and scroll container are ready. Keep the visit data in memory. To check the timing, sample the first animation frame with rows as in the [Back test](../apps/frontend/e2e/browse-rooms-direct-nav.test.ts). Also check a Chromium screencast for blank rows. The final scroll position alone does not detect the flash.
