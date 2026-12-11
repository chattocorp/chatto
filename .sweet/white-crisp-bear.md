---
type: feature
---

The exporter now reports `chatto_accounts`, the accounts that count toward the user limit, with a `kind` label (`human` or `bot`) and an `active` label (`true` or `false`). An account is active when it used Chatto on one of the last 30 UTC days: a signed-in browser or app made a request, also only to read, or a bot used an API key or incoming webhook. OAuth credentials with a limited resource or scopes, such as MCP integrations, do not count. Chatto records the latest day of use of each account in the `RUNTIME_STATE` key `last_seen.{userId}`. After the upgrade, all accounts start as inactive and move to active at their first use; there is no backfill.
