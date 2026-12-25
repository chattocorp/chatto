---
type: fix
---

Fixed a startup hang in standalone `chatto asset-processing` workers. If a JetStream request times out while the worker starts its asset projection, it now reports the error and exits.
