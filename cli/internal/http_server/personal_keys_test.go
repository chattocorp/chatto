package http_server

import (
	"net/http"
	"strings"
	"testing"
	"time"

	"connectrpc.com/connect"
	"github.com/chattocorp/chatto/cli/internal/authctx"
	"github.com/chattocorp/chatto/cli/internal/config"
	"github.com/chattocorp/chatto/cli/internal/core"
	adminv1 "github.com/chattocorp/chatto/cli/internal/pb/chatto/admin/v1"
	"github.com/chattocorp/chatto/cli/internal/pb/chatto/admin/v1/adminv1connect"
	apiv1 "github.com/chattocorp/chatto/cli/internal/pb/chatto/api/v1"
	"github.com/chattocorp/chatto/cli/internal/pb/chatto/api/v1/apiv1connect"
	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/reflect/protoreflect"
	"google.golang.org/protobuf/reflect/protoregistry"
)

func TestConnectPersonalKeys(t *testing.T) {
	s, ts := setupConnectTestServer(t, config.AuthConfig{})
	ctx := t.Context()
	u, err := s.core.CreateUser(ctx, core.SystemActorID, "personal-key", "Personal", "password123")
	require.NoError(t, err)
	token, err := s.core.CreateAuthToken(ctx, u.Id)
	require.NoError(t, err)
	client := apiv1connect.NewMyAccountServiceClient(ts.Client(), ts.URL+connectAPIPrefix)
	keys := apiv1connect.NewApiKeyServiceClient(ts.Client(), ts.URL+connectAPIPrefix)
	req := connect.NewRequest(&apiv1.CreateApiKeyRequest{Owner: &apiv1.CreateApiKeyRequest_Personal{Personal: &apiv1.PersonalApiKeyOptions{ExpectedUserId: u.Id, CurrentPassword: "password123"}}, Name: "test"})
	req.Header().Set("Authorization", "Bearer "+token)
	created, err := keys.CreateApiKey(ctx, req)
	require.NoError(t, err)
	require.Equal(t, "no-store", created.Header().Get("Cache-Control"))
	bearer := "Bearer " + created.Msg.Secret
	viewer := apiv1connect.NewViewerServiceClient(ts.Client(), ts.URL+connectAPIPrefix)
	read := connect.NewRequest(&apiv1.GetViewerRequest{})
	read.Header().Set("Authorization", bearer)
	_, err = viewer.GetViewer(ctx, read)
	require.NoError(t, err)
	req.Header().Set("Authorization", bearer)
	_, err = keys.CreateApiKey(ctx, req)
	require.Equal(t, connect.CodePermissionDenied, connect.CodeOf(err))
	allowBotCreation(t, ctx, s.core, u.Id)
	bot, err := s.core.CreateBot(ctx, u.Id, "managed_bot", "Managed")
	require.NoError(t, err)
	req.Msg.Owner = &apiv1.CreateApiKeyRequest_BotUserId{BotUserId: bot.User.Id}
	_, err = keys.CreateApiKey(ctx, req)
	require.Equal(t, connect.CodePermissionDenied, connect.CodeOf(err))
	botRevoke := connect.NewRequest(&apiv1.RevokeApiKeyRequest{Owner: &apiv1.RevokeApiKeyRequest_BotUserId{BotUserId: bot.User.Id}, KeyId: bot.APIKeyID})
	botRevoke.Header().Set("Authorization", bearer)
	_, err = keys.RevokeApiKey(ctx, botRevoke)
	require.NoError(t, err)
	email := connect.NewRequest(&apiv1.RequestEmailVerificationRequest{ExpectedUserId: u.Id, Email: "test@example.org"})
	email.Header().Set("Authorization", bearer)
	_, err = client.RequestEmailVerification(ctx, email)
	require.Equal(t, connect.CodePermissionDenied, connect.CodeOf(err))
	removeEmail := connect.NewRequest(&apiv1.RemoveVerifiedEmailRequest{ExpectedUserId: u.Id, Email: "test@example.org"})
	removeEmail.Header().Set("Authorization", bearer)
	_, err = client.RemoveVerifiedEmail(ctx, removeEmail)
	require.Equal(t, connect.CodePermissionDenied, connect.CodeOf(err))
	push := apiv1connect.NewPushNotificationServiceClient(ts.Client(), ts.URL+connectAPIPrefix)
	subscribe := connect.NewRequest(&apiv1.SubscribeRequest{Endpoint: "https://example.invalid/push", P256Dh: "test", Auth: "test", ClientHost: "example.invalid", CleanupToken: "0123456789abcdef0123456789abcdef"})
	subscribe.Header().Set("Authorization", bearer)
	_, err = push.Subscribe(ctx, subscribe)
	require.Equal(t, connect.CodePermissionDenied, connect.CodeOf(err))
	admin := adminv1connect.NewAdminUserServiceClient(ts.Client(), ts.URL+connectAPIPrefix)
	remove := connect.NewRequest(&adminv1.DeleteUserRequest{UserId: u.Id})
	remove.Header().Set("Authorization", bearer)
	_, err = admin.DeleteUser(ctx, remove)
	require.Equal(t, connect.CodePermissionDenied, connect.CodeOf(err))
	revoke := connect.NewRequest(&apiv1.RevokeApiKeyRequest{Owner: &apiv1.RevokeApiKeyRequest_Personal{Personal: &apiv1.PersonalApiKeyOwner{ExpectedUserId: u.Id}}, KeyId: created.Msg.Key.Id})
	revoke.Header().Set("Authorization", "Bearer "+token)
	_, err = keys.RevokeApiKey(ctx, revoke)
	require.NoError(t, err)
	_, err = viewer.GetViewer(ctx, read)
	require.Equal(t, connect.CodeUnauthenticated, connect.CodeOf(err))
}

