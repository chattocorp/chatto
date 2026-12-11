package exporter

import (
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
	today := core.LastSeenDay(now)
	daysAgo := func(days int) time.Time { return today.AddDate(0, 0, -days) }

	deleted := func(userID string) *evtv1.Event {
		return &evtv1.Event{Event: &evtv1.Event_UserAccountDeleted{UserAccountDeleted: &evtv1.UserAccountDeletedEvent{UserId: userID}}}
	}
	// U1 and U2 are verified humans, B1 is a bot, and UN is an unverified
	// human.
	accounts := []*evtv1.Event{
		{Event: &evtv1.Event_UserVerifiedEmailAdded{UserVerifiedEmailAdded: &evtv1.UserVerifiedEmailAddedEvent{UserId: "U1", EncryptedEmail: &evtv1.EncryptedUserString{}}}},
		{Event: &evtv1.Event_UserVerifiedEmailAdded{UserVerifiedEmailAdded: &evtv1.UserVerifiedEmailAddedEvent{UserId: "U2", EncryptedEmail: &evtv1.EncryptedUserString{}}}},
		{Event: &evtv1.Event_UserAccountCreated{UserAccountCreated: &evtv1.UserAccountCreatedEvent{
			UserId: "B1", IsBot: true, BotOwnerUserId: "U1",
			EncryptedLogin: &evtv1.EncryptedUserString{}, EncryptedDisplayName: &evtv1.EncryptedUserString{},
		}}},
		{Event: &evtv1.Event_UserAccountCreated{UserAccountCreated: &evtv1.UserAccountCreatedEvent{UserId: "UN"}}},
	}

	type seen struct {
		userID  string
		day     time.Time
		removed bool
		invalid bool
	}
	tests := []struct {
		name        string
		events      []*evtv1.Event
		seen        []seen
		at          time.Time
		human, bots int
	}{
		{name: "never seen"},
		{name: "seen today", seen: []seen{{userID: "U1", day: daysAgo(0)}}, human: 1},
		{name: "seen 29 days ago", seen: []seen{{userID: "U1", day: daysAgo(29)}}, human: 1},
		{name: "seen 30 days ago", seen: []seen{{userID: "U1", day: daysAgo(30)}}},
		{name: "seen 31 days ago", seen: []seen{{userID: "U1", day: daysAgo(31)}}},
		{name: "two humans", seen: []seen{{userID: "U1", day: daysAgo(0)}, {userID: "U2", day: daysAgo(3)}}, human: 2},
		{name: "a later write replaces the day", seen: []seen{{userID: "U1", day: daysAgo(40)}, {userID: "U1", day: daysAgo(1)}}, human: 1},
		{name: "still in the window on its last day", seen: []seen{{userID: "U1", day: daysAgo(0)}}, at: now.AddDate(0, 0, activeAccountDays-1), human: 1},
		{name: "leaves the window as days pass", seen: []seen{{userID: "U1", day: daysAgo(0)}}, at: now.AddDate(0, 0, activeAccountDays)},
		{name: "bot", seen: []seen{{userID: "B1", day: daysAgo(0)}}, bots: 1},
		{name: "unverified human", seen: []seen{{userID: "UN", day: daysAgo(0)}}},
		{name: "unknown account", seen: []seen{{userID: "X1", day: daysAgo(0)}}},
		{name: "deleted account", events: []*evtv1.Event{deleted("U1")}, seen: []seen{{userID: "U1", day: daysAgo(0)}}},
		{name: "removed record", seen: []seen{{userID: "U1", day: daysAgo(0)}, {userID: "U1", removed: true}}},
		{name: "unreadable record", seen: []seen{{userID: "U1", day: daysAgo(0)}, {userID: "U1", invalid: true}}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			stats := newEVTStats()
			for i, event := range append(append([]*evtv1.Event{}, accounts...), tt.events...) {
				stats.apply(event, uint64(i+1))
			}
			for _, s := range tt.seen {
				value := []byte("not protobuf")
				if !s.invalid && !s.removed {
					var err error
					value, err = proto.Marshal(&runtimestatev1.LastSeenState{Day: timestamppb.New(s.day)})
					require.NoError(t, err)
				}
				stats.applyLastSeen(core.LastSeenRuntimeStatePrefix+s.userID, value, s.removed)
			}
			when := now
			if !tt.at.IsZero() {
				when = tt.at
			}
			require.Equal(t, map[string]int{"human": tt.human, "bot": tt.bots}, stats.snapshot(nil, when).ActiveAccounts)
		})
	}
}
