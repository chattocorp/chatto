package core

import (
	"context"
	"fmt"
	"sync"
	"time"

	"github.com/chattocorp/chatto/cli/internal/dekstore"
	"github.com/chattocorp/chatto/cli/internal/encryption"
	"github.com/chattocorp/chatto/cli/internal/kms"
	evtv1 "github.com/chattocorp/chatto/cli/internal/pb/chatto/core/evt/v1"
)

type unwrappedDEKCacheKey struct {
	userID        string
	purpose       evtv1.UserDEKPurpose
	epoch         int32
	contentKeyRef string
}

type unwrappedDEKRequestCacheKey struct{}

type unwrappedDEKRequestCache struct {
	mu              sync.Mutex
	values          map[unwrappedDEKCacheKey][]byte
	inFlight        map[unwrappedDEKCacheKey]*unwrappedDEKRequestCacheCall
	userGenerations map[string]uint64
}

type unwrappedDEKRequestCacheCall struct {
	done           chan struct{}
	userGeneration uint64
	key            []byte
	err            error
}

// WithDEKRequestCache returns a child context that caches unwrapped DEKs for
// one request or batch operation. It also collapses concurrent misses for the
// same key in that request. The resolver has a second, process-wide cache with
// a short lifetime; see unwrappedDEKProcessCache.
func WithDEKRequestCache(ctx context.Context) context.Context {
	if ctx == nil {
		ctx = context.Background()
	}
	if _, ok := dekRequestCache(ctx); ok {
		return ctx
	}
	return context.WithValue(ctx, unwrappedDEKRequestCacheKey{}, &unwrappedDEKRequestCache{
		values:          make(map[unwrappedDEKCacheKey][]byte),
		inFlight:        make(map[unwrappedDEKCacheKey]*unwrappedDEKRequestCacheCall),
		userGenerations: make(map[string]uint64),
	})
}

func dekRequestCache(ctx context.Context) (*unwrappedDEKRequestCache, bool) {
	if ctx == nil {
		return nil, false
	}
	cache, ok := ctx.Value(unwrappedDEKRequestCacheKey{}).(*unwrappedDEKRequestCache)
	return cache, ok && cache != nil
}

func forgetDEKRequestCacheUser(ctx context.Context, userID string) {
	cache, ok := dekRequestCache(ctx)
	if !ok || userID == "" {
		return
	}
	cache.forgetUser(userID)
}

// unwrappedDEKCacheLifetime is the longest time that the process keeps an
// unwrapped DEK after it read the DEK from the shared store.
//
// Each unwrap costs two reads of the shared store. Without a process cache,
// a read of N user profiles costs 2N reads for each request, which makes
// directory listings and name searches slow on a large server.
//
// The lifetime is the privacy cost. When a user's keys are physically
// shredded, a replica that has not yet applied the shredding request can use
// a cached key until the lifetime ends. A replica that has applied the request
// does not ask for the key: its projections drop the user's key events, and
// they call ForgetUser. See ADR-007.
const unwrappedDEKCacheLifetime = 5 * time.Minute

// unwrappedDEKCacheMaxEntries bounds the memory of the process cache. A full
// cache does not store new keys until entries expire; reads still work.
const unwrappedDEKCacheMaxEntries = 200_000

// unwrappedDEKProcessCache keeps unwrapped DEKs for a fixed lifetime from the
// time of the unwrap. A cache hit does not extend the lifetime, so the
// lifetime bounds how long a key outlives its physical deletion.
type unwrappedDEKProcessCache struct {
	mu       sync.Mutex
	lifetime time.Duration
	now      func() time.Time
	values   map[unwrappedDEKCacheKey]unwrappedDEKProcessCacheEntry
	// userGenerations counts ForgetUser calls for each user. An unwrap that
	// started before such a call must not store its result.
	userGenerations map[string]uint64
	nextSweep       time.Time
}

type unwrappedDEKProcessCacheEntry struct {
	key     []byte
	expires time.Time
}

func newUnwrappedDEKProcessCache(lifetime time.Duration) *unwrappedDEKProcessCache {
	return &unwrappedDEKProcessCache{
		lifetime:        lifetime,
		now:             time.Now,
		values:          make(map[unwrappedDEKCacheKey]unwrappedDEKProcessCacheEntry),
		userGenerations: make(map[string]uint64),
	}
}

