package core

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/chattocorp/chatto/cli/internal/readmodel"

	"google.golang.org/protobuf/proto"

	evtv1 "github.com/chattocorp/chatto/cli/internal/pb/chatto/core/evt/v1"
)

// MessagePostInput describes one user-facing message post operation.
type MessagePostInput struct {
	// InitialUI contains the exact JSON text bound to this send.
	InitialUI               string
	ActorID                 string
	RoomID                  string
	Body                    string
	AttachmentAssetIDs      []string
	AttachmentDescriptions  []MessageAttachmentDescriptionInput
	HasPendingAttachments   bool
	VideoProcessingAssetIDs []string
	ThreadRootEventID       string
	InReplyTo               string
	AlsoSendToChannel       bool
	CreateThread            bool
	// ThreadTitle is the title of the thread that this post establishes.
	// Forum rooms require it for every root (FDR-070).
	ThreadTitle string
	LinkPreview *evtv1.LinkPreview
	// LinkPreviewToken is resolved only when a new write is needed. Exact
	// retries remain valid after the original preview token expires.
	LinkPreviewToken string
	// IdempotencyKey is an optional account-scoped caller UUID. It reserves a
	// server-generated message identity for 30 minutes without entering EVT.
	IdempotencyKey          string
	automaticThreadCreation bool
}

// MessageAttachmentDescriptionInput associates one attachment asset with
// user-provided descriptive text.
type MessageAttachmentDescriptionInput struct {
	AssetID     string
	Description string
}

// MessagePostAuthorizationInput describes the authorization preflight for a
// user-facing message post. HasAttachments covers attachments that have not yet
// been uploaded and therefore do not have asset IDs.
type MessagePostAuthorizationInput struct {
	ActorID           string
	RoomID            string
	Body              string
	HasAttachments    bool
	HasUI             bool
	ThreadRootEventID string
	InReplyTo         string
	AlsoSendToChannel bool
	CreateThread      bool
	// ThreadTitle is the raw title input. AuthorizePost validates it.
	ThreadTitle             string
	automaticThreadCreation bool
}

func authorizationInputForPost(input MessagePostInput, threadRootEventID string) MessagePostAuthorizationInput {
	return MessagePostAuthorizationInput{
		ActorID:                 input.ActorID,
		RoomID:                  input.RoomID,
		Body:                    input.Body,
		HasUI:                   input.InitialUI != "",
		HasAttachments:          input.HasPendingAttachments || len(input.AttachmentAssetIDs) > 0,
		ThreadRootEventID:       threadRootEventID,
		InReplyTo:               input.InReplyTo,
		AlsoSendToChannel:       input.AlsoSendToChannel,
		CreateThread:            input.CreateThread,
		ThreadTitle:             input.ThreadTitle,
		automaticThreadCreation: input.automaticThreadCreation,
	}
}

// MessagePostAuthorization is the resolved room context for an authorized post.
type MessagePostAuthorization struct {
	Room *readmodel.Room
	Kind RoomKind
}

// MessageUpdateInput describes one user-facing message edit operation.
type MessageUpdateInput struct {
	ActorID           string
	RoomID            string
	EventID           string
	Body              *string
	AlsoSendToChannel *bool
}

// MessageDeleteInput describes one user-facing message retraction operation.
type MessageDeleteInput struct {
	decision *caseDecision
	ActorID  string
	RoomID   string
	EventID  string
}

// MessageAttachmentDeleteInput describes removal of one attachment from a
// message body.
type MessageAttachmentDeleteInput struct {
	ActorID      string
	RoomID       string
	EventID      string
	AttachmentID string
}

// MessageAttachmentDescriptionSetInput describes one attachment-description
// replacement. An empty normalized description clears the current value.
type MessageAttachmentDescriptionSetInput struct {
	ActorID      string
	RoomID       string
	EventID      string
	AttachmentID string
	Description  string
}

// MessageLinkPreviewDeleteInput describes removal of one link preview from a
// message body.
type MessageLinkPreviewDeleteInput struct {
	ActorID string
	RoomID  string
	EventID string
	URL     string
}

// TypingIndicatorInput describes one live-only typing indicator publish.
type TypingIndicatorInput struct {
	ActorID           string
	RoomID            string
	ThreadRootEventID *string
}

// MessagePostResult is returned by MessageModel.PostMessage.
type MessagePostResult struct {
	Event *evtv1.Event
}

