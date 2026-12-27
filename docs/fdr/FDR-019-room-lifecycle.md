# FDR-019: Room Lifecycle

**Status:** Active
**Last reviewed:** 2026-12-27

## Overview

A channel room goes through a lifecycle of create, edit, archive, unarchive, and delete. Each transition is permission-gated and (where appropriate) audit-logged. This FDR focuses on channel rooms — DM room lifecycle is much simpler and lives in FDR-007.

## Behavior

- **Create a conversation** — a human who can start DMs (`message.post` at DM scope) can create a private room without a room group (ADR-134). The sidebar offers **New conversation** in the DM section. The name must stay empty. The creator becomes the first member and has no special rights. A conversation has no invitations. Only room and server decisions apply. Bots cannot create conversations. A manager with `room.manage` in the conversation and in a target group can move it into that group. It then becomes a private room of that group and can have a name. A room cannot leave its group.
- **New room** — open this dialog from the **New room** button in the room directory toolbar, the **New room “…”** action of a directory search or the **New room** action of a group panel in the directory (FDR-017), from the **+** of a group in the sidebar, or from the **Layout** tab of the group settings. The dialog creates the room in that group only. Its title names the group, for example "New room in Community Rooms". It has no group field. The fields are, in this order: **Room name**, **Who can join** and **Room format**. Search text from the room directory becomes the proposed name if it is a valid room name. **Who can join** offers **Public** (people on this server can find the room and join it) and **Private** (only invited people can join, and the room stays private). When you select **Private**, the dialog marks the name as optional. **Room format** offers **Chat room** (the default) or **Voice room** (Call format). The dialog keeps the name and the access setting when you change the format. If another public room has the same name, the server rejects the request and the name field shows that the name is taken. If the viewer loses `room.create` in the group while the dialog is open, the dialog shows a warning and disables creation. When the permission returns, the same draft can be created.
- **After creation** — the same dialog shows that the room is ready. It tells the creator that they can change the room settings and invite people. For a viewer without `server.manage`, it adds that server administrators can change these permissions. The room directory clears its search text. The creator can select people to invite. **Open room** or **Send invitations and open room** then opens the room. **Open room settings** opens the room's management page. The step has no **Close** button. Escape, the close icon and a click outside the dialog also open the room and send no invitations. The client checks each selected person before it sends an invitation. A person who is not available stays selected with a named failure, and the client sends no invitation for that person. If some invitations fail, the dialog keeps the failed people selected for a retry and does not open the room. A permission refresh clears the selection. This applies to each entry point, also the **Layout** tab. If the creator loses access to the room, the dialog closes.
- **Empty room** — the empty timeline of a channel room in a group shows "This is the beginning of this room." Conversations and DMs keep "This is the beginning of this conversation."
- **Create in a group** — you need `room.create` in the group. A chat or voice room in a group is public by default. Select **Private** to limit access. A public room needs a visible name of 1–30 Unicode code points. Public room names are unique across the server after Unicode compatibility normalization and full case folding. A private room in a group can have no name or share a name with another room (Decision 1). Threading is enabled by default. Managers can change the description and threading in the room settings.
- **Creator permissions** — when a user creates a public or private room in a group, the server grants the creator `room.manage` and `room.invite` directly on that room (Decision 18). The grants do not apply to other rooms or to the group. The creator does not get `room.remove-member`. Invitations still need membership (FDR-051). A bot's grants stay below its owner's permissions. Administrators can revoke each grant or give it to other people. Conversations, default and system rooms, bootstrap, seeds, and operator or historical imports get no creator grants. A conversation that moves into a group also gets none (ADR-134). Existing rooms get no grants on upgrade or replay.
- **Universal at creation** — the API can create a public Universal room in a group. The creator needs `room.create` in that group and `server.manage` (Decision 19). The **New room** dialog has no Universal control. Enable Universal in the room settings after creation.
- **New group conversation** — open this dialog from Direct Messages. Select people to add immediately. Chatto creates the room and calls `AddMember` once for each selected person. If some adds fail, retry any of those people in the same room or open the conversation. The dialog has no name, format, group or access fields. Canceling before you submit creates nothing.
- **Retry after creation** — once the server returns a room ID, a retry resumes the failed step for that room. The creator grants can refresh the client's permissions before the create response arrives. This refresh does not stop a grouped room: the dialog continues and joins the new room. An idle **New room** or **New group conversation** dialog keeps its draft during a refresh. A refresh during a pending conversation submission closes the dialog, because it shows private recipients. A full reset discards each pending submission and closes the dialog. Closing the dialog does not undo the room or any successful adds.
- **Edit** — `room.manage` holders can change the name, description, group, Universal setting, Threading Mode, and explicit member set of an existing channel room. Turning Universal on or off also needs `server.manage`. A conversation cannot have a name, and a private room cannot be Universal.
- **Change Universal** — to turn Universal on or off on an existing room, a manager needs `room.manage` on the room and `server.manage` (Decision 19). `room.manage` alone, at room or group scope, never changes Universal. A group move does not change who can change it. An omitted or unchanged Universal value and other edits need only `room.manage` on the room, so a room manager without `server.manage` can still rename or edit a Universal room. An update mask that selects `universal` without a value requests off. On a Universal room, that request needs `server.manage`. The room settings show the Universal control as editable only when the viewer has `server.manage`, in both states. The control follows permission changes. Until the client loads the permissions, it stays read-only. A read-only control keeps the saved value and shows a hint that only server managers can change this setting.
- **Room Format** — the creator or a room manager selects Chat or Call for a
  channel room. Chat opens the timeline. Call opens the wide call pane and
  keeps the timeline available. Existing rooms use Chat. Changing the
  format preserves room access, messages, and threads. Private and
  Universal rooms can use either format.
  See [FDR-016](FDR-016-voice-calls.md).
