package exporter

import (
	"strings"
	"time"

	"google.golang.org/protobuf/proto"

	"github.com/chattocorp/chatto/cli/internal/core"
	evtv1 "github.com/chattocorp/chatto/cli/internal/pb/chatto/core/evt/v1"
	runtimestatev1 "github.com/chattocorp/chatto/cli/internal/pb/chatto/core/runtime_state/v1"
)

// activeAccountWindow is how far back an account's latest activity can be
// for chatto_accounts to count it as active. The window moves with the clock, so
// the gauge drops without new data.
const activeAccountWindow = 30 * 24 * time.Hour

// accountActivity derives the latest activity of each account from data that
// Chatto already stores. It stores nothing itself. Two sources count:
//
//   - EVT: the created_at of the user-initiated events in
//     userInitiatedEvent, credited to the event's actor.
//   - RUNTIME_STATE `credential_usage.bot.{botId}`: the latest use of a bot
//     API key or incoming webhook.
//
// Read-only use without new messages to mark as read leaves no trace, so it
// does not count.
type accountActivity struct {
	// events holds the latest user-initiated EVT event of each actor.
	events map[string]time.Time
	// credentials holds the latest credential use of each bot.
	credentials map[string]time.Time
}

func newAccountActivity() accountActivity {
	return accountActivity{
		events:      make(map[string]time.Time),
		credentials: make(map[string]time.Time),
	}
}

// applyEvent credits a user-initiated event to its actor. It skips the system
// actor and imported history, which are not use of this server.
func (a *accountActivity) applyEvent(event *evtv1.Event) {
	actorID := event.GetActorId()
	if actorID == "" || actorID == core.SystemActorID || event.GetImportContext() != nil || !userInitiatedEvent(event) {
		return
	}
	createdAt := event.GetCreatedAt()
	if !createdAt.IsValid() {
		return
	}
	if at := createdAt.AsTime(); at.After(a.events[actorID]) {
		a.events[actorID] = at
	}
}

// applyCredentialUsage replaces the latest credential use of one bot from a
// `credential_usage.bot.{botId}` entry. A removed or unreadable entry removes
// the bot's value.
func (a *accountActivity) applyCredentialUsage(key string, value []byte, removed bool) {
	botID, ok := strings.CutPrefix(key, core.CredentialUsageRuntimeStatePrefix)
	if !ok || botID == "" {
		return
	}
	delete(a.credentials, botID)
	if removed {
		return
	}
	var state runtimestatev1.CredentialUsageState
	if err := proto.Unmarshal(value, &state); err != nil {
		return
	}
	var latest time.Time
	for _, millis := range state.GetLastUsedUnixMillis() {
		if at := time.UnixMilli(millis); millis > 0 && at.After(latest) {
			latest = at
		}
	}
	if !latest.IsZero() {
		a.credentials[botID] = latest
	}
}

// activeSince reports whether the account's latest activity is at or after
// since.
func (a *accountActivity) activeSince(userID string, since time.Time) bool {
	return !a.events[userID].Before(since) || !a.credentials[userID].Before(since)
}

// userInitiatedEvent reports whether the actor of event did something on this
// server: signed in, changed something, or took part in a call. It lists
// events, not exclusions, so a new event type does not count until it is
// added here.
//
// It leaves out events that the server writes with an account as actor that
// did not act: user_joined_room (a new DM joins its recipient), automatic
// thread follows of mentioned users and root authors, codes and links that
// the server issued, failed sign-ins, and background processing.
func userInitiatedEvent(event *evtv1.Event) bool {
	switch e := event.GetEvent().(type) {
	case *evtv1.Event_ThreadFollowed:
		return userInitiatedThreadFollow(e.ThreadFollowed.GetSource())
	case
		// Signing in and session use.
		*evtv1.Event_LoginSucceeded,
		*evtv1.Event_LogoutSucceeded,
		*evtv1.Event_AuthCodeExchangeSucceeded,
		*evtv1.Event_BearerTokenIssued,
		*evtv1.Event_PasswordResetCompleted,
		*evtv1.Event_PrivilegedModeActivated,
		*evtv1.Event_PrivilegedModeDeactivated,
		*evtv1.Event_OauthConsentGranted,
		*evtv1.Event_OauthConsentDenied,
		*evtv1.Event_OauthScopedConsentGranted,
		*evtv1.Event_OauthScopedConsentDenied,
		// Content.
		*evtv1.Event_MessagePosted,
		*evtv1.Event_MessageEdited,
		*evtv1.Event_MessageRetracted,
		*evtv1.Event_MessagePinned,
		*evtv1.Event_MessageUnpinned,
		*evtv1.Event_ReactionAdded,
		*evtv1.Event_ReactionRemoved,
		*evtv1.Event_ThreadCreated,
		// Only a user unfollows a thread.
		*evtv1.Event_ThreadUnfollowed,
		// Rooms and membership done by the actor.
		*evtv1.Event_RoomCreated,
		*evtv1.Event_RoomInvitationCreated,
		*evtv1.Event_RoomInvitationAccepted,
		*evtv1.Event_RoomInvitationDeclined,
		*evtv1.Event_RoomMemberAdded,
		*evtv1.Event_RoomMemberRemoved,
		*evtv1.Event_InvitationCreated,
		// Calls.
		*evtv1.Event_VoiceCallParticipantJoined,
		// Profile and settings.
		*evtv1.Event_UserLoginChanged,
		*evtv1.Event_UserDisplayNameChanged,
		*evtv1.Event_UserBioChanged,
		*evtv1.Event_UserAvatarSet,
		*evtv1.Event_UserAvatarCleared,
		*evtv1.Event_UserCustomStatusSet,
		*evtv1.Event_UserCustomStatusCleared,
		*evtv1.Event_UserVerifiedEmailAdded,
		*evtv1.Event_UserPrimaryEmailChanged,
		*evtv1.Event_UserPasswordHashChanged,
		*evtv1.Event_UserExternalIdentityLinked,
		*evtv1.Event_UserExternalIdentityUnlinked,
		*evtv1.Event_UserServerPreferencesChanged,
		*evtv1.Event_UserTimezoneChanged,
		*evtv1.Event_UserTimezoneCleared,
		*evtv1.Event_UserTimeFormatChanged,
		*evtv1.Event_UserTimeFormatCleared,
		*evtv1.Event_UserTimezoneSharingChanged,
		*evtv1.Event_UserServerNotificationLevelSet,
		*evtv1.Event_UserServerNotificationLevelCleared,
		*evtv1.Event_UserRoomNotificationLevelSet,
		*evtv1.Event_UserRoomNotificationLevelCleared,
		*evtv1.Event_UserNotificationPolicyChanged,
		*evtv1.Event_UserRoomGroupNotificationPolicyChanged:
		return true
	}
	return false
}

// userInitiatedThreadFollow reports whether a follow comes from an action of
// its actor. The server follows a thread for a mentioned user and for the
// root author on the first reply; those users did not act.
func userInitiatedThreadFollow(source evtv1.ThreadFollowSource) bool {
	switch source {
	case evtv1.ThreadFollowSource_THREAD_FOLLOW_SOURCE_MANUAL,
		evtv1.ThreadFollowSource_THREAD_FOLLOW_SOURCE_POSTED_REPLY,
		evtv1.ThreadFollowSource_THREAD_FOLLOW_SOURCE_ROOT_AUTHOR_CREATED:
		return true
	}
	return false
}
