---
type: feature
---

Apps that use `@chatto/client` can set `notifications: 'on-demand'` when they create a client. Call `server.notifications.retain()` to keep the list and counts current. Call the returned function to release them. Existing apps continue to load notifications automatically.
