package core

import (
	"sync"
	"testing"
	"time"

	"github.com/chattocorp/chatto/cli/internal/config"
	"github.com/chattocorp/chatto/cli/internal/evtstream"
	evtv1 "github.com/chattocorp/chatto/cli/internal/pb/chatto/core/evt/v1"
	"github.com/chattocorp/chatto/cli/internal/testutil"
	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/types/known/timestamppb"
)

func TestRoomInvitationLifecycle(t *testing.T) {
	c, _ := setupTestCore(t)
	ctx := testContext(t)
	sender, err := c.CreateUser(ctx, SystemActorID, "inviter", "Inviter", "password123")
	require.NoError(t, err)
	recipient, err := c.CreateUser(ctx, SystemActorID, "invitee", "Invitee", "password123")
	require.NoError(t, err)
	room, err := c.CreateRoom(ctx, sender.Id, KindChannel, "", "private", "Private")
	require.NoError(t, err)
	_, err = c.JoinRoom(ctx, sender.Id, KindChannel, sender.Id, room.Id)
	require.NoError(t, err)
	joinedView, err := c.RoomDirectoryReads().GetRoom(ctx, sender.Id, room.Id)
	require.NoError(t, err)
	require.False(t, joinedView.ViewerState.CanJoinRoom)
	require.True(t, joinedView.ViewerState.CanRejoin)
	_, err = c.RoomInvitations().Create(ctx, sender.Id, room.Id, recipient.Id, false)
	require.ErrorIs(t, err, ErrPermissionDenied)
	require.NoError(t, c.GrantUserRoomPermission(ctx, SystemActorID, room.Id, sender.Id, PermRoomInvite))
	require.NoError(t, c.DenyRoomPermission(ctx, SystemActorID, room.Id, RoleEveryone, PermRoomJoin))
	require.NoError(t, c.DenyRoomPermission(ctx, SystemActorID, room.Id, RoleEveryone, PermRoomList))
	require.NoError(t, c.DenyRoomPermission(ctx, SystemActorID, room.Id, RoleEveryone, PermMessageRead))
	invitation, err := c.RoomInvitations().Create(ctx, sender.Id, room.Id, recipient.Id, false)
	require.NoError(t, err)
	again, err := c.RoomInvitations().Create(ctx, sender.Id, room.Id, recipient.Id, false)
	require.NoError(t, err)
	require.Equal(t, invitation, again)
	dir, err := c.RoomDirectoryReads().GetRoom(ctx, recipient.Id, room.Id)
	require.NoError(t, err)
	require.NotNil(t, dir.ViewerState.Invitation)
	require.False(t, dir.ViewerState.IsMember)
	require.False(t, dir.ViewerState.CanReadMessages)
	require.True(t, dir.ViewerState.CanAcceptInvitation)
	_, err = c.RoomInvitations().Respond(ctx, sender.Id, invitation.ID, true)
	require.ErrorIs(t, err, ErrPermissionDenied)
	require.NoError(t, c.DenyUserRoomPermission(ctx, SystemActorID, room.Id, sender.Id, PermRoomInvite))
	_, err = c.RoomInvitations().Respond(ctx, recipient.Id, invitation.ID, true)
	require.ErrorIs(t, err, ErrPermissionDenied)
	require.NoError(t, c.GrantUserRoomPermission(ctx, SystemActorID, room.Id, sender.Id, PermRoomInvite))
	accepted, err := c.RoomInvitations().Respond(ctx, recipient.Id, invitation.ID, true)
	require.NoError(t, err)
	require.Equal(t, "accepted", accepted.Status)
	member, err := c.RoomMembershipExists(ctx, KindChannel, recipient.Id, room.Id)
	require.NoError(t, err)
	require.True(t, member)
	canRead, err := c.CanReadMessages(ctx, recipient.Id, KindChannel, room.Id)
	require.NoError(t, err)
	require.False(t, canRead)
	joinedView, err = c.RoomDirectoryReads().GetRoom(ctx, recipient.Id, room.Id)
	require.NoError(t, err)
	require.False(t, joinedView.ViewerState.CanRejoin)
	require.NoError(t, c.LeaveRoom(ctx, recipient.Id, KindChannel, recipient.Id, room.Id))
	_, err = c.RoomInvitations().Respond(ctx, recipient.Id, invitation.ID, true)
	require.NoError(t, err)
	member, err = c.RoomMembershipExists(ctx, KindChannel, recipient.Id, room.Id)
	require.NoError(t, err)
	require.False(t, member)
	facts, _, err := c.EventPublisher.SubjectEvents(ctx, evtstream.RoomAggregate(room.Id).Subject(evtstream.EventRoomInvitationAccepted))
	require.NoError(t, err)
	require.Len(t, facts, 1)
	require.Equal(t, recipient.Id, facts[0].ActorId)
}

