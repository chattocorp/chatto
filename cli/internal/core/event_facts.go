package core

import (
	"slices"

	"github.com/chattocorp/chatto/cli/internal/evtstream"
	evtv1 "github.com/chattocorp/chatto/cli/internal/pb/chatto/core/evt/v1"
)

// MessageAuthorID returns the displayed author for timeline and notification
// reads. The stored actor can be an importer or a private moderator.
func MessageAuthorID(event *evtv1.Event) string {
	if event != nil {
		if authorID := event.GetMessagePosted().GetAuthorId(); authorID != "" {
			return authorID
		}
		if left, ok := RoomDepartureOf(event); ok {
			return left.UserID
		}
		return event.GetActorId()
	}
	return ""
}

func messageAuthorID(event *evtv1.Event) string { return MessageAuthorID(event) }

func timelineEntryMessageAuthorID(entry *TimelineEntry) string {
	if entry == nil {
		return ""
	}
	if entry.MessageAuthorID != "" {
		return entry.MessageAuthorID
	}
	return entry.ActorID
}

func roomIDOfEvent(event *evtv1.Event) string {
	if event == nil {
		return ""
	}
	switch e := event.GetEvent().(type) {
	case *evtv1.Event_RoomCreated:
		return e.RoomCreated.GetRoomId()
	case *evtv1.Event_RoomUpdated:
		return e.RoomUpdated.GetRoomId()
	case *evtv1.Event_RoomNoticeChanged:
		return e.RoomNoticeChanged.GetRoomId()
	case *evtv1.Event_RoomDeleted:
		return e.RoomDeleted.GetRoomId()
	case *evtv1.Event_RoomArchived:
		return e.RoomArchived.GetRoomId()
	case *evtv1.Event_RoomUnarchived:
		return e.RoomUnarchived.GetRoomId()
	case *evtv1.Event_RoomUniversalChanged:
		return e.RoomUniversalChanged.GetRoomId()
	case *evtv1.Event_RoomSlowModeChanged:
		return e.RoomSlowModeChanged.GetRoomId()
	case *evtv1.Event_RoomThreadingModeChanged:
		return e.RoomThreadingModeChanged.GetRoomId()
	case *evtv1.Event_RoomFormatChanged:
		return e.RoomFormatChanged.GetRoomId()
	case *evtv1.Event_RoomDefaultChanged:
		return e.RoomDefaultChanged.GetRoomId()
	case *evtv1.Event_RoomMembershipEventsVisibilityChanged:
		return e.RoomMembershipEventsVisibilityChanged.GetRoomId()
	case *evtv1.Event_UserJoinedRoom:
		return e.UserJoinedRoom.GetRoomId()
	case *evtv1.Event_UserLeftRoom:
		return e.UserLeftRoom.GetRoomId()
	case *evtv1.Event_RoomMemberBanned:
		return e.RoomMemberBanned.GetRoomId()
	case *evtv1.Event_RoomMemberUnbanned:
		return e.RoomMemberUnbanned.GetRoomId()
	case *evtv1.Event_RoomInvitationCreated:
		return e.RoomInvitationCreated.GetRoomId()
	case *evtv1.Event_RoomInvitationAccepted:
		return e.RoomInvitationAccepted.GetRoomId()
	case *evtv1.Event_RoomInvitationDeclined:
		return e.RoomInvitationDeclined.GetRoomId()
	case *evtv1.Event_RoomMemberAdded:
		return e.RoomMemberAdded.GetRoomId()
	case *evtv1.Event_RoomMemberRemoved:
		return e.RoomMemberRemoved.GetRoomId()
	case *evtv1.Event_MessagePosted:
		return e.MessagePosted.GetRoomId()
	case *evtv1.Event_MessageEdited:
		return e.MessageEdited.GetRoomId()
	case *evtv1.Event_MessageRetracted:
		return e.MessageRetracted.GetRoomId()
	case *evtv1.Event_MessageBody:
		return e.MessageBody.GetRoomId()
	case *evtv1.Event_MessageUiAttachmentChanged:
		return e.MessageUiAttachmentChanged.GetRoomId()
	case *evtv1.Event_MessagePinned:
		return e.MessagePinned.GetRoomId()
	case *evtv1.Event_MessageUnpinned:
		return e.MessageUnpinned.GetRoomId()
	case *evtv1.Event_ThreadCreated:
		return e.ThreadCreated.GetRoomId()
	case *evtv1.Event_ThreadFollowed:
		return e.ThreadFollowed.GetRoomId()
	case *evtv1.Event_ThreadUnfollowed:
		return e.ThreadUnfollowed.GetRoomId()
	case *evtv1.Event_AssetCreated:
		return ""
	case *evtv1.Event_ReactionAdded:
		return e.ReactionAdded.GetRoomId()
	case *evtv1.Event_ReactionRemoved:
		return e.ReactionRemoved.GetRoomId()
	case *evtv1.Event_VoiceCallParticipantJoined:
		return e.VoiceCallParticipantJoined.GetRoomId()
	case *evtv1.Event_VoiceCallParticipantLeft:
		return e.VoiceCallParticipantLeft.GetRoomId()
	case *evtv1.Event_VoiceCallStarted:
		return e.VoiceCallStarted.GetRoomId()
	case *evtv1.Event_VoiceCallEnded:
		return e.VoiceCallEnded.GetRoomId()
	}
	return ""
}

