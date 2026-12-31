---
type: performance
---

Servers can accept connections while they check older message versions for erasure. JetStream now expires temporary upload chunks in a separate store. After a one-time check for abandoned chunks from earlier versions, routine upload cleanup checks only unattached files with an expiry date.

Backups exclude temporary upload chunks. After a restore, restart any upload that has missing chunks.
