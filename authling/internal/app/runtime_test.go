package app

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/chattocorp/chatto/authling/internal/accounts"
	"github.com/chattocorp/chatto/authling/internal/authorizations"
	"github.com/chattocorp/chatto/authling/internal/config"
	"github.com/chattocorp/chatto/authling/internal/email"
	"github.com/chattocorp/chatto/authling/internal/emailchange"
	"github.com/chattocorp/chatto/authling/internal/evtstream"
	"github.com/chattocorp/chatto/authling/internal/issuer"
	"github.com/chattocorp/chatto/authling/internal/keyvault"
	"github.com/chattocorp/chatto/authling/internal/passwordreset"
	corev1 "github.com/chattocorp/chatto/authling/internal/pb/authling/core/v1"
	"github.com/chattocorp/chatto/authling/internal/registration"
	"github.com/chattocorp/chatto/authling/internal/sessions"
	"github.com/chattocorp/chatto/authling/internal/storage"
	"github.com/chattocorp/chatto/authling/internal/web"
	jose "github.com/go-jose/go-jose/v4"
	"github.com/go-jose/go-jose/v4/jwt"
	"github.com/nats-io/nats.go"
	"github.com/nats-io/nats.go/jetstream"
)

func TestRuntimeCreatesAccountWithReadYourWrites(t *testing.T) {
	cfg := embeddedTestConfig(t)
	runtime, cancel, runErrors := startTestRuntime(t, cfg)

	account, err := runtime.Accounts.Create(testContext(t))
	if err != nil {
		t.Fatalf("create account: %v", err)
	}
	if account.ID == "" {
		t.Fatal("created account ID is empty")
	}
	if account.CreatedAt.IsZero() {
		t.Fatal("created account timestamp is zero")
	}
	if got, ok := runtime.Accounts.Get(account.ID); !ok || got != account {
		t.Fatalf("projected account = %+v, %v; want %+v, true", got, ok, account)
	}

	stopTestRuntime(t, runtime, cancel, runErrors)
}

func TestRuntimeAppliesConfiguredPasswordMinimumLength(t *testing.T) {
	cfg := embeddedTestConfig(t)
	cfg.Authentication.PasswordMinimumLength = 12
	runtime, cancel, runErrors := startTestRuntime(t, cfg)

	if _, err := runtime.Accounts.CreateLocal(testContext(t), "person@example.com", "12345678901"); !errors.Is(err, accounts.ErrInvalidPassword) || err.Error() != "password must contain at least 12 characters and at most 1024 bytes" {
		t.Fatalf("eleven-character password error = %v, want configured policy error", err)
	}
	if _, err := runtime.Accounts.CreateLocal(testContext(t), "person@example.com", "123456789012"); err != nil {
		t.Fatalf("create account with twelve-character password: %v", err)
	}

	stopTestRuntime(t, runtime, cancel, runErrors)
}

func TestRuntimeRejectsCommonPasswords(t *testing.T) {
	runtime, cancel, runErrors := startTestRuntime(t, embeddedTestConfig(t))

	for _, password := range []string{"password123", "Password123", "1234567890"} {
		if _, err := runtime.Accounts.CreateLocal(testContext(t), "person@example.com", password); !errors.Is(err, accounts.ErrInvalidPassword) || err.Error() != "password is too common; choose a less predictable password" {
			t.Fatalf("CreateLocal password %q error = %v, want common-password policy error", password, err)
		}
	}
	if _, err := runtime.Accounts.CreateLocal(testContext(t), "person@example.com", "password123 is only part of this passphrase"); err != nil {
		t.Fatalf("create account with non-blocklisted passphrase: %v", err)
	}

	stopTestRuntime(t, runtime, cancel, runErrors)
}

func TestRuntimeReplaysAccountsAfterFullRestart(t *testing.T) {
	cfg := embeddedTestConfig(t)
	first, cancelFirst, firstErrors := startTestRuntime(t, cfg)
	account, err := first.Accounts.Create(testContext(t))
	if err != nil {
		t.Fatalf("create account before restart: %v", err)
	}
	stopTestRuntime(t, first, cancelFirst, firstErrors)

	restarted, cancelRestarted, restartedErrors := startTestRuntime(t, cfg)
	if got := restarted.Accounts.Count(); got != 1 {
		t.Fatalf("replayed account count = %d, want 1", got)
	}
	if got, ok := restarted.Accounts.Get(account.ID); !ok || got != account {
		t.Fatalf("replayed account = %+v, %v; want %+v, true", got, ok, account)
	}
	stopTestRuntime(t, restarted, cancelRestarted, restartedErrors)
}

