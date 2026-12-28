---
type: feature
---

API clients with the new `genui.publish` permission can attach shared and personal views to their own messages. Authors can receive button clicks through their existing realtime connection. Chatto frames each view inside its message in rooms and threads. Message text is optional. Include it for older clients that can show UI-only messages as deleted.

`@chatto/client` includes typed GenUI builders and message handles. Integrations can handle clicks with `server.run`, and viewers can subscribe to their current view and submit actions.

The Poll Bot example in `examples/poll-bot` shows how to publish a poll, keep results private until each person votes and let people change their vote.

GenUI forms support single-line and multiline text. Mention Poll Bot by itself to configure a poll privately. Only **Create poll** sends your answers to the bot and publishes the poll.

Poll Bot groups numbered options under one label. The form names the recipient before you submit. Integrations can use sections, field groups and action bars in their own views.

Integrations can show status badges, key-value lists and task progress. Meters show both the current value and total. Forms support radio buttons, dropdowns and checkboxes. Selections stay local until you submit the form.
