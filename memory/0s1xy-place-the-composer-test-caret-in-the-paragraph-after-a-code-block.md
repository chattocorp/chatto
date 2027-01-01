---
data:
  kind: gotcha
  tags:
    - testing
    - composer
id: 0s1xy
title: Place the composer test caret in the paragraph after a code block
---

When a visual draft ends in a code block, [TrailingParagraphAfterCodeBlock](../apps/frontend/src/lib/components/composer/extensions.ts) adds an empty paragraph. To type after the block in a Chromium test, wait for that paragraph, focus the editor and collapse the selection at offset zero in the paragraph. Collapsing a range at the editor boundary leaves the insertion point ambiguous.

In the [indented code draft test](../apps/frontend/src/lib/components/composer/MessageComposer.svelte.spec.ts), placing the caret at the end of the code element reproduces the failure. The saved Markdown has the inserted character before the closing fence. Placing the caret in the paragraph puts the character after the fence.
