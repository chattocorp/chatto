// SPDX-License-Identifier: AGPL-3.0-or-later

package core

import (
	"slices"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/chattocorp/chatto/cli/internal/evtstream"
	evtv1 "github.com/chattocorp/chatto/cli/internal/pb/chatto/core/evt/v1"
)

func dirCreated(userID string) *evtv1.Event {
	return &evtv1.Event{Event: &evtv1.Event_UserAccountCreated{UserAccountCreated: &evtv1.UserAccountCreatedEvent{UserId: userID}}}
}

func dirDisplayName(userID string) *evtv1.Event {
	return &evtv1.Event{Event: &evtv1.Event_UserDisplayNameChanged{UserDisplayNameChanged: &evtv1.UserDisplayNameChangedEvent{UserId: userID}}}
}

func dirDeleted(userID string) *evtv1.Event {
	return &evtv1.Event{Event: &evtv1.Event_UserAccountDeleted{UserAccountDeleted: &evtv1.UserAccountDeletedEvent{UserId: userID}}}
}

func dirShreddingRequested(userID string) *evtv1.Event {
	return &evtv1.Event{Event: &evtv1.Event_UserKeyShreddingRequested{UserKeyShreddingRequested: &evtv1.UserKeyShreddingRequestedEvent{UserId: userID}}}
}

func dirDeactivated(userID string) *evtv1.Event {
	return &evtv1.Event{Event: &evtv1.Event_UserAccountDeactivationChanged{UserAccountDeactivationChanged: &evtv1.UserAccountDeactivationChangedEvent{UserId: userID, Deactivated: true}}}
}

func dirAvatar(userID string) *evtv1.Event {
	return &evtv1.Event{Event: &evtv1.Event_AssetCreated{AssetCreated: &evtv1.AssetCreatedEvent{UserId: userID, Asset: &evtv1.AssetRecord{Id: "A" + userID}}}}
}

func dirBotOwner(botID, ownerID string) *evtv1.Event {
	return &evtv1.Event{Event: &evtv1.Event_BotOwnerReassigned{BotOwnerReassigned: &evtv1.BotOwnerReassignedEvent{UserId: botID, OwnerUserId: ownerID}}}
}

func dirRoleAssigned(userID, role string) *evtv1.Event {
	return &evtv1.Event{Event: &evtv1.Event_RbacRoleAssigned{RbacRoleAssigned: &evtv1.RbacRoleAssignedEvent{UserId: userID, RoleName: role}}}
}

func dirRoleRevoked(userID, role string) *evtv1.Event {
	return &evtv1.Event{Event: &evtv1.Event_RbacRoleRevoked{RbacRoleRevoked: &evtv1.RbacRoleRevokedEvent{UserId: userID, RoleName: role}}}
}

func dirRoleDeleted(role string) *evtv1.Event {
	return &evtv1.Event{Event: &evtv1.Event_RbacRoleDeleted{RbacRoleDeleted: &evtv1.RbacRoleDeletedEvent{RoleName: role}}}
}

func dirTimezone(userID string) *evtv1.Event {
	return &evtv1.Event{Event: &evtv1.Event_UserTimezoneChanged{UserTimezoneChanged: &evtv1.UserTimezoneChangedEvent{UserId: userID, Timezone: "Europe/Berlin"}}}
}

func dirTimezoneCleared(userID string) *evtv1.Event {
	return &evtv1.Event{Event: &evtv1.Event_UserTimezoneCleared{UserTimezoneCleared: &evtv1.UserTimezoneClearedEvent{UserId: userID}}}
}

func dirTimezoneSharing(userID string, share bool) *evtv1.Event {
	return &evtv1.Event{Event: &evtv1.Event_UserTimezoneSharingChanged{UserTimezoneSharingChanged: &evtv1.UserTimezoneSharingChangedEvent{UserId: userID, ShareTimezone: share}}}
}

func dirLegacyPreferences(userID string, share bool) *evtv1.Event {
	return &evtv1.Event{Event: &evtv1.Event_UserServerPreferencesChanged{UserServerPreferencesChanged: &evtv1.UserServerPreferencesChangedEvent{
		UserId:      userID,
		Preferences: &evtv1.ServerUserPreferences{ShareTimezone: share},
	}}}
}

func dirTimeFormat(userID string) *evtv1.Event {
	return &evtv1.Event{Event: &evtv1.Event_UserTimeFormatChanged{UserTimeFormatChanged: &evtv1.UserTimeFormatChangedEvent{UserId: userID}}}
}

// applyDirectoryFacts applies facts at the sequences 1, 2, 3, and so on.
func applyDirectoryFacts(t *testing.T, facts ...*evtv1.Event) *UserDirectoryChangeProjection {
	t.Helper()
	projection := newUserDirectoryChangeProjection()
	for i, fact := range facts {
		require.NoError(t, projection.Apply(fact, uint64(i+1)))
	}
	return projection
}

