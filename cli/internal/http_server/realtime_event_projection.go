// SPDX-FileCopyrightText: 2026-present Chatto contributors
// SPDX-License-Identifier: AGPL-3.0-or-later

package http_server

import (
	"google.golang.org/protobuf/proto"

	"github.com/chattocorp/chatto/cli/internal/connectapi"
	"github.com/chattocorp/chatto/cli/internal/core"
	evtv1 "github.com/chattocorp/chatto/cli/internal/pb/chatto/core/evt/v1"
	pubsubv1 "github.com/chattocorp/chatto/cli/internal/pb/chatto/core/pubsub/v1"
	realtimev1 "github.com/chattocorp/chatto/cli/internal/pb/chatto/realtime/v1"
)

// projectRealtimeEvent explicitly maps one durable EVT event to the independent
// public catalogue. EVT field numbers and public field numbers need not match.
func projectRealtimeEvent(viewerID string, source *evtv1.Event) *realtimev1.RealtimeEvent {
	if source == nil || source.GetEvent() == nil || source.GetImportContext() != nil {
		return nil
	}
	target := &realtimev1.RealtimeEvent{Id: source.GetId(), CreatedAt: source.GetCreatedAt()}
	if roomID, ok := core.PendingInviteesChangedRoom(source, viewerID); ok {
		target.Event = &realtimev1.RealtimeEvent_PendingInviteesChanged{PendingInviteesChanged: &realtimev1.PendingInviteesChangedEvent{RoomId: roomID}}
		return target
	}
	// A public leave always names the departing member. Only the timeline
	// can additionally name a conversation participant who removed them.
	if left, ok := core.RoomDepartureOf(source); ok {
		target.ActorId = new(left.UserID)
		target.Event = &realtimev1.RealtimeEvent_UserLeftRoom{UserLeftRoom: &realtimev1.UserLeftRoomEvent{RoomId: left.RoomID}}
		return target
	}
	if source.GetActorId() != "" {
		target.ActorId = new(source.GetActorId())
	}
	switch e := source.GetEvent().(type) {
	case *evtv1.Event_RbacRoleCreated:
		target.Event = &realtimev1.RealtimeEvent_RoleCreated{RoleCreated: &realtimev1.RoleCreatedEvent{RoleName: e.RbacRoleCreated.GetRoleName()}}
	case *evtv1.Event_RbacRoleDisplayNameChanged:
		target.Event = &realtimev1.RealtimeEvent_RoleUpdated{RoleUpdated: &realtimev1.RoleUpdatedEvent{RoleName: e.RbacRoleDisplayNameChanged.GetRoleName()}}
	case *evtv1.Event_RbacRoleDescriptionChanged:
		target.Event = &realtimev1.RealtimeEvent_RoleUpdated{RoleUpdated: &realtimev1.RoleUpdatedEvent{RoleName: e.RbacRoleDescriptionChanged.GetRoleName()}}
	case *evtv1.Event_RbacRoleProtectionChanged:
		target.Event = &realtimev1.RealtimeEvent_RolePermissionsChanged{RolePermissionsChanged: &realtimev1.RolePermissionsChangedEvent{RoleName: e.RbacRoleProtectionChanged.GetRoleName()}}
	case *evtv1.Event_RbacRolePingableChanged:
		target.Event = &realtimev1.RealtimeEvent_RoleUpdated{RoleUpdated: &realtimev1.RoleUpdatedEvent{RoleName: e.RbacRolePingableChanged.GetRoleName()}}
	case *evtv1.Event_RbacRoleDeleted:
		target.Event = &realtimev1.RealtimeEvent_RoleDeleted{RoleDeleted: &realtimev1.RoleDeletedEvent{RoleName: e.RbacRoleDeleted.GetRoleName()}}
	case *evtv1.Event_RbacRolesReordered:
		target.Event = &realtimev1.RealtimeEvent_RolesReordered{RolesReordered: &realtimev1.RolesReorderedEvent{RoleNames: append([]string(nil), e.RbacRolesReordered.GetRoleNames()...)}}
	case *evtv1.Event_RbacScopedRoleAssigned:
		if viewerID == "" || e.RbacScopedRoleAssigned.GetAssignment().GetUserId() != viewerID {
			return nil
		}
		return privatePermissionChange(source, &realtimev1.ViewerPermissionsChangedEvent{
			Change: &realtimev1.ViewerPermissionsChangedEvent_LocalRoleAssigned{LocalRoleAssigned: &realtimev1.LocalRoleAssignedEvent{}},
		})
	case *evtv1.Event_RbacScopedRoleRevoked:
		if viewerID == "" || e.RbacScopedRoleRevoked.GetAssignment().GetUserId() != viewerID {
			return nil
		}
		return privatePermissionChange(source, &realtimev1.ViewerPermissionsChangedEvent{
			Change: &realtimev1.ViewerPermissionsChangedEvent_LocalRoleRevoked{LocalRoleRevoked: &realtimev1.LocalRoleRevokedEvent{}},
		})
	case *evtv1.Event_RbacRoleAssigned:
		v := e.RbacRoleAssigned
		target.Event = &realtimev1.RealtimeEvent_RoleAssigned{RoleAssigned: &realtimev1.RoleAssignedEvent{UserId: v.GetUserId(), RoleName: v.GetRoleName()}}
	case *evtv1.Event_RbacRoleRevoked:
		v := e.RbacRoleRevoked
		target.Event = &realtimev1.RealtimeEvent_RoleRevoked{RoleRevoked: &realtimev1.RoleRevokedEvent{UserId: v.GetUserId(), RoleName: v.GetRoleName()}}
	case *evtv1.Event_RbacPermissionGranted:
		return projectRealtimePermissionChange(target, viewerID, e.RbacPermissionGranted.GetSubject())
	case *evtv1.Event_RbacPermissionDenied:
		return projectRealtimePermissionChange(target, viewerID, e.RbacPermissionDenied.GetSubject())
	case *evtv1.Event_RbacPermissionCleared:
		return projectRealtimePermissionChange(target, viewerID, e.RbacPermissionCleared.GetSubject())
	case *evtv1.Event_RoomInvitationCreated:
		v := e.RoomInvitationCreated
		target.Event = &realtimev1.RealtimeEvent_RoomInvitationCreated{RoomInvitationCreated: &realtimev1.RoomInvitationCreatedEvent{RoomId: v.GetRoomId(), InvitationId: v.GetInvitationId()}}
	case *evtv1.Event_RoomInvitationAccepted:
		v := e.RoomInvitationAccepted
		target.Event = &realtimev1.RealtimeEvent_RoomInvitationAccepted{RoomInvitationAccepted: &realtimev1.RoomInvitationAcceptedEvent{RoomId: v.GetRoomId(), InvitationId: v.GetInvitationId()}}
	case *evtv1.Event_RoomInvitationDeclined:
		v := e.RoomInvitationDeclined
		target.Event = &realtimev1.RealtimeEvent_RoomInvitationDeclined{RoomInvitationDeclined: &realtimev1.RoomInvitationDeclinedEvent{RoomId: v.GetRoomId(), InvitationId: v.GetInvitationId()}}
	case *evtv1.Event_RoomCreated:
		v := e.RoomCreated
		target.Event = &realtimev1.RealtimeEvent_RoomCreated{RoomCreated: &realtimev1.RoomCreatedEvent{RoomId: v.GetRoomId(), Name: v.GetName(), Description: v.GetDescription(), Kind: connectapi.APIRoomKind(v.GetKind()), Universal: v.GetUniversal(), DefaultRoom: v.GetDefaultRoom(), ThreadingMode: connectapi.APIRoomThreadingModeValue(v.GetThreadingMode()), Private: v.GetPrivate(), Format: connectapi.APIRoomFormat(v.GetFormat())}}
	case *evtv1.Event_RoomUpdated:
		v := e.RoomUpdated
		target.Event = &realtimev1.RealtimeEvent_RoomUpdated{RoomUpdated: &realtimev1.RoomUpdatedEvent{RoomId: v.GetRoomId(), Name: v.GetName(), Description: v.GetDescription()}}
	case *evtv1.Event_RoomDeleted:
		target.Event = &realtimev1.RealtimeEvent_RoomDeleted{RoomDeleted: &realtimev1.RoomDeletedEvent{RoomId: e.RoomDeleted.GetRoomId()}}
	case *evtv1.Event_RoomArchived:
		target.Event = &realtimev1.RealtimeEvent_RoomArchived{RoomArchived: &realtimev1.RoomArchivedEvent{RoomId: e.RoomArchived.GetRoomId()}}
	case *evtv1.Event_RoomUnarchived:
		target.Event = &realtimev1.RealtimeEvent_RoomUnarchived{RoomUnarchived: &realtimev1.RoomUnarchivedEvent{RoomId: e.RoomUnarchived.GetRoomId()}}
	case *evtv1.Event_RoomUniversalChanged:
		v := e.RoomUniversalChanged
		target.Event = &realtimev1.RealtimeEvent_RoomUniversalChanged{RoomUniversalChanged: &realtimev1.RoomUniversalChangedEvent{RoomId: v.GetRoomId(), Universal: v.GetUniversal()}}
	case *evtv1.Event_RoomSlowModeChanged:
		v := e.RoomSlowModeChanged
		threadSeconds := v.GetSlowModeSeconds()
		if v.ThreadSlowModeSeconds != nil {
			threadSeconds = v.GetThreadSlowModeSeconds()
		}
		target.Event = &realtimev1.RealtimeEvent_RoomSlowModeChanged{RoomSlowModeChanged: &realtimev1.RoomSlowModeChangedEvent{RoomId: v.GetRoomId(), SlowModeSeconds: v.GetSlowModeSeconds(), ThreadSlowModeSeconds: &threadSeconds}}
	case *evtv1.Event_RoomNoticeChanged:
		target.Event = &realtimev1.RealtimeEvent_RoomNoticeChanged{RoomNoticeChanged: &realtimev1.RoomNoticeChangedEvent{RoomId: e.RoomNoticeChanged.GetRoomId()}}
	case *evtv1.Event_RoomThreadingModeChanged:
		v := e.RoomThreadingModeChanged
		target.Event = &realtimev1.RealtimeEvent_RoomThreadingModeChanged{RoomThreadingModeChanged: &realtimev1.RoomThreadingModeChangedEvent{RoomId: v.GetRoomId(), ThreadingMode: connectapi.APIRoomThreadingModeValue(v.GetThreadingMode())}}
	case *evtv1.Event_RoomFormatChanged:
		v := e.RoomFormatChanged
		target.Event = &realtimev1.RealtimeEvent_RoomFormatChanged{RoomFormatChanged: &realtimev1.RoomFormatChangedEvent{RoomId: v.GetRoomId(), Format: connectapi.APIRoomFormat(v.GetFormat())}}
	case *evtv1.Event_RoomDefaultChanged:
		v := e.RoomDefaultChanged
		target.Event = &realtimev1.RealtimeEvent_RoomDefaultChanged{RoomDefaultChanged: &realtimev1.RoomDefaultChangedEvent{RoomId: v.GetRoomId(), DefaultRoom: v.GetDefaultRoom()}}
	case *evtv1.Event_RoomMembershipEventsVisibilityChanged:
		v := e.RoomMembershipEventsVisibilityChanged
		target.Event = &realtimev1.RealtimeEvent_RoomMembershipEventsVisibilityChanged{RoomMembershipEventsVisibilityChanged: &realtimev1.RoomMembershipEventsVisibilityChangedEvent{RoomId: v.GetRoomId(), ShowMembershipEvents: v.GetShowMembershipEvents()}}
	case *evtv1.Event_UserJoinedRoom:
		target.Event = &realtimev1.RealtimeEvent_UserJoinedRoom{UserJoinedRoom: &realtimev1.UserJoinedRoomEvent{RoomId: e.UserJoinedRoom.GetRoomId()}}
	case *evtv1.Event_RoomGroupCreated,
		*evtv1.Event_RoomGroupUpdated,
		*evtv1.Event_RoomGroupDeleted,
		*evtv1.Event_RoomAddedToGroup,
		*evtv1.Event_RoomRemovedFromGroup,
		*evtv1.Event_RoomsInGroupReordered,
		*evtv1.Event_SidebarLinkAddedToGroup,
		*evtv1.Event_SidebarLinkUpdated,
		*evtv1.Event_SidebarLinkRemovedFromGroup,
		*evtv1.Event_SidebarGroupEntriesReordered,
		*evtv1.Event_RoomGroupsReordered:
		target.Event = &realtimev1.RealtimeEvent_RoomLayoutChanged{RoomLayoutChanged: &realtimev1.RoomLayoutChangedEvent{}}
	case *evtv1.Event_VoiceCallParticipantJoined:
		v := e.VoiceCallParticipantJoined
		target.Event = &realtimev1.RealtimeEvent_VoiceCallParticipantJoined{VoiceCallParticipantJoined: &realtimev1.VoiceCallParticipantJoinedEvent{RoomId: v.GetRoomId(), CallId: v.GetCallId()}}
	case *evtv1.Event_VoiceCallParticipantLeft:
		v := e.VoiceCallParticipantLeft
		target.Event = &realtimev1.RealtimeEvent_VoiceCallParticipantLeft{VoiceCallParticipantLeft: &realtimev1.VoiceCallParticipantLeftEvent{RoomId: v.GetRoomId(), CallId: v.GetCallId()}}
	case *evtv1.Event_VoiceCallStarted:
		v := e.VoiceCallStarted
		target.Event = &realtimev1.RealtimeEvent_VoiceCallStarted{VoiceCallStarted: &realtimev1.VoiceCallStartedEvent{RoomId: v.GetRoomId(), CallId: v.GetCallId()}}
	case *evtv1.Event_VoiceCallEnded:
		v := e.VoiceCallEnded
		target.Event = &realtimev1.RealtimeEvent_VoiceCallEnded{VoiceCallEnded: &realtimev1.VoiceCallEndedEvent{RoomId: v.GetRoomId(), CallId: v.GetCallId()}}
	case *evtv1.Event_MessagePosted:
		v := e.MessagePosted
		if v.GetHistoricalImport() {
			return nil
		}
		target.Event = &realtimev1.RealtimeEvent_MessagePosted{MessagePosted: &realtimev1.MessagePostedEvent{RoomId: v.GetRoomId(), InReplyTo: v.GetInReplyTo(), ThreadRootEventId: v.GetInThread(), EchoOfEventId: v.GetEchoOfEventId(), EchoFromThreadRootEventId: v.GetEchoFromThreadRootEventId(), Mentions: realtimeMentions(viewerID, v.GetMentions())}}
	case *evtv1.Event_MessageEdited:
		v := e.MessageEdited
		target.Event = &realtimev1.RealtimeEvent_MessageEdited{MessageEdited: &realtimev1.MessageEditedEvent{RoomId: v.GetRoomId(), MessageEventId: v.GetEventId()}}
	case *evtv1.Event_MessageRetracted:
		v := e.MessageRetracted
		target.Event = &realtimev1.RealtimeEvent_MessageRetracted{MessageRetracted: &realtimev1.MessageRetractedEvent{RoomId: v.GetRoomId(), MessageEventId: v.GetEventId()}}
	case *evtv1.Event_MessagePinned:
		v := e.MessagePinned
		target.Event = &realtimev1.RealtimeEvent_MessagePinned{MessagePinned: &realtimev1.MessagePinnedEvent{RoomId: v.GetRoomId(), MessageEventId: v.GetMessageEventId()}}
	case *evtv1.Event_MessageUnpinned:
		v := e.MessageUnpinned
		target.Event = &realtimev1.RealtimeEvent_MessageUnpinned{MessageUnpinned: &realtimev1.MessageUnpinnedEvent{RoomId: v.GetRoomId(), MessageEventId: v.GetMessageEventId()}}
	case *evtv1.Event_ThreadCreated:
		v := e.ThreadCreated
		if v.GetHistoricalImport() {
			return nil
		}
		target.Event = &realtimev1.RealtimeEvent_ThreadCreated{ThreadCreated: &realtimev1.ThreadCreatedEvent{RoomId: v.GetRoomId(), ThreadRootEventId: v.GetThreadRootEventId()}}
	case *evtv1.Event_AssetProcessingStarted:
		v := e.AssetProcessingStarted
		target.Event = &realtimev1.RealtimeEvent_AssetProcessingStarted{AssetProcessingStarted: &realtimev1.AssetProcessingStartedEvent{AssetId: v.GetAssetId(), MessageEventId: v.GetMessageEventId()}}
	case *evtv1.Event_AssetProcessingSucceeded:
		v := e.AssetProcessingSucceeded
		target.Event = &realtimev1.RealtimeEvent_AssetProcessingSucceeded{AssetProcessingSucceeded: &realtimev1.AssetProcessingSucceededEvent{AssetId: v.GetAssetId(), MessageEventId: v.GetMessageEventId()}}
	case *evtv1.Event_AssetProcessingFailed:
		v := e.AssetProcessingFailed
		target.Event = &realtimev1.RealtimeEvent_AssetProcessingFailed{AssetProcessingFailed: &realtimev1.AssetProcessingFailedEvent{AssetId: v.GetAssetId(), FailureCode: realtimeAssetProcessingFailureCode(v.GetFailureCode()), MessageEventId: v.GetMessageEventId()}}
	case *evtv1.Event_AssetDeleted:
		target.Event = &realtimev1.RealtimeEvent_AssetDeleted{AssetDeleted: &realtimev1.AssetDeletedEvent{AssetId: e.AssetDeleted.GetAssetId()}}
	case *evtv1.Event_CustomEmojiCreated:
		target.Event = &realtimev1.RealtimeEvent_CustomEmojiCreated{CustomEmojiCreated: &realtimev1.CustomEmojiCreatedEvent{CustomEmojiId: e.CustomEmojiCreated.GetEmojiId()}}
	case *evtv1.Event_CustomEmojiImageReplaced:
		target.Event = &realtimev1.RealtimeEvent_CustomEmojiImageReplaced{CustomEmojiImageReplaced: &realtimev1.CustomEmojiImageReplacedEvent{CustomEmojiId: e.CustomEmojiImageReplaced.GetEmojiId()}}
	case *evtv1.Event_CustomEmojiDeleted:
		target.Event = &realtimev1.RealtimeEvent_CustomEmojiDeleted{CustomEmojiDeleted: &realtimev1.CustomEmojiDeletedEvent{CustomEmojiId: e.CustomEmojiDeleted.GetEmojiId(), Name: e.CustomEmojiDeleted.GetName()}}
	case *evtv1.Event_ServerMotdChanged:
		target.Event = &realtimev1.RealtimeEvent_ServerMotdChanged{ServerMotdChanged: &realtimev1.ServerMotdChangedEvent{Motd: e.ServerMotdChanged.GetMotd()}}
	case *evtv1.Event_ServerNameChanged,
		*evtv1.Event_ServerDescriptionChanged,
		*evtv1.Event_ServerLogoSet,
		*evtv1.Event_ServerLogoCleared,
		*evtv1.Event_ServerBannerSet,
		*evtv1.Event_ServerBannerCleared:
		target.Event = &realtimev1.RealtimeEvent_ServerProfileChanged{ServerProfileChanged: &realtimev1.ServerProfileChangedEvent{}}
	case *evtv1.Event_UserAccountCreated:
		v := e.UserAccountCreated
		target.Event = &realtimev1.RealtimeEvent_UserAccountCreated{UserAccountCreated: &realtimev1.UserAccountCreatedEvent{UserId: v.GetUserId(), IsBot: v.GetIsBot()}}
	case *evtv1.Event_UserLoginChanged,
		*evtv1.Event_UserDisplayNameChanged,
		*evtv1.Event_UserAvatarSet,
		*evtv1.Event_UserAvatarCleared,
		*evtv1.Event_UserCustomStatusSet,
		*evtv1.Event_UserCustomStatusCleared,
		*evtv1.Event_UserBioChanged,
		*evtv1.Event_AssetCreated:
		userID := core.UserIDOfPublicProfileEvent(source)
		target.Event = &realtimev1.RealtimeEvent_UserProfileChanged{UserProfileChanged: &realtimev1.UserProfileChangedEvent{UserId: userID}}
	case *evtv1.Event_UserAccountDeleted:
		target.Event = &realtimev1.RealtimeEvent_UserAccountDeleted{UserAccountDeleted: &realtimev1.UserAccountDeletedEvent{UserId: e.UserAccountDeleted.GetUserId()}}
	case *evtv1.Event_UserKeyShreddingRequested:
		// Account deletion records this request first. From this fact, reads
		// return the user's profile and messages as deleted, so clients must
		// discard their copies now. The account-deleted fact follows and maps
		// to the same public event; clients apply it a second time safely.
		target.Event = &realtimev1.RealtimeEvent_UserAccountDeleted{UserAccountDeleted: &realtimev1.UserAccountDeletedEvent{UserId: e.UserKeyShreddingRequested.GetUserId()}}
	case *evtv1.Event_UserAccountDeactivationChanged:
		v := e.UserAccountDeactivationChanged
		target.ActorId = nil
		target.Event = &realtimev1.RealtimeEvent_UserAccountDeactivationChanged{UserAccountDeactivationChanged: &realtimev1.UserAccountDeactivationChangedEvent{UserId: v.GetUserId(), Deactivated: v.GetDeactivated()}}
	case *evtv1.Event_ThreadFollowed:
		v := e.ThreadFollowed
		target.Event = &realtimev1.RealtimeEvent_ThreadViewerStateChanged{ThreadViewerStateChanged: &realtimev1.ThreadViewerStateChangedEvent{RoomId: v.GetRoomId(), ThreadRootEventId: v.GetThreadRootEventId(), IsFollowing: true}}
	case *evtv1.Event_ThreadUnfollowed:
		v := e.ThreadUnfollowed
		target.Event = &realtimev1.RealtimeEvent_ThreadViewerStateChanged{ThreadViewerStateChanged: &realtimev1.ThreadViewerStateChangedEvent{RoomId: v.GetRoomId(), ThreadRootEventId: v.GetThreadRootEventId(), IsFollowing: false}}
	case *evtv1.Event_ReactionAdded:
		v := e.ReactionAdded
		if v.GetHistoricalImport() {
			return nil
		}
		target.Event = &realtimev1.RealtimeEvent_ReactionAdded{ReactionAdded: &realtimev1.ReactionAddedEvent{RoomId: v.GetRoomId(), MessageEventId: v.GetMessageEventId(), Emoji: v.GetEmoji()}}
	case *evtv1.Event_ReactionRemoved:
		v := e.ReactionRemoved
		target.Event = &realtimev1.RealtimeEvent_ReactionRemoved{ReactionRemoved: &realtimev1.ReactionRemovedEvent{RoomId: v.GetRoomId(), MessageEventId: v.GetMessageEventId(), Emoji: v.GetEmoji()}}
	default:
		return nil
	}
	return target
}

