package core

import (
	"context"
	"errors"
	"fmt"
	"testing"

	"github.com/chattocorp/chatto/cli/internal/readmodel"

	"github.com/stretchr/testify/require"

	"github.com/chattocorp/chatto/cli/internal/evtstream"
)

// newRoomManagerForTest creates an account with room.manage on roomID and
// returns its ID. RoomCommands().UpdateRoom authorizes every caller, including
// SystemActorID, so tests use this account to change room settings.
func newRoomManagerForTest(t *testing.T, ctx context.Context, c *ChattoCore, login, roomID string) string {
	t.Helper()
	manager, err := c.CreateUser(ctx, SystemActorID, login, "Room Manager", "password123")
	require.NoError(t, err)
	require.NoError(t, c.GrantUserRoomPermission(ctx, SystemActorID, roomID, manager.Id, PermRoomManage))
	return manager.Id
}

func grantUniversalManagementForTest(t *testing.T, ctx context.Context, c *ChattoCore, actorID, roomID string) {
	t.Helper()
	require.NoError(t, c.GrantUserRoomPermission(ctx, SystemActorID, roomID, actorID, PermRoomManage))
	require.NoError(t, c.GrantUserPermission(ctx, SystemActorID, actorID, PermServerManage))
}

// setRoomUniversalForTest changes the universal flag through the production
// room command path. Changing the value requires server.manage.
func setRoomUniversalForTest(t *testing.T, ctx context.Context, c *ChattoCore, actorID, roomID string, universal bool) *readmodel.Room {
	t.Helper()
	room, err := c.RoomCommands().UpdateRoom(ctx, RoomUpdateInput{ActorID: actorID, RoomID: roomID, Universal: &universal})
	require.NoError(t, err)
	return room
}

func TestRoomCommandModelDisableUniversal(t *testing.T) {
	c, _ := setupTestCore(t)
	ctx := testContext(t)
	room, err := c.CreateRoom(ctx, SystemActorID, KindChannel, "", "universal", "original", WithUniversalRoom(true))
	require.NoError(t, err)
	manager := newRoomManagerForTest(t, ctx, c, "manager", room.Id)
	commands := c.RoomCommands()
	disable := RoomUpdateInput{ActorID: manager, RoomID: room.Id, Universal: new(false)}
	before, err := c.EventPublisher.LastStreamSeq(ctx)
	require.NoError(t, err)
	_, err = commands.UpdateRoom(ctx, disable)
	require.ErrorIs(t, err, ErrPermissionDenied)
	mixed := disable
	mixed.Name = new("rejected")
	mixed.Description = new("rejected")
	_, err = commands.UpdateRoom(ctx, mixed)
	require.ErrorIs(t, err, ErrPermissionDenied)
	after, err := c.EventPublisher.LastStreamSeq(ctx)
	require.NoError(t, err)
	require.Equal(t, before, after)

	updated, err := commands.UpdateRoom(ctx, RoomUpdateInput{
		ActorID: manager, RoomID: room.Id, Name: new("renamed"), Universal: new(true),
	})
	require.NoError(t, err)
	require.True(t, updated.Universal)
	require.Equal(t, "renamed", updated.Name)
	require.Equal(t, "original", updated.Description)
	updated, err = commands.UpdateRoom(ctx, RoomUpdateInput{
		ActorID: manager, RoomID: room.Id, Description: new("edited"),
	})
	require.NoError(t, err)
	require.True(t, updated.Universal)
	require.Equal(t, "edited", updated.Description)

	require.NoError(t, c.GrantUserGroupPermission(ctx, SystemActorID, room.GroupId, manager, PermRoomManage))
	_, err = commands.UpdateRoom(ctx, disable)
	require.ErrorIs(t, err, ErrPermissionDenied)
	require.NoError(t, c.GrantUserPermission(ctx, SystemActorID, manager, PermServerManage))
	updated, err = commands.UpdateRoom(ctx, disable)
	require.NoError(t, err)
	require.False(t, updated.Universal)
}

func TestRoomCommandModelRechecksUnchangedUniversalOnRetry(t *testing.T) {
	c, _ := setupTestCore(t)
	ctx := testContext(t)
	room := mustCreateRoom(t, ctx, c, SystemActorID, KindChannel, seedLobbyID(t, c), "before", "")
	manager := newRoomManagerForTest(t, ctx, c, "manager", room.Id)
	admin := newRoomManagerForTest(t, ctx, c, "admin-manager", room.Id)
	require.NoError(t, c.GrantUserPermission(ctx, SystemActorID, admin, PermServerManage))

	// The manager resubmits the current value with a rename. A concurrent
	// enable turns that same patch into a request to disable Universal.
	attempts := 0
	_, err := c.RoomCommands().updateRoom(ctx, RoomUpdateInput{
		ActorID: manager, RoomID: room.Id, Name: new("after"), Universal: new(false),
	}, func(ctx context.Context) error {
		attempts++
		setRoomUniversalForTest(t, ctx, c, admin, room.Id, true)
		return nil
	})
	require.ErrorIs(t, err, ErrPermissionDenied)
	require.Equal(t, 1, attempts)
	current, err := c.GetRoom(ctx, KindChannel, room.Id)
	require.NoError(t, err)
	require.True(t, current.Universal)
	require.Equal(t, "before", current.Name)
}

