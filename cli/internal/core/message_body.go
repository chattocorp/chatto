package core

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/nats-io/nats.go/jetstream"
	"google.golang.org/protobuf/proto"

	"github.com/chattocorp/chatto/cli/internal/encryption"
	evtv1 "github.com/chattocorp/chatto/cli/internal/pb/chatto/core/evt/v1"
)

// DecryptedMessageBody is the public view of a message body with
// plaintext content. The body's encryption envelope is unwrapped by
// the resolver layer's decryptMessageBody helper.
type DecryptedMessageBody struct {
	ContentVersion string
	// MessageEventID is the canonical owner used for encryption and assets.
	MessageEventID         string
	AuthorId               string
	Body                   string
	Attachments            []*evtv1.Attachment
	AttachmentDescriptions map[string]string
	LinkPreview            *evtv1.LinkPreview
	CreatedAt              time.Time
	UpdatedAt              *time.Time
}

// GetFullMessageBody returns the decrypted message body for a message event,
// folding any subsequent edit or retract events to produce the current body.
// Returns nil if the message has been retracted or doesn't exist, or
// if the author's encryption key has been crypto-shredded.
func (c *ChattoCore) GetFullMessageBody(ctx context.Context, eventID string) (*DecryptedMessageBody, error) {
	if eventID == "" {
		return nil, nil
	}

	entry, ok := c.roomModel.timelineEntry(eventID)
	if !ok || !entry.IsMessagePost() {
		return nil, nil
	}
	body, err := c.currentMessageBody(ctx, eventID)
	if err != nil {
		return nil, err
	}
	if body == nil {
		// Retracted message: same shape as a legacy GDPR delete —
		// resolver renders "[Message unavailable]".
		return nil, nil
	}

	contentID, err := c.ResolveMessageContentID(entry.RoomID, eventID)
	if err != nil {
		return nil, nil
	}
	plaintext, err := c.decryptMessageBody(ctx, contentID, entry.RoomID, body)
	if err != nil {
		if errors.Is(err, encryption.ErrKeyNotFound) {
			return nil, nil // crypto-shredded
		}
		return nil, fmt.Errorf("failed to decrypt message body: %w", err)
	}
	descriptions, err := c.decryptAttachmentDescriptions(ctx, contentID, entry.RoomID, body)
	if err != nil {
		if errors.Is(err, encryption.ErrKeyNotFound) {
			return nil, nil
		}
		return nil, fmt.Errorf("failed to decrypt attachment descriptions: %w", err)
	}

	result := &DecryptedMessageBody{
		ContentVersion:         body.BodyEventId,
		MessageEventID:         contentID,
		AuthorId:               body.GetAuthorId(),
		Body:                   string(plaintext),
		Attachments:            c.mediaModel.MessageBodyAttachments(body),
		AttachmentDescriptions: descriptions,
		LinkPreview:            body.GetLinkPreview(),
		CreatedAt:              entry.CreatedAt,
	}
	// UpdatedAt: if EVT hydration returned a body different from the
	// original post's body, the message has been edited. The body
	// proto carries its own UpdatedAt; surface that if set, otherwise
	// derive from the most recent edit's envelope time.
	if upd := body.GetUpdatedAt(); upd != nil {
		t := upd.AsTime()
		result.UpdatedAt = &t
	}
	return result, nil
}

// decryptAttachmentDescriptions decrypts attachment-description envelopes
// without retaining plaintext in a projection. Duplicate, unsupported, or
// detached entries make the message body corrupt.
func (c *ChattoCore) decryptAttachmentDescriptions(ctx context.Context, eventID, roomID string, msg *evtv1.MessageBody) (map[string]string, error) {
	return c.decryptAttachmentDescriptionsWithKey(ctx, eventID, roomID, msg, c.messageKey)
}

