package http_server

import (
	"net/http"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"

	"github.com/chattocorp/chatto/cli/internal/config"
	"github.com/chattocorp/chatto/cli/internal/core"
	"github.com/chattocorp/chatto/cli/internal/testutil"
)

// TestSignInRepairsConfiguredOwner covers an owner whose email was stored
// without the role, as after an interrupted request.
func TestSignInRepairsConfiguredOwner(t *testing.T) {
	gin.SetMode(gin.TestMode)
	issuer := newNoEmailOIDCIssuer(t, "client-id")
	defer issuer.Close()
	// The first core has no configured owners, so it stores only the email.
	var serving *core.ChattoCore
	ts, client, accounts := setupTestHTTPServerWithHook(t, func(s *HTTPServer) {
		var err error
		serving, err = core.NewChattoCore(testContext(t), s.nc, config.CoreConfig{
			SkipSetupWizard: true,
			Owners:          config.OwnersConfig{Emails: []string{"password@example.test", "provider@example.test"}},
		})
		require.NoError(t, err)
		testutil.StartService(t, "ChattoCore", serving.Run, serving.WaitForBoot)
		s.core = serving
		s.config.Webserver.URL = "http://chat.example"
		s.config.Auth.Providers = []config.AuthProviderConfig{{
			ID: "company", Type: config.AuthProviderTypeOpenIDConnect, IssuerURL: issuer.URL(),
			ClientID: "client-id", ClientSecret: "client-secret",
		}}
		s.setupOIDCRoutes()
	})
	ctx := testContext(t)
	for name, signIn := range map[string]func(userID string){
		"password": func(string) {
			require.Equal(t, http.StatusOK, postLogin(t, client, ts.URL, "password-user", "password123").StatusCode)
		},
		"provider": func(userID string) {
			require.NoError(t, accounts.LinkExternalIdentity(ctx, "company", config.AuthProviderTypeOpenIDConnect, issuer.URL(), "subject", userID))
			issuer.SetSubject("subject")
			require.Equal(t, "/chat", completeNoEmailOIDCLogin(t, client, ts.URL, "company", "/chat"))
		},
	} {
		t.Run(name, func(t *testing.T) {
			user, err := accounts.CreateVerifiedUser(ctx, core.SystemActorID, name+"-user", name, "password123", name+"@example.test")
			require.NoError(t, err)
			owner, err := accounts.IsServerOwner(ctx, user.Id)
			require.NoError(t, err)
			require.False(t, owner)
			// The serving core reads the email from its own projection.
			require.Eventually(t, func() bool {
				verified, err := serving.HasVerifiedEmail(ctx, user.Id)
				return err == nil && verified
			}, 5*time.Second, 10*time.Millisecond)
			signIn(user.Id)
			roles, err := accounts.GetRoleUsers(ctx, core.RoleOwner)
			require.NoError(t, err)
			require.Contains(t, roles, user.Id)
		})
	}
}
