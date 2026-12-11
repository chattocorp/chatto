package core

import (
	"context"
	"errors"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/nats-io/nats.go/jetstream"
	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/timestamppb"

	runtimestatev1 "github.com/chattocorp/chatto/cli/internal/pb/chatto/core/runtime_state/v1"
	"github.com/chattocorp/chatto/cli/internal/testutil"
)

// drainLastSeen writes the queued records as Run does and returns the number
// of writes.
func drainLastSeen(t *testing.T, r *lastSeenRecorder) int {
	t.Helper()
	writes := 0
	for {
		select {
		case write := <-r.queue:
			if err := r.write(testContext(t), write); err != nil {
				r.unmark(write.userID, write.day)
			}
			writes++
		default:
			return writes
		}
	}
}

func TestLastSeenRecorderWritesOnceADay(t *testing.T) {
	kv := newRuntimeStateTestKV(t)
	ctx := testContext(t)
	deleted := map[string]bool{"GONE": true}
	recorder := newLastSeenRecorder(kv, nil, func(_ context.Context, userID string) (bool, error) {
		return !deleted[userID], nil
	})
	day := time.Date(2026, 12, 11, 0, 0, 0, 0, time.UTC)
	stored := func(userID string) (time.Time, uint64) {
		t.Helper()
		entry, err := kv.Get(ctx, lastSeenRuntimeStateKey(userID))
		if errors.Is(err, jetstream.ErrKeyNotFound) {
			return time.Time{}, 0
		}
		if err != nil {
			t.Fatalf("get last seen: %v", err)
		}
		if isLastSeenRemovalMarker(entry.Value()) {
			return time.Time{}, entry.Revision()
		}
		seen, ok := LastSeenDayFromValue(entry.Value())
		if !ok {
			t.Fatalf("unreadable last-seen value")
		}
		return seen, entry.Revision()
	}

	recorder.Record("U1", day.Add(9*time.Hour))
	recorder.Record("U1", day.Add(23*time.Hour))
	if writes := drainLastSeen(t, recorder); writes != 1 {
		t.Fatalf("writes on the first day = %d, want 1", writes)
	}
	seen, revision := stored("U1")
	if !seen.Equal(day) {
		t.Fatalf("stored day = %v, want %v", seen, day)
	}

	// The same day again writes nothing, also after the queue is empty.
	recorder.Record("U1", day.Add(23*time.Hour+59*time.Minute))
	if writes := drainLastSeen(t, recorder); writes != 0 {
		t.Fatalf("writes for a second use on the same day = %d, want 0", writes)
	}
	if _, again := stored("U1"); again != revision {
		t.Fatalf("revision changed from %d to %d", revision, again)
	}

	// The next day writes once, and an older time does not go back.
	next := day.AddDate(0, 0, 1)
	recorder.Record("U1", next.Add(time.Hour))
	recorder.Record("U1", day.Add(time.Hour))
	if writes := drainLastSeen(t, recorder); writes != 1 {
		t.Fatalf("writes on the next day = %d, want 1", writes)
	}
	if seen, _ := stored("U1"); !seen.Equal(next) {
		t.Fatalf("stored day = %v, want %v", seen, next)
	}

	// A deleted account gets no record.
	recorder.Record("GONE", next)
	drainLastSeen(t, recorder)
	if seen, _ := stored("GONE"); !seen.IsZero() {
		t.Fatalf("deleted account has last seen %v", seen)
	}

	// The system actor and an empty ID are not accounts.
	recorder.Record(SystemActorID, next)
	recorder.Record("", next)
	if writes := drainLastSeen(t, recorder); writes != 0 {
		t.Fatalf("writes for non-accounts = %d, want 0", writes)
	}

	// Forget replaces the record with the removal marker, twice is fine, and
	// a later use stores nothing.
	for range 2 {
		if err := recorder.Forget(ctx, "U1"); err != nil {
			t.Fatalf("Forget: %v", err)
		}
	}
	seen, revision = stored("U1")
	if !seen.IsZero() || revision == 0 {
		t.Fatalf("forgotten account: day %v, revision %d, want a removal marker", seen, revision)
	}
	recorder.Record("U1", next.AddDate(0, 0, 1))
	drainLastSeen(t, recorder)
	if seen, again := stored("U1"); !seen.IsZero() || again != revision {
		t.Fatalf("write after Forget stored day %v at revision %d, want the marker at %d", seen, again, revision)
	}
}

