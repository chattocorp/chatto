package core

import "slices"

type projectedRoomAttachmentMessage struct {
	Entry              *TimelineEntry
	BodyMessageEventID string
	BodySequence       uint64
	BodyEventID        string
	BodyAuthorID       string
	AttachmentCount    int
}

// TimelineBodyReference identifies one active MessageBodyEvent in EVT. The
// reference is detached from projection state and contains no message payload.
type TimelineBodyReference struct {
	MessageEventID  string
	BodyEventID     string
	RoomID          string
	AuthorID        string
	StreamSeq       uint64
	AttachmentCount int
}

// timelineBodyState is the current body reference of one message. It contains
// no Go pointers; currentEventID locates the body event ID in bodyEventIDs.
type timelineBodyState struct {
	currentSequence uint64
	currentEventID  idLocation
	author          userHandle // index into the shared user table
	// flags holds the active flag in its top bit and the current attachment
	// count in the other bits.
	flags uint32
}

const (
	timelineBodyActive = 1 << 31
	// timelineBodyMaxAttachments is the largest attachment count that flags
	// can hold.
	timelineBodyMaxAttachments = timelineBodyActive - 1
)

// active reports whether the body is the message's current visible content.
func (s timelineBodyState) active() bool { return s.flags&timelineBodyActive != 0 }

// attachmentCount returns the current attachment count.
func (s timelineBodyState) attachmentCount() uint32 { return s.flags & timelineBodyMaxAttachments }

func (p *RoomTimelineProjection) bodyIndexLocked(eventID string) uint32 {
	if row := p.rowLocked(eventID); row != nil {
		return row.bodyIndex
	}
	return 0
}

// bodyStateLocked resolves a message's body through its existing event index.
// The fallback retains body facts that precede their MessagePosted fact.
func (p *RoomTimelineProjection) bodyStateLocked(eventID string) (timelineBodyState, bool) {
	if bodyIndex := p.bodyIndexLocked(eventID); bodyIndex != 0 {
		state := p.bodyStates[bodyIndex-1]
		return state, state.currentSequence != 0
	}
	state, ok := p.orphanBodyStates[eventID]
	return state, ok
}

func (p *RoomTimelineProjection) putBodyStateLocked(eventID string, state timelineBodyState) {
	if bodyIndex := p.bodyIndexLocked(eventID); bodyIndex != 0 {
		p.bodyStates[bodyIndex-1] = state
		return
	}
	p.orphanBodyStates[eventID] = state
}

func (p *RoomTimelineProjection) bodyHistoryLocked(eventID string) []uint64 {
	if bodyIndex := p.bodyIndexLocked(eventID); bodyIndex != 0 {
		return p.bodyHistory[bodyIndex]
	}
	return p.orphanBodyHistory[eventID]
}

func (p *RoomTimelineProjection) putBodyHistoryLocked(eventID string, history []uint64) {
	if len(history) == 0 {
		return
	}
	if bodyIndex := p.bodyIndexLocked(eventID); bodyIndex != 0 {
		if p.bodyHistory == nil {
			p.bodyHistory = make(map[uint32][]uint64)
		}
		p.bodyHistory[bodyIndex] = history
		return
	}
	if p.orphanBodyHistory == nil {
		p.orphanBodyHistory = make(map[string][]uint64)
	}
	p.orphanBodyHistory[eventID] = history
}

func (p *RoomTimelineProjection) setCurrentBodyLocked(eventID, bodyEventID, authorID string, attachmentCount int, sequence uint64) {
	state, exists := p.bodyStateLocked(eventID)
	if exists {
		p.putBodyHistoryLocked(eventID, append(p.bodyHistoryLocked(eventID), state.currentSequence))
	}
	state.currentSequence = sequence
	state.currentEventID = p.bodyEventIDs.Add(bodyEventID)
	state.author = p.users.Intern(authorID)
	state.flags = timelineBodyActive | uint32(min(max(attachmentCount, 0), timelineBodyMaxAttachments))
	p.putBodyStateLocked(eventID, state)
}

