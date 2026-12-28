package http_server

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/chattocorp/chatto/cli/internal/readmodel"

	"connectrpc.com/connect"
	"github.com/chattocorp/chatto/cli/internal/authctx"
	"github.com/chattocorp/chatto/cli/internal/config"
	"github.com/chattocorp/chatto/cli/internal/connectapi"
	"github.com/chattocorp/chatto/cli/internal/core"
	authv1 "github.com/chattocorp/chatto/cli/internal/pb/chatto/auth/v1"
	"github.com/chattocorp/chatto/cli/internal/pb/chatto/auth/v1/authv1connect"
	evtv1 "github.com/chattocorp/chatto/cli/internal/pb/chatto/core/evt/v1"
	"github.com/chattocorp/chatto/cli/internal/testutil"
	"github.com/gin-contrib/sessions"
	"github.com/gin-contrib/sessions/cookie"
	"github.com/gin-gonic/gin"
	mcpauth "github.com/modelcontextprotocol/go-sdk/auth"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

const testOAuthClientID = "https://client.example/oauth/client-metadata.json"

type handlerRoundTripper struct{ handler http.Handler }

func (t handlerRoundTripper) RoundTrip(request *http.Request) (*http.Response, error) {
	clone := request.Clone(request.Context())
	clone.Host = clone.URL.Host
	recorder := httptest.NewRecorder()
	t.handler.ServeHTTP(recorder, clone)
	return recorder.Result(), nil
}

// setupOAuthServer creates a minimal HTTPServer with session middleware and OAuth endpoints.
func setupOAuthServer(t *testing.T) *HTTPServer {
	return setupOAuthServerWithTokenTTL(t, 0)
}

func setupOAuthServerWithTokenTTL(t *testing.T, tokenTTL time.Duration) *HTTPServer {
	t.Helper()
	return setupOAuthServerWithAuth(t, config.AuthConfig{TokenTTL: config.Duration(tokenTTL)})
}

func setupOAuthServerWithAuth(t *testing.T, auth config.AuthConfig) *HTTPServer {
	t.Helper()
	gin.SetMode(gin.TestMode)

	_, nc := testutil.StartSharedNATS(t)

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	t.Cleanup(cancel)

	chattoCore, err := core.NewChattoCore(ctx, nc, config.CoreConfig{
		AuthTokenTTL:              auth.TokenTTL.Duration(),
		AuthProviders:             auth.Providers,
		AuthLoopbackClientEnabled: auth.LoopbackClientEnabled,
		SkipSetupWizard:           true,
	})
	if err != nil {
		t.Fatalf("Failed to create ChattoCore: %v", err)
	}
	startCoreServices(t, chattoCore)

	// Create router with session middleware (required for OAuth authorize flow)
	router := gin.New()
	sessionStore := cookie.NewStore([]byte("test-secret-key-32-bytes-long!!"))
	sessionStore.Options(sessions.Options{
		MaxAge:   86400,
		HttpOnly: true,
		Secure:   false,
		Path:     "/",
	})
	router.Use(sessions.Sessions("chatto_session", sessionStore))

	s := &HTTPServer{
		config: config.ChattoConfig{
			Webserver: config.WebserverConfig{
				URL: "https://chatto.example",
			},
			Auth: auth,
		},
		nc:      nc,
		router:  router,
		core:    chattoCore,
		version: "test",
	}
	browserStore := newJetStreamBrowserSessionStore(chattoCore)
	s.browserSessions = newBrowserSessionManager(browserStore, s.config.Auth.TokenTTLOrDefault(), false)
	s.oauthClientResolveHook = func(_ context.Context, clientID string) (OAuthClient, bool, error) {
		if clientID != testOAuthClientID {
			return OAuthClient{}, false, nil
		}
		return OAuthClient{
			ClientID: clientID, ClientName: "Test Client", ClientURI: "https://client.example",
			RedirectURIs: []string{
				"https://chatto.example/servers/callback",
				"https://client.example/callback",
				"https://client.example/servers/callback",
				"https://client.example/servers/callback?mode=popup",
				"https://first.example/servers/callback",
				"https://second.example/servers/callback",
			},
		}, true, nil
	}
	s.setupOAuthRoutes()

	return s
}

func TestInjectUserIntoContextDoesNotRenewCookieCredential(t *testing.T) {
	s := setupOAuthServer(t)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	t.Cleanup(cancel)

	user, err := s.core.CreateUser(ctx, core.SystemActorID, "rotated-context-user", "Rotated Context User", "password123")
	if err != nil {
		t.Fatalf("CreateUser: %v", err)
	}
	sessionID, created, err := s.core.CreateCookieSession(ctx, user.Id, "password_login")
	if err != nil {
		t.Fatalf("CreateCookieSession: %v", err)
	}

	s.router.GET("/test/renewed-cookie-context", func(c *gin.Context) {
		request := s.injectUserIntoContext(c)
		credential, ok := authctx.CredentialForContext(request.Context())
		if !ok {
			c.Status(http.StatusUnauthorized)
			return
		}
		c.String(http.StatusOK, credential.Handle)
	})

	req := httptest.NewRequest(http.MethodGet, "/test/renewed-cookie-context", nil)
	req.AddCookie(&http.Cookie{Name: browserSessionCookieName, Value: sessionID})
	w := httptest.NewRecorder()
	s.router.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("rotation status = %d, want 200: %s", w.Code, w.Body.String())
	}
	renewedSessionID := w.Body.String()
	if renewedSessionID != sessionID {
		t.Fatalf("request context handle = %q, want stable handle %q", renewedSessionID, sessionID)
	}
	renewed, err := s.core.ValidateCookieCredential(ctx, sessionID)
	if err != nil {
		t.Fatalf("renewed cookie session validation: %v", err)
	}
	if !renewed.GetExpiresAt().AsTime().Equal(created.GetExpiresAt().AsTime()) {
		t.Fatalf("validated expiry = %v, want unchanged %v", renewed.GetExpiresAt(), created.GetExpiresAt())
	}
}

func loginOAuthTestUser(t *testing.T, s *HTTPServer, login string) ([]*http.Cookie, *readmodel.User) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	t.Cleanup(cancel)

	user, err := s.core.CreateUser(ctx, "", login, "OAuth Test User", "password123")
	if err != nil {
		t.Fatalf("CreateUser: %v", err)
	}

	s.router.GET("/test/login-"+login, func(c *gin.Context) {
		if err := s.createCookieSession(c, user.Id, "test"); err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
			return
		}
		c.Status(http.StatusNoContent)
	})

	req := httptest.NewRequest("GET", "/test/login-"+login, nil)
	w := httptest.NewRecorder()
	s.router.ServeHTTP(w, req)
	if w.Code != http.StatusNoContent {
		t.Fatalf("login fixture status = %d, want 204: %s", w.Code, w.Body.String())
	}
	return w.Result().Cookies(), user
}

func addCookies(req *http.Request, cookies []*http.Cookie) {
	for _, cookie := range cookies {
		req.AddCookie(cookie)
	}
}

func mergeCookies(cookies []*http.Cookie, updates []*http.Cookie) []*http.Cookie {
	byName := make(map[string]*http.Cookie, len(cookies)+len(updates))
	for _, cookie := range cookies {
		byName[cookie.Name] = cookie
	}
	for _, cookie := range updates {
		byName[cookie.Name] = cookie
	}
	out := make([]*http.Cookie, 0, len(byName))
	for _, cookie := range byName {
		out = append(out, cookie)
	}
	return out
}

func TestOAuthAuthorize_ValidParams(t *testing.T) {
	s := setupOAuthServer(t)

	verifier := "dBjftJeZ4CVP-mB92K27uhbUJU1p1r_wW1gFWFOEjXk"
	challenge := testutil.GenerateCodeChallenge(verifier)

	req := httptest.NewRequest("GET", "/oauth/authorize?"+url.Values{
		"response_type":         {"code"},
		"client_id":             {testOAuthClientID},
		"redirect_uri":          {"https://chatto.example/servers/callback"},
		"code_challenge":        {challenge},
		"code_challenge_method": {"S256"},
		"state":                 {"random123"},
	}.Encode(), nil)
	w := httptest.NewRecorder()
	s.router.ServeHTTP(w, req)

	// Should redirect to the login page (307)
	if w.Code != http.StatusTemporaryRedirect {
		t.Errorf("expected 307, got %d", w.Code)
	}

	location := w.Header().Get("Location")
	if !strings.HasPrefix(location, "/login?redirect=") || !strings.Contains(location, "oauth%2Fauthorize") {
		t.Errorf("expected redirect to /login?redirect=...oauth/authorize..., got %q", location)
	}
}

func TestOAuthAuthorize_UsesConfiguredProviderHint(t *testing.T) {
	s := setupOAuthServer(t)
	s.config.Auth.Providers = []config.AuthProviderConfig{
		{ID: "authling", Type: config.AuthProviderTypeOpenIDConnect},
	}

	requestURL := "/oauth/authorize?" + url.Values{
		"response_type":         {"code"},
		"client_id":             {testOAuthClientID},
		"redirect_uri":          {"https://chatto.example/servers/callback"},
		"code_challenge":        {testutil.GenerateCodeChallenge("dBjftJeZ4CVP-mB92K27uhbUJU1p1r_wW1gFWFOEjXk")},
		"code_challenge_method": {"S256"},
		"state":                 {"random123"},
		"provider_id":           {"authling"},
	}.Encode()
	req := httptest.NewRequest(http.MethodGet, requestURL, nil)
	w := httptest.NewRecorder()
	s.router.ServeHTTP(w, req)

	if w.Code != http.StatusTemporaryRedirect {
		t.Fatalf("authorize status = %d, want 307", w.Code)
	}
	if location := w.Header().Get("Location"); location != "/auth/providers/authling?redirect=%2Foauth%2Fauthorize" {
		t.Fatalf("authorize Location = %q, want configured provider start", location)
	}
}

func TestOAuthAuthorize_SignupHint(t *testing.T) {
	for _, hint := range []string{"signup", "unknown"} {
		t.Run(hint, func(t *testing.T) {
			s := setupOAuthServer(t)
			requestURL := "/oauth/authorize?" + url.Values{
				"response_type": {"code"}, "client_id": {testOAuthClientID},
				"redirect_uri":          {"https://chatto.example/servers/callback"},
				"code_challenge":        {testutil.GenerateCodeChallenge("signup-verifier")},
				"code_challenge_method": {"S256"}, "state": {"signup-state"},
				"screen_hint": {hint},
			}.Encode()
			w := httptest.NewRecorder()
			s.router.ServeHTTP(w, httptest.NewRequest(http.MethodGet, requestURL, nil))
			location, err := url.Parse(w.Header().Get("Location"))
			if err != nil {
				t.Fatal(err)
			}
			wantPath := "/login"
			if hint == "signup" {
				wantPath = "/register"
			}
			if w.Code != http.StatusTemporaryRedirect || location.Path != wantPath || location.Query().Get("redirect") != requestURL {
				t.Fatalf("unexpected authorization entry: status=%d path=%s", w.Code, location.Path)
			}
		})
	}
}

func TestOAuthAuthorize_IgnoresUnknownProviderHint(t *testing.T) {
	s := setupOAuthServer(t)

	requestURL := "/oauth/authorize?" + url.Values{
		"response_type":         {"code"},
		"client_id":             {testOAuthClientID},
		"redirect_uri":          {"https://chatto.example/servers/callback"},
		"code_challenge":        {testutil.GenerateCodeChallenge("dBjftJeZ4CVP-mB92K27uhbUJU1p1r_wW1gFWFOEjXk")},
		"code_challenge_method": {"S256"},
		"state":                 {"random123"},
		"provider_id":           {"not-configured"},
	}.Encode()
	req := httptest.NewRequest(http.MethodGet, requestURL, nil)
	w := httptest.NewRecorder()
	s.router.ServeHTTP(w, req)

	if w.Code != http.StatusTemporaryRedirect {
		t.Fatalf("authorize status = %d, want 307", w.Code)
	}
	if location := w.Header().Get("Location"); !strings.HasPrefix(location, "/login?redirect=") {
		t.Fatalf("authorize Location = %q, want regular login", location)
	}
}

