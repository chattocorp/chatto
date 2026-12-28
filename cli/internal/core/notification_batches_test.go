// SPDX-FileCopyrightText: 2026-present Chatto contributors
//
// SPDX-License-Identifier: AGPL-3.0-or-later

package core

import (
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	evtv1 "github.com/chattocorp/chatto/cli/internal/pb/chatto/core/evt/v1"
)

func notificationRoom(t *testing.T, size int, private bool) *badgeTestFixture {
	t.Helper()
	f := &badgeTestFixture{t: t, p: newDecisionTestView(nil)}
	f.apply(&evtv1.Event{Event: &evtv1.Event_RbacPermissionGranted{RbacPermissionGranted: rbacRolePermissionGrantedEvent(ScopeServer, "", RoleEveryone, PermMessageRead)}})
	f.apply(&evtv1.Event{Event: &evtv1.Event_RoomCreated{RoomCreated: &evtv1.RoomCreatedEvent{RoomId: "R1", Kind: evtv1.RoomKind_ROOM_KIND_CHANNEL, Private: private}}})
	for i := 1; i <= size; i++ {
		id := fmt.Sprintf("U%04d", i)
		f.apply(&evtv1.Event{Event: &evtv1.Event_UserAccountCreated{UserAccountCreated: &evtv1.UserAccountCreatedEvent{UserId: id}}})
		f.apply(joinEvent("R1", id))
	}
	return f
}

// Drive the production reader one generation at a time. The first read
// collects IDs, the second decides for the first batch.
func (f *badgeTestFixture) afterFirstBatch(change func() error) notificationRead {
	reads := 0
	at := time.Now()
	return func(decide func(*notificationDecisionSnapshot)) error {
		reads++
		if reads == 3 {
			if err := change(); err != nil {
				return err
			}
		}
		return f.p.withCurrent(at, func(s *notificationDecisionSnapshot) error {
			decide(s)
			return nil
		})
	}
}

func TestNotificationBatchSizes(t *testing.T) {
	const n = notificationBatchSize
	for _, size := range []int{0, 1, n - 1, n, n + 1, 2 * n, 2*n + 1} {
		t.Run(fmt.Sprint(size), func(t *testing.T) {
			f := notificationRoom(t, size, false)
			post := postedEvent(postedOpts{envelopeID: "post", roomID: "R1", actorID: "author"})
			seq := f.apply(post)
			var want []notificationRecipientDecision
			require.NoError(t, f.p.withCurrent(time.Now(), func(s *notificationDecisionSnapshot) error {
				want = buildMessageNotificationDecisions(s, post, seq, "")
				return nil
			}))
			secondBatch := false
			got, err := f.afterFirstBatch(func() error {
				secondBatch = true
				return nil
			}).messageDecisions(post, seq, "")
			require.NoError(t, err)
			require.Equal(t, size > n, secondBatch)
			require.Equal(t, want, got)
			require.Len(t, got, size)
			for i, d := range got {
				require.Equal(t, fmt.Sprintf("U%04d", i+1), d.recipientID)
				require.NotNil(t, d.signal.GetRoomMessageReceived())
				require.Equal(t, *badgeMode, d.mode)
			}
		})
	}
}

