package core

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/nats-io/nats.go/jetstream"
	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/chattocorp/chatto/cli/internal/core/neighborhood"
	cachestatev1 "github.com/chattocorp/chatto/cli/internal/pb/chatto/core/cache_state/v1"
	jobqueue "github.com/chattocorp/chatto/pkg/jobs"
)

const neighborhoodTestSelf = "https://self.example"

type fakeNeighborhoodFetcher struct {
	mu          sync.Mutex
	directories map[string][]string
	profiles    map[string]neighborhood.Profile
	listCalls   int
}

func (f *fakeNeighborhoodFetcher) ListNeighbors(_ context.Context, origin string) ([]string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.listCalls++
	return f.directories[origin], nil
}

func (f *fakeNeighborhoodFetcher) GetProfile(_ context.Context, origin string) (neighborhood.Profile, error) {
	profile, exists := f.profiles[origin]
	if !exists {
		return neighborhood.Profile{}, errors.New("unreachable")
	}
	return profile, nil
}

func (f *fakeNeighborhoodFetcher) counts() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.listCalls
}

func newTestNeighborhoodDiscovery(t *testing.T) (*ChattoCore, *neighborhoodDiscovery, *fakeNeighborhoodFetcher, *time.Time) {
	t.Helper()
	core, _ := newTestCore(t)
	fetcher := &fakeNeighborhoodFetcher{
		directories: map[string][]string{
			"https://a.example": {neighborhoodTestSelf, "https://b.example"},
			"https://b.example": {"https://a.example"},
		},
		profiles: map[string]neighborhood.Profile{
			"https://a.example": {Name: "A", Version: "0.5.0", Description: "First", LogoURL: "https://a.example/logo.png", BannerURL: "https://a.example/banner.png"},
			"https://b.example": {Name: "B", Version: "0.5.0", LogoURL: "/logo.png"},
		},
	}
	// Object store modification times use the wall clock.
	now := time.Now().UTC()
	neighbors := []string{"https://a.example"}
	discovery := &neighborhoodDiscovery{
		wake:        make(chan struct{}, 1),
		kv:          core.storage.memoryCacheKV,
		fetcher:     fetcher,
		selfOrigins: []string{neighborhoodTestSelf},
		neighbors:   func() []string { return neighbors },
		limits:      neighborhood.DefaultLimits,
		logger:      core.logger,
		now:         func() time.Time { return now },
	}
	// Reads of the core wake this discovery.
	core.neighborhoodDiscovery = discovery
	return core, discovery, fetcher, &now
}

func TestNeighborhoodDiscoveryStoresDirectoryAndImageURLs(t *testing.T) {
	core, discovery, fetcher, now := newTestNeighborhoodDiscovery(t)
	ctx := testContext(t)

	directory, err := core.NeighborhoodDirectory(ctx)
	require.NoError(t, err)
	require.Nil(t, directory)

	require.NoError(t, discovery.refreshIfDue(ctx))
	directory, err = core.NeighborhoodDirectory(ctx)
	require.NoError(t, err)
	require.Equal(t, timestamppb.New(*now).AsTime(), directory.GetRefreshedAt().AsTime())
	require.Len(t, directory.GetServers(), 2)
	require.False(t, directory.GetIncomplete())

	first := directory.GetServers()[0]
	require.Equal(t, "https://a.example", first.GetOrigin())
	require.Equal(t, "A", first.GetName())
	require.Equal(t, "First", first.GetDescription())
	require.True(t, first.GetDirectNeighbor())
	require.Equal(t, []string{"https://b.example"}, first.GetRecommendedByOrigins())
	require.Equal(t, "https://a.example/logo.png", first.GetLogo().GetSourceUrl())
	require.Empty(t, first.GetLogo().GetObjectName())
	require.Equal(t, "https://a.example/banner.png", first.GetBanner().GetSourceUrl())
	second := directory.GetServers()[1]
	require.Equal(t, "https://b.example", second.GetOrigin())
	require.False(t, second.GetDirectNeighbor())
	// A relative image URL resolves against the origin of the server.
	require.Equal(t, "https://b.example/logo.png", second.GetLogo().GetSourceUrl())

	// A fresh directory is not refreshed again.
	lists := fetcher.counts()
	require.NoError(t, discovery.refreshIfDue(ctx))
	lists2 := fetcher.counts()
	require.Equal(t, lists, lists2)

	// An hourly refresh reads the directories again.
	*now = now.Add(neighborhoodRefreshAge)
	require.NoError(t, discovery.refreshIfDue(ctx))
	require.Greater(t, fetcher.counts(), lists2)
}

