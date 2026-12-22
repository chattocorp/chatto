---
data:
  kind: gotcha
id: 01gs9
title: Check all three standalone landing routes for redirect loops
---

Without an origin server, `/` and `/login` normally open `/chat/servers`. Redirecting the Directory back to `/` would create a loop. Change these routes together. For a locked list, [standaloneLanding.ts](/apps/frontend/src/lib/navigation/standaloneLanding.ts) selects a registered server after the parent load. Use the room or Overview path directly. A single-label hostname such as `servers` would otherwise send the user back to the Directory. Test all three paths with and without a signed-in server as in [serverCatalogue.svelte.spec.ts](/apps/frontend/src/lib/serverCatalogue.svelte.spec.ts).
