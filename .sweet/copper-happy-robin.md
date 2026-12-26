---
type: fix
---

The exporter now omits unavailable S3 bucket measurements at startup and after failed listings. If only the version listing fails, it keeps the current object count and size. New metrics show which listing succeeded and when the last complete inventory finished.
