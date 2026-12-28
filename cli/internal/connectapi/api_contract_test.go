package connectapi

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sort"
	"strings"
	"testing"

	"connectrpc.com/authn"
	"connectrpc.com/connect"
	"connectrpc.com/grpcreflect"
	"google.golang.org/protobuf/reflect/protoreflect"
	"google.golang.org/protobuf/reflect/protoregistry"

	"github.com/chattocorp/chatto/cli/internal/assets"
	"github.com/chattocorp/chatto/cli/internal/authctx"
	"github.com/chattocorp/chatto/cli/internal/config"
	"github.com/chattocorp/chatto/cli/internal/core"
	adminv1 "github.com/chattocorp/chatto/cli/internal/pb/chatto/admin/v1"
	"github.com/chattocorp/chatto/cli/internal/pb/chatto/admin/v1/adminv1connect"
	apiv1 "github.com/chattocorp/chatto/cli/internal/pb/chatto/api/v1"
	"github.com/chattocorp/chatto/cli/internal/pb/chatto/api/v1/apiv1connect"
	"github.com/chattocorp/chatto/cli/internal/pb/chatto/auth/v1/authv1connect"
	"github.com/chattocorp/chatto/cli/internal/pb/chatto/discovery/v1/discoveryv1connect"
)

func TestAPIHandlers(t *testing.T) {
	api := New(nil, config.ChattoConfig{}, "test")
	handlers := api.Handlers()

	paths := make([]string, 0, len(handlers))
	for _, handler := range handlers {
		if handler.Handler == nil {
			t.Fatalf("handler for %q is nil", handler.ServicePath)
		}
		paths = append(paths, handler.ServicePath)
	}
	sort.Strings(paths)

	want := []string{
		"/" + apiv1connect.MyAccountServiceName + "/",
		"/" + apiv1connect.AssetServiceName + "/",
		"/" + apiv1connect.AssetUploadServiceName + "/",
		"/" + apiv1connect.ApiKeyServiceName + "/",
		"/" + apiv1connect.CustomEmojiServiceName + "/",
		"/" + apiv1connect.BotServiceName + "/",
		"/" + adminv1connect.AdminServerServiceName + "/",
		"/" + authv1connect.ExternalIdentityAuthServiceName + "/",
		"/" + authv1connect.ServerSetupServiceName + "/",
		"/" + authv1connect.PushSubscriptionCleanupServiceName + "/",
		"/" + adminv1connect.AdminDiagnosticsServiceName + "/",
		"/" + adminv1connect.AdminJobServiceName + "/",
		"/" + adminv1connect.AdminEventLogServiceName + "/",
		"/" + adminv1connect.AdminInvitationCodeServiceName + "/",
		"/" + adminv1connect.AdminOAuthClientServiceName + "/",
		"/" + adminv1connect.AdminRoomLayoutServiceName + "/",
		"/" + adminv1connect.AdminRoomServiceName + "/",
		"/" + adminv1connect.AdminExternalIdentityServiceName + "/",
		"/" + adminv1connect.AdminImportServiceName + "/",
		"/" + adminv1connect.AdminUserServiceName + "/",
		"/" + grpcreflect.ReflectV1AlphaServiceName + "/",
		"/" + grpcreflect.ReflectV1ServiceName + "/",
		"/" + apiv1connect.MessageServiceName + "/",
		"/" + apiv1connect.ModerationServiceName + "/",
		"/" + apiv1connect.MessageSearchServiceName + "/",
		"/" + apiv1connect.NotificationServiceName + "/",
		"/" + apiv1connect.NotificationPolicyServiceName + "/",
		"/" + adminv1connect.AdminPermissionServiceName + "/",
		"/" + apiv1connect.PermissionServiceName + "/",
		"/" + apiv1connect.PushNotificationServiceName + "/",
		"/" + adminv1connect.AdminRoleServiceName + "/",
		"/" + apiv1connect.RoleServiceName + "/",
		"/" + apiv1connect.RoomDirectoryServiceName + "/",
		"/" + apiv1connect.RoomServiceName + "/",
		"/" + apiv1connect.RoomInvitationServiceName + "/",
		"/" + discoveryv1connect.ServerDiscoveryServiceName + "/",
		"/" + apiv1connect.ServerServiceName + "/",
		"/" + apiv1connect.ThreadServiceName + "/",
		"/" + apiv1connect.UserServiceName + "/",
		"/" + apiv1connect.ViewerServiceName + "/",
		"/" + apiv1connect.VoiceCallServiceName + "/",
	}
	if DevelopmentSeedProcedure != "" {
		want = append(want, "/chatto.development.v1.DevelopmentSeedService/")
	}
	sort.Strings(want)
	if strings.Join(paths, ",") != strings.Join(want, ",") {
		t.Fatalf("handler paths = %v, want %v", paths, want)
	}
}

func TestNotificationServiceDoesNotMountPolicyMethods(t *testing.T) {
	api := New(nil, config.ChattoConfig{}, "test")
	mux := http.NewServeMux()
	for _, handler := range api.Handlers() {
		mux.Handle(handler.ServicePath, handler.Handler)
	}
	for _, method := range []string{"GetNotificationPolicy", "UpdateNotificationPolicy"} {
		t.Run(method, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodPost, "/chatto.api.v1.NotificationService/"+method, strings.NewReader("{}"))
			req.Header.Set("Content-Type", "application/json")
			response := httptest.NewRecorder()
			mux.ServeHTTP(response, req)
			if response.Code != http.StatusNotFound {
				t.Fatalf("retired policy route returned %d, want 404", response.Code)
			}
		})
	}
}

