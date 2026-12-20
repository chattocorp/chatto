package core

import (
	"context"
	"sync"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/chattocorp/chatto/cli/internal/evtstream"
	evtv1 "github.com/chattocorp/chatto/cli/internal/pb/chatto/core/evt/v1"
	"github.com/chattocorp/chatto/cli/internal/testutil"
)

// TestConversations covers ADR-134: a private room without a room group is a
// conversation. The DM permission controls its creation, and it stays without
// a group until a manager moves it into one.
func TestConversations(t *testing.T) {
	c, _ := setupTestCore(t)
	commands := c.RoomCommands()
	lobbyID := seedLobbyID(t, c)
	member := mustCreateUser(t, testContext(t), c, SystemActorID, "conversation-member", "Member", "password123")

	createConversation := func(ctx context.Context, actorID string) (string, error) {
		room, err := commands.CreateRoom(ctx, RoomCreateInput{ActorID: actorID, Private: true})
		if err != nil {
			return "", err
		}
		return room.GetId(), nil
	}

	t.Run("a member who can start DMs creates a conversation without a group", func(t *testing.T) {
		ctx := testContext(t)
		roomID, err := createConversation(ctx, member.Id)
		require.NoError(t, err)
		room, err := c.GetRoom(ctx, KindChannel, roomID)
		require.NoError(t, err)
		require.True(t, room.Private)
		require.Empty(t, room.GetGroupId())
		isMember, err := c.RoomMembershipExists(ctx, KindChannel, member.Id, roomID)
		require.NoError(t, err)
		require.True(t, isMember)

		// The boot repair leaves the conversation without a group.
		require.NoError(t, c.ensureChannelRoomsAreInAGroup(ctx))
		room, err = c.GetRoom(ctx, KindChannel, roomID)
		require.NoError(t, err)
		require.Empty(t, room.GetGroupId())
	})

	t.Run("only a move into a group enables naming", func(t *testing.T) {
		ctx := testContext(t)
		_, err := commands.CreateRoom(ctx, RoomCreateInput{ActorID: member.Id, Private: true, Name: "Friends"})
		require.ErrorIs(t, err, ErrInvalidArgument)
		roomID, err := createConversation(ctx, member.Id)
		require.NoError(t, err)
		managerID := newRoomManagerForTest(t, ctx, c, "conversation-name-manager", roomID)
		rename := RoomUpdateInput{ActorID: managerID, RoomID: roomID, Name: new("Friends")}
		_, err = commands.UpdateRoom(ctx, rename)
		require.ErrorIs(t, err, ErrInvalidArgument)
		err = c.ImportHistoricalRoomChange(ctx, HistoricalRoomChange{
			RoomID: roomID, OperationKey: "conversation-rename", Kind: "name", Value: "Friends",
		})
		require.ErrorIs(t, err, ErrInvalidArgument)
		room, err := commands.UpdateRoom(ctx, RoomUpdateInput{ActorID: managerID, RoomID: roomID, Description: new("Weekend")})
		require.NoError(t, err)
		require.Empty(t, room.Name)
		require.NoError(t, c.GrantUserGroupPermission(ctx, SystemActorID, lobbyID, managerID, PermRoomManage))
		_, err = c.roomLayout.AdminMoveRoomToGroup(ctx, managerID, roomID, lobbyID)
		require.NoError(t, err)
		room, err = commands.UpdateRoom(ctx, rename)
		require.NoError(t, err)
		require.Equal(t, "Friends", room.Name)
	})

	t.Run("the last departure archives once and does not name a remover", func(t *testing.T) {
		ctx := testContext(t)
		roomID, err := createConversation(ctx, member.Id)
		require.NoError(t, err)
		require.NoError(t, commands.LeaveRoom(ctx, RoomIDInput{ActorID: member.Id, RoomID: roomID}))
		room, err := c.GetRoom(ctx, KindChannel, roomID)
		require.NoError(t, err)
		require.True(t, room.Archived)
		require.Empty(t, c.roomModel.explicitRoomMemberIDs(roomID))
		require.NoError(t, commands.LeaveRoom(ctx, RoomIDInput{ActorID: member.Id, RoomID: roomID}))
		leaves, _, err := c.EventPublisher.SubjectEvents(ctx, evtstream.RoomAggregate(roomID).Subject(evtstream.EventUserLeftRoom))
		require.NoError(t, err)
		require.Len(t, leaves, 1)
		require.Equal(t, member.Id, leaves[0].GetActorId())
		require.NotNil(t, leaves[0].GetUserLeftRoom())
		archives, _, err := c.EventPublisher.SubjectEvents(ctx, evtstream.RoomAggregate(roomID).Subject(evtstream.EventRoomArchived))
		require.NoError(t, err)
		require.Len(t, archives, 1)
		require.Equal(t, SystemActorID, archives[0].GetActorId())
	})

	t.Run("leaving a private room after a move into a group keeps it active", func(t *testing.T) {
		ctx := testContext(t)
		roomID, err := createConversation(ctx, member.Id)
		require.NoError(t, err)
		require.NoError(t, c.roomLayout.MoveRoomToGroup(ctx, SystemActorID, roomID, lobbyID))
		require.NoError(t, commands.LeaveRoom(ctx, RoomIDInput{ActorID: member.Id, RoomID: roomID}))
		room, err := c.GetRoom(ctx, KindChannel, roomID)
		require.NoError(t, err)
		require.False(t, room.Archived)
	})

	t.Run("deleting the last member's account archives the conversation", func(t *testing.T) {
		ctx := testContext(t)
		user := mustCreateUser(t, ctx, c, SystemActorID, "last-member", "Last member", "password123")
		roomID, err := createConversation(ctx, user.Id)
		require.NoError(t, err)
		require.NoError(t, c.DeleteUser(ctx, user.Id, user.Id))
		room, err := c.GetRoom(ctx, KindChannel, roomID)
		require.NoError(t, err)
		require.True(t, room.Archived)
	})

	t.Run("removing the last member archives only the empty conversation", func(t *testing.T) {
		ctx := testContext(t)
		roomID, err := createConversation(ctx, member.Id)
		require.NoError(t, err)
		guest := mustCreateUser(t, ctx, c, SystemActorID, "remaining-peer", "Guest", "password123")
		_, err = c.AddMember(ctx, SystemActorID, KindChannel, roomID, guest.Id)
		require.NoError(t, err)
		require.NoError(t, commands.LeaveRoom(ctx, RoomIDInput{ActorID: member.Id, RoomID: roomID}))
		room, err := c.GetRoom(ctx, KindChannel, roomID)
		require.NoError(t, err)
		require.False(t, room.Archived)

		managerID := newRoomManagerForTest(t, ctx, c, "last-member-manager", roomID)
		removed, err := commands.RemoveMember(ctx, RoomUserInput{ActorID: managerID, RoomID: roomID, UserID: guest.Id})
		require.NoError(t, err)
		require.True(t, removed)
		room, err = c.GetRoom(ctx, KindChannel, roomID)
		require.NoError(t, err)
		require.True(t, room.Archived)
	})

	t.Run("members can remove and re-add the creator but cannot suspend", func(t *testing.T) {
		ctx := testContext(t)
		roomID, err := createConversation(ctx, member.Id)
		require.NoError(t, err)
		guest := mustCreateUser(t, ctx, c, SystemActorID, "conversation-peer", "Peer", "password123")
		removeCreator := RoomUserInput{ActorID: guest.Id, RoomID: roomID, UserID: member.Id}
		_, err = commands.RemoveMember(ctx, removeCreator)
		require.ErrorIs(t, err, ErrPermissionDenied)
		_, err = commands.AddMember(ctx, RoomUserInput{ActorID: member.Id, RoomID: roomID, UserID: guest.Id})
		require.NoError(t, err)
		_, err = commands.RemoveMember(ctx, RoomUserInput{ActorID: guest.Id, RoomID: roomID, UserID: guest.Id})
		require.ErrorIs(t, err, ErrPermissionDenied)
		err = commands.RemoveUser(ctx, RoomRemoveUserInput{ActorID: guest.Id, RoomID: roomID, UserID: member.Id, Reason: "Test", Suspension: true})
		require.ErrorIs(t, err, ErrPermissionDenied)
		removed, err := commands.RemoveMember(ctx, removeCreator)
		require.NoError(t, err)
		require.True(t, removed)
		for _, userID := range []string{member.Id, NewUserID()} {
			removed, err := commands.RemoveMember(ctx, RoomUserInput{ActorID: guest.Id, RoomID: roomID, UserID: userID})
			require.NoError(t, err)
			require.False(t, removed)
		}
		leaves, _, err := c.EventPublisher.SubjectEvents(ctx, evtstream.RoomAggregate(roomID).Subject(evtstream.EventUserLeftRoom))
		require.NoError(t, err)
		require.Empty(t, leaves)
		removals, _, err := c.EventPublisher.SubjectEvents(ctx, evtstream.RoomAggregate(roomID).Subject(evtstream.EventRoomMemberRemoved))
		require.NoError(t, err)
		require.Len(t, removals, 1)
		left, ok := RoomDepartureOf(removals[0])
		require.True(t, ok)
		require.Equal(t, RoomDeparture{RoomID: roomID, UserID: member.Id, RemovedByUserID: guest.Id}, left)
		_, err = commands.RemoveMember(ctx, RoomUserInput{ActorID: member.Id, RoomID: roomID, UserID: guest.Id})
		require.ErrorIs(t, err, ErrPermissionDenied)
		_, err = commands.AddMember(ctx, removeCreator)
		require.NoError(t, err)

		managerID := newRoomManagerForTest(t, ctx, c, "conversation-move-manager", roomID)
		require.NoError(t, c.GrantUserGroupPermission(ctx, SystemActorID, lobbyID, managerID, PermRoomManage))
		_, err = c.roomLayout.AdminMoveRoomToGroup(ctx, managerID, roomID, lobbyID)
		require.NoError(t, err)
		_, err = commands.RemoveMember(ctx, removeCreator)
		require.ErrorIs(t, err, ErrPermissionDenied)
	})

	t.Run("archived conversations do not allow removal by peers", func(t *testing.T) {
		ctx := testContext(t)
		roomID, err := createConversation(ctx, member.Id)
		require.NoError(t, err)
		guest := mustCreateUser(t, ctx, c, SystemActorID, "archived-peer", "Peer", "password123")
		_, err = c.AddMember(ctx, SystemActorID, KindChannel, roomID, guest.Id)
		require.NoError(t, err)
		_, err = c.ArchiveRoom(ctx, SystemActorID, KindChannel, roomID)
		require.NoError(t, err)
		_, err = commands.AddMember(ctx, RoomUserInput{ActorID: member.Id, RoomID: roomID, UserID: guest.Id})
		require.Error(t, err)
		_, err = commands.RemoveMember(ctx, RoomUserInput{ActorID: member.Id, RoomID: roomID, UserID: guest.Id})
		require.ErrorIs(t, err, ErrPermissionDenied)
		require.NoError(t, commands.LeaveRoom(ctx, RoomIDInput{ActorID: member.Id, RoomID: roomID}))
		require.NoError(t, commands.LeaveRoom(ctx, RoomIDInput{ActorID: guest.Id, RoomID: roomID}))
		archives, _, err := c.EventPublisher.SubjectEvents(ctx, evtstream.RoomAggregate(roomID).Subject(evtstream.EventRoomArchived))
		require.NoError(t, err)
		require.Len(t, archives, 1, "an archived conversation must not be archived again")
	})

	t.Run("a public room needs a group", func(t *testing.T) {
		ctx := testContext(t)
		_, err := commands.CreateRoom(ctx, RoomCreateInput{ActorID: member.Id, Name: "Open room"})
		require.ErrorIs(t, err, ErrInvalidArgument)
	})

	t.Run("a private room in a group still needs room.create", func(t *testing.T) {
		ctx := testContext(t)
		_, err := commands.CreateRoom(ctx, RoomCreateInput{ActorID: member.Id, GroupID: lobbyID, Private: true})
		require.ErrorIs(t, err, ErrPermissionDenied)
	})

	t.Run("without the DM permission, no conversation", func(t *testing.T) {
		ctx := testContext(t)
		blocked := mustCreateUser(t, ctx, c, SystemActorID, "conversation-blocked", "Blocked", "password123")
		_, err := c.CreateServerRole(ctx, SystemActorID, "conversation-blocked-role", "Blocked", "")
		require.NoError(t, err)
		require.NoError(t, c.DenyServerPermission(ctx, SystemActorID, "conversation-blocked-role", PermMessagePost))
		require.NoError(t, c.AssignServerRole(ctx, SystemActorID, blocked.Id, "conversation-blocked-role"))
		_, err = createConversation(ctx, blocked.Id)
		require.ErrorIs(t, err, ErrPermissionDenied)
	})

	t.Run("bots cannot create conversations or remove members as peers", func(t *testing.T) {
		ctx := testContext(t)
		allowBotCreation(t, ctx, c, member.Id)
		bot, err := c.CreateBot(ctx, member.Id, "conversation_bot", "Bot")
		require.NoError(t, err)
		_, err = createConversation(ctx, bot.User.GetId())
		require.ErrorIs(t, err, ErrPermissionDenied)

		roomID, err := createConversation(ctx, member.Id)
		require.NoError(t, err)
		_, err = c.AddMember(ctx, SystemActorID, KindChannel, roomID, bot.User.Id)
		require.NoError(t, err)
		_, err = commands.RemoveMember(ctx, RoomUserInput{ActorID: bot.User.Id, RoomID: roomID, UserID: member.Id})
		require.ErrorIs(t, err, ErrPermissionDenied)
	})

	t.Run("members of a conversation can add people unless room.invite is denied", func(t *testing.T) {
		ctx := testContext(t)
		roomID, err := createConversation(ctx, member.Id)
		require.NoError(t, err)
		guest := mustCreateUser(t, ctx, c, SystemActorID, "conversation-guest", "Guest", "password123")
		_, err = commands.AddMember(ctx, RoomUserInput{ActorID: member.Id, RoomID: roomID, UserID: guest.Id})
		require.NoError(t, err)

		second := mustCreateUser(t, ctx, c, SystemActorID, "conversation-second", "Second", "password123")
		require.NoError(t, c.DenyUserRoomPermission(ctx, SystemActorID, roomID, member.Id, PermRoomInvite))
		_, err = commands.AddMember(ctx, RoomUserInput{ActorID: member.Id, RoomID: roomID, UserID: second.Id})
		require.ErrorIs(t, err, ErrPermissionDenied)

		// A private room in a group keeps the normal rule: room.invite needs an allow.
		require.NoError(t, c.GrantGroupPermission(ctx, SystemActorID, lobbyID, RoleEveryone, PermRoomCreate))
		grouped, err := commands.CreateRoom(ctx, RoomCreateInput{ActorID: member.Id, GroupID: lobbyID, Private: true})
		require.NoError(t, err)
		for _, perm := range []Permission{PermRoomInvite, PermRoomManage} {
			require.NoError(t, c.ClearUserRoomPermissionState(ctx, SystemActorID, grouped.Id, member.Id, perm))
		}
		_, err = c.roomInvitations.Create(ctx, member.Id, grouped.GetId(), second.Id, false)
		require.ErrorIs(t, err, ErrPermissionDenied)
		require.NoError(t, c.GrantUserRoomPermission(ctx, SystemActorID, grouped.Id, member.Id, PermRoomInvite))
		_, err = commands.AddMember(ctx, RoomUserInput{ActorID: member.Id, RoomID: grouped.Id, UserID: second.Id})
		require.ErrorIs(t, err, ErrPermissionDenied)
	})

	t.Run("an admin without privileged mode can add people as a member", func(t *testing.T) {
		ctx := testContext(t)
		admin := mustCreateUser(t, ctx, c, SystemActorID, "conversation-admin", "Admin", "password123")
		require.NoError(t, c.AssignServerRole(ctx, SystemActorID, admin.Id, RoleAdmin))
		roomID, err := createConversation(ctx, admin.Id)
		require.NoError(t, err)
		guest := mustCreateUser(t, ctx, c, SystemActorID, "conversation-admin-guest", "Admin Guest", "password123")
		// Participant adds resolve without privileged mode. The admin grant of
		// room.invite needs it, but that is not a deny decision.
		_, err = commands.AddMember(withPrivilegedModeEvaluation(ctx, admin.Id, false), RoomUserInput{ActorID: admin.Id, RoomID: roomID, UserID: guest.Id})
		require.NoError(t, err)

		// An explicit deny still blocks the admin.
		other := mustCreateUser(t, ctx, c, SystemActorID, "conversation-admin-other", "Admin Other", "password123")
		require.NoError(t, c.DenyUserRoomPermission(ctx, SystemActorID, roomID, admin.Id, PermRoomInvite))
		_, err = commands.AddMember(withPrivilegedModeEvaluation(ctx, admin.Id, false), RoomUserInput{ActorID: admin.Id, RoomID: roomID, UserID: other.Id})
		require.ErrorIs(t, err, ErrPermissionDenied)
	})

	t.Run("moving into a group needs room.manage in the room and the group", func(t *testing.T) {
		ctx := testContext(t)
		roomID, err := createConversation(ctx, member.Id)
		require.NoError(t, err)
		requireCreatorDecisions(t, ctx, c, roomID, member.Id, DecisionNone)
		groupManager := mustCreateUser(t, ctx, c, SystemActorID, "conversation-group-manager", "Group Manager", "password123")
		require.NoError(t, c.GrantUserGroupPermission(ctx, SystemActorID, lobbyID, groupManager.Id, PermRoomManage))

		_, err = c.roomLayout.AdminMoveRoomToGroup(ctx, groupManager.Id, roomID, lobbyID)
		require.ErrorIs(t, err, ErrPermissionDenied, "group authority alone cannot take a conversation")

		require.NoError(t, c.GrantUserRoomPermission(ctx, SystemActorID, roomID, groupManager.Id, PermRoomManage))
		room, err := c.roomLayout.AdminMoveRoomToGroup(ctx, groupManager.Id, roomID, lobbyID)
		require.NoError(t, err)
		requireCreatorDecisions(t, ctx, c, roomID, member.Id, DecisionNone)
		require.Equal(t, lobbyID, room.GetGroupId())
		require.True(t, room.Private)
	})
}

