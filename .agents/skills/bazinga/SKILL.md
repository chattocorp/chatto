---
name: "bazinga"
description: Use for requested end-to-end feature delivery, from planning through review, PR and CI.
---

# Feature delivery

Use the requested phases. Keep optional notes in `.context/`.

## Plan

- Work in a dedicated worktree. Check the target branch and follow the
  workspace branch rules.
- Read relevant instructions, tests and decisions. Choose reversible details
  yourself. Ask when a material product choice, irreversible action or required
  approval is unresolved. Give a brief plan when that helps the decision.
- For complex changes with a concrete risk of data loss, unauthorized access
  or failed recovery, map the important failure sequences to tests.
  Apply the [Chatto reporting threshold](../../../AGENTS.md#chatto-replica-lag-and-mixed-version-rollouts)
  to replica lag and mixed-version rollouts.

## Implement and review

- Implement the requested change. Update affected tests and documentation.
  Verify at the layer that can catch the regression. Check visual changes in
  a browser and changed concurrency with an appropriate race or concurrency test.
  For `apps/frontend/`, follow its [testing rules](../../../apps/frontend/AGENTS.md#testing)
  on focused checks and the single full suite run.
- Simplify the changed code during review. Group related changes in logical
  commits. Review the complete diff against the workspace base. If the
  workspace supplies no base, fetch and compare with the remote target
  (for example, `origin/main...HEAD`). A local `main` can be stale.
  Use the applicable review skills and PR checklist in this pass.
- Fix confirmed defects and add regression coverage where practical. Recheck
  the fixes and affected paths. Repeat a full review only if scope or base
  changes invalidate the earlier review. Verify the final diff includes only
  the intended changes.

## Pull request

Push the reviewed branch and open a ready-for-review PR. Link the issue if
provided. Check the stored title, description and target against the diff.

## Watch CI

Wait for checks on the current PR head. Missing checks do not mean success.
Poll compact status summaries and inspect failed job logs. Avoid duplicate
runs. Fix failures, verify the affected paths and push. Repeat until checks
pass or a specific blocker prevents progress.

## Final report

Link the PR. Summarize the result, verification and any remaining material
issues or blockers. Omit the history of resolved review comments.
