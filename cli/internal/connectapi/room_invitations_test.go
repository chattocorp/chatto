package connectapi

import (
	"slices"
	"testing"

	"connectrpc.com/connect"
	"github.com/chattocorp/chatto/cli/internal/core"
	apiv1 "github.com/chattocorp/chatto/cli/internal/pb/chatto/api/v1"
	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/fieldmaskpb"
	"google.golang.org/protobuf/types/known/timestamppb"
)

func TestPrivateRoomRequiresExplicitMembership(t *testing.T) {
	env := newConnectAPITestEnv(t)
	ctx := withCaller(env.ctx, env.viewer)
	input := apiv1.CreateRoomRequest{
		Name: "private project", GroupId: env.defaultRoomGroupID(t), Private: true,
	}
	_, err := env.rooms.CreateRoom(ctx, connect.NewRequest(&input))
	require.Equal(t, connect.CodePermissionDenied, errorCode(err))
	for _, permission := range []core.Permission{core.PermRoomCreate, core.PermRoomManage, core.PermRoomInvite} {
		require.NoError(t, env.core.GrantServerPermission(env.ctx, core.SystemActorID, core.RoleEveryone, permission))
	}
	input.Universal = true
	_, err = env.rooms.CreateRoom(ctx, connect.NewRequest(&input))
	require.Equal(t, connect.CodeInvalidArgument, errorCode(err))
	input.Universal = false
	created, err := env.rooms.CreateRoom(ctx, connect.NewRequest(&input))
	require.NoError(t, err)
	roomID := created.Msg.Room.GetId()
	require.True(t, created.Msg.Room.GetPrivate())
	require.False(t, created.Msg.Room.GetUniversal())
	room, err := env.directory.GetRoom(ctx, connect.NewRequest(&apiv1.GetRoomRequest{RoomId: roomID}))
	require.NoError(t, err)
	require.True(t, room.Msg.Room.GetRoom().GetPrivate())
	require.True(t, room.Msg.Room.GetViewerState().GetIsMember())
	require.False(t, room.Msg.Room.GetViewerState().GetCanRejoin())

	_, err = env.rooms.UpdateRoom(ctx, connect.NewRequest(&apiv1.UpdateRoomRequest{RoomId: roomID, Universal: new(true)}))
	require.Equal(t, connect.CodeInvalidArgument, errorCode(err))
	_, err = env.rooms.UpdateRoom(ctx, connect.NewRequest(&apiv1.UpdateRoomRequest{
		RoomId: roomID, UpdateMask: &fieldmaskpb.FieldMask{Paths: []string{"private"}},
	}))
	require.Equal(t, connect.CodeInvalidArgument, errorCode(err))

	visitor, err := env.core.CreateUser(env.ctx, core.SystemActorID, "private-visitor", "Visitor", "password123")
	require.NoError(t, err)
	visitorContext := withCaller(env.ctx, visitor)
	// Even a direct room allow cannot bypass the membership boundary.
	for _, permission := range []core.Permission{core.PermRoomList, core.PermRoomJoin} {
		require.NoError(t, env.core.GrantUserRoomPermission(env.ctx, core.SystemActorID, roomID, visitor.Id, permission))
	}
	list, err := env.directory.ListRooms(visitorContext, connect.NewRequest(&apiv1.ListRoomsRequest{}))
	require.NoError(t, err)
	require.NotContains(t, directoryRoomsByID(list.Msg.GetRooms()), roomID)
	_, err = env.directory.GetRoom(visitorContext, connect.NewRequest(&apiv1.GetRoomRequest{RoomId: roomID}))
	require.Equal(t, connect.CodePermissionDenied, errorCode(err))
	_, err = env.rooms.JoinRoom(visitorContext, connect.NewRequest(&apiv1.JoinRoomRequest{RoomId: roomID}))
	require.Equal(t, connect.CodePermissionDenied, errorCode(err))

	invitations := &roomInvitationService{api: env.api}
	invited, err := invitations.CreateRoomInvitation(ctx, connect.NewRequest(&apiv1.CreateRoomInvitationRequest{RoomId: roomID, RecipientId: visitor.Id}))
	require.NoError(t, err)
	room, err = env.directory.GetRoom(visitorContext, connect.NewRequest(&apiv1.GetRoomRequest{RoomId: roomID}))
	require.NoError(t, err)
	require.False(t, room.Msg.Room.GetViewerState().GetIsMember())
	require.False(t, apiRoomPermissionGranted(room.Msg.Room, core.PermMessageRead))

	_, err = invitations.AcceptRoomInvitation(visitorContext, connect.NewRequest(&apiv1.AcceptRoomInvitationRequest{InvitationId: invited.Msg.Invitation.GetId()}))
	require.NoError(t, err)
	room, err = env.directory.GetRoom(visitorContext, connect.NewRequest(&apiv1.GetRoomRequest{RoomId: roomID}))
	require.NoError(t, err)
	require.True(t, room.Msg.Room.GetViewerState().GetIsMember())
	require.True(t, apiRoomPermissionGranted(room.Msg.Room, core.PermMessageRead))

	_, err = env.rooms.LeaveRoom(visitorContext, connect.NewRequest(&apiv1.LeaveRoomRequest{RoomId: roomID}))
	require.NoError(t, err)
	_, err = env.rooms.JoinRoom(visitorContext, connect.NewRequest(&apiv1.JoinRoomRequest{RoomId: roomID}))
	require.Equal(t, connect.CodePermissionDenied, errorCode(err))
	_, err = env.rooms.AddMember(ctx, connect.NewRequest(&apiv1.AddMemberRequest{RoomId: roomID, UserId: visitor.Id}))
	require.NoError(t, err)
}