func TestRoomInvitationConcurrentResponse(t *testing.T) {
	c, _ := setupTestCore(t)
	ctx := testContext(t)
	sender, err := c.CreateUser(ctx, SystemActorID, "sender", "Sender", "password123")
	require.NoError(t, err)
	recipient, err := c.CreateUser(ctx, SystemActorID, "recipient", "Recipient", "password123")
	require.NoError(t, err)
	room, err := c.CreateRoom(ctx, sender.Id, KindChannel, "", "race", "Race")
	require.NoError(t, err)
	_, err = c.JoinRoom(ctx, sender.Id, KindChannel, sender.Id, room.Id)
	require.NoError(t, err)
	require.NoError(t, c.GrantUserRoomPermission(ctx, SystemActorID, room.Id, sender.Id, PermRoomInvite))
	v, err := c.RoomInvitations().Create(ctx, sender.Id, room.Id, recipient.Id, false)
	require.NoError(t, err)
	var wg sync.WaitGroup
	for _, accept := range []bool{true, false} {
		wg.Go(func() { _, _ = c.RoomInvitations().Respond(ctx, recipient.Id, v.ID, accept) })
	}
	wg.Wait()
	v, err = c.RoomInvitations().Get(ctx, recipient.Id, v.ID)
	require.NoError(t, err)
	require.Contains(t, []string{"accepted", "declined"}, v.Status)
	member, err := c.RoomMembershipExists(ctx, KindChannel, recipient.Id, room.Id)
	require.NoError(t, err)
	require.Equal(t, v.Status == "accepted", member)
}

func TestRoomInvitationProjectionExpiryAndReplay(t *testing.T) {
	now := time.Now()
	p := NewRoomInvitationProjection()
	event := newEvent("sender", &evtv1.Event{Event: &evtv1.Event_RoomInvitationCreated{RoomInvitationCreated: &evtv1.RoomInvitationCreatedEvent{RoomId: "room", InvitationId: "invitation", RecipientId: "recipient", ExpiresAt: timestamppb.New(now.Add(time.Hour))}}})
	require.NoError(t, p.Apply(event, 1))
	require.Len(t, p.pendingInRoom("room", now), 1)
	require.Empty(t, p.pendingInRoom("room", now.Add(time.Hour)))
	v, ok := p.pending("room", "recipient", now)
	require.True(t, ok)
	require.Equal(t, "sender", v.SenderID)
	_, ok = p.pending("room", "recipient", now.Add(time.Hour))
	require.False(t, ok)
	require.NoError(t, p.Apply(newEvent("recipient", &evtv1.Event{Event: &evtv1.Event_RoomInvitationDeclined{RoomInvitationDeclined: &evtv1.RoomInvitationDeclinedEvent{RoomId: "room", InvitationId: "invitation", RecipientId: "recipient", SenderId: "sender"}}}), 2))
	v, ok = p.get("invitation")
	require.True(t, ok)
	require.Equal(t, "declined", v.Status)
}

