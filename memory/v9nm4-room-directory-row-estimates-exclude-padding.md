---
data:
  kind: gotcha
  tags:
    - frontend
    - scrolling
id: v9nm4
title: Room directory row estimates exclude padding
---

In the [room directory](../apps/frontend/src/lib/RoomDirectory.svelte), Chromium can change the scroll position after Back even when it first accepts the saved value. A row with `content-visibility: auto` has no remembered size on a new mount. Its `contain-intrinsic-block-size` estimates only the content. A 60 px estimate with 16 px of padding reserves 76 px. When the rows render at 60 px, scroll anchoring can move the focused room out of view.

Keep the estimates in [RoomDirectoryRow](../apps/frontend/src/lib/RoomDirectoryRow.svelte) aligned with the content height of each row layout. The [browser spec](../apps/frontend/src/lib/RoomDirectory.svelte.spec.ts) compares placeholders with rendered rows. To diagnose a mismatch, compare the requested position, `scrollTop`, `scrollHeight - clientHeight` and row heights immediately after the assignment and again after rendering.
