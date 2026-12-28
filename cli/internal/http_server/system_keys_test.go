package http_server

import (
	"crypto/tls"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"connectrpc.com/connect"
	"github.com/chattocorp/chatto/cli/internal/authctx"
	"github.com/chattocorp/chatto/cli/internal/config"
	"github.com/chattocorp/chatto/cli/internal/connectapi"
	"github.com/chattocorp/chatto/cli/internal/core"
	admin "github.com/chattocorp/chatto/cli/internal/pb/chatto/admin/v1"
	"github.com/chattocorp/chatto/cli/internal/pb/chatto/admin/v1/adminv1connect"
	api "github.com/chattocorp/chatto/cli/internal/pb/chatto/api/v1"
	"github.com/chattocorp/chatto/cli/internal/pb/chatto/api/v1/apiv1connect"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/reflect/protoreflect"
	"google.golang.org/protobuf/reflect/protoregistry"
)

func TestSystemKeyAddress(t *testing.T) {
	_, hash := config.GenerateSystemKey()
	cfg := config.ChattoConfig{SystemAPIKeys: []config.SystemAPIKey{{Name: "job", KeyHash: hash, AllowedCIDRs: []string{"192.0.2.0/24"}}}}
	cfg.Webserver.TrustedProxies = []string{"127.0.0.1", "10.0.0.0/8"}
	keys, err := cfg.CompileSystemKeys()
	require.NoError(t, err)
	for _, tc := range []struct {
		peer                       string
		tls                        bool
		chain, scheme, extra, want string
	}{
		{"[::1]:42", false, "", "", "", "::1"},
		{"192.0.2.1:42", false, "", "", "", ""},
		{"[::ffff:192.0.2.1]:42", true, "", "", "", "192.0.2.1"},
		{"192.0.2.1:42", true, "", "", "X-Real-IP", ""},
		{"192.0.2.1:42", true, "", "", "X-Forwarded-Host", ""},
		{"192.0.2.1:42", true, "", "", "Forwarded", ""},
		{"127.0.0.1:42", false, "", "https", "", ""},
		{"127.0.0.1:42", false, "192.0.2.1", "http", "", ""},
		{"127.0.0.1:42", false, "192.0.2.1", "https", "X-Real-IP", "192.0.2.1"},
		{"10.0.0.1:42", false, "192.0.2.1", "https", "", ""},
		{"10.0.0.1:42", true, "192.0.2.1,2001:db8::1,10.0.0.2", "https", "", "2001:db8::1"},
		{"10.0.0.1:42", true, "192.0.2.1", "https", "X-Forwarded-For", ""},
		{"10.0.0.1:42", true, "192.0.2.1", "https", "X-Forwarded-Proto", ""},
		{"10.0.0.1:42", true, "192.0.2.1", "https", "Forwarded", ""},
		{"10.0.0.1:42", true, "bad,192.0.2.1", "https", "", ""},
		{"10.0.0.1:42", true, "192.0.2.1:80", "https", "", ""},
		{"10.0.0.1:42", true, "fe80::1%en0", "https", "", ""},
		{"10.0.0.1:42", true, "10.0.0.2", "https", "", ""},
	} {
		r := httptest.NewRequest(http.MethodPost, "/", nil)
		r.RemoteAddr = tc.peer
		if tc.tls {
			r.TLS = &tls.ConnectionState{}
		}
		if tc.chain != "" {
			r.Header.Set("X-Forwarded-For", tc.chain)
		}
		if tc.scheme != "" {
			r.Header.Set("X-Forwarded-Proto", tc.scheme)
		}
		if tc.extra != "" {
			r.Header.Add(tc.extra, "")
		}
		addr, ok := systemClientAddress(r, keys)
		require.Equal(t, tc.want != "", ok, "%+v", tc)
		if ok {
			require.Equal(t, tc.want, addr.String())
		}
	}
}
func systemRequest[T any](secret string, msg *T) *connect.Request[T] {
	req := connect.NewRequest(msg)
	req.Header().Set("Authorization", "Bearer "+secret)
	return req
}
func TestSystemKeyConnect(t *testing.T) {
	ctx := t.Context()
	secret, hash := config.GenerateSystemKey()
	outside, digest := config.GenerateSystemKey()
	s, ts := setupConnectTestServerWithConfig(t, config.ChattoConfig{SystemAPIKeys: []config.SystemAPIKey{
		{Name: "recovery", KeyHash: hash, AllowedCIDRs: []string{"127.0.0.1/32"}},
		{Name: "remote", KeyHash: digest, AllowedCIDRs: []string{"192.0.2.0/24"}},
	}})
	base := ts.URL + connectAPIPrefix
	members := adminv1connect.NewAdminUserServiceClient(ts.Client(), base)
	_, err := members.ListMembers(ctx, systemRequest(secret, &admin.ListMembersRequest{}))
	require.NoError(t, err)
	wrong, _ := config.GenerateSystemKey()
	for _, key := range []string{wrong, outside, secret} {
		req := systemRequest(key, &admin.ListMembersRequest{})
		if key == secret {
			req.Header().Set("Origin", "")
		}
		_, err := members.ListMembers(ctx, req)
		require.Equal(t, connect.CodeUnauthenticated, connect.CodeOf(err))
	}
	u, err := s.core.CreateUser(ctx, core.SystemActorID, "sys-test", "Test", "initial-password")
	require.NoError(t, err)
	_, err = members.GetMember(ctx, systemRequest(secret, &admin.GetMemberRequest{Target: &admin.GetMemberRequest_UserId{UserId: u.Id}}))
	require.NoError(t, err)
	_, err = members.BatchGetMembers(ctx, systemRequest(secret, &admin.BatchGetMembersRequest{UserIds: []string{u.Id}}))
	require.NoError(t, err)
	_, err = members.GetUserRoleAssignments(ctx, systemRequest(secret, &admin.GetUserRoleAssignmentsRequest{UserId: u.Id}))
	require.NoError(t, err)
	_, err = members.ClearUsernameCooldown(ctx, systemRequest(secret, &admin.ClearUsernameCooldownRequest{UserId: u.Id}))
	require.NoError(t, err)
	roles := adminv1connect.NewAdminRoleServiceClient(ts.Client(), base)
	_, err = roles.ListRoles(ctx, systemRequest(secret, &admin.ListRolesRequest{}))
	require.NoError(t, err)
	room, err := s.core.CreateRoom(ctx, core.SystemActorID, core.KindChannel, "", "example", "")
	require.NoError(t, err)
	layout := adminv1connect.NewAdminRoomLayoutServiceClient(ts.Client(), base)
	_, err = layout.GetRoom(ctx, systemRequest(secret, &admin.GetRoomRequest{RoomId: room.Id}))
	require.NoError(t, err)
	session, _, err := s.core.CreateCookieSession(ctx, u.Id, "test")
	require.NoError(t, err)
	_, err = members.AssignRole(ctx, systemRequest(secret, &admin.AssignRoleRequest{UserId: u.Id, RoleName: core.RoleAdmin}))
	require.NoError(t, err)
	_, err = members.RevokeRole(ctx, systemRequest(secret, &admin.RevokeRoleRequest{UserId: u.Id, RoleName: core.RoleAdmin}))
	require.NoError(t, err)
	_, err = members.ChangeUserPassword(ctx, systemRequest(secret, &admin.ChangeUserPasswordRequest{UserId: u.Id, Password: "updated-password"}))
	require.NoError(t, err)
	_, err = s.core.ValidateCookieCredential(ctx, session)
	require.Error(t, err)
	_, err = members.SetUserDeactivated(ctx, systemRequest(secret, &admin.SetUserDeactivatedRequest{UserId: u.Id}))
	require.Equal(t, connect.CodeUnauthenticated, connect.CodeOf(err))
	audit := authctx.WithSystem(ctx, "audit")
	_, err = s.core.ListEventLog(ctx, core.SystemActorID, core.EventLogQuery{})
	require.Error(t, err)
	_, err = s.core.ListEventLog(audit, u.Id, core.EventLogQuery{})
	require.Error(t, err)
	log, err := s.core.ListEventLog(audit, core.SystemActorID, core.EventLogQuery{Filter: core.EventLogFilter{ActorID: core.SystemActorID}})
	require.NoError(t, err)
	require.GreaterOrEqual(t, len(log.Entries), 3)
	for _, entry := range log.Entries[:3] {
		require.Contains(t, entry.PayloadJSON, "recovery")
		require.NotContains(t, entry.PayloadJSON, secret)
	}
	peer, err := s.core.CreateUser(ctx, core.SystemActorID, "sys-peer", "Peer", "initial-password")
	require.NoError(t, err)
	dm, _, err := s.core.FindOrCreateDM(ctx, u.Id, []string{peer.Id})
	require.NoError(t, err)
	event, err := s.core.PostMessage(ctx, core.KindDM, dm.Id, u.Id, "first", nil, "", "", nil, false)
	require.NoError(t, err)
	messages := apiv1connect.NewMessageServiceClient(ts.Client(), base)
	_, err = s.core.RoomTimelineReads().GetMessage(ctx, core.SystemActorID, dm.Id, event.Id)
	require.Error(t, err)
	one, err := messages.GetMessage(ctx, systemRequest(secret, &api.GetMessageRequest{RoomId: dm.Id, EventId: event.Id}))
	require.NoError(t, err)
	require.Equal(t, "first", one.Msg.Message.GetBody())
	require.Nil(t, one.Msg.Message.GetViewerState())
	batch, err := messages.BatchGetMessages(ctx, systemRequest(secret, &api.BatchGetMessagesRequest{RoomId: dm.Id, EventIds: []string{event.Id, "missing"}}))
	require.NoError(t, err)
	require.Len(t, batch.Msg.Messages, 1)
	require.Nil(t, batch.Msg.Messages[0].GetViewerState())
}

