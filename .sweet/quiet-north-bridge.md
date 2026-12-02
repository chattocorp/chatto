---
type: upgrade
---

If Chatto runs behind a reverse proxy, make sure that `webserver.trusted_proxies` contains the proxy address. Otherwise Chatto sees the proxy as the client of every request, and all users share one authentication rate limit.
