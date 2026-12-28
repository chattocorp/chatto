---
data:
  kind: gotcha
  tags:
    - frontend
    - accessibility
id: p7t4m
title: Check menu focus after the browser paints a disabled button
---

In Chromium, a focused button can still have focus just after it gets the native `disabled` attribute, even in the next animation frame callback. After layout, focus moves to the page body. An immediate assertion after a Svelte rerender can miss this.

For a [MenuItem](../apps/frontend/src/lib/ui/MenuItem.svelte) that can become unavailable while the user has focus on it, `ariaDisabled` keeps focus, skips the item in tab order and blocks activation. Test a live update and check focus after a layout read, as in [the reaction tests](../apps/frontend/e2e/reactions.test.ts).
