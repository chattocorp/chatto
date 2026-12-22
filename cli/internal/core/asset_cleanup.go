package core

import (
	"context"
	"errors"
	"fmt"
	"slices"

	"github.com/chattocorp/chatto/cli/internal/evtstream"
	evtv1 "github.com/chattocorp/chatto/cli/internal/pb/chatto/core/evt/v1"
	"github.com/chattocorp/chatto/pkg/events"
	jobqueue "github.com/chattocorp/chatto/pkg/jobs"
)

// configureCleanup registers the asset cleanup job. The effect handoff
// consumer hands it asset deletion facts.
func (s *AssetModel) configureCleanup() error {
	_, err := s.newEVTEffectJob(jobTypeAssetCleanup, []string{evtstream.AssetEventTypeFilter(evtstream.EventAssetDeleted)}, s.processCleanupDelivery, jobqueue.EffectOptions{NotBefore: erasureNotBefore, MaxAttempts: jobqueue.UnlimitedAttempts, RetryDelay: assetCleanupRetryDelay})
	if err != nil {
		return fmt.Errorf("configure asset cleanup worker: %w", err)
	}
	return nil
}

func (s *AssetModel) processCleanupDelivery(ctx context.Context, delivery events.DurableDelivery) error {
	event, err := decodeDurableCoreDelivery(delivery)
	if err != nil {
		return err
	}
	deleted := event.GetAssetDeleted()
	assetID, ok := evtstream.ParseAssetSubject(delivery.Subject)
	if !ok || deleted == nil || deleted.GetAssetId() == "" || assetID != deleted.GetAssetId() {
		return events.TerminateDelivery("invalid asset deletion request", errors.New("asset deletion subject and payload do not match"))
	}
	// HLS repair consults projected child state. A worker can receive retained
	// deletion facts while the projection is still replaying at startup, so the
	// delivery itself is the barrier that makes all earlier creation facts safe
	// to read before we decide a child was already tombstoned.
	if err := s.waitForAssets(ctx, events.SubjectPosition(delivery.Subject, delivery.StreamSequence)); err != nil {
		return fmt.Errorf("wait for asset cleanup projection boundary: %w", err)
	}
	return s.cleanupDeletedAsset(ctx, &evtstream.SubjectEvent{Subject: delivery.Subject, Event: event})
}

func (s *AssetModel) cleanupDeletedAsset(ctx context.Context, subjectEvent *evtstream.SubjectEvent) error {
	event := subjectEvent.Event
	deleted := event.GetAssetDeleted()
	if deleted == nil || deleted.GetAssetId() == "" {
		return nil
	}
	aggregateAssetID, ok := evtstream.ParseAssetSubject(subjectEvent.Subject)
	if !ok || aggregateAssetID != deleted.GetAssetId() {
		return fmt.Errorf(
			"asset deletion subject %q does not match payload id %q",
			subjectEvent.Subject,
			deleted.GetAssetId(),
		)
	}
	created, err := s.historicalAssetCreation(ctx, aggregateAssetID)
	if err != nil {
		return err
	}
	if created == nil {
		return nil
	}
	if withinGrace(deleted.EraseAt) {
		return errors.New("asset erasure not due")
	}
	if err := s.reconcileDeletedAssetHLSDerivatives(ctx, event, deleted.GetAssetId()); err != nil {
		return err
	}

	if created.GetAsset().GetId() != deleted.GetAssetId() {
		return fmt.Errorf(
			"asset creation id %q does not match deletion aggregate %q",
			created.GetAsset().GetId(),
			deleted.GetAssetId(),
		)
	}
	if err := s.validateCleanupStorage(deleted.GetAssetId(), created.GetAsset()); err != nil {
		return err
	}
	attachment := attachmentFromAsset(created.GetAsset())
	if attachment == nil {
		return fmt.Errorf("asset creation %s has invalid storage metadata", deleted.GetAssetId())
	}
	if err := s.mediaModel.DeleteAttachmentFromStorage(ctx, attachment); err != nil {
		return fmt.Errorf("delete asset %s from storage: %w", deleted.GetAssetId(), err)
	}
	return nil
}

