package sessions

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/nats-io/nats.go/jetstream"
)

var (
	// ErrInventoryUnavailable means the process-wide session inventory has not
	// completed startup or stopped consuming its authoritative KV source.
	ErrInventoryUnavailable = errors.New("session inventory unavailable")
)

// BrowserSession is the non-sensitive view of an active first-party browser
// session: only its lifecycle timestamps. It never carries the bearer, the
// storage key, or browser and network metadata.
type BrowserSession struct {
	CreatedAt  time.Time
	LastSeenAt time.Time
	ExpiresAt  time.Time
}

type inventoryEntry struct {
	Key     string
	Session Session
}

// RunInventory maintains the one process-wide in-memory index of encrypted
// browser-session KV records. Runtime KV remains authoritative for every
// mutation; this model exists only to make account-scoped enumeration cheap.
func (s *Service) RunInventory(ctx context.Context) (runErr error) {
	s.inventoryMu.Lock()
	if s.inventoryStarted {
		s.inventoryMu.Unlock()
		return fmt.Errorf("session inventory already started")
	}
	s.inventoryStarted = true
	s.inventoryMu.Unlock()

	defer func() {
		if runErr != nil && !errors.Is(runErr, context.Canceled) && !errors.Is(runErr, context.DeadlineExceeded) {
			s.failInventory(runErr)
		}
	}()

	watcher, err := s.kv.Watch(ctx, "session.*")
	if err != nil {
		return fmt.Errorf("watch browser sessions: %w", err)
	}
	defer watcher.Stop()

	ready := false
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case entry, ok := <-watcher.Updates():
			if !ok {
				if err := ctx.Err(); err != nil {
					return err
				}
				return fmt.Errorf("browser session watcher stopped: %w", ErrInventoryUnavailable)
			}
			if entry == nil {
				if !ready {
					s.markInventoryReady()
					ready = true
				}
				continue
			}
			s.applyInventoryEntry(entry)
		}
	}
}

// WaitForInventoryStartup blocks until the watcher has received the complete
// initial KV snapshot or reports a fatal startup failure.
func (s *Service) WaitForInventoryStartup(ctx context.Context) error {
	select {
	case <-s.inventoryReady:
		return nil
	default:
	}
	select {
	case <-s.inventoryReady:
		return nil
	case <-s.inventoryFailed:
		s.inventoryMu.RLock()
		err := s.inventoryErr
		s.inventoryMu.RUnlock()
		if err == nil {
			return ErrInventoryUnavailable
		}
		return err
	case <-ctx.Done():
		return ctx.Err()
	}
}

// List returns the account's currently valid browser sessions, most recently
// active first. Callers must authorize access to the account; Administration
// is the only caller.
func (s *Service) List(ctx context.Context, accountID string) ([]BrowserSession, error) {
	if strings.TrimSpace(accountID) == "" {
		return nil, ErrNotFound
	}
	if err := s.WaitForInventoryStartup(ctx); err != nil {
		return nil, fmt.Errorf("list browser sessions: %w", err)
	}
	// Resolve once, outside the inventory lock. An outage is not revocation.
	var version uint64
	if s.authenticationVersion != nil {
		v, ok, err := s.authenticationVersion(ctx, accountID)
		if err != nil {
			return nil, err
		}
		if !ok {
			return nil, ErrNotFound
		}
		version = v
	}
	now := s.now().UTC()

	s.inventoryMu.RLock()
	keys := s.inventoryByAccount[accountID]
	views := make([]BrowserSession, 0, len(keys))
	for key := range keys {
		entry, ok := s.inventoryByKey[key]
		if !ok || !s.sessionActive(entry.Session, now, version) {
			continue
		}
		views = append(views, BrowserSession{
			CreatedAt: entry.Session.CreatedAt, LastSeenAt: entry.Session.LastSeenAt, ExpiresAt: entry.Session.ExpiresAt,
		})
	}
	s.inventoryMu.RUnlock()

	sort.Slice(views, func(i, j int) bool {
		return views[i].LastSeenAt.After(views[j].LastSeenAt)
	})
	return views, nil
}

func (s *Service) applyInventoryEntry(entry jetstream.KeyValueEntry) {
	s.inventoryMu.Lock()
	defer s.inventoryMu.Unlock()

	s.removeInventoryKeyLocked(entry.Key())
	if entry.Operation() == jetstream.KeyValuePut {
		if state, err := s.open(entry.Key(), entry.Value()); err == nil {
			indexed := inventoryEntry{Key: entry.Key(), Session: state}
			s.inventoryByKey[entry.Key()] = indexed
			keys := s.inventoryByAccount[state.AccountID]
			if keys == nil {
				keys = make(map[string]struct{})
				s.inventoryByAccount[state.AccountID] = keys
			}
			keys[entry.Key()] = struct{}{}
		}
	}
	if entry.Revision() > s.inventoryRevision {
		s.inventoryRevision = entry.Revision()
	}
	s.signalInventoryChangeLocked()
}

func (s *Service) removeInventoryKeyLocked(key string) {
	previous, ok := s.inventoryByKey[key]
	if !ok {
		return
	}
	delete(s.inventoryByKey, key)
	keys := s.inventoryByAccount[previous.Session.AccountID]
	delete(keys, key)
	if len(keys) == 0 {
		delete(s.inventoryByAccount, previous.Session.AccountID)
	}
}

func (s *Service) sessionActive(state Session, now time.Time, version uint64) bool {
	if !now.Before(state.ExpiresAt) {
		return false
	}
	if s.authenticationVersion != nil {
		return version == state.AuthenticationVersion
	}
	return true
}

func (s *Service) waitForInventoryRevision(ctx context.Context, revision uint64) error {
	for {
		s.inventoryMu.RLock()
		started := s.inventoryStarted
		current := s.inventoryRevision
		changed := s.inventoryChanged
		err := s.inventoryErr
		s.inventoryMu.RUnlock()
		if !started {
			return nil
		}
		if err != nil {
			return errors.Join(ErrInventoryUnavailable, err)
		}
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

func (s *Service) markInventoryReady() {
	s.inventoryMu.Lock()
	defer s.inventoryMu.Unlock()
	select {
	case <-s.inventoryReady:
	default:
		close(s.inventoryReady)
	}
	s.signalInventoryChangeLocked()
}

func (s *Service) failInventory(err error) {
	s.inventoryMu.Lock()
	defer s.inventoryMu.Unlock()
	if s.inventoryErr == nil {
		s.inventoryErr = err
		close(s.inventoryFailed)
		s.signalInventoryChangeLocked()
	}
}

func (s *Service) signalInventoryChangeLocked() {
	close(s.inventoryChanged)
	s.inventoryChanged = make(chan struct{})
}