// MessagePostPreflight is the result of checking whether a post can proceed
// before any transport-specific attachment uploads are performed.
type MessagePostPreflight struct {
	Authorization *MessagePostAuthorization
}

// Messages returns the operation-level model for message reads/writes that
// need shared public-API authorization and response semantics.
func (c *ChattoCore) Messages() *MessageModel {
	return c.messageModel
}

// MessageModel owns user-facing message operations. Lower-level ChattoCore
// helpers still perform the event-sourced write, while this model centralizes
// authZ and post-write sync behavior for public transports.
type MessageModel struct {
	core *ChattoCore
}

// PostMessage posts a message as actorID and returns the committed event.
// Authorization: actor must be a room member and must have message.post or
// message.post-in-thread, or message.post-in-interactions with a relationship to
// the target thread. Replies also require read access. Explicit thread creation
// requires message.post. Echoing a thread reply additionally
// requires message.echo and message.post.
func (s *MessageModel) PostMessage(ctx context.Context, input MessagePostInput) (*MessagePostResult, error) {
	claim, err := s.claimMessagePost(ctx, input)
	if err != nil {
		return nil, err
	}
	if claim != nil {
		var cancel context.CancelFunc
		ctx, cancel = context.WithDeadline(ctx, claim.expiresAt)
		defer cancel()
		if event, err := s.claimedMessage(ctx, input, claim); event != nil || err != nil {
			return messagePostResult(event), err
		}
	}
	result, err := s.postMessage(ctx, input, claim)
	if err != nil && claim != nil && ctx.Err() == nil {
		// Another attempt can commit between our absence check and validation,
		// or our own publish can commit despite a lost acknowledgement. Resolve
		// that identity before treating a mutable validation failure as a reject.
		if event, readErr := s.claimedMessage(ctx, input, claim); event != nil || readErr != nil {
			return messagePostResult(event), readErr
		}
	}
	return result, err
}

func messagePostResult(event *evtv1.Event) *MessagePostResult {
	if event == nil {
		return nil
	}
	return &MessagePostResult{Event: event}
}

func (s *MessageModel) validateInitialUI(ctx context.Context, input MessagePostInput, kind RoomKind) error {
	if err := s.core.requireUIPublisher(ctx, input.ActorID, kind, input.RoomID); err != nil {
		return err
	}
	if err := s.core.limitUI(ctx, input.ActorID, ""); err != nil {
		return err
	}
	return validateUIDocument(input.InitialUI)
}

func (s *MessageModel) postMessage(ctx context.Context, input MessagePostInput, claim *messagePostClaim) (*MessagePostResult, error) {
	if input.LinkPreviewToken != "" {
		preview, err := s.core.ResolveLinkPreviewToken(ctx, input.LinkPreviewToken)
		if err != nil {
			return nil, err
		}
		input.LinkPreview = preview
	} else if input.LinkPreview != nil {
		input.LinkPreview = proto.Clone(input.LinkPreview).(*evtv1.LinkPreview)
	}
	preparedInput, err := s.applyAutomaticThreadCreation(ctx, input)
	if err != nil {
		return nil, err
	}
	input = preparedInput
	preflight, err := s.PreflightPost(ctx, input)
	if err != nil {
		return nil, err
	}
	room := preflight.Authorization.Room
	kind := preflight.Authorization.Kind

	options := make([]PostMessageOption, 0, 2)
	if input.InitialUI != "" {
		if claim == nil || !claim.uiValidated {
			if err := s.validateInitialUI(ctx, input, kind); err != nil {
				return nil, err
			}
		}
		options = append(options, func(o *postMessageOptions) { o.hasUI = true })
	}
	if claim != nil {
		options = append(options, func(options *postMessageOptions) { options.claim = claim })
	}
	descriptions, err := normalizeAttachmentDescriptionInputs(input.AttachmentAssetIDs, input.AttachmentDescriptions)
	if err != nil {
		return nil, err
	}
	if len(descriptions) > 0 {
		options = append(options, withAttachmentDescriptions(descriptions))
	}
	if videoProcessingAssetIDs := s.videoProcessingAssetIDsForPost(input); len(videoProcessingAssetIDs) > 0 {
		options = append(options, WithVideoProcessingAssets(videoProcessingAssetIDs...))
	}
	if input.CreateThread {
		options = append(options, WithThreadCreation())
	}
	threadTitle, err := normalizeThreadTitle(input.ThreadTitle)
	if err != nil {
		return nil, err
	}
	if threadTitle != "" {
		options = append(options, func(options *postMessageOptions) { options.threadTitle = threadTitle })
	}
	options = append(options, withPostMessageCommitAuthorization(func(attemptCtx context.Context, effectiveThreadRootEventID string) error {
		if input.InitialUI != "" {
			if err := s.core.requireUIPublisher(attemptCtx, input.ActorID, kind, input.RoomID); err != nil {
				return err
			}
		}
		_, err := s.AuthorizePost(attemptCtx, authorizationInputForPost(input, effectiveThreadRootEventID))
		return err
	}))

	event, err := s.core.PostMessage(ctx, kind, room.Id, input.ActorID, input.Body, input.AttachmentAssetIDs, input.ThreadRootEventID, input.InReplyTo, input.LinkPreview, input.AlsoSendToChannel, options...)
	if err != nil {
		return nil, err
	}

	// An exact retry found during OCC must never restore a cleared view.
	if input.InitialUI != "" && (claim == nil || claim.committed == nil) {
		// The message has committed. The caller reads publication availability
		// separately, including when a failed initial write needs recovery.
		if _, err := s.core.setMessageUI(ctx, input.ActorID, input.RoomID, event.GetId(), "", []UIChange{{Document: input.InitialUI}}, true); err != nil {
			s.core.logger.Warn("message committed without initial UI publication")
		}
	}
	return &MessagePostResult{Event: event}, nil
}

