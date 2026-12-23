package core

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	runtimestatev1 "github.com/chattocorp/chatto/cli/internal/pb/chatto/core/runtime_state/v1"

	"github.com/chattocorp/chatto/cli/internal/evtstream"
	evtv1 "github.com/chattocorp/chatto/cli/internal/pb/chatto/core/evt/v1"
	"github.com/chattocorp/chatto/pkg/events"
	"google.golang.org/protobuf/types/known/timestamppb"
)

var (
	ErrAssetLifecycleSkipped = errors.New("asset lifecycle event skipped")
	ErrAssetCommitUnknown    = errors.New("asset event commit status unknown")
	errAssetEventCommitted   = errors.New("asset event committed before follow-up failure")
)

const (
	assetCleanupRetryDelay  = 30 * time.Second
	assetCommitCheckTimeout = 5 * time.Second
)

// derivativeContext records that an upload is a derivative of another asset.
type derivativeContext struct {
	parentAssetID  string
	derivativeRole evtv1.AssetDerivativeRole
}

// AssetModel owns durable asset lifecycle facts and invariants.
//
// MediaModel owns bytes, URLs, transforms, and caches. AssetModel owns the
// event-sourced asset aggregate: creation facts, processing transitions,
// tombstones, derivative cleanup ordering, and projection read-your-writes.
type AssetModel struct {
	*ChattoCore
	assets                events.ProjectionHandle[*AssetProjection]
	waitForAssetsOverride func(context.Context, events.StreamPosition) error
}

func NewAssetModel(core *ChattoCore, assets events.ProjectionHandle[*AssetProjection]) *AssetModel {
	return &AssetModel{ChattoCore: core, assets: assets}
}

// RecordUploadedAsset writes the AssetCreatedEvent for a user-uploaded binary.
func (s *AssetModel) RecordUploadedAsset(ctx context.Context, actorID, roomID string, attachment *evtv1.Attachment) error {
	if actorID == "" {
		return fmt.Errorf("asset creation missing actor id")
	}
	return s.recordAssetCreated(ctx, actorID, actorID, roomID, attachment, nil, assetCreatedMetadata{})
}

// RecordUploadedPendingAttachmentAsset writes the AssetCreatedEvent for an
// attachment produced by the public chunked upload flow. The pending expiry is
// a cleanup hint until a message attaches the asset.
func (s *AssetModel) RecordUploadedPendingAttachmentAsset(ctx context.Context, actorID, roomID string, attachment *evtv1.Attachment, sha256 string, pendingExpiresAt time.Time, needsVideoProcessing bool) error {
	if actorID == "" {
		return fmt.Errorf("asset creation missing actor id")
	}
	return s.recordUploadedPendingAttachmentAsset(ctx, actorID, actorID, roomID, attachment, sha256, pendingExpiresAt, needsVideoProcessing)
}

// recordUploadedPendingAttachmentAsset can record a system action while
// retaining the mapped author as the asset owner for later attachment.
func (s *AssetModel) recordUploadedPendingAttachmentAsset(ctx context.Context, actorID, ownerID, roomID string, attachment *evtv1.Attachment, sha256 string, pendingExpiresAt time.Time, needsVideoProcessing bool) error {
	return s.recordAssetCreated(ctx, actorID, ownerID, roomID, attachment, nil, assetCreatedMetadata{
		sha256:               sha256,
		pendingExpiresAt:     pendingExpiresAt,
		needsVideoProcessing: needsVideoProcessing,
	})
}

// RecordDerivativeAsset writes the AssetCreatedEvent for a worker-generated
// derivative such as a thumbnail or transcoded variant.
func (s *AssetModel) RecordDerivativeAsset(ctx context.Context, parentAssetID string, derivativeRole evtv1.AssetDerivativeRole, roomID string, attachment *evtv1.Attachment) error {
	if parentAssetID == "" {
		return fmt.Errorf("derivative asset creation missing parent asset id")
	}
	deriv := &derivativeContext{parentAssetID: parentAssetID, derivativeRole: derivativeRole}
	return s.recordAssetCreated(ctx, SystemActorID, "", roomID, attachment, deriv, assetCreatedMetadata{})
}

type assetCreatedMetadata struct {
	sha256               string
	pendingExpiresAt     time.Time
	needsVideoProcessing bool
}

// newAssetCreatedEvent builds the creation fact of an uploaded asset, or of a
// derivative when deriv is set.
func newAssetCreatedEvent(actorID, ownerID, roomID string, attachment *evtv1.Attachment, deriv *derivativeContext, metadata assetCreatedMetadata) *evtv1.Event {
	created := &evtv1.AssetCreatedEvent{
		Asset:                   assetFromAttachment(attachment),
		OriginalBinaryAvailable: true,
		RoomId:                  roomID,
	}
	if deriv != nil {
		created.ParentAssetId = deriv.parentAssetID
		created.DerivativeRole = deriv.derivativeRole
	} else {
		created.UserId = ownerID
	}
	if metadata.sha256 != "" {
		created.Sha256 = metadata.sha256
	}
	if !metadata.pendingExpiresAt.IsZero() {
		created.PendingExpiresAt = timestamppb.New(metadata.pendingExpiresAt)
	}
	created.NeedsVideoProcessing = metadata.needsVideoProcessing
	return newEvent(actorID, &evtv1.Event{
		Event: &evtv1.Event_AssetCreated{AssetCreated: created},
	})
}

