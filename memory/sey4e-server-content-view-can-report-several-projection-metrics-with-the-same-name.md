---
data:
  kind: gotcha
  tags:
    - diagnostics
    - projections
id: sey4e
title: Server Content View can report several projection metrics with the same name
---

[ServerContentView.adminProjectionEstimate](../cli/internal/core/server_content_view.go) appends each component’s metrics in order. More than one component can report `applied_event_ids`. A client that lists these readings must allow duplicate names. A Svelte list keyed by metric name can fail to render. The [System page test](../apps/frontend/src/routes/chat/[serverId]/manage/server/system/system.page.svelte.spec.ts) supplies duplicate names and checks that projection status renders without exposing internal metrics.
