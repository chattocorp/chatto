package core

import (
	"fmt"
	"testing"
	"time"

	evtv1 "github.com/chattocorp/chatto/cli/internal/pb/chatto/core/evt/v1"
	projectionv1 "github.com/chattocorp/chatto/cli/internal/pb/chatto/core/projection/v1"
	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/timestamppb"
)

func TestRoomBanProjectionStableOrder(t *testing.T) {
	now := time.Date(2026, 9, 10, 12, 0, 0, 0, time.UTC)
	for _, reverse := range []bool{false, true} {
		t.Run(fmt.Sprintf("reverse_replay_%t", reverse), func(t *testing.T) {
			p := NewRoomBanProjection()
			for n := range 10 {
				i := n
				if reverse {
					i = 9 - n
				}
				created := now
				if i == 9 {
					created = now.Add(time.Hour)
				}
				if i == 0 {
					created = now.Add(-time.Hour)
				}
				require.NoError(t, p.Apply(&evtv1.Event{
					Id:        fmt.Sprintf("ban-%02d", i),
					CreatedAt: timestamppb.New(created),
					Event: &evtv1.Event_RoomMemberBanned{RoomMemberBanned: &evtv1.RoomMemberBannedEvent{
						RoomId: "room", UserId: fmt.Sprintf("user-%02d", i), Reason: "test",
					}},
				}, uint64(n+1)))
			}
			// Both list paths must give the same page boundaries on repeated reads.
			for range 32 {
				for _, bans := range [][]RoomBan{p.ActiveBans(now), p.ActiveRoomBans("room", now)} {
					require.Len(t, bans, 10)
					for i, ban := range bans {
						want := []int{9, 1, 2, 3, 4, 5, 6, 7, 8, 0}
						require.Equal(t, fmt.Sprintf("ban-%02d", want[i]), ban.EventID)
					}
				}
			}
		})
	}
}

func TestRoomBanProjectionTimedSuspensionExpires(t *testing.T) {
	now := time.Date(2026, 9, 24, 12, 0, 0, 0, time.UTC)
	p := NewRoomBanProjection()
	require.NoError(t, p.Apply(&evtv1.Event{
		Id: "suspension",
		Event: &evtv1.Event_RoomMemberBanned{RoomMemberBanned: &evtv1.RoomMemberBannedEvent{
			RoomId: "room", UserId: "user", Reason: "cooldown",
			ExpiresAt: timestamppb.New(now.Add(time.Hour)),
		}},
	}, 1))
	require.True(t, p.IsActive("room", "user", now))
	require.False(t, p.IsActive("room", "user", now.Add(time.Hour)))
}

func TestRoomBanProjectionReplacementAndRemoval(t *testing.T) {
	p := NewRoomBanProjection()
	now := fixedTime(0)
	ban := func(id, room, user string, expires *timestamppb.Timestamp) {
		t.Helper()
		require.NoError(t, p.Apply(&evtv1.Event{Id: id, Event: &evtv1.Event_RoomMemberBanned{RoomMemberBanned: &evtv1.RoomMemberBannedEvent{
			RoomId: room, UserId: user, Reason: "test", ExpiresAt: expires,
		}}}, 1))
	}
	ban("first", "a", "u", nil)
	ban("other", "b", "u", nil)
	ban("replacement", "a", "u", timestamppb.New(now))
	require.False(t, p.IsActive("a", "u", now))
	require.Equal(t, []RoomBan{}, p.ActiveRoomBans("a", now))
	ban("second", "a", "v", nil)
	ban("third", "a", "w", nil)
	require.NoError(t, p.Apply(&evtv1.Event{Event: &evtv1.Event_RoomDeleted{RoomDeleted: &evtv1.RoomDeletedEvent{RoomId: "a"}}}, 2))
	other, ok := p.ActiveBan("b", "u", now)
	require.True(t, ok)
	require.Equal(t, "other", other.EventID)
	require.Equal(t, []RoomBan{other}, p.ActiveBans(now))
	require.NoError(t, p.Apply(&evtv1.Event{Event: &evtv1.Event_RoomMemberUnbanned{RoomMemberUnbanned: &evtv1.RoomMemberUnbannedEvent{RoomId: "b", UserId: "u"}}}, 3))
	require.Equal(t, []RoomBan{}, p.ActiveBans(now))
}

func TestRoomDirectoryForgetsSuspensionsOfDeletedAccounts(t *testing.T) {
	suspension := func(room, user string) *evtv1.Event {
		return &evtv1.Event{Id: room + user, Event: &evtv1.Event_RoomMemberBanned{RoomMemberBanned: &evtv1.RoomMemberBannedEvent{
			RoomId: room, UserId: user, Reason: "private reason about " + user,
		}}}
	}
	p := NewRoomDirectoryProjection()
	require.NoError(t, p.Apply(suspension("a", "deleted"), 1))
	require.NoError(t, p.Apply(suspension("b", "deleted"), 2))
	require.NoError(t, p.Apply(suspension("a", "other"), 3))
	require.NoError(t, p.Apply(&evtv1.Event{Event: &evtv1.Event_UserAccountDeleted{
		UserAccountDeleted: &evtv1.UserAccountDeletedEvent{UserId: "deleted"},
	}}, 4))
	seq, _ := p.Catalog.seedRoomSnapshot("name")
	require.EqualValues(t, 3, seq, "account deletion is not a room event")

	data, err := p.Snapshot()
	require.NoError(t, err)
	restored := NewRoomDirectoryProjection()
	require.NoError(t, restored.Restore(data))
	for _, p := range []*RoomDirectoryProjection{p, restored} {
		// A moderator can suspend the member while the account is deleted.
		require.NoError(t, p.Apply(suspension("c", "deleted"), 5))
		bans := p.Bans.ActiveBans(time.Now())
		require.Len(t, bans, 1)
		require.Equal(t, "other", bans[0].UserID)
		data, err := p.Snapshot()
		require.NoError(t, err)
		require.NotContains(t, string(data), "private reason about deleted")
	}
}

func TestRoomDirectorySnapshotRejectsInvalidDeletedUsers(t *testing.T) {
	ban := &projectionv1.RoomBanSnapshot{RoomId: "room", UserId: "deleted", Reason: "test"}
	for name, snapshot := range map[string]*projectionv1.RoomDirectoryProjectionSnapshot{
		"empty":    {DeletedUserIds: []string{""}},
		"repeated": {DeletedUserIds: []string{"deleted", "deleted"}},
		"with ban": {DeletedUserIds: []string{"deleted"}, Bans: []*projectionv1.RoomBanSnapshot{ban}},
	} {
		t.Run(name, func(t *testing.T) {
			data, err := proto.Marshal(snapshot)
			require.NoError(t, err)
			require.Error(t, NewRoomDirectoryProjection().Restore(data))
		})
	}
}
