---
type: feature
---

The exporter now reports two account gauges, each with a `kind` label of `human` or `bot`. `chatto_accounts` counts the accounts that count toward the user limit. `chatto_active_accounts` counts those that signed in, changed something, or (for bots) used an API key or incoming webhook in the last 30 days. An account that only reads is not counted.
