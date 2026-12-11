package exporter

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/chattocorp/chatto/cli/internal/core"
	evtv1 "github.com/chattocorp/chatto/cli/internal/pb/chatto/core/evt/v1"
	runtimestatev1 "github.com/chattocorp/chatto/cli/internal/pb/chatto/core/runtime_state/v1"
)

func TestActiveAccounts(t *testing.T) {
	now := time.Date(2026, 12, 11, 12, 0, 0, 0, time.UTC)
	ago := func(d time.Duration) time.Time { return now.Add(-d) }

	at := func(actorID string, when time.Time, event *evtv1.Event) *evtv1.Event {
		event.ActorId = actorID
		event.CreatedAt = timestamppb.New(when)
		return event
	}
	login := func(actorID string, when time.Time) *evtv1.Event {
		return at(actorID, when, &evtv1.Event{Event: &evtv1.Event_LoginSucceeded{LoginSucceeded: &evtv1.LoginSucceededEvent{}}})
	}
	posted := func(actorID string, when time.Time) *evtv1.Event {
		return at(actorID, when, &evtv1.Event{Event: &evtv1.Event_MessagePosted{MessagePosted: &evtv1.MessagePostedEvent{RoomId: "R1"}}})
	}
	reacted := func(actorID string, when time.Time) *evtv1.Event {
		return at(actorID, when, &evtv1.Event{Event: &evtv1.Event_ReactionAdded{ReactionAdded: &evtv1.ReactionAddedEvent{}}})
	}
	joinedCall := func(actorID string, when time.Time) *evtv1.Event {
		return at(actorID, when, &evtv1.Event{Event: &evtv1.Event_VoiceCallParticipantJoined{VoiceCallParticipantJoined: &evtv1.CallParticipantJoinedEvent{}}})
	}
	renamed := func(actorID string, when time.Time) *evtv1.Event {
		return at(actorID, when, &evtv1.Event{Event: &evtv1.Event_UserDisplayNameChanged{UserDisplayNameChanged: &evtv1.UserDisplayNameChangedEvent{UserId: actorID}}})
	}
	acceptedInvitation := func(actorID string, when time.Time) *evtv1.Event {
		return at(actorID, when, &evtv1.Event{Event: &evtv1.Event_RoomInvitationAccepted{RoomInvitationAccepted: &evtv1.RoomInvitationAcceptedEvent{RecipientId: actorID}}})
	}
	followed := func(actorID string, source evtv1.ThreadFollowSource, when time.Time) *evtv1.Event {
		return at(actorID, when, &evtv1.Event{Event: &evtv1.Event_ThreadFollowed{ThreadFollowed: &evtv1.ThreadFollowedEvent{UserId: actorID, Source: source}}})
	}
	joinedRoom := func(actorID string, when time.Time) *evtv1.Event {
		return at(actorID, when, &evtv1.Event{Event: &evtv1.Event_UserJoinedRoom{UserJoinedRoom: &evtv1.UserJoinedRoomEvent{RoomId: "R1"}}})
	}
	loginFailed := func(actorID string, when time.Time) *evtv1.Event {
		return at(actorID, when, &evtv1.Event{Event: &evtv1.Event_LoginFailed{LoginFailed: &evtv1.LoginFailedEvent{}}})
	}
	memberAdded := func(actorID, userID string, when time.Time) *evtv1.Event {
		return at(actorID, when, &evtv1.Event{Event: &evtv1.Event_RoomMemberAdded{RoomMemberAdded: &evtv1.RoomMemberAddedEvent{RoomId: "R1", UserId: userID}}})
	}
	imported := func(event *evtv1.Event) *evtv1.Event {
		event.ImportContext = &evtv1.ImportContext{}
		return event
	}
	deleted := func(userID string) *evtv1.Event {
		return &evtv1.Event{Event: &evtv1.Event_UserAccountDeleted{UserAccountDeleted: &evtv1.UserAccountDeletedEvent{UserId: userID}}}
	}

	// U1 and U2 are verified humans, B1 is a bot, and UN is an unverified
	// human. ADMIN is not an account that counts.
	accounts := []*evtv1.Event{
		{Event: &evtv1.Event_UserVerifiedEmailAdded{UserVerifiedEmailAdded: &evtv1.UserVerifiedEmailAddedEvent{UserId: "U1", EncryptedEmail: &evtv1.EncryptedUserString{}}}},
		{Event: &evtv1.Event_UserVerifiedEmailAdded{UserVerifiedEmailAdded: &evtv1.UserVerifiedEmailAddedEvent{UserId: "U2", EncryptedEmail: &evtv1.EncryptedUserString{}}}},
		{Event: &evtv1.Event_UserAccountCreated{UserAccountCreated: &evtv1.UserAccountCreatedEvent{
			UserId: "B1", IsBot: true, BotOwnerUserId: "U1",
			EncryptedLogin: &evtv1.EncryptedUserString{}, EncryptedDisplayName: &evtv1.EncryptedUserString{},
		}}},
		{Event: &evtv1.Event_UserAccountCreated{UserAccountCreated: &evtv1.UserAccountCreatedEvent{UserId: "UN"}}},
	}

	const sessionTTL = 90 * 24 * time.Hour
	type session struct {
		key     string
		value   []byte
		removed bool
	}
	mustJSON := func(v any) []byte {
		value, err := json.Marshal(v)
		require.NoError(t, err)
		return value
	}
	// cookie is a browser session that was created at created and last
	// renewed at renewed.
	cookie := func(key, userID string, created, renewed time.Time) session {
		return session{key: core.AuthTokenRuntimeStatePrefix + key, value: mustJSON(core.AuthTokenData{
			UserID: userID, Kind: core.AuthTokenKindFirstPartySession, Presentation: core.AuthTokenPresentationCookie,
			CreatedAt: created, ExpiresAt: renewed.Add(sessionTTL),
		})}
	}
	accessRecord := func(key, userID string, created time.Time) session {
		return session{key: core.AuthTokenRuntimeStatePrefix + key, value: mustJSON(core.AuthTokenData{
			UserID: userID, Kind: core.AuthTokenKindFirstPartySession, Presentation: core.AuthTokenPresentationBearer,
			CreatedAt: created, ExpiresAt: created.Add(15 * time.Minute),
		})}
	}
	// app is a bearer session that was created at created and last refreshed
	// at rotated.
	app := func(key, userID string, created, rotated time.Time) session {
		return session{key: core.RenewableSessionRuntimeStatePrefix + key, value: mustJSON(core.RenewableSession{
			UserID: userID, Kind: core.AuthTokenKindFirstPartySession,
			CreatedAt: created, ExpiresAt: created.Add(sessionTTL), LastRotatedAt: rotated,
		})}
	}
	removed := func(s session) session {
		s.value, s.removed = nil, true
		return s
	}
	type usage struct {
		botID   string
		lastUse time.Time
		removed bool
		invalid bool
	}
	tests := []struct {
		name        string
		events      []*evtv1.Event
		usages      []usage
		sessions    []session
		at          time.Time
		human, bots int
	}{
		{name: "no activity"},
		{name: "signed in", events: []*evtv1.Event{login("U1", ago(time.Hour))}, human: 1},
		{name: "posted a message", events: []*evtv1.Event{posted("U1", ago(time.Hour))}, human: 1},
		{name: "reacted", events: []*evtv1.Event{reacted("U1", ago(time.Hour))}, human: 1},
		{name: "joined a call", events: []*evtv1.Event{joinedCall("U1", ago(time.Hour))}, human: 1},
		{name: "changed the profile", events: []*evtv1.Event{renamed("U1", ago(time.Hour))}, human: 1},
		{name: "accepted an invitation", events: []*evtv1.Event{acceptedInvitation("U1", ago(time.Hour))}, human: 1},
		{name: "two active humans", events: []*evtv1.Event{login("U1", ago(time.Hour)), posted("U2", ago(time.Hour))}, human: 2},
		{name: "followed a thread", events: []*evtv1.Event{followed("U1", evtv1.ThreadFollowSource_THREAD_FOLLOW_SOURCE_MANUAL, ago(time.Hour))}, human: 1},
		{name: "followed by a reply", events: []*evtv1.Event{followed("U1", evtv1.ThreadFollowSource_THREAD_FOLLOW_SOURCE_POSTED_REPLY, ago(time.Hour))}, human: 1},
		{name: "followed by creating a thread", events: []*evtv1.Event{followed("U1", evtv1.ThreadFollowSource_THREAD_FOLLOW_SOURCE_ROOT_AUTHOR_CREATED, ago(time.Hour))}, human: 1},
		{name: "followed because mentioned", events: []*evtv1.Event{followed("U1", evtv1.ThreadFollowSource_THREAD_FOLLOW_SOURCE_DIRECT_MENTION, ago(time.Hour))}},
		{name: "followed as root author of a reply", events: []*evtv1.Event{followed("U1", evtv1.ThreadFollowSource_THREAD_FOLLOW_SOURCE_ROOT_AUTHOR, ago(time.Hour))}},
		{name: "followed without a source", events: []*evtv1.Event{followed("U1", evtv1.ThreadFollowSource_THREAD_FOLLOW_SOURCE_UNSPECIFIED, ago(time.Hour))}},
		{name: "system actor", events: []*evtv1.Event{renamed(core.SystemActorID, ago(time.Hour))}},
		{name: "imported history", events: []*evtv1.Event{imported(posted("U1", ago(time.Hour)))}},
		{name: "server-written room join", events: []*evtv1.Event{joinedRoom("U1", ago(time.Hour))}},
		{name: "failed sign-in", events: []*evtv1.Event{loginFailed("U1", ago(time.Hour))}},
		{name: "added by an admin", events: []*evtv1.Event{memberAdded("ADMIN", "U1", ago(time.Hour))}},
		{name: "event without a time", events: []*evtv1.Event{{ActorId: "U1", Event: &evtv1.Event_LoginSucceeded{LoginSucceeded: &evtv1.LoginSucceededEvent{}}}}},
		{name: "unverified human", events: []*evtv1.Event{login("UN", ago(time.Hour))}},
		{name: "deleted account", events: []*evtv1.Event{login("U1", ago(time.Hour)), deleted("U1")}},
		{name: "exactly 30 days ago", events: []*evtv1.Event{login("U1", ago(activeAccountWindow))}, human: 1},
		{name: "just over 30 days ago", events: []*evtv1.Event{login("U1", ago(activeAccountWindow+time.Millisecond))}},
		{name: "latest event counts", events: []*evtv1.Event{login("U1", ago(time.Hour)), login("U1", ago(40*24*time.Hour))}, human: 1},
		{name: "expires as time passes", events: []*evtv1.Event{login("U1", ago(time.Hour))}, at: now.Add(activeAccountWindow)},
		{name: "bot posted", events: []*evtv1.Event{posted("B1", ago(time.Hour))}, bots: 1},
		{name: "bot used a credential", usages: []usage{{botID: "B1", lastUse: ago(time.Hour)}}, bots: 1},
		{name: "old bot credential use", usages: []usage{{botID: "B1", lastUse: ago(31 * 24 * time.Hour)}}},
		{name: "bot credential use removed", usages: []usage{{botID: "B1", lastUse: ago(time.Hour)}, {botID: "B1", removed: true}}},
		{name: "unreadable credential use", usages: []usage{{botID: "B1", lastUse: ago(time.Hour)}, {botID: "B1", invalid: true}}},
		{name: "browser session in use", sessions: []session{cookie("S1", "U1", ago(60*24*time.Hour), ago(time.Hour))}, human: 1},
		{name: "new browser session", sessions: []session{cookie("S1", "U1", ago(time.Hour), ago(time.Hour))}, human: 1},
		{name: "browser session unused for 31 days", sessions: []session{cookie("S1", "U1", ago(40*24*time.Hour), ago(31*24*time.Hour))}},
		{name: "latest of several sessions", sessions: []session{
			cookie("S1", "U1", ago(60*24*time.Hour), ago(40*24*time.Hour)),
			cookie("S2", "U1", ago(60*24*time.Hour), ago(time.Hour)),
		}, human: 1},
		{name: "browser session ended", sessions: []session{cookie("S1", "U1", ago(time.Hour), ago(time.Hour)), removed(cookie("S1", "U1", ago(time.Hour), ago(time.Hour)))}},
		{name: "bearer access record", sessions: []session{accessRecord("S1", "U1", ago(time.Hour))}},
		{name: "unreadable session", sessions: []session{{key: core.AuthTokenRuntimeStatePrefix + "S1", value: []byte("not json")}}},
		{name: "app session refreshed", sessions: []session{app("R1", "U1", ago(60*24*time.Hour), ago(time.Hour))}, human: 1},
		{name: "new app session", sessions: []session{app("R1", "U1", ago(time.Hour), time.Time{})}, human: 1},
		{name: "app session unused for 31 days", sessions: []session{app("R1", "U1", ago(60*24*time.Hour), ago(31*24*time.Hour))}},
		{name: "app session ended", sessions: []session{app("R1", "U1", ago(time.Hour), ago(time.Hour)), removed(app("R1", "U1", ago(time.Hour), ago(time.Hour)))}},
		{name: "session of an unverified human", sessions: []session{cookie("S1", "UN", ago(time.Hour), ago(time.Hour))}},
		{name: "deleted bot used a credential", events: []*evtv1.Event{deleted("B1")}, usages: []usage{{botID: "B1", lastUse: ago(time.Hour)}}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			stats := newEVTStats(sessionTTL)
			for i, event := range append(append([]*evtv1.Event{}, accounts...), tt.events...) {
				stats.apply(event, uint64(i+1))
			}
			for _, u := range tt.usages {
				key := core.CredentialUsageRuntimeStatePrefix + u.botID
				value := []byte("not protobuf")
				if !u.invalid {
					var err error
					value, err = proto.Marshal(&runtimestatev1.CredentialUsageState{LastUsedUnixMillis: map[string]int64{"api_key:K1": u.lastUse.UnixMilli()}})
					require.NoError(t, err)
				}
				stats.applyRuntimeState(key, value, u.removed)
			}
			for _, session := range tt.sessions {
				stats.applyRuntimeState(session.key, session.value, session.removed)
			}
			when := now
			if !tt.at.IsZero() {
				when = tt.at
			}
			snapshot := stats.snapshot(nil, when)
			require.Equal(t, map[string]int{"human": tt.human, "bot": tt.bots}, snapshot.ActiveAccounts)
		})
	}
}
