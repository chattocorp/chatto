package core

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"os"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/chattocorp/chatto/cli/internal/lease"
	"github.com/chattocorp/chatto/cli/internal/natsresources"
	evtv1 "github.com/chattocorp/chatto/cli/internal/pb/chatto/core/evt/v1"
	"github.com/chattocorp/chatto/pkg/jetstreamutil"
	"github.com/nats-io/nats.go/jetstream"
)

const (
	assetUploadKeyPrefix        = "asset_upload."
	assetUploadTempObjectPrefix = "upload_chunk."
	legacyUploadChunkPrefix     = "asset-upload."
	// defaultAssetUploadSessionTTL is the time that an open session stays
	// valid without a new chunk. Each committed chunk starts it again.
	defaultAssetUploadSessionTTL     = 15 * time.Minute
	defaultPendingAttachmentAssetTTL = 24 * time.Hour
	// Each pass lists session keys and reads one record per session.
	assetUploadCleanupInterval = 5 * time.Minute
	// JetStream expires uncommitted bytes even if a writer stops mid-upload.
	// Renew a long upload while two full session lifetimes remain.
	assetUploadChunkTTL        = defaultAssetUploadSessionTTL + time.Hour
	assetUploadChunkRenewAfter = assetUploadChunkTTL - 2*defaultAssetUploadSessionTTL
)

// DefaultAssetUploadChunkSize is the maximum chunk size in bytes for new
// upload sessions. Larger chunks reduce acknowledgement waits on high-latency
// connections. Transports must allow this payload plus request metadata.
// Existing sessions retain the limit stored when they were created.
const DefaultAssetUploadChunkSize = 10 * 1024 * 1024

type AssetUploadStatus string

const (
	AssetUploadStatusOpen      AssetUploadStatus = "open"
	AssetUploadStatusCompleted AssetUploadStatus = "completed"
	AssetUploadStatusCancelled AssetUploadStatus = "cancelled"
)

type AssetUploadCreateInput struct {
	// ActorID is the authenticated user for a public upload or the mapped asset
	// owner for an operator upload. The operator fact uses SystemActorID.
	ActorID string
	// Operator is set only by the private Operator API handler.
	Operator bool
	// Historical permits archived channels only on the private operator path.
	Historical  bool
	RoomID      string
	Filename    string
	ContentType string
	Size        int64
	SHA256      string
	// AllowDirect permits the direct route to S3 (ADR-138).
	AllowDirect bool
}

type AssetUploadChunkInput struct {
	ActorID string
	// Operator selects a private upload session and requires SystemActorID.
	Operator    bool
	UploadID    string
	Offset      int64
	Content     []byte
	ChunkSHA256 string
}

type AssetUploadCompleteInput struct {
	ActorID string
	// Operator selects a private upload session and requires SystemActorID.
	Operator bool
	UploadID string
}

type AssetUploadCancelInput struct {
	ActorID string
	// Operator selects a private upload session and requires SystemActorID.
	Operator bool
	UploadID string
}

type AssetUploadSession struct {
	UploadID string `json:"upload_id"`
	// ActorID owns the asset, including when the upload was started by an operator.
	ActorID string `json:"actor_id"`
	// Operator prevents public upload calls from using this session.
	Operator bool `json:"operator,omitempty"`
	// Historical is fixed at creation and never grants access to a public caller.
	Historical      bool              `json:"historical,omitempty"`
	RoomID          string            `json:"room_id"`
	Filename        string            `json:"filename"`
	ContentType     string            `json:"content_type"`
	Size            int64             `json:"size"`
	SHA256          string            `json:"sha256"`
	Status          AssetUploadStatus `json:"status"`
	CommittedOffset int64             `json:"committed_offset"`
	MaxChunkSize    int32             `json:"max_chunk_size"`
	ExpiresAt       time.Time         `json:"expires_at"`
	AssetID         string            `json:"asset_id,omitempty"`
	ChunkKeys       []string          `json:"chunk_keys,omitempty"`
	// RenewChunksAt is the deadline to copy the chunks on the next append.
	// A zero time also covers sessions written by earlier servers.
	RenewChunksAt time.Time `json:"renew_chunks_at,omitzero"`
	// Direct is set only for the direct route to S3. The route never changes.
	Direct *AssetUploadDirect `json:"direct,omitempty"`
}

