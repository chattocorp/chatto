---
type: feature
---

The exporter now reports `chatto_accounts`, the accounts that count toward the user limit, with a `kind` label (`human` or `bot`) and an `active` label (`true` or `false`). An account is active when it signed in, changed something, or (for a bot) used an API key or incoming webhook in the last 30 days. An account that only reads is not active.
