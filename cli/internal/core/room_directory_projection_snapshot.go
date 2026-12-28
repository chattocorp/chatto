package core

import (
	"fmt"
	"slices"
	"strings"
	"time"

	projectionv1 "github.com/chattocorp/chatto/cli/internal/pb/chatto/core/projection/v1"

	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/timestamppb"
)

// v4 ends membership on standalone removals.
// v5 honors invitation cutoffs recorded on restricted joins.
// v6 removes the suspensions of deleted accounts.
var roomDirectorySnapshotContractID = snapshotContractID("v6", &projectionv1.RoomDirectoryProjectionSnapshot{})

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

	snapshot := &projectionv1.RoomDirectoryProjectionSnapshot{CatalogSequence: p.Catalog.seq, DeletedUserIds: sortedMapKeys(p.Bans.deletedUsers)}
	for _, roomID := range sortedMapKeys(p.Catalog.rooms) {
		entry := p.Catalog.rooms[roomID]
		snapshot.Rooms = append(snapshot.Rooms, &projectionv1.RoomSnapshot{
			Id: roomID, Name: entry.name, Description: entry.description,
			Archived: entry.archived, Kind: entry.kind, Universal: entry.universal,
			Private:         entry.private,
			SlowModeSeconds: entry.slowModeSeconds,
			// Keep the raw enum; runtime reads normalize unknown future values.
			ThreadingMode: entry.threadingMode, Format: entry.format, ThreadSlowModeSeconds: entry.threadSlowModeSeconds,
			DefaultRoom:          entry.defaultRoom,
			ShowMembershipEvents: entry.showMembershipEvents,
			CreatedAt:            entry.createdAt, Purpose: entry.purpose, Notice: snapshotRoomNotice(entry.notice),
		})
	}
	members := &p.Membership.members
	for _, room := range slices.SortedFunc(members.byRoom.Keys(), func(a, b roomHandle) int {
		return strings.Compare(members.rooms.Resolve(a), members.rooms.Resolve(b))
	}) {
		roomID := members.rooms.Resolve(room)
		membership := &projectionv1.RoomMembershipSnapshot{RoomId: roomID}
		for userID, m := range members.in(roomID) {
			membership.UserIds = append(membership.UserIds, userID)
			if m.historyCutoff != 0 {
				if membership.HistoryCutoffSeq == nil {
					membership.HistoryCutoffSeq = make(map[string]uint64)
				}
				membership.HistoryCutoffSeq[userID] = m.historyCutoff
			}
		}
		slices.Sort(membership.UserIds)
		snapshot.Memberships = append(snapshot.Memberships, membership)
	}
	for _, roomID := range slices.Sorted(p.Bans.rows.byRoom.Keys()) {
		for _, ban := range p.Bans.rows.snapshotRows(roomID) {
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
			defaultRoom:           room.GetDefaultRoom(),
			showMembershipEvents:  room.GetShowMembershipEvents(),
			threadSlowModeSeconds: room.ThreadSlowModeSeconds,
		}
	}
	members := newRoomMembers()
	for _, membership := range snapshot.GetMemberships() {
		roomID := membership.GetRoomId()
		if roomID == "" {
			return fmt.Errorf("room directory snapshot has empty membership room ID")
		}
		if members.countIn(roomID) != 0 {
			return fmt.Errorf("room directory snapshot repeats membership room %q", roomID)
		}
		for _, userID := range membership.GetUserIds() {
			if userID == "" {
				return fmt.Errorf("room directory snapshot has empty member in room %q", roomID)
			}
			if !members.insert(roomID, userID, membership.GetHistoryCutoffSeq()[userID]) {
				return fmt.Errorf("room directory snapshot repeats member %q in room %q", userID, roomID)
			}
		}
		for userID, cutoff := range membership.GetHistoryCutoffSeq() {
			if _, ok := members.get(roomID, userID); !ok || cutoff == 0 {
				return fmt.Errorf("room directory snapshot has invalid history cutoff in room %q", roomID)
			}
		}
	}
	deletedUsers := make(map[string]struct{}, len(snapshot.GetDeletedUserIds()))
	if err := insertUniqueIDs(deletedUsers, snapshot.GetDeletedUserIds(),
		"room directory snapshot has empty deleted user ID", "room directory snapshot repeats deleted user"); err != nil {
		return err
	}
	bans := newRoomUserTable[RoomBan]()
	for _, row := range snapshot.GetBans() {
		if row.GetRoomId() == "" || row.GetUserId() == "" || row.GetReason() == "" {
			return fmt.Errorf("room directory snapshot has invalid ban")
		}
		if _, deleted := deletedUsers[row.GetUserId()]; deleted {
			return fmt.Errorf("room directory snapshot has ban of deleted user %q", row.GetUserId())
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
		if !bans.Insert(RoomBan{
			EventID: row.GetEventId(), RoomID: row.GetRoomId(), UserID: row.GetUserId(),
			ModeratorID: row.GetModeratorId(), Reason: row.GetReason(), CreatedAt: createdAt, ExpiresAt: expiresAt,
		}) {
			return fmt.Errorf("room directory snapshot repeats ban for room %q user %q", row.GetRoomId(), row.GetUserId())
		}
	}
	p.Catalog.Lock()
	p.Membership.Lock()
	p.Bans.Lock()
	p.Catalog.rooms, p.Catalog.seq = rooms, snapshot.GetCatalogSequence()
	p.Membership.members = members
	p.Bans.rows, p.Bans.deletedUsers = bans, deletedUsers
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