// AssetUploadModel owns attachment upload sessions on the chunked and the direct
// route, temporary object assembly, and the expiry of pending assets. RunCleanup
// uses a lease to limit duplicate work. Deletion must remain safe if ownership
// changes while a pass is in progress.
type AssetUploadModel struct {
	cleanupLease *lease.Lease
	core         *ChattoCore
}

func (c *ChattoCore) AssetUploads() *AssetUploadModel {
	return c.assetUploadModel
}

func (m *AssetUploadModel) CreateUpload(ctx context.Context, input AssetUploadCreateInput) (*AssetUploadSession, error) {
	filename := strings.TrimSpace(input.Filename)
	if filename == "" {
		return nil, invalidArgument("filename is required")
	}
	contentType, _ := CanonicalContentType(input.ContentType)
	if input.Size < 0 {
		return nil, invalidArgument("size must be non-negative")
	}
	if !validSHA256Hex(input.SHA256) {
		return nil, invalidArgument("sha256 must be lowercase hexadecimal SHA-256")
	}
	if err := m.checkUploadSize(input.Size); err != nil {
		return nil, err
	}
	if err := m.authorizeUploadForSession(ctx, input.ActorID, input.RoomID, input.Operator, input.Historical); err != nil {
		return nil, err
	}

	now := time.Now()
	session := &AssetUploadSession{
		UploadID:     NewAssetID(),
		ActorID:      input.ActorID,
		Operator:     input.Operator,
		Historical:   input.Historical,
		RoomID:       input.RoomID,
		Filename:     filename,
		ContentType:  contentType,
		Size:         input.Size,
		SHA256:       strings.ToLower(input.SHA256),
		Status:       AssetUploadStatusOpen,
		MaxChunkSize: DefaultAssetUploadChunkSize,
		ExpiresAt:    now.Add(defaultAssetUploadSessionTTL),
	}
	if input.AllowDirect && m.canUploadDirectly(session) {
		if err := m.startDirectUpload(ctx, session, now); err != nil {
			return nil, err
		}
	}
	value, err := json.Marshal(session)
	if err != nil {
		return nil, err
	}
	if _, err := m.core.storage.runtimeStateKV.Create(ctx, assetUploadKey(session.UploadID), value, jetstream.KeyTTL(time.Until(session.ExpiresAt))); err != nil {
		return nil, fmt.Errorf("create upload session: %w", err)
	}
	return session, nil
}

func (m *AssetUploadModel) GetUpload(ctx context.Context, actorID, uploadID string) (*AssetUploadSession, error) {
	session, _, err := m.loadUpload(ctx, uploadID)
	if err != nil {
		return nil, err
	}
	if session.ActorID != actorID || session.Operator {
		return nil, ErrPermissionDenied
	}
	return session, nil
}

func (m *AssetUploadModel) UploadChunk(ctx context.Context, input AssetUploadChunkInput) (*AssetUploadSession, error) {
	if len(input.Content) == 0 {
		return nil, invalidArgument("chunk content is required")
	}
	if !validSHA256Hex(input.ChunkSHA256) {
		return nil, invalidArgument("chunk_sha256 must be lowercase hexadecimal SHA-256")
	}
	sum := sha256.Sum256(input.Content)
	if hex.EncodeToString(sum[:]) != input.ChunkSHA256 {
		return nil, invalidArgument("chunk_sha256 does not match content")
	}
	session, revision, err := m.loadUpload(ctx, input.UploadID)
	if err != nil {
		return nil, err
	}
	if !uploadSessionMatches(session, input.ActorID, input.Operator) {
		return nil, ErrPermissionDenied
	}
	if session.Direct != nil {
		return nil, ErrUploadRouteMismatch
	}
	if session.Status != AssetUploadStatusOpen {
		return nil, invalidArgument("upload is not open")
	}
	if input.Offset != session.CommittedOffset {
		return nil, invalidArgument("chunk offset does not match committed offset")
	}
	if int32(len(input.Content)) > session.MaxChunkSize {
		return nil, invalidArgument("chunk exceeds maximum chunk size")
	}
	if input.Offset+int64(len(input.Content)) > session.Size {
		return nil, invalidArgument("chunk exceeds declared upload size")
	}
	if err := m.commitUploadChunk(ctx, session, revision, input.Content); err != nil {
		return nil, err
	}
	return session, nil
}

