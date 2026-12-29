# FDR-046: Privileged Mode

**Status:** Active
**Last reviewed:** 2026-12-29

## Overview

Privileged mode keeps additional administrative and moderation permissions off
during ordinary use. A user explicitly activates these permissions for one
server session when they need them.

## Behavior

- The control appears in the current-user area of the selected server when the
  user has an assigned protected role or an active session deadline.
- While privileged mode is inactive, the server previews the server permissions and capabilities the user would have with all assigned protected roles active. Settings shows the additional pages as muted buttons with a closed padlock in the sidebar and on Overview. Selecting a button opens the role picker. After activation, Settings opens the requested page if the effective permissions allow it. Canceling keeps the current page. Older servers omit the preview, so Settings shows only accessible pages.
- During activation, the server also reports the permissions the viewer would have with privileged mode off. The sidebar and Overview show a gold open padlock on links that need the selected roles. Pages available during ordinary use keep their usual appearance.
- If privileged mode is available but inactive and there are no padlock-marked pages, Settings Overview directs the user to the padlock button beside their name.
- Activating the mode requires a confirmation. One exception: after first-run
  setup, the client activates the mode for the new owner without a
  confirmation and explains it in a welcome dialog (FDR-047).
- The dialog lists the user's protected assignments. With only server assignments, it preselects the sole available role. With several roles or local assignments, it starts with no selection. Selecting an assignment never starts the mode without confirmation. The user can change the selection before confirmation. Direct account grants apply at their configured scopes during ordinary use and during privileged mode.
- A protected role contributes its grants only while selected. Its denies always apply during normal permission resolution. Grants from unprotected roles, including `everyone`, apply at their configured scopes.
- Selecting an `owner` assignment activates the owner override in its scope. Without
  the mode, an owner has only the permissions of their other roles, direct
  grants, and `everyone`. Thus an owner sees, joins, and reads a restricted
  room only while the mode is active, unless ordinary grants allow it.
- The activation lasts for 15 minutes and does not extend when the user takes
  an action.
- The user can deactivate the mode until its deadline, even if all protected role assignments have been removed.
- Expiry, logout, and session revocation deactivate the mode.
- The client updates effective server permissions from the activation or
  deactivation response. It keeps its resume cursor and mounted realtime
  projection. After resume, ConnectRPC resource reads update effective room
  permissions in place before catch-up completes.
- Rapid completed changes keep realtime delivery usable when the client is
  current. A newer change replaces pending recovery and waits for the latest
  effective permissions.
- At the 15-minute deadline, the server closes each affected realtime
  connection with a reconnect instruction. The resumed subscription replaces
  effective permissions with privileged mode inactive. The server does not
  write events that it authorized for the active mode after the deadline.
- The client reads rooms and room groups again after activation,
  deactivation, and expiry. Rooms that the owner override made visible appear
  or disappear.
- A successful activation or deactivation resume from a caught-up live
  connection reuses the response's effective viewer permissions. It reads only
  missing DM profiles and reloads timelines with changed message permissions.
  It does not refresh the cached user directory. Snapshots, expiry, and
  interrupted or failed recovery use the full current-value refresh.
- An owner can stay an explicit member of a room after the mode ends but lose
  read access. Explicit memberships do not change.
- Realtime delivery evaluates each session with its own mode state. Two
  sessions of one owner with different states receive different room events.
- Notifications are not bound to one session. They use the owner's view
  without the mode.
- When one connection of a session ends the mode, the other realtime
  connections of that session reconnect within one credential check interval.
- A call connection keeps the mode state of the request that issued its
  token. Other call participants cannot see which roles the user selected. After that deadline, the next call reconciliation applies ordinary
  RBAC to the owner.
- Asset URLs that Chatto issued during the mode stay usable until their access
  tickets expire.
- The event log records successful activation and explicit deactivation
  transitions. The activation entry includes the selected server roles, local assignments and fixed deadline. Automatic
  expiry does not add a second event because the deadline is already durable.
- Each connected server has independent state.
- Bot API keys keep their current direct permission behavior. Bots do not use
  privileged mode. Their owner ceiling uses current RBAC entitlement, independent
  of human session activation. A bot manager can grant permissions from the owner's protected roles even while privileged mode is off.
- The admin entry point remains visible to entitled users while the mode is
  inactive. Protected capabilities and actions remain unavailable.
- The Moderation page and its direct navigation link require effective server-wide
  `room.remove-member`. Deactivation or permission loss removes the direct link and closes
  an open Moderation page. Direct access shows an access-denied screen.
- A user can edit or delete their own message without privileged mode. Editing
  or deleting another user's message requires active `message.manage`.

System diagnostics require the selected server `owner` assignment.

## Design Decisions

### 1. Select protected roles

A user with effective `role.manage` can change **Require privileged mode** on a role. The setting is fixed on for `owner` and off for `everyone`. The built-in `admin` and `moderator` roles start protected. Custom roles start unprotected unless the creator enables protection. Existing custom roles start unprotected.

