package core

import (
	"context"
	"errors"
	"sync"
	"time"

	"github.com/charmbracelet/log"
	"github.com/nats-io/nats.go/jetstream"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/timestamppb"

	runtimestatev1 "github.com/chattocorp/chatto/cli/internal/pb/chatto/core/runtime_state/v1"
)

const (
	// LastSeenRuntimeStatePrefix starts the RUNTIME_STATE keys
	// `last_seen.{userId}`. Each value is a LastSeenState: the latest UTC day
	// on which the account used Chatto. The keys have no TTL. The exporter
	// reads them for chatto_accounts.
	LastSeenRuntimeStatePrefix = "last_seen."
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
// account in this process. Other replicas write their own once a day too;
// they write the same day. It never waits for NATS on the request path and
// never fails a request. A failed write is logged and retried on the next use.
type lastSeenRecorder struct {
	kv     jetstream.KeyValue
	logger *log.Logger
	// exists reports whether an account still exists. The writer checks it
	// before each write, so a use just before a deletion does not write the
	// key again after the deletion removed it.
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

func newLastSeenRecorder(kv jetstream.KeyValue, logger *log.Logger, exists func(ctx context.Context, userID string) (bool, error)) *lastSeenRecorder {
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

// Forget deletes the record of a deleted or shredded account. The deletion
// stays complete if this cleanup fails.
func (r *lastSeenRecorder) Forget(ctx context.Context, userID string) {
	if r == nil || userID == "" {
		return
	}
	r.mu.Lock()
	delete(r.written, userID)
	r.mu.Unlock()
	if err := r.kv.Delete(ctx, lastSeenRuntimeStateKey(userID)); err != nil && !errors.Is(err, jetstream.ErrKeyNotFound) && r.logger != nil {
		r.logger.Warn("Failed to delete the last-seen record of a removed account", "error", err)
	}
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
	_, err = r.kv.Put(ctx, lastSeenRuntimeStateKey(write.userID), value)
	return err
}

// LastSeenDayFromValue decodes a `last_seen.{userId}` value. ok is false for
// a value that is not a valid LastSeenState.
func LastSeenDayFromValue(value []byte) (day time.Time, ok bool) {
	var state runtimestatev1.LastSeenState
	if err := proto.Unmarshal(value, &state); err != nil || !state.GetDay().IsValid() {
		return time.Time{}, false
	}
	return state.GetDay().AsTime(), true
}

// accountExists reports whether the account exists and is not deleted.
func (c *ChattoCore) accountExists(ctx context.Context, userID string) (bool, error) {
	if _, err := c.GetUser(ctx, userID); err != nil {
		if errors.Is(err, ErrNotFound) {
			return false, nil
		}
		return false, err
	}
	return true, nil
}
