// SPDX-License-Identifier: AGPL-3.0-or-later

package core

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
	"time"

	"github.com/chattocorp/chatto/cli/internal/encryption"
	"github.com/chattocorp/chatto/cli/internal/kms"
	evtv1 "github.com/chattocorp/chatto/cli/internal/pb/chatto/core/evt/v1"
	"github.com/stretchr/testify/require"
)

// hookedKeyWrapper runs a hook during each unwrap and can fail on demand.
type hookedKeyWrapper struct {
	kms.KeyWrapper
	unwraps  atomic.Int32
	onUnwrap func()
	fail     atomic.Bool
}

func (w *hookedKeyWrapper) UnwrapContentKey(ctx context.Context, keyRef string, wrapped kms.WrappedContentKey, aad []byte) ([]byte, error) {
	w.unwraps.Add(1)
	if w.onUnwrap != nil {
		w.onUnwrap()
	}
	if w.fail.Load() {
		return nil, encryption.ErrKeyNotFound
	}
	return w.KeyWrapper.UnwrapContentKey(ctx, keyRef, wrapped, aad)
}

func processCacheTestEvent(userID string) *evtv1.UserDEKGeneratedEvent {
	return &evtv1.UserDEKGeneratedEvent{
		UserId:        userID,
		Epoch:         1,
		Purpose:       evtv1.UserDEKPurpose_USER_DEK_PURPOSE_USER_PII,
		ContentKeyRef: "dek.test",
	}
}

// newProcessCacheTestResolver returns a resolver with a clock that the test moves.
func newProcessCacheTestResolver(t *testing.T) (*unwrappedDEKResolver, *hookedKeyWrapper, []byte, *time.Time) {
	t.Helper()
	key, err := encryption.GenerateKey()
	require.NoError(t, err)
	wrapper := &hookedKeyWrapper{KeyWrapper: staticProjectionKeyWrapper{key: key}}
	resolver := newUnwrappedDEKResolver(wrapper, staticProjectionDEKStore{})
	now := time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)
	resolver.processCache.now = func() time.Time { return now }
	return resolver, wrapper, key, &now
}

func resolveForTest(t *testing.T, resolver *unwrappedDEKResolver, userID string) ([]byte, error) {
	t.Helper()
	// Each call is a new request: only the process cache can reuse a key.
	dek, err := resolver.Resolve(WithDEKRequestCache(context.Background()), processCacheTestEvent(userID), evtv1.UserDEKPurpose_USER_DEK_PURPOSE_USER_PII)
	if err != nil {
		return nil, err
	}
	return dek.key, nil
}

func TestUnwrappedDEKProcessCacheReusesAKeyAcrossRequestsForItsLifetime(t *testing.T) {
	resolver, wrapper, key, now := newProcessCacheTestResolver(t)

	for range 3 {
		got, err := resolveForTest(t, resolver, "U1")
		require.NoError(t, err)
		require.Equal(t, key, got)
	}
	require.EqualValues(t, 1, wrapper.unwraps.Load())

	// A hit does not extend the lifetime: the key ends at unwrap time plus lifetime.
	*now = now.Add(unwrappedDEKCacheLifetime - time.Second)
	_, err := resolveForTest(t, resolver, "U1")
	require.NoError(t, err)
	require.EqualValues(t, 1, wrapper.unwraps.Load())

	*now = now.Add(time.Second)
	_, err = resolveForTest(t, resolver, "U1")
	require.NoError(t, err)
	require.EqualValues(t, 2, wrapper.unwraps.Load(), "an expired key must come from the store again")
}

func TestUnwrappedDEKProcessCacheFailsClosedAfterItsLifetimeWhenTheKeyIsShredded(t *testing.T) {
	resolver, wrapper, _, now := newProcessCacheTestResolver(t)
	_, err := resolveForTest(t, resolver, "U1")
	require.NoError(t, err)

	// The key is physically shredded, and this process did not learn of it.
	wrapper.fail.Store(true)
	_, err = resolveForTest(t, resolver, "U1")
	require.NoError(t, err, "the cached key is usable until its lifetime ends")

	*now = now.Add(unwrappedDEKCacheLifetime)
	_, err = resolveForTest(t, resolver, "U1")
	require.ErrorIs(t, err, encryption.ErrKeyNotFound)
	_, err = resolveForTest(t, resolver, "U1")
	require.ErrorIs(t, err, encryption.ErrKeyNotFound, "a failure is not cached as a key")
}

