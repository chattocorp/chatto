// SPDX-FileCopyrightText: 2026-present Chatto contributors
// SPDX-License-Identifier: AGPL-3.0-or-later

package core

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	evtv1 "github.com/chattocorp/chatto/cli/internal/pb/chatto/core/evt/v1"
	notificationv1 "github.com/chattocorp/chatto/cli/internal/pb/chatto/core/notification/v1"
)

func TestScopedRoleMentionUsesContainingThread(t *testing.T) {
	f := localRoles(t)
	thread, reply := f.thread(t)
	ctx := f.ctx
	_, err := f.updateServerRole(ctx, f.owner, AdminRoleUpdateInput{Name: "helper", Pingable: new(true)}, nil)
	require.NoError(t, err)
	_, err = f.JoinRoom(ctx, f.manager, KindChannel, f.manager, thread.RoomID)
	require.NoError(t, err)
	require.NoError(t, f.change(f.owner, f.manager, "helper", thread, false))
	sibling, err := f.PostMessage(ctx, KindChannel, thread.RoomID, f.member, "other", nil, "", "", nil, false)
	require.NoError(t, err)
	post := func(root, quote string, want int) *evtv1.Event {
		t.Helper()
		event, err := f.PostMessage(ctx, KindChannel, thread.RoomID, f.member, "@helper @Helper", nil, root, quote, nil, false)
		require.NoError(t, err)
		msg := event.GetMessagePosted()
		require.Len(t, msg.Mentions, want)
		require.Len(t, msg.MentionedUserIds, want)
		if want != 0 {
			require.Equal(t, f.manager, msg.Mentions[0].UserId)
			require.Equal(t, "helper", msg.Mentions[0].GetRole().RoleName)
		}
		return event
	}
	post("", "", 0)
	post(sibling.Id, "", 0)
	post(thread.ThreadRootEventID, "", 1)
	derived := post("", reply, 1)
	require.Equal(t, thread.ThreadRootEventID, derived.GetMessagePosted().InThread)
	require.NoError(t, f.change(f.owner, f.manager, "helper", f.room, false))
	other := mustCreateRoom(t, ctx, f.ChattoCore, SystemActorID, KindChannel, f.group.GroupID, "adjacent", "")
	_, err = f.JoinRoom(ctx, f.manager, KindChannel, f.manager, other.Id)
	require.NoError(t, err)
	checkRoom := func(roomID string, want ...string) {
		t.Helper()
		recipients, err := f.ResolveRoomMentions(ctx, KindChannel, roomID, []string{"helper"})
		require.NoError(t, err)
		require.ElementsMatch(t, want, recipients)
	}
	checkRoom(other.Id)
	require.NoError(t, f.change(f.owner, f.manager, "helper", f.group, false))
	checkRoom(other.Id, f.manager)
	group := mustCreateRoomGroup(t, ctx, f.ChattoCore, SystemActorID, "Moved", "")
	require.NoError(t, f.roomLayout.MoveRoomToGroup(ctx, SystemActorID, other.Id, group.Id))
	checkRoom(other.Id)
	conversation, err := f.RoomCommands().CreateRoom(ctx, RoomCreateInput{ActorID: f.manager, Private: true})
	require.NoError(t, err)
	checkRoom(conversation.Id)
	post("", "", 1)
	post(thread.ThreadRootEventID, "", 1)
	users, err := f.GetRoleUsers(ctx, "helper")
	require.NoError(t, err)
	require.Empty(t, users)
	dm, _, err := f.RoomCommands().StartDM(ctx, RoomStartDMInput{ActorID: f.member, ParticipantIDs: []string{f.manager}})
	require.NoError(t, err)
	recipients, err := f.ResolveRoomMentions(ctx, KindDM, dm.Id, []string{"helper"})
	require.NoError(t, err)
	require.Empty(t, recipients)
	require.NoError(t, f.AssignServerRole(ctx, SystemActorID, f.manager, "helper"))
	post(thread.ThreadRootEventID, "", 1)
}

