package core

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/charmbracelet/log"
	"github.com/nats-io/nats.go/jetstream"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/chattocorp/chatto/cli/internal/config"
	"github.com/chattocorp/chatto/cli/internal/core/linkpreview"
	"github.com/chattocorp/chatto/cli/internal/core/neighborhood"
	cachestatev1 "github.com/chattocorp/chatto/cli/internal/pb/chatto/core/cache_state/v1"
	"github.com/chattocorp/chatto/pkg/jetstreamutil"
)

const (
	// jobTypeNeighborhoodRefresh is the job type that earlier versions used
	// for discovery passes. Reads now start passes; the job pool only
	// completes jobs that an earlier version accepted (#3955 removes it).
	jobTypeNeighborhoodRefresh = "neighborhood_refresh"

	// neighborhoodDirectoryKey stores the latest discovery result in
	// MEMORY_CACHE.
	neighborhoodDirectoryKey = "neighborhood.directory"
	// neighborhoodRefreshClaimKey lets one replica run a discovery pass at a
	// time. The replica creates it only when it is absent, with a TTL of
	// neighborhoodPassTimeout, and deletes it after a stored pass. After a
	// crash or a failed pass, the claim stays until its TTL ends, which also
	// limits the retry rate.
	neighborhoodRefreshClaimKey = "neighborhood.refresh_claim"

	// neighborhoodRefreshAge is the maximum age of a directory before the
	// next discovery pass.
	neighborhoodRefreshAge = time.Hour
	// neighborhoodSourceChangeDelay is the minimum directory age before a
	// Neighbor change starts a new pass. It limits the pass rate during a
	// series of edits.
	neighborhoodSourceChangeDelay = 10 * time.Second
	// neighborhoodIncompleteRetryAge is the maximum age of a directory from
	// a pass with failed remote requests.
	neighborhoodIncompleteRetryAge = 10 * time.Minute
	// neighborhoodPassTimeout bounds one pass, and is the TTL of the refresh
	// claim.
	neighborhoodPassTimeout = 20 * time.Minute
	// maxNeighborhoodDirectoryBytes keeps the stored directory below the
	// default NATS payload limit.
	maxNeighborhoodDirectoryBytes = 900 << 10
)

// neighborhoodDiscovery refreshes the shared directory when a read finds it
// due (ADR-106). It does no work while nobody reads the Neighborhood.
type neighborhoodDiscovery struct {
	// wake carries one pending refresh request from reads to Run.
	wake        chan struct{}
	kv          jetstream.KeyValue
	fetcher     neighborhood.Fetcher
	selfOrigins []string
	neighbors   func() []string
	limits      neighborhood.Limits
	logger      *log.Logger
	now         func() time.Time
}

// requestRefreshIfDue asks Run for a refresh when current is due. A read
// calls it with the directory that it read. It never blocks and never
// contacts a remote server. It hashes the local Neighbor projection, so every
// replica sees a Neighbor change without a change signal.
func (d *neighborhoodDiscovery) requestRefreshIfDue(current *cachestatev1.NeighborhoodDirectory) {
	if !d.due(current, neighborhoodSourceFingerprint(d.neighbors())) {
		return
	}
	select {
	case d.wake <- struct{}{}:
	default:
	}
}

// Run performs the refreshes that reads request, one at a time, after boot.
func (d *neighborhoodDiscovery) Run(ctx context.Context, bootDone <-chan struct{}) error {
	select {
	case <-bootDone:
	case <-ctx.Done():
		return ctx.Err()
	}
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-d.wake:
		}
		if err := d.refreshIfDue(ctx); err != nil {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			d.logger.Warn("Neighborhood discovery failed", "stage", "refresh", "error", err)
		}
	}
}

