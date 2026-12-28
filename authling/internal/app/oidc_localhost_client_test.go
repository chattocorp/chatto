package app

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strings"
	"testing"

	"github.com/chattocorp/chatto/authling/internal/config"
	"github.com/chattocorp/chatto/authling/internal/keyvault"
	"github.com/chattocorp/chatto/authling/internal/oidcprovider"
	"github.com/chattocorp/chatto/authling/internal/storage"
	"github.com/chattocorp/chatto/authling/internal/web"
	"github.com/nats-io/nats.go/jetstream"
)

func TestOIDCLocalhostClientCompletesCodeFlowWithoutDurableGrant(t *testing.T) {
	const origin = "https://auth.example"
	const declaredRedirect = "http://127.0.0.1:5173/auth/callback"
	const runtimeRedirect = "http://127.0.0.1:61234/auth/callback"
	const clientID = "http://localhost?redirect_uri=http%3A%2F%2F127.0.0.1%3A5173%2Fauth%2Fcallback&scope=openid%20profile"
	cfg := embeddedTestConfig(t)
	cfg.HTTP = config.HTTPConfig{PublicURL: origin}
	cfg.OIDC.AllowUnregisteredClients = true
	cfg.OIDC.Resources = []config.OIDCResourceConfig{{URI: "https://api.example/resource", AllowCIMD: true}}
	runtime, cancel, runErrors := startTestRuntime(t, cfg)
	defer stopTestRuntime(t, runtime, cancel, runErrors)
	const email = "oidc@example.com"
	const password = "a deliberately uncommon password"
	account, err := runtime.Accounts.CreateLocal(testContext(t), email, password)
	if err != nil {
		t.Fatal(err)
	}
	deps := web.Dependencies{Accounts: runtime.Accounts, Authentication: runtime.Authentication, Sessions: runtime.Sessions, Authorizations: runtime.Authorizations, OIDC: runtime.OIDC, PublicURL: origin}
	handler := web.Handler(deps)
	js, _, err := storage.Open(t.Context(), runtime.connection.NATS, 1)
	if err != nil {
		t.Fatal(err)
	}
	stores, err := storage.OpenStores(t.Context(), js, 1)
	if err != nil {
		t.Fatal(err)
	}
	vault := keyvault.New(stores.Keys)
	workflowKey, err := vault.WorkflowKey(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	// Each handler has its own policy and reads the same pending requests and codes.
	handlerWithConfig := func(other config.Config) http.Handler {
		t.Helper()
		pending := oidcprovider.NewStorage(stores.RuntimeState, workflowKey, oidcprovider.NewResolver(other, nil), runtime.issuer, nil, runtime.Accounts.RequireActive, runtime.Accounts.EmailAddress)
		service := oidcprovider.New(other, runtime.issuer, pending, runtime.Authorizations, vault)
		if err := service.Initialize(t.Context()); err != nil {
			t.Fatal(err)
		}
		alternate := deps
		alternate.OIDC = service
		return web.Handler(alternate)
	}
	disabledConfig := cfg
	disabledConfig.OIDC.AllowUnregisteredClients = false
	disabledHandler := handlerWithConfig(disabledConfig)
	configuredConfig := cfg
	configuredConfig.OIDC.Clients = []config.OIDCClientConfig{{ID: clientID, Name: "Configured client", RedirectURIs: []string{declaredRedirect}}}
	configuredHandler := handlerWithConfig(configuredConfig)
	var cookie *http.Cookie
	serve := func(target http.Handler, method, path string, form url.Values, basicAuth bool) *httptest.ResponseRecorder {
		t.Helper()
		req := httptest.NewRequest(method, origin+path, strings.NewReader(form.Encode()))
		if form != nil {
			req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
			req.Header.Set("Origin", origin)
		}
		if cookie != nil {
			req.AddCookie(cookie)
		}
		if basicAuth {
			req.SetBasicAuth(url.QueryEscape(clientID), "unexpected-secret")
		}
		response := httptest.NewRecorder()
		target.ServeHTTP(response, req)
		return response
	}
	request := func(method, path string, form url.Values) *httptest.ResponseRecorder {
		return serve(handler, method, path, form, false)
	}

	discovery := request(http.MethodGet, "/.well-known/openid-configuration", nil)
	var metadata struct {
		LocalhostSupported bool `json:"localhost_client_id_supported"`
	}
	if discovery.Code != http.StatusOK || json.Unmarshal(discovery.Body.Bytes(), &metadata) != nil || !metadata.LocalhostSupported {
		t.Fatalf("localhost support missing from discovery: %d %s", discovery.Code, discovery.Body.String())
	}
	query := url.Values{"client_id": {clientID}, "redirect_uri": {declaredRedirect}, "response_type": {"code"}, "scope": {"openid profile"}, "state": {"dev-state"},
		"code_challenge": {"7w_YNF9DSfIdPf_pRjSq646_kPr-2-o9NAl16JGghdM"}, "code_challenge_method": {"S256"}}
	authorize := func() string {
		t.Helper()
		response := request(http.MethodGet, "/oauth/authorize?"+query.Encode(), nil)
		location := response.Header().Get("Location")
		if response.Code < 300 || response.Code >= 400 || !strings.HasPrefix(location, "/oidc/consent?id=") {
			t.Fatalf("authorize status/location/body = %d %q %s", response.Code, location, response.Body.String())
		}
		return location
	}
	firstConsent, _ := url.Parse(authorize())
	login := request(http.MethodPost, "/login", url.Values{"email": {email}, "password": {password}, "oidc_request": {firstConsent.Query().Get("id")}})
	if login.Code != http.StatusSeeOther || len(login.Result().Cookies()) != 1 {
		t.Fatalf("login status/body = %d %s", login.Code, login.Body.String())
	}
	cookie = login.Result().Cookies()[0]
	assertConsent := func(path string) {
		t.Helper()
		page := request(http.MethodGet, path, nil)
		if page.Code != http.StatusOK || !strings.Contains(page.Body.String(), "Local development app") ||
			!strings.Contains(page.Body.String(), "Authling cannot confirm which app on your device that is.") ||
			!strings.Contains(page.Body.String(), "This approval applies only to this sign-in.") ||
			strings.Contains(page.Body.String(), "You can revoke this access from your account page.") ||
			strings.Contains(page.Body.String(), "This access includes future changes") {
			t.Fatalf("consent page status/body = %d %s", page.Code, page.Body.String())
		}
	}
	assertConsent(firstConsent.String())
	query.Set("redirect_uri", runtimeRedirect)
	consent := authorize()
	assertConsent(consent)
	parsedConsent, _ := url.Parse(consent)
	consentID := parsedConsent.Query().Get("id")
	// An older replica looks for every request under this persisted key format.
	legacyKey := storage.DigestKey("oidc.request.", workflowKey, "oidc:request\x00"+consentID)
	if _, err := stores.RuntimeState.Get(t.Context(), legacyKey); !errors.Is(err, jetstream.ErrKeyNotFound) {
		t.Fatalf("older replica's request lookup error = %v, want key not found", err)
	}
	approval := url.Values{"id": {consentID}, "decision": {"allow"}, "consent_version": {"4"}}
	if rejected := serve(disabledHandler, http.MethodGet, consent, nil, false); rejected.Code != http.StatusBadRequest {
		t.Fatalf("disabled localhost consent page status = %d, want 400", rejected.Code)
	}
	if rejected := serve(disabledHandler, http.MethodPost, "/oidc/consent", approval, false); rejected.Code != http.StatusBadRequest {
		t.Fatalf("disabled localhost consent approval status = %d, want 400", rejected.Code)
	}
	allow := request(http.MethodPost, "/oidc/consent", approval)
	if allow.Code != http.StatusSeeOther {
		t.Fatalf("approval status/body = %d %s", allow.Code, allow.Body.String())
	}
	approvedCallback, _ := url.Parse(allow.Header().Get("Location"))
	approvedID := approvedCallback.Query().Get("id")
	if approvedID == consentID || !strings.HasPrefix(approvedID, "ar-localhost_") {
		t.Fatal("approval did not issue a new localhost request ID")
	}
	early := request(http.MethodGet, "/oauth/authorize/callback?id="+url.QueryEscape(consentID), nil)
	if strings.Contains(early.Header().Get("Location"), "code=") {
		t.Fatal("the request ID from before approval received a code")
	}
	callback := request(http.MethodGet, approvedCallback.String(), nil)
	target, err := url.Parse(callback.Header().Get("Location"))
	if err != nil || !strings.HasPrefix(target.String(), runtimeRedirect+"?") || target.Query().Get("state") != "dev-state" || target.Query().Get("code") == "" {
		t.Fatalf("callback status/location = %d %q", callback.Code, callback.Header().Get("Location"))
	}
	form := url.Values{"grant_type": {"authorization_code"}, "redirect_uri": {declaredRedirect},
		"code": {target.Query().Get("code")}, "code_verifier": {strings.Repeat("v", 43)}, "client_id": {clientID}}
	if exchange := request(http.MethodPost, "/oauth/token", form); exchange.Code != http.StatusBadRequest {
		t.Fatalf("exchange with a different callback port = %d %s", exchange.Code, exchange.Body.String())
	}
	form.Set("redirect_uri", runtimeRedirect)
	for _, tc := range []struct {
		name      string
		handler   http.Handler
		basicAuth bool
	}{
		{name: "admission disabled", handler: disabledHandler},
		{name: "client changed to configured", handler: configuredHandler},
		{name: "basic authentication", handler: handler, basicAuth: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			exchange := serve(tc.handler, http.MethodPost, "/oauth/token", form, tc.basicAuth)
			if exchange.Code != http.StatusUnauthorized || !strings.Contains(exchange.Body.String(), `"error":"invalid_client"`) {
				t.Fatalf("token status/body = %d %s", exchange.Code, exchange.Body.String())
			}
		})
	}
	form.Set("client_secret", "unexpected-secret")
	if exchange := request(http.MethodPost, "/oauth/token", form); exchange.Code != http.StatusUnauthorized {
		t.Fatalf("exchange with client authentication = %d %s", exchange.Code, exchange.Body.String())
	}
	form.Del("client_secret")
	token := request(http.MethodPost, "/oauth/token", form)
	var tokens struct {
		IDToken string `json:"id_token"`
		Refresh string `json:"refresh_token"`
	}
	if token.Code != http.StatusOK || json.Unmarshal(token.Body.Bytes(), &tokens) != nil || tokens.IDToken == "" || tokens.Refresh != "" {
		t.Fatalf("token status/body = %d %s", token.Code, token.Body.String())
	}
	claims := verifyIDToken(t, runtime, tokens.IDToken)
	if audiences, ok := claims["aud"].([]any); !ok || !slices.Equal(audiences, []any{clientID}) {
		t.Fatalf("ID token audience = %v", claims["aud"])
	}
	if grants, err := runtime.Authorizations.List(testContext(t), account.ID); err != nil || len(grants) != 0 {
		t.Fatalf("localhost authorization grants = %+v, %v", grants, err)
	}
	assertConsent(authorize())
	query.Set("prompt", "none")
	silent := request(http.MethodGet, authorize(), nil)
	if location := silent.Header().Get("Location"); !strings.HasPrefix(location, runtimeRedirect+"?") || !strings.Contains(location, "error=consent_required") {
		t.Fatalf("silent authorization status/location = %d %q", silent.Code, location)
	}
	query.Del("prompt")

	for _, redirect := range []string{"http://example.org/callback", "http://localhost:5173/auth/callback", "http://127.0.0.1:5173/other", "http://[::1]:5173/auth/callback"} {
		query.Set("redirect_uri", redirect)
		rejection := request(http.MethodGet, "/oauth/authorize?"+query.Encode(), nil)
		if rejection.Code != http.StatusBadRequest || rejection.Header().Get("Location") != "" {
			t.Errorf("redirect %q rejection = %d %q", redirect, rejection.Code, rejection.Header().Get("Location"))
		}
	}
	query.Set("redirect_uri", runtimeRedirect)
	assertProtocolError := func(code string) {
		t.Helper()
		rejection := request(http.MethodGet, "/oauth/authorize?"+query.Encode(), nil)
		if location := rejection.Header().Get("Location"); !strings.HasPrefix(location, runtimeRedirect+"?") || !strings.Contains(location, "error="+code) {
			t.Errorf("wanted %s, got %d %q", code, rejection.Code, location)
		}
	}
	for _, scope := range []string{"openid email", "openid offline_access"} {
		query.Set("scope", scope)
		assertProtocolError("invalid_scope")
	}
	query.Set("scope", "openid")
	query.Set("resource", cfg.OIDC.Resources[0].URI)
	assertProtocolError("invalid_target")
	query.Del("resource")
	query.Set("code_challenge_method", "plain")
	assertProtocolError("invalid_request")
	query.Set("code_challenge_method", "S256")
	query.Del("code_challenge")
	assertProtocolError("invalid_request")
}
