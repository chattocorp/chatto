---
type: feature
---

Integration authors can check `ListFeatures` for `scopedRoleAssignments`. Use `AssignRole` and `RevokeRole` with one assignment. Omit its scope for a server role. For a group, room or thread, send the exact scope and leave the legacy role name empty. Never retry as a server role. Check the echoed scope in `GetUserRoleAssignments` and `ExplainPermissions`.

`ListRoleAssignments` returns only assignments you can manage. These list and write operations and `ActivatePrivilegedRoles` now reject unknown fields, including JSON fields. Scoped changes refresh access privately and leave server badges unchanged. Role mentions count each room member once per role at the message location.
