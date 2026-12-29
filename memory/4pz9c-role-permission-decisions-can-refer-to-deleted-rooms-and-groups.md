---
data:
  kind: gotcha
  tags:
    - rbac
    - rooms
id: 4pz9c
title: Role permission decisions can refer to deleted rooms and groups
---

The [RBAC projection](../cli/internal/core/rbac_projection.go) lists stored role permission decisions even after a room or group is deleted. A row alone does not prove that the target still exists. The [delegation check](../cli/internal/core/role_assignment_authorization.go) skips decisions for deleted targets because they grant no authority. Other lookup errors must stop the check. See `TestRoleAssignmentIgnoresDeletedPermissionTargets` in the [resolver tests](../cli/internal/core/scoped_role_resolution_test.go).