// SetAttachmentDescription sets or clears one description. Authorization:
// actor must be able to read the message. Authors may edit within the message
// edit window; effective message.manage bypasses the window and permits edits
// to other authors' messages.
func (s *MessageModel) SetAttachmentDescription(ctx context.Context, input MessageAttachmentDescriptionSetInput) (*evtv1.Event, RoomKind, error) {
	room, kind, err := s.core.requireMessageReader(ctx, input.ActorID, input.RoomID, input.EventID)
	if err != nil {
		return nil, KindChannel, err
	}
	if strings.TrimSpace(input.EventID) == "" {
		return nil, kind, invalidArgument("event_id is required")
	}
	if strings.TrimSpace(input.AttachmentID) == "" {
		return nil, kind, invalidArgument("attachment_id is required")
	}
	event, err := s.requireMessagePostedEvent(ctx, kind, room.Id, input.EventID)
	if err != nil {
		return nil, kind, err
	}
	description, err := normalizeAttachmentDescription(input.Description)
	if err != nil {
		return nil, kind, err
	}
	if err := s.core.SetAttachmentDescription(ctx, input.ActorID, kind, room.Id, input.EventID, input.AttachmentID, description); err != nil {
		return nil, kind, err
	}
	return event, kind, nil
}

func (s *MessageModel) applyAutomaticThreadCreation(ctx context.Context, input MessagePostInput) (MessagePostInput, error) {
	if strings.TrimSpace(input.ActorID) == "" {
		return MessagePostInput{}, ErrNotAuthenticated
	}
	if strings.TrimSpace(input.RoomID) == "" {
		return MessagePostInput{}, invalidArgument("room_id is required")
	}
	room, err := s.core.FindRoomByID(ctx, input.RoomID)
	if err != nil {
		return MessagePostInput{}, err
	}
	if KindOfRoom(room) == KindChannel &&
		EffectiveRoomThreadingMode(room) == evtv1.RoomThreadingMode_ROOM_THREADING_MODE_REQUIRED &&
		strings.TrimSpace(input.ThreadRootEventID) == "" && strings.TrimSpace(input.InReplyTo) == "" {
		input.CreateThread = true
		input.automaticThreadCreation = true
	}
	return input, nil
}

// PreflightPost checks authorization and request validity before a transport
// uploads binary attachments.
func (s *MessageModel) PreflightPost(ctx context.Context, input MessagePostInput) (*MessagePostPreflight, error) {
	authorization, err := s.AuthorizePost(ctx, authorizationInputForPost(input, input.ThreadRootEventID))
	if err != nil {
		return nil, err
	}
	if err := s.validatePostBeforeUpload(ctx, input, authorization); err != nil {
		return nil, err
	}

	return &MessagePostPreflight{
		Authorization: authorization,
	}, nil
}

