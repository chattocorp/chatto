# ADR-133: Scoped Role Assignments

**Status:** Proposed
**Date:** 2026-12-15
**Revised:** 2026-12-29

## Context

An operator can define what moderators can do in a room. Today, assigning
Moderator to a person makes that person a moderator across the server.
To delegate work in one room, operators must create another role or manage
individual permissions.

The two settings answer different questions.

- **Assignment:** Where does this person hold the role?
- **Permission matrix:** What can holders of this role do here?

Both are useful. A server can import Engineering membership from an identity
provider and give the whole team access to a room group. A room manager can
then give one engineer publishing rights in a single room.

## Decision

### Keep the permission matrix and scope the assignment

Keep one server-wide catalog of roles (FDR-001). Identify each assignment by
user, role and scope. For each check, include a role if at least one of the
user's assignments covers the target. Include that role only once.

| Assignment | Targets it covers                                                 |
| ---------- | ----------------------------------------------------------------- |
| Server     | All targets, subject to existing DM and conversation rules        |
| Room group | The group, its current rooms and their threads                    |
| Room       | The room and its threads                                          |
| Thread     | Only that thread, identified by room ID and root message event ID |

A user can hold the same role in several places. Revoking one assignment
leaves the others intact. A check at a parent scope never uses assignments
from its children. Only server assignments apply to server operations.

Local assignments apply to grouped channel rooms and their threads. DMs,
conversations and their threads have no local assignments (ADR-095, ADR-134).
Provider mappings and configured server owners continue to create server
assignments (FDR-050). Bots receive no roles. Membership in `everyone`
remains implicit.

### Preserve permission resolution

For ordinary roles, filter the applicable roles first. Then apply ADR-052
unchanged. Each role and the user contribute their nearest explicit decision.
A denial from any of these subjects wins. An allow can override an
`everyone` denial at the same or a more specific decision scope.

The assignment determines whether the role participates. It does not change
the specificity of a decision. A server allow remains a server allow even
when the user holds the role only in a room. Keep group and room overrides
for named roles, `everyone` and individual users. This proposal adds no
thread column to the permission matrix. Thread checks use the containing
room's decision chain.

### Example: Engineering and #announcements

An OIDC mapping assigns Engineering at server scope. Alice and Bob both
belong to Engineering. Alice also holds Publisher in #announcements only.
A dash means no explicit decision.

| Target            | Permission     | everyone | Engineering | Publisher |
| ----------------- | -------------- | -------- | ----------- | --------- |
| Server            | `message.post` | Allow    | —           | —         |
| Engineering group | `room.list`    | Deny     | Allow       | —         |
| Engineering group | `room.join`    | Deny     | Allow       | —         |
| Engineering group | `message.post` | —        | Allow       | —         |
| #announcements    | `message.post` | Deny     | —           | Allow     |

Both engineers can find and join the group's rooms. Assume both joined and
can read messages. Both can post in #general. In #announcements the room
denial for `everyone` takes precedence over the Engineering group allow.
Only Alice has the matching Publisher allow in that room. A new engineer
gets the same access as Bob through the provider mapping.

If the operator moves the Publisher allow to the server column, Alice
also loses posting access in #announcements. The room assignment alone
cannot override the room denial.

### Scope ownership like any other assignment

Keep one virtual `owner` role. An active owner passes every permission
check within the assignment's scope, including checks in its descendants.
As for server ownership today, the override precedes ordinary grants and
denials. For example, a server-wide posting denial on a user cannot prevent
that user from posting in a room where they are an active owner.
No editable permission rows are needed. Show the scope and target
in the UI, for example **Server owner**, **Group owner · Engineering**,
**Room owner · #announcements** or **Thread owner · Release dates**.

Check the resource affected by each action. A thread owner can moderate
replies in that thread. Removing a member from the room requires authority
in the room. Moving a room still requires the relevant checks in both
groups. Ownership does not bypass independent membership, history,
suspension or archive rules. A suspension must prevent the owner from
lifting their own suspension.

Shield Mode must distinguish assignments (ADR-105). Activating Room owner
cannot activate Server owner, even when the same person holds both.
For overlapping assignments, a role grants permissions if at least one
covering assignment is active or needs no activation. Its denials always
apply while assigned in scope (FDR-046).
Keep protection on the role. Every owner assignment requires activation.
Legacy selections by name activate server assignments only. Compare the
complete selection when sharing realtime views or updating call access.

### Delegate within the target scope

Extend `role.assign` to groups, rooms and threads. Check authority at the
scope of the assignment being changed. A room owner cannot revoke a group
assignment. Only an active owner covering the target can appoint or remove
another owner there. Keep configured server owner and self-protection rules
for server assignments.

For other roles, apply the FDR-001 Decision 6 bound throughout the proposed
scope. Check every applicable allow against the actor's effective authority
where it would apply, including inherited allows and narrower exceptions.
For revocation, also check denials because removing one can restore access.
A local manager must not bypass this bound by editing a role or `everyone`
through `room.manage`. Check permission edits that grant access or clear a
denial against the same authority.

### Preserve lifecycle and visibility rules

- A room assignment follows the room. Group assignments follow current
  group membership of the room. Recompute access after a move.
- Leaving a room does not revoke assignments. Archiving preserves them.
  Deleting a target removes its assignments and those of deleted descendants
  atomically. Deleting a role or account removes all its assignments.
- Keep thread state in the room (ADR-038). Resolve the target from the stored
  root and thread containment, independently of reply attribution. A thread
  assignment cannot expose sibling threads or the rest of the timeline.
  Keep interaction-based access from ADR-082 independent of assignments.
