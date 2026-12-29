# FDR-001: Roles & Permissions (RBAC)

**Status:** Active
**Last reviewed:** 2026-12-29

## Overview

Chatto controls who can do what through role-based access control. Every authenticated human user holds one or more roles; each role grants or denies specific permissions. Permissions can also be overridden per room-group and per room, giving operators fine-grained control without inventing parallel role systems. Bot accounts are the deliberate exception: they use an explicit direct-permission allowlist bounded by their human owner's current authority (FDR-038).

Role metadata and member role lists update through realtime events. Display
changes do not reload the full client. Permission changes refresh affected data
in place for every user, including non-owners. The server shell and permitted
pages stay visible and mounted, so filters, drafts, and scroll positions remain
intact. Input is blocked during the authority check. Revoked access removes
the affected data or page; failed checks clear only the data they could not
reauthorize. Older reads and mutation results cannot restore that data.
Unrelated users keep their data.
A successful role creation or deletion can
still navigate after this cleanup, provided the user has not left the page or
changed session. This separates privacy cleanup from request completion
(ADR-062).

## Account Room Membership

Role and account permission matrices show only channels that are not archived.
Server, DM, and group columns remain available, including empty groups.
Archiving preserves permissions and membership. Unarchiving restores the channel
column with its existing permissions on the next matrix fetch.

The matrices list each channel in a room group that is not archived, also
private rooms that the viewer is not a member of. The role matrix requires
`role.manage`. The user matrix for a human account requires
`user.manage-permissions`. This is intended: private limits who can join, not
who can edit permissions. [FDR-019](FDR-019-room-lifecycle.md), Decision 20,
states which room data each permission can read outside the matrices.
Conversations have no group and no column. A bot's matrix is different: it
lists only channels that the editor and the bot's owner can see
([FDR-038](FDR-038-bot-accounts.md)).

The account permission matrix has a **Joined** row for human and bot accounts.
A confirmation dialog explains that the membership change takes effect
immediately after confirmation. Cancel leaves membership unchanged.
Configured permission grants stay unchanged.
`user.manage-accounts` or `room.manage` for the room can add an account without
its `room.join` permission. This lets a room manager add a user who cannot
join independently. These permissions also authorize removal after join
permission is lost. Archived channels have no column in this matrix.

Bot owners and callers with `bot.manage` can manage bots without `room.manage`.
Without an account or room management override, adding a bot requires its
effective `room.join`, including its owner's ceiling. Suspensions and archived rooms
prevent adding. Universal membership remains automatic; DMs are excluded.
The event log records the acting manager and target account for each change,
including management overrides. Membership does not grant message permissions.
See [FDR-038](FDR-038-bot-accounts.md).

## Permission Help

Each row of a role or account permission matrix has an information button after
the permission name. The button opens a dialog. In narrow touch windows, the
dialog opens as a bottom sheet, so touch users can read the help too. The dialog
shows:

- the short description and a longer explanation of the permission;
- the category and the scopes where the permission can be set;
- the permissions that it includes, and the permissions that include it.

A related permission is a button that shows the help for that permission. The
**Joined** row has its own dialog that explains membership. A permission from a
newer server shows only its identifier and category.

The frontend copies scopes and inclusions from
the backend permission catalog. Update both catalogs together.

## Behavior

- Role and account permission matrices return all matching scopes in one
  response. An exact scope filter can select one scope, with inheritance from
  broader scopes. Scrolling and filtering do not load columns. Group and
  channel columns follow the sidebar order. Realtime layout updates refresh
  the complete matrix without a full UI reload. The separate permission
  decision lists use bounded scope pages.

- Account permission matrices fill the available page height. Permission rows
  scroll inside the matrix, while the filter and column headings stay visible.