func TestConversationLastMembersLeaveAcrossReplicas(t *testing.T) {
	ns, _ := testutil.StartNATS(t)
	first := startReplica(t, ns, testCoreConfig())
	ctx := testContext(t)
	a := mustCreateUser(t, ctx, first, SystemActorID, "first-member", "First", "password123")
	b := mustCreateUser(t, ctx, first, SystemActorID, "second-member", "Second", "password123")
	room, err := first.RoomCommands().CreateRoom(ctx, RoomCreateInput{ActorID: a.Id, Private: true})
	require.NoError(t, err)
	_, err = first.AddMember(ctx, SystemActorID, KindChannel, room.Id, b.Id)
	require.NoError(t, err)
	second := startReplica(t, ns, first.config)

	var wg sync.WaitGroup
	var firstErr, secondErr error
	wg.Go(func() {
		firstErr = first.RoomCommands().LeaveRoom(ctx, RoomIDInput{ActorID: a.Id, RoomID: room.Id})
	})
	wg.Go(func() {
		secondErr = second.RoomCommands().LeaveRoom(ctx, RoomIDInput{ActorID: b.Id, RoomID: room.Id})
	})
	wg.Wait()
	require.NoError(t, firstErr)
	require.NoError(t, secondErr)

	replayed := startReplica(t, ns, first.config)
	got, err := replayed.GetRoom(ctx, KindChannel, room.Id)
	require.NoError(t, err)
	require.True(t, got.Archived)
	require.Empty(t, replayed.roomModel.explicitRoomMemberIDs(room.Id))
	archives, _, err := replayed.EventPublisher.SubjectEvents(ctx, evtstream.RoomAggregate(room.Id).Subject(evtstream.EventRoomArchived))
	require.NoError(t, err)
	require.Len(t, archives, 1)
}