// userIDOfUserEvent returns the user aggregate ID carried by a durable user
// fact that can affect public realtime state. Delivery compares this value
// with the EVT subject before it trusts the fact.
func userIDOfUserEvent(event *evtv1.Event) string {
	if event == nil {
		return ""
	}
	switch payload := event.GetEvent().(type) {
	case *evtv1.Event_UserAccountCreated:
		return payload.UserAccountCreated.GetUserId()
	case *evtv1.Event_UserLoginChanged:
		return payload.UserLoginChanged.GetUserId()
	case *evtv1.Event_UserDisplayNameChanged:
		return payload.UserDisplayNameChanged.GetUserId()
	case *evtv1.Event_UserAvatarSet:
		return payload.UserAvatarSet.GetUserId()
	case *evtv1.Event_UserAvatarCleared:
		return payload.UserAvatarCleared.GetUserId()
	case *evtv1.Event_UserAccountDeleted:
		return payload.UserAccountDeleted.GetUserId()
	case *evtv1.Event_UserAccountDeactivationChanged:
		return payload.UserAccountDeactivationChanged.GetUserId()
	case *evtv1.Event_UserKeyShreddingRequested:
		return payload.UserKeyShreddingRequested.GetUserId()
	case *evtv1.Event_UserKeyShredded:
		return payload.UserKeyShredded.GetUserId()
	case *evtv1.Event_UserCustomStatusSet:
		return payload.UserCustomStatusSet.GetUserId()
	case *evtv1.Event_UserCustomStatusCleared:
		return payload.UserCustomStatusCleared.GetUserId()
	case *evtv1.Event_UserBioChanged:
		return payload.UserBioChanged.GetUserId()
	case *evtv1.Event_UserServerPreferencesChanged:
		return payload.UserServerPreferencesChanged.GetUserId()
	case *evtv1.Event_AssetCreated:
		return payload.AssetCreated.GetUserId()
	default:
		return ""
	}
}

// UserIDOfPublicProfileEvent returns the user whose public resource changed.
// It intentionally accepts historical granular profile facts and the current
// user-scoped avatar fact so all of them map to one public hydration hint.
func UserIDOfPublicProfileEvent(event *evtv1.Event) string {
	if event == nil {
		return ""
	}
	switch payload := event.GetEvent().(type) {
	case *evtv1.Event_UserLoginChanged:
		return payload.UserLoginChanged.GetUserId()
	case *evtv1.Event_UserDisplayNameChanged:
		return payload.UserDisplayNameChanged.GetUserId()
	case *evtv1.Event_UserAvatarSet:
		return payload.UserAvatarSet.GetUserId()
	case *evtv1.Event_UserAvatarCleared:
		return payload.UserAvatarCleared.GetUserId()
	case *evtv1.Event_UserCustomStatusSet:
		return payload.UserCustomStatusSet.GetUserId()
	case *evtv1.Event_UserCustomStatusCleared:
		return payload.UserCustomStatusCleared.GetUserId()
	case *evtv1.Event_UserBioChanged:
		return payload.UserBioChanged.GetUserId()
	case *evtv1.Event_AssetCreated:
		return payload.AssetCreated.GetUserId()
	default:
		return ""
	}
}

