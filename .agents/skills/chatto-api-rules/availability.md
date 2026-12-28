# Resource action availability

- Use an action-specific state enum for a resource action that combines
  permissions, server policy, lifecycle state, or a cooldown. See
  [ADR-120](../../../docs/adr/ADR-120-resource-action-availability.md).
- Put it on the resource as an explicit action field, or in a typed group of
  related actions. Use `UNSPECIFIED`, `ALLOWED`, and the blocking states meaningful
  for that action. Do not add a separate `allowed` boolean or `reason` field:
  they permit contradictory combinations. Do not create a global state enum,
  union of all action states, or string-keyed action map.
- Use an optional enum field when absence means an older server did not report
  it. Use a message containing the state enum only when the action needs extra
  metadata, such as a username-change cooldown timestamp. Do not add wrappers
  solely for consistency. Reuse an existing enum when it already fits.
- Permission grants describe authority. Action availability describes whether
  the viewer can attempt an operation now. Keep these contracts separate.
- Only `ALLOWED` with no pending time constraint enables the action. Missing data may use the documented
  compatibility fallback. An explicit `UNSPECIFIED` or unknown future state stays
  disabled with a generic notice, unless an existing published contract defines
  `UNSPECIFIED` as not evaluated (as `DisconnectEligibility` does). Never treat
  unknown future states as permission. Keep enums intact in client adapters and
  notice helpers; do not reconstruct `allowed`/`reason` objects.
- Use `available_at` as an independent earliest attempt time when an action has
  a time constraint. Do not add a cooldown state. `ALLOWED` plus a future time
  means allowed after that time; absent or past time means allowed now.
  A blocking or unknown state remains disabled with any timestamp. Preserve
  both fields in clients. Document the visible control's timer and cleanup.
- Compute snapshots from the domain queries used by commands. Do not duplicate
  policy in clients. Input validation and fresh authentication remain command
  checks; an available action is not a guarantee that a submitted request succeeds.
- Commands must recheck authorization and policy under their existing concurrency
  guards. Refetch the affected snapshots after mutations and stale-hint failures.
- Scope each decision to its resource: for example, each identity has its own
  disconnect decision. Do not add every resource's actions to the viewer response.
- For published contracts, keep deprecated fields as compatibility output derived
  from the canonical decision. Remove unmerged alternatives without reservations.
  Keep older-server fallbacks in client adapters; do not raise the connection floor
  solely to adopt this pattern.