func (s *MessageModel) validatePostBeforeUpload(ctx context.Context, input MessagePostInput, authorization *MessagePostAuthorization) error {
	if len(input.Body) > MaxMessageBodyLength {
		return ErrMessageTooLong
	}
	if inReplyTo := strings.TrimSpace(input.InReplyTo); inReplyTo != "" {
		targetEvent, err := s.core.GetRoomEventByEventID(ctx, authorization.Kind, authorization.Room.Id, inReplyTo)
		if err != nil {
			return fmt.Errorf("failed to get in-reply-to message: %w", err)
		}
		if targetEvent == nil {
			return invalidArgument("in_reply_to message not found in room")
		}
		targetMessage := targetEvent.GetMessagePosted()
		if targetMessage == nil {
			return invalidArgument("in_reply_to target is not a message event")
		}
	}

	if err := validateLinkPreview(input.LinkPreview); err != nil {
		return err
	}
	if err := s.core.HydrateLinkPreviewImageAsset(ctx, input.LinkPreview); err != nil {
		return err
	}
	if err := validateLinkPreview(input.LinkPreview); err != nil {
		return err
	}

	if input.ThreadRootEventID == "" {
		return nil
	}
	rootEvent, err := s.core.GetRoomEventByEventID(ctx, authorization.Kind, authorization.Room.Id, input.ThreadRootEventID)
	if err != nil {
		return fmt.Errorf("failed to get thread root message: %w", err)
	}
	if rootEvent == nil {
		return fmt.Errorf("thread root message not found: %w", ErrMessageNotFound)
	}
	rootMsg := rootEvent.GetMessagePosted()
	if rootMsg == nil {
		return invalidArgument("thread root is not a message event")
	}
	if rootMsg.InThread != "" || rootMsg.EchoOfEventId != "" {
		return invalidArgument("thread root must be a root message, not a thread reply")
	}
	return nil
}

// AuthorizePost checks the room, visibility, and permission gates for a
// user-facing message post.
func (s *MessageModel) AuthorizePost(ctx context.Context, input MessagePostAuthorizationInput) (*MessagePostAuthorization, error) {
	if strings.TrimSpace(input.ActorID) == "" {
		return nil, ErrNotAuthenticated
	}
	if strings.TrimSpace(input.RoomID) == "" {
		return nil, invalidArgument("room_id is required")
	}
	if !HasVisibleContent(input.Body) && !input.HasAttachments && !input.HasUI {
		return nil, invalidArgument("message requires text, attachments or UI")
	}
	if input.AlsoSendToChannel && strings.TrimSpace(input.ThreadRootEventID) == "" {
		return nil, invalidArgument("also_send_to_channel requires thread_root_event_id")
	}
	if input.CreateThread && strings.TrimSpace(input.ThreadRootEventID) != "" {
		return nil, invalidArgument("create_thread cannot be combined with thread_root_event_id")
	}
	threadTitle, err := normalizeThreadTitle(input.ThreadTitle)
	if err != nil {
		return nil, err
	}
	if threadTitle != "" && !input.CreateThread {
		return nil, invalidArgument("thread_title requires a post that starts a thread")
	}

	room, err := s.core.FindRoomByID(ctx, input.RoomID)
	if err != nil {
		return nil, err
	}
	kind := KindOfRoom(room)
	if room.Archived {
		return nil, ErrRoomArchived
	}

	isMember, err := s.core.RoomMembershipExists(ctx, kind, input.ActorID, room.Id)
	if err != nil {
		return nil, err
	}
	if !isMember {
		return nil, ErrNotRoomMember
	}
	if kind == KindDM {
		participants := s.core.roomModel.explicitRoomMemberIDs(room.Id)
		if len(participants) == 2 {
			for _, participantID := range participants {
				if participantID != input.ActorID && s.core.userModel.deactivated(participantID) {
					return nil, ErrPermissionDenied
				}
			}
		}
	}
	// Match the commit path's inference for replies to a thread reply or echo.
	// Attribution to a room root remains a room post unless a thread is explicit.
	if input.ThreadRootEventID == "" && input.InReplyTo != "" {
		target, err := s.core.GetRoomEventByEventID(ctx, kind, room.Id, input.InReplyTo)
		if err != nil {
			return nil, err
		}
		if posted := target.GetMessagePosted(); posted != nil {
			input.ThreadRootEventID = posted.GetInThread()
			if input.ThreadRootEventID == "" && posted.GetEchoOfEventId() != "" {
				input.ThreadRootEventID = posted.GetEchoFromThreadRootEventId()
			}
		}
	}
	if err := s.validateRoomThreadingPolicy(ctx, room, input); err != nil {
		return nil, err
	}

	if input.ThreadRootEventID != "" {
		can, err := s.core.CanReplyInThread(ctx, input.ActorID, kind, room.Id, input.ThreadRootEventID)
		if err != nil {
			return nil, err
		}
		if !can {
			return nil, ErrPermissionDenied
		}
	} else {
		can, err := s.core.CanPostMessage(ctx, input.ActorID, kind, room.Id)
		if err != nil {
			return nil, err
		}
		if !can {
			return nil, ErrPermissionDenied
		}
	}

	if input.HasAttachments {
		can, err := s.core.CanAttachFiles(ctx, input.ActorID, kind, room.Id)
		if err != nil {
			return nil, err
		}
		if !can {
			return nil, ErrPermissionDenied
		}
	}

	if input.AlsoSendToChannel {
		can, err := s.core.CanEchoMessage(ctx, input.ActorID, kind, room.Id)
		if err != nil {
			return nil, err
		}
		if !can {
			return nil, ErrPermissionDenied
		}
		can, err = s.core.CanPostMessage(ctx, input.ActorID, kind, room.Id)
		if err != nil {
			return nil, err
		}
		if !can {
			return nil, ErrPermissionDenied
		}
	}

	if kind == KindChannel && (room.GetSlowModeSeconds() > 0 || EffectiveThreadSlowModeSeconds(room) > 0) {
		bypasses, err := s.bypassesSlowMode(ctx, input.ActorID, kind, room.Id)
		if err != nil {
			return nil, err
		}
		now := time.Now()
		var nextPostAt time.Time
		if input.ThreadRootEventID != "" {
			nextPostAt = s.threadSlowModeNextPostAt(room, input.ThreadRootEventID, input.ActorID, bypasses, now)
		} else {
			nextPostAt = s.slowModeNextPostAt(room, input.ActorID, bypasses, now)
		}
		if !nextPostAt.IsZero() {
			return nil, &SlowModeActiveError{NextPostAt: nextPostAt}
		}
	}

	return &MessagePostAuthorization{Room: room, Kind: kind}, nil
}

