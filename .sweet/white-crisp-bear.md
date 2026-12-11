---
type: feature
---

The exporter now reports `chatto_accounts`, the number of accounts that are not deleted, with a `kind` label (`human` or `bot`) and a `status` label. `enabled` accounts are not deactivated and, for people, have a verified email address or a linked external identity. `deactivated` accounts are deactivated. `unverified` accounts are people without either that are not deactivated; bots are never unverified. All five series are always present, and verification, deactivation, reactivation and deletion change the value at the next scrape.

`chatto_users_total{email_status}` is deprecated and will be removed in the next release. Use `chatto_accounts` instead.