func TestOAuthAuthorize_ReturnsUnavailableWhenCookieValidationStorageFails(t *testing.T) {
	s := setupOAuthServer(t)
	cookies, _ := loginOAuthTestUser(t, s, "oauth-storage-unavailable")

	req := httptest.NewRequest(http.MethodGet, "/oauth/authorize?"+url.Values{
		"response_type":         {"code"},
		"client_id":             {testOAuthClientID},
		"redirect_uri":          {"https://chatto.example/servers/callback"},
		"code_challenge":        {testutil.GenerateCodeChallenge("dBjftJeZ4CVP-mB92K27uhbUJU1p1r_wW1gFWFOEjXk")},
		"code_challenge_method": {"S256"},
	}.Encode(), nil)
	addCookies(req, cookies)
	canceled, cancel := context.WithCancel(req.Context())
	cancel()
	req = req.WithContext(canceled)

	w := httptest.NewRecorder()
	s.router.ServeHTTP(w, req)

	if w.Code != http.StatusServiceUnavailable {
		t.Fatalf("authorize status = %d, want 503: %s", w.Code, w.Body.String())
	}
	if location := w.Header().Get("Location"); location != "" {
		t.Fatalf("authorize redirected during storage failure: %q", location)
	}
}

func TestOAuthAuthorize_MissingParams(t *testing.T) {
	s := setupOAuthServer(t)

	tests := []struct {
		name   string
		params url.Values
		errMsg string
	}{
		{
			"missing response_type",
			url.Values{
				"client_id":             {testOAuthClientID},
				"redirect_uri":          {"https://chatto.example/servers/callback"},
				"code_challenge":        {"challenge"},
				"code_challenge_method": {"S256"},
			},
			"unsupported_response_type",
		},
		{
			"missing client_id",
			url.Values{
				"response_type":         {"code"},
				"redirect_uri":          {"https://chatto.example/servers/callback"},
				"code_challenge":        {"challenge"},
				"code_challenge_method": {"S256"},
			},
			"invalid_request",
		},
		{
			"missing redirect_uri",
			url.Values{
				"response_type":         {"code"},
				"client_id":             {testOAuthClientID},
				"code_challenge":        {"challenge"},
				"code_challenge_method": {"S256"},
			},
			"invalid_request",
		},
		{
			"missing code_challenge",
			url.Values{
				"response_type":         {"code"},
				"client_id":             {testOAuthClientID},
				"redirect_uri":          {"https://chatto.example/servers/callback"},
				"code_challenge_method": {"S256"},
			},
			"invalid_request",
		},
		{
			"wrong code_challenge_method",
			url.Values{
				"response_type":         {"code"},
				"client_id":             {testOAuthClientID},
				"redirect_uri":          {"https://chatto.example/servers/callback"},
				"code_challenge":        {"challenge"},
				"code_challenge_method": {"plain"},
			},
			"invalid_request",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			req := httptest.NewRequest("GET", "/oauth/authorize?"+tt.params.Encode(), nil)
			w := httptest.NewRecorder()
			s.router.ServeHTTP(w, req)

			if w.Code != http.StatusBadRequest {
				t.Errorf("expected 400, got %d", w.Code)
			}

			var resp map[string]string
			json.Unmarshal(w.Body.Bytes(), &resp)
			if resp["error"] != tt.errMsg {
				t.Errorf("expected error %q, got %q", tt.errMsg, resp["error"])
			}
		})
	}
}

func TestOAuthAuthorize_InvalidRedirectURI(t *testing.T) {
	s := setupOAuthServer(t)

	tests := []struct {
		name        string
		redirectURI string
	}{
		{"plain HTTP", "http://example.com/callback"},
		{"unconfigured HTTPS origin", "https://evil.example/callback"},
		{"no scheme", "example.com/callback"},
		{"ftp scheme", "ftp://example.com/callback"},
		{"fragment", "https://chatto.example/callback#frag"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			req := httptest.NewRequest("GET", "/oauth/authorize?"+url.Values{
				"response_type":         {"code"},
				"client_id":             {testOAuthClientID},
				"redirect_uri":          {tt.redirectURI},
				"code_challenge":        {"challenge"},
				"code_challenge_method": {"S256"},
			}.Encode(), nil)
			w := httptest.NewRecorder()
			s.router.ServeHTTP(w, req)

			if w.Code != http.StatusBadRequest {
				t.Errorf("expected 400 for redirect_uri %q, got %d", tt.redirectURI, w.Code)
			}
		})
	}
}

func TestOAuthAuthorize_AllowsExactCIMDRedirectWithoutOriginConfiguration(t *testing.T) {
	s := setupOAuthServer(t)
	clientID, metadataServer := newOAuthCIMDTestServer(t, "https://client.example/servers/callback?mode=popup")
	resolver, err := newOAuthClientResolver("http://localhost:4000", metadataServer.Client())
	if err != nil {
		t.Fatal(err)
	}
	s.oauthClientResolver = resolver

	req := httptest.NewRequest(http.MethodGet, "/oauth/authorize?"+url.Values{
		"response_type":         {"code"},
		"client_id":             {clientID},
		"redirect_uri":          {"https://client.example/servers/callback?mode=popup"},
		"code_challenge":        {"challenge"},
		"code_challenge_method": {"S256"},
	}.Encode(), nil)
	w := httptest.NewRecorder()
	s.router.ServeHTTP(w, req)

	if w.Code != http.StatusTemporaryRedirect {
		t.Fatalf("status = %d, want 307: %s", w.Code, w.Body.String())
	}
}

func TestOAuthAuthorize_AllowsNativeLoopbackIPRedirectWithEphemeralPort(t *testing.T) {
	s := setupOAuthServer(t)
	s.oauthClientResolveHook = func(_ context.Context, clientID string) (OAuthClient, bool, error) {
		return OAuthClient{
			ClientID: clientID, ClientName: "Native Tool", ClientURI: "https://native.example",
			RedirectURIs: []string{"http://127.0.0.1:41000/oauth/callback"},
			Native:       true,
		}, true, nil
	}

	req := httptest.NewRequest(http.MethodGet, "/oauth/authorize?"+url.Values{
		"response_type":         {"code"},
		"client_id":             {"https://native.example/oauth/metadata.json"},
		"redirect_uri":          {"http://127.0.0.1:52000/oauth/callback"},
		"code_challenge":        {"challenge"},
		"code_challenge_method": {"S256"},
	}.Encode(), nil)
	w := httptest.NewRecorder()
	s.router.ServeHTTP(w, req)

	if w.Code != http.StatusTemporaryRedirect {
		t.Fatalf("status = %d, want 307: %s", w.Code, w.Body.String())
	}
}

func TestOAuthAuthorize_RejectsBlockedClient(t *testing.T) {
	s := setupOAuthServer(t)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	t.Cleanup(cancel)
	admin, err := s.core.CreateUser(ctx, core.SystemActorID, "blocked-client-admin", "Blocked Client Admin", "password123")
	if err != nil {
		t.Fatal(err)
	}
	if err := s.core.AssignAdminRole(ctx, admin.Id); err != nil {
		t.Fatal(err)
	}
	if err := s.core.RecordOAuthClientAuthorization(ctx, admin.Id, testOAuthClientID, "Test Client", "https://client.example", "https://client.example", evtv1.OAuthClientSource_OAUTH_CLIENT_SOURCE_CIMD); err != nil {
		t.Fatal(err)
	}
	if _, err := s.core.UpdateOAuthClientPolicy(ctx, admin.Id, testOAuthClientID, evtv1.OAuthClientPolicy_OAUTH_CLIENT_POLICY_BLOCKED); err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest(http.MethodGet, "/oauth/authorize?"+url.Values{
		"response_type":         {"code"},
		"client_id":             {testOAuthClientID},
		"redirect_uri":          {"https://client.example/callback"},
		"code_challenge":        {"challenge"},
		"code_challenge_method": {"S256"},
	}.Encode(), nil)
	w := httptest.NewRecorder()
	s.router.ServeHTTP(w, req)
	if w.Code != http.StatusBadRequest || !strings.Contains(w.Body.String(), `"invalid_client"`) {
		t.Fatalf("blocked authorize status/body = %d/%s", w.Code, w.Body.String())
	}
}

func TestOAuthAuthorize_TrustedClientStillRequiresUserConsent(t *testing.T) {
	s := setupOAuthServer(t)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	t.Cleanup(cancel)
	admin, err := s.core.CreateUser(ctx, core.SystemActorID, "trusted-client-admin", "Trusted Client Admin", "password123")
	if err != nil {
		t.Fatal(err)
	}
	if err := s.core.AssignAdminRole(ctx, admin.Id); err != nil {
		t.Fatal(err)
	}
	if err := s.core.RecordOAuthClientAuthorization(ctx, admin.Id, testOAuthClientID, "Test Client", "https://client.example", "https://client.example", evtv1.OAuthClientSource_OAUTH_CLIENT_SOURCE_CIMD); err != nil {
		t.Fatal(err)
	}
	if _, err := s.core.UpdateOAuthClientPolicy(ctx, admin.Id, testOAuthClientID, evtv1.OAuthClientPolicy_OAUTH_CLIENT_POLICY_TRUSTED); err != nil {
		t.Fatal(err)
	}

	cookies, _ := loginOAuthTestUser(t, s, "trusted-client-new-user")
	req := httptest.NewRequest(http.MethodGet, "/oauth/authorize?"+url.Values{
		"response_type":         {"code"},
		"client_id":             {testOAuthClientID},
		"redirect_uri":          {"https://client.example/callback"},
		"code_challenge":        {"challenge"},
		"code_challenge_method": {"S256"},
	}.Encode(), nil)
	addCookies(req, cookies)
	w := httptest.NewRecorder()
	s.router.ServeHTTP(w, req)

	if w.Code != http.StatusTemporaryRedirect || w.Header().Get("Location") != "/oauth/consent" {
		t.Fatalf("trusted-client authorize status/location = %d/%q, want consent: %s", w.Code, w.Header().Get("Location"), w.Body.String())
	}
}

