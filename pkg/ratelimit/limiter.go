package ratelimit

import (
	"context"
	"errors"
	"fmt"
	"math"
	"regexp"
	"time"

	"github.com/nats-io/nats.go/jetstream"
)

var (
	validName = regexp.MustCompile(`^[a-z0-9_]+(\.[a-z0-9_]+)*$`)
	validKey  = regexp.MustCompile(`^[-_=A-Za-z0-9]{1,128}$`)
)

// ErrInvalidKey reports a key that is empty, longer than 128 bytes, or has
// a character other than ASCII letters, digits, '-', '_', and '='.
var ErrInvalidKey = errors.New("ratelimit: invalid key")

// ErrConflict reports that the shared record of a key changed on every
// attempt of one operation. Other replicas write the same key at a high rate.
var ErrConflict = errors.New("ratelimit: shared state conflicted repeatedly")

// DefaultMaxKeys is the number of keys for which each bucket keeps state in
// process memory when Options.MaxKeys is zero.
const DefaultMaxKeys = 10000

// Backend selects where a bucket keeps its state.
type Backend int

const (
	// Local keeps the state in process memory. Each replica enforces the
	// policy on its own, so N replicas permit up to N times the policy. Use it
	// for limits that protect capacity.
	Local Backend = iota + 1
	// Shared keeps the state in the key-value bucket of Options.Store, so the
	// policy holds for all replicas. Use it for limits that protect accounts
	// or that a product rule requires.
	Shared
)

// BucketSpec declares one bucket.
type BucketSpec struct {
	// Name identifies the bucket, for example "auth.login.account". It is
	// lowercase dot-separated tokens of letters, digits, and '_'. For a Shared
	// bucket, it is part of the key-value key, so changing it resets the
	// bucket's limits.
	Name string
	// Policy is the rate of each key.
	Policy Policy
	// Backend is Local or Shared.
	Backend Backend
	// ReplicaLimit bounds the key-value requests that this replica sends for a
	// Shared bucket, over all keys. A request that it denies does not reach
	// NATS. It is required for a Shared bucket and must be zero for a Local
	// bucket.
	ReplicaLimit Policy
}

// Store is the key-value bucket of the Shared backend. A
// *jetstreamutil.KeyValue on a bucket that allows per-message TTLs satisfies
// it.
type Store interface {
	// Latest returns the newest entry of key through the stream leader,
	// including a delete, purge, or expiry marker.
	Latest(ctx context.Context, key string) (jetstream.KeyValueEntry, error)
	// UpdateWithTTL writes key if its latest revision is revision, where 0
	// means that the subject has no message, and sets a per-message TTL.
	UpdateWithTTL(ctx context.Context, key string, value []byte, revision uint64, ttl time.Duration) (uint64, error)
}

// Options configure a Limiter.
type Options struct {
	// Store holds the state of Shared buckets. It is required when a bucket
	// is Shared.
	Store Store
	// KeyPrefix is the first part of each key-value key, for example
	// "rate_limit". The key of a record is "{KeyPrefix}.{bucket}.{key}". It is
	// required when a bucket is Shared.
	KeyPrefix string
	// MaxKeys bounds the keys for which each bucket keeps state in process
	// memory. Zero means DefaultMaxKeys.
	MaxKeys int
	// Now returns the current time. Nil means time.Now. Replicas that share a
	// bucket compare their clocks through the stored state, so a clock
	// difference between them changes a limit by that difference.
	Now func() time.Time
}

// Limiter holds the buckets of one application process. Its methods are safe
// for concurrent use.
type Limiter struct {
	buckets map[string]*Bucket
}