func TestAPIHandlerAuthPolicies(t *testing.T) {
	api := New(nil, config.ChattoConfig{}, "test")
	got := make(map[string]AuthPolicy)
	for _, handler := range api.Handlers() {
		if _, exists := got[handler.ServicePath]; exists {
			t.Fatalf("duplicate handler path %q", handler.ServicePath)
		}
		got[handler.ServicePath] = handler.AuthPolicy
	}

	want := map[string]AuthPolicy{
		"/" + authv1connect.ServerSetupServiceName + "/":             AuthPolicyPublic,
		"/" + apiv1connect.MyAccountServiceName + "/":                AuthPolicyAuthenticatedUser,
		"/" + apiv1connect.AssetServiceName + "/":                    AuthPolicyAuthenticatedUser,
		"/" + apiv1connect.AssetUploadServiceName + "/":              AuthPolicyAuthenticatedUser,
		"/" + apiv1connect.ApiKeyServiceName + "/":                   AuthPolicyAuthenticatedUser,
		"/" + apiv1connect.CustomEmojiServiceName + "/":              AuthPolicyAuthenticatedUser,
		"/" + apiv1connect.BotServiceName + "/":                      AuthPolicyAuthenticatedUser,
		"/" + adminv1connect.AdminServerServiceName + "/":            AuthPolicyAuthenticatedUser,
		"/" + authv1connect.ExternalIdentityAuthServiceName + "/":    AuthPolicyPublic,
		"/" + authv1connect.PushSubscriptionCleanupServiceName + "/": AuthPolicyPublic,
		"/" + adminv1connect.AdminJobServiceName + "/":               AuthPolicyAuthenticatedUser,
		"/" + adminv1connect.AdminDiagnosticsServiceName + "/":       AuthPolicyAuthenticatedUser,
		"/" + adminv1connect.AdminEventLogServiceName + "/":          AuthPolicyAuthenticatedUser,
		"/" + adminv1connect.AdminInvitationCodeServiceName + "/":    AuthPolicyAuthenticatedUser,
		"/" + adminv1connect.AdminOAuthClientServiceName + "/":       AuthPolicyAuthenticatedUser,
		"/" + adminv1connect.AdminRoomLayoutServiceName + "/":        AuthPolicyAuthenticatedUser,
		"/" + adminv1connect.AdminRoomServiceName + "/":              AuthPolicyAuthenticatedUser,
		"/" + adminv1connect.AdminExternalIdentityServiceName + "/":  AuthPolicyAuthenticatedUser,
		"/" + adminv1connect.AdminImportServiceName + "/":            AuthPolicyAuthenticatedUser,
		"/" + adminv1connect.AdminUserServiceName + "/":              AuthPolicyAuthenticatedUser,
		"/" + grpcreflect.ReflectV1AlphaServiceName + "/":            AuthPolicyPublic,
		"/" + grpcreflect.ReflectV1ServiceName + "/":                 AuthPolicyPublic,
		"/" + apiv1connect.MessageServiceName + "/":                  AuthPolicyAuthenticatedUser,
		"/" + apiv1connect.ModerationServiceName + "/":               AuthPolicyAuthenticatedUser,
		"/" + apiv1connect.MessageSearchServiceName + "/":            AuthPolicyAuthenticatedUser,
		"/" + apiv1connect.NotificationServiceName + "/":             AuthPolicyAuthenticatedUser,
		"/" + apiv1connect.NotificationPolicyServiceName + "/":       AuthPolicyAuthenticatedUser,
		"/" + adminv1connect.AdminPermissionServiceName + "/":        AuthPolicyAuthenticatedUser,
		"/" + apiv1connect.PermissionServiceName + "/":               AuthPolicyAuthenticatedUser,
		"/" + apiv1connect.PushNotificationServiceName + "/":         AuthPolicyAuthenticatedUser,
		"/" + adminv1connect.AdminRoleServiceName + "/":              AuthPolicyAuthenticatedUser,
		"/" + apiv1connect.RoleServiceName + "/":                     AuthPolicyAuthenticatedUser,
		"/" + apiv1connect.RoomDirectoryServiceName + "/":            AuthPolicyAuthenticatedUser,
		"/" + apiv1connect.RoomInvitationServiceName + "/":           AuthPolicyAuthenticatedUser,
		"/" + apiv1connect.RoomServiceName + "/":                     AuthPolicyAuthenticatedUser,
		"/" + discoveryv1connect.ServerDiscoveryServiceName + "/":    AuthPolicyPublic,
		"/" + apiv1connect.ServerServiceName + "/":                   AuthPolicyAuthenticatedUser,
		"/" + apiv1connect.ThreadServiceName + "/":                   AuthPolicyAuthenticatedUser,
		"/" + apiv1connect.UserServiceName + "/":                     AuthPolicyAuthenticatedUser,
		"/" + apiv1connect.ViewerServiceName + "/":                   AuthPolicyAuthenticatedUser,
		"/" + apiv1connect.VoiceCallServiceName + "/":                AuthPolicyAuthenticatedUser,
	}
	if DevelopmentSeedProcedure != "" {
		want["/chatto.development.v1.DevelopmentSeedService/"] = AuthPolicyAuthenticatedUser
	}
	if len(got) != len(want) {
		t.Fatalf("auth policy count = %d, want %d (%v)", len(got), len(want), got)
	}
	for servicePath, wantPolicy := range want {
		if gotPolicy := got[servicePath]; gotPolicy != wantPolicy {
			t.Fatalf("auth policy for %s = %q, want %q", servicePath, gotPolicy, wantPolicy)
		}
	}
}

// mountedChattoServiceNames returns the names of the Chatto services of the
// public listener, without the reflection services.
func mountedChattoServiceNames() []string {
	var names []string
	for _, name := range serviceNames(New(nil, config.ChattoConfig{}, "test").Handlers()) {
		if strings.HasPrefix(name, "chatto.") {
			names = append(names, name)
		}
	}
	return names
}