// refreshIfDue runs a discovery pass when the directory is due and no other
// replica holds the refresh claim. It checks the directory again after it
// takes the claim, so a pass that another replica just finished is not
// repeated. A pass stores its result only over the directory revision that it
// read.
func (d *neighborhoodDiscovery) refreshIfDue(ctx context.Context) error {
	_, current, err := loadNeighborhoodDirectory(ctx, d.kv)
	if err != nil {
		return err
	}
	if !d.due(current, neighborhoodSourceFingerprint(d.neighbors())) {
		return nil
	}
	claim, err := d.kv.Create(ctx, neighborhoodRefreshClaimKey, nil, jetstream.KeyTTL(neighborhoodPassTimeout))
	if err != nil {
		if jetstreamutil.IsSequenceConflict(err) {
			// Another replica runs a pass, or a failed pass waits for its
			// claim to expire.
			return nil
		}
		return fmt.Errorf("claim Neighborhood refresh: %w", err)
	}
	entry, current, err := loadNeighborhoodDirectory(ctx, d.kv)
	if err != nil {
		return err
	}
	sources := d.neighbors()
	fingerprint := neighborhoodSourceFingerprint(sources)
	if d.due(current, fingerprint) {
		var revision uint64
		if entry != nil {
			revision = entry.Revision()
		}
		// After a failed pass, the claim stays until its TTL ends.
		if err := d.refresh(ctx, sources, fingerprint, current, revision); err != nil {
			return err
		}
	}
	// Release only this claim. After a long pause, the claim can have
	// expired and another replica can hold a new one.
	if err := d.kv.Delete(ctx, neighborhoodRefreshClaimKey, jetstream.LastRevision(claim)); err != nil && !jetstreamutil.IsSequenceConflict(err) && !errors.Is(err, jetstream.ErrKeyNotFound) {
		// The claim expires after neighborhoodPassTimeout.
		d.logger.Warn("Neighborhood refresh claim was not released", "error", err)
	}
	return nil
}

func (d *neighborhoodDiscovery) due(current *cachestatev1.NeighborhoodDirectory, fingerprint string) bool {
	if current == nil || current.GetRefreshedAt() == nil {
		return true
	}
	age := d.now().Sub(current.GetRefreshedAt().AsTime())
	if age >= neighborhoodRefreshAge || age < 0 {
		return true
	}
	if current.GetIncomplete() && age >= neighborhoodIncompleteRetryAge {
		return true
	}
	return current.GetSourceFingerprint() != fingerprint && age >= neighborhoodSourceChangeDelay
}

func (d *neighborhoodDiscovery) refresh(ctx context.Context, sources []string, fingerprint string, previous *cachestatev1.NeighborhoodDirectory, revision uint64) error {
	passCtx, cancel := context.WithTimeout(ctx, neighborhoodPassTimeout)
	defer cancel()
	started := d.now()
	result, err := neighborhood.Crawl(passCtx, d.selfOrigins, sources, d.fetcher, d.limits)
	if err != nil {
		return fmt.Errorf("discover Neighborhood: %w", err)
	}

	records := make([]*cachestatev1.NeighborhoodServerRecord, 0, len(result.Servers))
	for _, server := range result.Servers {
		records = append(records, &cachestatev1.NeighborhoodServerRecord{
			Origin:               server.Origin,
			Name:                 server.Profile.Name,
			Version:              server.Profile.Version,
			Description:          server.Profile.Description,
			DirectNeighbor:       server.DirectNeighbor,
			RecommendedByOrigins: server.RecommendedBy,
			Logo:                 neighborhoodImage(server.Origin, server.Profile.LogoURL),
			Banner:               neighborhoodImage(server.Origin, server.Profile.BannerURL),
		})
	}

	directory := &cachestatev1.NeighborhoodDirectory{
		RefreshedAt:       timestamppb.New(d.now()),
		SourceFingerprint: fingerprint,
		Servers:           records,
		Incomplete:        result.FailedRequests > 0,
	}
	data, err := marshalNeighborhoodDirectory(directory)
	if err != nil {
		return err
	}
	if revision == 0 {
		_, err = d.kv.Create(ctx, neighborhoodDirectoryKey, data)
	} else {
		_, err = d.kv.Update(ctx, neighborhoodDirectoryKey, data, revision)
	}
	if err != nil {
		if jetstreamutil.IsSequenceConflict(err) {
			return nil
		}
		return fmt.Errorf("store Neighborhood directory: %w", err)
	}
	logCompleted := d.logger.Info
	if len(sources) == 0 {
		logCompleted = d.logger.Debug
	}
	logCompleted("Neighborhood discovery completed",
		"sources", len(sources),
		"servers", len(directory.GetServers()),
		"directory_requests", result.DirectoryRequests,
		"profile_requests", result.ProfileRequests,
		"failed_requests", result.FailedRequests,
		"duration", d.now().Sub(started).Round(time.Millisecond))
	return nil
}