// commitUploadChunk owns a private session copy. Discard it on failure.
func (m *AssetUploadModel) commitUploadChunk(ctx context.Context, session *AssetUploadSession, revision uint64, content []byte) error {
	// Session expiry slides on every commit. The store TTL applies to each
	// object separately. Copy old chunks under fresh keys before extending
	// the session, so a failed compare-and-swap leaves the winner intact.
	var replaced []string
	now := time.Now()
	if !session.RenewChunksAt.After(now) {
		replaced = session.ChunkKeys
		session.ChunkKeys = make([]string, 0, len(replaced)+1)
		for _, key := range replaced {
			data, err := m.chunkStore(key).GetBytes(ctx, key)
			if err != nil {
				return fmt.Errorf("read upload chunk for renewal: %w", err)
			}
			if err := m.storeUploadChunk(ctx, session, chunkOffset(key), data); err != nil {
				return err
			}
		}
		session.RenewChunksAt = now.Add(assetUploadChunkRenewAfter)
	}
	if err := m.storeUploadChunk(ctx, session, session.CommittedOffset, content); err != nil {
		return err
	}
	session.CommittedOffset += int64(len(content))
	session.ExpiresAt = time.Now().Add(defaultAssetUploadSessionTTL)
	if err := m.updateUpload(ctx, session, revision); err != nil {
		// The acknowledgement can be lost after a successful commit. Let
		// the store TTL collect any writes the session did not accept.
		return err
	}
	m.deleteUploadChunks(ctx, replaced)
	return nil
}

func (m *AssetUploadModel) storeUploadChunk(ctx context.Context, session *AssetUploadSession, offset int64, data []byte) error {
	key := assetUploadTempObjectKey(session.UploadID, offset)
	if _, err := putAttachmentObject(ctx, m.core.storage.uploadChunks.Put, jetstream.ObjectMeta{
		Name:    key,
		Headers: map[string][]string{"Upload-Id": {session.UploadID}},
	}, bytes.NewReader(data)); err != nil {
		return fmt.Errorf("store upload chunk: %w", err)
	}
	session.ChunkKeys = append(session.ChunkKeys, key)
	return nil
}

func (m *AssetUploadModel) CompleteUpload(ctx context.Context, input AssetUploadCompleteInput) (*AssetUploadSession, *evtv1.Attachment, error) {
	session, revision, err := m.loadUpload(ctx, input.UploadID)
	if err != nil {
		return nil, nil, err
	}
	if !uploadSessionMatches(session, input.ActorID, input.Operator) {
		return nil, nil, ErrPermissionDenied
	}
	if session.Status == AssetUploadStatusCompleted {
		return m.completedUpload(session)
	}
	if session.Status != AssetUploadStatusOpen {
		return nil, nil, invalidArgument("upload is not open")
	}
	if session.Direct != nil {
		return m.completeDirectUpload(ctx, session, revision)
	}
	if session.CommittedOffset != session.Size {
		return nil, nil, invalidArgument("upload is incomplete")
	}
	if err := m.authorizeUploadForSession(ctx, session.ActorID, session.RoomID, session.Operator, session.Historical); err != nil {
		return nil, nil, err
	}
	tmp, err := m.materializeUpload(ctx, session)
	if err != nil {
		return nil, nil, err
	}
	defer os.Remove(tmp.Name())
	defer tmp.Close()
	attachment, animatedImage, err := m.storeCompletedUpload(ctx, session, tmp)
	if err != nil {
		return nil, nil, err
	}
	pendingExpiresAt := time.Now().Add(defaultPendingAttachmentAssetTTL)
	needsVideoProcessing := m.core.VideoUploadsEnabled && AttachmentNeedsVideoProcessing(attachment, animatedImage)
	assetActorID := session.ActorID
	if session.Operator {
		assetActorID = SystemActorID
	}
	if err := m.core.assetModel.recordUploadedPendingAttachmentAsset(ctx, assetActorID, session.ActorID, session.RoomID, attachment, session.SHA256, pendingExpiresAt, needsVideoProcessing); err != nil {
		// Also delete the binary when the commit is uncertain. The client never
		// received this asset ID, and a committed pending asset expires.
		m.core.mediaModel.deleteUnrecordedAttachment(ctx, attachment)
		return nil, nil, err
	}
	session.Status = AssetUploadStatusCompleted
	session.AssetID = attachment.GetId()
	session.ExpiresAt = pendingExpiresAt
	if err := m.updateUpload(ctx, session, revision); err != nil {
		return nil, nil, err
	}
	m.deleteUploadChunks(ctx, session.ChunkKeys)
	return session, attachment, nil
}

