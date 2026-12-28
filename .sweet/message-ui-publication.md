---
type: feature
---

Chatto messages can now contain interactive forms, buttons and live results. Mention the example Poll Bot to set up a poll privately. Only **Create poll** sends your answers to the bot and publishes the poll. Voters can see results and change their vote.

API clients with `genui.publish` can attach shared or personal views to their own messages. Use the builders and message handles in `@chatto/client` to update views and receive actions over realtime. Include fallback text for older clients that can show UI-only messages as deleted.
