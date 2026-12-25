---
data:
  kind: gotcha
  tags:
    - frontend
    - composer
    - playwright
id: x5k8v
title: Wait for composer focus before sending edit keys
---

After the message menu opens an edit, the edit indicator can appear before the [composer](../apps/frontend/src/lib/components/composer/messageComposerState.svelte.ts) gets focus. Playwright sends each `page.keyboard` key to the element that has focus at that instant. An insert can go to the page body and the next Backspace can delete part of the original message.

Wait for `expect(roomPage.composer).toBeFocused()` before sending keys. For an edit that inserts and removes a character, also check the inserted text before Backspace, as in the [multiline edit test](../apps/frontend/e2e/message-editing.test.ts). To confirm a focus race, compare the targets of `keydown` and `focusin` events in a local test with synthetic text.