// Permission events disclose no scope or decision. User-specific decisions are
// visible only to their subject; public role names are already in RoleService.
func projectRealtimePermissionChange(target *realtimev1.RealtimeEvent, viewerID string, subject *evtv1.RbacPermissionSubject) *realtimev1.RealtimeEvent {
	switch subject.GetKind() {
	case evtv1.RbacPermissionSubjectKind_RBAC_PERMISSION_SUBJECT_KIND_ROLE:
		if subject.GetId() == "" {
			target.Event = &realtimev1.RealtimeEvent_ViewerPermissionsChanged{ViewerPermissionsChanged: &realtimev1.ViewerPermissionsChangedEvent{}}
			return target
		}
		target.Event = &realtimev1.RealtimeEvent_RolePermissionsChanged{RolePermissionsChanged: &realtimev1.RolePermissionsChangedEvent{RoleName: subject.GetId()}}
	case evtv1.RbacPermissionSubjectKind_RBAC_PERMISSION_SUBJECT_KIND_USER:
		if subject.GetId() != viewerID {
			return nil
		}
		target.Event = &realtimev1.RealtimeEvent_ViewerPermissionsChanged{ViewerPermissionsChanged: &realtimev1.ViewerPermissionsChangedEvent{}}
	default:
		// Legacy permission facts can lack a typed subject. Do not silently
		// skip an authorization change whose recipients cannot be determined.
		target.Event = &realtimev1.RealtimeEvent_ViewerPermissionsChanged{ViewerPermissionsChanged: &realtimev1.ViewerPermissionsChangedEvent{}}
	}
	return target
}

