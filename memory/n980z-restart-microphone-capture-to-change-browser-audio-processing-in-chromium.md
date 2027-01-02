---
data:
  kind: gotcha
  tags:
    - calls
    - livekit
id: n980z
title: Restart microphone capture to change browser audio processing in Chromium
---

In Chrome 159, LiveKit LocalAudioTrack.applyConstraints resolved but getSettings still reported the previous echo cancellation, automatic gain control and noise suppression values. Use restartTrack with the device ID and capture options as in [CallMicrophone](../apps/frontend/src/lib/state/servers/callMicrophone.svelte.ts). LiveKit stops the original track first, so restore capture if the request fails. Verify both directions with a Chromium fake microphone and read mediaStreamTrack.getSettings() before and after each change. Check that a muted track stays muted.