func TestScopedRoleNotificationAccessSurvivesRestore(t *testing.T) {
	f := newBadgeTestFixture(t)
	f.apply(&evtv1.Event{Event: &evtv1.Event_RoomGroupCreated{RoomGroupCreated: &evtv1.RoomGroupCreatedEvent{GroupId: "G"}}})
	f.apply(&evtv1.Event{Event: &evtv1.Event_RoomAddedToGroup{RoomAddedToGroup: &evtv1.RoomAddedToGroupEvent{GroupId: "G", RoomId: "R1"}}})
	f.apply(&evtv1.Event{Event: &evtv1.Event_RbacPermissionDenied{RbacPermissionDenied: rbacRolePermissionDeniedEvent(ScopeServer, "", RoleEveryone, PermMessageRead)}})
	f.apply(&evtv1.Event{Event: &evtv1.Event_RbacPermissionGranted{RbacPermissionGranted: rbacRolePermissionGrantedEvent(ScopeServer, "", "reader", PermMessageRead)}})
	f.apply(&evtv1.Event{Event: &evtv1.Event_RbacRoleCreated{RbacRoleCreated: &evtv1.RbacRoleCreatedEvent{RoleName: "blocked", RequiresShieldMode: true}}})
	f.apply(&evtv1.Event{Event: &evtv1.Event_RbacPermissionDenied{RbacPermissionDenied: rbacRolePermissionDeniedEvent(ScopeServer, "", "blocked", PermMessageRead)}})
	f.setMode("U1", &evtv1.NotificationDeliveryModes{RoleMentions: evtv1.NotificationDeliveryMode_NOTIFICATION_DELIVERY_MODE_UNREAD_BADGE.Enum()})
	f.post("root", "U2", "")
	f.post("other", "U2", "")
	target := RoleAssignmentTarget{RoomID: "R1", ThreadRootEventID: "root"}
	f.apply(scopedRoleEvent("", scopedRoleAssignment{"U1", "reader", target}, false))
	mention := &evtv1.MessageMention{UserId: "U1", Cause: &evtv1.MessageMention_Role{Role: &evtv1.RoleMessageMention{RoleName: "reader"}}}
	source := &evtv1.Event{Id: "reply", ActorId: "U2", Event: &evtv1.Event_MessagePosted{MessagePosted: &evtv1.MessagePostedEvent{RoomId: "R1", InThread: "root", InReplyTo: "other", Mentions: []*evtv1.MessageMention{mention}}}}
	seq := f.apply(source)
	check := func(visible bool) {
		t.Helper()
		require.Equal(t, visible, f.unread("U1", "root"))
		require.Equal(t, visible, f.unread("U1", ""))
		require.False(t, f.unread("U1", "other"))
		require.NoError(t, f.p.withCurrent(time.Now(), func(s *notificationDecisionSnapshot) error {
			require.False(t, s.notificationReadAccess("U1", "R1", "").broad)
			require.False(t, s.notificationReadAccess("U1", "R1", "other").broad)
			require.Equal(t, visible, s.canNotifyReaction("U1", "U2", "R1", "root", seq))
			require.Equal(t, visible, len(buildMessageNotificationDecisions(s, source, seq, "")) == 1)
			return nil
		}))
	}
	check(true)
	parts, err := f.p.view.SnapshotComponents()
	require.NoError(t, err)
	f.p = newDecisionTestView(nil)
	require.NoError(t, f.p.view.RestoreComponents(parts))
	check(true)
	f.apply(scopedRoleEvent("", scopedRoleAssignment{"U1", "blocked", target}, false))
	check(false)
	f.apply(scopedRoleEvent("", scopedRoleAssignment{"U1", "blocked", target}, true))
	check(true)
	f.apply(scopedRoleEvent("", scopedRoleAssignment{"U1", "reader", target}, true))
	check(false)
}

