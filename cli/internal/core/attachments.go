package core

import (
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/chattocorp/chatto/cli/internal/assets"
	evtv1 "github.com/chattocorp/chatto/cli/internal/pb/chatto/core/evt/v1"
	"github.com/chattocorp/chatto/cli/pkg/signedurl"
	"github.com/nats-io/nats.go/jetstream"
	"google.golang.org/protobuf/proto"
)

const (
	// ServerAssetVisibilityHeader positively marks legacy flat NATS objects that
	// may be served by the unauthenticated public server-asset route. New public
	// objects use PublicServerAssetObjectPrefix instead.
	ServerAssetVisibilityHeader       = "Chatto-Asset-Visibility"
	ServerAssetVisibilityPublic       = "public"
	ServerAssetVisibilityNUIDHeader   = "Chatto-Asset-Public-NUID"
	ServerAssetVisibilityDigestHeader = "Chatto-Asset-Public-Digest"

	// PublicServerAssetObjectPrefix is the explicit SERVER_ASSETS namespace for
	// newly written unauthenticated public assets. Historical public objects use
	// flat asset-ID keys and remain available through the legacy classifier.
	PublicServerAssetObjectPrefix      = "public/"
	attachmentWriteCompensationTimeout = 5 * time.Second
)

// PublicServerAssetObjectKey returns the NATS object key for a new public
// server asset while keeping its logical asset ID stable.
func PublicServerAssetObjectKey(assetID string) string {
	return PublicServerAssetObjectPrefix + assetID
}

// ServerAssetDeliveryKey returns the storage-aware key used in public server
// asset URLs. New NATS assets carry their explicit public/ object key, while
// S3 and historical records continue to use their logical asset ID.
func ServerAssetDeliveryKey(asset *evtv1.AssetRecord) string {
	if asset == nil {
		return ""
	}
	if stored := asset.GetNats(); stored != nil && stored.GetKey() != "" {
		return stored.GetKey()
	}
	if stored := asset.GetS3(); stored != nil && stored.GetKey() != "" {
		return stored.GetKey()
	}
	return asset.GetId()
}

// ============================================================================
// Attachment Operations
// ============================================================================

// GetAttachmentsStore returns the ObjectStore for attachments.
// Uses lazy-loading and caching for efficiency.
func (c *MediaModel) GetAttachmentsStore(ctx context.Context) (jetstream.ObjectStore, error) {
	return c.storage.serverAssets, nil
}

// UploadAttachment uploads a file as an attachment and returns the
// attachment metadata. For images, it extracts dimensions. Thumbnails
// are generated on-the-fly via transforms. The storage backend (NATS or
// S3) is determined by configuration.
//
// UploadAttachment stores a binary in the configured backend, emits a
// durable AssetCreatedEvent into the asset aggregate (so the asset becomes
// a first-class entity from the moment its bytes hit storage), and returns
// the rendered Attachment view for the caller.
//
// `actorID` is the uploader; it's stamped on the AssetCreatedEvent as the
// asset's user_id, distinct from any future message_event_id that attaches the
// asset. The returned Attachment has `MessageBodyId` empty — the asset is not
// yet bound to a message; PostMessage references it by ID.
func (c *MediaModel) UploadAttachment(
	ctx context.Context,
	actorID string,
	roomID string,
	filename string,
	contentType string,
	reader io.Reader,
) (*evtv1.Attachment, error) {
	if actorID == "" {
		return nil, fmt.Errorf("upload missing actor id")
	}
	attachment, err := c.uploadAttachmentBinary(ctx, roomID, filename, contentType, reader)
	if err != nil {
		return nil, err
	}
	if err := c.assetModel.RecordUploadedAsset(ctx, actorID, roomID, attachment); err != nil {
		return nil, err
	}

	c.logger.Debug("Uploaded attachment",
		"attachment_id", attachment.GetId(),
		"room_id", roomID,
		"actor_id", actorID,
		"filename", filename,
		"content_type", contentType,
		"size", attachment.GetSize(),
		"storage_backend", c.config.Assets.StorageBackend,
	)

	return attachment, nil
}

// uploadAttachmentBinary reads a user upload into memory, applies the upload
// size limit, and stores it like storeSeekableAttachmentBinary. No event is
// emitted — callers are responsible for emitting AssetCreatedEvent with the
// right owner shape.
func (c *MediaModel) uploadAttachmentBinary(
	ctx context.Context,
	roomID string,
	filename string,
	contentType string,
	reader io.Reader,
) (*evtv1.Attachment, error) {
	maxSize := c.AssetsConfig().MaxUploadSize
	content, err := io.ReadAll(io.LimitReader(reader, maxSize+1))
	if err != nil {
		return nil, fmt.Errorf("failed to read attachment: %w", err)
	}
	if int64(len(content)) > maxSize {
		return nil, fmt.Errorf("attachment exceeds maximum size of %d bytes", maxSize)
	}
	attachment, _, err := c.storeSeekableAttachmentBinary(ctx, roomID, filename, contentType, bytes.NewReader(content), int64(len(content)), false)
	return attachment, err
}

// inspectedDocument reports which non-image uploads need a prefix check
// before storage. These must go through Chatto even when direct S3 is enabled.
func inspectedDocument(contentType string) bool {
	mediaType, _, _ := strings.Cut(contentType, ";")
	return mediaType == "application/pdf" || mediaType == "text/plain"
}

