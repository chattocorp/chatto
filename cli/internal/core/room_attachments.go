package core

import (
	"context"
	"errors"
	"fmt"

	"github.com/chattocorp/chatto/cli/internal/encryption"
	evtv1 "github.com/chattocorp/chatto/cli/internal/pb/chatto/core/evt/v1"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/timestamppb"
)

// RoomAttachmentItem is one current attachment as it appears in a room,
// including the message anchor needed by UI surfaces that jump back to where
// the file was posted.
type RoomAttachmentItem struct {
	Attachment        *evtv1.Attachment
	Description       string
	MessageEventID    string
	ThreadRootEventID string
	CreatedAt         *timestamppb.Timestamp
}

// RoomAttachmentsResult is the return type for room-scoped attachment lists.
type RoomAttachmentsResult struct {
	Items      []*RoomAttachmentItem
	TotalCount int
	HasMore    bool
}

// ListRoomAttachmentsInput is the authorized room attachment list request.
type ListRoomAttachmentsInput struct {
	ActorID string
	RoomID  string
	Limit   int
	Offset  int
}

// MessageAttachmentsInput is the authorized current-message attachment request.
type MessageAttachmentsInput struct {
	ActorID string
	RoomID  string
	EventID string
}

// MessageAttachmentSet contains current attachments for one visible message.
type MessageAttachmentSet struct {
	EventID     string
	Attachments []*evtv1.Attachment
}

// BatchMessageAttachmentsInput is the authorized current-message attachment
// batch request.
type BatchMessageAttachmentsInput struct {
	ActorID  string
	RoomID   string
	EventIDs []string
}

// RoomAssetInput is the authorized room-scoped asset read request.
type RoomAssetInput struct {
	ActorID string
	RoomID  string
	AssetID string
}

// BatchRoomAssetsInput is the authorized room-scoped asset batch read request.
type BatchRoomAssetsInput struct {
	ActorID  string
	RoomID   string
	AssetIDs []string
}

// ListRoomAttachments returns current message-owned attachments for a room the
// actor may read.
func (c *ChattoCore) ListRoomAttachments(ctx context.Context, input ListRoomAttachmentsInput) (*RoomAttachmentsResult, error) {
	_, kind, err := c.requireRoomMessageReader(ctx, input.ActorID, input.RoomID)
	if err != nil {
		return nil, err
	}
	return c.getRoomAttachments(ctx, kind, input.RoomID, input.Limit, input.Offset, func(messageEventID string) (bool, error) {
		return c.CanReadMessage(ctx, input.ActorID, kind, input.RoomID, messageEventID)
	})
}

// GetRoomAsset returns one room-scoped asset for a room the actor may read.
// Missing, deleted, and wrong-room asset IDs return ErrNotFound.
func (c *ChattoCore) GetRoomAsset(ctx context.Context, input RoomAssetInput) (*evtv1.Attachment, error) {
	room, kind, err := c.requireRoomMessageReader(ctx, input.ActorID, input.RoomID)
	if err != nil {
		return nil, err
	}
	attachment, err := c.roomAsset(room.Id, input.AssetID)
	if err != nil {
		return nil, err
	}
	allowed, err := c.CanReadRoomAsset(ctx, input.ActorID, kind, room.Id, input.AssetID)
	if err != nil {
		return nil, err
	}
	if !allowed {
		return nil, ErrPermissionDenied
	}
	return attachment, nil
}

// BatchGetRoomAssets returns room-scoped assets for a room the actor may read
// to. Missing, deleted, and wrong-room asset IDs are omitted.
func (c *ChattoCore) BatchGetRoomAssets(ctx context.Context, input BatchRoomAssetsInput) ([]*evtv1.Attachment, error) {
	room, kind, err := c.requireRoomMessageReader(ctx, input.ActorID, input.RoomID)
	if err != nil {
		return nil, err
	}

	seen := make(map[string]struct{}, len(input.AssetIDs))
	out := make([]*evtv1.Attachment, 0, len(input.AssetIDs))
	for _, assetID := range input.AssetIDs {
		if _, ok := seen[assetID]; ok {
			continue
		}
		seen[assetID] = struct{}{}
		attachment, err := c.roomAsset(room.Id, assetID)
		if err != nil {
			if errors.Is(err, ErrNotFound) {
				continue
			}
			return nil, err
		}
		allowed, err := c.CanReadRoomAsset(ctx, input.ActorID, kind, room.Id, assetID)
		if err != nil {
			return nil, err
		}
		if !allowed {
			continue
		}
		out = append(out, attachment)
	}
	return out, nil
}

