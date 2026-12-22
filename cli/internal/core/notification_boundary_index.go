package core

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/charmbracelet/log"
	"github.com/nats-io/nats.go/jetstream"
)

const notificationReadBoundaryFilterAll = notificationReadBoundaryKeyPrefix + ">"

type notificationReadBoundaryScope struct {
	userID            string
	roomID            string
	threadRootEventID string
}

type notificationReadBoundaryEntry struct {
	boundary notificationReadBoundary
	revision uint64
	deleted  bool
}

// notificationBoundaryIndex maintains the process-local mirror of notification
// read boundaries in RUNTIME_STATE. The KV bucket remains authoritative; one
// watcher supplies the initial latest-value snapshot and every later update
// from local or remote replicas.
type notificationBoundaryIndex struct {
	kv     jetstream.KeyValue
	logger *log.Logger

	mu         sync.RWMutex
	read       map[string]notificationReadBoundaryEntry
	changed    chan struct{}
	ready      chan struct{}
	synced     bool
	readWake   chan struct{}
	readDirty  map[notificationReadBoundaryScope]struct{}
	fullRepair bool

	resyncRequests chan chan error
}

func newNotificationBoundaryIndex(kv jetstream.KeyValue, logger *log.Logger) *notificationBoundaryIndex {
	return &notificationBoundaryIndex{
		kv:             kv,
		logger:         logger,
		read:           make(map[string]notificationReadBoundaryEntry),
		changed:        make(chan struct{}),
		ready:          make(chan struct{}),
		readWake:       make(chan struct{}, 1),
		readDirty:      make(map[notificationReadBoundaryScope]struct{}),
		resyncRequests: make(chan chan error),
	}
}

// run watches notification boundary keys until ctx is cancelled.
func (i *notificationBoundaryIndex) run(ctx context.Context) error {
	if i.logger != nil {
		defer i.logger.Debug("Notification boundary index stopped")
	}

	var pendingResync chan error
	for {
		watcher, err := watchKeyFilters(ctx, i.kv, []string{
			notificationReadBoundaryFilterAll,
		})
		if err != nil {
			if pendingResync != nil {
				select {
				case <-ctx.Done():
					pendingResync <- ctx.Err()
					return ctx.Err()
				case <-time.After(natsRecoveryRetryWait):
					continue
				}
			}
			return fmt.Errorf("notification boundary index: create watcher: %w", err)
		}

		restart := false
		for !restart {
			var resyncRequests <-chan chan error
			if pendingResync == nil {
				resyncRequests = i.resyncRequests
			}
			select {
			case <-ctx.Done():
				watcher.Stop()
				if pendingResync != nil {
					pendingResync <- ctx.Err()
				}
				return ctx.Err()
			case pendingResync = <-resyncRequests:
				i.resetSnapshot()
				restart = true
			case entry, ok := <-watcher.Updates():
				if !ok {
					watcher.Stop()
					if err := ctx.Err(); err != nil {
						return err
					}
					return fmt.Errorf("notification boundary index: watcher stopped")
				}
				if entry == nil {
					i.completeSync(pendingResync != nil)
					if pendingResync != nil {
						pendingResync <- nil
						pendingResync = nil
					}
					continue
				}
				if err := i.apply(entry); err != nil {
					watcher.Stop()
					return err
				}
			}
		}
		watcher.Stop()
	}
}

func (i *notificationBoundaryIndex) resetSnapshot() {
	i.mu.Lock()
	defer i.mu.Unlock()
	i.read = make(map[string]notificationReadBoundaryEntry)
	i.synced = false
	i.ready = make(chan struct{})
	close(i.changed)
	i.changed = make(chan struct{})
}

func (i *notificationBoundaryIndex) completeSync(fullRepair bool) {
	i.mu.Lock()
	if !i.synced {
		i.synced = true
		close(i.ready)
		if i.logger != nil {
			i.logger.Debug("Notification boundary index sync complete",
				"read_boundaries", len(i.read),
			)
		}
	}
	if fullRepair {
		i.fullRepair = true
		i.signalReadChangeLocked()
	}
	i.mu.Unlock()
}

func (i *notificationBoundaryIndex) apply(entry jetstream.KeyValueEntry) error {
	key := entry.Key()
	scope, ok := parseNotificationReadBoundaryKey(key)
	if !ok {
		return nil
	}

	i.mu.Lock()
	defer i.mu.Unlock()
	if entry.Revision() <= i.read[key].revision {
		return nil
	}
	next := notificationReadBoundaryEntry{
		revision: entry.Revision(),
		deleted:  entry.Operation() == jetstream.KeyValueDelete || entry.Operation() == jetstream.KeyValuePurge,
	}
	if !next.deleted {
		boundary, err := decodeNotificationReadBoundary(entry.Value())
		if err != nil {
			return fmt.Errorf("decode %s: %w", key, err)
		}
		next.boundary = boundary
	}
	i.read[key] = next
	if i.synced {
		i.readDirty[scope] = struct{}{}
		i.signalReadChangeLocked()
	}
	close(i.changed)
	i.changed = make(chan struct{})
	return nil
}