// checkedDocumentType checks the first 512 bytes of PDF and plain text uploads.
// The caller rewinds the reader before storing the original file.
func checkedDocumentType(reader io.ReadSeeker, contentType string) (string, error) {
	if _, err := reader.Seek(0, io.SeekStart); err != nil {
		return "", err
	}
	prefix, err := io.ReadAll(io.LimitReader(reader, 512))
	if err != nil {
		return "", err
	}
	declared, _, _ := strings.Cut(contentType, ";")
	switch declared {
	case "application/pdf":
		prefix = bytes.TrimSpace(bytes.TrimPrefix(prefix, []byte("\xef\xbb\xbf")))
		if !bytes.HasPrefix(prefix, []byte("%PDF-")) {
			return FallbackContentType, nil
		}
	case "text/plain":
		// UTF-16 uses zero bytes for ASCII. Otherwise use the WHATWG MIME
		// sniffing definition of binary data bytes. Short file signatures
		// such as "BM" also occur at the start of ordinary text.
		if bytes.HasPrefix(prefix, []byte("\xfe\xff")) || bytes.HasPrefix(prefix, []byte("\xff\xfe")) {
			return contentType, nil
		}
		for _, b := range prefix {
			if b <= 0x08 || b == 0x0b || (b >= 0x0e && b <= 0x1a) || (b >= 0x1c && b <= 0x1f) {
				return FallbackContentType, nil
			}
		}
	}
	return contentType, nil
}

// Preserve compatible aliases and parameters, but never let a filename
// override the format that the image decoder actually read.
func inspectedImageType(contentType, format string) string {
	declared, _, _ := strings.Cut(contentType, ";")
	if declared == "image/"+format || (format == "png" && declared == "image/apng") ||
		(format == "heic" && declared == "image/heif") {
		return contentType
	}
	switch format {
	case "jpeg", "png", "gif", "webp", "heic":
		return "image/" + format
	default:
		return FallbackContentType
	}
}

// storeSeekableAttachmentBinary stores size bytes from reader under a new
// asset ID and returns the rendered Attachment proto. For an image content
// type, it reads only the image headers to get the dimensions, then streams
// the original bytes. Thus, memory use does not increase with the file size
// or the image dimensions. The returned ImageInfo is empty for other types.
// gifVideo permits GIF animation sizes above the image-decoder limits. Only
// callers that route animated GIFs to video processing can set it to true.
func (c *MediaModel) storeSeekableAttachmentBinary(
	ctx context.Context,
	roomID, filename, contentType string,
	reader io.ReadSeeker,
	size int64,
	gifVideo bool,
) (*evtv1.Attachment, assets.ImageInfo, error) {
	var image assets.ImageInfo
	if strings.HasPrefix(contentType, "image/") {
		var err error
		if gifVideo && contentType == "image/gif" {
			image, err = assets.InspectImageForVideo(reader)
		} else {
			image, err = assets.InspectImage(reader)
		}
		if err != nil {
			return nil, assets.ImageInfo{}, fmt.Errorf("failed to process image: %w", err)
		}
		contentType = inspectedImageType(contentType, image.Format)
	} else if inspectedDocument(contentType) {
		var err error
		contentType, err = checkedDocumentType(reader, contentType)
		if err != nil {
			return nil, assets.ImageInfo{}, fmt.Errorf("inspect attachment: %w", err)
		}
	}
	if _, err := reader.Seek(0, io.SeekStart); err != nil {
		return nil, assets.ImageInfo{}, fmt.Errorf("rewind attachment: %w", err)
	}
	attachment, err := c.storeAttachmentBinary(ctx, NewAssetID(), roomID, filename, contentType, reader, size, int32(image.Width), int32(image.Height))
	if err != nil {
		return nil, assets.ImageInfo{}, err
	}
	return attachment, image, nil
}

// storeAttachmentBinary writes a prepared binary without applying upload limits.
// Callers must validate user uploads before they call this method.
func (c *MediaModel) storeAttachmentBinary(
	ctx context.Context,
	attachmentID, roomID, filename, contentType string,
	reader io.Reader,
	size int64,
	width, height int32,
) (*evtv1.Attachment, error) {
	var storage *evtv1.DeprecatedAsset
	if c.ShouldUseS3() {
		s3Key := S3KeyAttachment(attachmentID)
		if _, err := c.s3Client.PutObject(ctx, s3Key, reader, size, contentType); err != nil {
			return nil, fmt.Errorf("failed to upload attachment to S3: %w", err)
		}
		storage = &evtv1.DeprecatedAsset{
			Asset: &evtv1.DeprecatedAsset_S3{
				S3: &evtv1.S3Asset{
					Key:    s3Key,
					Bucket: new(c.s3Client.Bucket()),
				},
			},
		}
	} else {
		store, err := c.GetAttachmentsStore(ctx)
		if err != nil {
			return nil, fmt.Errorf("failed to get attachments store: %w", err)
		}
		if _, err := putAttachmentObject(ctx, store.Put, jetstream.ObjectMeta{
			Name: attachmentID,
			Headers: map[string][]string{
				"Content-Type": {contentType},
				"Filename":     {filename},
				"Room-Id":      {roomID},
			},
		}, reader); err != nil {
			return nil, fmt.Errorf("failed to store attachment: %w", err)
		}
		storage = &evtv1.DeprecatedAsset{
			Asset: &evtv1.DeprecatedAsset_Nats{
				Nats: &evtv1.NATSAsset{Key: attachmentID},
			},
		}
	}

	return &evtv1.Attachment{
		Id:          attachmentID,
		RoomId:      roomID,
		Filename:    filename,
		ContentType: contentType,
		Size:        size,
		Width:       width,
		Height:      height,
		Storage:     storage,
	}, nil
}