// get returns a copy of an unexpired key and the user's current generation.
func (c *unwrappedDEKProcessCache) get(cacheKey unwrappedDEKCacheKey) ([]byte, uint64, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	generation := c.userGenerations[cacheKey.userID]
	entry, ok := c.values[cacheKey]
	if !ok {
		return nil, generation, false
	}
	if !c.now().Before(entry.expires) {
		c.deleteLocked(cacheKey)
		return nil, generation, false
	}
	return append([]byte(nil), entry.key...), generation, true
}

// put stores a key that was unwrapped while the user had `generation`.
func (c *unwrappedDEKProcessCache) put(cacheKey unwrappedDEKCacheKey, generation uint64, key []byte) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.userGenerations[cacheKey.userID] != generation {
		return
	}
	now := c.now()
	if len(c.values) >= unwrappedDEKCacheMaxEntries || !now.Before(c.nextSweep) {
		for existing, entry := range c.values {
			if !now.Before(entry.expires) {
				c.deleteLocked(existing)
			}
		}
		c.nextSweep = now.Add(c.lifetime)
	}
	if len(c.values) >= unwrappedDEKCacheMaxEntries {
		return
	}
	c.deleteLocked(cacheKey)
	c.values[cacheKey] = unwrappedDEKProcessCacheEntry{
		key:     append([]byte(nil), key...),
		expires: now.Add(c.lifetime),
	}
}

// forgetUser removes every key of a user and rejects unwraps in progress.
func (c *unwrappedDEKProcessCache) forgetUser(userID string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.userGenerations[userID]++
	for cacheKey := range c.values {
		if cacheKey.userID == userID {
			c.deleteLocked(cacheKey)
		}
	}
}

// deleteLocked removes an entry and overwrites its key bytes. Callers hold
// only copies, so the overwrite does not affect a read in progress.
func (c *unwrappedDEKProcessCache) deleteLocked(cacheKey unwrappedDEKCacheKey) {
	if entry, ok := c.values[cacheKey]; ok {
		clear(entry.key)
		delete(c.values, cacheKey)
	}
}

// unwrappedDEKResolver unwraps user DEKs from the shared DEK store. It keeps
// unwrapped keys in a process cache for unwrappedDEKCacheLifetime. Callers
// that hydrate multiple bodies in one request can also opt into
// WithDEKRequestCache, which collapses concurrent misses.
type unwrappedDEKResolver struct {
	keyWrapper kms.KeyWrapper
	dekStore   dekstore.Reader
	// processCache is nil when the process cache is off.
	processCache *unwrappedDEKProcessCache
}

// newUnwrappedDEKResolver creates a resolver backed by the configured KMS
// wrapper and Chatto-owned DEK record store.
func newUnwrappedDEKResolver(keyWrapper kms.KeyWrapper, dekStore dekstore.Reader) *unwrappedDEKResolver {
	return &unwrappedDEKResolver{
		keyWrapper:   keyWrapper,
		dekStore:     dekStore,
		processCache: newUnwrappedDEKProcessCache(unwrappedDEKCacheLifetime),
	}
}

// ForgetUser removes the user's unwrapped keys from the process cache. Call it
// when this process learns that the user's keys are shredded or will be
// shredded. A nil resolver is valid.
func (r *unwrappedDEKResolver) ForgetUser(userID string) {
	if r == nil || r.processCache == nil || userID == "" {
		return
	}
	r.processCache.forgetUser(userID)
}

// Resolve returns a cloned unwrapped DEK for the supplied persisted DEK event.
// The requested purpose is checked against the event purpose, while legacy
// unspecified-purpose DEKs remain accepted for historical payloads. A key comes
// from the optional request cache carried by ctx, then from the process cache,
// then from the shared store.
func (r *unwrappedDEKResolver) Resolve(ctx context.Context, event *evtv1.UserDEKGeneratedEvent, purpose evtv1.UserDEKPurpose) (*userDEK, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if event == nil {
		return nil, fmt.Errorf("DEK event is nil")
	}
	userID := event.GetUserId()
	epoch := event.GetEpoch()
	contentKeyRef := event.GetContentKeyRef()
	if userID == "" || epoch <= 0 || contentKeyRef == "" {
		return nil, fmt.Errorf("invalid DEK event")
	}
	eventPurpose := event.GetPurpose()
	if eventPurpose != evtv1.UserDEKPurpose_USER_DEK_PURPOSE_UNSPECIFIED && purpose != evtv1.UserDEKPurpose_USER_DEK_PURPOSE_UNSPECIFIED && eventPurpose != purpose {
		return nil, fmt.Errorf("DEK purpose mismatch: event has %s, want %s", eventPurpose.String(), purpose.String())
	}
	if r == nil || r.keyWrapper == nil || r.dekStore == nil {
		return nil, encryption.ErrKeyNotFound
	}

	cacheKey := unwrappedDEKCacheKey{
		userID:        userID,
		purpose:       eventPurpose,
		epoch:         epoch,
		contentKeyRef: contentKeyRef,
	}
	if requestCache, ok := dekRequestCache(ctx); ok {
		return requestCache.resolve(ctx, cacheKey, func() ([]byte, error) {
			return r.unwrapThroughProcessCache(ctx, event, eventPurpose, cacheKey)
		})
	}

	key, err := r.unwrapThroughProcessCache(ctx, event, eventPurpose, cacheKey)
	if err != nil {
		return nil, err
	}
	return &userDEK{epoch: epoch, purpose: eventPurpose, key: append([]byte(nil), key...)}, nil
}