func TestScopedRoleStoredNotificationVisibility(t *testing.T) {
	f := localRoles(t)
	target, reply := f.thread(t)
	_, err := f.JoinRoom(f.ctx, f.manager, KindChannel, f.manager, target.RoomID)
	require.NoError(t, err)
	require.NoError(t, f.DenyRoomPermission(f.ctx, SystemActorID, target.RoomID, RoleEveryone, PermMessageRead))
	require.NoError(t, f.GrantRoomPermission(f.ctx, SystemActorID, target.RoomID, "helper", PermMessageRead))
	require.NoError(t, f.change(f.owner, f.manager, "helper", target, false))
	occurrence := func(id string) *notificationv1.NotificationOccurrence {
		return &notificationv1.NotificationOccurrence{RecipientId: f.manager, Signal: testNotificationSignal(notificationTestSignalRoleMention, target.RoomID, id)}
	}
	// The stored reply has no thread hint. A hint on a root cannot grant access.
	list := []*notificationv1.NotificationOccurrence{occurrence(reply), occurrence(target.ThreadRootEventID)}
	notificationSignalMessage(list[1].Signal).ThreadRootEventId = &target.ThreadRootEventID
	check := func(want int) {
		t.Helper()
		visible, err := f.NotificationOccurrences().VisibleOccurrences(withPrivilegedModeEvaluation(f.ctx, f.manager, false), f.manager, list)
		require.NoError(t, err)
		require.Len(t, visible, want)
		if want > 0 {
			require.Same(t, list[0], visible[0])
		}
	}
	check(1)
	notificationSignalMessage(list[1].Signal).ThreadRootEventId = nil
	check(2)
	require.NoError(t, f.DenyRoomPermission(f.ctx, SystemActorID, target.RoomID, "helper", PermMessageRead))
	check(0)
	require.NoError(t, f.change(f.owner, f.manager, "helper", target, true))
	check(0)
}

func TestScopedRoleReplayAndMove(t *testing.T) {
	f := localRoles(t)
	before, err := f.PlanRealtimeReplay(f.ctx, f.member, "", nil)
	require.NoError(t, err)
	for _, revoke := range []bool{false, true} {
		require.NoError(t, f.change(f.owner, f.member, "helper", f.group, revoke))
	}
	replay, err := f.PlanRealtimeReplay(f.ctx, f.member, before.BoundaryCursor, nil)
	require.NoError(t, err)
	require.False(t, replay.Reset)
	require.Len(t, replay.Events, 2)
	require.Equal(t, f.group.GroupID, replay.Events[0].EVTEvent().GetRbacRoleAssigned().GetTarget().GetGroupId())
	require.Equal(t, f.group.GroupID, replay.Events[1].EVTEvent().GetRbacRoleRevoked().GetTarget().GetGroupId())
	require.NoError(t, f.change(f.owner, f.member, "helper", f.group, false))
	other := mustCreateRoomGroup(t, f.ctx, f.ChattoCore, SystemActorID, "Other", "")
	moved := mustCreateRoom(t, f.ctx, f.ChattoCore, SystemActorID, KindChannel, f.group.GroupID, "moving", "", WithUniversalRoom(true))
	require.NoError(t, f.DenyRoomPermission(f.ctx, SystemActorID, moved.Id, RoleEveryone, PermRoomJoin))
	require.NoError(t, f.GrantRoomPermission(f.ctx, SystemActorID, moved.Id, "helper", PermRoomJoin))
	stream, err := f.StreamMyEventsWithOptions(f.ctx, f.member, StreamMyEventsOptions{})
	require.NoError(t, err)
	hub := f.myEventsModel.hub
	principal, _ := myEventsPrincipalForContext(f.ctx, f.member)
	member := func() bool {
		hub.mu.Lock()
		defer hub.mu.Unlock()
		state := hub.users[principal]
		require.NotNil(t, state)
		_, ok := state.memberRooms[moved.Id]
		return ok
	}
	require.True(t, member())
	require.True(t, f.LocalRoleAccessChanged(f.member, nil, "helper"))
	require.False(t, f.LocalRoleAccessChanged(f.manager, nil, "helper"))
	require.NoError(t, f.roomLayout.MoveRoomToGroup(f.ctx, SystemActorID, moved.Id, other.Id))
	timeout := time.After(5 * time.Second)
	for {
		select {
		case e, ok := <-stream:
			require.True(t, ok)
			if e.EVTEvent().GetRoomAddedToGroup().GetGroupId() != other.Id {
				continue
			}
			require.False(t, member())
			rooms, _, err := hub.captureVisibilitySnapshot(f.ctx, f.member)
			require.NoError(t, err)
			require.NotContains(t, rooms, moved.Id)
			reconnect, err := f.PlanRealtimeReplay(f.ctx, f.member, replay.BoundaryCursor, nil)
			require.NoError(t, err)
			require.True(t, reconnect.Reset)
			return
		case <-timeout:
			t.Fatal("missing move")
		}
	}
}

