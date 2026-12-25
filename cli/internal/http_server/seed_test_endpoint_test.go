//go:build test_endpoints

package http_server

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"connectrpc.com/connect"
	"github.com/chattocorp/chatto/cli/internal/config"
	"github.com/chattocorp/chatto/cli/internal/core"
	"github.com/chattocorp/chatto/cli/internal/email"
	developmentv1 "github.com/chattocorp/chatto/cli/internal/pb/chatto/development/v1"
	"github.com/chattocorp/chatto/cli/internal/pb/chatto/development/v1/developmentv1connect"
	"github.com/stretchr/testify/require"
)

func TestSeedEndpoint(t *testing.T) {
	server, client, c, _ := setupTestHTTPServerWithMailer(t)
	for _, tc := range []struct {
		body   string
		status int
	}{
		{`{"users":2,"rooms":2,"messages":4,"threadReplies":1,"seed":42}`, 200},
		{`{"users":2,"rooms":2,"messages":4,"threadReplies":1,"seed":42}`, 200},
		{`{"users":-1,"rooms":2}`, 400},
		{`{`, 400},
	} {
		response, err := client.Post(server.URL+"/auth/test/seed", "application/json", strings.NewReader(tc.body))
		require.NoError(t, err)
		require.Equal(t, tc.status, response.StatusCode)
		if tc.status == http.StatusOK {
			var result core.SeedResult
			require.NoError(t, json.NewDecoder(response.Body).Decode(&result))
			require.Len(t, result.Users, 2)
			require.Len(t, result.Rooms, 2)
			require.Len(t, result.Messages, 4)
			body, err := c.GetMessageBody(testContext(t), result.Messages[3].ID)
			require.NoError(t, err)
			require.Equal(t, result.Messages[3].Body, body)
		}
		require.NoError(t, response.Body.Close())
	}
}

func TestDevelopmentSeedRequiresSystem(t *testing.T) {
	key, hash := config.GenerateSystemKey()
	_, public := setupConnectTestServerWithConfig(t, config.ChattoConfig{SystemAPIKeys: []config.SystemAPIKey{{Name: "seed", KeyHash: hash, AllowedCIDRs: []string{"127.0.0.1/32"}}}})
	request := &developmentv1.SeedDataRequest{Seed: 1, Users: 2, Rooms: 1, Messages: 3, ThreadReplies: 1}
	publicClient := developmentv1connect.NewDevelopmentSeedServiceClient(public.Client(), public.URL+connectAPIPrefix)
	_, err := publicClient.SeedData(context.Background(), connect.NewRequest(request))
	require.Equal(t, connect.CodeUnauthenticated, connect.CodeOf(err))
	result, err := publicClient.SeedData(testContext(t), systemRequest(key, request))
	require.NoError(t, err)
	require.Len(t, result.Msg.Users, 2)
	require.Len(t, result.Msg.Messages, 3)
	_, err = publicClient.SeedData(testContext(t), systemRequest(key, request))
	require.NoError(t, err)
}

func TestSeededUserSessionUsesRealCookieAuthentication(t *testing.T) {
	server, client, c := setupTestHTTPServerWithHook(t, func(s *HTTPServer) {
		s.mockMailer = email.NewMockSender(true)
		s.setupConnectAPI()
	})
	scene, err := c.SeedData(testContext(t), core.SeedOptions{Seed: 42, Users: 1, Rooms: 1})
	require.NoError(t, err)
	response, err := client.Post(server.URL+"/auth/test/create-session", "application/json", strings.NewReader(`{"userId":"`+scene.Users[0].ID+`"}`))
	require.NoError(t, err)
	require.Equal(t, http.StatusOK, response.StatusCode)
	require.NoError(t, response.Body.Close())
	viewer, err := client.Post(server.URL+"/api/connect/chatto.api.v1.ViewerService/GetViewer", "application/json", strings.NewReader(`{}`))
	require.NoError(t, err)
	defer viewer.Body.Close()
	require.Equal(t, http.StatusOK, viewer.StatusCode)
	var body map[string]any
	require.NoError(t, json.NewDecoder(viewer.Body).Decode(&body))
	user := body["user"].(map[string]any)["profile"].(map[string]any)
	require.Equal(t, scene.Users[0].ID, user["id"])
	for _, body := range []string{`{}`, `{"userId":"missing"}`} {
		response, err := client.Post(server.URL+"/auth/test/create-session", "application/json", strings.NewReader(body))
		require.NoError(t, err)
		require.Contains(t, []int{http.StatusBadRequest, http.StatusNotFound}, response.StatusCode)
		require.NoError(t, response.Body.Close())
	}
}