- Server settings lists Roles directly above Permissions. Roles opens a
  searchable catalog with display names, role handles, descriptions, and system
  role labels. Each role uses one row with its active human member count and
  its explicit grant and denial counts across all scopes. The implicit
  `everyone` membership includes all active human accounts. Counts exclude
  virtual owner access. Zero grants and denials show blank cells. Older servers
  that omit counts show a dash.
  Role managers can create roles and use row buttons to open metadata or
  permissions. Role assigners can browse the list and open each role's roster.
  Permissions opens the server-wide permission matrix and requires `role.manage`.
- Role pages use `/manage/server/roles`. Earlier role URLs under
  `/manage/server/permissions` redirect to the same role or section. Back and
  successful deletion return to the Roles list.

- The Edit Role page has Role, Members, and Permissions tabs. Each tab has
  its own URL and supports browser history and direct links. Role contains
  metadata, ping settings, and deletion. Members contains the assigned users;
  for `everyone`, it explains automatic membership. Permissions contains the
  role's permission matrix. Tabs require the same authority as their content.
  Role assigners without `role.manage` open the roster. Leaving a changed role
  form requires confirmation before the draft is discarded.

- Administrative role responses contain metadata and optional aggregate counts.
  Permission decisions belong to `AdminPermissionService`. The former
  `AdminRole.permissions` and `AdminRole.permission_denials` fields are removed;
  clients must use role matrix or decision reads, which require `role.manage`.
  Role metadata and assignment-read access requirements stay the same.

- Role details and assigned members are separate reads. Member lists load in
  bounded pages so large roles do not require every user profile at once.
  Roster access requires `role.assign`, not access to the full administrative
  user directory. Only explicit assignments appear; `everyone` has no roster.
  Pages reflect current assignments, so concurrent changes can shift offsets.
  In the bundled frontend, `role.assign` also gives access to the Roles list
  and each role's roster. Without `role.manage`, the list is read-only and
  shows no role editor or role creation action. Roster
  rows link to member management only when the viewer has `admin.view-users`.

- Role assigners can read one human user's explicit assignments and the roles
  they may assign or revoke without access to administrative account details.
  The read excludes verified emails and other private account fields. Limits
  include scoped authority, configured-owner restrictions, and self-protection.
  They are current hints: each command checks authority again. Tools read the
  state again after assignment, revocation, or permission changes.

- A role assignment has an optional scope. Without a scope it applies
  to the server. Member badges and server rosters show server roles only.
  When the server advertises `scopedRoleAssignments`, a human with effective
  `role.assign` can also inspect and edit explicit assignments at that scope.
  The editor uses the same controls for each scope and keeps inherited roles
  separate. A room filter excludes its threads. A user or role filter can
  span server, group, room and thread assignments. Only authorized assignments
  contribute to pages and totals. Rows contain no private account details.
  Clients must never retry a scoped operation at server scope.
- On these servers, group and room settings have a **Roles** tab. Select a
  person to edit assignments at this target. The editor uses the server's
  assign and revoke limits. It shows inherited roles separately and warns
  when a parent is unavailable. The **Permissions** tab keeps its own
  decisions. Before a local manager denies a permission to `everyone`, the
  editor warns that the manager can lose authority to clear the denial.
- The member's **Roles** and the role's **Members** pages separate server
  assignments from local assignments. Each local row shows the exact scope
  and target. A target outside the visible directory uses its ID. A thread
  uses its root ID. Public profiles show server roles only.
- An assignment change tells its holder to refresh access. It does not
  announce the change to other managers. The editor checks again when it
  opens, when the window gets focus and after a command. An open roster can
  therefore show a previous assignment until the next check.

- Every authenticated human user belongs to the implicit `everyone` role and may additionally hold one or more named roles. Bots inherit neither `everyone` nor named-role permissions.
- The system roles are `owner`, `admin`, `moderator`, `everyone`. Role position controls ordering/display and legacy event compatibility; it is not an authorization rank.
- A role grants or denies named permissions like `message.post`, `room.create`, `admin.view-users`.
- At every scope, the role must exist before a caller can grant, deny, or
  clear a permission for it. If the role is missing, the admin API returns
  `NotFound` and stores no decision for a future role with that name.