// recordDirectUploadAsset records the pending asset of a direct upload only if
// its aggregate is empty. If an earlier or concurrent completion recorded the
// asset, it returns that creation fact. It returns ErrNotFound for a deleted
// asset, so a late retry cannot restore it. A repeated call is safe after any
// error (ADR-138).
func (s *AssetModel) recordDirectUploadAsset(ctx context.Context, ownerID, roomID string, attachment *evtv1.Attachment, metadata assetCreatedMetadata) (*evtv1.AssetCreatedEvent, error) {
	event := newAssetCreatedEvent(ownerID, ownerID, roomID, attachment, nil, metadata)
	assetID := attachment.GetId()
	agg := evtstream.AssetAggregate(assetID)
	filter := agg.AllEventsFilter()
	subject := agg.SubjectFor(event)
	// After a conflict, the second pass finds the event of the other writer.
	for range 2 {
		tail, err := s.EventPublisher.LastSubjectPosition(ctx, filter)
		if err != nil {
			return nil, err
		}
		if !tail.IsZero() {
			if err := s.waitForAssets(ctx, tail); err != nil {
				return nil, err
			}
			created, ok := s.AssetCreation(assetID)
			if !ok {
				return nil, ErrNotFound
			}
			return created, nil
		}
		seq, err := s.EventPublisher.AppendAt(ctx, subject, event, events.ExpectFilterSeq(filter, 0))
		if errors.Is(err, events.ErrConflict) {
			continue
		}
		if err != nil {
			return nil, fmt.Errorf("publish asset creation event: %w", err)
		}
		if err := s.waitForAssets(ctx, events.SubjectPosition(subject, seq)); err != nil {
			return nil, err
		}
		return event.GetAssetCreated(), nil
	}
	return nil, fmt.Errorf("publish asset creation event: %w", events.ErrConflict)
}

func (s *AssetModel) recordAssetCreated(ctx context.Context, actorID, ownerID, roomID string, attachment *evtv1.Attachment, deriv *derivativeContext, metadata assetCreatedMetadata) error {
	event := newAssetCreatedEvent(actorID, ownerID, roomID, attachment, deriv, metadata)
	if err := s.appendAssetEventEventually(ctx, attachment.GetId(), event); err != nil {
		if errors.Is(err, errAssetEventCommitted) {
			return nil
		}
		committed, confirmErr := s.assetEventCommitted(ctx, attachment.GetId(), event)
		if confirmErr != nil {
			return errors.Join(
				fmt.Errorf("publish asset creation event: %w", err),
				fmt.Errorf("%w: %v", ErrAssetCommitUnknown, confirmErr),
			)
		}
		if committed {
			return nil
		}
		return fmt.Errorf("publish asset creation event: %w", err)
	}
	return nil
}

// DeleteVideoDerivativesForAttachment deletes generated thumbnail/variant
// binaries for a processed video attachment and emits AssetDeletedEvent for
// each derivative. The durable processing manifest remains in EVT for
// audit/replay; deletion makes future signed URLs resolve to 404.
func (s *AssetModel) DeleteVideoDerivativesForAttachment(ctx context.Context, actorID string, attachmentID string) {
	manifest, ok := s.VideoAttachmentManifest(attachmentID)
	if !ok || manifest == nil || manifest.Succeeded == nil {
		return
	}
	video := manifest.Succeeded.GetVideo()
	if video == nil {
		return
	}
	deleteDerivative := func(id string) {
		if id == "" {
			return
		}
		declared, ok := s.AssetCreation(id)
		if !ok {
			return
		}
		att := attachmentFromAsset(declared.GetAsset())
		if err := s.DeleteAsset(ctx, actorID, id); err != nil {
			s.logger.Warn("Failed to publish derivative asset deletion event",
				"attachment_id", id,
				"origin_attachment_id", attachmentID,
				"error", err)
			return
		}
		if err := s.mediaModel.DeleteAttachmentFromStorage(ctx, att); err != nil {
			s.logger.Warn("Failed to delete video derivative binary",
				"attachment_id", att.GetId(),
				"origin_attachment_id", attachmentID,
				"error", err)
		}
	}
	deleteDerivative(video.GetThumbnailAssetId())
	for _, variant := range video.Variants {
		deleteDerivative(variant.GetAssetId())
	}
	for _, assetID := range hlsDerivativeAssetIDs(video.GetHls()) {
		deleteDerivative(assetID)
	}
}

