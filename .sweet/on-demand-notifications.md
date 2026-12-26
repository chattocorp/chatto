---
type: feature
---

Apps that use `@chatto/client` can use the experimental `createOnDemandClient()` to load the room list, active calls, runtime settings, custom emojis and notifications on demand. Call `retain()` on a resource and call the returned function to release it. The on-demand client skips the initial realtime snapshot and resumes from a cursor when possible. The bundled web app now uses this client and retains all five resources. Apps that use `createClient()` keep their automatic updates.

When the web app reconnects and resumes the event stream, it refreshes presence without downloading known profiles again. On older servers it still reads presence from profiles. On a quiet resume the app also reuses the message of the day and an empty call list when room access and voice settings permit it.

On a quiet reconnect, the web app and other on-demand clients can skip six requests when the server confirms that the cached data is current. They continue to refresh presence separately. Clients connected to 0.6.x servers keep their existing reconnect behavior.
