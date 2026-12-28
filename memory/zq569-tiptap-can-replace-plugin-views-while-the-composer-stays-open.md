---
data:
  kind: gotcha
  tags:
    - composer
id: zq569
title: Tiptap can replace plugin views while the composer stays open
---

[TipTapEditor](../apps/frontend/src/lib/components/composer/TipTapEditor.svelte) registers its read-only filter after editor creation. ProseMirror then destroys and recreates plugin views. A permanent disposed flag in the plugin closure can discard all later async results. Check the editor view and the current plugin state before applying a result, as in [language detection](../apps/frontend/src/lib/components/composer/codeLanguageDetection.ts). Test a paste in the mounted [composer](../apps/frontend/src/lib/components/composer/TipTapEditor.svelte.spec.ts). A standalone editor test can miss the second registration.
