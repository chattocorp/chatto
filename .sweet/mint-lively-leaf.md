---
type: fix
---

Fixed a startup failure when a newer operator supplied unknown fields in indexed environment variables for login providers, bootstrap users, or bootstrap bots. Chatto now ignores these fields and warns with the variable name only.