func TestRoomInvitationRealtimeRecipientWithoutMembership(t *testing.T) {
	c, _ := setupTestCore(t)
	ctx := testContext(t)
	sender, err := c.CreateUser(ctx, SystemActorID, "replay-sender", "Sender", "password123")
	require.NoError(t, err)
	recipient, err := c.CreateUser(ctx, SystemActorID, "replay-recipient", "Recipient", "password123")
	require.NoError(t, err)
	outsider, err := c.CreateUser(ctx, SystemActorID, "replay-outsider", "Outsider", "password123")
	require.NoError(t, err)
	room, err := c.CreateRoom(ctx, sender.Id, KindChannel, "", "replay-room", "Private")
	require.NoError(t, err)
	_, err = c.JoinRoom(ctx, sender.Id, KindChannel, sender.Id, room.Id)
	require.NoError(t, err)
	// A room member who is not a participant of the invitation.
	member, err := c.CreateUser(ctx, SystemActorID, "replay-member", "Member", "password123")
	require.NoError(t, err)
	_, err = c.JoinRoom(ctx, member.Id, KindChannel, member.Id, room.Id)
	require.NoError(t, err)
	require.NoError(t, c.GrantUserRoomPermission(ctx, SystemActorID, room.Id, sender.Id, PermRoomInvite))
	require.NoError(t, c.DenyRoomPermission(ctx, SystemActorID, room.Id, RoleEveryone, PermRoomList))
	viewers := []string{sender.Id, recipient.Id, member.Id, outsider.Id}
	check := func(change func(), kind string) {
		t.Helper()
		cursors := map[string]string{}
		for _, user := range viewers {
			before, err := c.PlanRealtimeReplay(ctx, user, "", nil)
			require.NoError(t, err)
			cursors[user] = before.BoundaryCursor
		}
		change()
		facts, seq, err := c.EventPublisher.SubjectEvents(ctx, evtstream.RoomAggregate(room.Id).Subject(kind))
		require.NoError(t, err)
		require.NotEmpty(t, facts)
		fact := facts[len(facts)-1]
		for _, user := range viewers {
			rooms := map[string]struct{}{}
			if user == member.Id || user == sender.Id {
				rooms[room.Id] = struct{}{}
			}
			visible := c.myEventsModel.filterReadyEVTRoomSubjectEvent(ctx, user, rooms, room.Id, fact, seq)
			require.Equal(t, user != outsider.Id, visible)
			plan, err := c.PlanRealtimeReplay(ctx, user, cursors[user], nil)
			require.NoError(t, err)
			if user != outsider.Id || kind != evtstream.EventRoomInvitationAccepted {
				require.False(t, plan.Reset)
			}
			found := false
			for _, e := range plan.Events {
				if e.EVTEvent().GetId() == fact.Id {
					found = true
				}
			}
			require.Equal(t, user != outsider.Id, found)
		}
	}
	var invitation RoomInvitationState
	for _, accept := range []bool{false, true} {
		check(func() {
			invitation, err = c.RoomInvitations().Create(ctx, sender.Id, room.Id, recipient.Id, false)
			require.NoError(t, err)
		}, evtstream.EventRoomInvitationCreated)
		kind := evtstream.EventRoomInvitationDeclined
		if accept {
			kind = evtstream.EventRoomInvitationAccepted
		}
		check(func() {
			_, err = c.RoomInvitations().Respond(ctx, recipient.Id, invitation.ID, accept)
			require.NoError(t, err)
		}, kind)
		rows, err := c.RoomInvitations().ListPendingInvitees(ctx, member.Id, room.Id)
		require.NoError(t, err)
		require.Empty(t, rows)
	}
	before, err := c.PlanRealtimeReplay(ctx, member.Id, "", nil)
	require.NoError(t, err)
	require.NoError(t, c.LeaveRoom(ctx, member.Id, KindChannel, member.Id, room.Id))
	_, err = c.RoomInvitations().Create(ctx, sender.Id, room.Id, outsider.Id, false)
	require.NoError(t, err)
	facts, seq, err := c.EventPublisher.SubjectEvents(ctx, evtstream.RoomAggregate(room.Id).Subject(evtstream.EventRoomInvitationCreated))
	require.NoError(t, err)
	require.False(t, c.myEventsModel.filterReadyEVTRoomSubjectEvent(ctx, member.Id, map[string]struct{}{room.Id: {}}, room.Id, facts[len(facts)-1], seq))
	plan, err := c.PlanRealtimeReplay(ctx, member.Id, before.BoundaryCursor, nil)
	require.NoError(t, err)
	for _, event := range plan.Events {
		require.Nil(t, event.EVTEvent().GetRoomInvitationCreated())
	}
}

