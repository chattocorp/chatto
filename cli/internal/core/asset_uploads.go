package core

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/chattocorp/chatto/cli/internal/evtstream"
	"io"
	"mime"
	"os"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	evtv1 "github.com/chattocorp/chatto/cli/internal/pb/chatto/core/evt/v1"
	"github.com/nats-io/nats.go/jetstream"
)

const (
	assetUploadKeyPrefix        = "asset_upload."
	assetUploadTempObjectPrefix = "asset-upload."
	// defaultAssetUploadSessionTTL is the time that an open session stays
	// valid without a new chunk. Each committed chunk starts it again.
	defaultAssetUploadSessionTTL     = 15 * time.Minute
	defaultPendingAttachmentAssetTTL = 24 * time.Hour
	assetUploadCleanupInterval       = 5 * time.Minute
	assetUploadOrphanChunkMaxAge     = defaultAssetUploadSessionTTL + time.Hour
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
	// InitiatorID identifies the authenticated account for a mapped upload.
	InitiatorID string
	// Operator isolates both kinds of mapped sessions from ordinary uploads.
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
	// InitiatorID is empty on socket and ordinary sessions.
	InitiatorID string `json:"initiator_id,omitempty"`
	// Operator isolates mapped sessions even on older replicas.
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
	// Direct is set only for the direct route to S3. The route never changes.
	Direct *AssetUploadDirect `json:"direct,omitempty"`
}

