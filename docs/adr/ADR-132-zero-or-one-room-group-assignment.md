# ADR-132: Zero-or-One Room-Group Assignment

**Status:** Accepted
**Date:** 2026-12-10

## Context

ADR-031 requires each channel room to be in exactly one room group. The room
group is both a sidebar section that operators manage and the shared
permission container between room scope and server scope.

Rooms 2.0 ([#2124](https://github.com/chattocorp/chatto/issues/2124)) adds
rooms that are not part of the operator-managed sidebar, such as user-created
group conversations. These rooms need a valid state without a group. Issue
[#2830](https://github.com/chattocorp/chatto/issues/2830) is the foundation.

The previous model had three problems for this:

- A move wrote a paired `RoomRemovedFromGroupEvent` and
  `RoomAddedToGroupEvent`. The group projection added membership without
  removing an earlier assignment. Thus, an addition without its removal could
  put a room in two groups.
- The public `CreateRoom` API required a group.
- On every boot, `ensureChannelRoomsAreInAGroup` wrote events that moved each
  room without a group into the first group. It could not tell an intentional
  state from an incomplete one.

## Decision

A channel room has **zero or one** room-group assignment. DMs stay outside the
group system (ADR-031, ADR-095).

- `RoomAddedToGroupEvent(room, B)` assigns the room to group B. It replaces
  an earlier assignment. Readers remove the room from the earlier group.
- `RoomRemovedFromGroupEvent(room, A)` removes the room from group A. It
  clears the assignment only while A is the assigned group. A stale removal
  cannot undo a later move.
- Reorder events (`RoomsInGroupReorderedEvent`,
  `SidebarGroupEntriesReorderedEvent`) change order only. They cannot assign a
  room or restore a room that a later assignment moved.
- Without a group, permission resolution goes from room scope to server scope.
  Notification policy goes from room to server to product defaults.
- Group authority for "no group" is server scope. To create a room without a
  group, the caller needs `room.create` at server scope. To remove a room from
  its group, the caller needs `room.manage` in the source group and at server
  scope. This is the two-group rule of FDR-017 with server scope in place of
  the missing group.
- Boot never assigns rooms. The boot hook creates the seed "Lobby" group only
  on a server that has no room group and no channel room. Every server that
  can upgrade ran the old repair hook at each boot, so no one-time migration
  is necessary.

The event types, field numbers, and subjects do not change. Writers continue
to append the paired removal and addition for a move, so older readers also see
a valid move.

## Consequences

- Rooms without a group are valid. The read model reports an empty `group_id`
  for them.
- The room-group layout and notification-decision snapshot contracts change
  their semantic tokens because replay semantics changed. Existing snapshots
  are ignored, and those projections replay EVT once.
- **Mixed versions and rollback:** an older replica that boots runs the old
  repair hook. It moves every room without a group into the first group. Such
  a room then gets the permissions of that group, and members who can list
  the group can see it unless the room is private. A room that was removed
  from a group stays removed for older readers, because they also apply the
  removal event. To return a room to the state without a group after a
  rollback, remove it from its group again.
- Internal callers, the operator API, and imports keep "empty group ID selects
  the first group". Only the public `CreateRoom` API and the explicit
  `WithoutRoomGroup` option create rooms without a group.
