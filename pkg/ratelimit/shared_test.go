package ratelimit

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/chattocorp/chatto/pkg/jetstreamutil"
	"github.com/nats-io/nats-server/v2/server"
	"github.com/nats-io/nats.go"
	"github.com/nats-io/nats.go/jetstream"
)

const testBucket = "RATE_TEST"

// countingStore counts the requests that a Shared bucket sends.
type countingStore struct {
	Store
	latest, writes atomic.Int64
}

func (s *countingStore) Latest(ctx context.Context, key string) (jetstream.KeyValueEntry, error) {
	s.latest.Add(1)
	return s.Store.Latest(ctx, key)
}

func (s *countingStore) UpdateWithTTL(ctx context.Context, key string, value []byte, revision uint64, ttl time.Duration) (uint64, error) {
	s.writes.Add(1)
	return s.Store.UpdateWithTTL(ctx, key, value, revision, ttl)
}

func (s *countingStore) requests() int64 {
	return s.latest.Load() + s.writes.Load()
}

func startTestNATS(t *testing.T) *server.Server {
	t.Helper()
	natsServer, err := server.NewServer(&server.Options{JetStream: true, DontListen: true, StoreDir: t.TempDir(), NoSigs: true})
	if err != nil {
		t.Fatalf("create NATS server: %v", err)
	}
	natsServer.Start()
	t.Cleanup(func() {
		natsServer.Shutdown()
		natsServer.WaitForShutdown()
	})
	if !natsServer.ReadyForConnections(5 * time.Second) {
		t.Fatal("NATS server did not become ready")
	}
	return natsServer
}

// openReplica connects like one application replica and binds the test
// bucket, which it creates when needed.
func openReplica(t *testing.T, natsServer *server.Server) (*jetstreamutil.KeyValue, jetstream.JetStream) {
	t.Helper()
	connection, err := nats.Connect(nats.DefaultURL, nats.InProcessServer(natsServer))
	if err != nil {
		t.Fatalf("connect: %v", err)
	}
	t.Cleanup(connection.Close)
	js, err := jetstream.New(connection)
	if err != nil {
		t.Fatal(err)
	}
	bucket, err := js.CreateOrUpdateKeyValue(t.Context(), jetstream.KeyValueConfig{
		Bucket:         testBucket,
		Storage:        jetstream.MemoryStorage,
		History:        1,
		LimitMarkerTTL: time.Second,
	})
	if err != nil {
		t.Fatalf("create bucket: %v", err)
	}
	kv, err := jetstreamutil.NewKeyValue(js, bucket)
	if err != nil {
		t.Fatal(err)
	}
	return kv, js
}

func sharedSpec(policy Policy) BucketSpec {
	return BucketSpec{Name: "auth.login.account", Policy: policy, Backend: Shared, ReplicaLimit: Every(time.Millisecond, 1000)}
}

func newSharedLimiter(store Store, clock *testClock, specs ...BucketSpec) *Limiter {
	return New(Options{Store: store, KeyPrefix: "rate_limit", Now: clock.Now}, specs...)
}

func TestSharedLimitHoldsAcrossReplicas(t *testing.T) {
	natsServer := startTestNATS(t)
	clock := newTestClock()
	kvA, _ := openReplica(t, natsServer)
	kvB, _ := openReplica(t, natsServer)
	a := newSharedLimiter(kvA, clock, sharedSpec(Every(time.Minute, 3))).Bucket("auth.login.account")
	b := newSharedLimiter(kvB, clock, sharedSpec(Every(time.Minute, 3))).Bucket("auth.login.account")
	ctx := t.Context()

	for i, bucket := range []*Bucket{a, b, a} {
		decision, err := bucket.Allow(ctx, "k")
		if err != nil || !decision.Allowed {
			t.Fatalf("unit %d = %+v, %v; want allowed", i+1, decision, err)
		}
	}
	for name, bucket := range map[string]*Bucket{"a": a, "b": b} {
		decision, err := bucket.Allow(ctx, "k")
		if err != nil || decision.Allowed || decision.RetryAfter != time.Minute {
			t.Fatalf("replica %s fourth unit = %+v, %v; want denied for 1m", name, decision, err)
		}
	}

	clock.Add(time.Minute)
	if decision, err := b.Allow(ctx, "k"); err != nil || !decision.Allowed {
		t.Fatalf("unit after one interval = %+v, %v; want allowed", decision, err)
	}
	if decision, err := a.Allow(ctx, "k"); err != nil || decision.Allowed {
		t.Fatalf("second unit after one interval = %+v, %v; want denied", decision, err)
	}
}

