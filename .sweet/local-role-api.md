---
type: feature
---

Integration authors can check `ListFeatures` for `scopedRoleAssignments` before using local role operations. The administrative API and shared client return only the assignments the caller can manage. Group, room and thread permission explanations show where the user holds each role separately from where the permission was set.

Local assignment changes tell the holder to refresh access without changing server badges. Role mentions count each room member once per role at the message location. Local assignment writes remain disabled during rollout.
