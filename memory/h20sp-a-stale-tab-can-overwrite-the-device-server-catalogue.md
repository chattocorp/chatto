---
data:
  kind: gotcha
id: h20sp
title: A stale tab can overwrite the device server catalogue
---

Each tab writes its whole list to `chatto:instances` in [registry.ts](/packages/chatto-client/src/server/registry.ts) and [sessionPersistence.ts](/packages/chatto-client/src/server/sessionPersistence.ts). Open two tabs, add a different server in each and reload the first tab. Its addition can be missing. Reconcile preconfigured servers with the actual registrations on each load. A separate record of past additions can prevent recovery. Store only explicit removal choices.
