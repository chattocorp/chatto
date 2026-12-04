package app

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/chattocorp/chatto/authling/internal/config"
	"github.com/chattocorp/chatto/authling/internal/web"
)

// A CIMD client on a public HTTPS issuer may use a loopback HTTP redirect URI
// (RFC 8252 section 7.3). Any local application can use the same client ID, so
// the consent page shows the redirect host with a warning, and a stored grant
// never approves such a request without the consent page. A redirect URI that
// is not loopback keeps normal grant reuse.
func TestOIDCCIMDClientWithLoopbackRedirectOnHTTPSIssuerAlwaysAsksForConsent(t *testing.T) {
	const origin = "https://auth.example"
	const loopbackRedirect = "http://127.0.0.1:43123/callback"
	const remoteRedirect = "https://client.example/callback"
	metadata := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = fmt.Fprintf(w, `{"client_id":%q,"client_name":"Local Tool","redirect_uris":[%q,%q],"token_endpoint_auth_method":"none"}`, "http://"+r.Host+r.URL.Path, loopbackRedirect, remoteRedirect)
	}))
	defer metadata.Close()
	clientID := metadata.URL + "/client.json"

	cfg := embeddedTestConfig(t)
	cfg.HTTP = config.HTTPConfig{PublicURL: origin}
	cfg.OIDC.AllowUnregisteredClients = true
	// The metadata document is on loopback here only so that the test can serve
	// it. The redirect URI, not the document location, is under test.
	cfg.OIDC.CIMDTrustedLoopbackHosts = []string{"127.0.0.1"}
	runtime, cancel, runErrors := startTestRuntime(t, cfg)
	defer stopTestRuntime(t, runtime, cancel, runErrors)
	if _, err := runtime.Accounts.CreateLocal(testContext(t), "oidc@example.com", "a deliberately uncommon password"); err != nil {
		t.Fatal(err)
	}
	handler := web.Handler(web.Dependencies{Accounts: runtime.Accounts, Authentication: runtime.Authentication, Sessions: runtime.Sessions, Authorizations: runtime.Authorizations, OIDC: runtime.OIDC, PublicURL: origin})
	request := func(method, path, body string, cookie *http.Cookie) *httptest.ResponseRecorder {
		t.Helper()
		req := httptest.NewRequest(method, origin+path, strings.NewReader(body))
		if body != "" {
			req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
			req.Header.Set("Origin", origin)
		}
		if cookie != nil {
			req.AddCookie(cookie)
		}
		response := httptest.NewRecorder()
		handler.ServeHTTP(response, req)
		return response
	}
	// authorize starts a request and returns its consent request ID.
	authorize := func(redirect string, prompt ...string) string {
		t.Helper()
		query := url.Values{"client_id": {clientID}, "redirect_uri": {redirect}, "response_type": {"code"}, "scope": {"openid"}, "state": {"state-value"}, "code_challenge": {"7w_YNF9DSfIdPf_pRjSq646_kPr-2-o9NAl16JGghdM"}, "code_challenge_method": {"S256"}}
		if len(prompt) == 1 {
			query.Set("prompt", prompt[0])
		}
		response := request(http.MethodGet, "/oauth/authorize?"+query.Encode(), "", nil)
		location := response.Header().Get("Location")
		if response.Code < 300 || response.Code >= 400 || !strings.HasPrefix(location, "/oidc/consent?id=") {
			t.Fatalf("authorize status/location/body = %d %q %s", response.Code, location, response.Body.String())
		}
		parsed, _ := url.Parse(location)
		return parsed.Query().Get("id")
	}
	const warning = "Authling cannot confirm which app on your device that is."

	requestID := authorize(loopbackRedirect)
	login := request(http.MethodPost, "/login", url.Values{"email": {"oidc@example.com"}, "password": {"a deliberately uncommon password"}, "oidc_request": {requestID}}.Encode(), nil)
	if login.Code != http.StatusSeeOther || len(login.Result().Cookies()) != 1 {
		t.Fatalf("login status/body = %d %s", login.Code, login.Body.String())
	}
	cookie := login.Result().Cookies()[0]
	page := request(http.MethodGet, "/oidc/consent?id="+url.QueryEscape(requestID), "", cookie)
	if page.Code != http.StatusOK || !strings.Contains(page.Body.String(), warning) || !strings.Contains(page.Body.String(), "Local Tool") {
		t.Fatalf("first consent status/body = %d %s", page.Code, page.Body.String())
	}
	allow := request(http.MethodPost, "/oidc/consent", url.Values{"id": {requestID}, "decision": {"allow"}, "consent_version": {"4"}}.Encode(), cookie)
	if allow.Code != http.StatusSeeOther {
		t.Fatalf("consent status/body = %d %s", allow.Code, allow.Body.String())
	}
	callback := request(http.MethodGet, allow.Header().Get("Location"), "", cookie)
	if target := callback.Header().Get("Location"); !strings.HasPrefix(target, loopbackRedirect+"?") || !strings.Contains(target, "code=") {
		t.Fatalf("callback status/location = %d %q", callback.Code, target)
	}

	t.Run("stored grant does not skip consent for a loopback redirect", func(t *testing.T) {
		requestID := authorize(loopbackRedirect)
		page := request(http.MethodGet, "/oidc/consent?id="+url.QueryEscape(requestID), "", cookie)
		if page.Code != http.StatusOK || !strings.Contains(page.Body.String(), warning) {
			t.Fatalf("repeat consent status/body = %d %s", page.Code, page.Body.String())
		}
	})

	// RFC 8252 sections 7.3 and 8.3: a loopback IP literal matches on any port.
	t.Run("loopback IP redirect on another port", func(t *testing.T) {
		const otherPort = "http://127.0.0.1:51234/callback"
		requestID := authorize(otherPort)
		page := request(http.MethodGet, "/oidc/consent?id="+url.QueryEscape(requestID), "", cookie)
		if page.Code != http.StatusOK || !strings.Contains(page.Body.String(), warning) {
			t.Fatalf("other-port consent status/body = %d %s", page.Code, page.Body.String())
		}
		allow := request(http.MethodPost, "/oidc/consent", url.Values{"id": {requestID}, "decision": {"allow"}, "consent_version": {"4"}}.Encode(), cookie)
		callback := request(http.MethodGet, allow.Header().Get("Location"), "", cookie)
		if target := callback.Header().Get("Location"); !strings.HasPrefix(target, otherPort+"?") || !strings.Contains(target, "code=") {
			t.Fatalf("other-port callback status/location = %d %q", callback.Code, target)
		}
	})

	t.Run("prompt=none fails for a loopback redirect", func(t *testing.T) {
		requestID := authorize(loopbackRedirect, "none")
		response := request(http.MethodGet, "/oidc/consent?id="+url.QueryEscape(requestID), "", cookie)
		if location := response.Header().Get("Location"); !strings.HasPrefix(location, loopbackRedirect+"?") || !strings.Contains(location, "error=consent_required") {
			t.Fatalf("silent status/location = %d %q", response.Code, location)
		}
	})

	t.Run("stored grant still covers a redirect that is not loopback", func(t *testing.T) {
		requestID := authorize(remoteRedirect)
		response := request(http.MethodGet, "/oidc/consent?id="+url.QueryEscape(requestID), "", cookie)
		if response.Code != http.StatusSeeOther || strings.HasPrefix(response.Header().Get("Location"), "/oidc/consent") {
			t.Fatalf("reuse status/location/body = %d %q %s", response.Code, response.Header().Get("Location"), response.Body.String())
		}
	})
}