// DeleteMessageOwnedAssetsForUser removes every currently projected
// message-owned asset for userID, including derivative children such as video
// thumbnails and variants. AssetDeletedEvent is appended before the backing
// bytes are removed so serving paths stop resolving the asset even if storage
// cleanup is slow or partially fails.
func (s *AssetModel) DeleteMessageOwnedAssetsForUser(ctx context.Context, actorID, userID string) int {
	owned := s.MessageAssetsByAuthor(userID)
	deleted := 0
	seen := make(map[string]struct{})
	type deletionTarget struct {
		assetID    string
		roomID     string
		attachment *evtv1.Attachment
	}
	var targets []deletionTarget

	for _, ref := range owned {
		subtree := s.AssetSubtreeIDs(ref.AssetID)
		for _, assetID := range slices.Backward(subtree) {
			if assetID == "" {
				continue
			}
			if _, ok := seen[assetID]; ok {
				continue
			}
			seen[assetID] = struct{}{}

			declared, ok := s.AssetCreation(assetID)
			if !ok || declared == nil {
				continue
			}
			roomID := assetCreatedRoomID(declared)
			if roomID == "" {
				roomID = ref.RoomID
			}
			if roomID == "" {
				continue
			}
			targets = append(targets, deletionTarget{
				assetID:    assetID,
				roomID:     roomID,
				attachment: attachmentFromAsset(declared.GetAsset()),
			})
		}
	}

	for _, target := range targets {
		if err := s.recordAssetDeleted(ctx, actorID, target.roomID, target.assetID, true); err != nil {
			s.logger.Warn("Failed to publish asset deletion event during user asset cleanup",
				"asset_id", target.assetID,
				"room_id", target.roomID,
				"user_id", userID,
				"error", err)
			continue
		}
		if target.attachment != nil && s.config.DeletionGraceDays == 0 {
			if err := s.mediaModel.DeleteAttachmentFromStorage(ctx, target.attachment); err != nil {
				s.logger.Warn("Failed to delete attachment during user asset cleanup",
					"asset_id", target.assetID,
					"room_id", target.roomID,
					"user_id", userID,
					"error", err)
			}
		}
		deleted++
	}
	return deleted
}

// ScheduleVideoProcessingForMessageAttachment durably enqueues processing for
// a message-owned video asset. Runtime-unit workers consume the resulting
// AssetProcessingStartedEvent from a shared JetStream consumer.
func (s *AssetModel) ScheduleVideoProcessingForMessageAttachment(ctx context.Context, actorID string, roomID, messageEventID string, attachment *evtv1.Attachment) error {
	if roomID == "" || messageEventID == "" || attachment == nil || attachment.GetId() == "" {
		return fmt.Errorf("video processing missing room, message, or attachment")
	}
	if manifest, ok := s.VideoAttachmentManifest(attachment.GetId()); ok && manifest != nil {
		if manifest.Succeeded != nil || manifest.Failed != nil {
			return nil
		}
	}
	if s.attachmentBinaryStatus(ctx, attachment) == AttachmentBinaryMissing {
		return s.RecordAssetProcessingFailed(ctx, actorID, roomID, messageEventID, attachment.GetId(), evtv1.AssetProcessingFailureCode_ASSET_PROCESSING_FAILURE_CODE_SOURCE_MISSING)
	}
	return s.RecordAssetProcessingStarted(ctx, actorID, roomID, messageEventID, attachment.GetId())
}

// RecordAssetProcessingStarted appends a durable AssetProcessingStartedEvent.
func (s *AssetModel) RecordAssetProcessingStarted(ctx context.Context, actorID string, roomID, messageEventID, assetID string) error {
	if roomID == "" || assetID == "" {
		return fmt.Errorf("asset processing started missing room or asset id")
	}
	event := newEvent(actorID, &evtv1.Event{
		Event: &evtv1.Event_AssetProcessingStarted{
			AssetProcessingStarted: &evtv1.AssetProcessingStartedEvent{
				AssetId:        assetID,
				MessageEventId: messageEventID,
			},
		},
	})
	return s.PublishAssetProcessing(ctx, roomID, event)
}

// RecoverUnmanifestedVideoAttachments backfills durable queue markers for
// message attachments committed by versions that scheduled processing only
// after the message append. New message writes commit the marker atomically.
func (s *AssetModel) RecoverUnmanifestedVideoAttachments(ctx context.Context) {
	for _, req := range s.UnmanifestedVideoAttachments() {
		if req.Attachment == nil {
			continue
		}
		if manifest, ok := s.VideoAttachmentManifest(req.Attachment.GetId()); ok && manifest != nil && manifest.Started != nil {
			// Existing Started facts are already visible to the durable consumer.
			// Only backfill the pre-queue crash gap where no marker exists at all.
			continue
		}
		if err := s.ScheduleVideoProcessingForMessageAttachment(ctx, SystemActorID, req.RoomID, req.MessageEventID, req.Attachment); err != nil {
			s.logger.Warn("Failed to recover video processing", "attachment_id", req.Attachment.GetId(), "error", err)
		}
	}
}