// UploadDerivativeAttachment is the worker-side variant of UploadAttachment.
// It streams generated bytes without a user upload limit; for an image, it
// reads only the headers to get the dimensions. It emits AssetCreatedEvent
// with parent_asset_id + derivative_role already set, so the projection
// knows this asset is a child of `parentAssetID` (thumbnails, transcoded
// video variants, etc.). Always attributed to SystemActorID — derivatives
// are produced by workers, not user actions.
func (c *MediaModel) UploadDerivativeAttachment(
	ctx context.Context,
	parentAssetID string,
	derivativeRole evtv1.AssetDerivativeRole,
	roomID string,
	filename string,
	contentType string,
	reader io.ReadSeeker,
) (*evtv1.Attachment, error) {
	return c.UploadDerivativeAttachmentWithDimensions(ctx, parentAssetID, derivativeRole, roomID, filename, contentType, reader, 0, 0)
}

// UploadDerivativeAttachmentWithDimensions is UploadDerivativeAttachment with
// explicit media dimensions supplied by the worker for generated non-image
// derivatives such as transcoded video variants. The reader must be seekable
// so storage can receive the binary size without buffering its content.
func (c *MediaModel) UploadDerivativeAttachmentWithDimensions(
	ctx context.Context,
	parentAssetID string,
	derivativeRole evtv1.AssetDerivativeRole,
	roomID string,
	filename string,
	contentType string,
	reader io.ReadSeeker,
	width int32,
	height int32,
) (*evtv1.Attachment, error) {
	// Workers write generated media to seekable files. Stream the bytes to
	// storage so their size does not increase the worker's memory use.
	size, err := reader.Seek(0, io.SeekEnd)
	if err != nil {
		return nil, fmt.Errorf("measure derivative binary: %w", err)
	}
	attachment, _, err := c.storeSeekableAttachmentBinary(ctx, roomID, filename, contentType, reader, size, false)
	if err != nil {
		return nil, err
	}
	if width > 0 && height > 0 {
		attachment.Width = width
		attachment.Height = height
	}
	if err := c.assetModel.RecordDerivativeAsset(ctx, parentAssetID, derivativeRole, roomID, attachment); err != nil {
		if errors.Is(err, ErrAssetCommitUnknown) {
			// Preserve the storage handle so the worker can attempt prompt cleanup.
			return attachment, err
		}
		c.deleteUnrecordedAttachment(ctx, attachment)
		return nil, err
	}
	return attachment, nil
}

// deleteUnrecordedAttachment removes a stored binary after its creation fact
// could not be recorded. No later cleanup can find such a binary, so the
// deletion continues when the request is cancelled, within its own deadline.
func (c *MediaModel) deleteUnrecordedAttachment(ctx context.Context, attachment *evtv1.Attachment) {
	cleanupCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), attachmentWriteCompensationTimeout)
	defer cancel()
	if err := c.DeleteAttachmentFromStorage(cleanupCtx, attachment); err != nil {
		c.logger.Warn("Failed to delete unrecorded attachment binary", "attachment_id", attachment.GetId(), "error", err)
	}
}

// AttachmentInfo contains metadata about an attachment.
// This is a backend-agnostic wrapper around storage-specific info.
type AttachmentInfo struct {
	Size        int64
	ContentType string
	Filename    string
	RoomID      string
}

// StableAssetURL is an asset URL together with the expiry of its access ticket.
// Core asset URL methods return server-relative paths. With webserver.url, the
// API layer makes them absolute on the public origin of each request, so a
// client on a configured hostname alias gets URLs on that alias.
type StableAssetURL struct {
	URL       string
	ExpiresAt time.Time
}

// GetAttachment retrieves an attachment by ID from NATS ObjectStore.
// This is the legacy path for attachments stored in NATS.
// Returns a reader for the attachment content and the object info.
func (c *MediaModel) GetAttachment(ctx context.Context, attachmentID string) (io.Reader, *jetstream.ObjectInfo, error) {
	store, err := c.GetAttachmentsStore(ctx)
	if err != nil {
		return nil, nil, fmt.Errorf("failed to get attachments store: %w", err)
	}

	result, err := store.Get(ctx, attachmentID)
	if err != nil {
		return nil, nil, fmt.Errorf("failed to get attachment: %w", err)
	}

	info, err := result.Info()
	if err != nil {
		return nil, nil, fmt.Errorf("failed to get attachment info: %w", err)
	}

	return result, info, nil
}

// GetS3Attachment retrieves an attachment from S3 by its key.
// Returns a reader for the attachment content and metadata.
// The caller is responsible for closing the reader.
//
// AttachmentInfo.RoomID is NOT populated here — S3 has no equivalent of
// the NATS `Room-Id` header. Callers that need authorization should
// instead look up the canonical Attachment record via GetAttachmentRecord.
func (c *MediaModel) GetS3Attachment(ctx context.Context, s3Key string) (io.ReadCloser, *AttachmentInfo, error) {
	if c.s3Client == nil {
		return nil, nil, fmt.Errorf("S3 client not configured")
	}

	reader, info, err := c.s3Client.GetObject(ctx, s3Key)
	if err != nil {
		return nil, nil, fmt.Errorf("failed to get S3 attachment: %w", err)
	}

	return reader, &AttachmentInfo{
		Size:        info.Size,
		ContentType: info.ContentType,
	}, nil
}

