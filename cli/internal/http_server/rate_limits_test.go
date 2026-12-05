package http_server

import (
	"bytes"
	"encoding/json"
	"net/http"
	"strconv"
	"testing"
)

// The login-attempt limit (FDR-023) of these tests: ten attempts, then one more
// attempt every minute.
const testLoginFailureBurst = 10

func postLogin(t *testing.T, client *http.Client, url, login, password string) *http.Response {
	t.Helper()
	body, _ := json.Marshal(map[string]string{"login": login, "password": password})
	resp, err := client.Post(url+"/auth/login", "application/json", bytes.NewReader(body))
	if err != nil {
		t.Fatalf("POST /auth/login: %v", err)
	}
	t.Cleanup(func() { resp.Body.Close() })
	return resp
}

func assertRateLimitedResponse(t *testing.T, resp *http.Response) {
	t.Helper()
	if resp.StatusCode != http.StatusTooManyRequests {
		t.Fatalf("status = %d, want 429", resp.StatusCode)
	}
	if seconds, err := strconv.Atoi(resp.Header.Get("Retry-After")); err != nil || seconds < 1 {
		t.Fatalf("Retry-After = %q, want whole seconds", resp.Header.Get("Retry-After"))
	}
	var result map[string]string
	if err := json.NewDecoder(resp.Body).Decode(&result); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if result["error"] != rateLimitedMessage {
		t.Fatalf("error = %q, want %q", result["error"], rateLimitedMessage)
	}
}

// Failed logins throttle an existing account and an unknown login with the
// same response, so a 429 does not show whether an account exists.
func TestAuthRoutes_LoginThrottlesFailedAttempts(t *testing.T) {
	ts, client, chattoCore := setupTestHTTPServer(t)
	ctx := testContext(t)
	if _, err := chattoCore.CreateUser(ctx, "system", "victim", "Victim", "password123"); err != nil {
		t.Fatalf("CreateUser: %v", err)
	}

	for _, login := range []string{"victim", "nobody"} {
		for i := range testLoginFailureBurst {
			if resp := postLogin(t, client, ts.URL, login, "wrong-password"); resp.StatusCode != http.StatusUnauthorized {
				t.Fatalf("%s: failed login %d status = %d, want 401", login, i+1, resp.StatusCode)
			}
		}
		assertRateLimitedResponse(t, postLogin(t, client, ts.URL, login, "wrong-password"))
	}
	// The correct password is throttled too, until the limit frees a unit.
	assertRateLimitedResponse(t, postLogin(t, client, ts.URL, "victim", "password123"))
}

// With the network limit enabled, the covered authentication routes share
// one allowance. Requests that fail validation use units too.
func TestAuthRoutes_NetworkLimitAppliesToAuthRoutes(t *testing.T) {
	ts, client, _ := setupTestHTTPServerWithHook(t, func(s *HTTPServer) {
		s.config.Auth.RequestRateLimitEnabled = true
	})
	const burst = 120

	status := func(path string) int {
		resp, err := client.Post(ts.URL+path, "application/json", bytes.NewReader([]byte(`{}`)))
		if err != nil {
			t.Fatalf("POST %s: %v", path, err)
		}
		resp.Body.Close()
		return resp.StatusCode
	}
	for i := range burst {
		if got := status("/auth/login"); got == http.StatusTooManyRequests {
			t.Fatalf("request %d was throttled before the burst ended", i+1)
		}
	}
	// The routes share one allowance.
	for _, path := range []string{"/auth/login", "/auth/forgot-password", "/auth/reset-password", "/auth/verify-email/confirm-code"} {
		if got := status(path); got != http.StatusTooManyRequests {
			t.Fatalf("%s after the burst: status = %d, want 429", path, got)
		}
	}
}

// The limit keys the address that Gin resolves through the trusted proxies. A
// client cannot choose its key with X-Forwarded-For unless the connection
// comes from a trusted proxy.
func TestAuthRoutes_NetworkLimitOptInAndTrustedProxyAddress(t *testing.T) {
	const burst = 120
	tests := []struct {
		name           string
		enabled        bool
		trustedProxies []string
		wantThrottled  bool
	}{
		{name: "disabled by default"},
		{name: "untrusted forwarding header", enabled: true, wantThrottled: true},
		{name: "trusted proxy", enabled: true, trustedProxies: []string{"127.0.0.1", "::1"}},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			ts, client, _ := setupTestHTTPServerWithHook(t, func(s *HTTPServer) {
				s.config.Auth.RequestRateLimitEnabled = test.enabled
				if err := s.router.SetTrustedProxies(test.trustedProxies); err != nil {
					t.Fatal(err)
				}
			})
			throttled := false
			for i := range burst + 1 {
				req, err := http.NewRequest(http.MethodPost, ts.URL+"/auth/login", bytes.NewReader([]byte(`{}`)))
				if err != nil {
					t.Fatal(err)
				}
				req.Header.Set("Content-Type", "application/json")
				req.Header.Set("X-Forwarded-For", "198.51.100."+strconv.Itoa(i%250+1))
				resp, err := client.Do(req)
				if err != nil {
					t.Fatal(err)
				}
				resp.Body.Close()
				switch resp.StatusCode {
				case http.StatusTooManyRequests:
					throttled = true
				case http.StatusBadRequest:
				default:
					t.Fatalf("request %d: status = %d, want 400 or 429", i+1, resp.StatusCode)
				}
			}
			if throttled != test.wantThrottled {
				t.Fatalf("throttled = %v, want %v", throttled, test.wantThrottled)
			}
		})
	}
}
