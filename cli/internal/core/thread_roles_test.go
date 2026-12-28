// SPDX-FileCopyrightText: 2026-present Chatto contributors
// SPDX-License-Identifier: AGPL-3.0-or-later

package core

import (
	"context"
	"testing"

	evtv1 "github.com/chattocorp/chatto/cli/internal/pb/chatto/core/evt/v1"
	"github.com/stretchr/testify/require"
)

func TestThreadRoleMessageConsumers(t *testing.T) {
	f := localRoles(t)
	ctx := f.ctx
	key, reply := f.thread(t)
	room, root, user := key.RoomID, key.ThreadRootEventID, f.manager
	_, err := f.JoinRoom(ctx, user, KindChannel, user, room)
	require.NoError(t, err)
	sibling, err := f.PostMessage(ctx, KindChannel, room, f.member, "sibling", nil, "", "", nil, false)
	require.NoError(t, err)
	asset := uploadRoomAttachment(t, f.ChattoCore, ctx, f.member, room, "thread.png")
	post, err := f.PostMessage(ctx, KindChannel, room, f.member, "see sibling", []string{asset.Id}, root, sibling.Id, nil, true)
	require.NoError(t, err)
	echo, ok := f.roomModel.channelEchoEventID(post.Id)
	require.True(t, ok)
	require.NoError(t, f.GrantUserRoomPermission(ctx, SystemActorID, room, f.member, PermMessagePin))
	pin := func(id string) PinnedMessageState {
		t.Helper()
		state, err := f.RoomCommands().CreatePinnedMessage(ctx, PinnedMessageMutationInput{ActorID: f.member, RoomID: room, MessageEventID: id})
		require.NoError(t, err)
		return state
	}
	siblingPin, threadPin := pin(sibling.Id), pin(root)
	_, err = f.ReadState().MarkRoomAsRead(ctx, user, room, root, false)
	require.NoError(t, err)
	require.NoError(t, f.change(f.owner, user, "helper", key, false))
	check := func(threadVisible, siblingVisible bool) {
		t.Helper()
		reads := f.RoomTimelineReads()
		entry, err := f.RoomDirectoryReads().GetRoom(ctx, user, room)
		require.NoError(t, err)
		require.Equal(t, threadVisible, entry.ViewerState.CanReadAssignedThreads)
		require.False(t, entry.ViewerState.CanShareHistory)
		marker, err := f.ReadState().GetRoomReadMarker(ctx, user, room)
		require.NoError(t, err)
		require.Equal(t, threadVisible, marker != nil)
		pins, err := reads.ListPinnedMessages(ctx, PinnedMessageListInput{ActorID: user, RoomID: room})
		require.NoError(t, err)
		require.Len(t, pins.Items, 1)
		if threadVisible {
			require.Equal(t, threadPin.PinEventID, pins.LatestPinEventID)
		} else {
			require.Equal(t, siblingPin.PinEventID, pins.LatestPinEventID)
		}
		batch, err := reads.BatchGetMessages(ctx, user, room, []string{root, reply, sibling.Id})
		require.NoError(t, err)
		if threadVisible {
			require.Len(t, batch.Events, 2)
		} else {
			require.Len(t, batch.Events, 1)
			require.Equal(t, sibling.Id, batch.Events[0].Id)
		}
		require.ErrorIs(t, f.Messages().SendTypingIndicator(ctx, TypingIndicatorInput{ActorID: user, RoomID: room, ThreadRootEventID: &reply}), ErrInvalidArgument)
		typing := f.Messages().SendTypingIndicator(ctx, TypingIndicatorInput{ActorID: user, RoomID: room, ThreadRootEventID: &root})
		if threadVisible {
			require.NoError(t, typing)
		} else {
			require.ErrorIs(t, typing, ErrPermissionDenied)
		}

		allowed, err := f.CanReadMessageEvent(ctx, user, KindChannel, room, post)
		require.NoError(t, err)
		require.Equal(t, threadVisible, allowed)
		allowed, err = f.CanReadRoomAsset(ctx, user, KindChannel, room, asset.Id)
		require.NoError(t, err)
		require.Equal(t, threadVisible, allowed)
		files, err := f.ListRoomAttachments(ctx, ListRoomAttachmentsInput{ActorID: user, RoomID: room})
		require.NoError(t, err)
		require.Equal(t, threadVisible, files.TotalCount > 0)
		_, err = reads.GetThreadEvents(ctx, ThreadTimelineEventsInput{ActorID: user, RoomID: room, ThreadRootEventID: root, Limit: 20})
		if threadVisible {
			require.NoError(t, err)
		} else {
			require.ErrorIs(t, err, ErrPermissionDenied)
		}
		page, err := reads.GetRoomEvents(ctx, RoomTimelineEventsInput{ActorID: user, RoomID: room, Limit: 20})
		require.NoError(t, err)
		seen := map[string]bool{}
		for _, event := range page.Page.Events {
			seen[event.Id] = true
		}
		require.Equal(t, threadVisible, seen[root])
		require.Equal(t, threadVisible, seen[echo])
		require.Equal(t, siblingVisible, seen[sibling.Id])
		var hits []MessageSearchHit
		for _, id := range []string{root, reply, post.Id, sibling.Id} {
			body, _, ok := f.roomModel.latestBodyReference(id)
			require.True(t, ok)
			hits = append(hits, MessageSearchHit{MessageID: id, RoomID: room, BodyEventID: body.BodyEventID})
		}
		scope, err := f.MessageSearchReads().ResolveScope(ctx, MessageSearchScopeInput{ActorID: user})
		require.NoError(t, err)
		results, err := f.MessageSearchReads().HydrateHits(ctx, user, scope, hits)
		require.NoError(t, err)
		seen = map[string]bool{}
		for _, result := range results {
			seen[result.Event.Id] = true
		}
		require.Equal(t, threadVisible, seen[root])
		require.Equal(t, threadVisible, seen[reply])
		require.Equal(t, threadVisible, seen[post.Id])
		require.Equal(t, siblingVisible, seen[sibling.Id])
	}
	require.NoError(t, f.DenyRoomPermission(ctx, SystemActorID, room, "helper", PermMessageRead))
	check(false, true)
	require.NoError(t, f.DenyRoomPermission(ctx, SystemActorID, room, RoleEveryone, PermMessageRead))
	require.NoError(t, f.GrantRoomPermission(ctx, SystemActorID, room, "helper", PermMessageRead))
	check(true, false)
	require.NoError(t, f.change(f.owner, user, "helper", key, true))
	_, err = f.RoomTimelineReads().GetMessage(ctx, user, room, reply)
	require.ErrorIs(t, err, ErrPermissionDenied)
}

