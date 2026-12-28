---
data:
  kind: gotcha
  tags:
    - client
    - realtime
id: qb6dn
title: Keep the first DM profile read current during account changes
---

An account deactivation can change a user's revision before the first DM profile read finishes. The on-demand client then discards the old response. If the event updates only the deactivation flag, the participant has no profile until the next catch-up.

When an event invalidates a needed profile that is still loading, request a replacement at the event cursor. Count DM participants and loaded member IDs even if the cache has no profile yet. Keep account deletion separate because it must remove the profile.

See [the server store](../packages/chatto-client/src/server/store.ts) and [the DM hydration tests](../packages/chatto-client/src/server/store.spec.ts). Complete the replacement before the first response and check both the displayed name and the deactivation flag.
