package core

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"time"

	"github.com/nats-io/nats.go/jetstream"

	"github.com/chattocorp/chatto/cli/internal/config"
	"github.com/chattocorp/chatto/cli/internal/evtstream"
	"github.com/chattocorp/chatto/cli/internal/natsresources"
	"github.com/chattocorp/chatto/cli/internal/notificationstream"
	"github.com/chattocorp/chatto/pkg/jetstreamutil"
)

// ============================================================================
// Storage
// ============================================================================

// storage encapsulates JetStream resources used by Chatto Core.
type storage struct {
	jobsStream jetstream.Stream // Durable background-job facts.
	// Key-value buckets are bound through jetstreamutil.NewKeyValue, so Get reads
	// through the stream leader. Use GetAnyReplica only on hot paths that
	// tolerate an older revision.
	encryptionKV   *jetstreamutil.KeyValue // ENCRYPTION_KEYS - KMS KEKs (excluded from backups)
	runtimeStateKV *jetstreamutil.KeyValue // RUNTIME_STATE  - persisted latest-value runtime/user state + wrapped app DEKs

	serverAssets       jetstream.ObjectStore // SERVER_ASSETS - permanent binaries and legacy chunks
	uploadChunks       jetstream.ObjectStore // UPLOAD_CHUNKS - expiring resumable upload bytes
	serverEvtStream    jetstream.Stream      // EVT - authoritative domain event log (ADR-033/034).
	logStream          jetstream.Stream      // LOG - retained operational diagnostics; excluded from backups.
	notificationStream jetstream.Stream      // NOTIFICATIONS - bounded notification lifecycle event log.

	memoryCacheKV   *jetstreamutil.KeyValue // MEMORY_CACHE - volatile, memory-backed runtime cache state
	imageCacheStore jetstream.ObjectStore   // ASSET_CACHE - resized images and Neighborhood image copies
}

// newStorage initializes current JetStream resources.
//
// Every replica updates each resource to the configuration below at startup,
// and replicas of different versions can run at the same time. A configuration
// change is therefore a deliberate storage decision, not a refactor; see
// TestStorageConfigsArePinned and ADR-114.
func newStorage(js jetstream.JetStream, ctx context.Context, cfg config.CoreConfig) (*storage, error) {
	// App-owned wrapped DEK records live in RUNTIME_STATE so normal backups
	// keep encrypted content together with its wrapped content-key registry,
	// but not the KEKs needed to unwrap it.
	encryptionKV, err := createKeyValue(ctx, js, EncryptionKeysConfig(cfg.Replicas))
	if err != nil {
		return nil, err
	}
	runtimeStateKV, err := createKeyValue(ctx, js, runtimeStateConfig(cfg))
	if err != nil {
		return nil, err
	}
	memoryCacheKV, err := createKeyValue(ctx, js, memoryCacheConfig(cfg))
	if err != nil {
		return nil, err
	}

	imageCacheStore, err := createObjectStore(ctx, js, assetCacheConfig(cfg))
	if err != nil {
		return nil, err
	}
	serverAssets, err := createObjectStore(ctx, js, serverAssetsConfig(cfg))
	if err != nil {
		return nil, err
	}

	uploadChunks, err := createObjectStore(ctx, js, uploadChunksConfig(cfg))
	if err != nil {
		return nil, err
	}

	serverEvtStream, err := createIdentifiedStream(ctx, js, evtStreamConfig(cfg), evtStreamIdentity)
	if err != nil {
		return nil, err
	}
	notificationStream, err := createIdentifiedStream(ctx, js, notificationsStreamConfig(cfg), notificationStreamIdentity)
	if err != nil {
		return nil, err
	}
	logStream, err := createJetStreamResourceWithRetry(ctx, func(ctx context.Context) (jetstream.Stream, error) {
		return js.CreateOrUpdateStream(ctx, logStreamConfig(cfg))
	})
	if err != nil {
		return nil, fmt.Errorf("create %s stream: %w", natsresources.Log, err)
	}

	jobsStream, err := createJetStreamResourceWithRetry(ctx, func(ctx context.Context) (jetstream.Stream, error) {
		return js.CreateOrUpdateStream(ctx, jobsStreamConfig(cfg))
	})
	if err != nil {
		return nil, fmt.Errorf("create jobs stream: %w", err)
	}

	return &storage{
		jobsStream:         jobsStream,
		logStream:          logStream,
		encryptionKV:       encryptionKV,
		runtimeStateKV:     runtimeStateKV,
		serverAssets:       serverAssets,
		uploadChunks:       uploadChunks,
		serverEvtStream:    serverEvtStream,
		notificationStream: notificationStream,
		memoryCacheKV:      memoryCacheKV,
		imageCacheStore:    imageCacheStore,
	}, nil
}