// TestLastSeenRecorderSkipsStoredDay checks that a replica writes nothing
// when another replica stored the day already.
func TestLastSeenRecorderSkipsStoredDay(t *testing.T) {
	kv := newRuntimeStateTestKV(t)
	exists := func(context.Context, string) (bool, error) { return true, nil }
	now := time.Date(2026, 12, 11, 9, 0, 0, 0, time.UTC)
	first := newLastSeenRecorder(kv, nil, exists)
	first.Record("U1", now)
	drainLastSeen(t, first)
	entry, err := kv.Get(testContext(t), lastSeenRuntimeStateKey("U1"))
	require.NoError(t, err)

	second := newLastSeenRecorder(kv, nil, exists)
	second.Record("U1", now.Add(time.Hour))
	drainLastSeen(t, second)
	again, err := kv.Get(testContext(t), lastSeenRuntimeStateKey("U1"))
	require.NoError(t, err)
	require.Equal(t, entry.Revision(), again.Revision())
}

func TestLastSeenRecorderRetriesAfterFailure(t *testing.T) {
	kv := newRuntimeStateTestKV(t)
	failures := 1
	recorder := newLastSeenRecorder(kv, nil, func(context.Context, string) (bool, error) {
		if failures > 0 {
			failures--
			return false, errors.New("projection unavailable")
		}
		return true, nil
	})
	now := time.Date(2026, 12, 11, 9, 0, 0, 0, time.UTC)

	recorder.Record("U1", now)
	drainLastSeen(t, recorder)
	if _, err := kv.Get(testContext(t), lastSeenRuntimeStateKey("U1")); !errors.Is(err, jetstream.ErrKeyNotFound) {
		t.Fatalf("record after a failed write: %v, want not found", err)
	}
	recorder.Record("U1", now.Add(time.Minute))
	if writes := drainLastSeen(t, recorder); writes != 1 {
		t.Fatalf("writes after a failure = %d, want 1", writes)
	}
	if _, err := kv.Get(testContext(t), lastSeenRuntimeStateKey("U1")); err != nil {
		t.Fatalf("record after the retry: %v", err)
	}
}

func TestLastSeenRecorderFullQueueRetries(t *testing.T) {
	recorder := newLastSeenRecorder(nil, nil, nil)
	recorder.queue = make(chan lastSeenWrite)
	now := time.Date(2026, 12, 11, 9, 0, 0, 0, time.UTC)
	recorder.Record("U1", now)
	recorder.queue = make(chan lastSeenWrite, 1)
	recorder.Record("U1", now.Add(time.Minute))
	if len(recorder.queue) != 1 {
		t.Fatalf("queued writes = %d, want 1 after a full queue", len(recorder.queue))
	}
}

func TestCredentialCountsAsUse(t *testing.T) {
	for _, tt := range []struct {
		name       string
		credential ValidatedRuntimeCredential
		want       bool
	}{
		{name: "cookie or first-party bearer", credential: ValidatedRuntimeCredential{UserID: "U1"}, want: true},
		{name: "full OAuth client", credential: ValidatedRuntimeCredential{UserID: "U1", Kind: AuthTokenKindOAuthAccessToken, ClientID: "https://client.example/metadata.json"}, want: true},
		{name: "resource-bound", credential: ValidatedRuntimeCredential{UserID: "U1", Kind: AuthTokenKindOAuthAccessToken, Resource: "https://chat.example/mcp"}},
		{name: "scoped", credential: ValidatedRuntimeCredential{UserID: "U1", Kind: AuthTokenKindOAuthAccessToken, Scopes: []string{"messages:read"}}},
	} {
		if got := credentialCountsAsUse(tt.credential); got != tt.want {
			t.Errorf("%s: credentialCountsAsUse = %t, want %t", tt.name, got, tt.want)
		}
	}
}

// forgetBeforeWrite runs forget once before the first Create or Update of a
// last-seen key, as a removal between the writer's read and its write.
type forgetBeforeWrite struct {
	jetstream.KeyValue
	forget func()
	once   atomic.Bool
}

func (kv *forgetBeforeWrite) Create(ctx context.Context, key string, value []byte, opts ...jetstream.KVCreateOpt) (uint64, error) {
	if kv.once.CompareAndSwap(false, true) {
		kv.forget()
	}
	return kv.KeyValue.Create(ctx, key, value, opts...)
}

func (kv *forgetBeforeWrite) Update(ctx context.Context, key string, value []byte, revision uint64) (uint64, error) {
	if kv.once.CompareAndSwap(false, true) {
		kv.forget()
	}
	return kv.KeyValue.Update(ctx, key, value, revision)
}

