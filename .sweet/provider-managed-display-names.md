---
type: feature
---

Sign-in providers can now manage display names. With `manage_display_names = true` (`CHATTO_AUTH_PROVIDERS_<index>_MANAGE_DISPLAY_NAMES`), a new account gets its display name from the provider, and members cannot edit it while the provider is linked. With `update_display_names = true` (`CHATTO_AUTH_PROVIDERS_<index>_UPDATE_DISPLAY_NAMES`), Chatto also applies the provider's current display name at each sign-in. This works for all provider types; AT Protocol uses the Bluesky profile display name, or the handle when it is empty. Email addresses are never used as display names.
