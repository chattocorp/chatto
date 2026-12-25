//go:build bootstrap || test_endpoints

package connectapi

import (
	"testing"

	"connectrpc.com/authn"
	"connectrpc.com/connect"
	"github.com/chattocorp/chatto/cli/internal/authctx"
	"github.com/chattocorp/chatto/cli/internal/core"
	dev "github.com/chattocorp/chatto/cli/internal/pb/chatto/development/v1"
	"github.com/stretchr/testify/require"
)

func TestDevelopmentSeedRequiresSystem(t *testing.T) {
	service := developmentSeedService{}
	request := connect.NewRequest(&dev.SeedDataRequest{})
	_, err := service.SeedData(t.Context(), request)
	require.Equal(t, connect.CodeUnauthenticated, connect.CodeOf(err))
	for _, kind := range []authctx.RuntimeCredentialKind{authctx.RuntimeCredentialKindCookieSession, authctx.RuntimeCredentialKindBearerToken, authctx.RuntimeCredentialKindPersonalAPIKey, authctx.RuntimeCredentialKindBotAPIKey} {
		ctx := authctx.WithCredential(t.Context(), authctx.RuntimeCredential{Kind: kind, Handle: "test", UserID: "account"})
		who, state := authctx.PrincipalForContext(ctx)
		require.Equal(t, authctx.PrincipalValid, state)
		_, err = service.SeedData(authn.SetInfo(ctx, who), request)
		require.ErrorIs(t, err, core.ErrPermissionDenied)
	}
}