func (s *AssetModel) UnmanifestedVideoAttachments() []VideoProcessingRequest {
	var out []VideoProcessingRequest
	for _, owner := range s.MessageAssetOwners() {
		if owner.RoomID == "" || owner.MessageEventID == "" || owner.AssetID == "" {
			continue
		}
		if s.MessageTombstoned(owner.MessageEventID) {
			continue
		}
		declared, ok := s.AssetCreation(owner.AssetID)
		if !ok || declared == nil {
			continue
		}
		asset := declared.GetAsset()
		if asset == nil {
			continue
		}
		manifest, hasManifest := s.VideoAttachmentManifest(owner.AssetID)
		if hasManifest && manifest != nil && (manifest.Succeeded != nil || manifest.Failed != nil) {
			continue
		}
		contentType := asset.GetContentType()
		// Images share their MIME type with still files. Only recover a conversion
		// requested at upload or already started by an earlier server.
		animation := AnimationContentType(contentType) && (declared.GetNeedsVideoProcessing() || (manifest != nil && manifest.Started != nil))
		if !strings.HasPrefix(contentType, "video/") && !animation {
			continue
		}
		out = append(out, VideoProcessingRequest{
			RoomID:         owner.RoomID,
			MessageEventID: owner.MessageEventID,
			Attachment:     attachmentFromAsset(asset),
		})
	}
	return out
}

// PublishAssetProcessing appends a durable asset-processing event to EVT.
// Refuses events with an empty ActorId; every asset lifecycle event must be
// attributable to a user or SystemActorID.
func (s *AssetModel) PublishAssetProcessing(ctx context.Context, roomID string, event *evtv1.Event) error {
	if err := s.publishAssetProcessing(ctx, roomID, event); err != nil {
		if errors.Is(err, ErrAssetLifecycleSkipped) {
			return nil
		}
		return fmt.Errorf("publish asset processing event: %w", err)
	}
	return nil
}

func (s *AssetModel) publishAssetProcessing(ctx context.Context, roomID string, event *evtv1.Event) error {
	if roomID == "" {
		return fmt.Errorf("asset processing event missing room id")
	}
	if event.GetActorId() == "" {
		return fmt.Errorf("asset processing event missing actor id (use SystemActorID for non-user paths)")
	}
	assetID := assetIDOfLifecycleEvent(event)
	if assetID == "" {
		return fmt.Errorf("asset processing event missing asset id")
	}
	if assetRoomID, ok := s.AssetRoomID(assetID); ok && assetRoomID != roomID {
		return fmt.Errorf("asset processing event room mismatch: asset room %s, event room %s", assetRoomID, roomID)
	}
	if err := s.appendAssetProcessingEvent(ctx, assetID, event); err != nil {
		return err
	}
	return nil
}

// RecordAssetProcessed builds and publishes a durable processed-video
// manifest for an original video attachment. If the terminal manifest is
// skipped because another terminal/deleted state already won, it makes a
// bounded best-effort attempt to tombstone and storage-clean the unused output.
func (s *AssetModel) RecordAssetProcessed(ctx context.Context, actorID string, roomID, messageEventID, attachmentID string, durationMs int64, width, height int32, thumbnail *evtv1.Attachment, variants []*runtimestatev1.VideoVariant) error {
	return s.RecordAssetProcessedWithHLS(ctx, actorID, roomID, messageEventID, attachmentID, durationMs, width, height, thumbnail, variants, nil)
}

// RecordAssetProcessedWithHLS publishes a terminal video manifest containing
// the compatibility MP4 renditions and, when generated, one HLS generation.
func (s *AssetModel) RecordAssetProcessedWithHLS(ctx context.Context, actorID string, roomID, messageEventID, attachmentID string, durationMs int64, width, height int32, thumbnail *evtv1.Attachment, variants []*runtimestatev1.VideoVariant, hls *evtv1.AssetProcessedHLS) error {
	thumbnailAssetID := ""
	if thumbnail != nil {
		thumbnailAssetID = thumbnail.GetId()
	}
	assetVariants := make([]*evtv1.AssetVideoVariant, 0, len(variants))
	for _, variant := range variants {
		if variant == nil || variant.GetAttachment() == nil {
			continue
		}
		assetVariants = append(assetVariants, &evtv1.AssetVideoVariant{
			Quality: variant.GetQuality(),
			AssetId: variant.GetAttachment().GetId(),
		})
	}
	event := newEvent(actorID, &evtv1.Event{
		Event: &evtv1.Event_AssetProcessingSucceeded{
			AssetProcessingSucceeded: &evtv1.AssetProcessingSucceededEvent{
				AssetId:        attachmentID,
				MessageEventId: messageEventID,
				Video: &evtv1.AssetProcessedVideo{
					DurationMs:       durationMs,
					Width:            width,
					Height:           height,
					ThumbnailAssetId: thumbnailAssetID,
					Variants:         assetVariants,
					Hls:              hls,
				},
			},
		},
	})
	if err := s.publishAssetProcessing(ctx, roomID, event); err != nil {
		if errors.Is(err, ErrAssetLifecycleSkipped) {
			cleanupCtx, cleanupCancel := context.WithTimeout(context.WithoutCancel(ctx), assetCommitCheckTimeout)
			s.cleanupVideoDerivativeOutputs(cleanupCtx, actorID, roomID, attachmentID, thumbnail, variants, hls)
			cleanupCancel()
			return nil
		}
		if errors.Is(err, errAssetEventCommitted) {
			return nil
		}
		committed, confirmErr := s.assetEventCommitted(ctx, attachmentID, event)
		if confirmErr != nil {
			return errors.Join(
				fmt.Errorf("publish asset processing event: %w", err),
				fmt.Errorf("%w: %v", ErrAssetCommitUnknown, confirmErr),
			)
		}
		if committed {
			return nil
		}
		return fmt.Errorf("publish asset processing event: %w", err)
	}
	return nil
}