- Server badges and server-wide role checks use only server assignments.
  Scope management reads to the caller's authority. Show assignment scopes
  separately from permission decision scopes in the explainer.
- Use the same target for authorization, bot owner ceilings, mentions,
  notification visibility and realtime updates. A thread-only role mention
  reaches eligible members in that thread only. Invalidate affected views
  on revocation, moves and Shield Mode changes.

## Compatibility

Use one role assignment throughout the server, API, client and frontend. Each assignment
identifies a role and has an optional scope. Absence, including JSON null,
means the server. A present scope must identify one group, room or thread.
Reject empty, malformed and unknown scopes. Use the complete key for edits,
permission explanations and Shield Mode. The same role can appear several
times in an explanation but contributes only once to a permission check.

Use the existing `AssignRole` and `RevokeRole` commands. Accept exactly one
of the assignment and the legacy server role name. Clients can send the
legacy name for a server assignment to support 0.6. For a scoped write,
send only the nested assignment. A 0.6 server ignores the new field and
rejects the empty name. A separate scope beside a legacy role name would
let an old server grant server ownership to a room owner. Reject unknown
JSON and binary fields on these commands, on `ListRoleAssignments` and
on `ActivatePrivilegedRoles` to prevent silent loss of scope or filters.

Advertise support through `ListFeatures`. Check the echoed scope on
`GetUserRoleAssignments` and `ExplainPermissions`. Earlier servers can
return server data for a scoped request. Filter the roster by authority
before pagination. Membership lists and badges remain server-only.
Scoped changes send a private permission refresh without assignment
details to the holder and affected bots.

For Shield Mode, send the complete selection to `ActivatePrivilegedRoles`.
When any choice has a scope, send all assignments together and leave legacy
names empty. A 0.6 server then rejects the entire selection. Never retry
a scoped request as a server operation or activate all roles on failure.

Use the same key in the projection, commands, permission checks, explanations,
Shield Mode, sessions, realtime delivery and call recovery. Store the role name
and optional scope together as `RbacRoleAssignment`. The user ID belongs to
the containing record. Compare the complete selection after sorting and
removing duplicates. Never merge assignments just because their names match.

Store each fact as one Protobuf `Event`. Keep `role_name` at field 2 of
`RbacRoleAssignedEvent` and `RbacRoleRevokedEvent`. Add the optional `scope`
at field 4. This preserves existing events without a second role name.
Reject automatic change reasons on scoped assignments. A revocation removes
only the exact key. Keep the existing `role_assigned` and `role_revoked`
subjects on the server, group or room aggregate. A thread uses its room.

Use one projection table and one snapshot row per user and assignment.
Keep the provider issuer as metadata on server rows only. Server membership,
role counts, provider reconciliation and server ownership must use the exact
server scope. Resource deletion excludes server rows. The new schema
fingerprint invalidates earlier snapshots, including the shared content view
for notification decisions. Rebuild from the log.

Write only the complete assignment list in new Shield Mode activation
events and session and call records. Read 0.6 name lists as server
assignments. Reject mixed encodings and invalid scopes before granting any
authority. When rewriting a session, preserve its activation deadline.
Audit readers must read `assignments` for 0.7 and `role_names` for 0.6.
An audit event never restores session authority.

Ship the reader and writer together in 0.7. This replaces the proposal for
separate events and a reader release. An offline upgrade lets every
consumer keep the same event format and decoder. This is a Chatto
exception to rule 1 of [ADR-114](ADR-114-jetstream-storage-conventions.md).

A 0.6 reader ignores field 4. It can grant server ownership to a room
owner or revoke a server role when a local assignment ends. Revocation
leaves the original event in the log. There is no automatic version check.
Do not mix versions or downgrade. Back up the server and test the restore.
Stop all old replicas, exporters and other event readers. Upgrade all of
them before starting any 0.7 process. To recover on 0.6, restore the
pre-upgrade backup. This discards all later changes.

## Consequences

Operators can reuse roles without duplicating them per room. Existing
permission matrices and OIDC mappings remain supported. There is no
migration to additive roles or plan to remove scoped role decisions.

Creation and ownership remain separate decisions. Keep the direct
`room.manage` and `room.invite` grants for grouped room creators
([FDR-019](../fdr/FDR-019-room-lifecycle.md) Decision 18). Do not infer
ownership from those grants or from thread authorship
([FDR-002](../fdr/FDR-002-replies-and-threads.md) Decision 11).
Automatic ownership would also confer moderation and delegation rights.

A thread assignment cannot authorize changes to the room timeline.
Moderating another person's root or an echoed reply requires room-level
authority. This also applies to reactions on roots and replies with a
visible echo. The two views share the same reactions (FDR-003). Removing
the echo returns the reply to thread authority. Author rights stay
unchanged. Retracting the root can leave
replies in the thread (FDR-004). Preserve assignments while the thread
exists. Delete them with the thread or its room. Store only explicit
assignments. One room deletion fact clears the room and all its threads.

Only an active covering owner or a server role assigner can assign a role
with denials locally. The server role assigner must hold every permission
that the role allows or denies in the target scope. A covering owner can
still restrict a manager who cannot revoke the assignment. A broader owner
can reverse it.
Test that local owners cannot act on parents or siblings, including after
a room move.

Tracking issues: [#4043](https://github.com/chattocorp/chatto/issues/4043)
and [#2124](https://github.com/chattocorp/chatto/issues/2124).
