---
data:
  kind: gotcha
  tags:
    - frontend
    - composer
    - testing
id: w4c9p
title: Keep the chosen mention when search returns the same members
---

When a search returns only members that the composer has already loaded, [the composer state](../apps/frontend/src/lib/components/composer/messageComposerState.svelte.ts) still builds a new candidate array. The earlier popup reset its index on each new array. If the response arrived between two ArrowDown presses, the second press selected the same member again. Tab then inserted the wrong handle.

[AutocompletePopup](../apps/frontend/src/lib/components/composer/AutocompletePopup.svelte) keeps the chosen key while the query stays the same. To test this, resolve a pending search with the loaded members after the first arrow. Send the next arrow and Tab or Enter together and check the inserted text, as in the [composer spec](../apps/frontend/src/lib/components/composer/MessageComposer.svelte.spec.ts). A check of the highlight alone can miss a reset between keys.
