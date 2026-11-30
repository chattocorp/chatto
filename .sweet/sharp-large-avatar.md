---
type: feature
---

Avatars are now stored at up to 512×512 pixels, and the profile view shows a larger, sharper avatar. Avatars uploaded before this change keep their earlier 256×256 size until they are uploaded again. API clients get a new `User.avatar_url_large` field with a 512-pixel version for profile views; `avatar_url` stays the small version.
