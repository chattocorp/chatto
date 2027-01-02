package core

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/chattocorp/chatto/cli/internal/evtstream"
	evtv1 "github.com/chattocorp/chatto/cli/internal/pb/chatto/core/evt/v1"
	"github.com/chattocorp/chatto/pkg/events"
	"github.com/chattocorp/chatto/pkg/jetstreamutil"
	"google.golang.org/protobuf/types/known/timestamppb"
)

// RoomInvitationModel owns invitation commands and reads.
// All invitation transitions share the room aggregate guard with membership and lifecycle.
type RoomInvitationModel struct {
	core       *ChattoCore
	projection events.ProjectionHandle[*RoomInvitationProjection]
}

// RoomInvitations returns the room invitation command and query model.
func (c *ChattoCore) RoomInvitations() *RoomInvitationModel { return c.roomInvitations }

// invitationsEnabled uses the current layout. A move into a group can make
// an unexpired invitation from an earlier development build usable again.
func (m *RoomInvitationModel) invitationsEnabled(ctx context.Context, roomID string) bool {
	room, err := m.core.roomModel.GetRoom(ctx, KindChannel, roomID)
	return err == nil && !isConversation(room)
}

// Get returns an invitation only to its sender or recipient.
func (m *RoomInvitationModel) Get(ctx context.Context, actorID, id string) (RoomInvitationState, error) {
	if err := requireAuthenticatedActor(actorID); err != nil {
		return RoomInvitationState{}, err
	}
	if err := m.projection.Projector().WaitForCurrent(ctx); err != nil {
		return RoomInvitationState{}, err
	}
	v, ok := m.projection.Projection().get(id)
	if !ok || (v.SenderID != actorID && v.RecipientID != actorID) || (v.Status == "pending" && !m.invitationsEnabled(ctx, v.RoomID)) {
		return RoomInvitationState{}, ErrNotFound
	}
	if _, err := m.core.userModel.GetUser(ctx, v.RecipientID); err != nil {
		return RoomInvitationState{}, err
	}
	return v, nil
}

// RoomInvitationView pairs an invitation with the recipient's ability to
// accept it at the same applied event position.
type RoomInvitationView struct {
	RoomInvitationState
	CanAccept bool
}

// BatchGet preserves request order and skips missing or inaccessible IDs.
func (m *RoomInvitationModel) BatchGet(ctx context.Context, actorID string, ids []string) ([]RoomInvitationView, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	return m.readViews(ctx, actorID, func(readCtx context.Context) []RoomInvitationState {
		rows := make([]RoomInvitationState, 0, len(ids))
		for _, id := range ids {
			v, ok := m.projection.Projection().get(id)
			if ok && (v.SenderID == actorID || v.RecipientID == actorID) && m.visible(readCtx, v) {
				rows = append(rows, v)
			}
		}
		return rows
	})
}

// ListPage returns one page of sent or received invitations and the total
// after filtering. Only the requested page needs eligibility checks.
func (m *RoomInvitationModel) ListPage(ctx context.Context, actorID string, sent, pendingOnly bool, limit, offset int) ([]RoomInvitationView, int, error) {
	total := 0
	views, err := m.readViews(ctx, actorID, func(readCtx context.Context) []RoomInvitationState {
		now := time.Now()
		rows := m.projection.Projection().matching(func(v RoomInvitationState) bool {
			matches := (sent && v.SenderID == actorID) || (!sent && v.RecipientID == actorID)
			return matches && (!pendingOnly || v.pending(now))
		})
		rows = slices.DeleteFunc(rows, func(v RoomInvitationState) bool { return !m.visible(readCtx, v) })
		total = len(rows)
		start := min(max(offset, 0), total)
		return rows[start : start+min(max(limit, 0), total-start)]
	})
	return views, total, err
}

// Use account flags only. Loading a profile can require a key provider
// while the content view is locked. Deactivation prevents acceptance but
// does not remove the invitation.
func (m *RoomInvitationModel) visible(ctx context.Context, v RoomInvitationState) bool {
	_, _, exists := m.core.userModel.isBotAndOwner(v.RecipientID)
	return exists && (v.Status != "pending" || m.invitationsEnabled(ctx, v.RoomID))
}