func TestRoomDirectoryRejoinPresence(t *testing.T) {
	for _, allowed := range []bool{false, true} {
		view := apiRoomWithViewerState(&core.DirectoryRoom{
			ViewerState: core.DirectoryRoomViewerState{CanRejoin: allowed},
		})
		require.NotNil(t, view.ViewerState.CanRejoin)
		require.Equal(t, allowed, view.ViewerState.GetCanRejoin())
	}
}

func TestRoomInvitationServicePrivacyAndDecline(t *testing.T) {
	env := newConnectAPITestEnv(t)
	s := &roomInvitationService{api: env.api}
	ctx := withCaller(env.ctx, env.viewer)
	recipient, err := env.core.CreateUser(env.ctx, core.SystemActorID, "invite-target", "Invite Target", "password123")
	require.NoError(t, err)
	other, err := env.core.CreateUser(env.ctx, core.SystemActorID, "invite-other", "Other", "password123")
	require.NoError(t, err)
	room, err := env.core.CreateRoom(env.ctx, env.viewer.Id, core.KindChannel, "", "invited", "Invited")
	require.NoError(t, err)
	_, err = env.core.JoinRoom(env.ctx, env.viewer.Id, core.KindChannel, env.viewer.Id, room.Id)
	require.NoError(t, err)
	require.NoError(t, env.core.GrantUserRoomPermission(env.ctx, core.SystemActorID, room.Id, env.viewer.Id, core.PermRoomInvite))
	require.NoError(t, env.core.DenyRoomPermission(env.ctx, core.SystemActorID, room.Id, core.RoleEveryone, core.PermRoomList))
	created, err := s.CreateRoomInvitation(ctx, connect.NewRequest(&apiv1.CreateRoomInvitationRequest{RoomId: room.Id, RecipientId: recipient.Id}))
	require.NoError(t, err)
	id := created.Msg.Invitation.Id
	_, err = s.GetRoomInvitation(withCaller(env.ctx, other), connect.NewRequest(&apiv1.GetRoomInvitationRequest{InvitationId: id}))
	require.Equal(t, connect.CodeNotFound, errorCode(err))
	got, err := s.GetRoomInvitation(withCaller(env.ctx, recipient), connect.NewRequest(&apiv1.GetRoomInvitationRequest{InvitationId: id}))
	require.NoError(t, err)
	require.True(t, got.Msg.Invitation.CanAccept)
	declined, err := s.DeclineRoomInvitation(withCaller(env.ctx, recipient), connect.NewRequest(&apiv1.DeclineRoomInvitationRequest{InvitationId: id}))
	require.NoError(t, err)
	require.Equal(t, apiv1.RoomInvitationStatus_ROOM_INVITATION_STATUS_DECLINED, declined.Msg.Invitation.Status)
	require.Nil(t, declined.Msg.Invitation.IncludeHistory)
	_, err = env.directory.GetRoom(withCaller(env.ctx, recipient), connect.NewRequest(&apiv1.GetRoomRequest{RoomId: room.Id}))
	require.Equal(t, connect.CodePermissionDenied, errorCode(err))
	list, err := s.ListRoomInvitations(ctx, connect.NewRequest(&apiv1.ListRoomInvitationsRequest{Sent: true}))
	require.NoError(t, err)
	require.Len(t, list.Msg.Invitations, 1)
	require.NotNil(t, list.Msg.Invitations[0].IncludeHistory)
	_, err = s.GetRoomInvitation(env.ctx, connect.NewRequest(&apiv1.GetRoomInvitationRequest{InvitationId: id}))
	require.Equal(t, connect.CodeUnauthenticated, errorCode(err))
}

