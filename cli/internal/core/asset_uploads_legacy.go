package core

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"time"

	"github.com/chattocorp/chatto/cli/internal/natsresources"
	"github.com/chattocorp/chatto/pkg/jetstreamutil"
	"github.com/nats-io/nats.go/jetstream"
)

const legacyUploadCleanupKey = "legacy_upload_chunks_cleaned"

// Match the key format of the original writer, independently of future ID
// formats. The writer also set Upload-Id to the upload ID in the key.
var legacyUploadChunkName = regexp.MustCompile("^" + regexp.QuoteMeta(legacyUploadChunkPrefix) +
	`(A[0-9A-Za-z]{14})\.[0-9]{20}\.A[0-9A-Za-z]{14}$`)

// A lease holder takes one metadata snapshot. Until every candidate is gone,
// subsequent passes revisit only the remaining names. On an interrupted pass
// the next holder can safely start over. The empty completion marker survives
// lease changes, restarts and backups.
type legacyUploadCleanup struct {
	done      bool
	notBefore time.Time
	pending   map[string]*legacyUploadChunks
}

type legacyUploadChunks struct {
	eligibleAt time.Time
	keys       []string
}

// prepare checks the durable marker once per lease. Fresh servers can mark
// the migration complete without reading any object metadata.
func (s *legacyUploadCleanup) prepare(ctx context.Context, c *ChattoCore) error {
	if _, err := c.storage.runtimeStateKV.Get(ctx, legacyUploadCleanupKey); err == nil {
		s.done = true
		return nil
	} else if !errors.Is(err, jetstream.ErrKeyNotFound) {
		return err
	}
	assets, err := currentStreamInfo(ctx, c.js, natsresources.ObjectStoreStream(natsresources.ServerAssets))
	if err != nil {
		return err
	}
	if assets.State.Msgs == 0 {
		return s.finish(ctx, c)
	}
	// Give older replicas time to drain during an upgrade. Anchor the
	// delay to provisioning so restarts do not reset it.
	chunks, err := currentStreamInfo(ctx, c.js, natsresources.ObjectStoreStream(natsresources.UploadChunks))
	if err != nil {
		return err
	}
	s.notBefore = chunks.Created.Add(assetUploadChunkTTL)
	return nil
}

func (s *legacyUploadCleanup) finish(ctx context.Context, c *ChattoCore) error {
	kv := c.storage.runtimeStateKV
	_, err := kv.Create(ctx, legacyUploadCleanupKey, nil)
	if jetstreamutil.IsSequenceConflict(err) {
		_, err = kv.Get(ctx, legacyUploadCleanupKey)
	}
	s.done = err == nil
	return err
}

func (s *legacyUploadCleanup) pass(ctx context.Context, m *AssetUploadModel, now time.Time) error {
	if s.done || now.Before(s.notBefore) {
		return nil
	}
	if s.notBefore.IsZero() {
		if err := s.prepare(ctx, m.core); err != nil || s.done || now.Before(s.notBefore) {
			return err
		}
	}
	store := m.core.storage.serverAssets
	if s.pending == nil {
		pending, err := legacyUploadInventory(ctx, store, s.notBefore)
		if err != nil {
			return err
		}
		s.pending = pending
	}

	for uploadID, chunks := range s.pending {
		if now.Before(chunks.eligibleAt) {
			continue
		}
		session, _, err := m.loadUpload(ctx, uploadID)
		if err != nil && !errors.Is(err, ErrNotFound) {
			return fmt.Errorf("check legacy upload session: %w", err)
		}
		if err == nil && session.Status == AssetUploadStatusOpen {
			continue
		}
		for len(chunks.keys) > 0 {
			if err := store.Delete(ctx, chunks.keys[0]); err != nil && !errors.Is(err, jetstream.ErrObjectNotFound) {
				return fmt.Errorf("delete legacy upload chunk: %w", err)
			}
			chunks.keys = chunks.keys[1:]
		}
		delete(s.pending, uploadID)
	}
	if len(s.pending) > 0 {
		return nil
	}
	return s.finish(ctx, m.core)
}

// Stream metadata so the size of the permanent library does not determine
// retained memory. Only the nil snapshot marker proves the scan finished.
func legacyUploadInventory(ctx context.Context, store jetstream.ObjectStore, notBefore time.Time) (map[string]*legacyUploadChunks, error) {
	watch, err := store.Watch(ctx)
	if err != nil {
		return nil, err
	}
	updates := watch.Updates()
	defer func() {
		_ = watch.Stop()
		// Release a callback blocked on the buffered channel at cancellation.
		for len(updates) > 0 {
			<-updates
		}
	}()
	// Limit idle time, not total time. Restarting a large inventory on
	// every tick could otherwise prevent it from ever finishing.
	idle := time.NewTimer(assetUploadCleanupInterval)
	defer idle.Stop()
	pending := make(map[string]*legacyUploadChunks)
	for {
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-idle.C:
			return nil, errors.New("legacy upload inventory stalled")
		case info, ok := <-updates:
			if !ok {
				return nil, errors.New("legacy upload inventory closed before completion")
			}
			if info == nil {
				return pending, nil
			}
			idle.Reset(assetUploadCleanupInterval)
			// ObjectStore.Delete writes a tombstone before it purges the
			// bytes. Retry tombstones from an interrupted migration, but
			// skip the history of uploads deleted before it could start.
			if info.Deleted && info.ModTime.Before(notBefore) {
				continue
			}
			match := legacyUploadChunkName.FindStringSubmatch(info.Name)
			if match == nil || info.Headers.Get("Upload-Id") != match[1] || info.Headers.Get("Room-Id") != "" {
				continue
			}
			uploadID := match[1]
			chunks := pending[uploadID]
			if chunks == nil {
				chunks = &legacyUploadChunks{}
				pending[uploadID] = chunks
			}
			chunks.keys = append(chunks.keys, info.Name)
			if deadline := info.ModTime.Add(assetUploadChunkTTL); !info.Deleted && deadline.After(chunks.eligibleAt) {
				chunks.eligibleAt = deadline
			}
		}
	}
}