// unwrapThroughProcessCache returns a cached key or unwraps and caches it.
// Only a successful unwrap is cached: a failure must be seen again.
func (r *unwrappedDEKResolver) unwrapThroughProcessCache(ctx context.Context, event *evtv1.UserDEKGeneratedEvent, eventPurpose evtv1.UserDEKPurpose, cacheKey unwrappedDEKCacheKey) ([]byte, error) {
	if r.processCache == nil {
		return r.unwrap(ctx, event, eventPurpose)
	}
	key, generation, ok := r.processCache.get(cacheKey)
	if ok {
		return key, nil
	}
	key, err := r.unwrap(ctx, event, eventPurpose)
	if err != nil {
		return nil, err
	}
	r.processCache.put(cacheKey, generation, key)
	return key, nil
}

func (c *unwrappedDEKRequestCache) resolve(ctx context.Context, cacheKey unwrappedDEKCacheKey, unwrap func() ([]byte, error)) (*userDEK, error) {
	c.mu.Lock()
	value := c.values[cacheKey]
	if len(value) != 0 {
		c.mu.Unlock()
		return cachedUserDEK(cacheKey, value), nil
	}
	if call := c.inFlight[cacheKey]; call != nil {
		done := call.done
		c.mu.Unlock()
		select {
		case <-done:
			if call.err != nil {
				return nil, call.err
			}
			return cachedUserDEK(cacheKey, call.key), nil
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}

	call := &unwrappedDEKRequestCacheCall{
		done:           make(chan struct{}),
		userGeneration: c.userGenerations[cacheKey.userID],
	}
	c.inFlight[cacheKey] = call
	c.mu.Unlock()

	key, err := unwrap()

	c.mu.Lock()
	if err == nil {
		if c.userGenerations[cacheKey.userID] == call.userGeneration {
			call.key = append([]byte(nil), key...)
			c.values[cacheKey] = append([]byte(nil), key...)
		} else {
			err = encryption.ErrKeyNotFound
		}
	}
	call.err = err
	if c.inFlight[cacheKey] == call {
		delete(c.inFlight, cacheKey)
	}
	close(call.done)
	c.mu.Unlock()

	if err != nil {
		return nil, err
	}
	return cachedUserDEK(cacheKey, key), nil
}

func (c *unwrappedDEKRequestCache) forgetUser(userID string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.userGenerations[userID]++
	for key := range c.values {
		if key.userID == userID {
			delete(c.values, key)
		}
	}
}

func cachedUserDEK(cacheKey unwrappedDEKCacheKey, key []byte) *userDEK {
	return &userDEK{epoch: cacheKey.epoch, purpose: cacheKey.purpose, key: append([]byte(nil), key...)}
}

func (r *unwrappedDEKResolver) unwrap(ctx context.Context, event *evtv1.UserDEKGeneratedEvent, eventPurpose evtv1.UserDEKPurpose) ([]byte, error) {
	stored, err := r.dekStore.Get(ctx, event.GetContentKeyRef())
	if err != nil {
		return nil, fmt.Errorf("failed to load DEK: %w", err)
	}
	keyRef := stored.WrappingKeyRef
	if keyRef == "" {
		keyRef = kms.LegacyUserKeyRef(event.GetUserId())
	}
	key, err := r.keyWrapper.UnwrapContentKey(ctx, keyRef, kms.WrappedContentKey{
		EncryptedContentKey: stored.EncryptedContentKey,
		Nonce:               stored.ContentKeyNonce,
		Algorithm:           stored.WrappingAlgorithm,
		Metadata:            stored.WrappingMetadata,
	}, userDEKAAD(event.GetUserId(), eventPurpose, event.GetEpoch()))
	if err != nil {
		return nil, fmt.Errorf("failed to unwrap DEK: %w", err)
	}
	return key, nil
}
