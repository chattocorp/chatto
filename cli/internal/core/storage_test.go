package core

import (
	"reflect"
	"slices"
	"testing"
	"time"

	"github.com/nats-io/nats.go/jetstream"

	"github.com/chattocorp/chatto/cli/internal/config"
	"github.com/chattocorp/chatto/cli/internal/natsresources"
	"github.com/chattocorp/chatto/cli/internal/testutil"
)

// TestStorageConfigsArePinned fails on every change to a resource
// configuration. Every replica updates its resources to its own configuration
// at startup, and replicas of different versions can run at the same time.
// Change an expected value only as a deliberate storage decision (ADR-114).
func TestStorageConfigsArePinned(t *testing.T) {
	const day = 24 * time.Hour
	cfg := config.CoreConfig{Replicas: 3}

	keyValues := map[string][2]jetstream.KeyValueConfig{
		"ENCRYPTION_KEYS": {EncryptionKeysConfig(cfg.Replicas), {
			Bucket: "ENCRYPTION_KEYS", Description: "KMS key-encryption keys (excluded from backups)",
			Storage: jetstream.FileStorage, History: 1, Replicas: 3,
		}},
		"RUNTIME_STATE": {runtimeStateConfig(cfg), {
			Bucket: "RUNTIME_STATE", Description: "Persisted latest-value runtime/user state",
			Storage: jetstream.FileStorage, History: 1, Compression: true, Replicas: 3, LimitMarkerTTL: day,
		}},
		"MEMORY_CACHE": {memoryCacheConfig(cfg), {
			Bucket: "MEMORY_CACHE", Description: "Volatile memory-backed runtime cache state",
			Storage: jetstream.MemoryStorage, History: 1, Replicas: 3, LimitMarkerTTL: time.Minute,
		}},
	}
	for name, configs := range keyValues {
		if !reflect.DeepEqual(configs[0], configs[1]) {
			t.Errorf("%s config = %+v, want %+v", name, configs[0], configs[1])
		}
	}

	objectStores := map[string][2]jetstream.ObjectStoreConfig{
		"ASSET_CACHE": {assetCacheConfig(cfg), {
			Bucket: "ASSET_CACHE", Description: "Cached resized images and Neighborhood images",
			Storage: jetstream.FileStorage, Compression: true, TTL: 7 * day, Replicas: 3,
		}},
		"SERVER_ASSETS": {serverAssetsConfig(cfg), {
			Bucket: "SERVER_ASSETS", Description: "Server asset binaries (avatars, branding, link previews, attachments)",
			Storage: jetstream.FileStorage, Compression: true, Replicas: 3,
		}},
		"PROJECTION_SNAPSHOTS": {projectionSnapshotsConfig(cfg), {
			Bucket: "PROJECTION_SNAPSHOTS", Description: "Encrypted ephemeral projection snapshots",
			Storage: jetstream.FileStorage, Compression: true, Replicas: 3, TTL: 7 * day,
		}},
	}
	for name, configs := range objectStores {
		if !reflect.DeepEqual(configs[0], configs[1]) {
			t.Errorf("%s config = %+v, want %+v", name, configs[0], configs[1])
		}
	}

	streams := map[string][2]jetstream.StreamConfig{
		"JOBS": {jobsStreamConfig(cfg), {Name: "JOBS", Description: "Durable background job facts", Subjects: []string{"jobs.>"}, Storage: jetstream.FileStorage, Compression: jetstream.S2Compression, Replicas: 3, Retention: jetstream.LimitsPolicy, AllowMsgTTL: true, AllowMsgSchedules: true, AllowRollup: true}},
		"EVT": {evtStreamConfig(cfg), {
			Name: "EVT", Description: "Event-sourcing log (ADR-033)", Subjects: []string{"evt.>"},
			Storage: jetstream.FileStorage, Compression: jetstream.S2Compression, Replicas: 3,
			AllowAtomicPublish: true,
			RePublish:          &jetstream.RePublish{Source: "evt.>", Destination: "live.evt.>"},
		}},
		"NOTIFICATIONS": {notificationsStreamConfig(cfg), {
			Name: "NOTIFICATIONS", Description: "Bounded notification lifecycle event log",
			Subjects: []string{
				"notifications.signalled", "notifications.read",
				"notifications.removed", "notifications.alert_resolved",
			},
			Storage: jetstream.FileStorage, Compression: jetstream.S2Compression, Replicas: 3,
			MaxAge: 91 * day, Duplicates: time.Minute, AllowMsgTTL: true, AllowAtomicPublish: true,
		}},
		"LOG": {logStreamConfig(cfg), {
			Name: "LOG", Description: "Retained operational diagnostics", Subjects: []string{"log.>"},
			Storage: jetstream.FileStorage, Compression: jetstream.S2Compression, Replicas: 3,
			Retention: jetstream.LimitsPolicy, MaxAge: 7 * day, Duplicates: 2 * time.Minute,
		}},
	}
	for name, configs := range streams {
		if !reflect.DeepEqual(configs[0], configs[1]) {
			t.Errorf("%s config = %+v, want %+v", name, configs[0], configs[1])
		}
	}
}

