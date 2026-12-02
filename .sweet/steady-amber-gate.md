---
type: feature
---

Chatto now limits password logins. Each login name or email address can try 10 logins, and then one more each minute. Correct and wrong passwords both count. Chatto does not lock accounts. Login, registration, email-verification, and password-reset requests are also limited for each client network: 120 at once, then two each second. A rejected request gets `429 Too Many Requests` with `Retry-After`. The login limit applies to all replicas when all of them run this release.