func TestPublicReflectionResolver(t *testing.T) {
	resolver, err := publicReflectionResolver(mountedChattoServiceNames())
	if err != nil {
		t.Fatalf("publicReflectionResolver: %v", err)
	}

	if _, err := resolver.FindDescriptorByName(protoreflect.FullName(discoveryv1connect.ServerDiscoveryServiceName)); err != nil {
		t.Fatalf("FindDescriptorByName(%s): %v", discoveryv1connect.ServerDiscoveryServiceName, err)
	}
	if _, err := resolver.FindDescriptorByName(protoreflect.FullName(apiv1connect.ApiKeyServiceName)); err != nil {
		t.Fatalf("FindDescriptorByName(%s): %v", apiv1connect.ApiKeyServiceName, err)
	}
	if _, err := resolver.FindDescriptorByName(protoreflect.FullName(apiv1connect.BotServiceName)); err != nil {
		t.Fatalf("FindDescriptorByName(%s): %v", apiv1connect.BotServiceName, err)
	}
	if _, err := resolver.FindDescriptorByName(protoreflect.FullName(apiv1connect.NotificationPolicyServiceName)); err != nil {
		t.Fatalf("FindDescriptorByName(%s): %v", apiv1connect.NotificationPolicyServiceName, err)
	}
	if _, err := resolver.FindDescriptorByName(protoreflect.FullName(authv1connect.ExternalIdentityAuthServiceName)); err != nil {
		t.Fatalf("FindDescriptorByName(%s): %v", authv1connect.ExternalIdentityAuthServiceName, err)
	}
	if _, err := resolver.FindFileByPath("chatto/auth/v1/external_identity_auth.proto"); err != nil {
		t.Fatalf("FindFileByPath(chatto/auth/v1/external_identity_auth.proto): %v", err)
	}
	if _, err := resolver.FindFileByPath("chatto/discovery/v1/server.proto"); err != nil {
		t.Fatalf("FindFileByPath(chatto/discovery/v1/server.proto): %v", err)
	}
	if _, err := resolver.FindFileByPath("chatto/admin/v1/diagnostics.proto"); err != nil {
		t.Fatalf("FindFileByPath(chatto/admin/v1/diagnostics.proto): %v", err)
	}
	if _, err := resolver.FindFileByPath("chatto/core/evt/v1/event.proto"); !errors.Is(err, protoregistry.NotFound) {
		t.Fatalf("FindFileByPath(chatto/core/evt/v1/event.proto) err = %v, want NotFound", err)
	}
	if _, err := resolver.FindDescriptorByName("chatto.core.evt.v1.Event"); !errors.Is(err, protoregistry.NotFound) {
		t.Fatalf("FindDescriptorByName(chatto.core.evt.v1.Event) err = %v, want NotFound", err)
	}
}

func TestRequireCaller(t *testing.T) {

	t.Run("rejects a system or inconsistent principal", func(t *testing.T) {
		ctx := authctx.WithCredential(t.Context(), authctx.RuntimeCredential{Kind: authctx.RuntimeCredentialKindBearerToken, UserID: "human", Handle: "session"})
		for _, caller := range []Caller{
			{Kind: authctx.PrincipalSystem, UserID: "human"},
			{Kind: authctx.PrincipalHuman, UserID: "other"},
			{Kind: authctx.PrincipalBot, UserID: "human"},
		} {
			_, err := requireCaller(authn.SetInfo(ctx, caller))
			requireConnectCode(t, err, connect.CodeUnauthenticated)
		}
	})

	t.Run("rejects missing authn info", func(t *testing.T) {
		_, err := requireCaller(context.Background())
		requireConnectCode(t, err, connect.CodeUnauthenticated)
	})

	t.Run("rejects wrong authn info type", func(t *testing.T) {
		_, err := requireCaller(authn.SetInfo(context.Background(), "user-id"))
		requireConnectCode(t, err, connect.CodeUnauthenticated)
	})

	t.Run("rejects empty caller user id", func(t *testing.T) {
		_, err := requireCaller(authn.SetInfo(context.Background(), Caller{}))
		requireConnectCode(t, err, connect.CodeUnauthenticated)
	})

	t.Run("returns typed caller", func(t *testing.T) {
		caller, err := requireCaller(authn.SetInfo(context.Background(), Caller{Kind: authctx.PrincipalHuman, UserID: "user-123"}))
		if err != nil {
			t.Fatalf("requireCaller: %v", err)
		}
		if caller.UserID != "user-123" {
			t.Fatalf("UserID = %q, want user-123", caller.UserID)
		}
	})
}

func TestUserSummaryTreatsInvalidPresenceKeyAsOffline(t *testing.T) {
	env := newConnectAPITestEnv(t)

	user, err := userSummary(env.ctx, env.api, core.DeletedUserReference("bad>"), nil)
	if err != nil {
		t.Fatalf("userSummary: %v", err)
	}
	if user.GetPresenceStatus() != apiv1.PresenceStatus_PRESENCE_STATUS_OFFLINE {
		t.Fatalf("PresenceStatus = %v, want OFFLINE", user.GetPresenceStatus())
	}
}

func TestPrivateHandlersRequireAuth(t *testing.T) {
	api := New(nil, config.ChattoConfig{}, "test")
	mux := http.NewServeMux()
	for _, handler := range api.Handlers() {
		mux.Handle(handler.ServicePath, handler.Handler)
	}
	ts := httptest.NewServer(mux)
	t.Cleanup(ts.Close)

	client := apiv1connect.NewMessageServiceClient(ts.Client(), ts.URL)
	_, err := client.CreateMessage(context.Background(), connect.NewRequest(&apiv1.CreateMessageRequest{
		RoomId: "room",
		Body:   "hello",
	}))
	requireConnectCode(t, err, connect.CodeUnauthenticated)
}