func TestPrivateRoomHistoryAdmission(t *testing.T) {
	env := newConnectAPITestEnv(t)
	creator := env.viewer.GetId()
	creatorContext := withCaller(env.ctx, env.viewer)
	for _, permission := range []core.Permission{core.PermRoomCreate, core.PermRoomManage, core.PermRoomInvite} {
		require.NoError(t, env.core.GrantServerPermission(env.ctx, core.SystemActorID, core.RoleEveryone, permission))
	}
	created, err := env.rooms.CreateRoom(creatorContext, connect.NewRequest(&apiv1.CreateRoomRequest{
		Name: "private history", GroupId: env.defaultRoomGroupID(t), Private: true,
	}))
	require.NoError(t, err)
	roomID := created.Msg.GetRoom().GetId()
	oldRoot, err := env.core.PostMessage(env.ctx, core.KindChannel, roomID, creator, "before invitations", nil, "", "", nil, false)
	require.NoError(t, err)

	invitations := &roomInvitationService{api: env.api}
	type admission struct {
		id             string
		pendingPostID  string
		includeHistory bool
	}
	var admitted []admission
	for _, test := range []struct {
		login          string
		invite         bool
		includeHistory bool
	}{
		{login: "invite-default", invite: true},
		{login: "invite-history", invite: true, includeHistory: true},
		{login: "add-default"},
		{login: "add-history", includeHistory: true},
	} {
		user, err := env.core.CreateUser(env.ctx, core.SystemActorID, test.login, test.login, "password123")
		require.NoError(t, err)
		member := admission{id: user.GetId(), includeHistory: test.includeHistory}
		if test.invite {
			invited, err := invitations.CreateRoomInvitation(creatorContext, connect.NewRequest(&apiv1.CreateRoomInvitationRequest{
				RoomId: roomID, RecipientId: user.GetId(), IncludeHistory: test.includeHistory,
			}))
			require.NoError(t, err)
			require.NotNil(t, invited.Msg.GetInvitation().IncludeHistory)
			require.Equal(t, test.includeHistory, invited.Msg.GetInvitation().GetIncludeHistory())
			id := invited.Msg.GetInvitation().GetId()
			recipient := withCaller(env.ctx, user)
			pageReq := connect.NewRequest(&apiv1.GetRoomEventsRequest{RoomId: roomID})
			aroundReq := connect.NewRequest(&apiv1.GetRoomEventsAroundRequest{RoomId: roomID, EventId: id})
			_, err = env.rooms.GetRoomEvents(recipient, pageReq)
			require.Equal(t, connect.CodePermissionDenied, errorCode(err))
			_, err = env.rooms.GetRoomEventsAround(recipient, aroundReq)
			require.Equal(t, connect.CodePermissionDenied, errorCode(err))
			checkRecipient := func(invitation *apiv1.RoomInvitation) {
				t.Helper()
				require.Equal(t, id, invitation.GetId())
				// Even an explicit false would tell the recipient which history to expect.
				require.Nil(t, invitation.IncludeHistory)
			}
			got, err := invitations.GetRoomInvitation(recipient, connect.NewRequest(&apiv1.GetRoomInvitationRequest{InvitationId: id}))
			require.NoError(t, err)
			checkRecipient(got.Msg.GetInvitation())
			batch, err := invitations.BatchGetRoomInvitations(recipient, connect.NewRequest(&apiv1.BatchGetRoomInvitationsRequest{InvitationIds: []string{id}}))
			require.NoError(t, err)
			require.Len(t, batch.Msg.Invitations, 1)
			checkRecipient(batch.Msg.Invitations[0])
			list, err := invitations.ListRoomInvitations(recipient, connect.NewRequest(&apiv1.ListRoomInvitationsRequest{}))
			require.NoError(t, err)
			require.Len(t, list.Msg.Invitations, 1)
			checkRecipient(list.Msg.Invitations[0])
			room, err := env.directory.GetRoom(recipient, connect.NewRequest(&apiv1.GetRoomRequest{RoomId: roomID}))
			require.NoError(t, err)
			checkRecipient(room.Msg.GetRoom().GetViewerState().GetInvitation())
			snapshot, err := env.api.BuildRealtimeSnapshot(env.ctx, user.GetId())
			require.NoError(t, err)
			checkRecipient(directoryRoomsByID(snapshot.Rooms.GetRooms())[roomID].GetViewerState().GetInvitation())

			pendingPost, err := env.core.PostMessage(env.ctx, core.KindChannel, roomID, creator, "while the invitation is pending", nil, "", "", nil, false)
			require.NoError(t, err)
			member.pendingPostID = pendingPost.GetId()
			accepted, err := invitations.AcceptRoomInvitation(recipient, connect.NewRequest(&apiv1.AcceptRoomInvitationRequest{
				InvitationId: id,
			}))
			require.NoError(t, err)
			checkRecipient(accepted.Msg.GetInvitation())
			page, err := env.rooms.GetRoomEvents(recipient, pageReq)
			require.NoError(t, err)
			around, err := env.rooms.GetRoomEventsAround(recipient, aroundReq)
			if !test.includeHistory {
				require.Equal(t, connect.CodePermissionDenied, errorCode(err))
				for _, row := range page.Msg.Page.Events {
					require.NotEqual(t, id, row.Id)
				}
			} else {
				require.NoError(t, err)
				require.Equal(t, id, around.Msg.Page.Events[around.Msg.TargetIndex].Id)
				for _, result := range []*apiv1.RoomTimelinePage{page.Msg.Page, around.Msg.Page} {
					require.Contains(t, result.Includes.Users, creator)
					require.Contains(t, result.Includes.Users, user.Id)
					found := false
					for _, row := range result.Events {
						if row.Id != id {
							continue
						}
						found = true
						require.Equal(t, creator, row.ActorId)
						require.True(t, invited.Msg.Invitation.CreatedAt.AsTime().Equal(row.CreatedAt.AsTime()))
						payload := row.GetRoomInvitationCreated()
						require.Equal(t, roomID, payload.GetRoomId())
						require.Equal(t, user.Id, payload.GetRecipientId())
						require.Equal(t, 2, payload.ProtoReflect().Descriptor().Fields().Len())
					}
					require.True(t, found)
				}
			}
		} else {
			_, err := env.rooms.AddMember(creatorContext, connect.NewRequest(&apiv1.AddMemberRequest{
				RoomId: roomID, UserId: user.GetId(), IncludeHistory: test.includeHistory,
			}))
			require.NoError(t, err)
		}
		admitted = append(admitted, member)
	}
	oldThreadReply, err := env.core.PostMessage(env.ctx, core.KindChannel, roomID, creator, "hello @invite-default", nil, oldRoot.GetId(), "", nil, false)
	require.NoError(t, err)
	newRoot, err := env.core.PostMessage(env.ctx, core.KindChannel, roomID, creator, "after everyone joined", nil, "", "", nil, false)
	require.NoError(t, err)

	reads := env.core.RoomTimelineReads()
	for _, member := range admitted {
		page, err := reads.GetRoomEvents(env.ctx, core.RoomTimelineEventsInput{ActorID: member.id, RoomID: roomID, Limit: 40})
		require.NoError(t, err)
		require.False(t, page.Page.HasOlder)
		var posts []string
		for _, row := range page.Page.Events {
			if row.GetMessagePosted() != nil {
				posts = append(posts, row.GetId())
			}
		}
		require.Contains(t, posts, newRoot.GetId())
		if member.includeHistory {
			require.Contains(t, posts, oldRoot.GetId())
		} else {
			require.NotContains(t, posts, oldRoot.GetId())
		}
		if member.pendingPostID != "" {
			require.Equal(t, member.includeHistory, slices.Contains(posts, member.pendingPostID))
		}
		batch, err := reads.BatchGetMessages(env.ctx, member.id, roomID, []string{oldRoot.GetId(), oldThreadReply.GetId(), newRoot.GetId()})
		require.NoError(t, err)
		if member.includeHistory {
			require.Len(t, batch.Events, 3)
		} else {
			require.Len(t, batch.Events, 1)
			require.Equal(t, newRoot.GetId(), batch.Events[0].GetId())
			_, err = reads.GetRoomEventsAround(env.ctx, member.id, roomID, oldRoot.GetId(), 10)
			require.ErrorIs(t, err, core.ErrPermissionDenied)
		}
		_, err = reads.GetThreadEvents(env.ctx, core.ThreadTimelineEventsInput{ActorID: member.id, RoomID: roomID, ThreadRootEventID: oldRoot.GetId(), Limit: 20})
		if member.includeHistory {
			require.NoError(t, err)
		} else {
			require.ErrorIs(t, err, core.ErrPermissionDenied)
		}
		allowed, err := env.core.CanReadMessageEvent(env.ctx, member.id, core.KindChannel, roomID, oldThreadReply)
		require.NoError(t, err)
		require.Equal(t, member.includeHistory, allowed)
	}
	// The mention creates an interaction, but cannot open the earlier thread.
	require.NoError(t, env.core.DenyUserRoomPermission(env.ctx, core.SystemActorID, roomID, admitted[0].id, core.PermMessageRead))
	require.NoError(t, env.core.GrantUserRoomPermission(env.ctx, core.SystemActorID, roomID, admitted[0].id, core.PermMessageReadInteractions))
	allowed, err := env.core.CanReadThreadMessages(env.ctx, admitted[0].id, core.KindChannel, roomID, oldRoot.GetId())
	require.NoError(t, err)
	require.False(t, allowed)

	// A manager who joined with restricted history cannot share full history.
	limitedManager, err := env.core.GetUser(env.ctx, admitted[2].id)
	require.NoError(t, err)
	next, err := env.core.CreateUser(env.ctx, core.SystemActorID, "next-member", "Next member", "password123")
	require.NoError(t, err)
	_, err = env.rooms.AddMember(withCaller(env.ctx, limitedManager), connect.NewRequest(&apiv1.AddMemberRequest{
		RoomId: roomID, UserId: next.GetId(), IncludeHistory: true,
	}))
	require.Equal(t, connect.CodePermissionDenied, errorCode(err))
}

