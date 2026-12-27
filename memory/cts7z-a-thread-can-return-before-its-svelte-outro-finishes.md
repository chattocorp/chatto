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

Back can reverse the thread transition without destroying the pane. Attachment cleanup cannot clear an offscreen position or release swipe ownership in time. Svelte sets the pane inert during its outro and clears that state on reversal. Use the pane’s own inert state for dismissal and remove drag styles on release. To reproduce, pause the outgoing animation and use Back or swipe again as in [mobile navigation](../apps/frontend/e2e/mobile-nav.test.ts).
