package core

import (
	"fmt"
	"github.com/chattocorp/chatto/cli/internal/pb/chatto/core/projection/v1"

	"google.golang.org/protobuf/proto"
)

// v2 removes the target of a standalone removal from the call.
var callStateSnapshotContractID = snapshotContractID("v2", &projectionv1.CallStateProjectionSnapshot{})

func (*CallStateProjection) SnapshotContractID() string { return callStateSnapshotContractID }

func (p *CallStateProjection) Snapshot() ([]byte, error) {
	p.RLock()
	defer p.RUnlock()
	roomSet := make(map[string]struct{}, len(p.roomSeq)+p.participants.byRoom.Len()+len(p.activeCalls))
	for roomID := range p.roomSeq {
		roomSet[roomID] = struct{}{}
	}
	for roomID := range p.participants.byRoom.Keys() {
		roomSet[roomID] = struct{}{}
	}
	for roomID := range p.activeCalls {
		roomSet[roomID] = struct{}{}
	}
	snapshot := &projectionv1.CallStateProjectionSnapshot{}
	for _, roomID := range sortedMapKeys(roomSet) {
		row := &projectionv1.CallRoomStateSnapshot{RoomId: roomID, Sequence: p.roomSeq[roomID]}
		if call, ok := p.activeCalls[roomID]; ok {
			row.Call = &projectionv1.CallSessionSnapshot{StartSequence: call.StartSequence, CallId: call.CallID, E2EeKeyRef: call.E2EEKeyRef, StartedAt: call.StartedAt, Source: call.Source}
		}
		for _, participant := range p.participants.snapshotRows(roomID) {
			row.Participants = append(row.Participants, &projectionv1.CallParticipantSnapshot{UserId: participant.UserID, CallId: participant.CallID, JoinedAt: participant.JoinedAt, Source: participant.Source})
		}
		snapshot.Rooms = append(snapshot.Rooms, row)
	}
	return proto.MarshalOptions{Deterministic: true}.Marshal(snapshot)
}

func (p *CallStateProjection) Restore(data []byte) error {
	snapshot := &projectionv1.CallStateProjectionSnapshot{}
	if len(data) > 0 {
		if err := proto.Unmarshal(data, snapshot); err != nil {
			return fmt.Errorf("unmarshal call state snapshot: %w", err)
		}
	}
	participants := newRoomUserTable[callParticipantRow]()
	calls := make(map[string]CallSession)
	sequences := make(map[string]uint64)
	for _, row := range snapshot.GetRooms() {
		roomID := row.GetRoomId()
		if roomID == "" {
			return fmt.Errorf("call state snapshot has empty room ID")
		}
		if _, duplicate := sequences[roomID]; duplicate {
			return fmt.Errorf("call state snapshot repeats room %q", roomID)
		}
		sequences[roomID] = row.GetSequence()
		if call := row.GetCall(); call != nil {
			calls[roomID] = CallSession{StartSequence: call.GetStartSequence(), CallID: call.GetCallId(), E2EEKeyRef: call.GetE2EeKeyRef(), StartedAt: call.GetStartedAt(), Source: call.GetSource()}
		}
		for _, participant := range row.GetParticipants() {
			if participant.GetUserId() == "" {
				return fmt.Errorf("call state snapshot has empty participant in room %q", roomID)
			}
			if !participants.Insert(callParticipantRow{roomID, CallParticipant{
				UserID: participant.GetUserId(), CallID: participant.GetCallId(),
				JoinedAt: participant.GetJoinedAt(), Source: participant.GetSource(),
			}}) {
				return fmt.Errorf("call state snapshot repeats participant %q", participant.GetUserId())
			}
		}
	}
	p.Lock()
	p.participants, p.activeCalls, p.roomSeq = participants, calls, sequences
	p.Unlock()
	return nil
}
