---
data:
  kind: gotcha
  tags:
    - diagnostics
    - projections
id: sey4e
title: Server Content View can report several projection metrics with the same name
---

[ServerContentView.adminProjectionEstimate](../cli/internal/core/server_content_view.go) appends each component’s metrics in order. More than one component can report `applied_event_ids`. Keep each reading. If a Svelte list uses the metric name as a key, a duplicate can prevent the Projections tab from opening. The [System page test](../apps/frontend/src/routes/chat/[serverId]/manage/server/system/system.page.svelte.spec.ts) checks that both readings appear.
