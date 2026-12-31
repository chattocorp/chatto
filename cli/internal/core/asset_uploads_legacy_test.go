package core

import (
	"bytes"
	"context"
	"testing"
	"time"

	"github.com/nats-io/nats.go/jetstream"
	"github.com/stretchr/testify/require"
)

func putLegacyUploadChunk(t *testing.T, c *ChattoCore, uploadID string) string {
	t.Helper()
	key := "asset-upload." + uploadID + ".00000000000000000000." + NewAssetID()
	_, err := c.storage.serverAssets.Put(t.Context(), jetstream.ObjectMeta{
		Name: key, Headers: map[string][]string{"Upload-Id": {uploadID}},
	}, bytes.NewReader([]byte("chunk")))
	require.NoError(t, err)
	return key
}

func TestAssetUploadLegacyCleanupIsSelectiveAndRunsOnce(t *testing.T) {
	c, nc := newTestCore(t)
	ctx := testContext(t)
	assets := c.storage.serverAssets
	kv := c.storage.runtimeStateKV
	uploads := c.AssetUploads()
	activeID := NewAssetID()
	activeKey := putLegacyUploadChunk(t, c, activeID)
	orphanID := NewAssetID()
	orphan := putLegacyUploadChunk(t, c, orphanID)
	otherAttempt := putLegacyUploadChunk(t, c, orphanID)
	session := &AssetUploadSession{
		UploadID: activeID, Status: AssetUploadStatusOpen, ChunkKeys: []string{activeKey},
		ExpiresAt: time.Now().Add(defaultAssetUploadSessionTTL),
	}
	require.NoError(t, uploads.updateUpload(ctx, session, 0))

	// Neither the prefix nor the header alone is sufficient proof.
	protected := []string{
		"public/" + NewAssetID(), NewAssetID(), "asset-upload.unrecognized",
		"asset-upload." + NewAssetID() + ".00000000000000000000." + NewAssetID(),
	}
	for _, key := range protected {
		_, err := assets.Put(ctx, jetstream.ObjectMeta{
			Name: key, Headers: map[string][]string{"Upload-Id": {activeID}},
		}, bytes.NewReader([]byte("keep")))
		require.NoError(t, err)
	}
	fresh := assetUploadTempObjectKey(NewAssetID(), 0)
	_, err := c.storage.uploadChunks.PutBytes(ctx, fresh, []byte("new"))
	require.NoError(t, err)

	var cleanup legacyUploadCleanup
	c.storage.serverAssets = noUploadInventory{assets, t}
	require.NoError(t, cleanup.pass(ctx, uploads, time.Now()))
	require.False(t, cleanup.done)
	c.storage.serverAssets = assets

	// These chunks were written after provisioning, so they are still
	// young when the rollout delay ends. Only this pass may take inventory.
	require.NoError(t, cleanup.pass(ctx, uploads, cleanup.notBefore))
	require.Len(t, cleanup.pending, 2)
	_, err = assets.GetInfo(ctx, orphan)
	require.NoError(t, err)
	c.storage.serverAssets = noUploadInventory{assets, t}

	// Advance the orphan cutoff. The session itself is still open.
	now := time.Now().Add(2 * assetUploadChunkTTL)
	require.NoError(t, cleanup.pass(ctx, uploads, now))
	for _, key := range []string{orphan, otherAttempt} {
		_, err = assets.GetInfo(ctx, key)
		require.ErrorIs(t, err, jetstream.ErrObjectNotFound)
	}
	for _, key := range append(protected, activeKey) {
		_, err := assets.GetInfo(ctx, key)
		require.NoError(t, err)
	}
	_, err = c.storage.uploadChunks.GetInfo(ctx, fresh)
	require.NoError(t, err)
	_, err = kv.Get(ctx, legacyUploadCleanupKey)
	require.ErrorIs(t, err, jetstream.ErrKeyNotFound)

	// A session may expire in KV without an explicit cancellation. Finish
	// with just the pending keys, even when the asset store is large.
	require.NoError(t, kv.Delete(ctx, assetUploadKey(activeID)))
	require.NoError(t, cleanup.pass(ctx, uploads, now))
	_, err = assets.GetInfo(ctx, activeKey)
	require.ErrorIs(t, err, jetstream.ErrObjectNotFound)
	_, err = kv.Get(ctx, legacyUploadCleanupKey)
	require.NoError(t, err)

	next, err := NewChattoCore(ctx, nc, testCoreConfig())
	require.NoError(t, err)
	next.storage.serverAssets = noUploadInventory{next.storage.serverAssets, t}
	var handoff legacyUploadCleanup
	require.NoError(t, handoff.pass(ctx, next.AssetUploads(), now))
	require.True(t, handoff.done)
}