- **Settings update** — one room-settings request commits its supplied name,
  description, Universal, Slow Mode, Room Format, and Threading Mode together. A rejected
  commit leaves all requested fields unchanged. Omitted fields retain their
  latest values when a concurrent update causes a retry. Group moves and
  membership changes remain separate commands.
- **Settings access** — a visible room's sidebar action menu links `room.manage` holders directly to that room's management page and lets them start the archive flow. Effective `room.manage` holders can change general settings; server-wide `role.manage` holders can configure the room's role permission matrix without receiving general room-management authority. Managers who rely on `room.manage` can allow a permission or clear a denial for a role or `everyone` only if they hold that permission throughout the affected scope (FDR-001 Decision 6). The management read can load private-room metadata for either capability and is deliberately separate from the visibility-gated room directory.
- **Display** — when set, the optional description appears after the channel room name in the desktop room pane header.
- **Membership activity** — `room.manage` holders can turn **Show invitations, joins and departures** off in General settings. In conversations, the label is **Show joins and departures**. It is on by default for new and existing channel rooms. The current setting applies to history and live activity for all clients that support it. Turning it on reveals stored activity again. It does not change membership, event delivery, calls, or moderation records. Older clients can continue to show the activity; older servers cannot edit the setting.
- **Join preview** — a non-member who is allowed to list and join a visible channel room sees its group, description, exact effective member count, and up to five member identities before joining. Messages, files, and activity remain hidden. A user who cannot join sees only the access-denied state.
- **Default room** — in Visibility, a manager with both `room.manage` and `server.manage` can set a public channel as a default room. New people join once at account creation if the room is active and `room.join` allows them. Existing accounts do not join when the setting changes. A member can leave or be removed without being added again. A later permission grant or unarchive does not trigger a join.
- **Universal takes precedence** — while Universal is on, Chatto hides the Default room control, remembers its setting and adds no explicit membership for that room. Up to 50 rooms can have the setting, including archived and Universal rooms. This bounds the number of joins in the atomic account creation batch.
- **Universal** — a channel room with Universal enabled behaves as joined for every server member who is currently eligible to join it. The system does not fan out `UserJoinedRoomEvent` facts for implicit membership. Existing explicit memberships remain intact, so disabling Universal restores the prior explicit membership set.
- **Private** — the creator can select Private for a new channel room. The
  creator becomes its first member. In a room group, a person accepts an
  invitation or a manager adds them. In a conversation, a member or a
  manager adds them directly. A pending invite
  shows the room to its recipient. Private rooms do not appear in ordinary
  room discovery before an invitation or membership. Role and direct user
  grants cannot allow self-service joining or discovery. Privileged mode does not
  change this rule. Private limits who can join. It does not hide the room
  from people who manage it or edit permissions (Decision 20).
  Private rooms cannot be Universal. The Private setting is fixed at creation.
  A private room stays private for its lifetime. In a room group, its name
  is optional and its managers can remove the name later. Outside a room
  group, the room is a conversation and cannot have a name.
