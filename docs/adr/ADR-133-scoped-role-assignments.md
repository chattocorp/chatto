# ADR-133: Scoped Role Assignments

**Status:** Proposed
**Date:** 2026-12-15

## Context

Rooms 2.0 (#2124) lets members create rooms in a room group where they have
`room.create`. A member who creates a room must be able to manage it, invite
people, and remove members. The member must also be able to share these
rights with other people in that room.

Today, a role assignment applies to the complete server. Role decisions can
have server, group, or room scope (ADR-052), but a role holder gets the
decisions of the role everywhere. To give one person rights in one room, an
operator must write direct-user decisions (`user.manage-permissions`) or
create one role for each room. Room managers cannot delegate their rights.

We considered three models:

1. **Direct-user grants for the creator**, and room managers who can give
   their own rights to other users in the room. Managers are peers. Chatto
   gets a second delegation rule next to `role.assign`.
2. **A room owner**, a room property. The owner has the room rights and is
   the only person who can give rights to other users. This adds a special
   subject to the resolver.
3. **Scoped role assignments.** A server role is assigned at server, room
   group, or room scope. Its decisions apply only inside that scope.

Model 3 uses only the concepts that Chatto already has: roles, scopes, and
`role.assign` with its authority bound (FDR-001 Decision 6). Operators define
what "Room admin" means once. Delegation in a room is an ordinary role
assignment. The model also covers delegated room-group management.

FDR-001 Decision 1 keeps one server-wide role layer and rejects separate
"space roles" (ADR-027, ADR-030). This ADR keeps that decision: role
definitions stay server-wide. Only the assignment gets a scope.

## Decision

### 1. An assignment has a scope

A role assignment is the triple (user, role, scope). The scope is the server,
one room group, or one room. There is no Direct messages scope. A user can
have the same role at more than one scope.

These assignments are server scope only:

- the `owner` role, including `owners.emails` materialization (FDR-001
  Decision 5),
- assignments from an auth provider's `group_roles` mapping (FDR-050).

`everyone` has no assignments. Bots have no role assignments (FDR-038).

### 2. The resolver includes a role only inside its scope

A role assignment makes the role a subject of a permission check only when
the target of the check is inside the assignment scope:

| Assignment scope | Checks that include the role                             |
| ---------------- | -------------------------------------------------------- |
| Server           | All checks.                                              |
| Room group G     | Checks for G, and checks for each room that is in G now. |
| Room R           | Checks for R.                                            |

A check without a room or group target, such as a server permission, uses
only server-scope assignments.

When the role is a subject, it contributes its nearest decision for the
target as today (ADR-052). Allows and denies apply the same way. All other
ADR-052 rules stay unchanged: deny wins across subjects, and `everyone` is the
baseline.

A role that is protected by Shield Mode (ADR-105) requires selection at every
scope. The roles that a session can select are the protected roles that the
user has at any scope.

### 3. `role.assign` applies at server, group, and room scope

To assign role R at scope S, the actor needs `role.assign` at S. The actor
must also hold, inside S, every permission that R explicitly allows inside S.
To revoke, the actor must also hold every permission that R explicitly denies
inside S. "Inside S" means each explicit decision of R whose target can apply
in S:

- a server decision of R: the actor needs the permission at S,
- a group decision of R for a group in S, or for the group of S: the actor
  needs the permission at that group,
- a room decision of R for a room in S: the actor needs the permission in
  that room.

This is the FDR-001 Decision 6 bound, limited to the assignment scope. An
effective owner bypasses it, as today. Only server scope accepts the `owner`
role. The self-protection rules for `owner` and `admin` stay.

### 4. Room creators get the roles that are marked for creators

A role has a new setting: **Assign to room creators**. When an account
creates a channel room, the same atomic EVT batch assigns each marked role to
the creator at the scope of the new room. Changes to the setting do not change
existing assignments. Rooms that the system creates get no such assignments.
Bots get none, because bots have no role assignments.

Fresh servers seed a role `room-admin` (display name "Room admin") with this
setting on. Its decisions are server-scope allows for `room.manage`,
`room.invite`, `room.remove-member`, and `role.assign`. Because the role is
assigned only at room scope, these allows apply only in the creator's room.
With `role.assign`, a room admin can assign "Room admin" to other people in
that room (Decision 3), but no role that has more rights.

Upgraded servers get no new role and no marked role (ADR-113). Operators can
create or mark a role.

### 5. Assignments use the existing events with a scope field

`RbacRoleAssignedEvent` and `RbacRoleRevokedEvent` get an optional
`RbacPermissionScope scope` field. An event without a scope, including every
existing event, is a server-scope assignment. A revocation removes only the
assignment at its scope. `RbacRoleDeletedEvent` removes all assignments of
the role at all scopes.

The RBAC projection keys assignments by (user, role, scope). Its snapshot
schema changes, so its contract changes. The notification-decision snapshot
embeds the RBAC state, so its contract changes too.

### 6. Room and group deletion revoke their assignments

The atomic batch that deletes a room revokes each assignment at that room
scope. The batch that deletes a room group revokes each assignment at that
group scope. Account deletion revokes all assignments at all scopes.

A room that moves to a different group leaves the scope of the old group's
assignments and enters the scope of the new group's assignments. Room
membership and role assignments are independent: leaving a room does not
revoke a role at that room.

### 7. Mentions and display follow the scope

- An `@role` mention in room R notifies the members of R who have the role at
  server scope, at the group of R, or at R.
- Server-wide views show server-scope assignments: profile role badges,
  directory rows, and the admin member list.
- Assignment management shows all assignments with their scope: the member's
  role assignments, the role roster, and the room and group settings. The
  role catalog counts distinct users with an assignment at any scope.
- The permission explainer names the assignment scope of each role subject.
- Realtime `RoleAssigned` and `RoleRevoked` events carry the scope, so
  clients refresh permissions for the correct room or group.

## Consequences

- A creator can manage their room without an operator, and can share the
  room rights through an ordinary role assignment.
- Delegated room-group management needs no new mechanism: assign a role at
  the group.
- Room admins are peers. One room admin can revoke "Room admin" from a
  different room admin in the same room, also from the creator. Operators
  resolve conflicts.
- A room admin can assign, in their room, a role that only denies, because
  the bound checks only allows for assignment. This gives room-local
  restrictions, for example a role that denies `message.post`. To revoke it,
  the actor must hold the denied permissions. This is intended. Room removal
  and suspensions (FDR-019) stay the usual moderation tools.
- A bot that creates a room gets no room rights, because bots have no role
  assignments. This is a known gap. Bot-created rooms are not an important
  use case now.
- Each consumer of role membership must use the scoped reads. The inventory
  has about 60 call sites, mostly in the resolver, assignment management,
  mentions, notifications, and directory reads.
- This replaces the direct-user creator grants of the unmerged Rooms 2.0
  step 3a.

## Open Questions

1. **`owner` at room or group scope.** A creator could get `owner` at the
   scope of their room instead of a marked role. The scoped owner can do
   everything in that scope, after selection in Shield Mode. Decide: can
   RBAC restrict a scoped owner, which actors can revoke a scoped owner, and
   do checks such as `IsServerOwner` use only server-scope `owner`.
2. **Scoped role decisions.** Roles can have decisions at server, group, and
   room scope (ADR-052). Scoped assignments overlap with this. Decide if role
   decisions still need group and room scope, or if `everyone` decisions and
   scoped assignments are sufficient.
3. **Review results.** A first loophole review found these points. Decide
   each one before implementation:
   - **Assignment precedence.** Proposal: an assignment at a wider scope
     wins over an assignment at a narrower scope. A role that only denies,
     assigned at a room, then cannot remove rights that a server or group
     assignment gives.
   - **Who edits role decisions at a scope.** Today `room.manage` lets a room
     manager set room decisions for every role, also for `moderator` and
     `admin`. Proposal: a room manager edits only `everyone` and the roles
     assigned at that room. Other decisions need `role.manage` at a wider
     scope. Owners keep the Shield Mode override.
   - **Restrictions outside RBAC.** A server-wide suspension or ban must not
     be a role, because a room manager could allow it again in the room.
   - **Room moves.** A room that moves to a different group gets the
     decisions of that group. This is accepted.
   - **Reads without scope.** Existing role reads return only server-scope
     assignments. New reads take a scope. A missed call site then gives too
     few rights, not too many.
   - **Provider-managed roles** (FDR-050) are assigned only at server scope.
   - **Server-only permissions** come only from server-scope assignments.
   - **Undefined rules:** scope validation (no DMs, no archived rooms),
     which roles can be marked for creators, role rosters for a scoped
     `role.assign`, the last room admin, Shield Mode per role or per
     assignment, and `@role` mentions in DMs and threads.

## Compatibility

- Existing servers have only server-scope assignments. Their behavior does
  not change.
- A downgrade to an earlier version is not possible after the first scoped
  assignment. An earlier version reads a scoped assignment as a server-scope
  assignment and grants the role everywhere. The release note must say this
  as an upgrade action, and the upgrade guide must name the release.
- Clients and API: assignment RPCs and the realtime role events get an
  optional scope. Without a scope, they keep their server-scope meaning.
  Older clients see scoped assignments as server-scope assignments in
  management views until they update.

## Related

- ADR-027, ADR-030 (one role layer), ADR-031 (room groups as permission
  containers), ADR-052 (resolver), ADR-105 (Shield Mode), ADR-113 (upgrade
  grants)
- FDR-001 (Decisions 1, 2, 6), FDR-017, FDR-019, FDR-038 (bots), FDR-050
  (provider group roles)
- Issue #2124 (Rooms 2.0)