func TestCustomEmojiJSONUploadLimit(t *testing.T) {
	env := newConnectAPITestEnv(t)
	mux := http.NewServeMux()
	for _, handler := range env.api.Handlers() {
		if handler.ServicePath == "/"+apiv1connect.CustomEmojiServiceName+"/" {
			mux.Handle(handler.ServicePath, handler.Handler)
		}
	}
	server := httptest.NewServer(mux)
	t.Cleanup(server.Close)
	client := apiv1connect.NewCustomEmojiServiceClient(server.Client(), server.URL, connect.WithProtoJSON())
	// The full decoded allowance must reach authentication even after base64 encoding.
	upload := &apiv1.CustomEmojiUpload{Source: &apiv1.ImageUpload{Image: make([]byte, assets.MaxEmojiUploadBytes)}}
	_, err := client.CreateCustomEmoji(env.ctx, connect.NewRequest(&apiv1.CreateCustomEmojiRequest{Name: "PartyCheck", Image: upload}))
	requireConnectCode(t, err, connect.CodeUnauthenticated)
}

func TestUserServiceUploadAvatarRequestLimit(t *testing.T) {
	env := newConnectAPITestEnv(t)
	mux := http.NewServeMux()
	for _, handler := range env.api.Handlers() {
		if handler.ServicePath == "/"+apiv1connect.UserServiceName+"/" {
			mux.Handle(handler.ServicePath, handler.Handler)
		}
	}
	server := httptest.NewServer(mux)
	t.Cleanup(server.Close)
	users := apiv1connect.NewUserServiceClient(server.Client(), server.URL)

	t.Run("avatar reaches authentication at client size limit", func(t *testing.T) {
		_, err := users.UploadAvatar(env.ctx, connect.NewRequest(&apiv1.UploadAvatarRequest{
			UserId: env.viewer.Id,
			Image:  &apiv1.ImageUpload{Image: bytes.Repeat([]byte{'a'}, 10<<20)},
		}))
		requireConnectCode(t, err, connect.CodeUnauthenticated)
	})

	t.Run("avatar above configured limit is rejected", func(t *testing.T) {
		tooLarge := int(env.core.AssetsConfig().MaxUploadSize) + 64*1024 + 1
		_, err := users.UploadAvatar(env.ctx, connect.NewRequest(&apiv1.UploadAvatarRequest{
			UserId: env.viewer.Id,
			Image:  &apiv1.ImageUpload{Image: bytes.Repeat([]byte{'a'}, tooLarge)},
		}))
		requireConnectCode(t, err, connect.CodeResourceExhausted)
	})

	t.Run("other user methods retain the standard limit", func(t *testing.T) {
		_, err := users.ListUsers(env.ctx, connect.NewRequest(&apiv1.ListUsersRequest{
			Search: strings.Repeat("a", MaxRequestMessageBytes),
		}))
		requireConnectCode(t, err, connect.CodeResourceExhausted)
	})
}

func TestCreateMessageAttachmentAssetIDsValidateThroughConnectHandler(t *testing.T) {
	env := newConnectAPITestEnv(t)
	mux := http.NewServeMux()
	path, handler := apiv1connect.NewMessageServiceHandler(env.messages, HandlerOptionsForWebserver(config.WebserverConfig{})...)
	mux.Handle(path, handler)
	ts := httptest.NewServer(mux)
	t.Cleanup(ts.Close)

	client := apiv1connect.NewMessageServiceClient(ts.Client(), ts.URL)
	maxIDs := make([]string, core.MaxMessageAttachmentAssetIDs)
	for i := range maxIDs {
		maxIDs[i] = strings.Repeat("A", core.MaxMessageAttachmentAssetIDLength)
	}

	tests := []struct {
		name     string
		assetIDs []string
		wantCode connect.Code
	}{
		{name: "at limits reaches authentication", assetIDs: maxIDs, wantCode: connect.CodeUnauthenticated},
		{name: "too many", assetIDs: append(append([]string(nil), maxIDs...), "A"), wantCode: connect.CodeInvalidArgument},
		{name: "empty", assetIDs: []string{""}, wantCode: connect.CodeInvalidArgument},
		{name: "too long", assetIDs: []string{strings.Repeat("A", core.MaxMessageAttachmentAssetIDLength+1)}, wantCode: connect.CodeInvalidArgument},
		{name: "too many multibyte bytes", assetIDs: []string{strings.Repeat("é", core.MaxMessageAttachmentAssetIDLength/2+1)}, wantCode: connect.CodeInvalidArgument},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := client.CreateMessage(context.Background(), connect.NewRequest(&apiv1.CreateMessageRequest{
				RoomId:             "room",
				Body:               "hello",
				AttachmentAssetIds: tt.assetIDs,
			}))
			if errorCode(err) != tt.wantCode {
				t.Fatalf("CreateMessage() code = %v, want %v", errorCode(err), tt.wantCode)
			}
		})
	}
}