// GetAttachmentReader reads an attachment's binary from whichever
// storage backend its `Storage` field points at. Returns a reader and
// metadata. The caller is responsible for closing the reader if it
// implements io.Closer.
//
// When `Storage` is nil, falls back to probing known backend layouts
// for the binary by attachment ID — this handles pre-locator video
// variants and thumbnails whose backfilled Attachment protos came from
// minimal standalone records that lacked a `Storage` field.
func (c *MediaModel) GetAttachmentReader(ctx context.Context, attachment *evtv1.Attachment) (io.Reader, *AttachmentInfo, error) {
	if attachment == nil {
		return nil, nil, fmt.Errorf("attachment is nil")
	}
	if attachment.Storage == nil {
		return c.probeAttachmentReaderByID(ctx, attachment.Id)
	}
	switch asset := attachment.Storage.Asset.(type) {
	case *evtv1.DeprecatedAsset_Nats:
		reader, info, err := c.GetAttachment(ctx, asset.Nats.Key)
		if err != nil {
			return nil, nil, err
		}
		return reader, &AttachmentInfo{
			Size:        int64(info.Size),
			ContentType: info.Headers.Get("Content-Type"),
			Filename:    info.Headers.Get("Filename"),
			RoomID:      info.Headers.Get("Room-Id"),
		}, nil
	case *evtv1.DeprecatedAsset_S3:
		if c.s3Client == nil {
			return nil, nil, fmt.Errorf("S3 client not configured")
		}
		return c.GetS3Attachment(ctx, asset.S3.Key)
	default:
		return nil, nil, fmt.Errorf("attachment %s has unknown storage backend", attachment.Id)
	}
}

// probeAttachmentReaderByID is the fallback when an Attachment's
// `Storage` field isn't populated. Tries NATS ObjectStore first (where
// pre-S3 uploads landed), then S3 across the post-Phase-4 kind-less
// key and the pre-Phase-4 server/DM-prefixed legacy keys. Whichever
// backend has the binary wins.
//
// This is load-bearing for older video variants and thumbnails whose
// attachment protos have no Storage field, so we probe.
func (c *MediaModel) probeAttachmentReaderByID(ctx context.Context, attachmentID string) (io.Reader, *AttachmentInfo, error) {
	reader, natsInfo, err := c.GetAttachment(ctx, attachmentID)
	if err == nil {
		return reader, &AttachmentInfo{
			Size:        int64(natsInfo.Size),
			ContentType: natsInfo.Headers.Get("Content-Type"),
			Filename:    natsInfo.Headers.Get("Filename"),
			RoomID:      natsInfo.Headers.Get("Room-Id"),
		}, nil
	}
	if c.s3Client != nil {
		for _, s3Key := range legacyAttachmentS3KeyCandidates(attachmentID) {
			s3Reader, s3Info, s3Err := c.GetS3Attachment(ctx, s3Key)
			if s3Err == nil {
				return s3Reader, s3Info, nil
			}
		}
	}
	return nil, nil, fmt.Errorf("attachment not found: %s", attachmentID)
}

// legacyAttachmentS3KeyCandidates returns the S3 keys to try when we
// don't know an attachment's storage layout: post-Phase-4 first, then
// the wire-frozen pre-Phase-4 server/DM prefixes.
func legacyAttachmentS3KeyCandidates(attachmentID string) []string {
	return []string{
		S3KeyAttachment(attachmentID),
		"spaces/server/attachments/" + attachmentID,
		"spaces/DM/attachments/" + attachmentID,
	}
}

func assetFromAttachment(attachment *evtv1.Attachment) *evtv1.AssetRecord {
	if attachment == nil {
		return nil
	}
	asset := &evtv1.AssetRecord{
		Id:          attachment.GetId(),
		Filename:    attachment.GetFilename(),
		ContentType: attachment.GetContentType(),
		Size:        attachment.GetSize(),
	}
	applyDeprecatedAssetFromAttachmentStorage(asset, attachment.GetStorage())
	applyAssetMetadataFromAttachment(asset, attachment)
	return asset
}

func attachmentFromAsset(asset *evtv1.AssetRecord) *evtv1.Attachment {
	if asset == nil {
		return nil
	}
	width, height := assetDimensions(asset)
	return &evtv1.Attachment{
		Id:          asset.GetId(),
		Filename:    asset.GetFilename(),
		ContentType: asset.GetContentType(),
		Size:        asset.GetSize(),
		Width:       width,
		Height:      height,
		Storage:     assetStorageFromAsset(asset),
	}
}

// AttachmentFromAsset converts the Asset model into the message-facing
// Attachment view used by API response mapping and asset URL helpers.
func AttachmentFromAsset(asset *evtv1.AssetRecord) *evtv1.Attachment {
	return attachmentFromAsset(asset)
}

func assetRecordMatchesKey(asset *evtv1.AssetRecord, key string) bool {
	if asset == nil || key == "" {
		return false
	}
	if asset.GetId() == key {
		return true
	}
	if stored := asset.GetNats(); stored != nil && stored.GetKey() == key {
		return true
	}
	return asset.GetS3() != nil && asset.GetS3().GetKey() == key
}

func applyDeprecatedAssetFromAttachmentStorage(asset *evtv1.AssetRecord, storage *evtv1.DeprecatedAsset) {
	if asset == nil || storage == nil {
		return
	}
	switch stored := storage.GetAsset().(type) {
	case *evtv1.DeprecatedAsset_Nats:
		if stored.Nats != nil {
			asset.Storage = &evtv1.AssetRecord_Nats{Nats: proto.Clone(stored.Nats).(*evtv1.NATSAsset)}
		}
	case *evtv1.DeprecatedAsset_S3:
		if stored.S3 != nil {
			asset.Storage = &evtv1.AssetRecord_S3{S3: proto.Clone(stored.S3).(*evtv1.S3Asset)}
		}
	}
}

func assetStorageFromAsset(asset *evtv1.AssetRecord) *evtv1.DeprecatedAsset {
	if asset == nil {
		return nil
	}
	switch {
	case asset.GetNats() != nil:
		return &evtv1.DeprecatedAsset{
			Asset: &evtv1.DeprecatedAsset_Nats{Nats: proto.Clone(asset.GetNats()).(*evtv1.NATSAsset)},
		}
	case asset.GetS3() != nil:
		return &evtv1.DeprecatedAsset{
			Asset: &evtv1.DeprecatedAsset_S3{S3: proto.Clone(asset.GetS3()).(*evtv1.S3Asset)},
		}
	default:
		return nil
	}
}