func TestRoomCommandModelAuthorization(t *testing.T) {
	core, _ := setupTestCore(t)
	ctx := testContext(t)
	commands := core.RoomCommands()

	actor, err := core.CreateUser(ctx, SystemActorID, "room-command-actor", "Room Command Actor", "password")
	if err != nil {
		t.Fatalf("CreateUser actor: %v", err)
	}
	groups, err := core.ListRoomGroupsOrdered(ctx, KindChannel)
	if err != nil {
		t.Fatalf("ListRoomGroupsOrdered: %v", err)
	}
	if len(groups) == 0 {
		t.Fatal("expected seeded room group")
	}
	groupID := groups[0].Id

	if _, err := commands.CreateRoom(ctx, RoomCreateInput{
		ActorID: actor.Id,
		GroupID: groupID,
		Name:    "room-command-created",
	}); !errors.Is(err, ErrPermissionDenied) {
		t.Fatalf("CreateRoom without room.create error = %v, want ErrPermissionDenied", err)
	}

	if err := core.GrantGroupPermission(ctx, SystemActorID, groupID, RoleEveryone, PermRoomCreate); err != nil {
		t.Fatalf("GrantGroupPermission room.create: %v", err)
	}
	room, err := commands.CreateRoom(ctx, RoomCreateInput{
		ActorID: actor.Id,
		GroupID: groupID,
		Name:    "room-command-created",
	})
	if err != nil {
		t.Fatalf("CreateRoom with group-scoped room.create: %v", err)
	}

	updated, err := commands.UpdateRoom(ctx, RoomUpdateInput{
		ActorID: actor.Id, RoomID: room.Id, Name: new("room-command-renamed"),
	})
	require.NoError(t, err)
	require.Equal(t, "room-command-renamed", updated.Name)
	enable := RoomUpdateInput{ActorID: actor.Id, RoomID: room.Id, Universal: new(true)}
	_, err = commands.UpdateRoom(ctx, enable)
	require.ErrorIs(t, err, ErrPermissionDenied)
	require.NoError(t, core.GrantUserPermission(ctx, SystemActorID, actor.Id, PermServerManage))
	updated, err = commands.UpdateRoom(ctx, enable)
	require.NoError(t, err)
	require.True(t, updated.Universal)

	dmParticipant, err := core.CreateUser(ctx, SystemActorID, "room-command-dm-participant", "Room Command DM Participant", "password")
	if err != nil {
		t.Fatalf("CreateUser dm participant: %v", err)
	}
	dm, created, err := commands.StartDM(ctx, RoomStartDMInput{
		ActorID:        actor.Id,
		ParticipantIDs: []string{dmParticipant.Id},
	})
	if err != nil {
		t.Fatalf("StartDM with default DM permission: %v", err)
	}
	if !created || KindOfRoom(dm) != KindDM {
		t.Fatalf("StartDM result created=%v kind=%v, want created DM", created, KindOfRoom(dm))
	}

	requireCreatorDecisions(t, ctx, core, dm.Id, actor.Id, DecisionNone)
	blocked, err := core.CreateUser(ctx, SystemActorID, "room-command-dm-blocked", "Room Command DM Blocked", "password")
	if err != nil {
		t.Fatalf("CreateUser blocked: %v", err)
	}
	if _, err := core.CreateServerRole(ctx, SystemActorID, "room-command-dm-blocked-role", "Room Command DM Blocked", ""); err != nil {
		t.Fatalf("CreateServerRole blocked: %v", err)
	}
	if err := core.DenyServerPermission(ctx, SystemActorID, "room-command-dm-blocked-role", PermMessagePost); err != nil {
		t.Fatalf("DenyServerPermission message.post: %v", err)
	}
	if err := core.AssignServerRole(ctx, SystemActorID, blocked.Id, "room-command-dm-blocked-role"); err != nil {
		t.Fatalf("AssignServerRole blocked: %v", err)
	}
	existingDM, created, err := core.FindOrCreateDM(ctx, dmParticipant.Id, []string{blocked.Id})
	if err != nil || !created {
		t.Fatalf("FindOrCreateDM for blocked user = %v, created=%v, want existing DM setup", err, created)
	}
	foundDM, created, err := commands.StartDM(ctx, RoomStartDMInput{
		ActorID:        blocked.Id,
		ParticipantIDs: []string{dmParticipant.Id},
	})
	if err != nil {
		t.Fatalf("StartDM existing DM for denied user: %v", err)
	}
	if created || foundDM.GetId() != existingDM.GetId() {
		t.Fatalf("StartDM existing DM = %q, created=%v, want %q without creation", foundDM.GetId(), created, existingDM.GetId())
	}
	if _, _, err := commands.StartDM(ctx, RoomStartDMInput{
		ActorID:        blocked.Id,
		ParticipantIDs: []string{actor.Id},
	}); !errors.Is(err, ErrPermissionDenied) {
		t.Fatalf("StartDM new DM for denied user error = %v, want ErrPermissionDenied", err)
	}

	target, err := core.CreateUser(ctx, SystemActorID, "room-command-target", "Room Command Target", "password")
	if err != nil {
		t.Fatalf("CreateUser target: %v", err)
	}
	if _, err := core.JoinRoom(ctx, target.Id, KindChannel, target.Id, room.Id); err != nil {
		t.Fatalf("JoinRoom target: %v", err)
	}
	if err := commands.RemoveUser(ctx, RoomRemoveUserInput{
		ActorID:    actor.Id,
		RoomID:     room.Id,
		UserID:     target.Id,
		Reason:     "test",
		Suspension: true,
	}); !errors.Is(err, ErrPermissionDenied) {
		t.Fatalf("RemoveUser without room.remove-member error = %v, want ErrPermissionDenied", err)
	}
	if _, err := commands.ListActiveRoomSuspensions(ctx, RoomBanListInput{
		ActorID: actor.Id,
	}); !errors.Is(err, ErrPermissionDenied) {
		t.Fatalf("ListActiveRoomBans without room.remove-member error = %v, want ErrPermissionDenied", err)
	}

	if err := core.GrantRoomPermission(ctx, SystemActorID, room.Id, RoleEveryone, PermRoomMemberRemove); err != nil {
		t.Fatalf("GrantRoomPermission room.remove-member: %v", err)
	}
	if _, err := commands.ListActiveRoomSuspensions(ctx, RoomBanListInput{
		ActorID: actor.Id,
	}); !errors.Is(err, ErrPermissionDenied) {
		t.Fatalf("ListActiveRoomBans with only room-scoped room.remove-member error = %v, want ErrPermissionDenied", err)
	}
	if err := core.GrantServerPermission(ctx, SystemActorID, RoleEveryone, PermRoomMemberRemove); err != nil {
		t.Fatalf("GrantServerPermission room.remove-member: %v", err)
	}
	if err := commands.RemoveUser(ctx, RoomRemoveUserInput{
		ActorID:    actor.Id,
		RoomID:     room.Id,
		UserID:     target.Id,
		Reason:     "test",
		Suspension: true,
	}); err != nil {
		t.Fatalf("RemoveUser with room-scoped room.remove-member: %v", err)
	}
	roomID := room.Id
	bans, err := commands.ListActiveRoomSuspensions(ctx, RoomBanListInput{
		ActorID: actor.Id,
		RoomID:  &roomID,
	})
	if err != nil {
		t.Fatalf("ListActiveRoomBans with server-scoped room.remove-member: %v", err)
	}
	if got := len(bans); got != 1 {
		t.Fatalf("ListActiveRoomBans count = %d, want 1", got)
	}
}

