package cmd

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/chattocorp/chatto/cli/internal/evtstream"
	"github.com/chattocorp/chatto/cli/internal/projectionsnapshot"
	"github.com/chattocorp/chatto/cli/internal/testutil"
	"github.com/chattocorp/chatto/pkg/jetstreamutil"
	"github.com/nats-io/jsm.go"
	"github.com/nats-io/nats-server/v2/server"
	"github.com/nats-io/nats.go"
	"github.com/nats-io/nats.go/jetstream"
)

const backupTestSnapshotSecret = "000102030405060708090a0b0c0d0e0f101112131415161718191a1b1c1d1e1f"

type backupTestSnapshotBlobs struct{ store jetstream.ObjectStore }

func (b backupTestSnapshotBlobs) Backend() string { return "nats" }
func (b backupTestSnapshotBlobs) Put(ctx context.Context, key string, data []byte, _ string) error {
	_, err := b.store.PutBytes(ctx, key, data)
	return err
}
func (b backupTestSnapshotBlobs) Get(ctx context.Context, key string, max int64) ([]byte, error) {
	data, err := b.store.GetBytes(ctx, key)
	if errors.Is(err, jetstream.ErrObjectNotFound) {
		return nil, projectionsnapshot.ErrBlobNotFound
	}
	if err != nil {
		return nil, err
	}
	if int64(len(data)) > max {
		return nil, fmt.Errorf("snapshot exceeds %d bytes", max)
	}
	return data, nil
}
func (b backupTestSnapshotBlobs) Delete(ctx context.Context, key string) error {
	if err := b.store.Delete(ctx, key); errors.Is(err, jetstream.ErrObjectNotFound) {
		return projectionsnapshot.ErrBlobNotFound
	} else {
		return err
	}
}
func (backupTestSnapshotBlobs) Walk(context.Context, string, func(projectionsnapshot.BlobInfo) error) error {
	return errors.New("backup test snapshot inventory is not implemented")
}
func (backupTestSnapshotBlobs) Stat(context.Context, string) (projectionsnapshot.BlobInfo, error) {
	return projectionsnapshot.BlobInfo{}, errors.New("backup test snapshot stat is not implemented")
}

type backupTestSnapshotPointers struct{ kv jetstream.KeyValue }

func (p backupTestSnapshotPointers) GetPointer(ctx context.Context, key string) ([]byte, uint64, error) {
	entry, err := p.kv.Get(ctx, key)
	if errors.Is(err, jetstream.ErrKeyNotFound) {
		return nil, 0, projectionsnapshot.ErrPointerNotFound
	}
	if err != nil {
		return nil, 0, err
	}
	return entry.Value(), entry.Revision(), nil
}
func (p backupTestSnapshotPointers) CreatePointer(ctx context.Context, key string, value []byte) (uint64, error) {
	revision, err := p.kv.Create(ctx, key, value)
	if jetstreamutil.IsSequenceConflict(err) {
		return 0, projectionsnapshot.ErrPointerConflict
	}
	return revision, err
}
func (p backupTestSnapshotPointers) UpdatePointer(ctx context.Context, key string, value []byte, expected uint64) (uint64, error) {
	revision, err := p.kv.Update(ctx, key, value, expected)
	if jetstreamutil.IsSequenceConflict(err) || errors.Is(err, jetstream.ErrKeyNotFound) {
		return 0, projectionsnapshot.ErrPointerConflict
	}
	return revision, err
}

func TestBackupStagingIsPrivateAndRemoved(t *testing.T) {
	archivePath := filepath.Join(t.TempDir(), "backup.tar.gz")
	staging, err := newBackupStaging(archivePath)
	if err != nil {
		t.Fatal(err)
	}
	root := staging.root
	for _, path := range []string{staging.root, staging.backupDir, staging.streamsDir} {
		info, err := os.Stat(path)
		if err != nil {
			t.Fatal(err)
		}
		if got := info.Mode().Perm(); got != 0700 {
			t.Fatalf("%s mode = %o, want 700", path, got)
		}
	}
	staging.cleanup()
	if _, err := os.Stat(root); !os.IsNotExist(err) {
		t.Fatalf("staging directory still exists after cleanup: %v", err)
	}
}