func (c *ChattoCore) roomAsset(roomID, assetID string) (*evtv1.Attachment, error) {
	if assetID == "" {
		return nil, invalidArgument("asset_id is required")
	}
	declared, ok := c.assetModel.AssetCreation(assetID)
	if !ok || declared == nil || c.assetModel.AssetDeleted(assetID) {
		return nil, ErrNotFound
	}
	assetRoomID, ok := c.assetModel.AssetRoomID(assetID)
	if !ok || assetRoomID != roomID {
		return nil, ErrNotFound
	}
	attachment := AttachmentFromAsset(declared.GetAsset())
	if attachment == nil {
		return nil, ErrNotFound
	}
	attachment.RoomId = roomID
	return attachment, nil
}

// CanReadRoomAsset reports whether an account can read one room asset. Pending
// assets without a durable message owner do not qualify for interaction-scoped
// reads. Callers must enforce current room membership.
func (c *ChattoCore) CanReadRoomAsset(ctx context.Context, actorID string, kind RoomKind, roomID, assetID string) (bool, error) {
	return c.authorization.readContentDecision(ctx, func(readCtx context.Context) (bool, error) {
		ownerRoomID, messageEventID, ok := c.AssetMessageTarget(assetID)
		if !ok {
			target, err := c.PermResolver().target(readCtx, kind, roomID, "")
			if err != nil {
				return false, err
			}
			return c.authorization.readAccessAt(readCtx, actorID, target).full(), nil
		}
		if ownerRoomID != roomID {
			return false, nil
		}
		return c.authorization.canReadMessage(readCtx, actorID, kind, roomID, messageEventID)
	})
}

// MessageAttachments returns the current attachments for one visible message in
// a room the actor may read. Retracted, hidden, wrong-room, and non-message
// event IDs return ErrMessageNotFound so callers do not learn more than the
// timeline read path would reveal.
func (c *ChattoCore) MessageAttachments(ctx context.Context, input MessageAttachmentsInput) ([]*evtv1.Attachment, error) {
	_, kind, err := c.requireMessageReader(ctx, input.ActorID, input.RoomID, input.EventID)
	if err != nil {
		return nil, err
	}
	return c.messageAttachments(ctx, kind, input.RoomID, input.EventID)
}

// BatchMessageAttachments returns current attachments for visible messages in a
// room the actor may read. Missing, retracted, hidden, wrong-room, and
// non-message event IDs are omitted.
func (c *ChattoCore) BatchMessageAttachments(ctx context.Context, input BatchMessageAttachmentsInput) ([]*MessageAttachmentSet, error) {
	_, kind, err := c.requireRoomMessageReader(ctx, input.ActorID, input.RoomID)
	if err != nil {
		return nil, err
	}

	seen := make(map[string]struct{}, len(input.EventIDs))
	out := make([]*MessageAttachmentSet, 0, len(input.EventIDs))
	for _, eventID := range input.EventIDs {
		if _, ok := seen[eventID]; ok {
			continue
		}
		seen[eventID] = struct{}{}
		allowed, err := c.CanReadMessage(ctx, input.ActorID, kind, input.RoomID, eventID)
		if err != nil {
			return nil, err
		}
		if !allowed {
			continue
		}

		attachments, err := c.messageAttachments(ctx, kind, input.RoomID, eventID)
		if err != nil {
			if errors.Is(err, ErrMessageNotFound) {
				continue
			}
			return nil, err
		}
		out = append(out, &MessageAttachmentSet{
			EventID:     eventID,
			Attachments: attachments,
		})
	}
	return out, nil
}

func (c *ChattoCore) messageAttachments(ctx context.Context, kind RoomKind, roomID, eventID string) ([]*evtv1.Attachment, error) {
	event, err := c.GetRoomEventByEventID(ctx, kind, roomID, eventID)
	if err != nil {
		return nil, err
	}
	if event == nil || event.GetMessagePosted() == nil {
		return nil, ErrMessageNotFound
	}
	body, err := c.GetFullMessageBody(ctx, eventID)
	if err != nil {
		return nil, err
	}
	if body == nil {
		return nil, ErrMessageNotFound
	}
	out := make([]*evtv1.Attachment, 0, len(body.Attachments))
	for _, attachment := range body.Attachments {
		if attachment == nil {
			continue
		}
		cloned := proto.Clone(attachment).(*evtv1.Attachment)
		cloned.RoomId = roomID
		if cloned.MessageBodyId == "" {
			cloned.MessageBodyId = eventID
		}
		out = append(out, cloned)
	}
	return out, nil
}

