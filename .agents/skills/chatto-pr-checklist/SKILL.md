---
name: chatto-pr-checklist
description: Check a Chatto pull request before review or merge. Use when opening a PR or when asked to check one.
---

# Chatto PR Checklist

Use this checklist during the full review against the target branch.
For later fixes, recheck affected paths and confirm the final scope.

Use the results of the existing `chatto-code-review` pass. If it is missing,
perform it now. Check the following against the final diff.

- Verify test coverage, documentation and release notes against
  [root instructions](../../../AGENTS.md). Fix gaps within the requested scope.
- For schema changes, include design decisions, compatibility effects and
  verification in the description. Confirm the final schema review.
- For any server threshold change, verify the
  [required labels and explanation](../../../CONTRIBUTING.md#server-compatibility-threshold-changes).
- For release PRs, confirm the `chatto-release-checklist` results.
- Check the [delivery requirements](../../../AGENTS.md#delivery).

For a review-only request, report findings without edits. Report only items
that need action. This checklist does not authorize changes to agent
instructions, branch names, or remote repositories.

## PR Description

Explain the problem, resulting behavior, and important design decisions.
List the checks run, their results, and any checks still needed. State relevant
compatibility, migration, security, or deployment effects.

Use enough detail for the change. After creating or updating a PR, read its
stored description and check that it matches the complete diff.