func TestUserDirectoryChangeProjectionApply(t *testing.T) {
	live := func(userID string, seq uint64) userDirectoryChange {
		return userDirectoryChange{UserID: userID, Seq: seq}
	}
	deleted := func(userID string, seq uint64) userDirectoryChange {
		return userDirectoryChange{UserID: userID, Seq: seq, Deleted: true}
	}
	tests := []struct {
		name      string
		facts     []*evtv1.Event
		want      []userDirectoryChange
		liveUsers int
	}{
		{
			name:      "created users are in creation order",
			facts:     []*evtv1.Event{dirCreated("U1"), dirCreated("U2")},
			want:      []userDirectoryChange{live("U1", 1), live("U2", 2)},
			liveUsers: 2,
		},
		{
			name:      "a profile change moves the user to the end",
			facts:     []*evtv1.Event{dirCreated("U1"), dirCreated("U2"), dirDisplayName("U1")},
			want:      []userDirectoryChange{live("U2", 2), live("U1", 3)},
			liveUsers: 2,
		},
		{
			name:      "avatar and deactivation facts change the user",
			facts:     []*evtv1.Event{dirCreated("U1"), dirCreated("U2"), dirCreated("U3"), dirAvatar("U2"), dirDeactivated("U1")},
			want:      []userDirectoryChange{live("U3", 3), live("U2", 4), live("U1", 5)},
			liveUsers: 3,
		},
		{
			name:      "a bot owner change changes only the bot",
			facts:     []*evtv1.Event{dirCreated("U1"), dirCreated("B1"), dirCreated("U2"), dirBotOwner("B1", "U2")},
			want:      []userDirectoryChange{live("U1", 1), live("U2", 3), live("B1", 4)},
			liveUsers: 3,
		},
		{
			name:      "role assignment and revocation change the user",
			facts:     []*evtv1.Event{dirCreated("U1"), dirCreated("U2"), dirCreated("U3"), dirRoleAssigned("U1", "mod"), dirRoleRevoked("U2", "mod")},
			want:      []userDirectoryChange{live("U3", 3), live("U1", 4), live("U2", 5)},
			liveUsers: 3,
		},
		{
			name: "local changes leave public rows and server role membership intact",
			facts: []*evtv1.Event{
				dirCreated("U1"), dirCreated("U2"), dirRoleAssigned("U2", "mod"),
				scopedRoleEvent("assign", scopedRoleAssignment{"U1", "mod", RoleAssignmentTarget{GroupID: "G"}}, false),
				scopedRoleEvent("revoke", scopedRoleAssignment{"U2", "mod", RoleAssignmentTarget{RoomID: "R"}}, true),
				dirRoleDeleted("mod"),
			},
			want:      []userDirectoryChange{live("U1", 1), live("U2", 6)},
			liveUsers: 2,
		},
		{
			name: "a role deletion changes each user that has the role",
			facts: []*evtv1.Event{
				dirCreated("U1"), dirCreated("U2"), dirCreated("U3"), dirCreated("U4"),
				dirRoleAssigned("U3", "mod"), dirRoleAssigned("U1", "mod"), dirRoleAssigned("U2", "mod"), dirRoleAssigned("U4", "other"),
				dirRoleRevoked("U2", "mod"),
				dirRoleDeleted("mod"),
			},
			want:      []userDirectoryChange{live("U4", 8), live("U2", 9), live("U1", 10), live("U3", 10)},
			liveUsers: 4,
		},
		{
			name:      "a deleted role has no users when it is deleted again",
			facts:     []*evtv1.Event{dirCreated("U1"), dirRoleAssigned("U1", "mod"), dirRoleDeleted("mod"), dirRoleDeleted("mod")},
			want:      []userDirectoryChange{live("U1", 3)},
			liveUsers: 1,
		},
		{
			name:      "a role fact does not make an unknown user known",
			facts:     []*evtv1.Event{dirCreated("U1"), dirRoleAssigned("U9", "mod"), dirRoleDeleted("mod")},
			want:      []userDirectoryChange{live("U1", 1)},
			liveUsers: 1,
		},
		{
			name:      "an account deletion is a tombstone at the deletion sequence",
			facts:     []*evtv1.Event{dirCreated("U1"), dirCreated("U2"), dirDeleted("U1")},
			want:      []userDirectoryChange{live("U2", 2), deleted("U1", 3)},
			liveUsers: 1,
		},
		{
			name:      "a key shredding request deletes the account",
			facts:     []*evtv1.Event{dirCreated("U1"), dirShreddingRequested("U1"), dirDeleted("U1")},
			want:      []userDirectoryChange{deleted("U1", 2)},
			liveUsers: 0,
		},
		{
			name: "later facts do not move a tombstone",
			facts: []*evtv1.Event{
				dirCreated("U1"), dirRoleAssigned("U1", "mod"), dirTimezoneSharing("U1", true), dirDeleted("U1"),
				dirDisplayName("U1"), dirRoleRevoked("U1", "mod"), dirRoleDeleted("mod"), dirTimezone("U1"), dirShreddingRequested("U1"),
			},
			want:      []userDirectoryChange{deleted("U1", 4)},
			liveUsers: 0,
		},
		{
			name:      "an account creation makes a deleted account live again",
			facts:     []*evtv1.Event{dirCreated("U1"), dirDeleted("U1"), dirCreated("U1")},
			want:      []userDirectoryChange{live("U1", 3)},
			liveUsers: 1,
		},
		{
			name:      "a deletion of an unknown account gives no tombstone",
			facts:     []*evtv1.Event{dirDeleted("U9"), dirDisplayName("U9")},
			want:      nil,
			liveUsers: 0,
		},
		{
			name:      "a private time zone change is not a public change",
			facts:     []*evtv1.Event{dirCreated("U1"), dirCreated("U2"), dirTimezone("U1"), dirTimezoneCleared("U1"), dirTimeFormat("U1")},
			want:      []userDirectoryChange{live("U1", 1), live("U2", 2)},
			liveUsers: 2,
		},
		{
			name: "time zone facts change a user that shares the time zone",
			facts: []*evtv1.Event{
				dirCreated("U1"), dirCreated("U2"), dirCreated("U3"),
				dirTimezoneSharing("U1", true), dirTimezone("U1"),
				dirTimezoneSharing("U2", true), dirTimezoneSharing("U2", false), dirTimezone("U2"),
				dirTimezoneCleared("U1"),
			},
			want:      []userDirectoryChange{live("U3", 3), live("U2", 7), live("U1", 9)},
			liveUsers: 3,
		},
		{
			name: "the historical preference fact sets the sharing state",
			facts: []*evtv1.Event{
				dirCreated("U1"), dirCreated("U2"),
				dirLegacyPreferences("U1", true), dirLegacyPreferences("U2", false),
				dirTimezone("U1"), dirTimezone("U2"),
			},
			want:      []userDirectoryChange{live("U2", 4), live("U1", 5)},
			liveUsers: 2,
		},
		{
			name: "an account deletion forgets the sharing state",
			facts: []*evtv1.Event{
				dirCreated("U1"), dirTimezoneSharing("U1", true), dirDeleted("U1"), dirCreated("U1"), dirTimezone("U1"),
			},
			want:      []userDirectoryChange{live("U1", 4)},
			liveUsers: 1,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			projection := applyDirectoryFacts(t, tt.facts...)
			page := projection.changes(userDirectoryChangeQuery{Limit: 100})
			require.Equal(t, tt.want, page.Changes)
			require.False(t, page.HasMore)
			require.Equal(t, tt.liveUsers, page.LiveUsers)
			require.Equal(t, uint64(len(tt.facts)), page.Frontier)
		})
	}
}