func TestRoomCommandModelManageRoomMembers(t *testing.T) {
	core, _ := setupTestCore(t)
	ctx := testContext(t)
	commands := core.RoomCommands()

	manager, err := core.CreateUser(ctx, SystemActorID, "room-member-manager", "Room Member Manager", "password")
	if err != nil {
		t.Fatalf("CreateUser manager: %v", err)
	}
	target, err := core.CreateUser(ctx, SystemActorID, "room-member-target", "Room Member Target", "password")
	if err != nil {
		t.Fatalf("CreateUser target: %v", err)
	}
	outsider, err := core.CreateUser(ctx, SystemActorID, "room-member-outsider", "Room Member Outsider", "password")
	if err != nil {
		t.Fatalf("CreateUser outsider: %v", err)
	}
	room, err := core.CreateRoom(ctx, manager.Id, KindChannel, "", "managed-members", "")
	if err != nil {
		t.Fatalf("CreateRoom: %v", err)
	}
	if err := core.GrantUserRoomPermission(ctx, SystemActorID, room.Id, manager.Id, PermRoomManage); err != nil {
		t.Fatalf("GrantUserRoomPermission room.manage: %v", err)
	}
	if err := core.DenyRoomPermission(ctx, SystemActorID, room.Id, RoleEveryone, PermRoomJoin); err != nil {
		t.Fatalf("DenyRoomPermission room.join: %v", err)
	}

	if _, err := commands.AddMember(ctx, RoomUserInput{
		ActorID: outsider.Id,
		RoomID:  room.Id,
		UserID:  target.Id,
	}); !errors.Is(err, ErrPermissionDenied) {
		t.Fatalf("AddMember without room.manage error = %v, want ErrPermissionDenied", err)
	}

	membership, err := commands.AddMember(ctx, RoomUserInput{
		ActorID: manager.Id,
		RoomID:  room.Id,
		UserID:  target.Id,
	})
	if err != nil {
		t.Fatalf("AddMember: %v", err)
	}
	if membership.GetUserId() != target.Id || membership.GetRoomId() != room.Id {
		t.Fatalf("AddMember membership = %+v, want target room membership", membership)
	}
	isMember, err := core.RoomMembershipExists(ctx, KindChannel, target.Id, room.Id)
	if err != nil {
		t.Fatalf("RoomMembershipExists after add: %v", err)
	}
	if !isMember {
		t.Fatalf("target is not a room member after AddMember")
	}

	addEvents, _, err := core.EventPublisher.SubjectEvents(ctx, evtstream.RoomAggregate(room.Id).Subject(evtstream.EventRoomMemberAdded))
	if err != nil {
		t.Fatalf("SubjectEvents room_member_added: %v", err)
	}
	if len(addEvents) != 1 || addEvents[0].GetActorId() != manager.Id || addEvents[0].GetRoomMemberAdded().GetUserId() != target.Id {
		t.Fatalf("room_member_added events = %+v, want one manager audit event for target", addEvents)
	}

	if _, err := commands.AddMember(ctx, RoomUserInput{
		ActorID: manager.Id,
		RoomID:  room.Id,
		UserID:  target.Id,
	}); err != nil {
		t.Fatalf("idempotent AddMember: %v", err)
	}
	addEvents, _, err = core.EventPublisher.SubjectEvents(ctx, evtstream.RoomAggregate(room.Id).Subject(evtstream.EventRoomMemberAdded))
	if err != nil {
		t.Fatalf("SubjectEvents room_member_added after idempotent add: %v", err)
	}
	if len(addEvents) != 1 {
		t.Fatalf("idempotent AddMember wrote %d audit events, want 1", len(addEvents))
	}

	removed, err := commands.RemoveMember(ctx, RoomUserInput{
		ActorID: manager.Id,
		RoomID:  room.Id,
		UserID:  target.Id,
	})
	if err != nil {
		t.Fatalf("RemoveMember: %v", err)
	}
	if !removed {
		t.Fatalf("RemoveMember removed = false, want true")
	}
	isMember, err = core.RoomMembershipExists(ctx, KindChannel, target.Id, room.Id)
	if err != nil {
		t.Fatalf("RoomMembershipExists after remove: %v", err)
	}
	if isMember {
		t.Fatalf("target is still a room member after RemoveMember")
	}
	leaves, _, err := core.EventPublisher.SubjectEvents(ctx, evtstream.RoomAggregate(room.Id).Subject(evtstream.EventUserLeftRoom))
	require.NoError(t, err)
	require.Empty(t, leaves, "manager removal records its own departure")
	removeEvents, _, err := core.EventPublisher.SubjectEvents(ctx, evtstream.RoomAggregate(room.Id).Subject(evtstream.EventRoomMemberRemoved))
	if err != nil {
		t.Fatalf("SubjectEvents room_member_removed: %v", err)
	}
	if len(removeEvents) != 1 || removeEvents[0].GetActorId() != manager.Id || removeEvents[0].GetRoomMemberRemoved().GetUserId() != target.Id {
		t.Fatalf("room_member_removed events = %+v, want one manager removal for target", removeEvents)
	}
	left, ok := RoomDepartureOf(removeEvents[0])
	require.True(t, ok)
	require.Equal(t, RoomDeparture{RoomID: room.Id, UserID: target.Id}, left)

	removed, err = commands.RemoveMember(ctx, RoomUserInput{
		ActorID: manager.Id,
		RoomID:  room.Id,
		UserID:  target.Id,
	})
	if err != nil {
		t.Fatalf("idempotent RemoveMember: %v", err)
	}
	if removed {
		t.Fatalf("idempotent RemoveMember removed = true, want false")
	}
}