- A permission identifier is an opaque, stable value. Current identifiers use
  punctuation to help developers recognize them, but punctuation does not
  define authority. The permission catalog defines inclusion explicitly.
- Permission grants and denies can be configured at Server, Direct messages,
  Room group, and Room scope. Channel checks use Room, Room group, then Server.
  DM checks use Direct messages, then Server. Each direct user or named role
  contributes its nearest decision. Denies win across those explicit subjects.
- Permissions gate capabilities and channel-room message access. Channel-room
  membership is necessary for message reads. `message.read` supplies broad
  read authority and includes `message.read-interactions`, which
  supplies authority for related threads only. The same read rules apply in
  DMs after the membership check. `message.post` separately
  gates root-message posting and permits humans and bots to start DMs.
- Server admins can drag-and-drop to reorder custom roles. System role positions are fixed for ordering consistency.
- Custom role display names are limited to 80 bytes; descriptions are limited to 500 bytes.
- Owners are entitled to all applicable permissions within the scope of their ownership. The owner override applies only when the session selects a covering `owner` assignment in privileged mode. Without it, an owner resolves through direct grants, other roles, and `everyone` like any other user. An effective owner has the durable `owner` role; verified users listed in `owners.emails` in `chatto.toml` are materialized into that role at boot or through retryable durable work after verification.
- `admin` and every other non-owner role confer only their explicit permission decisions; they have no role-name-based authority.
- Owner permissions are virtual rather than persisted defaults: fresh servers do not seed editable owner permission rows, and the admin UI shows owner permissions as read-only green checks.
- RBAC editor and inspection APIs are exposed through ConnectRPC admin services. Admin entry is authenticated, and individual operations keep narrower gates such as `role.manage`, `role.assign`, `user.manage-accounts`, `user.manage-permissions`, or `room.manage`.
- Server role assignment is bounded by the assigner's own authority. A non-owner may assign a role only when they effectively possess every permission that role explicitly allows at the same scope, and may revoke it only when they have authority over all of its explicit allow and deny decisions. Only an effective owner may assign or revoke the `owner` role.
- Default permissions are creation-time state: fresh server defaults are seeded only into an empty RBAC stream, and channel-room defaults are committed atomically with room creation. A user who creates a room in a group also receives direct `room.manage` and `room.invite` allows on that room in the same batch ([FDR-019](FDR-019-room-lifecycle.md) Decision 18). Startup does not backfill missing or cleared decisions, except for the one-time upgrade grants in Design Decision 9.
- Role assignment and revocation events can record a reason: an auth provider's `group_roles` mapping, or `owners.emails`. An event without a reason is an admin change or an event from an older version. Chatto remembers which provider created each current assignment. Chatto revokes a provider-owned assignment automatically only for that provider ([FDR-050](FDR-050-provider-group-roles.md)); admins can revoke every assignment.
- Roles have a `pingable` setting that controls whether `@role` pings notify assigned room members. Fresh servers seed `moderator` as pingable and leave `owner`, `admin`, and `everyone` unpingable.
- User-initiated RBAC writes carry the authenticated user's ID as the event actor. Synthetic `system` actors are reserved for bootstrap, seeding, migrations, and other non-user maintenance.
- Losing access to a room through room-group layout or RBAC hides its
  notifications. They show again if the user regains access before they expire.
  Leaving the room removes them (FDR-012, decision 5).

## Design Decisions

### 1. One server-wide role catalog

**Decision:** Each role has one definition on the server. An assignment determines where a user holds the role. A permission decision determines what the role can do there. Assign a role on the server, in a room group, in a grouped room or in a thread of that room. Provider mappings and configured owners always use server assignments.

Local assignments follow these rules (proposed ADR-133).

