package app

import (
	"encoding/json"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"testing"

	"github.com/chattocorp/chatto/authling/internal/config"
	"github.com/chattocorp/chatto/authling/internal/web"
)

// TestOIDCFirstPartySignupEntry covers prompt=create, login_hint, and
// first-party consent through the public HTTP surface.
func TestOIDCFirstPartySignupEntry(t *testing.T) {
	cfg := embeddedTestConfig(t)
	cfg.HTTP = config.HTTPConfig{BindAddress: "127.0.0.1:8080", PublicURL: "http://localhost:8080"}
	cfg.OIDC.Clients = []config.OIDCClientConfig{
		{ID: "console", Name: "Console", RedirectURIs: []string{"http://localhost:9999/callback"}, FirstParty: true},
		{ID: "test-client", Name: "Test Client", RedirectURIs: []string{"http://localhost:9999/callback"}},
	}
	runtime, cancel, runErrors := startTestRuntime(t, cfg)
	defer stopTestRuntime(t, runtime, cancel, runErrors)
	account, err := runtime.Accounts.CreateLocal(t.Context(), "oidc@example.com", "a deliberately uncommon password")
	if err != nil {
		t.Fatal(err)
	}
	session, _, err := runtime.Sessions.Create(t.Context(), account.ID)
	if err != nil {
		t.Fatal(err)
	}
	cookie := &http.Cookie{Name: "authling_session", Value: session}
	handler := web.Handler(web.Dependencies{Accounts: runtime.Accounts, Authentication: runtime.Authentication, Registration: runtime.Registration, Sessions: runtime.Sessions, Authorizations: runtime.Authorizations, OIDC: runtime.OIDC, PublicURL: cfg.HTTP.PublicURLOrDefault()})

	// authorize starts a request and returns its consent-page response.
	authorize := func(t *testing.T, clientID string, extra url.Values, cookie *http.Cookie) (string, string, int) {
		t.Helper()
		query := url.Values{"client_id": {clientID}, "redirect_uri": {"http://localhost:9999/callback"}, "response_type": {"code"}, "scope": {"openid email"}, "state": {"state-value"}, "code_challenge": {"7w_YNF9DSfIdPf_pRjSq646_kPr-2-o9NAl16JGghdM"}, "code_challenge_method": {"S256"}}
		for name, values := range extra {
			query[name] = values
		}
		response := requestHandler(t, handler, http.MethodGet, "/oauth/authorize?"+query.Encode(), "", cookie)
		location := response.Header().Get("Location")
		if !strings.HasPrefix(location, "/oidc/consent?id=") {
			t.Fatalf("authorize status/location = %d %q", response.Code, location)
		}
		parsed, _ := url.Parse(location)
		requestID := parsed.Query().Get("id")
		consent := requestHandler(t, handler, http.MethodGet, location, "", cookie)
		return requestID, consent.Header().Get("Location"), consent.Code
	}

	t.Run("discovery advertises create", func(t *testing.T) {
		response := requestHandler(t, handler, http.MethodGet, "/.well-known/openid-configuration", "", nil)
		var metadata struct {
			Prompts []string `json:"prompt_values_supported"`
		}
		if err := json.Unmarshal(response.Body.Bytes(), &metadata); err != nil || !slices.Equal(metadata.Prompts, []string{"none", "login", "consent", "create"}) {
			t.Fatalf("prompt_values_supported = %v, error = %v", metadata.Prompts, err)
		}
	})

	t.Run("create starts on signup with the hint prefilled", func(t *testing.T) {
		requestID, location, _ := authorize(t, "test-client", url.Values{"prompt": {"create"}, "login_hint": {"new.person@example.com"}}, nil)
		if location != "/signup?id="+url.QueryEscape(requestID) {
			t.Fatalf("unauthenticated create location = %q", location)
		}
		signup := requestHandler(t, handler, http.MethodGet, location, "", nil)
		body := signup.Body.String()
		if signup.Code != http.StatusOK || !strings.Contains(body, `value="new.person@example.com"`) {
			t.Fatalf("signup status = %d, hint not prefilled", signup.Code)
		}
		if !strings.Contains(body, `href="/login?id=`+url.QueryEscape(requestID)+`"`) {
			t.Fatal("signup page does not link to login for this request")
		}
		login := requestHandler(t, handler, http.MethodGet, "/login?id="+url.QueryEscape(requestID), "", nil)
		if !strings.Contains(login.Body.String(), `value="new.person@example.com"`) {
			t.Fatal("login page does not prefill the hint")
		}
	})

	t.Run("without create, login is the entry and invalid hints are ignored", func(t *testing.T) {
		requestID, location, _ := authorize(t, "test-client", url.Values{"login_hint": {"not an email"}}, nil)
		if location != "/login?id="+url.QueryEscape(requestID) {
			t.Fatalf("unauthenticated location = %q", location)
		}
		login := requestHandler(t, handler, http.MethodGet, location, "", nil)
		if strings.Contains(login.Body.String(), "not an email") {
			t.Fatal("invalid hint was rendered")
		}
	})

	t.Run("create with an active session needs no new signup", func(t *testing.T) {
		_, location, code := authorize(t, "console", url.Values{"prompt": {"create"}}, cookie)
		if code != http.StatusSeeOther || !strings.HasPrefix(location, "/oauth/authorize/callback") {
			t.Fatalf("signed-in create status/location = %d %q", code, location)
		}
	})

	revokeAll := func(t *testing.T) {
		t.Helper()
		grants, err := runtime.Authorizations.List(t.Context(), account.ID)
		if err != nil {
			t.Fatal(err)
		}
		for _, grant := range grants {
			if err := runtime.Authorizations.Revoke(t.Context(), account.ID, grant.ID); err != nil {
				t.Fatal(err)
			}
		}
	}

	t.Run("first-party client skips consent and records a grant", func(t *testing.T) {
		revokeAll(t)
		_, location, code := authorize(t, "console", nil, cookie)
		if code != http.StatusSeeOther || !strings.HasPrefix(location, "/oauth/authorize/callback") {
			t.Fatalf("first-party status/location = %d %q", code, location)
		}
		if _, covered, err := runtime.Authorizations.CoveringGrant(t.Context(), account.ID, "console", []string{"openid", "email"}, ""); err != nil || !covered {
			t.Fatalf("first-party grant covered = %v, error = %v", covered, err)
		}
	})

	t.Run("first-party client still honors prompt=consent", func(t *testing.T) {
		_, location, code := authorize(t, "console", url.Values{"prompt": {"consent"}}, cookie)
		if code != http.StatusOK || location != "" {
			t.Fatalf("prompt=consent status/location = %d %q", code, location)
		}
	})

	t.Run("first-party grant is recorded again after revocation", func(t *testing.T) {
		revokeAll(t)
		_, location, code := authorize(t, "console", url.Values{"prompt": {"none"}}, cookie)
		if code != http.StatusSeeOther || !strings.HasPrefix(location, "/oauth/authorize/callback") {
			t.Fatalf("silent first-party status/location = %d %q", code, location)
		}
	})

	t.Run("create sends an expired session to login", func(t *testing.T) {
		requestID, location, _ := authorize(t, "console", url.Values{"prompt": {"create"}, "max_age": {"0"}}, cookie)
		if location != "/login?id="+url.QueryEscape(requestID) {
			t.Fatalf("expired-session create location = %q", location)
		}
	})

	t.Run("other clients still show consent", func(t *testing.T) {
		_, location, code := authorize(t, "test-client", nil, cookie)
		if code != http.StatusOK || location != "" {
			t.Fatalf("third-party status/location = %d %q", code, location)
		}
	})
}
