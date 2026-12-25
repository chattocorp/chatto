---
type: fix
---

Chatto stops retrying a Web Push alert on a device when the push service returns HTTP 401 or 403. It keeps the subscription for later alerts. A late HTTP 404 or 410 response can no longer remove a newer registration.