func TestUserDirectoryChangeProjectionIgnoresRepeatedEventID(t *testing.T) {
	projection := newUserDirectoryChangeProjection()
	created := dirCreated("U1")
	created.Id = "E1"
	removed := dirDeleted("U1")
	removed.Id = "E2"
	require.NoError(t, projection.Apply(created, 1))
	require.NoError(t, projection.Apply(removed, 2))
	// The Users projection ignores the repeated creation fact, so the account
	// stays deleted. The frontier still includes the sequence.
	require.NoError(t, projection.Apply(created, 3))

	page := projection.changes(userDirectoryChangeQuery{Limit: 10})
	require.Equal(t, []userDirectoryChange{{UserID: "U1", Seq: 2, Deleted: true}}, page.Changes)
	require.Equal(t, uint64(3), page.Frontier)
	require.Equal(t, 0, page.LiveUsers)
}

func TestUserDirectoryChangeProjectionPages(t *testing.T) {
	projection := applyDirectoryFacts(t,
		dirCreated("U1"), dirCreated("U2"), dirCreated("U3"), dirCreated("U4"), // 1-4
		dirRoleAssigned("U1", "mod"), dirRoleAssigned("U2", "mod"), dirRoleAssigned("U3", "mod"), // 5-7
		dirDeleted("U4"),      // 8
		dirRoleDeleted("mod"), // 9: U1, U2, U3
		dirCreated("U5"),      // 10
	)
	ids := func(page userDirectoryChangePage) []string {
		out := make([]string, 0, len(page.Changes))
		for _, change := range page.Changes {
			out = append(out, change.UserID)
		}
		return out
	}

	t.Run("pages continue inside one sequence", func(t *testing.T) {
		var got []string
		after := userDirectoryChangePosition{}
		for range 10 {
			page := projection.changes(userDirectoryChangeQuery{After: after, Limit: 2})
			got = append(got, ids(page)...)
			if !page.HasMore {
				break
			}
			require.Len(t, page.Changes, 2)
			last := page.Changes[len(page.Changes)-1]
			after = userDirectoryChangePosition{Seq: last.Seq, UserID: last.UserID}
		}
		require.Equal(t, []string{"U4", "U1", "U2", "U3", "U5"}, got)
	})

	t.Run("a position without a user is after each user of the sequence", func(t *testing.T) {
		page := projection.changes(userDirectoryChangeQuery{After: userDirectoryChangePosition{Seq: 9}, Limit: 10})
		require.Equal(t, []string{"U5"}, ids(page))
		page = projection.changes(userDirectoryChangeQuery{After: userDirectoryChangePosition{Seq: 9, UserID: "U1"}, Limit: 10})
		require.Equal(t, []string{"U2", "U3", "U5"}, ids(page))
		page = projection.changes(userDirectoryChangeQuery{After: userDirectoryChangePosition{Seq: 10}, Limit: 10})
		require.Empty(t, page.Changes)
		require.False(t, page.HasMore)
	})

	t.Run("the limit is exact when no more changes exist", func(t *testing.T) {
		page := projection.changes(userDirectoryChangeQuery{After: userDirectoryChangePosition{Seq: 8}, Limit: 4})
		require.Equal(t, []string{"U1", "U2", "U3", "U5"}, ids(page))
		require.False(t, page.HasMore)
		page = projection.changes(userDirectoryChangeQuery{After: userDirectoryChangePosition{Seq: 8}, Limit: 3})
		require.True(t, page.HasMore)
	})

	t.Run("a complete listing has no account that was deleted before it started", func(t *testing.T) {
		first := projection.changes(userDirectoryChangeQuery{CompleteListingStart: true, Limit: 2})
		require.Equal(t, []string{"U1", "U2"}, ids(first))
		require.True(t, first.HasMore)
		require.Equal(t, uint64(10), first.TombstoneFloor)

		// U1 is deleted between two pages of the listing. The client has its
		// row from the first page, so a later page must have its tombstone.
		require.NoError(t, projection.Apply(dirDeleted("U1"), 11))
		rest := projection.changes(userDirectoryChangeQuery{
			After:          userDirectoryChangePosition{Seq: 9, UserID: "U2"},
			TombstoneFloor: first.TombstoneFloor,
			Limit:          10,
		})
		require.Equal(t, []userDirectoryChange{
			{UserID: "U3", Seq: 9},
			{UserID: "U5", Seq: 10},
			{UserID: "U1", Seq: 11, Deleted: true},
		}, rest.Changes)
	})
}

