package core

import (
	"slices"
	"sort"

	"github.com/chattocorp/chatto/cli/internal/evtstream"
	evtv1 "github.com/chattocorp/chatto/cli/internal/pb/chatto/core/evt/v1"
	"github.com/chattocorp/chatto/pkg/events"
)

// CallParticipant represents a user currently in a voice call.
type CallParticipant struct {
	UserID   string
	CallID   string
	JoinedAt int64
	Source   evtv1.CallParticipantEventSource
}

type callParticipantRow struct {
	roomID string
	CallParticipant
}

func (r callParticipantRow) roomUserKey() roomUserKey { return roomUserKey{r.roomID, r.UserID} }

type CallSession struct {
	// StartSequence identifies the call start for membership and notification checks.
	StartSequence uint64
	CallID        string
	E2EEKeyRef    string
	StartedAt     int64
	Source        evtv1.CallParticipantEventSource
}

// CallStateProjection derives the active-call snapshot from durable room
// facts. It deliberately keeps only process-local projection state; LiveKit
// reconciliation appends more facts instead of mutating the projection directly.
type CallStateProjection struct {
	events.MemoryProjection
	participants roomUserTable[callParticipantRow]
	activeCalls  map[string]CallSession
	roomSeq      map[string]uint64
}

type CallRoomSnapshot struct {
	Participants []CallParticipant
	Call         CallSession
	Seq          uint64
}

func NewCallStateProjection() *CallStateProjection {
	return &CallStateProjection{
		participants: newRoomUserTable[callParticipantRow](),
		activeCalls:  make(map[string]CallSession),
		roomSeq:      make(map[string]uint64),
	}
}

func (p *CallStateProjection) Subjects() []string {
	return []string{evtstream.RoomSubjectFilter()}
}

func (p *CallStateProjection) Apply(event *evtv1.Event, seq uint64) error {
	if event == nil {
		return nil
	}

	p.Lock()
	defer p.Unlock()

	roomID := roomIDOfEvent(event)
	if roomID == "" {
		return nil
	}

	if seq > p.roomSeq[roomID] {
		p.roomSeq[roomID] = seq
	}
	switch e := event.GetEvent().(type) {
	case *evtv1.Event_VoiceCallStarted:
		startedAt := int64(0)
		if ts := event.GetCreatedAt(); ts != nil {
			startedAt = ts.AsTime().Unix()
		}
		source := normalizeCallParticipantSource(e.VoiceCallStarted.GetSource())
		session := CallSession{
			StartSequence: seq,
			CallID:        e.VoiceCallStarted.GetCallId(),
			E2EEKeyRef:    e.VoiceCallStarted.GetE2EeKeyRef(),
			StartedAt:     startedAt,
			Source:        source,
		}
		p.activeCalls[roomID] = session
		p.participants.byRoom.DeleteAll(roomID)
	case *evtv1.Event_VoiceCallParticipantJoined:
		if event.GetActorId() == "" {
			return nil
		}
		joinedAt := int64(0)
		if ts := event.GetCreatedAt(); ts != nil {
			joinedAt = ts.AsTime().Unix()
		}
		source := normalizeCallParticipantSource(e.VoiceCallParticipantJoined.GetSource())
		callID := e.VoiceCallParticipantJoined.GetCallId()
		if callID == "" {
			callID = p.activeCalls[roomID].CallID
		}
		existing, exists := p.participants.Get(roomUserKey{roomID, event.GetActorId()})
		if exists && joinedAt == 0 {
			joinedAt = existing.JoinedAt
		}
		if exists && joinedAt == existing.JoinedAt && callParticipantSourcePriority(existing.Source) > callParticipantSourcePriority(source) {
			source = existing.Source
		}
		p.participants.Put(callParticipantRow{roomID, CallParticipant{
			UserID:   event.GetActorId(),
			CallID:   callID,
			JoinedAt: joinedAt,
			Source:   source,
		}})
	case *evtv1.Event_VoiceCallParticipantLeft:
		if event.GetActorId() == "" {
			return nil
		}
		key := roomUserKey{roomID, event.GetActorId()}
		callID := e.VoiceCallParticipantLeft.GetCallId()
		if existing, ok := p.participants.Get(key); ok && (callID == "" || existing.CallID == "" || existing.CallID == callID) {
			p.participants.Delete(key)
		}
	case *evtv1.Event_VoiceCallEnded:
		if active := p.activeCalls[roomID]; e.VoiceCallEnded.GetCallId() == "" || active.CallID == "" || active.CallID == e.VoiceCallEnded.GetCallId() {
			p.participants.byRoom.DeleteAll(roomID)
			delete(p.activeCalls, roomID)
		}
	case *evtv1.Event_UserLeftRoom, *evtv1.Event_RoomMemberRemoved:
		left, ok := RoomDepartureOf(event)
		if !ok || left.UserID == "" {
			return nil
		}
		key := roomUserKey{roomID, left.UserID}
		if _, ok := p.participants.Get(key); ok {
			p.participants.Delete(key)
			if p.participants.byRoom.Count(roomID) == 0 {
				delete(p.activeCalls, roomID)
			}
		}
	case *evtv1.Event_RoomDeleted:
		p.participants.byRoom.DeleteAll(roomID)
		delete(p.activeCalls, roomID)
	}
	return nil
}