func TestSecureBackupStagingRestrictsFiles(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "streams")
	if err := os.Mkdir(dir, 0755); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(dir, "snapshot.bin")
	if err := os.WriteFile(file, []byte("secret"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := secureBackupStaging(root); err != nil {
		t.Fatal(err)
	}
	for path, want := range map[string]os.FileMode{root: 0700, dir: 0700, file: 0600} {
		info, err := os.Stat(path)
		if err != nil {
			t.Fatal(err)
		}
		if got := info.Mode().Perm(); got != want {
			t.Fatalf("%s mode = %o, want %o", path, got, want)
		}
	}
}

func TestWriteArchiveAtomically(t *testing.T) {
	dir := t.TempDir()
	dest := filepath.Join(dir, "backup.tar.gz")
	if err := os.WriteFile(dest, []byte("old"), 0644); err != nil {
		t.Fatal(err)
	}
	wantErr := errors.New("write failed")
	if err := writeArchiveAtomically(dest, func(w io.Writer) error {
		_, _ = w.Write([]byte("partial"))
		return wantErr
	}); !errors.Is(err, wantErr) {
		t.Fatalf("error = %v, want %v", err, wantErr)
	}
	if data, err := os.ReadFile(dest); err != nil || string(data) != "old" {
		t.Fatalf("destination changed after failed write: data=%q err=%v", data, err)
	}

	if err := writeArchiveAtomically(dest, func(w io.Writer) error {
		_, err := w.Write([]byte("complete"))
		return err
	}); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(dest)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0600 {
		t.Fatalf("archive mode = %o, want 600", info.Mode().Perm())
	}
	if matches, _ := filepath.Glob(filepath.Join(dir, ".backup.tar.gz.tmp-*")); len(matches) != 0 {
		t.Fatalf("temporary archive files remain: %v", matches)
	}
}

type testTarEntry struct {
	name     string
	typeflag byte
	data     string
}

func makeTarGz(t *testing.T, entries ...testTarEntry) []byte {
	t.Helper()
	var out bytes.Buffer
	gz := gzip.NewWriter(&out)
	tw := tar.NewWriter(gz)
	for _, entry := range entries {
		header := &tar.Header{Name: entry.name, Typeflag: entry.typeflag, Mode: 0600, Size: int64(len(entry.data))}
		if err := tw.WriteHeader(header); err != nil {
			t.Fatal(err)
		}
		if _, err := tw.Write([]byte(entry.data)); err != nil {
			t.Fatal(err)
		}
	}
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := gz.Close(); err != nil {
		t.Fatal(err)
	}
	return out.Bytes()
}

func TestReadTarGzRejectsUnsafeOrOversizedArchives(t *testing.T) {
	tests := []struct {
		name       string
		entries    []testTarEntry
		maxEntries int
		maxFile    int64
		maxTotal   int64
	}{
		{name: "path traversal", entries: []testTarEntry{{name: "../escape", typeflag: tar.TypeReg, data: "x"}}, maxEntries: 10, maxFile: 10, maxTotal: 10},
		{name: "symlink", entries: []testTarEntry{{name: "backup/link", typeflag: tar.TypeSymlink}}, maxEntries: 10, maxFile: 10, maxTotal: 10},
		{name: "entry count", entries: []testTarEntry{{name: "backup/a", typeflag: tar.TypeReg}, {name: "backup/b", typeflag: tar.TypeReg}}, maxEntries: 1, maxFile: 10, maxTotal: 10},
		{name: "file size", entries: []testTarEntry{{name: "backup/a", typeflag: tar.TypeReg, data: "12345"}}, maxEntries: 10, maxFile: 4, maxTotal: 10},
		{name: "total size", entries: []testTarEntry{{name: "backup/a", typeflag: tar.TypeReg, data: "123"}, {name: "backup/b", typeflag: tar.TypeReg, data: "456"}}, maxEntries: 10, maxFile: 10, maxTotal: 5},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if err := readTarGzWithLimits(bytes.NewReader(makeTarGz(t, tt.entries...)), t.TempDir(), tt.maxEntries, tt.maxFile, tt.maxTotal); err == nil {
				t.Fatal("readTarGzWithLimits accepted unsafe archive")
			}
		})
	}
}

