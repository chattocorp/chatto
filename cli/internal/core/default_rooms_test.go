package core

import (
	"errors"
	"fmt"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/chattocorp/chatto/cli/internal/evtstream"
	"github.com/chattocorp/chatto/cli/internal/testutil"
)

func TestConcurrentSeedDefaultRooms(t *testing.T) {
	ns, _ := testutil.StartNATS(t)
	a := startReplica(t, ns, testCoreConfig())
	b := startReplica(t, ns, a.config)
	ctx := testContext(t)
	errs := make(chan error, 2)
	for _, c := range []*ChattoCore{a, b} {
		go func() { errs <- c.SeedDefaultRooms(ctx) }()
	}
	require.NoError(t, <-errs)
	require.NoError(t, <-errs)
	require.NoError(t, a.roomModel.waitForDirectoryCurrent(ctx, a.EventPublisher))
	rooms, err := a.ListRooms(ctx, KindChannel)
	require.NoError(t, err)
	require.Len(t, rooms, 2)
	require.NotEqual(t, rooms[0].Name, rooms[1].Name)
}

func TestSeedDefaultRooms(t *testing.T) {
	t.Run("creates announcements and general in the seed Lobby group", func(t *testing.T) {
		c, _ := setupTestCore(t)
		ctx := testContext(t)

		if err := c.SeedDefaultRooms(ctx); err != nil {
			t.Fatalf("SeedDefaultRooms failed: %v", err)
		}

		rooms, err := c.ListRooms(ctx, KindChannel)
		if err != nil {
			t.Fatalf("ListRooms failed: %v", err)
		}
		names := map[string]string{}
		universal := map[string]bool{}
		for _, r := range rooms {
			requireCreatorDecisions(t, ctx, c, r.Id, SystemActorID, DecisionNone)
			names[r.Name] = r.GroupId
			universal[r.Name] = r.GetUniversal()
			require.Equal(t, r.Name == "general", r.DefaultRoom)
		}
		for _, want := range []string{"announcements", "general"} {
			if _, ok := names[want]; !ok {
				t.Errorf("expected room %q after seeding, got %v", want, names)
			}
		}

		groups, err := c.ListRoomGroupsOrdered(ctx, KindChannel)
		if err != nil {
			t.Fatalf("ListRoomGroupsOrdered failed: %v", err)
		}
		if len(groups) != 1 || groups[0].Name != SeedDefaultRoomGroupName {
			t.Fatalf("expected seed Lobby group first, got %+v", groups)
		}
		lobbyID := groups[0].Id
		for name, gid := range names {
			if gid != lobbyID {
				t.Errorf("room %q is in group %q, expected Lobby %q", name, gid, lobbyID)
			}
		}
		if !universal[AnnouncementsRoomName] {
			t.Errorf("%q should be universal after seeding", AnnouncementsRoomName)
		}
		if universal["general"] {
			t.Error("general should not be universal after seeding")
		}
	})

	t.Run("announcements room denies message.post to everyone", func(t *testing.T) {
		c, _ := setupTestCore(t)
		ctx := testContext(t)

		if err := c.SeedDefaultRooms(ctx); err != nil {
			t.Fatalf("SeedDefaultRooms failed: %v", err)
		}

		rooms, _ := c.ListRooms(ctx, KindChannel)
		var announcementsID string
		for _, r := range rooms {
			if r.Name == AnnouncementsRoomName {
				announcementsID = r.Id
				break
			}
		}
		if announcementsID == "" {
			t.Fatal("announcements room not found")
		}

		// Create a regular member and verify they cannot post root messages.
		user, err := c.CreateUser(ctx, "system", "member", "Member", "password123")
		if err != nil {
			t.Fatalf("CreateUser failed: %v", err)
		}
		can, err := c.CanPostMessage(ctx, user.Id, KindChannel, announcementsID)
		if err != nil {
			t.Fatalf("CanPostMessage failed: %v", err)
		}
		if can {
			t.Error("regular member should NOT be able to post root messages in announcements")
		}

		// And they CAN still post in threads.
		canThread, err := c.CanPostInThread(ctx, user.Id, KindChannel, announcementsID)
		if err != nil {
			t.Fatalf("CanPostInThread failed: %v", err)
		}
		if !canThread {
			t.Error("regular member SHOULD be able to post in threads in announcements")
		}

		member, err := c.RoomMembershipExists(ctx, KindChannel, user.Id, announcementsID)
		if err != nil {
			t.Fatalf("RoomMembershipExists failed: %v", err)
		}
		if !member {
			t.Fatal("announcements should grant effective membership to join-eligible members")
		}
		if err := c.LeaveRoom(ctx, user.Id, KindChannel, user.Id, announcementsID); !errors.Is(err, ErrCannotLeaveUniversalRoom) {
			t.Fatalf("expected ErrCannotLeaveUniversalRoom when leaving announcements, got %v", err)
		}
	})

	t.Run("idempotent — no-op when channel rooms already exist", func(t *testing.T) {
		c, _ := setupTestCore(t)
		ctx := testContext(t)

		if _, err := c.CreateRoom(ctx, "test-user", KindChannel, "", "existing", ""); err != nil {
			t.Fatalf("CreateRoom failed: %v", err)
		}

		if err := c.SeedDefaultRooms(ctx); err != nil {
			t.Fatalf("SeedDefaultRooms failed: %v", err)
		}

		rooms, _ := c.ListRooms(ctx, KindChannel)
		if len(rooms) != 1 {
			t.Errorf("expected SeedDefaultRooms to be a no-op when rooms exist; got %d rooms", len(rooms))
		}
	})

	t.Run("safe to call twice", func(t *testing.T) {
		c, _ := setupTestCore(t)
		ctx := testContext(t)

		if err := c.SeedDefaultRooms(ctx); err != nil {
			t.Fatalf("first SeedDefaultRooms failed: %v", err)
		}
		if err := c.SeedDefaultRooms(ctx); err != nil {
			t.Fatalf("second SeedDefaultRooms failed: %v", err)
		}

		rooms, _ := c.ListRooms(ctx, KindChannel)
		if len(rooms) != len(DefaultGlobalRooms) {
			t.Errorf("expected %d rooms after double-seed, got %d", len(DefaultGlobalRooms), len(rooms))
		}
	})
}

