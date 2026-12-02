package web

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/a-h/templ"
)

func TestHomeRedirectsToSignIn(t *testing.T) {
	response := httptest.NewRecorder()
	Handler().ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/", nil))
	if response.Code != http.StatusSeeOther || response.Header().Get("Location") != "/login" {
		t.Fatal("signed-out root request must redirect to sign-in")
	}
}

func TestHandlerRendersLoginWithLocalNavigationScript(t *testing.T) {
	request := httptest.NewRequest(http.MethodGet, "/login", nil)
	response := httptest.NewRecorder()

	Handler().ServeHTTP(response, request)

	if response.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d", response.Code, http.StatusOK)
	}
	body := response.Body.String()
	if !strings.Contains(body, "<title>Sign in · Account service</title>") {
		t.Fatalf("body does not contain the site name: %q", body)
	}
	// Without a configured introduction, the page shows no fallback text.
	if strings.Contains(body, "with your email address and password") {
		t.Fatalf("body contains a fallback introduction: %q", body)
	}
	if strings.Contains(body, `<meta name="description"`) {
		t.Fatalf("body unexpectedly contains a description: %q", body)
	}
	if !strings.Contains(body, `src="`+browserAssets.url("app.js")+`"`) || strings.Contains(body, "<script>") {
		t.Fatal("home must load the local navigation module without inline scripts")
	}
	if got := response.Header().Get("Content-Security-Policy"); !strings.Contains(got, "default-src 'none'") {
		t.Fatalf("Content-Security-Policy = %q, want fail-closed default", got)
	}
}

func TestHomePreservesSessionWhenServicesAreUnavailable(t *testing.T) {
	r := httptest.NewRequest(http.MethodGet, "/", nil)
	r.AddCookie(&http.Cookie{Name: developmentSessionCookieName, Value: "existing-session"})
	w := httptest.NewRecorder()
	Handler().ServeHTTP(w, r)
	if w.Code != http.StatusServiceUnavailable || w.Header().Get("Set-Cookie") != "" {
		t.Fatal("unavailable session services must not sign the user out")
	}
	if w.Header().Get("Cache-Control") != "no-store" {
		t.Fatal("session response must not be cached")
	}
}

func TestChangePasswordWellKnownURLRedirectsToPasswordPage(t *testing.T) {
	for _, method := range []string{http.MethodGet, http.MethodHead} {
		t.Run(method, func(t *testing.T) {
			request := httptest.NewRequest(method, changePasswordWellKnownPath, nil)
			response := httptest.NewRecorder()

			Handler().ServeHTTP(response, request)

			if response.Code != http.StatusSeeOther {
				t.Fatalf("status = %d, want %d", response.Code, http.StatusSeeOther)
			}
			if got := response.Header().Get("Location"); got != accountPasswordPath {
				t.Fatalf("Location = %q, want %q", got, accountPasswordPath)
			}
			if got := response.Header().Get("Cache-Control"); got != "no-store" {
				t.Fatalf("Cache-Control = %q, want no-store", got)
			}
		})
	}

	request := httptest.NewRequest(http.MethodGet, "/.well-known/unknown", nil)
	response := httptest.NewRecorder()
	Handler().ServeHTTP(response, request)
	if response.Code != http.StatusNotFound {
		t.Fatalf("unknown well-known status = %d, want %d", response.Code, http.StatusNotFound)
	}
}

func TestLoginPageAutofocusesEmail(t *testing.T) {
	request := httptest.NewRequest(http.MethodGet, "/login", nil)
	response := httptest.NewRecorder()

	Handler().ServeHTTP(response, request)

	if response.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d", response.Code, http.StatusOK)
	}
	body := response.Body.String()
	autofocusesEmail := false
	for _, input := range regexp.MustCompile(`<input\b[^>]*>`).FindAllString(body, -1) {
		if strings.Contains(input, `name="email"`) && strings.Contains(input, `autocomplete="email"`) && strings.Contains(input, " autofocus") {
			autofocusesEmail = true
		}
	}
	if !autofocusesEmail {
		t.Fatalf("login page email input does not have autofocus: %q", body)
	}
	if !strings.Contains(body, `href="/password-reset"`) || !strings.Contains(body, "Forgot your password?") {
		t.Fatalf("login page does not link to password reset: %q", body)
	}
}

