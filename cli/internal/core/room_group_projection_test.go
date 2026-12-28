package core

import (
	"slices"
	"testing"

	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/proto"

	evtv1 "github.com/chattocorp/chatto/cli/internal/pb/chatto/core/evt/v1"
	projectionv1 "github.com/chattocorp/chatto/cli/internal/pb/chatto/core/projection/v1"
)

func groupCreatedEvent(groupID, name, description string) *evtv1.Event {
	return &evtv1.Event{
		Event: &evtv1.Event_RoomGroupCreated{
			RoomGroupCreated: &evtv1.RoomGroupCreatedEvent{
				GroupId:     groupID,
				Name:        name,
				Description: description,
			},
		},
	}
}

func groupUpdatedEvent(groupID, name, description string) *evtv1.Event {
	return &evtv1.Event{
		Event: &evtv1.Event_RoomGroupUpdated{
			RoomGroupUpdated: &evtv1.RoomGroupUpdatedEvent{
				GroupId:     groupID,
				Name:        name,
				Description: description,
			},
		},
	}
}

func groupDeletedEvent(groupID string) *evtv1.Event {
	return &evtv1.Event{
		Event: &evtv1.Event_RoomGroupDeleted{
			RoomGroupDeleted: &evtv1.RoomGroupDeletedEvent{GroupId: groupID},
		},
	}
}

func roomAddedToGroupEvent(groupID, roomID string) *evtv1.Event {
	return &evtv1.Event{
		Event: &evtv1.Event_RoomAddedToGroup{
			RoomAddedToGroup: &evtv1.RoomAddedToGroupEvent{
				GroupId: groupID,
				RoomId:  roomID,
			},
		},
	}
}

func roomRemovedFromGroupEvent(groupID, roomID string) *evtv1.Event {
	return &evtv1.Event{
		Event: &evtv1.Event_RoomRemovedFromGroup{
			RoomRemovedFromGroup: &evtv1.RoomRemovedFromGroupEvent{
				GroupId: groupID,
				RoomId:  roomID,
			},
		},
	}
}

func roomsReorderedEvent(groupID string, roomIDs []string) *evtv1.Event {
	return &evtv1.Event{
		Event: &evtv1.Event_RoomsInGroupReordered{
			RoomsInGroupReordered: &evtv1.RoomsInGroupReorderedEvent{
				GroupId: groupID,
				RoomIds: roomIDs,
			},
		},
	}
}

func TestRoomGroupProjection_FreshState(t *testing.T) {
	p := NewRoomGroupProjection()
	require.False(t, p.Exists("G1"))
	require.Equal(t, 0, p.Count())
	require.Empty(t, p.All())
	require.Equal(t, "", p.GroupForRoom("R1"))
}

func TestRoomGroupProjection_CreateUpdateDelete(t *testing.T) {
	p := NewRoomGroupProjection()

	require.NoError(t, p.Apply(groupCreatedEvent("G1", "Lobby", "default group"), 1))

	got, ok := p.Get("G1")
	require.True(t, ok)
	require.Equal(t, "Lobby", got.Name)
	require.Equal(t, "default group", got.Description)
	require.Empty(t, got.RoomIds)

	require.NoError(t, p.Apply(groupUpdatedEvent("G1", "Main", "renamed"), 2))
	got, _ = p.Get("G1")
	require.Equal(t, "Main", got.Name)
	require.Equal(t, "renamed", got.Description)

	require.NoError(t, p.Apply(groupDeletedEvent("G1"), 3))
	_, ok = p.Get("G1")
	require.False(t, ok)
	require.Equal(t, 0, p.Count())
}

