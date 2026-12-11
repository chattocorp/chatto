---
type: feature
---

The exporter now reports `chatto_accounts`, the accounts that count toward the user limit, with a `kind` label (`human` or `bot`) and an `active` label (`true` or `false`). An account is active when, in the last 30 days, it used a session (also only to read), signed in, changed something, or (for a bot) used an API key or incoming webhook. To record session use, the browser now renews an in-use session once a day instead of near the end of its lifetime.
