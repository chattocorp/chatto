# FDR-017: Room Groups & Sidebar Layout

**Status:** Active
**Last reviewed:** 2026-12-21

## Overview

Channel rooms are organized into **room groups** — named, ordered containers that act as both a UI grouping concept (collapsible sections in the sidebar) and the primary permission scope for room-level permissions. Every public channel room belongs to exactly one group. DMs and conversations, which are private rooms without a group (ADR-134), sit outside the group system. Groups can also contain sidebar links: operator-managed links rendered in the same ordered sidebar section as rooms.

## Behavior

- In the mobile drawer layout, swipes that start within 24 CSS pixels of either
  physical viewport edge do not open or close the sidebar. This leaves edge
  gestures available to the browser and prevents the menu from appearing during
  iOS Back navigation. The rule applies in both text directions. Start a menu
  swipe farther inside the page, or use the menu button.
- While the mobile sidebar closes, its backdrop blocks taps on messages and
  images until the sidebar disappears.
- Sidebar navigation rows have a minimum height of 48 px on touch-capable
  devices, including wide windows and devices with a mouse. This makes room
  selection easier without larger text or icons. Mouse-only devices keep
  compact rows. Long lists scroll so all rooms remain reachable.
- Collapsible sidebar sections slide their content in and out, including
  drag-enabled rows and footer controls. Highlighted rows remain visible when
  required. Reduced-motion preferences disable spatial animation.

