---
data:
  kind: gotcha
id: v4fzr
title: Older RBAC logs can contain permission decisions before role creation
---

An older server could store a grant or denial for a missing role. [RBAC replay](../cli/internal/core/rbac_projection.go) keeps the decision when it later creates the role. The creation response always has empty permission lists. To check for inherited decisions, read the projected role decisions at all scopes after creation, as in [TestSetRolePermissionStateRejectsUnknownRole](../cli/internal/core/permission_management_test.go). To distinguish these decisions from later edits, compare the order of the role and permission events in the RBAC log.