func (c *ChattoCore) decryptAttachmentDescriptionsWithKey(ctx context.Context, eventID, roomID string, msg *evtv1.MessageBody, lookup messageKeyLookup) (map[string]string, error) {
	if msg == nil || len(msg.GetAttachmentDescriptions()) == 0 {
		return map[string]string{}, nil
	}
	attachmentIDs := messageBodyAttachmentIDs(msg)
	currentAssets := make(map[string]struct{}, len(attachmentIDs))
	for _, assetID := range attachmentIDs {
		currentAssets[assetID] = struct{}{}
	}
	result := make(map[string]string, len(msg.GetAttachmentDescriptions()))
	canonicalMessageEventID := c.attachmentDescriptionCanonicalEventID(eventID)
	keys := make(map[int32]*messageContentKey)
	for _, encryptedDescription := range msg.GetAttachmentDescriptions() {
		if encryptedDescription == nil {
			return nil, fmt.Errorf("%w: nil attachment description", ErrMessageBodyCorrupt)
		}
		assetID := encryptedDescription.GetAssetId()
		if _, ok := currentAssets[assetID]; !ok {
			return nil, fmt.Errorf("%w: attachment description references an absent asset", ErrMessageBodyCorrupt)
		}
		if _, duplicate := result[assetID]; duplicate {
			return nil, fmt.Errorf("%w: duplicate attachment description", ErrMessageBodyCorrupt)
		}
		if encryptedDescription.GetEncryptionVersion() != encryption.EnvelopeVersionV2 {
			return nil, fmt.Errorf("%w: unsupported attachment description encryption version %d", ErrMessageBodyCorrupt, encryptedDescription.GetEncryptionVersion())
		}
		epoch := encryptedDescription.GetContentKeyEpoch()
		if epoch <= 0 {
			return nil, fmt.Errorf("%w: missing attachment description content key epoch", ErrMessageBodyCorrupt)
		}
		contentKey := keys[epoch]
		if contentKey == nil {
			var err error
			contentKey, err = lookup(ctx, msg.AuthorId, epoch)
			if err != nil {
				return nil, err
			}
			keys[epoch] = contentKey
		}
		plaintext, err := encryption.DecryptWithContentKey(
			contentKey.key,
			encryptedDescription.GetEncryptedDescription(),
			encryptedDescription.GetEncryptionNonce(),
			attachmentDescriptionAAD(canonicalMessageEventID, msg.GetBodyEventId(), roomID, msg.GetAuthorId(), assetID, epoch),
		)
		if err != nil {
			return nil, messageBodyEnvelopeError(err)
		}
		result[assetID] = string(plaintext)
	}
	return result, nil
}

func (c *ChattoCore) attachmentDescriptionCanonicalEventID(eventID string) string {
	entry, ok := c.roomModel.timelineEntry(eventID)
	if ok && entry.EchoOfEventID != "" {
		return entry.EchoOfEventID
	}
	return eventID
}

// ResolveMessageContentID returns the canonical content owner in the given
// room. It rejects hidden echoes and invalid links. Callers must authorize the
// requested operation; resolving a link does not grant message access.
func (c *ChattoCore) ResolveMessageContentID(roomID, eventID string) (string, error) {
	entry, ok := c.roomModel.timelineEntry(eventID)
	if !ok || entry.RoomID != roomID {
		return "", ErrMessageNotFound
	}
	id, ok := c.roomModel.timeline.Projection().ContentEventID(eventID)
	if !ok {
		return "", ErrMessageNotFound
	}
	return id, nil
}

// HydrateMessagePost resolves echo attribution and mentions for a read response.
// The returned echo payload is detached from EVT. Missing originals never use old
// copied echo metadata. Envelope identity and timeline routing remain unchanged.
// MessageBodyVersion identifies the body that GetFullMessageBody reads for one
// message. Two equal values mean that the body did not change between them.
// An edit, a retraction, or a key-shredding request of the author changes the
// value. The room timeline and the content-key projections apply a
// key-shredding request independently, so the value checks both. The value is
// comparable with ==.
type MessageBodyVersion struct {
	reference TimelineBodyReference
	current   bool
}

// CurrentMessageBodyVersion returns the body version of a message from the
// room timeline and content-key projections. It does no I/O. Read it before GetFullMessageBody
// to find out later whether a body read is still current.
func (c *ChattoCore) CurrentMessageBodyVersion(eventID string) MessageBodyVersion {
	reference, retracted, known := c.roomModel.latestBodyReference(eventID)
	if !known || retracted || reference.StreamSeq == 0 || c.userModel.contentKeysShredded(reference.AuthorID) {
		return MessageBodyVersion{}
	}
	return MessageBodyVersion{reference: reference, current: true}
}