func TestSharedConcurrentReplicasLoseNoUnit(t *testing.T) {
	natsServer := startTestNATS(t)
	clock := newTestClock()
	const replicas, perReplica, burst = 4, 10, 15
	buckets := make([]*Bucket, replicas)
	for i := range buckets {
		kv, _ := openReplica(t, natsServer)
		buckets[i] = newSharedLimiter(kv, clock, sharedSpec(Every(time.Hour, burst))).Bucket("auth.login.account")
	}

	var allowed atomic.Int64
	var wg sync.WaitGroup
	errs := make(chan error, replicas*perReplica)
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	for _, bucket := range buckets {
		wg.Go(func() {
			for completed := 0; completed < perReplica; {
				decision, err := bucket.Allow(ctx, "k")
				// A call can exhaust its retry budget without using a unit.
				// Retry that call so the test counts completed decisions.
				if errors.Is(err, ErrConflict) && ctx.Err() == nil {
					continue
				}
				if err != nil {
					errs <- err
					return
				}
				completed++
				if decision.Allowed {
					allowed.Add(1)
				}
			}
		})
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Fatalf("Allow: %v", err)
	}
	if got := allowed.Load(); got != burst {
		t.Fatalf("allowed %d units over all replicas, want exactly %d", got, burst)
	}
}

func TestSharedDenialNeedsNoRequest(t *testing.T) {
	natsServer := startTestNATS(t)
	clock := newTestClock()
	kv, _ := openReplica(t, natsServer)
	store := &countingStore{Store: kv}
	bucket := newSharedLimiter(store, clock, sharedSpec(Every(time.Minute, 1))).Bucket("auth.login.account")
	ctx := t.Context()

	if decision, err := bucket.Allow(ctx, "k"); err != nil || !decision.Allowed {
		t.Fatalf("first unit = %+v, %v", decision, err)
	}
	if got := store.requests(); got != 1 {
		t.Fatalf("first unit of a new key sent %d requests, want 1 write", got)
	}
	before := store.requests()
	for range 100 {
		if decision, err := bucket.Allow(ctx, "k"); err != nil || decision.Allowed {
			t.Fatalf("repeated unit = %+v, %v; want denied", decision, err)
		}
	}
	if got := store.requests() - before; got != 0 {
		t.Fatalf("denials sent %d requests, want 0", got)
	}

	clock.Add(time.Minute)
	before = store.requests()
	if decision, err := bucket.Allow(ctx, "k"); err != nil || !decision.Allowed {
		t.Fatalf("unit after interval = %+v, %v", decision, err)
	}
	if got := store.requests() - before; got != 1 {
		t.Fatalf("allowed unit of a known key sent %d requests, want 1 write", got)
	}
}

func TestSharedStaleCacheReadsAgainAfterConflict(t *testing.T) {
	natsServer := startTestNATS(t)
	clock := newTestClock()
	kvA, _ := openReplica(t, natsServer)
	kvB, _ := openReplica(t, natsServer)
	storeA := &countingStore{Store: kvA}
	a := newSharedLimiter(storeA, clock, sharedSpec(Every(time.Minute, 2))).Bucket("auth.login.account")
	b := newSharedLimiter(kvB, clock, sharedSpec(Every(time.Minute, 2))).Bucket("auth.login.account")
	ctx := t.Context()

	if decision, _ := a.Allow(ctx, "k"); !decision.Allowed {
		t.Fatal("a: first unit denied")
	}
	// b creates no record of its own: it conflicts with a's record, reads it,
	// and uses the second unit.
	if decision, err := b.Allow(ctx, "k"); err != nil || !decision.Allowed {
		t.Fatalf("b: second unit = %+v, %v", decision, err)
	}
	// a's cache still shows one free unit. Its write conflicts, it reads the
	// record, and it denies.
	decision, err := a.Allow(ctx, "k")
	if err != nil || decision.Allowed {
		t.Fatalf("a: third unit = %+v, %v; want denied", decision, err)
	}
	if storeA.latest.Load() != 1 {
		t.Fatalf("a read the leader %d times, want 1", storeA.latest.Load())
	}
}

