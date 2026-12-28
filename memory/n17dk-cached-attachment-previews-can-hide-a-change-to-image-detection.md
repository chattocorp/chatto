---
data:
  kind: gotcha
  tags:
    - attachments
id: n17dk
title: Cached attachment previews can hide a change to image detection
---

[The image handler](../cli/internal/http_server/assets.go) reads a cached preview before it opens the source. For example, an animated PNG uploaded as `image/png` can have a cached still JPEG. When a change makes an old preview invalid, check the cache version and deletion prefixes in [attachments.go](../cli/internal/core/attachments.go). Seed the previous cache key in a test, as in [TestAsset_APNGPreviewsKeepOriginalFrames](../cli/internal/http_server/assets_test.go).