func TestSystemKeyRejectedOutsidePolicy(t *testing.T) {
	secret, hash := config.GenerateSystemKey()
	cfg := config.ChattoConfig{SystemAPIKeys: []config.SystemAPIKey{{Name: "job", KeyHash: hash, AllowedCIDRs: []string{"127.0.0.1/32"}}}}
	s, ts := setupConnectTestServerWithConfig(t, cfg)
	_, valid, err := s.bearerPresentedCredential(t.Context(), secret)
	require.NoError(t, err)
	require.False(t, valid)
	for _, path := range []string{"/chatto.discovery.v1.ServerDiscoveryService/GetServer", "/chatto.api.v1.ViewerService/GetViewer", "/grpc.reflection.v1.ServerReflection/ServerReflectionInfo", "/chatto.admin.v1.AdminUserService/FutureMethod"} {
		req := httptest.NewRequest(http.MethodPost, "/", nil)
		req.RemoteAddr = "127.0.0.1:42"
		req.Header.Set("Authorization", "Bearer "+secret)
		_, ok := s.authenticateSystemKey(req, path)
		require.False(t, ok)
	}
	members := adminv1connect.NewAdminUserServiceClient(ts.Client(), ts.URL+connectAPIPrefix)
	req := systemRequest(secret, &admin.ListMembersRequest{})
	req.Header().Add("Authorization", "Bearer "+secret)
	_, err = members.ListMembers(t.Context(), req)
	require.Equal(t, connect.CodeUnauthenticated, connect.CodeOf(err))
}