func TestSharedReplicaLimitBoundsRequests(t *testing.T) {
	natsServer := startTestNATS(t)
	clock := newTestClock()
	kv, _ := openReplica(t, natsServer)
	store := &countingStore{Store: kv}
	spec := BucketSpec{Name: "x", Policy: Every(time.Minute, 1), Backend: Shared, ReplicaLimit: Every(time.Second, 3)}
	bucket := newSharedLimiter(store, clock, spec).Bucket("x")

	allowed := 0
	for i := range 10 {
		decision, err := bucket.Allow(t.Context(), "k"+string(rune('a'+i)))
		if err != nil {
			t.Fatal(err)
		}
		if decision.Allowed {
			allowed++
		} else if decision.RetryAfter <= 0 {
			t.Fatalf("replica denial has no retry time: %+v", decision)
		}
	}
	if allowed != 3 || store.requests() != 3 {
		t.Fatalf("allowed %d keys with %d requests, want 3 and 3", allowed, store.requests())
	}
}

func TestSharedRecordHasTTLAndExpires(t *testing.T) {
	natsServer := startTestNATS(t)
	kv, js := openReplica(t, natsServer)
	bucket := New(Options{Store: kv, KeyPrefix: "rate_limit"}, sharedSpec(Every(time.Second, 1))).Bucket("auth.login.account")
	ctx := t.Context()

	if decision, err := bucket.Allow(ctx, "k"); err != nil || !decision.Allowed {
		t.Fatalf("first unit = %+v, %v", decision, err)
	}
	stream, err := js.Stream(ctx, "KV_"+testBucket)
	if err != nil {
		t.Fatal(err)
	}
	message, err := stream.GetLastMsgForSubject(ctx, "$KV."+testBucket+".rate_limit.auth.login.account.k")
	if err != nil {
		t.Fatalf("read record: %v", err)
	}
	if ttl := message.Header.Get("Nats-TTL"); ttl != "2s" {
		t.Fatalf("record TTL = %q, want 2s", ttl)
	}

	// After the TTL, the record is a marker. A new unit names the marker's
	// revision.
	deadline := time.Now().Add(10 * time.Second)
	for {
		if _, err := kv.Get(ctx, "rate_limit.auth.login.account.k"); err == jetstream.ErrKeyNotFound {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("record did not expire")
		}
		time.Sleep(50 * time.Millisecond)
	}
	fresh := New(Options{Store: kv, KeyPrefix: "rate_limit"}, sharedSpec(Every(time.Second, 1))).Bucket("auth.login.account")
	if decision, err := fresh.Allow(ctx, "k"); err != nil || !decision.Allowed {
		t.Fatalf("unit after expiry = %+v, %v; want allowed", decision, err)
	}
}

func TestSharedRejectsCorruptRecord(t *testing.T) {
	natsServer := startTestNATS(t)
	kv, _ := openReplica(t, natsServer)
	if _, err := kv.Put(t.Context(), "rate_limit.auth.login.account.k", []byte("bad")); err != nil {
		t.Fatal(err)
	}
	bucket := New(Options{Store: kv, KeyPrefix: "rate_limit"}, sharedSpec(Every(time.Second, 1))).Bucket("auth.login.account")
	if _, err := bucket.Allow(t.Context(), "k"); err == nil {
		t.Fatal("Allow accepted a corrupt record")
	}
}

// Concurrent calls on one bucket instance must lose no unit, and must leave a
// cache that denies without a request.
func TestSharedConcurrentCallsOnOneReplica(t *testing.T) {
	natsServer := startTestNATS(t)
	clock := newTestClock()
	kv, _ := openReplica(t, natsServer)
	store := &countingStore{Store: kv}
	const calls, burst = 20, 5
	bucket := newSharedLimiter(store, clock, sharedSpec(Every(time.Hour, burst))).Bucket("auth.login.account")

	var allowed atomic.Int64
	var wg sync.WaitGroup
	errs := make(chan error, calls)
	for range calls {
		wg.Go(func() {
			decision, err := bucket.Allow(t.Context(), "k")
			if err != nil {
				errs <- err
				return
			}
			if decision.Allowed {
				allowed.Add(1)
			}
		})
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Fatalf("Allow: %v", err)
	}
	if got := allowed.Load(); got != burst {
		t.Fatalf("allowed %d units, want exactly %d", got, burst)
	}

	before := store.requests()
	if decision, err := bucket.Allow(t.Context(), "k"); err != nil || decision.Allowed {
		t.Fatalf("unit after the burst = %+v, %v; want denied", decision, err)
	}
	if got := store.requests() - before; got != 0 {
		t.Fatalf("denial after concurrent calls sent %d requests, want 0", got)
	}
}