// A local change may concern a target that the viewer can no longer see.
// Do not disclose the actor, role, target or a bot owner's assignment.
func privatePermissionChange(source *evtv1.Event, change *realtimev1.ViewerPermissionsChangedEvent) *realtimev1.RealtimeEvent {
	return &realtimev1.RealtimeEvent{
		Id: source.GetId(), CreatedAt: source.GetCreatedAt(),
		Event: &realtimev1.RealtimeEvent_ViewerPermissionsChanged{ViewerPermissionsChanged: change},
	}
}

// A bot's owner ceiling can depend on any role. Deleted roles no longer retain
// their former assignments, so role authority changes conservatively notify
// bots without disclosing their owner's roles or private decisions.
func rbacMayChangeBotAuthority(event *evtv1.Event, ownerID, botID string) bool {
	var subject *evtv1.RbacPermissionSubject
	switch e := event.GetEvent().(type) {
	case *evtv1.Event_RbacScopedRoleAssigned:
		return e.RbacScopedRoleAssigned.GetAssignment().GetUserId() == ownerID
	case *evtv1.Event_RbacScopedRoleRevoked:
		return e.RbacScopedRoleRevoked.GetAssignment().GetUserId() == ownerID
	case *evtv1.Event_RbacRoleAssigned:
		return e.RbacRoleAssigned.GetUserId() == ownerID
	case *evtv1.Event_RbacRoleRevoked:
		return e.RbacRoleRevoked.GetUserId() == ownerID
	case *evtv1.Event_RbacRoleDeleted:
		return true
	case *evtv1.Event_RbacPermissionGranted:
		subject = e.RbacPermissionGranted.GetSubject()
	case *evtv1.Event_RbacPermissionDenied:
		subject = e.RbacPermissionDenied.GetSubject()
	case *evtv1.Event_RbacPermissionCleared:
		subject = e.RbacPermissionCleared.GetSubject()
	default:
		return false
	}
	return subject.GetKind() != evtv1.RbacPermissionSubjectKind_RBAC_PERMISSION_SUBJECT_KIND_USER ||
		subject.GetId() == ownerID || subject.GetId() == botID
}

