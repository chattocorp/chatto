package connectapi

import (
	"testing"
	"time"

	"connectrpc.com/connect"
	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/chattocorp/chatto/cli/internal/config"
	"github.com/chattocorp/chatto/cli/internal/core"
	admin "github.com/chattocorp/chatto/cli/internal/pb/chatto/admin/v1"
	api "github.com/chattocorp/chatto/cli/internal/pb/chatto/api/v1"
)

func TestIdentityManagementSplit(t *testing.T) {
	e := newConnectAPITestEnvWithAuth(t, 30*time.Second, config.AuthConfig{Providers: []config.AuthProviderConfig{{ID: "test", Type: config.AuthProviderTypeOpenIDConnect, IssuerURL: "https://id.example"}}})
	token, err := e.core.CreateAuthTokenWithSource(e.ctx, e.viewer.Id, "password_login")
	require.NoError(t, err)
	ctx := withBearerCredential(e.ctx, e.viewer, token)
	require.NoError(t, e.core.GrantUserPermission(e.ctx, core.SystemActorID, e.viewer.Id, core.PermUserManageAccounts))
	create := &admin.CreateUserRequest{Login: "provisioned", VerifiedEmail: "test@example.org"}
	_, err = e.adminUsers.CreateUser(ctx, connect.NewRequest(create))
	requireConnectCode(t, err, connect.CodePermissionDenied)
	create.VerifiedEmail = ""
	create.RoleNames = []string{core.RoleOwner}
	_, err = e.adminUsers.CreateUser(ctx, connect.NewRequest(create))
	requireConnectCode(t, err, connect.CodePermissionDenied)
	create.RoleNames = nil
	created, err := e.adminUsers.CreateUser(ctx, connect.NewRequest(create))
	require.NoError(t, err)
	target := created.Msg.Member.User.Id
	require.NoError(t, e.core.AssignServerRole(e.ctx, core.SystemActorID, target, core.RoleOwner))
	email := connect.NewRequest(&admin.AddVerifiedEmailRequest{UserId: target, Email: "test@example.org"})
	_, err = e.adminUsers.AddVerifiedEmail(ctx, email)
	requireConnectCode(t, err, connect.CodePermissionDenied)
	ids := &adminExternalIdentityService{api: e.api}
	link := connect.NewRequest(&admin.LinkUserExternalIdentityRequest{UserId: target, ProviderId: "test", Subject: "subject"})
	_, err = ids.LinkUserExternalIdentity(ctx, link)
	requireConnectCode(t, err, connect.CodePermissionDenied)
	require.NoError(t, e.core.DenyUserPermission(e.ctx, core.SystemActorID, e.viewer.Id, core.PermUserManageAccounts))
	require.NoError(t, e.core.GrantUserPermission(e.ctx, core.SystemActorID, e.viewer.Id, core.PermUserManageIdentities))
	_, err = e.adminUsers.AddVerifiedEmail(withCaller(e.ctx, e.viewer), email)
	requireConnectCode(t, err, connect.CodeFailedPrecondition)
	_, err = e.adminUsers.AddVerifiedEmail(ctx, email)
	require.NoError(t, err)
	_, err = e.adminUsers.ChangeUserPassword(ctx, connect.NewRequest(&admin.ChangeUserPasswordRequest{UserId: target, Password: "updated123"}))
	require.NoError(t, err)
	linked, err := ids.LinkUserExternalIdentity(ctx, link)
	require.NoError(t, err)
	list, err := ids.ListUserExternalIdentities(ctx, connect.NewRequest(&admin.ListUserExternalIdentitiesRequest{UserId: target}))
	require.NoError(t, err)
	require.Len(t, list.Msg.Identities, 1)
	_, err = ids.UnlinkUserExternalIdentity(ctx, connect.NewRequest(&admin.UnlinkUserExternalIdentityRequest{UserId: target, SubjectHash: linked.Msg.Identity.SubjectHash}))
	require.NoError(t, err)
	lookup := connect.NewRequest(&admin.GetMemberRequest{Target: &admin.GetMemberRequest_VerifiedEmail{VerifiedEmail: "TEST@example.org"}})
	_, err = e.adminUsers.GetMember(ctx, lookup)
	requireConnectCode(t, err, connect.CodePermissionDenied)
	require.NoError(t, e.core.GrantUserPermission(e.ctx, core.SystemActorID, e.viewer.Id, core.PermAdminUsersView))
	found, err := e.adminUsers.GetMember(ctx, lookup)
	require.NoError(t, err)
	require.Equal(t, target, found.Msg.Member.User.Id)
}