- **Member count** — the room directory, room group entries and realtime
  snapshots give the active member count to members and people who can join
  directly. An invitation or management permission alone does not grant
  access. Zero means the room is empty. Deleted DM participants keep their
  placeholders and do not count. Universal rooms omit the count because
  membership depends on each account's current permission to join.
- **Labels of private rooms without a name** — room reads and room group
  entries give members the first 10 active member IDs in sorted order, or
  all IDs if there are fewer. In a realtime snapshot, the room and its group
  entry share this list. If the snapshot lacks a profile, both omit that ID.
  The member count stays the same. With up to 10 members, the label shows
  the names of the other members in that order.
  With more than 10, it shows the first two other names and a count of the
  remaining people. The label excludes the viewer. For example, a member of
  a 12-person conversation sees "Ana, Ben and 9 others". Invitees and managers
  outside the room get neither the IDs nor the total. Their clients show
  "Group conversation".
  A three-person icon identifies a conversation. A closed lock identifies a
  private room in a room group, even when it has no name. Call rooms keep
  their phone icon (FDR-016).
- **Private room history** — by default, people who accept an invitation
  can read conversations started after the invitation. Messages sent while
  the invitation was pending stay unread in the timeline. They do not add
  an unread dot or trigger a notification. For direct adds by a member or
  manager, history starts with threads created after the person joins.
  A current member with full history access without privileged mode can
  explicitly include earlier conversations. The new member still needs the
  applicable read permission. See FDR-039 and FDR-051.
- **Bootstrap defaults** — fresh servers seed `#announcements` as Universal with announcement-only posting defaults and `#general` as a default room in the Lobby group. Existing rooms keep their settings on upgrade. Those posting defaults are an explicit trusted seed option; a user-created room merely named `announcements` receives ordinary permissions.
- **Join / leave** — joining a Universal room succeeds without writing an explicit membership event. Leaving a Universal room is rejected; users can instead configure that room's notification policy. DMs cannot be Universal.
- **API surface** — ConnectRPC `RoomService` exposes create, edit, archive, unarchive, Universal, Threading Mode, join, leave, member additions and removals, moderated removal, suspension listing, and suspension lifting. ConnectRPC `RoomDirectoryService` exposes the complementary room list, room-group/sidebar list, single-room refresh, per-room viewer capability state, and group join-all command.
- **Archive** — `room.manage` toggles the room's durable `archived` flag.
  The server also archives a conversation when its last member leaves,
  is removed, or deletes their account. Pending invitations do not count
  as members. Rooms in a room group can stay active with no members.
  Archived rooms vanish from the sidebar, server Overview, and search results.
  Membership and history stay intact, but the room is read-only until an
  administrator unarchives it.
- **Archive discovery** — API clients can list active rooms, archived rooms,
  or both. The default room list still includes only active rooms. Archive
  discovery keeps the normal membership and visibility rules; it does not give
  access to hidden rooms or another user's DMs. Room-group navigation still
  omits archived rooms.