func TestDefaultRoomMembership(t *testing.T) {
	c, _ := setupTestCore(t)
	ctx := testContext(t)
	manager, err := c.CreateUser(ctx, SystemActorID, "default-manager", "Manager", "")
	require.NoError(t, err)
	room, err := c.CreateRoom(ctx, SystemActorID, KindChannel, "", "welcome", "")
	require.NoError(t, err)
	require.NoError(t, c.GrantUserRoomPermission(ctx, SystemActorID, room.Id, manager.Id, PermRoomManage))
	input := RoomUpdateInput{ActorID: manager.Id, RoomID: room.Id, DefaultRoom: new(true)}
	_, err = c.RoomCommands().UpdateRoom(ctx, input)
	require.ErrorIs(t, err, ErrPermissionDenied)
	require.NoError(t, c.GrantUserPermission(ctx, SystemActorID, manager.Id, PermServerManage))
	updated, err := c.RoomCommands().UpdateRoom(ctx, input)
	require.NoError(t, err)
	require.True(t, updated.DefaultRoom)
	require.False(t, c.roomModel.hasExplicitRoomMembership(room.Id, manager.Id))
	user, err := c.CreateUser(ctx, manager.Id, "new-person", "New person", "")
	require.NoError(t, err)
	require.True(t, c.roomModel.hasExplicitRoomMembership(room.Id, user.Id))
	require.NoError(t, c.LeaveRoom(ctx, user.Id, KindChannel, user.Id, room.Id))
	input.DefaultRoom = new(false)
	_, err = c.RoomCommands().UpdateRoom(ctx, input)
	require.NoError(t, err)
	input.DefaultRoom = new(true)
	_, err = c.RoomCommands().UpdateRoom(ctx, input)
	require.NoError(t, err)
	require.False(t, c.roomModel.hasExplicitRoomMembership(room.Id, user.Id))
}