func TestSystemKeyProcedures(t *testing.T) {
	s, _ := setupConnectTestServer(t, config.AuthConfig{})
	var allowed []string
	for _, h := range s.connectAPI.Handlers() {
		name := strings.Trim(h.ServicePath, "/")
		if !strings.HasPrefix(name, "chatto.") {
			require.False(t, allowsSystemKey(h.ServicePath+"ServerReflectionInfo"))
			continue
		}
		desc, err := protoregistry.GlobalFiles.FindDescriptorByName(protoreflect.FullName(name))
		require.NoError(t, err)
		methods := desc.(protoreflect.ServiceDescriptor).Methods()
		for i := range methods.Len() {
			procedure := h.ServicePath + string(methods.Get(i).Name())
			if allowsSystemKey(procedure) {
				allowed = append(allowed, procedure)
			}
		}
	}
	expected := []string{
		"/chatto.admin.v1.AdminUserService/ListMembers",
		"/chatto.admin.v1.AdminImportService/ImportUser",
		"/chatto.admin.v1.AdminImportService/ImportUserAvatar",
		"/chatto.admin.v1.AdminImportService/ImportRoom",
		"/chatto.admin.v1.AdminImportService/ImportRoomEvent",
		"/chatto.admin.v1.AdminImportService/ImportMessage",
		"/chatto.admin.v1.AdminImportService/ImportMessages",
		"/chatto.admin.v1.AdminImportService/ImportMessageChange",
		"/chatto.admin.v1.AdminImportService/ImportReaction",
		"/chatto.admin.v1.AdminImportService/ImportReactionChanges",
		"/chatto.api.v1.AssetUploadService/CreateUpload",
		"/chatto.api.v1.AssetUploadService/GetUpload",
		"/chatto.api.v1.AssetUploadService/UploadChunk",
		"/chatto.api.v1.AssetUploadService/CompleteUpload",
		"/chatto.api.v1.AssetUploadService/CancelUpload",
		"/chatto.admin.v1.AdminUserService/CreateUser",
		"/chatto.admin.v1.AdminUserService/AddVerifiedEmail",
		"/chatto.admin.v1.AdminUserService/GetLoginPolicy",
		"/chatto.admin.v1.AdminUserService/DeleteUser",
		"/chatto.admin.v1.AdminExternalIdentityService/LinkUserExternalIdentity",
		"/chatto.admin.v1.AdminExternalIdentityService/UnlinkUserExternalIdentity",
		"/chatto.admin.v1.AdminExternalIdentityService/ListUserExternalIdentities",
		"/chatto.admin.v1.AdminRoomService/ListRooms",
		"/chatto.api.v1.RoomService/CreateRoom",
		"/chatto.api.v1.RoomService/AddMember",
		"/chatto.api.v1.UserService/UpdateUserProfile",
		"/chatto.admin.v1.AdminUserService/GetMember",
		"/chatto.admin.v1.AdminUserService/BatchGetMembers",
		"/chatto.admin.v1.AdminUserService/GetUserRoleAssignments",
		"/chatto.admin.v1.AdminUserService/AssignRole",
		"/chatto.admin.v1.AdminUserService/RevokeRole",
		"/chatto.admin.v1.AdminUserService/ChangeUserPassword",
		"/chatto.admin.v1.AdminUserService/ClearUsernameCooldown",
		"/chatto.admin.v1.AdminRoleService/ListRoles",
		"/chatto.admin.v1.AdminRoomLayoutService/GetRoom",
		"/chatto.api.v1.MessageService/GetMessage",
		"/chatto.api.v1.MessageService/BatchGetMessages",
	}
	if connectapi.DevelopmentSeedProcedure != "" {
		expected = append(expected, "/chatto.development.v1.DevelopmentSeedService/SeedData")
	}
	require.ElementsMatch(t, expected, allowed)
}

