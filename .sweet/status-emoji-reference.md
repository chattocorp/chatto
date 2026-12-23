---
type: breaking
---

The Connect API replaces `emoji` in `CustomUserStatus` and `SetCustomStatusRequest` with a required `emoji_ref`. Set exactly one of `emoji_ref.unicode` or `emoji_ref.custom_emoji_id`. A custom ID stays valid as a reference after deletion. Hide the missing image and keep the status text.