func TestNeighborhoodDiscoveryPicksUpNeighborChanges(t *testing.T) {
	core, discovery, fetcher, start := newTestNeighborhoodDiscovery(t)
	ctx := testContext(t)
	// The worker reads the clock on its own goroutine.
	var now atomic.Int64
	now.Store(start.UnixNano())
	discovery.now = func() time.Time { return time.Unix(0, now.Load()) }
	var mu sync.Mutex
	neighbors := []string{"https://a.example"}
	discovery.neighbors = func() []string {
		mu.Lock()
		defer mu.Unlock()
		return slices.Clone(neighbors)
	}
	fetcher.profiles["https://c.example"] = neighborhood.Profile{Name: "C", Version: "0.5.0"}
	bootDone := make(chan struct{})
	close(bootDone)
	runCtx, cancel := context.WithCancel(ctx)
	done := make(chan error, 1)
	go func() { done <- discovery.Run(runCtx, bootDone) }()
	t.Cleanup(func() {
		cancel()
		<-done
	})

	require.Eventually(t, func() bool {
		directory, err := core.NeighborhoodDirectory(ctx)
		return err == nil && directory != nil
	}, 5*time.Second, 10*time.Millisecond)

	mu.Lock()
	neighbors = append(neighbors, "https://c.example")
	mu.Unlock()
	now.Add(int64(neighborhoodSourceChangeDelay))

	require.Eventually(t, func() bool {
		directory, err := core.NeighborhoodDirectory(ctx)
		if err != nil || directory == nil {
			return false
		}
		return slices.ContainsFunc(directory.GetServers(), func(server *cachestatev1.NeighborhoodServerRecord) bool {
			return server.GetOrigin() == "https://c.example"
		})
	}, 5*time.Second, 10*time.Millisecond)
}

// A failed pass keeps its claim, so the next request does not crawl at once.
// The claim expiry then permits a new pass.
func TestNeighborhoodRefreshKeepsTheClaimAfterAFailedPass(t *testing.T) {
	core, discovery, fetcher, _ := newTestNeighborhoodDiscovery(t)
	ctx := testContext(t)
	kv := discovery.kv
	discovery.kv = &failingDirectoryKV{KeyValue: kv}
	require.ErrorContains(t, discovery.refreshIfDue(ctx), "storage unavailable")
	lists := fetcher.counts()
	discovery.kv = kv
	require.NoError(t, discovery.refreshIfDue(ctx))
	require.Equal(t, lists, fetcher.counts(), "the claim must hold off a new pass")
	require.NoError(t, kv.Delete(ctx, neighborhoodRefreshClaimKey))
	require.NoError(t, discovery.refreshIfDue(ctx))
	directory, err := core.NeighborhoodDirectory(ctx)
	require.NoError(t, err)
	require.Len(t, directory.GetServers(), 2)
	_, err = kv.Get(ctx, neighborhoodRefreshClaimKey)
	require.ErrorIs(t, err, jetstream.ErrKeyNotFound, "a stored pass releases its claim")
}

// failingDirectoryKV simulates a storage outage after the remote crawl has
// completed: each write of the directory fails.
type failingDirectoryKV struct{ jetstream.KeyValue }

func (f *failingDirectoryKV) Create(ctx context.Context, key string, value []byte, opts ...jetstream.KVCreateOpt) (uint64, error) {
	if key == neighborhoodDirectoryKey {
		return 0, errors.New("storage unavailable")
	}
	return f.KeyValue.Create(ctx, key, value, opts...)
}

func TestNeighborhoodRefreshAfterCacheLoss(t *testing.T) {
	core, discovery, _, _ := newTestNeighborhoodDiscovery(t)
	ctx := testContext(t)
	require.NoError(t, discovery.refreshIfDue(ctx))
	require.NoError(t, discovery.kv.Delete(ctx, neighborhoodDirectoryKey))
	directory, err := core.NeighborhoodDirectory(ctx)
	require.NoError(t, err)
	require.Nil(t, directory)
	require.NoError(t, discovery.refreshIfDue(ctx))
	directory, err = core.NeighborhoodDirectory(ctx)
	require.NoError(t, err)
	require.Len(t, directory.GetServers(), 2)
}

