package ratelimit

import "sync"

// state is the GCRA state of one key. revision is the key-value revision of
// the shared record that holds tat, or 0 when the record does not exist. The
// local backend does not use revision.
type state struct {
	tat      int64
	revision uint64
}

// stateCache keeps the state of at most max keys in process memory. For the
// local backend, it is the only copy of the state. For the shared backend, it
// is a cache of the shared records, so that an eviction costs only a read.
type stateCache struct {
	mu      sync.Mutex
	max     int
	entries map[string]state
}

func newStateCache(maxKeys int) *stateCache {
	return &stateCache{max: maxKeys, entries: make(map[string]state)}
}

// update calls fn with the state of key, and stores the state that fn
// returns. fn runs under the cache lock, so it must not block.
func (c *stateCache) update(key string, now int64, fn func(current state, known bool) state) {
	c.mu.Lock()
	defer c.mu.Unlock()
	current, known := c.entries[key]
	next := fn(current, known)
	if !known {
		c.makeRoom(now)
	}
	c.entries[key] = next
}

func (c *stateCache) get(key string) (state, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	current, known := c.entries[key]
	return current, known
}

// keep stores next for key, unless the cache already holds a newer revision.
// Concurrent calls on one replica can finish in any order. Stream revisions
// only increase, so a call that finishes late cannot replace the state that a
// later write stored. The local backend uses revision 0, so it always stores.
func (c *stateCache) keep(key string, next state, now int64) {
	c.update(key, now, func(cached state, known bool) state {
		if known && cached.revision > next.revision {
			return cached
		}
		return next
	})
}

// forget removes the state of key when it still holds revision: the revision
// that a failed operation used. A newer state that a concurrent call stored
// stays.
func (c *stateCache) forget(key string, revision uint64) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if cached, known := c.entries[key]; known && cached.revision == revision {
		delete(c.entries, key)
	}
}

// makeRoom frees space for one new key when the cache is full. It first
// removes the keys whose TAT is in the past: they have their complete burst,
// the same as a key without state. When no key is idle, it removes an
// arbitrary eighth of the keys, so that the scan runs at most once for every
// max/8 new keys. A removed local key gets its complete burst again. An
// application that needs a strict bound over all keys declares a second bucket
// with one constant key.
func (c *stateCache) makeRoom(now int64) {
	if len(c.entries) < c.max {
		return
	}
	for key, entry := range c.entries {
		if entry.tat <= now {
			delete(c.entries, key)
		}
	}
	if len(c.entries) < c.max {
		return
	}
	remove := max(1, c.max/8)
	for key := range c.entries {
		if remove == 0 {
			break
		}
		delete(c.entries, key)
		remove--
	}
}