func (m *RoomInvitationModel) readViews(ctx context.Context, actorID string, selectRows func(context.Context) []RoomInvitationState) ([]RoomInvitationView, error) {
	if err := requireAuthenticatedActor(actorID); err != nil {
		return nil, err
	}
	// Wait before taking the barrier. Invitation, room, account and
	// permission reads then share the same content view.
	if err := m.core.roomModel.waitForContentCurrent(ctx); err != nil {
		return nil, err
	}
	var views []RoomInvitationView
	err := m.core.ReadServerContentView(ctx, func(readCtx context.Context, _ uint64) error {
		rows := selectRows(readCtx)
		views = make([]RoomInvitationView, 0, len(rows))
		for _, row := range rows {
			can, err := m.CanAccept(readCtx, actorID, row)
			if err != nil {
				return err
			}
			views = append(views, RoomInvitationView{RoomInvitationState: row, CanAccept: can})
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return views, nil
}

// PendingInvitee is the complete member-visible part of a pending invitation.
type PendingInvitee struct {
	RecipientID string
	ExpiresAt   time.Time
}

func (m *RoomInvitationModel) requireInviteeListAccess(ctx context.Context, actorID, roomID string) error {
	room, kind, err := m.core.authorization.requireRoomMember(ctx, actorID, roomID)
	if err != nil {
		return err
	}
	if kind != KindChannel || isConversation(room) || room.GetArchived() || room.GetUniversal() {
		return ErrNotFound
	}
	return nil
}

// ListPendingInvitees returns current non-member recipients in ID order.
// Acceptance eligibility is private and can depend on the sender's history choice.
func (m *RoomInvitationModel) ListPendingInvitees(ctx context.Context, actorID, roomID string) ([]PendingInvitee, error) {
	// Catch up the shared content view before combining invitations and membership.
	if _, err := m.catchUp(ctx, roomID); err != nil {
		return nil, err
	}
	if err := m.requireInviteeListAccess(ctx, actorID, roomID); err != nil {
		return nil, err
	}
	deadlines := m.projection.Projection().pendingInRoom(roomID, time.Now())
	ids := make([]string, 0, len(deadlines))
	for id := range deadlines {
		// A direct join can leave an invitation pending. This room is non-universal.
		if !m.core.roomModel.hasExplicitRoomMembership(roomID, id) {
			ids = append(ids, id)
		}
	}
	ids = m.core.userModel.activeIDs(ids)
	slices.Sort(ids)
	rows := make([]PendingInvitee, 0, len(ids))
	for _, id := range ids {
		rows = append(rows, PendingInvitee{RecipientID: id, ExpiresAt: deadlines[id]})
	}
	return rows, nil
}

// eligible checks present authority without granting message access or overriding suspensions.
func (m *RoomInvitationModel) eligible(ctx context.Context, sender, recipient, roomID string, includeHistory bool) error {
	c := m.core
	room, err := c.roomModel.GetRoom(ctx, KindChannel, roomID)
	if err != nil {
		return err
	}
	if room.GetArchived() {
		return ErrRoomArchived
	}
	if room.GetUniversal() {
		return invalidArgument("universal rooms cannot receive invitations")
	}
	if sender == recipient {
		return invalidArgument("cannot invite yourself")
	}
	// Eligibility needs only projected account flags. Hydrating a profile
	// here could wait for a key provider under the content-view barrier.
	for _, id := range []string{sender, recipient} {
		bot, _, exists := c.userModel.isBotAndOwner(id)
		if !exists {
			return ErrNotFound
		}
		if bot {
			return invalidArgument("room invitations require human accounts")
		}
		if c.userModel.deactivated(id) {
			return invalidArgument("deactivated accounts cannot receive invitations")
		}
	}
	member, err := c.RoomMembershipExists(ctx, KindChannel, sender, roomID)
	if err != nil {
		return err
	}
	if !member {
		return ErrPermissionDenied
	}
	// An invitation outlives the sending session. Temporary owner elevation
	// must not create an invitation that its recipient cannot accept.
	permissionContext := withPrivilegedModeEvaluation(ctx, sender, false)
	allowed, err := c.permissionResolver.CanInviteToRoom(permissionContext, sender, roomID, member)
	if err != nil {
		return err
	}
	if !allowed {
		return ErrPermissionDenied
	}
	if isConversation(room) {
		return invalidArgument("use RoomService.AddMember to add people to a conversation")
	}
	if room.Private && includeHistory {
		if err := c.authorization.requireRoomHistorySharing(permissionContext, sender, roomID); err != nil {
			return err
		}
	}
	if c.roomModel.isRoomBanActive(roomID, recipient, time.Now()) {
		return ErrPermissionDenied
	}
	return nil
}

// CanAccept reports whether the recipient can accept with present authority.
func (m *RoomInvitationModel) CanAccept(ctx context.Context, actorID string, v RoomInvitationState) (bool, error) {
	if actorID != v.RecipientID || !v.pending(time.Now()) {
		return false, nil
	}
	check := func() error { return m.eligible(ctx, v.SenderID, v.RecipientID, v.RoomID, v.IncludeHistory) }
	var err error
	if active, ok := ctx.Value(serverContentViewReadContextKey{}).(serverContentViewReadContext); ok && active.view == m.core.contentView {
		// Directory snapshots already hold all authorization inputs stable.
		// Waiting for a newer position would block its application.
		err = check()
	} else {
		err = m.core.authorization.authorizeAtStableInputs(ctx, check)
	}
	if errors.Is(err, ErrPermissionDenied) || errors.Is(err, ErrNotFound) || errors.Is(err, ErrRoomArchived) || errors.Is(err, ErrInvalidArgument) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return true, nil
}
func (m *RoomInvitationModel) catchUp(ctx context.Context, roomID string) (uint64, error) {
	filter := evtstream.RoomAggregate(roomID).AllEventsFilter()
	seq, err := m.core.EventPublisher.LastSubjectSeq(ctx, filter)
	if err != nil {
		return 0, err
	}
	pos := events.SubjectPosition(filter, seq)
	if err = m.projection.Projector().WaitFor(ctx, pos); err != nil {
		return 0, err
	}
	return seq, nil
}

// Create keeps duplicate sends idempotent without extending the existing deadline.
func (m *RoomInvitationModel) Create(ctx context.Context, actorID, roomID, recipientID string, includeHistory bool) (RoomInvitationState, error) {
	if err := requireAuthenticatedActor(actorID); err != nil {
		return RoomInvitationState{}, err
	}
	for range maxJoinRoomRetries {
		seq, err := m.catchUp(ctx, roomID)
		if err != nil {
			return RoomInvitationState{}, err
		}
		err = m.core.authorization.authorizeAtStableInputs(ctx, func() error { return m.eligible(ctx, actorID, recipientID, roomID, includeHistory) })
		if err != nil {
			return RoomInvitationState{}, err
		}
		if m.core.roomModel.hasExplicitRoomMembership(roomID, recipientID) {
			return RoomInvitationState{}, invalidArgument("account is already a room member")
		}
		room, err := m.core.roomModel.GetRoom(ctx, KindChannel, roomID)
		if err != nil {
			return RoomInvitationState{}, err
		}
		shareHistory := room.Private && includeHistory
		if v, ok := m.projection.Projection().pending(roomID, recipientID, time.Now()); ok {
			if v.SenderID != actorID {
				return RoomInvitationState{}, invalidArgument("account already has a pending invitation")
			}
			if v.IncludeHistory != shareHistory {
				return RoomInvitationState{}, invalidArgument("pending invitation already has a different history setting")
			}
			return v, nil
		}
		event := newEvent(actorID, &evtv1.Event{Event: &evtv1.Event_RoomInvitationCreated{RoomInvitationCreated: &evtv1.RoomInvitationCreatedEvent{RoomId: roomID, RecipientId: recipientID, IncludeHistory: shareHistory, ExpiresAt: timestamppb.New(time.Now().Add(7 * 24 * time.Hour))}}})
		event.GetRoomInvitationCreated().InvitationId = event.Id
		if err = m.append(ctx, roomID, seq, event); err != nil {
			if jetstreamutil.IsSequenceConflict(err) {
				continue
			}
			return RoomInvitationState{}, err
		}
		return m.Get(ctx, actorID, event.Id)
	}
	return RoomInvitationState{}, fmt.Errorf("room invitation retry exhausted: %w", events.ErrConflict)
}

// Respond commits the terminal fact and any membership change in a single atomic batch.
// Retrying an accepted invitation never recreates membership after a later leave.
func (m *RoomInvitationModel) Respond(ctx context.Context, actorID, id string, accept bool) (RoomInvitationState, error) {
	initial, err := m.Get(ctx, actorID, id)
	if err != nil {
		return RoomInvitationState{}, err
	}
	if initial.RecipientID != actorID {
		return RoomInvitationState{}, ErrPermissionDenied
	}
	for range maxJoinRoomRetries {
		seq, err := m.catchUp(ctx, initial.RoomID)
		if err != nil {
			return RoomInvitationState{}, err
		}
		v, ok := m.projection.Projection().get(id)
		if !ok || (v.Status == "pending" && !m.invitationsEnabled(ctx, v.RoomID)) {
			return RoomInvitationState{}, ErrNotFound
		}
		desired := "declined"
		if accept {
			desired = "accepted"
		}
		if v.Status == desired {
			return v, nil
		}
		if !v.pending(time.Now()) {
			return RoomInvitationState{}, invalidArgument("invitation is no longer pending")
		}
		var event *evtv1.Event
		if accept {
			err = m.core.authorization.authorizeAtStableInputs(ctx, func() error { return m.eligible(ctx, v.SenderID, v.RecipientID, v.RoomID, v.IncludeHistory) })
			if err != nil {
				return RoomInvitationState{}, err
			}
			event = newEvent(actorID, &evtv1.Event{Event: &evtv1.Event_RoomInvitationAccepted{RoomInvitationAccepted: &evtv1.RoomInvitationAcceptedEvent{RoomId: v.RoomID, InvitationId: id, RecipientId: actorID, SenderId: v.SenderID}}})
		} else {
			event = newEvent(actorID, &evtv1.Event{Event: &evtv1.Event_RoomInvitationDeclined{RoomInvitationDeclined: &evtv1.RoomInvitationDeclinedEvent{RoomId: v.RoomID, InvitationId: id, RecipientId: actorID, SenderId: v.SenderID}}})
		}
		facts := []*evtv1.Event{event}
		joining := accept && !m.core.roomModel.hasExplicitRoomMembership(v.RoomID, actorID)
		if joining {
			room, err := m.core.roomModel.GetRoom(ctx, KindChannel, v.RoomID)
			if err != nil {
				return RoomInvitationState{}, err
			}
			join := &evtv1.UserJoinedRoomEvent{RoomId: v.RoomID}
			if room.Private && !v.IncludeHistory {
				join.HistoryCutoffSeq = v.historyCutoff
			}
			facts = append(facts, newEvent(actorID, &evtv1.Event{Event: &evtv1.Event_UserJoinedRoom{UserJoinedRoom: join}}))
		}
		if err = m.append(ctx, v.RoomID, seq, facts...); err != nil {
			if jetstreamutil.IsSequenceConflict(err) {
				continue
			}
			return RoomInvitationState{}, err
		}
		if joining {
			m.core.roomMemberships.initializeRoomReadMarker(ctx, KindChannel, actorID, v.RoomID)
		}
		return m.Get(ctx, actorID, id)
	}
	return RoomInvitationState{}, fmt.Errorf("room invitation response retry exhausted: %w", events.ErrConflict)
}
func (m *RoomInvitationModel) append(ctx context.Context, roomID string, seq uint64, facts ...*evtv1.Event) error {
	agg := evtstream.RoomAggregate(roomID)
	entries := make([]evtstream.BatchEntry, len(facts))
	for i, fact := range facts {
		entries[i] = evtstream.BatchEntry{Subject: agg.SubjectFor(fact), Event: fact}
	}
	entries[0].Expect = events.ExpectFilterSeq(agg.AllEventsFilter(), seq)
	seqs, err := m.core.EventPublisher.AppendBatch(ctx, entries)
	if err != nil {
		return err
	}
	pos := events.SubjectPosition(entries[len(entries)-1].Subject, seqs[len(seqs)-1])
	return m.projection.Projector().WaitFor(ctx, pos)
}