// GetRoomAttachments returns current message-owned attachments in newest
// message order. It includes root messages and thread replies, reads the room
// timeline projection's current attachment-message index, and preserves
// attachment order within each message.
//
// Authorization: caller must verify room membership and applicable
// applicable message-read authority before calling.
func (c *ChattoCore) GetRoomAttachments(ctx context.Context, kind RoomKind, roomID string, limit int, offset int) (*RoomAttachmentsResult, error) {
	return c.getRoomAttachments(ctx, kind, roomID, limit, offset, nil)
}

func (c *ChattoCore) getRoomAttachments(ctx context.Context, kind RoomKind, roomID string, limit int, offset int, visible func(string) (bool, error)) (*RoomAttachmentsResult, error) {
	if limit <= 0 {
		limit = 50
	}
	if offset < 0 {
		offset = 0
	}

	type selectedMessage struct {
		projectedRoomAttachmentMessage
		skip int
		take int
	}
	for range maxTimelineHydrationAttempts {
		selected := make([]selectedMessage, 0)
		totalCount := 0
		pageEnd := offset + limit
		for _, message := range c.roomModel.currentRoomAttachmentMessages(roomID) {
			if message.Entry == nil || !message.Entry.IsMessagePost() || message.AttachmentCount <= 0 {
				continue
			}
			if visible != nil {
				allowed, err := visible(message.Entry.EventID)
				if err != nil {
					return nil, err
				}
				if !allowed {
					continue
				}
			}
			start := totalCount
			end := start + message.AttachmentCount
			totalCount = end
			if end <= offset || start >= pageEnd {
				continue
			}
			skip := max(offset-start, 0)
			take := min(end, pageEnd) - (start + skip)
			selected = append(selected, selectedMessage{projectedRoomAttachmentMessage: message, skip: skip, take: take})
		}

		references := make([]TimelineBodyReference, len(selected))
		for i, message := range selected {
			references[i] = TimelineBodyReference{
				MessageEventID:  message.BodyMessageEventID,
				BodyEventID:     message.BodyEventID,
				RoomID:          message.Entry.RoomID,
				AuthorID:        message.BodyAuthorID,
				StreamSeq:       message.BodySequence,
				AttachmentCount: message.AttachmentCount,
			}
		}
		bodies, err := c.hydrateCurrentMessageBodies(ctx, references)
		if errors.Is(err, errTimelineReadPlanStale) {
			continue
		}
		if err != nil {
			return nil, err
		}
		itemCapacity := min(limit, max(totalCount-offset, 0))
		items := make([]*RoomAttachmentItem, 0, itemCapacity)
		for i, message := range selected {
			attachments := c.mediaModel.MessageBodyAttachments(bodies[i])
			if len(attachments) != message.AttachmentCount {
				return nil, fmt.Errorf("message %q attachment index changed during hydration", message.Entry.EventID)
			}
			descriptions, err := c.decryptAttachmentDescriptions(ctx, message.BodyMessageEventID, roomID, bodies[i])
			if err != nil {
				if !errors.Is(err, encryption.ErrKeyNotFound) {
					return nil, err
				}
				descriptions = map[string]string{}
			}
			for _, attachment := range attachments[message.skip : message.skip+message.take] {
				cloned := proto.Clone(attachment).(*evtv1.Attachment)
				cloned.RoomId = roomID
				if cloned.MessageBodyId == "" {
					cloned.MessageBodyId = message.BodyMessageEventID
				}
				items = append(items, &RoomAttachmentItem{
					Attachment: cloned, Description: descriptions[attachment.GetId()], MessageEventID: message.Entry.EventID,
					ThreadRootEventID: message.Entry.InThreadEventID,
					CreatedAt:         timestamppb.New(message.Entry.CreatedAt),
				})
			}
		}
		return &RoomAttachmentsResult{Items: items, TotalCount: totalCount, HasMore: offset+len(items) < totalCount}, nil
	}
	return nil, errTimelineReadPlanStale
}

func paginateCoreSlice[T any](items []T, limit int, offset int) ([]T, int, bool) {
	totalCount := len(items)
	if offset >= totalCount {
		return []T{}, totalCount, false
	}
	page := items[offset:]
	if limit > 0 && len(page) > limit {
		page = page[:limit]
	}
	return page, totalCount, offset+len(page) < totalCount
}