func TestLoginPageAcceptsOnlyPasswordChangeReturnPath(t *testing.T) {
	tests := []struct {
		name       string
		returnPath string
		wantHidden bool
	}{
		{name: "password change", returnPath: accountPasswordPath, wantHidden: true},
		{name: "external URL", returnPath: "https://attacker.example", wantHidden: false},
		{name: "scheme-relative URL", returnPath: "//attacker.example", wantHidden: false},
		{name: "other internal path", returnPath: "/account", wantHidden: false},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			request := httptest.NewRequest(http.MethodGet, "/login?"+url.Values{loginReturnParameter: {test.returnPath}}.Encode(), nil)
			response := httptest.NewRecorder()
			Handler().ServeHTTP(response, request)

			if response.Code != http.StatusOK {
				t.Fatalf("status = %d, want %d", response.Code, http.StatusOK)
			}
			hasHidden := strings.Contains(response.Body.String(), `name="return_to" value="/account/password"`)
			if hasHidden != test.wantHidden {
				t.Fatalf("return-path hidden field present = %v, want %v", hasHidden, test.wantHidden)
			}
		})
	}
}

func TestPasswordResetPageRendersWithoutAccountDisclosure(t *testing.T) {
	request := httptest.NewRequest(http.MethodGet, "/password-reset", nil)
	response := httptest.NewRecorder()

	Handler().ServeHTTP(response, request)

	if response.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d", response.Code, http.StatusOK)
	}
	body := response.Body.String()
	if !strings.Contains(body, "Reset your password") || !strings.Contains(body, `action="/password-reset"`) {
		t.Fatalf("body does not contain the password reset form: %q", body)
	}
	if strings.Contains(body, "account exists") || strings.Contains(body, "account not found") || strings.Contains(body, "<script>") {
		t.Fatalf("password reset page has disclosure or script content: %q", body)
	}
}

func TestOneTimeCodeInputsDisableOnePassword(t *testing.T) {
	tests := []struct {
		name string
		page templ.Component
	}{
		{name: "signup", page: codePage("flow", "", "")},
		{name: "password reset", page: passwordResetCodePage("flow", "", "")},
		{name: "email change", page: emailChangeCodePage("flow", "")},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			var body strings.Builder
			if err := test.page.Render(context.Background(), &body); err != nil {
				t.Fatal(err)
			}
			if !strings.Contains(body.String(), `autocomplete="one-time-code" data-1p-ignore="true"`) {
				t.Fatalf("one-time code input does not opt out of 1Password: %q", body.String())
			}
		})
	}
}

func TestHandlerServesEmbeddedStylesheet(t *testing.T) {
	request := httptest.NewRequest(http.MethodGet, "/assets/app.css", nil)
	response := httptest.NewRecorder()

	Handler().ServeHTTP(response, request)

	if response.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d", response.Code, http.StatusOK)
	}
	if got := response.Header().Get("Content-Type"); !strings.HasPrefix(got, "text/css") {
		t.Fatalf("Content-Type = %q, want text/css", got)
	}
	if response.Body.Len() == 0 {
		t.Fatal("embedded stylesheet is empty")
	}
}

func TestHandlerDoesNotExposeAccountDataSync(t *testing.T) {
	request := httptest.NewRequest(http.MethodGet, "/data/sync", nil)
	response := httptest.NewRecorder()

	Handler().ServeHTTP(response, request)

	if response.Code != http.StatusNotFound {
		t.Fatalf("status = %d, want %d", response.Code, http.StatusNotFound)
	}
}

func TestSessionCookieAttributes(t *testing.T) {
	response := httptest.NewRecorder()
	expiresAt := time.Now().UTC().Truncate(time.Second).Add(90 * 24 * time.Hour)
	setSessionCookie(response, "opaque", true, expiresAt)
	cookies := response.Result().Cookies()
	if len(cookies) != 1 {
		t.Fatalf("cookies = %d, want 1", len(cookies))
	}
	cookie := cookies[0]
	if cookie.Name != secureSessionCookieName || cookie.Value != "opaque" || cookie.Path != "/" || !cookie.Secure || !cookie.HttpOnly || cookie.SameSite != http.SameSiteLaxMode || !cookie.Expires.Equal(expiresAt) || cookie.MaxAge != 90*24*60*60 {
		t.Fatalf("session cookie = %+v", cookie)
	}
}