func TestRoomGroupProjection_RoomMembership(t *testing.T) {
	p := NewRoomGroupProjection()
	require.NoError(t, p.Apply(groupCreatedEvent("G1", "Lobby", ""), 1))

	// Add three rooms in order.
	require.NoError(t, p.Apply(roomAddedToGroupEvent("G1", "R1"), 2))
	require.NoError(t, p.Apply(roomAddedToGroupEvent("G1", "R2"), 3))
	require.NoError(t, p.Apply(roomAddedToGroupEvent("G1", "R3"), 4))

	got, _ := p.Get("G1")
	require.Equal(t, []string{"R1", "R2", "R3"}, got.RoomIds)

	// Remove R2 — order of remaining preserved.
	require.NoError(t, p.Apply(roomRemovedFromGroupEvent("G1", "R2"), 5))
	got, _ = p.Get("G1")
	require.Equal(t, []string{"R1", "R3"}, got.RoomIds)

	// GroupForRoom reflects current membership.
	require.Equal(t, "G1", p.GroupForRoom("R1"))
	require.Equal(t, "", p.GroupForRoom("R2"))
	require.Equal(t, "G1", p.GroupForRoom("R3"))

	// Reorder replaces the ordering wholesale.
	require.NoError(t, p.Apply(roomsReorderedEvent("G1", []string{"R3", "R1"}), 6))
	got, _ = p.Get("G1")
	require.Equal(t, []string{"R3", "R1"}, got.RoomIds)
}

func TestRoomGroupProjection_Idempotency(t *testing.T) {
	p := NewRoomGroupProjection()
	require.NoError(t, p.Apply(groupCreatedEvent("G1", "Lobby", ""), 1))

	// Double-add: second is a no-op.
	require.NoError(t, p.Apply(roomAddedToGroupEvent("G1", "R1"), 2))
	require.NoError(t, p.Apply(roomAddedToGroupEvent("G1", "R1"), 3))
	got, _ := p.Get("G1")
	require.Equal(t, []string{"R1"}, got.RoomIds)

	// Remove non-member: no-op.
	require.NoError(t, p.Apply(roomRemovedFromGroupEvent("G1", "Runknown"), 4))
	got, _ = p.Get("G1")
	require.Equal(t, []string{"R1"}, got.RoomIds)

	// Events against an unknown group: no-op (no panic).
	require.NoError(t, p.Apply(roomAddedToGroupEvent("Gunknown", "Rwhatever"), 5))
	require.NoError(t, p.Apply(roomRemovedFromGroupEvent("Gunknown", "Rwhatever"), 6))
	require.NoError(t, p.Apply(groupUpdatedEvent("Gunknown", "x", "y"), 7))
	require.NoError(t, p.Apply(groupDeletedEvent("Gunknown"), 8))
	require.False(t, p.Exists("Gunknown"))
}

func TestRoomGroupProjection_CrossGroupMove(t *testing.T) {
	// The move-room operation is two events: removed-from-source +
	// added-to-target. Projection should reflect that R1 is no longer
	// in G1 and is now in G2.
	p := NewRoomGroupProjection()
	require.NoError(t, p.Apply(groupCreatedEvent("G1", "Source", ""), 1))
	require.NoError(t, p.Apply(groupCreatedEvent("G2", "Target", ""), 2))
	require.NoError(t, p.Apply(roomAddedToGroupEvent("G1", "R1"), 3))

	require.Equal(t, "G1", p.GroupForRoom("R1"))

	// Move R1 from G1 to G2.
	require.NoError(t, p.Apply(roomRemovedFromGroupEvent("G1", "R1"), 4))
	require.NoError(t, p.Apply(roomAddedToGroupEvent("G2", "R1"), 5))

	require.Equal(t, "G2", p.GroupForRoom("R1"))

	g1, _ := p.Get("G1")
	require.Empty(t, g1.RoomIds)

	g2, _ := p.Get("G2")
	require.Equal(t, []string{"R1"}, g2.RoomIds)
}

func TestRoomGroupProjection_GetReturnsClone(t *testing.T) {
	p := NewRoomGroupProjection()
	require.NoError(t, p.Apply(groupCreatedEvent("G1", "Lobby", ""), 1))
	require.NoError(t, p.Apply(roomAddedToGroupEvent("G1", "R1"), 2))

	got, _ := p.Get("G1")
	got.Name = "mutated"
	got.RoomIds[0] = "Rmutated"
	got.RoomIds = append(got.RoomIds, "Rextra")

	got2, _ := p.Get("G1")
	require.Equal(t, "Lobby", got2.Name)
	require.Equal(t, []string{"R1"}, got2.RoomIds)
}

