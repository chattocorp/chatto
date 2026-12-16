package core

import (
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
	ctx := testContext(t)
	commands := c.RoomCommands()
	lobbyID := seedLobbyID(t, c)
	member := mustCreateUser(t, ctx, c, SystemActorID, "conversation-member", "Member", "password123")

	createConversation := func(actorID string) (string, error) {
		room, err := commands.CreateRoom(ctx, RoomCreateInput{ActorID: actorID, Private: true})
		if err != nil {
			return "", err
		}
		return room.GetId(), nil
	}

	t.Run("a member who can start DMs creates a conversation without a group", func(t *testing.T) {
		roomID, err := createConversation(member.Id)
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
		_, err := commands.CreateRoom(ctx, RoomCreateInput{ActorID: member.Id, Private: true, Name: "Friends"})
		require.ErrorIs(t, err, ErrInvalidArgument)
		roomID, err := createConversation(member.Id)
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
		roomID, err := createConversation(member.Id)
		require.NoError(t, err)
		guest := mustCreateUser(t, ctx, c, SystemActorID, "pending-peer", "Guest", "password123")
		invite, err := c.roomInvitations.Create(ctx, member.Id, roomID, guest.Id, false)
		require.NoError(t, err)
		require.NoError(t, commands.LeaveRoom(ctx, RoomIDInput{ActorID: member.Id, RoomID: roomID}))
		room, err := c.GetRoom(ctx, KindChannel, roomID)
		require.NoError(t, err)
		require.True(t, room.Archived)
		require.Empty(t, c.roomModel.explicitRoomMemberIDs(roomID))
		_, err = c.roomInvitations.Respond(ctx, guest.Id, invite.ID, true)
		require.ErrorIs(t, err, ErrRoomArchived)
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
		roomID, err := createConversation(member.Id)
		require.NoError(t, err)
		require.NoError(t, c.roomLayout.MoveRoomToGroup(ctx, SystemActorID, roomID, lobbyID))
		require.NoError(t, commands.LeaveRoom(ctx, RoomIDInput{ActorID: member.Id, RoomID: roomID}))
		room, err := c.GetRoom(ctx, KindChannel, roomID)
		require.NoError(t, err)
		require.False(t, room.Archived)
	})

	t.Run("deleting the last member's account archives the conversation", func(t *testing.T) {
		user := mustCreateUser(t, ctx, c, SystemActorID, "last-member", "Last member", "password123")
		roomID, err := createConversation(user.Id)
		require.NoError(t, err)
		require.NoError(t, c.DeleteUser(ctx, user.Id, user.Id))
		room, err := c.GetRoom(ctx, KindChannel, roomID)
		require.NoError(t, err)
		require.True(t, room.Archived)
	})

	t.Run("removing the last member archives only the empty conversation", func(t *testing.T) {
		roomID, err := createConversation(member.Id)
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

	t.Run("members can remove even the creator but cannot suspend or add", func(t *testing.T) {
		roomID, err := createConversation(member.Id)
		require.NoError(t, err)
		guest := mustCreateUser(t, ctx, c, SystemActorID, "conversation-peer", "Peer", "password123")
		removeCreator := RoomUserInput{ActorID: guest.Id, RoomID: roomID, UserID: member.Id}
		invite, err := c.roomInvitations.Create(ctx, member.Id, roomID, guest.Id, false)
		require.NoError(t, err)
		_, err = commands.RemoveMember(ctx, removeCreator)
		require.ErrorIs(t, err, ErrPermissionDenied)
		_, err = c.roomInvitations.Respond(ctx, guest.Id, invite.ID, true)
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
		require.ErrorIs(t, err, ErrPermissionDenied)
		invite, err = c.roomInvitations.Create(ctx, guest.Id, roomID, member.Id, false)
		require.NoError(t, err)
		_, err = c.roomInvitations.Respond(ctx, member.Id, invite.ID, true)
		require.NoError(t, err)

		managerID := newRoomManagerForTest(t, ctx, c, "conversation-move-manager", roomID)
		require.NoError(t, c.GrantUserGroupPermission(ctx, SystemActorID, lobbyID, managerID, PermRoomManage))
		_, err = c.roomLayout.AdminMoveRoomToGroup(ctx, managerID, roomID, lobbyID)
		require.NoError(t, err)
		_, err = commands.RemoveMember(ctx, removeCreator)
		require.ErrorIs(t, err, ErrPermissionDenied)
	})

	t.Run("archived conversations do not allow removal by peers", func(t *testing.T) {
		roomID, err := createConversation(member.Id)
		require.NoError(t, err)
		guest := mustCreateUser(t, ctx, c, SystemActorID, "archived-peer", "Peer", "password123")
		_, err = c.AddMember(ctx, SystemActorID, KindChannel, roomID, guest.Id)
		require.NoError(t, err)
		_, err = c.ArchiveRoom(ctx, SystemActorID, KindChannel, roomID)
		require.NoError(t, err)
		_, err = commands.RemoveMember(ctx, RoomUserInput{ActorID: member.Id, RoomID: roomID, UserID: guest.Id})
		require.ErrorIs(t, err, ErrPermissionDenied)
		require.NoError(t, commands.LeaveRoom(ctx, RoomIDInput{ActorID: member.Id, RoomID: roomID}))
		require.NoError(t, commands.LeaveRoom(ctx, RoomIDInput{ActorID: guest.Id, RoomID: roomID}))
		archives, _, err := c.EventPublisher.SubjectEvents(ctx, evtstream.RoomAggregate(roomID).Subject(evtstream.EventRoomArchived))
		require.NoError(t, err)
		require.Len(t, archives, 1, "an archived conversation must not be archived again")
	})

	t.Run("a public room needs a group", func(t *testing.T) {
		_, err := commands.CreateRoom(ctx, RoomCreateInput{ActorID: member.Id, Name: "Open room"})
		require.ErrorIs(t, err, ErrInvalidArgument)
	})

	t.Run("a private room in a group still needs room.create", func(t *testing.T) {
		_, err := commands.CreateRoom(ctx, RoomCreateInput{ActorID: member.Id, GroupID: lobbyID, Private: true})
		require.ErrorIs(t, err, ErrPermissionDenied)
	})

	t.Run("without the DM permission, no conversation", func(t *testing.T) {
		blocked := mustCreateUser(t, ctx, c, SystemActorID, "conversation-blocked", "Blocked", "password123")
		_, err := c.CreateServerRole(ctx, SystemActorID, "conversation-blocked-role", "Blocked", "")
		require.NoError(t, err)
		require.NoError(t, c.DenyServerPermission(ctx, SystemActorID, "conversation-blocked-role", PermMessagePost))
		require.NoError(t, c.AssignServerRole(ctx, SystemActorID, blocked.Id, "conversation-blocked-role"))
		_, err = createConversation(blocked.Id)
		require.ErrorIs(t, err, ErrPermissionDenied)
	})

	t.Run("bots cannot create conversations or remove members as peers", func(t *testing.T) {
		allowBotCreation(t, ctx, c, member.Id)
		bot, err := c.CreateBot(ctx, member.Id, "conversation_bot", "Bot")
		require.NoError(t, err)
		_, err = createConversation(bot.User.GetId())
		require.ErrorIs(t, err, ErrPermissionDenied)

		roomID, err := createConversation(member.Id)
		require.NoError(t, err)
		_, err = c.AddMember(ctx, SystemActorID, KindChannel, roomID, bot.User.Id)
		require.NoError(t, err)
		_, err = commands.RemoveMember(ctx, RoomUserInput{ActorID: bot.User.Id, RoomID: roomID, UserID: member.Id})
		require.ErrorIs(t, err, ErrPermissionDenied)
	})

	t.Run("members of a conversation can invite unless room.invite is denied", func(t *testing.T) {
		roomID, err := createConversation(member.Id)
		require.NoError(t, err)
		guest := mustCreateUser(t, ctx, c, SystemActorID, "conversation-guest", "Guest", "password123")
		_, err = c.roomInvitations.Create(ctx, member.Id, roomID, guest.Id, false)
		require.NoError(t, err)

		second := mustCreateUser(t, ctx, c, SystemActorID, "conversation-second", "Second", "password123")
		require.NoError(t, c.DenyUserRoomPermission(ctx, SystemActorID, roomID, member.Id, PermRoomInvite))
		_, err = c.roomInvitations.Create(ctx, member.Id, roomID, second.Id, false)
		require.ErrorIs(t, err, ErrPermissionDenied)

		// A private room in a group keeps the normal rule: room.invite needs an allow.
		require.NoError(t, c.GrantGroupPermission(ctx, SystemActorID, lobbyID, RoleEveryone, PermRoomCreate))
		grouped, err := commands.CreateRoom(ctx, RoomCreateInput{ActorID: member.Id, GroupID: lobbyID, Private: true})
		require.NoError(t, err)
		_, err = c.roomInvitations.Create(ctx, member.Id, grouped.GetId(), second.Id, false)
		require.ErrorIs(t, err, ErrPermissionDenied)
	})

	t.Run("an admin without privileged mode can invite as a member", func(t *testing.T) {
		admin := mustCreateUser(t, ctx, c, SystemActorID, "conversation-admin", "Admin", "password123")
		require.NoError(t, c.AssignServerRole(ctx, SystemActorID, admin.Id, RoleAdmin))
		roomID, err := createConversation(admin.Id)
		require.NoError(t, err)
		guest := mustCreateUser(t, ctx, c, SystemActorID, "conversation-admin-guest", "Admin Guest", "password123")
		// Invitations resolve without privileged mode. The admin grant of
		// room.invite needs it, but that is not a deny decision.
		_, err = c.roomInvitations.Create(ctx, admin.Id, roomID, guest.Id, false)
		require.NoError(t, err)

		// An explicit deny still blocks the admin.
		other := mustCreateUser(t, ctx, c, SystemActorID, "conversation-admin-other", "Admin Other", "password123")
		require.NoError(t, c.DenyUserRoomPermission(ctx, SystemActorID, roomID, admin.Id, PermRoomInvite))
		_, err = c.roomInvitations.Create(ctx, admin.Id, roomID, other.Id, false)
		require.ErrorIs(t, err, ErrPermissionDenied)
	})

	t.Run("moving into a group needs room.manage in the room and the group", func(t *testing.T) {
		roomID, err := createConversation(member.Id)
		require.NoError(t, err)
		groupManager := mustCreateUser(t, ctx, c, SystemActorID, "conversation-group-manager", "Group Manager", "password123")
		require.NoError(t, c.GrantUserGroupPermission(ctx, SystemActorID, lobbyID, groupManager.Id, PermRoomManage))

		_, err = c.roomLayout.AdminMoveRoomToGroup(ctx, groupManager.Id, roomID, lobbyID)
		require.ErrorIs(t, err, ErrPermissionDenied, "group authority alone cannot take a conversation")

		require.NoError(t, c.GrantUserRoomPermission(ctx, SystemActorID, roomID, groupManager.Id, PermRoomManage))
		room, err := c.roomLayout.AdminMoveRoomToGroup(ctx, groupManager.Id, roomID, lobbyID)
		require.NoError(t, err)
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
	for _, roomID := range []string{conversation.GetId(), grouped.GetId()} {
		_, err := c.AddMember(ctx, SystemActorID, KindChannel, roomID, recipient.Id)
		require.NoError(t, err)
	}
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
