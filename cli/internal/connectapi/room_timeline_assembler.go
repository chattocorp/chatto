package connectapi

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"sync"
	"time"

	"github.com/charmbracelet/log"
	"github.com/chattocorp/chatto/cli/internal/core"
	"github.com/chattocorp/chatto/cli/internal/parallel"
	apiv1 "github.com/chattocorp/chatto/cli/internal/pb/chatto/api/v1"
	evtv1 "github.com/chattocorp/chatto/cli/internal/pb/chatto/core/evt/v1"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/timestamppb"
)

// threadParticipantPreviewLimit bounds hydrated identities while supporting wide thread headers.
const threadParticipantPreviewLimit = 12

type roomTimelineAssembler struct {
	api       *API
	thumbnail attachmentThumbnailRequest
}

func newRoomTimelineAssembler(api *API) *roomTimelineAssembler {
	return newRoomTimelineAssemblerWithThumbnail(api, defaultTimelineAttachmentThumbnail())
}

// threadViewerState hydrates deadlines even when the requested window has no
// messages by the viewer, or the root has no replies yet.
func (a *roomTimelineAssembler) threadViewerState(ctx context.Context, viewerID, roomID, threadID string, kind core.RoomKind) (*apiv1.ThreadViewerState, error) {
	state := &apiv1.ThreadViewerState{}
	if kind != core.KindChannel {
		return state, nil
	}
	grants, err := a.api.core.RoomTimelineReads().ThreadGrants(ctx, viewerID, roomID, threadID)
	if err != nil {
		return nil, err
	}
	if grants != nil {
		state.Permissions = permissionGrants(permissionGrant(core.PermMessageAttach, grants.Attach), permissionGrant(core.PermMessageManage, grants.Manage))
		state.Permissions = append(state.Permissions, permissionGrant(core.PermRoleAssign, grants.Assign))
	}
	next, err := a.api.core.Messages().ThreadSlowModeNextPostAt(ctx, roomID, threadID, viewerID)
	if err != nil {
		return nil, err
	}
	if !next.IsZero() {
		state.SlowModeNextPostAt = timestamppb.New(next)
	}
	return state, nil
}

func defaultTimelineAttachmentThumbnail() attachmentThumbnailRequest {
	return attachmentThumbnailRequest{
		width:  960,
		height: 400,
		fit:    "contain",
	}
}

func newRoomTimelineAssemblerWithThumbnail(api *API, thumbnail attachmentThumbnailRequest) *roomTimelineAssembler {
	return &roomTimelineAssembler{api: api, thumbnail: thumbnail}
}

// buildPage turns projected room timeline entries into the public Connect view.
// The projected event log intentionally stores facts, not UI rows: message
// bodies, reactions, thread metadata, and users live in sibling projections.
// Hydrating them here keeps the public API free of per-field resolver N+1s
// and gives future clients one renderable page per request.
func (a *roomTimelineAssembler) buildPage(ctx context.Context, viewerID string, kind core.RoomKind, events []*core.RoomEvent, hasOlder, hasNewer bool) (*apiv1.RoomTimelinePage, error) {
	apiEvents, h, err := a.hydrateEvents(ctx, viewerID, kind, events)
	if err != nil {
		return nil, err
	}

	users, err := h.users()
	if err != nil {
		return nil, err
	}

	return &apiv1.RoomTimelinePage{
		Events:   apiEvents,
		HasOlder: hasOlder,
		HasNewer: hasNewer,
		Includes: &apiv1.RoomTimelineIncludes{Users: users},
	}, nil
}

