---
title: Who may do what
summary: How roles, scopes, the owner override, and membership decide each action, and how a command checks them safely.
icon: icon-[lucide--shield-check]
---

A permission is a named capability, such as `message.post` or `room.create`. A role is a named set of decisions about permissions. Each decision allows or denies one permission in one scope.

For each action, Chatto finds the explicit decisions that apply to the user and combines them with a small set of rules. If no decision applies, the server denies the action. A role name or a role rank gives no authority. The only exception is the owner.

## Roles carry decisions, not rank

Each role, also `admin`, gives only its explicit decisions (ADR-040). A role has a position, but the position controls only the display order.

The system roles are `owner`, `admin`, `moderator`, and `everyone` (FDR-001). Each authenticated human user belongs to `everyone` automatically, and can have more roles. A decision can also apply to one user directly.

A bot is different. It does not inherit `everyone` or a named role. It has only the permissions that someone allows to it directly, and never more than its human owner has (FDR-001).

For administrative actions on another user, Chatto checks a permission. The role order has no effect. For example, `role.assign` controls role assignment. A user can assign a role only if they have each permission that the role allows. For a local assignment, the check includes the target and its descendants. Only an active owner of the target or a broader scope that covers it can grant or revoke ownership.

A room manager can edit the role permissions of the room. To allow a permission or clear a denial for a role or `everyone`, the manager must hold that permission. For a group edit, the check also covers the rooms in the group. A manager who loses permission to post after denying it to `everyone` needs help from an active owner or a server role manager to reopen the room. A server role manager with `role.manage` can edit the full matrix (FDR-001, FDR-019).

## Scopes, and how one check resolves

A decision is set at one of these scopes: Server, Room group, or Room. A room group is a set of channel rooms that share permissions. A channel room belongs to one group unless it is a conversation (ADR-031, ADR-134).

An assignment determines where a person holds a role. A person can hold the same role on the server, in a room group, in a room and in a thread. When the server advertises support, the Roles tab in group and room settings shows assignments for that target. The Permissions tab controls the decisions. Role managers can inspect both for another person (FDR-024). For a local assignment, the permission check counts a role once if an assignment covers the target. A room assignment follows the room. A group assignment follows the current list of rooms in the group. A server allow keeps its server scope even if the person holds the role only in one room (FDR-001).

In a thread, **Roles** applies to that thread alone. The thread uses the permission decisions of its room. A Thread owner can moderate replies after activating the assignment. To change another person's root or a reply that also appears in the room, the moderator needs room authority. Retracting the root keeps the thread and its assignments. Reading a thread still requires room membership and access to its history (FDR-001, FDR-039).

For each role, Chatto uses the nearest decision: Room first, then Room group, then Server. A room decision replaces the group and server decisions of the same role for that room. It does not change the decisions of a different role.

A new server gives the usual member permissions to `everyone` at server scope, so ordinary rooms work immediately (ADR-040). Decisions for a group or a room are local exceptions. When a user creates a room in a group, the same atomic write also allows `room.manage` and `room.invite` to that user directly in the new room. Creating a room never assigns `owner`. An administrator can remove the two grants. A room or group decision alone cannot turn Universal on or off, because this adds or removes each eligible member of the server. This change also needs `server.manage` (FDR-019, ADR-031). Members who can start DMs can also create conversations: private rooms without a room group. Group decisions do not apply to them (ADR-134).

The server resolves each permission in this order (ADR-052):

1. An owner whose override is active is allowed.
2. The user and each assigned role give their nearest decision. If one of them denies, the result is a denial.
3. The nearest decision of `everyone` is the baseline. An allow from step 2 overrides a denial of `everyone` only at the same scope or a nearer scope.
4. If nothing decides, the server denies the action.

The announcements room of a new server shows the rule. The room denies `message.post` to `everyone` and allows it to `admin`, both at room scope (ADR-031). Ana activates her `admin` role, so she can post. Ben has only `everyone`, so he cannot. A server-wide allow from a different role does not help Ben, because the room denial is nearer.

A permission can include another permission. The permission catalog states each inclusion explicitly. For example, `message.read` includes `message.read-interactions`.

## Owners and privileged mode

An owner is a user with the `owner` role. Owners are entitled to every applicable permission within their assignment scope. This overrides even a direct denial (ADR-040, FDR-001). Thus an owner cannot lock themselves out with an unusual configuration.

The entitlement is not always in effect. The owner override applies only while the session of the owner has privileged mode active with an `owner` assignment selected that covers the target (ADR-105, FDR-001). Without it, an owner resolves through the rules above like each other user.

Privileged mode belongs to one session and has a fixed 15-minute deadline (ADR-096). Use of a permission does not extend the deadline. The session can use grants from each selected protected assignment. A room owner who also owns the server can select the room alone. Name-only activation selects only server assignments. Each check still requires a current assignment (FDR-046). Direct user grants and grants from unprotected roles apply without it. A bot cannot activate privileged mode.