func TestSkipReason(t *testing.T) {
	tests := []struct {
		name        string
		includeKeys bool
		wantSkip    bool
		wantReason  string
	}{
		// Should be skipped (default: includeKeys=false)
		{"KV_MEMORY_CACHE", false, true, "ephemeral (memory storage)"},
		{"LOG", false, true, "retained diagnostics (not recovery state)"},
		{"LOG", true, true, "retained diagnostics (not recovery state)"},
		{"KV_USER_PRESENCE", false, true, "ephemeral (memory storage)"},
		{"KV_CALL_STATE", false, true, "ephemeral (memory storage)"},
		{"KV_ENCRYPTION_KEYS", false, true, "security (keys excluded from backups; pass --include-keys to override)"},
		{"KV_LINK_PREVIEW_CACHE", false, true, "cache (regeneratable)"},
		{"KV_AUTH_TOKENS", false, true, "security (prevents token leakage)"},
		{"OBJ_ASSET_CACHE", false, true, "cache (regeneratable)"},
		{"OBJ_NEIGHBORHOOD_IMAGES", false, true, "cache (regeneratable)"},
		{"OBJ_UPLOAD_CHUNKS", false, true, "temporary upload chunks"},
		{"OBJ_UPLOAD_CHUNKS", true, true, "temporary upload chunks"},

		// With --include-keys, KV_ENCRYPTION_KEYS is backed up; others stay skipped.
		{"KV_ENCRYPTION_KEYS", true, false, ""},
		{"KV_MEMORY_CACHE", true, true, "ephemeral (memory storage)"},
		{"KV_USER_PRESENCE", true, true, "ephemeral (memory storage)"},
		{"KV_AUTH_TOKENS", true, true, "security (prevents token leakage)"},

		// Should NOT be skipped regardless of includeKeys. OBJ_INSTANCE_ASSETS
		// is legacy pre-0.1 data, but 0.0.x backups must preserve it so 0.1
		// boot can copy those objects into SERVER_ASSETS.
		{"KV_INSTANCE", false, false, ""},
		{"KV_INSTANCE_RBAC", false, false, ""},
		{"KV_INSTANCE_CONFIG", false, false, ""},
		{"KV_RUNTIME_STATE", false, false, ""},
		{"NOTIFICATIONS", false, false, ""},
		{"OBJ_INSTANCE_ASSETS", false, false, ""},
		{"OBJ_PROJECTION_SNAPSHOTS", false, false, ""},
		{"OBJ_SERVER_ASSETS", false, false, ""},
		{"SPACE_abc123_EVENTS", false, false, ""},
		{"KV_SPACE_abc123_CONFIG", false, false, ""},
		{"KV_SPACE_abc123_RBAC", false, false, ""},
		{"KV_SPACE_abc123_RUNTIME", false, false, ""},
		{"KV_SPACE_abc123_BODIES", false, false, ""},
		{"KV_SPACE_abc123_REACTIONS", false, false, ""},
		{"KV_SPACE_abc123_THREADS", false, false, ""},
		{"OBJ_SPACE_abc123_ASSETS", false, false, ""},
	}

	for _, tt := range tests {
		t.Run(fmt.Sprintf("%s/includeKeys=%v", tt.name, tt.includeKeys), func(t *testing.T) {
			reason := skipReason(tt.name, tt.includeKeys)
			if tt.wantSkip {
				if reason == "" {
					t.Errorf("expected stream %q to be skipped, but got no reason", tt.name)
				}
				if reason != tt.wantReason {
					t.Errorf("expected reason %q, got %q", tt.wantReason, reason)
				}
			} else {
				if reason != "" {
					t.Errorf("expected stream %q to NOT be skipped, but got reason %q", tt.name, reason)
				}
			}
		})
	}
}

func TestOrderBackupStreamsPreservesNotificationCausality(t *testing.T) {
	names := []string{
		"NOTIFICATIONS",
		"KV_INSTANCE",
		"KV_RUNTIME_STATE",
		"EVT",
		"OBJ_SERVER_ASSETS",
	}

	orderBackupStreams(names)

	positions := make(map[string]int, len(names))
	for i, name := range names {
		positions[name] = i
	}
	if !(positions["EVT"] < positions["KV_RUNTIME_STATE"] &&
		positions["KV_RUNTIME_STATE"] < positions["NOTIFICATIONS"]) {
		t.Fatalf("notification backup order = %v, want EVT before runtime state before notifications", names)
	}
	if positions["KV_INSTANCE"] > positions["OBJ_SERVER_ASSETS"] {
		t.Fatalf("unconstrained stream order changed: %v", names)
	}
}

func TestClassifyStream(t *testing.T) {
	tests := []struct {
		name     string
		wantType string
	}{
		{"KV_INSTANCE", "kv"},
		{"KV_SPACE_abc_CONFIG", "kv"},
		{"OBJ_INSTANCE_ASSETS", "object_store"},
		{"OBJ_PROJECTION_SNAPSHOTS", "object_store"},
		{"OBJ_SPACE_abc_ASSETS", "object_store"},
		{"SPACE_abc_EVENTS", "stream"},
		{"SOME_OTHER_STREAM", "stream"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := classifyStream(tt.name)
			if got != tt.wantType {
				t.Errorf("classifyStream(%q) = %q, want %q", tt.name, got, tt.wantType)
			}
		})
	}
}

func TestFormatBytes(t *testing.T) {
	tests := []struct {
		bytes uint64
		want  string
	}{
		{0, "0 B"},
		{100, "100 B"},
		{1023, "1023 B"},
		{1024, "1.0 KB"},
		{1536, "1.5 KB"},
		{1048576, "1.0 MB"},
		{1073741824, "1.0 GB"},
	}

	for _, tt := range tests {
		t.Run(tt.want, func(t *testing.T) {
			got := formatBytes(tt.bytes)
			if got != tt.want {
				t.Errorf("formatBytes(%d) = %q, want %q", tt.bytes, got, tt.want)
			}
		})
	}
}