// marshalNeighborhoodDirectory removes servers from the end until the value
// fits in one MEMORY_CACHE record. It also removes recommendations from the
// removed servers.
func marshalNeighborhoodDirectory(directory *cachestatev1.NeighborhoodDirectory) ([]byte, error) {
	for {
		data, err := proto.Marshal(directory)
		if err != nil {
			return nil, fmt.Errorf("marshal Neighborhood directory: %w", err)
		}
		if len(data) <= maxNeighborhoodDirectoryBytes || len(directory.Servers) == 0 {
			return data, nil
		}
		removed := directory.Servers[len(directory.Servers)-1].GetOrigin()
		directory.Servers = directory.Servers[:len(directory.Servers)-1]
		for _, server := range directory.Servers {
			server.RecommendedByOrigins = slices.DeleteFunc(server.RecommendedByOrigins, func(origin string) bool {
				return origin == removed
			})
		}
	}
}

// neighborhoodImage returns the record of one remote profile image with its absolute
// source URL, or nil when there is no usable URL. The remote image proxy
// fetches the image when a client first shows it (ADR-128).
func neighborhoodImage(origin, rawURL string) *cachestatev1.NeighborhoodImage {
	if rawURL == "" {
		return nil
	}
	sourceURL, ok := neighborhood.ResolveImageURL(origin, rawURL)
	if !ok {
		return nil
	}
	return &cachestatev1.NeighborhoodImage{SourceUrl: sourceURL}
}

func loadNeighborhoodDirectory(ctx context.Context, kv jetstream.KeyValue) (jetstream.KeyValueEntry, *cachestatev1.NeighborhoodDirectory, error) {
	entry, err := kv.Get(ctx, neighborhoodDirectoryKey)
	if errors.Is(err, jetstream.ErrKeyNotFound) {
		return nil, nil, nil
	}
	if err != nil {
		return nil, nil, fmt.Errorf("read Neighborhood directory: %w", err)
	}
	// An empty value identifies the first pending pass. Public readers still
	// see a missing directory until a worker publishes the result.
	if len(entry.Value()) == 0 {
		return entry, nil, nil
	}
	directory := &cachestatev1.NeighborhoodDirectory{}
	if err := proto.Unmarshal(entry.Value(), directory); err != nil {
		return nil, nil, fmt.Errorf("decode Neighborhood directory: %w", err)
	}
	return entry, directory, nil
}

// neighborhoodSourceFingerprint identifies the Neighbor set of a discovery
// pass. Every replica projects the same Neighbors, so replicas agree on it.
// It excludes the replica's own configured origins: replicas with different
// origin settings must not start passes against each other. The hourly
// refresh applies a change to those settings.
func neighborhoodSourceFingerprint(neighbors []string) string {
	sources := slices.Sorted(slices.Values(neighbors))
	sum := sha256.Sum256([]byte(strings.Join(sources, "\n")))
	return hex.EncodeToString(sum[:])
}

// NeighborhoodDirectory returns the latest cached Neighborhood. It returns
// nil before the first completed discovery pass. The call does not contact
// remote servers. When the directory is due, it asks the background
// discovery for a refresh; the caller still gets the cached directory.
func (c *ChattoCore) NeighborhoodDirectory(ctx context.Context) (*cachestatev1.NeighborhoodDirectory, error) {
	_, directory, err := loadNeighborhoodDirectory(ctx, c.storage.memoryCacheKV)
	if err == nil && c.neighborhoodDiscovery != nil {
		c.neighborhoodDiscovery.requestRefreshIfDue(directory)
	}
	return directory, err
}

func initializeNeighborhoodDiscovery(core *ChattoCore, infra *coreInfrastructure, cfg config.CoreConfig, logger *log.Logger) {
	core.neighborhoodDiscovery = &neighborhoodDiscovery{
		wake:        make(chan struct{}, 1),
		kv:          infra.storage.memoryCacheKV,
		fetcher:     neighborhood.RemoteFetcher{Client: newNeighborhoodHTTPClient()},
		selfOrigins: slices.Clone(cfg.ServerOrigins),
		neighbors: func() []string {
			neighbors := core.ConfigModel().ListNeighbors()
			origins := make([]string, 0, len(neighbors))
			for _, neighbor := range neighbors {
				origins = append(origins, neighbor.Origin)
			}
			return origins
		},
		limits: neighborhood.DefaultLimits,
		logger: logger.WithPrefix("core.NeighborhoodDiscovery"),
		now:    time.Now,
	}
}

// newNeighborhoodHTTPClient returns the link-preview client, which rejects
// private network addresses when it connects. A redirect could leave the
// advertised origin, so the client returns it as an unsuccessful response.
func newNeighborhoodHTTPClient() *http.Client {
	client := linkpreview.NewSSRFSafeClient(2 * neighborhood.DefaultLimits.RequestTimeout)
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	return client
}