// TestConversationRootMessagesUseDirectMessagePolicy covers ADR-134 and
// FDR-012: root messages in a conversation use the Direct messages policy, as
// in a DM. A private room in a room group keeps the Room messages policy.
func TestConversationRootMessagesUseDirectMessagePolicy(t *testing.T) {
	c, _ := setupTestCore(t)
	ctx := testContext(t)
	commands := c.RoomCommands()
	lobbyID := seedLobbyID(t, c)
	author := mustCreateUser(t, ctx, c, SystemActorID, "conversation-notify-author", "Author", "password123")
	recipient := mustCreateUser(t, ctx, c, SystemActorID, "conversation-notify-recipient", "Recipient", "password123")

	conversation, err := commands.CreateRoom(ctx, RoomCreateInput{ActorID: author.Id, Private: true})
	require.NoError(t, err)
	require.NoError(t, c.GrantGroupPermission(ctx, SystemActorID, lobbyID, RoleEveryone, PermRoomCreate))
	grouped, err := commands.CreateRoom(ctx, RoomCreateInput{ActorID: author.Id, GroupID: lobbyID, Private: true})
	require.NoError(t, err)
	history, err := c.PostMessage(ctx, KindChannel, conversation.Id, author.Id, "earlier history", nil, "", "", nil, false)
	require.NoError(t, err)
	_, err = commands.AddMember(ctx, RoomUserInput{ActorID: author.Id, RoomID: conversation.Id, UserID: recipient.Id, IncludeHistory: true})
	require.NoError(t, err)
	readable, err := c.CanReadMessage(ctx, recipient.Id, KindChannel, conversation.Id, history.Id)
	require.NoError(t, err)
	require.True(t, readable)
	_, err = c.AddMember(ctx, SystemActorID, KindChannel, grouped.Id, recipient.Id)
	require.NoError(t, err)
	require.NoError(t, c.notificationMaterializer.WaitCurrent(ctx))
	require.Empty(t, testNotificationOccurrences(t, c, recipient.Id))
	badge, err := c.HasUnread(ctx, KindChannel, recipient.Id, conversation.Id)
	require.NoError(t, err)
	require.False(t, badge)
	// The Room messages row must not control conversations.
	_, err = c.NotificationPolicy().SetServerNotificationMode(ctx, recipient.Id, notificationTestSignalRoomMessage, evtv1.NotificationDeliveryMode_NOTIFICATION_DELIVERY_MODE_OFF)
	require.NoError(t, err)

	posted, err := c.PostMessage(ctx, KindChannel, conversation.GetId(), author.Id, "conversation root", nil, "", "", nil, false)
	require.NoError(t, err)
	_, err = c.PostMessage(ctx, KindChannel, grouped.GetId(), author.Id, "grouped root", nil, "", "", nil, false)
	require.NoError(t, err)
	require.NoError(t, c.notificationMaterializer.WaitCurrent(ctx))

	occurrences := testNotificationOccurrences(t, c, recipient.Id)
	require.Len(t, occurrences, 1)
	require.Equal(t, posted.GetId(), occurrences[0].GetSourceEventId())
	require.True(t, testOccurrenceHasKind(occurrences[0], notificationTestSignalDirectMessage))

	// With Direct messages set to Unread dot, a conversation message gives
	// only Badge attention.
	_, err = c.ReadState().MarkRoomAsRead(ctx, recipient.Id, conversation.GetId(), posted.GetId(), false)
	require.NoError(t, err)
	_, err = c.NotificationPolicy().SetServerNotificationMode(ctx, recipient.Id, notificationTestSignalDirectMessage, evtv1.NotificationDeliveryMode_NOTIFICATION_DELIVERY_MODE_UNREAD_BADGE)
	require.NoError(t, err)
	_, err = c.PostMessage(ctx, KindChannel, conversation.GetId(), author.Id, "badge only", nil, "", "", nil, false)
	require.NoError(t, err)
	require.NoError(t, c.notificationMaterializer.WaitCurrent(ctx))
	require.Len(t, testNotificationOccurrences(t, c, recipient.Id), 1)
	unread, err := c.HasUnread(ctx, KindChannel, recipient.Id, conversation.GetId())
	require.NoError(t, err)
	require.True(t, unread)
}