func (a *roomTimelineAssembler) hydrateEvents(ctx context.Context, viewerID string, kind core.RoomKind, events []*core.RoomEvent) ([]*apiv1.RoomTimelineEvent, *timelineHydrator, error) {
	ctx = core.WithDEKRequestCache(ctx)

	messageIDs := make([]string, 0, len(events))
	threadMetadata := make(map[string]*core.ThreadMetadata)
	for _, event := range events {
		posted := event.GetMessagePosted()
		if posted != nil {
			messageIDs = append(messageIDs, event.Id)
		}
		if posted == nil || posted.GetInThread() != "" {
			continue
		}
		key := timelineThreadKey(posted.GetRoomId(), event.Id)
		threadMetadata[key] = a.api.core.GetThreadMetadata(event.Id)
	}

	reactionsByMessageID, err := a.api.core.GetReactionsBatch(ctx, messageIDs)
	if err != nil {
		return nil, nil, err
	}
	h := &timelineHydrator{
		api:                  a.api,
		ctx:                  ctx,
		viewerID:             viewerID,
		kind:                 kind,
		reactionsByMessageID: reactionsByMessageID,
		userIDs:              make(map[string]struct{}),
		thumbnail:            a.thumbnail,
		threadMetadata:       threadMetadata,
	}

	apiEvents, err := parallel.MapNonNil(ctx, maxConnectAPIHydrationConcurrency, events, func(ctx context.Context, _ int, event *core.RoomEvent) (*apiv1.RoomTimelineEvent, error) {
		return h.event(ctx, event)
	})
	if err != nil {
		return nil, nil, err
	}

	return apiEvents, h, nil
}

func (a *roomTimelineAssembler) buildThreadPage(ctx context.Context, viewerID, roomID, threadRootEventID string, kind core.RoomKind, root *core.RoomEvent, replies *core.RoomEventsResult, includeRoot bool) (*apiv1.RoomTimelinePage, error) {
	events := make([]*core.RoomEvent, 0, 1+len(replies.Events))
	if includeRoot {
		events = append(events, root)
	}
	events = append(events, replies.Events...)

	page, err := a.buildPage(ctx, viewerID, kind, events, replies.HasOlder, replies.HasNewer)
	if err != nil {
		return nil, err
	}
	page.StartCursor, err = a.api.formatRoomTimelineCursor(viewerID, roomID, threadRootEventID, replies.StartCursorSeq)
	if err != nil {
		return nil, err
	}
	page.EndCursor, err = a.api.formatRoomTimelineCursor(viewerID, roomID, threadRootEventID, replies.EndCursorSeq)
	if err != nil {
		return nil, err
	}
	return page, nil
}

type timelineHydrator struct {
	api                  *API
	ctx                  context.Context
	viewerID             string
	kind                 core.RoomKind
	reactionsByMessageID map[string][]core.ReactionSummary
	userMu               sync.Mutex
	userIDs              map[string]struct{}
	thumbnail            attachmentThumbnailRequest
	threadMetadata       map[string]*core.ThreadMetadata
	// bodyLoads shares one canonical body hydration per response. The response
	// owns this cache; projections never retain its plaintext.
	bodyMu    sync.Mutex
	bodyLoads map[string]func() (*core.DecryptedMessageBody, error)
	// Slow-mode readers and deadlines are shared only within this response.
	slowModeMu      sync.Mutex
	slowModeRooms   map[string]func() (func(string) time.Time, error)
	slowModeThreads map[string]func() (time.Time, error)
}

func (h *timelineHydrator) threadSlowModeNextPostAt(ctx context.Context, roomID, threadID string) (time.Time, error) {
	h.slowModeMu.Lock()
	if h.slowModeRooms == nil {
		h.slowModeRooms = make(map[string]func() (func(string) time.Time, error))
		h.slowModeThreads = make(map[string]func() (time.Time, error))
	}
	room := h.slowModeRooms[roomID]
	if room == nil {
		room = sync.OnceValues(func() (func(string) time.Time, error) {
			return h.api.core.Messages().ThreadSlowModeReader(ctx, roomID, h.viewerID)
		})
		h.slowModeRooms[roomID] = room
	}
	key := timelineThreadKey(roomID, threadID)
	thread := h.slowModeThreads[key]
	if thread == nil {
		thread = sync.OnceValues(func() (time.Time, error) {
			read, err := room()
			if err != nil {
				return time.Time{}, err
			}
			return read(threadID), nil
		})
		h.slowModeThreads[key] = thread
	}
	h.slowModeMu.Unlock()
	return thread()
}