func (p *RoomTimelineProjection) clearCurrentBodyLocked(eventID string) {
	state, exists := p.bodyStateLocked(eventID)
	if !exists {
		return
	}
	state.flags = 0
	p.putBodyStateLocked(eventID, state)
}

// LatestBodyReference returns the current MessageBodyEvent reference for a
// message, or a zero reference plus retracted=true after retraction.
//
// Echo references identify the original content owner, not the echo's
// physical body history. Unknown messages return a zero reference and ok=false.
// Invalid links return a zero reference without reporting a deletion.
//
// O(1): it consults indexes that Apply keeps in lockstep with byRoom.
func (p *RoomTimelineProjection) LatestBodyReference(eventID string) (reference TimelineBodyReference, retracted bool, ok bool) {
	p.RLock()
	defer p.RUnlock()
	return p.latestBodyReferenceLocked(eventID)
}

// ContentEventID resolves a visible message to the owner of its content.
// Echo links must point directly to a thread reply in the same room.
func (p *RoomTimelineProjection) ContentEventID(eventID string) (string, bool) {
	p.RLock()
	defer p.RUnlock()
	row := p.contentRowLocked(eventID)
	if row == nil {
		return "", false
	}
	return p.eventIDs.Resolve(row.event), true
}

// contentRowLocked returns the row that owns a visible message's content, or
// nil. Echo links must point directly to a thread reply in the same room. Like
// rowLocked, it copies no entry.
func (p *RoomTimelineProjection) contentRowLocked(eventID string) *timelineRow {
	row := p.rowLocked(eventID)
	if row == nil || row.kind != timelineMessagePosted {
		return nil
	}
	if _, hidden := p.hiddenEchoes[eventID]; hidden {
		return nil
	}
	echoOf := p.eventIDs.Resolve(row.echoOf)
	if echoOf == "" {
		return row
	}
	original := p.rowLocked(echoOf)
	if original == nil || original.kind != timelineMessagePosted || p.eventIDs.Resolve(original.echoOf) != "" ||
		p.inThreadEventIDLocked(original) == "" || p.rooms.Resolve(original.room) != p.rooms.Resolve(row.room) ||
		p.inThreadEventIDLocked(original) != p.eventIDs.Resolve(row.threadRoot) {
		return nil
	}
	return original
}

func (p *RoomTimelineProjection) latestBodyReferenceLocked(eventID string) (TimelineBodyReference, bool, bool) {
	visible := p.rowLocked(eventID)
	if visible == nil || visible.kind != timelineMessagePosted {
		return TimelineBodyReference{}, false, false
	}
	if _, hidden := p.hiddenEchoes[eventID]; hidden {
		return TimelineBodyReference{}, true, true
	}
	if _, retracted := p.retractedFlags[eventID]; retracted {
		return TimelineBodyReference{}, true, true
	}
	row := p.contentRowLocked(eventID)
	if row == nil {
		return TimelineBodyReference{}, false, true
	}
	contentEventID := p.eventIDs.Resolve(row.event)
	if _, retracted := p.retractedFlags[contentEventID]; retracted {
		return TimelineBodyReference{}, true, true
	}
	if state, has := p.bodyStateLocked(contentEventID); has && state.active() {
		return TimelineBodyReference{
			MessageEventID: contentEventID, BodyEventID: p.bodyEventIDs.String(state.currentEventID), RoomID: p.rooms.Resolve(row.room),
			AuthorID: p.users.Resolve(state.author), StreamSeq: state.currentSequence, AttachmentCount: int(state.attachmentCount()),
		}, false, true
	}
	return TimelineBodyReference{}, false, true
}

// BodyReferenceCurrent reports whether a detached active body reference still
// represents the current visible message body.
func (p *RoomTimelineProjection) BodyReferenceCurrent(reference TimelineBodyReference) bool {
	current, retracted, ok := p.LatestBodyReference(reference.MessageEventID)
	return ok && !retracted && current == reference
}

