---
data:
  kind: gotcha
  tags:
    - client
    - realtime
id: v35zc
title: A stale room read still has destination and directory waiters
---

A permission change can supersede an in-flight room read in [ServerStateStore](../packages/chatto-client/src/server/store.ts). Returning false makes `ensureRoomAvailable` reject a valid destination. A separate permission read does not finish the initial directory load or hydrate participant profiles. Retry through the same resource queue at the new cursor. Only restore access for rooms included in each response. A partial response for another room can otherwise clear a timeline's restore flag before its replacement starts. See the [destination and partial read regression tests](../packages/chatto-client/src/server/store.spec.ts).
