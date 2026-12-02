package core

import (
	"context"
	"errors"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/nats-io/nats.go/jetstream"

	"github.com/chattocorp/chatto/pkg/ratelimit"
)

// assertLoginThrottled checks that a login is denied by the login-attempt
// limit.
func assertLoginThrottled(t *testing.T, err error) {
	t.Helper()
	var limited *RateLimitedError
	if !errors.As(err, &limited) || !errors.Is(err, ErrRateLimited) {
		t.Fatalf("login error = %v, want *RateLimitedError", err)
	}
	if limited.RetryAfter <= 0 {
		t.Fatalf("RetryAfter = %v, want positive", limited.RetryAfter)
	}
}

func TestLoginAttemptsAreLimitedPerIdentifier(t *testing.T) {
	core, _ := setupTestCore(t)
	ctx := testContext(t)
	user := mustCreateUser(t, ctx, core, SystemActorID, "throttled", "Throttled", "correct-password")
	if err := core.AddVerifiedEmailDirect(ctx, user.Id, "throttled@example.test"); err != nil {
		t.Fatalf("AddVerifiedEmailDirect: %v", err)
	}
	if _, err := core.GetUserByVerifiedEmail(ctx, "throttled@example.test"); err != nil {
		t.Fatalf("GetUserByVerifiedEmail: %v", err)
	}

	// Every attempt uses a unit, also a correct one.
	for i := range loginAttemptPolicy.Burst {
		password := "wrong-password"
		if i%3 == 0 {
			password = "correct-password"
		}
		_, _, err := core.VerifyPasswordWithAuthGeneration(ctx, "throttled", password)
		if errors.Is(err, ErrRateLimited) {
			t.Fatalf("attempt %d throttled before the burst ended", i+1)
		}
	}
	_, _, err := core.VerifyPasswordWithAuthGeneration(ctx, "throttled", "correct-password")
	assertLoginThrottled(t, err)
	// The identifier is normalized.
	_, _, err = core.VerifyPasswordWithAuthGeneration(ctx, " THROTTLED ", "correct-password")
	assertLoginThrottled(t, err)

	// The email address of the same account has its own limit. An exhausted
	// login name must not show which email addresses belong to its account.
	if _, _, err := core.VerifyPasswordWithAuthGeneration(ctx, "throttled@example.test", "wrong-password"); !errors.Is(err, ErrInvalidCredentials) {
		t.Fatalf("email of the throttled account = %v, want ErrInvalidCredentials", err)
	}
	if _, _, err := core.VerifyPasswordWithAuthGeneration(ctx, "throttled@example.test", "correct-password"); err != nil {
		t.Fatalf("correct login by email: %v", err)
	}
}

// An identifier without an account is limited exactly like an account, so
// the limit does not show whether an account exists.
func TestLoginAttemptsLimitUnknownIdentifiers(t *testing.T) {
	core, _ := setupTestCore(t)
	ctx := testContext(t)

	for i := range loginAttemptPolicy.Burst {
		_, _, err := core.VerifyPasswordWithAuthGeneration(ctx, "nobody", "wrong-password")
		if !errors.Is(err, ErrInvalidCredentials) {
			t.Fatalf("attempt %d = %v, want ErrInvalidCredentials", i+1, err)
		}
	}
	_, _, err := core.VerifyPasswordWithAuthGeneration(ctx, "nobody", "wrong-password")
	assertLoginThrottled(t, err)
}

// Concurrent requests must not check more passwords than the limit permits.
// A unit taken before the check makes this hold.
func TestConcurrentLoginAttemptsStayWithinTheLimit(t *testing.T) {
	core, _ := setupTestCore(t)
	ctx := testContext(t)
	mustCreateUser(t, ctx, core, SystemActorID, "target", "Target", "correct-password")

	const requests = 30
	var checked atomic.Int64
	var wg sync.WaitGroup
	for range requests {
		wg.Go(func() {
			_, _, err := core.VerifyPasswordWithAuthGeneration(ctx, "target", "wrong-password")
			switch {
			case errors.Is(err, ErrInvalidCredentials):
				checked.Add(1)
			case errors.Is(err, ErrRateLimited):
			default:
				t.Errorf("attempt error = %v", err)
			}
		})
	}
	wg.Wait()
	// Conflicting writes for one key also use the replica limit, so a herd of
	// concurrent requests can get fewer checks than the burst. It must never
	// get more.
	if got := checked.Load(); got < 1 || got > int64(loginAttemptPolicy.Burst) {
		t.Fatalf("%d passwords were checked, want 1 to %d", got, loginAttemptPolicy.Burst)
	}
}