func TestOIDCIssuerCannotDriftAfterInitialization(t *testing.T) {
	cfg := embeddedTestConfig(t)
	cfg.HTTP = config.HTTPConfig{BindAddress: "127.0.0.1:8080", PublicURL: "http://localhost:8080"}
	first, cancelFirst, firstErrors := startTestRuntime(t, cfg)
	firstKey, err := first.issuer.SigningKey(testContext(t))
	if err != nil {
		t.Fatalf("first runtime signing key: %v", err)
	}
	stopTestRuntime(t, first, cancelFirst, firstErrors)

	restarted, err := New(testContext(t), cfg, slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err != nil {
		t.Fatal(err)
	}
	runContext, cancel := context.WithCancel(context.Background())
	runErrors := make(chan error, 1)
	go func() { runErrors <- restarted.Run(runContext) }()
	if err := restarted.WaitReady(testContext(t)); err != nil {
		t.Fatalf("restart with stable issuer: %v", err)
	}
	restartedKey, err := restarted.issuer.SigningKey(testContext(t))
	if err != nil || restartedKey.ID != firstKey.ID {
		t.Fatalf("restarted signing key = %q, want %q", restartedKey.ID, firstKey.ID)
	}
	cancel()
	<-runErrors
	if err := restarted.Close(); err != nil {
		t.Fatal(err)
	}

	drifted := cfg
	drifted.HTTP.PublicURL = "http://localhost:8081"
	invalid, err := New(testContext(t), drifted, slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err != nil {
		t.Fatal(err)
	}
	invalidContext, invalidCancel := context.WithCancel(context.Background())
	invalidErrors := make(chan error, 1)
	go func() { invalidErrors <- invalid.Run(invalidContext) }()
	err = invalid.WaitReady(testContext(t))
	if err == nil || !strings.Contains(err.Error(), "does not match immutable OIDC issuer") {
		t.Fatalf("issuer drift error = %v", err)
	}
	invalidCancel()
	<-invalidErrors
	if err := invalid.Close(); err != nil {
		t.Fatal(err)
	}
}

func TestOIDCSigningKeysRotateAcrossRestartWithoutInvalidatingAccessTokens(t *testing.T) {
	cfg := embeddedTestConfig(t)
	cfg.HTTP = config.HTTPConfig{BindAddress: "127.0.0.1:8080", PublicURL: "http://localhost:8080"}
	cfg.OIDC.SigningKeyRotationIntervalDays = 1
	cfg.OIDC.Clients = []config.OIDCClientConfig{{ID: "test-client", Name: "Test Client", RedirectURIs: []string{"http://localhost:9999/callback"}}}

	var clockMu sync.Mutex
	now := time.Date(2026, 8, 21, 12, 0, 0, 0, time.UTC)
	clock := func() time.Time {
		clockMu.Lock()
		defer clockMu.Unlock()
		return now
	}
	advance := func(duration time.Duration) {
		clockMu.Lock()
		now = now.Add(duration)
		clockMu.Unlock()
	}
	issuerOptions := []issuer.Option{
		issuer.WithClock(clock),
		issuer.WithLifecycleTiming(10*time.Minute, issuer.SigningKeyRetirementOverlap, 24*time.Hour),
	}

	runtime, cancel, runErrors := startTestRuntimeWithIssuerOptions(t, cfg, issuerOptions...)
	if _, err := runtime.Accounts.CreateLocal(testContext(t), "oidc@example.com", "a deliberately uncommon password"); err != nil {
		t.Fatal(err)
	}
	handler := web.Handler(web.Dependencies{Accounts: runtime.Accounts, Authentication: runtime.Authentication, Registration: runtime.Registration, Sessions: runtime.Sessions, Authorizations: runtime.Authorizations, OIDC: runtime.OIDC, PublicURL: cfg.HTTP.PublicURLOrDefault()})
	verifier := strings.Repeat("v", 43)
	firstTokens := issueOIDCTokens(t, handler, completeAuthorization(t, handler, verifier, nil), verifier)
	firstKey, err := runtime.issuer.SigningKey(testContext(t))
	if err != nil {
		t.Fatal(err)
	}
	if got := idTokenKeyID(t, firstTokens.IDToken); got != firstKey.ID {
		t.Fatalf("initial ID-token kid = %q, want %q", got, firstKey.ID)
	}

	advance(24 * time.Hour)
	rotationResults := make(chan error, 2)
	for range 2 {
		go func() { rotationResults <- runtime.issuer.Reconcile(testContext(t)) }()
	}
	for range 2 {
		if err := <-rotationResults; err != nil {
			t.Fatalf("concurrent key preparation: %v", err)
		}
	}
	preparedState, _ := runtime.issuer.State()
	if !preparedState.HasPrepared || preparedState.Active.ID != firstKey.ID {
		t.Fatalf("prepared issuer state = %+v", preparedState)
	}
	if keys, err := runtime.issuer.VerificationKeys(testContext(t)); err != nil || len(keys) != 2 {
		t.Fatalf("prepared verification keys = %+v, %v; want two", keys, err)
	}
	stopTestRuntime(t, runtime, cancel, runErrors)

	runtime, cancel, runErrors = startTestRuntimeWithIssuerOptions(t, cfg, issuerOptions...)
	handler = web.Handler(web.Dependencies{Accounts: runtime.Accounts, Authentication: runtime.Authentication, Registration: runtime.Registration, Sessions: runtime.Sessions, Authorizations: runtime.Authorizations, OIDC: runtime.OIDC, PublicURL: cfg.HTTP.PublicURLOrDefault()})
	replayed, _ := runtime.issuer.State()
	if !replayed.HasPrepared || replayed.Prepared.ID != preparedState.Prepared.ID {
		t.Fatalf("replayed prepared state = %+v, want key %q", replayed, preparedState.Prepared.ID)
	}
	preparedJWKS := requestHandler(t, handler, http.MethodGet, "http://localhost:8080/oauth/jwks", "", nil)
	if preparedJWKS.Code != http.StatusOK || preparedJWKS.Header().Get("Cache-Control") != "public, max-age=300" || !strings.Contains(preparedJWKS.Body.String(), firstKey.ID) || !strings.Contains(preparedJWKS.Body.String(), preparedState.Prepared.ID) {
		t.Fatalf("prepared JWKS status/cache/body = %d %q %s", preparedJWKS.Code, preparedJWKS.Header().Get("Cache-Control"), preparedJWKS.Body.String())
	}

	advance(10 * time.Minute)
	if err := runtime.issuer.Reconcile(testContext(t)); err != nil {
		t.Fatalf("activate rotated key: %v", err)
	}
	activeState, _ := runtime.issuer.State()
	if activeState.Active.ID == firstKey.ID || !activeState.HasRetiring || activeState.Retiring.ID != firstKey.ID {
		t.Fatalf("activated issuer state = %+v", activeState)
	}
	secondTokens := issueOIDCTokens(t, handler, completeAuthorization(t, handler, verifier, nil), verifier)
	if got := idTokenKeyID(t, secondTokens.IDToken); got != activeState.Active.ID {
		t.Fatalf("rotated ID-token kid = %q, want %q", got, activeState.Active.ID)
	}

	userinfoRequest := httptest.NewRequest(http.MethodGet, "http://localhost:8080/oauth/userinfo", nil)
	userinfoRequest.Header.Set("Authorization", "Bearer "+firstTokens.AccessToken)
	userinfo := httptest.NewRecorder()
	handler.ServeHTTP(userinfo, userinfoRequest)
	if userinfo.Code != http.StatusOK {
		t.Fatalf("pre-rotation access token after signing-key activation status/body = %d %s", userinfo.Code, userinfo.Body.String())
	}

	advance(issuer.SigningKeyRetirementOverlap)
	if err := runtime.issuer.Reconcile(testContext(t)); err != nil {
		t.Fatalf("retire preceding key: %v", err)
	}
	retiredState, _ := runtime.issuer.State()
	if retiredState.HasRetiring || retiredState.Active.ID != activeState.Active.ID {
		t.Fatalf("retired issuer state = %+v", retiredState)
	}
	if keys, err := runtime.issuer.VerificationKeys(testContext(t)); err != nil || len(keys) != 1 || keys[0].ID != activeState.Active.ID {
		t.Fatalf("retired verification keys = %+v, %v", keys, err)
	}
	retiredJWKS := requestHandler(t, handler, http.MethodGet, "http://localhost:8080/oauth/jwks", "", nil)
	if retiredJWKS.Code != http.StatusOK || strings.Contains(retiredJWKS.Body.String(), firstKey.ID) || !strings.Contains(retiredJWKS.Body.String(), activeState.Active.ID) {
		t.Fatalf("retired JWKS status/body = %d %s", retiredJWKS.Code, retiredJWKS.Body.String())
	}
	stopTestRuntime(t, runtime, cancel, runErrors)
}

func TestOIDCSigningKeyWorkerAutomaticallyStartsDueRotation(t *testing.T) {
	cfg := embeddedTestConfig(t)
	cfg.OIDC.SigningKeyRotationIntervalDays = 1
	var clockMu sync.Mutex
	now := time.Date(2026, 8, 21, 12, 0, 0, 0, time.UTC)
	clock := func() time.Time {
		clockMu.Lock()
		defer clockMu.Unlock()
		return now
	}
	runtime, cancel, runErrors := startTestRuntimeWithIssuerOptions(t, cfg,
		issuer.WithClock(clock),
		issuer.WithLifecycleTiming(time.Hour, time.Hour, 5*time.Millisecond),
	)
	defer stopTestRuntime(t, runtime, cancel, runErrors)
	clockMu.Lock()
	now = now.Add(24 * time.Hour)
	clockMu.Unlock()

	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		state, _ := runtime.issuer.State()
		if state.HasPrepared {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	state, _ := runtime.issuer.State()
	t.Fatalf("automatic rotation did not prepare a successor: %+v", state)
}

func TestOIDCSigningKeySubstitutionFailsClosed(t *testing.T) {
	cfg := embeddedTestConfig(t)
	cfg.OIDC.SigningKeyRotationIntervalDays = 1
	var clockMu sync.Mutex
	now := time.Date(2026, 8, 21, 12, 0, 0, 0, time.UTC)
	clock := func() time.Time {
		clockMu.Lock()
		defer clockMu.Unlock()
		return now
	}
	runtime, cancel, runErrors := startTestRuntimeWithIssuerOptions(t, cfg,
		issuer.WithClock(clock), issuer.WithLifecycleTiming(time.Hour, time.Hour, 24*time.Hour),
	)
	defer stopTestRuntime(t, runtime, cancel, runErrors)
	clockMu.Lock()
	now = now.Add(24 * time.Hour)
	clockMu.Unlock()
	if err := runtime.issuer.Reconcile(testContext(t)); err != nil {
		t.Fatal(err)
	}
	state, _ := runtime.issuer.State()
	if !state.HasPrepared {
		t.Fatalf("issuer state has no prepared key: %+v", state)
	}
	js, err := jetstream.New(runtime.connection.NATS)
	if err != nil {
		t.Fatal(err)
	}
	keys, err := js.KeyValue(testContext(t), storage.KeyStoreBucket)
	if err != nil {
		t.Fatal(err)
	}
	activeRecord, err := keys.Get(testContext(t), state.Active.Ref)
	if err != nil {
		t.Fatal(err)
	}
	preparedRecord, err := keys.Get(testContext(t), state.Prepared.Ref)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := keys.Update(testContext(t), state.Active.Ref, preparedRecord.Value(), activeRecord.Revision()); err != nil {
		t.Fatal(err)
	}
	if _, err := runtime.issuer.SigningKey(testContext(t)); err == nil || !strings.Contains(err.Error(), "does not match durable issuer identity") {
		t.Fatalf("substituted signing-key error = %v", err)
	}
	if _, err := runtime.issuer.VerificationKeys(testContext(t)); err == nil || !strings.Contains(err.Error(), "does not match durable issuer identity") {
		t.Fatalf("substituted verification-key error = %v", err)
	}
}

func TestOIDCAuthorizationCodeFlowAndSingleUseCode(t *testing.T) {
	cfg := embeddedTestConfig(t)
	cfg.HTTP = config.HTTPConfig{BindAddress: "127.0.0.1:8080", PublicURL: "http://localhost:8080"}
	cfg.OIDC.Clients = []config.OIDCClientConfig{{ID: "test-client", Name: "Test Client", RedirectURIs: []string{"http://localhost:9999/callback"}}}
	runtime, cancel, runErrors := startTestRuntime(t, cfg)
	defer stopTestRuntime(t, runtime, cancel, runErrors)
	account, err := runtime.Accounts.CreateLocal(testContext(t), "oidc@example.com", "a deliberately uncommon password")
	if err != nil {
		t.Fatal(err)
	}
	handler := web.Handler(web.Dependencies{Accounts: runtime.Accounts, Authentication: runtime.Authentication, Registration: runtime.Registration, Sessions: runtime.Sessions, Authorizations: runtime.Authorizations, OIDC: runtime.OIDC, PublicURL: cfg.HTTP.PublicURLOrDefault()})

	discovery := requestHandler(t, handler, http.MethodGet, "http://localhost:8080/.well-known/openid-configuration", "", nil)
	if discovery.Code != http.StatusOK || !strings.Contains(discovery.Body.String(), `"issuer":"http://localhost:8080"`) {
		t.Fatalf("discovery status/body = %d %s", discovery.Code, discovery.Body.String())
	}

	verifier := strings.Repeat("v", 43)
	code := completeAuthorization(t, handler, verifier, nil)
	wrongVerifier := strings.Repeat("w", 43)
	wrong := redeemCode(t, handler, code, wrongVerifier)
	if wrong.Code != http.StatusBadRequest {
		t.Fatalf("wrong verifier status/body = %d %s", wrong.Code, wrong.Body.String())
	}
	tokenResponse := redeemCode(t, handler, code, verifier)
	if tokenResponse.Code != http.StatusOK {
		t.Fatalf("token status/body = %d %s", tokenResponse.Code, tokenResponse.Body.String())
	}
	var tokens struct {
		AccessToken string `json:"access_token"`
		IDToken     string `json:"id_token"`
		TokenType   string `json:"token_type"`
		ExpiresIn   int    `json:"expires_in"`
	}
	if err := json.Unmarshal(tokenResponse.Body.Bytes(), &tokens); err != nil {
		t.Fatal(err)
	}
	if tokens.AccessToken == "" || tokens.IDToken == "" || tokens.TokenType != "Bearer" {
		t.Fatalf("token response = %+v", tokens)
	}
	claims := verifyIDToken(t, runtime, tokens.IDToken)
	if claims["iss"] != "http://localhost:8080" || claims["sub"] != account.ID || claims["azp"] != "test-client" {
		t.Fatalf("ID token claims = %+v", claims)
	}

	userinfoRequest := httptest.NewRequest(http.MethodGet, "http://localhost:8080/oauth/userinfo", nil)
	userinfoRequest.Header.Set("Authorization", "Bearer "+tokens.AccessToken)
	userinfo := httptest.NewRecorder()
	handler.ServeHTTP(userinfo, userinfoRequest)
	if userinfo.Code != http.StatusOK || !strings.Contains(userinfo.Body.String(), `"sub":"`+account.ID+`"`) {
		t.Fatalf("userinfo status/body = %d %s", userinfo.Code, userinfo.Body.String())
	}

	reused := redeemCode(t, handler, code, verifier)
	if reused.Code == http.StatusOK {
		t.Fatalf("authorization code was reusable: %s", reused.Body.String())
	}

	raceCode := completeAuthorization(t, handler, verifier, nil)
	start := make(chan struct{})
	responses := make(chan int, 2)
	for range 2 {
		go func() { <-start; responses <- redeemCode(t, handler, raceCode, verifier).Code }()
	}
	close(start)
	successes, rejected := 0, 0
	for range 2 {
		switch <-responses {
		case http.StatusOK:
			successes++
		case http.StatusBadRequest:
			rejected++
		}
	}
	if successes != 1 || rejected != 1 {
		t.Fatalf("concurrent code redemption successes/rejections = %d/%d, want 1/1", successes, rejected)
	}
}

func TestPasswordManagerDiscoveryResumesPasswordChangeAfterLogin(t *testing.T) {
	cfg := embeddedTestConfig(t)
	cfg.HTTP = config.HTTPConfig{BindAddress: "127.0.0.1:8080", PublicURL: "http://localhost:8080"}
	runtime, cancel, runErrors := startTestRuntime(t, cfg)
	defer stopTestRuntime(t, runtime, cancel, runErrors)
	if _, err := runtime.Accounts.CreateLocal(testContext(t), "password-manager@example.com", "a deliberately uncommon password"); err != nil {
		t.Fatal(err)
	}
	handler := web.Handler(web.Dependencies{
		Accounts: runtime.Accounts, Authentication: runtime.Authentication, Sessions: runtime.Sessions,
		PublicURL: cfg.HTTP.PublicURLOrDefault(),
	})

	discovery := requestHandler(t, handler, http.MethodGet, "/.well-known/change-password", "", nil)
	if discovery.Code != http.StatusSeeOther || discovery.Header().Get("Location") != "/account/password" {
		t.Fatalf("discovery status/location = %d %q", discovery.Code, discovery.Header().Get("Location"))
	}

	protectedPage := requestHandler(t, handler, http.MethodGet, discovery.Header().Get("Location"), "", nil)
	loginTarget := protectedPage.Header().Get("Location")
	if protectedPage.Code != http.StatusSeeOther || loginTarget != "/login?return_to=%2Faccount%2Fpassword" {
		t.Fatalf("protected page status/location = %d %q", protectedPage.Code, loginTarget)
	}

	loginPage := requestHandler(t, handler, http.MethodGet, loginTarget, "", nil)
	if loginPage.Code != http.StatusOK || !strings.Contains(loginPage.Body.String(), `name="return_to" value="/account/password"`) {
		t.Fatalf("login page status/body = %d %s", loginPage.Code, loginPage.Body.String())
	}

	login := requestHandler(t, handler, http.MethodPost, "/login", url.Values{
		"email": {"password-manager@example.com"}, "password": {"a deliberately uncommon password"},
		"return_to": {"/account/password"},
	}.Encode(), nil)
	if login.Code != http.StatusSeeOther || login.Header().Get("Location") != "/account/password" || len(login.Result().Cookies()) != 1 {
		t.Fatalf("login status/location/cookies = %d %q %d", login.Code, login.Header().Get("Location"), len(login.Result().Cookies()))
	}

	passwordPage := requestHandler(t, handler, http.MethodGet, login.Header().Get("Location"), "", login.Result().Cookies()[0])
	if passwordPage.Code != http.StatusOK || !strings.Contains(passwordPage.Body.String(), "Change your password") {
		t.Fatalf("password page status/body = %d %s", passwordPage.Code, passwordPage.Body.String())
	}

	externalReturn := requestHandler(t, handler, http.MethodPost, "/login", url.Values{
		"email": {"password-manager@example.com"}, "password": {"a deliberately uncommon password"},
		"return_to": {"https://attacker.example"},
	}.Encode(), nil)
	if externalReturn.Code != http.StatusSeeOther || externalReturn.Header().Get("Location") != "/account" {
		t.Fatalf("external return status/location = %d %q", externalReturn.Code, externalReturn.Header().Get("Location"))
	}
}

func TestOIDCAuthorizationGrantsReuseConsentAndRevokeFutureAccess(t *testing.T) {
	cfg := embeddedTestConfig(t)
	cfg.HTTP = config.HTTPConfig{BindAddress: "127.0.0.1:8080", PublicURL: "http://localhost:8080"}
	cfg.OIDC.Clients = []config.OIDCClientConfig{{ID: "test-client", Name: "Test Client", RedirectURIs: []string{"http://localhost:9999/callback"}}}
	runtime, cancel, runErrors := startTestRuntime(t, cfg)
	defer stopTestRuntime(t, runtime, cancel, runErrors)
	account, err := runtime.Accounts.CreateLocal(testContext(t), "oidc@example.com", "a deliberately uncommon password")
	if err != nil {
		t.Fatal(err)
	}
	handler := web.Handler(web.Dependencies{
		Accounts: runtime.Accounts, Authentication: runtime.Authentication, Sessions: runtime.Sessions,
		Authorizations: runtime.Authorizations, OIDC: runtime.OIDC, PublicURL: cfg.HTTP.PublicURLOrDefault(),
	})
	login := requestHandler(t, handler, http.MethodPost, "/login", url.Values{
		"email": {"oidc@example.com"}, "password": {"a deliberately uncommon password"},
	}.Encode(), nil)
	if login.Code != http.StatusSeeOther || len(login.Result().Cookies()) != 1 {
		t.Fatalf("login status/cookies/body = %d %d %s", login.Code, len(login.Result().Cookies()), login.Body.String())
	}
	cookie := login.Result().Cookies()[0]

	start := func(prompt string) string {
		t.Helper()
		query := url.Values{
			"client_id": {"test-client"}, "redirect_uri": {"http://localhost:9999/callback"},
			"response_type": {"code"}, "scope": {"openid"}, "state": {"state-value"},
			"nonce": {"nonce-value"}, "code_challenge": {"7w_YNF9DSfIdPf_pRjSq646_kPr-2-o9NAl16JGghdM"},
			"code_challenge_method": {"S256"},
		}
		if prompt != "" {
			query.Set("prompt", prompt)
		}
		response := requestHandler(t, handler, http.MethodGet, "/oauth/authorize?"+query.Encode(), "", cookie)
		location := response.Header().Get("Location")
		if response.Code < 300 || response.Code >= 400 || !strings.HasPrefix(location, "/oidc/consent?id=") {
			t.Fatalf("authorization start status/location/body = %d %q %s", response.Code, location, response.Body.String())
		}
		return location
	}
	finishCallback := func(target string) string {
		t.Helper()
		callback := requestHandler(t, handler, http.MethodGet, target, "", cookie)
		redirect, err := url.Parse(callback.Header().Get("Location"))
		if err != nil || redirect.Query().Get("code") == "" {
			t.Fatalf("authorization callback status/location/body = %d %q %s", callback.Code, callback.Header().Get("Location"), callback.Body.String())
		}
		return redirect.Query().Get("code")
	}

	firstLocation := start("")
	firstPage := requestHandler(t, handler, http.MethodGet, firstLocation, "", cookie)
	if firstPage.Code != http.StatusOK || !strings.Contains(firstPage.Body.String(), "Authorize Test Client?") {
		t.Fatalf("first consent status/body = %d %s", firstPage.Code, firstPage.Body.String())
	}
	firstURL, _ := url.Parse(firstLocation)
	for _, disclosure := range []string{account.ID, "You can revoke this access"} {
		if !strings.Contains(firstPage.Body.String(), disclosure) {
			t.Fatalf("consent omits %q", disclosure)
		}
	}
	for _, version := range []string{"", "0", "1", "2", "3", "5"} {
		stale := requestHandler(t, handler, http.MethodPost, "/oidc/consent", url.Values{
			"id": {firstURL.Query().Get("id")}, "decision": {"allow"}, "consent_version": {version},
		}.Encode(), cookie)
		if stale.Code != http.StatusBadRequest {
			t.Fatalf("stale disclosure status = %d", stale.Code)
		}
	}
	if grants, err := runtime.Authorizations.List(testContext(t), account.ID); err != nil || len(grants) != 0 {
		t.Fatalf("stale consent created grants: %d, %v", len(grants), err)
	}
	allow := requestHandler(t, handler, http.MethodPost, "/oidc/consent", url.Values{
		"id": {firstURL.Query().Get("id")}, "decision": {"allow"}, "consent_version": {"4"},
	}.Encode(), cookie)
	if allow.Code != http.StatusSeeOther {
		t.Fatalf("allow status/body = %d %s", allow.Code, allow.Body.String())
	}
	code := finishCallback(allow.Header().Get("Location"))
	tokenResponse := redeemCode(t, handler, code, strings.Repeat("v", 43))
	if tokenResponse.Code != http.StatusOK {
		t.Fatalf("token status/body = %d %s", tokenResponse.Code, tokenResponse.Body.String())
	}
	var tokens struct {
		AccessToken string `json:"access_token"`
	}
	if err := json.Unmarshal(tokenResponse.Body.Bytes(), &tokens); err != nil || tokens.AccessToken == "" {
		t.Fatalf("decode token response: %v, %+v", err, tokens)
	}

	grants, err := runtime.Authorizations.List(testContext(t), account.ID)
	if err != nil || len(grants) != 1 || grants[0].ClientName != "Test Client" {
		t.Fatalf("active grants = %+v, %v", grants, err)
	}
	accountPage := requestHandler(t, handler, http.MethodGet, "/account/apps", "", cookie)
	if accountPage.Code != http.StatusOK || !strings.Contains(accountPage.Body.String(), "Connected apps") || !strings.Contains(accountPage.Body.String(), "Test Client") {
		t.Fatalf("account authorized apps status/body = %d %s", accountPage.Code, accountPage.Body.String())
	}

	repeat := requestHandler(t, handler, http.MethodGet, start(""), "", cookie)
	if repeat.Code != http.StatusSeeOther || !strings.HasPrefix(repeat.Header().Get("Location"), "/oauth/authorize/callback?") {
		t.Fatalf("repeat consent status/location/body = %d %q %s", repeat.Code, repeat.Header().Get("Location"), repeat.Body.String())
	}
	_ = finishCallback(repeat.Header().Get("Location"))

	forced := requestHandler(t, handler, http.MethodGet, start("consent"), "", cookie)
	if forced.Code != http.StatusOK || !strings.Contains(forced.Body.String(), "Authorize Test Client?") {
		t.Fatalf("forced consent status/body = %d %s", forced.Code, forced.Body.String())
	}

	forgedRequest := httptest.NewRequest(http.MethodPost, "http://localhost:8080/account/authorizations/revoke", strings.NewReader(url.Values{"grant_id": {grants[0].ID}}.Encode()))
	forgedRequest.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	forgedRequest.Header.Set("Origin", "https://evil.example")
	forgedRequest.AddCookie(cookie)
	forged := httptest.NewRecorder()
	handler.ServeHTTP(forged, forgedRequest)
	if forged.Code != http.StatusForbidden {
		t.Fatalf("cross-origin grant revoke status = %d, want forbidden", forged.Code)
	}
	other, err := runtime.Accounts.Create(testContext(t))
	if err != nil {
		t.Fatal(err)
	}
	if err := runtime.Authorizations.Revoke(testContext(t), other.ID, grants[0].ID); !errors.Is(err, authorizations.ErrNotFound) {
		t.Fatalf("cross-account grant revoke error = %v, want not found", err)
	}

	revoke := requestHandler(t, handler, http.MethodPost, "/account/authorizations/revoke", url.Values{"grant_id": {grants[0].ID}}.Encode(), cookie)
	if revoke.Code != http.StatusSeeOther || revoke.Header().Get("Location") != "/account/apps?app_revoked=1" {
		t.Fatalf("grant revoke status/location/body = %d %q %s", revoke.Code, revoke.Header().Get("Location"), revoke.Body.String())
	}
	if remaining, err := runtime.Authorizations.List(testContext(t), account.ID); err != nil || len(remaining) != 0 {
		t.Fatalf("grants after revoke = %+v, %v", remaining, err)
	}

	userinfoRequest := httptest.NewRequest(http.MethodGet, "http://localhost:8080/oauth/userinfo", nil)
	userinfoRequest.Header.Set("Authorization", "Bearer "+tokens.AccessToken)
	userinfo := httptest.NewRecorder()
	handler.ServeHTTP(userinfo, userinfoRequest)
	if userinfo.Code != http.StatusOK || !strings.Contains(userinfo.Body.String(), `"sub":"`+account.ID+`"`) {
		t.Fatalf("userinfo after grant revoke status/body = %d %s", userinfo.Code, userinfo.Body.String())
	}
	afterRevokeLocation := start("")
	afterRevoke := requestHandler(t, handler, http.MethodGet, afterRevokeLocation, "", cookie)
	if afterRevoke.Code != http.StatusOK || !strings.Contains(afterRevoke.Body.String(), "Authorize Test Client?") {
		t.Fatalf("consent after revoke status/body = %d %s", afterRevoke.Code, afterRevoke.Body.String())
	}
	afterRevokeURL, _ := url.Parse(afterRevokeLocation)
	reauthorize := requestHandler(t, handler, http.MethodPost, "/oidc/consent", url.Values{
		"id": {afterRevokeURL.Query().Get("id")}, "decision": {"allow"}, "consent_version": {"4"},
	}.Encode(), cookie)
	if reauthorize.Code != http.StatusSeeOther {
		t.Fatalf("reauthorization status/body = %d %s", reauthorize.Code, reauthorize.Body.String())
	}
	reauthorizedGrants, err := runtime.Authorizations.List(testContext(t), account.ID)
	if err != nil || len(reauthorizedGrants) != 1 || reauthorizedGrants[0].ID == grants[0].ID {
		t.Fatalf("reauthorized grants = %+v, %v; want a fresh generation", reauthorizedGrants, err)
	}
}

func TestOIDCAuthorizationGrantsReplayAfterRestart(t *testing.T) {
	cfg := embeddedTestConfig(t)
	first, cancelFirst, firstErrors := startTestRuntime(t, cfg)
	account, err := first.Accounts.CreateLocal(testContext(t), "grant@example.com", "a deliberately uncommon password")
	if err != nil {
		t.Fatal(err)
	}
	grant, err := first.Authorizations.Authorize(testContext(t), account.ID, authorizations.Client{
		ID: "client-one", Name: "Client One", Host: "client.example",
	}, []string{"openid"}, "")
	if err != nil {
		t.Fatal(err)
	}
	event, raw := lastAccountEvent(t, first, account.ID)
	protected := event.GetOidcGrantAuthorized()
	if protected.GetMetadataEnvelopeVersion() != 1 || protected.GetConsentVersion() != authorizations.ConsentVersion || protected.GetClientName() != "" || protected.GetClientHost() != "" {
		t.Fatal("new grant did not use protected metadata and current disclosure")
	}
	for _, secret := range []string{"Client One", "client.example", "client-one"} {
		if bytes.Contains(raw, []byte(secret)) {
			t.Fatal("durable grant leaked client metadata")
		}
	}
	stopTestRuntime(t, first, cancelFirst, firstErrors)

	restarted, cancelRestarted, restartedErrors := startTestRuntime(t, cfg)
	defer stopTestRuntime(t, restarted, cancelRestarted, restartedErrors)
	grants, err := restarted.Authorizations.List(testContext(t), account.ID)
	if err != nil || len(grants) != 1 || grants[0].ID != grant.ID || grants[0].AuthorizationEventID != grant.AuthorizationEventID || grants[0].ClientName != "Client One" || grants[0].ClientHost != "client.example" {
		t.Fatalf("replayed grants = %+v, %v; want %+v", grants, err, grant)
	}
	if _, ok := restarted.Accounts.Get(account.ID); !ok {
		t.Fatal("account projection failed to replay authorization events")
	}
}

func TestConcurrentOIDCAuthorizationsShareOneGrantGeneration(t *testing.T) {
	runtime, cancel, runErrors := startTestRuntime(t, embeddedTestConfig(t))
	defer stopTestRuntime(t, runtime, cancel, runErrors)
	account, err := runtime.Accounts.CreateLocal(testContext(t), "grant@example.com", "a deliberately uncommon password")
	if err != nil {
		t.Fatal(err)
	}
	client := authorizations.Client{ID: "client-one", Name: "Client One", Host: "client.example"}
	start := make(chan struct{})
	results := make(chan authorizations.Grant, 2)
	errors := make(chan error, 2)
	for range 2 {
		go func() {
			<-start
			grant, err := runtime.Authorizations.Authorize(t.Context(), account.ID, client, []string{"openid"}, "")
			results <- grant
			errors <- err
		}()
	}
	close(start)
	first, second := <-results, <-results
	for range 2 {
		if err := <-errors; err != nil {
			t.Fatalf("concurrent authorization: %v", err)
		}
	}
	if first.ID == "" || first.ID != second.ID {
		t.Fatalf("concurrent grants = %+v and %+v", first, second)
	}
	grants, err := runtime.Authorizations.List(testContext(t), account.ID)
	if err != nil || len(grants) != 1 || grants[0].ID != first.ID {
		t.Fatalf("active grants after concurrent authorization = %+v, %v", grants, err)
	}
}

func TestBrowserSessionManagementHTTP(t *testing.T) {
	cfg := embeddedTestConfig(t)
	cfg.HTTP = config.HTTPConfig{BindAddress: "127.0.0.1:8080", PublicURL: "http://localhost:8080"}
	runtime, cancel, runErrors := startTestRuntime(t, cfg)
	defer stopTestRuntime(t, runtime, cancel, runErrors)
	const password = "a deliberately uncommon browser session password"
	account, err := runtime.Accounts.CreateLocal(testContext(t), "sessions@example.com", password)
	if err != nil {
		t.Fatal(err)
	}
	handler := web.Handler(web.Dependencies{
		Accounts: runtime.Accounts, Authentication: runtime.Authentication,
		Sessions: runtime.Sessions, PublicURL: cfg.HTTP.PublicURLOrDefault(),
	})

	login := func() *http.Cookie {
		response := requestHandler(t, handler, http.MethodPost, "/login", url.Values{
			"email": {"sessions@example.com"}, "password": {password},
		}.Encode(), nil)
		if response.Code != http.StatusSeeOther {
			t.Fatalf("login status/body = %d %s", response.Code, response.Body.String())
		}
		cookies := response.Result().Cookies()
		if len(cookies) != 1 {
			t.Fatalf("login cookies = %d, want one", len(cookies))
		}
		return cookies[0]
	}
	currentCookie := login()
	otherCookie := login()

	accountPage := requestHandler(t, handler, http.MethodGet, "/account/sessions", "", currentCookie)
	if accountPage.Code != http.StatusOK {
		t.Fatalf("account status/body = %d %s", accountPage.Code, accountPage.Body.String())
	}
	body := accountPage.Body.String()
	if strings.Count(body, `scope="row"`) != 2 || !strings.Contains(body, "This browser") || !strings.Contains(body, "Other browser") || !strings.Contains(body, "do not store browser names, IP addresses, or locations") {
		t.Fatalf("account page does not show privacy-preserving session inventory: %s", body)
	}
	match := regexp.MustCompile(`name="session_id" value="([^"]+)"`).FindStringSubmatch(body)
	if len(match) != 2 || !strings.HasPrefix(match[1], "ses_") {
		t.Fatalf("other session form has no opaque ID: %v", match)
	}

	forged := httptest.NewRequest(http.MethodPost, "http://localhost:8080/account/sessions/revoke", strings.NewReader(url.Values{"session_id": {match[1]}}.Encode()))
	forged.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	forged.Header.Set("Origin", "https://evil.example")
	forged.AddCookie(currentCookie)
	forgedResponse := httptest.NewRecorder()
	handler.ServeHTTP(forgedResponse, forged)
	if forgedResponse.Code != http.StatusForbidden {
		t.Fatalf("cross-origin revoke status = %d, want forbidden", forgedResponse.Code)
	}
	if response := requestHandler(t, handler, http.MethodGet, "/account", "", otherCookie); response.Code != http.StatusOK {
		t.Fatalf("cross-origin revoke ended other session: %d", response.Code)
	}

	revoke := requestHandler(t, handler, http.MethodPost, "/account/sessions/revoke", url.Values{"session_id": {match[1]}}.Encode(), currentCookie)
	if revoke.Code != http.StatusSeeOther || revoke.Header().Get("Location") != "/account/sessions?session_revoked=1" {
		t.Fatalf("revoke status/location/body = %d %q %s", revoke.Code, revoke.Header().Get("Location"), revoke.Body.String())
	}
	if response := requestHandler(t, handler, http.MethodGet, "/account", "", otherCookie); response.Code != http.StatusSeeOther || response.Header().Get("Location") != "/login" {
		t.Fatalf("revoked browser status/location = %d %q", response.Code, response.Header().Get("Location"))
	}
	if response := requestHandler(t, handler, http.MethodGet, "/account/sessions?session_revoked=1", "", currentCookie); response.Code != http.StatusOK || !strings.Contains(response.Body.String(), "other browser session was signed out") {
		t.Fatalf("current browser after revoke status/body = %d %s", response.Code, response.Body.String())
	}

	thirdCookie := login()
	currentSessions, err := runtime.Sessions.List(testContext(t), account.ID, currentCookie.Value)
	if err != nil || len(currentSessions) != 2 {
		t.Fatalf("sessions before bulk revoke = %+v, %v", currentSessions, err)
	}
	currentID := currentSessions[0].ID
	if !currentSessions[0].Current {
		currentID = currentSessions[1].ID
	}
	currentRevoke := requestHandler(t, handler, http.MethodPost, "/account/sessions/revoke", url.Values{"session_id": {currentID}}.Encode(), currentCookie)
	if currentRevoke.Code != http.StatusUnprocessableEntity {
		t.Fatalf("current session revoke status = %d, want unprocessable", currentRevoke.Code)
	}

	revokeOthers := requestHandler(t, handler, http.MethodPost, "/account/sessions/revoke-others", "confirm=1", currentCookie)
	if revokeOthers.Code != http.StatusSeeOther || revokeOthers.Header().Get("Location") != "/account/sessions?other_sessions_revoked=1" {
		t.Fatalf("bulk revoke status/location = %d %q", revokeOthers.Code, revokeOthers.Header().Get("Location"))
	}
	if response := requestHandler(t, handler, http.MethodGet, "/account", "", thirdCookie); response.Code != http.StatusSeeOther {
		t.Fatalf("bulk-revoked browser status = %d, want redirect", response.Code)
	}
	if response := requestHandler(t, handler, http.MethodGet, "/account/sessions?other_sessions_revoked=1", "", currentCookie); response.Code != http.StatusOK || !strings.Contains(response.Body.String(), "other browser sessions were signed out") {
		t.Fatalf("current browser after bulk revoke status/body = %d %s", response.Code, response.Body.String())
	}
}

func completeAuthorization(t *testing.T, handler http.Handler, verifier string, cookie *http.Cookie) string {
	return completeAuthorizationForScopes(t, handler, verifier, cookie, "openid")
}

func completeAuthorizationForScopes(t *testing.T, handler http.Handler, verifier string, cookie *http.Cookie, scopes string, resources ...string) string {
	t.Helper()
	challenge := "7w_YNF9DSfIdPf_pRjSq646_kPr-2-o9NAl16JGghdM"
	if verifier != "" && verifier != strings.Repeat("v", 43) {
		t.Fatal("test verifier and challenge fixture diverged")
	}
	query := url.Values{"client_id": {"test-client"}, "redirect_uri": {"http://localhost:9999/callback"}, "response_type": {"code"}, "scope": {scopes}, "state": {"state-value"}, "nonce": {"nonce-value"}, "code_challenge": {challenge}, "code_challenge_method": {"S256"}}
	if len(resources) > 0 {
		query["resource"] = resources
	}
	if verifier == "" {
		query.Del("code_challenge")
		query.Del("code_challenge_method")
	}
	authorize := requestHandler(t, handler, http.MethodGet, "http://localhost:8080/oauth/authorize?"+query.Encode(), "", cookie)
	location := authorize.Header().Get("Location")
	if authorize.Code < 300 || authorize.Code >= 400 || !strings.HasPrefix(location, "/oidc/consent?id=") {
		t.Fatalf("authorize status/location/body = %d %q %s", authorize.Code, location, authorize.Body.String())
	}
	parsed, _ := url.Parse(location)
	requestID := parsed.Query().Get("id")
	if cookie == nil {
		login := requestHandler(t, handler, http.MethodPost, "http://localhost:8080/login", url.Values{"email": {"oidc@example.com"}, "password": {"a deliberately uncommon password"}, "oidc_request": {requestID}}.Encode(), nil)
		if login.Code != http.StatusSeeOther {
			t.Fatalf("login status/body = %d %s", login.Code, login.Body.String())
		}
		cookies := login.Result().Cookies()
		if len(cookies) != 1 {
			t.Fatalf("login cookies = %d", len(cookies))
		}
		cookie = cookies[0]
	}
	consent := requestHandler(t, handler, http.MethodPost, "http://localhost:8080/oidc/consent", url.Values{"id": {requestID}, "decision": {"allow"}, "consent_version": {"4"}}.Encode(), cookie)
	if consent.Code != http.StatusSeeOther {
		t.Fatalf("consent status/body = %d %s", consent.Code, consent.Body.String())
	}
	callback := requestHandler(t, handler, http.MethodGet, consent.Header().Get("Location"), "", cookie)
	redirect, err := url.Parse(callback.Header().Get("Location"))
	if err != nil || redirect.Host != "localhost:9999" {
		t.Fatalf("callback status/redirect/body = %d %q %s, error = %v", callback.Code, callback.Header().Get("Location"), callback.Body.String(), err)
	}
	if redirect.Query().Get("state") != "state-value" || redirect.Query().Get("code") == "" {
		t.Fatalf("callback query = %v", redirect.Query())
	}
	return redirect.Query().Get("code")
}

func redeemCode(t *testing.T, handler http.Handler, code, verifier string) *httptest.ResponseRecorder {
	t.Helper()
	return requestHandler(t, handler, http.MethodPost, "http://localhost:8080/oauth/token", url.Values{"grant_type": {"authorization_code"}, "client_id": {"test-client"}, "redirect_uri": {"http://localhost:9999/callback"}, "code": {code}, "code_verifier": {verifier}}.Encode(), nil)
}

type oidcTokens struct {
	ExpiresIn    int64  `json:"expires_in"`
	RefreshToken string `json:"refresh_token"`
	AccessToken  string `json:"access_token"`
	IDToken      string `json:"id_token"`
	Scope        string `json:"scope"`
}

func issueOIDCTokens(t *testing.T, handler http.Handler, code, verifier string) oidcTokens {
	t.Helper()
	response := redeemCode(t, handler, code, verifier)
	if response.Code != http.StatusOK {
		t.Fatalf("token status/body = %d %s", response.Code, response.Body.String())
	}
	var tokens oidcTokens
	if err := json.Unmarshal(response.Body.Bytes(), &tokens); err != nil {
		t.Fatal(err)
	}
	if tokens.AccessToken == "" || tokens.IDToken == "" {
		t.Fatalf("incomplete token response = %+v", tokens)
	}
	return tokens
}

func idTokenKeyID(t *testing.T, raw string) string {
	t.Helper()
	parsed, err := jwt.ParseSigned(raw, []jose.SignatureAlgorithm{jose.RS256})
	if err != nil {
		t.Fatal(err)
	}
	if len(parsed.Headers) != 1 {
		t.Fatalf("ID token headers = %d, want one", len(parsed.Headers))
	}
	return parsed.Headers[0].KeyID
}

func requestHandler(t *testing.T, handler http.Handler, method, target, body string, cookie *http.Cookie) *httptest.ResponseRecorder {
	t.Helper()
	if strings.HasPrefix(target, "/") {
		target = "http://localhost:8080" + target
	}
	request := httptest.NewRequest(method, target, strings.NewReader(body))
	if body != "" {
		request.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		request.Header.Set("Origin", "http://localhost:8080")
	}
	if cookie != nil {
		request.AddCookie(cookie)
	}
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	return response
}

func verifyIDToken(t *testing.T, runtime *Runtime, raw string) map[string]any {
	t.Helper()
	parts := strings.Split(raw, ".")
	if len(parts) != 3 {
		t.Fatalf("ID token has %d segments", len(parts))
	}
	key, err := runtime.issuer.SigningKey(testContext(t))
	if err != nil {
		t.Fatalf("missing issuer signing key: %v", err)
	}
	parsed, err := jwt.ParseSigned(raw, []jose.SignatureAlgorithm{jose.RS256})
	if err != nil {
		t.Fatal(err)
	}
	var claims map[string]any
	if err := parsed.Claims(&key.Private.PublicKey, &claims); err != nil {
		t.Fatalf("verify ID token: %v", err)
	}
	return claims
}

func TestVerifiedEmailRegistrationCreatesAccountOnlyAfterConfirmation(t *testing.T) {
	cfg := embeddedTestConfig(t)
	sender := &capturingSender{}
	runtime, cancel, runErrors := startTestRuntime(t, cfg, sender)

	flow, err := runtime.Registration.Start(testContext(t), " Person@Example.com ")
	if err != nil {
		t.Fatalf("start registration: %v", err)
	}
	if runtime.Accounts.Count() != 0 {
		t.Fatal("account exists before email confirmation")
	}
	code := regexp.MustCompile(`\b[0-9]{6}\b`).FindString(sender.last().Body)
	if code == "" {
		t.Fatal("verification email has no six-digit code")
	}
	wrongCode := "000000"
	if code == wrongCode {
		wrongCode = "999999"
	}
	if err := runtime.Registration.Verify(testContext(t), flow, wrongCode); !errors.Is(err, registration.ErrInvalidCode) {
		t.Fatalf("wrong code error = %v, want ErrInvalidCode", err)
	}
	if err := runtime.Registration.Verify(testContext(t), flow, code); err != nil {
		t.Fatalf("verify code: %v", err)
	}
	if runtime.Accounts.Count() != 0 {
		t.Fatal("account exists before password completion")
	}
	account, err := runtime.Registration.Complete(testContext(t), flow, "a long secure passphrase")
	if err != nil {
		t.Fatalf("complete registration: %v", err)
	}
	if account.ID == "" || runtime.Accounts.Count() != 1 {
		t.Fatalf("created account = %+v, count = %d", account, runtime.Accounts.Count())
	}
	authenticated, err := runtime.Authentication.Login(testContext(t), " PERSON@example.COM ", "a long secure passphrase")
	if err != nil || authenticated != account {
		t.Fatalf("authenticated account = %+v, error = %v; want %+v", authenticated, err, account)
	}
	if _, err := runtime.Authentication.Login(testContext(t), "person@example.com", "wrong password"); !errors.Is(err, accounts.ErrInvalidCredentials) {
		t.Fatalf("wrong-password error = %v, want ErrInvalidCredentials", err)
	}
	if _, err := runtime.Authentication.Login(testContext(t), "absent@example.com", "wrong password"); !errors.Is(err, accounts.ErrInvalidCredentials) {
		t.Fatalf("absent-account error = %v, want ErrInvalidCredentials", err)
	}
	if _, err := runtime.Registration.Complete(testContext(t), flow, "a long secure passphrase"); !errors.Is(err, registration.ErrInvalidFlow) {
		t.Fatalf("reused flow error = %v, want ErrInvalidFlow", err)
	}
	stopTestRuntime(t, runtime, cancel, runErrors)

	restarted, cancelRestarted, restartErrors := startTestRuntime(t, cfg, sender)
	if !restarted.Accounts.HasEmail("person@example.com") {
		t.Fatal("replayed account does not claim normalized email")
	}
	messageCount := sender.count()
	duplicateFlow, err := restarted.Registration.Start(testContext(t), "person@example.com")
	if err != nil {
		t.Fatalf("start duplicate registration: %v", err)
	}
	if sender.count() != messageCount+1 {
		t.Fatal("duplicate registration did not follow the same email-delivery path")
	}
	duplicateCode := regexp.MustCompile(`\b[0-9]{6}\b`).FindString(sender.last().Body)
	if err := restarted.Registration.Verify(testContext(t), duplicateFlow, duplicateCode); err != nil {
		t.Fatalf("verify duplicate flow: %v", err)
	}
	if _, err := restarted.Registration.Complete(testContext(t), duplicateFlow, "another sufficiently long password"); !errors.Is(err, accounts.ErrEmailClaimed) {
		t.Fatalf("duplicate completion error = %v, want ErrEmailClaimed", err)
	}
	stopTestRuntime(t, restarted, cancelRestarted, restartErrors)
}

func TestBrowserSessionSurvivesRestartAndCanBeRevoked(t *testing.T) {
	cfg := embeddedTestConfig(t)
	first, cancelFirst, firstErrors := startTestRuntime(t, cfg)
	account, err := first.Accounts.Create(testContext(t))
	if err != nil {
		t.Fatal(err)
	}
	token, created, err := first.Sessions.Create(testContext(t), account.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got, err := first.Sessions.Validate(testContext(t), token); err != nil || got != created {
		t.Fatalf("validated session = %+v, error = %v; want %+v", got, err, created)
	}
	stopTestRuntime(t, first, cancelFirst, firstErrors)

	restarted, cancelRestarted, restartedErrors := startTestRuntime(t, cfg)
	if got, err := restarted.Sessions.Validate(testContext(t), token); err != nil || got.AccountID != account.ID {
		t.Fatalf("restarted session = %+v, error = %v; want account %q", got, err, account.ID)
	}
	if err := restarted.Sessions.Revoke(testContext(t), token); err != nil {
		t.Fatal(err)
	}
	if _, err := restarted.Sessions.Validate(testContext(t), token); err == nil {
		t.Fatal("revoked session still validates")
	}
	stopTestRuntime(t, restarted, cancelRestarted, restartedErrors)
}

func TestPasswordResetChangesCredentialAndInvalidatesOlderSessionsAcrossRestart(t *testing.T) {
	cfg := embeddedTestConfig(t)
	sender := &capturingSender{}
	first, cancelFirst, firstErrors := startTestRuntime(t, cfg, sender)
	account, err := first.Accounts.CreateLocal(testContext(t), "recover@example.com", "the original uncommon password")
	if err != nil {
		t.Fatal(err)
	}
	credentialEvent, _ := lastAccountEvent(t, first, account.ID)
	oldSession, _, err := first.Sessions.Create(testContext(t), account.ID)
	if err != nil {
		t.Fatal(err)
	}
	flow, err := first.PasswordReset.Start(testContext(t), " Recover@Example.com ")
	if err != nil {
		t.Fatalf("start password reset: %v", err)
	}
	if sender.last().Subject != "Your Authling password reset code" {
		t.Fatalf("password reset subject = %q", sender.last().Subject)
	}
	code := regexp.MustCompile(`\b[0-9]{6}\b`).FindString(sender.last().Body)
	requestEvent, requestRecord := lastAccountEvent(t, first, account.ID)
	request := requestEvent.GetPasswordResetRequested()
	if request == nil || request.GetAccountId() != account.ID || request.GetCredentialEventId() == "" {
		t.Fatalf("password reset request audit event = %+v", requestEvent)
	}
	if bytes.Contains(requestRecord, []byte("recover@example.com")) || bytes.Contains(requestRecord, []byte(code)) {
		t.Fatal("password reset request audit event contains email or recovery code")
	}
	if err := first.PasswordReset.Verify(testContext(t), flow, code); err != nil {
		t.Fatalf("verify password reset: %v", err)
	}
	if _, err := first.PasswordReset.Complete(testContext(t), flow, "short"); !errors.Is(err, accounts.ErrInvalidPassword) {
		t.Fatalf("short replacement password error = %v, want ErrInvalidPassword", err)
	}
	changed, err := first.PasswordReset.Complete(testContext(t), flow, "the replacement uncommon password")
	if err != nil {
		t.Fatalf("complete password reset: %v", err)
	}
	if changed.ID != account.ID || changed.AuthenticationVersion != account.AuthenticationVersion+1 {
		t.Fatalf("changed account = %+v, original = %+v", changed, account)
	}
	changeEvent, _ := lastAccountEvent(t, first, account.ID)
	change := changeEvent.GetPasswordChanged()
	if got := change.GetPasswordResetRequestEventId(); got != requestEvent.GetId() {
		t.Fatalf("password change request event ID = %q, want %q", got, requestEvent.GetId())
	}
	if change.GetKind() != corev1.PasswordChangeKind_PASSWORD_CHANGE_KIND_RECOVERY || change.GetPriorCredentialEventId() != credentialEvent.GetId() {
		t.Fatalf("recovery password change event = %+v", changeEvent)
	}
	if _, err := first.Authentication.Login(testContext(t), "recover@example.com", "the original uncommon password"); !errors.Is(err, accounts.ErrInvalidCredentials) {
		t.Fatalf("old password login error = %v, want ErrInvalidCredentials", err)
	}
	if authenticated, err := first.Authentication.Login(testContext(t), "recover@example.com", "the replacement uncommon password"); err != nil || authenticated != changed {
		t.Fatalf("new password login = %+v, %v; want %+v", authenticated, err, changed)
	}
	if _, err := first.Sessions.Validate(testContext(t), oldSession); !errors.Is(err, sessions.ErrNotFound) {
		t.Fatalf("older session validation error = %v, want ErrNotFound", err)
	}
	if _, err := first.PasswordReset.Complete(testContext(t), flow, "another replacement password"); !errors.Is(err, passwordreset.ErrInvalidFlow) {
		t.Fatalf("reused reset error = %v, want ErrInvalidFlow", err)
	}
	stopTestRuntime(t, first, cancelFirst, firstErrors)

	restarted, cancelRestarted, restartedErrors := startTestRuntime(t, cfg, sender)
	defer stopTestRuntime(t, restarted, cancelRestarted, restartedErrors)
	if authenticated, err := restarted.Authentication.Login(testContext(t), "recover@example.com", "the replacement uncommon password"); err != nil || authenticated.ID != account.ID || authenticated.AuthenticationVersion != 1 {
		t.Fatalf("restarted login = %+v, %v", authenticated, err)
	}
	if _, err := restarted.Sessions.Validate(testContext(t), oldSession); !errors.Is(err, sessions.ErrNotFound) {
		t.Fatalf("restarted older session validation error = %v, want ErrNotFound", err)
	}
}

func TestSignedInPasswordChangePreservesAccountAndInvalidatesOlderSessionsAcrossRestart(t *testing.T) {
	cfg := embeddedTestConfig(t)
	first, cancelFirst, firstErrors := startTestRuntime(t, cfg)
	account, err := first.Accounts.CreateLocal(testContext(t), "change-password@example.com", "the original uncommon password")
	if err != nil {
		t.Fatal(err)
	}
	credentialEvent, _ := lastAccountEvent(t, first, account.ID)
	olderSession, _, err := first.Sessions.Create(testContext(t), account.ID)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := first.Authentication.ChangePassword(testContext(t), account.ID, "wrong current password", "the replacement uncommon password"); !errors.Is(err, accounts.ErrInvalidCredentials) {
		t.Fatalf("wrong current password error = %v, want ErrInvalidCredentials", err)
	}
	if _, err := first.Authentication.ChangePassword(testContext(t), account.ID, "the original uncommon password", "the original uncommon password"); !errors.Is(err, accounts.ErrPasswordUnchanged) {
		t.Fatalf("unchanged password error = %v, want ErrPasswordUnchanged", err)
	}
	changed, err := first.Authentication.ChangePassword(testContext(t), account.ID, "the original uncommon password", "the replacement uncommon password")
	if err != nil {
		t.Fatalf("change signed-in password: %v", err)
	}
	if changed.ID != account.ID || changed.AuthenticationVersion != account.AuthenticationVersion+1 {
		t.Fatalf("changed account = %+v, original = %+v", changed, account)
	}
	changeEvent, changeRecord := lastAccountEvent(t, first, account.ID)
	payload := changeEvent.GetPasswordChanged()
	if payload == nil || payload.GetKind() != corev1.PasswordChangeKind_PASSWORD_CHANGE_KIND_SIGNED_IN || payload.GetPriorCredentialEventId() != credentialEvent.GetId() || payload.GetPasswordResetRequestEventId() != "" {
		t.Fatalf("signed-in password change event = %+v", changeEvent)
	}
	for _, secret := range []string{"the original uncommon password", "the replacement uncommon password", "change-password@example.com"} {
		if bytes.Contains(changeRecord, []byte(secret)) {
			t.Fatalf("password change event contains protected value %q", secret)
		}
	}
	if _, err := first.Authentication.Login(testContext(t), "change-password@example.com", "the original uncommon password"); !errors.Is(err, accounts.ErrInvalidCredentials) {
		t.Fatalf("old password login error = %v, want ErrInvalidCredentials", err)
	}
	if authenticated, err := first.Authentication.Login(testContext(t), "change-password@example.com", "the replacement uncommon password"); err != nil || authenticated != changed {
		t.Fatalf("new password login = %+v, %v; want %+v", authenticated, err, changed)
	}
	if _, err := first.Sessions.Validate(testContext(t), olderSession); !errors.Is(err, sessions.ErrNotFound) {
		t.Fatalf("older session validation error = %v, want ErrNotFound", err)
	}
	replacementSession, _, err := first.Sessions.CreateAtAuthenticationVersion(testContext(t), account.ID, changed.AuthenticationVersion, time.Now())
	if err != nil {
		t.Fatalf("create replacement session: %v", err)
	}
	if _, err := first.Sessions.Validate(testContext(t), replacementSession); err != nil {
		t.Fatalf("validate replacement session: %v", err)
	}
	stopTestRuntime(t, first, cancelFirst, firstErrors)

	restarted, cancelRestarted, restartedErrors := startTestRuntime(t, cfg)
	defer stopTestRuntime(t, restarted, cancelRestarted, restartedErrors)
	if authenticated, err := restarted.Authentication.Login(testContext(t), "change-password@example.com", "the replacement uncommon password"); err != nil || authenticated != changed {
		t.Fatalf("restarted login = %+v, %v; want %+v", authenticated, err, changed)
	}
	if _, err := restarted.Sessions.Validate(testContext(t), olderSession); !errors.Is(err, sessions.ErrNotFound) {
		t.Fatalf("restarted older session validation error = %v, want ErrNotFound", err)
	}
}

func TestSignedInPasswordChangeRejectsAStaleReauthentication(t *testing.T) {
	runtime, cancel, runErrors := startTestRuntime(t, embeddedTestConfig(t))
	defer stopTestRuntime(t, runtime, cancel, runErrors)
	account, err := runtime.Accounts.CreateLocal(testContext(t), "stale-password@example.com", "the original uncommon password")
	if err != nil {
		t.Fatal(err)
	}
	target, err := runtime.Accounts.PreparePasswordChange(testContext(t), account.ID, "the original uncommon password", "first replacement uncommon password")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := runtime.Authentication.ChangePassword(testContext(t), account.ID, "the original uncommon password", "second replacement uncommon password"); err != nil {
		t.Fatal(err)
	}
	if _, err := runtime.Accounts.ChangePassword(testContext(t), target); !errors.Is(err, accounts.ErrCredentialChanged) {
		t.Fatalf("stale password change error = %v, want ErrCredentialChanged", err)
	}
}

func TestSignedInPasswordChangeToleratesAnAuditEventAfterReauthentication(t *testing.T) {
	runtime, cancel, runErrors := startTestRuntime(t, embeddedTestConfig(t))
	defer stopTestRuntime(t, runtime, cancel, runErrors)
	account, err := runtime.Accounts.CreateLocal(testContext(t), "password-audit@example.com", "the original uncommon password")
	if err != nil {
		t.Fatal(err)
	}
	target, err := runtime.Accounts.PreparePasswordChange(testContext(t), account.ID, "the original uncommon password", "the replacement uncommon password")
	if err != nil {
		t.Fatal(err)
	}
	if _, ok, err := runtime.Accounts.RecordPasswordResetRequested(testContext(t), "password-audit@example.com"); err != nil || !ok {
		t.Fatalf("record intervening audit event: present = %v, error = %v", ok, err)
	}
	changed, err := runtime.Accounts.ChangePassword(testContext(t), target)
	if err != nil {
		t.Fatalf("change password after audit event: %v", err)
	}
	if changed.AuthenticationVersion != account.AuthenticationVersion+1 {
		t.Fatalf("changed authentication version = %d, want %d", changed.AuthenticationVersion, account.AuthenticationVersion+1)
	}
	if _, err := runtime.Authentication.Login(testContext(t), "password-audit@example.com", "the original uncommon password"); !errors.Is(err, accounts.ErrInvalidCredentials) {
		t.Fatalf("original password after prepared change error = %v, want ErrInvalidCredentials", err)
	}
	if authenticated, err := runtime.Authentication.Login(testContext(t), "password-audit@example.com", "the replacement uncommon password"); err != nil || authenticated != changed {
		t.Fatalf("prepared replacement login = %+v, %v; want %+v", authenticated, err, changed)
	}
}

func TestSignedInPasswordChangeRejectsReauthenticationBeforeEmailChange(t *testing.T) {
	sender := &capturingSender{}
	runtime, cancel, runErrors := startTestRuntime(t, embeddedTestConfig(t), sender)
	defer stopTestRuntime(t, runtime, cancel, runErrors)
	account, err := runtime.Accounts.CreateLocal(testContext(t), "password-before-email@example.com", "the original uncommon password")
	if err != nil {
		t.Fatal(err)
	}
	target, err := runtime.Accounts.PreparePasswordChange(testContext(t), account.ID, "the original uncommon password", "the replacement uncommon password")
	if err != nil {
		t.Fatal(err)
	}
	flow, err := runtime.EmailChange.Start(testContext(t), account.ID, "the original uncommon password", "password-after-email@example.com")
	if err != nil {
		t.Fatal(err)
	}
	code := regexp.MustCompile(`\b[0-9]{6}\b`).FindString(sender.last().Body)
	if err := runtime.EmailChange.Verify(testContext(t), account.ID, flow, code); err != nil {
		t.Fatal(err)
	}
	if _, err := runtime.EmailChange.Complete(testContext(t), account.ID, flow); err != nil {
		t.Fatal(err)
	}
	if _, err := runtime.Accounts.ChangePassword(testContext(t), target); !errors.Is(err, accounts.ErrCredentialChanged) {
		t.Fatalf("pre-email-change reauthentication error = %v, want ErrCredentialChanged", err)
	}
}

func TestPasswordResetHidesAbsentAccountsAndRejectsStaleConcurrentFlows(t *testing.T) {
	sender := &capturingSender{}
	runtime, cancel, runErrors := startTestRuntime(t, embeddedTestConfig(t), sender)
	defer stopTestRuntime(t, runtime, cancel, runErrors)
	if _, err := runtime.Accounts.CreateLocal(testContext(t), "race-reset@example.com", "the original reset race password"); err != nil {
		t.Fatal(err)
	}

	flows := make([]string, 2)
	for i := range flows {
		flow, err := runtime.PasswordReset.Start(testContext(t), "race-reset@example.com")
		if err != nil {
			t.Fatalf("start reset %d: %v", i, err)
		}
		flows[i] = flow
	}
	for i, message := range sender.all() {
		code := regexp.MustCompile(`\b[0-9]{6}\b`).FindString(message.Body)
		if err := runtime.PasswordReset.Verify(testContext(t), flows[i], code); err != nil {
			t.Fatalf("verify reset %d: %v", i, err)
		}
	}
	start := make(chan struct{})
	results := make(chan error, 2)
	for i, flow := range flows {
		go func() {
			<-start
			_, err := runtime.PasswordReset.Complete(testContext(t), flow, fmt.Sprintf("replacement reset race password %d", i))
			results <- err
		}()
	}
	close(start)
	var successes, stale int
	for range 2 {
		err := <-results
		if err == nil {
			successes++
		} else if errors.Is(err, passwordreset.ErrInvalidFlow) {
			stale++
		} else {
			t.Fatalf("concurrent reset error = %v", err)
		}
	}
	if successes != 1 || stale != 1 {
		t.Fatalf("concurrent reset successes=%d stale=%d, want 1/1", successes, stale)
	}

	beforeAbsent := sender.count()
	eventsBeforeAbsent := eventCount(t, runtime)
	absentFlow, err := runtime.PasswordReset.Start(testContext(t), "absent-reset@example.com")
	if err != nil {
		t.Fatalf("start absent reset: %v", err)
	}
	if sender.count() != beforeAbsent+1 {
		t.Fatal("absent account did not follow the email-delivery path")
	}
	if got := eventCount(t, runtime); got != eventsBeforeAbsent {
		t.Fatalf("absent account added %d durable audit events", got-eventsBeforeAbsent)
	}
	absentCode := regexp.MustCompile(`\b[0-9]{6}\b`).FindString(sender.last().Body)
	if err := runtime.PasswordReset.Verify(testContext(t), absentFlow, absentCode); err != nil {
		t.Fatalf("verify absent reset: %v", err)
	}
	if _, err := runtime.PasswordReset.Complete(testContext(t), absentFlow, "a sufficiently long absent password"); !errors.Is(err, passwordreset.ErrInvalidFlow) {
		t.Fatalf("complete absent reset error = %v, want ErrInvalidFlow", err)
	}
}

func TestEmailChangePreservesAccountAndInvalidatesSessionsAcrossRestart(t *testing.T) {
	cfg := embeddedTestConfig(t)
	sender := &capturingSender{}
	first, cancelFirst, firstErrors := startTestRuntime(t, cfg, sender)
	account, err := first.Accounts.CreateLocal(testContext(t), "before@example.com", "the original uncommon password")
	if err != nil {
		t.Fatal(err)
	}
	oldSession, _, err := first.Sessions.Create(testContext(t), account.ID)
	if err != nil {
		t.Fatal(err)
	}
	flow, err := first.EmailChange.Start(testContext(t), account.ID, "the original uncommon password", " After@Example.com ")
	if err != nil {
		t.Fatalf("start email change: %v", err)
	}
	codeMessage := sender.last()
	if codeMessage.To != "after@example.com" || codeMessage.Subject != "Your Authling email change code" {
		t.Fatalf("email change code message = %+v", codeMessage)
	}
	code := regexp.MustCompile(`\b[0-9]{6}\b`).FindString(codeMessage.Body)
	requestEvent, requestRecord := lastAccountEvent(t, first, account.ID)
	request := requestEvent.GetEmailChangeRequested()
	if request == nil || request.GetAccountId() != account.ID || request.GetCredentialEventId() == "" {
		t.Fatalf("email change request event = %+v", requestEvent)
	}
	if bytes.Contains(requestRecord, []byte("before@example.com")) || bytes.Contains(requestRecord, []byte("after@example.com")) || bytes.Contains(requestRecord, []byte(code)) {
		t.Fatal("email change request event contains an address or verification code")
	}
	if err := first.EmailChange.Verify(testContext(t), account.ID, flow, code); err != nil {
		t.Fatalf("verify email change: %v", err)
	}
	stopTestRuntime(t, first, cancelFirst, firstErrors)

	restarted, cancelRestarted, restartedErrors := startTestRuntime(t, cfg, sender)
	completion, err := restarted.EmailChange.Complete(testContext(t), account.ID, flow)
	if err != nil {
		t.Fatalf("complete email change after restart: %v", err)
	}
	if completion.OldAddressNotificationFailed || completion.Account.ID != account.ID || completion.Account.AuthenticationVersion != account.AuthenticationVersion+1 {
		t.Fatalf("email change completion = %+v, original = %+v", completion, account)
	}
	recoveryTarget := accounts.EmailChangeTarget{AccountID: account.ID, CredentialEventID: request.GetCredentialEventId(), RequestEventID: requestEvent.GetId()}
	if recovered, ok := restarted.Accounts.CompletedEmailChange(recoveryTarget, "after@example.com"); !ok || recovered != completion.Account {
		t.Fatalf("recover committed email change = %+v, %v; want %+v", recovered, ok, completion.Account)
	}
	notice := sender.last()
	if notice.To != "before@example.com" || notice.Subject != "Your Authling email address changed" || strings.Contains(notice.Body, "after@example.com") {
		t.Fatalf("old-address notice = %+v", notice)
	}
	changeEvent, changeRecord := lastAccountEvent(t, restarted, account.ID)
	change := changeEvent.GetEmailChanged()
	if change == nil || change.GetEmailChangeRequestEventId() != requestEvent.GetId() || change.GetPriorCredentialEventId() != request.GetCredentialEventId() {
		t.Fatalf("email change event = %+v", changeEvent)
	}
	if bytes.Contains(changeRecord, []byte("before@example.com")) || bytes.Contains(changeRecord, []byte("after@example.com")) || bytes.Contains(changeRecord, []byte(code)) {
		t.Fatal("email change event contains plaintext identity or verification material")
	}
	stopTestRuntime(t, restarted, cancelRestarted, restartedErrors)

	replayed, cancelReplayed, replayedErrors := startTestRuntime(t, cfg, sender)
	defer stopTestRuntime(t, replayed, cancelReplayed, replayedErrors)
	if _, err := replayed.Authentication.Login(testContext(t), "before@example.com", "the original uncommon password"); !errors.Is(err, accounts.ErrInvalidCredentials) {
		t.Fatalf("old-address login error = %v, want ErrInvalidCredentials", err)
	}
	if authenticated, err := replayed.Authentication.Login(testContext(t), "after@example.com", "the original uncommon password"); err != nil || authenticated != completion.Account {
		t.Fatalf("new-address login = %+v, %v; want %+v", authenticated, err, completion.Account)
	}
	if _, err := replayed.Sessions.Validate(testContext(t), oldSession); !errors.Is(err, sessions.ErrNotFound) {
		t.Fatalf("older session validation error = %v, want ErrNotFound", err)
	}
	if _, err := replayed.EmailChange.Complete(testContext(t), account.ID, flow); !errors.Is(err, emailchange.ErrInvalidFlow) {
		t.Fatalf("reused email change error = %v, want ErrInvalidFlow", err)
	}
}

func TestEmailChangeHidesClaimedAddressAndRejectsStaleFlows(t *testing.T) {
	sender := &capturingSender{}
	runtime, cancel, runErrors := startTestRuntime(t, embeddedTestConfig(t), sender)
	defer stopTestRuntime(t, runtime, cancel, runErrors)
	first, err := runtime.Accounts.CreateLocal(testContext(t), "first@example.com", "the first uncommon password")
	if err != nil {
		t.Fatal(err)
	}
	second, err := runtime.Accounts.CreateLocal(testContext(t), "claimed@example.com", "the claimed uncommon password")
	if err != nil {
		t.Fatal(err)
	}
	claimedFlow, err := runtime.EmailChange.Start(testContext(t), first.ID, "the first uncommon password", "claimed@example.com")
	if err != nil {
		t.Fatalf("start change to claimed address: %v", err)
	}
	claimedCode := regexp.MustCompile(`\b[0-9]{6}\b`).FindString(sender.last().Body)
	if err := runtime.EmailChange.Verify(testContext(t), second.ID, claimedFlow, claimedCode); !errors.Is(err, emailchange.ErrInvalidCode) {
		t.Fatalf("cross-account flow verification error = %v, want ErrInvalidCode", err)
	}
	if err := runtime.EmailChange.Verify(testContext(t), first.ID, claimedFlow, claimedCode); err != nil {
		t.Fatalf("verify claimed-address flow: %v", err)
	}
	if _, err := runtime.EmailChange.Complete(testContext(t), first.ID, claimedFlow); !errors.Is(err, emailchange.ErrInvalidFlow) {
		t.Fatalf("complete claimed-address flow error = %v, want ErrInvalidFlow", err)
	}
	if _, err := runtime.Authentication.Login(testContext(t), "first@example.com", "the first uncommon password"); err != nil {
		t.Fatalf("original address changed after claimed failure: %v", err)
	}

	flows := make([]string, 2)
	codes := make([]string, 2)
	for i, address := range []string{"new-one@example.com", "new-two@example.com"} {
		flow, err := runtime.EmailChange.Start(testContext(t), first.ID, "the first uncommon password", address)
		if err != nil {
			t.Fatalf("start email change %d: %v", i, err)
		}
		flows[i] = flow
		codes[i] = regexp.MustCompile(`\b[0-9]{6}\b`).FindString(sender.last().Body)
		if err := runtime.EmailChange.Verify(testContext(t), first.ID, flow, codes[i]); err != nil {
			t.Fatalf("verify email change %d: %v", i, err)
		}
	}
	if _, err := runtime.EmailChange.Complete(testContext(t), first.ID, flows[0]); err != nil {
		t.Fatalf("complete first email change: %v", err)
	}
	if _, err := runtime.EmailChange.Complete(testContext(t), first.ID, flows[1]); !errors.Is(err, emailchange.ErrInvalidFlow) {
		t.Fatalf("complete stale email change error = %v, want ErrInvalidFlow", err)
	}
	if _, err := runtime.Authentication.Login(testContext(t), "new-one@example.com", "the first uncommon password"); err != nil {
		t.Fatalf("winning changed address login: %v", err)
	}
	if _, err := runtime.Authentication.Login(testContext(t), "new-two@example.com", "the first uncommon password"); !errors.Is(err, accounts.ErrInvalidCredentials) {
		t.Fatalf("stale changed address login error = %v, want ErrInvalidCredentials", err)
	}
}

func TestEmailChangeReauthenticationThrottlesWithoutConsumingDeliveryBudget(t *testing.T) {
	sender := &capturingSender{}
	runtime, cancel, runErrors := startTestRuntime(t, embeddedTestConfig(t), sender)
	defer stopTestRuntime(t, runtime, cancel, runErrors)
	account, err := runtime.Accounts.CreateLocal(testContext(t), "reauth-limit@example.com", "the correct reauthentication password")
	if err != nil {
		t.Fatal(err)
	}
	for range 10 {
		if _, err := runtime.EmailChange.Start(testContext(t), account.ID, "the wrong reauthentication password", "reauth-target@example.com"); !errors.Is(err, accounts.ErrInvalidCredentials) {
			t.Fatalf("failed email change reauthentication error = %v", err)
		}
	}
	if sender.count() != 0 {
		t.Fatalf("wrong-password email deliveries = %d, want 0", sender.count())
	}
	if _, err := runtime.EmailChange.Start(testContext(t), account.ID, "the correct reauthentication password", "reauth-target@example.com"); !errors.Is(err, accounts.ErrInvalidCredentials) {
		t.Fatalf("throttled email change reauthentication error = %v", err)
	}
	if sender.count() != 0 {
		t.Fatalf("throttled email deliveries = %d, want 0", sender.count())
	}
}

func TestConcurrentEmailChangesCannotClaimSameAddress(t *testing.T) {
	sender := &capturingSender{}
	runtime, cancel, runErrors := startTestRuntime(t, embeddedTestConfig(t), sender)
	defer stopTestRuntime(t, runtime, cancel, runErrors)
	accountsByIndex := make([]accounts.Account, 2)
	passwords := []string{"the first concurrent email password", "the second concurrent email password"}
	for i, address := range []string{"concurrent-one@example.com", "concurrent-two@example.com"} {
		account, err := runtime.Accounts.CreateLocal(testContext(t), address, passwords[i])
		if err != nil {
			t.Fatal(err)
		}
		accountsByIndex[i] = account
	}
	flows := make([]string, 2)
	for i := range flows {
		flow, err := runtime.EmailChange.Start(testContext(t), accountsByIndex[i].ID, passwords[i], "shared-new@example.com")
		if err != nil {
			t.Fatalf("start concurrent email change %d: %v", i, err)
		}
		flows[i] = flow
		code := regexp.MustCompile(`\b[0-9]{6}\b`).FindString(sender.last().Body)
		if err := runtime.EmailChange.Verify(testContext(t), accountsByIndex[i].ID, flow, code); err != nil {
			t.Fatalf("verify concurrent email change %d: %v", i, err)
		}
	}
	start := make(chan struct{})
	results := make(chan error, 2)
	for i := range flows {
		go func() {
			<-start
			_, err := runtime.EmailChange.Complete(testContext(t), accountsByIndex[i].ID, flows[i])
			results <- err
		}()
	}
	close(start)
	var successes, claimed int
	for range 2 {
		err := <-results
		switch {
		case err == nil:
			successes++
		case errors.Is(err, emailchange.ErrInvalidFlow):
			claimed++
		default:
			t.Fatalf("concurrent email change error = %v", err)
		}
	}
	if successes != 1 || claimed != 1 {
		t.Fatalf("concurrent email change successes=%d claimed=%d, want 1/1", successes, claimed)
	}
	winningPasswords := 0
	for _, password := range passwords {
		if _, err := runtime.Authentication.Login(testContext(t), "shared-new@example.com", password); err == nil {
			winningPasswords++
		} else if !errors.Is(err, accounts.ErrInvalidCredentials) {
			t.Fatalf("shared-address login error = %v", err)
		}
	}
	if winningPasswords != 1 {
		t.Fatalf("shared-address winning passwords = %d, want 1", winningPasswords)
	}
}

func TestEmailChangeKeepsCommittedIdentityWhenOldAddressNoticeFails(t *testing.T) {
	sender := &failingNotificationSender{}
	runtime, cancel, runErrors := startTestRuntime(t, embeddedTestConfig(t), sender)
	defer stopTestRuntime(t, runtime, cancel, runErrors)
	account, err := runtime.Accounts.CreateLocal(testContext(t), "notify-old@example.com", "the notification failure password")
	if err != nil {
		t.Fatal(err)
	}
	flow, err := runtime.EmailChange.Start(testContext(t), account.ID, "the notification failure password", "notify-new@example.com")
	if err != nil {
		t.Fatal(err)
	}
	code := regexp.MustCompile(`\b[0-9]{6}\b`).FindString(sender.last().Body)
	if err := runtime.EmailChange.Verify(testContext(t), account.ID, flow, code); err != nil {
		t.Fatal(err)
	}
	completion, err := runtime.EmailChange.Complete(testContext(t), account.ID, flow)
	if err != nil || !completion.OldAddressNotificationFailed {
		t.Fatalf("completion = %+v, %v; want committed notification warning", completion, err)
	}
	if _, err := runtime.Authentication.Login(testContext(t), "notify-new@example.com", "the notification failure password"); err != nil {
		t.Fatalf("changed identity after notification failure: %v", err)
	}
}

func TestCommittedEmailChangeRecoveryDoesNotCrossPasswordReset(t *testing.T) {
	sender := &capturingSender{}
	runtime, cancel, runErrors := startTestRuntime(t, embeddedTestConfig(t), sender)
	defer stopTestRuntime(t, runtime, cancel, runErrors)
	account, err := runtime.Accounts.CreateLocal(testContext(t), "recovery-old@example.com", "the recovery original password")
	if err != nil {
		t.Fatal(err)
	}
	flow, err := runtime.EmailChange.Start(testContext(t), account.ID, "the recovery original password", "recovery-new@example.com")
	if err != nil {
		t.Fatal(err)
	}
	requestEvent, _ := lastAccountEvent(t, runtime, account.ID)
	target := accounts.EmailChangeTarget{
		AccountID: account.ID, CredentialEventID: requestEvent.GetEmailChangeRequested().GetCredentialEventId(), RequestEventID: requestEvent.GetId(),
	}
	code := regexp.MustCompile(`\b[0-9]{6}\b`).FindString(sender.last().Body)
	if err := runtime.EmailChange.Verify(testContext(t), account.ID, flow, code); err != nil {
		t.Fatal(err)
	}
	completion, err := runtime.EmailChange.Complete(testContext(t), account.ID, flow)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := runtime.Accounts.CompletedEmailChange(target, "recovery-new@example.com"); !ok {
		t.Fatal("committed email change was not recoverable before password reset")
	}
	resetFlow, err := runtime.PasswordReset.Start(testContext(t), "recovery-new@example.com")
	if err != nil {
		t.Fatal(err)
	}
	resetCode := regexp.MustCompile(`\b[0-9]{6}\b`).FindString(sender.last().Body)
	if err := runtime.PasswordReset.Verify(testContext(t), resetFlow, resetCode); err != nil {
		t.Fatal(err)
	}
	if _, err := runtime.PasswordReset.Complete(testContext(t), resetFlow, "the recovery replacement password"); err != nil {
		t.Fatal(err)
	}
	if _, ok := runtime.Accounts.CompletedEmailChange(target, "recovery-new@example.com"); ok {
		t.Fatal("email change recovery crossed the later password-reset generation")
	}
	if _, _, err := runtime.Sessions.CreateAtAuthenticationVersion(testContext(t), account.ID, completion.AuthenticationVersion, time.Now()); err == nil {
		t.Fatal("email change completion established a session across the later password-reset generation")
	}
}

func TestEmailChangeRecoversCommittedCompletionAfterLeaseExpires(t *testing.T) {
	cfg := embeddedTestConfig(t)
	clock := &mutableClock{now: time.Date(2026, 8, 20, 12, 0, 0, 0, time.UTC)}
	crashingSender := newCrashAfterCommitSender()
	first, cancelFirst, firstErrors := startTestRuntimeWithOptions(t, cfg, crashingSender, []emailchange.Option{emailchange.WithClock(clock.Now)})
	account, err := first.Accounts.CreateLocal(testContext(t), "crash-old@example.com", "the post commit recovery password")
	if err != nil {
		t.Fatal(err)
	}
	flow, err := first.EmailChange.Start(testContext(t), account.ID, "the post commit recovery password", "crash-new@example.com")
	if err != nil {
		t.Fatal(err)
	}
	code := regexp.MustCompile(`\b[0-9]{6}\b`).FindString(crashingSender.last().Body)
	if err := first.EmailChange.Verify(testContext(t), account.ID, flow, code); err != nil {
		t.Fatal(err)
	}
	firstCompletion := make(chan error, 1)
	go func() {
		_, err := first.EmailChange.Complete(context.Background(), account.ID, flow)
		firstCompletion <- err
	}()
	select {
	case <-crashingSender.notificationStarted:
	case <-time.After(5 * time.Second):
		t.Fatal("email change did not commit before simulated crash")
	}
	stopTestRuntime(t, first, cancelFirst, firstErrors)
	close(crashingSender.releaseNotification)
	select {
	case <-firstCompletion:
	case <-time.After(5 * time.Second):
		t.Fatal("interrupted completion did not return")
	}

	recoverySender := &capturingSender{}
	restarted, cancelRestarted, restartedErrors := startTestRuntimeWithOptions(t, cfg, recoverySender, []emailchange.Option{emailchange.WithClock(clock.Now)})
	defer stopTestRuntime(t, restarted, cancelRestarted, restartedErrors)
	if _, err := restarted.EmailChange.Complete(testContext(t), account.ID, flow); err == nil {
		t.Fatal("recovery ignored the still-active completion lease")
	}
	clock.Advance(46 * time.Second)
	completion, err := restarted.EmailChange.Complete(testContext(t), account.ID, flow)
	if err != nil {
		t.Fatalf("recover committed email change after lease expiry: %v", err)
	}
	if completion.Account.ID != account.ID || completion.AuthenticationVersion != account.AuthenticationVersion+1 {
		t.Fatalf("recovered completion = %+v, original account = %+v", completion, account)
	}
	if notice := recoverySender.last(); notice.To != "crash-old@example.com" || notice.Subject != "Your Authling email address changed" {
		t.Fatalf("recovered old-address notice = %+v", notice)
	}
	if _, err := restarted.EmailChange.Complete(testContext(t), account.ID, flow); !errors.Is(err, emailchange.ErrInvalidFlow) {
		t.Fatalf("reused recovered flow error = %v, want ErrInvalidFlow", err)
	}
}

func TestVerifiedEmailChangeBecomesStaleAfterPasswordReset(t *testing.T) {
	sender := &capturingSender{}
	runtime, cancel, runErrors := startTestRuntime(t, embeddedTestConfig(t), sender)
	defer stopTestRuntime(t, runtime, cancel, runErrors)
	account, err := runtime.Accounts.CreateLocal(testContext(t), "stale-old@example.com", "the stale email change password")
	if err != nil {
		t.Fatal(err)
	}
	flow, err := runtime.EmailChange.Start(testContext(t), account.ID, "the stale email change password", "stale-new@example.com")
	if err != nil {
		t.Fatal(err)
	}
	code := regexp.MustCompile(`\b[0-9]{6}\b`).FindString(sender.last().Body)
	if err := runtime.EmailChange.Verify(testContext(t), account.ID, flow, code); err != nil {
		t.Fatal(err)
	}
	resetFlow, err := runtime.PasswordReset.Start(testContext(t), "stale-old@example.com")
	if err != nil {
		t.Fatal(err)
	}
	resetCode := regexp.MustCompile(`\b[0-9]{6}\b`).FindString(sender.last().Body)
	if err := runtime.PasswordReset.Verify(testContext(t), resetFlow, resetCode); err != nil {
		t.Fatal(err)
	}
	if _, err := runtime.PasswordReset.Complete(testContext(t), resetFlow, "the replacement password after stale flow"); err != nil {
		t.Fatal(err)
	}
	if _, err := runtime.EmailChange.Complete(testContext(t), account.ID, flow); !errors.Is(err, emailchange.ErrInvalidFlow) {
		t.Fatalf("stale email change completion error = %v, want ErrInvalidFlow", err)
	}
	if runtime.Accounts.HasEmail("stale-new@example.com") {
		t.Fatal("stale email change claimed its replacement address")
	}
}

func TestEmailChangeWrongCodesExhaustAndFlowsExpire(t *testing.T) {
	clock := &mutableClock{now: time.Date(2026, 8, 20, 12, 0, 0, 0, time.UTC)}
	sender := &capturingSender{}
	runtime, cancel, runErrors := startTestRuntimeWithOptions(t, embeddedTestConfig(t), sender, []emailchange.Option{emailchange.WithClock(clock.Now)})
	defer stopTestRuntime(t, runtime, cancel, runErrors)
	account, err := runtime.Accounts.CreateLocal(testContext(t), "otp-old@example.com", "the email change otp password")
	if err != nil {
		t.Fatal(err)
	}
	flow, err := runtime.EmailChange.Start(testContext(t), account.ID, "the email change otp password", "otp-new@example.com")
	if err != nil {
		t.Fatal(err)
	}
	code := regexp.MustCompile(`\b[0-9]{6}\b`).FindString(sender.last().Body)
	wrong := "000000"
	if code == wrong {
		wrong = "111111"
	}
	for range 5 {
		if err := runtime.EmailChange.Verify(testContext(t), account.ID, flow, wrong); !errors.Is(err, emailchange.ErrInvalidCode) {
			t.Fatalf("wrong email change code error = %v, want ErrInvalidCode", err)
		}
	}
	if err := runtime.EmailChange.Verify(testContext(t), account.ID, flow, code); !errors.Is(err, emailchange.ErrInvalidCode) {
		t.Fatalf("correct code after exhaustion error = %v, want ErrInvalidCode", err)
	}
	expiringFlow, err := runtime.EmailChange.Start(testContext(t), account.ID, "the email change otp password", "expired-new@example.com")
	if err != nil {
		t.Fatal(err)
	}
	expiringCode := regexp.MustCompile(`\b[0-9]{6}\b`).FindString(sender.last().Body)
	clock.Advance(emailchange.FlowTTL)
	if err := runtime.EmailChange.Verify(testContext(t), account.ID, expiringFlow, expiringCode); !errors.Is(err, emailchange.ErrInvalidCode) {
		t.Fatalf("expired email change code error = %v, want ErrInvalidCode", err)
	}
	if runtime.Accounts.HasEmail("otp-new@example.com") || runtime.Accounts.HasEmail("expired-new@example.com") {
		t.Fatal("exhausted or expired email change mutated the active identity")
	}
}

func TestConcurrentEmailChangeCompletionHasOneActiveLease(t *testing.T) {
	sender := newBlockingNotificationSender()
	runtime, cancel, runErrors := startTestRuntime(t, embeddedTestConfig(t), sender)
	defer stopTestRuntime(t, runtime, cancel, runErrors)
	account, err := runtime.Accounts.CreateLocal(testContext(t), "lease-old@example.com", "the completion lease password")
	if err != nil {
		t.Fatal(err)
	}
	flow, err := runtime.EmailChange.Start(testContext(t), account.ID, "the completion lease password", "lease-new@example.com")
	if err != nil {
		t.Fatal(err)
	}
	code := regexp.MustCompile(`\b[0-9]{6}\b`).FindString(sender.last().Body)
	if err := runtime.EmailChange.Verify(testContext(t), account.ID, flow, code); err != nil {
		t.Fatal(err)
	}
	firstResult := make(chan error, 1)
	completionContext := testContext(t)
	go func() {
		_, err := runtime.EmailChange.Complete(completionContext, account.ID, flow)
		firstResult <- err
	}()
	select {
	case <-sender.notificationStarted:
	case <-time.After(5 * time.Second):
		t.Fatal("first completion did not reach old-address notification")
	}
	if _, err := runtime.EmailChange.Complete(testContext(t), account.ID, flow); err == nil {
		t.Fatal("concurrent email change completion bypassed the active lease")
	}
	close(sender.releaseNotification)
	if err := <-firstResult; err != nil {
		t.Fatalf("leased email change completion: %v", err)
	}
	var notices int
	for _, message := range sender.all() {
		if message.Subject == "Your Authling email address changed" {
			notices++
		}
	}
	if notices != 1 {
		t.Fatalf("old-address notices = %d, want 1", notices)
	}
}

func TestEmailChangeDeliveryFailureLeavesIdentityUnchangedAndCanRetry(t *testing.T) {
	sender := &failingFirstEmailChangeCodeSender{}
	runtime, cancel, runErrors := startTestRuntime(t, embeddedTestConfig(t), sender)
	defer stopTestRuntime(t, runtime, cancel, runErrors)
	account, err := runtime.Accounts.CreateLocal(testContext(t), "delivery-old@example.com", "the delivery failure password")
	if err != nil {
		t.Fatal(err)
	}
	before := eventCount(t, runtime)
	if _, err := runtime.EmailChange.Start(testContext(t), account.ID, "the delivery failure password", "delivery-new@example.com"); err == nil {
		t.Fatal("email change with failed code delivery succeeded")
	}
	request, _ := lastAccountEvent(t, runtime, account.ID)
	if request.GetEmailChangeRequested() == nil || eventCount(t, runtime) != before+1 {
		t.Fatalf("failed-delivery audit event = %+v", request)
	}
	if _, err := runtime.Authentication.Login(testContext(t), "delivery-old@example.com", "the delivery failure password"); err != nil {
		t.Fatalf("old identity after delivery failure: %v", err)
	}
	if runtime.Accounts.HasEmail("delivery-new@example.com") {
		t.Fatal("failed code delivery changed the active identity")
	}
	if _, err := runtime.EmailChange.Start(testContext(t), account.ID, "the delivery failure password", "delivery-new@example.com"); err != nil {
		t.Fatalf("retry after failed code delivery: %v", err)
	}
}

func TestEmailChangeCommitsDurableFactsBeforeDeliveryEffects(t *testing.T) {
	sender := &inspectingSender{}
	runtime, cancel, runErrors := startTestRuntime(t, embeddedTestConfig(t), sender)
	defer stopTestRuntime(t, runtime, cancel, runErrors)
	account, err := runtime.Accounts.CreateLocal(testContext(t), "ordered-old@example.com", "the delivery ordering password")
	if err != nil {
		t.Fatal(err)
	}
	var requestInspected bool
	sender.inspect = func(message email.Message) error {
		if message.Subject != "Your Authling email change code" {
			return nil
		}
		requestInspected = true
		event, record := lastAccountEvent(t, runtime, account.ID)
		if event.GetEmailChangeRequested() == nil {
			return fmt.Errorf("latest account event before code delivery is not EmailChangeRequested")
		}
		code := regexp.MustCompile(`\b[0-9]{6}\b`).FindString(message.Body)
		for _, secret := range []string{"ordered-old@example.com", "ordered-new@example.com", code} {
			if bytes.Contains(record, []byte(secret)) {
				return fmt.Errorf("request event exposed %q before code delivery", secret)
			}
		}
		return nil
	}
	flow, err := runtime.EmailChange.Start(testContext(t), account.ID, "the delivery ordering password", "ordered-new@example.com")
	if err != nil {
		t.Fatal(err)
	}
	if !requestInspected {
		t.Fatal("code delivery did not inspect its preceding audit event")
	}
	code := regexp.MustCompile(`\b[0-9]{6}\b`).FindString(sender.last().Body)
	if err := runtime.EmailChange.Verify(testContext(t), account.ID, flow, code); err != nil {
		t.Fatal(err)
	}
	var mutationInspected bool
	sender.inspect = func(message email.Message) error {
		if message.Subject != "Your Authling email address changed" {
			return nil
		}
		mutationInspected = true
		if !runtime.Accounts.HasEmail("ordered-new@example.com") || runtime.Accounts.HasEmail("ordered-old@example.com") {
			return fmt.Errorf("identity mutation was not projected before old-address notification")
		}
		event, _ := lastAccountEvent(t, runtime, account.ID)
		if event.GetEmailChanged() == nil {
			return fmt.Errorf("latest account event before old-address notification is not EmailChanged")
		}
		return nil
	}
	if _, err := runtime.EmailChange.Complete(testContext(t), account.ID, flow); err != nil {
		t.Fatal(err)
	}
	if !mutationInspected {
		t.Fatal("old-address notification did not inspect its preceding identity mutation")
	}
}

func TestEmailChangeRuntimeStateDoesNotExposeIdentityOrVerificationMaterial(t *testing.T) {
	sender := &capturingSender{}
	runtime, cancel, runErrors := startTestRuntime(t, embeddedTestConfig(t), sender)
	defer stopTestRuntime(t, runtime, cancel, runErrors)
	account, err := runtime.Accounts.CreateLocal(testContext(t), "sealed-old@example.com", "the runtime secrecy password")
	if err != nil {
		t.Fatal(err)
	}
	flow, err := runtime.EmailChange.Start(testContext(t), account.ID, "the runtime secrecy password", "sealed-new@example.com")
	if err != nil {
		t.Fatal(err)
	}
	code := regexp.MustCompile(`\b[0-9]{6}\b`).FindString(sender.last().Body)
	js, err := jetstream.New(runtime.connection.NATS)
	if err != nil {
		t.Fatal(err)
	}
	stores, err := storage.OpenStores(testContext(t), js, 1)
	if err != nil {
		t.Fatal(err)
	}
	keys, err := stores.RuntimeState.Keys(testContext(t))
	if err != nil {
		t.Fatal(err)
	}
	secrets := [][]byte{[]byte("sealed-old@example.com"), []byte("sealed-new@example.com"), []byte(account.ID), []byte(flow), []byte(code)}
	for _, key := range keys {
		for _, secret := range secrets {
			if bytes.Contains([]byte(key), secret) {
				t.Fatalf("runtime key %q exposes sensitive workflow material", key)
			}
		}
		entry, err := stores.RuntimeState.Get(testContext(t), key)
		if err != nil {
			t.Fatal(err)
		}
		for _, secret := range secrets {
			if bytes.Contains(entry.Value(), secret) {
				t.Fatalf("runtime value for %q exposes sensitive workflow material", key)
			}
		}
	}
}

func TestLoginThrottlesAfterTenFailedAttempts(t *testing.T) {
	sender := &capturingSender{}
	runtime, cancel, runErrors := startTestRuntime(t, embeddedTestConfig(t), sender)
	defer stopTestRuntime(t, runtime, cancel, runErrors)
	flow, err := runtime.Registration.Start(testContext(t), "limited@example.com")
	if err != nil {
		t.Fatal(err)
	}
	code := regexp.MustCompile(`\b[0-9]{6}\b`).FindString(sender.last().Body)
	if err := runtime.Registration.Verify(testContext(t), flow, code); err != nil {
		t.Fatal(err)
	}
	if _, err := runtime.Registration.Complete(testContext(t), flow, "a sufficiently long throttle password"); err != nil {
		t.Fatal(err)
	}
	for range 10 {
		if _, err := runtime.Authentication.Login(testContext(t), "limited@example.com", "wrong password"); !errors.Is(err, accounts.ErrInvalidCredentials) {
			t.Fatalf("failed login error = %v, want ErrInvalidCredentials", err)
		}
	}
	if _, err := runtime.Authentication.Login(testContext(t), "limited@example.com", "a sufficiently long throttle password"); !errors.Is(err, accounts.ErrInvalidCredentials) {
		t.Fatalf("throttled valid login error = %v, want ErrInvalidCredentials", err)
	}
}

func TestRegistrationExhaustsFlowAfterFiveWrongCodes(t *testing.T) {
	sender := &capturingSender{}
	runtime, cancel, runErrors := startTestRuntime(t, embeddedTestConfig(t), sender)
	defer stopTestRuntime(t, runtime, cancel, runErrors)
	flow, err := runtime.Registration.Start(testContext(t), "attempts@example.com")
	if err != nil {
		t.Fatal(err)
	}
	code := regexp.MustCompile(`\b[0-9]{6}\b`).FindString(sender.last().Body)
	wrong := "000000"
	if code == wrong {
		wrong = "999999"
	}
	for range 5 {
		if err := runtime.Registration.Verify(testContext(t), flow, wrong); !errors.Is(err, registration.ErrInvalidCode) {
			t.Fatalf("wrong-code error = %v", err)
		}
	}
	if err := runtime.Registration.Verify(testContext(t), flow, code); !errors.Is(err, registration.ErrInvalidCode) {
		t.Fatalf("exhausted flow error = %v", err)
	}
	if runtime.Accounts.Count() != 0 {
		t.Fatal("exhausted flow created an account")
	}
}

func TestConcurrentVerifiedFlowsCannotClaimSameEmailTwice(t *testing.T) {
	sender := &capturingSender{}
	runtime, cancel, runErrors := startTestRuntime(t, embeddedTestConfig(t), sender)
	defer stopTestRuntime(t, runtime, cancel, runErrors)

	flows := make([]string, 2)
	for i := range flows {
		flow, err := runtime.Registration.Start(testContext(t), "race@example.com")
		if err != nil {
			t.Fatalf("start flow %d: %v", i, err)
		}
		flows[i] = flow
	}
	messages := sender.all()
	for i, flow := range flows {
		code := regexp.MustCompile(`\b[0-9]{6}\b`).FindString(messages[i].Body)
		if err := runtime.Registration.Verify(testContext(t), flow, code); err != nil {
			t.Fatalf("verify flow %d: %v", i, err)
		}
	}

	start := make(chan struct{})
	errorsByFlow := make(chan error, 2)
	for _, flow := range flows {
		go func() {
			<-start
			_, err := runtime.Registration.Complete(testContext(t), flow, "a sufficiently long race password")
			errorsByFlow <- err
		}()
	}
	close(start)
	var successes, claimed int
	for range 2 {
		err := <-errorsByFlow
		switch {
		case err == nil:
			successes++
		case errors.Is(err, accounts.ErrEmailClaimed):
			claimed++
		default:
			t.Fatalf("concurrent completion error = %v", err)
		}
	}
	if successes != 1 || claimed != 1 || runtime.Accounts.Count() != 1 {
		t.Fatalf("successes=%d claimed=%d accounts=%d, want 1/1/1", successes, claimed, runtime.Accounts.Count())
	}
}

func TestVerifiedFlowAllowsOnlyOneConcurrentCompletion(t *testing.T) {
	sender := &capturingSender{}
	runtime, cancel, runErrors := startTestRuntime(t, embeddedTestConfig(t), sender)
	defer stopTestRuntime(t, runtime, cancel, runErrors)
	flow, err := runtime.Registration.Start(testContext(t), "single-flow@example.com")
	if err != nil {
		t.Fatal(err)
	}
	code := regexp.MustCompile(`\b[0-9]{6}\b`).FindString(sender.last().Body)
	if err := runtime.Registration.Verify(testContext(t), flow, code); err != nil {
		t.Fatal(err)
	}

	start := make(chan struct{})
	results := make(chan error, 2)
	for range 2 {
		go func() {
			<-start
			_, err := runtime.Registration.Complete(testContext(t), flow, "one deliberately long completion password")
			results <- err
		}()
	}
	close(start)
	var successes, rejected int
	for range 2 {
		err := <-results
		if err == nil {
			successes++
		} else if errors.Is(err, registration.ErrInvalidFlow) {
			rejected++
		} else {
			t.Fatalf("completion error = %v", err)
		}
	}
	if successes != 1 || rejected != 1 || runtime.Accounts.Count() != 1 {
		t.Fatalf("successes=%d rejected=%d accounts=%d", successes, rejected, runtime.Accounts.Count())
	}
}

func embeddedTestConfig(t *testing.T) config.Config {
	t.Helper()
	return config.Config{
		Site: config.SiteConfig{Name: "Authling"},
		NATS: config.NATSConfig{
			Embedded: config.EmbeddedNATSConfig{
				Enabled: true,
				DataDir: t.TempDir(),
			},
		},
	}
}

func startTestRuntime(
	t *testing.T,
	cfg config.Config,
	senders ...email.Sender,
) (*Runtime, context.CancelFunc, <-chan error) {
	t.Helper()
	if len(senders) == 0 {
		return startTestRuntimeWithOptions(t, cfg, nil, nil)
	}
	return startTestRuntimeWithOptions(t, cfg, senders[0], nil)
}

func startTestRuntimeWithOptions(
	t *testing.T,
	cfg config.Config,
	sender email.Sender,
	emailChangeOptions []emailchange.Option,
) (*Runtime, context.CancelFunc, <-chan error) {
	t.Helper()
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	var runtime *Runtime
	var err error
	if sender == nil {
		runtime, err = New(testContext(t), cfg, logger)
	} else {
		runtime, err = newRuntimeWithEmailChangeOptions(testContext(t), cfg, logger, sender, emailChangeOptions...)
	}
	if err != nil {
		t.Fatalf("create runtime: %v", err)
	}
	// These workflow tests inject the mail acceptance boundary directly. This
	// permits deterministic acceptance failures and commit interleavings. Queue
	// transport, restart, privacy, and retry behavior use production wiring in
	// mail_jobs_test.go.
	if sender != nil {
		js, openErr := jetstream.New(runtime.connection.NATS)
		if openErr != nil {
			t.Fatal(openErr)
		}
		stores, openErr := storage.OpenStores(t.Context(), js, 1)
		if openErr != nil {
			t.Fatal(openErr)
		}
		key, openErr := keyvault.New(stores.Keys).WorkflowKey(t.Context())
		if openErr != nil {
			t.Fatal(openErr)
		}
		runtime.Registration = registration.New(stores.RuntimeState, key, sender, runtime.Accounts, runtime.SiteSettings)
		runtime.PasswordReset = passwordreset.New(stores.RuntimeState, key, sender, runtime.Accounts, runtime.SiteSettings)
		runtime.EmailChange = emailchange.New(stores.RuntimeState, key, sender, runtime.Accounts, runtime.Authentication, runtime.SiteSettings, emailChangeOptions...)
		clear(key)
	}
	runContext, cancel := context.WithCancel(context.Background())
	runErrors := make(chan error, 1)
	go func() {
		runErrors <- runtime.Run(runContext)
	}()
	if err := runtime.WaitReady(testContext(t)); err != nil {
		cancel()
		<-runErrors
		runtime.Close()
		t.Fatalf("wait for runtime readiness: %v", err)
	}
	return runtime, cancel, runErrors
}

func startTestRuntimeWithIssuerOptions(t *testing.T, cfg config.Config, issuerOptions ...issuer.Option) (*Runtime, context.CancelFunc, <-chan error) {
	t.Helper()
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	runtime, err := newRuntimeWithIssuerOptions(testContext(t), cfg, logger, &capturingSender{}, issuerOptions...)
	if err != nil {
		t.Fatalf("create runtime: %v", err)
	}
	runContext, cancel := context.WithCancel(context.Background())
	runErrors := make(chan error, 1)
	go func() { runErrors <- runtime.Run(runContext) }()
	if err := runtime.WaitReady(testContext(t)); err != nil {
		cancel()
		<-runErrors
		runtime.Close()
		t.Fatalf("wait for runtime readiness: %v", err)
	}
	return runtime, cancel, runErrors
}

type capturingSender struct {
	mu       sync.Mutex
	messages []email.Message
}

type failingNotificationSender struct{ capturingSender }

type failingFirstEmailChangeCodeSender struct {
	capturingSender
	failed bool
}

type inspectingSender struct {
	capturingSender
	inspect func(email.Message) error
}

func (s *inspectingSender) SendContext(ctx context.Context, message email.Message) error {
	if s.inspect != nil {
		if err := s.inspect(message); err != nil {
			return err
		}
	}
	return s.capturingSender.SendContext(ctx, message)
}

type crashAfterCommitSender struct {
	capturingSender
	notificationStarted chan struct{}
	releaseNotification chan struct{}
	startOnce           sync.Once
}

func newCrashAfterCommitSender() *crashAfterCommitSender {
	return &crashAfterCommitSender{notificationStarted: make(chan struct{}), releaseNotification: make(chan struct{})}
}

func (s *crashAfterCommitSender) SendContext(ctx context.Context, message email.Message) error {
	if message.Subject == "Your Authling email address changed" {
		s.startOnce.Do(func() { close(s.notificationStarted) })
		select {
		case <-s.releaseNotification:
			return errors.New("simulated process loss after identity commit")
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	return s.capturingSender.SendContext(ctx, message)
}

type mutableClock struct {
	mu  sync.Mutex
	now time.Time
}

func (c *mutableClock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.now
}

func (c *mutableClock) Advance(duration time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.now = c.now.Add(duration)
}

type blockingNotificationSender struct {
	capturingSender
	notificationStarted chan struct{}
	releaseNotification chan struct{}
	startOnce           sync.Once
}

func newBlockingNotificationSender() *blockingNotificationSender {
	return &blockingNotificationSender{notificationStarted: make(chan struct{}), releaseNotification: make(chan struct{})}
}

func (s *blockingNotificationSender) SendContext(ctx context.Context, message email.Message) error {
	if message.Subject == "Your Authling email address changed" {
		s.startOnce.Do(func() { close(s.notificationStarted) })
		select {
		case <-s.releaseNotification:
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	return s.capturingSender.SendContext(ctx, message)
}

func (s *failingFirstEmailChangeCodeSender) SendContext(ctx context.Context, message email.Message) error {
	s.mu.Lock()
	if message.Subject == "Your Authling email change code" && !s.failed {
		s.failed = true
		s.mu.Unlock()
		return errors.New("email change code delivery failed")
	}
	s.mu.Unlock()
	return s.capturingSender.SendContext(ctx, message)
}

func (s *failingNotificationSender) SendContext(ctx context.Context, message email.Message) error {
	if message.Subject == "Your Authling email address changed" {
		return errors.New("notification delivery failed")
	}
	return s.capturingSender.SendContext(ctx, message)
}

func (s *capturingSender) SendContext(_ context.Context, message email.Message) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.messages = append(s.messages, message)
	return nil
}
func (s *capturingSender) last() email.Message {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.messages[len(s.messages)-1]
}
func (s *capturingSender) count() int { s.mu.Lock(); defer s.mu.Unlock(); return len(s.messages) }
func (s *capturingSender) all() []email.Message {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]email.Message(nil), s.messages...)
}

func stopTestRuntime(
	t *testing.T,
	runtime *Runtime,
	cancel context.CancelFunc,
	runErrors <-chan error,
) {
	t.Helper()
	cancel()
	select {
	case err := <-runErrors:
		if !errors.Is(err, context.Canceled) {
			t.Errorf("runtime shutdown error = %v, want context cancellation", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("runtime did not stop")
	}
	if err := runtime.Close(); err != nil {
		t.Fatalf("close runtime: %v", err)
	}
}

func testContext(t *testing.T) context.Context {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	t.Cleanup(cancel)
	return ctx
}

func lastAccountEvent(t *testing.T, runtime *Runtime, accountID string) (*corev1.Event, []byte) {
	t.Helper()
	js, err := runtime.connection.NATS.JetStream()
	if err != nil {
		t.Fatal(err)
	}
	subject, err := evtstream.AccountSubject(accountID)
	if err != nil {
		t.Fatal(err)
	}
	record, err := js.GetLastMsg(storage.EventStreamName, subject)
	if err != nil {
		t.Fatal(err)
	}
	decoded, err := evtstream.Decode(record.Data)
	if err != nil {
		t.Fatal(err)
	}
	return decoded.Event, record.Data
}

func eventCount(t *testing.T, runtime *Runtime) uint64 {
	t.Helper()
	js, err := runtime.connection.NATS.JetStream()
	if err != nil {
		t.Fatal(err)
	}
	info, err := js.StreamInfo(storage.EventStreamName)
	if err != nil {
		t.Fatal(err)
	}
	return info.State.Msgs
}

// A stopped inventory used to cancel projectors without releasing Serve's
// readiness wait, hiding the underlying NATS error until external cancellation.
func TestServeReturnsInventoryStartupFailure(t *testing.T) {
	for _, missingTier := range []bool{false, true} {
		t.Run(fmt.Sprintf("missing_tier=%v", missingTier), func(t *testing.T) {
			cfg := embeddedTestConfig(t)
			cfg.HTTP = config.HTTPConfig{BindAddress: "127.0.0.1:0", PublicURL: "http://localhost:8080"}
			logger := slog.New(slog.NewTextHandler(io.Discard, nil))
			runtime, err := New(testContext(t), cfg, logger)
			if err != nil {
				t.Fatal(err)
			}
			defer runtime.Close()
			js, err := jetstream.New(runtime.connection.NATS)
			if err != nil {
				t.Fatal(err)
			}
			stream, err := js.Stream(testContext(t), "KV_"+storage.RuntimeStateBucket)
			if err != nil {
				t.Fatal(err)
			}
			info, err := stream.Info(testContext(t))
			if err != nil {
				t.Fatal(err)
			}
			info.Config.MaxConsumers = 1
			if _, err := js.UpdateStream(testContext(t), info.Config); err != nil {
				t.Fatal(err)
			}
			if _, err := stream.CreateConsumer(testContext(t), jetstream.ConsumerConfig{Name: "occupy-quota", AckPolicy: jetstream.AckExplicitPolicy}); err != nil {
				t.Fatal(err)
			}
			if missingTier {
				runtime.Sessions = sessions.New(failingInventoryKV{}, make([]byte, 32), runtime.Accounts.AuthenticationVersion)
			}
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			done := make(chan error, 1)
			go func() { done <- serveRuntime(ctx, cfg, logger, runtime) }()
			select {
			case err := <-done:
				var apiErr nats.JetStreamError
				if !errors.As(err, &apiErr) {
					t.Fatalf("lost NATS API error: %v", err)
				}
				if missingTier && apiErr.APIError().ErrorCode != 10120 {
					t.Fatalf("NATS error code = %d", apiErr.APIError().ErrorCode)
				}
				if missingTier && !strings.Contains(err.Error(), "R1 tier") {
					t.Fatalf("missing quota hint: %v", err)
				}
				if !missingTier && !strings.Contains(err.Error(), "maximum consumers limit reached") {
					t.Fatalf("lost consumer limit error: %v", err)
				}
				if !strings.Contains(err.Error(), "watch browser sessions") {
					t.Fatalf("lost inventory context: %v", err)
				}
			case <-time.After(3 * time.Second):
				cancel()
				err := <-done
				t.Fatalf("startup waited for external cancellation: %v", err)
			}
		})
	}
}

// Missing R1 tiers on an R3 deployment produce this server API error. Inject
// only Watch's failure; run the real inventory and projection lifecycles.
type failingInventoryKV struct{ storage.KeyValue }

func (failingInventoryKV) Watch(context.Context, string, ...jetstream.WatchOpt) (jetstream.KeyWatcher, error) {
	return nil, &nats.APIError{Code: 400, ErrorCode: 10120, Description: "no JetStream default or applicable tiered limit present"}
}

func TestGrantKeyLossFailsClosedAndAllowsRevocation(t *testing.T) {
	runtime, cancel, errs := startTestRuntime(t, embeddedTestConfig(t))
	defer stopTestRuntime(t, runtime, cancel, errs)
	account, err := runtime.Accounts.CreateLocal(testContext(t), "grant@example.com", "a deliberately uncommon password")
	if err != nil {
		t.Fatal(err)
	}
	grant, err := runtime.Authorizations.Authorize(testContext(t), account.ID, authorizations.Client{ID: "client-one", Name: "Client One", Host: "client.example"}, []string{"openid"}, "")
	if err != nil {
		t.Fatal(err)
	}
	event, _ := lastAccountEvent(t, runtime, account.ID)
	// Key loss must fail closed for reads and automatic consent, but must not block revocation.
	js, _, err := storage.Open(testContext(t), runtime.connection.NATS, 1)
	if err != nil {
		t.Fatal(err)
	}
	stores, err := storage.OpenStores(testContext(t), js, 1)
	if err != nil {
		t.Fatal(err)
	}
	if err := stores.Keys.Purge(testContext(t), event.GetOidcGrantAuthorized().GetUserKeyRef()); err != nil {
		t.Fatal(err)
	}
	if _, covered, err := runtime.Authorizations.CoveringGrant(testContext(t), account.ID, "client-one", []string{"openid"}, ""); err == nil || covered {
		t.Fatal("automatic consent accepted missing metadata key")
	}
	if _, err := runtime.Authorizations.List(testContext(t), account.ID); err == nil {
		t.Fatal("listed protected metadata after key loss")
	}
	if err := runtime.Authorizations.Revoke(testContext(t), account.ID, grant.ID); err != nil {
		t.Fatalf("revoke after metadata key loss: %v", err)
	}
}

func TestOIDCFreshnessEnforcedAcrossHTTPAndRestart(t *testing.T) {
	cfg := embeddedTestConfig(t)
	cfg.HTTP = config.HTTPConfig{BindAddress: "127.0.0.1:8080", PublicURL: "http://localhost:8080"}
	cfg.OIDC.Clients = []config.OIDCClientConfig{{ID: "test-client", Name: "Test Client", RedirectURIs: []string{"http://localhost:9999/callback"}}}
	runtime, cancel, runErrors := startTestRuntime(t, cfg)
	account, err := runtime.Accounts.CreateLocal(t.Context(), "oidc@example.com", "a deliberately uncommon password")
	if err != nil {
		t.Fatal(err)
	}
	// This session was authenticated ten minutes ago, even though it was just created.
	oldTime := time.Now().UTC().Add(-10 * time.Minute)
	token, _, err := runtime.Sessions.CreateAtAuthenticationVersion(t.Context(), account.ID, account.AuthenticationVersion, oldTime)
	if err != nil {
		t.Fatal(err)
	}
	cookie := &http.Cookie{Name: "authling_session", Value: token}
	handlerFor := func() http.Handler {
		return web.Handler(web.Dependencies{Accounts: runtime.Accounts, Authentication: runtime.Authentication, Sessions: runtime.Sessions, Authorizations: runtime.Authorizations, OIDC: runtime.OIDC, PublicURL: cfg.HTTP.PublicURL})
	}
	handler := handlerFor()
	start := func(parameters url.Values) string {
		t.Helper()
		query := url.Values{"client_id": {"test-client"}, "redirect_uri": {"http://localhost:9999/callback"}, "response_type": {"code"}, "scope": {"openid"}, "code_challenge": {"7w_YNF9DSfIdPf_pRjSq646_kPr-2-o9NAl16JGghdM"}, "code_challenge_method": {"S256"}}
		for key, values := range parameters {
			query[key] = values
		}
		response := requestHandler(t, handler, http.MethodGet, "/oauth/authorize?"+query.Encode(), "", cookie)
		location := response.Header().Get("Location")
		if !strings.HasPrefix(location, "/oidc/consent?id=") {
			t.Fatalf("start status %d, location %q", response.Code, location)
		}
		return location
	}
	forced := start(url.Values{"prompt": {"login consent"}})
	// Both the pending request constraints and session evidence survive restart.
	stopTestRuntime(t, runtime, cancel, runErrors)
	runtime, cancel, runErrors = startTestRuntime(t, cfg)
	defer stopTestRuntime(t, runtime, cancel, runErrors)
	handler = handlerFor()
	for _, path := range []string{forced, start(url.Values{"max_age": {"0"}}), start(url.Values{"max_age": {"60"}})} {
		parsed, _ := url.Parse(path)
		id := parsed.Query().Get("id")
		for _, method := range []string{http.MethodGet, http.MethodPost} {
			target, body := path, ""
			if method == http.MethodPost {
				target = "/oidc/consent"
				body = url.Values{"id": {id}, "decision": {"allow"}, "consent_version": {"4"}}.Encode()
			}
			response := requestHandler(t, handler, method, target, body, cookie)
			if response.Code != http.StatusSeeOther || response.Header().Get("Location") != "/login?id="+id {
				t.Fatalf("%s stale consent = %d %q", method, response.Code, response.Header().Get("Location"))
			}
		}
	}
	grants, err := runtime.Authorizations.List(t.Context(), account.ID)
	if err != nil || len(grants) != 0 {
		t.Fatalf("stale approval created grants: %d, %v", len(grants), err)
	}
	recentEnough := start(url.Values{"max_age": {"3600"}})
	if response := requestHandler(t, handler, http.MethodGet, recentEnough, "", cookie); response.Code != http.StatusOK {
		t.Fatalf("valid existing session = %d", response.Code)
	}
	parsed, _ := url.Parse(recentEnough)
	approved := requestHandler(t, handler, http.MethodPost, "/oidc/consent", url.Values{"id": {parsed.Query().Get("id")}, "decision": {"allow"}, "consent_version": {"4"}}.Encode(), cookie)
	callback := requestHandler(t, handler, http.MethodGet, approved.Header().Get("Location"), "", cookie)
	redirect, _ := url.Parse(callback.Header().Get("Location"))
	tokens := issueOIDCTokens(t, handler, redirect.Query().Get("code"), strings.Repeat("v", 43))
	claims := verifyIDToken(t, runtime, tokens.IDToken)
	if claims["auth_time"] != float64(oldTime.Unix()) {
		t.Fatalf("auth_time = %v, want %d", claims["auth_time"], oldTime.Unix())
	}
	// A durable grant cannot bypass forced login either.
	if response := requestHandler(t, handler, http.MethodGet, forced, "", cookie); !strings.HasPrefix(response.Header().Get("Location"), "/login?id=") {
		t.Fatalf("grant bypassed login: %d", response.Code)
	}
	parsed, _ = url.Parse(forced)
	id := parsed.Query().Get("id")
	failed := requestHandler(t, handler, http.MethodPost, "/login", url.Values{"email": {"oidc@example.com"}, "password": {"wrong"}, "oidc_request": {id}}.Encode(), cookie)
	if failed.Code != http.StatusUnprocessableEntity || len(failed.Result().Cookies()) != 0 {
		t.Fatal("failed login issued session")
	}
	login := requestHandler(t, handler, http.MethodPost, "/login", url.Values{"email": {"oidc@example.com"}, "password": {"a deliberately uncommon password"}, "oidc_request": {id}}.Encode(), cookie)
	if login.Code != http.StatusSeeOther || len(login.Result().Cookies()) != 1 {
		t.Fatalf("fresh login = %d", login.Code)
	}
	cookie = login.Result().Cookies()[0]
	if response := requestHandler(t, handler, http.MethodGet, forced, "", cookie); response.Code != http.StatusOK {
		t.Fatalf("fresh login lost forced consent: %d", response.Code)
	}
}

func TestEmailChangeSessionPreservesAuthenticationTime(t *testing.T) {
	cfg := embeddedTestConfig(t)
	cfg.HTTP = config.HTTPConfig{BindAddress: "127.0.0.1:8080", PublicURL: "http://localhost:8080"}
	sender := &capturingSender{}
	runtime, cancel, runErrors := startTestRuntime(t, cfg, sender)
	defer stopTestRuntime(t, runtime, cancel, runErrors)
	account, err := runtime.Accounts.CreateLocal(t.Context(), "before@example.com", "the original uncommon password")
	if err != nil {
		t.Fatal(err)
	}
	at := time.Now().UTC().Add(-10 * time.Minute)
	token, _, err := runtime.Sessions.CreateAtAuthenticationVersion(t.Context(), account.ID, account.AuthenticationVersion, at)
	if err != nil {
		t.Fatal(err)
	}
	flow, err := runtime.EmailChange.Start(t.Context(), account.ID, "the original uncommon password", "after@example.com")
	if err != nil {
		t.Fatal(err)
	}
	code := regexp.MustCompile(`\b[0-9]{6}\b`).FindString(sender.last().Body)
	if err := runtime.EmailChange.Verify(t.Context(), account.ID, flow, code); err != nil {
		t.Fatal(err)
	}
	handler := web.Handler(web.Dependencies{Accounts: runtime.Accounts, Sessions: runtime.Sessions, EmailChange: runtime.EmailChange, PublicURL: cfg.HTTP.PublicURL})
	response := requestHandler(t, handler, http.MethodPost, "/account/email/complete", url.Values{"flow": {flow}}.Encode(), &http.Cookie{Name: "authling_session", Value: token})
	if response.Code != http.StatusSeeOther || len(response.Result().Cookies()) != 1 {
		t.Fatalf("complete status %d", response.Code)
	}
	state, err := runtime.Sessions.Validate(t.Context(), response.Result().Cookies()[0].Value)
	if err != nil || !state.AuthenticatedAt.Equal(at) || !state.CreatedAt.After(at) {
		t.Fatalf("replacement authentication time = %v, %v", state.AuthenticatedAt, err)
	}
}

func TestTransactionalEmailsUseConfiguredSiteName(t *testing.T) {
	cfg := embeddedTestConfig(t)
	cfg.Site.Name = "chatto.id"
	sender := &capturingSender{}
	runtime, cancel, runErrors := startTestRuntime(t, cfg, sender)
	defer stopTestRuntime(t, runtime, cancel, runErrors)
	check := func(suffix string) {
		t.Helper()
		message := sender.last()
		if message.Subject != "Your chatto.id "+suffix || !strings.Contains(message.Body, "chatto.id") || strings.Contains(message.Body, "Authling") {
			t.Fatal("transactional email does not use configured site identity")
		}
	}
	if _, err := runtime.Registration.Start(testContext(t), "signup@example.invalid"); err != nil {
		t.Fatal(err)
	}
	check("verification code")
	if _, err := runtime.PasswordReset.Start(testContext(t), "absent@example.invalid"); err != nil {
		t.Fatal(err)
	}
	check("password reset code")
	account, err := runtime.Accounts.CreateLocal(testContext(t), "before@example.invalid", "an uncommon and long password")
	if err != nil {
		t.Fatal(err)
	}
	flow, err := runtime.EmailChange.Start(testContext(t), account.ID, "an uncommon and long password", "after@example.invalid")
	if err != nil {
		t.Fatal(err)
	}
	check("email change code")
	code := regexp.MustCompile(`\b[0-9]{6}\b`).FindString(sender.last().Body)
	if err := runtime.EmailChange.Verify(testContext(t), account.ID, flow, code); err != nil {
		t.Fatal(err)
	}
	if _, err := runtime.EmailChange.Complete(testContext(t), account.ID, flow); err != nil {
		t.Fatal(err)
	}
	check("email address changed")
}

func TestConfidentialClientOptionalPKCEAndDowngradeProtection(t *testing.T) {
	cfg := embeddedTestConfig(t)
	cfg.HTTP = config.HTTPConfig{BindAddress: "127.0.0.1:8080", PublicURL: "http://localhost:8080"}
	optional := false
	secret := strings.Repeat("s", 32) + " +&%:"
	cfg.OIDC.Clients = []config.OIDCClientConfig{{ID: "test-client", Name: "Test Client", Secret: secret, RequirePKCE: &optional, RedirectURIs: []string{"http://localhost:9999/callback"}}}
	cfg.OIDC.Clients = append(cfg.OIDC.Clients,
		config.OIDCClientConfig{ID: "default-confidential", Name: "Default Confidential", Secret: secret, RedirectURIs: []string{"http://localhost:9999/callback"}},
		config.OIDCClientConfig{ID: "public-client", Name: "Public Client", RedirectURIs: []string{"http://localhost:9999/callback"}},
	)
	runtime, cancel, runErrors := startTestRuntime(t, cfg)
	defer stopTestRuntime(t, runtime, cancel, runErrors)
	if _, err := runtime.Accounts.CreateLocal(testContext(t), "oidc@example.com", "a deliberately uncommon password"); err != nil {
		t.Fatal(err)
	}
	handler := web.Handler(web.Dependencies{Accounts: runtime.Accounts, Authentication: runtime.Authentication, Registration: runtime.Registration, Sessions: runtime.Sessions, Authorizations: runtime.Authorizations, OIDC: runtime.OIDC, PublicURL: cfg.HTTP.PublicURLOrDefault()})

	for _, id := range []string{"default-confidential", "public-client"} {
		query := url.Values{"client_id": {id}, "redirect_uri": {"http://localhost:9999/callback"}, "response_type": {"code"}, "scope": {"openid"}}
		response := requestHandler(t, handler, http.MethodGet, "http://localhost:8080/oauth/authorize?"+query.Encode(), "", nil)
		location, err := url.Parse(response.Header().Get("Location"))
		if err != nil || response.Code != http.StatusFound || location.Query().Get("error") != "invalid_request" {
			t.Fatal("client without an exception bypassed PKCE")
		}
	}
	for _, method := range []string{"basic", "post"} {
		exchange := func(code, verifier, credential string) *httptest.ResponseRecorder {
			t.Helper()
			form := url.Values{"grant_type": {"authorization_code"}, "redirect_uri": {"http://localhost:9999/callback"}, "code": {code}}
			if verifier != "" {
				form.Set("code_verifier", verifier)
			}
			if method == "post" {
				form.Set("client_id", "test-client")
				form.Set("client_secret", credential)
			}
			req := httptest.NewRequest(http.MethodPost, "http://localhost:8080/oauth/token", strings.NewReader(form.Encode()))
			req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
			if method == "basic" {
				req.SetBasicAuth("test-client", url.QueryEscape(credential))
			}
			res := httptest.NewRecorder()
			handler.ServeHTTP(res, req)
			return res
		}
		for _, tc := range []struct {
			name, challenge, verifier, credential string
			ok                                    bool
		}{
			{"without PKCE", "", "", secret, true},
			{"empty secret", "", "", "", false},
			{"wrong secret", "", "", "incorrect", false},
			{"unexpected verifier", "", strings.Repeat("v", 43), secret, false},
			{"missing verifier", strings.Repeat("v", 43), "", secret, false},
			{"wrong verifier", strings.Repeat("v", 43), strings.Repeat("w", 43), secret, false},
			{"correct verifier", strings.Repeat("v", 43), strings.Repeat("v", 43), secret, true},
		} {
			t.Run(method+"/"+tc.name, func(t *testing.T) {
				code := completeAuthorization(t, handler, tc.challenge, nil)
				response := exchange(code, tc.verifier, tc.credential)
				if (response.Code == http.StatusOK) != tc.ok {
					t.Fatalf("unexpected token HTTP status: %d", response.Code)
				}
				if !tc.ok {
					if response.Code != http.StatusBadRequest && response.Code != http.StatusUnauthorized {
						t.Fatalf("expected protocol rejection, got %d", response.Code)
					}
					var body struct {
						Error string `json:"error"`
					}
					if err := json.Unmarshal(response.Body.Bytes(), &body); err != nil || body.Error == "" {
						t.Fatal("missing OAuth error response")
					}
					if (tc.name == "wrong secret" || tc.name == "empty secret") && body.Error != "invalid_client" {
						t.Fatalf("credential failure returned %q", body.Error)
					}
				}
				if tc.ok && exchange(code, tc.verifier, tc.credential).Code == http.StatusOK {
					t.Fatal("code reuse succeeded")
				}
			})
		}
	}
}

func TestDiscoveryReflectsUnregisteredClientAdmission(t *testing.T) {
	for _, enabled := range []bool{false, true} {
		t.Run(fmt.Sprint(enabled), func(t *testing.T) {
			cfg := embeddedTestConfig(t)
			cfg.OIDC.AllowUnregisteredClients = enabled
			cfg.HTTP = config.HTTPConfig{BindAddress: "127.0.0.1:8080", PublicURL: "http://localhost:8080"}
			runtime, cancel, runErrors := startTestRuntime(t, cfg)
			defer stopTestRuntime(t, runtime, cancel, runErrors)
			handler := web.Handler(web.Dependencies{OIDC: runtime.OIDC, PublicURL: cfg.HTTP.PublicURLOrDefault()})
			response := requestHandler(t, handler, http.MethodGet, "http://localhost:8080/.well-known/openid-configuration", "", nil)
			if response.Code != http.StatusOK {
				t.Fatalf("discovery status: %d", response.Code)
			}
			var metadata struct {
				CIMD    bool     `json:"client_id_metadata_document_supported"`
				Methods []string `json:"token_endpoint_auth_methods_supported"`
			}
			if err := json.Unmarshal(response.Body.Bytes(), &metadata); err != nil {
				t.Fatal(err)
			}
			if strings.Join(metadata.Methods, ",") != "none,client_secret_basic,client_secret_post" {
				t.Fatal("discovery does not advertise supported authentication methods")
			}
			if metadata.CIMD != enabled {
				t.Fatal("discovery differs from configured CIMD policy")
			}
		})
	}
}
