---
data:
  kind: gotcha
  tags:
    - assets
    - projections
id: 91s11
title: Asset child lists contain history that declarations cannot recover
---

The [asset projection](../cli/internal/core/asset_projection.go) clears the child list when it deletes a parent. The children can still have declarations that refer to that parent. If the parent ID appears again, an index built from those declarations can add old children to [user deletion](../cli/internal/core/asset_model.go). If a child gets a new parent without a deletion, the old list also keeps the child.

Check these histories before you change the projection. Compare `AssetSubtreeIDs` before and after a [snapshot restore](../cli/internal/core/asset_projection_snapshot.go). The snapshot preserves list membership, including an empty list after the last child is deleted. It sorts sibling IDs, so their order can differ from live insertion order.