// projectRealtimePubSubEvent admits one restricted pubsub variant into the
// public union. Pubsub variants use public payload types directly, but the
// returned event is a deep copy because later authorization can remove fields
// for one viewer.
func projectRealtimePubSubEvent(source *pubsubv1.PubSubEvent) *realtimev1.RealtimeEvent {
	if source == nil || source.GetEvent() == nil {
		return nil
	}
	target := &realtimev1.RealtimeEvent{Id: source.GetId(), CreatedAt: source.GetCreatedAt()}
	if source.GetActorId() != "" {
		target.ActorId = new(source.GetActorId())
	}
	switch e := source.GetEvent().(type) {
	case *pubsubv1.PubSubEvent_ThreadViewerStateChanged:
		target.Event = &realtimev1.RealtimeEvent_ThreadViewerStateChanged{ThreadViewerStateChanged: e.ThreadViewerStateChanged}
	case *pubsubv1.PubSubEvent_ViewerPresencePreferenceChanged:
		target.Event = &realtimev1.RealtimeEvent_ViewerPresencePreferenceChanged{ViewerPresencePreferenceChanged: e.ViewerPresencePreferenceChanged}
	case *pubsubv1.PubSubEvent_MessageUiInteractionRequested:
		target.Event = &realtimev1.RealtimeEvent_MessageUiInteractionRequested{MessageUiInteractionRequested: e.MessageUiInteractionRequested}
	case *pubsubv1.PubSubEvent_MessageUiChanged:
		target.Event = &realtimev1.RealtimeEvent_MessageUiChanged{MessageUiChanged: e.MessageUiChanged}
	case *pubsubv1.PubSubEvent_UserTyping:
		target.Event = &realtimev1.RealtimeEvent_UserTyping{UserTyping: e.UserTyping}
	case *pubsubv1.PubSubEvent_PresenceChanged:
		target.Event = &realtimev1.RealtimeEvent_PresenceChanged{PresenceChanged: e.PresenceChanged}
	case *pubsubv1.PubSubEvent_NotificationOccurrencesChanged:
		target.Event = &realtimev1.RealtimeEvent_NotificationOccurrencesChanged{NotificationOccurrencesChanged: e.NotificationOccurrencesChanged}
	case *pubsubv1.PubSubEvent_NotificationUnreadStateChanged:
		target.Event = &realtimev1.RealtimeEvent_NotificationUnreadStateChanged{NotificationUnreadStateChanged: e.NotificationUnreadStateChanged}
	case *pubsubv1.PubSubEvent_RoomReadStateChanged:
		target.Event = &realtimev1.RealtimeEvent_RoomReadStateChanged{RoomReadStateChanged: e.RoomReadStateChanged}
	default:
		return nil
	}
	return proto.Clone(target).(*realtimev1.RealtimeEvent)
}

