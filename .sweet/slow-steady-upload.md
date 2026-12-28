---
type: fix
---

Fixed large file uploads failing on slow connections when they took longer than 15 minutes. An upload now stays valid while it makes progress.
