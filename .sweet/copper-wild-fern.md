---
type: fix
---

Fixed a problem where **Jump to present** could leave you in older messages, especially if another jump was still loading.

`@chatto/client` hosts can read `MessagesStore.needsLatestWindow` to distinguish a historical window from a pending reload that keeps the latest messages visible.