// EncryptionKeysConfig is the ENCRYPTION_KEYS bucket configuration. The server
// and `chatto keys import` must create the bucket identically. The bucket is
// excluded from backups for security.
func EncryptionKeysConfig(replicas int) jetstream.KeyValueConfig {
	return jetstream.KeyValueConfig{
		Bucket:      natsresources.EncryptionKeys,
		Description: "KMS key-encryption keys (excluded from backups)",
		Storage:     jetstream.FileStorage,
		History:     1,
		Replicas:    replicas,
	}
}

func runtimeStateConfig(cfg config.CoreConfig) jetstream.KeyValueConfig {
	return jetstream.KeyValueConfig{
		Bucket:         natsresources.RuntimeState,
		Description:    "Persisted latest-value runtime/user state",
		Storage:        jetstream.FileStorage,
		History:        1,
		Compression:    true,
		Replicas:       cfg.Replicas,
		LimitMarkerTTL: 24 * time.Hour,
	}
}

// memoryCacheConfig enables per-key TTLs for every MEMORY_CACHE record. The
// limit marker lifetime comes from presence, the bucket's first TTL user.
func memoryCacheConfig(cfg config.CoreConfig) jetstream.KeyValueConfig {
	return jetstream.KeyValueConfig{
		Bucket:         natsresources.MemoryCache,
		Description:    "Volatile memory-backed runtime cache state",
		Storage:        jetstream.MemoryStorage,
		History:        1,
		Replicas:       cfg.Replicas,
		LimitMarkerTTL: PresenceTTL,
	}
}

func assetCacheConfig(cfg config.CoreConfig) jetstream.ObjectStoreConfig {
	return jetstream.ObjectStoreConfig{
		Bucket:      natsresources.AssetCache,
		Description: "Cached resized images and Neighborhood images",
		Storage:     jetstream.FileStorage,
		Compression: true,
		TTL:         7 * 24 * time.Hour,
		Replicas:    cfg.Replicas,
	}
}

func serverAssetsConfig(cfg config.CoreConfig) jetstream.ObjectStoreConfig {
	return jetstream.ObjectStoreConfig{
		Bucket:      natsresources.ServerAssets,
		Description: "Server asset binaries (avatars, branding, link previews, attachments)",
		Storage:     jetstream.FileStorage,
		Compression: true,
		Replicas:    cfg.Replicas,
	}
}

func uploadChunksConfig(cfg config.CoreConfig) jetstream.ObjectStoreConfig {
	return jetstream.ObjectStoreConfig{
		Bucket:      natsresources.UploadChunks,
		Description: "Temporary resumable upload chunks",
		Storage:     jetstream.FileStorage,
		Compression: true,
		Replicas:    cfg.Replicas,
		TTL:         assetUploadChunkTTL,
	}
}

func projectionSnapshotsConfig(cfg config.CoreConfig) jetstream.ObjectStoreConfig {
	return jetstream.ObjectStoreConfig{
		Bucket:      natsresources.ProjectionSnapshots,
		Description: "Encrypted ephemeral projection snapshots",
		Storage:     jetstream.FileStorage,
		Compression: true,
		Replicas:    cfg.Replicas,
		TTL:         cfg.ProjectionSnapshotRetentionOrDefault(),
	}
}

// evtStreamConfig is the EVT event-sourcing log (ADR-033/034). Subjects are
// evt.{aggregateType}.{aggregateId}.{eventType}; live.evt.> is the republish
// target so projections and live subscribers consume from a single NATS Core
// path. createIdentifiedStream adds the identity metadata.
func evtStreamConfig(cfg config.CoreConfig) jetstream.StreamConfig {
	return jetstream.StreamConfig{
		Name:        natsresources.EVT,
		Description: "Event-sourcing log (ADR-033)",
		Subjects:    []string{"evt.>"},
		Storage:     jetstream.FileStorage,
		Compression: jetstream.S2Compression,
		Replicas:    cfg.Replicas,
		// AllowAtomicPublish gates the Nats-Batch-Id / Nats-Batch-Commit
		// protocol on this stream. Used by Publisher.AppendBatch to
		// land multi-aggregate cascades (MoveRoomToGroup, DM creation)
		// adjacently in stream order so projections never observe an
		// intermediate state that breaks an invariant.
		AllowAtomicPublish: true,
		RePublish: &jetstream.RePublish{
			Source:      "evt.>",
			Destination: "live.evt.>",
		},
	}
}

