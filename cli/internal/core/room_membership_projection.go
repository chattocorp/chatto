package core

import (
	"fmt"
	"iter"
	"maps"

	"github.com/chattocorp/chatto/cli/internal/evtstream"
	evtv1 "github.com/chattocorp/chatto/cli/internal/pb/chatto/core/evt/v1"
	"github.com/chattocorp/chatto/pkg/events"
)

// RoomMembershipProjection is the first event-sourced projection (ADR-033).
// It consumes joins, leaves, removals, suspensions, and room deletions
// from the EVT stream and maintains the current set of room
// memberships in memory.
//
// Two indices are kept so both "who's in this room?" and "what rooms is
// this user in?" are O(1) hash lookups. They stay in sync — neither
// drifts independently.
//
// Room kind ("channel" or "dm") is intentionally NOT tracked here. The
// subject scheme is `evt.room.{roomID}.{eventType}` — kind is a property
// of the room itself, not of any individual event. Kind-filtered membership
// queries compose this index with RoomModel's projected room catalog.
//
// DM membership is fixed at creation, so UserLeftRoom does not remove a DM
// member. LeaveRoom rejects DMs; account deletion still records DM leave facts
// to end the account's call participation, and ignoring them keeps deleted
// participants in their conversations. The DM check needs the room kind, which
// RoomDirectoryProjection supplies through roomKind.
type RoomMembershipProjection struct {
	events.MemoryProjection
	// byRoom maps each member to their exclusive history cutoff. Zero permits
	// earlier conversations.
	byRoom map[string]map[string]uint64
	// byUser: user ID → set of room IDs that user is in. Mirror of
	// byRoom, kept in sync.
	byUser map[string]map[string]struct{}
	// roomKind resolves a room's kind from the room catalog. When nil, every
	// UserLeftRoom removes the member.
	roomKind func(roomID string) (evtv1.RoomKind, bool)
}

// NewRoomMembershipProjection returns an empty projection. Call Run on a
// Projector wrapping it to populate from the stream.
func NewRoomMembershipProjection() *RoomMembershipProjection {
	return &RoomMembershipProjection{
		byRoom: make(map[string]map[string]uint64),
		byUser: make(map[string]map[string]struct{}),
	}
}

// Subjects implements evtstream.Projection. Room membership is a room-derived
// read model, so it follows the projection policy of subscribing to the
// owning aggregate namespace and ignoring room events it does not handle.
func (p *RoomMembershipProjection) Subjects() []string {
	return []string{evtstream.RoomSubjectFilter()}
}

// Apply implements evtstream.Projection. Apply runs from a single
// goroutine in stream order, so the write path locks only to publish
// state to concurrent readers.
func (p *RoomMembershipProjection) Apply(event *evtv1.Event, seq uint64) error {
	if event == nil {
		return nil
	}
	// Resolve the room kind before taking the membership lock, so this
	// projection never holds its own lock while it waits for the catalog's.
	leftDM := false
	if left := event.GetUserLeftRoom(); left != nil && p.roomKind != nil {
		kind, ok := p.roomKind(left.GetRoomId())
		leftDM = ok && kind == evtv1.RoomKind_ROOM_KIND_DM
	}
	p.Lock()
	defer p.Unlock()
	switch e := event.GetEvent().(type) {
	case *evtv1.Event_UserJoinedRoom:
		roomID := e.UserJoinedRoom.GetRoomId()
		userID := event.GetActorId()
		if roomID == "" || userID == "" {
			return fmt.Errorf("UserJoinedRoom missing roomID or userID")
		}
		var cutoff uint64
		if e.UserJoinedRoom.GetHistoryFromJoin() {
			cutoff = e.UserJoinedRoom.GetHistoryCutoffSeq()
			if cutoff == 0 {
				// Manager adds and older restricted joins use their own position.
				cutoff = seq
			}
		}
		p.addLocked(roomID, userID, cutoff)
	case *evtv1.Event_UserLeftRoom:
		roomID := e.UserLeftRoom.GetRoomId()
		userID := event.GetActorId()
		if roomID == "" || userID == "" {
			return fmt.Errorf("UserLeftRoom missing roomID or userID")
		}
		if !leftDM {
			p.removeLocked(roomID, userID)
		}
	case *evtv1.Event_RoomMemberRemoved:
		if left, ok := RoomDepartureOf(event); ok {
			if left.RoomID == "" || left.UserID == "" {
				return fmt.Errorf("RoomMemberRemoved missing roomID or userID")
			}
			p.removeLocked(left.RoomID, left.UserID)
		}
	case *evtv1.Event_RoomMemberBanned:
		roomID := e.RoomMemberBanned.GetRoomId()
		userID := e.RoomMemberBanned.GetUserId()
		if roomID == "" || userID == "" {
			return fmt.Errorf("RoomMemberBanned missing roomID or userID")
		}
		p.removeLocked(roomID, userID)
	case *evtv1.Event_RoomDeleted:
		roomID := e.RoomDeleted.GetRoomId()
		if roomID == "" {
			return fmt.Errorf("RoomDeleted missing roomID")
		}
		p.dropRoomLocked(roomID)
	default:
		// Other event types may share the room aggregate subject in the
		// future; skipping them silently is the correct projection
		// behavior (apply what you understand, ignore the rest).
	}
	return nil
}

