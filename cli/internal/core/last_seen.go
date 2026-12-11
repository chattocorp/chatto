package core

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"

	"github.com/charmbracelet/log"
	"github.com/nats-io/nats.go/jetstream"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/timestamppb"

	runtimestatev1 "github.com/chattocorp/chatto/cli/internal/pb/chatto/core/runtime_state/v1"
	"github.com/chattocorp/chatto/pkg/jetstreamutil"
)

const (
	// LastSeenRuntimeStatePrefix starts the RUNTIME_STATE keys
	// `last_seen.{userId}`. Each value is a LastSeenState: the latest UTC day
	// on which the account used Chatto. The keys have no TTL. A removed
	// account has a removal marker, a LastSeenState without a day, for
	// lastSeenRemovalMarkerTTL. The exporter reads the keys for
	// chatto_accounts.
	LastSeenRuntimeStatePrefix = "last_seen."
	// lastSeenRemovalMarkerTTL is how long the removal marker of a deleted or
	// shredded account stays. It must be longer than any write that started
	// before the removal: a write that finds the marker stores nothing. A
	// removed account cannot authenticate, so no new writes start for it.
	lastSeenRemovalMarkerTTL = 24 * time.Hour
	// lastSeenConflictRetries bounds the retries after a revision conflict.
	lastSeenConflictRetries = 8
	// lastSeenQueueSize bounds the writes that wait for the writer. When the
	// queue is full, a use is not recorded, and the next use tries again.
	lastSeenQueueSize = 1024
	// lastSeenWriteTimeout bounds one write.
	lastSeenWriteTimeout = 5 * time.Second
)

func lastSeenRuntimeStateKey(userID string) string {
	return LastSeenRuntimeStatePrefix + userID
}

// LastSeenDay returns midnight UTC at the start of the day of t.
func LastSeenDay(t time.Time) time.Time {
	return t.UTC().Truncate(24 * time.Hour)
}

// credentialCountsAsUse reports whether a request with this validated human
// credential counts as use of Chatto for `last_seen`. Cookie sessions and
// all general bearer sessions count, also OAuth clients, because a person
// who chats through any full client uses Chatto. A credential that is bound
// to a resource or to scopes does not count: MCP servers and similar
// integrations use such credentials in the background. Change the rule here
// only.
func credentialCountsAsUse(credential ValidatedRuntimeCredential) bool {
	return credential.Resource == "" && len(credential.Scopes) == 0
}

// lastSeenRecorder writes `last_seen.{userId}` at most once a day for each
// account in this process. A replica that finds the day already stored
// writes nothing. It never waits for NATS on the request path and never
// fails a request. A failed write is logged and retried on the next use.
type lastSeenRecorder struct {
	kv     *jetstreamutil.KeyValue
	logger *log.Logger
	// exists reports whether an account still exists in this process's
	// projection. It only saves writes for removed accounts; the removal
	// marker is the fence. See write.
	exists func(ctx context.Context, userID string) (bool, error)
	queue  chan lastSeenWrite

	mu sync.Mutex
	// day is the day of the entries in written.
	day time.Time
	// written holds the accounts that this process wrote or queued for day.
	written map[string]struct{}
}

type lastSeenWrite struct {
	userID string
	day    time.Time
}

func newLastSeenRecorder(kv *jetstreamutil.KeyValue, logger *log.Logger, exists func(ctx context.Context, userID string) (bool, error)) *lastSeenRecorder {
	return &lastSeenRecorder{
		kv:      kv,
		logger:  logger,
		exists:  exists,
		queue:   make(chan lastSeenWrite, lastSeenQueueSize),
		written: make(map[string]struct{}),
	}
}

// Record notes a use of Chatto by userID at now. The first use of each
// account on a UTC day queues one write.
func (r *lastSeenRecorder) Record(userID string, now time.Time) {
	if r == nil || userID == "" || userID == SystemActorID {
		return
	}
	day := LastSeenDay(now)
	r.mu.Lock()
	if day.After(r.day) {
		r.day = day
		r.written = make(map[string]struct{})
	} else if day.Before(r.day) {
		r.mu.Unlock()
		return
	}
	if _, ok := r.written[userID]; ok {
		r.mu.Unlock()
		return
	}
	r.written[userID] = struct{}{}
	r.mu.Unlock()

	select {
	case r.queue <- lastSeenWrite{userID: userID, day: day}:
	default:
		r.unmark(userID, day)
	}
}

// unmark lets the next use of the account on day try again.
func (r *lastSeenRecorder) unmark(userID string, day time.Time) {
	r.mu.Lock()
	if r.day.Equal(day) {
		delete(r.written, userID)
	}
	r.mu.Unlock()
}