func (s *AssetModel) assetEventCommitted(ctx context.Context, assetID string, event *evtv1.Event) (bool, error) {
	confirmCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), assetCommitCheckTimeout)
	defer cancel()
	eventType := evtstream.EventTypeOf(event)
	if eventType == "" {
		return false, fmt.Errorf("resolve asset processing event type")
	}
	published, _, err := s.EventPublisher.SubjectEvents(confirmCtx, evtstream.AssetAggregate(assetID).Subject(eventType))
	if err != nil {
		return false, fmt.Errorf("read durable asset processing events: %w", err)
	}
	for _, candidate := range published {
		if candidate.GetId() == event.GetId() {
			return true, nil
		}
	}
	return false, nil
}

func (s *AssetModel) cleanupVideoDerivativeOutputs(ctx context.Context, actorID string, roomID, originAssetID string, thumbnail *evtv1.Attachment, variants []*runtimestatev1.VideoVariant, hls *evtv1.AssetProcessedHLS) {
	s.cleanupVideoDerivativeOutput(ctx, actorID, roomID, originAssetID, thumbnail)
	for _, variant := range variants {
		if variant == nil {
			continue
		}
		s.cleanupVideoDerivativeOutput(ctx, actorID, roomID, originAssetID, variant.GetAttachment())
	}
	for _, assetID := range hlsDerivativeAssetIDs(hls) {
		declared, ok := s.AssetCreation(assetID)
		if !ok || declared == nil {
			continue
		}
		s.cleanupVideoDerivativeOutput(ctx, actorID, roomID, originAssetID, attachmentFromAsset(declared.GetAsset()))
	}
}

func hlsDerivativeAssetIDs(hls *evtv1.AssetProcessedHLS) []string {
	if hls == nil {
		return nil
	}
	var ids []string
	for _, rendition := range hls.GetRenditions() {
		if rendition == nil {
			continue
		}
		for _, segment := range rendition.GetSegments() {
			if segment != nil && segment.GetAssetId() != "" {
				ids = append(ids, segment.GetAssetId())
			}
		}
	}
	return ids
}

func (s *AssetModel) cleanupVideoDerivativeOutput(ctx context.Context, actorID string, fallbackRoomID, originAssetID string, attachment *evtv1.Attachment) {
	if attachment == nil || attachment.GetId() == "" {
		return
	}
	assetID := attachment.GetId()
	roomID := fallbackRoomID
	if projectedRoomID, ok := s.AssetRoomID(assetID); ok && projectedRoomID != "" {
		roomID = projectedRoomID
	}
	if roomID != "" {
		if err := s.RecordAssetDeleted(ctx, actorID, roomID, assetID); err != nil {
			s.logger.Warn("Failed to publish derivative asset deletion event after skipped video manifest",
				"attachment_id", assetID,
				"origin_attachment_id", originAssetID,
				"error", err)
			return
		}
	}
	if err := s.mediaModel.DeleteAttachmentFromStorage(ctx, attachment); err != nil {
		s.logger.Warn("Failed to delete derivative binary after skipped video manifest",
			"attachment_id", assetID,
			"origin_attachment_id", originAssetID,
			"error", err)
	}
}

// DeleteAsset appends an AssetDeletedEvent for a projected asset.
func (s *AssetModel) DeleteAsset(ctx context.Context, actorID, assetID string) error {
	roomID, ok := s.AssetRoomID(assetID)
	if !ok {
		return fmt.Errorf("asset deletion missing room scope")
	}
	return s.RecordAssetDeleted(ctx, actorID, roomID, assetID)
}