func TestSystemKeyNoCookieFallback(t *testing.T) {
	s := setupOAuthServer(t)
	cookies, _ := loginOAuthTestUser(t, s, "system-cookie")
	require.NoError(t, s.setupConnectAPI())
	ts := httptest.NewServer(s.router)
	defer ts.Close()
	client := apiv1connect.NewViewerServiceClient(ts.Client(), ts.URL+connectAPIPrefix)
	req := connect.NewRequest(&api.GetViewerRequest{})
	for _, cookie := range cookies {
		req.Header().Add("Cookie", cookie.Name+"="+cookie.Value)
	}
	_, err := client.GetViewer(t.Context(), req)
	require.NoError(t, err)
	wrong, _ := config.GenerateSystemKey()
	req.Header().Set("Authorization", "Bearer "+wrong)
	_, err = client.GetViewer(t.Context(), req)
	require.Equal(t, connect.CodeUnauthenticated, connect.CodeOf(err))
}

func TestSystemKeyNonConnect(t *testing.T) {
	router := gin.New()
	router.Use(restrictSystemBearer)
	router.Any("/*path", func(c *gin.Context) { c.Status(http.StatusNoContent) })
	secret, _ := config.GenerateSystemKey()
	for _, path := range []string{"/realtime", "/mcp", "/assets/example", "/auth/logout"} {
		r := httptest.NewRequest(http.MethodGet, path, nil)
		r.Header.Set("Authorization", "Bearer "+secret)
		w := httptest.NewRecorder()
		router.ServeHTTP(w, r)
		require.Equal(t, http.StatusUnauthorized, w.Code)
	}
}