func TestPendingInviteeVisibility(t *testing.T) {
	c, _ := setupTestCore(t)
	ctx := testContext(t)
	create := func(name string) string {
		u, err := c.CreateUser(ctx, SystemActorID, "pending-"+name, name, "password123")
		require.NoError(t, err)
		return u.Id
	}
	sender, member, target, owner := create("sender"), create("member"), create("target"), create("owner")
	room, err := c.CreateRoom(ctx, sender, KindChannel, "", "pending", "")
	require.NoError(t, err)
	for _, id := range []string{sender, member} {
		_, err = c.JoinRoom(ctx, id, KindChannel, id, room.Id)
		require.NoError(t, err)
	}
	require.NoError(t, c.AssignServerRole(ctx, SystemActorID, owner, RoleOwner))
	require.NoError(t, c.GrantUserRoomPermission(ctx, SystemActorID, room.Id, sender, PermRoomInvite))
	v, err := c.RoomInvitations().Create(ctx, sender, room.Id, target, false)
	require.NoError(t, err)
	for _, id := range []string{target, owner} {
		_, err = c.RoomInvitations().ListPendingInvitees(withPrivilegedModeEvaluation(ctx, id, true), id, room.Id)
		require.ErrorIs(t, err, ErrNotRoomMember)
	}
	require.NoError(t, c.DenyRoomPermission(ctx, SystemActorID, room.Id, RoleEveryone, PermMessageRead))
	require.NoError(t, c.DenyUserRoomPermission(ctx, SystemActorID, room.Id, sender, PermRoomInvite))
	rows, err := c.RoomInvitations().ListPendingInvitees(ctx, member, room.Id)
	require.NoError(t, err)
	require.Equal(t, []PendingInvitee{{RecipientID: target, ExpiresAt: v.ExpiresAt}}, rows)
	_, err = c.RoomInvitations().Get(ctx, member, v.ID)
	require.ErrorIs(t, err, ErrNotFound)
	_, err = c.JoinRoom(ctx, target, KindChannel, target, room.Id)
	require.NoError(t, err)
	rows, err = c.RoomInvitations().ListPendingInvitees(ctx, member, room.Id)
	require.NoError(t, err)
	require.Empty(t, rows)
	require.NoError(t, c.LeaveRoom(ctx, target, KindChannel, target, room.Id))
	require.NoError(t, c.DeleteUser(ctx, SystemActorID, target))
	rows, err = c.RoomInvitations().ListPendingInvitees(ctx, member, room.Id)
	require.NoError(t, err)
	require.Empty(t, rows)
	dm, _, err := c.FindOrCreateDM(ctx, member, []string{sender})
	require.NoError(t, err)
	universal, err := c.CreateRoom(ctx, sender, KindChannel, "", "universal", "", WithUniversalRoom(true))
	require.NoError(t, err)
	_, err = c.JoinRoom(ctx, member, KindChannel, member, universal.Id)
	require.NoError(t, err)
	_, err = c.ArchiveRoom(ctx, sender, KindChannel, room.Id)
	require.NoError(t, err)
	for _, id := range []string{dm.Id, universal.Id, room.Id, "absent"} {
		_, err = c.RoomInvitations().ListPendingInvitees(ctx, member, id)
		require.ErrorIs(t, err, ErrNotFound)
	}
}

