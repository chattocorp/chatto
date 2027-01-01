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

The native Svelte checker can infer `any` for a destructured route parameter when the load function has no explicit type. This hides errors such as access to a missing property on `url`. Import `PageLoad` from `./$types` as in the [reset-password route](../apps/frontend/src/routes/reset-password/+page.ts). Run `mise x -- pnpm run check:frontend` and verify that an invalid URL property gives a diagnostic.