// MessageReadProtectedEventRoomID identifies a durable fact whose public
// delivery can expose message content or message-specific metadata.
func (c *ChattoCore) MessageReadProtectedEventRoomID(event *evtv1.Event) (string, bool) {
	if event == nil {
		return "", false
	}
	switch event.GetEvent().(type) {
	case *evtv1.Event_MessagePosted,
		*evtv1.Event_MessageEdited,
		*evtv1.Event_MessageRetracted,
		*evtv1.Event_MessageBody,
		*evtv1.Event_MessageUiAttachmentChanged,
		*evtv1.Event_MessagePinned,
		*evtv1.Event_MessageUnpinned,
		*evtv1.Event_ThreadCreated,
		*evtv1.Event_ThreadFollowed,
		*evtv1.Event_ThreadUnfollowed,
		*evtv1.Event_ReactionAdded,
		*evtv1.Event_ReactionRemoved:
		roomID := roomIDOfEvent(event)
		return roomID, roomID != ""
	case *evtv1.Event_AssetCreated:
		roomID := event.GetAssetCreated().GetRoomId()
		return roomID, roomID != ""
	case *evtv1.Event_AssetAttached:
		roomID := event.GetAssetAttached().GetRoomId()
		return roomID, roomID != ""
	case *evtv1.Event_AssetProcessingStarted,
		*evtv1.Event_AssetProcessingSucceeded,
		*evtv1.Event_AssetProcessingFailed,
		*evtv1.Event_AssetDeleted:
		roomID, _, ok := c.AssetEventTimelineTarget(event)
		return roomID, ok
	default:
		return "", false
	}
}

// MessageEventThreadRoot resolves the canonical channel-room thread affected
// by one message-derived fact. The Threads and Assets projections must be
// current through the fact before callers use this result for authorization.
func (c *ChattoCore) MessageEventThreadRoot(roomID string, event *evtv1.Event) (string, bool) {
	if event == nil || roomID == "" {
		return "", false
	}
	messageRoot := func(eventID string) (string, bool) {
		if eventID == "" {
			return "", false
		}
		if rootID, ok := c.roomModel.threadRootForMessage(roomID, eventID); ok {
			return rootID, true
		}
		canonicalID, err := c.canonicalReactionMessageEventID(roomID, eventID)
		if err != nil || canonicalID == "" || canonicalID == eventID {
			return "", false
		}
		return c.roomModel.threadRootForMessage(roomID, canonicalID)
	}

	messageEventID, ok := c.MessageEventSourceMessageID(roomID, event)
	if !ok {
		return "", false
	}
	return messageRoot(messageEventID)
}

// MessageEventSourceMessageID returns the message that owns one protected
// message-derived fact. Asset creation has no message owner until attachment
// and therefore returns false.
func (c *ChattoCore) MessageEventSourceMessageID(roomID string, event *evtv1.Event) (string, bool) {
	if event == nil || roomID == "" {
		return "", false
	}
	protectedRoomID, protected := c.MessageReadProtectedEventRoomID(event)
	if !protected || protectedRoomID != roomID {
		return "", false
	}
	var messageEventID string
	switch payload := event.GetEvent().(type) {
	case *evtv1.Event_MessagePosted:
		messageEventID = event.GetId()
	case *evtv1.Event_MessageBody:
		messageEventID = payload.MessageBody.GetEventId()
	case *evtv1.Event_MessageEdited:
		messageEventID = payload.MessageEdited.GetEventId()
	case *evtv1.Event_MessageRetracted:
		messageEventID = payload.MessageRetracted.GetEventId()
	case *evtv1.Event_MessageUiAttachmentChanged:
		messageEventID = payload.MessageUiAttachmentChanged.GetMessageEventId()
	case *evtv1.Event_MessagePinned:
		messageEventID = payload.MessagePinned.GetMessageEventId()
	case *evtv1.Event_MessageUnpinned:
		messageEventID = payload.MessageUnpinned.GetMessageEventId()
	case *evtv1.Event_ThreadCreated:
		messageEventID = payload.ThreadCreated.GetThreadRootEventId()
	case *evtv1.Event_ThreadFollowed:
		messageEventID = payload.ThreadFollowed.GetThreadRootEventId()
	case *evtv1.Event_ThreadUnfollowed:
		messageEventID = payload.ThreadUnfollowed.GetThreadRootEventId()
	case *evtv1.Event_ReactionAdded:
		messageEventID = payload.ReactionAdded.GetMessageEventId()
	case *evtv1.Event_ReactionRemoved:
		messageEventID = payload.ReactionRemoved.GetMessageEventId()
	case *evtv1.Event_AssetAttached:
		messageEventID = payload.AssetAttached.GetMessageEventId()
	case *evtv1.Event_AssetProcessingStarted,
		*evtv1.Event_AssetProcessingSucceeded,
		*evtv1.Event_AssetProcessingFailed,
		*evtv1.Event_AssetDeleted:
		assetRoomID, targetEventID, ok := c.AssetEventTimelineTarget(event)
		if !ok || assetRoomID != roomID {
			return "", false
		}
		messageEventID = targetEventID
	default:
		return "", false
	}
	return messageEventID, messageEventID != ""
}