// A second and a newly started replica must use EVT, not a sender-local cache.
func TestRoomInvitationReplicaRecovery(t *testing.T) {
	ns, _ := testutil.StartNATS(t)
	cfg := config.CoreConfig{SecretKey: "room-invitation-replica-secret", Assets: config.AssetsConfig{SigningSecret: "room-invitation-signing-secret"}}
	first := startReplica(t, ns, cfg)
	second := startReplica(t, ns, cfg)
	ctx := testContext(t)
	sender, err := first.CreateUser(ctx, SystemActorID, "replica-sender", "Sender", "password123")
	require.NoError(t, err)
	recipient, err := first.CreateUser(ctx, SystemActorID, "replica-recipient", "Recipient", "password123")
	require.NoError(t, err)
	room, err := first.CreateRoom(ctx, sender.Id, KindChannel, "", "replica-room", "")
	require.NoError(t, err)
	_, err = first.JoinRoom(ctx, sender.Id, KindChannel, sender.Id, room.Id)
	require.NoError(t, err)
	require.NoError(t, first.GrantUserRoomPermission(ctx, SystemActorID, room.Id, sender.Id, PermRoomInvite))
	invite, err := first.RoomInvitations().Create(ctx, sender.Id, room.Id, recipient.Id, false)
	require.NoError(t, err)
	duplicate, err := second.RoomInvitations().Create(ctx, sender.Id, room.Id, recipient.Id, false)
	require.NoError(t, err)
	require.Equal(t, invite.ID, duplicate.ID)
	recovered := startReplica(t, ns, cfg)
	rows, err := recovered.RoomInvitations().ListPendingInvitees(ctx, sender.Id, room.Id)
	require.NoError(t, err)
	require.Equal(t, []PendingInvitee{{RecipientID: recipient.Id, ExpiresAt: invite.ExpiresAt}}, rows)
	pending, err := recovered.RoomInvitations().Get(ctx, recipient.Id, invite.ID)
	require.NoError(t, err)
	require.Equal(t, invite, pending)
	_, err = second.RoomInvitations().Respond(ctx, recipient.Id, invite.ID, true)
	require.NoError(t, err)
	accepted, err := recovered.RoomInvitations().Get(ctx, recipient.Id, invite.ID)
	require.NoError(t, err)
	require.Equal(t, "accepted", accepted.Status)
	// Get waited only for the invitation projection. The recovered replica
	// applies the membership from EVT on its own schedule.
	require.Eventually(t, func() bool {
		member, err := recovered.RoomMembershipExists(ctx, KindChannel, recipient.Id, room.Id)
		return err == nil && member
	}, 5*time.Second, 10*time.Millisecond)
}

func TestRoomInvitationRequiresPersistentPermission(t *testing.T) {
	c, _ := setupTestCore(t)
	ctx := testContext(t)
	sender, err := c.CreateUser(ctx, SystemActorID, "owner-inviter", "Sender", "password123")
	require.NoError(t, err)
	require.NoError(t, c.AssignOwnerRole(ctx, sender.Id))
	recipient, err := c.CreateUser(ctx, SystemActorID, "owner-invitee", "Recipient", "password123")
	require.NoError(t, err)
	room, err := c.CreateRoom(ctx, sender.Id, KindChannel, "", "owner-room", "")
	require.NoError(t, err)
	_, err = c.JoinRoom(ctx, sender.Id, KindChannel, sender.Id, room.Id)
	require.NoError(t, err)
	elevated := withPrivilegedModeEvaluation(ctx, sender.Id, true)
	_, err = c.RoomInvitations().Create(elevated, sender.Id, room.Id, recipient.Id, false)
	require.ErrorIs(t, err, ErrPermissionDenied)
	view, err := c.RoomDirectoryReads().GetRoom(elevated, sender.Id, room.Id)
	require.NoError(t, err)
	require.False(t, view.ViewerState.CanInvite)
	require.NoError(t, c.GrantUserRoomPermission(ctx, SystemActorID, room.Id, sender.Id, PermRoomInvite))
	invitation, err := c.RoomInvitations().Create(elevated, sender.Id, room.Id, recipient.Id, false)
	require.NoError(t, err)
	_, err = c.RoomInvitations().Respond(ctx, recipient.Id, invitation.ID, true)
	require.NoError(t, err)
}