// completedUpload returns the asset of a session that is already complete.
func (m *AssetUploadModel) completedUpload(session *AssetUploadSession) (*AssetUploadSession, *evtv1.Attachment, error) {
	declared, ok := m.core.assetModel.AssetCreation(session.AssetID)
	if !ok {
		return nil, nil, ErrNotFound
	}
	attachment := attachmentFromAsset(declared.GetAsset())
	if attachment != nil {
		attachment.RoomId = session.RoomID
	}
	return session, attachment, nil
}

func (m *AssetUploadModel) CancelUpload(ctx context.Context, input AssetUploadCancelInput) (*AssetUploadSession, error) {
	session, revision, err := m.loadUpload(ctx, input.UploadID)
	if err != nil {
		return nil, err
	}
	if !uploadSessionMatches(session, input.ActorID, input.Operator) {
		return nil, ErrPermissionDenied
	}
	if session.Status == AssetUploadStatusCompleted {
		return nil, invalidArgument("completed uploads cannot be cancelled")
	}
	session.Status = AssetUploadStatusCancelled
	if err := m.updateUpload(ctx, session, revision); err != nil {
		return nil, err
	}
	m.deleteUploadChunks(ctx, session.ChunkKeys)
	m.abortDirectUpload(ctx, session)
	_ = m.core.storage.runtimeStateKV.Delete(ctx, assetUploadKey(session.UploadID))
	return session, nil
}

// RunCleanup starts the periodic sweep on one replica after replay.
func (m *AssetUploadModel) RunCleanup(ctx context.Context) error {
	if err := m.core.WaitForBoot(ctx); err != nil {
		return err
	}
	return m.cleanupLease.Run(ctx, m.runCleanupLoop)
}

func (m *AssetUploadModel) runCleanupLoop(ctx context.Context) error {
	var legacy legacyUploadCleanup
	ticker := time.NewTicker(assetUploadCleanupInterval)
	defer ticker.Stop()
	for {
		if err := m.CleanupExpired(ctx); err != nil && ctx.Err() == nil {
			m.core.logger.Warn("Asset upload cleanup failed", "error", err)
		}
		if err := legacy.pass(ctx, m, time.Now()); err != nil && ctx.Err() == nil {
			m.core.logger.Warn("Legacy upload chunk cleanup failed", "error", err)
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-ticker.C:
		}
	}
}

// CleanupExpired checks sessions and pending assets. Temporary chunks
// expire independently in JetStream, including writes without a session.
func (m *AssetUploadModel) CleanupExpired(ctx context.Context) error {
	now := time.Now()
	if err := m.cleanupExpiredUploadSessions(ctx, now); err != nil {
		return err
	}
	return m.cleanupExpiredPendingAssets(ctx, now)
}

func (m *AssetUploadModel) cleanupExpiredUploadSessions(ctx context.Context, now time.Time) error {
	lister, err := m.core.storage.runtimeStateKV.ListKeysFiltered(ctx, assetUploadKeyPrefix+"*")
	if err != nil {
		if errors.Is(err, jetstream.ErrNoKeysFound) {
			return nil
		}
		return fmt.Errorf("list asset upload sessions: %w", err)
	}
	var keys []string
	for key := range lister.Keys() {
		keys = append(keys, key)
	}
	for _, key := range keys {
		entry, err := m.core.storage.runtimeStateKV.Get(ctx, key)
		if err != nil {
			if errors.Is(err, jetstream.ErrKeyNotFound) {
				continue
			}
			return fmt.Errorf("load asset upload session for cleanup: %w", err)
		}
		if err := m.cleanupUploadSession(ctx, entry, now); err != nil {
			return fmt.Errorf("remove expired asset upload session: %w", err)
		}
	}
	return nil
}

