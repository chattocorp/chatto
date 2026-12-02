package ratelimit

import (
	"strconv"
	"testing"
	"time"
)

// testClock is a manual clock for Options.Now.
type testClock struct{ now time.Time }

func newTestClock() *testClock           { return &testClock{now: time.Unix(1_000_000, 0)} }
func (c *testClock) Now() time.Time      { return c.now }
func (c *testClock) Add(d time.Duration) { c.now = c.now.Add(d) }

func TestLocalBucketLimitsEachKey(t *testing.T) {
	clock := newTestClock()
	limiter := New(Options{Now: clock.Now}, BucketSpec{Name: "auth.login.network", Policy: Every(time.Second, 2), Backend: Local})
	bucket := limiter.Bucket("auth.login.network")
	ctx := t.Context()

	for i := range 2 {
		if decision, err := bucket.Allow(ctx, "a"); err != nil || !decision.Allowed {
			t.Fatalf("unit %d of a = %+v, %v; want allowed", i+1, decision, err)
		}
	}
	decision, err := bucket.Allow(ctx, "a")
	if err != nil || decision.Allowed || decision.RetryAfter != time.Second {
		t.Fatalf("third unit of a = %+v, %v; want denied for 1s", decision, err)
	}
	if decision, _ := bucket.Allow(ctx, "b"); !decision.Allowed {
		t.Fatal("first unit of b denied; keys must be independent")
	}

	clock.Add(time.Second)
	if decision, _ := bucket.Allow(ctx, "a"); !decision.Allowed {
		t.Fatal("a denied after one interval")
	}
}

func TestLocalStateIsBounded(t *testing.T) {
	clock := newTestClock()
	limiter := New(Options{Now: clock.Now, MaxKeys: 16}, BucketSpec{Name: "x", Policy: Every(time.Minute, 1), Backend: Local})
	bucket := limiter.Bucket("x")
	for i := range 1000 {
		if _, err := bucket.Allow(t.Context(), strconv.Itoa(i)); err != nil {
			t.Fatal(err)
		}
		if n := len(bucket.states.entries); n > 16 {
			t.Fatalf("state has %d keys after %d keys, want at most 16", n, i+1)
		}
	}
}

func TestStateCacheRemovesIdleKeysFirst(t *testing.T) {
	cache := newStateCache(3)
	now := int64(1000)
	cache.keep("idle", state{tat: now - 1}, now)
	cache.keep("busy1", state{tat: now + 10}, now)
	cache.keep("busy2", state{tat: now + 10}, now)
	cache.keep("new", state{tat: now + 10}, now)
	if _, ok := cache.get("idle"); ok {
		t.Fatal("idle key kept")
	}
	for _, key := range []string{"busy1", "busy2", "new"} {
		if _, ok := cache.get(key); !ok {
			t.Fatalf("%s removed, want kept", key)
		}
	}
}

// Concurrent calls on one replica can finish in any order. A late call must
// not replace or remove the newer state of another call.
func TestStateCacheKeepsNewestRevision(t *testing.T) {
	cache := newStateCache(10)
	now := int64(1000)
	cache.keep("k", state{tat: 3, revision: 2}, now)

	cache.keep("k", state{tat: 1, revision: 1}, now)
	if got, _ := cache.get("k"); got.revision != 2 {
		t.Fatalf("older revision replaced the cache: %+v", got)
	}
	cache.forget("k", 1)
	if _, ok := cache.get("k"); !ok {
		t.Fatal("a failed call with an older revision removed the newer state")
	}
	cache.forget("k", 2)
	if _, ok := cache.get("k"); ok {
		t.Fatal("forget with the cached revision kept the state")
	}
}

func TestInvalidKeysAreRejected(t *testing.T) {
	limiter := New(Options{}, BucketSpec{Name: "x", Policy: Every(time.Second, 1), Backend: Local})
	bucket := limiter.Bucket("x")
	for _, key := range []string{"", "a.b", "a b", "ä", "*", ">", string(make([]byte, 129))} {
		if _, err := bucket.Allow(t.Context(), key); err != ErrInvalidKey {
			t.Errorf("Allow(%q) error = %v, want ErrInvalidKey", key, err)
		}
	}
}

func TestNewRejectsMalformedSpecs(t *testing.T) {
	valid := Every(time.Second, 1)
	store := &countingStore{}
	tests := []struct {
		name  string
		opts  Options
		specs []BucketSpec
	}{
		{"invalid name", Options{}, []BucketSpec{{Name: "Auth", Policy: valid, Backend: Local}}},
		{"invalid policy", Options{}, []BucketSpec{{Name: "x", Backend: Local}}},
		{"unknown backend", Options{}, []BucketSpec{{Name: "x", Policy: valid}}},
		{"local with replica limit", Options{}, []BucketSpec{{Name: "x", Policy: valid, Backend: Local, ReplicaLimit: valid}}},
		{"shared without replica limit", Options{Store: store, KeyPrefix: "rate_limit"}, []BucketSpec{{Name: "x", Policy: valid, Backend: Shared}}},
		{"shared without store", Options{KeyPrefix: "rate_limit"}, []BucketSpec{{Name: "x", Policy: valid, Backend: Shared, ReplicaLimit: valid}}},
		{"shared without prefix", Options{Store: store}, []BucketSpec{{Name: "x", Policy: valid, Backend: Shared, ReplicaLimit: valid}}},
		{"duplicate", Options{}, []BucketSpec{{Name: "x", Policy: valid, Backend: Local}, {Name: "x", Policy: valid, Backend: Local}}},
		{"negative max keys", Options{MaxKeys: -1}, nil},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			defer func() {
				if recover() == nil {
					t.Fatal("New did not panic")
				}
			}()
			New(test.opts, test.specs...)
		})
	}
}

func TestBucketPanicsForUndeclaredName(t *testing.T) {
	limiter := New(Options{})
	defer func() {
		if recover() == nil {
			t.Fatal("Bucket did not panic")
		}
	}()
	limiter.Bucket("missing")
}