- **Unarchive** — same permission, flips the flag back. The room reappears in the sidebar and discovery surfaces. Managers unarchive a room in the **Archived** panel on the **Layout** tab of its room group (FDR-017).
- **Manage members** — `room.manage` holders can list, inspect, add, or remove members of channel rooms, including when they are not themselves members or eligible to join. Adding can bring a user into a private room even when that user could not self-join through `room.join`. Active room suspensions still block adding; a moderator must lift the suspension first. DM membership remains visible only to its participants.
- **Add people** — an active human member can add another active human to an active conversation unless a decision denies `room.invite` or the person has a room suspension. Use **Add people** above the member list. The history checkbox starts clear. The server checks membership, both accounts and permissions without privileged mode. The person joins immediately without `room.join`. This grants no additional message, file or call permissions. With membership activity visible, a single join row names both people. Participant attribution takes precedence if the member also qualifies as a manager. Manager-only adds keep the manager's name private.
- **Remove a conversation member** — any human member of an active conversation can use **Remove from conversation** (`RemoveMember`) to remove another member, including the creator. The confirmation explains that the timeline shows who removed whom when membership activity is visible. Another member can add the person again after removal or voluntary departure. A future version can let the person block this. Once a manager moves the room into a group, membership alone no longer permits removal.
- **Choose how to remove a member** — open a participant's menu from the member list or a message they wrote. A participant with `room.remove-member` can also choose **Moderate…** (`RemoveUser`). The dialog explains what the history shows, requires a reason and offers a suspension. Other participants see an ordinary departure when membership activity is visible. The public timeline and realtime stream omit the moderator's identity and the reason.
- **Moderated removal** — `room.remove-member` holders can remove a current user from a channel room with a required reason. Removal ends room read, write, live, notification, and call access. Without suspension, the user can rejoin when normal permissions allow it. A timed or indefinite suspension prevents rejoining. Universal rooms require a suspension because membership would otherwise return immediately.
- **Delete** — `room.manage` commits `RoomDeletedEvent` and the room-group removal in one atomic EVT batch. Projections remove the room from the catalog and memberships.
- Leaving, removal, or a room suspension removes the user's notifications for the
  room. Activity from before a new join does not notify. Loss of Universal
  eligibility, a group move, or an RBAC change hides notifications that the user
  can no longer see; they show again with the access (FDR-012). Room deletion
  removes all notifications for that room.
- Moving a room between groups requires `room.manage` in both groups (see FDR-017).

## Design Decisions

### 1. Room name uniqueness via EVT projection and OCC

**Decision:** Public channel room names are unique server-wide under the canonical comparison described in Decision 12. Private rooms do not claim names. In a room group, a private room can have no name or share a name with any room. A conversation always has an empty name. A public room always needs a name. Create and rename commands for a private room guard only that room. Uniqueness is enforced by checking every matching room in a catalog projection snapshot and appending name-changing room events with wildcard OCC against the room aggregate event set. Rename checks exclude only the room being renamed. Pre-existing newly-equivalent names do not prevent startup, but no further equivalent name may be created or claimed until operators rename the colliding rooms apart.
**Why:** Race-tolerant name claiming is the only way to safely handle two operators creating the same-named room at the same moment. EVT OCC lets the event log remain the source of truth without maintaining a legacy KV name mirror. Private rooms are not part of the claim because people cannot find them by name, and a conflict would reveal that a private room with that name exists. A group conversation also does not need a name.
**Tradeoff:** Renames must coordinate through the event log and projection readiness instead of a single KV claim. The snapshot carries the matching `evt.room.>` sequence so stale projections conflict and retry instead of committing a duplicate claim. The payoff is no dual-write divergence.

### 2. Every public channel room belongs to exactly one group

**Decision:** A public channel room always has a group. The public create-room API requires an explicit `groupId` for a public room. An empty `groupId` with `private` set creates a conversation: a private room without a group ([ADR-134](../adr/ADR-134-conversations-are-private-rooms-without-a-group.md)). Lower-level bootstrap/import paths may still pass an empty group ID for a public room to fall back to the seed room group while constructing first-boot state. Room creation commits the room fact and initial group-membership fact in one atomic EVT batch. A conversation has no group-membership fact.
**Why:** Optional grouping means an "unsorted" branch in the permission resolver and sidebar layout — extra cases that nobody actually wants. Requiring a group simplifies the resolver and gives operators a consistent unit of permission scope. See ADR-031 and FDR-017.
**Tradeoff:** Bulk room creation tools need to know which group to drop public rooms into. The API surfaces a clear error if `groupID` is missing for a public room.

### 3. Archive is a flag, not a state machine

**Decision:** Archive is one boolean in the room projection. Durable room
archive and unarchive facts change it. The room keeps its event history and
members; active-room discovery filters on `archived: false`.
`RoomDirectoryService.ListRooms` accepts an explicit archive filter for clients
that need the archive. The room-kind scope and archive filter both apply.
Integrations read the directory in bounded pages, ordered by room ID. Counts
include only visible rooms that match the filters. Clients that need a complete
list collect all pages before replacing local state. Ordered room groups and
realtime navigation snapshots remain complete.
**Why:** Archive's purpose is "stop showing this room everywhere, but don't lose the history". A full archived-rooms-elsewhere migration would mean different code paths for archived rooms, divergent reads, and a hard road back to active state. A flag is enough.
**Tradeoff:** Every "show me rooms" query needs to remember to filter on `archived`. Centralised in the resolver layer.