## Private rooms, direct messages, and the permission to read

A default room also needs both `room.manage` and `server.manage` to change its setting. Chatto checks `room.join` when it creates a human account. It writes the account and the eligible room joins together. People can leave a default room (FDR-019).

In a room group, a private channel room admits people by invitation or when a manager adds
them (FDR-019). Members and people with a pending invitation can find it in
the room directory. Permission grants, including the owner override,
cannot let a person join it on their own. A private room stays private for its
lifetime.

Private limits who can join. It does not hide the room from people who manage
it or edit permissions. `room.manage` in the group or on the server includes
its private rooms, and the permission matrices of roles and human users list
them (FDR-001, FDR-019).

In a conversation, the creator has the same rights as other members.
Conversations have no invitations. Each active human member can add
another active human immediately unless a decision denies `room.invite`
or the person has a room suspension.
Each human member can remove another member from an active conversation,
even the creator. When membership activity is visible, the conversation
shows who added or removed each person. A member can add the person
again after removal or departure.
Open the person's menu from the member list or from a message they wrote.
Members with `room.remove-member` can also choose **Moderate…** in this menu.
A moderator must give a reason and can suspend the person.
Nobody can lift their own suspension, even with an active owner override.
The conversation history shows an ordinary departure when membership
activity is visible. It omits the moderator's name and the reason.
When the last member leaves, Chatto archives the conversation and keeps
its history (ADR-134, FDR-019).

By default, people who accept an invitation can read conversations that
started after the invitation. If they left or were removed while the
invitation was pending, they can read conversations started after their
last departure. People added directly can see their own join when membership
activity is visible. They can read threads started after they join.
A person with access to the full history can choose to include it in an
invitation or when adding a member (FDR-019, FDR-051). A mention or a new
reply does not give a restricted member access to an older thread (FDR-039).

Each current member of a grouped room can see who has a pending invitation
to it. The member list shows them in **Invited** before **Offline**.
Invitees do not count as members. A join preview, management rights or
privileged mode do not give this access. Only the sender and the recipient
can read the invitation. Only the sender can see its history choice.
The room history shows who
invited whom only to a reader who can read that part of the history
(FDR-051).

A direct message (DM) is a room without a room group. Membership is the privacy boundary: only a participant can find or use a DM. An owner does not bypass this rule.

For permissions, all DMs share one scope named Direct messages. A DM check uses Direct messages first, then Server. All `message.*` permissions apply there, and no `room.*` permission does (ADR-095).

To read messages, membership is necessary but not sufficient. The user also needs `message.read` (ADR-080). This permission gates timelines, search, attachments, message notifications, typing indicators, and live delivery of message events. A new server gives it to `everyone` at server scope.

Reading and writing stay separate. `message.read` does not permit a user to post, and `message.post` does not permit a user to read.

## A check that a concurrent change cannot corrupt

The API handler only identifies the caller. The core service of the domain owns the authorization, the validation, and the write (ADR-115). Thus each transport gets the same decision.

A permission decision reads data from more than one place: roles, room groups, and user accounts. One of them can change while the server decides. Chatto solves this without a lock (ADR-087). The command:

1. records the last log position of each authorization input: `evt.rbac.>`, `evt.group.>`, and `evt.user.>`;
2. waits until the projections have applied those positions;
3. makes the complete decision;
4. reads the positions again;
5. does steps 1 to 4 again if a position changed.

Then the command appends its fact with optimistic concurrency control. The append succeeds only if no other fact changed the target, for example the room, after the command read it. If the append fails, the command does its domain checks and its authorization again.

A change that arrives after step 4 is concurrent with the command and does not cancel it. A change that arrives during the decision always causes a new decision. The rule uses no lock in one process, so it also holds with more than one server process.

A new local role assignment has an extra condition. Its user, role and target must still exist when the write succeeds. The server checks the position of the whole log for this write. A room deletion removes all assignments for the room and its threads in the same step. Revocation only needs the position of the role and permission changes (FDR-001).

## Read the code

- [cli/internal/core/permission_resolver.go](repo:cli/internal/core/permission_resolver.go): the resolution order for one user and one permission.
- [cli/internal/core/permissions.go](repo:cli/internal/core/permissions.go): the permission definitions.
- [cli/internal/core/authorization_consistency.go](repo:cli/internal/core/authorization_consistency.go): the stable read of the authorization inputs.
- [cli/internal/core/privileged_mode.go](repo:cli/internal/core/privileged_mode.go): privileged mode for a session.
- [cli/internal/core/rbac_seed.go](repo:cli/internal/core/rbac_seed.go): the roles and decisions of a new server.
