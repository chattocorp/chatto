//go:build !bootstrap && !test_endpoints

package http_server

import (
	"context"
	"testing"

	"connectrpc.com/connect"
	"github.com/chattocorp/chatto/cli/internal/config"
	operatorv1 "github.com/chattocorp/chatto/cli/internal/pb/chatto/operator/v1"
	"github.com/chattocorp/chatto/cli/internal/pb/chatto/operator/v1/operatorv1connect"
	"github.com/stretchr/testify/require"
)

func TestProductionDoesNotMountOperatorSeed(t *testing.T) {
	s, ts := setupConnectTestServerWithConfig(t, config.ChattoConfig{})
	const procedure = "/chatto.development.v1.DevelopmentSeedService/SeedData"
	require.False(t, allowsSystemKey(procedure))
	for _, handler := range s.connectAPI.Handlers() {
		require.NotEqual(t, "/chatto.development.v1.DevelopmentSeedService/", handler.ServicePath)
	}
	res, err := ts.Client().Post(ts.URL+connectAPIPrefix+procedure, "application/json", nil)
	require.NoError(t, err)
	res.Body.Close()
	require.Equal(t, 404, res.StatusCode)
	server := newOperatorAPITestServer(t, s)
	client := operatorv1connect.NewOperatorSeedServiceClient(server.Client(), server.URL+connectAPIPrefix)
	_, err = client.SeedData(context.Background(), connect.NewRequest(&operatorv1.SeedDataRequest{}))
	require.Equal(t, connect.CodeUnimplemented, connect.CodeOf(err))
}
