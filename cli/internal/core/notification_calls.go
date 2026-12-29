package core

import (
	"context"
	"errors"
	"slices"
	"time"

	"github.com/chattocorp/chatto/cli/internal/evtstream"
	evtv1 "github.com/chattocorp/chatto/cli/internal/pb/chatto/core/evt/v1"
	notificationv1 "github.com/chattocorp/chatto/cli/internal/pb/chatto/core/notification/v1"
	"google.golang.org/protobuf/proto"
)

func callNotificationSubjects() []string {
	return []string{
		evtstream.RoomEventTypeFilter(evtstream.EventCallStarted),
		evtstream.RoomEventTypeFilter(evtstream.EventCallParticipantJoined),
		evtstream.RoomEventTypeFilter(evtstream.EventCallEnded),
	}
}

func incomingCallSignal(roomID, callID string) *notificationv1.NotificationSignal {
	return &notificationv1.NotificationSignal{Kind: &notificationv1.NotificationSignal_IncomingCall{
		IncomingCall: &notificationv1.IncomingCall{RoomId: roomID, CallId: callID},
	}}
}

// callAudienceMember checks the user's current membership, its start sequence,
// and call admission. The caller owns the content-view read barrier.
func (s *notificationDecisionSnapshot) callAudienceMember(userID, roomID string, sequence uint64) bool {
	if active := s.activeUser(userID); !active || !s.membershipExists(userID, roomID) {
		return false
	}
	return !s.predatesMembership(userID, roomID, sequence) &&
		s.roomPermissionAllowed(userID, roomID, s.groups.Groups.GroupForRoom(roomID), PermCallJoin)
}

func (m *NotificationMaterializer) processCall(ctx context.Context, source *evtv1.Event) error {
	if err := m.decisions.Projector().WaitForCurrent(ctx); err != nil {
		return err
	}
	roomID := roomIDOfEvent(source)
	if started := source.GetVoiceCallStarted(); started != nil {
		call, ok := m.core.callModel.activeCall(roomID)
		if !ok || call.CallID != started.GetCallId() || call.Source != evtv1.CallParticipantEventSource_CALL_PARTICIPANT_EVENT_SOURCE_USER {
			return nil
		}
		return m.materializeCall(ctx, source, roomID, call)
	}
	recipientID := ""
	callID := source.GetVoiceCallEnded().GetCallId()
	if joined := source.GetVoiceCallParticipantJoined(); joined != nil {
		recipientID = source.GetActorId()
		callID = joined.GetCallId()
	}
	if callID == "" {
		return nil
	}
	occurrences := m.core.notificationOccurrences
	if err := occurrences.projection.Projector().WaitForCurrent(ctx); err != nil {
		return err
	}
	rows := occurrences.projection.Projection().callOccurrences(roomID, callID, recipientID, occurrences.now())
	_, err := occurrences.deleteOccurrences(ctx, rows)
	return err
}

// callOccurrences reads only the active generation. An empty recipient selects
// all remaining alerts when the call ends.
func (p *NotificationProjection) callOccurrences(roomID, callID, recipientID string, now time.Time) []*notificationv1.NotificationOccurrence {
	p.RLock()
	defer p.RUnlock()
	var matches []*notificationv1.NotificationOccurrence
	for row := range p.rows.byCall.Find(callID) {
		if row.expiresAt <= saturatedUnixNano(now) || (recipientID != "" && p.rows.ids.Resolve(row.recipient) != recipientID) {
			continue
		}
		if row.full.GetSignal().GetIncomingCall().GetRoomId() == roomID {
			matches = append(matches, p.rows.occurrence(row))
		}
	}
	return matches
}

