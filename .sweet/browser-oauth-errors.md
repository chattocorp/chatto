---
type: feature
---

Web apps can use `OAuthPopupError.code` to distinguish access denial, timeout, invalid responses and other sign-in failures. Error messages no longer include untrusted text from the authorization callback. Use `reason` and `code` instead of matching message text.