func DeprecatedAssetFromAsset(asset *evtv1.AssetRecord) *evtv1.DeprecatedAsset {
	return assetStorageFromAsset(asset)
}

func assetFromDeprecatedAsset(storage *evtv1.DeprecatedAsset, filename, contentType string) *evtv1.AssetRecord {
	if storage == nil {
		return nil
	}
	asset := &evtv1.AssetRecord{
		Id:          assetIDFromAsset(storage),
		Filename:    filename,
		ContentType: contentType,
	}
	applyDeprecatedAssetFromAttachmentStorage(asset, storage)
	return asset
}

func applyAssetMetadataFromAttachment(asset *evtv1.AssetRecord, attachment *evtv1.Attachment) {
	if asset == nil || attachment == nil || (attachment.GetWidth() == 0 && attachment.GetHeight() == 0) {
		return
	}
	asset.Width = attachment.GetWidth()
	asset.Height = attachment.GetHeight()
}

func assetDimensions(asset *evtv1.AssetRecord) (int32, int32) {
	if asset == nil {
		return 0, 0
	}
	return asset.GetWidth(), asset.GetHeight()
}

func cloneAssetRecord(asset *evtv1.AssetRecord) *evtv1.AssetRecord {
	if asset == nil {
		return nil
	}
	return proto.Clone(asset).(*evtv1.AssetRecord)
}

// MessageBodyAttachments returns the materialised attachments for a
// MessageBody, hydrating from the asset projection when the body uses
// asset_ids (current format) and falling back to the legacy embedded
// attachments slice otherwise. The returned slice preserves the body's
// declared order; missing projection entries are skipped.
func (c *MediaModel) MessageBodyAttachments(body *evtv1.MessageBody) []*evtv1.Attachment {
	if body == nil {
		return nil
	}
	ids := body.GetAssetIds()
	if len(ids) == 0 {
		return body.GetAttachments()
	}
	out := make([]*evtv1.Attachment, 0, len(ids))
	for _, id := range ids {
		if id == "" {
			continue
		}
		declared, ok := c.assetModel.AssetCreation(id)
		if !ok {
			continue
		}
		if att := attachmentFromAsset(declared.GetAsset()); att != nil {
			out = append(out, att)
		}
	}
	return out
}

// DeleteAttachmentFromStorage deletes an attachment's binary and its
// cached resizes. When Storage is missing for legacy imported derivatives,
// it falls back to known backend key layouts by attachment ID.
func (c *MediaModel) DeleteAttachmentFromStorage(ctx context.Context, attachment *evtv1.Attachment) error {
	if attachment == nil {
		return fmt.Errorf("attachment is nil")
	}

	cachePrefixes := attachmentCachePrefixes(attachment.Id)
	if attachment.Storage == nil {
		deleteErr := c.deleteAttachmentBinaryByID(ctx, attachment.Id)
		_, cacheErr := c.deleteCachedResizesForPrefixes(ctx, cachePrefixes)
		return errors.Join(deleteErr, cacheErr)
	}
	return c.deleteStoredAsset(ctx, attachment.Storage, cachePrefixes)
}

// deleteStoredAsset removes the exact backend object and cached sizes selected
// by the caller. Both steps tolerate redelivery after partial cleanup.
func (c *MediaModel) deleteStoredAsset(ctx context.Context, storage *evtv1.DeprecatedAsset, cachePrefixes []string) error {
	deleteErr := c.deleteStoredObject(ctx, storage)
	_, cacheErr := c.deleteCachedResizesForPrefixes(ctx, cachePrefixes)
	return errors.Join(deleteErr, cacheErr)
}

var errS3ClientNotConfigured = errors.New("S3 client not configured")

func (c *MediaModel) deleteStoredObject(ctx context.Context, storage *evtv1.DeprecatedAsset) error {
	switch {
	case storage.GetNats() != nil:
		if err := c.storage.serverAssets.Delete(ctx, storage.GetNats().GetKey()); err != nil && !errors.Is(err, jetstream.ErrObjectNotFound) {
			return fmt.Errorf("delete NATS object: %w", err)
		}
	case storage.GetS3() != nil:
		if c.s3Client == nil {
			return errS3ClientNotConfigured
		}
		if err := c.s3Client.DeleteObjectFromBucket(ctx, storage.GetS3().GetBucket(), storage.GetS3().GetKey()); err != nil {
			return fmt.Errorf("delete S3 object: %w", err)
		}
	default:
		return fmt.Errorf("unknown asset storage backend")
	}
	return nil
}

func (c *MediaModel) deleteAttachmentBinaryByID(ctx context.Context, attachmentID string) error {
	if attachmentID == "" {
		return fmt.Errorf("attachment has no id")
	}

	var natsErr error
	store, err := c.GetAttachmentsStore(ctx)
	if err != nil {
		natsErr = fmt.Errorf("failed to get attachments store: %w", err)
	} else if err := store.Delete(ctx, attachmentID); err == nil {
		c.logger.Debug("Deleted NATS attachment", "attachment_id", attachmentID, "key", attachmentID)
		return nil
	} else if errors.Is(err, jetstream.ErrObjectNotFound) {
		natsErr = nil
	} else {
		natsErr = fmt.Errorf("failed to delete attachment from NATS: %w", err)
	}

	if c.s3Client != nil {
		var s3Err error
		found := false
		for _, s3Key := range legacyAttachmentS3KeyCandidates(attachmentID) {
			if _, err := c.s3Client.StatObject(ctx, s3Key); err != nil {
				if !IsNoSuchKeyError(err) {
					s3Err = errors.Join(s3Err, err)
				}
				continue
			}
			found = true
			if err := c.s3Client.DeleteObjectFromBucket(ctx, c.s3Client.Bucket(), s3Key); err != nil {
				s3Err = errors.Join(s3Err, err)
				continue
			}
			c.logger.Debug("Deleted S3 attachment", "attachment_id", attachmentID, "s3_key", s3Key)
			return nil
		}
		if s3Err != nil {
			return fmt.Errorf("failed to delete attachment %s from known backends: nats: %v; s3: %w", attachmentID, natsErr, s3Err)
		}
		if found {
			return fmt.Errorf("failed to delete attachment %s from S3", attachmentID)
		}
	}

	return natsErr
}