func TestThreadRoleMembershipAndHistory(t *testing.T) {
	f := newScopedResolverFixture(t)
	ctx := t.Context()
	private := roomCreatedEvent("private", "private", "", evtv1.RoomKind_ROOM_KIND_CHANNEL)
	private.GetRoomCreated().Private = true
	f.apply(private)
	f.move("private", "G1")
	post := func(id, root string) {
		f.apply(&evtv1.Event{Id: id, ActorId: "U2", Event: &evtv1.Event_MessagePosted{MessagePosted: &evtv1.MessagePostedEvent{AuthorId: "U2", RoomId: "private", InThread: root}}})
	}
	post("before", "")
	post("reply", "before")
	f.assign("U1", RoleOwner, RoleAssignmentTarget{RoomID: "private", ThreadRootEventID: "before"})
	_, _, err := f.requireThreadMessageReader(ctx, "U1", "private", "before")
	require.ErrorIs(t, err, ErrNotRoomMember)
	join := joinEvent("private", "U1")
	join.GetUserJoinedRoom().HistoryCutoffSeq = f.seq
	f.apply(join)
	post("later", "before")
	post("after", "")
	post("reply-after", "after")
	f.assign("U1", RoleOwner, RoleAssignmentTarget{RoomID: "private", ThreadRootEventID: "after"})
	for _, id := range []string{"before", "reply", "later", "after", "reply-after"} {
		allowed, err := f.CanReadMessage(ctx, "U1", KindChannel, "private", id)
		require.NoError(t, err)
		require.Equal(t, id == "after" || id == "reply-after", allowed, id)
	}
}