func TestRoomGroupProjection_UnrelatedEventsIgnored(t *testing.T) {
	p := NewRoomGroupProjection()

	// A non-group event under no particular filter — projection
	// shouldn't react, and shouldn't panic.
	other := &evtv1.Event{
		Event: &evtv1.Event_RoomCreated{
			RoomCreated: &evtv1.RoomCreatedEvent{RoomId: "R1", Name: "general"},
		},
	}
	require.NoError(t, p.Apply(other, 1))
	require.Equal(t, 0, p.Count())
}

func TestRoomGroupProjection_MoveSnapshotTracksIgnoredGroupSeq(t *testing.T) {
	p := NewRoomGroupProjection()
	require.NoError(t, p.Apply(groupCreatedEvent("G1", "Target", ""), 10))

	ignoredGroupEvent := &evtv1.Event{}
	require.NoError(t, p.Apply(ignoredGroupEvent, 11))

	snapshot := p.MoveSnapshot("R1", "G1")
	require.True(t, snapshot.TargetExists)
	require.Equal(t, uint64(11), snapshot.Seq)
}

func TestRoomGroupProjection_MoveSnapshotTracksGroupSeq(t *testing.T) {
	p := NewRoomGroupProjection()
	require.NoError(t, p.Apply(groupCreatedEvent("G1", "Source", ""), 10))
	require.NoError(t, p.Apply(groupCreatedEvent("G2", "Target", ""), 11))
	require.NoError(t, p.Apply(roomAddedToGroupEvent("G1", "R1"), 12))

	snapshot := p.MoveSnapshot("R1", "G2")
	require.True(t, snapshot.TargetExists)
	require.Equal(t, "G1", snapshot.SourceGroupID)
	require.Equal(t, uint64(12), snapshot.Seq)

	require.NoError(t, p.Apply(roomRemovedFromGroupEvent("G1", "R1"), 13))
	require.NoError(t, p.Apply(roomAddedToGroupEvent("G2", "R1"), 14))

	snapshot = p.MoveSnapshot("R1", "G2")
	require.True(t, snapshot.TargetExists)
	require.Equal(t, "G2", snapshot.SourceGroupID)
	require.Equal(t, uint64(14), snapshot.Seq)

	snapshot = p.MoveSnapshot("R1", "Gmissing")
	require.False(t, snapshot.TargetExists)
	require.Equal(t, "G2", snapshot.SourceGroupID)
	require.Equal(t, uint64(14), snapshot.Seq)
}

func sidebarEntriesReorderedTestEvent(groupID string, entries ...*evtv1.SidebarGroupEntry) *evtv1.Event {
	return &evtv1.Event{
		Event: &evtv1.Event_SidebarGroupEntriesReordered{
			SidebarGroupEntriesReordered: &evtv1.SidebarGroupEntriesReorderedEvent{GroupId: groupID, Entries: entries},
		},
	}
}

func roomEntry(roomID string) *evtv1.SidebarGroupEntry {
	return &evtv1.SidebarGroupEntry{Kind: evtv1.SidebarGroupEntry_ROOM, Id: roomID}
}

// requireSingleAssignment checks that roomID occurs in exactly the group
// wantGroupID, or in no group when wantGroupID is empty.
func requireSingleAssignment(t *testing.T, p *RoomGroupProjection, roomID, wantGroupID string) {
	t.Helper()
	require.Equal(t, wantGroupID, p.GroupForRoom(roomID))
	for _, group := range p.All() {
		inGroup := slices.Contains(group.GetRoomIds(), roomID)
		inEntries := slices.ContainsFunc(group.GetEntries(), func(entry *evtv1.SidebarGroupEntry) bool {
			return entry.GetKind() == evtv1.SidebarGroupEntry_ROOM && entry.GetId() == roomID
		})
		want := group.GetId() == wantGroupID
		require.Equal(t, want, inGroup, "room IDs of group %s", group.GetId())
		require.Equal(t, want, inEntries, "entries of group %s", group.GetId())
	}
}

