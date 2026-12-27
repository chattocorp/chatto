---
type: upgrade
---

Before you install this release, stop all older replicas and upgrade every replica and event reader to the earlier release that reads and enforces local roles in groups, rooms and threads. Check projection readiness, make a backup and test the restore. Then stop the replicas and install this release.

An incompatible reader stops at the first local assignment, even after you revoke it. To return to an incompatible version, restore the backup from before that assignment. This discards changes made after the backup.