- A group assignment covers the group and its current rooms. A room assignment follows the room when it moves. Neither covers a parent or sibling. DMs and conversations use only server assignments.
- In an established thread, **Roles** uses the room and root IDs. It shows exact assignments and their inherited sources. Thread owner requires an explicit assignment and activation. A member can manage the roster only with effective `role.assign` there and server support.
- Thread actions are `message.read`, `message.read-interactions`, `message.post-in-thread`, `message.post-in-interactions`, `message.attach`, `message.react`, `message.manage` and `role.assign`. An allow for `message.post` includes the two reply permissions. A denial can remove these included grants. It leaves separate reply grants in effect. Check both reply permissions before assigning or revoking a role with either decision.
- Thread management covers replies without a visible room echo and their slow mode. Roots, echoes and replies with visible echoes use room authority for edits, deletion and reactions. Authors keep their existing rights. Pins, new room posts and publishing an echo require room authority. An echo with files also requires room attachment permission.
- Count each role once. Its grants apply if any covering assignment is active or needs no activation. Its denials apply even when the role is inactive. A selection by name activates only a server assignment.
- Keep the scope of each permission decision. For example, a Publisher assignment in **announcements** cannot make a server allow override a room denial for `everyone`. Publisher needs an allow in that room.
- Check a bot owner's entitlement at the same target as the bot's direct permission. Notifications use the recipient's permissions with privileged mode off.

**Why:** The earlier two-tier split duplicated concepts and made permission resolution unpredictable. Collapsing into one tier with per-room-group / per-room overrides gives equivalent flexibility with one mental model. See ADR-027 and ADR-030.
**Tradeoff:** To explain access, inspect both the user's assignments and the permission decisions that apply to those roles.

### 2. Named subjects with an `everyone` baseline

**Decision:** For non-owner human users, select the nearest room/group/server decision independently for the direct user and every named role that covers the target. Denies win across those decisions. Select `everyone`'s nearest decision as the scoped baseline; a direct-user or named-role allow overrides an `everyone` deny only at the same or a nearer scope. If nothing applies, the result is denied at the API boundary. Bots instead use only explicit direct-user allows, further bounded by their owner's current RBAC entitlement.
**Why:** Operators can express an allowlist by denying the `everyone` baseline and granting a named role, while a named restriction role such as `suspended` still reliably denies. Role position remains irrelevant to authorization. See ADR-052.
**Tradeoff:** An `everyone` deny can be overridden deliberately at its own scope or a nearer one. A restriction role's deny beats other subjects' grants, but a nearer allow configured on that same role replaces its broader deny. Direct-user decisions follow the same nearest-scope rule. ADR-052 records the compatibility audit.

### 3. Four permission scopes

**Decision:** For each subject, channel checks use the nearest decision at Room,
Room group, or Server scope. DM checks use the nearest decision at Direct
messages or Server scope. All `message.*` permissions apply to Direct messages.
No `room.*` permission applies there. Fresh servers store no Direct messages
decision, so human users inherit Server decisions. Bots need an explicit
direct-user allow at the applicable scope. The effective `message.read` allow
includes `message.read-interactions`; bootstrap does not store a second grant.
**Why:** Operators need system-wide defaults, channel overrides, and a DM-only
policy for integrations without one permission object for each DM. See ADR-031,
ADR-052, and ADR-091.
**Tradeoff:** Scope precedence is per subject, not global: one role's room allow does not erase a different named role's deny.

### 4. Owners are effective-owner overrides

**Decision:** Each owner assignment requires activation. An active owner overrides even a direct denial within the assignment scope. Ownership does not bypass room membership, history limits, suspensions or archive rules. Owner role permission rows are not seeded on fresh servers and are not editable through the RBAC UI/API. Privileged mode gates the complete owner override at request time (ADR-105).
**Why:** Instance owners must not be able to lock themselves out through unusual role or per-user permission configuration. Activation depends only on entitlement, so the gate does not lock owners out. See ADR-040.
**Tradeoff:** Permission denials cannot restrict active owners within their scope, and owner permissions appear as virtual read-only allows rather than stored permission decisions. Restricting owner access requires changing ownership configuration or account state.

### 5. Config-designated owners converge on the durable role

