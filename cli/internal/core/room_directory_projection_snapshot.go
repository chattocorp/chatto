package core

import (
	"fmt"
	"time"

	projectionv1 "github.com/chattocorp/chatto/cli/internal/pb/chatto/core/projection/v1"

	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/timestamppb"
)

// v3 keeps private-room history cutoffs. Separate it from v2 so an older
// server cannot overwrite a snapshot without preserving its cutoffs.
var roomDirectorySnapshotContractID = snapshotContractID("v3", &projectionv1.RoomDirectoryProjectionSnapshot{})

func (*RoomDirectoryProjection) SnapshotContractID() string {
	return roomDirectorySnapshotContractID
}

func (p *RoomDirectoryProjection) Snapshot() ([]byte, error) {
	p.Catalog.RLock()
	p.Membership.RLock()
	p.Bans.RLock()
	defer p.Catalog.RUnlock()
	defer p.Membership.RUnlock()
	defer p.Bans.RUnlock()

	snapshot := &projectionv1.RoomDirectoryProjectionSnapshot{CatalogSequence: p.Catalog.seq}
	for _, roomID := range sortedMapKeys(p.Catalog.rooms) {
		entry := p.Catalog.rooms[roomID]
		snapshot.Rooms = append(snapshot.Rooms, &projectionv1.RoomSnapshot{
			Id: roomID, Name: entry.name, Description: entry.description,
			Archived: entry.archived, Kind: entry.kind, Universal: entry.universal,
			Private:         entry.private,
			SlowModeSeconds: entry.slowModeSeconds,
			// Keep the raw enum; runtime reads normalize unknown future values.
			ThreadingMode: entry.threadingMode, Format: entry.format, ThreadSlowModeSeconds: entry.threadSlowModeSeconds,
			ShowMembershipEvents: entry.showMembershipEvents,
			CreatedAt:            entry.createdAt, Purpose: entry.purpose, Notice: snapshotRoomNotice(entry.notice),
		})
	}
	for _, roomID := range sortedMapKeys(p.Membership.byRoom) {
		users := p.Membership.byRoom[roomID]
		membership := &projectionv1.RoomMembershipSnapshot{RoomId: roomID, UserIds: sortedMapKeys(users)}
		for userID, cutoff := range users {
			if cutoff != 0 {
				if membership.HistoryFromJoin == nil {
					membership.HistoryFromJoin = make(map[string]uint64)
				}
				membership.HistoryFromJoin[userID] = cutoff
			}
		}
		snapshot.Memberships = append(snapshot.Memberships, membership)
	}
	for _, roomID := range sortedMapKeys(p.Bans.byRoom) {
		for _, userID := range sortedMapKeys(p.Bans.byRoom[roomID]) {
			ban := p.Bans.byRoom[roomID][userID]
			row := &projectionv1.RoomBanSnapshot{
				EventId: ban.EventID, RoomId: ban.RoomID, UserId: ban.UserID,
				ModeratorId: ban.ModeratorID, Reason: ban.Reason,
			}
			if !ban.CreatedAt.IsZero() {
				row.CreatedAt = timestamppb.New(ban.CreatedAt)
			}
			if ban.ExpiresAt != nil {
				row.ExpiresAt = timestamppb.New(*ban.ExpiresAt)
			}
			snapshot.Bans = append(snapshot.Bans, row)
		}
	}
	return proto.MarshalOptions{Deterministic: true}.Marshal(snapshot)
}