func (h *timelineHydrator) messageBody(ctx context.Context, roomID, eventID string) (*core.DecryptedMessageBody, error) {
	id, err := h.api.core.ResolveMessageContentID(roomID, eventID)
	if errors.Is(err, core.ErrMessageNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	h.bodyMu.Lock()
	if h.bodyLoads == nil {
		h.bodyLoads = make(map[string]func() (*core.DecryptedMessageBody, error))
	}
	load := h.bodyLoads[id]
	if load == nil {
		load = sync.OnceValues(func() (*core.DecryptedMessageBody, error) { return h.api.core.GetFullMessageBody(ctx, id) })
		h.bodyLoads[id] = load
	}
	h.bodyMu.Unlock()
	return load()
}

func timelineThreadKey(roomID, threadRootEventID string) string {
	return roomID + "\x00" + threadRootEventID
}

func (h *timelineHydrator) event(ctx context.Context, event *core.RoomEvent) (*apiv1.RoomTimelineEvent, error) {
	if event == nil || event.Event == nil {
		return nil, nil
	}
	apiEvent := &apiv1.RoomTimelineEvent{Id: event.Id, CreatedAt: event.CreatedAt}
	// Map departures before collecting profiles. The stored actor can be a
	// moderator whose identity must not appear in the response or its includes.
	if left, ok := core.RoomDepartureOf(event.Event); ok {
		apiEvent.ActorId = left.UserID
		h.addUserID(left.UserID)
		departure := &apiv1.RoomTimelineUserLeftEvent{RoomId: left.RoomID}
		if left.RemovedByUserID != "" {
			h.addUserID(left.RemovedByUserID)
			departure.RemovedByUserId = new(left.RemovedByUserID)
		}
		apiEvent.Event = &apiv1.RoomTimelineEvent_UserLeftRoom{UserLeftRoom: departure}
		return apiEvent, nil
	}
	apiEvent.ActorId = core.MessageAuthorID(event.Event)
	h.addUserID(apiEvent.ActorId)

	switch payload := event.Event.GetEvent().(type) {
	case *evtv1.Event_MessagePosted:
		message, err := h.messagePosted(ctx, event, payload.MessagePosted)
		if err != nil {
			return nil, err
		}
		apiEvent.Event = &apiv1.RoomTimelineEvent_MessagePosted{
			MessagePosted: &apiv1.RoomMessagePosted{Message: message},
		}
	case *evtv1.Event_RoomCreated:
		apiEvent.Event = &apiv1.RoomTimelineEvent_RoomCreated{RoomCreated: roomEvent(payload.RoomCreated.GetRoomId())}
	case *evtv1.Event_RoomUpdated:
		apiEvent.Event = &apiv1.RoomTimelineEvent_RoomUpdated{RoomUpdated: roomEvent(payload.RoomUpdated.GetRoomId())}
	case *evtv1.Event_RoomDeleted:
		apiEvent.Event = &apiv1.RoomTimelineEvent_RoomDeleted{RoomDeleted: roomEvent(payload.RoomDeleted.GetRoomId())}
	case *evtv1.Event_RoomArchived:
		apiEvent.Event = &apiv1.RoomTimelineEvent_RoomArchived{RoomArchived: roomEvent(payload.RoomArchived.GetRoomId())}
	case *evtv1.Event_RoomUnarchived:
		apiEvent.Event = &apiv1.RoomTimelineEvent_RoomUnarchived{RoomUnarchived: roomEvent(payload.RoomUnarchived.GetRoomId())}
	case *evtv1.Event_RoomThreadingModeChanged:
		change := payload.RoomThreadingModeChanged
		apiEvent.Event = &apiv1.RoomTimelineEvent_RoomThreadingModeChanged{
			RoomThreadingModeChanged: &apiv1.RoomTimelineThreadingModeChangedEvent{
				RoomId:        change.GetRoomId(),
				ThreadingMode: apiRoomThreadingModeChangeValue(change.GetThreadingMode()),
			},
		}
	case *evtv1.Event_RoomInvitationCreated:
		invite := payload.RoomInvitationCreated
		h.addUserID(invite.GetRecipientId())
		apiEvent.Event = &apiv1.RoomTimelineEvent_RoomInvitationCreated{
			RoomInvitationCreated: &apiv1.RoomTimelineInvitationCreatedEvent{
				RoomId: invite.GetRoomId(), RecipientId: invite.GetRecipientId(),
			},
		}
	case *evtv1.Event_UserJoinedRoom:
		joined := &apiv1.RoomTimelineUserJoinedEvent{RoomId: payload.UserJoinedRoom.GetRoomId()}
		if addedBy := payload.UserJoinedRoom.GetAddedByUserId(); addedBy != "" {
			h.addUserID(addedBy)
			joined.AddedByUserId = new(addedBy)
		}
		apiEvent.Event = &apiv1.RoomTimelineEvent_UserJoinedRoom{UserJoinedRoom: joined}
	case *evtv1.Event_VoiceCallStarted:
		apiEvent.Event = &apiv1.RoomTimelineEvent_CallStarted{CallStarted: callEvent(payload.VoiceCallStarted.GetRoomId(), payload.VoiceCallStarted.GetCallId())}
	case *evtv1.Event_VoiceCallEnded:
		apiEvent.Event = &apiv1.RoomTimelineEvent_CallEnded{CallEnded: callEvent(payload.VoiceCallEnded.GetRoomId(), payload.VoiceCallEnded.GetCallId())}
	default:
		return nil, fmt.Errorf("unsupported room timeline event %T", payload)
	}

	return apiEvent, nil
}

func (h *timelineHydrator) messagePosted(ctx context.Context, event *core.RoomEvent, payload *evtv1.MessagePostedEvent) (*apiv1.Message, error) {
	if !event.EchoMetadataHydrated {
		var err error
		payload, err = h.api.core.HydrateMessagePost(ctx, event.Event)
		if err != nil {
			return nil, err
		}
	}
	hydrationState, err := h.api.core.RoomTimelineReads().MessageHydrationState(event.Id)
	if err != nil {
		return nil, err
	}

	message := &apiv1.Message{
		Id:                        event.Id,
		RoomId:                    payload.GetRoomId(),
		CreatedAt:                 event.CreatedAt,
		ActorId:                   core.MessageAuthorID(event.Event),
		InReplyTo:                 payload.GetInReplyTo(),
		ThreadRootEventId:         payload.GetInThread(),
		EchoOfEventId:             payload.GetEchoOfEventId(),
		EchoFromThreadRootEventId: payload.GetEchoFromThreadRootEventId(),
		Reactions:                 h.reactions(event.Id),
		Pinned:                    hydrationState.Pinned,
	}
	if !hydrationState.HasDeletedAt {
		original := event.Id
		if message.EchoOfEventId != "" {
			original = message.EchoOfEventId
		}
		message.HasUi = h.api.core.HasMessageUI(message.RoomId, original)
	}
	if hydrationState.HasDeletedAt {
		message.DeletedAt = timestamppb.New(hydrationState.DeletedAt)
	}
	message.ChannelEchoEventId = hydrationState.ChannelEchoEventID
	if rootID, ok := h.api.core.MessageEventThreadRoot(payload.GetRoomId(), event.Event); ok {
		canReply, err := h.api.core.CanReplyInThread(ctx, h.viewerID, h.kind, payload.GetRoomId(), rootID)
		if err != nil {
			return nil, err
		}
		message.ViewerState = &apiv1.MessageViewerState{CanReplyInThread: &canReply}
		if h.kind == core.KindChannel {
			if payload.GetInThread() != "" && hydrationState.ChannelEchoEventID == "" {
				grants, err := h.api.core.RoomTimelineReads().MessageGrants(ctx, h.viewerID, payload.GetRoomId(), event.Id)
				if err != nil {
					return nil, err
				}
				if grants != nil {
					message.ViewerState.Permissions = permissionGrants(permissionGrant(core.PermMessageManage, grants.Manage), permissionGrant(core.PermMessageReact, grants.React))
				}
			}
			next, err := h.threadSlowModeNextPostAt(ctx, payload.GetRoomId(), rootID)
			if err != nil {
				return nil, err
			}
			if !next.IsZero() {
				message.ViewerState.ThreadSlowModeNextPostAt = timestamppb.New(next)
			}
		}
	}

	var body *core.DecryptedMessageBody
	if !hydrationState.HasDeletedAt {
		body, err = h.messageBody(ctx, payload.GetRoomId(), event.Id)
	}
	if err != nil {
		if !errors.Is(err, core.ErrMessageBodyCorrupt) {
			return nil, err
		}
		// A single corrupt body envelope must not make the whole room history
		// unreadable. Keep the message envelope renderable and let clients show
		// the existing unavailable-message state.
		log.Warn("Failed to hydrate room timeline message body",
			"room_id", payload.GetRoomId(),
			"message_event_id", event.Id,
			"error", err)
		body = nil
	}
	if body != nil {
		message.ContentVersion = body.ContentVersion
		message.Body = &body.Body
		message.Attachments = h.attachments(payload.GetRoomId(), body.MessageEventID, body.Attachments, body.AttachmentDescriptions)
		message.LinkPreview = h.linkPreview(body.LinkPreview)
		if body.UpdatedAt != nil {
			message.UpdatedAt = timestamppb.New(*body.UpdatedAt)
		}
	}

	if payload.GetInThread() == "" {
		key := timelineThreadKey(payload.GetRoomId(), event.Id)
		metadata, metadataKnown := h.threadMetadata[key]
		if !metadataKnown {
			metadata = h.api.core.GetThreadMetadata(event.Id)
		}
		if metadata != nil && metadata.Exists {
			thread := &apiv1.ThreadSummary{
				ThreadRootEventId: event.Id,
			}
			thread.ReplyCount = int32(metadata.ReplyCount)
			if metadata.LastReplyAt != nil {
				thread.LastReplyAt = timestamppb.New(*metadata.LastReplyAt)
			}
			thread.ParticipantPreviewUserIds = firstN(metadata.ParticipantIDs, threadParticipantPreviewLimit)
			thread.ParticipantCount = int32(metadata.ParticipantCount)
			h.addUserIDs(thread.ParticipantPreviewUserIds)
			following, err := h.api.core.IsFollowingThread(ctx, h.kind, h.viewerID, payload.GetRoomId(), event.Id)
			if err != nil {
				return nil, err
			}
			hasUnreadReplies := false
			if following && metadata.LastReplyAt != nil {
				unread, err := h.api.core.ReadState().HasUnreadReplies(ctx, h.viewerID, payload.GetRoomId(), event.Id, metadata.LatestReplyEventID)
				if err != nil {
					return nil, err
				}
				hasUnreadReplies = unread
			}
			thread.ViewerState = apiThreadViewerState(following, hasUnreadReplies)
			thread.ViewerState.SlowModeNextPostAt = message.GetViewerState().GetThreadSlowModeNextPostAt()
			message.Thread = thread
		}
	}

	return message, nil
}

func (h *timelineHydrator) attachments(roomID, messageEventID string, attachments []*evtv1.Attachment, descriptions map[string]string) []*apiv1.MessageAttachment {
	result := make([]*apiv1.MessageAttachment, 0, len(attachments))
	thumbnail := h.thumbnail
	if thumbnail.width <= 0 || thumbnail.height <= 0 || thumbnail.fit == "" {
		thumbnail = defaultTimelineAttachmentThumbnail()
	}
	for _, attachment := range attachments {
		if attachment == nil {
			continue
		}
		// A response can share a canonical body across original and echo rows.
		attachment = proto.Clone(attachment).(*evtv1.Attachment)
		if attachment.RoomId == "" {
			attachment.RoomId = roomID
		}
		if attachment.MessageBodyId == "" {
			attachment.MessageBodyId = messageEventID
		}
		asset := apiAsset(h.ctx, h.api, attachment, h.viewerID, thumbnail)
		view := &apiv1.MessageAttachment{
			Id:                attachment.Id,
			Filename:          attachment.Filename,
			ContentType:       attachment.ContentType,
			Width:             attachment.Width,
			Height:            attachment.Height,
			AssetUrl:          asset.GetAssetUrl(),
			ThumbnailAssetUrl: asset.GetThumbnailAssetUrl(),
			VideoProcessing:   asset.GetVideoProcessing(),
		}
		if description := descriptions[attachment.GetId()]; description != "" {
			view.Description = &description
		}
		result = append(result, view)
	}
	return result
}

func (h *timelineHydrator) linkPreview(preview *evtv1.LinkPreview) *apiv1.LinkPreview {
	return apiLinkPreview(h.ctx, h.api, preview)
}

func (h *timelineHydrator) reactions(messageEventID string) []*apiv1.MessageReaction {
	summaries := h.reactionsByMessageID[messageEventID]
	result := make([]*apiv1.MessageReaction, 0, len(summaries))
	for _, summary := range summaries {
		previewUserIDs := firstN(summary.UserIDs, 5)
		h.addUserIDs(previewUserIDs)
		result = append(result, &apiv1.MessageReaction{
			Emoji:          summary.Emoji,
			Count:          int32(len(summary.UserIDs)),
			HasReacted:     slices.Contains(summary.UserIDs, h.viewerID),
			PreviewUserIds: previewUserIDs,
		})
	}
	return result
}

func (h *timelineHydrator) users() (map[string]*apiv1.User, error) {
	h.userMu.Lock()
	ids := make([]string, 0, len(h.userIDs))
	for id := range h.userIDs {
		ids = append(ids, id)
	}
	h.userMu.Unlock()

	coreUsers, err := h.api.core.GetUserReferences(h.ctx, ids)
	if err != nil {
		return nil, err
	}
	presences, err := h.api.core.GetUserPresences(h.ctx, ids)
	if err != nil {
		return nil, err
	}

	result := make(map[string]*apiv1.User, len(ids))
	for i, id := range ids {
		user := coreUsers[i]
		if user == nil {
			// An absent profile can be a projection catch-up gap. Only the user
			// projection can identify an account-deletion tombstone.
			continue
		}
		summary, err := userSummaryWithPresence(h.ctx, h.api, user, squareAvatar(listAvatarSize), presences[id])
		if err != nil {
			return nil, err
		}
		result[id] = summary
	}
	return result, nil
}

func (h *timelineHydrator) addUserID(userID string) {
	if userID == "" {
		return
	}
	h.userMu.Lock()
	h.userIDs[userID] = struct{}{}
	h.userMu.Unlock()
}

func (h *timelineHydrator) addUserIDs(userIDs []string) {
	h.userMu.Lock()
	defer h.userMu.Unlock()
	for _, userID := range userIDs {
		if userID != "" {
			h.userIDs[userID] = struct{}{}
		}
	}
}

func roomEvent(roomID string) *apiv1.RoomTimelineRoomEvent {
	return &apiv1.RoomTimelineRoomEvent{RoomId: roomID}
}

func callEvent(roomID, callID string) *apiv1.RoomTimelineCallEvent {
	return &apiv1.RoomTimelineCallEvent{RoomId: roomID, CallId: callID}
}

// assetURLView maps a core asset URL to its API view. With webserver.url, the
// URL is absolute on the public origin of the request in ctx.
func (a *API) assetURLView(ctx context.Context, assetURL core.StableAssetURL) *apiv1.MessageAssetUrl {
	return &apiv1.MessageAssetUrl{
		Url:       a.absolutizeMediaURL(ctx, assetURL.URL),
		ExpiresAt: timestamppb.New(assetURL.ExpiresAt),
	}
}