### 4. Delete is a durable tombstone

**Decision:** Deleting a room appends a durable `RoomDeletedEvent` and, for a grouped channel room, `RoomRemovedFromGroupEvent` in one atomic EVT batch. Projections remove the room from user-visible catalogs, room-group layout, and membership state; historical facts remain in the event log.
**Why:** `EVT` is both source of truth and audit log. Purging the room's event history would destroy the forensic trail and make replay semantics dependent on destructive stream operations.
**Tradeoff:** Deleted-room history still consumes storage. User-visible reads must consistently respect the tombstone.

### 5. Membership survives archive

**Decision:** Archiving makes a room read-only and removes it from ordinary
navigation. Existing memberships remain valid after unarchive. When the last
membership in a conversation ends, the server archives it in the same write
(ADR-134). Restoring that conversation does not restore former memberships.
**Why:** Forcibly leaving members would require the system to rejoin them later.
Keeping membership intact makes archive reversible without ambiguity while the
read-only boundary prevents new room activity.
**Tradeoff:** Membership records for an archived room remain stored even while
users cannot use the room.

### 6. Archive state converges through realtime events

**Decision:** Durable archive and unarchive facts make connected clients remove
or restore the room and reconcile the current room-group layout.
**Why:** Archiving must remove the room from every connected navigation surface
without waiting for a page refresh. Unarchive must restore the authoritative
room and layout state in the same convergence model. Semantic public events
let bots observe the same room lifecycle while the frontend updates its local
projection. See ADR-091 and FDR-045.
**Tradeoff:** Clients must apply room lifecycle events in order and reconcile
current room state after a snapshot fallback.

### 7. Moderated removal separates membership from suspension

**Decision:** A voluntary leave uses `UserLeftRoomEvent`. A removal uses `RoomMemberRemovedEvent`. If a moderator also suspends the member, the server writes the removal and then `RoomMemberBannedEvent` in one atomic batch. The suspension holds the private reason and optional expiry. Only the suspension prevents the member from rejoining. DMs have fixed membership (FDR-007).

**Why:** The removal ends membership, call access, and notification delivery. It supplies the only leave in the timeline and realtime stream. A suspension adds no public event.

**Tradeoff:** Through 0.6, the server wrote a separate `UserLeftRoomEvent` after a removal or suspension. Replay uses that leave once and keeps its original ID. A suspension still takes effect at the original suspension event.

### 8. Public membership events identify the member whose membership changed

**Decision:** The server sends a leave with the departing member as the actor in the timeline, live stream and replay. Only a removal by a conversation participant through `RemoveMember` sets `removed_by_user_id` in the public timeline. The server records how the removal happened at the time of the action. Moving the room into a group cannot change that attribution.

**Why:** Clients must remove the correct member. The timeline can show “Bob removed Alice” for a participant action. For manager and moderator actions, the server omits the identity of the person who acted and any reason from public events and related profile data. The audit log retains both. A user with an active suspension sees an ordinary join denial.

**Tradeoff:** A client that ignores the additional timeline field shows an ordinary leave.

### 9. Server-admin exposes active room suspensions

**Decision:** Server-admin includes a Moderation page listing active room suspensions with target, room, moderator, reason, creation time, and optional expiry. Lifting one prompts for a moderator reason and appends `RoomMemberUnbannedEvent`. A suspended person cannot lift their own suspension, even as an active owner.
**Why:** Operators need a way to inspect and lift active suspensions without reading the event log.
**Tradeoff:** The page lists active suspensions only. Historical moderation audit remains in the durable event log.
When an account is deleted, its suspensions and their reasons leave the page, server memory, and new projection snapshots. The event log keeps the original suspension event (FDR-018).

### 10. Universal rooms derive membership from join eligibility