// TryPresignedAttachmentURL generates a presigned S3 URL for an
// attachment. Returns an error if S3 isn't configured, the attachment
// isn't stored in S3 (e.g. NATS), or no S3 key can be found (in any of
// which cases the caller should fall back to GetAttachmentReader).
//
// When `Storage` is nil, falls back to stat-probing known S3 key
// layouts. See `GetAttachmentReader` for why this exists.
//
// Authorization is the caller's responsibility.
func (c *MediaModel) TryPresignedAttachmentURL(ctx context.Context, attachment *evtv1.Attachment, ttl time.Duration) (string, error) {
	if c.s3Client == nil {
		return "", fmt.Errorf("S3 not configured")
	}
	if attachment == nil {
		return "", fmt.Errorf("attachment is nil")
	}
	if ttl <= 0 {
		return "", fmt.Errorf("presigned URL TTL must be positive")
	}
	if attachment.Storage == nil {
		return c.probePresignedAttachmentURL(ctx, attachment.Id, ttl)
	}
	s3, ok := attachment.Storage.Asset.(*evtv1.DeprecatedAsset_S3)
	if !ok {
		return "", fmt.Errorf("attachment %s is not stored in S3", attachment.Id)
	}
	presignedURL, err := c.s3Client.PresignedGetURL(ctx, s3.S3.Key, ttl)
	if err != nil {
		return "", fmt.Errorf("failed to generate presigned URL: %w", err)
	}
	return presignedURL.String(), nil
}

// probePresignedAttachmentURL is the fallback when an Attachment's
// `Storage` field isn't populated and the binary might live in S3.
// Stats the known key layouts; presigns the first hit.
func (c *MediaModel) probePresignedAttachmentURL(ctx context.Context, attachmentID string, ttl time.Duration) (string, error) {
	for _, s3Key := range legacyAttachmentS3KeyCandidates(attachmentID) {
		if _, err := c.s3Client.StatObject(ctx, s3Key); err != nil {
			continue
		}
		presignedURL, err := c.s3Client.PresignedGetURL(ctx, s3Key, ttl)
		if err != nil {
			return "", fmt.Errorf("failed to generate presigned URL: %w", err)
		}
		return presignedURL.String(), nil
	}
	return "", fmt.Errorf("attachment %s not found in S3", attachmentID)
}

// AttachmentSignResource binds legacy signed attachment transforms and remains
// a cache-cleanup namespace for derivatives written before stable asset paths.
const AttachmentSignResource = "attachment"

// AttachmentDerivativeCacheResource versions the current attachment image
// encoding profile independently from the stable public URL shape.
const AttachmentDerivativeCacheResource = "attachment-stable-v3"

const attachmentV2CacheResource = "attachment-stable-v2"

const attachmentLegacyStableCacheResource = "attachment-stable"

// ServerAssetSignResource is the first resource component fed to the
// signed-URL signer for server asset transform URLs and the cache prefix for
// transformed server assets (avatars, logos, banners, and similar public
// server-scoped images).
const ServerAssetSignResource = "server"

// AssetAccessTicketTTL keeps direct browser/standalone-client asset URLs useful
// across long-lived room views and deferred media playback, without turning
// copied URLs into indefinite bearer links.
const AssetAccessTicketTTL = 24 * time.Hour

// Keep repeated reads stable without extending ticket validity beyond the
// configured TTL. URLs issued within one bucket share an expiry and signature.
const assetAccessTicketIssueBucket = time.Hour

// S3AssetRedirectTTL bounds direct object-store redirects for heavy original
// asset responses. Chatto authorizes the request first, then hands browsers a
// short-lived S3 URL only for cases where proxying the bytes would be costly.
const S3AssetRedirectTTL = 5 * time.Minute

// GetStableAttachmentAssetURL returns the canonical URL for an asset binary
// together with the exact expiry embedded in its access ticket. The path
// identifies the asset; the asset-scoped access ticket authorizes the viewer so
// browsers and standalone clients can load the URL directly from the owning
// host without custom headers.
func (c *MediaModel) GetStableAttachmentAssetURL(assetID, userID string) StableAssetURL {
	if assetID == "" || userID == "" {
		return StableAssetURL{}
	}
	expiresAt := c.assetAccessTicketExpiry()
	return StableAssetURL{
		URL:       c.stableAttachmentPathWithAccess(assetID, userID, "", nil, expiresAt),
		ExpiresAt: expiresAt,
	}
}

