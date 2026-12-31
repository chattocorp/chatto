package core

import (
	"context"
	"errors"
	"maps"
	"sync"
	"time"

	"github.com/nats-io/nats.go/jetstream"
)

// messageUIIndex mirrors only live snapshot keys. Neither authorization nor
// document reads depend on it. One ordered watch covers all rooms.
type messageUIIndex struct {
	kv       jetstream.KeyValue
	ready    chan struct{}
	resync   chan chan error
	mu       sync.RWMutex
	keys     map[string]uint64
	revision uint64
	changed  chan struct{}
}

func newMessageUIIndex(kv jetstream.KeyValue) *messageUIIndex {
	return &messageUIIndex{kv: kv, ready: make(chan struct{}), resync: make(chan chan error)}
}

// HasMessageUI is a timeline hint. Pass the original message ID for echoes.
func (c *ChattoCore) HasMessageUI(room, id string) bool {
	i := c.messageUI
	i.mu.RLock()
	defer i.mu.RUnlock()
	_, ok := i.keys[uiKey(room, id)]
	return ok
}

// snapshot returns the revisions of the last complete watch, including
// live updates. Cleanup may race a replacement or a watcher rebuild.
func (i *messageUIIndex) snapshot() map[string]uint64 {
	i.mu.RLock()
	defer i.mu.RUnlock()
	return maps.Clone(i.keys)
}

func (i *messageUIIndex) waitReady(ctx context.Context) error {
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-i.ready:
		return nil
	}
}

func (i *messageUIIndex) resynchronize(ctx context.Context) error {
	return requestResync(ctx, i.resync)
}

// A successful mutation must be visible to subsequent local timeline reads.
func (i *messageUIIndex) wait(ctx context.Context, revision uint64) error {
	for {
		i.mu.Lock()
		if i.revision >= revision {
			i.mu.Unlock()
			return nil
		}
		if i.changed == nil {
			i.changed = make(chan struct{})
		}
		changed := i.changed
		i.mu.Unlock()
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-changed:
		}
	}
}

func (i *messageUIIndex) advance(revision uint64) {
	i.revision = revision
	if i.changed != nil {
		close(i.changed)
		i.changed = nil
	}
}

func applyUIKey(keys map[string]uint64, entry jetstream.KeyValueEntry) {
	if entry.Operation() == jetstream.KeyValuePut {
		keys[entry.Key()] = entry.Revision()
	} else {
		delete(keys, entry.Key())
	}
}

func (i *messageUIIndex) run(ctx context.Context) error {
	var done chan error
	for {
		watcher, err := i.kv.WatchFiltered(ctx, []string{uiPrefix + ">"}, jetstream.MetaOnly())
		if err != nil {
			if done == nil {
				return err
			}
			// A second interruption during NATS recovery must not stop the core.
			select {
			case <-ctx.Done():
				done <- ctx.Err()
				return ctx.Err()
			case <-time.After(natsRecoveryRetryWait):
				continue
			}
		}
		done, err = i.consume(ctx, watcher.Updates(), done)
		watcher.Stop()
		if err != nil {
			return err
		}
	}
}

func (i *messageUIIndex) consume(ctx context.Context, updates <-chan jetstream.KeyValueEntry, done chan error) (chan error, error) {
	// Keep serving the previous complete set while a new watch catches up.
	pending := make(map[string]uint64)
	var revision uint64
	var restart <-chan chan error
	for {
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case request := <-restart:
			return request, nil
		case e, ok := <-updates:
			if !ok {
				err := errors.New("message UI watch stopped")
				if done != nil {
					done <- err
				}
				return nil, err
			}
			if e == nil {
				i.mu.Lock()
				i.keys = pending
				i.advance(revision)
				i.mu.Unlock()
				pending = nil
				if done == nil {
					close(i.ready)
				} else {
					done <- nil
					done = nil
				}
				restart = i.resync
			} else if pending != nil {
				applyUIKey(pending, e)
				revision = max(revision, e.Revision())
			} else {
				i.mu.Lock()
				applyUIKey(i.keys, e)
				i.advance(e.Revision())
				i.mu.Unlock()
			}
		}
	}
}
