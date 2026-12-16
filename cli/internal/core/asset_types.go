package core

import evtv1 "github.com/chattocorp/chatto/cli/internal/pb/chatto/core/evt/v1"

type assetMessageRef struct {
	roomID         string
	messageEventID string
	authorID       string
}

// MessageAssetRef identifies the message, room, and asset in one projected
// message-to-asset ownership relationship.
type MessageAssetRef struct {
	RoomID         string
	MessageEventID string
	AssetID        string
}

// VideoAttachmentManifest is the projection's current processing state for one
// original video attachment. Started fires when processing is enqueued;
// Succeeded or Failed fires on terminal outcome.
type VideoAttachmentManifest struct {
	Started   *evtv1.AssetProcessingStartedEvent
	Succeeded *evtv1.AssetProcessingSucceededEvent
	Failed    *evtv1.AssetProcessingFailedEvent
}

// VideoProcessingRequest describes an original video or animated image attachment embedded
// in a durable MessageBodyEvent that does not yet have a projected manifest.
type VideoProcessingRequest struct {
	RoomID         string
	MessageEventID string
	Attachment     *evtv1.Attachment
}

// ownedAssetIDsFromBody returns the asset IDs a message body references,
// preferring the current asset_ids list and falling back to the legacy embedded
// attachments slice.
func ownedAssetIDsFromBody(body *evtv1.MessageBody) []string {
	if body == nil {
		return nil
	}
	if ids := body.GetAssetIds(); len(ids) > 0 {
		return ids
	}
	atts := body.GetAttachments()
	out := make([]string, 0, len(atts))
	for _, att := range atts {
		if id := att.GetId(); id != "" {
			out = append(out, id)
		}
	}
	return out
}

// messageBodyAttachmentCount returns the number of non-empty attachment
// references that a message body declares. It does not require the asset
// projection to have materialized those assets yet.
func messageBodyAttachmentCount(body *evtv1.MessageBody) int {
	if body == nil {
		return 0
	}
	if ids := body.GetAssetIds(); len(ids) > 0 {
		count := 0
		for _, id := range ids {
			if id != "" {
				count++
			}
		}
		return count
	}
	count := 0
	for _, attachment := range body.GetAttachments() {
		if attachment != nil {
			count++
		}
	}
	return count
}