func TestOAuthToken_RejectsClientBlockedAfterCodeIssuance(t *testing.T) {
	s := setupOAuthServer(t)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	t.Cleanup(cancel)
	admin, err := s.core.CreateUser(ctx, core.SystemActorID, "blocked-exchange-admin", "Blocked Exchange Admin", "password123")
	if err != nil {
		t.Fatal(err)
	}
	if err := s.core.AssignAdminRole(ctx, admin.Id); err != nil {
		t.Fatal(err)
	}
	if err := s.core.RecordOAuthClientAuthorization(ctx, admin.Id, testOAuthClientID, "Test Client", "https://client.example", "https://client.example", evtv1.OAuthClientSource_OAUTH_CLIENT_SOURCE_CIMD); err != nil {
		t.Fatal(err)
	}
	verifier := "dBjftJeZ4CVP-mB92K27uhbUJU1p1r_wW1gFWFOEjXk"
	redirectURI := "https://client.example/callback"
	generation, err := s.core.CurrentAuthGeneration(ctx, admin.Id)
	if err != nil {
		t.Fatal(err)
	}
	code, err := s.core.CreateAuthCodeForClientGeneration(ctx, admin.Id, testOAuthClientID, redirectURI, testutil.GenerateCodeChallenge(verifier), "S256", generation)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.core.UpdateOAuthClientPolicy(ctx, admin.Id, testOAuthClientID, evtv1.OAuthClientPolicy_OAUTH_CLIENT_POLICY_BLOCKED); err != nil {
		t.Fatal(err)
	}
	body, _ := json.Marshal(map[string]string{
		"grant_type": "authorization_code", "code": code, "code_verifier": verifier,
		"redirect_uri": redirectURI, "client_id": testOAuthClientID,
	})
	req := httptest.NewRequest(http.MethodPost, "/oauth/token", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	s.router.ServeHTTP(w, req)
	if w.Code != http.StatusBadRequest || !strings.Contains(w.Body.String(), `"invalid_client"`) {
		t.Fatalf("blocked token exchange status/body = %d/%s", w.Code, w.Body.String())
	}
}

func TestOAuthAuthorize_RejectsRedirectNotRegisteredByCIMD(t *testing.T) {
	s := setupOAuthServer(t)
	clientID, metadataServer := newOAuthCIMDTestServer(t, "https://client.example/servers/callback?mode=popup")
	resolver, err := newOAuthClientResolver("http://localhost:4000", metadataServer.Client())
	if err != nil {
		t.Fatal(err)
	}
	s.oauthClientResolver = resolver

	req := httptest.NewRequest(http.MethodGet, "/oauth/authorize?"+url.Values{
		"response_type":         {"code"},
		"client_id":             {clientID},
		"redirect_uri":          {"https://client.example/servers/callback"},
		"code_challenge":        {"challenge"},
		"code_challenge_method": {"S256"},
	}.Encode(), nil)
	w := httptest.NewRecorder()
	s.router.ServeHTTP(w, req)

	if w.Code != http.StatusBadRequest || !strings.Contains(w.Body.String(), "not registered") {
		t.Fatalf("status = %d, body = %s", w.Code, w.Body.String())
	}
}

func TestOAuthAuthorize_NativeRedirectReachesConsent(t *testing.T) {
	t.Run("CIMD", func(t *testing.T) { testNativeOAuthConsent(t, false) })
	t.Run("built-in mobile", func(t *testing.T) { testNativeOAuthConsent(t, true) })
}

func testNativeOAuthConsent(t *testing.T, mobile bool) {
	t.Helper()
	s := setupOAuthServer(t)
	cookies, _ := loginOAuthTestUser(t, s, "native-oauth-consent")
	redirectURI := config.ChattoMobileOAuthCallback
	clientID := config.ChattoMobileClientID
	if !mobile {
		redirectURI = "com.example.chatto:/oauth/callback"
		var metadataServer *httptest.Server
		clientID, metadataServer = newOAuthCIMDTestServerForApplication(t, redirectURI, "native")
		resolver, err := newOAuthClientResolver("http://localhost:4000", metadataServer.Client())
		if err != nil {
			t.Fatal(err)
		}
		s.oauthClientResolver = resolver
	}

	req := httptest.NewRequest(http.MethodGet, "/oauth/authorize?"+url.Values{
		"response_type":         {"code"},
		"client_id":             {clientID},
		"redirect_uri":          {redirectURI},
		"code_challenge":        {"challenge"},
		"code_challenge_method": {"S256"},
	}.Encode(), nil)
	addCookies(req, cookies)
	w := httptest.NewRecorder()
	s.router.ServeHTTP(w, req)
	if w.Code != http.StatusTemporaryRedirect || w.Header().Get("Location") != "/oauth/consent" {
		t.Fatalf("authorize status/location = %d/%q: %s", w.Code, w.Header().Get("Location"), w.Body.String())
	}
	cookies = mergeCookies(cookies, w.Result().Cookies())

	consentReq := httptest.NewRequest(http.MethodGet, "/oauth/consent/request", nil)
	addCookies(consentReq, cookies)
	consentW := httptest.NewRecorder()
	s.router.ServeHTTP(consentW, consentReq)
	if consentW.Code != http.StatusOK {
		t.Fatalf("consent status = %d: %s", consentW.Code, consentW.Body.String())
	}
	var response map[string]string
	if err := json.Unmarshal(consentW.Body.Bytes(), &response); err != nil {
		t.Fatal(err)
	}
	wantCallback, err := url.Parse(redirectURI)
	if err != nil {
		t.Fatal(err)
	}
	if response["redirectOrigin"] != wantCallback.Scheme+":" {
		t.Fatalf("redirectOrigin = %q", response["redirectOrigin"])
	}

	approveReq := httptest.NewRequest(http.MethodPost, "/oauth/consent/approve", shownConsentRequest(t, s, cookies))
	addCookies(approveReq, cookies)
	approveW := httptest.NewRecorder()
	s.router.ServeHTTP(approveW, approveReq)
	if approveW.Code != http.StatusOK {
		t.Fatalf("approve status = %d: %s", approveW.Code, approveW.Body.String())
	}
	var approval map[string]string
	if err := json.Unmarshal(approveW.Body.Bytes(), &approval); err != nil {
		t.Fatal(err)
	}
	redirect, err := url.Parse(approval["redirectUrl"])
	if err != nil {
		t.Fatal(err)
	}
	if redirect.Scheme != wantCallback.Scheme || redirect.Path != wantCallback.Path || redirect.Query().Get("code") == "" {
		t.Fatalf("native approval redirect = %q", approval["redirectUrl"])
	}
}

func TestOAuthAuthorize_LargeValidCIMDMetadataSurvivesConsentRedirect(t *testing.T) {
	s := setupOAuthServer(t)
	cookies, _ := loginOAuthTestUser(t, s, "large-cimd-consent")
	redirectURI := "https://callback.example/" + strings.Repeat("r", 1900)
	var clientID string
	var metadataOrigin string
	metadataServer := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(cimdDocument{
			ClientID: clientID, ClientName: strings.Repeat("N", 100),
			ClientURI:       metadataOrigin + "/products/chatto?account=person@example.com",
			ApplicationType: "web", RedirectURIs: []string{redirectURI}, TokenEndpointAuthMethod: "none",
			GrantTypes: []string{"authorization_code"}, ResponseTypes: []string{"code"},
		})
	}))
	t.Cleanup(metadataServer.Close)
	metadataOrigin = metadataServer.URL
	clientID = metadataServer.URL + "/" + strings.Repeat("c", 1900)
	resolver, err := newOAuthClientResolver("http://localhost:4000", metadataServer.Client())
	if err != nil {
		t.Fatal(err)
	}
	s.oauthClientResolver = resolver

	authorizeReq := httptest.NewRequest(http.MethodGet, "/oauth/authorize?"+url.Values{
		"response_type": {"code"}, "client_id": {clientID}, "redirect_uri": {redirectURI},
		"code_challenge": {"challenge"}, "code_challenge_method": {"S256"},
	}.Encode(), nil)
	addCookies(authorizeReq, cookies)
	authorizeW := httptest.NewRecorder()
	s.router.ServeHTTP(authorizeW, authorizeReq)
	if authorizeW.Code != http.StatusTemporaryRedirect || authorizeW.Header().Get("Location") != "/oauth/consent" {
		t.Fatalf("authorize status/location = %d/%q: %s", authorizeW.Code, authorizeW.Header().Get("Location"), authorizeW.Body.String())
	}
	cookies = mergeCookies(cookies, authorizeW.Result().Cookies())

	consentReq := httptest.NewRequest(http.MethodGet, "/oauth/consent/request", nil)
	addCookies(consentReq, cookies)
	consentW := httptest.NewRecorder()
	s.router.ServeHTTP(consentW, consentReq)
	if consentW.Code != http.StatusOK {
		t.Fatalf("consent status = %d: %s", consentW.Code, consentW.Body.String())
	}
	var response map[string]string
	if err := json.Unmarshal(consentW.Body.Bytes(), &response); err != nil {
		t.Fatal(err)
	}
	if response["clientId"] != clientID || response["redirectUri"] != redirectURI {
		t.Fatalf("consent request lost large validated metadata")
	}
}

func newOAuthCIMDTestServer(t *testing.T, redirectURI string) (string, *httptest.Server) {
	return newOAuthCIMDTestServerForApplication(t, redirectURI, "web")
}

func newOAuthCIMDTestServerForApplication(t *testing.T, redirectURI, applicationType string) (string, *httptest.Server) {
	t.Helper()
	var clientID string
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(cimdDocument{
			ClientID: clientID, ClientName: "Remote Chatto",
			ApplicationType: applicationType, RedirectURIs: []string{redirectURI}, TokenEndpointAuthMethod: "none",
			GrantTypes: []string{"authorization_code"}, ResponseTypes: []string{"code"},
		})
	}))
	t.Cleanup(server.Close)
	clientID = server.URL + "/oauth/client-metadata.json"
	return clientID, server
}

func TestOAuthAuthorize_RejectsUnconfiguredRedirectForAuthenticatedUser(t *testing.T) {
	s := setupOAuthServer(t)
	cookies, _ := loginOAuthTestUser(t, s, "oauth-victim")

	verifier := "dBjftJeZ4CVP-mB92K27uhbUJU1p1r_wW1gFWFOEjXk"
	challenge := testutil.GenerateCodeChallenge(verifier)
	req := httptest.NewRequest("GET", "/oauth/authorize?"+url.Values{
		"response_type":         {"code"},
		"client_id":             {testOAuthClientID},
		"redirect_uri":          {"https://evil.example/callback"},
		"code_challenge":        {challenge},
		"code_challenge_method": {"S256"},
		"state":                 {"attacker-state"},
	}.Encode(), nil)
	addCookies(req, cookies)

	w := httptest.NewRecorder()
	s.router.ServeHTTP(w, req)

	if w.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for unconfigured redirect, got %d: location=%q body=%s", w.Code, w.Header().Get("Location"), w.Body.String())
	}
	if location := w.Header().Get("Location"); strings.Contains(location, "code=") {
		t.Fatalf("unconfigured redirect minted code in Location %q", location)
	}
}

func TestOAuthAuthorize_AuthenticatedTrustedRedirectRequiresConsent(t *testing.T) {
	s := setupOAuthServer(t)
	cookies, _ := loginOAuthTestUser(t, s, "oauth-consent-required")

	challenge := testutil.GenerateCodeChallenge("dBjftJeZ4CVP-mB92K27uhbUJU1p1r_wW1gFWFOEjXk")
	req := httptest.NewRequest("GET", "/oauth/authorize?"+url.Values{
		"response_type":         {"code"},
		"client_id":             {testOAuthClientID},
		"redirect_uri":          {"https://client.example/servers/callback"},
		"code_challenge":        {challenge},
		"code_challenge_method": {"S256"},
		"state":                 {"state123"},
	}.Encode(), nil)
	addCookies(req, cookies)

	w := httptest.NewRecorder()
	s.router.ServeHTTP(w, req)

	if w.Code != http.StatusTemporaryRedirect {
		t.Fatalf("expected 307 to consent page, got %d: %s", w.Code, w.Body.String())
	}
	if location := w.Header().Get("Location"); location != "/oauth/consent" {
		t.Fatalf("Location = %q, want /oauth/consent", location)
	}
	if location := w.Header().Get("Location"); strings.Contains(location, "code=") {
		t.Fatalf("consent redirect minted code in Location %q", location)
	}
}

