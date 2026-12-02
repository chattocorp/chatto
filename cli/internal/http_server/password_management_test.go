package http_server

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
)

func TestPasswordRecoveryDisabledBeforeValidation(t *testing.T) {
	ts, client, _ := setupTestHTTPServerWithHook(t, func(server *HTTPServer) {
		server.config.Auth.DirectLogin = new(false)
	})
	for _, path := range []string{"forgot-password", "reset-password"} {
		t.Run(path, func(t *testing.T) {
			resp, err := client.Post(ts.URL+"/auth/"+path, "application/json", strings.NewReader("{}"))
			if err != nil {
				t.Fatal(err)
			}
			defer resp.Body.Close()
			if resp.StatusCode != http.StatusForbidden {
				t.Fatalf("status = %d, want 403", resp.StatusCode)
			}
		})
	}
}

func TestChangePasswordWellKnownURLRedirectsToOriginAccountSettings(t *testing.T) {
	gin.SetMode(gin.TestMode)
	server := &HTTPServer{router: gin.New()}
	server.setupPasswordManagementRoutes()
	if err := server.setupFrontendRoutes(); err != nil {
		t.Fatal(err)
	}

	for _, method := range []string{http.MethodGet, http.MethodHead} {
		t.Run(method, func(t *testing.T) {
			request := httptest.NewRequest(method, "https://chat.example"+changePasswordWellKnownPath, nil)
			response := httptest.NewRecorder()
			server.router.ServeHTTP(response, request)

			if response.Code != http.StatusFound {
				t.Fatalf("status = %d, want %d", response.Code, http.StatusFound)
			}
			if got := response.Header().Get("Location"); got != changePasswordSettingsPath {
				t.Fatalf("Location = %q, want %q", got, changePasswordSettingsPath)
			}
			if got := response.Header().Get("Cache-Control"); got != "no-store" {
				t.Fatalf("Cache-Control = %q, want no-store", got)
			}
		})
	}
}

// An invalid reset token must not cause bcrypt work (#2984). A valid token
// still resets the password with one hash.
func TestResetPasswordChecksTokenBeforeHashing(t *testing.T) {
	ts, client, chattoCore := setupTestHTTPServer(t)
	ctx := testContext(t)
	user, err := chattoCore.CreateUser(ctx, "system", "resetter", "Resetter", "oldpassword123")
	if err != nil {
		t.Fatalf("CreateUser: %v", err)
	}
	if err := chattoCore.AddVerifiedEmailDirect(ctx, user.Id, "resetter@example.test"); err != nil {
		t.Fatalf("AddVerifiedEmailDirect: %v", err)
	}
	token, err := chattoCore.CreatePasswordResetToken(ctx, "resetter@example.test")
	if err != nil || token == "" {
		t.Fatalf("CreatePasswordResetToken = %q, %v", token, err)
	}

	hashes := 0
	original := hashResetPassword
	hashResetPassword = func(password []byte) ([]byte, error) {
		hashes++
		return original(password)
	}
	t.Cleanup(func() { hashResetPassword = original })

	reset := func(token string) int {
		body := `{"token":"` + token + `","password":"newpassword456"}`
		resp, err := client.Post(ts.URL+"/auth/reset-password", "application/json", strings.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		return resp.StatusCode
	}

	if status := reset("PRnot-a-real-token"); status != http.StatusBadRequest {
		t.Fatalf("invalid token status = %d, want 400", status)
	}
	if hashes != 0 {
		t.Fatalf("invalid token caused %d hashes, want 0", hashes)
	}
	if status := reset(token); status != http.StatusOK {
		t.Fatalf("valid token status = %d, want 200", status)
	}
	if hashes != 1 {
		t.Fatalf("valid token caused %d hashes, want 1", hashes)
	}
	// The token is single-use: a second reset fails without hashing.
	if status := reset(token); status != http.StatusBadRequest {
		t.Fatalf("reused token status = %d, want 400", status)
	}
	if hashes != 1 {
		t.Fatalf("reused token caused another hash")
	}
}

// A token that disappears between the early check and the claim, for
// example because a failed delivery cancels it, gives 400 and no reset.
func TestResetPasswordRejectsTokenCancelledAfterCheck(t *testing.T) {
	ts, client, chattoCore := setupTestHTTPServer(t)
	ctx := testContext(t)
	user, err := chattoCore.CreateUser(ctx, "system", "cancelled", "Cancelled", "oldpassword123")
	if err != nil {
		t.Fatalf("CreateUser: %v", err)
	}
	if err := chattoCore.AddVerifiedEmailDirect(ctx, user.Id, "cancelled@example.test"); err != nil {
		t.Fatalf("AddVerifiedEmailDirect: %v", err)
	}
	token, err := chattoCore.CreatePasswordResetToken(ctx, "cancelled@example.test")
	if err != nil || token == "" {
		t.Fatalf("CreatePasswordResetToken = %q, %v", token, err)
	}

	// The hash runs after the early check and before the claim, so cancelling
	// the token here puts the cancellation between the two.
	original := hashResetPassword
	hashResetPassword = func(password []byte) ([]byte, error) {
		if err := chattoCore.CancelPasswordResetToken(ctx, token); err != nil {
			t.Errorf("CancelPasswordResetToken: %v", err)
		}
		return original(password)
	}
	t.Cleanup(func() { hashResetPassword = original })

	body := `{"token":"` + token + `","password":"newpassword456"}`
	resp, err := client.Post(ts.URL+"/auth/reset-password", "application/json", strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400", resp.StatusCode)
	}
	if _, err := chattoCore.VerifyPassword(ctx, "cancelled", "oldpassword123"); err != nil {
		t.Fatalf("old password no longer works: %v", err)
	}
}
