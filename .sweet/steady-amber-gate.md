---
type: feature
---

Chatto now limits password logins. From one client network, each login name or email address can try 10 logins, and then one more each minute. From all networks together, it can try 50 logins, and then one more every 10 seconds. Correct and wrong passwords both count. With up to four replicas that keep running, an attacker on one network cannot block the owner on another network. Chatto does not lock accounts. Login, registration, email-verification, and password-reset requests are also limited for each client network: 120 at once, then two each second. A rejected request gets `429 Too Many Requests` with `Retry-After`. The shared login limit applies to all replicas when all of them run this release.