func (m *AssetUploadModel) cleanupUploadSession(ctx context.Context, entry jetstream.KeyValueEntry, now time.Time) error {
	var session AssetUploadSession
	if err := json.Unmarshal(entry.Value(), &session); err != nil {
		m.core.logger.Warn("Discarding malformed asset upload session")
		// Never use keys from a partially decoded record.
		session = AssetUploadSession{}
	} else if session.ExpiresAt.After(now) && (session.Status == AssetUploadStatusOpen || session.Status == AssetUploadStatusCompleted) {
		return nil
	}
	// A chunk append can renew the session between the read and deletion.
	// Only the replica that removed this revision can delete its chunks.
	removed, err := discardUploadSession(ctx, m.core.storage.runtimeStateKV, entry)
	if removed {
		m.deleteUploadChunks(ctx, session.ChunkKeys)
	}
	return err
}

func discardUploadSession(ctx context.Context, kv *jetstreamutil.KeyValue, entry jetstream.KeyValueEntry) (bool, error) {
	_, err := kv.DeleteAt(ctx, entry.Key(), entry.Revision())
	if jetstreamutil.IsSequenceConflict(err) {
		return false, nil
	}
	return err == nil, err
}

func (m *AssetUploadModel) cleanupExpiredPendingAssets(ctx context.Context, now time.Time) error {
	for _, declared := range m.core.assetModel.PendingExpiredAssets(now) {
		asset := declared.GetAsset()
		if asset == nil || asset.GetId() == "" {
			continue
		}
		roomID := declared.GetRoomId()
		if roomID == "" {
			if projectedRoomID, ok := m.core.assetModel.AssetRoomID(asset.GetId()); ok {
				roomID = projectedRoomID
			}
		}
		if roomID == "" {
			continue
		}
		attachment := attachmentFromAsset(asset)
		if attachment == nil {
			continue
		}
		attachment.RoomId = roomID
		deleted, err := m.core.assetModel.RecordExpiredPendingAssetDeleted(ctx, roomID, asset.GetId(), now)
		if err != nil {
			return fmt.Errorf("record expired pending asset deletion: %w", err)
		}
		if !deleted {
			continue
		}
		if err := m.core.mediaModel.DeleteAttachmentFromStorage(ctx, attachment); err != nil {
			m.core.logger.Warn("Failed to delete expired pending attachment binary", "attachment_id", asset.GetId(), "error", err)
		}
	}
	return nil
}

// FallbackContentType is the media type for attachment bytes with a missing or
// unparseable declared content type.
const FallbackContentType = "application/octet-stream"

// CanonicalContentType parses a declared content type and returns it with a
// lowercase media type and canonically formatted parameters. It returns
// FallbackContentType and false for a missing or unparseable value.
//
// Uploads store only canonical values, and attachment responses send only
// canonical values. Browsers must never receive a malformed type that Go and
// the browser could interpret differently, such as "text/html,".
func CanonicalContentType(declared string) (string, bool) {
	mediaType, params, err := mime.ParseMediaType(declared)
	if err != nil {
		return FallbackContentType, false
	}
	canonical := mime.FormatMediaType(mediaType, params)
	if canonical == "" {
		return FallbackContentType, false
	}
	return canonical, true
}

func (m *AssetUploadModel) checkUploadSize(size int64) error {
	maxSize := m.core.AssetsConfig().MaxUploadSize
	if size > maxSize {
		return fmt.Errorf("attachment exceeds maximum size of %d bytes: %w", maxSize, ErrInvalidArgument)
	}
	return nil
}

func (m *AssetUploadModel) authorizeUpload(ctx context.Context, actorID, roomID string) error {
	room, kind, err := m.core.requireRoomMember(ctx, actorID, roomID)
	if err != nil {
		return err
	}
	if room.Archived {
		return ErrRoomArchived
	}
	canAttach, err := m.core.CanAttachFiles(ctx, actorID, kind, room.Id)
	if err != nil {
		return err
	}
	if !canAttach {
		return ErrPermissionDenied
	}
	return nil
}

// authorizeUploadForSession keeps operator uploads separate from user uploads.
// The private operator listener is the authority for the bypass path.
func (m *AssetUploadModel) authorizeUploadForSession(ctx context.Context, actorID, roomID string, operator, historical bool) error {
	if !operator {
		if historical {
			return ErrPermissionDenied
		}
		return m.authorizeUpload(ctx, actorID, roomID)
	}
	if _, err := m.core.GetUser(ctx, actorID); err != nil {
		return err
	}
	room, err := m.core.GetRoom(ctx, KindChannel, roomID)
	if err != nil {
		return err
	}
	if room.Archived && !historical {
		return ErrRoomArchived
	}
	return nil
}

