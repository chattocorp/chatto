package app

import (
	"bytes"
	"errors"
	"net/http"
	"net/url"
	"slices"
	"testing"

	"github.com/chattocorp/chatto/authling/internal/accounts"
	"github.com/chattocorp/chatto/authling/internal/config"
	corev1 "github.com/chattocorp/chatto/authling/internal/pb/authling/core/v1"
	"github.com/chattocorp/chatto/authling/internal/web"
)

func TestSignInAndSignOutAreRecordedAndReplayed(t *testing.T) {
	cfg := embeddedTestConfig(t)
	cfg.HTTP = config.HTTPConfig{BindAddress: "127.0.0.1:8080", PublicURL: "http://localhost:8080"}
	first, cancelFirst, firstErrors := startTestRuntime(t, cfg)
	const email, password = "activity@example.invalid", "a deliberately uncommon activity password"
	account, err := first.Accounts.CreateLocal(testContext(t), email, password)
	if err != nil {
		t.Fatal(err)
	}
	handler := web.Handler(web.Dependencies{
		Accounts: first.Accounts, Authentication: first.Authentication,
		Sessions: first.Sessions, PublicURL: cfg.HTTP.PublicURLOrDefault(),
	})
	login := requestHandler(t, handler, http.MethodPost, "/login", url.Values{"email": {email}, "password": {password}}.Encode(), nil)
	if login.Code != http.StatusSeeOther || len(login.Result().Cookies()) != 1 {
		t.Fatalf("login status/body = %d %s", login.Code, login.Body.String())
	}
	cookie := login.Result().Cookies()[0]

	// The sign-in fact holds only the account and the method: no email,
	// password, or session bearer.
	event, data := lastAccountEvent(t, first, account.ID)
	if event.GetSignedIn().GetMethod() != corev1.SignInMethod_SIGN_IN_METHOD_PASSWORD {
		t.Fatalf("last account event = %v, want a password sign-in", event)
	}
	for _, secret := range []string{email, password, cookie.Value} {
		if bytes.Contains(data, []byte(secret)) {
			t.Fatal("sign-in event contains sensitive material")
		}
	}

	if logout := requestHandler(t, handler, http.MethodPost, "/logout", "x=1", cookie); logout.Code != http.StatusSeeOther {
		t.Fatalf("logout status = %d", logout.Code)
	}
	if event, _ := lastAccountEvent(t, first, account.ID); event.GetSignedOut() == nil {
		t.Fatalf("last account event = %v, want a sign-out", event)
	}
	stopTestRuntime(t, first, cancelFirst, firstErrors)

	// The facts replay after a restart and appear in the timeline.
	restarted, cancelRestarted, restartedErrors := startTestRuntime(t, cfg)
	defer stopTestRuntime(t, restarted, cancelRestarted, restartedErrors)
	entries, _, err := restarted.Accounts.Timeline(testContext(t), account.ID, 100, nil)
	if err != nil {
		t.Fatal(err)
	}
	kinds := make([]accounts.TimelineKind, len(entries))
	for i, entry := range entries {
		kinds[i] = entry.Kind
	}
	if want := []accounts.TimelineKind{accounts.TimelineSignedOut, accounts.TimelineSignedIn, accounts.TimelineAccountCreated}; !slices.Equal(kinds, want) {
		t.Fatalf("timeline = %v, want %v", kinds, want)
	}

	// Deletion still works after recorded sign-ins, and a deleted account
	// cannot record new ones.
	current, ok := restarted.Accounts.Get(account.ID)
	if !ok {
		t.Fatal("account missing after restart")
	}
	if err := restarted.Accounts.RequestErasure(testContext(t), account.ID, current.AuthenticationVersion, nil); err != nil {
		t.Fatal(err)
	}
	if err := restarted.Accounts.RecordSignIn(testContext(t), account.ID, corev1.SignInMethod_SIGN_IN_METHOD_PASSWORD); !errors.Is(err, accounts.ErrInvalidCredentials) {
		t.Fatalf("sign-in for a deleted account error = %v, want ErrInvalidCredentials", err)
	}
	if err := restarted.Accounts.RecordSignOut(testContext(t), "acc_unknown"); !errors.Is(err, accounts.ErrInvalidCredentials) {
		t.Fatalf("sign-out for an unknown account error = %v, want ErrInvalidCredentials", err)
	}
}