func TestConversationActivityRespectsInvitationHistory(t *testing.T) {
	env := newConnectAPITestEnv(t)
	creator := withCaller(env.ctx, env.viewer)
	member, err := env.core.CreateUser(env.ctx, core.SystemActorID, "activity-member", "Activity Member", "password")
	require.NoError(t, err)
	recipient := withCaller(env.ctx, member)
	created, err := env.rooms.CreateRoom(creator, connect.NewRequest(&apiv1.CreateRoomRequest{Private: true}))
	require.NoError(t, err)
	roomID := created.Msg.GetRoom().GetId()
	check := func(message, root *timestamppb.Timestamp) {
		t.Helper()
		get, err := env.directory.GetRoom(recipient, connect.NewRequest(&apiv1.GetRoomRequest{RoomId: roomID}))
		require.NoError(t, err)
		snapshot, err := env.api.BuildRealtimeSnapshot(env.ctx, member.Id)
		require.NoError(t, err)
		for _, room := range []*apiv1.RoomWithViewerState{get.Msg.Room, directoryRoomsByID(snapshot.Rooms.Rooms)[roomID]} {
			require.NotNil(t, room)
			require.Nil(t, room.HasMessageHistory, "only DMs report the history flag")
			require.True(t, proto.Equal(message, room.LastMessageAt), "latest post = %v, want %v", room.LastMessageAt, message)
			require.True(t, proto.Equal(root, room.LastRootMessageAt), "latest root = %v, want %v", room.LastRootMessageAt, root)
		}
	}

	hidden, err := env.core.PostMessage(env.ctx, core.KindChannel, roomID, env.viewer.Id, "before join", nil, "", "", nil, false)
	require.NoError(t, err)
	invitations := &roomInvitationService{api: env.api}
	invited, err := invitations.CreateRoomInvitation(creator, connect.NewRequest(&apiv1.CreateRoomInvitationRequest{
		RoomId: roomID, RecipientId: member.Id, IncludeHistory: false,
	}))
	require.NoError(t, err)
	check(nil, nil)
	_, err = invitations.AcceptRoomInvitation(recipient, connect.NewRequest(&apiv1.AcceptRoomInvitationRequest{
		InvitationId: invited.Msg.Invitation.Id,
	}))
	require.NoError(t, err)
	check(nil, nil)

	root, err := env.core.PostMessage(env.ctx, core.KindChannel, roomID, member.Id, "visible", nil, "", "", nil, false)
	require.NoError(t, err)
	check(root.CreatedAt, root.CreatedAt)
	reply, err := env.core.PostMessage(env.ctx, core.KindChannel, roomID, env.viewer.Id, "reply", nil, root.Id, "", nil, false)
	require.NoError(t, err)
	// A later reply in a thread from before admission is still hidden.
	_, err = env.core.PostMessage(env.ctx, core.KindChannel, roomID, env.viewer.Id, "hidden reply", nil, hidden.Id, "", nil, false)
	require.NoError(t, err)
	check(reply.CreatedAt, root.CreatedAt)

	// With interaction-only access, the member's own thread still counts.
	// A newer unrelated root must not replace either activity time.
	require.NoError(t, env.core.DenyUserRoomPermission(env.ctx, core.SystemActorID, roomID, member.Id, core.PermMessageRead))
	check(nil, nil)
	require.NoError(t, env.core.GrantUserRoomPermission(env.ctx, core.SystemActorID, roomID, member.Id, core.PermMessageReadInteractions))
	_, err = env.core.PostMessage(env.ctx, core.KindChannel, roomID, env.viewer.Id, "unrelated", nil, "", "", nil, false)
	require.NoError(t, err)
	check(reply.CreatedAt, root.CreatedAt)

	require.NoError(t, env.core.RoomLayout().MoveRoomToGroup(env.ctx, core.SystemActorID, roomID, env.defaultRoomGroupID(t)))
	check(nil, nil)
}