func TestThreadRoleOwnerModeration(t *testing.T) {
	f := localRoles(t)
	key, reply := f.thread(t)
	room, root, user := key.RoomID, key.ThreadRootEventID, f.manager
	_, err := f.JoinRoom(f.ctx, user, KindChannel, user, room)
	require.NoError(t, err)
	require.NoError(t, f.change(f.owner, user, RoleOwner, key, false))
	ctx := withPrivilegedSelection(f.ctx, user, true, localOwnerSelection(key))
	a := f.authorization
	for _, perm := range []Permission{PermMessagePin, PermRoomManage, PermMessageEcho, PermMessagePost, PermMessageReact, PermMessageAttach} {
		require.NoError(t, f.DenyUserRoomPermission(f.ctx, SystemActorID, room, user, perm))
	}
	for _, perm := range []Permission{PermMessagePin, PermRoomManage, PermMessageEcho, PermMessagePost, PermRoleAssign, PermMessageManage, PermMessageReact, PermMessageAttach} {
		can, err := a.threadAllowed(ctx, user, KindChannel, room, root, perm)
		require.NoError(t, err)
		require.Equal(t, threadPermission(perm), can, perm)
	}
	grants, err := f.RoomTimelineReads().ThreadGrants(ctx, user, room, root)
	require.NoError(t, err)
	require.Equal(t, &ThreadGrants{Attach: true, Manage: true, Assign: true}, grants)
	can, err := a.canUpload(ctx, user, KindChannel, room)
	require.NoError(t, err)
	require.True(t, can)
	input := MessagePostAuthorizationInput{ActorID: user, RoomID: room, Body: "posted", HasAttachments: true, ThreadRootEventID: root}
	_, err = f.Messages().AuthorizePost(ctx, input)
	require.NoError(t, err)
	input.AlsoSendToChannel = true
	_, err = f.Messages().AuthorizePost(ctx, input)
	require.ErrorIs(t, err, ErrPermissionDenied)
	sibling, err := f.PostMessage(ctx, KindChannel, room, f.member, "sibling", nil, "", "", nil, false)
	require.NoError(t, err)
	change := func(id string, want bool) {
		t.Helper()
		grants, err := f.RoomTimelineReads().MessageGrants(ctx, user, room, id)
		require.NoError(t, err)
		if want {
			require.Equal(t, &MessageGrants{Manage: true, React: true}, grants)
		} else {
			require.Nil(t, grants)
		}
		body := "edited"
		_, _, err = f.Messages().UpdateMessage(ctx, MessageUpdateInput{RoomID: room, ActorID: user, EventID: id, Body: &body})
		if want {
			require.NoError(t, err)
		} else {
			require.ErrorIs(t, err, ErrPermissionDenied)
		}
		_, err = f.ReactionModel().AddReaction(ctx, ReactionMutationInput{ActorID: user, RoomID: room, MessageEventID: id, Emoji: "thumbsup"})
		if want {
			require.NoError(t, err)
		} else {
			require.ErrorIs(t, err, ErrPermissionDenied)
		}
		if !want {
			require.ErrorIs(t, f.Messages().DeleteMessage(ctx, MessageDeleteInput{ActorID: user, RoomID: room, EventID: id}), ErrPermissionDenied)
		}
	}
	change(root, false)
	change(sibling.Id, false)
	change(reply, true)
	err = f.EditMessage(ctx, user, KindChannel, room, reply, "must not land", withEditMessageAuthorization(),
		withEditMessageCommitAuthorization(func(attempt context.Context) error {
			return f.EditMessage(attempt, f.member, KindChannel, room, reply, "published", WithMessageChannelEcho(true))
		}))
	require.ErrorIs(t, err, ErrPermissionDenied)
	echo, ok := f.roomModel.channelEchoEventID(reply)
	require.True(t, ok)
	change(reply, false)
	change(echo, false)
	require.NoError(t, f.EditMessage(ctx, f.member, KindChannel, room, reply, "withdrawn", WithMessageChannelEcho(false)))
	require.NoError(t, f.Messages().DeleteMessage(ctx, MessageDeleteInput{ActorID: f.member, RoomID: room, EventID: root}))
	change(reply, true)
	require.NoError(t, f.Messages().DeleteMessage(ctx, MessageDeleteInput{ActorID: user, RoomID: room, EventID: reply}))
}

