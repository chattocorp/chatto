---
type: feature
---

The viewer API now reports which roles you selected for privileged mode. You can choose **Room owner** without activating **Server owner**. Every owner assignment requires activation. Older clients can activate only server roles.

Use `ListPrivilegedAssignments` for the protected assignments. If any selection has a scope, send the whole selection in `assignments` to `ActivatePrivilegedRoles` and omit `role_names`. Older servers reject this request. Never retry it as all-role activation.