// reconcileDeletedAssetHLSDerivatives repairs mixed-version deletion. An older
// replica can read an additive HLS manifest as MP4-only and tombstone the source
// without tombstoning the HLS children. The durable cleanup consumer can still
// recover those child IDs from the source aggregate after an upgrade and append
// their deletion facts before removing the source bytes.
func (s *AssetModel) reconcileDeletedAssetHLSDerivatives(ctx context.Context, sourceEvent *evtv1.Event, sourceAssetID string) error {
	processedEvents, _, err := s.EventPublisher.SubjectEvents(
		ctx,
		evtstream.AssetAggregate(sourceAssetID).Subject(evtstream.EventAssetProcessingSucceeded),
	)
	if err != nil {
		return fmt.Errorf("read processing manifest for deleted asset %s: %w", sourceAssetID, err)
	}
	if len(processedEvents) == 0 {
		return nil
	}
	processed := processedEvents[len(processedEvents)-1].GetAssetProcessingSucceeded()
	if processed.GetAssetId() != sourceAssetID {
		return fmt.Errorf("processing manifest id %q does not match deleted asset %q", processed.GetAssetId(), sourceAssetID)
	}
	hls := processed.GetVideo().GetHls()
	if hls == nil {
		return nil
	}

	type derivativeRef struct {
		assetID string
		role    evtv1.AssetDerivativeRole
	}
	var refs []derivativeRef
	for _, rendition := range hls.GetRenditions() {
		if rendition == nil {
			continue
		}
		for _, segment := range rendition.GetSegments() {
			if segment == nil {
				continue
			}
			refs = append(refs, derivativeRef{
				assetID: segment.GetAssetId(),
				role:    evtv1.AssetDerivativeRole_ASSET_DERIVATIVE_ROLE_HLS_MEDIA_SEGMENT,
			})
		}
	}

	actorID := sourceEvent.GetActorId()
	if actorID == "" {
		actorID = SystemActorID
	}
	for _, ref := range refs {
		if ref.assetID == "" {
			continue
		}
		declared, ok := s.AssetCreation(ref.assetID)
		if !ok {
			// The child was already tombstoned by an HLS-aware replica.
			continue
		}
		if declared.GetParentAssetId() != sourceAssetID || declared.GetDerivativeRole() != ref.role {
			return fmt.Errorf("deleted asset %s has invalid HLS derivative reference %s", sourceAssetID, ref.assetID)
		}
		if err := s.DeleteAsset(ctx, actorID, ref.assetID); err != nil {
			return fmt.Errorf("tombstone HLS derivative %s of deleted asset %s: %w", ref.assetID, sourceAssetID, err)
		}
	}
	return nil
}

func (s *AssetModel) validateCleanupStorage(assetID string, asset *evtv1.AssetRecord) error {
	switch {
	case asset.GetNats() != nil:
		if asset.GetNats().GetKey() != assetID {
			return fmt.Errorf("asset %s has non-canonical NATS key %q", assetID, asset.GetNats().GetKey())
		}
	case asset.GetS3() != nil:
		if s.s3Client == nil {
			return fmt.Errorf("asset %s uses S3 but no S3 client is configured", assetID)
		}
		validKey := false
		for _, candidate := range legacyAttachmentS3KeyCandidates(assetID) {
			if asset.GetS3().GetKey() == candidate {
				validKey = true
				break
			}
		}
		if !validKey {
			return fmt.Errorf("asset %s has non-canonical S3 key %q", assetID, asset.GetS3().GetKey())
		}
		if asset.GetS3().GetBucket() != "" && asset.GetS3().GetBucket() != s.s3Client.Bucket() {
			return fmt.Errorf("asset %s has unexpected S3 bucket %q", assetID, asset.GetS3().GetBucket())
		}
	}
	return nil
}

var errMissingAssetCreation = errors.New("missing creation for deleted asset")

// historicalAssetCreation also resolves room-scoped creations from before
// asset aggregates. The projection retains the room after logical deletion.
func (s *AssetModel) historicalAssetCreation(ctx context.Context, id string) (*evtv1.AssetCreatedEvent, error) {
	facts, _, err := s.EventPublisher.SubjectEvents(ctx, evtstream.AssetAggregate(id).Subject(evtstream.EventAssetCreated))
	if err != nil {
		return nil, err
	}
	if len(facts) > 0 {
		return facts[len(facts)-1].GetAssetCreated(), nil
	}
	room, ok := s.AssetRoomID(id)
	if !ok {
		return nil, nil
	}
	facts, _, err = s.EventPublisher.SubjectEvents(ctx, evtstream.RoomAggregate(room).Subject(evtstream.EventAssetCreated))
	if err != nil {
		return nil, err
	}
	for _, fact := range slices.Backward(facts) {
		created := fact.GetAssetCreated()
		if created.GetAsset().GetId() == id {
			return created, nil
		}
	}
	return nil, fmt.Errorf("%w: %s", errMissingAssetCreation, id)
}
