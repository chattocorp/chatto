---
type: upgrade
---

If your integration imports a module of `@chatto/client` by its path, do this check before you upgrade the package: make sure that the `exports` of the package manifest list the module. If they do not, change the import to a listed module.