func (m *NotificationMaterializer) materializeCall(ctx context.Context, source *evtv1.Event, roomID string, call CallSession) error {
	decisions, err := m.readAt(ctx, time.Now()).callDecisions(source.GetActorId(), roomID, call)
	if err != nil || len(decisions) == 0 {
		return err
	}
	candidates := make(map[string]bool, len(decisions))
	for _, d := range decisions {
		candidates[d.recipientID] = true
	}
	if err := m.core.excludeAnsweredCallRecipients(ctx, roomID, call.CallID, call.StartSequence, candidates); err != nil {
		return err
	}
	decisions = slices.DeleteFunc(decisions, func(d notificationRecipientDecision) bool { return !candidates[d.recipientID] })
	inputs := newNotificationOccurrenceInputs(source, decisions)
	for i := range inputs {
		inputs[i].SourceStreamSequence = call.StartSequence
	}
	return m.core.notificationOccurrences.CreateMany(ctx, inputs)
}

func (read notificationRead) callDecisions(actorID, roomID string, call CallSession) ([]notificationRecipientDecision, error) {
	var ids []string
	if err := read(func(s *notificationDecisionSnapshot) {
		ids = s.roomCandidates(roomID)
	}); err != nil {
		return nil, err
	}
	slices.Sort(ids)
	ids = slices.Compact(ids)
	signal := incomingCallSignal(roomID, call.CallID)
	var decisions []notificationRecipientDecision
	err := read.batches(len(ids), func(s *notificationDecisionSnapshot, start, end int) {
		active, ok := s.calls.ActiveCall(roomID)
		if !ok || active.CallID != call.CallID || active.StartSequence != call.StartSequence {
			decisions = nil
			return
		}
		kind, ok := s.roomKind(roomID)
		if !ok {
			return
		}
		for _, id := range ids[start:end] {
			mode := s.effectiveNotificationMode(id, roomID, kind, signal)
			if id == actorID || !notificationModeProducesOccurrence(mode) || !s.callAudienceMember(id, roomID, call.StartSequence) {
				continue
			}
			decisions = append(decisions, notificationRecipientDecision{recipientID: id, signal: signal, mode: mode})
		}
	})
	if err != nil {
		return nil, err
	}
	return decisions, nil
}

// callVisible rechecks call generation, membership and admission on reads and
// immediately before push. The caller holds the content-view read boundary.
func (m *NotificationOccurrenceModel) callVisible(ctx context.Context, recipientID string, call *notificationv1.IncomingCall) (bool, error) {
	if active, ok := m.core.callModel.activeCall(call.GetRoomId()); !ok || active.CallID != call.GetCallId() {
		return false, nil
	}
	_, kind, err := m.core.authorization.requireRoomMemberInView(ctx, recipientID, call.GetRoomId())
	if errors.Is(err, ErrNotRoomMember) || errors.Is(err, ErrNotFound) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return m.core.authorization.resolver.HasRoomPermission(ctx, recipientID, kind, call.GetRoomId(), PermCallJoin)
}

// excludeAnsweredCallRecipients checks the existing room join events once per
// fanout. A single-recipient push can stop at that recipient's first join.
// Only pending recipients are held in memory, for the duration of this read.
func (c *ChattoCore) excludeAnsweredCallRecipients(ctx context.Context, roomID, callID string, startSequence uint64, candidates map[string]bool) error {
	active, ok := c.callModel.activeCall(roomID)
	if !ok || active.CallID != callID || active.StartSequence == 0 || active.StartSequence != startSequence {
		clear(candidates)
		return nil
	}
	subject := evtstream.RoomAggregate(roomID).Subject(evtstream.EventCallParticipantJoined)
	after := active.StartSequence
	for len(candidates) > 0 {
		page, err := c.EventPublisher.SubjectRecordsAfterPage(ctx, subject, after, 128, 1<<20)
		if err != nil {
			return err
		}
		for _, record := range page.Records {
			var event evtv1.Event
			if err := proto.Unmarshal(record.Data, &event); err != nil {
				return err
			}
			// Older join events without a call ID apply to the active call.
			if join := event.GetVoiceCallParticipantJoined(); join != nil && (join.GetCallId() == callID || join.GetCallId() == "") {
				delete(candidates, event.GetActorId())
				if len(candidates) == 0 {
					return nil
				}
			}
		}
		if !page.More {
			break
		}
		if page.LastSequence <= after {
			return errors.New("call join history did not advance")
		}
		after = page.LastSequence
	}
	return nil
}
