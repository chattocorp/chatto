---
type: feature
---

Accounts can have a profile picture. On the Profile page, a person can drop or choose a JPEG, PNG, or WebP file, or remove the picture, and Save profile applies it together with the names. Authling crops the picture to a square, scales it to at most 512 × 512 pixels, and removes metadata such as EXIF location data. The form works without JavaScript.

With the `profile` scope, ID tokens and UserInfo publish the picture as the standard `picture` claim. The URL is public and changes with each upload. Consent now shows the picture, so existing grants need one new approval (consent disclosure version 4).

Administrators can remove a user's picture from the account directory.

Authling stores pictures encrypted in the new `AUTHLING_PROFILE_PICTURES` NATS object store. Set `profile_pictures.max_upload_bytes` (default 5 MB) to limit one upload and `profile_pictures.store_max_bytes` (default: no limit) to limit the store. Upgrade all replicas together. Older versions cannot replay picture events or grants with consent disclosure version 4, so do not roll back after the upgrade.
