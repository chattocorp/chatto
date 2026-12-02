package core

import (
	"context"
	"errors"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/nats-io/nats.go/jetstream"
	promtestutil "github.com/prometheus/client_golang/prometheus/testutil"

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

const (
	attackerAddress = "198.51.100.7"
	ownerAddress    = "203.0.113.9"
)

func TestLoginAttemptsAreLimitedPerIdentifierAndNetwork(t *testing.T) {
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
	for i := range loginAttemptNetworkPolicy.Burst {
		password := "wrong-password"
		if i%3 == 0 {
			password = "correct-password"
		}
		_, _, err := core.LoginWithPassword(ctx, "throttled", password, attackerAddress)
		if errors.Is(err, ErrRateLimited) {
			t.Fatalf("attempt %d throttled before the burst ended", i+1)
		}
	}
	_, _, err := core.LoginWithPassword(ctx, "throttled", "correct-password", attackerAddress)
	assertLoginThrottled(t, err)
	// The identifier is normalized.
	_, _, err = core.LoginWithPassword(ctx, " THROTTLED ", "correct-password", attackerAddress)
	assertLoginThrottled(t, err)

	// One network cannot throttle the identifier for the owner's network.
	if _, _, err := core.LoginWithPassword(ctx, "throttled", "correct-password", ownerAddress); err != nil {
		t.Fatalf("owner login from another network: %v", err)
	}

	// The email address of the same account has its own limit. An exhausted
	// login name must not show which email addresses belong to its account.
	if _, _, err := core.LoginWithPassword(ctx, "throttled@example.test", "wrong-password", attackerAddress); !errors.Is(err, ErrInvalidCredentials) {
		t.Fatalf("email of the throttled account = %v, want ErrInvalidCredentials", err)
	}
}

// Attempts from many networks share the looser limit of the identifier.
func TestLoginAttemptsFromManyNetworksShareTheIdentifierLimit(t *testing.T) {
	core, _ := setupTestCore(t)
	// The burst is 50 sequential bcrypt checks, which take longer than the
	// default test context under the race detector.
	ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
	defer cancel()
	// A fixed clock keeps the limit from refilling while the checks run.
	// Only request paths use the limiter, and no request runs yet, so this
	// replacement does not race with background work.
	fixed := time.Now()
	core.rateLimiter = newRateLimiter(core.storage.memoryCacheKV, func() time.Time { return fixed })

	for i := range loginAttemptPolicy.Burst {
		address := "192.0.2." + strconv.Itoa(i+1)
		if _, _, err := core.LoginWithPassword(ctx, "nobody", "wrong-password", address); !errors.Is(err, ErrInvalidCredentials) {
			t.Fatalf("attempt %d = %v, want ErrInvalidCredentials", i+1, err)
		}
	}
	_, _, err := core.LoginWithPassword(ctx, "nobody", "wrong-password", "192.0.2.200")
	assertLoginThrottled(t, err)
}

// An identifier without an account is limited exactly like an account, so
// the limit does not show whether an account exists.
func TestLoginAttemptsLimitUnknownIdentifiers(t *testing.T) {
	core, _ := setupTestCore(t)
	ctx := testContext(t)

	for i := range loginAttemptNetworkPolicy.Burst {
		_, _, err := core.LoginWithPassword(ctx, "nobody", "wrong-password", attackerAddress)
		if !errors.Is(err, ErrInvalidCredentials) {
			t.Fatalf("attempt %d = %v, want ErrInvalidCredentials", i+1, err)
		}
	}
	_, _, err := core.LoginWithPassword(ctx, "nobody", "wrong-password", attackerAddress)
	assertLoginThrottled(t, err)
}

// Concurrent requests must not check more passwords than the limit permits.
// A unit taken before the check makes this hold. The requests come from many
// networks, so the shared limit decides.
func TestConcurrentLoginAttemptsStayWithinTheLimit(t *testing.T) {
	core, _ := setupTestCore(t)
	ctx := testContext(t)
	// A fixed clock keeps the shared limit from refilling while the
	// requests run. Only request paths use the limiter, and no request runs
	// yet, so this replacement does not race with background work.
	fixed := time.Now()
	core.rateLimiter = newRateLimiter(core.storage.memoryCacheKV, func() time.Time { return fixed })
	mustCreateUser(t, ctx, core, SystemActorID, "target", "Target", "correct-password")

	const requests = 80
	var checked atomic.Int64
	var wg sync.WaitGroup
	for i := range requests {
		wg.Go(func() {
			_, _, err := core.LoginWithPassword(ctx, "target", "wrong-password", "192.0.2."+strconv.Itoa(i+1))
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
	core.rateLimiter = ratelimit.New(ratelimit.Options{Store: failingStore{}, KeyPrefix: rateLimitKeyPrefix}, rateLimitBuckets...)

	_, _, err := core.LoginWithPassword(ctx, "stored", "correct-password", ownerAddress)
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
		core.rateLimitHash(loginAttemptBucket, normalizeLoginAttemptIdentifier("someone@example.test")),
	} {
		if strings.Contains(key, "192") || strings.Contains(key, "someone") || len(key) != 64 {
			t.Fatalf("key %q is not an opaque HMAC", key)
		}
	}
	if core.rateLimitHash(authNetworkBucket, "same") == core.rateLimitHash(loginAttemptBucket, "same") {
		t.Fatal("buckets share one key space")
	}
}

// The per-network limit must stay below the identifier limit, at once and
// per minute, so one network cannot use up the identifier limit and throttle
// the owner on another network.
func TestLoginAttemptPoliciesProtectOwners(t *testing.T) {
	perMinute := func(p ratelimit.Policy) float64 { return float64(time.Minute) / float64(p.Interval) }
	if loginAttemptNetworkPolicy.Burst >= loginAttemptPolicy.Burst {
		t.Fatalf("network burst %d, want less than the identifier burst %d", loginAttemptNetworkPolicy.Burst, loginAttemptPolicy.Burst)
	}
	if perMinute(loginAttemptNetworkPolicy) >= perMinute(loginAttemptPolicy) {
		t.Fatalf("network rate %.1f per minute, want less than the identifier rate %.1f", perMinute(loginAttemptNetworkPolicy), perMinute(loginAttemptPolicy))
	}
}

// The per-network limit holds over all replicas: a network that changes
// replicas, or reaches a restarted replica, gets no new allowance.
func TestLoginAttemptNetworkLimitHoldsAcrossReplicas(t *testing.T) {
	core, _ := setupTestCore(t)
	ctx := testContext(t)
	fixed := time.Now()
	clock := func() time.Time { return fixed }
	// Two limiters on one MEMORY_CACHE act as two replicas. The test uses
	// them one after the other, and no request runs, so replacing
	// core.rateLimiter does not race with background work.
	replicas := []*ratelimit.Limiter{
		newRateLimiter(core.storage.memoryCacheKV, clock),
		newRateLimiter(core.storage.memoryCacheKV, clock),
	}
	for i := range loginAttemptNetworkPolicy.Burst {
		core.rateLimiter = replicas[i%2]
		if err := core.allowLoginAttempt(ctx, "target", attackerAddress); err != nil {
			t.Fatalf("attempt %d: %v", i+1, err)
		}
	}
	for i, replica := range replicas {
		core.rateLimiter = replica
		assertLoginThrottled(t, core.allowLoginAttempt(ctx, "target", attackerAddress))
		// The owner's network still has attempts on every replica.
		if err := core.allowLoginAttempt(ctx, "target", ownerAddress); err != nil {
			t.Fatalf("owner on replica %d: %v", i+1, err)
		}
	}
	// A restarted replica has no local state, but the limit stays.
	core.rateLimiter = newRateLimiter(core.storage.memoryCacheKV, clock)
	assertLoginThrottled(t, core.allowLoginAttempt(ctx, "target", attackerAddress))
}

// Each decision counts once under its bucket and result, and every series
// exists from the start.
func TestRateLimitDecisionsAreCounted(t *testing.T) {
	core, _ := setupTestCore(t)
	ctx := testContext(t)
	count := func(bucket, result string) float64 {
		return promtestutil.ToFloat64(core.rateLimitDecisions.WithLabelValues(bucket, result))
	}
	if got := promtestutil.CollectAndCount(core.RateLimitMetrics()); got != len(rateLimitBuckets)*3 {
		t.Fatalf("series = %d, want %d", got, len(rateLimitBuckets)*3)
	}

	for range authNetworkPolicy.Burst {
		if err := core.AllowAuthRequest(ctx, "192.0.2.1"); err != nil {
			t.Fatal(err)
		}
	}
	if err := core.AllowAuthRequest(ctx, "192.0.2.1"); !errors.Is(err, ErrRateLimited) {
		t.Fatalf("request after burst = %v, want ErrRateLimited", err)
	}
	if got := count(authNetworkBucket, rateLimitAllowed); got != float64(authNetworkPolicy.Burst) {
		t.Fatalf("allowed = %v, want %d", got, authNetworkPolicy.Burst)
	}
	if got := count(authNetworkBucket, rateLimitDenied); got != 1 {
		t.Fatalf("denied = %v, want 1", got)
	}

	// Only request paths use the limiter, and no request runs, so this
	// replacement does not race with background work.
	core.rateLimiter = ratelimit.New(ratelimit.Options{Store: failingStore{}, KeyPrefix: rateLimitKeyPrefix}, rateLimitBuckets...)
	if err := core.AdmitPushTestNotification(ctx, "user-id"); err == nil {
		t.Fatal("push test with failing storage succeeded")
	}
	if got := count(pushTestNotificationBucket, rateLimitError); got != 1 {
		t.Fatalf("errors = %v, want 1", got)
	}
}
