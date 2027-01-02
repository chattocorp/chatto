---
data:
  kind: gotcha
  tags:
    - frontend
    - e2e
id: 79x5f
title: Wait for the desktop DM profile before checking header actions
---

In a new desktop session, the DM composer can appear before the default profile sidebar. When the sidebar opens, the room header can shrink below 48 rem. An action that was visible can then move behind the Actions button. The Playwright error snapshot shows the profile and a collapsed Actions button.

Wait for the profile before calling [roomHeaderAction](../apps/frontend/e2e/pages/RoomPage.ts) in this layout. To check the timing, repeat the [DM call tab test](../apps/frontend/e2e/voice-call.spec.ts) with retries disabled.