func TestNotificationChangesBetweenBatches(t *testing.T) {
	const n = notificationBatchSize
	last := fmt.Sprintf("U%04d", n+1)
	off := evtv1.NotificationDeliveryMode_NOTIFICATION_DELIVERY_MODE_OFF.Enum()
	for _, tc := range []struct {
		name   string
		change func(*badgeTestFixture)
	}{
		{"leave", func(f *badgeTestFixture) { f.apply(leaveEvent("R1", last)) }},
		{"rejoin", func(f *badgeTestFixture) {
			f.apply(leaveEvent("R1", last))
			f.apply(joinEvent("R1", last))
		}},
		{"policy", func(f *badgeTestFixture) { f.setMode(last, &evtv1.NotificationDeliveryModes{RoomMessages: off}) }},
		{"permission", func(f *badgeTestFixture) {
			f.apply(&evtv1.Event{Event: &evtv1.Event_RbacPermissionDenied{RbacPermissionDenied: rbacRolePermissionDeniedEvent(ScopeRoom, "R1", RoleEveryone, PermMessageRead)}})
		}},
		{"deleted room", func(f *badgeTestFixture) {
			f.apply(&evtv1.Event{Event: &evtv1.Event_RoomDeleted{RoomDeleted: &evtv1.RoomDeletedEvent{RoomId: "R1"}}})
		}},
		{"deleted account", func(f *badgeTestFixture) {
			f.apply(&evtv1.Event{Event: &evtv1.Event_UserAccountDeleted{UserAccountDeleted: &evtv1.UserAccountDeletedEvent{UserId: last}}})
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := notificationRoom(t, n+1, false)
			post := postedEvent(postedOpts{envelopeID: "post", roomID: "R1", actorID: "author"})
			seq := f.apply(post)
			decisions, err := f.afterFirstBatch(func() error {
				tc.change(f)
				return nil
			}).messageDecisions(post, seq, "")
			require.NoError(t, err)
			require.Len(t, decisions, n)
			require.NotEqual(t, last, decisions[n-1].recipientID)
		})
	}
	t.Run("universal access restored", func(t *testing.T) {
		f := notificationRoom(t, n, false)
		f.apply(&evtv1.Event{Event: &evtv1.Event_RoomUniversalChanged{RoomUniversalChanged: &evtv1.RoomUniversalChangedEvent{RoomId: "R1", Universal: true}}})
		f.apply(&evtv1.Event{Event: &evtv1.Event_UserAccountCreated{UserAccountCreated: &evtv1.UserAccountCreatedEvent{UserId: last}}})
		post := postedEvent(postedOpts{envelopeID: "post", roomID: "R1", actorID: "author"})
		seq := f.apply(post)
		decisions, err := f.afterFirstBatch(func() error {
			f.apply(&evtv1.Event{Event: &evtv1.Event_RbacPermissionGranted{RbacPermissionGranted: rbacRolePermissionGrantedEvent(ScopeServer, "", RoleEveryone, PermRoomJoin)}})
			return nil
		}).messageDecisions(post, seq, "")
		require.NoError(t, err)
		require.Len(t, decisions, n+1)
		require.Equal(t, last, decisions[n].recipientID)
	})
	t.Run("conversation moved into group", func(t *testing.T) {
		f := notificationRoom(t, n+1, true)
		f.apply(&evtv1.Event{Event: &evtv1.Event_RoomGroupCreated{RoomGroupCreated: &evtv1.RoomGroupCreatedEvent{GroupId: "G1"}}})
		post := postedEvent(postedOpts{envelopeID: "post", roomID: "R1", actorID: "author"})
		seq := f.apply(post)
		decisions, err := f.afterFirstBatch(func() error {
			f.apply(&evtv1.Event{Event: &evtv1.Event_RoomAddedToGroup{RoomAddedToGroup: &evtv1.RoomAddedToGroupEvent{GroupId: "G1", RoomId: "R1"}}})
			return nil
		}).messageDecisions(post, seq, "")
		require.NoError(t, err)
		require.Len(t, decisions, n+1)
		require.NotNil(t, decisions[n-1].signal.GetDirectMessageReceived())
		require.NotNil(t, decisions[n].signal.GetRoomMessageReceived())
		require.Equal(t, *badgeMode, decisions[n].mode)
	})
	t.Run("unfollow and late follow", func(t *testing.T) {
		f := notificationRoom(t, n+2, false)
		other := fmt.Sprintf("U%04d", n+2)
		f.post("root", "U0001", "")
		for i := 2; i <= n+2; i++ {
			f.apply(threadFollowEvent(fmt.Sprintf("U%04d", i), "root", true))
		}
		post := postedEvent(postedOpts{envelopeID: "post", roomID: "R1", actorID: "author", inThread: "root"})
		post.GetMessagePosted().Mentions = []*evtv1.MessageMention{{UserId: last, Cause: &evtv1.MessageMention_Direct{Direct: &evtv1.DirectUserMention{}}}}
		seq := f.apply(post)
		decisions, err := f.afterFirstBatch(func() error {
			f.apply(threadFollowEvent(last, "root", false))
			f.apply(threadFollowEvent(other, "root", false))
			f.apply(threadFollowEvent(other, "root", true))
			return nil
		}).messageDecisions(post, seq, "")
		require.NoError(t, err)
		require.Len(t, decisions, n+1)
		require.Equal(t, last, decisions[n].recipientID)
		require.NotNil(t, decisions[n].signal.GetDirectMentionReceived())
	})
	t.Run("failed read and retry", func(t *testing.T) {
		f := notificationRoom(t, n+1, false)
		post := postedEvent(postedOpts{envelopeID: "post", roomID: "R1", actorID: "author"})
		seq := f.apply(post)
		failed := errors.New("read failed")
		decisions, err := f.afterFirstBatch(func() error { return failed }).messageDecisions(post, seq, "")
		require.ErrorIs(t, err, failed)
		require.Nil(t, decisions)
		decisions, err = f.afterFirstBatch(func() error { return nil }).messageDecisions(post, seq, "")
		require.NoError(t, err)
		require.Len(t, decisions, n+1)
		decisions, err = f.afterFirstBatch(func() error {
			f.apply(&evtv1.Event{Event: &evtv1.Event_MessageRetracted{MessageRetracted: &evtv1.MessageRetractedEvent{RoomId: "R1", EventId: "post"}}})
			return nil
		}).messageDecisions(post, seq, "")
		require.NoError(t, err)
		require.Empty(t, decisions)
	})
}

func TestNotificationCallChangesBetweenBatches(t *testing.T) {
	f := notificationRoom(t, notificationBatchSize+1, false)
	f.apply(&evtv1.Event{Event: &evtv1.Event_RbacPermissionGranted{RbacPermissionGranted: rbacRolePermissionGrantedEvent(ScopeServer, "", RoleEveryone, PermCallJoin)}})
	mode := evtv1.NotificationDeliveryMode_NOTIFICATION_DELIVERY_MODE_IN_APP_NOTIFICATION.Enum()
	f.setMode("U0001", &evtv1.NotificationDeliveryModes{RoomCalls: mode})
	calls := NewCallStateProjection()
	source := evtv1.CallParticipantEventSource_CALL_PARTICIPANT_EVENT_SOURCE_USER
	start := newCallStartedEvent("R1", "caller", "call", "key", source)
	require.NoError(t, calls.Apply(start, f.seq+1))
	call, ok := calls.ActiveCall("R1")
	require.True(t, ok)
	run := func(change func() error) []notificationRecipientDecision {
		read := f.afterFirstBatch(change)
		withCalls := notificationRead(func(decide func(*notificationDecisionSnapshot)) error {
			return read(func(s *notificationDecisionSnapshot) {
				s.calls = calls
				decide(s)
			})
		})
		decisions, err := withCalls.callDecisions("caller", "R1", call)
		require.NoError(t, err)
		return decisions
	}
	require.Len(t, run(func() error { return nil }), 1)
	require.Empty(t, run(func() error { return calls.Apply(start, f.seq+2) }))
	call, ok = calls.ActiveCall("R1")
	require.True(t, ok)
	require.Empty(t, run(func() error { return calls.Apply(newCallEndedEvent("R1", "caller", "call", source), f.seq+3) }))
}