// CurrentRoomAttachmentMessages returns current, visible messages whose latest
// body references attachments. Results are newest message first.
func (p *RoomTimelineProjection) CurrentRoomAttachmentMessages(roomID string) []projectedRoomAttachmentMessage {
	p.RLock()
	defer p.RUnlock()

	ids := p.attachmentMessageIDsByRoom[roomID]
	if len(ids) == 0 {
		return nil
	}

	out := make([]projectedRoomAttachmentMessage, 0, len(ids))
	for _, eventID := range slices.Backward(ids) {
		reference, retracted, _ := p.latestBodyReferenceLocked(eventID)
		if retracted || reference.StreamSeq == 0 || reference.AttachmentCount == 0 {
			continue
		}

		entry, _ := p.entryByEventIDLocked(eventID)
		out = append(out, projectedRoomAttachmentMessage{
			Entry:              entry,
			BodyMessageEventID: reference.MessageEventID,
			BodySequence:       reference.StreamSeq,
			BodyEventID:        reference.BodyEventID,
			BodyAuthorID:       reference.AuthorID,
			AttachmentCount:    reference.AttachmentCount,
		})
	}
	return out
}

func (p *RoomTimelineProjection) refreshAttachmentMessageLocked(roomID, eventID string) {
	if roomID == "" || eventID == "" {
		return
	}
	reference, retracted, _ := p.latestBodyReferenceLocked(eventID)
	if retracted || reference.StreamSeq == 0 || reference.AttachmentCount == 0 {
		p.removeAttachmentMessageLocked(eventID)
		return
	}
	row := p.rowLocked(eventID)
	if row == nil {
		return
	}
	if existingRoom := p.attachmentMessageRoom[eventID]; existingRoom != "" {
		if existingRoom == roomID {
			return
		}
		p.removeAttachmentMessageLocked(eventID)
	}

	ids := p.attachmentMessageIDsByRoom[roomID]
	insertAt := len(ids)
	// New posts append. An edit can add attachments to an older post.
	if len(ids) > 0 {
		last := p.rowLocked(ids[len(ids)-1])
		if last == nil || last.streamSeq > row.streamSeq {
			insertAt = slices.IndexFunc(ids, func(id string) bool {
				existing := p.rowLocked(id)
				return existing == nil || existing.streamSeq > row.streamSeq
			})
		}
	}
	p.attachmentMessageIDsByRoom[roomID] = slices.Insert(ids, insertAt, eventID)
	p.attachmentMessageRoom[eventID] = roomID
}

func (p *RoomTimelineProjection) removeAttachmentMessageLocked(eventID string) {
	roomID := p.attachmentMessageRoom[eventID]
	if roomID == "" {
		return
	}
	ids := p.attachmentMessageIDsByRoom[roomID]
	if i := slices.Index(ids, eventID); i >= 0 {
		ids = slices.Delete(ids, i, i+1)
	}
	if len(ids) == 0 {
		delete(p.attachmentMessageIDsByRoom, roomID)
	} else {
		p.attachmentMessageIDsByRoom[roomID] = ids
	}
	delete(p.attachmentMessageRoom, eventID)
}

// BodyEventSeqs returns all projected MessageBodyEvent stream sequences for
// a message and identifies the most recently observed body sequence. A
// retracted or hidden message retains this history for secure deletion.
func (p *RoomTimelineProjection) BodyEventSeqs(eventID string) (seqs []uint64, current uint64, ok bool) {
	p.RLock()
	defer p.RUnlock()
	if eventID == "" {
		return nil, 0, false
	}
	if _, exists := p.rowIndexLocked(eventID); !exists {
		return nil, 0, false
	}
	state, hasBodyState := p.bodyStateLocked(eventID)
	if !hasBodyState {
		return nil, 0, true
	}
	history := p.bodyHistoryLocked(eventID)
	seqs = make([]uint64, 0, len(history)+1)
	seqs = appendBodySequences(seqs, history, state.currentSequence)
	return seqs, state.currentSequence, true
}

func appendBodySequences(dst, history []uint64, current uint64) []uint64 {
	dst = append(dst, history...)
	return append(dst, current)
}
