---
data:
  kind: gotcha
id: qsb41
title: The Protobuf drift check also detects a stale CLI notice
---

When the root `NOTICE` changes, run `mise sync-cli-legal` and include the tracked `cli/NOTICE` copy in the change. Verify with `cmp NOTICE cli/NOTICE`. The [sync task](../mise.toml) copies the notice for the CLI build. The [CI drift check](../.github/workflows/ci.yml) can therefore fail on a frontend dependency change even when no Protobuf file changed.
