---
type: feature
---

Apps that use `@chatto/client` can use the experimental `createOnDemandClient()` to load notifications only when needed. Call `server.notifications.retain()` to keep the list and counts current. Call the returned function to release them. Existing apps continue to load notifications automatically.