func realtimeAssetProcessingFailureCode(value evtv1.AssetProcessingFailureCode) realtimev1.AssetProcessingFailureCode {
	switch value {
	case evtv1.AssetProcessingFailureCode_ASSET_PROCESSING_FAILURE_CODE_PROCESSING_FAILED:
		return realtimev1.AssetProcessingFailureCode_ASSET_PROCESSING_FAILURE_CODE_PROCESSING_FAILED
	case evtv1.AssetProcessingFailureCode_ASSET_PROCESSING_FAILURE_CODE_SOURCE_MISSING:
		return realtimev1.AssetProcessingFailureCode_ASSET_PROCESSING_FAILURE_CODE_SOURCE_MISSING
	default:
		return realtimev1.AssetProcessingFailureCode_ASSET_PROCESSING_FAILURE_CODE_UNSPECIFIED
	}
}

// realtimeMentions keeps each target once and retains the viewer's original
// recipient decision. It never expands recipients from current room state.
func realtimeMentions(viewerID string, values []*evtv1.MessageMention) []*realtimev1.MessageMention {
	var result []*realtimev1.MessageMention
	type targetKey struct{ kind, id string }
	targets := make(map[targetKey]*realtimev1.MessageMention)
	for _, v := range values {
		if v.GetUserId() == "" {
			continue
		}
		var key targetKey
		m := &realtimev1.MessageMention{}
		switch c := v.GetCause().(type) {
		case *evtv1.MessageMention_Direct:
			key = targetKey{"direct", v.GetUserId()}
			m.Cause = &realtimev1.MessageMention_Direct{Direct: &realtimev1.DirectUserMention{UserId: v.GetUserId()}}
		case *evtv1.MessageMention_Role:
			if c.Role.GetRoleName() == "" {
				continue
			}
			key = targetKey{"role", c.Role.GetRoleName()}
			m.Cause = &realtimev1.MessageMention_Role{Role: &realtimev1.RoleMessageMention{RoleName: c.Role.GetRoleName()}}
		case *evtv1.MessageMention_Here:
			key = targetKey{kind: "here"}
			m.Cause = &realtimev1.MessageMention_Here{Here: &realtimev1.HereMessageMention{}}
		case *evtv1.MessageMention_All:
			key = targetKey{kind: "all"}
			m.Cause = &realtimev1.MessageMention_All{All: &realtimev1.AllMessageMention{}}
		default:
			continue
		}
		if existing := targets[key]; existing != nil {
			m = existing
		} else {
			targets[key] = m
			result = append(result, m)
		}
		m.IncludesViewer = m.GetIncludesViewer() || v.GetUserId() == viewerID
	}
	return result
}
