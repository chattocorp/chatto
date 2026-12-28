package core

import (
	"context"
	"fmt"
	"net/netip"
	"strings"
	"time"

	"github.com/chattocorp/chatto/pkg/jetstreamutil"
	"github.com/chattocorp/chatto/pkg/ratelimit"
	"github.com/prometheus/client_golang/prometheus"
)

// Rate-limit buckets (ADR-131, FDR-023). Shared buckets keep their records in
// MEMORY_CACHE under rate_limit.{bucket}.{key}. A key that comes from a source
// address is always an HMAC with the server secret; NATS never gets a raw
// address.
const (
	emojiUploadBucket  = "emoji.upload"
	rateLimitKeyPrefix = "rate_limit"

	// authNetworkBucket limits the authentication requests of one client
	// network on each replica. It protects capacity: password hashing, email,
	// and NATS work. The burst lets many people behind one address, such as
	// an office, sign in at the same time.
	authNetworkBucket = "auth.network"

	// loginAttemptNetworkBucket limits the password logins of one submitted
	// identifier from one client network over all replicas. It is strict,
	// and its policy is below loginAttemptPolicy, so one network can throttle
	// an identifier only for itself, not for its owner on another network.
	// TestLoginAttemptPoliciesProtectOwners pins this relation.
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

	pushTestNotificationPolicy       = ratelimit.Every(10*time.Second, 1)
	pushTestNotificationReplicaLimit = ratelimit.Every(100*time.Millisecond, 50)
)

// rateLimitBuckets declares Chatto's rate-limit buckets.
var rateLimitBuckets = []ratelimit.BucketSpec{
	{Name: "genui.actor", Policy: ratelimit.Every(250*time.Millisecond, 12), Backend: ratelimit.Shared, ReplicaLimit: ratelimit.Every(10*time.Millisecond, 200)},
	{Name: "genui.recipient", Policy: ratelimit.Every(25*time.Millisecond, 20), Backend: ratelimit.Shared, ReplicaLimit: ratelimit.Every(5*time.Millisecond, 400)},
	{Name: "genui.publish", Policy: ratelimit.Every(200*time.Millisecond, 20), Backend: ratelimit.Shared, ReplicaLimit: ratelimit.Every(10*time.Millisecond, 200)},
	{Name: authNetworkBucket, Policy: authNetworkPolicy, Backend: ratelimit.Local},
	{Name: loginAttemptNetworkBucket, Policy: loginAttemptNetworkPolicy, Backend: ratelimit.Shared, ReplicaLimit: loginAttemptReplicaLimit},
	{Name: loginAttemptBucket, Policy: loginAttemptPolicy, Backend: ratelimit.Shared, ReplicaLimit: loginAttemptReplicaLimit},
	// A burst of ten uploads recovers one slot every six seconds.
	{Name: emojiUploadBucket, Policy: ratelimit.Every(6*time.Second, 10), Backend: ratelimit.Shared, ReplicaLimit: ratelimit.Every(100*time.Millisecond, 50)},
	{Name: pushTestNotificationBucket, Policy: pushTestNotificationPolicy, Backend: ratelimit.Shared, ReplicaLimit: pushTestNotificationReplicaLimit},
}

// newRateLimiter declares Chatto's rate-limit buckets on the MEMORY_CACHE
// bucket. now is the clock of the limits; nil means time.Now.
func newRateLimiter(memoryCacheKV *jetstreamutil.KeyValue, now func() time.Time) *ratelimit.Limiter {
	return ratelimit.New(ratelimit.Options{Store: memoryCacheKV, KeyPrefix: rateLimitKeyPrefix, Now: now}, rateLimitBuckets...)
}

// Results of the chatto_rate_limit_decisions_total metric.
const (
	rateLimitAllowed = "allowed"
	rateLimitDenied  = "denied"
	rateLimitError   = "error"
)

// newRateLimitDecisions returns the decision counter of this process. It
// starts every bucket and result at zero, so that alert rules see each
// series before its first decision.
func newRateLimitDecisions() *prometheus.CounterVec {
	decisions := prometheus.NewCounterVec(prometheus.CounterOpts{
		Name: "chatto_rate_limit_decisions_total",
		Help: "Rate-limit decisions in this process, by bucket and result (allowed, denied, or error).",
	}, []string{"bucket", "result"})
	for _, spec := range rateLimitBuckets {
		for _, result := range []string{rateLimitAllowed, rateLimitDenied, rateLimitError} {
			decisions.WithLabelValues(spec.Name, result)
		}
	}
	return decisions
}

// RateLimitMetrics returns the rate-limit decision counter for the metrics
// listener.
func (c *ChattoCore) RateLimitMetrics() prometheus.Collector {
	return c.rateLimitDecisions
}

// allowRateLimit uses one unit of bucket for key and counts the result. It
// returns a *RateLimitedError when the key has no free unit, and a wrapped
// storage error when the bucket cannot decide.
func (c *ChattoCore) allowRateLimit(ctx context.Context, bucket, key string) error {
	decision, err := c.rateLimiter.Bucket(bucket).Allow(ctx, key)
	switch {
	case err != nil:
		c.rateLimitDecisions.WithLabelValues(bucket, rateLimitError).Inc()
		return fmt.Errorf("check rate limit %s: %w", bucket, err)
	case !decision.Allowed:
		c.rateLimitDecisions.WithLabelValues(bucket, rateLimitDenied).Inc()
		return &RateLimitedError{RetryAfter: decision.RetryAfter}
	default:
		c.rateLimitDecisions.WithLabelValues(bucket, rateLimitAllowed).Inc()
		return nil
	}
}

// AllowAuthRequest uses one unit of the authentication allowance of the
// client network of clientAddress. clientAddress is the address that the HTTP
// server resolved through its trusted proxies. It returns a *RateLimitedError
// when the network has no free unit.
func (c *ChattoCore) AllowAuthRequest(ctx context.Context, clientAddress string) error {
	return c.allowRateLimit(ctx, authNetworkBucket, c.rateLimitHash(authNetworkBucket, clientNetwork(clientAddress)))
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
// identifier. The per-network limit runs first, so a network that it
// throttles uses no unit of the identifier limit.
func (c *ChattoCore) allowLoginAttempt(ctx context.Context, identifier, clientAddress string) error {
	identifier = normalizeLoginAttemptIdentifier(identifier)
	checks := []struct{ bucket, key string }{
		{loginAttemptNetworkBucket, c.rateLimitHash(loginAttemptNetworkBucket, clientNetwork(clientAddress)+"\x00"+identifier)},
		{loginAttemptBucket, c.rateLimitHash(loginAttemptBucket, identifier)},
	}
	for _, check := range checks {
		if err := c.allowRateLimit(ctx, check.bucket, check.key); err != nil {
			return err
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
