---
type: feature
---

API clients with the new `genui.publish` permission can attach shared and personal views to their own messages. Authors can receive button clicks through their existing realtime connection. Chatto displays the controls inline in rooms and threads. Message text is optional. Include it for older clients that can show UI-only messages as deleted.

`@chatto/client` includes typed GenUI builders and message handles. Integrations can handle clicks with `server.run`, and viewers can subscribe to their current view and submit actions.