func TestRoomGroupProjection_ZeroOrOneAssignment(t *testing.T) {
	tests := []struct {
		name      string
		events    []*evtv1.Event
		wantGroup string
	}{
		{
			name: "historical add-then-remove move",
			events: []*evtv1.Event{
				roomAddedToGroupEvent("G1", "R1"),
				roomAddedToGroupEvent("G2", "R1"),
				roomRemovedFromGroupEvent("G1", "R1"),
			},
			wantGroup: "G2",
		},
		{
			name: "historical remove-then-add move",
			events: []*evtv1.Event{
				roomAddedToGroupEvent("G1", "R1"),
				roomRemovedFromGroupEvent("G1", "R1"),
				roomAddedToGroupEvent("G2", "R1"),
			},
			wantGroup: "G2",
		},
		{
			name: "add-only move replaces the earlier group",
			events: []*evtv1.Event{
				roomAddedToGroupEvent("G1", "R1"),
				roomAddedToGroupEvent("G2", "R1"),
			},
			wantGroup: "G2",
		},
		{
			name: "stale removal cannot clear a newer assignment",
			events: []*evtv1.Event{
				roomAddedToGroupEvent("G1", "R1"),
				roomAddedToGroupEvent("G2", "R1"),
				roomRemovedFromGroupEvent("G1", "R1"),
				roomRemovedFromGroupEvent("G1", "R1"),
			},
			wantGroup: "G2",
		},
		{
			name: "removal from the assigned group leaves the room without a group",
			events: []*evtv1.Event{
				roomAddedToGroupEvent("G1", "R1"),
				roomRemovedFromGroupEvent("G1", "R1"),
			},
		},
		{
			name: "room reorder cannot restore a replaced room",
			events: []*evtv1.Event{
				roomAddedToGroupEvent("G1", "R1"),
				roomAddedToGroupEvent("G2", "R1"),
				roomsReorderedEvent("G1", []string{"R1"}),
			},
			wantGroup: "G2",
		},
		{
			name: "sidebar reorder cannot restore a replaced room",
			events: []*evtv1.Event{
				roomAddedToGroupEvent("G1", "R1"),
				roomAddedToGroupEvent("G2", "R1"),
				sidebarEntriesReorderedTestEvent("G1", roomEntry("R1")),
			},
			wantGroup: "G2",
		},
		{
			name: "reorder cannot assign a room without a group",
			events: []*evtv1.Event{
				roomsReorderedEvent("G1", []string{"R1"}),
				sidebarEntriesReorderedTestEvent("G2", roomEntry("R1")),
			},
		},
		{
			name: "group deletion clears its assignments",
			events: []*evtv1.Event{
				roomAddedToGroupEvent("G1", "R1"),
				groupDeletedEvent("G1"),
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			p := NewRoomGroupProjection()
			require.NoError(t, p.Apply(groupCreatedEvent("G1", "One", ""), 1))
			require.NoError(t, p.Apply(groupCreatedEvent("G2", "Two", ""), 2))
			for i, event := range tt.events {
				require.NoError(t, p.Apply(event, uint64(i+3)))
			}
			requireSingleAssignment(t, p, "R1", tt.wantGroup)
		})
	}
}

func TestRoomGroupProjection_ReorderKeepsAssignedRooms(t *testing.T) {
	p := NewRoomGroupProjection()
	require.NoError(t, p.Apply(groupCreatedEvent("G1", "One", ""), 1))
	require.NoError(t, p.Apply(groupCreatedEvent("G2", "Two", ""), 2))
	require.NoError(t, p.Apply(roomAddedToGroupEvent("G1", "R1"), 3))
	require.NoError(t, p.Apply(roomAddedToGroupEvent("G1", "R2"), 4))
	require.NoError(t, p.Apply(roomAddedToGroupEvent("G2", "R2"), 5))

	require.NoError(t, p.Apply(roomsReorderedEvent("G1", []string{"R2", "R1"}), 6))
	got, ok := p.Get("G1")
	require.True(t, ok)
	require.Equal(t, []string{"R1"}, got.GetRoomIds())
	requireSingleAssignment(t, p, "R2", "G2")
}

