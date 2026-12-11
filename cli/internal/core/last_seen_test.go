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
	recorder := newLastSeenRecorder(kv, nil, func(_ context.Context, userID string, _ bool) (bool, error) {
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

	// Forget deletes the record, and the next use writes it again.
	if err := recorder.Forget(ctx, "U1"); err != nil {
		t.Fatalf("Forget: %v", err)
	}
	if seen, _ := stored("U1"); !seen.IsZero() {
		t.Fatalf("forgotten account has last seen %v", seen)
	}
	recorder.Record("U1", next.Add(2*time.Hour))
	if writes := drainLastSeen(t, recorder); writes != 1 {
		t.Fatalf("writes after Forget = %d, want 1", writes)
	}
}

func TestLastSeenRecorderRetriesAfterFailure(t *testing.T) {
	kv := newRuntimeStateTestKV(t)
	failures := 1
	recorder := newLastSeenRecorder(kv, nil, func(context.Context, string, bool) (bool, error) {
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

// TestLastSeenRecorderDeletionDuringWrite covers a deletion that removes the
// key between the writer's first check and its Put. The check after the Put
// sees the deletion and removes the record again.
func TestLastSeenRecorderDeletionDuringWrite(t *testing.T) {
	kv := newRuntimeStateTestKV(t)
	recorder := newLastSeenRecorder(kv, nil, func(_ context.Context, _ string, current bool) (bool, error) {
		// The deletion fact is in EVT, but this process applies it only
		// when it waits for the account's events.
		return !current, nil
	})
	recorder.Record("U1", time.Date(2026, 12, 11, 9, 0, 0, 0, time.UTC))
	drainLastSeen(t, recorder)
	if _, err := kv.Get(testContext(t), lastSeenRuntimeStateKey("U1")); !errors.Is(err, jetstream.ErrKeyNotFound) {
		t.Fatalf("record of a deleted account: %v, want not found", err)
	}
}

// failingLastSeenDelete fails deletes of last-seen keys while fail is set.
type failingLastSeenDelete struct {
	jetstream.KeyValue
	fail atomic.Bool
}

func (kv *failingLastSeenDelete) Delete(ctx context.Context, key string, opts ...jetstream.KVDeleteOpt) error {
	if kv.fail.Load() && strings.HasPrefix(key, LastSeenRuntimeStatePrefix) {
		return errors.New("injected last-seen delete failure")
	}
	return kv.KeyValue.Delete(ctx, key, opts...)
}

// TestDeletedAccountLastSeenCleanupIsDurable checks that the
// user_key_shredding job, which account deletion requests, deletes the record
// when its first attempt fails. The record has no TTL, so nothing else would
// remove it.
func TestDeletedAccountLastSeenCleanupIsDurable(t *testing.T) {
	c, _ := newTestCore(t)
	faults := &failingLastSeenDelete{KeyValue: c.storage.runtimeStateKV}
	faults.fail.Store(true)
	c.lastSeen.kv = faults
	startCoreServices(t, c)
	ctx := testContext(t)

	_, err := c.storage.jobsStream.PauseConsumer(ctx, cleanupJobsConsumerName, time.Now().Add(time.Minute))
	require.NoError(t, err)
	user, err := c.CreateUser(ctx, SystemActorID, "last-seen-cleanup", "Last Seen Cleanup", "password123")
	require.NoError(t, err)
	key := lastSeenRuntimeStateKey(user.GetId())
	value, err := proto.Marshal(&runtimestatev1.LastSeenState{Day: timestamppb.New(LastSeenDay(time.Now()))})
	require.NoError(t, err)
	_, err = c.storage.runtimeStateKV.Put(ctx, key, value)
	require.NoError(t, err)

	require.NoError(t, c.DeleteUser(ctx, SystemActorID, user.GetId()))
	_, err = c.storage.runtimeStateKV.Get(ctx, key)
	require.NoError(t, err, "the failed first attempt must leave the record for the job")

	faults.fail.Store(false)
	_, err = c.storage.jobsStream.ResumeConsumer(ctx, cleanupJobsConsumerName)
	require.NoError(t, err)
	require.Eventually(t, func() bool {
		_, err := c.storage.runtimeStateKV.Get(ctx, key)
		return errors.Is(err, jetstream.ErrKeyNotFound)
	}, 5*time.Second, 10*time.Millisecond)
}

// TestKeyShreddingDeletesLastSeen checks that key shredding deletes the record
// and that the writer treats a shredded account as removed, so a later write
// does not keep a record.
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
	_, err = c.storage.runtimeStateKV.Get(ctx, key)
	require.ErrorIs(t, err, jetstream.ErrKeyNotFound)
	exists, err := c.accountExists(ctx, user.GetId(), true)
	require.NoError(t, err)
	require.False(t, exists, "a shredded account must not get a new record")
}