func notificationsStreamConfig(cfg config.CoreConfig) jetstream.StreamConfig {
	return jetstream.StreamConfig{
		Name:               natsresources.Notifications,
		Description:        "Bounded notification lifecycle event log",
		Subjects:           notificationstream.Subjects(),
		Storage:            jetstream.FileStorage,
		Compression:        jetstream.S2Compression,
		Replicas:           cfg.Replicas,
		MaxAge:             notificationTTL + notificationPhysicalCleanupGrace,
		Duplicates:         notificationstream.FanoutDedupeWindow,
		AllowMsgTTL:        true,
		AllowAtomicPublish: true,
	}
}

func logStreamConfig(cfg config.CoreConfig) jetstream.StreamConfig {
	return jetstream.StreamConfig{
		Name:        natsresources.Log,
		Description: "Retained operational diagnostics",
		Subjects:    []string{"log.>"},
		Storage:     jetstream.FileStorage,
		Compression: jetstream.S2Compression,
		Replicas:    cfg.Replicas,
		Retention:   jetstream.LimitsPolicy,
		MaxAge:      cfg.Log.RetentionOrDefault(),
		Duplicates:  min(2*time.Minute, cfg.Log.RetentionOrDefault()),
	}
}

// createKeyValue creates or updates a bucket and binds leader-routed reads.
func createKeyValue(ctx context.Context, js jetstream.JetStream, cfg jetstream.KeyValueConfig) (*jetstreamutil.KeyValue, error) {
	bucket, err := createJetStreamResourceWithRetry(ctx, func(ctx context.Context) (jetstream.KeyValue, error) {
		return js.CreateOrUpdateKeyValue(ctx, cfg)
	})
	if err != nil {
		return nil, fmt.Errorf("failed to create %s KV bucket: %w", cfg.Bucket, err)
	}
	return jetstreamutil.NewKeyValue(js, bucket)
}

// createObjectStore creates or updates an Object Store.
func createObjectStore(ctx context.Context, js jetstream.JetStream, cfg jetstream.ObjectStoreConfig) (jetstream.ObjectStore, error) {
	store, err := createJetStreamResourceWithRetry(ctx, func(ctx context.Context) (jetstream.ObjectStore, error) {
		return js.CreateOrUpdateObjectStore(ctx, cfg)
	})
	if err != nil {
		return nil, fmt.Errorf("failed to create %s object store: %w", cfg.Bucket, err)
	}
	return store, nil
}

// streamIdentity is one stream's incarnation identity scheme. The owning
// package defines the metadata key and format.
type streamIdentity struct {
	metadataKey string
	valid       func(string) bool
	derive      func(created time.Time) (string, error)
}

var (
	evtStreamIdentity = streamIdentity{
		metadataKey: evtstream.IdentityMetadataKey,
		valid:       evtstream.ValidIdentity,
		derive:      evtstream.NewIdentity,
	}
	notificationStreamIdentity = streamIdentity{
		metadataKey: notificationstream.IdentityMetadataKey,
		valid:       notificationstream.ValidIdentity,
		derive:      notificationstream.NewIdentity,
	}
)

// createIdentifiedStream creates or updates a stream and keeps its incarnation
// identity in the stream metadata. It keeps the existing metadata. When the
// identity is missing, it derives one from the stream creation time: from the
// existing stream, or from the new stream before its first update. A stale
// absent-stream read must not clear metadata published by another replica.
func createIdentifiedStream(ctx context.Context, js jetstream.JetStream, cfg jetstream.StreamConfig, identity streamIdentity) (jetstream.Stream, error) {
	metadata, err := createJetStreamResourceWithRetry(ctx, func(ctx context.Context) (map[string]string, error) {
		return prepareStreamIdentityMetadata(ctx, js, cfg.Name, identity)
	})
	if err != nil {
		return nil, fmt.Errorf("prepare %s stream metadata: %w", cfg.Name, err)
	}
	cfg.Metadata = metadata
	if !identity.valid(metadata[identity.metadataKey]) {
		// Another replica can create and identify the stream after our lookup.
		// CreateStream never updates an existing stream with the empty metadata.
		stream, err := createJetStreamResourceWithRetry(ctx, func(ctx context.Context) (jetstream.Stream, error) {
			stream, err := js.CreateStream(ctx, cfg)
			if errors.Is(err, jetstream.ErrStreamNameAlreadyInUse) {
				return js.Stream(ctx, cfg.Name)
			}
			return stream, err
		})
		if err != nil {
			return nil, fmt.Errorf("failed to create %s stream: %w", cfg.Name, err)
		}
		info := stream.CachedInfo()
		if info == nil {
			return nil, fmt.Errorf("created %s stream info is unavailable", cfg.Name)
		}
		maps.Copy(metadata, info.Config.Metadata)
		if !identity.valid(metadata[identity.metadataKey]) {
			value, err := identity.derive(info.Created)
			if err != nil {
				return nil, err
			}
			metadata[identity.metadataKey] = value
		}
	}
	stream, err := createJetStreamResourceWithRetry(ctx, func(ctx context.Context) (jetstream.Stream, error) {
		return js.CreateOrUpdateStream(ctx, cfg)
	})
	if err != nil {
		return nil, fmt.Errorf("persist %s stream identity: %w", cfg.Name, err)
	}
	return stream, nil
}

