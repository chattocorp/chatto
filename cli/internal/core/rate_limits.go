package core

import (
	"context"
	"fmt"
	"net/netip"
	"strings"
	"time"

	"github.com/chattocorp/chatto/pkg/jetstreamutil"
	"github.com/chattocorp/chatto/pkg/ratelimit"
)

// Rate-limit buckets (ADR-131, FDR-023). Shared buckets keep their records in
// MEMORY_CACHE under rate_limit.{bucket}.{key}. Source addresses key Local
// buckets only, so they stay in process memory.
const (
	rateLimitKeyPrefix = "rate_limit"

	// authNetworkBucket limits the authentication requests of one client
	// network on each replica. It protects capacity: password hashing, email,
	// and NATS work. The burst lets many people behind one address, such as
	// an office, sign in at the same time.
	authNetworkBucket = "auth.network"

	// loginAttemptBucket limits the password logins of one submitted
	// identifier over all replicas. Every attempt uses a unit before the
	// password check: a unit taken with OCC is the only way to stop
	// concurrent requests from checking more passwords than the limit
	// permits. After the burst, one more attempt is possible each interval.
	loginAttemptBucket = "auth.login_attempt"
)

var (
	authNetworkPolicy        = ratelimit.Every(500*time.Millisecond, 120)
	loginAttemptPolicy       = ratelimit.Every(time.Minute, 10)
	loginAttemptReplicaLimit = ratelimit.Every(10*time.Millisecond, 200)
)

// newRateLimiter declares Chatto's rate-limit buckets on the MEMORY_CACHE
// bucket.
func newRateLimiter(memoryCacheKV *jetstreamutil.KeyValue) *ratelimit.Limiter {
	return ratelimit.New(ratelimit.Options{Store: memoryCacheKV, KeyPrefix: rateLimitKeyPrefix},
		ratelimit.BucketSpec{Name: authNetworkBucket, Policy: authNetworkPolicy, Backend: ratelimit.Local},
		ratelimit.BucketSpec{
			Name:         loginAttemptBucket,
			Policy:       loginAttemptPolicy,
			Backend:      ratelimit.Shared,
			ReplicaLimit: loginAttemptReplicaLimit,
		},
	)
}

// AllowAuthRequest uses one unit of the authentication allowance of the
// client network of clientAddress. clientAddress is the address that the HTTP
// server resolved through its trusted proxies. It returns a *RateLimitedError
// when the network has no free unit.
func (c *ChattoCore) AllowAuthRequest(ctx context.Context, clientAddress string) error {
	key := c.rateLimitHash(authNetworkBucket, clientNetwork(clientAddress))
	decision, err := c.rateLimiter.Bucket(authNetworkBucket).Allow(ctx, key)
	if err != nil {
		return fmt.Errorf("check authentication rate limit: %w", err)
	}
	if !decision.Allowed {
		return &RateLimitedError{RetryAfter: decision.RetryAfter}
	}
	return nil
}

// clientNetwork returns the network that one client usually controls: the
// IPv4 address, or the /64 prefix of an IPv6 address. An address that does not
// parse shares the network "unknown".
func clientNetwork(address string) string {
	addr, err := netip.ParseAddr(strings.Trim(strings.TrimSpace(address), "[]"))
	if err != nil {
		return "unknown"
	}
	addr = addr.Unmap()
	if addr.Is6() {
		return netip.PrefixFrom(addr.WithZone(""), 64).Masked().String()
	}
	return addr.String()
}

// loginAttemptKey returns the key of the login-attempt limit: an HMAC of the
// submitted identifier, trimmed and in lowercase. The key never depends on an
// account. Thus the login name and an email address of one account have
// separate limits, and an exhausted limit does not show which identifiers
// belong to one account or whether an account exists.
func (c *ChattoCore) loginAttemptKey(identifier string) string {
	return c.rateLimitHash(loginAttemptBucket, strings.ToLower(strings.TrimSpace(identifier)))
}

// rateLimitHash returns an HMAC key for a rate-limit bucket. The scope
// separates the key spaces of the buckets.
func (c *ChattoCore) rateLimitHash(scope, value string) string {
	return c.runtimeTokenHash(rateLimitKeyPrefix+"."+scope, value)
}