func TestPrivateRoomHistoryResetsOnRejoin(t *testing.T) {
	env := newConnectAPITestEnv(t)
	creatorContext := withCaller(env.ctx, env.viewer)
	for _, permission := range []core.Permission{core.PermRoomCreate, core.PermRoomInvite} {
		require.NoError(t, env.core.GrantServerPermission(env.ctx, core.SystemActorID, core.RoleEveryone, permission))
	}
	created, err := env.rooms.CreateRoom(creatorContext, connect.NewRequest(&apiv1.CreateRoomRequest{
		Name: "private rejoin", GroupId: env.defaultRoomGroupID(t), Private: true,
	}))
	require.NoError(t, err)
	roomID := created.Msg.GetRoom().GetId()
	member, err := env.core.CreateUser(env.ctx, core.SystemActorID, "rejoining-member", "Rejoining member", "password123")
	require.NoError(t, err)
	memberContext := withCaller(env.ctx, member)
	invitations := &roomInvitationService{api: env.api}

	var allPosts []string
	for i, admission := range []struct {
		name           string
		includeHistory bool
	}{
		{name: "first join with full history", includeHistory: true},
		{name: "first rejoin with limited history"},
		{name: "second rejoin with limited history"},
		{name: "final rejoin with full history", includeHistory: true},
	} {
		if i > 0 {
			_, err := env.rooms.LeaveRoom(memberContext, connect.NewRequest(&apiv1.LeaveRoomRequest{RoomId: roomID}))
			require.NoError(t, err, "leave before %s", admission.name)
		}
		invited, err := invitations.CreateRoomInvitation(creatorContext, connect.NewRequest(&apiv1.CreateRoomInvitationRequest{
			RoomId: roomID, RecipientId: member.GetId(), IncludeHistory: admission.includeHistory,
		}))
		require.NoError(t, err, "invite for %s", admission.name)
		before := env.post(roomID, env.viewer.GetId(), "before "+admission.name, "")
		_, err = invitations.AcceptRoomInvitation(memberContext, connect.NewRequest(&apiv1.AcceptRoomInvitationRequest{
			InvitationId: invited.Msg.GetInvitation().GetId(),
		}))
		require.NoError(t, err, "accept for %s", admission.name)
		after := env.post(roomID, env.viewer.GetId(), "after "+admission.name, "")
		allPosts = append(allPosts, before.GetId(), after.GetId())

		timeline, err := env.rooms.GetRoomEvents(memberContext, connect.NewRequest(&apiv1.GetRoomEventsRequest{RoomId: roomID}))
		require.NoError(t, err, "read timeline after %s", admission.name)
		var visiblePosts []string
		for _, event := range timeline.Msg.GetPage().GetEvents() {
			if event.GetMessagePosted() != nil {
				visiblePosts = append(visiblePosts, event.GetId())
			}
		}
		want := allPosts
		if !admission.includeHistory {
			want = []string{after.GetId()}
		}
		require.ElementsMatch(t, want, visiblePosts, "visible posts after %s", admission.name)
	}
}

