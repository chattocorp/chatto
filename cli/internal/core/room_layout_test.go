package core

import (
	"testing"
)

func TestChattoCore_ListRoomGroupsOrdered_AfterSeed(t *testing.T) {
	core, _ := setupTestCore(t)
	ctx := testContext(t)

	// A fresh server boots with the seed "Lobby" group and the
	// "Conversations" group after it (ensureChannelRoomsAreInAGroup).
	groups, err := core.ListRoomGroupsOrdered(ctx, KindChannel)
	if err != nil {
		t.Fatalf("ListRoomGroupsOrdered failed: %v", err)
	}
	if len(groups) != 2 {
		t.Fatalf("Expected exactly the two seed groups, got %d", len(groups))
	}
	if groups[0].Name != SeedDefaultRoomGroupName {
		t.Errorf("first seed group = %q, want %q", groups[0].Name, SeedDefaultRoomGroupName)
	}
	if groups[1].Name != SeedConversationsRoomGroupName {
		t.Errorf("second seed group = %q, want %q", groups[1].Name, SeedConversationsRoomGroupName)
	}
}

func TestChattoCore_DeleteRoom_RemovesFromGroup(t *testing.T) {
	core, _ := setupTestCore(t)
	ctx := testContext(t)

	// Three rooms in the seed group via CreateRoom's default-group lookup.
	_ = mustCreateRoom(t, ctx, core, "test-user", KindChannel, "", "Keep", "")
	room2 := mustCreateRoom(t, ctx, core, "test-user", KindChannel, "", "Delete", "")
	_ = mustCreateRoom(t, ctx, core, "test-user", KindChannel, "", "AlsoKeep", "")

	if err := core.roomCommands.DeleteRoom(ctx, "test-user", KindChannel, room2.Id); err != nil {
		t.Fatalf("DeleteRoom failed: %v", err)
	}

	groups, err := core.ListRoomGroupsOrdered(ctx, KindChannel)
	if err != nil {
		t.Fatalf("ListRoomGroupsOrdered after delete failed: %v", err)
	}
	if len(groups) == 0 {
		t.Fatal("Expected a group to still exist")
	}
	for _, g := range groups {
		for _, id := range g.RoomIds {
			if id == room2.Id {
				t.Errorf("Deleted room should not be in group %q", g.Id)
			}
		}
	}
}

func TestChattoCore_DeleteRoom_NoLayout(t *testing.T) {
	core, _ := setupTestCore(t)
	ctx := testContext(t)

	room := mustCreateRoom(t, ctx, core, "test-user", KindChannel, "", "Delete", "")

	// Delete room — should not error even though we just rely on the
	// seed group.
	if err := core.roomCommands.DeleteRoom(ctx, "test-user", KindChannel, room.Id); err != nil {
		t.Fatalf("DeleteRoom should not error: %v", err)
	}
}
