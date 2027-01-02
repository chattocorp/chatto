package core

import (
	"sort"
	"time"

	"github.com/chattocorp/chatto/cli/internal/evtstream"
	evtv1 "github.com/chattocorp/chatto/cli/internal/pb/chatto/core/evt/v1"
	"github.com/chattocorp/chatto/pkg/events"
	"github.com/chattocorp/chatto/pkg/events/table"
)

// RoomInvitationState is derived only from EVT. Notification retention cannot change it.
type RoomInvitationState struct {
	ID, RoomID, SenderID, RecipientID string
	CreatedAt, ExpiresAt              time.Time
	// Status is pending, accepted, or declined; expiry is derived from ExpiresAt.
	Status string
	// IncludeHistory is the sender’s explicit choice to share prior private-room conversations.
	IncludeHistory bool
	// historyCutoff is the exclusive EVT lower bound for a restricted acceptance.
	// It advances if another admission ends while this invitation is pending.
	historyCutoff uint64
	// superseded reports that EVT has a later invitation for the same room and
	// recipient.
	superseded bool
}

func (s RoomInvitationState) pending(now time.Time) bool {
	return s.Status == "pending" && now.Before(s.ExpiresAt)
}

// RoomInvitationProjection applies room invitation facts within ServerContentView.
type RoomInvitationProjection struct {
	events.MemoryProjection
	invitations roomInvitations
}

type roomInvitations struct {
	*table.Table[string, RoomInvitationState]
	byRoom *table.Index[string, RoomInvitationState]
	// latest holds the invitation that EVT created last for a room and
	// recipient, whatever its status.
	latest *table.Index[roomUserKey, RoomInvitationState]
}

func newRoomInvitations() roomInvitations {
	t := table.New(func(v RoomInvitationState) string { return v.ID })
	return roomInvitations{
		Table:  t,
		byRoom: table.NewIndex(t, func(v RoomInvitationState) (string, bool) { return v.RoomID, true }),
		latest: table.NewIndex(t, func(v RoomInvitationState) (roomUserKey, bool) {
			return roomUserKey{v.RoomID, v.RecipientID}, !v.superseded
		}),
	}
}

// NewRoomInvitationProjection creates an empty projection for cold replay.
func NewRoomInvitationProjection() *RoomInvitationProjection {
	return &RoomInvitationProjection{invitations: newRoomInvitations()}
}
func (p *RoomInvitationProjection) Subjects() []string {
	return []string{evtstream.RoomSubjectFilter()}
}
func (p *RoomInvitationProjection) Apply(event *evtv1.Event, seq uint64) error {
	p.Lock()
	defer p.Unlock()
	switch e := event.GetEvent().(type) {
	case *evtv1.Event_RoomInvitationCreated:
		v := e.RoomInvitationCreated
		if previous, ok := p.invitations.latest.First(roomUserKey{v.RoomId, v.RecipientId}); ok {
			previous.superseded = true
			p.invitations.Put(previous)
		}
		// Include the invitation activity itself. The room always exists
		// before the invitation, so this cannot produce the full-history sentinel.
		p.invitations.Put(RoomInvitationState{
			ID: v.InvitationId, RoomID: v.RoomId, SenderID: event.ActorId, RecipientID: v.RecipientId,
			CreatedAt: event.CreatedAt.AsTime(), ExpiresAt: v.ExpiresAt.AsTime(), Status: "pending",
			IncludeHistory: v.GetIncludeHistory(), historyCutoff: seq - 1,
		})
	case *evtv1.Event_UserLeftRoom, *evtv1.Event_RoomMemberRemoved:
		if left, ok := RoomDepartureOf(event); ok {
			if v, ok := p.invitations.latest.First(roomUserKey{left.RoomID, left.UserID}); ok && v.Status == "pending" {
				v.historyCutoff = seq
				p.invitations.Put(v)
			}
		}
	case *evtv1.Event_RoomInvitationAccepted:
		if v, ok := p.invitations.Get(e.RoomInvitationAccepted.InvitationId); ok {
			v.Status = "accepted"
			p.invitations.Put(v)
		}
	case *evtv1.Event_RoomInvitationDeclined:
		if v, ok := p.invitations.Get(e.RoomInvitationDeclined.InvitationId); ok {
			v.Status = "declined"
			p.invitations.Put(v)
		}
	case *evtv1.Event_RoomDeleted:
		p.invitations.byRoom.DeleteAll(e.RoomDeleted.RoomId)
	}
	return nil
}
func (p *RoomInvitationProjection) get(id string) (RoomInvitationState, bool) {
	p.RLock()
	defer p.RUnlock()
	return p.invitations.Get(id)
}
func (p *RoomInvitationProjection) all() []RoomInvitationState {
	return p.matching(nil)
}