func (c *ChattoCore) HydrateMessagePost(ctx context.Context, event *evtv1.Event) (*evtv1.MessagePostedEvent, error) {
	if post := event.GetMessagePosted(); post == nil || post.GetEchoOfEventId() == "" {
		return post, nil
	}
	posts, err := c.hydrateMessagePosts(ctx, []*evtv1.Event{event})
	if err != nil {
		return nil, err
	}
	return posts[0], nil
}

// hydrateMessagePosts batches canonical metadata reads and reuses originals
// already present in the response. All cached metadata is request-local.
func (c *ChattoCore) hydrateMessagePosts(ctx context.Context, events []*evtv1.Event) ([]*evtv1.MessagePostedEvent, error) {
	originals := make(map[string]*evtv1.MessagePostedEvent)
	for _, event := range events {
		if post := event.GetMessagePosted(); post != nil && post.GetEchoOfEventId() == "" {
			originals[event.GetId()] = post
		}
	}
	posts := make([]*evtv1.MessagePostedEvent, len(events))
	owners := make([]string, len(events))
	var missing []*TimelineEntry
	seen := make(map[string]bool)
	for i, event := range events {
		post := event.GetMessagePosted()
		posts[i] = post
		if post == nil || post.GetEchoOfEventId() == "" {
			continue
		}
		posts[i] = proto.Clone(post).(*evtv1.MessagePostedEvent)
		posts[i].InReplyTo = ""
		posts[i].MentionedUserIds = nil
		posts[i].Mentions = nil
		id, err := c.ResolveMessageContentID(post.GetRoomId(), event.GetId())
		_, retracted, _ := c.roomModel.latestBodyReference(event.GetId())
		if err != nil || retracted {
			continue
		}
		owners[i] = id
		if originals[id] != nil || seen[id] {
			continue
		}
		if entry, ok := c.roomModel.timelineEntry(id); ok {
			seen[id] = true
			missing = append(missing, entry)
		}
	}
	loaded, err := c.timelineHydrator.events(ctx, missing)
	if errors.Is(err, jetstream.ErrMsgNotFound) || errors.Is(err, errTimelineEntryCorrupt) {
		// Isolate missing or invalid original metadata so one damaged record
		// cannot prevent the remaining echoes from loading.
		loaded = nil
		for _, entry := range missing {
			one, readErr := c.timelineHydrator.events(ctx, []*TimelineEntry{entry})
			if errors.Is(readErr, jetstream.ErrMsgNotFound) || errors.Is(readErr, errTimelineEntryCorrupt) {
				continue
			}
			if readErr != nil {
				return nil, readErr
			}
			loaded = append(loaded, one...)
		}
	} else if err != nil {
		return nil, err
	}
	for _, original := range loaded {
		originals[original.GetId()] = original.GetMessagePosted()
	}
	for i, owner := range owners {
		if original := originals[owner]; owner != "" && original != nil {
			posts[i].InReplyTo = original.GetInReplyTo()
			posts[i].MentionedUserIds = append([]string(nil), original.GetMentionedUserIds()...)
			posts[i].Mentions = cloneMessageMentions(original.GetMentions())
		}
	}
	return posts, nil
}

func (c *ChattoCore) currentMessageBody(ctx context.Context, eventID string) (*evtv1.MessageBody, error) {
	for range maxTimelineHydrationAttempts {
		reference, retracted, known := c.roomModel.latestBodyReference(eventID)
		if !known || retracted || reference.StreamSeq == 0 {
			return nil, nil
		}
		body, err := c.timelineHydrator.body(ctx, reference)
		if err != nil {
			if !c.roomModel.timeline.Projection().BodyReferenceCurrent(reference) {
				continue
			}
			if errors.Is(err, jetstream.ErrMsgNotFound) {
				return nil, fmt.Errorf("%w: referenced body is missing", ErrMessageBodyCorrupt)
			}
			return nil, err
		}
		if current, retracted, known := c.roomModel.latestBodyReference(eventID); known && !retracted && current == reference {
			return body, nil
		}
	}
	return nil, errTimelineReadPlanStale
}

