---
data:
  kind: gotcha
  tags:
    - frontend
    - svelte
    - whatto
id: 4ys3t
title: Check Whatto after native frontend checks in the same install
---

The [frontend check](../apps/frontend/package.json) runs svelte-check 4.8.2 in native mode. It removes the ambient Svelte component declaration from the installed Svelte types that [Whatto](../apps/whatto-chatto/package.json) also reads. After this change, svelte-check 4.7.7 reports that the types file is not a module. Version 4.8.2 handles the file in TypeScript 6 mode.

When changing either checker, run `mise x -- pnpm turbo run check --filter=chatto-frontend --force` and then `mise x -- pnpm turbo run check --filter=whatto-chatto --force` in the same install.