func TestOAuthAuthorize_RejectsScopeWithoutResource(t *testing.T) {
	s := setupOAuthServer(t)
	s.config.MCP = config.MCPConfig{Enabled: true}
	cookies, _ := loginOAuthTestUser(t, s, "oauth-scope-without-resource")

	params := url.Values{
		"response_type":         {"code"},
		"client_id":             {testOAuthClientID},
		"redirect_uri":          {"https://client.example/servers/callback"},
		"code_challenge":        {testutil.GenerateCodeChallenge("dBjftJeZ4CVP-mB92K27uhbUJU1p1r_wW1gFWFOEjXk")},
		"code_challenge_method": {"S256"},
		"scope":                 {strings.Join(config.MCPOAuthScopes(), " ")},
	}
	req := httptest.NewRequest(http.MethodGet, "/oauth/authorize?"+params.Encode(), nil)
	addCookies(req, cookies)
	w := httptest.NewRecorder()
	s.router.ServeHTTP(w, req)

	if w.Code != http.StatusBadRequest {
		t.Fatalf("scope without resource status = %d, want %d: %s", w.Code, http.StatusBadRequest, w.Body.String())
	}
	var response struct {
		Error string `json:"error"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &response); err != nil {
		t.Fatalf("decode error response: %v", err)
	}
	if response.Error != "invalid_scope" {
		t.Fatalf("error = %q, want invalid_scope", response.Error)
	}
	if location := w.Header().Get("Location"); location != "" {
		t.Fatalf("scope without resource redirected to %q", location)
	}
}

func TestValidOAuthGrantAcceptsOnlyConfiguredMCPResources(t *testing.T) {
	s := setupOAuthServer(t)
	s.config.MCP = config.MCPConfig{Enabled: true}
	s.config.Webserver.AllowedOrigins = []string{"https://alias.example", "*"}

	for _, resource := range []string{"https://chatto.example/mcp", "https://alias.example/mcp"} {
		if !s.validOAuthGrant(resource, config.MCPOAuthScopes()) {
			t.Fatalf("configured resource %q was rejected", resource)
		}
	}
	for _, resource := range []string{"https://wrong.example/mcp", "https://alias.example/other"} {
		if s.validOAuthGrant(resource, config.MCPOAuthScopes()) {
			t.Fatalf("unconfigured resource %q was accepted", resource)
		}
	}
	for _, scopes := range [][]string{nil, {"chatto:unknown"}, {config.MCPRoomsReadScope, "chatto:unknown"}} {
		if s.validOAuthGrant("https://chatto.example/mcp", scopes) {
			t.Fatalf("invalid scope set %v was accepted", scopes)
		}
	}
}

func TestOAuthAuthorize_FreshRequestOverwritesPendingConsent(t *testing.T) {
	s := setupOAuthServer(t)
	cookies, _ := loginOAuthTestUser(t, s, "oauth-consent-overwrite")

	challenge := testutil.GenerateCodeChallenge("dBjftJeZ4CVP-mB92K27uhbUJU1p1r_wW1gFWFOEjXk")
	firstParams := url.Values{
		"response_type":         {"code"},
		"client_id":             {testOAuthClientID},
		"redirect_uri":          {"https://first.example/servers/callback"},
		"code_challenge":        {challenge},
		"code_challenge_method": {"S256"},
		"state":                 {"first-state"},
	}
	firstReq := httptest.NewRequest("GET", "/oauth/authorize?"+firstParams.Encode(), nil)
	addCookies(firstReq, cookies)
	firstW := httptest.NewRecorder()
	s.router.ServeHTTP(firstW, firstReq)
	if firstW.Code != http.StatusTemporaryRedirect || firstW.Header().Get("Location") != "/oauth/consent" {
		t.Fatalf("first authorize status/location = %d/%q", firstW.Code, firstW.Header().Get("Location"))
	}
	cookies = mergeCookies(cookies, firstW.Result().Cookies())

	secondParams := url.Values{
		"response_type":         {"code"},
		"client_id":             {testOAuthClientID},
		"redirect_uri":          {"https://second.example/servers/callback"},
		"code_challenge":        {challenge},
		"code_challenge_method": {"S256"},
		"state":                 {"second-state"},
	}
	secondReq := httptest.NewRequest("GET", "/oauth/authorize?"+secondParams.Encode(), nil)
	addCookies(secondReq, cookies)
	secondW := httptest.NewRecorder()
	s.router.ServeHTTP(secondW, secondReq)
	if secondW.Code != http.StatusTemporaryRedirect || secondW.Header().Get("Location") != "/oauth/consent" {
		t.Fatalf("second authorize status/location = %d/%q", secondW.Code, secondW.Header().Get("Location"))
	}
	cookies = mergeCookies(cookies, secondW.Result().Cookies())

	requestReq := httptest.NewRequest("GET", "/oauth/consent/request", nil)
	addCookies(requestReq, cookies)
	requestW := httptest.NewRecorder()
	s.router.ServeHTTP(requestW, requestReq)
	if requestW.Code != http.StatusOK {
		t.Fatalf("consent request status = %d: %s", requestW.Code, requestW.Body.String())
	}
	var requestResp map[string]string
	if err := json.Unmarshal(requestW.Body.Bytes(), &requestResp); err != nil {
		t.Fatalf("decode consent request: %v", err)
	}
	if requestResp["redirectOrigin"] != "https://second.example" {
		t.Fatalf("redirectOrigin = %q, want second origin", requestResp["redirectOrigin"])
	}
	if requestResp["redirectUri"] != "https://second.example/servers/callback" {
		t.Fatalf("redirectUri = %q, want second callback", requestResp["redirectUri"])
	}

	approveReq := httptest.NewRequest("POST", "/oauth/consent/approve", shownConsentRequest(t, s, cookies))
	addCookies(approveReq, cookies)
	approveW := httptest.NewRecorder()
	s.router.ServeHTTP(approveW, approveReq)
	if approveW.Code != http.StatusOK {
		t.Fatalf("approve status = %d: %s", approveW.Code, approveW.Body.String())
	}
	var approveResp map[string]string
	if err := json.Unmarshal(approveW.Body.Bytes(), &approveResp); err != nil {
		t.Fatalf("decode approve response: %v", err)
	}
	redirectURL := approveResp["redirectUrl"]
	if !strings.HasPrefix(redirectURL, "https://second.example/servers/callback?") ||
		!strings.Contains(redirectURL, "code=") ||
		!strings.Contains(redirectURL, "state=second-state") ||
		strings.Contains(redirectURL, "first.example") ||
		strings.Contains(redirectURL, "first-state") {
		t.Fatalf("fresh authorize did not replace stale pending request, redirectUrl=%q", redirectURL)
	}
}

func TestOAuthAuthorizeExternalIdentityCreateEstablishesCookieSession(t *testing.T) {
	s := setupOAuthServer(t)
	s.setupConnectAPI()
	ts := httptest.NewServer(s.router)
	t.Cleanup(ts.Close)

	jar, err := cookiejar.New(nil)
	if err != nil {
		t.Fatalf("cookiejar.New: %v", err)
	}
	client := ts.Client()
	client.Jar = jar
	client.CheckRedirect = func(_ *http.Request, _ []*http.Request) error {
		return http.ErrUseLastResponse
	}

	verifier := "dBjftJeZ4CVP-mB92K27uhbUJU1p1r_wW1gFWFOEjXk"
	challenge := testutil.GenerateCodeChallenge(verifier)
	redirectURI := "https://client.example/callback"
	state := "sso-create-oauth-state"
	authorizeURL := ts.URL + "/oauth/authorize?" + url.Values{
		"response_type":         {"code"},
		"client_id":             {testOAuthClientID},
		"redirect_uri":          {redirectURI},
		"code_challenge":        {challenge},
		"code_challenge_method": {"S256"},
		"state":                 {state},
	}.Encode()

	authorizeResp, err := client.Get(authorizeURL)
	if err != nil {
		t.Fatalf("initial authorize: %v", err)
	}
	_ = authorizeResp.Body.Close()
	if authorizeResp.StatusCode != http.StatusTemporaryRedirect {
		t.Fatalf("initial authorize status = %d, want 307", authorizeResp.StatusCode)
	}
	if location := authorizeResp.Header.Get("Location"); !strings.HasPrefix(location, "/login?redirect=") {
		t.Fatalf("initial authorize Location = %q, want login redirect", location)
	}

	ctx := context.Background()
	createToken, err := s.core.CreatePendingExternalIdentityCreateFlow(ctx, core.PendingExternalIdentityFlow{
		ProviderID:      "github-main",
		ProviderType:    config.AuthProviderTypeGitHub,
		ProviderLabel:   "GitHub",
		Issuer:          "github-main",
		Subject:         "sso-oauth-create-subject",
		LoginHint:       "sso-oauth-created",
		DisplayNameHint: "SSO OAuth Created",
	})
	if err != nil {
		t.Fatalf("CreatePendingExternalIdentityCreateFlow: %v", err)
	}

	authClient := authv1connect.NewExternalIdentityAuthServiceClient(client, ts.URL+connectAPIPrefix)
	createRequest := connect.NewRequest(&authv1.CreateExternalIdentityAccountRequest{
		Token: createToken,
		Login: "sso-oauth-created",
	})
	createRequest.Header().Set(connectapi.BrowserAuthenticationModeHeader, connectapi.BrowserAuthenticationModeCookie)
	created, err := authClient.CreateExternalIdentityAccount(ctx, createRequest)
	if err != nil {
		t.Fatalf("CreateExternalIdentityAccount: %v", err)
	}
	if created.Msg.GetToken() != "" || created.Msg.GetRefreshToken() != "" {
		t.Fatal("browser external-identity account creation returned bearer credentials")
	}
	if err := s.core.GrantOAuthClientConsent(ctx, created.Msg.GetUserId(), testOAuthClientID, "Test Client", "https://client.example", "https://client.example"); err != nil {
		t.Fatalf("GrantOAuthClientConsent: %v", err)
	}

	resumeResp, err := client.Get(ts.URL + "/oauth/authorize")
	if err != nil {
		t.Fatalf("resume authorize: %v", err)
	}
	_ = resumeResp.Body.Close()
	if resumeResp.StatusCode != http.StatusTemporaryRedirect {
		t.Fatalf("resume authorize status = %d, want 307", resumeResp.StatusCode)
	}
	resumeLocation := resumeResp.Header.Get("Location")
	if strings.HasPrefix(resumeLocation, "/login") {
		t.Fatalf("resume authorize redirected to login: %q", resumeLocation)
	}
	callbackURL, err := url.Parse(resumeLocation)
	if err != nil {
		t.Fatalf("parse resume Location %q: %v", resumeLocation, err)
	}
	if got := callbackURL.Scheme + "://" + callbackURL.Host + callbackURL.Path; got != redirectURI {
		t.Fatalf("resume redirect URI = %q, want %q", got, redirectURI)
	}
	if callbackURL.Query().Get("state") != state {
		t.Fatalf("resume state = %q, want %q", callbackURL.Query().Get("state"), state)
	}
	if callbackURL.Query().Get("code") == "" {
		t.Fatalf("resume Location %q did not include code", resumeLocation)
	}
}

func TestOAuthConsentApproveMintsCodeAndSkipsFuturePrompts(t *testing.T) {
	s := setupOAuthServer(t)
	cookies, user := loginOAuthTestUser(t, s, "oauth-consent-approve")

	challenge := testutil.GenerateCodeChallenge("dBjftJeZ4CVP-mB92K27uhbUJU1p1r_wW1gFWFOEjXk")
	params := url.Values{
		"response_type":         {"code"},
		"client_id":             {testOAuthClientID},
		"redirect_uri":          {"https://client.example/servers/callback"},
		"code_challenge":        {challenge},
		"code_challenge_method": {"S256"},
		"state":                 {"state123"},
	}
	req := httptest.NewRequest("GET", "/oauth/authorize?"+params.Encode(), nil)
	addCookies(req, cookies)
	w := httptest.NewRecorder()
	s.router.ServeHTTP(w, req)
	if w.Code != http.StatusTemporaryRedirect || w.Header().Get("Location") != "/oauth/consent" {
		t.Fatalf("authorize status/location = %d/%q", w.Code, w.Header().Get("Location"))
	}
	cookies = mergeCookies(cookies, w.Result().Cookies())

	requestReq := httptest.NewRequest("GET", "/oauth/consent/request", nil)
	addCookies(requestReq, cookies)
	requestW := httptest.NewRecorder()
	s.router.ServeHTTP(requestW, requestReq)
	if requestW.Code != http.StatusOK {
		t.Fatalf("consent request status = %d: %s", requestW.Code, requestW.Body.String())
	}
	var requestResp map[string]string
	if err := json.Unmarshal(requestW.Body.Bytes(), &requestResp); err != nil {
		t.Fatalf("decode consent request: %v", err)
	}
	if requestResp["redirectUri"] != "https://client.example/servers/callback" {
		t.Fatalf("redirectUri = %q", requestResp["redirectUri"])
	}
	if requestResp["redirectOrigin"] != "https://client.example" {
		t.Fatalf("redirectOrigin = %q", requestResp["redirectOrigin"])
	}

	approveReq := httptest.NewRequest("POST", "/oauth/consent/approve", shownConsentRequest(t, s, cookies))
	addCookies(approveReq, cookies)
	approveW := httptest.NewRecorder()
	s.router.ServeHTTP(approveW, approveReq)
	if approveW.Code != http.StatusOK {
		t.Fatalf("approve status = %d: %s", approveW.Code, approveW.Body.String())
	}
	var approveResp map[string]string
	if err := json.Unmarshal(approveW.Body.Bytes(), &approveResp); err != nil {
		t.Fatalf("decode approve response: %v", err)
	}
	if redirectURL := approveResp["redirectUrl"]; !strings.HasPrefix(redirectURL, "https://client.example/servers/callback?") || !strings.Contains(redirectURL, "code=") || !strings.Contains(redirectURL, "state=state123") {
		t.Fatalf("unexpected approve redirectUrl %q", redirectURL)
	}
	requireOAuthIssuer(t, approveResp["redirectUrl"], "https://chatto.example")
	cookies = mergeCookies(cookies, approveW.Result().Cookies())

	consented, err := s.core.HasOAuthClientConsent(context.Background(), user.Id, testOAuthClientID, "https://client.example")
	if err != nil {
		t.Fatalf("HasOAuthClientConsent: %v", err)
	}
	if !consented {
		t.Fatalf("expected consent to be remembered")
	}

	secondReq := httptest.NewRequest("GET", "/oauth/authorize?"+params.Encode(), nil)
	addCookies(secondReq, cookies)
	secondW := httptest.NewRecorder()
	s.router.ServeHTTP(secondW, secondReq)
	if secondW.Code != http.StatusTemporaryRedirect {
		t.Fatalf("second authorize status = %d: %s", secondW.Code, secondW.Body.String())
	}
	if location := secondW.Header().Get("Location"); !strings.HasPrefix(location, "https://client.example/servers/callback?") || !strings.Contains(location, "code=") {
		t.Fatalf("second authorize did not mint code directly, Location=%q", location)
	}
	requireOAuthIssuer(t, secondW.Header().Get("Location"), "https://chatto.example")
}

// requireOAuthIssuer fails the test unless the authorization response URL
// carries exactly the expected `iss` parameter.
func requireOAuthIssuer(t *testing.T, responseURL, want string) {
	t.Helper()
	parsed, err := url.Parse(responseURL)
	if err != nil {
		t.Fatalf("parse authorization response: %v", err)
	}
	if got := parsed.Query()["iss"]; len(got) != 1 || got[0] != want {
		t.Fatalf("authorization response iss = %q, want %q", got, want)
	}
}

func TestOAuthLocalRedirectRequiresConsentForEveryAuthorization(t *testing.T) {
	s := setupOAuthServer(t)
	const clientID = "https://native.example/oauth/metadata.json"
	const redirectURI = "http://tool.feature.localhost:6276/oauth/callback"
	s.oauthClientResolveHook = func(_ context.Context, requestedClientID string) (OAuthClient, bool, error) {
		if requestedClientID != clientID {
			return OAuthClient{}, false, nil
		}
		return OAuthClient{
			ClientID: clientID, ClientName: "Native Tool", ClientURI: "https://native.example",
			RedirectURIs: []string{redirectURI},
		}, true, nil
	}
	cookies, user := loginOAuthTestUser(t, s, "oauth-local-consent")
	if err := s.core.GrantOAuthClientConsent(context.Background(), user.Id, clientID, "Native Tool", "https://native.example", "http://tool.feature.localhost:6276"); err != nil {
		t.Fatalf("GrantOAuthClientConsent: %v", err)
	}

	req := httptest.NewRequest(http.MethodGet, "/oauth/authorize?"+url.Values{
		"response_type":         {"code"},
		"client_id":             {clientID},
		"redirect_uri":          {redirectURI},
		"code_challenge":        {testutil.GenerateCodeChallenge("dBjftJeZ4CVP-mB92K27uhbUJU1p1r_wW1gFWFOEjXk")},
		"code_challenge_method": {"S256"},
	}.Encode(), nil)
	addCookies(req, cookies)
	w := httptest.NewRecorder()
	s.router.ServeHTTP(w, req)
	if w.Code != http.StatusTemporaryRedirect || w.Header().Get("Location") != "/oauth/consent" {
		t.Fatalf("authorize status/location = %d/%q, want consent prompt: %s", w.Code, w.Header().Get("Location"), w.Body.String())
	}
	cookies = mergeCookies(cookies, w.Result().Cookies())

	consentReq := httptest.NewRequest(http.MethodGet, "/oauth/consent/request", nil)
	addCookies(consentReq, cookies)
	consentW := httptest.NewRecorder()
	s.router.ServeHTTP(consentW, consentReq)
	if consentW.Code != http.StatusOK {
		t.Fatalf("consent request status = %d: %s", consentW.Code, consentW.Body.String())
	}
	var consent struct {
		RedirectOrigin string `json:"redirectOrigin"`
	}
	if err := json.Unmarshal(consentW.Body.Bytes(), &consent); err != nil {
		t.Fatalf("decode consent request: %v", err)
	}
	if consent.RedirectOrigin != "http://tool.feature.localhost:6276" {
		t.Fatalf("local consent details = %#v", consent)
	}
}

func TestOAuthBuiltInLoopbackClientRequiresConsentAndRecordsBuiltInSource(t *testing.T) {
	s := setupOAuthServerWithAuth(t, config.AuthConfig{LoopbackClientEnabled: true})
	s.oauthClientResolver = nil // The built-in client must not need CIMD retrieval.
	const redirectURI = "http://chatto.canberra.localhost:4001/servers/callback?mode=popup"
	const redirectOrigin = "http://chatto.canberra.localhost:4001"
	ctx := context.Background()
	cookies, user := loginOAuthTestUser(t, s, "oauth-loopback-client")
	if err := s.core.AssignServerRole(ctx, core.SystemActorID, user.Id, core.RoleOwner); err != nil {
		t.Fatalf("AssignServerRole: %v", err)
	}
	if err := s.core.GrantOAuthClientConsent(ctx, user.Id, config.ChattoLoopbackClientID, config.ChattoLoopbackClientName, "", redirectOrigin); err != nil {
		t.Fatalf("GrantOAuthClientConsent: %v", err)
	}

	req := httptest.NewRequest(http.MethodGet, "/oauth/authorize?"+url.Values{
		"response_type":         {"code"},
		"client_id":             {config.ChattoLoopbackClientID},
		"redirect_uri":          {redirectURI},
		"code_challenge":        {testutil.GenerateCodeChallenge("dBjftJeZ4CVP-mB92K27uhbUJU1p1r_wW1gFWFOEjXk")},
		"code_challenge_method": {"S256"},
	}.Encode(), nil)
	addCookies(req, cookies)
	w := httptest.NewRecorder()
	s.router.ServeHTTP(w, req)
	if w.Code != http.StatusTemporaryRedirect || w.Header().Get("Location") != "/oauth/consent" {
		t.Fatalf("authorize status/location = %d/%q, want consent prompt: %s", w.Code, w.Header().Get("Location"), w.Body.String())
	}
	cookies = mergeCookies(cookies, w.Result().Cookies())

	consentReq := httptest.NewRequest(http.MethodGet, "/oauth/consent/request", nil)
	addCookies(consentReq, cookies)
	consentW := httptest.NewRecorder()
	s.router.ServeHTTP(consentW, consentReq)
	if consentW.Code != http.StatusOK {
		t.Fatalf("consent request status = %d: %s", consentW.Code, consentW.Body.String())
	}
	var consent struct {
		ClientID       string `json:"clientId"`
		ClientName     string `json:"clientName"`
		RedirectOrigin string `json:"redirectOrigin"`
	}
	if err := json.Unmarshal(consentW.Body.Bytes(), &consent); err != nil {
		t.Fatalf("decode consent request: %v", err)
	}
	if consent.ClientID != config.ChattoLoopbackClientID || consent.ClientName != config.ChattoLoopbackClientName || consent.RedirectOrigin != redirectOrigin {
		t.Fatalf("loopback consent details = %#v", consent)
	}

	approveReq := httptest.NewRequest(http.MethodPost, "/oauth/consent/approve", shownConsentRequest(t, s, cookies))
	addCookies(approveReq, cookies)
	approveW := httptest.NewRecorder()
	s.router.ServeHTTP(approveW, approveReq)
	if approveW.Code != http.StatusOK {
		t.Fatalf("approve status = %d: %s", approveW.Code, approveW.Body.String())
	}
	var approval map[string]string
	if err := json.Unmarshal(approveW.Body.Bytes(), &approval); err != nil {
		t.Fatal(err)
	}
	callback, err := url.Parse(approval["redirectUrl"])
	if err != nil || callback.Scheme+"://"+callback.Host != redirectOrigin || callback.Path != "/servers/callback" || callback.Query().Get("code") == "" {
		t.Fatalf("loopback approval redirect = %q", approval["redirectUrl"])
	}

	tokenBody, err := json.Marshal(map[string]string{
		"grant_type": "authorization_code", "code": callback.Query().Get("code"),
		"code_verifier": "dBjftJeZ4CVP-mB92K27uhbUJU1p1r_wW1gFWFOEjXk",
		"redirect_uri":  redirectURI, "client_id": config.ChattoLoopbackClientID,
	})
	if err != nil {
		t.Fatal(err)
	}
	tokenReq := httptest.NewRequest(http.MethodPost, "/oauth/token", bytes.NewReader(tokenBody))
	tokenReq.Header.Set("Content-Type", "application/json")
	tokenW := httptest.NewRecorder()
	s.router.ServeHTTP(tokenW, tokenReq)
	if tokenW.Code != http.StatusOK {
		t.Fatalf("token status = %d: %s", tokenW.Code, tokenW.Body.String())
	}
	var tokenResponse struct {
		AccessToken string `json:"access_token"`
	}
	if err := json.Unmarshal(tokenW.Body.Bytes(), &tokenResponse); err != nil {
		t.Fatalf("decode token response: %v", err)
	}
	if _, err := s.core.ValidateAuthToken(ctx, tokenResponse.AccessToken); err != nil {
		t.Fatalf("validate loopback access token: %v", err)
	}

	client, err := s.core.GetOAuthClient(ctx, user.Id, config.ChattoLoopbackClientID)
	if err != nil {
		t.Fatalf("GetOAuthClient: %v", err)
	}
	if client.Source != evtv1.OAuthClientSource_OAUTH_CLIENT_SOURCE_BUILT_IN {
		t.Fatalf("loopback client source = %v, want built-in", client.Source)
	}
	if len(client.RedirectOrigins) != 0 {
		t.Fatalf("loopback inventory recorded local origins %v", client.RedirectOrigins)
	}
}

func TestOAuthAuthorizeRejectsLoopbackClientUnlessEnabled(t *testing.T) {
	s := setupOAuthServer(t)
	cookies, _ := loginOAuthTestUser(t, s, "oauth-loopback-disabled")
	req := httptest.NewRequest(http.MethodGet, "/oauth/authorize?"+url.Values{
		"response_type":         {"code"},
		"client_id":             {config.ChattoLoopbackClientID},
		"redirect_uri":          {"http://localhost:4001/servers/callback?mode=popup"},
		"code_challenge":        {testutil.GenerateCodeChallenge("dBjftJeZ4CVP-mB92K27uhbUJU1p1r_wW1gFWFOEjXk")},
		"code_challenge_method": {"S256"},
	}.Encode(), nil)
	addCookies(req, cookies)
	w := httptest.NewRecorder()
	s.router.ServeHTTP(w, req)
	if w.Code != http.StatusBadRequest {
		t.Fatalf("authorize status = %d, want 400: %s", w.Code, w.Body.String())
	}
	var response map[string]string
	if err := json.Unmarshal(w.Body.Bytes(), &response); err != nil {
		t.Fatal(err)
	}
	if response["error"] != "invalid_client" || !strings.Contains(response["error_description"], "local address") {
		t.Fatalf("disabled loopback response = %#v", response)
	}
}

func TestOAuthMCPGrantBindsConsentCodeAndAccessToken(t *testing.T) {
	all := config.MCPOAuthScopes()
	for mask := 1; mask < 1<<len(all); mask++ {
		var scopes []string
		for index, scope := range all {
			if mask&(1<<index) != 0 {
				scopes = append(scopes, scope)
			}
		}
		t.Run(fmt.Sprint(mask), func(t *testing.T) { testOAuthMCPGrant(t, scopes) })
	}
}

func testOAuthMCPGrant(t *testing.T, scopes []string) {
	t.Helper()
	s := setupOAuthServer(t)
	s.config.MCP = config.MCPConfig{Enabled: true}
	s.config.Webserver.AllowedOrigins = []string{"https://alias.example"}
	const resource = "https://alias.example/mcp"
	cookies, _ := loginOAuthTestUser(t, s, "oauth-mcp-grant")

	verifier := "dBjftJeZ4CVP-mB92K27uhbUJU1p1r_wW1gFWFOEjXk"
	params := url.Values{
		"response_type":         {"code"},
		"client_id":             {testOAuthClientID},
		"redirect_uri":          {"https://client.example/servers/callback"},
		"code_challenge":        {testutil.GenerateCodeChallenge(verifier)},
		"code_challenge_method": {"S256"},
		"state":                 {"mcp-state"},
		"resource":              {resource},
		"scope":                 {strings.Join(scopes, " ")},
	}
	authorizeReq := httptest.NewRequest(http.MethodGet, "/oauth/authorize?"+params.Encode(), nil)
	addCookies(authorizeReq, cookies)
	authorizeW := httptest.NewRecorder()
	s.router.ServeHTTP(authorizeW, authorizeReq)
	if authorizeW.Code != http.StatusTemporaryRedirect || authorizeW.Header().Get("Location") != "/oauth/consent" {
		t.Fatalf("authorize status/location = %d/%q: %s", authorizeW.Code, authorizeW.Header().Get("Location"), authorizeW.Body.String())
	}
	cookies = mergeCookies(cookies, authorizeW.Result().Cookies())

	consentReq := httptest.NewRequest(http.MethodGet, "/oauth/consent/request", nil)
	addCookies(consentReq, cookies)
	consentW := httptest.NewRecorder()
	s.router.ServeHTTP(consentW, consentReq)
	if consentW.Code != http.StatusOK {
		t.Fatalf("consent status = %d: %s", consentW.Code, consentW.Body.String())
	}
	var consent struct {
		Resource string   `json:"resource"`
		Scopes   []string `json:"scopes"`
	}
	if err := json.Unmarshal(consentW.Body.Bytes(), &consent); err != nil {
		t.Fatalf("decode consent request: %v", err)
	}
	if consent.Resource != resource || !slices.Equal(consent.Scopes, scopes) {
		t.Fatalf("consent grant = resource %q, scopes %v", consent.Resource, consent.Scopes)
	}

	approveReq := httptest.NewRequest(http.MethodPost, "/oauth/consent/approve", shownConsentRequest(t, s, cookies))
	addCookies(approveReq, cookies)
	approveW := httptest.NewRecorder()
	s.router.ServeHTTP(approveW, approveReq)
	if approveW.Code != http.StatusOK {
		t.Fatalf("approve status = %d: %s", approveW.Code, approveW.Body.String())
	}
	var approval struct {
		RedirectURL string `json:"redirectUrl"`
	}
	if err := json.Unmarshal(approveW.Body.Bytes(), &approval); err != nil {
		t.Fatalf("decode approval: %v", err)
	}
	callback, err := url.Parse(approval.RedirectURL)
	if err != nil {
		t.Fatalf("parse callback: %v", err)
	}
	if callback.Query().Get("iss") != "https://chatto.example" || callback.Query().Get("state") != "mcp-state" {
		t.Fatalf("callback query = %v", callback.Query())
	}
	code := callback.Query().Get("code")
	if code == "" {
		t.Fatal("callback did not contain an authorization code")
	}

	tokenBody, err := json.Marshal(map[string]string{
		"grant_type": "authorization_code", "code": code, "code_verifier": verifier,
		"redirect_uri": params.Get("redirect_uri"), "client_id": testOAuthClientID, "resource": resource,
		// A token request cannot expand the grant approved in the browser.
		"scope": strings.Join(config.MCPOAuthScopes(), " "),
	})
	if err != nil {
		t.Fatal(err)
	}
	tokenReq := httptest.NewRequest(http.MethodPost, "/oauth/token", bytes.NewReader(tokenBody))
	tokenReq.Header.Set("Content-Type", "application/json")
	tokenW := httptest.NewRecorder()
	s.router.ServeHTTP(tokenW, tokenReq)
	if tokenW.Code != http.StatusOK {
		t.Fatalf("token status = %d: %s", tokenW.Code, tokenW.Body.String())
	}
	var tokenResponse struct {
		AccessToken  string          `json:"access_token"`
		RefreshToken string          `json:"refresh_token"`
		User         json.RawMessage `json:"user"`
		Scope        string          `json:"scope"`
	}
	if err := json.Unmarshal(tokenW.Body.Bytes(), &tokenResponse); err != nil {
		t.Fatalf("decode token response: %v", err)
	}
	credential, err := s.core.ValidatePresentedRuntimeCredential(context.Background(), tokenResponse.AccessToken, core.AuthTokenPresentationResourceBearer)
	if err != nil {
		t.Fatalf("validate access token: %v", err)
	}
	if credential.Resource != resource || !slices.Equal(credential.Scopes, scopes) || tokenResponse.Scope != strings.Join(scopes, " ") {
		t.Fatalf("access token grant = resource %q, scopes %v", credential.Resource, credential.Scopes)
	}
	if _, ok, err := s.bearerPresentedCredential(context.Background(), tokenResponse.AccessToken); err != nil || ok {
		t.Fatalf("resource-bound token authenticated on public HTTP path: ok=%v err=%v", ok, err)
	}
	realtimeContext := authctx.WithCredential(context.Background(), authctx.RuntimeCredential{
		Kind: authctx.RuntimeCredentialKindBearerToken, UserID: credential.UserID, Handle: tokenResponse.AccessToken,
	})
	if _, err := s.revalidateRealtimeCredential(realtimeContext); !errors.Is(err, core.ErrNotAuthenticated) {
		t.Fatalf("resource-bound token authenticated on realtime path: %v", err)
	}
	if len(tokenResponse.User) != 0 {
		t.Fatalf("MCP token response disclosed user profile: %s", tokenResponse.User)
	}

	refresh := func() *httptest.ResponseRecorder {
		t.Helper()
		body, err := json.Marshal(map[string]string{
			"grant_type": "refresh_token", "refresh_token": tokenResponse.RefreshToken, "client_id": testOAuthClientID,
			"scope": strings.Join(config.MCPOAuthScopes(), " "),
		})
		if err != nil {
			t.Fatal(err)
		}
		request := httptest.NewRequest(http.MethodPost, "/oauth/token", bytes.NewReader(body))
		request.Header.Set("Content-Type", "application/json")
		response := httptest.NewRecorder()
		s.router.ServeHTTP(response, request)
		return response
	}
	refreshW := refresh()
	if refreshW.Code != http.StatusOK {
		t.Fatalf("standard refresh status = %d: %s", refreshW.Code, refreshW.Body.String())
	}
	var refreshed struct {
		AccessToken  string `json:"access_token"`
		RefreshToken string `json:"refresh_token"`
		Scope        string `json:"scope"`
	}
	if err := json.Unmarshal(refreshW.Body.Bytes(), &refreshed); err != nil {
		t.Fatalf("decode refresh response: %v", err)
	}
	refreshedCredential, err := s.core.ValidatePresentedRuntimeCredential(context.Background(), refreshed.AccessToken, core.AuthTokenPresentationResourceBearer)
	if err != nil {
		t.Fatalf("validate refreshed access token: %v", err)
	}
	if refreshedCredential.Resource != resource || !slices.Equal(refreshedCredential.Scopes, scopes) || refreshed.Scope != strings.Join(scopes, " ") {
		t.Fatalf("refreshed grant = resource %q, scopes %v", refreshedCredential.Resource, refreshedCredential.Scopes)
	}
	// Rotating the newer pair proves that the client received it, so a retry
	// of the older refresh credential is reuse.
	if _, err := s.core.RefreshBearerSession(context.Background(), refreshed.RefreshToken, "00000000-0000-4000-8000-000000000001", testOAuthClientID); err != nil {
		t.Fatalf("rotate refreshed pair: %v", err)
	}
	if retryW := refresh(); retryW.Code != http.StatusBadRequest {
		t.Fatalf("standard refresh retry status = %d, want 400: %s", retryW.Code, retryW.Body.String())
	}
	if !slices.Equal(scopes, config.MCPOAuthScopes()) {
		params.Set("scope", strings.Join(config.MCPOAuthScopes(), " "))
		request := httptest.NewRequest(http.MethodGet, "/oauth/authorize?"+params.Encode(), nil)
		addCookies(request, cookies)
		response := httptest.NewRecorder()
		s.router.ServeHTTP(response, request)
		if response.Code != http.StatusTemporaryRedirect || response.Header().Get("Location") != "/oauth/consent" {
			t.Fatal("remembered subset consent allowed a broader grant without fresh approval")
		}
	}
}

func TestOfficialMCPClientCompletesChattoOAuthAndDiscoversTools(t *testing.T) {
	s := setupOAuthServer(t)
	s.config.MCP = config.MCPConfig{Enabled: true}
	s.setupOAuthMetadataRoutes()
	if err := s.setupMCPRoutes(); err != nil {
		t.Fatalf("setupMCPRoutes: %v", err)
	}
	browserCookies, _ := loginOAuthTestUser(t, s, "official-mcp-oauth")
	var requestedScopes []string

	httpClient := &http.Client{Transport: handlerRoundTripper{handler: s.router}}
	oauthHandler, err := mcpauth.NewAuthorizationCodeHandler(&mcpauth.AuthorizationCodeHandlerConfig{
		ClientIDMetadataDocumentConfig: &mcpauth.ClientIDMetadataDocumentConfig{URL: testOAuthClientID},
		RedirectURL:                    "https://client.example/servers/callback",
		Client:                         httpClient,
		AuthorizationCodeFetcher: func(ctx context.Context, args *mcpauth.AuthorizationArgs) (*mcpauth.AuthorizationResult, error) {
			authorizationURL, err := url.Parse(args.URL)
			if err != nil {
				return nil, err
			}
			requestedScopes = append(requestedScopes, authorizationURL.Query().Get("scope"))
			authorizeReq := httptest.NewRequest(http.MethodGet, args.URL, nil).WithContext(ctx)
			addCookies(authorizeReq, browserCookies)
			authorizeW := httptest.NewRecorder()
			s.router.ServeHTTP(authorizeW, authorizeReq)
			if authorizeW.Code != http.StatusTemporaryRedirect {
				return nil, fmt.Errorf("authorize status/location = %d/%q", authorizeW.Code, authorizeW.Header().Get("Location"))
			}
			if authorizeW.Header().Get("Location") != "/oauth/consent" {
				callback, err := url.Parse(authorizeW.Header().Get("Location"))
				if err != nil {
					return nil, err
				}
				return &mcpauth.AuthorizationResult{Code: callback.Query().Get("code"), State: callback.Query().Get("state"), Iss: callback.Query().Get("iss")}, nil
			}
			browserCookies = mergeCookies(browserCookies, authorizeW.Result().Cookies())

			approveReq := httptest.NewRequest(http.MethodPost, "/oauth/consent/approve", shownConsentRequest(t, s, browserCookies)).WithContext(ctx)
			addCookies(approveReq, browserCookies)
			approveW := httptest.NewRecorder()
			s.router.ServeHTTP(approveW, approveReq)
			if approveW.Code != http.StatusOK {
				return nil, fmt.Errorf("approve status = %d: %s", approveW.Code, approveW.Body.String())
			}
			var approval struct {
				RedirectURL string `json:"redirectUrl"`
			}
			if err := json.Unmarshal(approveW.Body.Bytes(), &approval); err != nil {
				return nil, err
			}
			callback, err := url.Parse(approval.RedirectURL)
			if err != nil {
				return nil, err
			}
			return &mcpauth.AuthorizationResult{Code: callback.Query().Get("code"), State: callback.Query().Get("state"), Iss: callback.Query().Get("iss")}, nil
		},
	})
	if err != nil {
		t.Fatalf("NewAuthorizationCodeHandler: %v", err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	client := mcp.NewClient(&mcp.Implementation{Name: "chatto-oauth-test", Version: "test"}, nil)
	session, err := client.Connect(ctx, &mcp.StreamableClientTransport{
		Endpoint: "https://chatto.example/mcp", HTTPClient: httpClient,
		DisableStandaloneSSE: true, OAuthHandler: oauthHandler,
	}, nil)
	if err != nil {
		t.Fatalf("Connect with Chatto OAuth: %v", err)
	}
	defer session.Close()
	tools, err := session.ListTools(ctx, nil)
	if err != nil {
		t.Fatalf("ListTools: %v", err)
	}
	toolNames := make(map[string]bool, len(tools.Tools))
	for _, tool := range tools.Tools {
		toolNames[tool.Name] = true
	}
	wantTools := []string{"get_server_info", "get_current_user", "list_rooms"}
	if len(tools.Tools) != len(wantTools) {
		t.Fatalf("tools = %#v, want %v", tools.Tools, wantTools)
	}
	for _, name := range wantTools {
		if !toolNames[name] {
			t.Fatalf("tools = %#v, missing %q", tools.Tools, name)
		}
	}
	if _, err := session.CallTool(ctx, &mcp.CallToolParams{Name: "get_server_info"}); err != nil {
		t.Fatalf("CallTool get_server_info: %v", err)
	}
	if _, err := session.CallTool(ctx, &mcp.CallToolParams{Name: "list_rooms"}); err != nil {
		t.Fatalf("CallTool list_rooms: %v", err)
	}
	// The official client must use the 403 challenge to obtain fresh consent
	// for the required scope, while preserving its existing room-read grant.
	result, err := session.CallTool(ctx, &mcp.CallToolParams{
		Name: "post_message", Arguments: map[string]string{"room_id": "missing-room", "body": "scope upgrade"},
	})
	if err != nil || !result.IsError {
		t.Fatalf("scope upgrade did not reach domain authorization: result %v, error %v", result, err)
	}
	if len(requestedScopes) != 2 || requestedScopes[0] != config.MCPRoomsReadScope {
		t.Fatalf("authorization requests = %v, want minimum grant followed by scope upgrade", requestedScopes)
	}
	upgradedScopes := strings.Fields(requestedScopes[1])
	slices.Sort(upgradedScopes)
	if !slices.Equal(upgradedScopes, []string{config.MCPMessagesWriteScope, config.MCPRoomsReadScope}) {
		t.Fatalf("upgraded scopes = %v, want only message-write and room-read", upgradedScopes)
	}
	tools, err = session.ListTools(ctx, nil)
	if err != nil {
		t.Fatalf("ListTools after scope upgrade: %v", err)
	}
	var upgradedTools []string
	for _, tool := range tools.Tools {
		upgradedTools = append(upgradedTools, tool.Name)
	}
	if !slices.Equal(upgradedTools, []string{"add_reaction", "delete_message", "get_current_user", "get_server_info", "list_rooms", "post_message", "remove_reaction", "send_direct_message", "update_message"}) {
		t.Fatalf("upgraded tool catalog = %v", upgradedTools)
	}
}

// shownConsentRequest reads the pending request as the consent page does and
// returns the body that the page sends with the person's decision.
func shownConsentRequest(t *testing.T, s *HTTPServer, cookies []*http.Cookie) io.Reader {
	t.Helper()
	req := httptest.NewRequest(http.MethodGet, "/oauth/consent/request", nil)
	addCookies(req, cookies)
	w := httptest.NewRecorder()
	s.router.ServeHTTP(w, req)
	var shown struct {
		RequestID string `json:"requestId"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &shown); err != nil || w.Code != http.StatusOK || shown.RequestID == "" {
		t.Fatalf("consent request = %d, id %q, err %v", w.Code, shown.RequestID, err)
	}
	body, err := json.Marshal(shown)
	if err != nil {
		t.Fatal(err)
	}
	return bytes.NewReader(body)
}

