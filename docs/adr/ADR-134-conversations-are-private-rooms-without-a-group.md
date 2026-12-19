# ADR-134: Conversations Are Private Rooms Without a Room Group

**Status:** Accepted
**Date:** 2026-12-16

Amends [ADR-031](ADR-031-room-group-centric-acl.md).

## Context

Rooms 2.0 ([#2124](https://github.com/chattocorp/chatto/issues/2124)) lets
members create group conversations. The first design put them in a seed room
group "Conversations" with a group-scope `room.create` allow for `everyone`.

Two different things use the same private room:

- A **private team room** is for a team or an area. It can have a name. An
  operator puts it in a room group with the permissions of that group.
- A **group conversation** is for a few people, like a DM with more
  participants. It has no name. Its members see the names of the other
  participants. It does not need room-group permissions.

The seed-group design has these problems:

- Only fresh servers get the group. An upgraded server needs an upgrade step
  that ADR-113 does not permit for a new capability.
- `room.create` in the group also lets members create public rooms there.
- The sidebar shows conversations as a room group, not near the DMs.
- The creation flow must select a group, although a conversation does not
  need one.

The permission resolver already accepts a channel room without a group. It
then uses room and server decisions only.

## Decision

1. **A room without a room group is a conversation.** A conversation is a
   private channel room. A public channel room always belongs to exactly one
   room group. ADR-031's rule "every channel room belongs to exactly one
   group" applies only to public rooms and to private rooms that an operator
   puts in a group.
2. **Create.** `CreateRoom` accepts an empty `group_id` only with
   `private = true`. A human who can start a DM can create a conversation:
   the check is `CanStartDM` (`message.post` at DM scope). Bots cannot create
   conversations. A room in a group still requires `room.create`
   in that group.
3. **Permissions.** A conversation resolves room-scope permissions from room
   and server decisions. Room-group decisions do not apply. A conversation has no
   invitations, discovery or self-service join. Use `RoomService.AddMember`
   to add people immediately. `CreateRoomInvitation` rejects the request
   so a caller cannot add someone when it expects a choice to accept.
   A pending invitation has no effect while the room is a conversation.
   If a manager moves the room into a group before expiry, the invitation
   can become active again. Historical invitation rows stay in the timeline.
4. **Move.** A manager can move a conversation into a room group. It then
   becomes a private room in that group. The manager needs `room.manage` in
   the room and in the target group. A room in a group cannot move out of its
   group. Thus no public room can be without a group.
5. **Startup.** The boot repair `ensureChannelRoomsAreInAGroup` moves only
   public rooms without a group into the first group. It does not change
   conversations.
6. **No seed group.** Fresh servers get only the "Lobby" group. The unreleased
   "Conversations" seed group and its grant are removed. No upgrade step is
   necessary.
7. **Sidebar.** Clients show the conversations of a member together with the
   DMs, not in a room-group section.
8. **Members have equal rights.** The creator is the first member and has no
   special rights. In an active conversation, each active human member
   can add another active human unless a decision denies `room.invite` or
   the target has a room suspension. Check without privileged mode. The
   target does not need `room.join`. A participant add writes one join fact
   with the new member as actor and the participant in `added_by_user_id`.
   Use participant attribution if the actor also qualifies as a manager.
   Independent manager adds keep their audit record and anonymous join.
   A restricted add uses the last EVT position in the room before
   the add. The room guard protects that position (FDR-019).
   Each human member of an active conversation can use
   `RemoveMember` to remove any other member, including the creator. This
   ends membership only. Membership activity shows who removed whom.
   A member can add a person again after they leave or are removed.
   A future version can let people block further adds. Suspension
   still requires `room.remove-member`. These rules need no stored grants.
   They stop when the conversation moves into a room group.
9. **Notifications.** Root messages in a conversation are direct messages for
   notification policy, as in a DM. The **Direct messages** setting controls
   them, with the default Push notification. The **Room messages** setting does
   not apply. A conversation that a manager moves into a room group then uses
   the Room messages setting. See FDR-012.
10. **Title.** A conversation has an empty name. Clients use the member names
    as the title (FDR-019). Even managers cannot set a name until they move
    the conversation into a room group.
11. **Last member.** When the last membership ends, the server archives
    the conversation and keeps its history. It writes the leave and archive
    events in one batch. The room and group checks prevent a concurrent
    join or move from archiving a conversation that still has members or
    a room that now belongs to a group.

## Consequences

### Easier

- Upgraded and fresh servers get the same behavior without a migration or an
  upgrade grant.
- Members can create conversations without `room.create`. Thus they cannot
  create public rooms by accident.
- The room kind shows the purpose: in a group means room, without a group
  means conversation.
- The operator setting for conversations is the DM setting, which operators
  already know.

### More difficult

- **Mixed versions.** An older replica or a rollback runs the old boot repair.
  It moves each conversation into the first group. The room stays private, so
  no content becomes visible. But the conversation then shows as a private
  room in that group, and a manager must move it again manually.
- **API.** `group_id` on `Room` is empty for DMs and for conversations.
  Clients must use the room kind, not an empty `group_id`, to identify a DM. Clients must check that the server supports
  conversations before they send an empty `group_id` (FDR-031). Older servers
  reject it.
- **Administration.** The room layout editor shows only groups. The
  administration needs a separate way to find conversations, for example for
  moderation. Room management by ID continues to work.
- **No creation limit.** Every member who can start DMs can create
  conversations. A DM exists once for each set of people, but conversations
  have no such limit. A rate limit for creation is still open.
- **No group-wide policy.** Operators cannot set group permissions for
  conversations. They can only use server decisions and per-room decisions.

## Supersedes

- Epic #2124 Decision 3 ("rooms without a group are not part of Rooms 2.0")
  and Decision 5 (seed group "Conversations").
- The "Conversations" seed group in ADR-031's creation-time defaults.