func TestUnwrappedDEKProcessCacheForgetUserRemovesOnlyThatUser(t *testing.T) {
	resolver, wrapper, _, _ := newProcessCacheTestResolver(t)
	_, err := resolveForTest(t, resolver, "U1")
	require.NoError(t, err)
	_, err = resolveForTest(t, resolver, "U2")
	require.NoError(t, err)
	require.EqualValues(t, 2, wrapper.unwraps.Load())

	resolver.ForgetUser("U1")
	wrapper.fail.Store(true)

	_, err = resolveForTest(t, resolver, "U1")
	require.ErrorIs(t, err, encryption.ErrKeyNotFound, "a forgotten user must be read from the store")
	_, err = resolveForTest(t, resolver, "U2")
	require.NoError(t, err, "the keys of other users stay cached")
}

func TestUnwrappedDEKResolverReturnsNoKeyForARevokedUser(t *testing.T) {
	resolver, wrapper, key, _ := newProcessCacheTestResolver(t)
	var revoked atomic.Bool
	resolver.userRevoked = func(userID string) bool { return userID == "U1" && revoked.Load() }

	// One request holds the key in its request cache, and the process cache has it too.
	ctx := WithDEKRequestCache(context.Background())
	dek, err := resolver.Resolve(ctx, processCacheTestEvent("U1"), evtv1.UserDEKPurpose_USER_DEK_PURPOSE_USER_PII)
	require.NoError(t, err)
	require.Equal(t, key, dek.key)
	_, err = resolveForTest(t, resolver, "U2")
	require.NoError(t, err)
	unwrapsBefore := wrapper.unwraps.Load()

	// The shredding request arrives. The physical keys still exist.
	revoked.Store(true)

	_, err = resolver.Resolve(ctx, processCacheTestEvent("U1"), evtv1.UserDEKPurpose_USER_DEK_PURPOSE_USER_PII)
	require.ErrorIs(t, err, encryption.ErrKeyNotFound, "the request cache must not answer for a revoked user")
	_, err = resolveForTest(t, resolver, "U1")
	require.ErrorIs(t, err, encryption.ErrKeyNotFound, "the process cache must not answer for a revoked user")
	require.Equal(t, unwrapsBefore, wrapper.unwraps.Load(), "a revoked user causes no read of the shared store")
	_, err = resolveForTest(t, resolver, "U2")
	require.NoError(t, err, "other users are not affected")
}

func TestUnwrappedDEKResolverReturnsNoKeyWhenTheRequestArrivesDuringAnUnwrap(t *testing.T) {
	resolver, wrapper, _, _ := newProcessCacheTestResolver(t)
	var revoked atomic.Bool
	resolver.userRevoked = func(string) bool { return revoked.Load() }
	wrapper.onUnwrap = func() { revoked.Store(true) }

	ctx := WithDEKRequestCache(context.Background())
	_, err := resolver.Resolve(ctx, processCacheTestEvent("U1"), evtv1.UserDEKPurpose_USER_DEK_PURPOSE_USER_PII)
	require.ErrorIs(t, err, encryption.ErrKeyNotFound, "an unwrap that spans the request returns no key")

	// Nothing was stored: without the revocation, the next read needs the store.
	revoked.Store(false)
	wrapper.onUnwrap = nil
	before := wrapper.unwraps.Load()
	_, err = resolver.Resolve(ctx, processCacheTestEvent("U1"), evtv1.UserDEKPurpose_USER_DEK_PURPOSE_USER_PII)
	require.NoError(t, err)
	require.Equal(t, before+1, wrapper.unwraps.Load(), "neither cache kept the key of the revoked user")
}

