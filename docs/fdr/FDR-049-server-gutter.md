# FDR-049: Server Gutter

**Status:** Active
**Last reviewed:** 2026-12-22

## Overview

The Server Gutter lets users select and arrange the servers known to this
frontend. The order belongs to this browser or app installation.

## Behavior

- All servers share one list and can be moved, including the server that
  hosts the frontend. There is no home badge.
- Users can drag server icons with a mouse. The server menu also has
  **Move up** and **Move down** actions, with unavailable moves disabled.
  Touch input uses the menu, including on devices with a mouse or trackpad.
  Taps select servers and swipes scroll the list.
- New servers appear after the existing servers. Signed-out and
  unavailable servers can be moved. Moving a server does not select it.
- Removing a server clears its saved position. Adding it again puts it after
  the retained servers.
- Completed moves are saved on this device. Other open tabs on the same
  frontend origin update without a reload or a request to a server.
- Existing saved layouts keep their positions until the user makes a move.
- Drag previews stay in the tab that owns the drag. The last saved order wins
  when tabs make concurrent moves. Changes to list membership cancel a drag.
- A tab reads the saved order again when it gains focus or resumes. Separate
  browser profiles and different frontend origins keep separate orders.
- If browser storage is unavailable, users can still change the order in
  the current tab.
- The Add Server action stays at the bottom and opens the Server Directory.
  A locked list of preconfigured servers hides this action.
- A Chatto server shows the gutter in its bundled frontend only when the
  operator sets `frontend.gutter.enabled` to `true`. The default is
  `false`. Without the gutter, the frontend shows only its own server, and
  `/chat/servers` redirects to `/`. The standalone frontend and the desktop
  app always show the gutter.
- The operator of a standalone frontend can supply a list of preconfigured
  servers. At each page load, the frontend adds each listed server that is not
  registered. The new entry is signed out. Existing entries and sessions do
  not change.
- When the list is not locked, users can add servers and remove listed
  servers. A listed server that the user removed stays removed on this device
  until the user adds it again. If browser storage is unavailable, the removal
  lasts until the next page load.
- When the operator locks the list, users cannot add servers and cannot remove
  listed servers. A listed server that the user removed before the lock
  returns. The start page, the sign-in page, and the Server Directory address
  open a signed-in server. When there is none, they open the first listed
  server. The server opens at its last room, or at its Overview when no last
  room is known (FDR-026).
- When the list is locked, a web link to an unregistered server shows that the
  server is not available here. This also applies to links to its Overview and
  its rooms. A link to the server that hosts the frontend (`/chat/-`) shows the
  same message when that host is not a Chatto server. The frontend does not
  open a different server instead.
- Servers that are not in the list stay visible and removable, also when the
  list is locked. This includes servers that the operator removes from the
  list.
- When the gutter is off and the active server is signed out, the app header
  shows Settings and Help. It hides Notifications and the Quick Switcher.
  The sidebar toggle stays available on Help and App Preferences pages.

## Design Decisions

### 1. Use the same ordering rules for every server

**Decision:** Let users move every server and omit the home badge.
**Why:** The server that hosts the frontend is not a special navigation item.
The same controls should apply to every server in the list.
**Tradeoff:** Users choose how to identify and position their servers.

### 2. Share saved order through browser storage

**Decision:** Share completed moves between tabs that use the same storage.
**Why:** The catalogue stays device-local under ADR-074. No server needs to
receive the user's layout preference.
**Tradeoff:** Order does not follow the user to another device or frontend
origin. Concurrent moves use the last saved order.

### 3. Keep display policy in the frontend

**Decision:** Keep server order separate from client registrations and sessions.
**Why:** This is frontend layout policy under ADR-112. Other clients can
choose their own layout.
**Tradeoff:** Each frontend must own its display order.

### 4. Hide the gutter in the bundled frontend by default

**Decision:** The server writes a `chatto-gutter` meta element into the
bundled frontend document. Its value comes from
`frontend.gutter.enabled`, which is `false` by default. When the meta
element is missing, the frontend shows the gutter.
**Why:** Most members of a server use only that server. Operators can turn on
the gutter when they want it. The standalone frontend and the
desktop app exist to connect to many servers, so they keep it.
**Tradeoff:** Servers that a user added earlier stay in device storage, but
the bundled frontend shows no control to switch to them while the setting is
off. Server actions, including Sign out, stay available in the Server Menu of
the Server Sidebar header and in the settings navigation.

### 5. Let the operator of a standalone frontend supply servers

**Decision:** The standalone frontend image accepts a list of server origins
and an optional lock. The frontend compares the list with the registered
servers at each page load. It stores only explicit removals. The bundled
frontend, Desktop, and Mobile have no such list.
**Why:** An organization with several servers can give its users a ready list,
without a list that synchronizes between devices (ADR-074). A comparison at
each page load also restores entries that a different tab overwrote.
**Tradeoff:** The browser contacts every listed server at page load, before the
user acts. Each server receives the user's IP address, so the operator must
tell the users.

### 6. Make the lock an interface policy

**Decision:** The lock removes the actions that add servers or remove listed
servers. It does not remove or hide servers that are not in the list.
**Why:** The frontend cannot control access, because users can select a
different frontend. Each server controls its own access. To delete a
registration also ends its session on the device, so that choice stays with
the user.
**Tradeoff:** A server that the operator removes from the list stays on each
device until the user removes it.

## Related

- **ADRs:** [ADR-074](../adr/ADR-074-keep-server-catalogue-device-local.md),
  [ADR-112](../adr/ADR-112-keep-the-server-catalogue-in-the-frontend.md)
- **Operator reference:** [Docker assets](../../docker/README.md#standalone-frontend-preconfigured-servers)
- **FDRs:** [FDR-023](FDR-023-authentication-and-sessions.md),
  [FDR-026](FDR-026-last-room-memory.md),
  [FDR-031](FDR-031-client-server-compatibility-discovery.md),
  [FDR-042](FDR-042-chatto-neighbors.md)
- **Issue:** [#2856](https://github.com/chattocorp/chatto/issues/2856)
