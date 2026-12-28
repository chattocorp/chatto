---
data:
  kind: gotcha
  tags:
    - sidebar
    - validation
id: 4kpjr
title: Server and browser URL parsers disagree on sidebar links
---

The sidebar link form needs two checks. Chromium can encode a space in a host that Go rejects. Go `net/url` accepts hosts such as `192.168.1.256` and ports such as `80800` that Chromium rejects. A saved link that fails the browser check is disabled in the sidebar.

Use [validateSidebarLink](/packages/chatto-client/src/room/sidebarLink.ts) for the server rules after expanding a bare host name. Use [sidebarLinkTarget](/apps/frontend/src/lib/navigation/sidebarLinkTarget.ts) for the browser check. Verify both with the create and edit tests in [room-group.page.svelte.spec.ts](/apps/frontend/src/routes/chat/%5BserverId%5D/manage/room-groups/%5BgroupId%5D/room-group.page.svelte.spec.ts).