// New returns a Limiter with the buckets of specs. It panics when a spec or
// the options are malformed, because bucket declarations are program
// constants.
func New(opts Options, specs ...BucketSpec) *Limiter {
	if opts.MaxKeys < 0 {
		panic("ratelimit: MaxKeys must not be negative")
	}
	if opts.MaxKeys == 0 {
		opts.MaxKeys = DefaultMaxKeys
	}
	if opts.Now == nil {
		opts.Now = time.Now
	}
	limiter := &Limiter{buckets: make(map[string]*Bucket, len(specs))}
	for _, spec := range specs {
		if err := validateSpec(spec, opts); err != nil {
			panic(fmt.Sprintf("ratelimit: bucket %q: %v", spec.Name, err))
		}
		if _, exists := limiter.buckets[spec.Name]; exists {
			panic(fmt.Sprintf("ratelimit: bucket %q is declared twice", spec.Name))
		}
		bucket := &Bucket{
			name:   spec.Name,
			policy: spec.Policy,
			now:    opts.Now,
			states: newStateCache(opts.MaxKeys),
		}
		if spec.Backend == Shared {
			bucket.shared = &sharedBackend{
				store:     opts.Store,
				keyPrefix: opts.KeyPrefix + "." + spec.Name + ".",
				replica:   spec.ReplicaLimit,
			}
		}
		limiter.buckets[spec.Name] = bucket
	}
	return limiter
}

func validateSpec(spec BucketSpec, opts Options) error {
	if !validName.MatchString(spec.Name) {
		return fmt.Errorf("invalid name")
	}
	if err := spec.Policy.validate(); err != nil {
		return fmt.Errorf("policy: %w", err)
	}
	switch spec.Backend {
	case Local:
		if spec.ReplicaLimit != (Policy{}) {
			return fmt.Errorf("a Local bucket has no replica limit")
		}
	case Shared:
		if err := spec.ReplicaLimit.validate(); err != nil {
			return fmt.Errorf("replica limit: %w", err)
		}
		if opts.Store == nil {
			return fmt.Errorf("a Shared bucket requires Options.Store")
		}
		if !validName.MatchString(opts.KeyPrefix) {
			return fmt.Errorf("a Shared bucket requires a valid Options.KeyPrefix")
		}
	default:
		return fmt.Errorf("unknown backend")
	}
	return nil
}

// Bucket returns the bucket with name. It panics when no bucket has that
// name, because callers use declared names only.
func (l *Limiter) Bucket(name string) *Bucket {
	bucket, ok := l.buckets[name]
	if !ok {
		panic(fmt.Sprintf("ratelimit: bucket %q is not declared", name))
	}
	return bucket
}

// Bucket applies one Policy to many keys.
type Bucket struct {
	name   string
	policy Policy
	now    func() time.Time
	states *stateCache
	// shared is nil for a Local bucket.
	shared *sharedBackend
}

// Decision is the result of Allow.
type Decision struct {
	// Allowed is true when the key has a free unit.
	Allowed bool
	// RetryAfter is the time until the key has a free unit again. It is zero
	// when Allowed is true.
	RetryAfter time.Duration
}

// RetryAfterSeconds returns RetryAfter in whole seconds, rounded up, for an
// HTTP Retry-After header. It returns at least 1 when the decision is a
// denial, and 0 when it is not.
func (d Decision) RetryAfterSeconds() int {
	if d.Allowed {
		return 0
	}
	return max(1, int(math.Ceil(d.RetryAfter.Seconds())))
}

// Allow uses one unit of key when the key has a free unit. key must contain no
// personal data: use an HMAC of an identifier or of a network, or an opaque
// ID. Never key a Shared bucket by a source address, also not by its HMAC,
// because its keys are stored in NATS. A Shared bucket returns a storage error
// unchanged and does not decide for the caller.
func (b *Bucket) Allow(ctx context.Context, key string) (Decision, error) {
	if !validKey.MatchString(key) {
		return Decision{}, ErrInvalidKey
	}
	if b.shared != nil {
		return b.allowShared(ctx, key)
	}
	now := b.now().UnixNano()
	var decision Decision
	b.states.update(key, now, func(current state, _ bool) state {
		current.tat, decision = b.policy.take(current.tat, now)
		return current
	})
	return decision, nil
}
