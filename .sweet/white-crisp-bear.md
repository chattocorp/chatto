---
type: feature
---

The exporter now reports `chatto_accounts`, the number of accounts with a `kind` label (`human` or `bot`). It counts people with a verified email address or a linked external identity, and all bots. Deleted and deactivated accounts do not count, and deactivation or reactivation changes the value at the next scrape.