// Filter before copying and sorting to bound the work under the read barrier.
func (p *RoomInvitationProjection) matching(include func(RoomInvitationState) bool) []RoomInvitationState {
	p.RLock()
	defer p.RUnlock()
	var result []RoomInvitationState
	for v := range p.invitations.All() {
		if include == nil || include(v) {
			result = append(result, v)
		}
	}
	sort.Slice(result, func(i, j int) bool {
		if result[i].CreatedAt.Equal(result[j].CreatedAt) {
			return result[i].ID < result[j].ID
		}
		return result[i].CreatedAt.After(result[j].CreatedAt)
	})
	return result
}
func (p *RoomInvitationProjection) pending(roomID, userID string, now time.Time) (RoomInvitationState, bool) {
	p.RLock()
	defer p.RUnlock()
	v, ok := p.invitations.latest.First(roomUserKey{roomID, userID})
	return v, ok && v.pending(now)
}

// pendingInRoom takes one time sample for the entire result, including after cold replay.
func (p *RoomInvitationProjection) pendingInRoom(roomID string, now time.Time) map[string]time.Time {
	p.RLock()
	defer p.RUnlock()
	deadlines := make(map[string]time.Time)
	for v := range p.invitations.byRoom.Find(roomID) {
		if !v.superseded && v.pending(now) {
			deadlines[v.RecipientID] = v.ExpiresAt
		}
	}
	return deadlines
}

func (p *RoomInvitationProjection) adminProjectionEstimate() (int64, int64, []ProjectionAdminMetric) {
	p.RLock()
	defer p.RUnlock()
	bytes := p.invitations.EstimatedBytes()
	for v := range p.invitations.All() {
		bytes += int64(len(v.ID) + len(v.RoomID) + len(v.SenderID) + len(v.RecipientID))
	}
	return int64(p.invitations.Len()), bytes, nil
}

// roomInvitationParticipants identifies private invitation delivery without room membership.
func roomInvitationParticipants(event *evtv1.Event) (sender, recipient string, ok bool) {
	switch e := event.GetEvent().(type) {
	case *evtv1.Event_RoomInvitationCreated:
		return event.ActorId, e.RoomInvitationCreated.RecipientId, true
	case *evtv1.Event_RoomInvitationAccepted:
		return e.RoomInvitationAccepted.SenderId, e.RoomInvitationAccepted.RecipientId, true
	case *evtv1.Event_RoomInvitationDeclined:
		return e.RoomInvitationDeclined.SenderId, e.RoomInvitationDeclined.RecipientId, true
	}
	return "", "", false
}

// PendingInviteesChangedRoom identifies an authorized invitation delivery that
// must be reduced to a room-only hint before it reaches this viewer.
func PendingInviteesChangedRoom(event *evtv1.Event, viewerID string) (string, bool) {
	sender, recipient, ok := roomInvitationParticipants(event)
	if !ok || sender == viewerID || recipient == viewerID {
		return "", false
	}
	return roomIDOfEvent(event), true
}
