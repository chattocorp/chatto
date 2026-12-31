package core

import "time"

func (p *RoomTimelineProjection) applyUserKeyShreddedLocked(userID string, at time.Time) {
	p.revokeBodiesLocked(userID, at, time.Time{})
}

func (p *RoomTimelineProjection) revokeBodiesLocked(userID string, at, until time.Time) {
	if userID == "" {
		return
	}
	p.shreddedUsers[userID] = struct{}{}
	if !at.IsZero() {
		if existing, ok := p.shreddedAt[userID]; !ok || at.Before(existing) {
			p.shreddedAt[userID] = at
		}
		at = p.shreddedAt[userID]
	}
	user, known := p.users.Lookup(userID)
	if !known {
		return
	}
	// Compare row handles directly. Materializing a TimelineEntry for every
	// row made each shredding fact allocate in proportion to the timeline.
	for idx := range p.entries {
		row := &p.entries[idx]
		if row.kind != timelineMessagePosted {
			continue
		}
		// The message author falls back to the actor, as in
		// timelineEntryMessageAuthorID.
		author := row.author
		if author == 0 {
			author = row.actor
		}
		if author != user {
			continue
		}
		if mapped, ok := p.rowByEvent.get(row.event); !ok || int(mapped) != idx+1 {
			continue
		}
		eventID := p.eventIDs.Resolve(row.event)
		// Only a version still active at revocation can inherit this deadline.
		if state, ok := p.bodyStateLocked(eventID); ok && state.active() && !until.IsZero() {
			p.retainBodyLocked(p.bodyEventIDs.String(state.currentEventID), until)
		}
		p.tombstoneShreddedMessageLocked(eventID, at)
	}
}

func (p *RoomTimelineProjection) tombstoneShreddedMessageLocked(eventID string, at time.Time) {
	p.clearCurrentBodyLocked(eventID)
	p.retractedFlags[eventID] = struct{}{}
	p.setTombstonedAtLocked(eventID, at)
	p.removeAttachmentMessageLocked(eventID)
}

func (p *RoomTimelineProjection) setTombstonedAtLocked(eventID string, at time.Time) {
	if eventID == "" || at.IsZero() {
		return
	}
	if existing, ok := p.tombstonedAt[eventID]; !ok || at.Before(existing) {
		p.tombstonedAt[eventID] = at
	}
}

// ObsoleteBodyEventSeqs returns body event sequences that can be securely
// deleted without losing the current body. For retracted messages, every body
// event is obsolete. For active messages, every non-current body event is
// obsolete.
func (p *RoomTimelineProjection) ObsoleteBodyEventSeqs(eventID string) []uint64 {
	p.RLock()
	defer p.RUnlock()
	if eventID == "" {
		return nil
	}
	state, ok := p.bodyStateLocked(eventID)
	if !ok {
		return nil
	}
	return p.appendObsoleteBodySequencesLocked(nil, eventID, p.bodyHistoryLocked(eventID), state.currentSequence)
}

func (p *RoomTimelineProjection) appendObsoleteBodySequencesLocked(dst []uint64, eventID string, history []uint64, current uint64) []uint64 {
	_, retracted := p.retractedFlags[eventID]
	_, hidden := p.hiddenEchoes[eventID]
	if retracted || hidden {
		return appendBodySequences(dst, history, current)
	}
	return append(dst, history...)
}

// AllObsoleteBodyEventSeqs returns every projected MessageBodyEvent seq
// whose payload is no longer needed for the current message state.
func (p *RoomTimelineProjection) AllObsoleteBodyEventSeqs() []uint64 {
	p.RLock()
	defer p.RUnlock()
	var out []uint64
	// Superseded versions are already sparse. Look up only messages whose
	// last version is also obsolete. A hidden echo can later be retracted.
	for _, history := range p.bodyHistory {
		out = append(out, history...)
	}
	for _, history := range p.orphanBodyHistory {
		out = append(out, history...)
	}
	for id := range p.retractedFlags {
		if state, ok := p.bodyStateLocked(id); ok {
			out = append(out, state.currentSequence)
		}
	}
	for id := range p.hiddenEchoes {
		if _, retracted := p.retractedFlags[id]; retracted {
			continue
		}
		if state, ok := p.bodyStateLocked(id); ok {
			out = append(out, state.currentSequence)
		}
	}
	return out
}

func (p *RoomTimelineProjection) MessageTombstoned(eventID string) bool {
	p.RLock()
	defer p.RUnlock()
	_, ok := p.retractedFlags[eventID]
	return ok
}

func (p *RoomTimelineProjection) messageTombstonedAtLocked(eventID string) (time.Time, bool) {
	if at, ok := p.tombstonedAt[eventID]; ok {
		return at, true
	}
	if origID := p.echoOriginalIDLocked(eventID); origID != "" {
		at, ok := p.tombstonedAt[origID]
		return at, ok
	}
	return time.Time{}, false
}

// LinkedEventIDs returns related timeline IDs for physical legacy-body cleanup.
// Content edits must resolve the original instead of writing to these IDs.
func (p *RoomTimelineProjection) LinkedEventIDs(eventID string) []string {
	p.RLock()
	defer p.RUnlock()
	if eventID == "" {
		return nil
	}
	linked := make([]string, 0, 2)

	// Forward: echoes pointing at this event.
	for _, echoID := range p.echoLinks[eventID] {
		if echoID != eventID {
			linked = append(linked, echoID)
		}
	}

	// Backward: if this event IS an echo, include the original.
	if entry, ok := p.entryByEventIDLocked(eventID); ok {
		if origID := entry.EchoOfEventID; origID != "" && origID != eventID {
			linked = append(linked, origID)
			// Also include any sibling echoes of the same original
			// (rare, but possible if "also send to channel" was
			// invoked twice — keep semantics consistent).
			for _, siblingID := range p.echoLinks[origID] {
				if siblingID != eventID && siblingID != origID {
					linked = append(linked, siblingID)
				}
			}
		}
	}
	return linked
}