// RecordAssetDeleted appends a durable AssetDeletedEvent in the asset aggregate.
func (s *AssetModel) RecordAssetDeleted(ctx context.Context, actorID string, roomID, assetID string) error {
	return s.recordAssetDeleted(ctx, actorID, roomID, assetID, false)
}
func (s *AssetModel) recordAssetDeleted(ctx context.Context, actorID string, roomID, assetID string, messageOwned bool) error {
	if roomID == "" || assetID == "" {
		return fmt.Errorf("asset deletion missing room or asset id")
	}
	if actorID == "" {
		return fmt.Errorf("asset deletion missing actor id (use SystemActorID for non-user paths)")
	}
	event := newEvent(actorID, &evtv1.Event{
		Event: &evtv1.Event_AssetDeleted{
			AssetDeleted: &evtv1.AssetDeletedEvent{AssetId: assetID},
		},
	})
	if messageOwned {
		event.GetAssetDeleted().EraseAt = s.erasureDeadline()
	}
	_, err := retryOnConflict(ctx, "delete asset", nil, func(int) (struct{}, error) {
		agg := evtstream.AssetAggregate(assetID)
		filter := agg.AllEventsFilter()
		tail, err := s.EventPublisher.LastSubjectPosition(ctx, filter)
		if err != nil {
			return struct{}{}, fmt.Errorf("read asset deletion OCC tail: %w", err)
		}
		if !tail.IsZero() {
			if err := s.waitForAssets(ctx, tail); err != nil {
				return struct{}{}, err
			}
		}
		if s.AssetDeleted(assetID) {
			return struct{}{}, nil
		}
		seq, err := s.EventPublisher.AppendAt(ctx, agg.SubjectFor(event), event, events.ExpectFilterSeq(filter, tail.Seq))
		if err != nil {
			return struct{}{}, fmt.Errorf("publish asset deletion event: %w", err)
		}
		if err := s.waitForAssets(ctx, events.SubjectPosition(agg.SubjectFor(event), seq)); err != nil {
			return struct{}{}, errors.Join(errAssetEventCommitted, err)
		}
		return struct{}{}, nil
	})
	return err
}

func (s *AssetModel) validateAssetAttachment(assetID, actorID, roomID, messageEventID string, now time.Time) error {
	state := s.AssetState(assetID)
	if state.Deleted || state.Creation == nil || state.Creation.GetAsset() == nil {
		return ErrAssetNotAttachable
	}
	if state.Creation.GetRoomId() != roomID {
		return ErrAssetNotAttachable
	}
	if state.Creation.GetUserId() != actorID {
		return ErrAssetNotAttachable
	}
	if expiresAt := state.Creation.GetPendingExpiresAt(); expiresAt != nil && !expiresAt.AsTime().After(now) {
		return ErrAssetNotAttachable
	}
	owner, attached := s.assetMessageAttachment(assetID)
	if !attached {
		return nil
	}
	if messageEventID != "" && owner.roomID == roomID && owner.messageEventID == messageEventID && owner.authorID == actorID {
		return nil
	}
	return ErrAssetNotAttachable
}

func (s *AssetModel) assetMessageAttachment(assetID string) (assetMessageRef, bool) {
	if s == nil || s.assets.Projection() == nil {
		return assetMessageRef{}, false
	}
	return s.assets.Projection().assetMessageAttachment(assetID)
}

// MessageOwnsAsset waits for the complete asset aggregate and verifies the
// durable attachment before a message path touches derivatives or backing storage.
func (s *AssetModel) MessageOwnsAsset(ctx context.Context, roomID, messageEventID, assetID string) (bool, error) {
	filter := evtstream.AssetAggregate(assetID).AllEventsFilter()
	tail, err := s.EventPublisher.LastSubjectPosition(ctx, filter)
	if err != nil {
		return false, err
	}
	if !tail.IsZero() {
		if err := s.waitForAssets(ctx, tail); err != nil {
			return false, err
		}
	}
	owner, ok := s.assetMessageAttachment(assetID)
	return ok && owner.roomID == roomID && owner.messageEventID == messageEventID, nil
}

// RecordMessageAssetDeleted appends a tombstone only while the durable asset
// attachment still names the supplied room and message.
func (s *AssetModel) RecordMessageAssetDeleted(ctx context.Context, actorID, roomID, messageEventID, assetID string) (bool, error) {
	event := newEvent(actorID, &evtv1.Event{Event: &evtv1.Event_AssetDeleted{
		AssetDeleted: &evtv1.AssetDeletedEvent{AssetId: assetID},
	}})
	event.GetAssetDeleted().EraseAt = s.erasureDeadline()
	return retryOnConflict(ctx, "delete message asset", nil, func(int) (bool, error) {
		agg := evtstream.AssetAggregate(assetID)
		filter := agg.AllEventsFilter()
		tail, err := s.EventPublisher.LastSubjectPosition(ctx, filter)
		if err != nil {
			return false, err
		}
		if !tail.IsZero() {
			if err := s.waitForAssets(ctx, tail); err != nil {
				return false, err
			}
		}
		owner, ok := s.assetMessageAttachment(assetID)
		if !ok || owner.roomID != roomID || owner.messageEventID != messageEventID {
			return false, nil
		}
		if s.AssetDeleted(assetID) {
			return true, nil
		}
		seq, err := s.EventPublisher.AppendAt(ctx, agg.SubjectFor(event), event, events.ExpectFilterSeq(filter, tail.Seq))
		if err != nil {
			return false, err
		}
		if err := s.waitForAssets(ctx, events.SubjectPosition(agg.SubjectFor(event), seq)); err != nil {
			return true, errors.Join(errAssetEventCommitted, err)
		}
		return true, nil
	})
}