// addLocked inserts a (room, user) membership. Caller holds p.Lock.
// Idempotent.
func (p *RoomMembershipProjection) addLocked(roomID, userID string, cutoff uint64) {
	users, ok := p.byRoom[roomID]
	if !ok {
		users = make(map[string]uint64)
		p.byRoom[roomID] = users
	}
	if _, exists := users[userID]; exists {
		return
	}
	users[userID] = cutoff

	rooms, ok := p.byUser[userID]
	if !ok {
		rooms = make(map[string]struct{})
		p.byUser[userID] = rooms
	}
	rooms[roomID] = struct{}{}
}

// dropRoomLocked removes a room entirely from the projection — used
// when a RoomDeleted event arrives. All members of the room have
// their entry for this room cleared from byUser. Caller holds
// p.Lock. Idempotent.
func (p *RoomMembershipProjection) dropRoomLocked(roomID string) {
	users := p.byRoom[roomID]
	if users == nil {
		return
	}
	for u := range users {
		if rooms, ok := p.byUser[u]; ok {
			delete(rooms, roomID)
			if len(rooms) == 0 {
				delete(p.byUser, u)
			}
		}
	}
	delete(p.byRoom, roomID)
}

// removeLocked deletes a (room, user) membership. Caller holds
// p.Lock. Idempotent.
func (p *RoomMembershipProjection) removeLocked(roomID, userID string) {
	if users, ok := p.byRoom[roomID]; ok {
		delete(users, userID)
		if len(users) == 0 {
			delete(p.byRoom, roomID)
		}
	}
	if rooms, ok := p.byUser[userID]; ok {
		delete(rooms, roomID)
		if len(rooms) == 0 {
			delete(p.byUser, userID)
		}
	}
}

// IsMember reports whether the user is a member of the room.
func (p *RoomMembershipProjection) IsMember(roomID, userID string) bool {
	p.RLock()
	defer p.RUnlock()
	users, ok := p.byRoom[roomID]
	if !ok {
		return false
	}
	_, ok = users[userID]
	return ok
}

// isSoleMember checks the last membership without copying the member list.
func (p *RoomMembershipProjection) isSoleMember(roomID, userID string) bool {
	p.RLock()
	defer p.RUnlock()
	members := p.byRoom[roomID]
	_, present := members[userID]
	return present && len(members) == 1
}

// historyCutoff returns the current membership's exclusive EVT lower bound.
func (p *RoomMembershipProjection) historyCutoff(roomID, userID string) uint64 {
	cutoff, _ := p.historyAccess(roomID, userID)
	return cutoff
}

// historyAccess reads membership and its cutoff from the same projection state.
func (p *RoomMembershipProjection) historyAccess(roomID, userID string) (uint64, bool) {
	p.RLock()
	defer p.RUnlock()
	cutoff, member := p.byRoom[roomID][userID]
	return cutoff, member
}

// countMembers checks the viewer and counts the same membership without
// copying IDs. count must consume the iterator before the read lock is released.
func (p *RoomMembershipProjection) countMembers(roomID, viewerID string, count func(iter.Seq[string]) int) (int, bool) {
	p.RLock()
	defer p.RUnlock()
	members := p.byRoom[roomID]
	_, joined := members[viewerID]
	return count(maps.Keys(members)), joined
}

// Members returns the user IDs of the room's current members. The returned
// slice is a copy; the caller may mutate it freely. Order is unspecified.
func (p *RoomMembershipProjection) Members(roomID string) []string {
	p.RLock()
	defer p.RUnlock()
	users := p.byRoom[roomID]
	out := make([]string, 0, len(users))
	for u := range users {
		out = append(out, u)
	}
	return out
}

// Rooms returns the room IDs the user is currently a member of, across
// every kind. The returned slice is a copy; order is unspecified.
func (p *RoomMembershipProjection) Rooms(userID string) []string {
	p.RLock()
	defer p.RUnlock()
	rooms := p.byUser[userID]
	out := make([]string, 0, len(rooms))
	for r := range rooms {
		out = append(out, r)
	}
	return out
}

// Stats returns counts useful for diagnostics. Intended for admin/dev
// endpoints rather than hot paths.
func (p *RoomMembershipProjection) Stats() (rooms int, memberships int) {
	p.RLock()
	defer p.RUnlock()
	rooms = len(p.byRoom)
	for _, users := range p.byRoom {
		memberships += len(users)
	}
	return rooms, memberships
}