func TestConversationAddRequiresActiveHumanMembers(t *testing.T) {
	c, _ := setupTestCore(t)
	ctx := testContext(t)
	actor := createGenerationZeroPasswordUser(t, c, "participant")
	target := createGenerationZeroPasswordUser(t, c, "candidate")
	manager := createGenerationZeroPasswordUser(t, c, "accountmanager")
	require.NoError(t, c.GrantUserPermission(ctx, SystemActorID, manager, PermUserManageAccounts))
	room, err := c.RoomCommands().CreateRoom(ctx, RoomCreateInput{ActorID: actor, Private: true})
	require.NoError(t, err)
	reject := func(from, to, roomID string) {
		t.Helper()
		_, err := c.RoomCommands().AddMember(ctx, RoomUserInput{ActorID: from, UserID: to, RoomID: roomID})
		require.Error(t, err)
	}
	for _, id := range []string{actor, target} {
		require.NoError(t, c.GrantUserRoomPermission(ctx, SystemActorID, room.Id, id, PermRoomInvite))
	}
	reject(target, manager, room.Id)
	reject(actor, actor, room.Id)
	dm, _, err := c.FindOrCreateDM(ctx, actor, []string{manager})
	require.NoError(t, err)
	reject(actor, target, dm.Id)
	universal, err := c.CreateRoom(ctx, SystemActorID, KindChannel, "", "universal", "", WithUniversalRoom(true))
	require.NoError(t, err)
	reject(actor, target, universal.Id)
	allowBotCreation(t, ctx, c, manager)
	bot, err := c.CreateBot(ctx, manager, "another_bot", "Another Bot")
	require.NoError(t, err)
	reject(actor, bot.User.Id, room.Id)
	_, err = c.AddMember(ctx, SystemActorID, KindChannel, room.Id, bot.User.Id)
	require.NoError(t, err)
	require.NoError(t, c.GrantUserRoomPermission(ctx, SystemActorID, room.Id, bot.User.Id, PermRoomInvite))
	reject(bot.User.Id, target, room.Id)
	for _, id := range []string{actor, target} {
		require.NoError(t, c.SetUserDeactivated(ctx, manager, id, true))
		reject(actor, target, room.Id)
		require.NoError(t, c.SetUserDeactivated(ctx, manager, id, false))
	}
	require.NoError(t, c.DeleteUser(ctx, target, target))
	reject(actor, target, room.Id)
	require.NoError(t, c.DeleteUser(ctx, actor, actor))
	reject(actor, manager, room.Id)
}

