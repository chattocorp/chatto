package http_server

import (
	"testing"

	"connectrpc.com/connect"
	"github.com/chattocorp/chatto/cli/internal/config"
	"github.com/chattocorp/chatto/cli/internal/core"
	adminv1 "github.com/chattocorp/chatto/cli/internal/pb/chatto/admin/v1"
	"github.com/chattocorp/chatto/cli/internal/pb/chatto/admin/v1/adminv1connect"
	apiv1 "github.com/chattocorp/chatto/cli/internal/pb/chatto/api/v1"
	"github.com/chattocorp/chatto/cli/internal/pb/chatto/api/v1/apiv1connect"
	"github.com/stretchr/testify/require"
)

func TestConnectPersonalKeys(t *testing.T) {
	s, ts := setupConnectTestServer(t, config.AuthConfig{})
	ctx := t.Context()
	u, err := s.core.CreateUser(ctx, core.SystemActorID, "personal-key", "Personal", "password123")
	require.NoError(t, err)
	token, err := s.core.CreateAuthToken(ctx, u.Id)
	require.NoError(t, err)
	client := apiv1connect.NewMyAccountServiceClient(ts.Client(), ts.URL+connectAPIPrefix)
	req := connect.NewRequest(&apiv1.CreatePersonalApiKeyRequest{ExpectedUserId: u.Id, Name: "test", CurrentPassword: "password123"})
	req.Header().Set("Authorization", "Bearer "+token)
	created, err := client.CreatePersonalApiKey(ctx, req)
	require.NoError(t, err)
	bearer := "Bearer " + created.Msg.ApiKey
	viewer := apiv1connect.NewViewerServiceClient(ts.Client(), ts.URL+connectAPIPrefix)
	read := connect.NewRequest(&apiv1.GetViewerRequest{})
	read.Header().Set("Authorization", bearer)
	_, err = viewer.GetViewer(ctx, read)
	require.NoError(t, err)
	req.Header().Set("Authorization", bearer)
	_, err = client.CreatePersonalApiKey(ctx, req)
	require.Equal(t, connect.CodePermissionDenied, connect.CodeOf(err))
	email := connect.NewRequest(&apiv1.RequestEmailVerificationRequest{ExpectedUserId: u.Id, Email: "test@example.org"})
	email.Header().Set("Authorization", bearer)
	_, err = client.RequestEmailVerification(ctx, email)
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
	revoke := connect.NewRequest(&apiv1.RevokePersonalApiKeyRequest{ExpectedUserId: u.Id, KeyId: created.Msg.Key.Id})
	revoke.Header().Set("Authorization", "Bearer "+token)
	_, err = client.RevokePersonalApiKey(ctx, revoke)
	require.NoError(t, err)
	_, err = viewer.GetViewer(ctx, read)
	require.Equal(t, connect.CodeUnauthenticated, connect.CodeOf(err))
}