func assetCreatedRoomID(event *evtv1.AssetCreatedEvent) string {
	if event == nil {
		return ""
	}
	return event.GetRoomId()
}

func assetIDOfLifecycleEvent(event *evtv1.Event) string {
	if event == nil {
		return ""
	}
	switch ev := event.GetEvent().(type) {
	case *evtv1.Event_AssetCreated:
		if ev.AssetCreated.GetAsset() == nil {
			return ""
		}
		return ev.AssetCreated.GetAsset().GetId()
	case *evtv1.Event_AssetProcessingStarted:
		return ev.AssetProcessingStarted.GetAssetId()
	case *evtv1.Event_AssetProcessingSucceeded:
		return ev.AssetProcessingSucceeded.GetAssetId()
	case *evtv1.Event_AssetProcessingFailed:
		return ev.AssetProcessingFailed.GetAssetId()
	case *evtv1.Event_AssetDeleted:
		return ev.AssetDeleted.GetAssetId()
	case *evtv1.Event_AssetAttached:
		return ev.AssetAttached.GetAssetId()
	default:
		return ""
	}
}

func isAssetLifecycleEvent(event *evtv1.Event) bool {
	switch event.GetEvent().(type) {
	case *evtv1.Event_AssetCreated,
		*evtv1.Event_AssetProcessingStarted,
		*evtv1.Event_AssetProcessingSucceeded,
		*evtv1.Event_AssetProcessingFailed,
		*evtv1.Event_AssetDeleted,
		*evtv1.Event_AssetAttached:
		return true
	default:
		return false
	}
}

// RoomDeparture contains only the membership information that a public
// timeline may disclose. Realtime uses UserID as the actor for all leaves.
type RoomDeparture struct {
	RoomID          string
	UserID          string
	RemovedByUserID string // Only for removal by a conversation participant.
}

// RoomDepartureOf identifies the one fact that supplies a leave. A suspension
// pairs with a removal. Through 0.6 a separate UserLeftRoomEvent followed
// each removal or suspension.
// The absence of a reason never grants permission to name the actor.
func RoomDepartureOf(event *evtv1.Event) (RoomDeparture, bool) {
	switch e := event.GetEvent().(type) {
	case *evtv1.Event_UserLeftRoom:
		return RoomDeparture{RoomID: e.UserLeftRoom.GetRoomId(), UserID: event.GetActorId()}, true
	case *evtv1.Event_RoomMemberRemoved:
		r := e.RoomMemberRemoved
		if r.GetKind() == evtv1.RoomMemberRemovalKind_ROOM_MEMBER_REMOVAL_KIND_UNSPECIFIED {
			return RoomDeparture{}, false
		}
		d := RoomDeparture{RoomID: r.GetRoomId(), UserID: r.GetUserId()}
		if r.GetKind() == evtv1.RoomMemberRemovalKind_ROOM_MEMBER_REMOVAL_KIND_CONVERSATION_MEMBER {
			d.RemovedByUserID = event.GetActorId()
		}
		return d, true
	}
	return RoomDeparture{}, false
}