// GetStableHLSMasterPlaylistAssetURL returns the authorised entry point for
// one processed video's HLS generation.
func (c *MediaModel) GetStableHLSMasterPlaylistAssetURL(assetID, userID string) StableAssetURL {
	if assetID == "" || userID == "" {
		return StableAssetURL{}
	}
	expiresAt := c.assetAccessTicketExpiry()
	ticket, err := signedurl.SignedHLSAccessTicket(c.config.Assets.SigningSecret, signedurl.HLSAccessTicket{
		AssetID:   assetID,
		UserID:    userID,
		ExpiresAt: expiresAt.Unix(),
	})
	if err != nil {
		c.logger.Warn("Failed to sign HLS access ticket", "error", err, "asset_id", assetID, "user_id", userID)
		return StableAssetURL{}
	}
	values := url.Values{}
	values.Set("access", ticket)
	path := fmt.Sprintf("/assets/hls/%s/master.m3u8?%s", url.PathEscape(assetID), values.Encode())
	return StableAssetURL{URL: path, ExpiresAt: expiresAt}
}

// GetStableTransformedAttachmentAssetURL returns the canonical URL for a
// derived image form factor together with the exact expiry embedded in its
// access ticket. The dimensions are visible in the URL; authorization is a
// scoped access ticket.
func (c *MediaModel) GetStableTransformedAttachmentAssetURL(assetID, userID string, width, height int, fit string) StableAssetURL {
	if assetID == "" || userID == "" {
		return StableAssetURL{}
	}
	transformPath := fmt.Sprintf(
		"/assets/files/%s/image/%dx%d/%s",
		url.PathEscape(assetID),
		width,
		height,
		url.PathEscape(fit),
	)
	expiresAt := c.assetAccessTicketExpiry()
	return StableAssetURL{
		URL: c.stableAttachmentPathWithAccess(assetID, userID, transformPath, &signedurl.TransformParams{
			Width:  width,
			Height: height,
			Fit:    fit,
		}, expiresAt),
		ExpiresAt: expiresAt,
	}
}

func (c *MediaModel) assetAccessTicketExpiry() time.Time {
	now := time.Now
	if c.now != nil {
		now = c.now
	}
	return now().UTC().Truncate(assetAccessTicketIssueBucket).Add(AssetAccessTicketTTL)
}

func (c *MediaModel) stableAttachmentPathWithAccess(assetID, userID, path string, params *signedurl.TransformParams, expiresAt time.Time) string {
	if path == "" {
		path = fmt.Sprintf("/assets/files/%s", url.PathEscape(assetID))
	}
	accessTicket := signedurl.AssetAccessTicket{
		AssetID:   assetID,
		UserID:    userID,
		ExpiresAt: expiresAt.Unix(),
	}
	if params != nil {
		accessTicket.Width = params.Width
		accessTicket.Height = params.Height
		accessTicket.Fit = params.Fit
	}
	ticket, err := signedurl.SignedAssetAccessTicket(c.config.Assets.SigningSecret, accessTicket)
	if err != nil {
		c.logger.Warn("Failed to sign asset access ticket", "error", err, "asset_id", assetID, "user_id", userID)
		return ""
	}
	values := url.Values{}
	values.Set("access", ticket)
	return path + "?" + values.Encode()
}

// GetTransformedServerAssetURL returns the URL for accessing a transformed version of an server asset.
// Server assets include server logos, server banners, and user avatars stored in SERVER_ASSETS.
// The URL includes HMAC signature to prevent parameter tampering.
// Format: /assets/server/{key}/t/{params}.{signature}
// where {params} is base64url-encoded JSON: {"w":width,"h":height,"f":"fit"}
func (c *MediaModel) GetTransformedServerAssetURL(key string, width, height int, fit string) string {
	// Generate signed transform path component using the server asset resource ID.
	signedPath := signedurl.SignedTransformPath(c.config.Assets.SigningSecret, ServerAssetSignResource, key, width, height, fit)

	// Return signed transform URL
	return fmt.Sprintf("/assets/server/%s/t/%s", key, signedPath)
}

// ============================================================================
// Image Cache Operations
// ============================================================================

// ImageCacheKey generates a cache key for a resized image.
// Format: {cachePrefix}.{attachmentId}.{paramsHash}
// Uses NATS subject notation (dots as separators).
func ImageCacheKey(cachePrefix, attachmentID string, width, height int, fit string) string {
	params := fmt.Sprintf("%dx%d_%s", width, height, fit)
	hash := sha256.Sum256([]byte(params))
	return fmt.Sprintf("%s.%s.%x", cachePrefix, attachmentID, hash[:8])
}

// GetCachedResize retrieves a cached resized image.
// Returns nil, nil if the key is not found.
func (c *MediaModel) GetCachedResize(ctx context.Context, key string) ([]byte, error) {
	result, err := c.storage.imageCacheStore.Get(ctx, key)
	if err != nil {
		if errors.Is(err, jetstream.ErrObjectNotFound) {
			return nil, nil
		}
		return nil, fmt.Errorf("failed to get cached resize: %w", err)
	}

	data, err := io.ReadAll(result)
	if err != nil {
		return nil, fmt.Errorf("failed to read cached resize: %w", err)
	}

	return data, nil
}

// StoreCachedResizeIfAbsent stores a resized image unless the key already
// exists. Reading an object while it is replaced can stall and fail, so a
// cache whose keys never change content uses this to avoid replacements. Two
// writers that check at the same moment can still both write.
func (c *MediaModel) StoreCachedResizeIfAbsent(ctx context.Context, key string, data []byte) error {
	if _, err := c.storage.imageCacheStore.GetInfo(ctx, key); err == nil {
		return nil
	} else if !errors.Is(err, jetstream.ErrObjectNotFound) {
		return fmt.Errorf("failed to check cached resize: %w", err)
	}
	return c.StoreCachedResize(ctx, key, data)
}

// StoreCachedResize stores a resized image in the cache.
func (c *MediaModel) StoreCachedResize(ctx context.Context, key string, data []byte) error {
	_, err := c.storage.imageCacheStore.Put(ctx, jetstream.ObjectMeta{
		Name: key,
		Headers: map[string][]string{
			"Content-Type": {"image/webp"},
		},
	}, bytes.NewReader(data))
	if err != nil {
		return fmt.Errorf("failed to store cached resize: %w", err)
	}

	return nil
}