func (s *MessageModel) validateRoomThreadingPolicy(ctx context.Context, room *readmodel.Room, input MessagePostAuthorizationInput) error {
	mode := EffectiveRoomThreadingMode(room)
	threadRootID := strings.TrimSpace(input.ThreadRootEventID)
	inReplyTo := strings.TrimSpace(input.InReplyTo)

	if IsForumRoom(room) {
		// A Forum room lists titled topics and has no room timeline for
		// echoes. Every root starts a titled thread (FDR-070).
		if input.AlsoSendToChannel {
			return fmt.Errorf("%w: channel echoes are disabled in forum rooms", ErrRoomThreadingPolicy)
		}
		if input.CreateThread && strings.TrimSpace(input.ThreadTitle) == "" {
			return invalidArgument("topics in forum rooms require a thread title")
		}
	}

	if input.automaticThreadCreation && mode != evtv1.RoomThreadingMode_ROOM_THREADING_MODE_REQUIRED {
		return fmt.Errorf("%w: threading mode changed while preparing the message", ErrRoomThreadingPolicy)
	}
	if mode == evtv1.RoomThreadingMode_ROOM_THREADING_MODE_DISABLED {
		if input.CreateThread || threadRootID != "" {
			return fmt.Errorf("%w: threads are disabled in this room", ErrRoomThreadingPolicy)
		}
		if inReplyTo != "" {
			target, err := s.core.GetRoomEventByEventID(ctx, KindOfRoom(room), room.GetId(), inReplyTo)
			if err != nil {
				return fmt.Errorf("resolve reply target for threading policy: %w", err)
			}
			if target != nil {
				if targetPost := target.GetMessagePosted(); targetPost != nil &&
					(targetPost.GetInThread() != "" || targetPost.GetEchoOfEventId() != "") {
					return fmt.Errorf("%w: thread replies are disabled in this room", ErrRoomThreadingPolicy)
				}
			}
		}
		return nil
	}
	if mode != evtv1.RoomThreadingMode_ROOM_THREADING_MODE_REQUIRED {
		return nil
	}

	if inReplyTo == "" {
		if threadRootID == "" && !input.CreateThread {
			return fmt.Errorf("%w: root messages must establish a thread in this room", ErrRoomThreadingPolicy)
		}
		return nil
	}
	target, err := s.core.GetRoomEventByEventID(ctx, KindChannel, room.GetId(), inReplyTo)
	if err != nil {
		return fmt.Errorf("resolve reply target for threading policy: %w", err)
	}
	if target == nil || target.GetMessagePosted() == nil {
		return nil // The ordinary request validator reports the precise target error.
	}
	targetPost := target.GetMessagePosted()
	targetThreadRootID := targetPost.GetInThread()
	targetIsInThread := targetThreadRootID != ""
	if targetThreadRootID == "" && targetPost.GetEchoOfEventId() != "" {
		targetThreadRootID = targetPost.GetEchoFromThreadRootEventId()
		targetIsInThread = targetThreadRootID != ""
	}
	if targetThreadRootID == "" {
		targetThreadRootID = target.GetId()
	}
	if threadRootID == "" && targetIsInThread {
		return nil // The low-level command inherits the target reply's thread.
	}
	if threadRootID != targetThreadRootID {
		return fmt.Errorf("%w: replies to root messages must be posted in that root's thread", ErrRoomThreadingPolicy)
	}
	return nil
}