**Decision:** `owners.emails` and `owners.dids` are materialized as durable `owner` role assignments. The request that verifies the email, links the identity, or creates the account assigns the role before it returns. If that assignment fails, the request fails. A repeated request, the next sign-in, or the next boot then assigns the role. Permission checks use only the durable role, and the role cannot be revoked while the matching email or identity remains configured.
**Why:** One durable representation keeps live authorization and current
notification visibility consistent. No worker or job is necessary: a process
that stops between the two facts starts again, and each boot repairs all
matching accounts.
**Tradeoff:** After a failed assignment, the account exists or the email is verified without the role until one of these repairs. Removing an email from `owners.emails` does not automatically revoke an already materialized owner role; operators may revoke it after updating configuration. New owner assignments record the configuration as their reason, so they can be told apart from manual ones. Assignments from older versions have no reason.

### 6. Target-user mutations are permission-gated and role assignment is bounded

**Decision:** Mutations that target another user require concrete permissions, not actor-vs-target rank checks. Server role assignment uses `role.assign`, but a non-owner may assign only roles whose explicit allows they themselves effectively hold at each exact scope. Revocation is also bounded by every explicit allow and deny on the role, because removing a deny can restore authority. The `owner` role remains owner-only; `admin` has no implicit authority outside its explicit permissions. Account lifecycle and recovery operations use `user.manage-accounts`; direct user permission overrides use `user.manage-permissions`; moderated room removal uses `room.remove-member`.

A manager who uses `room.manage` to edit a role or `everyone` must hold
the permission to allow it or clear a denial. The check covers the group
or room and all affected descendants. A personal denial in one private
or archived room can stop a group edit. Check current authority even
if the manager set the denial. A manager who loses `message.post` after
denying it to `everyone` needs an active covering owner or a server role
manager to clear the denial. Server role managers with `role.manage`
keep full control of the matrix.

Configure `role.assign` at server, room group or room scope. A thread uses
the decisions of its room. A local command changes one human user's
assignment at one exact group, grouped room or thread. It leaves server
assignments unchanged.

- Only an active owner covering the target can appoint or remove an owner.
  To remove your own local `owner` or `admin` assignment, activate ownership
  at a broader scope. This lets a sole server owner remove a narrower
  assignment. Server self-protection stays unchanged.
- Other callers need effective `role.assign` and every permission the role
  allows or denies at the target and in each current descendant. A group
  assignment follows rooms that enter the group later.
- To assign a role with a denial, these callers also need server
  `role.assign`. An inherited denial that applies only while a protected
  role is inactive counts. This rule prevents a local delegate from
  imposing a restriction they cannot remove.
- Leaving a room or archiving it preserves assignments. A room move keeps
  the room and thread assignments. Deleting the room removes both. A group
  must be empty before deletion. Deleting a group, account or role removes
  its assignments.

**Why:** Concrete permissions are easier to audit and explain than a role-rank hierarchy, while bounding `role.assign` prevents delegated role managers from granting authority they do not possess or removing restrictions they cannot control.
**Tradeoff:** A delegated assigner may need the target role's underlying permissions even when they only administer membership. Owners remain the recovery path, and old replicas can enforce the earlier unbounded rule during a rolling upgrade until they are replaced.

### 7. RBAC state is event-sourced

**Decision:** Role definitions, role order, assignments, and explicit permission decisions are durable events, with reads served from an in-memory RBAC projection.
**Why:** This aligns RBAC with Chatto's current event-sourced architecture and makes authorization reads rebuildable from the deployment event log. See ADR-033 and ADR-035.
**Tradeoff:** Writes must append events and wait for local projection catch-up before returning, so mutation paths need optimistic concurrency handling instead of direct state writes. Authorization-sensitive commands validate stable request-time RBAC, room-group, and user inputs. Domain events use OCC on the aggregate or filter that owns the command invariant. A cross-aggregate revocation that occurs after the final authorization validation can overlap an already-authorized command.