Role selection lets a user moderate a room while leaving broader administration or owner access inactive. Each permission check still uses the user's current assignments and the role's current settings.

Protection applies to a role at every scope. Every owner assignment requires
activation because each one overrides ordinary denials. Where the server
supports local assignments, the picker identifies each group, room and thread
separately. For example, selecting **Room owner** for #announcements leaves
**Server owner** and ownership of other rooms inactive. A thread selection
identifies both its room and its root message. The picker uses IDs for
unavailable names and never reads a message to label an assignment.

The user can select up to 64 entries in one scoped request. The server
accepts the complete selection or leaves the session unchanged. A role can
grant access if any assignment that covers the target is active or needs no
activation. Denials apply while the user holds the role in that scope.
The viewer shows the stored selection until the deadline, even when an
assignment is revoked. Each permission check uses current assignments.
Realtime delivery separates sessions by the complete selection. A call
keeps the selection of its issuing session until its original deadline.

### 2. Enforce the mode on the server

**Decision:** Effective request authorization checks the authenticated session
state. The client uses the returned effective grants only as UI hints.

**Why:** A hidden client action is not an authorization boundary. Other API
clients must follow the same rule.

**Tradeoff:** The legacy activation command selects all protected server assignments when it starts a window. A retry during a server-only window keeps the stored selection and deadline, even if the user’s assigned roles have changed.

A role-picker retry checks the current assignments again. If a picked role has been revoked, the retry returns `PERMISSION_DENIED` when another protected role is available or `FAILED_PRECONDITION` when none are available. The session keeps its original selection and deadline. The revoked role grants no permissions while it is unassigned, and the user can still deactivate privileged mode.

### 3. Use one fixed session window

**Decision:** One confirmation starts a fixed 15-minute window for the current
server session. Use does not extend it.

**Why:** The state is easy to understand and limits unattended authority.

**Tradeoff:** A long administration task can require another activation.

### 4. Gate the owner override

**Decision:** Privileged mode also gates the effective-owner override. Owners
keep their entitlement for discovery, delegation ceilings, and bot ceilings.

**Why:** Access to rooms that RBAC restricts is also assigned authority. An
owner must not read these rooms during ordinary use without an audited
activation. See ADR-105.

**Tradeoff:** On a fresh server, the first owner has only the `owner` role.
The announcements room denies root posts to `everyone`, so this owner must
activate the mode to post there, or receive a direct room allow or an allow through an unprotected role. MCP
tools cannot activate the mode, so they act without the owner override.

### 5. Keep runtime authority out of EVT

**Decision:** Activation is mutable runtime credential state. Minimal
activation and explicit deactivation facts are also written to EVT for audit.
These facts do not restore or change authority during replay.

**Why:** The state has the same lifecycle as the session and must disappear
with session revocation. Privileged domain actions already create their normal
audit facts.

**Tradeoff:** An EVT outage cannot prevent deactivation. If the runtime-state
change succeeds and the audit append fails, Chatto keeps the safer runtime
result and logs the audit failure.

### 6. Limit explicit permission refreshes

**Decision:** A successful resume after an explicit mode change reads rooms
and room groups and reuses viewer permissions from the mutation response.
It hydrates missing DM profiles and timelines with changed message permissions.
All other recovery paths keep the full current-value refresh.

**Why:** A permission change must not require reads for every cached user or
reload message history whose permissions did not change.

**Tradeoff:** This step keeps the reconnect. A transient change during its short
gap can remain stale until a later event or full recovery.

## Compatibility

- Servers that support local assignments advertise `scopedRoleAssignments`.
  Older clients see only server roles in the picker. A name selects only the
  server assignment. During a window with local selections, both legacy
  activation commands fail. End the window before changing the selection.
- The picker lists protected server and scoped assignments together.
  If any choice has a scope, the client sends the whole selection to
  `ActivatePrivilegedRoles` as assignments. It leaves the legacy names
  empty. It never retries a rejected selection as server roles.
- The viewer reports a role selection even when the list is empty. Older servers omit the selection. The client uses all-role activation only when the viewer omits the selection or the caller explicitly requests legacy activation.
- For a server-only selection clients send the chosen role names to `ActivatePrivilegedRoles`. Servers without this RPC reject the selection. Older replicas cannot use a selective activation to enable the owner override.
- All replicas must run the new authorization code before an operator relies
  on the gate.

## Related

- **ADRs:** ADR-040, ADR-052, ADR-079, ADR-081, ADR-087, ADR-096, ADR-105
- **FDRs:** FDR-001 (Roles & Permissions), FDR-004 (Message Editing &
  Deletion), FDR-021 (Admin Dashboard), FDR-023 (Authentication & Sessions),
  FDR-031 (Client–Server Compatibility Discovery), FDR-038 (Bot Accounts)
