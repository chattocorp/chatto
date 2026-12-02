package http_server

import (
	"context"
	"sync"
	"time"

	"github.com/chattocorp/chatto/pkg/ratelimit"
)

const (
	realtimeCatchUpMaxConcurrent         = 8
	realtimeCatchUpRateBurst             = 3
	realtimeCatchUpRateRefillInterval    = 20 * time.Second
	realtimeCatchUpGeneralRateBurst      = 20
	realtimeCatchUpGeneralRefillInterval = time.Second
	realtimeCatchUpDefaultTimeout        = 30 * time.Second

	// Local rate-limit buckets of the catch-up admission (ADR-131). They are
	// keyed by user ID.
	realtimeCatchUpGeneralBucket = "realtime.catch_up"
	realtimeCatchUpReplayBucket  = "realtime.catch_up_replay"
)

type realtimeCatchUpAdmissionError struct {
	code       string
	retryAfter time.Duration
}

func (e *realtimeCatchUpAdmissionError) Error() string {
	return e.code
}

// realtimeCatchUpAdmission bounds expensive projection catch-up work per
// process. It is a capacity guard only: correctness and authorization never
// depend on this process-local state.
type realtimeCatchUpAdmission struct {
	mu sync.Mutex
	// global holds one slot for each catch-up that runs on this replica.
	global chan struct{}
	// active holds the users with a catch-up on this replica. A user is
	// removed when the catch-up releases its admission.
	active  map[string]struct{}
	limits  *ratelimit.Limiter
	timeout time.Duration
}

func newRealtimeCatchUpAdmission() *realtimeCatchUpAdmission {
	return newRealtimeCatchUpAdmissionWithLimits(
		realtimeCatchUpMaxConcurrent,
		realtimeCatchUpRateBurst,
		realtimeCatchUpRateRefillInterval,
		time.Now,
	)
}

func newRealtimeCatchUpAdmissionWithLimits(maxConcurrent, burst int, refillInterval time.Duration, now func() time.Time) *realtimeCatchUpAdmission {
	return &realtimeCatchUpAdmission{
		global: make(chan struct{}, maxConcurrent),
		active: make(map[string]struct{}),
		limits: ratelimit.New(ratelimit.Options{Now: now},
			ratelimit.BucketSpec{
				Name:    realtimeCatchUpGeneralBucket,
				Policy:  ratelimit.Every(realtimeCatchUpGeneralRefillInterval, realtimeCatchUpGeneralRateBurst),
				Backend: ratelimit.Local,
			},
			ratelimit.BucketSpec{
				Name:    realtimeCatchUpReplayBucket,
				Policy:  ratelimit.Every(refillInterval, burst),
				Backend: ratelimit.Local,
			},
		),
		timeout: realtimeCatchUpDefaultTimeout,
	}
}

// acquire admits at most one catch-up per authenticated user on this replica
// and reserves one global slot. Every admitted attempt uses a general
// catch-up unit; an attempt that finds no global slot uses none. Planning
// charges an additional replay unit for large gaps and invalid cursors. The
// returned release function is idempotent.
func (a *realtimeCatchUpAdmission) acquire(userID string) (func(), *realtimeCatchUpAdmissionError) {
	a.mu.Lock()
	defer a.mu.Unlock()

	if _, active := a.active[userID]; active {
		return nil, &realtimeCatchUpAdmissionError{code: "catch_up_in_progress", retryAfter: time.Second}
	}
	select {
	case a.global <- struct{}{}:
	default:
		return nil, &realtimeCatchUpAdmissionError{code: "catch_up_server_busy", retryAfter: time.Second}
	}
	if err := a.take(realtimeCatchUpGeneralBucket, userID); err != nil {
		<-a.global
		return nil, err
	}

	a.active[userID] = struct{}{}
	var once sync.Once
	return func() {
		once.Do(func() {
			<-a.global
			a.mu.Lock()
			delete(a.active, userID)
			a.mu.Unlock()
		})
	}, nil
}

// consumeReplayToken charges an already-active general admission before a large
// replay is scanned or an invalid cursor selects a fallback. Core calls it at
// the captured replay boundary so concurrent writes cannot bypass this budget.
func (a *realtimeCatchUpAdmission) consumeReplayToken(userID string) *realtimeCatchUpAdmissionError {
	a.mu.Lock()
	defer a.mu.Unlock()

	if _, active := a.active[userID]; !active {
		return &realtimeCatchUpAdmissionError{code: "catch_up_in_progress", retryAfter: time.Second}
	}
	return a.take(realtimeCatchUpReplayBucket, userID)
}

// take uses one unit of bucket for userID. A Local bucket fails only for a
// key that it does not accept, which no user ID is; the admission then
// rejects the attempt as rate limited.
func (a *realtimeCatchUpAdmission) take(bucket, userID string) *realtimeCatchUpAdmissionError {
	decision, err := a.limits.Bucket(bucket).Allow(context.Background(), userID)
	if err != nil || !decision.Allowed {
		return &realtimeCatchUpAdmissionError{code: "catch_up_rate_limited", retryAfter: max(decision.RetryAfter, time.Second)}
	}
	return nil
}
