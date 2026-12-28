---
data:
  kind: gotcha
  tags:
    - frontend
    - focus
id: q7f2n
title: Fade the new pane after a modal closes
---

In Chromium, a navigation fade on the shared chat wrapper can leave the destination inaccessible after a modal closes. In the quick switcher, the Rooms search input was the hit target before `Element.animate()`. Immediately after that call, `document.elementFromPoint()` at the same coordinates returned an ancestor outside the wrapper, and `focus()` on the input had no effect.

[fadePageContent](../apps/frontend/src/lib/dom/pageFade.ts) selects the innermost `data-navigation-content`. Put that attribute on the new pane if it needs focus after the modal closes. To check the [quick switcher handoff](../apps/frontend/e2e/quick-switcher.test.ts), open **Show all results in Rooms** from another page with animations enabled. Check both keyboard focus and pointer input under CPU throttling.