// AssetUploadModel owns attachment upload sessions on the chunked and the direct
// route, temporary object assembly, and the expiry of pending assets. RunCleanup
// is a process-local periodic pass; a later pass finds the state that an earlier
// pass missed.
type AssetUploadModel struct {
	core *ChattoCore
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
	if input.InitiatorID != "" {
		if !input.Operator || input.AllowDirect {
			return nil, invalidArgument("import uploads require chunks")
		}
		if err := m.core.AuthorizeImport(ctx, input.InitiatorID, input.RoomID); err != nil {
			return nil, err
		}
	}
	if err := m.authorizeUploadForSession(ctx, input.ActorID, input.RoomID, input.Operator, input.Historical); err != nil {
		return nil, err
	}

	now := time.Now()
	session := &AssetUploadSession{
		UploadID:     NewAssetID(),
		ActorID:      input.ActorID,
		Operator:     input.Operator,
		InitiatorID:  input.InitiatorID,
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
	if err := m.checkUploadCaller(ctx, session, actorID, false); err != nil {
		return nil, err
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
	if err := m.checkUploadCaller(ctx, session, input.ActorID, input.Operator); err != nil {
		return nil, err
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
	chunkKey := assetUploadTempObjectKey(session.UploadID, input.Offset)
	if _, err := putAttachmentObject(ctx, m.core.storage.serverAssets.Put, jetstream.ObjectMeta{
		Name: chunkKey,
		Headers: map[string][]string{
			"Upload-Id": {session.UploadID},
		},
	}, bytes.NewReader(input.Content)); err != nil {
		return nil, fmt.Errorf("store upload chunk: %w", err)
	}
	session.ChunkKeys = append(session.ChunkKeys, chunkKey)
	session.CommittedOffset += int64(len(input.Content))
	session.ExpiresAt = time.Now().Add(defaultAssetUploadSessionTTL)
	if err := m.updateUpload(ctx, session, revision); err != nil {
		_ = m.core.storage.serverAssets.Delete(ctx, chunkKey)
		return nil, err
	}
	return session, nil
}

func (m *AssetUploadModel) CompleteUpload(ctx context.Context, input AssetUploadCompleteInput) (*AssetUploadSession, *evtv1.Attachment, error) {
	session, revision, err := m.loadUpload(ctx, input.UploadID)
	if err != nil {
		return nil, nil, err
	}
	if err := m.checkUploadCaller(ctx, session, input.ActorID, input.Operator); err != nil {
		return nil, nil, err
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
	if session.InitiatorID != "" {
		ctx = evtstream.WithImporter(ctx, session.InitiatorID)
	}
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
	m.deleteUploadChunks(ctx, session)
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
	if err := m.checkUploadCaller(ctx, session, input.ActorID, input.Operator); err != nil {
		return nil, err
	}
	if session.Status == AssetUploadStatusCompleted {
		return nil, invalidArgument("completed uploads cannot be cancelled")
	}
	session.Status = AssetUploadStatusCancelled
	if err := m.updateUpload(ctx, session, revision); err != nil {
		return nil, err
	}
	m.deleteUploadChunks(ctx, session)
	m.abortDirectUpload(ctx, session)
	_ = m.core.storage.runtimeStateKV.Delete(ctx, assetUploadKey(session.UploadID))
	return session, nil
}

func (m *AssetUploadModel) RunCleanup(ctx context.Context) error {
	ticker := time.NewTicker(assetUploadCleanupInterval)
	defer ticker.Stop()
	for {
		if err := m.CleanupExpired(ctx); err != nil {
			m.core.logger.Warn("Asset upload cleanup failed", "error", err)
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-ticker.C:
		}
	}
}

func (m *AssetUploadModel) CleanupExpired(ctx context.Context) error {
	now := time.Now()
	if err := m.cleanupExpiredUploadSessions(ctx, now); err != nil {
		return err
	}
	if err := m.cleanupOrphanUploadChunks(ctx, now); err != nil {
		return err
	}
	if err := m.cleanupExpiredPendingAssets(ctx, now); err != nil {
		return err
	}
	return nil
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
		var session AssetUploadSession
		if err := json.Unmarshal(entry.Value(), &session); err != nil {
			m.core.logger.Warn("Deleting malformed asset upload session", "upload_key", key, "error", err)
			_ = m.core.storage.runtimeStateKV.Delete(ctx, key)
			continue
		}
		expired := !session.ExpiresAt.After(now)
		if session.Status == AssetUploadStatusOpen && !expired {
			continue
		}
		if session.Status == AssetUploadStatusCompleted && !expired {
			continue
		}
		m.deleteUploadChunks(ctx, &session)
		_ = m.core.storage.runtimeStateKV.Delete(ctx, key)
	}
	return nil
}

// cleanupOrphanUploadChunks deletes old temporary chunks that no open session
// owns. Age alone is not sufficient, because each chunk extends its session and
// a slow upload can stay open for longer than assetUploadOrphanChunkMaxAge.
func (m *AssetUploadModel) cleanupOrphanUploadChunks(ctx context.Context, now time.Time) error {
	objects, err := m.core.storage.serverAssets.List(ctx)
	if err != nil {
		if errors.Is(err, jetstream.ErrNoObjectsFound) {
			return nil
		}
		return fmt.Errorf("list asset upload chunks: %w", err)
	}
	cutoff := now.Add(-assetUploadOrphanChunkMaxAge)
	openUploads := make(map[string]bool)
	for _, info := range objects {
		if info == nil || !strings.HasPrefix(info.Name, assetUploadTempObjectPrefix) || info.ModTime.After(cutoff) {
			continue
		}
		uploadID, _, _ := strings.Cut(strings.TrimPrefix(info.Name, assetUploadTempObjectPrefix), ".")
		open, checked := openUploads[uploadID]
		if !checked {
			session, _, err := m.loadUpload(ctx, uploadID)
			if err != nil && !errors.Is(err, ErrNotFound) {
				return fmt.Errorf("check owner of asset upload chunk: %w", err)
			}
			open = err == nil && session.Status == AssetUploadStatusOpen
			openUploads[uploadID] = open
		}
		if open {
			continue
		}
		if err := m.core.storage.serverAssets.Delete(ctx, info.Name); err != nil && !errors.Is(err, jetstream.ErrObjectNotFound) {
			m.core.logger.Warn("Failed to delete orphan asset upload chunk", "chunk_key", info.Name, "error", err)
		}
	}
	return nil
}

func (m *AssetUploadModel) cleanupExpiredPendingAssets(ctx context.Context, now time.Time) error {
	attached := make(map[string]struct{})
	for _, owner := range m.core.assetModel.MessageAssetOwners() {
		if owner.AssetID != "" && !m.core.assetModel.MessageTombstoned(owner.MessageEventID) {
			attached[owner.AssetID] = struct{}{}
		}
	}
	for _, declared := range m.core.assetModel.PendingExpiredAssets(now) {
		asset := declared.GetAsset()
		if asset == nil || asset.GetId() == "" {
			continue
		}
		if _, ok := attached[asset.GetId()]; ok {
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

func (m *AssetUploadModel) checkUploadCaller(ctx context.Context, session *AssetUploadSession, actorID string, operator bool) error {
	if session.InitiatorID != "" {
		if operator || !session.Operator || actorID != session.InitiatorID {
			return ErrPermissionDenied
		}
		return m.core.AuthorizeImport(ctx, actorID, session.RoomID)
	}
	if !uploadSessionMatches(session, actorID, operator) {
		return ErrPermissionDenied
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
		obj, err := m.core.storage.serverAssets.Get(ctx, key)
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

func (m *AssetUploadModel) deleteUploadChunks(ctx context.Context, session *AssetUploadSession) {
	for _, key := range session.ChunkKeys {
		if err := m.core.storage.serverAssets.Delete(ctx, key); err != nil && !errors.Is(err, jetstream.ErrObjectNotFound) {
			m.core.logger.Warn("Failed to delete asset upload chunk", "upload_id", session.UploadID, "error", err)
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