func TestRoomCommandModelManageRoomMembersRejectsInvalidTargets(t *testing.T) {
	core, _ := setupTestCore(t)
	ctx := testContext(t)
	commands := core.RoomCommands()

	manager, err := core.CreateUser(ctx, SystemActorID, "room-member-invalid-manager", "Room Member Invalid Manager", "password")
	if err != nil {
		t.Fatalf("CreateUser manager: %v", err)
	}
	target, err := core.CreateUser(ctx, SystemActorID, "room-member-invalid-target", "Room Member Invalid Target", "password")
	if err != nil {
		t.Fatalf("CreateUser target: %v", err)
	}
	room, err := core.CreateRoom(ctx, manager.Id, KindChannel, "", "invalid-member-targets", "")
	if err != nil {
		t.Fatalf("CreateRoom: %v", err)
	}
	if err := core.GrantUserRoomPermission(ctx, SystemActorID, room.Id, manager.Id, PermRoomManage); err != nil {
		t.Fatalf("GrantUserRoomPermission room.manage: %v", err)
	}

	universal, err := core.CreateRoom(ctx, manager.Id, KindChannel, "", "invalid-universal", "", WithUniversalRoom(true))
	if err != nil {
		t.Fatalf("CreateRoom universal: %v", err)
	}
	if err := core.GrantUserRoomPermission(ctx, SystemActorID, universal.Id, manager.Id, PermRoomManage); err != nil {
		t.Fatalf("GrantUserRoomPermission universal room.manage: %v", err)
	}
	if _, err := commands.AddMember(ctx, RoomUserInput{
		ActorID: manager.Id,
		RoomID:  universal.Id,
		UserID:  target.Id,
	}); !errors.Is(err, ErrInvalidArgument) {
		t.Fatalf("AddMember universal error = %v, want ErrInvalidArgument", err)
	}
	if _, err := commands.RemoveMember(ctx, RoomUserInput{
		ActorID: manager.Id,
		RoomID:  universal.Id,
		UserID:  target.Id,
	}); !errors.Is(err, ErrInvalidArgument) {
		t.Fatalf("RemoveMember universal error = %v, want ErrInvalidArgument", err)
	}

	dm, _, err := core.FindOrCreateDM(ctx, manager.Id, []string{target.Id})
	if err != nil {
		t.Fatalf("FindOrCreateDM: %v", err)
	}
	if _, err := commands.AddMember(ctx, RoomUserInput{
		ActorID: manager.Id,
		RoomID:  dm.Id,
		UserID:  target.Id,
	}); !errors.Is(err, ErrInvalidArgument) {
		t.Fatalf("AddMember DM error = %v, want ErrInvalidArgument", err)
	}

	archived, err := core.CreateRoom(ctx, manager.Id, KindChannel, "", "invalid-archived", "")
	if err != nil {
		t.Fatalf("CreateRoom archived: %v", err)
	}
	if err := core.GrantUserRoomPermission(ctx, SystemActorID, archived.Id, manager.Id, PermRoomManage); err != nil {
		t.Fatalf("GrantUserRoomPermission archived room.manage: %v", err)
	}
	if _, err := core.ArchiveRoom(ctx, manager.Id, KindChannel, archived.Id); err != nil {
		t.Fatalf("ArchiveRoom: %v", err)
	}
	if _, err := commands.AddMember(ctx, RoomUserInput{
		ActorID: manager.Id,
		RoomID:  archived.Id,
		UserID:  target.Id,
	}); !errors.Is(err, ErrRoomArchived) {
		t.Fatalf("AddMember archived error = %v, want ErrRoomArchived", err)
	}

	banned, err := core.CreateUser(ctx, SystemActorID, "room-member-invalid-banned", "Room Member Invalid Banned", "password")
	if err != nil {
		t.Fatalf("CreateUser banned: %v", err)
	}
	if _, err := core.JoinRoom(ctx, banned.Id, KindChannel, banned.Id, room.Id); err != nil {
		t.Fatalf("JoinRoom banned target: %v", err)
	}
	if _, err := core.roomMemberships.BanMember(ctx, manager.Id, KindChannel, room.Id, banned.Id, "test ban", nil); err != nil {
		t.Fatalf("BanMember: %v", err)
	}
	if _, err := commands.AddMember(ctx, RoomUserInput{
		ActorID: manager.Id,
		RoomID:  room.Id,
		UserID:  banned.Id,
	}); !errors.Is(err, ErrPermissionDenied) {
		t.Fatalf("AddMember banned error = %v, want ErrPermissionDenied", err)
	}
}