func TestOAuthConsentAppliesOnlyToTheShownRequest(t *testing.T) {
	s := setupOAuthServer(t)
	cookies, user := loginOAuthTestUser(t, s, "oauth-consent-shown")
	authorize := func(redirectURI string) {
		t.Helper()
		req := httptest.NewRequest(http.MethodGet, "/oauth/authorize?"+url.Values{
			"response_type":         {"code"},
			"client_id":             {testOAuthClientID},
			"redirect_uri":          {redirectURI},
			"code_challenge":        {"E9Melhoa2OwvFrEMTJguCHaoeK1t8URWbuGJSstw-cM"},
			"code_challenge_method": {"S256"},
		}.Encode(), nil)
		addCookies(req, cookies)
		w := httptest.NewRecorder()
		s.router.ServeHTTP(w, req)
		if w.Code != http.StatusTemporaryRedirect || w.Header().Get("Location") != "/oauth/consent" {
			t.Fatalf("authorize status/location = %d/%q", w.Code, w.Header().Get("Location"))
		}
		cookies = mergeCookies(cookies, w.Result().Cookies())
	}
	decide := func(decision string, body io.Reader) *httptest.ResponseRecorder {
		t.Helper()
		req := httptest.NewRequest(http.MethodPost, "/oauth/consent/"+decision, body)
		addCookies(req, cookies)
		w := httptest.NewRecorder()
		s.router.ServeHTTP(w, req)
		return w
	}

	authorize("https://first.example/servers/callback")
	first, err := io.ReadAll(shownConsentRequest(t, s, cookies))
	if err != nil {
		t.Fatal(err)
	}
	// Another tab starts a second request while the page still shows the first.
	authorize("https://second.example/servers/callback")

	for name, body := range map[string]io.Reader{
		"approve first": bytes.NewReader(first), "approve without an id": nil,
	} {
		if w := decide("approve", body); w.Code != http.StatusConflict || strings.Contains(w.Body.String(), "redirectUrl") {
			t.Fatalf("%s: status = %d: %s", name, w.Code, w.Body.String())
		}
	}
	if w := decide("deny", bytes.NewReader(first)); w.Code != http.StatusConflict {
		t.Fatalf("deny first: status = %d: %s", w.Code, w.Body.String())
	}
	if consented, err := s.core.HasOAuthClientConsent(context.Background(), user.Id, testOAuthClientID, "https://second.example"); err != nil || consented {
		t.Fatalf("second request consented = %v, err %v", consented, err)
	}

	// The second request is still there for the page that shows it.
	w := decide("approve", shownConsentRequest(t, s, cookies))
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), "https://second.example/servers/callback?") {
		t.Fatalf("approve second: status = %d: %s", w.Code, w.Body.String())
	}
	cookies = mergeCookies(cookies, w.Result().Cookies())
	if w := decide("approve", bytes.NewReader(first)); w.Code != http.StatusBadRequest {
		t.Fatalf("approve after the decision: status = %d: %s", w.Code, w.Body.String())
	}
}

