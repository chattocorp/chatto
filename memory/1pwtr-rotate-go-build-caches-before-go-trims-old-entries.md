---
data:
  kind: lesson
id: 1pwtr
title: Rotate Go build caches before Go trims old entries
---

The [CI setup action](../.github/actions/setup/action.yml) rotates Go build caches daily. A restored archive preserves file modification times. An exact cache hit does not save refreshed timestamps. With a fixed key, the first build that trims the cache can delete entries needed by later commands in the same job. Go 1.27 uses a five-day trim limit. Check `trimLimit` in `src/cmd/go/internal/cache/cache.go` before changing the rotation interval.
