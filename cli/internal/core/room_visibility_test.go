package core

import "testing"

// TestCanSeeRoom_VisibilityFollowsListPermission locks in the contract:
// a user sees a room iff they're a member OR `room.list` resolves to
// allow at the room. `room.list` is distinct from `room.join`; a
// restricted room can be discoverable in the directory without being
// directly joinable.
func TestCanSeeRoom_VisibilityFollowsListPermission(t *testing.T) {
	core, _ := setupTestCore(t)
	ctx := testContext(t)

	owner := mustCreateUser(t, ctx, core, SystemActorID, "vis-owner", "Owner", "password123")
	if err := core.AssignServerRole(ctx, SystemActorID, owner.Id, RoleOwner); err != nil {
		t.Fatalf("AssignServerRole: %v", err)
	}
	room, err := core.CreateRoom(ctx, owner.Id, KindChannel, "", "vis-room", "")
	if err != nil {
		t.Fatalf("CreateRoom: %v", err)
	}

	t.Run("default everyone-grant: non-member sees the room", func(t *testing.T) {
		stranger := mustCreateUser(t, ctx, core, SystemActorID, "vis-stranger-default", "Stranger", "password123")
		got, err := core.CanSeeRoom(ctx, stranger.Id, KindChannel, room.Id)
		if err != nil {
			t.Fatalf("CanSeeRoom: %v", err)
		}
		if !got {
			t.Error("expected non-member with default room.list grant to see the room")
		}
	})

	t.Run("room-scope deny of room.list on everyone: non-member loses visibility", func(t *testing.T) {
		if err := core.DenyRoomPermission(ctx, SystemActorID, room.Id, RoleEveryone, PermRoomList); err != nil {
			t.Fatalf("DenyRoomPermission: %v", err)
		}
		defer func() {
			_ = core.GrantRoomPermission(ctx, SystemActorID, room.Id, RoleEveryone, PermRoomList)
		}()

		stranger := mustCreateUser(t, ctx, core, SystemActorID, "vis-stranger-denied", "Stranger", "password123")
		got, err := core.CanSeeRoom(ctx, stranger.Id, KindChannel, room.Id)
		if err != nil {
			t.Fatalf("CanSeeRoom: %v", err)
		}
		if got {
			t.Error("expected non-member to lose visibility after room.list deny")
		}
	})

	t.Run("denying room.join does NOT affect visibility — separate gate", func(t *testing.T) {
		if err := core.DenyRoomPermission(ctx, SystemActorID, room.Id, RoleEveryone, PermRoomJoin); err != nil {
			t.Fatalf("DenyRoomPermission: %v", err)
		}
		defer func() {
			_ = core.GrantRoomPermission(ctx, SystemActorID, room.Id, RoleEveryone, PermRoomJoin)
		}()

		stranger := mustCreateUser(t, ctx, core, SystemActorID, "vis-stranger-no-join", "Stranger", "password123")
		got, err := core.CanSeeRoom(ctx, stranger.Id, KindChannel, room.Id)
		if err != nil {
			t.Fatalf("CanSeeRoom: %v", err)
		}
		if !got {
			t.Error("expected non-member to still see the room when only room.join is denied (room.list still grants)")
		}
	})

	t.Run("existing member keeps visibility even when room.list is denied for everyone", func(t *testing.T) {
		member := mustCreateUser(t, ctx, core, SystemActorID, "vis-member", "Member", "password123")
		if _, err := core.JoinRoom(ctx, member.Id, KindChannel, member.Id, room.Id); err != nil {
			t.Fatalf("JoinRoom: %v", err)
		}
		if err := core.DenyRoomPermission(ctx, SystemActorID, room.Id, RoleEveryone, PermRoomList); err != nil {
			t.Fatalf("DenyRoomPermission: %v", err)
		}
		defer func() {
			_ = core.ClearRoomPermissionState(ctx, SystemActorID, room.Id, RoleEveryone, PermRoomList)
		}()

		got, err := core.CanSeeRoom(ctx, member.Id, KindChannel, room.Id)
		if err != nil {
			t.Fatalf("CanSeeRoom: %v", err)
		}
		if !got {
			t.Error("expected explicit member to retain visibility despite room.list deny")
		}
	})

	t.Run("DM kind: CanSeeRoom is always false (DMs use their own listing)", func(t *testing.T) {
		got, err := core.CanSeeRoom(ctx, owner.Id, KindDM, "R_dm_visibility_probe")
		if err != nil {
			t.Fatalf("CanSeeRoom(DM): %v", err)
		}
		if got {
			t.Error("expected CanSeeRoom to return false for DM rooms")
		}
	})
}

