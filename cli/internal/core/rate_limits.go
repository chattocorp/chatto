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

	// loginAttemptNetworkBucket limits the password logins of one submitted
	// identifier from one client network on each replica. It is strict, and
	// it is local because its key comes from a source address. Each replica
	// counts on its own, so one network that reaches N replicas gets N times
	// this policy against the shared limit below. While N times this policy
	// stays below the shared policy, one network can throttle an identifier
	// only for itself. That holds for up to loginAttemptProtectedReplicas
	// replicas; TestLoginAttemptPoliciesProtectOwnersUpToReplicaBound pins it.
	loginAttemptNetworkBucket = "auth.login_attempt_network"

	// loginAttemptBucket limits the password logins of one submitted
	// identifier from all networks over all replicas. It is looser, so that
	// an attacker needs many networks to throttle an identifier for its
	// owner, and it bounds guesses from many networks.
	loginAttemptBucket = "auth.login_attempt"

	// pushTestNotificationBucket limits the test push notifications of one
	// account over all replicas.
	pushTestNotificationBucket = "push.test_notification"
)

var (
	authNetworkPolicy         = ratelimit.Every(500*time.Millisecond, 120)
	loginAttemptNetworkPolicy = ratelimit.Every(time.Minute, 10)
	loginAttemptPolicy        = ratelimit.Every(10*time.Second, 50)
	loginAttemptReplicaLimit  = ratelimit.Every(10*time.Millisecond, 200)

	// loginAttemptProtectedReplicas is the largest number of replicas for
	// which one network cannot use up the shared login-attempt limit
	// (FDR-023). With more replicas, one network that reaches all of them can
	// throttle an identifier for other networks too. The bound also assumes
	// that replicas keep their local state: a restart or an eviction from the
	// memory cap gives the network a new local allowance. Device cookies
	// (#3978) are the planned protection that does not depend on replicas.
	loginAttemptProtectedReplicas = 4

	pushTestNotificationPolicy       = ratelimit.Every(10*time.Second, 1)
	pushTestNotificationReplicaLimit = ratelimit.Every(100*time.Millisecond, 50)
)

// newRateLimiter declares Chatto's rate-limit buckets on the MEMORY_CACHE
// bucket. now is the clock of the limits; nil means time.Now.
func newRateLimiter(memoryCacheKV *jetstreamutil.KeyValue, now func() time.Time) *ratelimit.Limiter {
	return ratelimit.New(ratelimit.Options{Store: memoryCacheKV, KeyPrefix: rateLimitKeyPrefix, Now: now},
		ratelimit.BucketSpec{Name: authNetworkBucket, Policy: authNetworkPolicy, Backend: ratelimit.Local},
		ratelimit.BucketSpec{Name: loginAttemptNetworkBucket, Policy: loginAttemptNetworkPolicy, Backend: ratelimit.Local},
		ratelimit.BucketSpec{
			Name:         loginAttemptBucket,
			Policy:       loginAttemptPolicy,
			Backend:      ratelimit.Shared,
			ReplicaLimit: loginAttemptReplicaLimit,
		},
		ratelimit.BucketSpec{
			Name:         pushTestNotificationBucket,
			Policy:       pushTestNotificationPolicy,
			Backend:      ratelimit.Shared,
			ReplicaLimit: pushTestNotificationReplicaLimit,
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

// allowLoginAttempt uses one unit of both login-attempt limits of
// identifier. The local limit runs first, so a network that it throttles
// sends no request to NATS.
func (c *ChattoCore) allowLoginAttempt(ctx context.Context, identifier, clientAddress string) error {
	identifier = normalizeLoginAttemptIdentifier(identifier)
	checks := []struct{ bucket, key string }{
		{loginAttemptNetworkBucket, c.rateLimitHash(loginAttemptNetworkBucket, clientNetwork(clientAddress)+"\x00"+identifier)},
		{loginAttemptBucket, c.rateLimitHash(loginAttemptBucket, identifier)},
	}
	for _, check := range checks {
		decision, err := c.rateLimiter.Bucket(check.bucket).Allow(ctx, check.key)
		if err != nil {
			return fmt.Errorf("check login-attempt limit: %w", err)
		}
		if !decision.Allowed {
			return &RateLimitedError{RetryAfter: decision.RetryAfter}
		}
	}
	return nil
}

// normalizeLoginAttemptIdentifier trims the submitted identifier and makes it
// lowercase. The login-attempt keys use this text, never the account. Thus
// the login name and an email address of one account have separate limits,
// and an exhausted limit does not show whether an account exists or which
// identifiers belong to one account.
func normalizeLoginAttemptIdentifier(identifier string) string {
	return strings.ToLower(strings.TrimSpace(identifier))
}

// rateLimitHash returns an HMAC key for a rate-limit bucket. The scope
// separates the key spaces of the buckets.
func (c *ChattoCore) rateLimitHash(scope, value string) string {
	return c.runtimeTokenHash(rateLimitKeyPrefix+"."+scope, value)
}