func TestApiKeyServiceRequiresOwner(t *testing.T) {
	s, ts := setupConnectTestServer(t, config.AuthConfig{})
	ctx := t.Context()
	u, err := s.core.CreateUser(ctx, core.SystemActorID, "key-owner", "Owner", "password123")
	require.NoError(t, err)
	token, err := s.core.CreateAuthToken(ctx, u.Id)
	require.NoError(t, err)
	keys := apiv1connect.NewApiKeyServiceClient(ts.Client(), ts.URL+connectAPIPrefix)
	list := connect.NewRequest(&apiv1.ListApiKeysRequest{})
	create := connect.NewRequest(&apiv1.CreateApiKeyRequest{Name: "test"})
	revoke := connect.NewRequest(&apiv1.RevokeApiKeyRequest{KeyId: "missing"})
	for _, req := range []connect.AnyRequest{list, create, revoke} {
		req.Header().Set("Authorization", "Bearer "+token)
	}
	_, err = keys.ListApiKeys(ctx, list)
	require.Equal(t, connect.CodeInvalidArgument, connect.CodeOf(err))
	_, err = keys.CreateApiKey(ctx, create)
	require.Equal(t, connect.CodeInvalidArgument, connect.CodeOf(err))
	_, err = keys.RevokeApiKey(ctx, revoke)
	require.Equal(t, connect.CodeInvalidArgument, connect.CodeOf(err))

	allowBotCreation(t, ctx, s.core, u.Id)
	bot, err := s.core.CreateBot(ctx, u.Id, "owned_bot", "Owned")
	require.NoError(t, err)
	list.Msg.Owner = &apiv1.ListApiKeysRequest_Personal{Personal: &apiv1.PersonalApiKeyOwner{ExpectedUserId: bot.User.Id}}
	list.Header().Set("Authorization", "Bearer "+bot.APIKey)
	_, err = keys.ListApiKeys(ctx, list)
	require.Equal(t, connect.CodePermissionDenied, connect.CodeOf(err))

	manager, err := s.core.CreateUser(ctx, core.SystemActorID, "viewer-manager", "Manager", "password123")
	require.NoError(t, err)
	require.NoError(t, s.core.GrantUserPermission(ctx, core.SystemActorID, manager.Id, core.PermUserManageAccounts))
	managerToken, err := s.core.CreateAuthToken(ctx, manager.Id)
	require.NoError(t, err)
	for _, req := range []connect.AnyRequest{list, create, revoke} {
		req.Header().Set("Authorization", "Bearer "+managerToken)
	}
	list.Msg.Owner = &apiv1.ListApiKeysRequest_BotUserId{BotUserId: bot.User.Id}
	create.Msg.Owner = &apiv1.CreateApiKeyRequest_BotUserId{BotUserId: bot.User.Id}
	revoke.Msg.Owner = &apiv1.RevokeApiKeyRequest_BotUserId{BotUserId: bot.User.Id}
	revoke.Msg.KeyId = bot.APIKeyID
	result, err := keys.ListApiKeys(ctx, list)
	require.NoError(t, err)
	require.Len(t, result.Msg.Keys, 1)
	_, err = keys.CreateApiKey(ctx, create)
	require.Equal(t, connect.CodePermissionDenied, connect.CodeOf(err))
	_, err = keys.RevokeApiKey(ctx, revoke)
	require.Equal(t, connect.CodePermissionDenied, connect.CodeOf(err))
}

func TestPersonalKeyProcedures(t *testing.T) {
	s, ts := setupConnectTestServer(t, config.AuthConfig{})
	ctx := t.Context()
	u, err := s.core.CreateUser(ctx, core.SystemActorID, "policyowner", "Policy owner", "password123")
	require.NoError(t, err)
	require.NoError(t, s.core.AssignOwnerRole(ctx, u.Id))
	generation, err := s.core.CurrentAuthGeneration(ctx, u.Id)
	require.NoError(t, err)
	session := authctx.WithCredential(ctx, authctx.RuntimeCredential{Kind: authctx.RuntimeCredentialKindCookieSession, UserID: u.Id, Handle: "session", AuthGeneration: generation})
	_, secret, err := s.core.CreatePersonalKey(session, u.Id, "policy", time.Now().Add(time.Hour), []string{core.RoleOwner})
	require.NoError(t, err)
	assertDenied := func(procedure string) {
		t.Helper()
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, ts.URL+connectAPIPrefix+procedure, strings.NewReader("{}"))
		require.NoError(t, err)
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Authorization", "Bearer "+secret)
		resp, err := ts.Client().Do(req)
		require.NoError(t, err)
		resp.Body.Close()
		require.Equal(t, http.StatusForbidden, resp.StatusCode, procedure)
	}
	assertDenied("/chatto.admin.v1.AdminUserService/FutureMethod")
	allowed, known := personalKeyPolicy("/chatto.admin.v1.AdminUserService/FutureMethod")
	require.False(t, allowed)
	require.False(t, known)
	for _, h := range s.connectAPI.Handlers() {
		name := strings.Trim(h.ServicePath, "/")
		if !strings.HasPrefix(name, "chatto.") {
			continue
		}
		desc, err := protoregistry.GlobalFiles.FindDescriptorByName(protoreflect.FullName(name))
		require.NoError(t, err)
		methods := desc.(protoreflect.ServiceDescriptor).Methods()
		for i := range methods.Len() {
			procedure := h.ServicePath + string(methods.Get(i).Name())
			allowed, known := personalKeyPolicy(procedure)
			if !allowed {
				assertDenied(procedure)
			}
			require.True(t, known, "classify %s for personal keys", procedure)
		}
	}
}
