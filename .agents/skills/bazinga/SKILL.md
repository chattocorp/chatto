---
name: 'bazinga'
description: Select the requested phases for investigation, planning, implementation, review, PR and CI.
---

# Feature delivery

Use only the requested phases. Stop at the requested outcome.

| Request                   | Scope                                                                      |
| ------------------------- | -------------------------------------------------------------------------- |
| Question or investigation | Check evidence and answer. Reproduce reported bugs where possible.         |
| Plan or proposal          | Investigate and recommend a design. Stop before edits.                     |
| Review                    | Inspect and report without edits.                                          |
| Fix or feature            | Implement, verify and review. For a small correction, keep checks focused. |
| Fix CI on a PR            | Follow [Watch CI](#watch-ci) through push and verification.                |
| PR or end-to-end delivery | Continue through PR, CI and final report.                                  |

Apply all required checks for the affected paths, even for small changes.
In Geordi, follow the team workflow for handoffs and independent review.

## Plan

- For changes, work in a dedicated worktree. Check the target branch and follow the
  workspace branch rules.
- Reproduce reported UI bugs before editing. For a new interface or major
  UI change, show visual options and ask the person to choose.
- Follow the [working rules](../../../AGENTS.md#working-rules) for decisions
  and approvals. Give a brief plan when it helps the decision.
- For complex changes with a concrete risk of data loss, unauthorized access
  or failed recovery, map the important failure sequences to tests.

## Implement and review

- Implement the requested change. Update affected tests and documentation.
  Verify at the layer that can catch the regression. Check visual changes in
  a browser. Repeat the reproduction steps after a fix. Check changed
  concurrency with an appropriate race or concurrency test. Verify documentation
  against the code and tests.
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

Follow [delivery rules](../../../AGENTS.md#delivery). Push the reviewed branch
and open the PR. Check the stored title, description and target against the diff.

## Watch CI

Wait for checks on the current PR head. Missing checks do not mean success.
Poll compact status summaries and inspect failed job logs. Avoid duplicate
runs. Fix failures, verify and review the affected paths, then push. Repeat until checks
pass or a specific blocker prevents progress.

## Final report

Link the PR. Summarize the result, verification and any remaining material
issues or blockers. Omit the history of resolved review comments.
