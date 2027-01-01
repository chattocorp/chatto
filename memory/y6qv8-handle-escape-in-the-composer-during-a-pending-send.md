---
data:
  kind: gotcha
  tags:
    - frontend
    - composer
id: y6qv8
title: Handle Escape in the composer during a pending send
---

Returning false from the TipTap key handler leaves Escape to ProseMirror. It prevents the default action, so the room window handler ignores the key. During a send, the [composer](../apps/frontend/src/lib/components/composer/messageComposerState.svelte.ts) must call the thread close callback directly without cancelling the pending edit or reply.

A reply can be visible before the send response arrives. Hold that response and press Escape with the editor focused. Check the callback before releasing the response, as in the [composer tests](../apps/frontend/src/lib/components/composer/MessageComposer.svelte.spec.ts).
