---
type: breaking
---

Manage personal and bot keys through `ApiKeyService`. It replaces the bot key creation and revocation methods on `BotService`. Bot creation still issues the first key. Existing keys stay valid.