func TestDefaultRoomJoinAcrossReplicas(t *testing.T) {
	ns, _ := testutil.StartNATS(t)
	first := startReplica(t, ns, testCoreConfig())
	ctx := testContext(t)
	manager, err := first.CreateUser(ctx, SystemActorID, "seed-manager", "Manager", "")
	require.NoError(t, err)
	require.NoError(t, first.SeedDefaultRooms(ctx))
	second := startReplica(t, ns, first.config)
	rooms, err := first.ListRooms(ctx, KindChannel)
	require.NoError(t, err)
	var general string
	for _, room := range rooms {
		if room.Name == "general" {
			general = room.Id
		}
	}
	require.NotEmpty(t, general)
	grantUniversalManagementForTest(t, ctx, first, manager.Id, general)
	other, err := first.CreateRoom(ctx, SystemActorID, KindChannel, "", "other", "")
	require.NoError(t, err)
	grantUniversalManagementForTest(t, ctx, first, manager.Id, other.Id)
	attempts := 0
	user, err := second.createUserWithOptions(ctx, manager.Id, "new-member", "Person", "", userCreationOptions{
		authorize: func() error {
			attempts++
			if attempts == 1 {
				// Change the catalog on another replica after signup captured
				// its EVT position. The whole batch must be rebuilt exactly once per retry.
				_, err := first.RoomCommands().UpdateRoom(ctx, RoomUpdateInput{ActorID: manager.Id, RoomID: other.Id, DefaultRoom: new(true)})
				return err
			}
			return nil
		},
	})
	require.GreaterOrEqual(t, attempts, 2)
	require.NoError(t, err)
	for _, id := range []string{general, other.Id} {
		require.True(t, second.roomModel.hasExplicitRoomMembership(id, user.Id))
		joins, _, err := first.EventPublisher.SubjectEvents(ctx, evtstream.RoomAggregate(id).Subject(evtstream.EventUserJoinedRoom))
		require.NoError(t, err)
		require.Len(t, joins, 1)
		require.Equal(t, user.Id, joins[0].GetActorId())
	}
	require.NoError(t, first.DenyRoomPermission(ctx, SystemActorID, general, RoleEveryone, PermRoomJoin))
	_, err = first.ArchiveRoom(ctx, SystemActorID, KindChannel, other.Id)
	require.NoError(t, err)
	denied, err := second.CreateUser(ctx, manager.Id, "cannot-join", "Person", "")
	require.NoError(t, err)
	require.False(t, second.roomModel.hasExplicitRoomMembership(general, denied.Id))
	require.False(t, second.roomModel.hasExplicitRoomMembership(other.Id, denied.Id))
}