// A reorder fact that omits an assigned room cannot remove it. Replay and
// snapshot restore then agree on the room's group.
func TestRoomGroupProjection_ReorderKeepsOmittedAssignedRooms(t *testing.T) {
	for _, tt := range []struct {
		name    string
		reorder *evtv1.Event
	}{
		{name: "room reorder", reorder: roomsReorderedEvent("G1", []string{"R2"})},
		{name: "sidebar reorder", reorder: sidebarEntriesReorderedTestEvent("G1", roomEntry("R2"))},
	} {
		t.Run(tt.name, func(t *testing.T) {
			original := NewRoomGroupLayoutProjection()
			for i, event := range []*evtv1.Event{
				groupCreatedEvent("G1", "One", ""),
				roomAddedToGroupEvent("G1", "R1"),
				roomAddedToGroupEvent("G1", "R2"),
				roomAddedToGroupEvent("G1", "R3"),
				tt.reorder,
			} {
				require.NoError(t, original.Apply(event, uint64(i+1)))
			}
			got, ok := original.Groups.Get("G1")
			require.True(t, ok)
			require.Equal(t, []string{"R2", "R1", "R3"}, got.GetRoomIds())
			require.Equal(t, []*evtv1.SidebarGroupEntry{roomEntry("R2"), roomEntry("R1"), roomEntry("R3")}, got.GetEntries())
			requireSingleAssignment(t, original.Groups, "R1", "G1")

			payload, err := original.Snapshot()
			require.NoError(t, err)
			restored := NewRoomGroupLayoutProjection()
			require.NoError(t, restored.Restore(payload))
			restoredGroup, ok := restored.Groups.Get("G1")
			require.True(t, ok)
			require.Equal(t, got.GetRoomIds(), restoredGroup.GetRoomIds())
			requireSingleAssignment(t, restored.Groups, "R1", "G1")
		})
	}
}

func TestRoomGroupLayoutSnapshotRestoresAssignments(t *testing.T) {
	original := NewRoomGroupLayoutProjection()
	events := []*evtv1.Event{
		groupCreatedEvent("G1", "One", ""),
		groupCreatedEvent("G2", "Two", ""),
		roomAddedToGroupEvent("G1", "R1"),
		roomAddedToGroupEvent("G1", "R2"),
		roomAddedToGroupEvent("G2", "R2"),
		roomRemovedFromGroupEvent("G1", "R1"),
	}
	for i, event := range events {
		require.NoError(t, original.Apply(event, uint64(i+1)))
	}
	payload, err := original.Snapshot()
	require.NoError(t, err)

	restored := NewRoomGroupLayoutProjection()
	require.NoError(t, restored.Restore(payload))
	// A later stale removal and reorder behave the same after restore as
	// after replay.
	tail := []*evtv1.Event{
		roomRemovedFromGroupEvent("G1", "R2"),
		roomsReorderedEvent("G1", []string{"R2"}),
	}
	for i, event := range tail {
		require.NoError(t, original.Apply(event, uint64(len(events)+i+1)))
		require.NoError(t, restored.Apply(event, uint64(len(events)+i+1)))
	}
	for _, roomID := range []string{"R1", "R2"} {
		require.Equal(t, original.Groups.GroupForRoom(roomID), restored.Groups.GroupForRoom(roomID))
	}
	requireSingleAssignment(t, restored.Groups, "R1", "")
	requireSingleAssignment(t, restored.Groups, "R2", "G2")
	replayed, err := original.Snapshot()
	require.NoError(t, err)
	fromRestore, err := restored.Snapshot()
	require.NoError(t, err)
	require.Equal(t, replayed, fromRestore)
}

func TestRoomGroupLayoutSnapshotRejectsDoubleAssignment(t *testing.T) {
	snapshot := &projectionv1.RoomGroupLayoutProjectionSnapshot{
		Groups: []*projectionv1.RoomGroupStateSnapshot{
			{Group: &projectionv1.RoomGroupSnapshot{Id: "G1", RoomIds: []string{"R1"}}},
			{Group: &projectionv1.RoomGroupSnapshot{Id: "G2", RoomIds: []string{"R1"}}},
		},
	}
	payload, err := proto.Marshal(snapshot)
	require.NoError(t, err)
	require.ErrorContains(t, NewRoomGroupLayoutProjection().Restore(payload), "assigns room")
}