// RecordExpiredPendingAssetDeleted atomically rechecks that an expired upload
// remains unattached before tombstoning it.
func (s *AssetModel) RecordExpiredPendingAssetDeleted(ctx context.Context, roomID, assetID string, now time.Time) (bool, error) {
	event := newEvent(SystemActorID, &evtv1.Event{Event: &evtv1.Event_AssetDeleted{
		AssetDeleted: &evtv1.AssetDeletedEvent{AssetId: assetID},
	}})
	return retryOnConflict(ctx, "delete expired pending asset", nil, func(int) (bool, error) {
		agg := evtstream.AssetAggregate(assetID)
		filter := agg.AllEventsFilter()
		tail, err := s.EventPublisher.LastSubjectPosition(ctx, filter)
		if err != nil {
			return false, err
		}
		if !tail.IsZero() {
			if err := s.waitForAssets(ctx, tail); err != nil {
				return false, err
			}
		}
		state := s.AssetState(assetID)
		expiresAt := (*timestamppb.Timestamp)(nil)
		if state.Creation != nil {
			expiresAt = state.Creation.GetPendingExpiresAt()
		}
		_, attached := s.assetMessageAttachment(assetID)
		if state.Deleted || state.Creation == nil || state.Creation.GetRoomId() != roomID || attached || expiresAt == nil || expiresAt.AsTime().After(now) {
			return false, nil
		}
		seq, err := s.EventPublisher.AppendAt(ctx, agg.SubjectFor(event), event, events.ExpectFilterSeq(filter, tail.Seq))
		if err != nil {
			return false, err
		}
		if err := s.waitForAssets(ctx, events.SubjectPosition(agg.SubjectFor(event), seq)); err != nil {
			return true, errors.Join(errAssetEventCommitted, err)
		}
		return true, nil
	})
}

func (s *AssetModel) appendAssetEventEventually(ctx context.Context, assetID string, event *evtv1.Event) error {
	if assetID == "" {
		return fmt.Errorf("asset event missing asset id")
	}
	subject := evtstream.AssetAggregate(assetID).SubjectFor(event)
	seq, err := s.EventPublisher.AppendEventually(ctx, subject, event)
	if err != nil {
		return err
	}
	pos := events.SubjectPosition(subject, seq)
	if err := s.waitForAssets(ctx, pos); err != nil {
		return errors.Join(errAssetEventCommitted, err)
	}
	return nil
}

func (s *AssetModel) appendAssetProcessingEvent(ctx context.Context, assetID string, event *evtv1.Event) error {
	if assetID == "" {
		return fmt.Errorf("asset event missing asset id")
	}
	for range 5 {
		agg := evtstream.AssetAggregate(assetID)
		filter := agg.AllEventsFilter()
		tail, err := s.EventPublisher.LastSubjectPosition(ctx, filter)
		if err != nil {
			return err
		}
		if !tail.IsZero() {
			if err := s.waitForAssets(ctx, tail); err != nil {
				return err
			}
		}
		if !s.shouldAppendAssetProcessingEvent(assetID, event) {
			return ErrAssetLifecycleSkipped
		}
		subject := agg.SubjectFor(event)
		seq, err := s.EventPublisher.AppendAt(ctx, subject, event, events.ExpectFilterSeq(filter, tail.Seq))
		if err == nil {
			if err := s.waitForAssets(ctx, events.SubjectPosition(subject, seq)); err != nil {
				return errors.Join(errAssetEventCommitted, err)
			}
			return nil
		}
		if !errors.Is(err, events.ErrConflict) {
			return err
		}
	}
	return fmt.Errorf("append asset processing event after retries: %w", events.ErrConflict)
}

// assetRecorded reports whether EVT has any fact of the asset, including a
// deleted asset. It reads the stream, so it does not depend on the projection.
func (s *AssetModel) assetRecorded(ctx context.Context, assetID string) (bool, error) {
	tail, err := s.EventPublisher.LastSubjectPosition(ctx, evtstream.AssetAggregate(assetID).AllEventsFilter())
	return err == nil && !tail.IsZero(), err
}

func (s *AssetModel) waitForAssets(ctx context.Context, pos events.StreamPosition) error {
	if s == nil {
		return fmt.Errorf("asset model is not initialized")
	}
	if s.waitForAssetsOverride != nil {
		return s.waitForAssetsOverride(ctx, pos)
	}
	if s.assets.Projector() == nil {
		return fmt.Errorf("asset projector is not initialized")
	}
	return waitForPositionAll(ctx, pos, waitForProjection("assets", s.assets.Projector()))
}

func (s *AssetModel) waitForAssetsCurrent(ctx context.Context) error {
	if s == nil || s.assets.Projector() == nil {
		return fmt.Errorf("asset projector is not initialized")
	}
	return waitForCurrentAll(ctx, waitForProjection("assets", s.assets.Projector()))
}

func (s *AssetModel) AssetCreation(assetID string) (*evtv1.AssetCreatedEvent, bool) {
	if s == nil || s.assets.Projection() == nil {
		return nil, false
	}
	return s.assets.Projection().AssetCreation(assetID)
}

