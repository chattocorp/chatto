---
data:
  kind: gotcha
  tags:
    - client
    - realtime
id: nfy1v
title: A failed shared read can cause a second realtime resume
---

When an event read fails during a disconnect, the replacement socket can receive RESUMED, close with code 4000 and retry from the earlier cursor. Check for a resource refresh failure before the close. A proxy can lose the close frame, so check the call to WebSocket.close as well. The replacement owns failures from shared reads. Discarding all failures from the previous transport could advance the cursor before a thread update is repaired. The first live reconnect can retry reconciliation immediately once. Keep the attempt count so repeated failures still back off. See [the shared read replay tests](../packages/chatto-client/src/server/store.spec.ts) and [transport tests](../packages/chatto-client/src/server/realtimeTransport.spec.ts).