func TestOAuthConsentDenyRedirectsAccessDenied(t *testing.T) {
	s := setupOAuthServer(t)
	cookies, user := loginOAuthTestUser(t, s, "oauth-consent-deny")

	challenge := testutil.GenerateCodeChallenge("dBjftJeZ4CVP-mB92K27uhbUJU1p1r_wW1gFWFOEjXk")
	req := httptest.NewRequest("GET", "/oauth/authorize?"+url.Values{
		"response_type":         {"code"},
		"client_id":             {testOAuthClientID},
		"redirect_uri":          {"https://client.example/servers/callback"},
		"code_challenge":        {challenge},
		"code_challenge_method": {"S256"},
		"state":                 {"deny-state"},
	}.Encode(), nil)
	addCookies(req, cookies)
	w := httptest.NewRecorder()
	s.router.ServeHTTP(w, req)
	if w.Code != http.StatusTemporaryRedirect || w.Header().Get("Location") != "/oauth/consent" {
		t.Fatalf("authorize status/location = %d/%q", w.Code, w.Header().Get("Location"))
	}
	cookies = mergeCookies(cookies, w.Result().Cookies())

	denyReq := httptest.NewRequest("POST", "/oauth/consent/deny", shownConsentRequest(t, s, cookies))
	addCookies(denyReq, cookies)
	denyW := httptest.NewRecorder()
	s.router.ServeHTTP(denyW, denyReq)
	if denyW.Code != http.StatusOK {
		t.Fatalf("deny status = %d: %s", denyW.Code, denyW.Body.String())
	}
	var denyResp map[string]string
	if err := json.Unmarshal(denyW.Body.Bytes(), &denyResp); err != nil {
		t.Fatalf("decode deny response: %v", err)
	}
	redirectURL := denyResp["redirectUrl"]
	if !strings.HasPrefix(redirectURL, "https://client.example/servers/callback?") || !strings.Contains(redirectURL, "error=access_denied") || !strings.Contains(redirectURL, "state=deny-state") || strings.Contains(redirectURL, "code=") {
		t.Fatalf("unexpected deny redirectUrl %q", redirectURL)
	}
	requireOAuthIssuer(t, redirectURL, "https://chatto.example")
	consented, err := s.core.HasOAuthClientConsent(context.Background(), user.Id, testOAuthClientID, "https://client.example")
	if err != nil {
		t.Fatalf("HasOAuthClientConsent: %v", err)
	}
	if consented {
		t.Fatalf("denial should not grant consent")
	}
}