func TestBotOwnerRoomMembership(t *testing.T) {
	c, _ := setupTestCore(t)
	ctx := testContext(t)
	owner, err := c.CreateUser(ctx, SystemActorID, "membership-owner", "Membership Owner", "password")
	require.NoError(t, err)
	other, err := c.CreateUser(ctx, SystemActorID, "membership-other", "Other", "password")
	require.NoError(t, err)
	allowBotCreation(t, ctx, c, owner.Id)
	bot, err := c.CreateBot(ctx, owner.Id, "membership_bot", "Membership Bot")
	require.NoError(t, err)
	room, err := c.CreateRoom(ctx, SystemActorID, KindChannel, "", "bot-membership", "")
	require.NoError(t, err)
	input := RoomUserInput{ActorID: owner.Id, RoomID: room.Id, UserID: bot.User.Id}
	commands := c.RoomCommands()
	canManage, err := c.PermResolver().HasRoomPermission(ctx, owner.Id, KindChannel, room.Id, PermRoomManage)
	require.NoError(t, err)
	require.False(t, canManage, "fixture owner must not have room.manage")

	joined := func() bool {
		t.Helper()
		joined, err := c.RoomMembershipExists(ctx, KindChannel, bot.User.Id, room.Id)
		require.NoError(t, err)
		return joined
	}
	canJoin := func() bool {
		t.Helper()
		allowed, err := c.authorization.CanJoinRoomAt(ctx, bot.User.Id, KindChannel, room.Id)
		require.NoError(t, err)
		return allowed
	}
	grant := func(state PermissionState) {
		t.Helper()
		require.NoError(t, c.SetUserPermissionState(ctx, owner.Id, bot.User.Id,
			PermissionTargetScope{Kind: MatrixScopeRoom, ID: room.Id}, PermRoomJoin, state))
	}

	require.False(t, canJoin())
	_, err = commands.JoinRoom(ctx, RoomIDInput{ActorID: bot.User.Id, RoomID: room.Id})
	require.ErrorIs(t, err, ErrPermissionDenied, "self-service joins need the bot's grant")
	otherInput := input
	otherInput.ActorID = other.Id
	_, err = commands.AddMember(ctx, otherInput)
	require.ErrorIs(t, err, ErrPermissionDenied)
	_, err = commands.AddMember(ctx, input)
	require.NoError(t, err, "owner can add the bot without a bot join grant")
	require.False(t, canJoin(), "adding a member must not grant self-service join authority")
	_, err = commands.AddMember(ctx, input)
	require.NoError(t, err, "join is idempotent")
	require.True(t, joined())
	canRead, err := c.CanReadMessages(ctx, bot.User.Id, KindChannel, room.Id)
	require.NoError(t, err)
	require.False(t, canRead, "joining must not grant message permissions")
	_, err = commands.RemoveMember(ctx, otherInput)
	require.ErrorIs(t, err, ErrPermissionDenied)

	grant(PermissionStateNone)
	require.True(t, joined(), "join grant loss must not prevent removal")
	removed, err := commands.RemoveMember(ctx, input)
	require.NoError(t, err)
	require.True(t, removed)
	removed, err = commands.RemoveMember(ctx, input)
	require.NoError(t, err)
	require.False(t, removed, "leave is idempotent")

	_, err = commands.JoinRoom(ctx, RoomIDInput{ActorID: owner.Id, RoomID: room.Id})
	require.NoError(t, err)
	_, err = c.roomMemberships.BanMember(ctx, SystemActorID, KindChannel, room.Id, owner.Id, "membership test", nil)
	require.NoError(t, err)
	_, err = commands.AddMember(ctx, input)
	require.ErrorIs(t, err, ErrPermissionDenied, "a banned owner cannot add its bot")
	require.NoError(t, c.roomMemberships.UnbanMember(ctx, SystemActorID, KindChannel, room.Id, owner.Id, "membership test"))

	grant(PermissionStateAllow)
	_, err = commands.AddMember(ctx, input)
	require.NoError(t, err)
	// Keep the room visible through the owner's own membership after its join
	// permission is revoked; matrix directory visibility remains unchanged.
	_, err = c.JoinRoom(ctx, owner.Id, KindChannel, owner.Id, room.Id)
	require.NoError(t, err)
	require.NoError(t, c.DenyRoomPermission(ctx, SystemActorID, room.Id, RoleEveryone, PermRoomJoin))
	_, err = commands.AddMember(ctx, input)
	require.ErrorIs(t, err, ErrPermissionDenied, "owner ceiling applies even to an existing member")
	require.True(t, joined())
	_, err = commands.RemoveMember(ctx, input)
	require.NoError(t, err)
	matrix, err := c.GetUserPermissionMatrix(ctx, owner.Id, bot.User.Id)
	require.NoError(t, err)
	for _, cell := range matrix.Cells {
		if cell.ScopeID == "room:"+room.Id && cell.Permission == string(PermRoomJoin) {
			require.Equal(t, MatrixDecisionAllow, cell.Override, "leave preserves the stored grant")
		}
	}
	_, err = commands.AddMember(ctx, input)
	require.ErrorIs(t, err, ErrPermissionDenied)
	require.NoError(t, c.GrantRoomPermission(ctx, SystemActorID, room.Id, RoleEveryone, PermRoomJoin))
	_, err = commands.AddMember(ctx, input)
	require.NoError(t, err)
	_, err = c.ArchiveRoom(ctx, SystemActorID, KindChannel, room.Id)
	require.NoError(t, err)
	_, err = commands.RemoveMember(ctx, input)
	require.NoError(t, err, "bot owner can clean up archived rooms")
	_, err = commands.AddMember(ctx, input)
	require.ErrorIs(t, err, ErrRoomArchived)
	_, err = c.UnarchiveRoom(ctx, SystemActorID, KindChannel, room.Id)
	require.NoError(t, err)
	_, err = commands.AddMember(ctx, input)
	require.NoError(t, err)
	_, err = c.roomMemberships.BanMember(ctx, SystemActorID, KindChannel, room.Id, bot.User.Id, "membership test", nil)
	require.NoError(t, err)
	_, err = commands.AddMember(ctx, input)
	require.ErrorIs(t, err, ErrPermissionDenied)
	require.False(t, canJoin())

	// Universal membership follows effective room.join, not explicit writes.
	universal, err := c.CreateRoom(ctx, SystemActorID, KindChannel, "", "bot-universal", "", WithUniversalRoom(true))
	require.NoError(t, err)
	require.NoError(t, c.SetUserPermissionState(ctx, owner.Id, bot.User.Id,
		PermissionTargetScope{Kind: MatrixScopeRoom, ID: universal.Id}, PermRoomJoin, PermissionStateAllow))
	universalInput := input
	universalInput.RoomID = universal.Id
	_, err = commands.AddMember(ctx, universalInput)
	require.ErrorIs(t, err, ErrInvalidArgument)
	_, err = commands.RemoveMember(ctx, universalInput)
	require.ErrorIs(t, err, ErrInvalidArgument)
	universalJoined, err := c.RoomMembershipExists(ctx, KindChannel, bot.User.Id, universal.Id)
	require.NoError(t, err)
	require.True(t, universalJoined)
	dm, _, err := commands.StartDM(ctx, RoomStartDMInput{ActorID: owner.Id, ParticipantIDs: []string{bot.User.Id}})
	require.NoError(t, err)
	dmInput := input
	dmInput.RoomID = dm.Id
	_, err = commands.AddMember(ctx, dmInput)
	require.ErrorIs(t, err, ErrInvalidArgument)
	_, err = commands.RemoveMember(ctx, dmInput)
	require.ErrorIs(t, err, ErrInvalidArgument)

	// Bot management does not authorize adding human accounts.
	humanInput := input
	humanInput.UserID = other.Id
	_, err = commands.AddMember(ctx, humanInput)
	require.ErrorIs(t, err, ErrPermissionDenied)
}

