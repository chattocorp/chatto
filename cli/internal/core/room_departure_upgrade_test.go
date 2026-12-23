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

// Remove one member and suspend another after an upgrade. Restart on the
// same stream to check both the old and new timeline IDs.
func TestRoomDepartureUpgrade(t *testing.T) {
	ns, _ := testutil.StartNATS(t)
	cfg := testCoreConfig()
	var memberID, suspendedID, suspensionLeaveID string
	expires := time.Now().UTC().Truncate(time.Second).Add(time.Hour)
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

		suspendedID = mustCreateUser(t, ctx, c, SystemActorID, "suspended", "Member", "password123").Id
		_, err = c.JoinRoom(ctx, suspendedID, KindChannel, suspendedID, "R")
		require.NoError(t, err)
		before, err := c.EventPublisher.LastSubjectSeq(ctx, room.AllEventsFilter())
		require.NoError(t, err)
		ban, err := c.roomMemberships.BanMember(ctx, "M", KindChannel, "R", suspendedID, "private", &expires)
		require.NoError(t, err)
		facts, _, err := c.EventPublisher.SubjectEventsAfter(ctx, room.AllEventsFilter(), before)
		require.NoError(t, err)
		require.Len(t, facts, 2)
		removal := facts[0].GetRoomMemberRemoved()
		require.Equal(t, evtv1.RoomMemberRemovalKind_ROOM_MEMBER_REMOVAL_KIND_MODERATION, removal.GetKind())
		require.Equal(t, suspendedID, removal.GetUserId())
		require.Equal(t, "M", facts[0].GetActorId())
		suspensionLeaveID = facts[0].GetId()
		require.Equal(t, suspendedID, facts[1].GetRoomMemberBanned().GetUserId())
		require.Equal(t, ban.EventID, facts[1].GetId())
	})
	require.NotEmpty(t, suspensionLeaveID)
	restarted := startReplica(t, ns, cfg)
	require.Empty(t, restarted.roomModel.explicitRoomMemberIDs("R"))
	ban, ok := restarted.roomModel.activeRoomBan("R", suspendedID, time.Now())
	require.True(t, ok)
	require.Equal(t, "M", ban.ModeratorID)
	require.Equal(t, "private", ban.Reason)
	require.Equal(t, &expires, ban.ExpiresAt)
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
	require.Equal(t, []string{"A", "B", memberID, suspendedID}, users)
	require.Equal(t, []string{"left-a", "left-b"}, leaveIDs[:2])
	require.Equal(t, suspensionLeaveID, leaveIDs[3])
}

func TestRoomDepartureUpgradeSnapshots(t *testing.T) {
	directory := NewRoomDirectoryProjection()
	timeline := NewRoomTimelineProjection()
	notifications := newNotificationSourceProjection(newThreadProjection(timeline.eventIDs), timeline)
	records := make(map[string]*evtstream.SubjectEvent)
	var seq uint64
	var liveLeaves []string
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
		if isDeliverableLiveEVTRoomEvent(event) {
			if left, ok := RoomDepartureOf(event); ok {
				liveLeaves = append(liveLeaves, left.UserID)
				require.Empty(t, left.RemovedByUserID)
			}
		}
	}
	for _, event := range roomDeparturesV061(t) {
		apply(event)
		if event.GetRoomMemberRemoved() != nil {
			require.True(t, directory.Membership.IsMember("R", "A"), "old removal is audit only")
		}
	}
	require.Equal(t, []string{"A", "B"}, liveLeaves)
	require.Empty(t, directory.Membership.Members("R"))
	require.True(t, directory.Bans.IsActive("R", "B", time.Now()))

	// A rejoins after the upgrade. The removal is now the only leave.
	rejoin := newEvent("A", joinEvent("R", "A"))
	rejoin.GetUserJoinedRoom().HistoryCutoffSeq = seq
	apply(rejoin)
	require.Equal(t, seq-1, directory.Membership.historyCutoff("R", "A"))
	removal := newRoomRemovalEvent("M", "R", "A", evtv1.RoomMemberRemovalKind_ROOM_MEMBER_REMOVAL_KIND_MODERATION, "")
	apply(removal)
	require.Zero(t, directory.Membership.historyCutoff("R", "A"))
	join := newEvent("C", joinEvent("R", "C"))
	apply(join)
	suspendedRemoval := newRoomRemovalEvent("M", "R", "C", evtv1.RoomMemberRemovalKind_ROOM_MEMBER_REMOVAL_KIND_MODERATION, "")
	apply(suspendedRemoval)
	require.False(t, directory.Membership.IsMember("R", "C"))
	require.False(t, directory.Bans.IsActive("R", "C", time.Now()))
	ban := newEvent("M", &evtv1.Event{Event: &evtv1.Event_RoomMemberBanned{RoomMemberBanned: &evtv1.RoomMemberBannedEvent{
		RoomId: "R", UserId: "C", Reason: "private",
	}}})
	apply(ban)
	require.False(t, isDeliverableLiveEVTRoomEvent(ban))
	require.Equal(t, []string{"A", "B", "A", "C"}, liveLeaves)

	// A snapshot must retain the actual EVT references used for hydration.
	check := func() {
		t.Helper()
		require.Empty(t, directory.Membership.Members("R"))
		require.Empty(t, notifications.badges.memberSince)
		require.Len(t, directory.Bans.ActiveRoomBans("R", time.Now()), 2)
		var ids []string
		for _, row := range timeline.RoomEvents("R", 20, 0) {
			require.NoError(t, validateTimelineEntryRecord(row, records[row.EventID]))
			ids = append(ids, row.EventID)
		}
		require.Equal(t, []string{suspendedRemoval.Id, join.Id, removal.Id, rejoin.Id, "left-b", "join-b", "left-a", "join-a", "create"}, ids)
	}
	check()
	restore := func(from, to snapshotProjection) {
		t.Helper()
		data, err := from.Snapshot()
		require.NoError(t, err)
		require.NoError(t, to.Restore(data))
	}
	d, tl := NewRoomDirectoryProjection(), NewRoomTimelineProjection()
	n := newNotificationSourceProjection(newThreadProjection(tl.eventIDs), tl)
	restore(directory, d)
	restore(timeline, tl)
	restore(notifications, n)
	directory, timeline, notifications = d, tl, n
	check()
}