func (s *MessageModel) bypassesSlowMode(ctx context.Context, actorID string, kind RoomKind, roomID string) (bool, error) {
	canManageRoom, err := s.core.PermResolver().HasRoomPermission(ctx, actorID, kind, roomID, PermRoomManage)
	if err != nil {
		return false, err
	}
	if canManageRoom {
		return true, nil
	}
	return s.core.PermResolver().HasRoomPermission(ctx, actorID, kind, roomID, PermMessageManage)
}

// slowModeNextPostAt returns a future eligibility timestamp, or zero when the
// actor is currently allowed to post. The caller supplies now so boundary
// behavior can be tested without sleeping.
func (s *MessageModel) slowModeNextPostAt(room *readmodel.Room, actorID string, bypasses bool, now time.Time) time.Time {
	if room == nil || KindOfRoom(room) != KindChannel || room.GetSlowModeSeconds() == 0 || bypasses {
		return time.Time{}
	}
	latest, ok := s.core.roomModel.latestRootPostAt(room.GetId(), actorID)
	if !ok {
		return time.Time{}
	}
	return slowModeDeadline(latest, room.GetSlowModeSeconds(), now)
}

// EffectiveThreadSlowModeSeconds preserves the interval of legacy room facts.
// New configuration facts store an explicit thread interval, including zero.
func EffectiveThreadSlowModeSeconds(room *readmodel.Room) uint32 {
	if room == nil {
		return 0
	}
	if room.ThreadSlowModeSeconds == nil {
		return room.GetSlowModeSeconds()
	}
	return room.GetThreadSlowModeSeconds()
}

func (s *MessageModel) threadSlowModeNextPostAt(room *readmodel.Room, threadID, actorID string, bypasses bool, now time.Time) time.Time {
	if room == nil || KindOfRoom(room) != KindChannel || EffectiveThreadSlowModeSeconds(room) == 0 || bypasses {
		return time.Time{}
	}
	latest, ok := s.core.roomModel.latestThreadPostAt(room.GetId(), threadID, actorID)
	if !ok {
		return time.Time{}
	}
	return slowModeDeadline(latest, EffectiveThreadSlowModeSeconds(room), now)
}

// slowModeDeadline returns zero at or after the exact cooldown boundary.
func slowModeDeadline(latest time.Time, seconds uint32, now time.Time) time.Time {
	next := latest.Add(time.Duration(seconds) * time.Second)
	if !now.Before(next) {
		return time.Time{}
	}
	return next
}

// ThreadSlowModeNextPostAt resolves the caller's deadline after the read path
// has authorized access to the room and canonical thread.
func (s *MessageModel) ThreadSlowModeNextPostAt(ctx context.Context, roomID, threadID, actorID string) (time.Time, error) {
	read, err := s.ThreadSlowModeReader(ctx, roomID, actorID)
	if err != nil {
		return time.Time{}, err
	}
	return read(threadID), nil
}

// ThreadSlowModeReader resolves configuration and exemptions once for one
// response. The caller must authorize room and thread access separately. Do
// not cache this reader across requests: settings and permissions can change.
func (s *MessageModel) ThreadSlowModeReader(ctx context.Context, roomID, actorID string) (func(string) time.Time, error) {
	room, err := s.core.roomModel.GetRoom(ctx, KindChannel, roomID)
	if err != nil {
		return nil, err
	}
	if EffectiveThreadSlowModeSeconds(room) == 0 {
		return func(string) time.Time { return time.Time{} }, nil
	}
	bypasses, err := s.bypassesSlowMode(ctx, actorID, KindOfRoom(room), roomID)
	if err != nil {
		return nil, err
	}
	now := time.Now()
	return func(threadID string) time.Time {
		return s.threadSlowModeNextPostAt(room, threadID, actorID, bypasses, now)
	}, nil
}

