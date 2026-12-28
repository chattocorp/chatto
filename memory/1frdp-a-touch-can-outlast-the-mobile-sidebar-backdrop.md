---
data:
  kind: gotcha
  tags:
    - frontend
    - sidebar
id: 1frdp
title: A touch can outlast the mobile sidebar backdrop
---

In Chromium, a touch that starts on the closing sidebar backdrop can generate a click on the room if the backdrop disappears before touchend. The room receives no pointerdown. Keeping the backdrop in hit testing during the fade covers only part of the gesture.

To check this case, start a touch on the backdrop, finish the CSS transitions, then release the touch. Check both the click and the next tap on the room, as in [MobileSidebarChrome.svelte.spec.ts](../apps/frontend/src/lib/components/MobileSidebarChrome.svelte.spec.ts).