func TestSessionCookieRejectsDuplicateValues(t *testing.T) {
	request := httptest.NewRequest(http.MethodGet, "https://auth.example/account", nil)
	request.Header.Set("Cookie", secureSessionCookieName+"=first; "+secureSessionCookieName+"=second")
	if _, err := sessionCookie(request, true); err != errAmbiguousSessionCookie {
		t.Fatalf("sessionCookie error = %v, want %v", err, errAmbiguousSessionCookie)
	}
}

func TestSameOriginRejectsMissingAndCrossSiteSignals(t *testing.T) {
	expected, err := url.Parse("https://auth.example")
	if err != nil {
		t.Fatal(err)
	}
	tests := []struct {
		name, requestURL, origin, fetchSite string
		want                                bool
	}{
		{name: "matching origin", origin: "https://auth.example", want: true},
		{name: "different origin", origin: "https://evil.example", want: false},
		{name: "scheme mismatch", origin: "http://auth.example", want: false},
		{name: "opaque origin", origin: "null", fetchSite: "same-origin", want: false},
		{name: "origin with path", origin: "https://auth.example/forged", fetchSite: "same-origin", want: false},
		{name: "same-origin fetch metadata supplements origin", origin: "https://auth.example", fetchSite: "same-origin", want: true},
		{name: "same-origin metadata without origin", fetchSite: "same-origin", want: false},
		{name: "missing browser evidence", want: false},
		{name: "cross-site fetch metadata", fetchSite: "cross-site", want: false},
		{name: "cross-site metadata overrides a matching origin", origin: "https://auth.example", fetchSite: "cross-site", want: false},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			requestURL := test.requestURL
			if requestURL == "" {
				requestURL = "https://auth.example/signup"
			}
			request := httptest.NewRequest(http.MethodPost, requestURL, nil)
			request.Header.Set("Origin", test.origin)
			request.Header.Set("Sec-Fetch-Site", test.fetchSite)
			if got := sameOrigin(request, expected); got != test.want {
				t.Fatalf("sameOrigin = %v, want %v", got, test.want)
			}
		})
	}
}

func TestHandlerRedirectsNonCanonicalHost(t *testing.T) {
	request := httptest.NewRequest(http.MethodGet, "https://alias.example/", nil)
	response := httptest.NewRecorder()

	Handler(Dependencies{PublicURL: "https://auth.example"}).ServeHTTP(response, request)

	if response.Code != http.StatusTemporaryRedirect {
		t.Fatalf("status = %d, want %d", response.Code, http.StatusTemporaryRedirect)
	}
}

func TestHandlerAcceptsCanonicalHostWithImplicitDefaultPort(t *testing.T) {
	tests := []struct {
		name, publicURL, requestURL string
	}{
		{name: "HTTPS", publicURL: "https://auth.example", requestURL: "https://auth.example/"},
		{name: "HTTP", publicURL: "http://localhost", requestURL: "http://localhost/"},
		{name: "explicit HTTPS default", publicURL: "https://auth.example:443", requestURL: "https://auth.example/"},
		{name: "explicit HTTP default", publicURL: "http://localhost:80", requestURL: "http://localhost/"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			request := httptest.NewRequest(http.MethodGet, test.requestURL+"login", nil)
			response := httptest.NewRecorder()

			Handler(Dependencies{PublicURL: test.publicURL}).ServeHTTP(response, request)

			if response.Code != http.StatusOK {
				t.Fatalf("status = %d, want %d", response.Code, http.StatusOK)
			}
		})
	}
}

func TestHandlerUsesForwardedOriginOnlyWhenExplicitlyTrusted(t *testing.T) {
	for _, test := range []struct {
		name  string
		trust bool
		want  int
	}{
		{name: "disabled", want: http.StatusTemporaryRedirect},
		{name: "enabled", trust: true, want: http.StatusOK},
	} {
		t.Run(test.name, func(t *testing.T) {
			request := httptest.NewRequest(http.MethodGet, "http://localhost:8080/login", nil)
			request.Header.Set("X-Forwarded-Host", "auth.example:42443")
			request.Header.Set("X-Forwarded-Proto", "https")
			response := httptest.NewRecorder()

			Handler(Dependencies{
				PublicURL: "https://auth.example:42443", TrustProxyHeaders: test.trust,
			}).ServeHTTP(response, request)

			if response.Code != test.want {
				t.Fatalf("status = %d, want %d", response.Code, test.want)
			}
		})
	}
}