// prepareStreamIdentityMetadata returns the existing stream metadata. It adds
// an identity derived from the existing stream's creation time when the
// metadata has no valid identity. It returns no identity for a new stream.
func prepareStreamIdentityMetadata(ctx context.Context, js jetstream.JetStream, name string, identity streamIdentity) (map[string]string, error) {
	metadata := make(map[string]string)
	stream, err := js.Stream(ctx, name)
	switch {
	case errors.Is(err, jetstream.ErrStreamNotFound):
		return metadata, nil
	case err != nil:
		return nil, fmt.Errorf("open existing %s stream: %w", name, err)
	}
	info, err := stream.Info(ctx)
	if err != nil {
		return nil, fmt.Errorf("read existing %s stream info: %w", name, err)
	}
	maps.Copy(metadata, info.Config.Metadata)
	if identity.valid(metadata[identity.metadataKey]) {
		return metadata, nil
	}
	value, err := identity.derive(info.Created)
	if err != nil {
		return nil, err
	}
	metadata[identity.metadataKey] = value
	return metadata, nil
}

// createJetStreamResourceWithRetry applies Chatto's startup retry budget to the
// shared provisioning mechanics. The callback retains ownership of configuration.
func createJetStreamResourceWithRetry[T any](ctx context.Context, create func(context.Context) (T, error)) (T, error) {
	return jetstreamutil.CreateJetStreamResourceWithRetry(ctx, jetstreamutil.JetStreamResourceRetryPolicy{
		MaxAttempts:    60,
		RetryDelay:     250 * time.Millisecond,
		MaxRetryDelay:  5 * time.Second,
		RequestTimeout: 5 * time.Second,
	}, create)
}

// currentStreamInfo returns the current information of a stream. It opens a
// new, private handle, which costs one JetStream API request, the same as
// Stream.Info.
//
// Never refresh a shared handle, such as a handle in coreStorage. nats.go
// writes the cached information of a handle without a lock in Stream.Info,
// Consumer.Info, and KeyValue.Status (through Stream.Info). Message and key
// reads through the same handle read that cache. Thus, a refresh of a shared
// handle is a data race with concurrent reads.
func currentStreamInfo(ctx context.Context, js jetstream.JetStream, name string) (*jetstream.StreamInfo, error) {
	handle, err := js.Stream(ctx, name)
	if err != nil {
		return nil, err
	}
	return handle.CachedInfo(), nil
}

// currentConsumerInfo returns the current information of the consumer of a
// shared handle from a new, private handle. See currentStreamInfo.
func currentConsumerInfo(ctx context.Context, js jetstream.JetStream, shared jetstream.Consumer) (*jetstream.ConsumerInfo, error) {
	cached := shared.CachedInfo()
	handle, err := js.Consumer(ctx, cached.Stream, cached.Name)
	if err != nil {
		return nil, err
	}
	return handle.CachedInfo(), nil
}

// currentEventStreamInfo returns the current EVT information without a
// refresh of the shared EVT handle. See currentStreamInfo.
func (c *ChattoCore) currentEventStreamInfo(ctx context.Context) (*jetstream.StreamInfo, error) {
	return currentStreamInfo(ctx, c.js, natsresources.EVT)
}

// runtimeStateReady checks that the RUNTIME_STATE bucket is available. It
// opens a private handle, because KeyValue.Status refreshes the cached
// information of the shared handle. See currentStreamInfo.
func (c *ChattoCore) runtimeStateReady(ctx context.Context) error {
	_, err := c.js.KeyValue(ctx, natsresources.RuntimeState)
	return err
}

// jobsStreamConfig is the event log of background jobs. The stream has no
// maximum age: an unfinished job stays until it finishes. Succeeded facts, and
// failed facts when core.job_failed_retention is set, have a per-message TTL.
// The worker removes the earlier facts of a finished job.
func jobsStreamConfig(cfg config.CoreConfig) jetstream.StreamConfig {
	return jetstream.StreamConfig{Name: natsresources.Jobs, Description: "Durable background job facts", Subjects: []string{"jobs.>"}, Storage: jetstream.FileStorage, Compression: jetstream.S2Compression, Replicas: cfg.Replicas, Retention: jetstream.LimitsPolicy, AllowMsgTTL: true}
}