- The sidebar shows `room.list`-visible channel rooms and sidebar links grouped under their group's name in operator-defined order. Groups can be collapsed or expanded. A group is a sidebar section only when the viewer has something in it: a joined room, a room invitation, the current room, or a sidebar link. A viewer with effective group `room.manage` sees the group and its actions also when it is empty for them. A group where the viewer can only create rooms is not a section until the viewer joins one of its rooms. The room directory shows that group (see below).
- **Rooms** — the sidebar has a permanent **Rooms** entry under **Overview**. It opens the room directory at `/chat/{server}/rooms` ([#4026](https://github.com/chattocorp/chatto/issues/4026)). The server Overview shows a short list of rooms to join and links to the room directory (FDR-061). The room directory lists the visible rooms of each room group, with search and a membership filter: **All** (the default), **Joined** or **Not joined**. With the filter, a room stays in place in the **All** view when the viewer joins or leaves it.
- **Group panels** — each room group is a panel. The panel header shows the group name, the number of rooms that match, **Join all** when the group has a room that the viewer can join and has not joined, and **New room** when the viewer has `room.create` in the group. The directory shows a group when it has rooms that match. A group where the viewer has `room.create` also shows with an empty panel under **All** and **Not joined**, so a member can create a room in a group that is not a sidebar section for them. Under **Joined**, that empty panel is hidden. An empty panel says that the group has no rooms yet. With search text that is a valid room name, it says that **New room** uses the search text as the room name. With other search text, it says that no rooms match. While the directory loads, it shows a loading indicator, not the empty text.
- **Room rows** — each room is a row with its icon, its name, a **New** dot for a room created in the last seven days that the viewer has not joined, its description, its member count and its status. A Universal room shows "Everyone" in place of a count. A row without a known count shows none. A click or Enter on any row opens the room. Opening does not join the room or a call. A non-member sees the join preview, or the access-denied state when `room.join` is denied ([FDR-019](FDR-019-room-lifecycle.md)). A row with an invitation opens the invitation screen. **Join** in the row joins in place and does not open the room. The status control and the restricted-access help are separate controls from the row link. A joined row shows **Joined**, which turns into **Leave** on hover or focus. A Universal room shows a static **Joined**, because members cannot leave it. After a confirmed **Leave**, focus returns to the row's **Join**. If the row is gone, focus moves to the search field. Rows are sorted by name.
- **New room in the directory** — the group panel's **New room** opens the dialog for that group (FDR-019). The directory toolbar also has a **New room** button. With one group where the viewer has `room.create`, the button opens the dialog for that group. With more than one, it opens a menu with one item for each group, in directory order. Both use the search text as the proposed name if it is a valid room name. Otherwise, the dialog opens with an empty name and shows no error. A viewer without `room.create` in any group sees no **New room** action.
- Authorized viewers manage the layout where they use it. Group headers provide actions to create rooms and links, open group settings, or delete an empty group. Room and link rows provide their applicable settings, edit, archive, and delete actions. Server-wide room managers can create a group from a compact control after the last room group.
- A group header shows a permanent **+** button when the viewer can create a room or manage the group. When only one action is permitted, the button starts it directly: **New room** (`room.create`) or **New link** (group `room.manage`). When both are permitted, it opens a small menu with both actions. The button also works when the group is collapsed. The controls and open creation menu update when group permissions change, including when privileged mode is enabled or disabled. Each action creates its entry in that group. The header context menu keeps the creation and management actions.
- Explicit drag handles let authorized viewers reorder groups and move room or link entries within or between groups. Each drag handle fades in over the leading row icon on hover or focus. Touch-only devices have a coarse pointer and no hover input. These devices show no drag handles in the sidebar. A swipe that starts on a row icon scrolls the list. A tap on a group chevron collapses or expands the group. On these devices, server-wide room managers reorder the layout in **Server Admin → Rooms**.
- Configured room groups, the alphabetical fallback used before a layout exists, and the Direct Messages section share the same sidebar heading, spacing, and collapse/expand interaction. This presentation does not make Direct Messages an operator-managed room group.
- When a channel room or DM becomes current, its sidebar row scrolls into view
  if the row exists. An already visible row stays in place. A closed sidebar
  stays closed; the mobile drawer is positioned for its next opening, while a
  hidden desktop sidebar waits until it opens.
- ConnectRPC `RoomDirectoryService.ListRoomGroups` exposes the same ordered sidebar structure for protobuf-first clients, filtering room entries to non-archived channel rooms visible to the viewer, preserving sidebar links, and reporting effective `room.create` and `room.manage` group capabilities in viewer state.
- Unjoined channel rooms are hidden by default in each expanded group. A compact "+ N more" row at the end of the group reveals them in their configured order. Select "Show less" to hide them again. The control appears even when only one unjoined room remains. Joined rooms, sidebar links, and the current room stay visible. The same rule applies to the alphabetical fallback. Expansion is independent for each group and resets when the sidebar is remounted. This control does not contact an external service.
- Joined channel rooms behave as normal navigation entries. Listable channel rooms the viewer has not joined yet are shown slightly faded; selecting a joinable room asks for confirmation before joining, while selecting a non-joinable room explains that access is not currently available.
- Channel and group-DM sidebar rows expose a conversation menu with **Copy room link** and a final
  **Copy Room ID** action. A one-to-one DM opens the other participant's user
  menu; a self-DM opens the current user's menu. These user menus offer
  **Copy User ID**, with no room actions (FDR-007). If participant data is not
  ready, the row keeps the conversation menu. Successful copies are confirmed;
  clipboard failures report an error. Joined channels offer unread and leave
  actions where applicable. Non-member channels offer **Join**, disabled when
  the viewer lacks `room.join`. Effective room `room.manage` holders also
  receive a settings action for channel rooms.
- **Copy room link** copies a full URL on the server that owns the room, including
  its scheme and port. It does not use the frontend's address. The link does
  not grant access or join the recipient to the room. When selected in a
  message, a link to a known server opens in the current client. Unknown
  servers open externally; the client does not probe them or add them.
- The room-layout overview remains available as a management fallback while the sidebar gains feature parity. Resource settings pages remain the place for group metadata and permission matrices.
- Room-group settings use General and Permissions tabs with separate URLs.
  General contains the name and description form. Permissions contains the
  group permission matrix. Viewers who can manage permissions but cannot
  change group settings go directly to Permissions and do not see General.
  Leaving General with unsaved changes requires confirmation, including when
  switching tabs. Cancelling navigation keeps the draft.
- Group names are limited to 80 bytes; group descriptions are limited to 500 bytes.
- Every public channel room belongs to exactly one group. There's no "uncategorized" branch: creating a public room requires a group. A private room without a group is a conversation, and the sidebar shows it with the DMs ([ADR-134](../adr/ADR-134-conversations-are-private-rooms-without-a-group.md)). A conversation never goes back out of a group after a manager moves it into one.
- Sidebar links belong to exactly one group, carry a label and either an absolute `http`/`https` URL or a server-local path starting with `/`, and are visible to authenticated users who can see the server sidebar. The create and edit forms add `https://` when an operator enters a host name without a scheme.
- Sidebar links and links in rendered Markdown use the same navigation rule.
  Links under `/chat/<server>` on registered server hostnames are rewritten to local
  routes. The segment after `/chat/` selects the destination server; `-` selects
  the linked server. The destination must also be registered. Other web links
  open externally, including non-chat paths on registered servers. Server-local
  sidebar paths resolve against the active server before this rule is applied.
  Preview cards and the composer's Open link action use the same rule. Clicks
  use the current server catalogue, including middle-clicks. Message previews
  still require a valid message URL; general navigation also accepts overview,
  search, settings, and other Chatto routes.
- A freshly bootstrapped server has a group named "Lobby" containing the auto-created `announcements` and `general` rooms. Operators can rename, reorder, or replace it like any other group. When an operator deletes all groups, the server creates "Lobby" again.
- Conversations are private rooms without a room group (ADR-134). The sidebar lists them with the DMs, not in a group section. A member who can start DMs sees a **New conversation** action in the header of that section.
- Deleting a group is rejected while rooms or sidebar links still live in it. Operators move or delete its contents first.
- Moving a room between groups requires `room.manage` in both the source and the target group (the room's effective ACL changes overnight).
- Creating, editing, moving, deleting, or reordering sidebar links requires `room.manage` for the affected group. Moving a sidebar link between groups requires `room.manage` in both the source and target groups, matching room moves.
- Room-scope permissions (`message.post`, `room.join`, `message.react`, etc.) can be configured per group, with per-room overrides on top.
- Management-authorized group metadata reads are distinct from the user-facing room directory: `room.manage` and `role.manage` holders can load the selected group's settings even when they do not otherwise have room visibility. This read omits the group's ordered room/link entries so role permission managers do not gain private-room visibility through the settings page.

## Design Decisions

### 1. The room group is the primary permission container

**Decision:** Room-scope permissions are configured at the group level by default. A per-room override only changes the (role, permission) pairs explicitly overridden; everything else inherits from the group.
**Why:** Operators think in terms of room categories — "Engineering rooms work like X; off-topic rooms work like Y". Configuring permissions per category matches that mental model. Channel-centric ACLs (Discord-style) outperformed alternatives like ReBAC for chat's flat-ish structure. See ADR-031.
**Tradeoff:** A global tweak now requires editing every group. The admin UI surfaces an "apply to all groups" affordance to keep this ergonomic.

### 2. Per-room overrides are sparse, not full configurations

**Decision:** A room's permission config stores only the (subject, permission) pairs that differ from its group. For that same subject, a room decision replaces the group and server value; everything else inherits independently.
**Why:** Storing a full copy per room would multiply KV entries and make group-level tweaks awkward (every room would need to be touched). Sparse overrides keep the model both compact and operator-friendly.
**Tradeoff:** The permission resolver has to walk the inheritance chain (room → group → server) once per direct user or named role. Acceptable; the chain is short and cached.

### 3. Server scope cascades as a global default

**Decision:** When a subject's permission isn't decided at group or room scope, the resolver falls back to that subject's server decision. `everyone` supplies the scoped baseline: a named allow overrides an `everyone` deny only at the same or a nearer scope. This gives operators a single global default while letting a room/group baseline contain less-specific grants.
**Why:** Without server-scope cascade, every group would need a full set of grants from scratch — a worse onboarding experience and a worse story for DMs (which aren't in any group). The cascade restores a sensible default tier. See ADR-031.
**Tradeoff:** The ADR's headline "groups are the permission container" is slightly softer than it sounded — server scope still matters as a backstop. In practice operators rarely need to think about server scope unless they want a global default different from the seed.

### 4. Group deletion is non-cascading

**Decision:** A group with rooms or sidebar links in it can't be deleted. Operators must move every sidebar item out first.
**Why:** Cascading delete would be silent data loss in disguise — the operator might not realize rooms were tied to the group they're discarding. Forcing an explicit move makes the operator's intent unambiguous.
**Tradeoff:** A bit more UI work to "drain" a group before removing it. Worth it for the safety.

### 5. Moves require authorization in both ends

**Decision:** Moving a room or sidebar link from group A to group B requires `room.manage` in _both_ A and B. The UI previews affected users before confirming room moves.
**Why:** Moving across groups changes the effective permission set for everyone using the room. An admin authorized only in A shouldn't be able to dump rooms into B and grant a different audience access. Requiring both ends makes the privilege boundary symmetric.
**Tradeoff:** Operators with split responsibilities (group-of-groups admins) can't unilaterally rebalance — they need authorization on both sides. Considered correct: the operation is consequential. The write path uses a room-group projection snapshot plus `evt.group.>` OCC so concurrent moves retry from the current source group before appending the remove/add batch. User-authorized group and layout mutations validate stable request-time authorization inputs before the domain append.

### 6. Sidebar links extend the existing group aggregate

**Decision:** Sidebar links are group-owned entries persisted as durable `evt.group.{groupId}.{eventType}` facts alongside room add/remove/reorder facts.
**Why:** The sidebar already reads group membership and order from the group aggregate. Keeping external links in that aggregate gives one ordered list of sidebar items without introducing a second layout store or a parallel permission model.
**Tradeoff:** A group reorder now talks about mixed sidebar entries rather than room IDs alone. The public API keeps room-specific operations and mixed-entry operations explicit for link-aware clients.

### 7. DMs are outside the group system

**Decision:** DM rooms do not belong to any group. Membership is mandatory, and the singleton DM permission scope controls all `message.*` operations. Room and group permissions do not apply. Group concepts do not apply.
**Why:** DMs don't fit a "category of rooms" model — every DM is its own conversation. Trying to retrofit groups onto DMs would either need a synthetic "DMs" group (privilege concentration risk) or per-DM groups (meaningless). See ADR-031 and ADR-037.
**Tradeoff:** DMs use one application-wide permission tier instead of room groups or per-DM overrides. The sidebar presents them like the other collapsible navigation sections for consistency, but that visual treatment must not imply group settings or group-scoped permissions.

### 8. Sidebar entries follow room.list; sections follow membership

**Decision:** Channel-room sidebar entries are based on `room.list` visibility and room-group layout, while membership controls which rooms appear before the viewer selects "+ N more". A group becomes a section only when the viewer has a joined room, an invitation, the current room, or a sidebar link in it, or manages the group.
**Why:** Operators configure the sidebar through room groups. The count keeps rooms discoverable before users join them and keeps the default sidebar short. A group where every member can create rooms would otherwise show every member all public rooms in it. Membership-based sections need no group setting; per-member sidebar customization can later replace this default.
**Tradeoff:** The sidebar can show rooms the viewer cannot enter yet. Those rows need clear affordances so discovery does not look like broken navigation. Rooms in a group where the viewer has joined no room are not in the sidebar. The viewer finds them in the room directory, and the sidebar empty state links to it.

### 9. Room directory reads are available over ConnectRPC

**Decision:** `RoomDirectoryService` is the protobuf-first read surface for room navigation: non-archived visible room lists, ordered room groups, mixed sidebar items, per-room viewer capability state, and the group join-all command.
**Why:** Clients need room/sidebar data around lifecycle commands. Keeping the directory read model in ConnectRPC lets clients render navigation and action affordances through one protobuf API surface.
**Tradeoff:** The service owns the room/sidebar visibility contract directly, so changes to room visibility must update the ConnectRPC mapping and tests.

### 10. Lightweight layout management stays in the sidebar

**Decision:** Creation, removal, and ordering actions live next to the affected room group, room, or sidebar link. Detailed metadata and permission settings remain on resource pages in the management area. The room-layout overview remains available during the transition.
**Why:** Operators can adjust the navigation structure without leaving the navigation context. The split also keeps complex forms out of the narrow sidebar.
**Tradeoff:** The permanent creation button uses space in each group header so users can find it. Drag handles appear on hover or focus. Touch-only devices have no drag handles in the sidebar. The drag library blocks scrolling for each touch that starts on a handle, and each managed row has a handle. Relative move commands preserve entries that the caller cannot see, so a filtered sidebar cannot remove hidden rooms from the authoritative layout.

### 11. Structural changes commit all authoritative facts together

**Decision:** Room creation commits the room and its initial group membership in
one atomic EVT batch. Room deletion commits the room tombstone and group removal
in one batch. Group creation and deletion commit the lifecycle fact and the
resulting global group order in one batch. Each retry rebuilds the batch from
current projections and guards every state boundary that it used.
**Why:** A process failure between separate writes can leave a room without a
group or leave a deleted group in the authoritative order. Reconciliation can
hide an incomplete state, but it cannot add the missing durable fact to EVT.
**Tradeoff:** These commands can repeat their authorization read when an input
changes during the decision. They can retry the complete command when a
concurrent room, group, or layout change advances a domain OCC boundary. See
ADR-086 and ADR-087.

## Permissions

- `room.create` — configured per group (or at server scope as a default).
- Server-scope `room.manage` — create and globally reorder room groups.
- Effective group `room.manage` — edit or delete a group and manage its sidebar entries; required in both source and target groups when moving a room or link.
- `role.manage` — configure role permission decisions at group scope without granting authority to change the group's general settings.
- `room.list` — controls whether a channel room appears in the sidebar and room directory for non-members.
- `room.join` — controls whether a non-member can join a visible channel room directly.
- All channel-room-scope permissions (`message.post`, `room.join`, etc.) are configurable per group with per-room overrides.

## Open Questions

- A later group design can give the panel header of a room group a banner, an icon and an accent color, and can show a custom room icon in the fixed icon slot of each row. These places are reserved. The UI shows nothing for them now.

- Touch-only devices have no sidebar drag handles. A viewer with group `room.manage` but not server-wide `room.manage` cannot open **Server Admin → Rooms**. This viewer cannot reorder the layout on a touch-only device. Move commands in the row and group context menus can close this gap.

## Related

- **ADRs:** ADR-031 (room-group-centric ACL), ADR-132 (room-group assignments as replacements), ADR-037 (DM access via membership), ADR-040 (permission-only RBAC with owner override), ADR-052 (subject-specific RBAC with an everyone baseline), ADR-086 (atomic room-layout structural mutations), ADR-087 (request-time authorization with aggregate OCC), [ADR-115](../adr/ADR-115-in-process-domain-services.md) (in-process domain services), ADR-134 (conversations without a room group)
- **FDRs:** FDR-001 (Roles & Permissions), FDR-007 (Direct Messages), FDR-019 (Room Lifecycle), FDR-061 (Server Overview)