func TestConversationAddReauthorizesAfterConflict(t *testing.T) {
	for _, change := range []string{"leave", "archive", "deny", "history", "move", "suspend", "suspend actor"} {
		t.Run(change, func(t *testing.T) {
			c, _ := setupTestCore(t)
			ctx := testContext(t)
			actor := createGenerationZeroPasswordUser(t, c, "participant")
			target := createGenerationZeroPasswordUser(t, c, "candidate")
			commands := c.RoomCommands()
			room, err := commands.CreateRoom(ctx, RoomCreateInput{ActorID: actor, Private: true})
			require.NoError(t, err)
			if change != "archive" {
				other := createGenerationZeroPasswordUser(t, c, "other")
				_, err = commands.AddMember(ctx, RoomUserInput{ActorID: actor, UserID: other, RoomID: room.Id})
				require.NoError(t, err)
			}
			input := RoomUserInput{ActorID: actor, RoomID: room.Id, UserID: target, IncludeHistory: change == "history"}
			calls := 0
			_, err = c.roomMemberships.addMember(ctx, actor, KindChannel, room.Id, target, input.IncludeHistory, func() (bool, error) {
				calls++
				switch calls {
				case 2:
					// Advance the room tail after catch-up to force an OCC retry.
					_, err := c.PostMessage(ctx, KindChannel, room.Id, actor, "conflict", nil, "", "", nil, false)
					require.NoError(t, err)
				case 3:
					switch change {
					case "leave", "archive":
						require.NoError(t, commands.LeaveRoom(ctx, RoomIDInput{ActorID: actor, RoomID: room.Id}))
					case "deny":
						require.NoError(t, c.DenyUserRoomPermission(ctx, SystemActorID, room.Id, actor, PermRoomInvite))
					case "history":
						require.NoError(t, c.DenyUserRoomPermission(ctx, SystemActorID, room.Id, actor, PermMessageRead))
					case "move":
						require.NoError(t, c.RoomLayout().MoveRoomToGroup(ctx, SystemActorID, room.Id, seedLobbyID(t, c)))
					case "suspend", "suspend actor":
						id := target
						if change == "suspend actor" {
							id = actor
						} else {
							_, err := commands.AddMember(ctx, input)
							require.NoError(t, err)
						}
						_, err := c.roomMemberships.BanMember(ctx, SystemActorID, KindChannel, room.Id, id, "reason", nil)
						require.NoError(t, err)
					}
				}
				return commands.authorizeMemberAdd(ctx, input)
			})
			require.GreaterOrEqual(t, calls, 3)
			require.Error(t, err)
			require.False(t, c.roomModel.hasExplicitRoomMembership(room.Id, target))
		})
	}
}

