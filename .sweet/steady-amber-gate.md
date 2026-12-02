---
type: feature
---

Chatto now limits password logins. From one client network, each login name or email address can try 10 logins, and then one more each minute. From all networks together, it can try 50 logins, and then one more every 10 seconds. Correct and wrong passwords both count. An attacker on one network cannot block the owner on another network. Chatto does not lock accounts. Login, registration, email-verification, and password-reset requests are also limited for each client network: 120 at once, then two each second. A rejected request gets `429 Too Many Requests` with `Retry-After`. The login limits apply to all replicas when all of them run this release. An invalid password-reset link no longer causes password hashing work on the server. The new metric `chatto_rate_limit_decisions_total` counts the allowed, denied, and failed decisions of each limit.