func uploadSessionMatches(session *AssetUploadSession, actorID string, operator bool) bool {
	if session.Operator != operator {
		return false
	}
	if operator {
		return actorID == SystemActorID
	}
	return session.ActorID == actorID
}

func (m *AssetUploadModel) loadUpload(ctx context.Context, uploadID string) (*AssetUploadSession, uint64, error) {
	uploadID = strings.TrimSpace(uploadID)
	if uploadID == "" {
		return nil, 0, invalidArgument("upload_id is required")
	}
	entry, err := m.core.storage.runtimeStateKV.Get(ctx, assetUploadKey(uploadID))
	if err != nil {
		if errors.Is(err, jetstream.ErrKeyNotFound) {
			return nil, 0, ErrNotFound
		}
		return nil, 0, fmt.Errorf("load upload session: %w", err)
	}
	var session AssetUploadSession
	if err := json.Unmarshal(entry.Value(), &session); err != nil {
		return nil, 0, fmt.Errorf("decode upload session: %w", err)
	}
	if session.ExpiresAt.Before(time.Now()) && session.Status == AssetUploadStatusOpen {
		session.Status = AssetUploadStatusCancelled
		return &session, entry.Revision(), ErrNotFound
	}
	return &session, entry.Revision(), nil
}

func (m *AssetUploadModel) updateUpload(ctx context.Context, session *AssetUploadSession, revision uint64) error {
	value, err := json.Marshal(session)
	if err != nil {
		return err
	}
	ttl := time.Until(session.ExpiresAt)
	if ttl <= 0 {
		ttl = time.Second
	}
	if _, err := m.core.storage.runtimeStateKV.UpdateWithTTL(ctx, assetUploadKey(session.UploadID), value, revision, ttl); err != nil {
		return fmt.Errorf("update upload session: %w", err)
	}
	return nil
}

func (m *AssetUploadModel) materializeUpload(ctx context.Context, session *AssetUploadSession) (*os.File, error) {
	tmp, err := os.CreateTemp("", "chatto-asset-upload-*")
	if err != nil {
		return nil, fmt.Errorf("create upload temp file: %w", err)
	}
	cleanup := true
	defer func() {
		if cleanup {
			tmp.Close()
			os.Remove(tmp.Name())
		}
	}()
	chunkKeys := append([]string(nil), session.ChunkKeys...)
	sort.Slice(chunkKeys, func(i, j int) bool {
		return chunkOffset(chunkKeys[i]) < chunkOffset(chunkKeys[j])
	})
	hasher := sha256.New()
	w := io.MultiWriter(tmp, hasher)
	for _, key := range chunkKeys {
		obj, err := m.chunkStore(key).Get(ctx, key)
		if err != nil {
			return nil, fmt.Errorf("read upload chunk: %w", err)
		}
		if _, err := io.Copy(w, obj); err != nil {
			obj.Close()
			return nil, fmt.Errorf("copy upload chunk: %w", err)
		}
		if err := obj.Close(); err != nil {
			return nil, fmt.Errorf("close upload chunk: %w", err)
		}
	}
	if got := hex.EncodeToString(hasher.Sum(nil)); got != session.SHA256 {
		return nil, invalidArgument("sha256 does not match uploaded content")
	}
	if pos, err := tmp.Seek(0, io.SeekStart); err != nil || pos != 0 {
		return nil, fmt.Errorf("rewind upload temp file: %w", err)
	}
	cleanup = false
	return tmp, nil
}

func (m *AssetUploadModel) storeCompletedUpload(ctx context.Context, session *AssetUploadSession, reader io.ReadSeeker) (*evtv1.Attachment, bool, error) {
	gifVideo := m.core.VideoUploadsEnabled && session.ContentType == "image/gif"
	attachment, image, err := m.core.mediaModel.storeSeekableAttachmentBinary(ctx, session.RoomID, session.Filename, session.ContentType, reader, session.Size, gifVideo)
	if err != nil {
		return nil, false, err
	}
	// Follow the inspected format even when the client mislabeled the image.
	animatedImage := image.Frames > 1 && (image.Format == "gif" || image.Format == "png")
	return attachment, animatedImage, nil
}