func TestHandlerRejectsMalformedTrustedProxyOrigins(t *testing.T) {
	tests := []struct {
		name   string
		hosts  []string
		protos []string
	}{
		{name: "missing host", protos: []string{"https"}},
		{name: "missing protocol", hosts: []string{"auth.example:42443"}},
		{name: "unsupported protocol", hosts: []string{"auth.example:42443"}, protos: []string{"ftp"}},
		{name: "forwarded host chain", hosts: []string{"attacker.example", "auth.example:42443"}, protos: []string{"https"}},
		{name: "forwarded protocol chain", hosts: []string{"auth.example:42443"}, protos: []string{"http", "https"}},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			request := httptest.NewRequest(http.MethodGet, "http://localhost:8080/", nil)
			for _, host := range test.hosts {
				request.Header.Add("X-Forwarded-Host", host)
			}
			for _, protocol := range test.protos {
				request.Header.Add("X-Forwarded-Proto", protocol)
			}
			response := httptest.NewRecorder()

			Handler(Dependencies{
				PublicURL: "https://auth.example:42443", TrustProxyHeaders: true,
			}).ServeHTTP(response, request)

			if response.Code != http.StatusBadRequest {
				t.Fatalf("status = %d, want %d", response.Code, http.StatusBadRequest)
			}
		})
	}
}

func TestCanonicalRedirectUsesOnlyConfiguredOrigin(t *testing.T) {
	for _, test := range []struct{ name, method, requestURL, want string }{
		{"alias", "GET", "https://alias.example/login?next=%2Faccount", "https://auth.example/login?next=%2Faccount"},
		{"upgrade", "GET", "http://auth.example/login", "https://auth.example/login"},
		{"port", "GET", "https://auth.example:8443/", "https://auth.example/"},
		{"escaped path", "GET", "https://alias.example/a%2Fb?x=%26", "https://auth.example/a%2Fb?x=%26"},
		{"authority-like path", "GET", "https://alias.example//evil.example/path", "https://auth.example//evil.example/path"},
		{"token POST", "POST", "https://alias.example/oauth/token", "https://auth.example/oauth/token"},
		{"discovery", "GET", "https://alias.example/.well-known/openid-configuration", "https://auth.example/.well-known/openid-configuration"},
	} {
		t.Run(test.name, func(t *testing.T) {
			canonical, _ := url.Parse("https://auth.example")
			handler := redirectToCanonicalOrigin(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { t.Fatal("alias reached application handler") }), canonical)
			request := httptest.NewRequest(test.method, test.requestURL, strings.NewReader("secret=value"))
			request.Header.Set("X-Forwarded-Host", "evil.example")
			response := httptest.NewRecorder()
			handler.ServeHTTP(response, request)
			if response.Code != http.StatusTemporaryRedirect || response.Header().Get("Location") != test.want {
				t.Fatalf("response = %d %q, want 307 %q", response.Code, response.Header().Get("Location"), test.want)
			}
			if response.Header().Get("Set-Cookie") != "" || response.Header().Get("Cache-Control") != "no-store" {
				t.Fatal("redirect must not set a cookie or be cached")
			}
		})
	}
}

func TestCanonicalRedirectRejectsMalformedHost(t *testing.T) {
	for _, host := range []string{"", "user@auth.example", "alias.example/path", "alias.example?query", "alias.example#fragment", "alias.example:invalid"} {
		t.Run(host, func(t *testing.T) {
			request := httptest.NewRequest("GET", "https://alias.example/", nil)
			request.Host = host
			response := httptest.NewRecorder()
			Handler(Dependencies{PublicURL: "https://auth.example"}).ServeHTTP(response, request)
			if response.Code != http.StatusBadRequest || response.Header().Get("Location") != "" {
				t.Fatalf("malformed host response = %d", response.Code)
			}
		})
	}
}