func TestCreateAndExtractTarGz(t *testing.T) {
	// Create a temp source directory with test files
	srcDir := t.TempDir()
	subDir := filepath.Join(srcDir, "subdir")
	if err := os.MkdirAll(subDir, 0755); err != nil {
		t.Fatal(err)
	}

	// Write test files
	if err := os.WriteFile(filepath.Join(srcDir, "file1.txt"), []byte("hello"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(subDir, "file2.txt"), []byte("world"), 0644); err != nil {
		t.Fatal(err)
	}

	// Create archive
	archivePath := filepath.Join(t.TempDir(), "test.tar.gz")
	if err := createTarGz(srcDir, archivePath); err != nil {
		t.Fatal("createTarGz failed:", err)
	}

	// Verify archive exists
	info, err := os.Stat(archivePath)
	if err != nil {
		t.Fatal("archive not created:", err)
	}
	if info.Size() == 0 {
		t.Fatal("archive is empty")
	}

	// Extract archive
	extractDir := t.TempDir()
	if err := readTarGz(openTestArchive(t, archivePath), extractDir); err != nil {
		t.Fatal("readTarGz failed:", err)
	}

	// The archive should contain a directory named after the source
	baseName := filepath.Base(srcDir)
	extractedBase := filepath.Join(extractDir, baseName)

	// Verify extracted files
	content1, err := os.ReadFile(filepath.Join(extractedBase, "file1.txt"))
	if err != nil {
		t.Fatal("failed to read extracted file1.txt:", err)
	}
	if string(content1) != "hello" {
		t.Errorf("file1.txt content = %q, want %q", string(content1), "hello")
	}

	content2, err := os.ReadFile(filepath.Join(extractedBase, "subdir", "file2.txt"))
	if err != nil {
		t.Fatal("failed to read extracted subdir/file2.txt:", err)
	}
	if string(content2) != "world" {
		t.Errorf("file2.txt content = %q, want %q", string(content2), "world")
	}
}

// startTestNATS starts an embedded NATS server for testing and returns the
// server, a connected client, and a JetStream context. Cleanup is automatic.
func startTestNATS(t *testing.T) (*server.Server, *nats.Conn, jetstream.JetStream) {
	t.Helper()

	ns, nc := testutil.StartNATS(t)

	js, err := jetstream.New(nc)
	if err != nil {
		t.Fatalf("Failed to create JetStream context: %v", err)
	}

	return ns, nc, js
}

func TestBackupRestoreRoundTrip(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	// --- Source server: create test data ---

	_, srcNC, srcJS := startTestNATS(t)

	// Create a KV bucket with some entries
	kv, err := srcJS.CreateKeyValue(ctx, jetstream.KeyValueConfig{
		Bucket:  "TEST_DATA",
		Storage: jetstream.FileStorage,
	})
	if err != nil {
		t.Fatal("Failed to create KV bucket:", err)
	}

	testEntries := map[string]string{
		"user.alice": `{"name":"Alice"}`,
		"user.bob":   `{"name":"Bob"}`,
		"config.app": `{"theme":"dark"}`,
	}
	for k, v := range testEntries {
		if _, err := kv.PutString(ctx, k, v); err != nil {
			t.Fatalf("Failed to put KV entry %s: %v", k, err)
		}
	}

	// Create a regular stream with messages
	_, err = srcJS.CreateStream(ctx, jetstream.StreamConfig{
		Name:     "TEST_EVENTS",
		Subjects: []string{"events.>"},
		Storage:  jetstream.FileStorage,
		Metadata: map[string]string{
			evtstream.IdentityMetadataKey: "evt-incarnation-v1:aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa",
		},
	})
	if err != nil {
		t.Fatal("Failed to create stream:", err)
	}

	testMessages := []string{
		"events.room1.msg1",
		"events.room1.msg2",
		"events.room2.msg1",
	}
	for _, subj := range testMessages {
		if _, err := srcJS.Publish(ctx, subj, []byte("payload:"+subj)); err != nil {
			t.Fatalf("Failed to publish to %s: %v", subj, err)
		}
	}

	// Notification history and its durable Alert-consumer position cross the
	// backup boundary together.
	notifications, err := srcJS.CreateStream(ctx, jetstream.StreamConfig{
		Name: "NOTIFICATIONS", Subjects: []string{"notifications.signalled", "notifications.read", "notifications.removed", "notifications.alert_resolved"},
		Storage: jetstream.FileStorage, MaxAge: 91 * 24 * time.Hour, AllowMsgTTL: true,
	})
	if err != nil {
		t.Fatal("Failed to create notification stream:", err)
	}
	if _, err := notifications.CreateConsumer(ctx, jetstream.ConsumerConfig{
		Name: "chatto-notification-alert-delivery-v1", Durable: "chatto-notification-alert-delivery-v1",
		FilterSubject: "notifications.signalled", AckPolicy: jetstream.AckExplicitPolicy,
	}); err != nil {
		t.Fatal("Failed to create notification consumer:", err)
	}
	notificationAck, err := srcJS.Publish(ctx, "notifications.signalled", []byte("pending-signal"), jetstream.WithMsgTTL(90*24*time.Hour))
	if err != nil {
		t.Fatal("Failed to publish pending notification signal:", err)
	}
	sourceSignal, err := notifications.GetMsg(ctx, notificationAck.Sequence)
	if err != nil {
		t.Fatal("Failed to inspect pending notification signal:", err)
	}
	sourceSignalPublishedAt := sourceSignal.Time

	// NATS-backed projection snapshots use a dedicated Object Store and an
	// encrypted OCC pointer in RUNTIME_STATE. Save a real snapshot so the test
	// proves the two restored resources remain usable together.
	snapshotStore, err := srcJS.CreateObjectStore(ctx, jetstream.ObjectStoreConfig{
		Bucket:  "PROJECTION_SNAPSHOTS",
		Storage: jetstream.FileStorage,
	})
	if err != nil {
		t.Fatal("Failed to create snapshot object store:", err)
	}
	runtimeState, err := srcJS.CreateKeyValue(ctx, jetstream.KeyValueConfig{
		Bucket:         "RUNTIME_STATE",
		Storage:        jetstream.FileStorage,
		LimitMarkerTTL: 24 * time.Hour,
	})
	if err != nil {
		t.Fatal("Failed to create runtime state bucket:", err)
	}
	// Only the temporary store is excluded. Older sessions can still
	// reference chunks in the permanent asset store.
	for bucket, key := range map[string]string{
		"UPLOAD_CHUNKS": "upload_chunk.partial.0.chunk",
		"SERVER_ASSETS": "asset-upload.legacy.0.chunk",
	} {
		store, err := srcJS.CreateObjectStore(ctx, jetstream.ObjectStoreConfig{Bucket: bucket, Storage: jetstream.FileStorage})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := store.PutBytes(ctx, key, []byte("chunk")); err != nil {
			t.Fatal(err)
		}
	}
	uploads := map[string]string{
		"malformed": `{"status":`,
		"partial":   `{"status":"open","committed_offset":5,"chunk_keys":["upload_chunk.partial.0.chunk"]}`,
		"legacy":    `{"status":"open","committed_offset":5,"chunk_keys":["asset-upload.legacy.0.chunk"]}`,
		"missing":   `{"status":"open","committed_offset":10,"chunk_keys":["asset-upload.legacy.0.chunk","asset-upload.legacy.5.missing"]}`,
		"complete":  `{"status":"completed","asset_id":"stored","chunk_keys":["upload_chunk.complete.0.chunk"]}`,
		"empty":     `{"status":"open","committed_offset":0}`,
		"direct":    `{"status":"open","direct":{"asset_id":"direct"}}`,
	}
	const sessionTTL = 15 * time.Minute
	for id, value := range uploads {
		ttl := sessionTTL
		if id == "complete" || id == "direct" {
			ttl = 24 * time.Hour
		}
		if _, err := runtimeState.Create(ctx, "asset_upload."+id, []byte(value), jetstream.KeyTTL(ttl)); err != nil {
			t.Fatal(err)
		}
	}
	sourceUpload, err := runtimeState.Get(ctx, "asset_upload.legacy")
	if err != nil {
		t.Fatal(err)
	}
	const uiKey = "message_ui.room.original"
	for _, value := range []string{"previous encrypted view", "latest encrypted view"} {
		if _, err := runtimeState.Put(ctx, uiKey, []byte(value)); err != nil {
			t.Fatal(err)
		}
	}
	snapshotRepository, err := projectionsnapshot.NewRepository(backupTestSnapshotBlobs{store: snapshotStore}, projectionsnapshot.RepositoryOptions{
		Pointers: backupTestSnapshotPointers{kv: runtimeState}, SecretHex: backupTestSnapshotSecret, ProducerVersion: "backup-test",
	})
	if err != nil {
		t.Fatal("Failed to create snapshot repository:", err)
	}
	snapshotPayload := []byte("restorable projection state")
	savedSnapshot, err := snapshotRepository.Save(ctx, projectionsnapshot.SaveInput{
		ProjectionKey: projectionsnapshot.ProjectionThreadsKey, ContractID: "v1", StreamName: "TEST_EVENTS",
		StreamIdentity: "evt-incarnation-v1:aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa", CutoffSequence: 3, Payload: snapshotPayload,
	})
	if err != nil {
		t.Fatal("Failed to save snapshot:", err)
	}

	// Create a memory-only stream (should be skipped)
	_, err = srcJS.CreateKeyValue(ctx, jetstream.KeyValueConfig{
		Bucket:  "MEMORY_CACHE",
		Storage: jetstream.MemoryStorage,
	})
	if err != nil {
		t.Fatal("Failed to create memory KV:", err)
	}

	// --- Backup: snapshot all streams ---

	srcMgr, err := jsm.New(srcNC)
	if err != nil {
		t.Fatal("Failed to create JSM manager:", err)
	}

	streamNames, err := enumerateStreams(ctx, srcJS)
	if err != nil {
		t.Fatal("Failed to enumerate streams:", err)
	}

	backupDir := filepath.Join(t.TempDir(), "backup")
	streamsDir := filepath.Join(backupDir, "streams")
	if err := os.MkdirAll(streamsDir, 0755); err != nil {
		t.Fatal(err)
	}

	manifest := BackupManifest{
		Version:   1,
		CreatedAt: time.Now().UTC(),
		Streams:   make([]StreamBackupInfo, 0),
	}

	for i, name := range streamNames {
		info := backupStream(ctx, srcMgr, name, streamsDir, i+1, len(streamNames), false)
		manifest.Streams = append(manifest.Streams, info)

		if info.Error != "" {
			manifest.Stats.Failed++
		} else if info.Type == "skipped" {
			manifest.Stats.Skipped++
		} else {
			manifest.Stats.TotalBytes += info.Bytes
		}
	}
	manifest.Stats.TotalStreams = len(streamNames) - manifest.Stats.Skipped - manifest.Stats.Failed

	// Verify the backup skipped MEMORY_CACHE
	var skippedMemoryCache bool
	for _, s := range manifest.Streams {
		if s.Name == "KV_MEMORY_CACHE" && s.Type == "skipped" {
			skippedMemoryCache = true
		}
	}
	if !skippedMemoryCache {
		t.Error("Expected KV_MEMORY_CACHE to be skipped in backup")
	}

	// Write manifest
	manifestData, err := json.MarshalIndent(manifest, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(backupDir, "manifest.json"), manifestData, 0644); err != nil {
		t.Fatal(err)
	}

	// Create tar.gz archive
	archivePath := filepath.Join(t.TempDir(), "backup.tar.gz")
	if err := createTarGz(backupDir, archivePath); err != nil {
		t.Fatal("Failed to create archive:", err)
	}

	// --- Restore: extract archive and restore to a fresh server ---

	_, dstNC, dstJS := startTestNATS(t)

	// Extract archive
	extractDir := t.TempDir()
	if err := readTarGz(openTestArchive(t, archivePath), extractDir); err != nil {
		t.Fatal("Failed to extract archive:", err)
	}

	// Find the backup dir inside the extract
	entries, err := os.ReadDir(extractDir)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 || !entries[0].IsDir() {
		t.Fatal("Unexpected archive structure")
	}
	restoredBackupDir := filepath.Join(extractDir, entries[0].Name())

	// Read manifest from extracted archive
	restoredManifestData, err := os.ReadFile(filepath.Join(restoredBackupDir, "manifest.json"))
	if err != nil {
		t.Fatal("Failed to read restored manifest:", err)
	}

	var restoredManifest BackupManifest
	if err := json.Unmarshal(restoredManifestData, &restoredManifest); err != nil {
		t.Fatal("Failed to parse restored manifest:", err)
	}

	if _, err := os.Stat(filepath.Join(restoredBackupDir, "streams", "OBJ_UPLOAD_CHUNKS")); !os.IsNotExist(err) {
		t.Fatalf("temporary chunks in backup archive: %v", err)
	}
	if err := restoreStreams(ctx, dstNC, restoredBackupDir, restoredManifest, 1, "error"); err != nil {
		t.Fatal(err)
	}
	restored, err := enumerateStreams(ctx, dstJS)
	if err != nil {
		t.Fatal(err)
	}
	if len(restored) != manifest.Stats.TotalStreams {
		t.Errorf("Restored %d streams, expected %d", len(restored), manifest.Stats.TotalStreams)
	}
	if _, err := dstJS.ObjectStore(ctx, "UPLOAD_CHUNKS"); !errors.Is(err, jetstream.ErrBucketNotFound) {
		t.Fatalf("temporary store after restore: %v", err)
	}

	// --- Verify: check all data survived the round-trip ---

	// Verify KV data
	restoredKV, err := dstJS.KeyValue(ctx, "TEST_DATA")
	if err != nil {
		t.Fatal("Failed to open restored KV bucket:", err)
	}

	for k, want := range testEntries {
		entry, err := restoredKV.Get(ctx, k)
		if err != nil {
			t.Fatalf("Failed to get restored KV entry %s: %v", k, err)
		}
		if string(entry.Value()) != want {
			t.Errorf("KV entry %s = %q, want %q", k, string(entry.Value()), want)
		}
	}

	// Verify stream messages
	restoredStream, err := dstJS.Stream(ctx, "TEST_EVENTS")
	if err != nil {
		t.Fatal("Failed to open restored stream:", err)
	}

	info, err := restoredStream.Info(ctx)
	if err != nil {
		t.Fatal("Failed to get stream info:", err)
	}
	if info.State.Msgs != uint64(len(testMessages)) {
		t.Errorf("Stream has %d messages, want %d", info.State.Msgs, len(testMessages))
	}
	if got := info.Config.Metadata[evtstream.IdentityMetadataKey]; got != "evt-incarnation-v1:aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa" {
		t.Errorf("Restored EVT stream identity = %q", got)
	}

	restoredNotifications, err := dstJS.Stream(ctx, "NOTIFICATIONS")
	if err != nil {
		t.Fatal("Failed to open restored notification stream:", err)
	}
	restoredNotificationConsumer, err := restoredNotifications.Consumer(ctx, "chatto-notification-alert-delivery-v1")
	if err != nil {
		t.Fatal("Failed to open restored notification consumer:", err)
	}
	alert, err := restoredNotificationConsumer.Next()
	if err != nil {
		t.Fatal("Failed to fetch restored pending notification alert:", err)
	}
	if string(alert.Data()) != "pending-signal" {
		t.Fatalf("Restored notification signal = %q, want pending-signal", alert.Data())
	}
	metadata, err := alert.Metadata()
	if err != nil {
		t.Fatal("Failed to inspect restored notification alert metadata:", err)
	}
	if !metadata.Timestamp.Equal(sourceSignalPublishedAt) {
		t.Fatalf("Restored notification published at = %v, want original %v", metadata.Timestamp, sourceSignalPublishedAt)
	}

	restoredSnapshotStore, err := dstJS.ObjectStore(ctx, "PROJECTION_SNAPSHOTS")
	if err != nil {
		t.Fatal("Failed to open restored snapshot object store:", err)
	}
	restoredRuntimeState, err := dstJS.KeyValue(ctx, "RUNTIME_STATE")
	if err != nil {
		t.Fatal("Failed to open restored runtime state:", err)
	}
	for id, value := range uploads {
		entry, err := restoredRuntimeState.Get(ctx, "asset_upload."+id)
		if id == "partial" || id == "missing" || id == "malformed" {
			if !errors.Is(err, jetstream.ErrKeyNotFound) {
				t.Errorf("incomplete upload %q survived restore: %v", id, err)
			}
		} else if err != nil || string(entry.Value()) != value {
			t.Errorf("restore changed upload %q: %v", id, err)
		}
	}

	// JetStream must expire the session at its original deadline, even
	// when no Chatto process is running to clean it up.
	runtimeStream, err := dstJS.Stream(ctx, "KV_RUNTIME_STATE")
	if err != nil {
		t.Fatal(err)
	}
	restoredUpload, err := runtimeStream.GetMsg(ctx, sourceUpload.Revision())
	if err != nil {
		t.Fatal(err)
	}
	if ttl := restoredUpload.Header.Get(jetstream.MsgTTLHeader); ttl != sessionTTL.String() || !restoredUpload.Time.Equal(sourceUpload.Created()) {
		t.Fatalf("restored session created at %v with TTL %q, want %v with TTL %v", restoredUpload.Time, ttl, sourceUpload.Created(), sessionTTL)
	}

	// A second restore with --conflict=skip must not change target sessions.
	if _, err := restoredRuntimeState.PutString(ctx, "asset_upload.existing", uploads["partial"]); err != nil {
		t.Fatal(err)
	}
	if err := restoreStreams(ctx, dstNC, restoredBackupDir, restoredManifest, 1, "skip"); err != nil {
		t.Fatal(err)
	}
	if _, err := restoredRuntimeState.Get(ctx, "asset_upload.existing"); err != nil {
		t.Fatalf("skipped runtime state was modified: %v", err)
	}

	ui, err := restoredRuntimeState.Get(ctx, uiKey)
	if err != nil || string(ui.Value()) != "latest encrypted view" {
		t.Fatalf("missing latest message UI in restored runtime state: %v", err)
	}
	restoredRepository, err := projectionsnapshot.NewRepository(backupTestSnapshotBlobs{store: restoredSnapshotStore}, projectionsnapshot.RepositoryOptions{
		Pointers: backupTestSnapshotPointers{kv: restoredRuntimeState}, SecretHex: backupTestSnapshotSecret, ProducerVersion: "restore-test",
	})
	if err != nil {
		t.Fatal("Failed to create restored snapshot repository:", err)
	}
	restoredSnapshot, err := restoredRepository.Load(ctx, projectionsnapshot.ProjectionThreadsKey, "v1", "TEST_EVENTS", "evt-incarnation-v1:aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa", 3)
	if err != nil {
		t.Fatal("Failed to load restored snapshot:", err)
	}
	if restoredSnapshot.GenerationID != savedSnapshot.GenerationID || restoredSnapshot.CutoffSequence != 3 || !bytes.Equal(restoredSnapshot.Payload, snapshotPayload) {
		t.Errorf("Restored snapshot = %#v, want generation %s with original payload", restoredSnapshot, savedSnapshot.GenerationID)
	}

	// Read back each message and verify payload
	cons, err := restoredStream.CreateConsumer(ctx, jetstream.ConsumerConfig{
		DeliverPolicy: jetstream.DeliverAllPolicy,
		AckPolicy:     jetstream.AckExplicitPolicy,
	})
	if err != nil {
		t.Fatal("Failed to create consumer:", err)
	}

	for i := range len(testMessages) {
		msg, err := cons.Next()
		if err != nil {
			t.Fatalf("Failed to fetch message %d: %v", i, err)
		}
		wantPayload := "payload:" + msg.Subject()
		if string(msg.Data()) != wantPayload {
			t.Errorf("Message %d: payload = %q, want %q", i, string(msg.Data()), wantPayload)
		}
	}

	// Verify MEMORY_CACHE was NOT restored (it was skipped)
	_, err = dstJS.KeyValue(ctx, "MEMORY_CACHE")
	if err == nil {
		t.Error("MEMORY_CACHE should not have been restored (was skipped during backup)")
	}
}

func TestEncryptedTarGzRoundTrip(t *testing.T) {
	// Create a temp source directory with test files
	srcDir := t.TempDir()
	subDir := filepath.Join(srcDir, "subdir")
	if err := os.MkdirAll(subDir, 0755); err != nil {
		t.Fatal(err)
	}

	if err := os.WriteFile(filepath.Join(srcDir, "file1.txt"), []byte("hello encrypted"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(subDir, "file2.txt"), []byte("world encrypted"), 0644); err != nil {
		t.Fatal(err)
	}

	passphrase := "test-backup-passphrase"
	archivePath := filepath.Join(t.TempDir(), "test.tar.gz.age")

	// Create encrypted archive
	if err := createEncryptedTarGz(srcDir, archivePath, passphrase); err != nil {
		t.Fatal("createEncryptedTarGz failed:", err)
	}

	// Verify archive starts with age header
	data, err := os.ReadFile(archivePath)
	if err != nil {
		t.Fatal("Failed to read archive:", err)
	}
	if !strings.HasPrefix(string(data), "age-encryption.org/v1\n") {
		t.Error("Encrypted archive does not start with age header")
	}

	// Extract with correct passphrase
	extractDir := t.TempDir()
	if err := extractEncryptedTarGzReader(openTestArchive(t, archivePath), extractDir, passphrase); err != nil {
		t.Fatal("extractEncryptedTarGzReader failed:", err)
	}

	baseName := filepath.Base(srcDir)
	extractedBase := filepath.Join(extractDir, baseName)

	content1, err := os.ReadFile(filepath.Join(extractedBase, "file1.txt"))
	if err != nil {
		t.Fatal("failed to read extracted file1.txt:", err)
	}
	if string(content1) != "hello encrypted" {
		t.Errorf("file1.txt content = %q, want %q", string(content1), "hello encrypted")
	}

	content2, err := os.ReadFile(filepath.Join(extractedBase, "subdir", "file2.txt"))
	if err != nil {
		t.Fatal("failed to read extracted subdir/file2.txt:", err)
	}
	if string(content2) != "world encrypted" {
		t.Errorf("file2.txt content = %q, want %q", string(content2), "world encrypted")
	}

	// Extract with wrong passphrase should fail
	failDir := t.TempDir()
	if err := extractEncryptedTarGzReader(openTestArchive(t, archivePath), failDir, "wrong-passphrase"); err == nil {
		t.Error("Expected extraction to fail with wrong passphrase")
	}
}

func TestIsAgeEncrypted(t *testing.T) {
	tmpDir := t.TempDir()

	// Create an age-encrypted file
	encFile := filepath.Join(tmpDir, "encrypted.age")
	if err := os.WriteFile(encFile, []byte("age-encryption.org/v1\nsome data"), 0644); err != nil {
		t.Fatal(err)
	}

	// Create a plain file
	plainFile := filepath.Join(tmpDir, "plain.tar.gz")
	if err := os.WriteFile(plainFile, []byte{0x1f, 0x8b, 0x08}, 0644); err != nil {
		t.Fatal(err)
	}

	tests := []struct {
		name string
		path string
		want bool
	}{
		{"age encrypted file", encFile, true},
		{"plain tar.gz file", plainFile, false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := isAgeEncryptedReader(openTestArchive(t, tt.path))
			if err != nil {
				t.Fatalf("isAgeEncryptedReader(%q): %v", tt.path, err)
			}
			if got != tt.want {
				t.Errorf("isAgeEncryptedReader(%q) = %v, want %v", tt.path, got, tt.want)
			}
		})
	}
}

// openTestArchive opens an archive as restore does and closes it when the test ends.
func openTestArchive(t *testing.T, path string) *os.File {
	t.Helper()
	file, err := openRestoreArchive(path)
	if err != nil {
		t.Fatal("openRestoreArchive failed:", err)
	}
	t.Cleanup(func() { _ = file.Close() })
	return file
}