func TestDefaultRoomExclusions(t *testing.T) {
	c, _ := setupTestCore(t)
	ctx := testContext(t)
	manager, err := c.CreateUser(ctx, SystemActorID, "owner-default", "Manager", "")
	require.NoError(t, err)
	room, err := c.CreateRoom(ctx, SystemActorID, KindChannel, "", "start", "")
	require.NoError(t, err)
	grantUniversalManagementForTest(t, ctx, c, manager.Id, room.Id)
	input := RoomUpdateInput{ActorID: manager.Id, RoomID: room.Id, DefaultRoom: new(true)}
	_, err = c.RoomCommands().UpdateRoom(ctx, input)
	require.NoError(t, err)
	require.NoError(t, c.GrantUserPermission(ctx, SystemActorID, manager.Id, PermBotCreate))
	bot, err := c.CreateBot(ctx, manager.Id, "default_bot", "Bot")
	require.NoError(t, err)
	require.False(t, c.roomModel.hasExplicitRoomMembership(room.Id, bot.User.Id))
	input.Universal = new(true)
	_, err = c.RoomCommands().UpdateRoom(ctx, input)
	require.NoError(t, err)
	user, err := c.CreateUser(ctx, SystemActorID, "universal-member", "Member", "")
	require.NoError(t, err)
	require.False(t, c.roomModel.hasExplicitRoomMembership(room.Id, user.Id))
	private := mustCreateRoom(t, ctx, c, manager.Id, KindChannel, room.GroupId, "hidden", "", func(o *createRoomOptions) { o.private = true })
	grantUniversalManagementForTest(t, ctx, c, manager.Id, private.Id)
	_, err = c.RoomCommands().UpdateRoom(ctx, RoomUpdateInput{ActorID: manager.Id, RoomID: private.Id, DefaultRoom: new(true)})
	require.ErrorIs(t, err, ErrInvalidArgument)
}

func TestDefaultRoomInvitationSignup(t *testing.T) {
	c, _ := setupTestCore(t)
	ctx := testContext(t)
	admin := invitationAdmin(t, c)
	room, err := c.CreateRoom(ctx, SystemActorID, KindChannel, "", "welcome", "")
	require.NoError(t, err)
	grantUniversalManagementForTest(t, ctx, c, admin, room.Id)
	_, err = c.RoomCommands().UpdateRoom(ctx, RoomUpdateInput{ActorID: admin, RoomID: room.Id, DefaultRoom: new(true)})
	require.NoError(t, err)
	invitation, err := c.CreateInvitationCode(ctx, admin, "")
	require.NoError(t, err)
	user, err := c.CreateSelfServiceUser(ctx, SystemActorID, "invited-person", "Invited person", "password123", "invited@example.test", invitation.ID)
	require.NoError(t, err)
	require.True(t, c.roomModel.hasExplicitRoomMembership(room.Id, user.Id))
	_, err = c.CreateSelfServiceUser(ctx, SystemActorID, "another-person", "Another person", "password123", "another@example.test", invitation.ID)
	require.ErrorIs(t, err, ErrInvitationInvalid)
	joins, _, err := c.EventPublisher.SubjectEvents(ctx, evtstream.RoomAggregate(room.Id).Subject(evtstream.EventUserJoinedRoom))
	require.NoError(t, err)
	require.Len(t, joins, 1)
}

func TestDefaultRoomBatchLimit(t *testing.T) {
	c, _ := setupTestCore(t)
	ctx := testContext(t)
	manager, err := c.CreateUser(ctx, SystemActorID, "rooms-manager", "Manager", "")
	require.NoError(t, err)
	require.NoError(t, c.GrantUserPermission(ctx, SystemActorID, manager.Id, PermServerManage))
	require.NoError(t, c.GrantUserPermission(ctx, SystemActorID, manager.Id, PermRoomManage))
	var ids []string
	for i := range maxDefaultRooms + 1 {
		room, err := c.CreateRoom(ctx, SystemActorID, KindChannel, "", fmt.Sprintf("welcome-%d", i), "")
		require.NoError(t, err)
		_, err = c.RoomCommands().UpdateRoom(ctx, RoomUpdateInput{ActorID: manager.Id, RoomID: room.Id, DefaultRoom: new(true)})
		if i == maxDefaultRooms {
			require.ErrorIs(t, err, ErrLimitExceeded)
			break
		}
		require.NoError(t, err)
		ids = append(ids, room.Id)
	}
	user, err := c.CreateVerifiedUser(ctx, SystemActorID, "all-defaults", "New person", "password123", "all@example.test")
	require.NoError(t, err)
	for _, id := range ids {
		require.True(t, c.roomModel.hasExplicitRoomMembership(id, user.Id))
	}
}
