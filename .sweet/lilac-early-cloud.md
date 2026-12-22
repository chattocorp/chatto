---
type: feature
---

You can report a message from a room or a direct message. Moderators can review reports together under Moderation and take one action. Moderators see each reported version with its attachments and the reports for that version. Reports reference the original versions. When a version expires, moderators can still read the reports.

Operators can set `core.deletion_grace_days` to delay cleanup by up to 30 days. The default is zero. In this case, the inbox explains that an edit or deletion immediately ends access to the reported version. Members lose access to removed content immediately. During the delay, moderators can still review previously reported versions in open cases. Closing a case ends access to its reports immediately and starts the same delay for destruction of the private case key.
