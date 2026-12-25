---
type: feature
---

Apps that use `@chatto/client` can use the experimental `createOnDemandClient()` to load the room list, active calls, runtime settings, custom emojis and notifications on demand. Call `retain()` on a resource and call the returned function to release it. The on-demand client skips the initial realtime snapshot and resumes from a cursor when possible. The bundled web app now uses this client and retains all five resources. Apps that use `createClient()` keep their automatic updates.