func TestListPendingInvitees(t *testing.T) {
	env := newConnectAPITestEnv(t)
	s := &roomInvitationService{api: env.api}
	ctx := withCaller(env.ctx, env.viewer)
	room, err := env.core.CreateRoom(ctx, env.viewer.Id, core.KindChannel, "", "pending", "")
	require.NoError(t, err)
	_, err = env.core.JoinRoom(ctx, env.viewer.Id, core.KindChannel, env.viewer.Id, room.Id)
	require.NoError(t, err)
	require.NoError(t, env.core.GrantUserRoomPermission(ctx, core.SystemActorID, room.Id, env.viewer.Id, core.PermRoomInvite))
	var ids []string
	for _, name := range []string{"first", "second", "third"} {
		user, err := env.core.CreateUser(ctx, core.SystemActorID, name, name, "password123")
		require.NoError(t, err)
		_, err = env.core.RoomInvitations().Create(ctx, env.viewer.Id, room.Id, user.Id, false)
		require.NoError(t, err)
		ids = append(ids, user.Id)
		_, err = s.ListPendingInvitees(withCaller(env.ctx, user), connect.NewRequest(&apiv1.ListPendingInviteesRequest{RoomId: room.Id}))
		require.Equal(t, connect.CodePermissionDenied, errorCode(err))
	}
	slices.Sort(ids)
	_, err = env.core.JoinRoom(ctx, ids[0], core.KindChannel, ids[0], room.Id)
	require.NoError(t, err)
	for i, id := range ids[1:] {
		page, err := s.ListPendingInvitees(ctx, connect.NewRequest(&apiv1.ListPendingInviteesRequest{RoomId: room.Id, Page: &apiv1.PageRequest{Limit: 1, Offset: int32(i)}}))
		require.NoError(t, err)
		require.EqualValues(t, 2, page.Msg.Page.TotalCount)
		require.Equal(t, i == 0, page.Msg.Page.HasMore)
		require.Len(t, page.Msg.Invitees, 1)
		row := page.Msg.Invitees[0]
		require.Equal(t, id, row.RecipientId)
		require.NotNil(t, row.ExpiresAt)
		require.Equal(t, 2, row.ProtoReflect().Descriptor().Fields().Len())
	}
}