// TestLastSeenRecorderRemovalDuringWrite covers an account removal between the
// writer's read and its write, for a new key and for an existing one. The
// removal marker makes the write fail with a revision conflict, and the
// writer then finds the marker and stores nothing.
func TestLastSeenRecorderRemovalDuringWrite(t *testing.T) {
	for _, existing := range []bool{false, true} {
		_, nc := testutil.StartNATS(t)
		js, err := jetstream.New(nc)
		require.NoError(t, err)
		ctx := testContext(t)
		kv, err := createKeyValue(ctx, js, runtimeStateConfig(testCoreConfig()))
		require.NoError(t, err)
		exists := func(context.Context, string) (bool, error) { return true, nil }
		remover := newLastSeenRecorder(kv, nil, exists)
		now := time.Date(2026, 12, 11, 9, 0, 0, 0, time.UTC)
		if existing {
			remover.Record("U1", now.AddDate(0, 0, -1))
			drainLastSeen(t, remover)
		}
		hook := &forgetBeforeWrite{KeyValue: kv.KeyValue, forget: func() {
			require.NoError(t, remover.Forget(ctx, "U1"))
		}}
		writer := newLastSeenRecorder(bindTestKeyValue(t, js, hook), nil, exists)
		writer.Record("U1", now)
		drainLastSeen(t, writer)
		require.True(t, hook.once.Load(), "the writer must reach its write")
		entry, err := kv.Get(ctx, lastSeenRuntimeStateKey("U1"))
		require.NoError(t, err)
		require.True(t, isLastSeenRemovalMarker(entry.Value()), "existing record %t: the removal marker must stay", existing)
	}
}

// failingLastSeenCreate fails creates of last-seen keys while fail is set.
// Forget creates the removal marker when the account has no record, so this
// fails its removal. The bound handle reads and updates through raw stream
// requests, which a wrapper cannot intercept.
type failingLastSeenCreate struct {
	jetstream.KeyValue
	fail atomic.Bool
}

func (kv *failingLastSeenCreate) Create(ctx context.Context, key string, value []byte, opts ...jetstream.KVCreateOpt) (uint64, error) {
	if kv.fail.Load() && strings.HasPrefix(key, LastSeenRuntimeStatePrefix) {
		return 0, errors.New("injected last-seen create failure")
	}
	return kv.KeyValue.Create(ctx, key, value, opts...)
}

// lastSeenIsRemovalMarker reports whether the key holds the removal marker.
func lastSeenIsRemovalMarker(t *testing.T, c *ChattoCore, key string) bool {
	t.Helper()
	entry, err := c.storage.runtimeStateKV.Get(testContext(t), key)
	if errors.Is(err, jetstream.ErrKeyNotFound) {
		return false
	}
	require.NoError(t, err)
	return isLastSeenRemovalMarker(entry.Value())
}

// TestDeletedAccountLastSeenCleanupIsDurable checks that the
// user_key_shredding job, which account deletion requests, writes the removal
// marker when its first attempt fails. Without the marker, a write that is
// still in progress could store a record without a TTL for a deleted account.
func TestDeletedAccountLastSeenCleanupIsDurable(t *testing.T) {
	c, _ := newTestCore(t)
	faults := &failingLastSeenCreate{KeyValue: c.storage.runtimeStateKV.KeyValue}
	faults.fail.Store(true)
	c.lastSeen.kv = bindTestKeyValue(t, c.js, faults)
	startCoreServices(t, c)
	ctx := testContext(t)

	_, err := c.storage.jobsStream.PauseConsumer(ctx, cleanupJobsConsumerName, time.Now().Add(time.Minute))
	require.NoError(t, err)
	user, err := c.CreateUser(ctx, SystemActorID, "last-seen-cleanup", "Last Seen Cleanup", "password123")
	require.NoError(t, err)
	key := lastSeenRuntimeStateKey(user.GetId())

	require.NoError(t, c.DeleteUser(ctx, SystemActorID, user.GetId()))
	_, err = c.storage.runtimeStateKV.Get(ctx, key)
	require.ErrorIs(t, err, jetstream.ErrKeyNotFound, "the failed first attempt must leave the marker to the job")

	faults.fail.Store(false)
	_, err = c.storage.jobsStream.ResumeConsumer(ctx, cleanupJobsConsumerName)
	require.NoError(t, err)
	require.Eventually(t, func() bool { return lastSeenIsRemovalMarker(t, c, key) }, 5*time.Second, 10*time.Millisecond)
}

// TestKeyShreddingDeletesLastSeen checks that key shredding replaces the record
// with the removal marker, and that the writer treats a shredded account as
// removed.
func TestKeyShreddingDeletesLastSeen(t *testing.T) {
	c := setupTestCoreWithEncryption(t)
	ctx := testContext(t)
	user, err := c.CreateUser(ctx, SystemActorID, "last-seen-shred", "Last Seen Shred", "password123")
	require.NoError(t, err)
	key := lastSeenRuntimeStateKey(user.GetId())
	value, err := proto.Marshal(&runtimestatev1.LastSeenState{Day: timestamppb.New(LastSeenDay(time.Now()))})
	require.NoError(t, err)
	_, err = c.storage.runtimeStateKV.Put(ctx, key, value)
	require.NoError(t, err)
	require.NoError(t, c.DeleteUserEncryptionKeyAs(ctx, user.GetId(), user.GetId()))
	require.True(t, lastSeenIsRemovalMarker(t, c, key))
	exists, err := c.accountExists(ctx, user.GetId())
	require.NoError(t, err)
	require.False(t, exists, "a shredded account must not get a new record")
}
