// SPDX-FileCopyrightText: 2026-present Chatto contributors
// SPDX-License-Identifier: AGPL-3.0-or-later

package core

import (
	"encoding/hex"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/proto"

	"github.com/chattocorp/chatto/cli/internal/evtstream"
	evtv1 "github.com/chattocorp/chatto/cli/internal/pb/chatto/core/evt/v1"
	"github.com/chattocorp/chatto/cli/internal/testutil"
	"github.com/chattocorp/chatto/pkg/events"
)

// These frozen envelopes were encoded with buf convert and the v0.6.1
// chatto.core.evt.v1.Event schema. The manager removal has no reason.
func roomDeparturesV061(t *testing.T) []*evtv1.Event {
	t.Helper()
	legacy := []string{
		"0a0663726561746512060880f2d6ca061a014de2120e1201521a076368616e6e656c2801", // create
		"0a066a6f696e2d6112060881f2d6ca061a0141b21303120152",                       // join-a
		"0a0672656d6f766512060882f2d6ca061a014dda34060a0152120141",                 // remove
		"0a066c6566742d6112060883f2d6ca061a0141ba1303120152",                       // left-a
		"0a066a6f696e2d6212060884f2d6ca061a0142b21303120152",                       // join-b
		"0a0362616e12060885f2d6ca061a014dc2340f0a01521201421a0770726976617465",     // ban
		"0a066c6566742d6212060886f2d6ca061a0142ba1303120152",                       // left-b
	}
	var history []*evtv1.Event
	for _, encoded := range legacy {
		data, err := hex.DecodeString(encoded)
		require.NoError(t, err)
		event := new(evtv1.Event)
		require.NoError(t, proto.Unmarshal(data, event))
		history = append(history, event)
	}
	return history
}

// Start with a populated EVT stream, remove a new member and restart on
// the same stream. The original leave IDs must still work as timeline IDs.
func TestRoomDepartureUpgrade(t *testing.T) {
	ns, _ := testutil.StartNATS(t)
	cfg := testCoreConfig()
	var memberID string
	t.Run("upgrade", func(t *testing.T) {
		ctx := testContext(t)
		c, err := NewChattoCore(ctx, newReplicaConn(t, ns), cfg)
		require.NoError(t, err)
		room := evtstream.RoomAggregate("R")
		var entries []evtstream.BatchEntry
		for _, event := range roomDeparturesV061(t) {
			entries = append(entries, evtstream.BatchEntry{Subject: room.SubjectFor(event), Event: event})
		}
		entries[0].Expect = events.ExpectFilterSeq(room.AllEventsFilter(), 0)
		_, err = c.EventPublisher.AppendBatch(ctx, entries)
		require.NoError(t, err)
		startCoreServices(t, c)
		require.Empty(t, c.roomModel.explicitRoomMemberIDs("R"))
		memberID = mustCreateUser(t, ctx, c, SystemActorID, "after-upgrade", "Member", "password123").Id
		_, err = c.JoinRoom(ctx, memberID, KindChannel, memberID, "R")
		require.NoError(t, err)
		removed, err := c.roomMemberships.RemoveMember(ctx, "M", KindChannel, "R", memberID)
		require.NoError(t, err)
		require.True(t, removed)
	})
	require.NotEmpty(t, memberID)
	restarted := startReplica(t, ns, cfg)
	require.Empty(t, restarted.roomModel.explicitRoomMemberIDs("R"))
	page, err := restarted.GetRoomEvents(testContext(t), KindChannel, "R", 20, nil)
	require.NoError(t, err)
	var users, leaveIDs []string
	for _, row := range page.Events {
		if left, ok := RoomDepartureOf(row.Event); ok {
			users = append(users, left.UserID)
			leaveIDs = append(leaveIDs, row.Id)
			require.Empty(t, left.RemovedByUserID)
		}
	}
	require.Equal(t, []string{"A", "B", memberID}, users)
	require.Equal(t, []string{"left-a", "left-b"}, leaveIDs[:2])
}

func TestRoomDepartureUpgradeSnapshots(t *testing.T) {
	directory := NewRoomDirectoryProjection()
	timeline := NewRoomTimelineProjection()
	notifications := NewNotificationDecisionProjection()
	records := make(map[string]*evtstream.SubjectEvent)
	var seq uint64
	apply := func(event *evtv1.Event) {
		t.Helper()
		seq++
		records[event.Id] = &evtstream.SubjectEvent{
			Subject:  evtstream.RoomAggregate("R").Subject(evtstream.EventTypeOf(event)),
			Sequence: seq,
			Event:    event,
		}
		require.NoError(t, directory.Apply(event, seq))
		require.NoError(t, timeline.Apply(event, seq))
		require.NoError(t, notifications.Apply(event, seq))
	}
	var liveLeaves []string
	for _, event := range roomDeparturesV061(t) {
		apply(event)
		if event.GetRoomMemberRemoved() != nil {
			require.True(t, directory.Membership.IsMember("R", "A"), "old removal is audit only")
		}
		if isDeliverableLiveEVTRoomEvent(event) {
			if left, ok := RoomDepartureOf(event); ok {
				liveLeaves = append(liveLeaves, left.UserID)
				require.Empty(t, left.RemovedByUserID)
			}
		}
	}
	require.Equal(t, []string{"A", "B"}, liveLeaves)
	require.Empty(t, directory.Membership.Members("R"))
	require.True(t, directory.Bans.IsActive("R", "B", time.Now()))

	// A rejoins after the upgrade. The removal is now the only leave.
	rejoin := newEvent("A", joinEvent("R", "A"))
	rejoin.GetUserJoinedRoom().HistoryFromJoin = true
	apply(rejoin)
	require.Equal(t, seq, directory.Membership.historyCutoff("R", "A"))
	removal := newRoomRemovalEvent("M", "R", "A", evtv1.RoomMemberRemovalKind_ROOM_MEMBER_REMOVAL_KIND_MODERATION, "")
	apply(removal)
	require.Zero(t, directory.Membership.historyCutoff("R", "A"))
	join := newEvent("C", joinEvent("R", "C"))
	apply(join)
	ban := newEvent("M", &evtv1.Event{Event: &evtv1.Event_RoomMemberBanned{RoomMemberBanned: &evtv1.RoomMemberBannedEvent{
		RoomId: "R", UserId: "C", Reason: "private", RecordsDeparture: true,
	}}})
	apply(ban)

	// A snapshot must retain the actual EVT references used for hydration.
	check := func() {
		t.Helper()
		require.Empty(t, directory.Membership.Members("R"))
		require.Empty(t, notifications.rooms.Membership.Members("R"))
		require.Empty(t, notifications.badges.memberSince)
		require.Len(t, directory.Bans.ActiveRoomBans("R", time.Now()), 2)
		var ids []string
		for _, row := range timeline.RoomEvents("R", 20, 0) {
			require.NoError(t, validateTimelineEntryRecord(row, records[row.EventID]))
			ids = append(ids, row.EventID)
		}
		require.Equal(t, []string{ban.Id, join.Id, removal.Id, rejoin.Id, "left-b", "join-b", "left-a", "join-a", "create"}, ids)
	}
	check()
	restore := func(from, to snapshotProjection) {
		t.Helper()
		data, err := from.Snapshot()
		require.NoError(t, err)
		require.NoError(t, to.Restore(data))
	}
	d, tl, n := NewRoomDirectoryProjection(), NewRoomTimelineProjection(), NewNotificationDecisionProjection()
	restore(directory, d)
	restore(timeline, tl)
	restore(notifications, n)
	directory, timeline, notifications = d, tl, n
	check()
}
