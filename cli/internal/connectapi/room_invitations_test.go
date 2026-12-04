package connectapi

import (
	"testing"

	"connectrpc.com/connect"
	"github.com/chattocorp/chatto/cli/internal/core"
	apiv1 "github.com/chattocorp/chatto/cli/internal/pb/chatto/api/v1"
	"github.com/stretchr/testify/require"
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
	_, err = env.directory.GetRoom(withCaller(env.ctx, recipient), connect.NewRequest(&apiv1.GetRoomRequest{RoomId: room.Id}))
	require.Equal(t, connect.CodePermissionDenied, errorCode(err))
	list, err := s.ListRoomInvitations(ctx, connect.NewRequest(&apiv1.ListRoomInvitationsRequest{Sent: true}))
	require.NoError(t, err)
	require.Len(t, list.Msg.Invitations, 1)
	_, err = s.GetRoomInvitation(env.ctx, connect.NewRequest(&apiv1.GetRoomInvitationRequest{InvitationId: id}))
	require.Equal(t, connect.CodeUnauthenticated, errorCode(err))
}