func TestCanSeeRoom_NamedRoleOverridesEveryoneBaseline(t *testing.T) {
	core, _ := setupTestCore(t)
	ctx := testContext(t)

	owner := mustCreateUser(t, ctx, core, SystemActorID, "private-owner", "Owner", "password123")
	if err := core.AssignServerRole(ctx, SystemActorID, owner.Id, RoleOwner); err != nil {
		t.Fatalf("AssignServerRole owner: %v", err)
	}
	allowed := mustCreateUser(t, ctx, core, SystemActorID, "private-allowed", "Allowed", "password123")
	stranger := mustCreateUser(t, ctx, core, SystemActorID, "private-stranger", "Stranger", "password123")
	admin := mustCreateUser(t, ctx, core, SystemActorID, "private-admin", "Admin", "password123")
	if err := core.AssignServerRole(ctx, SystemActorID, admin.Id, RoleAdmin); err != nil {
		t.Fatalf("AssignServerRole admin: %v", err)
	}
	if _, err := core.CreateServerRole(ctx, SystemActorID, "engineering", "Engineering", "Private engineering rooms"); err != nil {
		t.Fatalf("CreateServerRole: %v", err)
	}
	if err := core.AssignServerRole(ctx, SystemActorID, allowed.Id, "engineering"); err != nil {
		t.Fatalf("AssignServerRole engineering: %v", err)
	}

	t.Run("non-universal room is visible only to the allowed role", func(t *testing.T) {
		room, err := core.CreateRoom(ctx, owner.Id, KindChannel, "", "private-engineering", "")
		if err != nil {
			t.Fatalf("CreateRoom: %v", err)
		}
		if err := core.DenyRoomPermission(ctx, SystemActorID, room.Id, RoleEveryone, PermRoomList); err != nil {
			t.Fatalf("DenyRoomPermission everyone: %v", err)
		}
		if err := core.GrantRoomPermission(ctx, SystemActorID, room.Id, "engineering", PermRoomList); err != nil {
			t.Fatalf("GrantRoomPermission engineering: %v", err)
		}

		if visible, err := core.CanSeeRoom(ctx, allowed.Id, KindChannel, room.Id); err != nil || !visible {
			t.Fatalf("allowed role visibility = %v, err = %v; want true", visible, err)
		}
		if visible, err := core.CanSeeRoom(ctx, stranger.Id, KindChannel, room.Id); err != nil || visible {
			t.Fatalf("stranger visibility = %v, err = %v; want false", visible, err)
		}
		if visible, err := core.CanSeeRoom(ctx, admin.Id, KindChannel, room.Id); err != nil || visible {
			t.Fatalf("admin visibility = %v, err = %v; want false without a room-specific named allow", visible, err)
		}
	})

	t.Run("universal room membership follows the allowed role", func(t *testing.T) {
		room, err := core.CreateRoom(ctx, owner.Id, KindChannel, "", "universal-engineering", "", WithUniversalRoom(true))
		if err != nil {
			t.Fatalf("CreateRoom: %v", err)
		}
		for _, perm := range []Permission{PermRoomList, PermRoomJoin} {
			if err := core.DenyRoomPermission(ctx, SystemActorID, room.Id, RoleEveryone, perm); err != nil {
				t.Fatalf("DenyRoomPermission everyone/%s: %v", perm, err)
			}
			if err := core.GrantRoomPermission(ctx, SystemActorID, room.Id, "engineering", perm); err != nil {
				t.Fatalf("GrantRoomPermission engineering/%s: %v", perm, err)
			}
		}

		if member, err := core.RoomMembershipExists(ctx, KindChannel, allowed.Id, room.Id); err != nil || !member {
			t.Fatalf("allowed role membership = %v, err = %v; want true", member, err)
		}
		if member, err := core.RoomMembershipExists(ctx, KindChannel, stranger.Id, room.Id); err != nil || member {
			t.Fatalf("stranger membership = %v, err = %v; want false", member, err)
		}
		if member, err := core.RoomMembershipExists(ctx, KindChannel, admin.Id, room.Id); err != nil || member {
			t.Fatalf("admin membership = %v, err = %v; want false without a room-specific named allow", member, err)
		}
	})
}