// failingStore is a rate-limit store whose requests fail.
type failingStore struct{}

func (failingStore) Latest(context.Context, string) (jetstream.KeyValueEntry, error) {
	return nil, errors.New("storage unavailable")
}

func (failingStore) UpdateWithTTL(context.Context, string, []byte, uint64, time.Duration) (uint64, error) {
	return 0, errors.New("storage unavailable")
}

// A storage failure of the limit fails the login, but it is not a wrong
// password.
func TestLoginAttemptLimitStorageFailureIsNotInvalidCredentials(t *testing.T) {
	core, _ := setupTestCore(t)
	ctx := testContext(t)
	mustCreateUser(t, ctx, core, SystemActorID, "stored", "Stored", "correct-password")
	// Only request paths use the limiter, and no request runs yet, so this
	// replacement does not race with background work.
	core.rateLimiter = ratelimit.New(ratelimit.Options{Store: failingStore{}, KeyPrefix: rateLimitKeyPrefix},
		ratelimit.BucketSpec{Name: loginAttemptBucket, Policy: loginAttemptPolicy, Backend: ratelimit.Shared, ReplicaLimit: loginAttemptReplicaLimit},
	)

	_, _, err := core.VerifyPasswordWithAuthGeneration(ctx, "stored", "correct-password")
	if err == nil || errors.Is(err, ErrInvalidCredentials) || errors.Is(err, ErrRateLimited) {
		t.Fatalf("login with failing limit storage = %v, want a storage error", err)
	}
}

func TestAllowAuthRequestLimitsEachNetwork(t *testing.T) {
	core, _ := setupTestCore(t)
	ctx := testContext(t)

	for i := range authNetworkPolicy.Burst {
		if err := core.AllowAuthRequest(ctx, "192.0.2.1"); err != nil {
			t.Fatalf("request %d: %v", i+1, err)
		}
	}
	if err := core.AllowAuthRequest(ctx, "192.0.2.1"); !errors.Is(err, ErrRateLimited) {
		t.Fatalf("request after burst = %v, want ErrRateLimited", err)
	}
	if err := core.AllowAuthRequest(ctx, "192.0.2.2"); err != nil {
		t.Fatalf("other IPv4 address: %v", err)
	}
}

func TestClientNetwork(t *testing.T) {
	tests := []struct {
		address string
		want    string
	}{
		{"192.0.2.1", "192.0.2.1"},
		{"::ffff:192.0.2.1", "192.0.2.1"},
		{"2001:db8:1:2:3:4:5:6", "2001:db8:1:2::/64"},
		{"[2001:db8:1:2::9]", "2001:db8:1:2::/64"},
		{"fe80::1%eth0", "fe80::/64"},
		{"", "unknown"},
		{"not an address", "unknown"},
	}
	for _, test := range tests {
		if got := clientNetwork(test.address); got != test.want {
			t.Errorf("clientNetwork(%q) = %q, want %q", test.address, got, test.want)
		}
	}
}

// Rate-limit keys are HMACs, so no address or identifier reaches a key.
func TestRateLimitKeysContainNoIdentifiers(t *testing.T) {
	core, _ := setupTestCore(t)
	for _, key := range []string{
		core.rateLimitHash(authNetworkBucket, clientNetwork("192.0.2.1")),
		core.loginAttemptKey("someone@example.test"),
	} {
		if strings.Contains(key, "192") || strings.Contains(key, "someone") || len(key) != 64 {
			t.Fatalf("key %q is not an opaque HMAC", key)
		}
	}
	if core.rateLimitHash(authNetworkBucket, "same") == core.loginAttemptKey("same") {
		t.Fatal("buckets share one key space")
	}
}