func TestUnwrappedDEKProcessCacheSweepRemovesExpiredKeysThatNobodyReads(t *testing.T) {
	resolver, _, _, now := newProcessCacheTestResolver(t)
	_, err := resolveForTest(t, resolver, "U1")
	require.NoError(t, err)
	*now = now.Add(time.Minute)
	_, err = resolveForTest(t, resolver, "U2")
	require.NoError(t, err)
	size := func() int {
		resolver.processCache.mu.Lock()
		defer resolver.processCache.mu.Unlock()
		return len(resolver.processCache.values)
	}
	require.Equal(t, 2, size())

	resolver.processCache.sweep()
	require.Equal(t, 2, size(), "a sweep keeps keys within their lifetime")

	*now = now.Add(unwrappedDEKCacheLifetime - time.Minute)
	resolver.processCache.sweep()
	require.Equal(t, 1, size(), "a sweep removes the expired key of U1")

	*now = now.Add(time.Minute)
	resolver.processCache.sweep()
	require.Zero(t, size())
}

func TestUnwrappedDEKProcessCacheDoesNotStoreNewKeysWhenItIsFull(t *testing.T) {
	cache := newUnwrappedDEKProcessCache(unwrappedDEKCacheLifetime)
	for i := range unwrappedDEKCacheMaxEntries {
		cache.put(unwrappedDEKCacheKey{userID: "U", epoch: int32(i + 1)}, []byte{1})
	}
	extra := unwrappedDEKCacheKey{userID: "U-extra", epoch: 1}
	cache.put(extra, []byte{2})
	_, ok := cache.get(extra)
	require.False(t, ok, "a full cache drops a new key")

	// A key that the cache already has can be stored again.
	existing := unwrappedDEKCacheKey{userID: "U", epoch: 1}
	cache.put(existing, []byte{3})
	key, ok := cache.get(existing)
	require.True(t, ok)
	require.Equal(t, []byte{3}, key)
	require.Len(t, cache.values, unwrappedDEKCacheMaxEntries)
}

func TestUnwrappedDEKResolverCacheExpiryStopsWithItsContext(t *testing.T) {
	resolver, _, _, _ := newProcessCacheTestResolver(t)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- resolver.RunCacheExpiry(ctx) }()
	cancel()
	require.ErrorIs(t, <-done, context.Canceled)

	resolver.processCache = nil
	ctx, cancel = context.WithCancel(context.Background())
	go func() { done <- resolver.RunCacheExpiry(ctx) }()
	cancel()
	require.ErrorIs(t, <-done, context.Canceled)
}

func TestUnwrappedDEKProcessCacheReturnsDetachedKeys(t *testing.T) {
	resolver, _, key, _ := newProcessCacheTestResolver(t)
	first, err := resolveForTest(t, resolver, "U1")
	require.NoError(t, err)
	clear(first)

	second, err := resolveForTest(t, resolver, "U1")
	require.NoError(t, err)
	require.Equal(t, key, second, "a caller cannot change the cached key")

	// ForgetUser overwrites the cached bytes, not the copies of callers.
	resolver.ForgetUser("U1")
	require.Equal(t, key, second)
}

func TestUnwrappedDEKResolverWithoutProcessCacheUnwrapsForEachRequest(t *testing.T) {
	resolver, wrapper, _, _ := newProcessCacheTestResolver(t)
	resolver.processCache = nil

	for range 2 {
		_, err := resolveForTest(t, resolver, "U1")
		require.NoError(t, err)
	}
	require.EqualValues(t, 2, wrapper.unwraps.Load())
	require.NotPanics(t, func() { resolver.ForgetUser("U1") })
	var absent *unwrappedDEKResolver
	require.NotPanics(t, func() { absent.ForgetUser("U1") })
}