**Decision:** Universal is a durable boolean on channel rooms, changed through `RoomUniversalChangedEvent`. Effective membership is explicit membership plus, for Universal channel rooms, every user for whom `room.join` currently resolves allow and no active room suspension applies.
**Why:** Operators often need "everyone can see this channel" behavior without writing per-user membership events for every current and future server member. Deriving membership keeps the event log compact and makes disabling Universal restore the previous explicit membership state.
**Tradeoff:** Member-derived surfaces such as member lists, mentions, unread state, attachment access, voice calls, and live event delivery must use effective membership rather than the explicit membership projection alone.

### 11. Member listing follows membership or discovery-and-join eligibility

**Decision:** Existing room members and effective `room.manage` holders may list a channel room's effective members and hydrate individual member rows. Other channel-room non-members may list members only when both `room.list` and `room.join` allow it at that room. DMs remain membership-only. The pre-join screen requests the first five alphabetically sorted members and uses the list's total count for its compact preview.
**Why:** Room managers need the same member resource they are authorised to change, even when management authority deliberately does not grant room participation. Room membership remains an existing paginated resource instead of adding a preview- or management-specific shape. Requiring both discovery and join eligibility for other nonmembers limits access to rooms they can knowingly enter.
**Tradeoff:** A manager or eligible nonmember can paginate the full member directory without joining. Messages, files, activity, and other membership-gated room content remain inaccessible until joining, and DM participant privacy is unchanged.

### 12. Room names are Unicode presentation metadata

**Decision:** Channel room names accept visible Unicode text, including spaces, punctuation, symbols, emoji, combining scripts, and embedded format characters needed by legitimate scripts and emoji sequences. Input is trimmed and stored in NFC form. Names must contain 1–30 Unicode code points and at least one visible character; control characters and Unicode line or paragraph separators are rejected. For server-wide uniqueness and name-based `in:` search selectors, names are compared using NFKC compatibility normalization, full Unicode case folding, then NFKC again. The immutable room ID, not the mutable name, identifies the room in links, protocols, permissions, and storage.
**Why:** A room name is human-facing presentation metadata. Communities should be able to write natural names such as `Team chat 💬`, Traditional Chinese, or combining scripts without introducing a second display-name concept. Compatibility normalization and full case folding prevent confusing width, styled-letter, ligature, and case variants such as `Straße` and `STRASSE` from claiming separate names.
**Tradeoff:** NFKC intentionally loses compatibility distinctions for comparison while preserving the NFC display spelling in storage. It does not apply stricter cross-script homoglyph matching, so visually similar Latin `a` and Cyrillic `а` remain distinct. The public protobuf fields and limits do not change: invalid or invisible names continue to produce `INVALID_ARGUMENT`, equivalent names produce `ALREADY_EXISTS`, and an older server may reject a newer client's expanded name without affecting other operations.

### 13. Threading Mode is direct room metadata

**Decision:** Every channel exposes one of Required, Encouraged, Enabled, or Disabled as ordinary room metadata. New and historically unspecified channels resolve to Enabled. DMs use fixed Enabled behavior and do not store a configurable mode. `room.manage` changes append a dedicated room event and update every room-directory and realtime representation.
**Why:** Conversation shape is a durable property of a room, not a side effect of permissions or a client-local preference. Keeping it beside Universal and Slow Mode makes creation, administration, API use, replay, and live updates converge on one setting.
**Tradeoff:** Threading Mode and posting permissions are separate controls. Administrators must still grant the location permissions needed by the chosen mode; Required only waives `message.post-in-thread` for the automatic creation of a root's empty thread.

### 14. A settings patch is one atomic command

**Decision:** All changed fields in a room-settings request commit together.
A conflict repeats authorization, validation, name uniqueness, and change
detection against current state before the command can commit.
**Why:** A manager must not receive an error after only part of a settings
request has been stored. Retrying a sparse patch must preserve concurrent
changes to fields the manager did not supply.
**Tradeoff:** A supplied name requires a server-wide room-name concurrency
guard. Other settings need only the target room's guard. Concurrent edits to
the same supplied field can still replace each other because the request does
not contain a client revision.

### 15. The room owns membership activity display

**Decision:** Keep the display setting as durable room state. Clients apply it
to invitation, join and departure rows only. It also applies to past activity.
It does not hide pending invitees from the member list (FDR-051).
**Why:** Room managers choose the shared display behavior. Hiding rows reduces
timeline noise without removing facts that clients and integrations need.
**Tradeoff:** Older clients can continue to show membership activity.