func normalizeCallParticipantSource(source evtv1.CallParticipantEventSource) evtv1.CallParticipantEventSource {
	if source == evtv1.CallParticipantEventSource_CALL_PARTICIPANT_EVENT_SOURCE_UNSPECIFIED {
		return evtv1.CallParticipantEventSource_CALL_PARTICIPANT_EVENT_SOURCE_USER
	}
	return source
}

func callParticipantSourcePriority(source evtv1.CallParticipantEventSource) int {
	switch source {
	case evtv1.CallParticipantEventSource_CALL_PARTICIPANT_EVENT_SOURCE_LIVEKIT,
		evtv1.CallParticipantEventSource_CALL_PARTICIPANT_EVENT_SOURCE_RECONCILIATION:
		return 2
	case evtv1.CallParticipantEventSource_CALL_PARTICIPANT_EVENT_SOURCE_USER:
		return 1
	default:
		return 0
	}
}

func (p *CallStateProjection) Participants(roomID string) []CallParticipant {
	p.RLock()
	defer p.RUnlock()
	return p.participantsLocked(roomID)
}

// admissionSnapshot reads the target room and counts places across all rooms
// under one lock. Each user takes one place in each room they have joined.
func (p *CallStateProjection) admissionSnapshot(roomID string) (CallRoomSnapshot, int) {
	p.RLock()
	defer p.RUnlock()
	return p.roomSnapshotLocked(roomID), p.participants.Len()
}

func (p *CallStateProjection) RoomSnapshot(roomID string) CallRoomSnapshot {
	p.RLock()
	defer p.RUnlock()
	return p.roomSnapshotLocked(roomID)
}

func (p *CallStateProjection) roomSnapshotLocked(roomID string) CallRoomSnapshot {
	return CallRoomSnapshot{
		Participants: p.participantsLocked(roomID),
		Call:         p.activeCalls[roomID],
		Seq:          p.roomSeq[roomID],
	}
}

func (p *CallStateProjection) ActiveCall(roomID string) (CallSession, bool) {
	p.RLock()
	defer p.RUnlock()
	call, ok := p.activeCalls[roomID]
	return call, ok
}

func (p *CallStateProjection) participantsLocked(roomID string) []CallParticipant {
	count := p.participants.byRoom.Count(roomID)
	if count == 0 {
		return nil
	}
	out := make([]CallParticipant, 0, count)
	for row := range p.participants.byRoom.Find(roomID) {
		out = append(out, row.CallParticipant)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].JoinedAt == out[j].JoinedAt {
			return out[i].UserID < out[j].UserID
		}
		return out[i].JoinedAt < out[j].JoinedAt
	})
	return out
}

func (p *CallStateProjection) ActiveRoomIDs() []string {
	p.RLock()
	defer p.RUnlock()
	return slices.Sorted(p.participants.byRoom.Keys())
}

func (p *CallStateProjection) adminProjectionEstimate() (int64, int64, []ProjectionAdminMetric) {
	p.RLock()
	defer p.RUnlock()
	participants := int64(p.participants.Len())
	bytes := p.participants.EstimatedBytes()
	for row := range p.participants.All() {
		bytes += int64(len(row.roomID) + len(row.UserID) + len(row.CallID))
	}
	return participants, bytes, []ProjectionAdminMetric{
		{Name: "active_calls", Value: int64(len(p.activeCalls)), Bytes: 0},
		{Name: "active_rooms", Value: int64(p.participants.byRoom.Len()), Bytes: 0},
		{Name: "participants", Value: participants, Bytes: bytes},
	}
}
