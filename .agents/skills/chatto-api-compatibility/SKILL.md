---
name: chatto-api-compatibility
description: Review Chatto public APIs, protocols and server version thresholds for compatibility, migration needs and generated output.
---

# Chatto API Compatibility

Follow [proto/AGENTS.md](../../../proto/AGENTS.md) for shared API rules and the
affected package's instructions for local requirements. Read ADR-045 for the
decision history. Do not repeat these policies in the review.

1. Compare affected source with the target branch. For release work, also
   compare with the relevant released version.
2. Classify public changes as additive, behavioral, deprecated, or breaking.
3. State the effect on existing clients and stored data. Apply
   [ADR-045](../../../docs/adr/ADR-045-public-api-stability-tiers.md) and
   the [threshold policy](#server-version-thresholds) where applicable.
   Avoid additional compatibility work outside these requirements.
4. Check behavior that a schema comparison cannot verify: authorization,
   errors, absence, validation, pagination, cursors, ordering, retries, and
   realtime negotiation or recovery.
5. Check generated clients, public documentation, and relevant tests. Run Buf
   breaking checks and tests for changed behavior. A passing schema check does
   not prove behavioral compatibility.

Keep public API changes separate from persisted `chatto.core` contracts.
Review the local Operator API separately because it grants root-level access.

Report the classification, affected callers, required migration actions,
checks run, and unresolved risks. For a breaking public change, check the
approval, PR label, and documentation requirements in `proto/AGENTS.md`.

## Server version thresholds

Test and explain every threshold change, including decreases. Follow the
[threshold rules](../../../CONTRIBUTING.md#server-compatibility-threshold-changes)
for labels and upgrade instructions. Before raising the connection floor,
even in prereleases, consider a compatible design, existing APIs or deferral.
Avoid complex workarounds. Discuss any increase with the user. If necessary,
use the oldest working release as the floor.