func TestBotManagerMembershipAndAuthorizationRetry(t *testing.T) {
	c, _ := setupTestCore(t)
	ctx := testContext(t)
	owner, err := c.CreateUser(ctx, SystemActorID, "retry-owner", "Owner", "password")
	require.NoError(t, err)
	manager, err := c.CreateUser(ctx, SystemActorID, "retry-manager", "Manager", "password")
	require.NoError(t, err)
	require.NoError(t, c.GrantUserPermission(ctx, SystemActorID, manager.Id, PermBotManage))
	allowBotCreation(t, ctx, c, owner.Id)
	bot, err := c.CreateBot(ctx, owner.Id, "retry_bot", "Retry Bot")
	require.NoError(t, err)
	room, err := c.CreateRoom(ctx, SystemActorID, KindChannel, "", "bot-retry", "")
	require.NoError(t, err)
	roomManagerID := newRoomManagerForTest(t, ctx, c, "retry-room-manager", room.Id)
	input := RoomUserInput{ActorID: manager.Id, UserID: bot.User.Id, RoomID: room.Id}
	_, err = c.RoomCommands().AddMember(ctx, input)
	require.NoError(t, err, "bot manager uses its own join authority")
	_, err = c.RoomCommands().RemoveMember(ctx, input)
	require.NoError(t, err)

	// The second authorization call follows room catch-up. Change that room's
	// tail to force OCC failure, then reject the next authorization decision.
	calls := 0
	_, err = c.roomMemberships.addMember(ctx, manager.Id, KindChannel, room.Id, bot.User.Id, false, func() (bool, error) {
		calls++
		if calls > 2 {
			return false, ErrPermissionDenied
		}
		if calls == 2 {
			_, err := c.RoomCommands().UpdateRoom(ctx, RoomUpdateInput{
				ActorID: roomManagerID, RoomID: room.Id, Description: new("concurrent change"),
			})
			return false, err
		}
		return false, c.RoomCommands().authorizeMembershipChange(ctx, input, true)
	})
	require.ErrorIs(t, err, ErrPermissionDenied)
	require.Equal(t, 3, calls, "authorization must be repeated after OCC conflict")
	joined, err := c.RoomMembershipExists(ctx, KindChannel, bot.User.Id, room.Id)
	require.NoError(t, err)
	require.False(t, joined)
}

func TestRoomRemovalRejectsUniversalChangeDuringRetry(t *testing.T) {
	c, _ := setupTestCore(t)
	ctx := testContext(t)
	moderator, err := c.CreateUser(ctx, SystemActorID, "removal-race-moderator", "Moderator", "password")
	require.NoError(t, err)
	target, err := c.CreateUser(ctx, SystemActorID, "removal-race-target", "Target", "password")
	require.NoError(t, err)
	room, err := c.CreateRoom(ctx, SystemActorID, KindChannel, "", "removal-race", "")
	require.NoError(t, err)
	roomManagerID := newRoomManagerForTest(t, ctx, c, "removal-race-room-manager", room.Id)
	require.NoError(t, c.GrantUserPermission(ctx, SystemActorID, roomManagerID, PermServerManage))
	_, err = c.JoinRoom(ctx, target.Id, KindChannel, target.Id, room.Id)
	require.NoError(t, err)

	calls := 0
	err = c.roomMemberships.removeUserWithoutSuspension(ctx, moderator.Id, KindChannel, room.Id, target.Id, "test removal", nil, func() error {
		calls++
		if calls == 2 {
			universal := true
			_, err := c.RoomCommands().UpdateRoom(ctx, RoomUpdateInput{ActorID: roomManagerID, RoomID: room.Id, Universal: &universal})
			return err
		}
		return nil
	})
	require.ErrorIs(t, err, ErrInvalidArgument)
	require.Equal(t, 2, calls)
	require.True(t, c.roomModel.hasExplicitRoomMembership(room.Id, target.Id))
}