func TestContentKeyProjectionReportsUsersWhoseKeysAShreddingFactClears(t *testing.T) {
	p := NewContentKeyProjection()
	var cleared []string
	p.onUserKeysCleared = func(userID string) { cleared = append(cleared, userID) }

	require.NoError(t, p.Apply(&evtv1.Event{Id: "K1", Event: &evtv1.Event_UserDekGenerated{
		UserDekGenerated: processCacheTestEvent("U1"),
	}}, 1))
	require.Empty(t, cleared)

	require.NoError(t, p.Apply(&evtv1.Event{Id: "S1", Event: &evtv1.Event_UserKeyShreddingRequested{
		UserKeyShreddingRequested: &evtv1.UserKeyShreddingRequestedEvent{UserId: "U1"},
	}}, 2))
	require.Equal(t, []string{"U1"}, cleared)

	require.NoError(t, p.Apply(&evtv1.Event{Id: "S2", Event: &evtv1.Event_UserKeyShredded{
		UserKeyShredded: &evtv1.UserKeyShreddedEvent{UserId: "U1"},
	}}, 3))
	require.Equal(t, []string{"U1", "U1"}, cleared)
}

func TestShreddingRequestStopsHydrationOfASnapshotCapturedBeforeIt(t *testing.T) {
	chatto := setupTestCoreWithEncryption(t)
	ctx := testContext(t)
	user, err := chatto.CreateUser(ctx, SystemActorID, "shred-snapshot", "Shred Snapshot", "password123")
	require.NoError(t, err)

	// A request captures the profile, with its key events, before the shredding request.
	snapshot := chatto.CaptureUserContentSnapshot(user.GetId())
	require.NotNil(t, snapshot)
	before, ok, err := chatto.HydrateUserContentSnapshot(ctx, snapshot)
	require.NoError(t, err)
	require.True(t, ok)
	require.NotNil(t, before)

	// The request is committed and applied, but the physical deletion fails,
	// so the keys still exist in the shared store.
	chatto.keyShredding.shredWrappingKeyFn = func(context.Context, string) error {
		return errors.New("injected wrapping-key shred failure")
	}
	err = chatto.DeleteUserEncryptionKeyAs(ctx, user.GetId(), user.GetId())
	require.ErrorContains(t, err, "injected wrapping-key shred failure")
	contentRefs, _, err := chatto.keyShredding.shreddingTargets(ctx, user.GetId())
	require.NoError(t, err)
	for _, ref := range contentRefs {
		_, err := chatto.encryption.contentKeys.Get(ctx, ref)
		require.NoError(t, err, "the physical key %s must still exist for this test", ref)
	}

	after, ok, err := chatto.HydrateUserContentSnapshot(ctx, snapshot)
	require.False(t, ok, "a snapshot from before the request must not hydrate after it")
	require.Nil(t, after)
	// The read reports the missing key as an error, not as an absent user.
	require.ErrorIs(t, err, encryption.ErrKeyNotFound)
}

func TestUserKeyShreddingRemovesTheUsersKeysFromTheProcessCache(t *testing.T) {
	chatto := setupTestCoreWithEncryption(t)
	ctx := testContext(t)
	user, err := chatto.CreateUser(ctx, SystemActorID, "shred-cache", "Shred Cache", "password123")
	require.NoError(t, err)
	other, err := chatto.CreateUser(ctx, SystemActorID, "keep-cache", "Keep Cache", "password123")
	require.NoError(t, err)
	// Read both profiles, so both keys are in the process cache.
	_, err = chatto.GetUser(ctx, user.GetId())
	require.NoError(t, err)
	_, err = chatto.GetUser(ctx, other.GetId())
	require.NoError(t, err)
	cached := func(userID string) bool {
		chatto.dekResolver.processCache.mu.Lock()
		defer chatto.dekResolver.processCache.mu.Unlock()
		for cacheKey := range chatto.dekResolver.processCache.values {
			if cacheKey.userID == userID {
				return true
			}
		}
		return false
	}
	require.True(t, cached(user.GetId()))
	require.True(t, cached(other.GetId()))

	require.NoError(t, chatto.DeleteUserEncryptionKeyAs(ctx, user.GetId(), user.GetId()))

	require.False(t, cached(user.GetId()), "the shredding request must drop the user's keys")
	require.True(t, cached(other.GetId()))
	_, err = chatto.GetUser(ctx, user.GetId())
	require.True(t, errors.Is(err, ErrNotFound), "a shredded user has no readable profile, got %v", err)
}
