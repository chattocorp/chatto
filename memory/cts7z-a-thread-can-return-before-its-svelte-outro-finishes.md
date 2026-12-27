---
data:
  kind: gotcha
  tags:
    - frontend
    - svelte
    - gestures
id: cts7z
title: A thread can return before its Svelte outro finishes
---

Back can reverse the thread transition without destroying the pane. Attachment cleanup cannot clear an offscreen position or release swipe ownership in time. Hold the exit position until navigation settles. Svelte sets the pane inert only when the route changes and clears that state on reversal. Let that state control the exit position after navigation. To reproduce, pause the outgoing animation and use Back or swipe again as in [mobile navigation](../apps/frontend/e2e/mobile-nav.test.ts).
