---
data:
  kind: gotcha
  tags:
    - frontend
    - vitest
id: v8d7a
title: Run Vitest directly in a copy with linked node_modules
---

In a temporary copy of the Chatto frontend that symlinks `node_modules` to the real checkout, run `./node_modules/.bin/vitest --run <spec>` from `apps/frontend/`. Never use `pnpm exec` in that copy. It can start an install that follows the symlinks and rewrites dependency links in the real checkout, even when Git shows a clean tree.

If this happens, run `pnpm install --frozen-lockfile --offline` at the root of the real checkout to restore the links from the local cache. Repeat any [frontend tests](../apps/frontend/TESTING.md) that ran during the install.
