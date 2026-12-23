package http_server

import (
	"testing"

	"connectrpc.com/connect"
	"github.com/chattocorp/chatto/cli/internal/config"
	"github.com/chattocorp/chatto/cli/internal/core"
	admin "github.com/chattocorp/chatto/cli/internal/pb/chatto/admin/v1"
	"github.com/chattocorp/chatto/cli/internal/pb/chatto/admin/v1/adminv1connect"
	api "github.com/chattocorp/chatto/cli/internal/pb/chatto/api/v1"
	"github.com/chattocorp/chatto/cli/internal/pb/chatto/api/v1/apiv1connect"
	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/types/known/fieldmaskpb"
)

func TestAdminParity(t *testing.T) {
	ctx := t.Context()
	key, hash := config.GenerateSystemKey()
	cfg := config.ChattoConfig{SystemAPIKeys: []config.SystemAPIKey{{Name: "provision", KeyHash: hash, AllowedCIDRs: []string{"127.0.0.1/32"}}}}
	cfg.Auth.Providers = []config.AuthProviderConfig{{ID: "hub", Type: config.AuthProviderTypeOpenIDConnect, IssuerURL: "https://id.example"}}
	s, ts := setupConnectTestServerWithConfig(t, cfg)
	base := ts.URL + connectAPIPrefix
	members := adminv1connect.NewAdminUserServiceClient(ts.Client(), base)
	policy, err := members.GetLoginPolicy(ctx, systemRequest(key, &admin.GetLoginPolicyRequest{}))
	require.NoError(t, err)
	require.Equal(t, uint32(s.core.LoginLengthLimit()), policy.Msg.MaxLoginLength)
	const email = "create@example.org"
	created, err := members.CreateUser(ctx, systemRequest(key, &admin.CreateUserRequest{Login: "provisioned", VerifiedEmail: email, RoleNames: []string{core.RoleAdmin}}))
	require.NoError(t, err)
	id := created.Msg.Member.User.Id
	require.Contains(t, created.Msg.Member.Roles, core.RoleAdmin)
	require.Contains(t, created.Msg.Member.VerifiedEmails, email)
	_, err = members.CreateUser(ctx, systemRequest(key, &admin.CreateUserRequest{Login: "unused", VerifiedEmail: email}))
	require.Equal(t, connect.CodeAlreadyExists, connect.CodeOf(err))
	_, err = members.CreateUser(ctx, systemRequest(key, &admin.CreateUserRequest{Login: "unused", RoleNames: []string{"unknown-role"}}))
	require.Equal(t, connect.CodeNotFound, connect.CodeOf(err))
	_, err = members.CreateUser(ctx, systemRequest(key, &admin.CreateUserRequest{Login: "unused", Password: new("")}))
	require.Equal(t, connect.CodeInvalidArgument, connect.CodeOf(err))
	other, err := members.CreateUser(ctx, systemRequest(key, &admin.CreateUserRequest{Login: "unused", Password: new("test-password")}))
	require.NoError(t, err)
	const second = "second@example.org"
	for range 2 {
		_, err = members.AddVerifiedEmail(ctx, systemRequest(key, &admin.AddVerifiedEmailRequest{UserId: id, Email: second}))
		require.NoError(t, err)
	}
	found, err := members.GetMember(ctx, systemRequest(key, &admin.GetMemberRequest{Target: &admin.GetMemberRequest_VerifiedEmail{VerifiedEmail: second}}))
	require.NoError(t, err)
	require.Equal(t, id, found.Msg.Member.User.Id)
	profiles := apiv1connect.NewUserServiceClient(ts.Client(), base)
	edited, err := profiles.UpdateUserProfile(ctx, systemRequest(key, &api.UpdateUserProfileRequest{UserId: id, DisplayName: new("Provisioned"), Login: new("ignored"), UpdateMask: &fieldmaskpb.FieldMask{Paths: []string{"display_name"}}}))
	require.NoError(t, err)
	require.Equal(t, "provisioned", edited.Msg.User.Login)
	require.Equal(t, "Provisioned", edited.Msg.User.DisplayName)
	identities := adminv1connect.NewAdminExternalIdentityServiceClient(ts.Client(), base)
	link := &admin.LinkUserExternalIdentityRequest{UserId: id, ProviderId: "hub", Subject: "subject-1"}
	for range 2 {
		_, err = identities.LinkUserExternalIdentity(ctx, systemRequest(key, link))
		require.NoError(t, err)
	}
	link.UserId = other.Msg.Member.User.Id
	_, err = identities.LinkUserExternalIdentity(ctx, systemRequest(key, link))
	require.Equal(t, connect.CodeAlreadyExists, connect.CodeOf(err))
	links, err := identities.ListUserExternalIdentities(ctx, systemRequest(key, &admin.ListUserExternalIdentitiesRequest{UserId: id}))
	require.NoError(t, err)
	require.Len(t, links.Msg.Identities, 1)
	identity := links.Msg.Identities[0]
	require.True(t, identity.LoginAvailable)
	unlink := &admin.UnlinkUserExternalIdentityRequest{UserId: id, SubjectHash: identity.SubjectHash}
	_, err = identities.UnlinkUserExternalIdentity(ctx, systemRequest(key, unlink))
	require.Equal(t, connect.CodeFailedPrecondition, connect.CodeOf(err))
	_, err = members.ChangeUserPassword(ctx, systemRequest(key, &admin.ChangeUserPasswordRequest{UserId: id, Password: "updated-password"}))
	require.NoError(t, err)
	_, err = identities.UnlinkUserExternalIdentity(ctx, systemRequest(key, unlink))
	require.NoError(t, err)
	rooms := apiv1connect.NewRoomServiceClient(ts.Client(), base)
	_, err = rooms.CreateRoom(ctx, systemRequest(key, &api.CreateRoomRequest{Private: true}))
	require.Equal(t, connect.CodeInvalidArgument, connect.CodeOf(err))
	room, err := rooms.CreateRoom(ctx, systemRequest(key, &api.CreateRoomRequest{Name: "provisioned"}))
	require.NoError(t, err)
	roomID := room.Msg.Room.Id
	joined, err := s.core.RoomMembershipExists(ctx, core.KindChannel, core.SystemActorID, roomID)
	require.NoError(t, err)
	require.False(t, joined)
	catalog := adminv1connect.NewAdminRoomServiceClient(ts.Client(), base)
	list, err := catalog.ListRooms(ctx, systemRequest(key, &admin.ListRoomsRequest{Name: "provisioned"}))
	require.NoError(t, err)
	require.Len(t, list.Msg.Rooms, 1)
	require.Equal(t, roomID, list.Msg.Rooms[0].Id)
	for range 2 {
		_, err = rooms.AddMember(ctx, systemRequest(key, &api.AddMemberRequest{RoomId: roomID, UserId: id}))
		require.NoError(t, err)
	}
	for _, bad := range []*api.AddMemberRequest{{RoomId: roomID}, {UserId: id}} {
		_, err = rooms.AddMember(ctx, systemRequest(key, bad))
		require.Equal(t, connect.CodeInvalidArgument, connect.CodeOf(err))
	}
	uploads := apiv1connect.NewAssetUploadServiceClient(ts.Client(), base)
	for _, bad := range []*api.CreateUploadRequest{
		{RoomId: roomID, ImportContext: &api.ImportUploadContext{}},
		{ImportContext: &api.ImportUploadContext{AuthorId: id}},
	} {
		_, err = uploads.CreateUpload(ctx, systemRequest(key, bad))
		require.Equal(t, connect.CodeInvalidArgument, connect.CodeOf(err))
	}
	upload, err := uploads.CreateUpload(ctx, systemRequest(key, &api.CreateUploadRequest{
		RoomId: roomID, ImportContext: &api.ImportUploadContext{AuthorId: id}, Filename: "empty.txt",
		Sha256: "e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855",
	}))
	require.NoError(t, err)
	completed, err := uploads.CompleteUpload(ctx, systemRequest(key, &api.CompleteUploadRequest{UploadId: upload.Msg.Upload.UploadId}))
	require.NoError(t, err)
	require.NotEmpty(t, completed.Msg.Asset.Id)
	require.Nil(t, completed.Msg.Asset.AssetUrl)
	_, err = members.DeleteUser(ctx, systemRequest(key, &admin.DeleteUserRequest{UserId: other.Msg.Member.User.Id}))
	require.NoError(t, err)
}