func TestAccountMembershipManagerOverridesJoinPermission(t *testing.T) {
	for _, authority := range []Permission{PermUserManageAccounts, PermRoomManage} {
		for _, botTarget := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s/bot=%t", authority, botTarget), func(t *testing.T) {
				c, _ := setupTestCore(t)
				ctx := testContext(t)
				manager, err := c.CreateUser(ctx, SystemActorID, "account-manager", "Manager", "password")
				require.NoError(t, err)
				owner, err := c.CreateUser(ctx, SystemActorID, "account-owner", "Owner", "password")
				require.NoError(t, err)
				target := owner
				if botTarget {
					allowBotCreation(t, ctx, c, owner.Id)
					bot, err := c.CreateBot(ctx, owner.Id, "managed_account_bot", "Bot")
					require.NoError(t, err)
					target = bot.User
				}
				room, err := c.CreateRoom(ctx, SystemActorID, KindChannel, "", "managed-membership", "")
				require.NoError(t, err)
				require.NoError(t, c.DenyRoomPermission(ctx, SystemActorID, room.Id, RoleEveryone, PermRoomJoin))
				input := RoomUserInput{ActorID: manager.Id, RoomID: room.Id, UserID: target.Id}
				_, err = c.RoomCommands().AddMember(ctx, input)
				require.ErrorIs(t, err, ErrPermissionDenied)
				if authority == PermRoomManage {
					require.NoError(t, c.GrantUserRoomPermission(ctx, SystemActorID, room.Id, manager.Id, authority))
				} else {
					require.NoError(t, c.GrantUserPermission(ctx, SystemActorID, manager.Id, authority))
				}
				_, err = c.RoomCommands().AddMember(ctx, input)
				require.NoError(t, err, "management authority overrides the target's missing room.join")
				addEvents, _, err := c.EventPublisher.SubjectEvents(ctx, evtstream.RoomAggregate(room.Id).Subject(evtstream.EventRoomMemberAdded))
				require.NoError(t, err)
				require.Len(t, addEvents, 1)
				require.Equal(t, manager.Id, addEvents[0].GetActorId(), "EVT must identify the manager who overrides room.join")
				require.Equal(t, target.Id, addEvents[0].GetRoomMemberAdded().GetUserId())

				allowed, err := c.authorization.CanJoinRoomAt(ctx, target.Id, KindChannel, room.Id)
				require.NoError(t, err)
				require.False(t, allowed, "adding membership must not change permission grants")
				members, err := c.roomMemberships.GetRoomMemberReferencesForLookup(ctx, manager.Id, room.Id, []string{target.Id})
				require.NoError(t, err)
				require.Len(t, members, 1, "account managers need not join to inspect membership")
				if authority == PermRoomManage {
					otherRoom, err := c.CreateRoom(ctx, SystemActorID, KindChannel, "", "other-membership", "")
					require.NoError(t, err)
					_, err = c.RoomCommands().AddMember(ctx, RoomUserInput{ActorID: manager.Id, RoomID: otherRoom.Id, UserID: target.Id})
					require.ErrorIs(t, err, ErrPermissionDenied, "room management is scoped to its room")
				}
				_, err = c.ArchiveRoom(ctx, SystemActorID, KindChannel, room.Id)
				require.NoError(t, err)
				_, err = c.RoomCommands().RemoveMember(ctx, input)
				require.NoError(t, err)
				removeEvents, _, err := c.EventPublisher.SubjectEvents(ctx, evtstream.RoomAggregate(room.Id).Subject(evtstream.EventRoomMemberRemoved))
				require.NoError(t, err)
				require.Len(t, removeEvents, 1)
				require.Equal(t, manager.Id, removeEvents[0].GetActorId(), "EVT must identify the manager who removes the account")
				require.Equal(t, target.Id, removeEvents[0].GetRoomMemberRemoved().GetUserId())

				_, err = c.RoomCommands().AddMember(ctx, input)
				require.ErrorIs(t, err, ErrRoomArchived)
				_, err = c.UnarchiveRoom(ctx, SystemActorID, KindChannel, room.Id)
				require.NoError(t, err)
				_, err = c.RoomCommands().AddMember(ctx, input)
				require.NoError(t, err)
				_, err = c.roomMemberships.BanMember(ctx, SystemActorID, KindChannel, room.Id, target.Id, "test", nil)
				require.NoError(t, err)
				_, err = c.RoomCommands().AddMember(ctx, input)
				require.ErrorIs(t, err, ErrPermissionDenied, "a join override must not override a ban")
			})
		}
	}
}

func requireCreatorDecisions(t *testing.T, ctx context.Context, c *ChattoCore, roomID, actorID string, want DecisionKind) {
	t.Helper()
	for _, perm := range []Permission{PermRoomManage, PermRoomInvite} {
		got, err := c.GetUserExplicitRoomOverride(ctx, roomID, actorID, perm)
		require.NoError(t, err)
		require.Equal(t, want, got, "direct %s", perm)
	}
}

