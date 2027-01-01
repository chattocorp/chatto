---
data:
  kind: gotcha
  tags:
    - frontend
    - svelte
    - typescript
id: hc1dg
title: Type SvelteKit route loads explicitly for tsrs
---

With tsrs, strict mode reports an implicit `any` for `url` in an untyped route load. Import `PageLoad` from `./$types` as in the [reset-password route](../apps/frontend/src/routes/reset-password/+page.ts). Then `mise x -- pnpm run check:frontend` can report invalid URL properties.

The native checker can miss invalid route options such as `export const ssr = 'nope'`. To check the implicit SvelteKit types with TypeScript 6, run `mise x -- pnpm --dir apps/frontend exec svelte-check --tsconfig ./tsconfig.json` after SvelteKit sync.
