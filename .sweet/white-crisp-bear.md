---
type: polish
---

The exporter now reports account counts by kind and status in `chatto_accounts`. Use `chatto_accounts{kind="human",status="active"}` to count active human accounts. The existing `chatto_users_total{email_status}` metric remains fully supported.