func TestOAuthToken_InvalidGrant(t *testing.T) {
	s := setupOAuthServer(t)

	body := `{"grant_type":"authorization_code","code":"cht_ACnonexistent12","code_verifier":"verifier","redirect_uri":"https://example.com/callback","client_id":"https://client.example/oauth/client-metadata.json"}`
	req := httptest.NewRequest("POST", "/oauth/token", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	s.router.ServeHTTP(w, req)

	if w.Code != http.StatusBadRequest {
		t.Errorf("expected 400, got %d", w.Code)
	}

	var resp map[string]string
	json.Unmarshal(w.Body.Bytes(), &resp)
	if resp["error"] != "invalid_grant" {
		t.Errorf("expected error 'invalid_grant', got %q", resp["error"])
	}
}

func TestOAuthToken_MissingParams(t *testing.T) {
	s := setupOAuthServer(t)

	body := `{"grant_type":"authorization_code","code":"","code_verifier":"","redirect_uri":""}`
	req := httptest.NewRequest("POST", "/oauth/token", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	s.router.ServeHTTP(w, req)

	if w.Code != http.StatusBadRequest {
		t.Errorf("expected 400, got %d", w.Code)
	}
}

func TestOAuthToken_UnsupportedGrantType(t *testing.T) {
	s := setupOAuthServer(t)

	body := `{"grant_type":"client_credentials","code":"abc","code_verifier":"def","redirect_uri":"https://example.com"}`
	req := httptest.NewRequest("POST", "/oauth/token", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	s.router.ServeHTTP(w, req)

	if w.Code != http.StatusBadRequest {
		t.Errorf("expected 400, got %d", w.Code)
	}

	var resp map[string]string
	json.Unmarshal(w.Body.Bytes(), &resp)
	if resp["error"] != "unsupported_grant_type" {
		t.Errorf("expected error 'unsupported_grant_type', got %q", resp["error"])
	}
}

func TestOAuthToken_FormEncoded(t *testing.T) {
	s := setupOAuthServer(t)

	form := url.Values{
		"grant_type":    {"authorization_code"},
		"code":          {"cht_ACnonexistent12"},
		"code_verifier": {"verifier"},
		"redirect_uri":  {"https://example.com/callback"},
		"client_id":     {testOAuthClientID},
	}
	req := httptest.NewRequest("POST", "/oauth/token", strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	w := httptest.NewRecorder()
	s.router.ServeHTTP(w, req)

	// Should return invalid_grant (not a parse error)
	if w.Code != http.StatusBadRequest {
		t.Errorf("expected 400, got %d", w.Code)
	}

	var resp map[string]string
	json.Unmarshal(w.Body.Bytes(), &resp)
	if resp["error"] != "invalid_grant" {
		t.Errorf("expected error 'invalid_grant', got %q", resp["error"])
	}
}

func TestOAuthToken_RefreshGrantRotatesAndRecoversRetry(t *testing.T) {
	s := setupOAuthServer(t)
	ctx := context.Background()
	user, err := s.core.CreateUser(ctx, core.SystemActorID, "refresh-grant-user", "Refresh Grant User", "password123")
	if err != nil {
		t.Fatalf("CreateUser: %v", err)
	}
	initial, err := s.core.CreateBearerSessionWithSource(ctx, user.GetId(), "password_login")
	if err != nil {
		t.Fatalf("CreateBearerSessionWithSource: %v", err)
	}

	exchange := func(requestID string) (int, map[string]any, http.Header) {
		t.Helper()
		body, err := json.Marshal(map[string]string{
			"grant_type":         "refresh_token",
			"refresh_token":      initial.RefreshToken,
			"refresh_request_id": requestID,
		})
		if err != nil {
			t.Fatalf("marshal request: %v", err)
		}
		req := httptest.NewRequest("POST", "/oauth/token", bytes.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		response := httptest.NewRecorder()
		s.router.ServeHTTP(response, req)
		var result map[string]any
		if err := json.Unmarshal(response.Body.Bytes(), &result); err != nil {
			t.Fatalf("decode response: %v", err)
		}
		return response.Code, result, response.Header()
	}

	status, first, headers := exchange("00000000-0000-4000-8000-000000000001")
	if status != http.StatusOK {
		t.Fatalf("first refresh status = %d, body = %v", status, first)
	}
	if first["access_token"] == "" || first["refresh_token"] == "" || first["expires_in"].(float64) <= 0 || first["refresh_token_expires_in"].(float64) <= 0 {
		t.Fatalf("first refresh response = %v", first)
	}
	if headers.Get("Cache-Control") != "no-store" || headers.Get("Pragma") != "no-cache" {
		t.Fatalf("token response cache headers = %v", headers)
	}

	status, retry, _ := exchange("00000000-0000-4000-8000-000000000001")
	if status != http.StatusOK || retry["access_token"] != first["access_token"] || retry["refresh_token"] != first["refresh_token"] {
		t.Fatalf("same-request retry status/body = %d, %v; first = %v", status, retry, first)
	}

	// Once the client rotates the newer pair, the old refresh credential under
	// another request ID is a copy and revokes the session.
	if _, err := s.core.RefreshBearerSession(ctx, first["refresh_token"].(string), "00000000-0000-4000-8000-000000000003", ""); err != nil {
		t.Fatalf("RefreshBearerSession rotated: %v", err)
	}
	status, reused, _ := exchange("00000000-0000-4000-8000-000000000002")
	if status != http.StatusBadRequest || reused["error"] != "invalid_grant" {
		t.Fatalf("reuse status/body = %d, %v", status, reused)
	}
}

func TestOAuthToken_RefreshGrantRenewsActiveSessionWindow(t *testing.T) {
	s := setupOAuthServerWithTokenTTL(t, 2*time.Second)
	ctx := context.Background()
	user, err := s.core.CreateUser(ctx, core.SystemActorID, "refresh-window-user", "Refresh Window User", "password123")
	if err != nil {
		t.Fatalf("CreateUser: %v", err)
	}
	initial, err := s.core.CreateBearerSessionWithSource(ctx, user.GetId(), "password_login")
	if err != nil {
		t.Fatalf("CreateBearerSessionWithSource: %v", err)
	}

	time.Sleep(1600 * time.Millisecond)
	body, err := json.Marshal(map[string]string{
		"grant_type":         "refresh_token",
		"refresh_token":      initial.RefreshToken,
		"refresh_request_id": "00000000-0000-4000-8000-000000000001",
	})
	if err != nil {
		t.Fatalf("marshal request: %v", err)
	}
	req := httptest.NewRequest("POST", "/oauth/token", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	response := httptest.NewRecorder()
	s.router.ServeHTTP(response, req)
	if response.Code != http.StatusOK {
		t.Fatalf("refresh status = %d, body = %s", response.Code, response.Body.String())
	}
	var result map[string]any
	if err := json.Unmarshal(response.Body.Bytes(), &result); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if got, _ := result["refresh_token_expires_in"].(float64); got < 2 {
		t.Fatalf("renewed session lifetime = %v, want at least 2 seconds", got)
	}
}

func TestOAuthToken_CORS(t *testing.T) {
	s := setupOAuthServer(t)

	// OPTIONS preflight
	req := httptest.NewRequest("OPTIONS", "/oauth/token", nil)
	w := httptest.NewRecorder()
	s.router.ServeHTTP(w, req)

	if w.Code != http.StatusNoContent {
		t.Errorf("expected 204, got %d", w.Code)
	}
	if origin := w.Header().Get("Access-Control-Allow-Origin"); origin != "*" {
		t.Errorf("expected CORS origin *, got %q", origin)
	}

	// POST also includes CORS headers
	body := `{"grant_type":"authorization_code","code":"abc","code_verifier":"def","redirect_uri":"https://example.com"}`
	req = httptest.NewRequest("POST", "/oauth/token", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	w = httptest.NewRecorder()
	s.router.ServeHTTP(w, req)

	if origin := w.Header().Get("Access-Control-Allow-Origin"); origin != "*" {
		t.Errorf("expected CORS origin * on POST, got %q", origin)
	}
}

func TestCookieSessionAuthenticationRejectsStaleGenerationWithoutMutatingCookie(t *testing.T) {
	s := setupOAuthServer(t)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	t.Cleanup(cancel)

	user, err := s.core.CreateUser(ctx, "", "rotate-stale-user", "Rotate Stale User", "password123")
	if err != nil {
		t.Fatalf("CreateUser: %v", err)
	}
	authGeneration, err := s.core.CurrentAuthGeneration(ctx, user.Id)
	if err != nil {
		t.Fatalf("CurrentAuthGeneration: %v", err)
	}
	oldSessionID, _, err := s.core.CreateCookieSessionForGeneration(ctx, user.Id, "password_login", authGeneration)
	if err != nil {
		t.Fatalf("CreateCookieSessionForGeneration: %v", err)
	}
	if err := s.core.SetPasswordHash(ctx, user.Id, "newpassword456"); err != nil {
		t.Fatalf("SetPasswordHash: %v", err)
	}

	s.router.GET("/test/rotate-stale-session", func(c *gin.Context) {
		if _, ok, err := s.cookiePresentedCredential(c); err != nil || ok {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "stale session authenticated"})
			return
		}
		c.Status(http.StatusNoContent)
	})

	req := httptest.NewRequest("GET", "/test/rotate-stale-session", nil)
	req.AddCookie(&http.Cookie{Name: browserSessionCookieName, Value: oldSessionID})
	w := httptest.NewRecorder()
	s.router.ServeHTTP(w, req)

	if w.Code != http.StatusNoContent {
		t.Fatalf("stale rotation status = %d, want 204: %s", w.Code, w.Body.String())
	}
	if cookies := w.Header().Values("Set-Cookie"); len(cookies) != 0 {
		t.Fatalf("stale validation Set-Cookie = %v, want none", cookies)
	}
}

func TestCookiePresentedCredentialRejectsRetiredSignedSessionFields(t *testing.T) {
	s := setupOAuthServer(t)

	s.router.GET("/test/retired-cookie-session", func(c *gin.Context) {
		session := sessions.Default(c)
		session.Set("runtime_credential_id", "legacy-handle")
		session.Set("user_id", "Ulegacy")
		session.Set("cookie_session_id", "cht_CSlegacy")
		if err := session.Save(); err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
			return
		}

		if _, ok, err := s.cookiePresentedCredential(c); err != nil || ok {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "retired signed-session fields authenticated"})
			return
		}
		if session.Get("user_id") == nil || session.Get("cookie_session_id") == nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "validation mutated retired signed-session fields"})
			return
		}
		c.Status(http.StatusNoContent)
	})

	req := httptest.NewRequest(http.MethodGet, "/test/retired-cookie-session", nil)
	w := httptest.NewRecorder()
	s.router.ServeHTTP(w, req)

	if w.Code != http.StatusNoContent {
		t.Fatalf("retired cookie-session status = %d, want 204: %s", w.Code, w.Body.String())
	}
}

