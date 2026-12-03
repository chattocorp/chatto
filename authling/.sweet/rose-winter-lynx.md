---
type: upgrade
---

**One-way upgrade.** This release enables JetStream message schedules on the `AUTHLING_JOBS` stream. After you upgrade, you cannot roll back to an earlier Authling release, because NATS does not let it disable message schedules. An external NATS server must be version 2.12.0 or later; Authling does not start with an earlier version.
