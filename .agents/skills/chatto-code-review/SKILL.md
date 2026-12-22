---
name: chatto-code-review
description: High-level review rules for Chatto client and server changes, including API and protobuf changes, permissions, behavior regressions, multi-server compatibility, and multi-replica safety. Use for every review of a Chatto change, branch, or PR, including self-review.
---

# Chatto Code Review

Compare the change with its target. Report concrete defects introduced by
the change and violations of applicable requirements. Give the location,
failure path and consequence, most severe first. Omit speculation, unrelated
issues and style preferences. Separate optional suggestions and include them
only when they materially simplify the change.

## Scope

- For `apps/frontend/`, include `chatto-frontend-review` in this pass.
- Compare defaults, limits, retries, timeouts and retention with the base.
  Check whether differences cause unintended behavior.
- Review every changed Chatto `.proto` source with the
  [schema design review](../../../proto/AGENTS.md#schema-design-review).
  Flag duplicated value groups, invalid states and unnecessary legacy
  fields even when Buf passes. Explain the affected reader or writer.
- For public API or protocol changes use `chatto-api-compatibility`. Apply the
  [protobuf rules](../../../proto/AGENTS.md#compatibility) to removals.
  Check [field shapes](../../../proto/AGENTS.md#presence-and-api-shape)
  before adding parallel fields. Reuse existing client operations when possible.
- Add permissions only when needed. Follow the `{subject}.{verb}` convention.
- Preserve multi-server support. Register new optional server features in
  `ServerDiscoveryService.ListFeatures` with translated names and descriptions.
  Apply the
  [connection policy](../chatto-api-compatibility/SKILL.md#server-version-thresholds) to version changes.

## Replica Lag And Mixed-Version Rollouts

- Check single-replica and multi-replica behavior. Apply the
  [reporting threshold](../../../AGENTS.md#chatto-replica-lag-and-mixed-version-rollouts)
  to eventual consistency and mixed server versions during a rollout.
- For example, omit a stale member list that refreshes after catch-up.
  Report a confirmed path that lets a removed member read private messages
  during that same delay. Later catch-up cannot undo the disclosure.