func TestUserDirectoryChangeProjectionCompactsItsLog(t *testing.T) {
	projection := newUserDirectoryChangeProjection()
	require.NoError(t, projection.Apply(dirCreated("U1"), 1))
	require.NoError(t, projection.Apply(dirCreated("U2"), 2))
	seq := uint64(2)
	for range 1000 {
		seq++
		require.NoError(t, projection.Apply(dirDisplayName("U1"), seq))
	}
	require.LessOrEqual(t, len(projection.log), 2*len(projection.users)+64)
	page := projection.changes(userDirectoryChangeQuery{Limit: 10})
	require.Equal(t, []userDirectoryChange{{UserID: "U2", Seq: 2}, {UserID: "U1", Seq: seq}}, page.Changes)
}

// The user facts of the projection and of realtime delivery must be the same
// list, so a sync shows no user activity that realtime delivery hides.
func TestUserDirectoryChangeProjectionSubjectsFollowRealtimeDelivery(t *testing.T) {
	subjects := newUserDirectoryChangeProjection().Subjects()
	var userSubjects []string
	for _, subject := range subjects {
		if _, ok := evtstream.ParseUserSubject(subject); ok {
			userSubjects = append(userSubjects, subject)
		}
	}
	want := []string{evtstream.UserEventTypeFilter(evtstream.EventBotOwnerReassigned)}
	for _, eventType := range deliverableLiveEVTUserEventTypes {
		require.True(t, isDeliverableLiveEVTUserEventType(eventType))
		want = append(want, evtstream.UserEventTypeFilter(eventType))
	}
	require.ElementsMatch(t, want, userSubjects)
	require.False(t, slices.Contains(subjects, evtstream.AggregateEventTypeFilter(evtstream.AggregateConfig, evtstream.EventUserTimeFormatChanged)))
	require.Len(t, subjects, len(want)+3+3)
}
