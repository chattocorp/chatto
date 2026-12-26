---
type: feature
---

Apps that use `@chatto/client` can use the experimental `createOnDemandClient()` to load the room list, active calls, runtime settings, custom emojis and notifications on demand. Call `retain()` on a resource and call the returned function to release it. The on-demand client skips the initial realtime snapshot and resumes from a cursor when possible. The bundled web app now uses this client and retains all five resources. Apps that use `createClient()` keep their automatic updates.

When the web app reconnects and resumes the event stream, it refreshes presence without downloading known profiles again. On older servers it still reads presence from profiles. On a quiet resume the app also reuses the message of the day and an empty call list when room access and voice settings permit it.

If a required read fails while the client reconnects, it now retries once immediately. This can save about five seconds when a disconnection interrupts a read.
