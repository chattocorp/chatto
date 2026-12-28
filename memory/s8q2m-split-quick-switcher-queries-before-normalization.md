---
data:
  kind: lesson
  tags:
    - frontend
    - search
id: s8q2m
title: Split quick switcher queries before normalization
---

[normalizeSearch](../apps/frontend/src/lib/roomSearch.ts) converts hyphens and underscores to spaces. When exact and prefix scores matter, split the raw query on whitespace first, then normalize each token. Otherwise [scoreItem](../apps/frontend/src/lib/components/quickSwitcherSearch.ts) scores the parts of a room name or login independently and can match them in reverse order.

The [scoring tests](../apps/frontend/src/lib/components/quickSwitcherSearch.test.ts) check that `design-critique` earns the exact score and excludes `critique-design`. The [switcher test](../apps/frontend/src/lib/components/QuickSwitcher.svelte.spec.ts) checks that Enter opens `project-nova` even when `project-nova-archive` is recent.
