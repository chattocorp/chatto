---
type: upgrade
---

Full support requires server `0.7.0-beta.0` or later. The app can still connect to servers from `0.5.0-beta.9`, but it cannot show or save personal statuses on older compatible servers such as 0.6.1.

Upgrade clients that read or set personal status with the server. Regenerate Connect bindings and migrate status reads and writes to `emoji_ref`. Mixed versions can hide statuses or reject saves. Stored statuses need no migration.
