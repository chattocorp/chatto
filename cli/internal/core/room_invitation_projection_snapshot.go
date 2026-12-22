// SPDX-FileCopyrightText: 2026-present Chatto contributors
//
// SPDX-License-Identifier: AGPL-3.0-or-later

package core

import (
	"fmt"
	"slices"

	projectionv1 "github.com/chattocorp/chatto/cli/internal/pb/chatto/core/projection/v1"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/timestamppb"
)

var roomInvitationSnapshotContractID = snapshotContractID("v1", &projectionv1.RoomInvitationProjectionSnapshot{})

func (*RoomInvitationProjection) SnapshotContractID() string { return roomInvitationSnapshotContractID }

func (p *RoomInvitationProjection) Snapshot() ([]byte, error) {
	p.RLock()
	defer p.RUnlock()
	snapshot := &projectionv1.RoomInvitationProjectionSnapshot{}
	for _, id := range sortedMapKeys(p.byID) {
		row := p.byID[id]
		var status projectionv1.RoomInvitationSnapshotStatus
		switch row.Status {
		case "pending":
			status = projectionv1.RoomInvitationSnapshotStatus_ROOM_INVITATION_SNAPSHOT_STATUS_PENDING
		case "accepted":
			status = projectionv1.RoomInvitationSnapshotStatus_ROOM_INVITATION_SNAPSHOT_STATUS_ACCEPTED
		case "declined":
			status = projectionv1.RoomInvitationSnapshotStatus_ROOM_INVITATION_SNAPSHOT_STATUS_DECLINED
		default:
			return nil, fmt.Errorf("invalid room invitation status")
		}
		snapshot.Invitations = append(snapshot.Invitations, &projectionv1.RoomInvitationSnapshot{
			Id: row.ID, RoomId: row.RoomID, SenderId: row.SenderID, RecipientId: row.RecipientID,
			CreatedAt: timestamppb.New(row.CreatedAt), ExpiresAt: timestamppb.New(row.ExpiresAt),
			Status: status, IncludeHistory: row.IncludeHistory, HistoryCutoff: row.historyCutoff,
		})
	}
	for _, id := range p.pendingByRoomUser {
		snapshot.LatestInvitationIds = append(snapshot.LatestInvitationIds, id)
	}
	slices.Sort(snapshot.LatestInvitationIds)
	return proto.MarshalOptions{Deterministic: true}.Marshal(snapshot)
}

// Restore installs both indexes together. Latest selection comes from EVT order,
// never from wall-clock timestamps or whether a row is currently pending.
func (p *RoomInvitationProjection) Restore(data []byte) error {
	snapshot := &projectionv1.RoomInvitationProjectionSnapshot{}
	if err := proto.Unmarshal(data, snapshot); err != nil {
		return fmt.Errorf("unmarshal room invitations: %w", err)
	}
	restored := NewRoomInvitationProjection()
	pairs := make(map[[2]string]struct{})
	for _, row := range snapshot.GetInvitations() {
		if row.GetId() == "" || row.GetRoomId() == "" || row.GetSenderId() == "" || row.GetRecipientId() == "" {
			return fmt.Errorf("room invitation snapshot has empty identity")
		}
		if _, exists := restored.byID[row.Id]; exists {
			return fmt.Errorf("room invitation snapshot repeats identity")
		}
		if err := row.GetCreatedAt().CheckValid(); err != nil {
			return fmt.Errorf("room invitation creation time: %w", err)
		}
		if err := row.GetExpiresAt().CheckValid(); err != nil {
			return fmt.Errorf("room invitation expiry time: %w", err)
		}
		var status string
		switch row.Status {
		case projectionv1.RoomInvitationSnapshotStatus_ROOM_INVITATION_SNAPSHOT_STATUS_PENDING:
			status = "pending"
		case projectionv1.RoomInvitationSnapshotStatus_ROOM_INVITATION_SNAPSHOT_STATUS_ACCEPTED:
			status = "accepted"
		case projectionv1.RoomInvitationSnapshotStatus_ROOM_INVITATION_SNAPSHOT_STATUS_DECLINED:
			status = "declined"
		default:
			return fmt.Errorf("room invitation snapshot has invalid status")
		}
		restored.byID[row.Id] = RoomInvitationState{ID: row.Id, RoomID: row.RoomId, SenderID: row.SenderId, RecipientID: row.RecipientId, CreatedAt: row.CreatedAt.AsTime(), ExpiresAt: row.ExpiresAt.AsTime(), Status: status, IncludeHistory: row.IncludeHistory, historyCutoff: row.HistoryCutoff}
		pairs[[2]string{row.RoomId, row.RecipientId}] = struct{}{}
	}
	for _, id := range snapshot.GetLatestInvitationIds() {
		row, ok := restored.byID[id]
		if !ok {
			return fmt.Errorf("room invitation snapshot selects missing identity")
		}
		key := [2]string{row.RoomID, row.RecipientID}
		if _, exists := restored.pendingByRoomUser[key]; exists {
			return fmt.Errorf("room invitation snapshot repeats recipient selection")
		}
		restored.pendingByRoomUser[key] = id
	}
	if len(pairs) != len(restored.pendingByRoomUser) {
		return fmt.Errorf("room invitation snapshot omits recipient selection")
	}
	p.Lock()
	p.byID, p.pendingByRoomUser = restored.byID, restored.pendingByRoomUser
	p.Unlock()
	return nil
}
