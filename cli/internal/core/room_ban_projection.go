package core

import (
	"fmt"
	"iter"
	"sort"
	"time"

	"github.com/chattocorp/chatto/cli/internal/evtstream"
	evtv1 "github.com/chattocorp/chatto/cli/internal/pb/chatto/core/evt/v1"
	"github.com/chattocorp/chatto/pkg/events"
)

type RoomBan struct {
	EventID     string
	RoomID      string
	UserID      string
	ModeratorID string
	Reason      string
	CreatedAt   time.Time
	ExpiresAt   *time.Time
}

func (b RoomBan) Active(now time.Time) bool {
	return b.ExpiresAt == nil || b.ExpiresAt.After(now)
}

func (b RoomBan) roomUserKey() roomUserKey { return roomUserKey{b.RoomID, b.UserID} }

type RoomBanProjection struct {
	events.MemoryProjection
	rows roomUserTable[RoomBan]
	// deletedUsers has the ID of every deleted account.
	deletedUsers map[string]struct{}
}

func NewRoomBanProjection() *RoomBanProjection {
	return &RoomBanProjection{rows: newRoomUserTable[RoomBan](), deletedUsers: make(map[string]struct{})}
}

func (p *RoomBanProjection) Subjects() []string {
	return []string{evtstream.RoomSubjectFilter(), evtstream.UserEventTypeFilter(evtstream.EventUserAccountDeleted)}
}

func (p *RoomBanProjection) Apply(event *evtv1.Event, _ uint64) error {
	if event == nil {
		return nil
	}
	p.Lock()
	defer p.Unlock()

	switch e := event.GetEvent().(type) {
	case *evtv1.Event_RoomMemberBanned:
		banned := e.RoomMemberBanned
		roomID := banned.GetRoomId()
		userID := banned.GetUserId()
		reason := banned.GetReason()
		if roomID == "" || userID == "" || reason == "" {
			return fmt.Errorf("RoomMemberBanned missing roomID, userID, or reason")
		}
		// A suspension uses another OCC position than account deletion, so
		// it can commit after it.
		if _, deleted := p.deletedUsers[userID]; deleted {
			return nil
		}
		createdAt := time.Time{}
		if ts := event.GetCreatedAt(); ts != nil {
			createdAt = ts.AsTime()
		}
		var expiresAt *time.Time
		if ts := banned.GetExpiresAt(); ts != nil {
			t := ts.AsTime()
			expiresAt = &t
		}
		p.rows.Put(RoomBan{
			EventID:     event.GetId(),
			RoomID:      roomID,
			UserID:      userID,
			ModeratorID: event.GetActorId(),
			Reason:      reason,
			CreatedAt:   createdAt,
			ExpiresAt:   expiresAt,
		})
	case *evtv1.Event_RoomMemberUnbanned:
		p.rows.Delete(roomUserKey{e.RoomMemberUnbanned.GetRoomId(), e.RoomMemberUnbanned.GetUserId()})
	case *evtv1.Event_RoomDeleted:
		p.rows.byRoom.DeleteAll(e.RoomDeleted.GetRoomId())
	case *evtv1.Event_UserAccountDeleted:
		userID := e.UserAccountDeleted.GetUserId()
		if userID == "" {
			return nil
		}
		p.deletedUsers[userID] = struct{}{}
		for ban := range p.rows.All() {
			if ban.UserID == userID {
				p.rows.Delete(ban.roomUserKey())
			}
		}
	default:
	}
	return nil
}

func (p *RoomBanProjection) IsActive(roomID, userID string, now time.Time) bool {
	_, ok := p.ActiveBan(roomID, userID, now)
	return ok
}

func (p *RoomBanProjection) ActiveBan(roomID, userID string, now time.Time) (RoomBan, bool) {
	p.RLock()
	defer p.RUnlock()
	ban, ok := p.rows.Get(roomUserKey{roomID, userID})
	if !ok || !ban.Active(now) {
		return RoomBan{}, false
	}
	return ban, true
}

// ActiveBans returns active bans by creation time descending, then event ID
// ascending so equal timestamps do not change offset page boundaries.
func (p *RoomBanProjection) ActiveBans(now time.Time) []RoomBan {
	p.RLock()
	defer p.RUnlock()
	return activeBans(p.rows.All(), now)
}

// ActiveRoomBans uses the same stable order as ActiveBans within one room.
func (p *RoomBanProjection) ActiveRoomBans(roomID string, now time.Time) []RoomBan {
	p.RLock()
	defer p.RUnlock()
	return activeBans(p.rows.byRoom.Find(roomID), now)
}

func activeBans(rows iter.Seq[RoomBan], now time.Time) []RoomBan {
	out := []RoomBan{}
	for ban := range rows {
		if ban.Active(now) {
			out = append(out, ban)
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].CreatedAt.Equal(out[j].CreatedAt) {
			return out[i].EventID < out[j].EventID
		}
		return out[i].CreatedAt.After(out[j].CreatedAt)
	})
	return out
}