// UpdateMessage edits an existing message. Authorization: actor must be a room
// member and authorized to read the message. Authors may edit their own
// messages within the core edit window. Effective message.manage bypasses the
// window and permits edits to other authors' messages. A thread reply's
// room-timeline echo can be removed by the author or with effective
// message.manage. Enabling the echo is author-only and additionally requires
// message.echo and message.post.
func (s *MessageModel) UpdateMessage(ctx context.Context, input MessageUpdateInput) (*evtv1.Event, RoomKind, error) {
	room, kind, err := s.core.requireMessageReader(ctx, input.ActorID, input.RoomID, input.EventID)
	if err != nil {
		return nil, KindChannel, err
	}
	if strings.TrimSpace(input.EventID) == "" {
		return nil, kind, invalidArgument("event_id is required")
	}
	event, err := s.requireMessagePostedEvent(ctx, kind, room.Id, input.EventID)
	if err != nil {
		return nil, kind, err
	}
	if input.Body == nil && input.AlsoSendToChannel == nil {
		return nil, kind, invalidArgument("body or also_send_to_channel is required")
	}

	body, err := s.core.GetFullMessageBody(ctx, input.EventID)
	if err != nil {
		return nil, kind, err
	}
	if body == nil {
		return nil, kind, ErrMessageNotFound
	}
	if body.AuthorId != input.ActorID {
		can, err := s.core.CanManageOthersMessage(ctx, input.ActorID, kind, room.Id)
		if err != nil {
			return nil, kind, err
		}
		if !can {
			return nil, kind, ErrPermissionDenied
		}
	}

	var editOptions []EditMessageOption
	editOptions = append(editOptions, withEditMessageAuthorization())
	if input.Body == nil {
		editOptions = append(editOptions, withPreservedMessageBody())
	}
	if input.AlsoSendToChannel != nil {
		if *input.AlsoSendToChannel && body.AuthorId != input.ActorID {
			return nil, kind, ErrNotMessageAuthor
		}
		if *input.AlsoSendToChannel {
			can, err := s.core.CanEchoMessage(ctx, input.ActorID, kind, room.Id)
			if err != nil {
				return nil, kind, err
			}
			if !can {
				return nil, kind, ErrPermissionDenied
			}
			can, err = s.core.CanPostMessage(ctx, input.ActorID, kind, room.Id)
			if err != nil {
				return nil, kind, err
			}
			if !can {
				return nil, kind, ErrPermissionDenied
			}
		}
		editOptions = append(editOptions, WithMessageChannelEcho(*input.AlsoSendToChannel))
	}

	newBody := body.Body
	if input.Body != nil {
		newBody = *input.Body
	}
	if err := s.core.EditMessage(ctx, input.ActorID, kind, room.Id, input.EventID, newBody, editOptions...); err != nil {
		return nil, kind, err
	}
	return event, kind, nil
}

// DeleteMessage retracts an existing message. Authorization: actor must be a
// room member. Authors may delete their own messages; non-authors need
// message.manage.
func (s *MessageModel) DeleteMessage(ctx context.Context, input MessageDeleteInput) error {
	room, kind, err := s.core.requireRoomMember(ctx, input.ActorID, input.RoomID)
	if err != nil {
		return err
	}
	if strings.TrimSpace(input.EventID) == "" {
		return invalidArgument("event_id is required")
	}
	event, err := s.requireMessagePostedEvent(ctx, kind, room.Id, input.EventID)
	if err != nil {
		return err
	}

	authorID := messageAuthorID(event)
	if authorID != "" && authorID != input.ActorID {
		can, err := s.core.CanManageOthersMessage(ctx, input.ActorID, kind, room.Id)
		if err != nil {
			return err
		}
		if !can {
			return ErrPermissionDenied
		}
	}

	return s.core.DeleteMessage(ctx, input.ActorID, kind, room.Id, input.EventID, withCaseDecision(input.decision),
		withDeleteMessageCommitAuthorization(func(attemptCtx context.Context) error {
			return s.core.authorizeMessageMutation(attemptCtx, input.ActorID, kind, room.Id, input.EventID, messageMutationAuthorization{}, time.Now())
		}),
	)
}

