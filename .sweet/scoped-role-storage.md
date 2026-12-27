---
type: upgrade
---

Before you assign a role to a room group, room or thread, take a backup and upgrade every replica and event reader. Readers that cannot enforce local permissions stop at the first local assignment. This can interrupt service if you run different versions together.

After the first local assignment, use only versions that support it, even if you revoke the assignment. To return to an older version, restore the backup from before that assignment. This discards changes made after the backup.
