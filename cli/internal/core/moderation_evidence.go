package core

import (
	"context"
	"errors"
	"time"

	"github.com/chattocorp/chatto/cli/internal/encryption"
	"github.com/chattocorp/chatto/cli/internal/evtstream"
	evtv1 "github.com/chattocorp/chatto/cli/internal/pb/chatto/core/evt/v1"
)

// resolveEvidence accepts only references from authenticated private reports
// after findReport or ListCases checked the reviewer and excluded self-review.
func (c *ChattoCore) resolveEvidence(ctx context.Context, sub *evtv1.ReportSubmitted, v *evtv1.ReportedVersion, versionID string) (CaseEvidence, error) {
	missing := CaseEvidence{ID: versionID, ReportedVersion: v, Unavailable: true}
	request, _, revoked, err := c.keyShredding.requestFact(ctx, sub.AuthorId)
	if err != nil {
		return missing, err
	}
	now := time.Now()
	lookup := c.messageKey
	if revoked {
		userUntil := request.GetUserKeyShreddingRequested().GetEraseAt().AsTime()
		if !now.Before(userUntil) {
			return missing, nil
		}
		lookup = c.dekResolver.retainedMessageKey(c.EventPublisher, request.GetUserKeyShreddingRequested())
	}
	current, deleted, known := c.roomModel.latestBodyReference(sub.MessageId)
	if (!known || deleted || current.BodyEventID != v.BodyEventId) && !c.roomModel.timeline.Projection().retained(v.BodyEventId) {
		return missing, nil
	}
	b, err := c.storedBody(ctx, v.BodySequence)
	if err != nil || b == nil {
		return missing, err
	}
	if b.RoomId != v.RoomId || b.EventId != sub.MessageId || b.Body.AuthorId != sub.AuthorId || b.Body.BodyEventId != v.BodyEventId {
		return missing, ErrMessageBodyCorrupt
	}
	if revoked && b.Body.GetContentKeyEpoch() <= 0 {
		return missing, nil
	}
	text, err := c.decryptMessageBodyWithKey(ctx, sub.MessageId, v.RoomId, b.Body, lookup)
	if errors.Is(err, encryption.ErrKeyNotFound) {
		return missing, nil
	}
	if err != nil {
		return missing, err
	}
	descriptions, err := c.decryptAttachmentDescriptionsWithKey(ctx, sub.MessageId, v.RoomId, b.Body, lookup)
	if errors.Is(err, encryption.ErrKeyNotFound) {
		return missing, nil
	}
	if err != nil {
		return missing, err
	}
	result := CaseEvidence{ID: versionID, ReportedVersion: v, Body: string(text)}
	for _, id := range messageBodyAttachmentIDs(b.Body) {
		owned, err := c.assetModel.MessageOwnsAsset(ctx, v.RoomId, sub.MessageId, id)
		if err != nil {
			return missing, err
		}
		if !owned {
			continue
		}
		asset, ok := c.assetModel.AssetCreation(id)
		if !ok {
			deletions, _, err := c.EventPublisher.SubjectEvents(ctx, evtstream.AssetAggregate(id).Subject(evtstream.EventAssetDeleted))
			if err != nil {
				return missing, err
			}
			if len(deletions) == 0 || !withinGrace(deletions[0].GetAssetDeleted().GetEraseAt()) {
				continue
			}
			asset, err = c.assetModel.historicalAssetCreation(ctx, id)
			if errors.Is(err, errMissingAssetCreation) {
				continue
			}
			if err != nil {
				return missing, err
			}
		}
		if asset.GetAsset().GetId() != id {
			continue
		}
		if file := attachmentFromAsset(asset.Asset); file != nil {
			result.Files = append(result.Files, EvidenceFile{Attachment: file, Description: descriptions[id]})
		}
	}
	return result, nil
}
