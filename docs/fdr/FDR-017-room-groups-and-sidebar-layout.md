# FDR-017: Room Groups & Sidebar Layout

**Status:** Active
**Last reviewed:** 2026-12-27

## Overview

Channel rooms are organized into **room groups** — named, ordered containers that act as both a UI grouping concept (collapsible sections in the sidebar) and the primary permission scope for room-level permissions. Every public channel room belongs to exactly one group. DMs and conversations, which are private rooms without a group (ADR-134), sit outside the group system. Groups can also contain sidebar links: operator-managed links rendered in the same ordered sidebar section as rooms.

## Behavior

- In the mobile drawer layout, swipes that start within 24 CSS pixels of either
  physical viewport edge do not open or close the sidebar. This leaves edge
  gestures available to the browser and prevents the menu from appearing during
  iOS Back navigation. The rule applies in both text directions. Start a menu
  swipe farther inside the page, or use the menu button.
- While the mobile sidebar is open, you can scroll it without closing the
  thread underneath. The covered content cannot receive keyboard focus.
  Escape closes the drawer and returns focus to its toggle. A menu or dialog
  above the drawer receives Escape first.
- If the system cancels a swipe, the drawer returns to its previous position.
  A pause before release stops a flick.
- While the mobile sidebar closes, its backdrop blocks taps on messages and
  images. A tap that starts during this time stays blocked even if you lift
  your finger after the sidebar disappears.
- Single-line sidebar navigation rows are 32 px high on all devices.
  Long lists scroll so all rooms remain reachable.
- Collapsible sidebar sections slide their content in and out, including
  footer controls. Highlighted rows remain visible when
  required. Reduced-motion preferences disable spatial animation.