func (s *AssetModel) AssetRoomID(assetID string) (string, bool) {
	if s == nil || s.assets.Projection() == nil {
		return "", false
	}
	return s.assets.Projection().AssetRoomID(assetID)
}

func (s *AssetModel) VideoAttachmentManifest(assetID string) (*VideoAttachmentManifest, bool) {
	if s == nil || s.assets.Projection() == nil {
		return nil, false
	}
	return s.assets.Projection().VideoAttachmentManifest(assetID)
}

func (s *AssetModel) AssetDeleted(assetID string) bool {
	return s != nil && s.assets.Projection() != nil && s.assets.Projection().AssetDeleted(assetID)
}

func (s *AssetModel) PendingExpiredAssets(now time.Time) []*evtv1.AssetCreatedEvent {
	if s == nil || s.assets.Projection() == nil {
		return nil
	}
	return s.assets.Projection().PendingExpiredAssets(now)
}

func (s *AssetModel) AssetSubtreeIDs(assetID string) []string {
	if s == nil || s.assets.Projection() == nil {
		return nil
	}
	return s.assets.Projection().AssetSubtreeIDs(assetID)
}

func (s *AssetModel) MessageAssetsByAuthor(userID string) []MessageAssetRef {
	if s == nil || s.assets.Projection() == nil {
		return nil
	}
	return s.assets.Projection().MessageAssetsByAuthor(userID)
}

func (s *AssetModel) MessageAssetOwners() []MessageAssetRef {
	if s == nil || s.assets.Projection() == nil {
		return nil
	}
	return s.assets.Projection().MessageAssetOwners()
}

func (s *AssetModel) AssetState(assetID string) AssetState {
	if s == nil || s.assets.Projection() == nil {
		return AssetState{}
	}
	return s.assets.Projection().AssetState(assetID)
}

func (s *AssetModel) AssetMessageOwner(assetID string) (roomID, messageEventID string, ok bool) {
	if s == nil || s.assets.Projection() == nil {
		return "", "", false
	}
	return s.assets.Projection().AssetMessageOwner(assetID)
}

func (s *AssetModel) IsPublicLinkPreviewAsset(assetID string) bool {
	return s != nil && s.assets.Projection() != nil && s.assets.Projection().IsPublicLinkPreviewAsset(assetID)
}

func (s *AssetModel) MessageTombstoned(eventID string) bool {
	return s != nil && s.ChattoCore != nil && s.roomModel.hasTimeline() && s.roomModel.messageTombstoned(eventID)
}

func (s *AssetModel) shouldAppendAssetProcessingEvent(assetID string, event *evtv1.Event) bool {
	if s.AssetDeleted(assetID) {
		return false
	}
	manifest, hasManifest := s.VideoAttachmentManifest(assetID)
	switch event.GetEvent().(type) {
	case *evtv1.Event_AssetProcessingStarted:
		return !hasManifest || manifest == nil || (manifest.Started == nil && manifest.Succeeded == nil && manifest.Failed == nil)
	case *evtv1.Event_AssetProcessingSucceeded, *evtv1.Event_AssetProcessingFailed:
		return !hasManifest || manifest == nil || (manifest.Succeeded == nil && manifest.Failed == nil)
	default:
		return true
	}
}

// RecordAssetProcessingFailed builds and publishes a durable failed
// video-processing outcome.
func (s *AssetModel) RecordAssetProcessingFailed(ctx context.Context, actorID string, roomID, messageEventID, attachmentID string, failureCode evtv1.AssetProcessingFailureCode) error {
	err := s.recordAssetProcessingFailed(ctx, actorID, roomID, messageEventID, attachmentID, failureCode)
	if errors.Is(err, ErrAssetLifecycleSkipped) {
		return nil
	}
	return err
}

func (s *AssetModel) recordAssetProcessingFailed(ctx context.Context, actorID string, roomID, messageEventID, attachmentID string, failureCode evtv1.AssetProcessingFailureCode) error {
	event := newEvent(actorID, &evtv1.Event{
		Event: &evtv1.Event_AssetProcessingFailed{
			AssetProcessingFailed: &evtv1.AssetProcessingFailedEvent{
				AssetId:        attachmentID,
				MessageEventId: messageEventID,
				FailureCode:    failureCode,
			},
		},
	})
	if err := s.publishAssetProcessing(ctx, roomID, event); err != nil {
		if errors.Is(err, ErrAssetLifecycleSkipped) {
			return ErrAssetLifecycleSkipped
		}
		if errors.Is(err, errAssetEventCommitted) {
			return nil
		}
		committed, confirmErr := s.assetEventCommitted(ctx, attachmentID, event)
		if confirmErr != nil {
			return errors.Join(
				fmt.Errorf("publish asset processing event: %w", err),
				fmt.Errorf("%w: %v", ErrAssetCommitUnknown, confirmErr),
			)
		}
		if committed {
			return nil
		}
		return fmt.Errorf("publish asset processing event: %w", err)
	}
	return nil
}