func TestNeighborhoodRefreshWithoutNeighbors(t *testing.T) {
	core, discovery, fetcher, now := newTestNeighborhoodDiscovery(t)
	ctx := testContext(t)
	var sources []string
	discovery.neighbors = func() []string { return sources }
	checkEmpty := func() {
		t.Helper()
		before := fetcher.counts()
		require.NoError(t, discovery.refreshIfDue(ctx))
		directory, err := core.NeighborhoodDirectory(ctx)
		require.NoError(t, err)
		require.Equal(t, now.UnixNano(), directory.GetRefreshedAt().AsTime().UnixNano())
		require.Empty(t, directory.GetServers())
		require.Equal(t, before, fetcher.counts())
	}
	checkEmpty()
	*now = now.Add(neighborhoodRefreshAge)
	checkEmpty()
	// Adding a Neighbor resumes discovery. Removing the last one clears the
	// published directory at the normal debounce interval.
	sources = []string{"https://a.example"}
	*now = now.Add(neighborhoodSourceChangeDelay)
	require.NoError(t, discovery.refreshIfDue(ctx))
	directory, err := core.NeighborhoodDirectory(ctx)
	require.NoError(t, err)
	require.NotEmpty(t, directory.GetServers())
	sources = nil
	*now = now.Add(neighborhoodSourceChangeDelay)
	checkEmpty()
}

// One replica holds the claim; another replica with the same due directory
// does not crawl.
func TestNeighborhoodRefreshClaimAllowsOnePassAtATime(t *testing.T) {
	_, discovery, fetcher, _ := newTestNeighborhoodDiscovery(t)
	ctx := testContext(t)
	_, err := discovery.kv.Create(ctx, neighborhoodRefreshClaimKey, nil, jetstream.KeyTTL(neighborhoodPassTimeout))
	require.NoError(t, err)
	require.NoError(t, discovery.refreshIfDue(ctx))
	require.Zero(t, fetcher.counts())
}

// A read wakes discovery only when the directory is due, and never crawls
// itself.
func TestNeighborhoodReadRequestsRefreshOnlyWhenDue(t *testing.T) {
	core, discovery, fetcher, now := newTestNeighborhoodDiscovery(t)
	ctx := testContext(t)
	_, err := core.NeighborhoodDirectory(ctx)
	require.NoError(t, err)
	require.Len(t, discovery.wake, 1, "a missing directory is due")
	require.Zero(t, fetcher.counts())
	<-discovery.wake
	require.NoError(t, discovery.refreshIfDue(ctx))
	_, err = core.NeighborhoodDirectory(ctx)
	require.NoError(t, err)
	require.Empty(t, discovery.wake, "a fresh directory is not due")
	*now = now.Add(neighborhoodRefreshAge)
	_, err = core.NeighborhoodDirectory(ctx)
	require.NoError(t, err)
	require.Len(t, discovery.wake, 1, "an old directory is due")
}

// A job that an earlier version accepted completes without work.
func TestLeftoverNeighborhoodJobCompletes(t *testing.T) {
	require.NoError(t, completeLeftoverNeighborhoodJob(testContext(t), jobqueue.Job{ID: "left", Type: jobTypeNeighborhoodRefresh}))
}

func TestNeighborhoodDiscoveryDue(t *testing.T) {
	now := time.Date(2026, 9, 25, 12, 0, 0, 0, time.UTC)
	discovery := &neighborhoodDiscovery{now: func() time.Time { return now }}
	directory := func(age time.Duration, fingerprint string) *cachestatev1.NeighborhoodDirectory {
		return &cachestatev1.NeighborhoodDirectory{RefreshedAt: timestamppb.New(now.Add(-age)), SourceFingerprint: fingerprint}
	}
	incomplete := func(value *cachestatev1.NeighborhoodDirectory) *cachestatev1.NeighborhoodDirectory {
		value.Incomplete = true
		return value
	}
	tests := []struct {
		name    string
		current *cachestatev1.NeighborhoodDirectory
		want    bool
	}{
		{name: "missing", current: nil, want: true},
		{name: "fresh", current: directory(time.Minute, "same"), want: false},
		{name: "old", current: directory(neighborhoodRefreshAge, "same"), want: true},
		{name: "future", current: directory(-time.Minute, "same"), want: true},
		{name: "recent Neighbor change", current: directory(5*time.Second, "other"), want: false},
		{name: "settled Neighbor change", current: directory(neighborhoodSourceChangeDelay, "other"), want: true},
		{name: "recent incomplete pass", current: incomplete(directory(time.Minute, "same")), want: false},
		{name: "old incomplete pass", current: incomplete(directory(neighborhoodIncompleteRetryAge, "same")), want: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			require.Equal(t, tt.want, discovery.due(tt.current, "same"))
		})
	}
}

