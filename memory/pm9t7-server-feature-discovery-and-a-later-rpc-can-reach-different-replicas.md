---
data:
  kind: gotcha
id: pm9t7
title: Server feature discovery and a later RPC can reach different replicas
---

During a rolling upgrade, a new replica can advertise an RPC that an older replica cannot serve. Use the live feature catalog in [ServerInfoState](../packages/chatto-client/src/server/state.ts) for optional menu actions. Keep the error path for a rejected RPC. For server reads, leave unread state intact on failure and never retry as a series of room reads. See [FDR-012](../docs/fdr/FDR-012-notifications.md) and [the navigation tests](../apps/frontend/src/lib/navigation/readActions.spec.ts).