type legacyUploadDeleteFailure struct{ jetstream.ObjectStore }

func (legacyUploadDeleteFailure) Delete(context.Context, string) error {
	return context.DeadlineExceeded
}

func TestAssetUploadLegacyCleanupRetriesAfterHandoff(t *testing.T) {
	c, nc := newTestCore(t)
	ctx := testContext(t)
	key := putLegacyUploadChunk(t, c, NewAssetID())
	c.storage.serverAssets = legacyUploadDeleteFailure{c.storage.serverAssets}
	var first legacyUploadCleanup
	now := time.Now().Add(2 * assetUploadChunkTTL)
	require.ErrorIs(t, first.pass(ctx, c.AssetUploads(), now), context.DeadlineExceeded)
	_, err := c.storage.runtimeStateKV.Get(ctx, legacyUploadCleanupKey)
	require.ErrorIs(t, err, jetstream.ErrKeyNotFound)

	next, err := NewChattoCore(ctx, nc, testCoreConfig())
	require.NoError(t, err)
	var second legacyUploadCleanup
	require.NoError(t, second.pass(ctx, next.AssetUploads(), now))
	require.True(t, second.done)
	_, err = next.storage.serverAssets.GetInfo(ctx, key)
	require.ErrorIs(t, err, jetstream.ErrObjectNotFound)
}

func TestAssetUploadLegacyCleanupRetriesInterruptedPurge(t *testing.T) {
	c, _ := newTestCore(t)
	ctx := testContext(t)
	assets := c.storage.serverAssets
	key := putLegacyUploadChunk(t, c, NewAssetID())
	require.NoError(t, assets.Delete(ctx, key))
	// A crash before the purge leaves the same metadata as a full delete.
	marker, err := assets.GetInfo(ctx, key, jetstream.GetObjectInfoShowDeleted())
	require.NoError(t, err)
	require.True(t, marker.Deleted)
	pending, err := legacyUploadInventory(ctx, assets, marker.ModTime.Add(time.Nanosecond))
	require.NoError(t, err)
	require.Empty(t, pending, "ignore deletions that predate the migration")

	c.storage.serverAssets = legacyUploadDeleteFailure{assets}
	first := legacyUploadCleanup{notBefore: marker.ModTime}
	require.ErrorIs(t, first.pass(ctx, c.AssetUploads(), marker.ModTime), context.DeadlineExceeded)
	require.False(t, first.done)

	c.storage.serverAssets = assets
	next := legacyUploadCleanup{notBefore: marker.ModTime}
	require.NoError(t, next.pass(ctx, c.AssetUploads(), marker.ModTime))
	require.True(t, next.done)
}

type interruptedLegacyInventory struct {
	jetstream.ObjectStore
	updates chan *jetstream.ObjectInfo
}

func (s interruptedLegacyInventory) Watch(context.Context, ...jetstream.WatchOpt) (jetstream.ObjectWatcher, error) {
	return s, nil
}

func (s interruptedLegacyInventory) Updates() <-chan *jetstream.ObjectInfo { return s.updates }
func (s interruptedLegacyInventory) Stop() error                           { return nil }

func TestAssetUploadLegacyCleanupRequiresCompleteSnapshot(t *testing.T) {
	c, _ := newTestCore(t)
	ctx := testContext(t)
	key := putLegacyUploadChunk(t, c, NewAssetID())
	assets := c.storage.serverAssets
	updates := make(chan *jetstream.ObjectInfo)
	close(updates)
	c.storage.serverAssets = interruptedLegacyInventory{assets, updates}
	var cleanup legacyUploadCleanup
	now := time.Now().Add(2 * assetUploadChunkTTL)
	require.Error(t, cleanup.pass(ctx, c.AssetUploads(), now))
	_, err := c.storage.runtimeStateKV.Get(ctx, legacyUploadCleanupKey)
	require.ErrorIs(t, err, jetstream.ErrKeyNotFound)
	c.storage.serverAssets = assets
	require.NoError(t, cleanup.pass(ctx, c.AssetUploads(), now))
	_, err = assets.GetInfo(ctx, key)
	require.ErrorIs(t, err, jetstream.ErrObjectNotFound)
}