func TestBatchGetResourceRequestsValidateThroughConnectHandlers(t *testing.T) {
	env := newConnectAPITestEnv(t)
	mux := http.NewServeMux()
	rolePath, roleHandler := apiv1connect.NewRoleServiceHandler(env.publicRoles, HandlerOptionsForWebserver(config.WebserverConfig{})...)
	roomDirectoryPath, roomDirectoryHandler := apiv1connect.NewRoomDirectoryServiceHandler(env.directory, HandlerOptionsForWebserver(config.WebserverConfig{})...)
	assetPath, assetHandler := apiv1connect.NewAssetServiceHandler(env.assets, HandlerOptionsForWebserver(config.WebserverConfig{})...)
	messagePath, messageHandler := apiv1connect.NewMessageServiceHandler(env.messages, HandlerOptionsForWebserver(config.WebserverConfig{})...)
	serverPath, serverHandler := apiv1connect.NewServerServiceHandler(env.serverState, HandlerOptionsForWebserver(config.WebserverConfig{})...)
	userPath, userHandler := apiv1connect.NewUserServiceHandler(env.users, HandlerOptionsForWebserver(config.WebserverConfig{})...)
	roomPath, roomHandler := apiv1connect.NewRoomServiceHandler(env.rooms, HandlerOptionsForWebserver(config.WebserverConfig{})...)
	notificationPath, notificationHandler := apiv1connect.NewNotificationServiceHandler(env.notifications, HandlerOptionsForWebserver(config.WebserverConfig{})...)
	notificationPolicyPath, notificationPolicyHandler := apiv1connect.NewNotificationPolicyServiceHandler(env.notificationPolicies, HandlerOptionsForWebserver(config.WebserverConfig{})...)
	voicePath, voiceHandler := apiv1connect.NewVoiceCallServiceHandler(env.voice, HandlerOptionsForWebserver(config.WebserverConfig{})...)
	adminMemberPath, adminMemberHandler := adminv1connect.NewAdminUserServiceHandler(env.adminUsers, HandlerOptionsForWebserver(config.WebserverConfig{})...)
	adminServerPath, adminServerHandler := adminv1connect.NewAdminServerServiceHandler(env.serverState, HandlerOptionsForWebserver(config.WebserverConfig{})...)
	mux.Handle(rolePath, roleHandler)
	mux.Handle(roomDirectoryPath, roomDirectoryHandler)
	mux.Handle(assetPath, assetHandler)
	mux.Handle(messagePath, messageHandler)
	mux.Handle(serverPath, serverHandler)
	mux.Handle(userPath, userHandler)
	mux.Handle(roomPath, roomHandler)
	mux.Handle(notificationPath, notificationHandler)
	mux.Handle(notificationPolicyPath, notificationPolicyHandler)
	mux.Handle(voicePath, voiceHandler)
	mux.Handle(adminMemberPath, adminMemberHandler)
	mux.Handle(adminServerPath, adminServerHandler)
	ts := httptest.NewServer(mux)
	t.Cleanup(ts.Close)

	roles := apiv1connect.NewRoleServiceClient(ts.Client(), ts.URL)
	roomDirectory := apiv1connect.NewRoomDirectoryServiceClient(ts.Client(), ts.URL)
	assets := apiv1connect.NewAssetServiceClient(ts.Client(), ts.URL)
	messages := apiv1connect.NewMessageServiceClient(ts.Client(), ts.URL)
	users := apiv1connect.NewUserServiceClient(ts.Client(), ts.URL)
	rooms := apiv1connect.NewRoomServiceClient(ts.Client(), ts.URL)
	voice := apiv1connect.NewVoiceCallServiceClient(ts.Client(), ts.URL)
	notificationPolicies := apiv1connect.NewNotificationPolicyServiceClient(ts.Client(), ts.URL)
	adminMembers := adminv1connect.NewAdminUserServiceClient(ts.Client(), ts.URL)
	adminServer := adminv1connect.NewAdminServerServiceClient(ts.Client(), ts.URL)

	if _, err := roles.BatchGetRoles(context.Background(), connect.NewRequest(&apiv1.BatchGetRolesRequest{})); errorCode(err) != connect.CodeInvalidArgument {
		t.Fatalf("empty BatchGetRoles code = %v, want invalid_argument", errorCode(err))
	}
	if _, err := roles.BatchGetRoles(context.Background(), connect.NewRequest(&apiv1.BatchGetRolesRequest{Names: []string{""}})); errorCode(err) != connect.CodeInvalidArgument {
		t.Fatalf("empty-name BatchGetRoles code = %v, want invalid_argument", errorCode(err))
	}
	tooManyRoleNames := make([]string, 101)
	for i := range tooManyRoleNames {
		tooManyRoleNames[i] = fmt.Sprintf("role-%d", i)
	}
	if _, err := roles.BatchGetRoles(context.Background(), connect.NewRequest(&apiv1.BatchGetRolesRequest{Names: tooManyRoleNames})); errorCode(err) != connect.CodeInvalidArgument {
		t.Fatalf("too-many BatchGetRoles code = %v, want invalid_argument", errorCode(err))
	}

	if _, err := roomDirectory.BatchGetRooms(context.Background(), connect.NewRequest(&apiv1.BatchGetRoomsRequest{})); errorCode(err) != connect.CodeInvalidArgument {
		t.Fatalf("empty BatchGetRooms code = %v, want invalid_argument", errorCode(err))
	}
	if _, err := roomDirectory.BatchGetRooms(context.Background(), connect.NewRequest(&apiv1.BatchGetRoomsRequest{RoomIds: []string{""}})); errorCode(err) != connect.CodeInvalidArgument {
		t.Fatalf("empty-id BatchGetRooms code = %v, want invalid_argument", errorCode(err))
	}
	tooManyRoomIDs := make([]string, 101)
	for i := range tooManyRoomIDs {
		tooManyRoomIDs[i] = fmt.Sprintf("room-%d", i)
	}
	if _, err := roomDirectory.BatchGetRooms(context.Background(), connect.NewRequest(&apiv1.BatchGetRoomsRequest{RoomIds: tooManyRoomIDs})); errorCode(err) != connect.CodeInvalidArgument {
		t.Fatalf("too-many BatchGetRooms code = %v, want invalid_argument", errorCode(err))
	}
	if _, err := roomDirectory.GetRoomGroup(context.Background(), connect.NewRequest(&apiv1.GetRoomGroupRequest{})); errorCode(err) != connect.CodeInvalidArgument {
		t.Fatalf("empty GetRoomGroup code = %v, want invalid_argument", errorCode(err))
	}
	if _, err := roomDirectory.BatchGetRoomGroups(context.Background(), connect.NewRequest(&apiv1.BatchGetRoomGroupsRequest{})); errorCode(err) != connect.CodeInvalidArgument {
		t.Fatalf("empty BatchGetRoomGroups code = %v, want invalid_argument", errorCode(err))
	}
	if _, err := roomDirectory.BatchGetRoomGroups(context.Background(), connect.NewRequest(&apiv1.BatchGetRoomGroupsRequest{GroupIds: []string{""}})); errorCode(err) != connect.CodeInvalidArgument {
		t.Fatalf("empty-id BatchGetRoomGroups code = %v, want invalid_argument", errorCode(err))
	}
	tooManyGroupIDs := make([]string, 101)
	for i := range tooManyGroupIDs {
		tooManyGroupIDs[i] = fmt.Sprintf("group-%d", i)
	}
	if _, err := roomDirectory.BatchGetRoomGroups(context.Background(), connect.NewRequest(&apiv1.BatchGetRoomGroupsRequest{GroupIds: tooManyGroupIDs})); errorCode(err) != connect.CodeInvalidArgument {
		t.Fatalf("too-many BatchGetRoomGroups code = %v, want invalid_argument", errorCode(err))
	}

	if _, err := users.BatchGetUsers(context.Background(), connect.NewRequest(&apiv1.BatchGetUsersRequest{})); errorCode(err) != connect.CodeInvalidArgument {
		t.Fatalf("empty BatchGetUsers code = %v, want invalid_argument", errorCode(err))
	}
	if _, err := users.BatchGetUsers(context.Background(), connect.NewRequest(&apiv1.BatchGetUsersRequest{UserIds: []string{""}})); errorCode(err) != connect.CodeInvalidArgument {
		t.Fatalf("empty-id BatchGetUsers code = %v, want invalid_argument", errorCode(err))
	}
	tooManyUserIDs := make([]string, 101)
	for i := range tooManyUserIDs {
		tooManyUserIDs[i] = fmt.Sprintf("user-%d", i)
	}
	if _, err := users.BatchGetUsers(context.Background(), connect.NewRequest(&apiv1.BatchGetUsersRequest{UserIds: tooManyUserIDs})); errorCode(err) != connect.CodeInvalidArgument {
		t.Fatalf("too-many BatchGetUsers code = %v, want invalid_argument", errorCode(err))
	}

	if _, err := rooms.BatchGetMembers(context.Background(), connect.NewRequest(&apiv1.BatchGetMembersRequest{})); errorCode(err) != connect.CodeInvalidArgument {
		t.Fatalf("empty BatchGetRoomMembers code = %v, want invalid_argument", errorCode(err))
	}
	if _, err := rooms.BatchGetMembers(context.Background(), connect.NewRequest(&apiv1.BatchGetMembersRequest{RoomId: "room", UserIds: []string{""}})); errorCode(err) != connect.CodeInvalidArgument {
		t.Fatalf("empty-id BatchGetRoomMembers code = %v, want invalid_argument", errorCode(err))
	}
	if _, err := rooms.BatchGetMembers(context.Background(), connect.NewRequest(&apiv1.BatchGetMembersRequest{UserIds: []string{"user"}})); errorCode(err) != connect.CodeInvalidArgument {
		t.Fatalf("empty-room BatchGetRoomMembers code = %v, want invalid_argument", errorCode(err))
	}
	if _, err := rooms.BatchGetMembers(context.Background(), connect.NewRequest(&apiv1.BatchGetMembersRequest{RoomId: "room", UserIds: tooManyUserIDs})); errorCode(err) != connect.CodeInvalidArgument {
		t.Fatalf("too-many BatchGetRoomMembers code = %v, want invalid_argument", errorCode(err))
	}

	if _, err := messages.BatchGetMessages(context.Background(), connect.NewRequest(&apiv1.BatchGetMessagesRequest{})); errorCode(err) != connect.CodeInvalidArgument {
		t.Fatalf("empty BatchGetMessages code = %v, want invalid_argument", errorCode(err))
	}
	if _, err := messages.BatchGetMessages(context.Background(), connect.NewRequest(&apiv1.BatchGetMessagesRequest{RoomId: "room", EventIds: []string{""}})); errorCode(err) != connect.CodeInvalidArgument {
		t.Fatalf("empty-id BatchGetMessages code = %v, want invalid_argument", errorCode(err))
	}
	if _, err := messages.BatchGetMessages(context.Background(), connect.NewRequest(&apiv1.BatchGetMessagesRequest{EventIds: []string{"event"}})); errorCode(err) != connect.CodeInvalidArgument {
		t.Fatalf("empty-room BatchGetMessages code = %v, want invalid_argument", errorCode(err))
	}
	tooManyEventIDs := make([]string, 101)
	for i := range tooManyEventIDs {
		tooManyEventIDs[i] = fmt.Sprintf("event-%d", i)
	}
	if _, err := messages.BatchGetMessages(context.Background(), connect.NewRequest(&apiv1.BatchGetMessagesRequest{RoomId: "room", EventIds: tooManyEventIDs})); errorCode(err) != connect.CodeInvalidArgument {
		t.Fatalf("too-many BatchGetMessages code = %v, want invalid_argument", errorCode(err))
	}

	if _, err := assets.BatchGetAssets(context.Background(), connect.NewRequest(&apiv1.BatchGetAssetsRequest{})); errorCode(err) != connect.CodeInvalidArgument {
		t.Fatalf("empty BatchGetAssets code = %v, want invalid_argument", errorCode(err))
	}
	if _, err := assets.BatchGetAssets(context.Background(), connect.NewRequest(&apiv1.BatchGetAssetsRequest{RoomId: "room", AssetIds: []string{""}})); errorCode(err) != connect.CodeInvalidArgument {
		t.Fatalf("empty-id BatchGetAssets code = %v, want invalid_argument", errorCode(err))
	}
	if _, err := assets.BatchGetAssets(context.Background(), connect.NewRequest(&apiv1.BatchGetAssetsRequest{AssetIds: []string{"asset"}})); errorCode(err) != connect.CodeInvalidArgument {
		t.Fatalf("empty-room BatchGetAssets code = %v, want invalid_argument", errorCode(err))
	}
	tooManyAssetIDs := make([]string, 101)
	for i := range tooManyAssetIDs {
		tooManyAssetIDs[i] = fmt.Sprintf("asset-%d", i)
	}
	if _, err := assets.BatchGetAssets(context.Background(), connect.NewRequest(&apiv1.BatchGetAssetsRequest{RoomId: "room", AssetIds: tooManyAssetIDs})); errorCode(err) != connect.CodeInvalidArgument {
		t.Fatalf("too-many BatchGetAssets code = %v, want invalid_argument", errorCode(err))
	}

	if _, err := voice.GetActiveCall(context.Background(), connect.NewRequest(&apiv1.GetActiveCallRequest{})); errorCode(err) != connect.CodeInvalidArgument {
		t.Fatalf("empty GetActiveCall code = %v, want invalid_argument", errorCode(err))
	}
	if _, err := voice.BatchGetActiveCalls(context.Background(), connect.NewRequest(&apiv1.BatchGetActiveCallsRequest{})); errorCode(err) != connect.CodeInvalidArgument {
		t.Fatalf("empty BatchGetActiveCalls code = %v, want invalid_argument", errorCode(err))
	}
	if _, err := voice.BatchGetActiveCalls(context.Background(), connect.NewRequest(&apiv1.BatchGetActiveCallsRequest{RoomIds: []string{""}})); errorCode(err) != connect.CodeInvalidArgument {
		t.Fatalf("empty-id BatchGetActiveCalls code = %v, want invalid_argument", errorCode(err))
	}
	if _, err := voice.BatchGetActiveCalls(context.Background(), connect.NewRequest(&apiv1.BatchGetActiveCallsRequest{RoomIds: tooManyRoomIDs})); errorCode(err) != connect.CodeInvalidArgument {
		t.Fatalf("too-many BatchGetActiveCalls code = %v, want invalid_argument", errorCode(err))
	}

	if _, err := notificationPolicies.BatchGetNotificationPolicies(context.Background(), connect.NewRequest(&apiv1.BatchGetNotificationPoliciesRequest{})); errorCode(err) != connect.CodeInvalidArgument {
		t.Fatalf("empty BatchGetNotificationPolicies code = %v, want invalid_argument", errorCode(err))
	}
	tooManyNotificationScopes := make([]*apiv1.NotificationPolicyScope, 101)
	for index := range tooManyNotificationScopes {
		tooManyNotificationScopes[index] = serverNotificationPolicyScope()
	}
	if _, err := notificationPolicies.BatchGetNotificationPolicies(context.Background(), connect.NewRequest(&apiv1.BatchGetNotificationPoliciesRequest{Scopes: tooManyNotificationScopes})); errorCode(err) != connect.CodeInvalidArgument {
		t.Fatalf("too-many BatchGetNotificationPolicies code = %v, want invalid_argument", errorCode(err))
	}

	if _, err := adminMembers.BatchGetMembers(context.Background(), connect.NewRequest(&adminv1.BatchGetMembersRequest{})); errorCode(err) != connect.CodeInvalidArgument {
		t.Fatalf("empty BatchGetMembers code = %v, want invalid_argument", errorCode(err))
	}
	if _, err := adminMembers.BatchGetMembers(context.Background(), connect.NewRequest(&adminv1.BatchGetMembersRequest{UserIds: []string{""}})); errorCode(err) != connect.CodeInvalidArgument {
		t.Fatalf("empty-id BatchGetMembers code = %v, want invalid_argument", errorCode(err))
	}
	if _, err := adminMembers.BatchGetMembers(context.Background(), connect.NewRequest(&adminv1.BatchGetMembersRequest{UserIds: tooManyUserIDs})); errorCode(err) != connect.CodeInvalidArgument {
		t.Fatalf("too-many BatchGetMembers code = %v, want invalid_argument", errorCode(err))
	}

	tooManyBlockedUsernames := make([]string, 1001)
	for i := range tooManyBlockedUsernames {
		tooManyBlockedUsernames[i] = fmt.Sprintf("blocked-%d", i)
	}
	if _, err := adminServer.UpdateBlockedUsernames(context.Background(), connect.NewRequest(&adminv1.UpdateBlockedUsernamesRequest{BlockedUsernames: tooManyBlockedUsernames})); errorCode(err) != connect.CodeInvalidArgument {
		t.Fatalf("too-many UpdateBlockedUsernames code = %v, want invalid_argument", errorCode(err))
	}
}

