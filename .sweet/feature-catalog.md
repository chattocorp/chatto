---
type: feature
---

Check the feature catalog in the documentation to see which features are stable, in beta or experimental. You can open Server information from the sign-in page before you sign in. There, search the selected server’s catalog and see each product’s maturity and capabilities. When available, the list shows which release introduced each product or capability. Filter by maturity or hide client-only features that need no dedicated server support. The settings overview uses the selected server’s maturity labels when available. It falls back to the app’s catalog for older servers.

`ListFeatures` now returns all published features and keeps existing discovery IDs. API clients can use `product_id` to group entries, `maturity` to show status and `client_only` to identify app features. Skip empty `introduced_version` values when comparing versions. The release filter omits entries with unknown versions.