func TestConversationConcurrentAddsAndRejoin(t *testing.T) {
	ns, _ := testutil.StartNATS(t)
	c := startReplica(t, ns, testCoreConfig())
	ctx := testContext(t)
	actor := createGenerationZeroPasswordUser(t, c, "participant")
	target := createGenerationZeroPasswordUser(t, c, "candidate")
	room, err := c.RoomCommands().CreateRoom(ctx, RoomCreateInput{ActorID: actor, Private: true})
	require.NoError(t, err)
	old, err := c.PostMessage(ctx, KindChannel, room.Id, actor, "old", nil, "", "", nil, false)
	require.NoError(t, err)
	// A member who is also a manager still acts as a participant.
	require.NoError(t, c.GrantUserRoomPermission(ctx, SystemActorID, room.Id, actor, PermRoomManage))
	input := RoomUserInput{ActorID: actor, RoomID: room.Id, UserID: target}
	full := input
	full.IncludeHistory = true
	results := make(chan error, 2)
	for _, choice := range []RoomUserInput{input, full} {
		go func() {
			_, err := c.RoomCommands().AddMember(ctx, choice)
			results <- err
		}()
	}
	require.NoError(t, <-results)
	require.NoError(t, <-results)
	agg := evtstream.RoomAggregate(room.Id)
	joins, _, err := c.EventPublisher.SubjectEvents(ctx, agg.Subject(evtstream.EventUserJoinedRoom))
	require.NoError(t, err)
	var adds int
	for _, event := range joins {
		if event.GetActorId() != target {
			continue
		}
		adds++
		join := event.GetUserJoinedRoom()
		require.Equal(t, actor, join.GetAddedByUserId())
		require.Equal(t, join.GetHistoryCutoffSeq(), c.roomModel.roomHistoryCutoff(room.Id, target))
	}
	require.Equal(t, 1, adds)
	audits, _, err := c.EventPublisher.SubjectEvents(ctx, agg.Subject(evtstream.EventRoomMemberAdded))
	require.NoError(t, err)
	require.Empty(t, audits)
	for _, leave := range []bool{true, false} {
		if leave {
			require.NoError(t, c.RoomCommands().LeaveRoom(ctx, RoomIDInput{ActorID: target, RoomID: room.Id}))
		} else {
			removed, err := c.RoomCommands().RemoveMember(ctx, input)
			require.NoError(t, err)
			require.True(t, removed)
		}
		file := uploadRoomAttachment(t, c, ctx, actor, room.Id, "gap.png")
		gap, err := c.PostMessage(ctx, KindChannel, room.Id, actor, "gap", []string{file.Id}, "", "", nil, false)
		require.NoError(t, err)
		tail, err := c.EventPublisher.LastSubjectSeq(ctx, agg.AllEventsFilter())
		require.NoError(t, err)
		_, err = c.RoomCommands().AddMember(ctx, input)
		require.NoError(t, err)
		require.Equal(t, tail, c.roomModel.roomHistoryCutoff(room.Id, target))
		_, err = c.RoomCommands().AddMember(ctx, full)
		require.NoError(t, err)
		reply, err := c.PostMessage(ctx, KindChannel, room.Id, actor, "hidden reply", nil, gap.Id, "", nil, false)
		require.NoError(t, err)
		batch, err := c.RoomTimelineReads().BatchGetMessages(ctx, target, room.Id, []string{old.Id, gap.Id, reply.Id})
		require.NoError(t, err)
		require.Empty(t, batch.Events)
		files, err := c.ListRoomAttachments(ctx, ListRoomAttachmentsInput{ActorID: target, RoomID: room.Id})
		require.NoError(t, err)
		require.Empty(t, files.Items)
		canRead, err := c.CanReadRoomAsset(ctx, target, KindChannel, room.Id, file.Id)
		require.NoError(t, err)
		require.False(t, canRead)
		scope, err := c.MessageSearchReads().ResolveScope(ctx, MessageSearchScopeInput{ActorID: target, RoomID: room.Id})
		require.NoError(t, err)
		require.Contains(t, scope.RoomIDs, room.Id)
		var hits []MessageSearchHit
		for _, id := range []string{gap.Id, reply.Id} {
			body, _, ok := c.roomModel.latestBodyReference(id)
			require.True(t, ok)
			hits = append(hits, MessageSearchHit{MessageID: id, RoomID: room.Id, BodyEventID: body.BodyEventID})
		}
		results, err := c.MessageSearchReads().HydrateHits(ctx, target, scope, hits)
		require.NoError(t, err)
		require.Empty(t, results)
		page, err := c.RoomTimelineReads().GetRoomEvents(ctx, RoomTimelineEventsInput{ActorID: target, RoomID: room.Id, AfterSeq: new(uint64(0)), Limit: 20})
		require.NoError(t, err)
		require.Len(t, page.Page.Events, 1)
		require.Equal(t, actor, page.Page.Events[0].GetUserJoinedRoom().GetAddedByUserId())
	}
	replayed := startReplica(t, ns, c.config)
	require.NotZero(t, c.roomModel.roomHistoryCutoff(room.Id, target))
	require.Equal(t, c.roomModel.roomHistoryCutoff(room.Id, target), replayed.roomModel.roomHistoryCutoff(room.Id, target))
}

