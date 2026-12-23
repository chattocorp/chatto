package app

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/chattocorp/chatto/authling/internal/authorizations"
	"github.com/chattocorp/chatto/authling/internal/config"
	"github.com/chattocorp/chatto/authling/internal/oidcprovider"
	"github.com/chattocorp/chatto/authling/internal/storage"
	"github.com/chattocorp/chatto/authling/internal/web"
	"github.com/nats-io/nats.go/jetstream"
	liboidc "github.com/zitadel/oidc/v3/pkg/oidc"
)

// TestOIDCRequestIDFromBeforeApprovalGetsNoCode covers a request that one
// browser starts and another person approves. The browser that started it knows
// the request id, but the code belongs to the person who approved.
func TestOIDCRequestIDFromBeforeApprovalGetsNoCode(t *testing.T) {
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

	callback := func(t *testing.T, target string, cookie *http.Cookie) string {
		t.Helper()
		location, _ := url.Parse(requestHandler(t, handler, http.MethodGet, target, "", cookie).Header().Get("Location"))
		return location.Query().Get("code")
	}

	for _, test := range []struct {
		name, clientID string
		approve        func(t *testing.T, link string) string
	}{
		{"consent button", "test-client", func(t *testing.T, link string) string {
			page := requestHandler(t, handler, http.MethodGet, link, "", cookie)
			if page.Code != http.StatusOK {
				t.Fatalf("consent page status = %d", page.Code)
			}
			form := url.Values{"id": {strings.TrimPrefix(link, "/oidc/consent?id=")}, "decision": {"allow"}, "consent_version": {strconv.FormatUint(uint64(authorizations.ConsentVersion), 10)}}
			return requestHandler(t, handler, http.MethodPost, "/oidc/consent", form.Encode(), cookie).Header().Get("Location")
		}},
		{"earlier approval", "test-client", func(t *testing.T, link string) string {
			return requestHandler(t, handler, http.MethodGet, link, "", cookie).Header().Get("Location")
		}},
		{"first-party client", "console", func(t *testing.T, link string) string {
			return requestHandler(t, handler, http.MethodGet, link, "", cookie).Header().Get("Location")
		}},
	} {
		t.Run(test.name, func(t *testing.T) {
			// Another browser starts the request and learns its id.
			query := url.Values{"client_id": {test.clientID}, "redirect_uri": {"http://localhost:9999/callback"}, "response_type": {"code"}, "scope": {"openid"}, "state": {"state-value"}, "code_challenge": {"7w_YNF9DSfIdPf_pRjSq646_kPr-2-o9NAl16JGghdM"}, "code_challenge_method": {"S256"}}
			link := requestHandler(t, handler, http.MethodGet, "/oauth/authorize?"+query.Encode(), "", nil).Header().Get("Location")
			if !strings.HasPrefix(link, "/oidc/consent?id=") {
				t.Fatalf("authorize location = %q", link)
			}
			early := strings.Replace(link, "/oidc/consent", "/oauth/authorize/callback", 1)
			if code := callback(t, early, nil); code != "" {
				t.Fatal("got a code before anybody approved")
			}
			link = requestHandler(t, handler, http.MethodGet, "/oauth/authorize?"+query.Encode(), "", nil).Header().Get("Location")
			early = strings.Replace(link, "/oidc/consent", "/oauth/authorize/callback", 1)

			approved := test.approve(t, link)
			if !strings.HasPrefix(approved, "/oauth/authorize/callback?") {
				t.Fatalf("approval location = %q", approved)
			}
			if code := callback(t, early, nil); code != "" {
				t.Error("the browser that only started the request got the code")
			}
			if code := callback(t, approved, cookie); code == "" {
				t.Error("the person who approved got no code")
			}
			if code := callback(t, early, nil); code != "" {
				t.Error("the browser that only started the request got the code after the sign-in was finished")
			}
		})
	}
}

// approvalBarrier holds reads until two approvals have read the same revision.
type approvalBarrier struct {
	storage.KeyValue
	reads sync.WaitGroup
}

func (b *approvalBarrier) Get(ctx context.Context, key string) (jetstream.KeyValueEntry, error) {
	entry, err := b.KeyValue.Get(ctx, key)
	b.reads.Done()
	b.reads.Wait()
	return entry, err
}

func TestOIDCConcurrentApprovalsIssueOneRequestID(t *testing.T) {
	cfg := embeddedTestConfig(t)
	cfg.OIDC.Clients = []config.OIDCClientConfig{{ID: "test-client", Name: "Test Client", RedirectURIs: []string{"http://localhost:9999/callback"}}}
	runtime, cancel, runErrors := startTestRuntime(t, cfg)
	defer stopTestRuntime(t, runtime, cancel, runErrors)
	js, _, err := storage.Open(t.Context(), runtime.connection.NATS, 1)
	if err != nil {
		t.Fatal(err)
	}
	stores, err := storage.OpenStores(t.Context(), js, 1)
	if err != nil {
		t.Fatal(err)
	}
	key := []byte(strings.Repeat("k", 32))
	pendingStorage := func(kv storage.KeyValue) *oidcprovider.Storage {
		return oidcprovider.NewStorage(kv, key, oidcprovider.NewResolver(cfg, nil), runtime.issuer, nil, nil, nil)
	}
	plain := pendingStorage(stores.RuntimeState)
	pending, err := plain.CreateAuthRequest(t.Context(), &liboidc.AuthRequest{
		ClientID: "test-client", RedirectURI: "http://localhost:9999/callback", ResponseType: liboidc.ResponseTypeCode, Scopes: []string{"openid"},
		CodeChallenge: "7w_YNF9DSfIdPf_pRjSq646_kPr-2-o9NAl16JGghdM", CodeChallengeMethod: liboidc.CodeChallengeMethodS256,
	}, "")
	if err != nil {
		t.Fatal(err)
	}

	barrier := &approvalBarrier{KeyValue: stores.RuntimeState}
	barrier.reads.Add(2)
	contended := pendingStorage(barrier)
	type result struct {
		id  string
		err error
	}
	results := make(chan result, 2)
	for _, accountID := range []string{"account-one", "account-two"} {
		go func() {
			id, err := contended.Authorize(t.Context(), pending.GetID(), accountID, time.Now(), "", "")
			results <- result{id, err}
		}()
	}
	approvedID := ""
	for range 2 {
		got := <-results
		if got.err != nil {
			if !errors.Is(got.err, jetstream.ErrKeyRevisionMismatch) || got.id != "" {
				t.Fatalf("losing approval returned ID %t, error %v", got.id != "", got.err)
			}
			continue
		}
		if approvedID != "" {
			t.Fatal("both approvals succeeded")
		}
		approvedID = got.id
	}
	if approvedID == "" || approvedID == pending.GetID() {
		t.Fatal("no approval issued a new request ID")
	}
	if approved, err := plain.AuthRequestByID(t.Context(), approvedID); err != nil || !approved.Done() {
		t.Fatalf("approved request is unavailable: %v", err)
	}
	if _, err := plain.AuthRequestByID(t.Context(), pending.GetID()); err == nil {
		t.Fatal("the first request ID still works")
	}
}