// DeleteAttachment removes one attachment from a message. Authorization:
// actor must be a room member; the core partial-edit helper keeps the operation
// author-only.
func (s *MessageModel) DeleteAttachment(ctx context.Context, input MessageAttachmentDeleteInput) error {
	room, kind, err := s.core.requireRoomMember(ctx, input.ActorID, input.RoomID)
	if err != nil {
		return err
	}
	if strings.TrimSpace(input.EventID) == "" {
		return invalidArgument("event_id is required")
	}
	if strings.TrimSpace(input.AttachmentID) == "" {
		return invalidArgument("attachment_id is required")
	}
	if _, err := s.requireMessagePostedEvent(ctx, kind, room.Id, input.EventID); err != nil {
		return err
	}
	return s.core.DeleteAttachmentFromMessage(ctx, input.ActorID, kind, room.Id, input.EventID, input.AttachmentID)
}

// DeleteLinkPreview removes the selected link preview from a message.
// Authorization: actor must be a room member; the core partial-edit helper
// keeps the operation author-only.
func (s *MessageModel) DeleteLinkPreview(ctx context.Context, input MessageLinkPreviewDeleteInput) error {
	room, kind, err := s.core.requireRoomMember(ctx, input.ActorID, input.RoomID)
	if err != nil {
		return err
	}
	if strings.TrimSpace(input.EventID) == "" {
		return invalidArgument("event_id is required")
	}
	if strings.TrimSpace(input.URL) == "" {
		return invalidArgument("url is required")
	}
	if _, err := s.requireMessagePostedEvent(ctx, kind, room.Id, input.EventID); err != nil {
		return err
	}
	return s.core.DeleteLinkPreviewFromMessage(ctx, input.ActorID, kind, room.Id, input.EventID, input.URL)
}

// SendTypingIndicator publishes a live-only typing indicator. Authorization:
// actor must be a room member and must be authorized to read the destination
// timeline. There is intentionally no message-posting permission check.
func (s *MessageModel) SendTypingIndicator(ctx context.Context, input TypingIndicatorInput) error {
	var room *readmodel.Room
	var kind RoomKind
	var err error
	if input.ThreadRootEventID == nil {
		room, kind, err = s.core.requireRoomMessageReader(ctx, input.ActorID, input.RoomID)
	} else {
		room, kind, err = s.core.requireThreadMessageReader(ctx, input.ActorID, input.RoomID, *input.ThreadRootEventID)
	}
	if err != nil {
		return err
	}
	if input.ThreadRootEventID != nil && EffectiveRoomThreadingMode(room) == evtv1.RoomThreadingMode_ROOM_THREADING_MODE_DISABLED {
		return fmt.Errorf("%w: thread replies are disabled in this room", ErrRoomThreadingPolicy)
	}
	return s.core.PublishTypingIndicator(ctx, input.ActorID, kind, room.Id, input.ThreadRootEventID)
}

func (s *MessageModel) requireMessagePostedEvent(ctx context.Context, kind RoomKind, roomID, eventID string) (*evtv1.Event, error) {
	event, err := s.core.GetRoomEventByEventID(ctx, kind, roomID, eventID)
	if err != nil {
		return nil, err
	}
	if event == nil || event.GetMessagePosted() == nil {
		return nil, ErrMessageNotFound
	}
	return event, nil
}

func (s *MessageModel) videoProcessingAssetIDsForPost(input MessagePostInput) []string {
	assetIDs := make([]string, 0, len(input.VideoProcessingAssetIDs)+len(input.AttachmentAssetIDs))
	seen := make(map[string]struct{}, len(input.VideoProcessingAssetIDs)+len(input.AttachmentAssetIDs))
	add := func(assetID string) {
		if assetID == "" {
			return
		}
		if _, ok := seen[assetID]; ok {
			return
		}
		seen[assetID] = struct{}{}
		assetIDs = append(assetIDs, assetID)
	}

	// Explicit IDs are still needed for upload-byte-derived decisions such as
	// animated image conversion. Transports that only submit attachment asset IDs
	// can infer ordinary video/* assets from durable asset metadata.
	for _, assetID := range input.VideoProcessingAssetIDs {
		add(assetID)
	}
	for _, assetID := range input.AttachmentAssetIDs {
		if _, ok := seen[assetID]; ok || assetID == "" {
			continue
		}
		declared, ok := s.core.assetModel.AssetCreation(assetID)
		if !ok || declared == nil {
			continue
		}
		if AttachmentNeedsVideoProcessing(attachmentFromAsset(declared.GetAsset()), false) {
			add(assetID)
		}
	}
	return assetIDs
}
