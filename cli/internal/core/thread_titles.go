package core

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"golang.org/x/text/unicode/norm"
	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/chattocorp/chatto/cli/internal/encryption"
	"github.com/chattocorp/chatto/cli/internal/evtstream"
	evtv1 "github.com/chattocorp/chatto/cli/internal/pb/chatto/core/evt/v1"
	"github.com/chattocorp/chatto/pkg/events"
)

// ThreadTitleMaxLength is the largest number of code points in a thread
// title after trimming and NFC normalization.
const ThreadTitleMaxLength = 200

// normalizeThreadTitle trims a thread title and stores it in NFC form. An
// empty result means "no title". A non-empty title must contain a visible
// character and no control characters or line or paragraph separators, as
// room names (FDR-019).
func normalizeThreadTitle(title string) (string, error) {
	normalized := norm.NFC.String(strings.TrimSpace(title))
	if normalized == "" {
		return "", nil
	}
	if utf8.RuneCountInString(normalized) > ThreadTitleMaxLength {
		return "", invalidArgument(fmt.Sprintf("thread title must be %d characters or less", ThreadTitleMaxLength))
	}
	for _, ch := range normalized {
		if unicode.IsControl(ch) || unicode.Is(unicode.Zl, ch) || unicode.Is(unicode.Zp, ch) {
			return "", invalidArgument("thread title must not contain control characters or line breaks")
		}
	}
	if !HasVisibleContent(normalized) {
		return "", invalidArgument("thread title must contain at least one visible character")
	}
	return normalized, nil
}

// newThreadTitleChangedEvent builds a title fact. A non-empty title is
// encrypted with the active message-body DEK of keyOwnerID, the root author,
// whoever sets the title. Crypto-shredding the root author thus removes the
// title together with the root content. An empty title clears it.
func (c *ChattoCore) newThreadTitleChangedEvent(ctx context.Context, actorID, roomID, threadRootEventID, keyOwnerID, title string, now time.Time) (*evtv1.Event, error) {
	if keyOwnerID == "" {
		return nil, fmt.Errorf("thread title key owner is empty")
	}
	eventID := NewEventID()
	change := &evtv1.ThreadTitleChangedEvent{
		RoomId:            roomID,
		ThreadRootEventId: threadRootEventID,
		KeyOwnerId:        keyOwnerID,
	}
	if title != "" {
		contentKey, err := c.ensureActiveMessageContentKey(ctx, keyOwnerID)
		if err != nil {
			return nil, err
		}
		encrypted, err := encryption.EncryptWithContentKey(contentKey.key, []byte(title),
			encryption.ThreadTitleAAD(eventID, roomID, threadRootEventID, keyOwnerID, contentKey.epoch))
		if err != nil {
			return nil, fmt.Errorf("failed to encrypt thread title: %w", err)
		}
		change.Title = &evtv1.EncryptedThreadTitle{
			EncryptionVersion: encryption.EnvelopeVersionV2,
			ContentKeyEpoch:   contentKey.epoch,
			EncryptedTitle:    encrypted.Ciphertext,
			EncryptionNonce:   encrypted.Nonce,
		}
	}
	return newEvent(actorID, &evtv1.Event{
		Id:        eventID,
		CreatedAt: timestamppb.New(now),
		Event:     &evtv1.Event_ThreadTitleChanged{ThreadTitleChanged: change},
	}), nil
}

// decryptThreadTitle decrypts the title of one stored title fact. It returns
// encryption.ErrKeyNotFound when the key owner was crypto-shredded.
func (c *ChattoCore) decryptThreadTitle(ctx context.Context, event *evtv1.Event) (string, error) {
	change := event.GetThreadTitleChanged()
	title := change.GetTitle()
	if change == nil || title == nil {
		return "", nil
	}
	if title.GetEncryptionVersion() != encryption.EnvelopeVersionV2 {
		return "", fmt.Errorf("%w: unsupported thread title encryption version %d", ErrMessageBodyCorrupt, title.GetEncryptionVersion())
	}
	epoch := title.GetContentKeyEpoch()
	if epoch <= 0 {
		return "", fmt.Errorf("%w: missing thread title content key epoch", ErrMessageBodyCorrupt)
	}
	keyEvent, ok, err := c.userModel.contentKeyAtEpoch(change.GetKeyOwnerId(), evtv1.UserDEKPurpose_USER_DEK_PURPOSE_MESSAGE_BODY, epoch)
	if err != nil {
		return "", err
	}
	if !ok {
		return "", encryption.ErrKeyNotFound
	}
	contentKey, err := c.unwrapMessageContentKey(ctx, keyEvent)
	if err != nil {
		return "", err
	}
	plaintext, err := encryption.DecryptWithContentKey(contentKey.key, title.GetEncryptedTitle(), title.GetEncryptionNonce(),
		encryption.ThreadTitleAAD(event.GetId(), change.GetRoomId(), change.GetThreadRootEventId(), change.GetKeyOwnerId(), epoch))
	if err != nil {
		return "", messageBodyEnvelopeError(err)
	}
	return string(plaintext), nil
}

