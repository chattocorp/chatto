---
data:
  kind: gotcha
  tags:
    - frontend
    - video
id: rzv7g
title: Vidstack can reset the muted property when an HLS loop starts
---

When an HLS preview must start muted, set the muted attribute on the Vidstack player as in [attachHLSLoop](../apps/frontend/src/lib/components/chat/VideoPlayer.svelte). Setting the muted property alone queues a volume change. The provider can overwrite it with its initial setting when the media becomes ready. In a browser test, check the inner video element after canplay, as in the [HLS-only tests](../apps/frontend/src/lib/components/chat/VideoPlayer.svelte.spec.ts).