func (p *RoomDirectoryProjection) Restore(data []byte) error {
	snapshot := &projectionv1.RoomDirectoryProjectionSnapshot{}
	if len(data) > 0 {
		if err := proto.Unmarshal(data, snapshot); err != nil {
			return fmt.Errorf("unmarshal room directory snapshot: %w", err)
		}
	}
	rooms := make(map[string]*roomCatalogEntry, len(snapshot.GetRooms()))
	for _, room := range snapshot.GetRooms() {
		if room.GetId() == "" {
			return fmt.Errorf("room directory snapshot has empty room ID")
		}
		if _, duplicate := rooms[room.GetId()]; duplicate {
			return fmt.Errorf("room directory snapshot repeats room %q", room.GetId())
		}
		rooms[room.GetId()] = &roomCatalogEntry{
			createdAt: room.GetCreatedAt(),
			notice:    restoreRoomNotice(room.GetNotice()),
			purpose:   room.GetPurpose(),
			name:      room.GetName(), description: room.GetDescription(), kind: room.GetKind(),
			archived: room.GetArchived(), universal: room.GetUniversal(), slowModeSeconds: room.GetSlowModeSeconds(),
			private:               room.GetPrivate(),
			threadingMode:         room.GetThreadingMode(),
			format:                room.GetFormat(),
			showMembershipEvents:  room.GetShowMembershipEvents(),
			threadSlowModeSeconds: room.ThreadSlowModeSeconds,
		}
	}
	byRoom := make(map[string]map[string]uint64, len(snapshot.GetMemberships()))
	byUser := make(map[string]map[string]struct{})
	for _, membership := range snapshot.GetMemberships() {
		roomID := membership.GetRoomId()
		if roomID == "" {
			return fmt.Errorf("room directory snapshot has empty membership room ID")
		}
		if _, duplicate := byRoom[roomID]; duplicate {
			return fmt.Errorf("room directory snapshot repeats membership room %q", roomID)
		}
		users := make(map[string]uint64, len(membership.GetUserIds()))
		for _, userID := range membership.GetUserIds() {
			if userID == "" {
				return fmt.Errorf("room directory snapshot has empty member in room %q", roomID)
			}
			if _, duplicate := users[userID]; duplicate {
				return fmt.Errorf("room directory snapshot repeats member %q in room %q", userID, roomID)
			}
			users[userID] = membership.GetHistoryFromJoin()[userID]
			if byUser[userID] == nil {
				byUser[userID] = make(map[string]struct{})
			}
			byUser[userID][roomID] = struct{}{}
		}
		for userID, cutoff := range membership.GetHistoryFromJoin() {
			if _, ok := users[userID]; !ok || cutoff == 0 {
				return fmt.Errorf("room directory snapshot has invalid history cutoff in room %q", roomID)
			}
		}
		byRoom[roomID] = users
	}
	bans := make(map[string]map[string]RoomBan)
	for _, row := range snapshot.GetBans() {
		if row.GetRoomId() == "" || row.GetUserId() == "" || row.GetReason() == "" {
			return fmt.Errorf("room directory snapshot has invalid ban")
		}
		createdAt, err := snapshotTime(row.GetCreatedAt())
		if err != nil {
			return fmt.Errorf("room ban created_at: %w", err)
		}
		var expiresAt *time.Time
		if row.GetExpiresAt() != nil {
			value, err := snapshotTime(row.GetExpiresAt())
			if err != nil {
				return fmt.Errorf("room ban expires_at: %w", err)
			}
			expiresAt = &value
		}
		if bans[row.GetRoomId()] == nil {
			bans[row.GetRoomId()] = make(map[string]RoomBan)
		}
		if _, duplicate := bans[row.GetRoomId()][row.GetUserId()]; duplicate {
			return fmt.Errorf("room directory snapshot repeats ban for room %q user %q", row.GetRoomId(), row.GetUserId())
		}
		bans[row.GetRoomId()][row.GetUserId()] = RoomBan{EventID: row.GetEventId(), RoomID: row.GetRoomId(), UserID: row.GetUserId(), ModeratorID: row.GetModeratorId(), Reason: row.GetReason(), CreatedAt: createdAt, ExpiresAt: expiresAt}
	}
	p.Catalog.Lock()
	p.Membership.Lock()
	p.Bans.Lock()
	p.Catalog.rooms, p.Catalog.seq = rooms, snapshot.GetCatalogSequence()
	p.Membership.byRoom, p.Membership.byUser = byRoom, byUser
	p.Bans.byRoom = bans
	p.Bans.Unlock()
	p.Membership.Unlock()
	p.Catalog.Unlock()
	return nil
}

func snapshotTime(value *timestamppb.Timestamp) (time.Time, error) {
	if value == nil {
		return time.Time{}, nil
	}
	if err := value.CheckValid(); err != nil {
		return time.Time{}, err
	}
	return value.AsTime(), nil
}