func (i *notificationBoundaryIndex) signalReadChangeLocked() {
	select {
	case i.readWake <- struct{}{}:
	default:
	}
}

func (i *notificationBoundaryIndex) readChanges() <-chan struct{} { return i.readWake }

func (i *notificationBoundaryIndex) takeReadChanges() ([]notificationReadBoundaryScope, bool) {
	i.mu.Lock()
	defer i.mu.Unlock()
	scopes := make([]notificationReadBoundaryScope, 0, len(i.readDirty))
	for scope := range i.readDirty {
		scopes = append(scopes, scope)
	}
	clear(i.readDirty)
	full := i.fullRepair
	i.fullRepair = false
	return scopes, full
}

func (i *notificationBoundaryIndex) requeueReadChanges(scopes []notificationReadBoundaryScope, full bool) {
	i.mu.Lock()
	defer i.mu.Unlock()
	if full {
		i.fullRepair = true
		return
	}
	for _, scope := range scopes {
		i.readDirty[scope] = struct{}{}
	}
}

// readBoundaryNow returns the indexed read boundary without waiting for the
// initial sync. Callers wait once with waitReady before they take other locks,
// because this lookup can run while the notification decision projection's
// lock is held.
func (i *notificationBoundaryIndex) readBoundaryNow(userID, roomID, threadRootEventID string) (notificationReadBoundary, bool) {
	i.mu.RLock()
	defer i.mu.RUnlock()
	var boundary notificationReadBoundary
	include := func(room, thread string) {
		entry := i.read[notificationReadBoundaryKey(userID, room, thread)]
		if !entry.deleted {
			boundary.targetSequence = max(boundary.targetSequence, entry.boundary.targetSequence)
		}
	}
	include(roomID, threadRootEventID)
	if threadRootEventID != roomAndThreadsScope {
		include(roomID, roomAndThreadsScope)
	}
	if roomID != allRoomsScope {
		include(allRoomsScope, roomAndThreadsScope)
	}
	return boundary, boundary.targetSequence != 0
}

func (i *notificationBoundaryIndex) readBoundary(ctx context.Context, userID, roomID, threadRootEventID string) (notificationReadBoundary, bool, error) {
	if err := i.waitReady(ctx); err != nil {
		return notificationReadBoundary{}, false, err
	}
	boundary, exists := i.readBoundaryNow(userID, roomID, threadRootEventID)
	return boundary, exists, nil
}

func (i *notificationBoundaryIndex) waitForRevision(ctx context.Context, key string, revision uint64) error {
	if err := i.waitReady(ctx); err != nil {
		return err
	}
	for {
		i.mu.RLock()
		current := i.read[key].revision
		changed := i.changed
		i.mu.RUnlock()
		if current >= revision {
			return nil
		}
		select {
		case <-changed:
		case <-ctx.Done():
			return ctx.Err()
		}
	}
}

func (i *notificationBoundaryIndex) waitReady(ctx context.Context) error {
	for {
		i.mu.RLock()
		if i.synced {
			i.mu.RUnlock()
			return nil
		}
		ready := i.ready
		i.mu.RUnlock()
		select {
		case <-ready:
		case <-ctx.Done():
			return ctx.Err()
		}
	}
}

func (i *notificationBoundaryIndex) resync(ctx context.Context) error {
	done := make(chan error, 1)
	select {
	case i.resyncRequests <- done:
	case <-ctx.Done():
		return ctx.Err()
	}
	select {
	case err := <-done:
		return err
	case <-ctx.Done():
		return ctx.Err()
	}
}

func parseNotificationReadBoundaryKey(key string) (notificationReadBoundaryScope, bool) {
	parts := strings.Split(key, ".")
	prefix := strings.TrimSuffix(notificationReadBoundaryKeyPrefix, ".")
	if (len(parts) != 3 && len(parts) != 4) || parts[0] != prefix || parts[1] == "" || parts[2] == "" {
		return notificationReadBoundaryScope{}, false
	}
	scope := notificationReadBoundaryScope{userID: parts[1], roomID: parts[2]}
	if len(parts) == 4 {
		if parts[3] == "" {
			return notificationReadBoundaryScope{}, false
		}
		scope.threadRootEventID = parts[3]
	}
	return scope, true
}
