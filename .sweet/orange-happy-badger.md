---
type: fix
---

New and changed usernames use blocks of ASCII letters and digits, with a single period, underscore or hyphen between blocks. Chatto adjusts separators in provider-managed usernames to fit this format. Existing usernames still work. Servers that use the default blocked-username list now reserve `postmaster`, `hostmaster`, `webmaster`, `abuse`, `security` and `noreply`.