A new local assignment must never outlive a concurrent deletion of its
target, role or user. A single assignment fact cannot guard these resources
separately. The server checks the complete event log position for this
infrequent write (ADR-068, ADR-087). Any intervening event can cause a
retry. Revocation checks only the RBAC position because deletion also
removes the assignment. Chat traffic cannot delay revocation.

User-triggered RBAC events are audit facts as well as state facts, so their event envelope actor is the user who performed the operation. Core APIs still accept `SystemActorID` for trusted non-user paths such as bootstrapping default roles and permissions.

### 8. Permission-decision events carry typed scope and subject

**Decision:** Permission grant/deny/clear events store `scope` as `{kind, id}` (`SERVER`, `GROUP`, `ROOM`) and `subject` as `{kind, id}` (`ROLE`, `USER`).
**Why:** The old flattened fields made role/user permission subjects indistinguishable and relied on string conventions for scope. The typed shape freezes the domain model before beta and prevents future role IDs from colliding with user IDs.
**Tradeoff:** Event constructors do a little more validation, and compatibility readers for older persisted event shapes have to infer subject kind from legacy wire fields.

### 9. Defaults are one-time initialization, not startup policy

**Decision:** Apply the current server default set only when the durable RBAC stream is empty. New groups and ordinary rooms store no default decisions. Commit a channel room and any exceptional default decisions in one atomic EVT batch: fresh announcements rooms deny `message.post` to `everyone` and allow it for `admin` and `owner`. Owners can post there when they select `owner` in privileged mode or have an independent active grant. Do not reset existing permission state during startup. A new permission that
gates an existing capability gets a one-time upgrade grant (ADR-113):

- Initialize each missing server-level `everyone` call permission once. Any
  historical grant, deny, or clear of that decision prevents it.
- Upgrade a 0.4 log once as a set. Allow `message.read` for `everyone`, and
  copy each current `room.ban-member` decision to `room.remove-member`. Any
  historical decision for a permission introduced in 0.5 prevents the whole
  set. Capabilities that are new in 0.5, such as bots and invite links, get
  no upgrade grant.

These grants preserve existing capabilities without undoing an operator's
later decision.

The invitation permission split also copies current server-scope `user.invite`
allows and denies to `user.manage-invites` once. A historical decision for the
new permission, including a clear, prevents another copy. The original decisions
remain as non-privileged issuance grants or denials. Fresh admins receive both;
everyone receives neither. See [FDR-036](FDR-036-invite-links.md).
**Why:** Absence is a meaningful RBAC state. Reapplying code defaults on every startup makes an operator's explicit clear indistinguishable from incomplete bootstrap state.
**Tradeoff:** Apart from the explicit upgrade grants above, adding a new code default does not grant it to existing servers or rooms automatically. Changes of meaning, such as `room.manage` for room-group managers, remain manual review items. Older replicas in a rolling deployment still use their historical non-atomic room-creation path until they are replaced.

### 10. The permission catalog defines inclusion

**Decision:** Treat permission identifiers as opaque, stable values. Use
`domain.capability` or `domain.capability-with-qualifier` for current names.
Define each inclusion directly in the permission catalog. The catalog states
that `message.read` includes `message.read-interactions`. The narrow permission
does not include the broad permission. A narrow deny cannot restrict an
effective broad allow, and a broad deny cannot restrict a separate narrow
allow. Inclusion changes effective authorization only and does not store an
additional grant. Catalog validation rejects unknown targets, self-inclusion,
and relationships with incompatible categories or scopes. Public APIs and EVT
facts use the stable identifier.
**Why:** Authorization must not change because a developer chose punctuation
for a new identifier. Explicit metadata keeps inclusion reviewable while stable
identifiers preserve persisted facts and integrations.
**Tradeoff:** The backend and frontend catalogs must keep their explicit
relationships in sync. Tests cover the current relationship.

## Permissions

