---
type: feature
---

Profile pictures now send `Access-Control-Allow-Origin: *`, so relying parties can read them from scripts, for example to draw them on a canvas or to load them with `fetch()`.