func TestThreadRoleMessageUIModeration(t *testing.T) {
	f := localRoles(t)
	ctx := f.ctx
	key, reply := f.thread(t)
	room, root := key.RoomID, key.ThreadRootEventID
	_, err := f.JoinRoom(ctx, f.manager, KindChannel, f.manager, room)
	require.NoError(t, err)
	require.NoError(t, f.GrantUserRoomPermission(ctx, SystemActorID, room, f.member, PermGenUIPublish))
	for _, id := range []string{root, reply} {
		_, err := f.SetMessageUI(ctx, f.member, room, id, "", []UIChange{{Document: voteUI}})
		require.NoError(t, err)
	}

	// A thread denial limits an otherwise room-wide moderator.
	require.NoError(t, f.GrantRoomPermission(ctx, SystemActorID, room, RoleEveryone, PermMessageManage))
	require.NoError(t, f.DenyRoomPermission(ctx, SystemActorID, room, "helper", PermMessageManage))
	require.NoError(t, f.change(f.owner, f.manager, "helper", key, false))
	require.ErrorIs(t, f.DeleteMessageUI(ctx, f.manager, room, reply), ErrPermissionDenied)

	// A thread grant covers only replies without a visible room echo.
	require.NoError(t, f.ClearRoomPermissionState(ctx, SystemActorID, room, RoleEveryone, PermMessageManage))
	require.NoError(t, f.GrantRoomPermission(ctx, SystemActorID, room, "helper", PermMessageManage))
	require.ErrorIs(t, f.DeleteMessageUI(ctx, f.manager, room, root), ErrPermissionDenied)
	require.NoError(t, f.EditMessage(ctx, f.member, KindChannel, room, reply, "shown", WithMessageChannelEcho(true)))
	echo, ok := f.roomModel.channelEchoEventID(reply)
	require.True(t, ok)
	require.ErrorIs(t, f.DeleteMessageUI(ctx, f.manager, room, echo), ErrPermissionDenied)
	require.ErrorIs(t, f.DeleteMessageUI(ctx, f.manager, room, reply), ErrPermissionDenied)
	require.NoError(t, f.EditMessage(ctx, f.member, KindChannel, room, reply, "hidden", WithMessageChannelEcho(false)))
	require.NoError(t, f.DeleteMessageUI(ctx, f.manager, room, reply))
}

func TestThreadRoleDelegationIncludesReplies(t *testing.T) {
	f := localRoles(t)
	key, _ := f.thread(t)
	ctx := f.ctx
	_, err := f.CreateServerRole(ctx, SystemActorID, "delegate", "Delegate", "")
	require.NoError(t, err)
	require.NoError(t, f.GrantServerPermission(ctx, SystemActorID, "delegate", PermRoleAssign))
	require.NoError(t, f.change(f.owner, f.manager, "delegate", key, false))
	require.NoError(t, f.GrantServerPermission(ctx, SystemActorID, "helper", PermMessagePost))
	require.NoError(t, f.DenyUserRoomPermission(ctx, SystemActorID, key.RoomID, f.manager, PermMessagePost))
	for _, perm := range []Permission{PermMessagePostInThread, PermMessagePostInInteractions} {
		require.NoError(t, f.DenyUserRoomPermission(ctx, SystemActorID, key.RoomID, f.manager, perm))
		require.ErrorIs(t, f.change(f.manager, f.member, "helper", key, false), ErrPermissionDenied)
		require.NoError(t, f.GrantUserRoomPermission(ctx, SystemActorID, key.RoomID, f.manager, perm))
	}
	require.NoError(t, f.change(f.manager, f.member, "helper", key, false))
}

func TestThreadRoleRootBadge(t *testing.T) {
	f := newBadgeTestFixture(t)
	f.apply(&evtv1.Event{Event: &evtv1.Event_RoomGroupCreated{RoomGroupCreated: &evtv1.RoomGroupCreatedEvent{GroupId: "G"}}})
	f.apply(&evtv1.Event{Event: &evtv1.Event_RoomAddedToGroup{RoomAddedToGroup: &evtv1.RoomAddedToGroupEvent{GroupId: "G", RoomId: "R1"}}})
	f.post("root", "U2", "")
	f.post("reply", "U2", "root")
	target := RoleAssignmentTarget{RoomID: "R1", ThreadRootEventID: "root"}
	f.apply(scopedRoleEvent("", scopedRoleAssignment{"U1", "reader", target}, false))
	require.True(t, f.unread("U1", ""))
	f.apply(&evtv1.Event{Event: &evtv1.Event_RbacPermissionDenied{RbacPermissionDenied: rbacRolePermissionDeniedEvent(ScopeServer, "", "reader", PermMessageRead)}})
	require.False(t, f.unread("U1", ""))
	f.apply(&evtv1.Event{Event: &evtv1.Event_RbacPermissionDenied{RbacPermissionDenied: rbacRolePermissionDeniedEvent(ScopeServer, "", RoleEveryone, PermMessageRead)}})
	f.apply(&evtv1.Event{Event: &evtv1.Event_RbacPermissionGranted{RbacPermissionGranted: rbacRolePermissionGrantedEvent(ScopeServer, "", "reader", PermMessageRead)}})
	require.True(t, f.unread("U1", ""))
}