// isVisibleRoomTimelineEntry reports whether a timeline entry should surface
// in the room-level view (GetRoomEvents and friends).
//
// Hidden:
//
//   - Thread replies (MessagePostedEvent with in_thread != "") — served via
//     GetThreadEvents.
//
//   - MessageEditedEvent / MessageRetractedEvent — folded onto the original
//     post through the current body reference; not surfaced as separate
//     timeline entries.
//
//   - ReactionAddedEvent / ReactionRemovedEvent — folded into the reaction
//     projection.
//
//   - Private moderation facts. A removal contributes only its public
//     departure to the timeline.
//
//   - Voice call participant events — projected into call state and delivered
//     live, but not displayed as chat timeline items.
//
// Visible: root messages, room lifecycle (created/updated/archived/
// unarchived/deleted), Threading Mode changes, memberships (user_joined /
// user_left), invitation creation, and voice call lifecycle (started / ended).
func isVisibleRoomTimelineEntry(event *evtv1.Event) bool {
	if event == nil || event.GetImportContext().GetHiddenTimeline() {
		return false
	}
	switch e := event.GetEvent().(type) {
	case *evtv1.Event_RoomMemberRemoved:
		_, ok := RoomDepartureOf(event)
		return ok
	case *evtv1.Event_MessagePosted:
		return e.MessagePosted.GetInThread() == ""
	case *evtv1.Event_RoomCreated,
		*evtv1.Event_RoomUpdated,
		*evtv1.Event_RoomDeleted,
		*evtv1.Event_RoomArchived,
		*evtv1.Event_RoomUnarchived,
		*evtv1.Event_RoomThreadingModeChanged,
		*evtv1.Event_UserJoinedRoom,
		*evtv1.Event_UserLeftRoom,
		*evtv1.Event_RoomInvitationCreated,
		*evtv1.Event_VoiceCallStarted,
		*evtv1.Event_VoiceCallEnded:
		return true
	case *evtv1.Event_MessageEdited, *evtv1.Event_MessageRetracted,
		*evtv1.Event_MessageUiAttachmentChanged,
		*evtv1.Event_MessagePinned, *evtv1.Event_MessageUnpinned,
		*evtv1.Event_ThreadCreated,
		*evtv1.Event_RoomUniversalChanged,
		*evtv1.Event_RoomSlowModeChanged,
		*evtv1.Event_RoomFormatChanged,
		*evtv1.Event_RoomDefaultChanged,
		*evtv1.Event_RoomMembershipEventsVisibilityChanged,
		*evtv1.Event_RoomMemberBanned, *evtv1.Event_RoomMemberUnbanned, *evtv1.Event_RoomMemberAdded,
		*evtv1.Event_AssetCreated, *evtv1.Event_AssetDeleted, *evtv1.Event_AssetAttached,
		*evtv1.Event_AssetProcessingStarted,
		*evtv1.Event_AssetProcessingSucceeded, *evtv1.Event_AssetProcessingFailed,
		*evtv1.Event_ReactionAdded, *evtv1.Event_ReactionRemoved,
		*evtv1.Event_VoiceCallParticipantJoined,
		*evtv1.Event_VoiceCallParticipantLeft:
		return false
	}
	return false
}

func isDeliverableLiveEVTRoomEvent(event *evtv1.Event) bool {
	if event.GetImportContext() != nil {
		return false
	}
	if event.GetMessagePosted().GetHistoricalImport() || event.GetReactionAdded().GetHistoricalImport() || event.GetThreadCreated().GetHistoricalImport() {
		return false
	}
	if event.GetRoomMemberRemoved() != nil {
		_, ok := RoomDepartureOf(event)
		return ok
	}
	return isDeliverableLiveEVTRoomEventType(evtstream.EventTypeOf(event))
}

func isDeliverableLiveEVTRoomEventType(eventType string) bool {
	switch eventType {
	case evtstream.EventRoomInvitationCreated, evtstream.EventRoomInvitationAccepted, evtstream.EventRoomInvitationDeclined, evtstream.EventRoomCreated,
		evtstream.EventRoomNoticeChanged,
		evtstream.EventRoomUpdated,
		evtstream.EventRoomDeleted,
		evtstream.EventRoomArchived,
		evtstream.EventRoomUnarchived,
		evtstream.EventRoomUniversalChanged,
		evtstream.EventRoomSlowModeChanged,
		evtstream.EventRoomThreadingModeChanged,
		evtstream.EventRoomFormatChanged,
		evtstream.EventRoomDefaultChanged,
		evtstream.EventRoomMembershipEventsVisibilityChanged,
		evtstream.EventUserJoinedRoom,
		evtstream.EventUserLeftRoom,
		evtstream.EventRoomMemberUnbanned,
		evtstream.EventThreadCreated,
		evtstream.EventThreadFollowed,
		evtstream.EventThreadUnfollowed,
		evtstream.EventMessagePosted,
		evtstream.EventMessageEdited,
		evtstream.EventMessageRetracted,
		evtstream.EventMessageUIAttachmentChanged, evtstream.EventMessagePinned,
		evtstream.EventMessageUnpinned,
		evtstream.EventReactionAdded,
		evtstream.EventReactionRemoved,
		evtstream.EventAssetProcessingStarted,
		evtstream.EventAssetProcessingSucceeded,
		evtstream.EventAssetProcessingFailed,
		evtstream.EventAssetDeleted,
		evtstream.EventCallStarted,
		evtstream.EventCallParticipantJoined,
		evtstream.EventCallParticipantLeft,
		evtstream.EventCallEnded:
		return true
	default:
		return false
	}
}

