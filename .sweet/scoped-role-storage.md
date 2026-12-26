---
type: upgrade
---

This version keeps local role assignments disabled. Before a later version enables them, take a backup and upgrade every server replica and event reader. An older reader stops when it reaches the first local assignment, which can interrupt service during a rolling upgrade.

After the first local assignment, use only versions that support it, even if you revoke the assignment. To return to an older version, restore the backup from before that assignment. This discards changes made after the backup.