func TestOAuthAuthorizeDoesNotMintCodeForStaleGeneration(t *testing.T) {
	s := setupOAuthServer(t)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	t.Cleanup(cancel)

	user, err := s.core.CreateUser(ctx, "", "oauth-stale-user", "OAuth Stale User", "password123")
	if err != nil {
		t.Fatalf("CreateUser: %v", err)
	}
	authGeneration, err := s.core.CurrentAuthGeneration(ctx, user.Id)
	if err != nil {
		t.Fatalf("CurrentAuthGeneration: %v", err)
	}
	if err := s.core.SetPasswordHash(ctx, user.Id, "newpassword456"); err != nil {
		t.Fatalf("SetPasswordHash: %v", err)
	}

	verifier := "dBjftJeZ4CVP-mB92K27uhbUJU1p1r_wW1gFWFOEjXk"
	challenge := testutil.GenerateCodeChallenge(verifier)
	s.router.GET("/test/complete-stale-oauth", func(c *gin.Context) {
		session := sessions.Default(c)
		if err := s.storePendingOAuthAuthorize(c.Request.Context(), session, pendingOAuthAuthorize{
			RedirectURI:         "https://example.com/callback",
			CodeChallenge:       challenge,
			CodeChallengeMethod: "S256",
			State:               "state123",
			ClientID:            testOAuthClientID,
			ClientName:          "Test Client",
			ClientURI:           "https://client.example",
		}); err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
			return
		}
		s.completeOAuthAuthorize(c, user.Id, authGeneration)
	})

	req := httptest.NewRequest("GET", "/test/complete-stale-oauth", nil)
	w := httptest.NewRecorder()
	s.router.ServeHTTP(w, req)

	if w.Code < http.StatusBadRequest {
		t.Fatalf("stale OAuth authorize status = %d, want error response", w.Code)
	}
	if location := w.Header().Get("Location"); strings.Contains(location, "code=") {
		t.Fatalf("stale OAuth authorize minted code in Location %q", w.Header().Get("Location"))
	}
}

func TestOAuthToken_FullExchange(t *testing.T) {
	s := setupOAuthServer(t)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	t.Cleanup(cancel)

	// Create a user and an auth code directly (simulating a completed authorize flow)
	user, err := s.core.CreateUser(ctx, "", "testuser", "Test User", "password123")
	if err != nil {
		t.Fatalf("Failed to create user: %v", err)
	}

	verifier := "dBjftJeZ4CVP-mB92K27uhbUJU1p1r_wW1gFWFOEjXk"
	challenge := testutil.GenerateCodeChallenge(verifier)
	redirectURI := "https://example.com/callback"

	authGeneration, err := s.core.CurrentAuthGeneration(ctx, user.Id)
	if err != nil {
		t.Fatalf("CurrentAuthGeneration: %v", err)
	}
	code, err := s.core.CreateAuthCodeForClientGeneration(ctx, user.Id, testOAuthClientID, redirectURI, challenge, "S256", authGeneration)
	if err != nil {
		t.Fatalf("Failed to create auth code: %v", err)
	}

	// Exchange via POST /oauth/token
	body, _ := json.Marshal(map[string]string{
		"grant_type":    "authorization_code",
		"code":          code,
		"code_verifier": verifier,
		"redirect_uri":  redirectURI,
		"client_id":     testOAuthClientID,
	})
	req := httptest.NewRequest("POST", "/oauth/token", strings.NewReader(string(body)))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	s.router.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", w.Code, w.Body.String())
	}

	var resp map[string]any
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatalf("failed to parse response: %v", err)
	}

	if resp["token_type"] != "Bearer" {
		t.Errorf("expected token_type 'Bearer', got %q", resp["token_type"])
	}

	accessToken, ok := resp["access_token"].(string)
	if !ok || !strings.HasPrefix(accessToken, "cht_AT") {
		t.Errorf("expected access_token with cht_AT prefix, got %q", resp["access_token"])
	}

	// Verify the returned token is valid
	validatedUserID, err := s.core.ValidateAuthToken(ctx, accessToken)
	if err != nil {
		t.Fatalf("Token validation failed: %v", err)
	}
	if validatedUserID != user.Id {
		t.Errorf("Token maps to user %q, want %q", validatedUserID, user.Id)
	}

	// Verify user info is included
	userInfo, ok := resp["user"].(map[string]any)
	if !ok {
		t.Fatal("expected user object in response")
	}
	if userInfo["id"] != user.Id {
		t.Errorf("user.id = %q, want %q", userInfo["id"], user.Id)
	}
	if userInfo["login"] != "testuser" {
		t.Errorf("user.login = %q, want 'testuser'", userInfo["login"])
	}
}

func TestOAuthCodeExchangeErrorExplainsRejectedLoopbackClient(t *testing.T) {
	gin.SetMode(gin.TestMode)
	for clientID, want := range map[string]string{
		config.ChattoLoopbackClientID: "This server does not accept sign-in from clients on a local address",
		testOAuthClientID:             "The OAuth client is blocked by this server",
	} {
		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)
		writeOAuthCodeExchangeError(c, core.ErrOAuthClientBlocked, clientID)
		var response map[string]string
		if err := json.Unmarshal(w.Body.Bytes(), &response); err != nil {
			t.Fatal(err)
		}
		if w.Code != http.StatusBadRequest || response["error"] != "invalid_client" || response["error_description"] != want {
			t.Fatalf("exchange error for %q = %d %#v, want invalid_client %q", clientID, w.Code, response, want)
		}
	}
}