func TestRoomInvitationTimelineReplayAndRestore(t *testing.T) {
	// An old creation whose invitation has expired still belongs in history.
	p := NewRoomTimelineProjection()
	created := newEvent("sender", &evtv1.Event{Event: &evtv1.Event_RoomInvitationCreated{RoomInvitationCreated: &evtv1.RoomInvitationCreatedEvent{RoomId: "room", RecipientId: "recipient", ExpiresAt: timestamppb.New(time.Unix(100, 0))}}})
	created.CreatedAt = timestamppb.New(time.Unix(10, 0))
	created.GetRoomInvitationCreated().InvitationId = created.Id
	require.NoError(t, p.Apply(created, 1))
	data, err := p.Snapshot()
	require.NoError(t, err)
	restored := NewRoomTimelineProjection()
	require.NoError(t, restored.Restore(data))
	for _, projection := range []*RoomTimelineProjection{p, restored} {
		entry, ok := projection.LastVisibleRoomEntry("room", 0, nil)
		require.True(t, ok)
		require.Equal(t, created.Id, entry.EventID)
		require.Equal(t, "sender", entry.ActorID)
		require.True(t, created.CreatedAt.AsTime().Equal(entry.CreatedAt))
		require.Equal(t, evtstream.EventRoomInvitationCreated, entry.EventType)
	}
}

func TestRoomInvitationTimelineActivity(t *testing.T) {
	c, _ := setupTestCore(t)
	ctx := testContext(t)
	sender, recipient, room := invitationNotificationFixture(t, c, ctx)
	reader, err := c.CreateUser(ctx, SystemActorID, "activity-reader", "Reader", "password123")
	require.NoError(t, err)
	_, err = c.JoinRoom(ctx, reader.Id, KindChannel, reader.Id, room)
	require.NoError(t, err)
	require.NoError(t, c.GrantUserRoomPermission(ctx, SystemActorID, room, reader.Id, PermMessageRead))
	require.NoError(t, c.GrantUserRoomPermission(ctx, SystemActorID, room, reader.Id, PermMessagePost))
	var ids []string
	for _, accept := range []bool{false, true} {
		v, err := c.RoomInvitations().Create(ctx, sender, room, recipient, false)
		require.NoError(t, err)
		ids = append(ids, v.ID)
		again, err := c.RoomInvitations().Create(ctx, sender, room, recipient, false)
		require.NoError(t, err)
		require.Equal(t, v.ID, again.ID)
		require.Len(t, testNotificationOccurrences(t, c, recipient), 1)
		added, err := c.ReactionModel().AddReaction(ctx, ReactionMutationInput{ActorID: reader.Id, RoomID: room, MessageEventID: v.ID, Emoji: "thumbsup"})
		require.ErrorIs(t, err, ErrNotFound)
		require.False(t, added)
		// Check both public preflight and the underlying write command.
		_, err = c.Messages().PostMessage(ctx, MessagePostInput{
			ActorID: reader.Id, RoomID: room, Body: "reply", InReplyTo: v.ID,
		})
		require.ErrorIs(t, err, ErrInvalidArgument)
		reply, err := c.PostMessage(ctx, KindChannel, room, reader.Id, "reply", nil, "", v.ID, nil, false)
		require.ErrorIs(t, err, ErrNotFound)
		require.Nil(t, reply)
		_, err = c.RoomInvitations().Respond(ctx, recipient, v.ID, accept)
		require.NoError(t, err)
		page, err := c.RoomTimelineReads().GetRoomEvents(ctx, RoomTimelineEventsInput{ActorID: reader.Id, RoomID: room, Limit: 20})
		require.NoError(t, err)
		var got []string
		for _, row := range page.Page.Events {
			require.Nil(t, row.GetRoomInvitationAccepted())
			require.Nil(t, row.GetRoomInvitationDeclined())
			if row.GetRoomInvitationCreated() != nil {
				got = append(got, row.Id)
			}
		}
		require.Equal(t, ids, got)
		unread, err := c.HasUnread(ctx, KindChannel, reader.Id, room)
		require.NoError(t, err)
		require.False(t, unread)
		require.Empty(t, testNotificationOccurrences(t, c, reader.Id))
		require.Empty(t, testNotificationOccurrences(t, c, sender))
	}
}