- `call.start`, `call.join`, `call.voice`, `call.camera`, and `call.screenshare`
  separate starting, joining, and publishing media. Room membership remains
  mandatory. These permissions apply to rooms and the shared Direct messages
  scope. See [FDR-016](FDR-016-voice-calls.md).

The full permission catalog is in `cli/internal/core/permission.go`. Key permissions that gate RBAC management itself:

- `role.manage` — configure role definitions and the permissions attached to them.
- `role.assign` — assign or revoke roles, bounded for non-owners by the target role's explicit scoped permission decisions.
- `user.manage-accounts` — create users, edit account identity, reset passwords, attach verified emails, clear login cooldowns, and bypass the holder's own login cooldown.
- `user.manage-permissions` — edit direct per-user permission overrides.
- `admin.view-users`, `admin.view-audit` — gate specific admin UI sub-views; admin UI entry is derived from concrete capabilities rather than a standalone `admin.access` permission. System diagnostics are owner-only and exposed through a viewer capability, not through grantable RBAC.
- `message.read` — read message content and message-specific metadata in
  channel rooms and DMs. Fresh servers grant this to `everyone` at server scope.
  Upgraded 0.4 servers receive the same grant once. Startup does not reconcile
  it after that.
- `message.read-interactions` — read only threads that the account
  started or where another account directly mentioned it. A relationship gives
  access to the complete thread. An effective `message.read` allow includes
  this permission. Fresh and upgraded servers store only the `message.read`
  grant for `everyone`.
- `message.post` — post root messages and thread replies, and let humans and bots start DMs.
  Includes `message.post-in-thread` and `message.post-in-interactions`. A narrow
  deny cannot restrict an effective broad allow.
  Bots need an explicit grant within their owner's authority. Fresh servers
  grant this permission to `everyone` at server scope. Fresh announcement rooms replace that baseline
  with a room-level `everyone` deny and a room-level `admin` allow. Moderators
  and other named roles need their own room-level posting grant.
- `message.post-in-thread` — reply in any readable thread where room policy permits it.
- `message.post-in-interactions` — reply only in readable threads with an interaction relationship.
- `message.attach` — attach files to new messages. Fresh servers grant this to `everyone` at server scope; existing servers are not automatically backfilled after upgrade, so operators may need to grant it manually if uploads should remain enabled.
- `room.invite` — in a room group, a member needs an allow to invite a human
  server member to a room. Fresh servers grant it to admins only. In an
  active conversation, active human members can add other active humans
  immediately unless a decision denies this permission. An allow alone
  cannot replace membership. Check without privileged mode. An inactive role
  grant does not count as a deny. See ADR-134, FDR-019 and FDR-051.
- `room.manage` — edit/configure/delete channel rooms.
- `room.remove-member` — remove current channel-room members with an optional suspension. In an active conversation, a human member can also end another person's membership without this permission (ADR-134). This does not suspend that person. DM membership is not managed through this permission. Upgraded 0.4 servers copy each `room.ban-member` decision to this permission once.

## Related

- **ADRs:** ADR-027 (instance/space consolidation), ADR-030 (space tier retirement), ADR-031 (room-group-centric ACL), ADR-033 (event-sourced state), ADR-035 (per-aggregate migration), ADR-037 (DM access via membership), ADR-040 (permission-only RBAC with owner override and explicit catalog inclusion), ADR-042 (protobuf-first public API), ADR-044 (ConnectRPC service conventions), ADR-052 (subject-specific RBAC with an everyone baseline), ADR-076 (notification occurrences), ADR-077 (persistent notification list), ADR-080 (explicit message-read permissions), ADR-082 (derived thread interactions), ADR-087 (request-time authorization with aggregate OCC), ADR-096 (session-scoped privileged mode), ADR-105 (privileged mode gates the owner override), ADR-113 (one-time upgrade grants for new permissions)
- **FDRs:** Every FDR that mentions a permission depends on this one; see also FDR-012 (Notifications), FDR-038 (Bot Accounts), FDR-039 (Message Access & Interactions), and FDR-046 (Privileged Mode).
