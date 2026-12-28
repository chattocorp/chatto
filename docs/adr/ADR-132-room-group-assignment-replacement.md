# ADR-132: Apply Room-Group Assignments as Replacements

**Status:** Accepted
**Date:** 2026-12-10

## Context

ADR-031 requires each channel room to be in exactly one room group. A move
writes a paired `RoomRemovedFromGroupEvent` and `RoomAddedToGroupEvent`
(ADR-034 Approach A, ADR-086).

The room-group projection applied the addition without a removal from an
earlier group. Thus, an addition without its paired removal could put a room
in two groups. Reads then selected one of the groups at random. A reorder fact
could also put a room back into a group that it had left.

Issue [#2830](https://github.com/chattocorp/chatto/issues/2830) requested a
deterministic rule.

## Decision

Readers apply group assignments as replacements:

- `RoomAddedToGroupEvent(room, B)` assigns the room to group B. It replaces
  an earlier assignment. The room leaves the earlier group.
- `RoomRemovedFromGroupEvent(room, A)` removes the room from group A. It
  clears the assignment only while A is the assigned group. A stale removal
  cannot undo a later move.
- `RoomsInGroupReorderedEvent` and `SidebarGroupEntriesReorderedEvent`
  change order only. They cannot assign a room or restore a room that a later
  assignment moved. They also cannot remove an assigned room. A reader keeps
  each assigned room that a stale reorder omits, after the rooms that the
  reorder lists.

The event types, field numbers, and subjects do not change. Writers continue
to append the paired removal and addition, so older readers also see a valid
move. The ADR-031 rule that each channel room has a group does not change.

## Consequences

- Each room has at most one group in the read model, for any order of
  historical events.
- The room-group layout and notification-decision snapshot contracts change
  their semantic tokens. Existing snapshots are ignored, and those projections
  replay EVT once. Restore rejects a snapshot that assigns a room to two
  groups.
- During a rolling upgrade or a rollback, older replicas keep their own
  reading. For a room whose history has an addition without the matching
  removal, an older replica can still select the earlier group. If the two
  groups have different permissions, access to that room can depend on the
  replica that serves the request until all replicas run this version.
  Keep the mixed-version period short.
- Writers can stop the paired removal when no supported version needs it
  ([#4023](https://github.com/chattocorp/chatto/issues/4023)).