func TestNeighborhoodSourceFingerprintIgnoresOrder(t *testing.T) {
	require.Equal(t,
		neighborhoodSourceFingerprint([]string{"https://a.example", "https://b.example"}),
		neighborhoodSourceFingerprint([]string{"https://b.example", "https://a.example"}))
	require.NotEqual(t,
		neighborhoodSourceFingerprint([]string{"https://a.example"}),
		neighborhoodSourceFingerprint([]string{"https://a.example", "https://b.example"}))
}

func TestNeighborhoodHTTPClientRejectsRedirects(t *testing.T) {
	client := newNeighborhoodHTTPClient()
	require.ErrorIs(t, client.CheckRedirect(&http.Request{}, nil), http.ErrUseLastResponse)
}

func TestMarshalNeighborhoodDirectoryDropsServersBeyondLimit(t *testing.T) {
	directory := &cachestatev1.NeighborhoodDirectory{}
	for index := range 1000 {
		directory.Servers = append(directory.Servers, &cachestatev1.NeighborhoodServerRecord{
			Origin:               fmt.Sprintf("https://server%d.example", index),
			Description:          string(bytes.Repeat([]byte("x"), neighborhood.MaxDescriptionLength)),
			RecommendedByOrigins: []string{"https://server999.example"},
		})
	}
	data, err := marshalNeighborhoodDirectory(directory)
	require.NoError(t, err)
	require.LessOrEqual(t, len(data), maxNeighborhoodDirectoryBytes)
	require.Less(t, len(directory.Servers), 1000)
	require.NotEmpty(t, directory.Servers)
	for _, server := range directory.Servers {
		require.Empty(t, server.GetRecommendedByOrigins())
	}
}

// pausedClaimKV runs before() once, just before the first claim attempt. It
// models a replica that read a due directory and then paused.
type pausedClaimKV struct {
	jetstream.KeyValue
	before func()
}

func (k *pausedClaimKV) Create(ctx context.Context, key string, value []byte, opts ...jetstream.KVCreateOpt) (uint64, error) {
	if key == neighborhoodRefreshClaimKey && k.before != nil {
		before := k.before
		k.before = nil
		before()
	}
	return k.KeyValue.Create(ctx, key, value, opts...)
}

// A replica that read a due directory before another replica finished its
// pass does not crawl again after it gets the claim.
func TestNeighborhoodRefreshChecksAgainAfterTheClaim(t *testing.T) {
	_, first, fetcher, _ := newTestNeighborhoodDiscovery(t)
	ctx := testContext(t)
	second := *first
	afterFirst := 0
	second.kv = &pausedClaimKV{KeyValue: first.kv, before: func() {
		require.NoError(t, first.refreshIfDue(ctx))
		afterFirst = fetcher.counts()
	}}
	require.NoError(t, second.refreshIfDue(ctx))
	require.NotZero(t, afterFirst)
	require.Equal(t, afterFirst, fetcher.counts(), "the second replica must not repeat the pass")
	_, err := first.kv.Get(ctx, neighborhoodRefreshClaimKey)
	require.ErrorIs(t, err, jetstream.ErrKeyNotFound)
}

// replacedClaimKV replaces the claim while the pass stores its directory. It
// models a claim that expired during a long pause and that another replica
// then took.
type replacedClaimKV struct {
	jetstream.KeyValue
	t *testing.T
}

func (k *replacedClaimKV) Create(ctx context.Context, key string, value []byte, opts ...jetstream.KVCreateOpt) (uint64, error) {
	if key == neighborhoodDirectoryKey {
		require.NoError(k.t, k.KeyValue.Delete(ctx, neighborhoodRefreshClaimKey))
		_, err := k.KeyValue.Create(ctx, neighborhoodRefreshClaimKey, []byte("other"), jetstream.KeyTTL(neighborhoodPassTimeout))
		require.NoError(k.t, err)
	}
	return k.KeyValue.Create(ctx, key, value, opts...)
}

// A replica releases only its own claim.
func TestNeighborhoodRefreshKeepsAClaimOfAnotherReplica(t *testing.T) {
	_, discovery, _, _ := newTestNeighborhoodDiscovery(t)
	ctx := testContext(t)
	kv := discovery.kv
	discovery.kv = &replacedClaimKV{KeyValue: kv, t: t}
	require.NoError(t, discovery.refreshIfDue(ctx))
	claim, err := kv.Get(ctx, neighborhoodRefreshClaimKey)
	require.NoError(t, err, "the claim of the other replica must stay")
	require.Equal(t, []byte("other"), claim.Value())
}
