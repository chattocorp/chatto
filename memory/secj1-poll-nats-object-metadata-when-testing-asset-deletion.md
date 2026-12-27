---
data:
  kind: gotcha
  tags:
    - testing
    - assets
id: secj1
title: Poll NATS object metadata when testing asset deletion
---

In Chatto core tests, use [waitForAssetObjectDeleted](../cli/internal/core/asset_cleanup_test.go) for asynchronous NATS asset cleanup. A GetBytes call can read the metadata before deletion and then wait for chunks that deletion removed. This can block the test until its deadline. The helper uses GetInfo and accepts only ErrObjectNotFound. See [the custom emoji registration test](../cli/internal/core/custom_emojis_test.go) for an example.