// DeleteCachedResizesForAttachment deletes all cached resizes for an
// attachment. Returns the number of deleted cache entries and any error
// encountered. One cache scan removes current and earlier stable attachment
// cache namespaces; older room-kind prefixes
// remain unaddressable and expire after seven days.
func (c *MediaModel) DeleteCachedResizesForAttachment(ctx context.Context, attachmentID string) (int, error) {
	return c.deleteCachedResizesForPrefixes(ctx, attachmentCachePrefixes(attachmentID))
}

func attachmentCachePrefixes(id string) []string {
	return resizeCachePrefixes(id, AttachmentDerivativeCacheResource, attachmentV2CacheResource, AttachmentSignResource, attachmentLegacyStableCacheResource)
}

// DeleteCachedResizesForServerAsset deletes all cached resizes for a server
// asset such as a user avatar or server branding image.
func (c *MediaModel) DeleteCachedResizesForServerAsset(ctx context.Context, assetID string) (int, error) {
	return c.DeleteCachedResizesForKey(ctx, ServerAssetSignResource, assetID)
}

// DeleteCachedResizesForKey deletes all cached resizes for a given prefix and asset key.
// Returns the number of deleted cache entries and any error encountered.
func (c *MediaModel) DeleteCachedResizesForKey(ctx context.Context, prefix, assetKey string) (int, error) {
	return c.deleteCachedResizesForPrefixes(ctx, resizeCachePrefixes(assetKey, prefix))
}

func resizeCachePrefixes(assetKey string, resources ...string) []string {
	if assetKey == "" {
		return nil
	}
	var prefixes []string
	for _, resource := range resources {
		if resource != "" {
			prefixes = append(prefixes, resource+"."+assetKey+".")
		}
	}
	return prefixes
}

// deleteCachedResizesForPrefixes lists the shared cache once for all namespaces.
// A failed deletion does not prevent attempts for the remaining matching entries.
func (c *MediaModel) deleteCachedResizesForPrefixes(ctx context.Context, keyPrefixes []string) (int, error) {
	if len(keyPrefixes) == 0 {
		return 0, nil
	}

	// List all objects in the cache
	objects, err := c.storage.imageCacheStore.List(ctx)
	if err != nil {
		if errors.Is(err, jetstream.ErrNoObjectsFound) {
			return 0, nil
		}
		return 0, fmt.Errorf("failed to list cache objects: %w", err)
	}

	// Delete each matching object once, even if prefixes overlap.
	deleted := 0
	var deleteErr error
	for _, info := range objects {
		if slices.ContainsFunc(keyPrefixes, func(prefix string) bool { return strings.HasPrefix(info.Name, prefix) }) {
			if err := c.storage.imageCacheStore.Delete(ctx, info.Name); err != nil && !errors.Is(err, jetstream.ErrObjectNotFound) {
				deleteErr = errors.Join(deleteErr, fmt.Errorf("delete cached resize %s: %w", info.Name, err))
			} else {
				deleted++
			}
		}
	}

	return deleted, deleteErr
}

// AnimationContentType reports whether a file can be a looping image.
// Only the upload inspection or a stored processing decision confirms animation.
func AnimationContentType(contentType string) bool {
	return contentType == "image/gif" || contentType == "image/png" || contentType == "image/apng"
}

// AttachmentNeedsVideoProcessing returns whether an attachment should enter the
// video processing pipeline. Static GIFs and PNGs stay image-only; callers that inspect
// the upload bytes can set animatedImage for conversion to MP4.
func AttachmentNeedsVideoProcessing(attachment *evtv1.Attachment, animatedImage bool) bool {
	if attachment == nil {
		return false
	}
	return strings.HasPrefix(attachment.GetContentType(), "video/") || animatedImage
}

// AttachmentBinaryStatus is the tri-state result of probing an attachment's
// underlying binary. Use this when the absence-vs-can't-tell distinction
// matters — most importantly, when deciding whether to emit a durable
// "source missing" terminal event.
type AttachmentBinaryStatus int

const (
	// AttachmentBinaryPresent means storage definitively returned the object.
	AttachmentBinaryPresent AttachmentBinaryStatus = iota
	// AttachmentBinaryMissing means storage definitively said "not there"
	// (S3 NoSuchKey / 404, NATS ObjectStore ErrObjectNotFound). Safe to
	// treat as a permanent terminal state.
	AttachmentBinaryMissing
	// AttachmentBinaryUnknown means the probe failed for a reason that
	// isn't "not found" — auth, network, missing client config, etc. The
	// binary might still exist; callers must NOT publish missing-source
	// events on this status, only skip / retry later.
	AttachmentBinaryUnknown
)

// attachmentBinaryStatus probes storage for the attachment and classifies the
// result. The intent is to let callers distinguish "we know it's gone" from
// "we couldn't reach storage" so transient S3 or configuration issues do not
// get recorded as durable SOURCE_MISSING events.
func (c *ChattoCore) attachmentBinaryStatus(ctx context.Context, attachment *evtv1.Attachment) AttachmentBinaryStatus {
	reader, _, err := c.GetAttachmentReader(ctx, attachment)
	if err == nil {
		if closer, ok := reader.(io.Closer); ok {
			_ = closer.Close()
		}
		return AttachmentBinaryPresent
	}
	if errors.Is(err, jetstream.ErrObjectNotFound) || IsNoSuchKeyError(err) {
		return AttachmentBinaryMissing
	}
	return AttachmentBinaryUnknown
}
