package core

import (
	"fmt"
	"iter"

	"github.com/chattocorp/chatto/cli/internal/evtstream"
	evtv1 "github.com/chattocorp/chatto/cli/internal/pb/chatto/core/evt/v1"
	"github.com/chattocorp/chatto/pkg/events"
	"github.com/chattocorp/chatto/pkg/events/table"
)

// RoomMembershipProjection is the first event-sourced projection (ADR-033).
// It consumes joins, leaves, removals, suspensions, and room deletions
// from the EVT stream and maintains the current set of room
// memberships in memory.
//
// The table indexes answer both "who's in this room?" and "what rooms is
// this user in?" with one hash lookup.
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
	members roomMembers
	// roomKind resolves a room's kind from the room catalog. When nil, every
	// UserLeftRoom removes the member.
	roomKind func(roomID string) (evtv1.RoomKind, bool)
}

type roomMemberKey struct {
	room roomHandle
	user userHandle
}

type roomMember struct {
	roomMemberKey
	// historyCutoff is the exclusive history cutoff. Zero permits earlier
	// conversations.
	historyCutoff uint64
}

// roomMembers stores memberships by interned room and user IDs. Its methods
// take and return ID strings.
type roomMembers struct {
	rooms  projectionIDTable[roomIDKind]
	users  projectionIDTable[userIDKind]
	rows   *table.Table[roomMemberKey, roomMember]
	byRoom *table.Index[roomHandle, roomMember]
	byUser *table.Index[userHandle, roomMember]
}

func newRoomMembers() roomMembers {
	rows := table.New(func(m roomMember) roomMemberKey { return m.roomMemberKey })
	return roomMembers{
		rows:   rows,
		byRoom: table.NewIndex(rows, func(m roomMember) (roomHandle, bool) { return m.room, true }),
		byUser: table.NewIndex(rows, func(m roomMember) (userHandle, bool) { return m.user, true }),
	}
}

func (r *roomMembers) insert(roomID, userID string, cutoff uint64) bool {
	key := roomMemberKey{r.rooms.Intern(roomID), r.users.Intern(userID)}
	return r.rows.Insert(roomMember{roomMemberKey: key, historyCutoff: cutoff})
}

// key returns the zero key, which names no membership, for an unknown ID.
func (r *roomMembers) key(roomID, userID string) roomMemberKey {
	room, _ := r.rooms.Lookup(roomID)
	user, _ := r.users.Lookup(userID)
	return roomMemberKey{room, user}
}

func (r *roomMembers) get(roomID, userID string) (roomMember, bool) {
	return r.rows.Get(r.key(roomID, userID))
}

func (r *roomMembers) countIn(roomID string) int {
	room, _ := r.rooms.Lookup(roomID)
	return r.byRoom.Count(room)
}

// in iterates over the user IDs and memberships of a room.
func (r *roomMembers) in(roomID string) iter.Seq2[string, roomMember] {
	return func(yield func(string, roomMember) bool) {
		room, _ := r.rooms.Lookup(roomID)
		for m := range r.byRoom.Find(room) {
			if !yield(r.users.Resolve(m.user), m) {
				return
			}
		}
	}
}

// NewRoomMembershipProjection returns an empty projection. Call Run on a
// Projector wrapping it to populate from the stream.
func NewRoomMembershipProjection() *RoomMembershipProjection {
	return &RoomMembershipProjection{members: newRoomMembers()}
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
func (p *RoomMembershipProjection) Apply(event *evtv1.Event, _ uint64) error {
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
		p.addLocked(roomID, userID, e.UserJoinedRoom.GetHistoryCutoffSeq())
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

// addLocked inserts a membership. A repeated join keeps the first cutoff.
// Caller holds p.Lock.
func (p *RoomMembershipProjection) addLocked(roomID, userID string, cutoff uint64) {
	p.members.insert(roomID, userID, cutoff)
}

// dropRoomLocked removes every membership of a deleted room. Caller holds
// p.Lock.
func (p *RoomMembershipProjection) dropRoomLocked(roomID string) {
	for _, m := range p.members.in(roomID) {
		p.members.rows.Delete(m.roomMemberKey)
	}
}

// removeLocked deletes a membership, if present. Caller holds p.Lock.
func (p *RoomMembershipProjection) removeLocked(roomID, userID string) {
	p.members.rows.Delete(p.members.key(roomID, userID))
}

// IsMember reports whether the user is a member of the room.
func (p *RoomMembershipProjection) IsMember(roomID, userID string) bool {
	_, member := p.historyAccess(roomID, userID)
	return member
}

// isSoleMember checks the last membership without copying the member list.
func (p *RoomMembershipProjection) isSoleMember(roomID, userID string) bool {
	p.RLock()
	defer p.RUnlock()
	_, present := p.members.get(roomID, userID)
	return present && p.members.countIn(roomID) == 1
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
	m, member := p.members.get(roomID, userID)
	return m.historyCutoff, member
}

// countMembers checks the viewer and counts the same membership without
// copying IDs. count must consume the iterator before the read lock is released.
func (p *RoomMembershipProjection) countMembers(roomID, viewerID string, count func(iter.Seq[string]) int) (int, bool) {
	p.RLock()
	defer p.RUnlock()
	_, joined := p.members.get(roomID, viewerID)
	return count(func(yield func(string) bool) {
		for memberID := range p.members.in(roomID) {
			if !yield(memberID) {
				return
			}
		}
	}), joined
}

// Members returns the user IDs of the room's current members. The returned
// slice is a copy; the caller may mutate it freely. Order is unspecified.
func (p *RoomMembershipProjection) Members(roomID string) []string {
	p.RLock()
	defer p.RUnlock()
	out := make([]string, 0, p.members.countIn(roomID))
	for memberID := range p.members.in(roomID) {
		out = append(out, memberID)
	}
	return out
}

// Rooms returns the room IDs the user is currently a member of, across
// every kind. The returned slice is a copy; order is unspecified.
func (p *RoomMembershipProjection) Rooms(userID string) []string {
	p.RLock()
	defer p.RUnlock()
	user, _ := p.members.users.Lookup(userID)
	out := make([]string, 0, p.members.byUser.Count(user))
	for m := range p.members.byUser.Find(user) {
		out = append(out, p.members.rooms.Resolve(m.room))
	}
	return out
}

// Stats returns counts useful for diagnostics. Intended for admin/dev
// endpoints rather than hot paths.
func (p *RoomMembershipProjection) Stats() (rooms int, memberships int) {
	p.RLock()
	defer p.RUnlock()
	return p.members.byRoom.Len(), p.members.rows.Len()
}
