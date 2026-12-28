---
type: upgrade
---

Review grants for `user.manage-identities` after the upgrade. Chatto copies the existing server-level allows and denies for `user.manage-accounts` once, including direct user decisions. Existing account managers keep password resets and gain verified email and external sign-in management. They can take control of any other account, including an owner’s.

On new servers, admins do not get identity management by default. Grant it separately to trusted recovery staff. Wait until all replicas are upgraded before changing recovery access. Older servers still check `user.manage-accounts` for password resets.
