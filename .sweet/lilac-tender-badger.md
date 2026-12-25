---
type: fix
---

When a required service fails during startup, `chatto run` now logs the cause and exits with status 1. A shutdown signal still stops the server cleanly. The media and search workers now report canceled client requests when the worker is still running.
