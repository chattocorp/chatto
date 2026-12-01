package core

import (
	"github.com/chattocorp/chatto/cli/internal/testutil"
	"github.com/stretchr/testify/require"
	"testing"
)

func TestRevokeUserSessions(t *testing.T) {
	c, _ := setupTestCore(t)
	ctx := testContext(t)
	userID := createGenerationZeroPasswordUser(t, c, "global-logout")
	cookie, _, err := c.CreateCookieSession(ctx, userID, "password_login")
	require.NoError(t, err)
	bearer, err := c.CreateBearerSessionWithSource(ctx, userID, "password_login")
	require.NoError(t, err)
	allowBotCreation(t, ctx, c, userID)
	bot, err := c.CreateBot(ctx, userID, "logout_bot", "Logout Bot")
	require.NoError(t, err)
	oauth, err := c.CreateOAuthBearerSessionForClient(ctx, userID, "https://client.example.test", mustCurrentAuthGeneration(t, c, userID))
	require.NoError(t, err)
	// Authorizing global logout must preserve the proof until its fact commits.
	id, valid, err := c.ValidateLogoutCredential(ctx, bearer.AccessToken, AuthTokenPresentationBearer)
	require.NoError(t, err)
	require.True(t, valid)
	require.Equal(t, userID, id)
	_, err = c.ValidatePresentedRuntimeCredential(ctx, bearer.AccessToken, AuthTokenPresentationBearer)
	require.NoError(t, err)
	before, err := c.PlanRealtimeReplay(ctx, userID, "", nil)
	require.NoError(t, err)
	require.NoError(t, c.RevokeUserSessions(ctx, userID))
	require.Positive(t, mustCurrentAuthGeneration(t, c, userID))
	_, err = c.ValidateBotAPIKey(ctx, bot.APIKey)
	require.NoError(t, err)
	_, err = c.ValidatePresentedRuntimeCredential(ctx, oauth.AccessToken, AuthTokenPresentationBearer)
	require.ErrorIs(t, err, ErrAuthTokenNotFound)
	_, valid, err = c.ValidateLogoutRefreshToken(ctx, oauth.RefreshToken)
	require.NoError(t, err)
	require.False(t, valid)
	_, err = c.ValidateCookieCredential(ctx, cookie)
	require.ErrorIs(t, err, ErrCookieSessionNotFound)
	_, err = c.ValidatePresentedRuntimeCredential(ctx, bearer.AccessToken, AuthTokenPresentationBearer)
	require.ErrorIs(t, err, ErrAuthTokenNotFound)
	_, revoked, err := c.RevokeRefreshTokenWithReasonResult(ctx, bearer.RefreshToken, "logout")
	require.NoError(t, err)
	require.False(t, revoked)
	fresh, _, err := c.CreateCookieSession(ctx, userID, "password_login")
	require.NoError(t, err)
	_, err = c.ValidateCookieCredential(ctx, fresh)
	require.NoError(t, err)
	freshBearer, err := c.CreateBearerSessionWithSource(ctx, userID, "password_login")
	require.NoError(t, err)
	_, err = c.ValidatePresentedRuntimeCredential(ctx, freshBearer.AccessToken, AuthTokenPresentationBearer)
	require.NoError(t, err)
	replay, err := c.PlanRealtimeReplay(ctx, userID, before.BoundaryCursor, nil)
	require.NoError(t, err)
	require.False(t, replay.Reset)
	require.Empty(t, replay.Events)
}

func TestSessionsRevokedStrictCheckWaitsForOtherReplica(t *testing.T) {
	ns, _ := testutil.StartNATS(t)
	first := startReplica(t, ns, testCoreConfig())
	second := startReplica(t, ns, testCoreConfig())
	ctx := testContext(t)
	id := createGenerationZeroPasswordUser(t, first, "global-replica")
	require.Zero(t, mustCurrentAuthGeneration(t, second, id))
	generation := checkWhileHeld(t, second.userModel.auth.Projector(), func() {
		require.NoError(t, first.RevokeUserSessions(ctx, id))
	}, func() uint64 { return mustCurrentAuthGeneration(t, second, id) })
	require.Positive(t, generation)
}

func TestValidateLogoutRefreshTokenGrantBoundary(t *testing.T) {
	c, _ := setupTestCore(t)
	ctx := testContext(t)
	userID := createGenerationZeroPasswordUser(t, c, "logout-grant")
	for _, scoped := range []bool{false, true} {
		resource := ""
		var scopes []string
		if scoped {
			resource = "https://server.example.test/mcp"
			scopes = []string{"chatto:rooms:read"}
		}
		credentials, err := c.CreateOAuthBearerSessionForClientGrant(ctx, userID, "https://client.example.test", resource, scopes, mustCurrentAuthGeneration(t, c, userID))
		require.NoError(t, err)
		id, valid, err := c.ValidateLogoutRefreshToken(ctx, credentials.RefreshToken)
		require.NoError(t, err)
		require.Equal(t, !scoped, valid)
		if scoped {
			require.Empty(t, id)
		} else {
			require.Equal(t, userID, id)
		}
	}
}