// ThreadTitle returns the current title of a thread. ok is false when the
// thread has no title, its root message was retracted, or its root author
// was crypto-shredded. Other read or decryption failures return an error.
func (c *ChattoCore) ThreadTitle(ctx context.Context, threadRootEventID string) (title string, ok bool, err error) {
	for range maxTimelineHydrationAttempts {
		ref := c.roomModel.threads.Projection().CurrentTitle(threadRootEventID)
		if ref.Seq == 0 || c.roomModel.messageTombstoned(threadRootEventID) {
			return "", false, nil
		}
		stored, err := c.eventReader.EventAt(ctx, ref.Seq)
		if err != nil {
			if c.roomModel.threads.Projection().CurrentTitle(threadRootEventID) != ref {
				continue // replaced and erased during the read
			}
			return "", false, err
		}
		if stored.Event.GetThreadTitleChanged().GetThreadRootEventId() != threadRootEventID {
			return "", false, fmt.Errorf("%w: thread title reference has another thread", ErrMessageBodyCorrupt)
		}
		title, err := c.decryptThreadTitle(ctx, stored.Event)
		if errors.Is(err, encryption.ErrKeyNotFound) {
			return "", false, nil
		}
		if err != nil {
			return "", false, err
		}
		return title, title != "", nil
	}
	return "", false, errTimelineReadPlanStale
}

// UpdateThreadTitle sets or clears the title of an existing thread. The
// title is a generic thread property in every room. A thread in a Forum room
// must keep a title. Authorization follows the edit rights for the root
// message: its author within MessageEditWindow, or effective message.manage
// (FDR-070). The command evaluates authorization and the room format again
// in each room OCC attempt.
func (c *ChattoCore) UpdateThreadTitle(ctx context.Context, actorID, roomID, threadRootEventID, title string) error {
	return c.updateThreadTitle(ctx, actorID, roomID, threadRootEventID, title, time.Now)
}

// updateThreadTitle is UpdateThreadTitle with an injectable clock for the
// edit window.
func (c *ChattoCore) updateThreadTitle(ctx context.Context, actorID, roomID, threadRootEventID, title string, now func() time.Time) error {
	if err := requireAuthenticatedActor(actorID); err != nil {
		return err
	}
	if strings.TrimSpace(roomID) == "" || strings.TrimSpace(threadRootEventID) == "" {
		return invalidArgument("room_id and thread_root_event_id are required")
	}
	title, err := normalizeThreadTitle(title)
	if err != nil {
		return err
	}
	room, err := c.FindRoomByID(ctx, roomID)
	if err != nil {
		return err
	}
	kind := KindOfRoom(room)
	agg := evtstream.RoomAggregate(roomID)
	var keyOwnerID string
	unchanged := false
	authorize := func(attemptCtx context.Context) error {
		unchanged = false
		if err := c.authorizeMessageMutation(attemptCtx, actorID, kind, roomID, threadRootEventID,
			messageMutationAuthorization{enforceEditWindow: true, requireMessageRead: true}, now()); err != nil {
			return err
		}
		entry, ok := c.roomModel.timelineEntry(threadRootEventID)
		if !ok || entry.InThreadEventID != "" || entry.EchoOfEventID != "" || !c.roomModel.threadExists(threadRootEventID) {
			return ErrMessageNotFound
		}
		keyOwnerID = c.roomModel.threadRootAuthorID(threadRootEventID)
		if keyOwnerID == "" {
			return ErrMessageNotFound
		}
		current, err := c.GetRoom(attemptCtx, kind, roomID)
		if err != nil {
			return err
		}
		if title == "" && IsForumRoom(current) {
			return invalidArgument("threads in forum rooms require a title")
		}
		existing, _, err := c.ThreadTitle(attemptCtx, threadRootEventID)
		if err != nil {
			return err
		}
		unchanged = existing == title
		return nil
	}
	_, err = retryOnConflict(ctx, "update thread title", nil, func(int) (struct{}, error) {
		guard, err := c.prepareMessageAppendAttempt(ctx, agg, authorize)
		if err != nil {
			return struct{}{}, stopRetry(err)
		}
		if unchanged {
			return struct{}{}, nil
		}
		event, err := c.newThreadTitleChangedEvent(ctx, actorID, roomID, threadRootEventID, keyOwnerID, title, now())
		if err != nil {
			return struct{}{}, stopRetry(err)
		}
		subject := agg.SubjectFor(event)
		seq, err := c.EventPublisher.AppendAt(ctx, subject, event, events.ExpectFilterSeq(guard.roomFilter, guard.roomSeq))
		if err != nil {
			return struct{}{}, err
		}
		return struct{}{}, c.roomModel.waitForThreads(ctx, events.SubjectPosition(subject, seq))
	})
	return err
}