func TestScopedRoleBotNotificationCeiling(t *testing.T) {
	f := localRoles(t)
	thread, _ := f.thread(t)
	allowBotCreation(t, f.ctx, f.ChattoCore, f.manager)
	bot, err := f.CreateBot(f.ctx, f.manager, "local_bot", "Local Bot")
	require.NoError(t, err)
	id := bot.User.Id
	_, err = f.AddMember(f.ctx, SystemActorID, KindChannel, thread.RoomID, id)
	require.NoError(t, err)
	require.NoError(t, f.GrantUserRoomPermission(f.ctx, SystemActorID, thread.RoomID, id, PermMessageRead))
	require.NoError(t, f.DenyRoomPermission(f.ctx, SystemActorID, thread.RoomID, RoleEveryone, PermMessageRead))
	require.NoError(t, f.GrantRoomPermission(f.ctx, SystemActorID, thread.RoomID, "helper", PermMessageRead))
	move := &evtv1.Event{Event: &evtv1.Event_RoomRemovedFromGroup{RoomRemovedFromGroup: &evtv1.RoomRemovedFromGroupEvent{GroupId: f.group.GroupID, RoomId: thread.RoomID}}}
	check := func(want bool) {
		t.Helper()
		can, err := f.CanReadMessage(f.ctx, id, KindChannel, thread.RoomID, thread.ThreadRootEventID)
		require.NoError(t, err)
		require.Equal(t, want, can)
		require.Equal(t, want, f.LocalRoleAccessChanged(id, move, ""))
		require.Equal(t, want, f.LocalRoleAccessChanged(id, nil, "helper"))
		require.NoError(t, f.notificationMaterializer.withCurrent(f.ctx, time.Now(), func(s *notificationDecisionSnapshot) error {
			require.Equal(t, want, s.notificationReadAccess(id, thread.RoomID, thread.ThreadRootEventID).broad)
			require.False(t, s.notificationReadAccess(id, thread.RoomID, "").broad)
			return nil
		}))
	}
	check(false)
	require.NoError(t, f.change(f.owner, f.manager, "helper", thread, false))
	check(true)
	for _, denyOwner := range []bool{false, true} {
		if denyOwner {
			require.NoError(t, f.GrantUserRoomPermission(f.ctx, SystemActorID, thread.RoomID, id, PermMessageRead))
			require.NoError(t, f.DenyRoomPermission(f.ctx, SystemActorID, thread.RoomID, "helper", PermMessageRead))
		} else {
			require.NoError(t, f.ClearUserRoomPermissionState(f.ctx, SystemActorID, thread.RoomID, id, PermMessageRead))
		}
		can, err := f.CanReadMessage(f.ctx, id, KindChannel, thread.RoomID, thread.ThreadRootEventID)
		require.NoError(t, err)
		require.False(t, can)
	}
	require.NoError(t, f.DeleteServerRole(f.ctx, SystemActorID, "helper"))
	check(false)
}
