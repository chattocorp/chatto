---
data:
  kind: gotcha
  tags:
    - frontend
    - svelte
    - navigation
id: 2t18d
title: Handle unmatched Chatto links with SvelteKit 3
---

In SvelteKit 3, `goto` rejects a URL that has no matching app route. A path from another Chatto version or a backend sign-in path can still be valid. [Authentication returns](../apps/frontend/src/lib/auth/returnNavigation.ts) check the route before navigation. [Rendered links](../apps/frontend/src/lib/navigation/renderedLink.ts) check after a rejection, so a cancelled navigation cannot bypass a guard. Verify both cases with `mise test-frontend-focused -- renderedLink.spec.ts returnNavigation.spec.ts`.