func TestConnectErrorMapping(t *testing.T) {
	tests := []struct {
		name string
		err  error
		code connect.Code
	}{
		{"not authenticated", core.ErrNotAuthenticated, connect.CodeUnauthenticated},
		{"permission denied", core.ErrPermissionDenied, connect.CodePermissionDenied},
		{"not room member", core.ErrNotRoomMember, connect.CodePermissionDenied},
		{"not message author", core.ErrNotMessageAuthor, connect.CodePermissionDenied},
		{"core not found", core.ErrNotFound, connect.CodeNotFound},
		{"message not found", core.ErrMessageNotFound, connect.CodeNotFound},
		{"message attachment not found", core.ErrMessageAttachmentNotFound, connect.CodeNotFound},
		{"message link preview not found", core.ErrMessageLinkPreviewNotFound, connect.CodeNotFound},
		{"message too long", core.ErrMessageTooLong, connect.CodeInvalidArgument},
		{"invalid argument", core.ErrInvalidArgument, connect.CodeInvalidArgument},
		{"invalid permission", core.ErrInvalidPermission, connect.CodeInvalidArgument},
		{"wrapped invalid permission", fmt.Errorf("%w: unknown.permission", core.ErrInvalidPermission), connect.CodeInvalidArgument},
		{"login change cooldown", core.ErrLoginChangeCooldown, connect.CodeFailedPrecondition},
		{"wrapped login change cooldown", fmt.Errorf("update profile: %w", core.ErrLoginChangeCooldown), connect.CodeFailedPrecondition},
		{"call participant limit", core.ErrCallParticipantLimit, connect.CodeResourceExhausted},
		{"limit exceeded", core.ErrLimitExceeded, connect.CodeResourceExhausted},
		{"reaction limit exceeded", core.ErrReactionLimitExceeded, connect.CodeResourceExhausted},
		{"push subscription limit reached", core.ErrPushSubscriptionLimitReached, connect.CodeResourceExhausted},
		{"slow mode active", &core.SlowModeActiveError{}, connect.CodeResourceExhausted},
		{"string length", &core.StringLengthError{Field: "field", Max: 10}, connect.CodeInvalidArgument},
		{"room archived", core.ErrRoomArchived, connect.CodeFailedPrecondition},
		{"edit window expired", core.ErrEditWindowExpired, connect.CodeFailedPrecondition},
		{"asset not attachable", core.ErrAssetNotAttachable, connect.CodeFailedPrecondition},
		{"Neighbor matches server origin", core.ErrNeighborMatchesServerOrigin, connect.CodeFailedPrecondition},
		{"unknown", errors.New("boom"), connect.CodeInternal},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := errorCode(connectError(tt.err)); got != tt.code {
				t.Fatalf("connectError code = %v, want %v", got, tt.code)
			}
		})
	}

	if err := connectError(errors.New("boom")); strings.Contains(err.Error(), "boom") {
		t.Fatalf("connectError leaked internal error: %v", err)
	}
}