func isDeliverableLiveEVTAssetEvent(event *evtv1.Event) bool {
	if event.GetImportContext() != nil {
		return false
	}
	return isDeliverableLiveEVTAssetEventType(evtstream.EventTypeOf(event))
}

func isDeliverableLiveEVTAssetEventType(eventType string) bool {
	switch eventType {
	case evtstream.EventAssetProcessingStarted,
		evtstream.EventAssetProcessingSucceeded,
		evtstream.EventAssetProcessingFailed,
		evtstream.EventAssetDeleted:
		return true
	default:
		return false
	}
}

func isDeliverableLiveEVTUserEvent(event *evtv1.Event) bool {
	return isDeliverableLiveEVTUserEventType(evtstream.EventTypeOf(event))
}

// IsRBACEvent reports whether event changes roles or permission resolution.
// The public realtime protocol uses this to invalidate authorization-dependent
// client state without exposing the internal RBAC payload.
func IsRBACEvent(event *evtv1.Event) bool {
	if event == nil {
		return false
	}
	switch event.GetEvent().(type) {
	case *evtv1.Event_RbacRoleCreated,
		*evtv1.Event_RbacRoleDisplayNameChanged,
		*evtv1.Event_RbacRoleDescriptionChanged,
		*evtv1.Event_RbacRolePingableChanged,
		*evtv1.Event_RbacRoleProtectionChanged,
		*evtv1.Event_RbacRoleDeleted,
		*evtv1.Event_RbacRolesReordered,
		*evtv1.Event_RbacRoleAssigned,
		*evtv1.Event_RbacRoleRevoked,
		*evtv1.Event_RbacPermissionGranted,
		*evtv1.Event_RbacPermissionDenied,
		*evtv1.Event_RbacPermissionCleared:
		return true
	default:
		return false
	}
}

// deliverableLiveEVTUserEventTypes lists the user-aggregate facts that
// realtime delivery sends to every connected client. The user directory
// change projection consumes the same list, so a directory sync reports no
// change that realtime delivery does not also report.
var deliverableLiveEVTUserEventTypes = []string{
	evtstream.EventUserAccountCreated,
	evtstream.EventUserLoginChanged,
	evtstream.EventUserDisplayNameChanged,
	evtstream.EventUserBioChanged,
	evtstream.EventUserAvatarSet,
	evtstream.EventUserAvatarCleared,
	evtstream.EventAssetCreated,
	evtstream.EventUserAccountDeleted,
	evtstream.EventUserAccountDeactivationChanged,
	// The request is the privacy boundary of an account deletion. The
	// public mapper reports it as an account deletion. The later
	// user_key_shredded fact records only the physical completion and
	// changes no client state, so it is not delivered.
	evtstream.EventUserKeyShreddingRequested,
	evtstream.EventUserCustomStatusSet,
	evtstream.EventUserCustomStatusCleared,
	evtstream.EventUserServerPreferencesChanged,
}

func isDeliverableLiveEVTUserEventType(eventType string) bool {
	return slices.Contains(deliverableLiveEVTUserEventTypes, eventType)
}

func isDeliverableLiveEVTServerConfigEvent(event *evtv1.Event) bool {
	return event != nil && isDeliverableLiveEVTServerConfigEventType(evtstream.EventTypeOf(event))
}

func isDeliverableLiveEVTServerConfigEventType(eventType string) bool {
	switch eventType {
	case evtstream.EventServerNameChanged,
		evtstream.EventServerDescriptionChanged,
		evtstream.EventServerMotdChanged,
		evtstream.EventCustomEmojiCreated,
		evtstream.EventCustomEmojiImageReplaced,
		evtstream.EventCustomEmojiDeleted,
		evtstream.EventServerLogoSet,
		evtstream.EventServerLogoCleared,
		evtstream.EventServerBannerSet,
		evtstream.EventServerBannerCleared:
		return true
	default:
		return false
	}
}