// TestDirectAddHistoryUsesGuardedTail verifies the EVT positions on both
// admission paths, including a concurrent root in the room being changed.
func TestDirectAddHistoryUsesGuardedTail(t *testing.T) {
	c, _ := setupTestCore(t)
	ctx := testContext(t)
	actor := createGenerationZeroPasswordUser(t, c, "participant")
	other, err := c.RoomCommands().CreateRoom(ctx, RoomCreateInput{ActorID: actor, Private: true})
	require.NoError(t, err)
	for _, path := range []string{"participant", "manager"} {
		t.Run(path, func(t *testing.T) {
			room, err := c.RoomCommands().CreateRoom(ctx, RoomCreateInput{ActorID: actor, Private: true})
			require.NoError(t, err)
			target := createGenerationZeroPasswordUser(t, c, "candidate"+path)
			input := RoomUserInput{ActorID: actor, RoomID: room.Id, UserID: target}
			if path == "manager" {
				input.ActorID = newRoomManagerForTest(t, ctx, c, "external-manager", room.Id)
			}
			agg := evtstream.RoomAggregate(room.Id)
			var before string
			var tail uint64
			calls := 0
			_, err = c.roomMemberships.addMember(ctx, input.ActorID, KindChannel, room.Id, target, false, func() (bool, error) {
				calls++
				switch calls {
				case 2:
					// This root invalidates the first room guard.
					post, err := c.PostMessage(ctx, KindChannel, room.Id, actor, "before retry", nil, "", "", nil, false)
					require.NoError(t, err)
					before = post.Id
					tail, err = c.EventPublisher.LastSubjectSeq(ctx, agg.AllEventsFilter())
					require.NoError(t, err)
				case 3:
					// A different room advances EVT without invalidating this guard.
					_, err := c.PostMessage(ctx, KindChannel, other.Id, actor, "unrelated", nil, "", "", nil, false)
					require.NoError(t, err)
				}
				return c.RoomCommands().authorizeMemberAdd(ctx, input)
			})
			require.NoError(t, err)
			require.Equal(t, 3, calls)
			joins, seq, err := c.EventPublisher.SubjectEvents(ctx, agg.Subject(evtstream.EventUserJoinedRoom))
			require.NoError(t, err)
			require.Greater(t, seq, tail+1)
			require.Equal(t, tail, joins[len(joins)-1].GetUserJoinedRoom().GetHistoryCutoffSeq())
			require.Equal(t, tail, c.roomModel.roomHistoryCutoff(room.Id, target))
			allowed, err := c.CanReadMessage(ctx, target, KindChannel, room.Id, before)
			require.NoError(t, err)
			require.False(t, allowed)
			page, err := c.RoomTimelineReads().GetRoomEvents(ctx, RoomTimelineEventsInput{ActorID: target, RoomID: room.Id, Limit: 10})
			require.NoError(t, err)
			require.Len(t, page.Page.Events, 1)
			require.Equal(t, target, page.Page.Events[0].ActorId)
			join := page.Page.Events[0].GetUserJoinedRoom()
			require.NotNil(t, join)
			if path == "manager" {
				require.Nil(t, join.AddedByUserId)
			} else {
				require.Equal(t, actor, join.GetAddedByUserId())
			}
		})
	}
}