func TestSafeInternalErrorForLogRedactsSensitiveSubstrings(t *testing.T) {
	err := errors.New("failed for email=person@example.test token=cht_ATabcdef123456 redirect=https://chat.example.test/callback?code=secret&state=s url=https://chat.example.test/path?code=secret&state=s and raw other@example.test")

	got := safeInternalErrorForLog(err)
	for _, forbidden := range []string{
		"person@example.test",
		"other@example.test",
		"cht_ATabcdef123456",
		"code=secret",
		"state=s",
	} {
		if strings.Contains(got, forbidden) {
			t.Fatalf("safeInternalErrorForLog leaked %q in %q", forbidden, got)
		}
	}
	for _, want := range []string{"email=[redacted]", "redirect=[redacted]", "token=[redacted]", "?[redacted]", "[redacted-email]"} {
		if !strings.Contains(got, want) {
			t.Fatalf("safeInternalErrorForLog = %q, want redaction marker %q", got, want)
		}
	}
}

func TestAPIPermissionExplanationMarksWinningTraceFirst(t *testing.T) {
	got := apiPermissionExplanation(core.PermissionExplanation{
		Permission:    core.PermMessageReadInteractions,
		IncludedBy:    core.PermMessageRead,
		State:         core.DecisionDeny,
		DecidedAt:     core.LevelRoom,
		DecidedByRole: core.RoleEveryone,
		Trace: []core.TraceEntry{
			{
				Level:    core.LevelServer,
				RoleName: "custom",
				Decision: core.DecisionAllow,
			},
			{
				Level:    core.LevelRoom,
				RoleName: core.RoleEveryone,
				Decision: core.DecisionDeny,
			},
		},
	})

	if got.GetState() != adminv1.PermissionDecision_PERMISSION_DECISION_DENY {
		t.Fatalf("state = %v, want deny", got.GetState())
	}
	if got.GetIncludedByPermission() != string(core.PermMessageRead) {
		t.Fatalf("included_by_permission = %q, want %q", got.GetIncludedByPermission(), core.PermMessageRead)
	}
	trace := got.GetTrace()
	if len(trace) != 2 {
		t.Fatalf("trace length = %d, want 2", len(trace))
	}
	if trace[0].GetRoleName() != core.RoleEveryone || trace[0].GetDecision() != adminv1.PermissionDecision_PERMISSION_DECISION_DENY || !trace[0].GetApplied() {
		t.Fatalf("first trace entry = %+v, want winning deny applied", trace[0])
	}
	if trace[1].GetApplied() {
		t.Fatalf("second trace entry applied = true, want false")
	}
}

func TestAdminRolePermissionArraysAreReserved(t *testing.T) {
	descriptor := (&adminv1.AdminRole{}).ProtoReflect().Descriptor()
	for _, removed := range []struct {
		name   protoreflect.Name
		number protoreflect.FieldNumber
	}{
		{"permissions", 2},
		{"permission_denials", 3},
	} {
		if descriptor.Fields().ByName(removed.name) != nil || descriptor.Fields().ByNumber(removed.number) != nil {
			t.Fatalf("AdminRole still exposes %s", removed.name)
		}
		if !descriptor.ReservedNames().Has(removed.name) || !descriptor.ReservedRanges().Has(removed.number) {
			t.Fatalf("AdminRole must reserve removed field %s (%d)", removed.name, removed.number)
		}
	}
	for _, name := range []protoreflect.Name{"member_count", "permission_grant_count", "permission_denial_count"} {
		field := descriptor.Fields().ByName(name)
		if field == nil || !field.HasPresence() {
			t.Fatalf("AdminRole must retain optional aggregate field %s", name)
		}
	}
}