- The sidebar shows `room.list`-visible channel rooms and sidebar links grouped under their group's name in operator-defined order. Groups can be collapsed or expanded. A group is a sidebar section only when the viewer has something in it: a joined room, a room invitation, the current room, or a sidebar link. The same rule applies to all viewers: a permission to manage a group or to create rooms in it does not make the group a section. The room directory shows that group (see below).
- **Rooms** — the sidebar has a permanent **Rooms** entry under **Overview**. It opens the room directory at `/chat/{server}/rooms` ([#4026](https://github.com/chattocorp/chatto/issues/4026)). The server Overview shows a short list of rooms to join and links to the room directory (FDR-061). The room directory lists the visible rooms of each room group, with search and a membership filter: **All** (the default), **Joined** or **Not joined**. A room that the viewer joins or leaves on this page keeps its place with its new status, also under **Joined** and **Not joined**, until the search text or the filter changes or a new visit starts. Back and Forward keep these rows in place for that visit (see **Return to the directory**). A room that the viewer can no longer see, or that is archived, does not stay.
- **Group panels** — each room group is a panel. Without search text, the directory shows these panels. The panel header shows the group name, the number of rooms shown, a **Group settings** button when the viewer has `room.manage` in the group, **Join all** (see below), and **New room** when the viewer has `room.create` in the group. The directory shows a group when it has rooms that the filter includes. A group where the viewer has `room.create` or `room.manage` also shows with an empty panel under **All** and **Not joined**. Thus a viewer can create rooms in a group, or manage it, when it is not a sidebar section for them. Under **Joined**, that empty panel is hidden. An empty panel says that the group has no rooms yet. While the directory loads, it shows a loading indicator, not the empty text.
- **Room rows** — each room is a row with its icon, its name, a **New** dot for a room created in the last seven days that the viewer has not joined, its description, its member count and its status. A Universal room shows "Everyone" in place of a count. A row without a known count shows none. A click or Enter on any row opens the room. Opening does not join the room or a call. A non-member sees the join preview, or the access-denied state when `room.join` is denied ([FDR-019](FDR-019-room-lifecycle.md)). A row with an invitation opens the invitation screen. **Join** in the row joins in place and does not open the room. The status control and the restricted-access help are separate controls from the row link. A joined row shows **Joined**, which turns into **Leave** on hover or focus. A Universal room shows a static **Joined**, because members cannot leave it. After a confirmed **Leave**, focus returns to the row's **Join**. If the row is gone, focus moves to the search field. In a group panel, rows are sorted by name.
- **Search results** — with search text, one **Results** list replaces the group panels. It shows the number of results, and each row also shows the group of the room. The search uses the room name, the group name and the description. Each word of the search text must be in one of these fields, in any order. Case, accents, a `#` at the start, and the difference between hyphens, underscores and spaces do not matter. The search does not correct typing errors. The best match comes first: the exact name, a name that starts with the search text, a name with words that start with the search words, a name that contains them, then matches that need the group name, then matches that need the description. Rooms with the same rank are sorted by name. The matching text is underlined. If a description that is needed for the match has its match far from the start, the row shows the description from the matching word. In a very narrow list, a row shows its description only if the match needs it. Conversations and archived rooms are not in the results. Text without a letter, number or symbol, such as `#` or `-`, is not a search.
- **No results** — the page says that no rooms match. If only the membership filter hides the matches, **Search all rooms** changes the filter to **All**. The clear button and Escape in the search field remove the text and keep focus in the field. After the viewer changes the search text or the filter during a search, or arrives with **Show all results in Rooms** from the quick switcher (FDR-015), screen readers get one announcement with the number of rooms or the empty text. Live changes to the rooms are not announced.
- **Join all** — a group panel shows **Join all** with the number of rooms when the viewer can join two or more of its rooms with **Join**. Invitations, Universal rooms and restricted rooms do not count. The button does not show during a search or under **Joined**. For more than five rooms, a dialog asks for confirmation. The server joins only rooms that the directory shows to the viewer with **Join**: the viewer needs `room.list` and `room.join`. An older server ignores `room.list`, so it can also join a room that the directory does not show. If a join fails, the rooms joined before it stay joined, and the message asks the viewer to check them. `RoomService.JoinRoom` with a room ID does not need `room.list`.
- **Return to the directory** — Back and Forward restore the search text, the filter, the scroll position, the rows kept in place and the focused room of that visit. If the room data is ready, the first frame that shows the list already has the saved rows at the saved position. Otherwise, the page restores them when the data is ready. If the focused room is no longer in the list, for example because it was archived, focus moves to the search field. Focus does not move if another element already has it. A new visit, for example from the sidebar **Rooms** entry, starts with an empty search under **All** and does not focus the search field. **Show all results in Rooms** in the quick switcher (FDR-015) also starts a new visit, but with its search text. It then focuses the search field, except on touch devices. Back returns to the earlier visit. The browser keeps up to 20 visits for each server in memory only. The app saves a visit when the viewer navigates away in the app. A visit uses one place, also when the app saves it more than once. The history entry keeps only a random key for the visit. The search text is not in the URL or in browser storage. A reload, a logout or a different account removes it.
- **New room in the directory** — the group panel's **New room** opens the dialog for that group (FDR-019). The directory toolbar also has a **New room** button. With one group where the viewer has `room.create`, the button opens the dialog for that group. With more than one, it opens a menu with one item for each group, in directory order. During a search under **All** or **Not joined**, **New room “…”** names the search text. It is below the results, or below the empty text when there are no results. It shows when the text is a valid room name and the directory shows no public room with an equal name. This check uses the server's rule for public room names (FDR-019), not the search rule: `Straße` and `strasse` are equal, but `Café` and `cafe` are different. It selects the group in the same way as the toolbar button. A public room that the directory does not show, for example an archived room, can still have the name. The server then rejects the name (FDR-019). The toolbar button also proposes the search text if it is a valid room name. Otherwise, the dialog opens with an empty name and shows no error. A viewer without `room.create` in any group sees no **New room** action.
- **Layout tab** — viewers with `room.manage` in a group edit its layout on the **Layout** tab of the group settings, at `/chat/{server}/manage/room-groups/{group}/layout`. The panel **Rooms and links** shows the group's active rooms and sidebar links in sidebar order. Its actions are **New link** and, with `room.create`, **New room**. The row menu has **Move up**, **Move down** and **Move to group…**. It also has edit and archive commands for a room that the viewer can manage, and edit and delete commands for a link.
- **Order and moves** — each row has a drag handle that works with a mouse or touch. A swipe outside the handle scrolls the page. With the keyboard, Space or Enter on the handle picks up the row, the up and down arrows move it, Space or Enter drops it, and Escape cancels. Each change saves immediately. One drop sends one move, relative to the next visible row. If the manager opens a different page of the same server, completed drops still save while the manager keeps `room.manage` in the group. If the manager opens the Layout tab of the group again before these drops are saved, the tab shows a loading indicator until they finish. If the manager opens a different server, drops that wait for an earlier save are discarded. An unfinished drag does not save. If a different manager removes the item during a drag, the drag is cancelled and a message says why. If a save fails, the tab shows the server's order again and an error.
- **Move to group…** — the dialog lists only other groups where the viewer has `room.manage`. Without such a group, the command does not show. The item goes to the end of the new group. For a room, the dialog says that the permissions of the new group apply, so different people may be able to see or join it.
- **Archived rooms** — the Layout tab has an **Archived** panel only when the group has archived rooms. A viewer who can manage a room unarchives it there. Archived rooms can also move to a different group.
- **All rooms of the group** — the Layout tab shows every room of the group to each viewer with `room.manage` in the group, also when they have it only in that group. This includes private rooms that they are not a member of. A room where `room.manage` is denied to the viewer stays in the list and can move, but has no edit, archive or unarchive commands ([FDR-019](FDR-019-room-lifecycle.md), Decision 20). When a different manager renames or archives a private room that the viewer is not a member of, an open tab shows the change at its next read, for example when the window gets focus. An older server does not have the complete read. There, a viewer who has `room.manage` only in the group sees the rooms that their own room list shows. A server-wide manager still sees all rooms, but a room has edit, archive or unarchive commands only when the viewer's own room list confirms that they can manage it.
- **Server Admin → Rooms** — server-wide holders of `room.manage` change the order of the groups here, create groups and delete empty groups. The list uses the same handle, keyboard and menu commands as the Layout tab, and saves immediately. Each row shows the number of rooms, links and archived rooms, and opens the group's Layout tab.
- **No layout tools in the sidebar** — the sidebar has no drag handles, no **New group** and no commands to edit links. The group header menu opens **Group settings** for viewers with `room.manage`. It opens the General tab. Room rows keep their settings and archive commands. On servers that advertise `scopedRoleAssignments`, a viewer with only local `role.assign` can open **Roles** directly from the room or group menu.
- A group header shows a permanent **+** button when the viewer has `room.create` in the group. It opens the **New room** dialog for that group, also when the group is collapsed. The button follows permission changes, including when privileged mode is enabled or disabled.
- Configured room groups, the alphabetical fallback used before a layout exists, and the Direct Messages section share the same sidebar heading, spacing, and collapse/expand interaction. This presentation does not make Direct Messages an operator-managed room group.
- When a channel room or DM becomes current, its sidebar row scrolls into view
  if the row exists. An already visible row stays in place. A closed sidebar
  stays closed; the mobile drawer is positioned for its next opening, while a
  hidden desktop sidebar waits until it opens.
- ConnectRPC `RoomDirectoryService.ListRoomGroups` exposes the same ordered sidebar structure for protobuf-first clients, filtering room entries to non-archived channel rooms visible to the viewer, preserving sidebar links, and reporting effective `room.create` and `room.manage` group capabilities in viewer state. With local assignments enabled, groups and grouped channel rooms also report `role.assign`.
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
- Room-group settings use General, Layout and Permissions tabs with separate
  URLs. General contains the name and description form and **Delete group**.
  Permissions contains the group permission matrix. General and Layout require
  `room.manage` in the group. Viewers who have only `role.manage` go directly
  to Permissions. On servers with local assignments, **Roles** has a separate
  URL. A viewer with `role.assign` at that target can use it without access
  to the other tabs. Role managers can inspect permissions there (FDR-024).
  Leaving General with unsaved changes requires confirmation, including when
  switching tabs. Cancelling navigation keeps the draft.
- Group names are limited to 80 bytes; group descriptions are limited to 500 bytes.
- Every public channel room belongs to exactly one group. There's no "uncategorized" branch: creating a public room requires a group. A private room without a group is a conversation, and the sidebar shows it with the DMs ([ADR-134](../adr/ADR-134-conversations-are-private-rooms-without-a-group.md)). A conversation never goes back out of a group after a manager moves it into one.
- Sidebar links belong to exactly one group, carry a label and either an absolute `http`/`https` URL or a server-local path starting with `/`, and are visible to authenticated users who can see the server sidebar. The create and edit forms add `https://` when an operator enters a host name without a scheme. The forms trim both fields and check them before submission. The label must contain text and fit in 80 UTF-8 bytes. The URL, including any added scheme, must fit in 2048 UTF-8 bytes. The forms also reject addresses that the browser cannot parse, even if the server accepts them. An error appears under the affected field and prevents saving until the operator corrects it.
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
- Deleting a group is rejected while rooms, also archived rooms, or sidebar links still live in it. Operators move or delete its contents first. **Delete group** is in the General tab and in **Server Admin → Rooms**. It is disabled while the page shows an item in the group, also a private or archived room. If the group has an item that the page does not show, for example an item that was just added, the server rejects the deletion. The same applies to a reference to a deleted room that a version before [ADR-086](../adr/ADR-086-atomic-room-layout-structural-mutations.md) left in the group: the group looks empty, but the server rejects the deletion until it removes the reference at a start (Decision 11). Both pages then say that the group still has items and that some of them may not be visible to the viewer. In the General tab, the confirmation stays open until the page shows an item.
- Moving a room between groups requires `room.manage` in both the source and the target group (the room's effective ACL changes overnight).
- Creating, editing, moving, deleting, or reordering sidebar links requires `room.manage` for the affected group. Moving a sidebar link between groups requires `room.manage` in both the source and target groups, matching room moves.
- Room-scope permissions (`message.post`, `room.join`, `message.react`, etc.) can be configured per group, with per-room overrides on top.
- Management-authorized group metadata reads are distinct from the user-facing room directory: `room.manage` and `role.manage` holders can load the selected group's settings even when they do not otherwise have room visibility. This read omits the group's ordered room/link entries, so a viewer who has only `role.manage` does not get the group's layout from it. That viewer sees the names of the rooms that are not archived, also private rooms, in the role permission matrix (FDR-001), and can read the metadata of each room by its ID (FDR-019, Decision 20). `room.manage` in a group includes the metadata of all rooms in the group, also private and archived rooms, through the management API. `AdminRoomLayoutService.GetRoomGroupLayout` returns the complete layout of one group in its stored order. It requires effective `room.manage` in the group. `role.manage`, membership or a grant on one room is not sufficient. For each room, it says if the viewer can manage that room. It gives no member list or member count. It omits references to rooms that no longer exist. The read does not repair them. The server removes confirmed references at start (Decision 11). Any other inconsistent entry fails the read. The layout responses do not filter rooms by a room-level deny of `room.manage`: the room keeps its place, and a manager of the group can still reorder it or move it to another group that they manage (FDR-019, Decision 20).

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

**Decision:** Moving a room or sidebar link from group A to group B requires `room.manage` in _both_ A and B. Before a room move, the UI says that the permissions of the new group apply. It does not list the affected users.
**Why:** Moving across groups changes the effective permission set for everyone using the room. An admin authorized only in A shouldn't be able to dump rooms into B and grant a different audience access. Requiring both ends makes the privilege boundary symmetric.
**Tradeoff:** Operators with split responsibilities (group-of-groups admins) can't unilaterally rebalance — they need authorization on both sides. Considered correct: the operation is consequential. The manager must know the permissions of the target group, because the UI does not show who gains or loses access. The write path uses a room-group projection snapshot plus `evt.group.>` OCC so concurrent moves retry from the current source group before appending the remove/add batch. User-authorized group and layout mutations validate stable request-time authorization inputs before the domain append.

### 6. Sidebar links extend the existing group aggregate

**Decision:** Sidebar links are group-owned entries persisted as durable `evt.group.{groupId}.{eventType}` facts alongside room add/remove/reorder facts.
**Why:** The sidebar already reads group membership and order from the group aggregate. Keeping external links in that aggregate gives one ordered list of sidebar items without introducing a second layout store or a parallel permission model.
**Tradeoff:** A group reorder now talks about mixed sidebar entries rather than room IDs alone. The public API keeps room-specific operations and mixed-entry operations explicit for link-aware clients.

### 7. DMs are outside the group system

**Decision:** DM rooms do not belong to any group. Membership is mandatory, and the singleton DM permission scope controls all `message.*` operations. Room and group permissions do not apply. Group concepts do not apply.
**Why:** DMs don't fit a "category of rooms" model — every DM is its own conversation. Trying to retrofit groups onto DMs would either need a synthetic "DMs" group (privilege concentration risk) or per-DM groups (meaningless). See ADR-031 and ADR-037.
**Tradeoff:** DMs use one application-wide permission tier instead of room groups or per-DM overrides. The sidebar presents them like the other collapsible navigation sections for consistency, but that visual treatment must not imply group settings or group-scoped permissions.

### 8. Sidebar entries follow room.list; sections follow membership

**Decision:** Channel-room sidebar entries are based on `room.list` visibility and room-group layout, while membership controls which rooms appear before the viewer selects "+ N more". A group becomes a section only when the viewer has a joined room, an invitation, the current room, or a sidebar link in it. Managing a group does not make it a section.
**Why:** Operators configure the sidebar through room groups. The count keeps rooms discoverable before users join them and keeps the default sidebar short. A group where every member can create rooms would otherwise show every member all public rooms in it. Membership-based sections need no group setting; per-member sidebar customization can later replace this default. The sidebar is the member's own view, so managers and members follow the same rule.
**Tradeoff:** The sidebar can show rooms the viewer cannot enter yet. Those rows need clear affordances so discovery does not look like broken navigation. Rooms in a group where the viewer has joined no room are not in the sidebar. The viewer finds them in the room directory, and the sidebar empty state links to it. The same applies to a manager of an empty group: **Group settings** in the room directory opens its settings.

### 9. Room directory reads are available over ConnectRPC

**Decision:** `RoomDirectoryService` is the protobuf-first read surface for room navigation: non-archived visible room lists, ordered room groups, mixed sidebar items, per-room viewer capability state, and the group join-all command.
**Why:** Clients need room/sidebar data around lifecycle commands. Keeping the directory read model in ConnectRPC lets clients render navigation and action affordances through one protobuf API surface.
**Tradeoff:** The service owns the room/sidebar visibility contract directly, so changes to room visibility must update the ConnectRPC mapping and tests.

### 10. Managers edit the layout on the group's page, not in the sidebar

**Decision:** The Layout tab of a room group owns the order, creation and moves of its rooms and links. **Server Admin → Rooms** owns the order, creation and deletion of groups. The sidebar has no layout tools. Order and structure save immediately, as relative moves.
**Why:** The sidebar is the member's own view, and per-member customization can follow. A drag in the sidebar must not mean "for me" and "for everyone". A manager must also not edit the layout from a view that members do not see. The Layout tab works for managers without server-wide `room.manage` and on touch-only devices. A relative move changes the position of one item only. An out-of-date or incomplete list thus cannot remove or reorder other items.
**Tradeoff:** Managers leave the sidebar to change it. A manager of a group that is not a section in their sidebar must open it from the room directory. Because one drop saves at once, there is no draft of a new order to review or discard.

### 11. Structural changes commit all authoritative facts together

**Decision:** Room creation commits the room and its initial group membership in
one atomic EVT batch. Room deletion commits the room tombstone and group removal
in one batch. Group creation and deletion commit the lifecycle fact and the
resulting global group order in one batch. Each retry rebuilds the batch from
current projections and guards every state boundary that it used.
**Why:** A process failure between separate writes can leave a room without a
group or leave a deleted group in the authoritative order. Reconciliation can
hide an incomplete state, but it cannot add the missing durable fact to EVT.
**Legacy deletions:** A version before ADR-086 could delete a room and leave its
reference in the group. At start, the server commits the missing group removal
if the room does not exist and EVT has its deletion event. It keeps a reference
without this evidence, because the room could be missing for another reason. If
other changes conflict with each attempt, the reference stays until a later
start. Until then, the group cannot be deleted.
**Tradeoff:** These commands can repeat their authorization read when an input
changes during the decision. They can retry the complete command when a
concurrent room, group, or layout change advances a domain OCC boundary. See
ADR-086 and ADR-087.

### 12. A search shows one ranked list

**Decision:** Search text in the room directory replaces the group panels with one list, best match first. The order uses only the names, the group name and the description. Membership and member counts do not change it.
**Why:** Groups help a viewer to browse, but in a search they hide the best match below weaker matches of earlier groups. Member counts change while the viewer reads, so rows would move.
**Tradeoff:** The viewer loses the group overview during a search. Each row names its group, and clearing the text brings the panels back.

### 13. Join all joins only what the viewer sees

**Decision:** The group join-all command joins only rooms that the room directory offers to the caller with **Join**. It skips rooms hidden by `room.list` and rooms with a pending invitation.
**Why:** The viewer confirms a number of visible rooms. A join of a hidden room would show a room that an operator chose not to list. An invitation is a separate decision.
**Tradeoff:** `room.list` does not protect a room from a direct join by its ID. To prevent that, deny `room.join`. A room created between the click and the request can also be joined.

## Permissions

- `room.create` — configured per group (or at server scope as a default).
- Server-scope `room.manage` — create and globally reorder room groups.
- Effective group `room.manage` — read the complete layout of a group, edit or delete the group and manage its sidebar entries; required in both source and target groups when moving a room or link.
- `role.manage` — configure role permission decisions at group scope without granting authority to change the group's general settings.
- `room.list` — controls whether a channel room appears in the sidebar and room directory for non-members.
- `room.join` — controls whether a non-member can join a channel room directly. **Join all** also needs `room.list`.
- All channel-room-scope permissions (`message.post`, `room.join`, etc.) are configurable per group with per-room overrides.

## Open Questions

- A later group design can give the panel header of a room group a banner, an icon and an accent color, and can show a custom room icon in the fixed icon slot of each row. These places are reserved. The UI shows nothing for them now.

## Related

- **ADRs:** ADR-031 (room-group-centric ACL), ADR-132 (room-group assignments as replacements), ADR-037 (DM access via membership), ADR-040 (permission-only RBAC with owner override), ADR-052 (subject-specific RBAC with an everyone baseline), ADR-086 (atomic room-layout structural mutations), ADR-087 (request-time authorization with aggregate OCC), [ADR-115](../adr/ADR-115-in-process-domain-services.md) (in-process domain services), ADR-134 (conversations without a room group)
- **FDRs:** FDR-001 (Roles & Permissions), FDR-007 (Direct Messages), FDR-019 (Room Lifecycle), FDR-061 (Server Overview)