// Forget replaces the record of a deleted or shredded account with a
// removal marker that expires after lastSeenRemovalMarkerTTL. It is
// idempotent. The user_key_shredding job calls it until it succeeds; account
// deletion always requests key shredding.
func (r *lastSeenRecorder) Forget(ctx context.Context, userID string) error {
	if r == nil || userID == "" {
		return nil
	}
	r.mu.Lock()
	delete(r.written, userID)
	r.mu.Unlock()
	marker, err := proto.Marshal(&runtimestatev1.LastSeenState{})
	if err != nil {
		return err
	}
	key := lastSeenRuntimeStateKey(userID)
	ttl := runtimeStateRetention(lastSeenRemovalMarkerTTL)
	for range lastSeenConflictRetries {
		entry, err := r.kv.Get(ctx, key)
		switch {
		case errors.Is(err, jetstream.ErrKeyNotFound):
			_, err = r.kv.Create(ctx, key, marker, jetstream.KeyTTL(ttl))
		case err != nil:
			return fmt.Errorf("read last seen: %w", err)
		case isLastSeenRemovalMarker(entry.Value()):
			return nil
		default:
			_, err = r.kv.UpdateWithTTL(ctx, key, marker, entry.Revision(), ttl)
		}
		if err == nil {
			return nil
		}
		if !jetstreamutil.IsSequenceConflict(err) {
			return fmt.Errorf("mark last seen removed: %w", err)
		}
	}
	return fmt.Errorf("mark last seen removed: too much contention")
}

// Run writes the queued records until ctx is cancelled.
func (r *lastSeenRecorder) Run(ctx context.Context) error {
	if r == nil {
		<-ctx.Done()
		return ctx.Err()
	}
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case write := <-r.queue:
			if err := r.write(ctx, write); err != nil {
				r.unmark(write.userID, write.day)
				if ctx.Err() == nil && r.logger != nil {
					r.logger.Warn("Failed to record account use", "error", err)
				}
			}
		}
	}
}

// write stores one record. The record has no TTL, so a write must not store
// it again for a removed account. Forget replaces the record with a removal
// marker. write reads the key first, stores nothing when it finds the
// marker, and writes with the revision that it read. A marker written
// between the read and the write makes the write fail with a revision
// conflict, and the next read finds the marker. This needs no read of EVT.
func (r *lastSeenRecorder) write(ctx context.Context, write lastSeenWrite) error {
	ctx, cancel := context.WithTimeout(ctx, lastSeenWriteTimeout)
	defer cancel()
	exists, err := r.exists(ctx, write.userID)
	if err != nil || !exists {
		return err
	}
	value, err := proto.Marshal(&runtimestatev1.LastSeenState{Day: timestamppb.New(write.day)})
	if err != nil {
		return err
	}
	key := lastSeenRuntimeStateKey(write.userID)
	for range lastSeenConflictRetries {
		entry, err := r.kv.Get(ctx, key)
		switch {
		case errors.Is(err, jetstream.ErrKeyNotFound):
			_, err = r.kv.Create(ctx, key, value)
		case err != nil:
			return err
		case isLastSeenRemovalMarker(entry.Value()):
			return nil
		default:
			if stored, ok := LastSeenDayFromValue(entry.Value()); ok && !stored.Before(write.day) {
				// Another replica stored this day already.
				return nil
			}
			_, err = r.kv.Update(ctx, key, value, entry.Revision())
		}
		if err == nil || !jetstreamutil.IsSequenceConflict(err) {
			return err
		}
	}
	return fmt.Errorf("record last seen: too much contention")
}

// isLastSeenRemovalMarker reports whether a value is the removal marker that
// Forget writes: a valid LastSeenState without a day.
func isLastSeenRemovalMarker(value []byte) bool {
	var state runtimestatev1.LastSeenState
	return proto.Unmarshal(value, &state) == nil && state.GetDay() == nil
}

// LastSeenDayFromValue decodes a `last_seen.{userId}` value. ok is false for
// a removal marker and for a value that is not a valid LastSeenState.
func LastSeenDayFromValue(value []byte) (day time.Time, ok bool) {
	var state runtimestatev1.LastSeenState
	if err := proto.Unmarshal(value, &state); err != nil || !state.GetDay().IsValid() {
		return time.Time{}, false
	}
	return state.GetDay().AsTime(), true
}

// accountExists reports whether the account exists in this process's user
// projection and is neither deleted nor key-shredded.
func (c *ChattoCore) accountExists(ctx context.Context, userID string) (bool, error) {
	if c.userModel.users.Projection().KeyShreddingRequested(userID) {
		return false, nil
	}
	if _, err := c.GetUser(ctx, userID); err != nil {
		if errors.Is(err, ErrNotFound) {
			return false, nil
		}
		return false, err
	}
	return true, nil
}
