---
data:
  kind: gotcha
  tags:
    - frontend
    - playwright
id: w3h6m
title: Wait for lazy menu content before a one-time read in browser tests
---

A visible message menu does not mean that its actions are there. [MessageActionOverlays.svelte](../apps/frontend/src/routes/chat/%5BserverId%5D/%5BroomId%5D/messages/MessageActionOverlays.svelte) opens the menu shell first and loads the content later. Playwright `count()` and `isVisible()` do not retry, and `not.toBeVisible()` passes while the content still loads. Wait for an action that every message has before such a read, as `openContextMenu` does in [MessageComponent.ts](../apps/frontend/e2e/pages/MessageComponent.ts). A test that fails only with retries off can show this. In the trace, compare the time of the visibility check with the time of the `queryCount` call.