### 16. Private rooms require explicit membership

**Decision:** Store Private as a room setting. Apply it before permission
checks for discovery and self-service joins.
**Why:** Changes to roles, grants, or the room group cannot open a private
room to other members.
**Tradeoff:** A role cannot admit people to a private room. A member can
invite them in a group or add them in a conversation. An authorized
manager can add them in either case.

### 17. Private room history is part of the current membership

**Decision:** Store one exclusive EVT lower bound, `history_cutoff_seq`,
on the join fact. A missing or zero value permits full history. For a
restricted membership, the thread root must come after this position.

For a restricted invitation, use the position immediately before the
invitation. This includes the
invitation row. If the recipient left or was removed while the invitation
was pending, use the position of the last departure instead.

For a restricted direct add by a participant or manager, use the last EVT
sequence for the room before the add, even on re-entry. The server checks
this position when it writes the batch. A concurrent post in this room
forces a retry with a new cutoff. Events in other rooms and the manager
audit fact cannot introduce an earlier thread. The new member can see
their join row when membership activity is visible. Never reuse a pending
invitation's history choice or cutoff.

To share all history, the actor must choose it, have a zero cutoff and have broad
`message.read` access without privileged mode. A duplicate add or an
acceptance by a current member does not change their access.

**Why:** People who accept at different times can follow a discussion that
started after they were invited. The event log orders invitations,
departures and posts across replicas.
A later edit, reply, mention, or echo cannot reveal a conversation that
started before the cutoff.

**Tradeoff:** A development build wrote some restricted joins with only a
flag. Replaying a join without a cutoff gives full history. No release
contains that flag. Use only replicas that enforce the recorded cutoff
after you admit a restricted member.

### 18. Creators manage their own rooms through ordinary grants

**Decision:** User creation of a public or private room in a group writes
direct user allows for `room.manage` and `room.invite` at the new room's
scope. The batch that creates the room, its group assignment and, for a
private room, the creator's membership also contains both grants. The server
checks `room.create` again on each commit attempt.

On fresh and upgraded servers, creating a room never assigns `owner`.
This also applies to bots, system-created rooms and imports. Conversation
members keep equal rights (ADR-134). Upgrades and replay preserve
existing grants and never infer ownership from them.

The creator grants do not include moderation or role assignment.
A creator who uses `room.manage` to edit a role or `everyone` can allow
a permission or clear a denial only if they hold that permission throughout
the affected scope ([FDR-001](FDR-001-roles-and-permissions.md) Decision 6).
For example, a creator who lacks `room.remove-member` cannot grant it
to a role they hold. The same check applies if the creator set the denial.
A server role manager with `role.manage` can edit the full matrix.

Local role assignment remains disabled during rollout. Under proposed
[ADR-133](../adr/ADR-133-scoped-role-assignments.md), room ownership
requires an explicit assignment. An active room owner could moderate
messages, suspend members from the room and appoint other room owners,
even when a server or group decision denies the action.

**Why:** An operator can let members create and manage their own rooms
without access to other rooms in the group. Ordinary grants use the
existing resolver, revocation, audit and bot ceiling. A failed creation
leaves no room and no grants. Replay gives the same result.
**Tradeoff:** A room-level `room.manage` also permits member management.
Revoking a creator's grant does not remove allows from roles. An older
replica writes no creator grants. Stop old replicas before you start
this version.

### 19. Universal and Default room require server permission

