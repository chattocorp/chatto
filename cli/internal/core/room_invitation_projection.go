package core

import (
	"sort"
	"time"

	"github.com/chattocorp/chatto/cli/internal/evtstream"
	evtv1 "github.com/chattocorp/chatto/cli/internal/pb/chatto/core/evt/v1"
	"github.com/chattocorp/chatto/pkg/events"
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
}

func (s RoomInvitationState) pending(now time.Time) bool {
	return s.Status == "pending" && now.Before(s.ExpiresAt)
}

// RoomInvitationProjection cold-replays invitation facts independently of room snapshots.
type RoomInvitationProjection struct {
	events.MemoryProjection
	byID              map[string]RoomInvitationState
	pendingByRoomUser map[[2]string]string
}

// NewRoomInvitationProjection creates an empty projection for cold replay.
func NewRoomInvitationProjection() *RoomInvitationProjection {
	return &RoomInvitationProjection{byID: make(map[string]RoomInvitationState), pendingByRoomUser: make(map[[2]string]string)}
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
		p.pendingByRoomUser[[2]string{v.RoomId, v.RecipientId}] = v.InvitationId
		// Include the invitation activity itself. The room always exists
		// before the invitation, so this cannot produce the full-history sentinel.
		p.byID[v.InvitationId] = RoomInvitationState{
			ID: v.InvitationId, RoomID: v.RoomId, SenderID: event.ActorId, RecipientID: v.RecipientId,
			CreatedAt: event.CreatedAt.AsTime(), ExpiresAt: v.ExpiresAt.AsTime(), Status: "pending",
			IncludeHistory: v.GetIncludeHistory(), historyCutoff: seq - 1,
		}
	case *evtv1.Event_UserLeftRoom, *evtv1.Event_RoomMemberRemoved:
		if left, ok := RoomDepartureOf(event); ok {
			id := p.pendingByRoomUser[[2]string{left.RoomID, left.UserID}]
			if v, ok := p.byID[id]; ok && v.Status == "pending" {
				v.historyCutoff = seq
				p.byID[id] = v
			}
		}
	case *evtv1.Event_RoomInvitationAccepted:
		v, ok := p.byID[e.RoomInvitationAccepted.InvitationId]
		if ok {
			v.Status = "accepted"
			p.byID[v.ID] = v
		}
	case *evtv1.Event_RoomInvitationDeclined:
		v, ok := p.byID[e.RoomInvitationDeclined.InvitationId]
		if ok {
			v.Status = "declined"
			p.byID[v.ID] = v
		}
	case *evtv1.Event_RoomDeleted:
		for id, v := range p.byID {
			if v.RoomID == e.RoomDeleted.RoomId {
				delete(p.byID, id)
				delete(p.pendingByRoomUser, [2]string{v.RoomID, v.RecipientID})
			}
		}
	}
	return nil
}
func (p *RoomInvitationProjection) get(id string) (RoomInvitationState, bool) {
	p.RLock()
	defer p.RUnlock()
	v, ok := p.byID[id]
	return v, ok
}
func (p *RoomInvitationProjection) all() []RoomInvitationState {
	p.RLock()
	defer p.RUnlock()
	result := make([]RoomInvitationState, 0, len(p.byID))
	for _, v := range p.byID {
		result = append(result, v)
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
	id := p.pendingByRoomUser[[2]string{roomID, userID}]
	v, ok := p.byID[id]
	return v, ok && v.pending(now)
}

// pendingInRoom takes one time sample for the entire result, including after cold replay.
func (p *RoomInvitationProjection) pendingInRoom(roomID string, now time.Time) map[string]time.Time {
	p.RLock()
	defer p.RUnlock()
	deadlines := make(map[string]time.Time)
	for key, id := range p.pendingByRoomUser {
		if key[0] == roomID {
			if v := p.byID[id]; v.pending(now) {
				deadlines[v.RecipientID] = v.ExpiresAt
			}
		}
	}
	return deadlines
}

func (p *RoomInvitationProjection) adminProjectionEstimate() (int64, int64, []ProjectionAdminMetric) {
	p.RLock()
	defer p.RUnlock()
	return int64(len(p.byID)), int64(len(p.byID) * 160), nil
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