// TestNewChattoCoreProvisionsExactlyTheRegisteredResources fails when core
// creates a resource that the natsresources registry does not list, or when
// the registry lists a resource that core never creates. Backups, restores,
// and test resets depend on the registry.
func TestNewChattoCoreProvisionsExactlyTheRegisteredResources(t *testing.T) {
	_, nc := testutil.StartNATS(t)
	ctx := testContext(t)
	cfg := config.CoreConfig{
		SecretKey: "test-core-secret",
		Assets: config.AssetsConfig{
			SigningSecret:  "test-signing-secret",
			StorageBackend: config.StorageBackendNATS,
		},
		ProjectionSnapshots: true,
	}
	core, err := NewChattoCore(ctx, nc, cfg)
	if err != nil {
		t.Fatalf("NewChattoCore: %v", err)
	}

	var provisioned []string
	streams := core.js.ListStreams(ctx)
	for info := range streams.Info() {
		provisioned = append(provisioned, info.Config.Name)
	}
	if err := streams.Err(); err != nil {
		t.Fatal(err)
	}
	var registered []string
	for _, resource := range natsresources.Current() {
		registered = append(registered, resource.StreamName())
	}
	slices.Sort(provisioned)
	slices.Sort(registered)
	if !slices.Equal(provisioned, registered) {
		t.Fatalf("provisioned streams = %v, registered = %v", provisioned, registered)
	}
}

// A JOBS stream of an earlier release gains message schedules in place, with
// its facts. Existing servers upgrade without a migration.
func TestJobsStreamGainsMessageSchedulesInPlace(t *testing.T) {
	_, nc := testutil.StartNATS(t)
	ctx := testContext(t)
	js, err := jetstream.New(nc)
	if err != nil {
		t.Fatal(err)
	}
	cfg := config.CoreConfig{Replicas: 1}
	earlier := jobsStreamConfig(cfg)
	earlier.AllowMsgSchedules, earlier.AllowRollup = false, false
	if _, err = js.CreateStream(ctx, earlier); err != nil {
		t.Fatal(err)
	}
	if _, err = js.Publish(ctx, "jobs.work.j.queued", []byte(`{"id":"j"}`)); err != nil {
		t.Fatal(err)
	}
	stream, err := js.CreateOrUpdateStream(ctx, jobsStreamConfig(cfg))
	if err != nil {
		t.Fatalf("update JOBS: %v", err)
	}
	info, err := stream.Info(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if !info.Config.AllowMsgSchedules || !info.Config.AllowRollup || !info.Config.AllowMsgTTL || info.State.Msgs != 1 {
		t.Fatalf("JOBS after update = %+v, %d messages", info.Config, info.State.Msgs)
	}
}
