package core

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/chattocorp/chatto/cli/internal/config"
	"github.com/chattocorp/chatto/cli/internal/evtstream"
	evtv1 "github.com/chattocorp/chatto/cli/internal/pb/chatto/core/evt/v1"
	projectionv1 "github.com/chattocorp/chatto/cli/internal/pb/chatto/core/projection/v1"
	"github.com/chattocorp/chatto/cli/internal/testutil"
	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/proto"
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

func TestRoomInvitationViewsUseOneContentPosition(t *testing.T) {
	ns, nc := testutil.StartNATS(t)
	writer := startReplica(t, ns, testCoreConfig())
	ctx := testContext(t)
	sender := mustCreateUser(t, ctx, writer, SystemActorID, "sender", "Sender", "").Id
	recipient := mustCreateUser(t, ctx, writer, SystemActorID, "viewer", "Viewer", "").Id
	other := mustCreateUser(t, ctx, writer, SystemActorID, "other", "Other", "").Id
	invite := func(name, target string) RoomInvitationState {
		t.Helper()
		room := mustCreateRoom(t, ctx, writer, sender, KindChannel, "", name, "")
		_, err := writer.JoinRoom(ctx, sender, KindChannel, sender, room.Id)
		require.NoError(t, err)
		require.NoError(t, writer.GrantUserRoomPermission(ctx, SystemActorID, room.Id, sender, PermRoomInvite))
		v, err := writer.RoomInvitations().Create(ctx, sender, room.Id, target, false)
		require.NoError(t, err)
		return v
	}
	first, second := invite("first", recipient), invite("second", recipient)
	hidden := invite("third", other)
	reader, err := NewChattoCore(ctx, nc, testCoreConfig())
	require.NoError(t, err)
	projector := reader.contentView.projector
	testutil.StartService(t, "content view", projector.Run, projector.WaitForStartup)
	model := reader.RoomInvitations()
	before := nc.Stats().OutMsgs
	rows, err := model.BatchGet(ctx, recipient, []string{second.ID, hidden.ID, "missing", first.ID, second.ID})
	require.NoError(t, err)
	require.Equal(t, uint64(1), nc.Stats().OutMsgs-before)
	require.Len(t, rows, 3)
	require.Equal(t, []string{second.ID, first.ID, second.ID}, []string{rows[0].ID, rows[1].ID, rows[2].ID})
	require.True(t, rows[0].CanAccept && rows[1].CanAccept)
	before = nc.Stats().OutMsgs
	page, total, err := model.ListPage(ctx, recipient, false, true, 1, 1)
	require.NoError(t, err)
	require.Equal(t, uint64(1), nc.Stats().OutMsgs-before)
	require.Equal(t, 2, total)
	require.Len(t, page, 1)
	require.Equal(t, first.ID, page[0].ID)
	require.True(t, page[0].CanAccept)

	require.NoError(t, reader.ReadServerContentView(ctx, func(readCtx context.Context, _ uint64) error {
		require.NoError(t, writer.DenyUserRoomPermission(ctx, SystemActorID, first.RoomID, sender, PermRoomInvite))
		bounded, cancel := context.WithTimeout(readCtx, time.Second)
		defer cancel()
		batch, err := model.BatchGet(bounded, recipient, []string{first.ID})
		require.NoError(t, err)
		require.Len(t, batch, 1)
		require.True(t, batch[0].CanAccept)
		return nil
	}))
	rows, err = model.BatchGet(ctx, recipient, []string{first.ID})
	require.NoError(t, err)
	require.Len(t, rows, 1)
	require.False(t, rows[0].CanAccept)

	require.NoError(t, writer.GrantUserPermission(ctx, SystemActorID, sender, PermUserManageAccounts))
	require.NoError(t, writer.SetUserDeactivated(ctx, sender, recipient, true))
	rows, err = model.BatchGet(ctx, recipient, []string{second.ID})
	require.NoError(t, err)
	require.Len(t, rows, 1)
	require.False(t, rows[0].CanAccept)
	require.NoError(t, writer.DeleteUser(ctx, SystemActorID, recipient))
	rows, err = model.BatchGet(ctx, sender, []string{second.ID})
	require.NoError(t, err)
	require.Empty(t, rows)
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
	require.NoError(t, p.Apply(event, 42))
	require.Len(t, p.pendingInRoom("room", now), 1)
	require.Empty(t, p.pendingInRoom("room", now.Add(time.Hour)))
	v, ok := p.pending("room", "recipient", now)
	require.True(t, ok)
	require.Equal(t, "sender", v.SenderID)
	require.Equal(t, uint64(41), v.historyCutoff)
	_, ok = p.pending("room", "recipient", now.Add(time.Hour))
	require.False(t, ok)
	require.NoError(t, p.Apply(newEvent("recipient", &evtv1.Event{Event: &evtv1.Event_RoomInvitationDeclined{RoomInvitationDeclined: &evtv1.RoomInvitationDeclinedEvent{RoomId: "room", InvitationId: "invitation", RecipientId: "recipient", SenderId: "sender"}}}), 43))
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
	// Acceptance and membership are visible behind the same applied frontier.
	member, err := recovered.RoomMembershipExists(ctx, KindChannel, recipient.Id, room.Id)
	require.NoError(t, err)
	require.True(t, member)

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

func TestRoomInvitationHistoryFromCreation(t *testing.T) {
	c, _ := setupTestCore(t)
	ctx := testContext(t)
	sender := mustCreateUser(t, ctx, c, SystemActorID, "sender", "Sender", "password123")
	recipient := mustCreateUser(t, ctx, c, SystemActorID, "recipient", "Recipient", "password123")
	groupID := seedLobbyID(t, c)
	require.NoError(t, c.GrantGroupPermission(ctx, SystemActorID, groupID, RoleEveryone, PermRoomCreate))
	require.NoError(t, c.GrantGroupPermission(ctx, SystemActorID, groupID, RoleEveryone, PermRoomInvite))
	room, err := c.RoomCommands().CreateRoom(ctx, RoomCreateInput{ActorID: sender.Id, GroupID: groupID, Private: true})
	require.NoError(t, err)
	old, err := c.PostMessage(ctx, KindChannel, room.Id, sender.Id, "before", nil, "", "", nil, false)
	require.NoError(t, err)
	invitation, err := c.RoomInvitations().Create(ctx, sender.Id, room.Id, recipient.Id, false)
	require.NoError(t, err)
	pending, err := c.PostMessage(ctx, KindChannel, room.Id, sender.Id, "while pending", nil, "", "", nil, false)
	require.NoError(t, err)
	require.NoError(t, c.EditMessage(ctx, sender.Id, KindChannel, room.Id, old.Id, "edited while pending"))
	reply, err := c.PostMessage(ctx, KindChannel, room.Id, sender.Id, "older thread", nil, old.Id, "", nil, false)
	require.NoError(t, err)
	_, err = c.RoomInvitations().Respond(ctx, recipient.Id, invitation.ID, true)
	require.NoError(t, err)

	reads := c.RoomTimelineReads()
	batch, err := reads.BatchGetMessages(ctx, recipient.Id, room.Id, []string{old.Id, pending.Id, reply.Id})
	require.NoError(t, err)
	require.Len(t, batch.Events, 1)
	require.Equal(t, pending.Id, batch.Events[0].Id)
	agg := evtstream.RoomAggregate(room.Id)
	inviteSeq, err := c.EventPublisher.LastSubjectSeq(ctx, agg.Subject(evtstream.EventRoomInvitationCreated))
	require.NoError(t, err)
	joins, joinSeq, err := c.EventPublisher.SubjectEvents(ctx, agg.Subject(evtstream.EventUserJoinedRoom))
	require.NoError(t, err)
	require.NotEmpty(t, joins)
	join := joins[len(joins)-1].GetUserJoinedRoom()
	require.Equal(t, inviteSeq-1, join.GetHistoryCutoffSeq())
	for _, input := range []RoomTimelineEventsInput{
		{ActorID: recipient.Id, RoomID: room.Id, BeforeSeq: &joinSeq, Limit: 10},
		{ActorID: recipient.Id, RoomID: room.Id, AfterSeq: new(uint64(0)), Limit: 10},
	} {
		result, err := reads.GetRoomEvents(ctx, input)
		require.NoError(t, err)
		require.False(t, result.Page.HasOlder)
		require.GreaterOrEqual(t, len(result.Page.Events), 2)
		require.Equal(t, invitation.ID, result.Page.Events[0].Id)
		require.Equal(t, pending.Id, result.Page.Events[1].Id)
	}

	// The message is new to the reader. It has no retroactive notification.
	marker, exists, err := c.ReadState().PeekLastReadEventID(ctx, recipient.Id, room.Id)
	require.NoError(t, err)
	require.True(t, exists)
	require.Empty(t, marker)
	last, _, exists, err := c.ReadState().GetRoomLastReadableEvent(ctx, KindChannel, recipient.Id, room.Id)
	require.NoError(t, err)
	require.True(t, exists)
	require.Equal(t, pending.Id, last)
	require.Empty(t, testNotificationOccurrences(t, c, recipient.Id))
	_, err = c.ReadState().MarkRoomAsRead(ctx, recipient.Id, room.Id, pending.Id, false)
	require.NoError(t, err)
	read, err := c.ReadState().GetRoomReadMarker(ctx, recipient.Id, room.Id)
	require.NoError(t, err)
	require.NotNil(t, read)
	require.Equal(t, pending.Id, read.EventID)
	_, err = c.NotificationPolicy().SetServerNotificationMode(ctx, recipient.Id, notificationTestSignalRoomMessage, evtv1.NotificationDeliveryMode_NOTIFICATION_DELIVERY_MODE_PUSH_NOTIFICATION)
	require.NoError(t, err)
	after, err := c.PostMessage(ctx, KindChannel, room.Id, sender.Id, "after", nil, "", "", nil, false)
	require.NoError(t, err)
	occurrences := testNotificationOccurrences(t, c, recipient.Id)
	require.Len(t, occurrences, 1)
	require.Equal(t, after.Id, occurrences[0].GetSourceEventId())
}

func TestRoomInvitationHistoryAfterDecline(t *testing.T) {
	c, _ := setupTestCore(t)
	ctx := testContext(t)
	sender := mustCreateUser(t, ctx, c, SystemActorID, "sender", "Sender", "password123")
	recipient := mustCreateUser(t, ctx, c, SystemActorID, "recipient", "Recipient", "password123")
	groupID := seedLobbyID(t, c)
	require.NoError(t, c.GrantGroupPermission(ctx, SystemActorID, groupID, RoleEveryone, PermRoomCreate))
	require.NoError(t, c.GrantGroupPermission(ctx, SystemActorID, groupID, RoleEveryone, PermRoomInvite))
	room, err := c.RoomCommands().CreateRoom(ctx, RoomCreateInput{ActorID: sender.Id, GroupID: groupID, Private: true})
	require.NoError(t, err)
	first, err := c.RoomInvitations().Create(ctx, sender.Id, room.Id, recipient.Id, false)
	require.NoError(t, err)
	_, err = c.RoomInvitations().Respond(ctx, recipient.Id, first.ID, false)
	require.NoError(t, err)
	between, err := c.PostMessage(ctx, KindChannel, room.Id, sender.Id, "between invitations", nil, "", "", nil, false)
	require.NoError(t, err)
	second, err := c.RoomInvitations().Create(ctx, sender.Id, room.Id, recipient.Id, false)
	require.NoError(t, err)
	pending, err := c.PostMessage(ctx, KindChannel, room.Id, sender.Id, "after second invitation", nil, "", "", nil, false)
	require.NoError(t, err)
	_, err = c.RoomInvitations().Respond(ctx, recipient.Id, second.ID, true)
	require.NoError(t, err)

	page, err := c.RoomTimelineReads().GetRoomEvents(ctx, RoomTimelineEventsInput{ActorID: recipient.Id, RoomID: room.Id, Limit: 10})
	require.NoError(t, err)
	require.False(t, page.Page.HasOlder)
	require.GreaterOrEqual(t, len(page.Page.Events), 2)
	require.Equal(t, second.ID, page.Page.Events[0].Id)
	require.Equal(t, pending.Id, page.Page.Events[1].Id)
	allowed, err := c.CanReadMessage(ctx, recipient.Id, KindChannel, room.Id, between.Id)
	require.NoError(t, err)
	require.False(t, allowed)
}

func TestRoomInvitationHistoryAfterDeparture(t *testing.T) {
	c, _ := setupTestCore(t)
	ctx := testContext(t)
	sender := mustCreateUser(t, ctx, c, SystemActorID, "sender", "Sender", "password123")
	recipient := mustCreateUser(t, ctx, c, SystemActorID, "recipient", "Recipient", "password123")
	for _, departure := range []string{"leave", "remove", "suspend"} {
		t.Run(departure, func(t *testing.T) {
			groupID := seedLobbyID(t, c)
			require.NoError(t, c.GrantGroupPermission(ctx, SystemActorID, groupID, RoleEveryone, PermRoomCreate))
			require.NoError(t, c.GrantGroupPermission(ctx, SystemActorID, groupID, RoleEveryone, PermRoomInvite))
			room, err := c.RoomCommands().CreateRoom(ctx, RoomCreateInput{ActorID: sender.Id, GroupID: groupID, Private: true})
			require.NoError(t, err)
			invite, err := c.RoomInvitations().Create(ctx, sender.Id, room.Id, recipient.Id, false)
			require.NoError(t, err)
			roundTripRoomInvitationComponent(t, c)
			before, err := c.PostMessage(ctx, KindChannel, room.Id, sender.Id, "before add", nil, "", "", nil, false)
			require.NoError(t, err)
			_, err = c.AddMember(ctx, SystemActorID, KindChannel, room.Id, recipient.Id)
			require.NoError(t, err)
			allowed, err := c.CanReadMessage(ctx, recipient.Id, KindChannel, room.Id, before.Id)
			require.NoError(t, err)
			require.False(t, allowed, "manager add uses the join even with an invitation")
			during, err := c.PostMessage(ctx, KindChannel, room.Id, sender.Id, "previous membership", nil, "", "", nil, false)
			require.NoError(t, err)
			switch departure {
			case "leave":
				require.NoError(t, c.LeaveRoom(ctx, recipient.Id, KindChannel, recipient.Id, room.Id))
			case "remove":
				removed, err := c.roomMemberships.RemoveMember(ctx, SystemActorID, KindChannel, room.Id, recipient.Id)
				require.NoError(t, err)
				require.True(t, removed)
			case "suspend":
				_, err = c.roomMemberships.BanMember(ctx, SystemActorID, KindChannel, room.Id, recipient.Id, "reason", nil)
				require.NoError(t, err)
				_, err = c.RoomInvitations().Respond(ctx, recipient.Id, invite.ID, true)
				require.ErrorIs(t, err, ErrPermissionDenied)
				require.NoError(t, c.roomMemberships.UnbanMember(ctx, SystemActorID, KindChannel, room.Id, recipient.Id, "lift"))
			}
			roundTripRoomInvitationComponent(t, c)
			after, err := c.PostMessage(ctx, KindChannel, room.Id, sender.Id, "after departure", nil, "", "", nil, false)
			require.NoError(t, err)
			_, err = c.RoomInvitations().Respond(ctx, recipient.Id, invite.ID, true)
			require.NoError(t, err)
			batch, err := c.RoomTimelineReads().BatchGetMessages(ctx, recipient.Id, room.Id, []string{before.Id, during.Id, after.Id})
			require.NoError(t, err)
			require.Len(t, batch.Events, 1)
			require.Equal(t, after.Id, batch.Events[0].Id)
		})
	}
}

func TestRoomInvitationHistorySnapshot(t *testing.T) {
	directory := NewRoomDirectoryProjection()
	legacy := joinEvent("room", "legacy")
	require.NoError(t, directory.Apply(legacy, 10))
	invited := joinEvent("room", "invited")
	invited.GetUserJoinedRoom().HistoryCutoffSeq = 14
	require.NoError(t, directory.Apply(invited, 20))
	added := joinEvent("room", "added")
	added.GetUserJoinedRoom().HistoryCutoffSeq = 23
	added.GetUserJoinedRoom().AddedByUserId = new("sender")
	require.NoError(t, directory.Apply(added, 25))
	data, err := directory.Snapshot()
	require.NoError(t, err)
	restored := NewRoomDirectoryProjection()
	require.NoError(t, restored.Restore(data))
	for _, p := range []*RoomDirectoryProjection{directory, restored} {
		require.Zero(t, p.Membership.historyCutoff("room", "legacy"))
		require.Equal(t, uint64(14), p.Membership.historyCutoff("room", "invited"))
		require.Equal(t, uint64(23), p.Membership.historyCutoff("room", "added"))
	}
}

func TestConversationPendingInvitationIsInert(t *testing.T) {
	ns, _ := testutil.StartNATS(t)
	first := startReplica(t, ns, testCoreConfig())
	ctx := testContext(t)
	actor := createGenerationZeroPasswordUser(t, first, "participant")
	target := createGenerationZeroPasswordUser(t, first, "candidate")
	room, err := first.RoomCommands().CreateRoom(ctx, RoomCreateInput{ActorID: actor, Private: true})
	require.NoError(t, err)
	_, err = first.RoomInvitations().Create(ctx, actor, room.Id, target, true)
	require.ErrorContains(t, err, "RoomService.AddMember")
	// Simulate a pending invitation written by a development build.
	seq, err := first.RoomInvitations().catchUp(ctx, room.Id)
	require.NoError(t, err)
	invitation := &evtv1.RoomInvitationCreatedEvent{RoomId: room.Id, RecipientId: target, IncludeHistory: true, ExpiresAt: timestamppb.New(time.Now().Add(time.Hour))}
	fact := newEvent(actor, &evtv1.Event{Event: &evtv1.Event_RoomInvitationCreated{RoomInvitationCreated: invitation}})
	invitation.InvitationId = fact.Id
	require.NoError(t, first.RoomInvitations().append(ctx, room.Id, seq, fact))
	message, err := first.PostMessage(ctx, KindChannel, room.Id, actor, "private", nil, "", "", nil, false)
	require.NoError(t, err)
	c := startReplica(t, ns, first.config)
	for _, accept := range []bool{false, true} {
		_, err := c.RoomInvitations().Respond(ctx, target, fact.Id, accept)
		require.ErrorIs(t, err, ErrNotFound)
	}
	for _, user := range []string{actor, target} {
		list, _, err := c.RoomInvitations().ListPage(ctx, user, user == actor, false, 50, 0)
		require.NoError(t, err)
		require.Empty(t, list)
	}
	_, err = c.RoomInvitations().ListPendingInvitees(ctx, actor, room.Id)
	require.ErrorIs(t, err, ErrNotFound)
	_, err = c.RoomDirectoryReads().GetRoom(ctx, target, room.Id)
	require.Error(t, err)
	require.NoError(t, c.notificationMaterializer.WaitCurrent(ctx))
	require.Empty(t, testNotificationOccurrences(t, c, target))
	page, err := c.RoomTimelineReads().GetRoomEvents(ctx, RoomTimelineEventsInput{ActorID: actor, RoomID: room.Id, Limit: 20})
	require.NoError(t, err)
	var rows int
	for _, row := range page.Page.Events {
		if row.Id == fact.Id {
			rows++
		}
	}
	require.Equal(t, 1, rows)
	_, err = c.RoomCommands().AddMember(ctx, RoomUserInput{ActorID: actor, RoomID: room.Id, UserID: target})
	require.NoError(t, err)
	allowed, err := c.CanReadMessage(ctx, target, KindChannel, room.Id, message.Id)
	require.NoError(t, err)
	require.False(t, allowed)
	require.NoError(t, c.RoomCommands().LeaveRoom(ctx, RoomIDInput{ActorID: target, RoomID: room.Id}))
	roundTripRoomInvitationComponent(t, c)
	require.NoError(t, c.RoomLayout().MoveRoomToGroup(ctx, SystemActorID, room.Id, seedLobbyID(t, c)))
	require.NoError(t, c.GrantUserRoomPermission(ctx, SystemActorID, room.Id, actor, PermRoomInvite))
	_, err = c.RoomInvitations().Respond(ctx, target, fact.Id, true)
	require.NoError(t, err, "current group assignment determines whether invitations are active")
}

func TestRoomInvitationSnapshotSelectionAndTail(t *testing.T) {
	now := time.Now().UTC()
	p := NewRoomInvitationProjection()
	for i, id := range []string{"z-first", "a-latest"} {
		e := newEvent("sender", &evtv1.Event{Event: &evtv1.Event_RoomInvitationCreated{RoomInvitationCreated: &evtv1.RoomInvitationCreatedEvent{RoomId: "room", InvitationId: id, RecipientId: "recipient", ExpiresAt: timestamppb.New(now.Add(time.Hour))}}})
		e.CreatedAt = timestamppb.New(now)
		require.NoError(t, p.Apply(e, uint64(i+10)))
	}
	data, err := p.Snapshot()
	require.NoError(t, err)
	restored := NewRoomInvitationProjection()
	require.NoError(t, restored.Restore(data))
	require.Equal(t, p.all(), restored.all())
	row, ok := restored.pending("room", "recipient", now)
	require.True(t, ok)
	require.Equal(t, "a-latest", row.ID)
	_, ok = restored.pending("room", "recipient", now.Add(time.Hour))
	require.False(t, ok)
	require.NoError(t, restored.Apply(newEvent("recipient", &evtv1.Event{Event: &evtv1.Event_UserLeftRoom{UserLeftRoom: &evtv1.UserLeftRoomEvent{RoomId: "room"}}}), 20))
	row, _ = restored.get("a-latest")
	require.Equal(t, uint64(20), row.historyCutoff)
	require.NoError(t, restored.Apply(newEvent("recipient", &evtv1.Event{Event: &evtv1.Event_RoomInvitationDeclined{RoomInvitationDeclined: &evtv1.RoomInvitationDeclinedEvent{InvitationId: "a-latest"}}}), 21))
	data, err = restored.Snapshot()
	require.NoError(t, err)
	require.NoError(t, p.Restore(data))
	_, ok = p.pending("room", "recipient", now)
	require.False(t, ok, "terminal latest selection must not resurrect older pending invitation")
	before, err := p.Snapshot()
	require.NoError(t, err)
	malformed := &projectionv1.RoomInvitationProjectionSnapshot{}
	require.NoError(t, proto.Unmarshal(data, malformed))
	for _, ids := range [][]string{{"missing"}, {"a-latest", "z-first"}, nil} {
		malformed.LatestInvitationIds = ids
		invalid, err := proto.Marshal(malformed)
		require.NoError(t, err)
		require.Error(t, p.Restore(invalid))
		after, err := p.Snapshot()
		require.NoError(t, err)
		require.Equal(t, before, after)
	}
	for _, mutate := range []func(*projectionv1.RoomInvitationSnapshot){
		func(row *projectionv1.RoomInvitationSnapshot) {
			row.Status = projectionv1.RoomInvitationSnapshotStatus_ROOM_INVITATION_SNAPSHOT_STATUS_UNSPECIFIED
		},
		func(row *projectionv1.RoomInvitationSnapshot) {
			row.Status = projectionv1.RoomInvitationSnapshotStatus(999)
		},
		func(row *projectionv1.RoomInvitationSnapshot) { row.CreatedAt = nil },
		func(row *projectionv1.RoomInvitationSnapshot) { row.ExpiresAt = &timestamppb.Timestamp{Nanos: -1} },
	} {
		invalidSnapshot := &projectionv1.RoomInvitationProjectionSnapshot{}
		require.NoError(t, proto.Unmarshal(data, invalidSnapshot))
		mutate(invalidSnapshot.Invitations[0])
		invalid, err := proto.Marshal(invalidSnapshot)
		require.NoError(t, err)
		require.Error(t, p.Restore(invalid))
		after, err := p.Snapshot()
		require.NoError(t, err)
		require.Equal(t, before, after)
	}
	require.NoError(t, p.Restore(nil))
	require.Empty(t, p.all())
}

func TestRoomDirectoryNestedContentReadDoesNotWaitForNewerFacts(t *testing.T) {
	c, _ := setupTestCore(t)
	ctx := testContext(t)
	require.Same(t, c.contentView.projector, c.roomInvitations.projection.Projector())
	require.NoError(t, c.ReadServerContentView(ctx, func(readCtx context.Context, cutoff uint64) error {
		fact := newEvent("sender", &evtv1.Event{Event: &evtv1.Event_RoomInvitationCreated{RoomInvitationCreated: &evtv1.RoomInvitationCreatedEvent{RoomId: "not-yet-visible", InvitationId: "pending-after-capture", RecipientId: "recipient", ExpiresAt: timestamppb.New(time.Now().Add(time.Hour))}}})
		// The publish represents a concurrent writer while this read holds the barrier.
		seq, err := c.EventPublisher.AppendEventually(ctx, evtstream.RoomAggregate("not-yet-visible").SubjectFor(fact), fact)
		require.NoError(t, err)
		require.Greater(t, seq, cutoff)
		bounded, cancel := context.WithTimeout(readCtx, time.Second)
		defer cancel()
		_, err = c.RoomDirectoryReads().ListRooms(bounded, SystemActorID, RoomDirectoryListOptions{})
		require.NoError(t, err)
		// A context from another view must not bypass this projector's readiness.
		foreign := context.WithValue(readCtx, serverContentViewReadContextKey{}, serverContentViewReadContext{view: &ServerContentView{}})
		foreign, cancelForeign := context.WithTimeout(foreign, 20*time.Millisecond)
		defer cancelForeign()
		require.Error(t, c.roomModel.waitForContentCurrent(foreign))
		_, ok := c.roomInvitations.projection.Projection().get("pending-after-capture")
		require.False(t, ok)
		return nil
	}))
	require.NoError(t, c.roomModel.waitForContentCurrent(ctx))
	_, ok := c.roomInvitations.projection.Projection().get("pending-after-capture")
	require.True(t, ok)
}

// Replace this component with its decoded state while application is excluded.
// This tests command behavior after restore without racing the live projector.
func roundTripRoomInvitationComponent(t *testing.T, c *ChattoCore) {
	t.Helper()
	require.NoError(t, c.roomInvitations.projection.Projector().WaitForCurrent(t.Context()))
	require.NoError(t, c.contentView.Read(func(uint64) error {
		p := c.roomInvitations.projection.Projection()
		payload, err := p.Snapshot()
		if err != nil {
			return err
		}
		return p.Restore(payload)
	}))
}