**Decision:** Creating a Universal room, or turning Universal on or off on
an existing room, needs `server.manage`, in addition to `room.create` in the
group or `room.manage` on the room. Changing Default room also needs both
`server.manage` and `room.manage`. An unchanged value and other edits keep
the room-level rule. The check runs again with stable authorization inputs
on each commit attempt, because a concurrent change can turn an unchanged
value into a change.
**Why:** Universal makes each eligible member of the server a member of the
room. Members cannot leave it. Turning it off removes all implicit members
at once. Both directions affect the whole server, not only one room or
group.
**Rejected alternatives:** `room.manage` in the room's group lets a group
manager add the whole server to a room. A dedicated permission is deferred
until a use case needs it
([#3384](https://github.com/chattocorp/chatto/issues/3384)).
**Tradeoff:** A person who could turn Universal on or off with
`room.manage` in a group or on a room now also needs `server.manage`. A
room manager without it cannot undo Universal on their own room. An older replica still
applies its earlier rule. Stop old replicas before you start this version.

### 20. Private limits joining, not management

**Decision:** `room.manage` in a room group or on the server includes the
management of the private and archived rooms there. It also includes their
metadata, such as the name, description and settings, through the management
API. A room-level deny of `room.manage` stops a manager from managing that
room, but does not hide it. The layout responses for the group still contain
the room, and group authority still permits its reorder or move (FDR-017).
The role and user permission matrices list private rooms for viewers who can
open them (FDR-001). `role.manage` also permits reading the name, description
and settings of each channel room by its ID, also of private rooms, archived
rooms and conversations. It does not permit reading the member list or
messages of a private room. `user.manage-permissions` alone gives only the
room names and IDs in the user matrix. The room directory stays filtered by
visibility for all viewers.
**Why:** Private means that people cannot join the room on their own. It does
not mean that the room is secret from the people who operate the server.
Managers must be able to arrange, archive and repair each room in their area.
Permission editors must see each scope where a decision can apply.
**Rejected alternatives:** A filter for each room in the layout responses
gives a manager an incomplete order and hides rooms that block the deletion
of the group.
**Tradeoff:** Managers and holders of `role.manage` can read the name and
description of a private room. Holders of `user.manage-permissions` can read
the name. Do not put secrets in them.
Management authority alone does not permit reading messages, but a manager
with `room.manage` on the room can add any person as a member, also
themselves, if the room is not archived and the person has no active room
suspension. A manager of only one group sees all its private rooms in the
Layout tab (FDR-017).

### 21. Commit default joins with the account

**Decision:** The server writes the account and its eligible default room joins
in one atomic batch. If another replica changes a room or its permissions
before the write, the server evaluates the joins again.
**Why:** The choice affects every new person. Each membership is an ordinary
join that the person can end. A later permission change does not add members.
**Rejected alternatives:** A crash between account creation and separate
join commands could leave a new person out of rooms. A delayed or repeated
background job could undo a leave or a moderator's removal.
**Tradeoff:** Each default room can add one fact to the account creation
batch. The limit of 50 keeps this extra work bounded.

## Permissions

- `room.create` — create a new channel room in a group. The creator then gets direct `room.manage` and `room.invite` grants on that room (Decision 18). Configurable per group.
- `room.manage` — edit, archive, unarchive, delete, change Universal and Threading Mode state, and list, inspect, add, or remove members for a channel room. Configurable per group and per room. Turning Universal on or off also needs `server.manage`.
- `server.manage` — also needed to create a Universal room or to change Universal or Default room on an existing room (Decision 19). Checked at server scope.
- `role.manage` — configure role permission decisions at room scope without granting general room-management authority.
- `room.remove-member` — remove a current channel-room member with a reason and optional suspension. Configurable per group and per room.
- `room.join` — gates self-service joins to unarchived rooms and implicit membership in Universal rooms. Private rooms require an accepted invitation or a direct add. Configurable per group and per room.
- `room.list` + `room.join` — together allow a nonmember without `room.manage` to list the members of a channel room that allows self-service joining. Existing members and room managers do not need these grants for member listing.

## Related

- **ADRs:** ADR-031 (room-group-centric ACL), ADR-033 (event-sourced state with projections), ADR-035 (per-aggregate phased migration), ADR-076 (notification occurrences), ADR-077 (persistent notification list), ADR-086 (atomic room-layout structural mutations), ADR-091 (semantic realtime events), ADR-095 (DM permission scope and threads), [ADR-115](../adr/ADR-115-in-process-domain-services.md) (in-process domain services), ADR-134 (conversations without a room group)
- **FDRs:** FDR-001 (Roles & Permissions), FDR-002 (Replies & Threads), FDR-007 (Direct Messages), FDR-012 (Notifications), FDR-017 (Room Groups & Sidebar Layout), FDR-045 (Realtime Event Stream)

## Room invitations

In grouped rooms, members with `room.invite` can invite human server members. Invited rooms
appear in the sidebar before membership. Acceptance bypasses `room.join` only.
Only current members can see pending invitees in the member list. The
member preview and management permissions do not grant this access.
See [FDR-051](FDR-051-room-invitations.md).