func (c *ChattoCore) hydrateCurrentMessageBodies(ctx context.Context, references []TimelineBodyReference) ([]*evtv1.MessageBody, error) {
	if len(references) == 0 {
		return nil, nil
	}
	bodies, err := c.timelineHydrator.bodies(ctx, references)
	if err != nil {
		for _, reference := range references {
			if !c.roomModel.timeline.Projection().BodyReferenceCurrent(reference) {
				return nil, errTimelineReadPlanStale
			}
		}
		return nil, err
	}
	for _, reference := range references {
		if !c.roomModel.timeline.Projection().BodyReferenceCurrent(reference) {
			// Callers select a fresh reference set because edits can also change
			// attachment pagination. Returning a stale-plan marker prevents the
			// old selection from being reused.
			return nil, errTimelineReadPlanStale
		}
	}
	return bodies, nil
}

// GetMessageBody is a thin wrapper returning just the plaintext body
// text. Same semantics as GetFullMessageBody: retracted or crypto-
// shredded messages return empty string.
func (c *ChattoCore) GetMessageBody(ctx context.Context, eventID string) (string, error) {
	body, err := c.GetFullMessageBody(ctx, eventID)
	if err != nil {
		return "", err
	}
	if body == nil {
		return "", nil
	}
	return body.Body, nil
}

// decryptMessageBody decrypts an encrypted message body. Legacy bodies are
// decrypted directly with the author's per-user key. V2 bodies resolve the
// author's message-body DEK epoch and authenticate the event context as AAD.
// Bodies carried by MessageBodyEvent additionally bind the body event envelope
// ID into AAD so payloads cannot be replayed under a different body event.
func (c *ChattoCore) decryptMessageBody(ctx context.Context, eventID, roomID string, msg *evtv1.MessageBody) ([]byte, error) {
	return c.decryptMessageBodyWithKey(ctx, eventID, roomID, msg, c.messageKey)
}

func (c *ChattoCore) decryptMessageBodyWithKey(ctx context.Context, eventID, roomID string, msg *evtv1.MessageBody, lookup messageKeyLookup) ([]byte, error) {
	if msg.GetEncryptionVersion() >= encryption.EnvelopeVersionV2 || msg.GetContentKeyEpoch() > 0 {
		version := msg.GetEncryptionVersion()
		if version != encryption.EnvelopeVersionV2 {
			return nil, fmt.Errorf("%w: unsupported message body encryption version %d", ErrMessageBodyCorrupt, version)
		}
		epoch := msg.GetContentKeyEpoch()
		if epoch <= 0 {
			return nil, fmt.Errorf("%w: missing content key epoch for v%d message body", ErrMessageBodyCorrupt, version)
		}
		contentKey, err := lookup(ctx, msg.AuthorId, epoch)
		if err != nil {
			return nil, err
		}
		plaintext, err := encryption.DecryptWithContentKey(
			contentKey.key,
			msg.GetEncryptedBody(),
			msg.GetEncryptionNonce(),
			messageBodyAAD(eventID, msg.GetBodyEventId(), roomID, msg.GetAuthorId(), epoch),
		)
		if err != nil {
			return nil, messageBodyEnvelopeError(err)
		}
		return plaintext, nil
	}

	if c.encryption.legacyKeys == nil {
		return nil, encryption.ErrKeyNotFound
	}
	key, err := c.encryption.legacyKeys.LegacyUserKey(ctx, msg.GetAuthorId())
	if err != nil {
		return nil, fmt.Errorf("failed to get encryption key: %w", err)
	}
	if key == nil {
		return nil, encryption.ErrKeyNotFound
	}
	plaintext, err := encryption.Decrypt(key, msg.GetEncryptedBody(), msg.GetEncryptionNonce())
	if err != nil {
		return nil, messageBodyEnvelopeError(err)
	}
	return plaintext, nil
}

func messageBodyEnvelopeError(err error) error {
	if errors.Is(err, encryption.ErrDecryptionFailed) ||
		errors.Is(err, encryption.ErrInvalidNonceSize) {
		return fmt.Errorf("%w: %w", ErrMessageBodyCorrupt, err)
	}
	return err
}

type messageKeyLookup func(context.Context, string, int32) (*messageContentKey, error)

func (c *ChattoCore) messageKey(ctx context.Context, author string, epoch int32) (*messageContentKey, error) {
	event, ok, err := c.userModel.contentKeyAtEpoch(author, evtv1.UserDEKPurpose_USER_DEK_PURPOSE_MESSAGE_BODY, epoch)
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, encryption.ErrKeyNotFound
	}
	return c.unwrapMessageContentKey(ctx, event)
}
