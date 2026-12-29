---
type: upgrade
---

Upgrade from 0.6 to 0.7 offline. Make a backup and test the restore. Stop all replicas, exporters and other event readers. Install 0.7 everywhere before you restart. Check projection readiness.

Do not mix versions or downgrade. A 0.6 reader treats local roles as server roles and can give a room owner control of the whole server. Revoking the role leaves the assignment in the event log. To recover on 0.6, restore the pre-upgrade backup. You lose all changes after that backup.

Before the upgrade, update event readers to read `assignments` in 0.7 Shield Mode activation events. Read `role_names` for 0.6 events only. Each legacy name selects a server role.