func isDeliverableLiveEVTUserConfigEvent(event *evtv1.Event) bool {
	return event != nil && isDeliverableLiveEVTUserConfigEventType(evtstream.EventTypeOf(event))
}

func isDeliverableLiveEVTUserConfigEventType(eventType string) bool {
	switch eventType {
	case evtstream.EventUserTimezoneChanged,
		evtstream.EventUserTimezoneCleared,
		evtstream.EventUserTimeFormatChanged,
		evtstream.EventUserTimeFormatCleared,
		evtstream.EventUserTimezoneSharingChanged:
		return true
	default:
		return false
	}
}

func userIDOfUserConfigEvent(event *evtv1.Event) string {
	if event == nil {
		return ""
	}
	switch payload := event.GetEvent().(type) {
	case *evtv1.Event_UserTimezoneChanged:
		return payload.UserTimezoneChanged.GetUserId()
	case *evtv1.Event_UserTimezoneCleared:
		return payload.UserTimezoneCleared.GetUserId()
	case *evtv1.Event_UserTimeFormatChanged:
		return payload.UserTimeFormatChanged.GetUserId()
	case *evtv1.Event_UserTimeFormatCleared:
		return payload.UserTimeFormatCleared.GetUserId()
	case *evtv1.Event_UserTimezoneSharingChanged:
		return payload.UserTimezoneSharingChanged.GetUserId()
	default:
		return ""
	}
}

func eventNeedsReactionProjection(event *evtv1.Event) bool {
	switch event.GetEvent().(type) {
	case *evtv1.Event_ReactionAdded, *evtv1.Event_ReactionRemoved:
		return true
	default:
		return false
	}
}

func eventNeedsThreadProjection(event *evtv1.Event) bool {
	switch event.GetEvent().(type) {
	case *evtv1.Event_RoomCreated, *evtv1.Event_RoomDeleted,
		*evtv1.Event_UserJoinedRoom, *evtv1.Event_UserLeftRoom, *evtv1.Event_RoomMemberBanned,
		*evtv1.Event_ThreadCreated, *evtv1.Event_ThreadFollowed, *evtv1.Event_ThreadUnfollowed:
		return true
	case *evtv1.Event_MessagePosted:
		return true
	case *evtv1.Event_MessageEdited, *evtv1.Event_MessageRetracted:
		return true
	case *evtv1.Event_UserKeyShreddingRequested, *evtv1.Event_UserKeyShredded:
		return true
	default:
		return false
	}
}

func eventNeedsRoomDirectoryProjection(event *evtv1.Event) bool {
	switch event.GetEvent().(type) {
	case *evtv1.Event_RoomNoticeChanged,
		*evtv1.Event_UserJoinedRoom,
		*evtv1.Event_UserLeftRoom,
		*evtv1.Event_RoomMemberRemoved,
		*evtv1.Event_RoomMemberBanned,
		*evtv1.Event_RoomMemberUnbanned,
		*evtv1.Event_RoomCreated,
		*evtv1.Event_RoomUpdated,
		*evtv1.Event_RoomArchived,
		*evtv1.Event_RoomUnarchived,
		*evtv1.Event_RoomUniversalChanged,
		*evtv1.Event_RoomSlowModeChanged,
		*evtv1.Event_RoomThreadingModeChanged,
		*evtv1.Event_RoomDeleted,
		*evtv1.Event_RoomFormatChanged,
		*evtv1.Event_RoomDefaultChanged,
		*evtv1.Event_RoomMembershipEventsVisibilityChanged:
		return true
	default:
		return false
	}
}

func eventNeedsCallStateProjection(event *evtv1.Event) bool {
	switch event.GetEvent().(type) {
	case *evtv1.Event_UserLeftRoom, *evtv1.Event_RoomMemberRemoved,
		*evtv1.Event_VoiceCallStarted,
		*evtv1.Event_VoiceCallParticipantJoined,
		*evtv1.Event_VoiceCallParticipantLeft,
		*evtv1.Event_VoiceCallEnded:
		return true
	default:
		return false
	}
}