// A rolling upgrade can leave keys from both stores in one session.
// Only legacy temporary keys may address the permanent store.
func uploadChunkBucket(key string) string {
	if strings.HasPrefix(key, legacyUploadChunkPrefix) {
		return natsresources.ServerAssets
	}
	return natsresources.UploadChunks
}

func (m *AssetUploadModel) chunkStore(key string) jetstream.ObjectStore {
	if uploadChunkBucket(key) == natsresources.ServerAssets {
		return m.core.storage.serverAssets
	}
	return m.core.storage.uploadChunks
}

// InvalidateIncompleteRestoredUploads runs offline after restoring RUNTIME_STATE
// and all object stores. Older archives and existing stores can still contain
// usable chunks. Check only the keys referenced by open, chunked uploads.
func InvalidateIncompleteRestoredUploads(ctx context.Context, js jetstream.JetStream) error {
	bucket, err := js.KeyValue(ctx, natsresources.RuntimeState)
	if err != nil {
		return err
	}
	kv, err := jetstreamutil.NewKeyValue(js, bucket)
	if err != nil {
		return err
	}

	// Cache absent buckets too. A fresh restore usually has no chunk store.
	stores := make(map[string]jetstream.ObjectStore)
	hasChunk := func(key string) (bool, error) {
		name := uploadChunkBucket(key)
		if _, ok := stores[name]; !ok {
			store, err := js.ObjectStore(ctx, name)
			if err != nil && !errors.Is(err, jetstream.ErrBucketNotFound) {
				return false, err
			}
			stores[name] = store
		}
		if stores[name] == nil {
			return false, nil
		}
		_, err := stores[name].GetInfo(ctx, key)
		if errors.Is(err, jetstream.ErrObjectNotFound) {
			return false, nil
		}
		return err == nil, err
	}

	return visitRuntimeStateSnapshot(ctx, kv, []string{assetUploadKeyPrefix + "*"}, func(entry jetstream.KeyValueEntry) error {
		var session AssetUploadSession
		if err := json.Unmarshal(entry.Value(), &session); err != nil {
			// A malformed transfer cannot resume. Discard only its session,
			// as during routine expiry, and continue checking the archive.
			_, err := discardUploadSession(ctx, kv, entry)
			return err
		}
		if session.Status != AssetUploadStatusOpen || session.Direct != nil {
			return nil
		}
		incomplete := session.CommittedOffset > 0 && len(session.ChunkKeys) == 0
		for _, key := range session.ChunkKeys {
			found, err := hasChunk(key)
			if err != nil {
				return fmt.Errorf("check restored upload chunk: %w", err)
			}
			if !found {
				incomplete = true
				break
			}
		}
		if !incomplete {
			return nil
		}
		// The session can expire while restore is checking its chunks.
		// Never remove a newer revision.
		_, err := discardUploadSession(ctx, kv, entry)
		return err
	})
}

func (m *AssetUploadModel) deleteUploadChunks(ctx context.Context, keys []string) {
	for _, key := range keys {
		if err := m.chunkStore(key).Delete(ctx, key); err != nil && !errors.Is(err, jetstream.ErrObjectNotFound) {
			m.core.logger.Warn("Failed to delete asset upload chunk", "error", err)
		}
	}
}

func assetUploadKey(uploadID string) string {
	return assetUploadKeyPrefix + uploadID
}

func assetUploadTempObjectKey(uploadID string, offset int64) string {
	return fmt.Sprintf("%s%s.%020d.%s", assetUploadTempObjectPrefix, uploadID, offset, NewAssetID())
}

func chunkOffset(key string) int64 {
	parts := strings.Split(strings.TrimPrefix(key, assetUploadTempObjectPrefix), ".")
	for _, part := range slices.Backward(parts) {
		if len(part) != 20 {
			continue
		}
		offset, err := strconv.ParseInt(part, 10, 64)
		if err == nil {
			return offset
		}
	}
	return 0
}

func validSHA256Hex(value string) bool {
	if len(value) != sha256.Size*2 {
		return false
	}
	_, err := hex.DecodeString(value)
	return err == nil && strings.ToLower(value) == value
}
