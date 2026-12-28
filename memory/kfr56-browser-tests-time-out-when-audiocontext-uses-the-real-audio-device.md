---
data:
  kind: gotcha
  tags:
    - frontend
    - testing
    - audio
id: kfr56
title: Browser tests time out when AudioContext uses the real audio device
---

The call audio specs, such as [callAudioLevels](../apps/frontend/src/lib/audio/callAudioLevels.svelte.spec.ts), open real `AudioContext` objects. By default, Chromium connects them to the audio device of the machine. Under load, a device can take seconds to start or close. In one local measurement with 64 contexts, the slowest took 3 seconds and 8 did not start in time. The tests then failed with a 15-second timeout, although each file passed alone.

The [Vitest configuration](../apps/frontend/vite.config.ts) starts Chromium with `--disable-audio-output`. Chromium then simulates the output. The audio graph still processes samples, and media elements still play. With this option, all 64 contexts started in 35 ms or less.

Keep the option when you change the browser launch settings. If audio specs time out again, check that the option reaches Chromium before you change timeouts or add retries.
