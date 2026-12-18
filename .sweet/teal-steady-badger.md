---
type: fix
---

The admin API now returns `NotFound` if you try to grant, deny, or clear a permission for a missing role. Previously, a role created later with that name could inherit a hidden grant or denial.