func TestGroupedRoomCreatorPermissions(t *testing.T) {
	c, _ := setupTestCore(t)
	ctx := testContext(t)
	creator := mustCreateUser(t, ctx, c, SystemActorID, "creator", "Creator", "password123")
	other := mustCreateUser(t, ctx, c, SystemActorID, "peer", "Peer", "password123")
	groupID := seedLobbyID(t, c)
	require.NoError(t, c.GrantUserGroupPermission(ctx, SystemActorID, groupID, creator.Id, PermRoomCreate))
	sibling := mustCreateRoom(t, ctx, c, SystemActorID, KindChannel, groupID, "sibling", "")
	_, err := c.CreateServerRole(ctx, SystemActorID, "restricted", "Restricted", "")
	require.NoError(t, err)
	require.NoError(t, c.AssignServerRole(ctx, SystemActorID, creator.Id, "restricted"))
	check := func(userID, roomID string, perm Permission, want bool) {
		t.Helper()
		got, err := c.PermResolver().HasRoomPermission(ctx, userID, KindChannel, roomID, perm)
		require.NoError(t, err)
		require.Equal(t, want, got, "effective %s", perm)
	}
	for _, private := range []bool{false, true} {
		room, err := c.RoomCommands().CreateRoom(ctx, RoomCreateInput{ActorID: creator.Id, GroupID: groupID, Name: "project", Private: private})
		require.NoError(t, err)
		requireCreatorDecisions(t, ctx, c, room.Id, creator.Id, DecisionAllow)
		requireCreatorDecisions(t, ctx, c, room.Id, other.Id, DecisionNone)
		requireCreatorDecisions(t, ctx, c, sibling.Id, creator.Id, DecisionNone)
		for _, perm := range []Permission{PermRoomManage, PermRoomInvite} {
			check(creator.Id, room.Id, perm, true)
			check(other.Id, room.Id, perm, false)
			check(creator.Id, sibling.Id, perm, false)
			group, err := c.GetUserExplicitGroupOverride(ctx, groupID, creator.Id, perm)
			require.NoError(t, err)
			require.Equal(t, DecisionNone, group)
		}
		check(creator.Id, room.Id, PermRoomMemberRemove, false)
		require.NoError(t, c.DenyRoomPermission(ctx, SystemActorID, room.Id, "restricted", PermRoomManage))
		check(creator.Id, room.Id, PermRoomManage, false)
		requireCreatorDecisions(t, ctx, c, room.Id, creator.Id, DecisionAllow)
		require.NoError(t, c.ClearRoomPermissionState(ctx, SystemActorID, room.Id, "restricted", PermRoomManage))
		if !private {
			_, err = c.RoomInvitations().Create(ctx, creator.Id, room.Id, other.Id, false)
			require.ErrorIs(t, err, ErrPermissionDenied)
			_, err = c.JoinRoom(ctx, creator.Id, KindChannel, creator.Id, room.Id)
			require.NoError(t, err)
		}
		invitation, err := c.RoomInvitations().Create(ctx, creator.Id, room.Id, other.Id, false)
		require.NoError(t, err)
		require.NoError(t, c.ClearUserRoomPermissionState(ctx, SystemActorID, room.Id, creator.Id, PermRoomInvite))
		check(creator.Id, room.Id, PermRoomInvite, false)
		check(creator.Id, room.Id, PermRoomManage, true)
		_, err = c.RoomInvitations().Respond(ctx, other.Id, invitation.ID, true)
		require.ErrorIs(t, err, ErrPermissionDenied)
		require.NoError(t, c.ClearUserRoomPermissionState(ctx, SystemActorID, room.Id, creator.Id, PermRoomManage))
		check(creator.Id, room.Id, PermRoomManage, false)
		requireCreatorDecisions(t, ctx, c, room.Id, creator.Id, DecisionNone)
	}
	allowBotCreation(t, ctx, c, creator.Id)
	bot, err := c.CreateBot(ctx, creator.Id, "creator_bot", "Bot")
	require.NoError(t, err)
	require.NoError(t, c.GrantUserGroupPermission(ctx, SystemActorID, groupID, bot.User.Id, PermRoomCreate))
	room, err := c.RoomCommands().CreateRoom(ctx, RoomCreateInput{ActorID: bot.User.Id, GroupID: groupID, Name: "bot project"})
	require.NoError(t, err)
	requireCreatorDecisions(t, ctx, c, room.Id, bot.User.Id, DecisionAllow)
	requireCreatorDecisions(t, ctx, c, room.Id, creator.Id, DecisionNone)
	check(bot.User.Id, room.Id, PermRoomManage, false)
	check(bot.User.Id, room.Id, PermRoomInvite, false)

	// The bot's server.manage grant is also capped by its owner's permissions.
	require.NoError(t, c.GrantUserRoomPermission(ctx, SystemActorID, room.Id, creator.Id, PermRoomManage))
	check(bot.User.Id, room.Id, PermRoomManage, true)
	require.NoError(t, c.GrantUserPermission(ctx, SystemActorID, bot.User.Id, PermServerManage))
	_, err = c.RoomCommands().CreateRoom(ctx, RoomCreateInput{ActorID: bot.User.Id, GroupID: groupID, Name: "bot universal", Universal: true})
	require.ErrorIs(t, err, ErrPermissionDenied)
	enable := RoomUpdateInput{ActorID: bot.User.Id, RoomID: room.Id, Universal: new(true)}
	_, err = c.RoomCommands().UpdateRoom(ctx, enable)
	require.ErrorIs(t, err, ErrPermissionDenied)
	require.NoError(t, c.GrantUserPermission(ctx, SystemActorID, creator.Id, PermServerManage))
	_, err = c.RoomCommands().UpdateRoom(ctx, enable)
	require.NoError(t, err)

	require.NoError(t, c.ClearUserPermissionState(ctx, SystemActorID, creator.Id, PermServerManage))
	_, err = c.RoomCommands().UpdateRoom(ctx, RoomUpdateInput{ActorID: bot.User.Id, RoomID: room.Id, Universal: new(false)})
	require.ErrorIs(t, err, ErrPermissionDenied)
}