func TestOwnerImportAttributionAndUploadIsolation(t *testing.T) {
	e := newConnectAPITestEnv(t)
	room := e.createJoinedRoom("imported")
	author, err := e.core.CreateUser(e.ctx, core.SystemActorID, "historical", "Source", "password")
	require.NoError(t, err)
	for _, id := range []string{author.Id, e.viewer.Id} {
		require.NoError(t, e.core.AssignServerRole(e.ctx, core.SystemActorID, id, core.RoleOwner))
	}
	inactive := withBearerCredential(e.ctx, e.viewer, "inactive")
	active := withArmedBearerCredential(e.ctx, e.viewer, "active")
	other := withArmedBearerCredential(e.ctx, author, "other")
	imports := &adminImportService{api: e.api}
	req := connect.NewRequest(&admin.ImportMessageRequest{RoomId: room.Id, Message: &admin.HistoricalMessage{AuthorId: author.Id, CreatedAt: timestamppb.Now(), State: &admin.HistoricalMessage_Content{Content: &admin.HistoricalMessageContent{Body: "imported"}}}})
	_, err = imports.ImportMessage(inactive, req)
	requireConnectCode(t, err, connect.CodePermissionDenied)
	post, err := imports.ImportMessage(active, req)
	require.NoError(t, err)
	fact, err := e.core.GetRoomEventByEventID(e.ctx, core.KindChannel, room.Id, post.Msg.MessageId)
	require.NoError(t, err)
	require.Equal(t, e.viewer.Id, fact.ImporterId)
	require.Equal(t, core.SystemActorID, fact.ActorId)
	upload := connect.NewRequest(&api.CreateUploadRequest{RoomId: room.Id, Filename: "empty.txt", ContentType: "text/plain", Sha256: "e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855", ImportContext: &api.ImportUploadContext{AuthorId: author.Id}})
	_, err = e.assetUploads.CreateUpload(inactive, upload)
	requireConnectCode(t, err, connect.CodePermissionDenied)
	created, err := e.assetUploads.CreateUpload(active, upload)
	require.NoError(t, err)
	id := created.Msg.Upload.UploadId
	get := connect.NewRequest(&api.GetUploadRequest{UploadId: id})
	_, err = e.assetUploads.GetUpload(other, get)
	requireConnectCode(t, err, connect.CodePermissionDenied)
	_, err = e.assetUploads.GetUpload(inactive, get)
	requireConnectCode(t, err, connect.CodePermissionDenied)
	_, err = e.assetUploads.GetUpload(active, get)
	require.NoError(t, err)
	for range 2 {
		completed, err := e.assetUploads.CompleteUpload(active, connect.NewRequest(&api.CompleteUploadRequest{UploadId: id}))
		require.NoError(t, err)
		require.Nil(t, completed.Msg.Asset.AssetUrl)
	}
}

func TestAdminListRoomsFiltersBeforeCounting(t *testing.T) {
	e := newConnectAPITestEnv(t)
	visible := e.createJoinedRoom("visible")
	hidden := e.createJoinedRoom("hidden")
	manager, err := e.core.CreateUser(e.ctx, core.SystemActorID, "groupmanager", "Manager", "password")
	require.NoError(t, err)
	e.grantRoomManage(t, visible.Id, manager.Id)
	ctx := withCaller(e.ctx, manager)
	page, err := e.adminLayout.ListRooms(ctx, connect.NewRequest(&admin.ListRoomsRequest{}))
	require.NoError(t, err)
	require.EqualValues(t, 1, page.Msg.Page.TotalCount)
	require.Len(t, page.Msg.Rooms, 1)
	require.Equal(t, visible.Id, page.Msg.Rooms[0].Id)
	page, err = e.adminLayout.ListRooms(ctx, connect.NewRequest(&admin.ListRoomsRequest{Name: hidden.Name}))
	require.NoError(t, err)
	require.Zero(t, page.Msg.Page.TotalCount)
	require.Empty(t, page.Msg.Rooms)
}
