---
type: upgrade
---

**One-way upgrade.** This release enables JetStream message schedules on the `JOBS` stream. After you upgrade, you cannot roll back to an earlier Chatto release: NATS does not let an earlier release disable message schedules, so it does not start. Make a backup before you upgrade. An external NATS server must be version 2.12.0 or later; Chatto does not start with an earlier version. If you run standalone media processes (`chatto asset-processing`), upgrade a server process first: a standalone media process of this release starts only after a server process of this release has updated the `JOBS` stream.