func TestThreadRoleDelegationChecksDeniedPost(t *testing.T) {
	f := localRoles(t)
	ctx := f.ctx
	key, _ := f.thread(t)
	_, err := f.CreateServerRole(ctx, SystemActorID, "delegate", "Delegate", "")
	require.NoError(t, err)
	require.NoError(t, f.GrantServerPermission(ctx, SystemActorID, "delegate", PermRoleAssign))
	require.NoError(t, f.change(f.owner, f.manager, "delegate", f.room, false))
	// Leave message.post as the only source of permission to reply.
	require.NoError(t, f.ClearServerPermissionState(ctx, SystemActorID, RoleEveryone, PermMessagePostInThread))
	require.NoError(t, f.DenyServerPermission(ctx, SystemActorID, "helper", PermMessagePost))
	reply := func(want bool) {
		t.Helper()
		got, err := f.CanReplyInThread(ctx, f.member, KindChannel, key.RoomID, key.ThreadRootEventID)
		require.NoError(t, err)
		require.Equal(t, want, got)
	}
	reply(true)
	require.ErrorIs(t, f.change(f.manager, f.member, "helper", key, false), ErrPermissionDenied)
	require.NoError(t, f.change(f.owner, f.member, "helper", key, false))
	reply(false)
	require.NoError(t, f.GrantUserRoomPermission(ctx, SystemActorID, key.RoomID, f.member, PermMessagePostInThread))
	reply(true)
	require.NoError(t, f.DenyUserRoomPermission(ctx, SystemActorID, key.RoomID, f.manager, PermMessagePost))
	require.NoError(t, f.DenyUserRoomPermission(ctx, SystemActorID, key.RoomID, f.manager, PermMessagePostInThread))
	require.ErrorIs(t, f.change(f.manager, f.member, "helper", key, true), ErrPermissionDenied)
	require.NoError(t, f.change(f.owner, f.member, "helper", key, true))
	require.NoError(t, f.GrantUserPermission(ctx, SystemActorID, f.manager, PermRoleAssign))
	require.ErrorIs(t, f.change(f.manager, f.member, "helper", key, false), ErrPermissionDenied)
}

func TestThreadRoleDeletionWithoutRead(t *testing.T) {
	f := localRoles(t)
	ctx := f.ctx
	key, reply := f.thread(t)
	room := key.RoomID
	for _, user := range []string{f.manager, f.owner} {
		_, err := f.JoinRoom(ctx, user, KindChannel, user, room)
		require.NoError(t, err)
	}
	require.NoError(t, f.AssignAdminRole(ctx, f.manager))
	require.NoError(t, f.GrantUserRoomPermission(ctx, SystemActorID, room, f.manager, PermMessageManage))
	require.NoError(t, f.DenyUserRoomPermission(ctx, SystemActorID, room, f.manager, PermMessageRead))
	_, err := f.RoomTimelineReads().GetMessage(ctx, f.manager, room, reply)
	require.ErrorIs(t, err, ErrPermissionDenied)
	require.NoError(t, f.Messages().DeleteMessage(ctx, MessageDeleteInput{ActorID: f.manager, RoomID: room, EventID: reply}))
	reported, err := f.PostMessage(ctx, KindChannel, room, f.member, "reported", nil, key.ThreadRootEventID, "", nil, false)
	require.NoError(t, err)
	require.NoError(t, f.ReportMessage(ctx, f.owner, room, reported.Id, f.CurrentMessageBodyVersion(reported.Id).reference.BodyEventID, evtv1.ReportCategory_REPORT_CATEGORY_SPAM, ""))
	cases, _, err := f.ListCases(ctx, f.manager, 1, 0)
	require.NoError(t, err)
	require.Len(t, cases, 1)
	require.NoError(t, f.ResolveCase(ctx, f.manager, cases[0].ID, cases[0].Revision, reportDelete, ""))
	_, retracted, known := f.roomModel.latestBodyReference(reported.Id)
	require.True(t, known && retracted)
}
