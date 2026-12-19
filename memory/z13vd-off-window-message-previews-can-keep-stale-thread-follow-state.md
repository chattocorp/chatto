---
data:
  kind: gotcha
  tags:
    - threads
    - client
id: z13vd
title: Off-window message previews can keep stale thread follow state
---

[MessagesStore.getEventById](/packages/chatto-client/src/room/messages/MessagesStore.ts) also searches cached previews. A preview can keep an old follow flag because setThreadRootFollowState updates only timeline events. Use [loadedThreadFollowState](/packages/chatto-client/src/server/store.ts) for the canonical room window. If it returns null, check current follow state before counting a thread notification. To reproduce, load a root with ensureEvent, send a threadViewerStateChanged event, and compare the preview and the canonical lookup as in [the server store tests](/packages/chatto-client/src/server/store.spec.ts).