func TestRoomInvitationInteractionsOnly(t *testing.T) {
	env := newConnectAPITestEnv(t)
	ctx := withCaller(env.ctx, env.viewer)
	recipient, err := env.core.CreateUser(ctx, core.SystemActorID, "hidden-recipient", "Recipient", "password123")
	require.NoError(t, err)
	room, err := env.core.CreateRoom(ctx, env.viewer.Id, core.KindChannel, "", "activity", "")
	require.NoError(t, err)
	_, err = env.core.JoinRoom(ctx, env.viewer.Id, core.KindChannel, env.viewer.Id, room.Id)
	require.NoError(t, err)
	for _, permission := range []core.Permission{core.PermRoomInvite, core.PermMessageReadInteractions} {
		require.NoError(t, env.core.GrantUserRoomPermission(ctx, core.SystemActorID, room.Id, env.viewer.Id, permission))
	}
	require.NoError(t, env.core.DenyUserRoomPermission(ctx, core.SystemActorID, room.Id, env.viewer.Id, core.PermMessageRead))
	v, err := env.core.RoomInvitations().Create(ctx, env.viewer.Id, room.Id, recipient.Id, false)
	require.NoError(t, err)
	page, err := env.rooms.GetRoomEvents(ctx, connect.NewRequest(&apiv1.GetRoomEventsRequest{RoomId: room.Id}))
	require.NoError(t, err)
	require.Empty(t, page.Msg.Page.Events)
	_, err = env.rooms.GetRoomEventsAround(ctx, connect.NewRequest(&apiv1.GetRoomEventsAroundRequest{RoomId: room.Id, EventId: v.ID}))
	require.Equal(t, connect.CodePermissionDenied, errorCode(err))
}
