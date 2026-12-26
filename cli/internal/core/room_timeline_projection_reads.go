package core

import (
	"slices"
	"sort"
	"strings"
	"time"
)

// RoomTimelineMessageHydrationState is the detached projection state needed to
// render one message in a public timeline response.
type RoomTimelineMessageHydrationState struct {
	DeletedAt          time.Time
	HasDeletedAt       bool
	ChannelEchoEventID string
	Pinned             bool
	HasUI              bool
}

// liveBadgePost checks only the retraction flag on the Badge scan path.
func (p *RoomTimelineProjection) liveBadgePost(message eventHandle) bool {
	p.RLock()
	defer p.RUnlock()
	index, ok := p.rowByEvent.get(message)
	return ok && p.entries[index-1].kind == timelineMessagePosted && !p.entries[index-1].explicitlyRetracted
}

// timelinePost is a copy of the metadata needed for notification decisions.
// Only event handles are shared across components.
type timelinePost struct {
	seq               uint64
	roomID, authorID  string
	thread            eventHandle
	source, retracted bool
}

func (p *RoomTimelineProjection) notificationPost(message eventHandle) (timelinePost, bool) {
	p.RLock()
	defer p.RUnlock()
	index, ok := p.rowByEvent.get(message)
	if !ok {
		return timelinePost{}, false
	}
	row := p.entries[index-1]
	if row.kind != timelineMessagePosted {
		return timelinePost{}, false
	}
	author := row.author
	if author == 0 {
		author = row.actor
	}
	post := timelinePost{seq: row.streamSeq, roomID: p.rooms.Resolve(row.room), authorID: p.users.Resolve(author), retracted: row.explicitlyRetracted, source: row.createdAt != 0 && row.echoOf == 0 && !row.flags.has(timelineImported)}
	if row.reply {
		post.thread = row.threadRoot
	}
	return post, true
}

// entryAtLocked reconstructs a detached read value; callers may return it
// after releasing the projection lock without another copy.
func (p *RoomTimelineProjection) entryAtLocked(idx int) *TimelineEntry {
	if idx < 0 || idx >= len(p.entries) {
		return nil
	}
	row := &p.entries[idx]
	var inThread eventHandle
	if row.reply {
		inThread = row.threadRoot
	}
	return &TimelineEntry{
		StreamSeq: row.streamSeq, EventID: p.eventIDs.Resolve(row.event), RoomID: p.rooms.Resolve(row.room),
		ActorID: p.users.Resolve(row.actor), MessageAuthorID: p.users.Resolve(row.author),
		CreatedAt: projectionTime(row.createdAt), EventType: row.kind.eventType(),
		ThreadRootEventID: p.eventIDs.Resolve(row.threadRoot),
		InThreadEventID:   p.eventIDs.Resolve(inThread),
		EchoOfEventID:     p.eventIDs.Resolve(row.echoOf),
		HistoricalImport:  row.flags.has(timelineImported),
		UIAttached:        row.flags.has(timelineUIAttached),
		UIRemoved:         row.flags.has(timelineUIRemoved),
	}
}

// threadStartedAfter tests the original root, so a new reply, edit, or
// channel echo cannot reveal a conversation that began before the cutoff.
func (p *RoomTimelineProjection) threadStartedAfter(roomID, rootID string, cutoff uint64) bool {
	p.RLock()
	defer p.RUnlock()
	return p.threadStartedAfterLocked(roomID, rootID, cutoff)
}

func (p *RoomTimelineProjection) threadStartedAfterLocked(roomID, rootID string, cutoff uint64) bool {
	idx, ok := p.rowIndexLocked(rootID)
	if !ok {
		return false
	}
	root := &p.entries[idx]
	return root.kind == timelineMessagePosted && !root.flags.has(timelineImported) && root.streamSeq > cutoff &&
		p.rooms.Resolve(root.room) == roomID
}

// matchesVisibility evaluates the same predicate as a timeline scan for a
// detached entry.
func (p *RoomTimelineProjection) matchesVisibility(entry *TimelineEntry, visible func(*TimelineEntry) bool) bool {
	p.RLock()
	defer p.RUnlock()
	return visible(entry)
}

// historyVisibleLocked is called by timeline predicates under the timeline
// read lock. A non-message row uses its own position in the room history.
func (p *RoomTimelineProjection) historyVisibleLocked(entry *TimelineEntry, cutoff uint64) bool {
	if cutoff == 0 {
		return true
	}
	if entry.StreamSeq <= cutoff {
		return false
	}
	return !entry.IsMessagePost() || p.threadStartedAfterLocked(entry.RoomID, entry.ThreadRootEventID, cutoff)
}

func (p *RoomTimelineProjection) entryByEventIDLocked(eventID string) (*TimelineEntry, bool) {
	idx, ok := p.rowIndexLocked(eventID)
	if !ok {
		return nil, false
	}
	entry := p.entryAtLocked(idx)
	return entry, entry != nil
}

// PinnedMessagesWithLatest returns active pins and the opaque latest-pin marker
// from one projection read boundary.
func (p *RoomTimelineProjection) PinnedMessagesWithLatest(roomID string) ([]PinnedMessageState, string) {
	p.RLock()
	defer p.RUnlock()
	pins := p.pinnedMessagesByRoom[roomID]
	out := make([]PinnedMessageState, 0, len(pins))
	for messageID, pin := range pins {
		if _, retracted := p.retractedFlags[messageID]; retracted {
			continue
		}
		out = append(out, pin)
	}
	slices.SortFunc(out, func(left, right PinnedMessageState) int {
		if right.PinSequence < left.PinSequence {
			return -1
		}
		if right.PinSequence > left.PinSequence {
			return 1
		}
		return strings.Compare(right.PinEventID, left.PinEventID)
	})
	return out, p.latestPinByRoom[roomID].PinEventID
}

// PinnedMessage returns one active pin association.
func (p *RoomTimelineProjection) PinnedMessage(roomID, messageEventID string) (PinnedMessageState, bool) {
	p.RLock()
	defer p.RUnlock()
	return p.pinnedMessageLocked(roomID, messageEventID)
}

// pinnedMessageLocked omits the pin of a message that was retracted or whose
// author's key was shredded.
func (p *RoomTimelineProjection) pinnedMessageLocked(roomID, messageEventID string) (PinnedMessageState, bool) {
	if _, retracted := p.retractedFlags[messageEventID]; retracted {
		return PinnedMessageState{}, false
	}
	pin, ok := p.pinnedMessagesByRoom[roomID][messageEventID]
	return pin, ok
}

// Get returns a single timeline entry by its envelope id, or
// (nil, false) if no such event has been projected.
func (p *RoomTimelineProjection) Get(eventID string) (*TimelineEntry, bool) {
	p.RLock()
	defer p.RUnlock()
	return p.entryByEventIDLocked(eventID)
}

// lastServerPostID is an internal cutoff. The post can be in a private room.
// Never expose its ID or timestamp in the read response or a live event.
func (p *RoomTimelineProjection) lastServerPostID() string {
	p.RLock()
	defer p.RUnlock()
	for _, row := range slices.Backward(p.entries) {
		if row.bodyIndex != 0 {
			return p.eventIDs.Resolve(row.event)
		}
	}
	return ""
}

// LastRoomMessageEntry returns the newest non-hidden ordinary post in a room,
// including thread replies that are intentionally absent from byRoom.
// Historical imports do not count as new room activity.
func (p *RoomTimelineProjection) LastRoomMessageEntry(roomID string) (*TimelineEntry, bool) {
	p.RLock()
	defer p.RUnlock()
	entryIndexes := p.messagePostsByRoom[roomID]
	for _, entryIndex := range slices.Backward(entryIndexes) {
		e := p.entryAtLocked(int(entryIndex))
		if !p.visibleEntryLocked(e, nil) || e.HistoricalImport {
			continue
		}
		return e, true
	}
	return nil, false
}

// LastPostedMessageTimes returns the creation times of the latest ordinary
// message and root message in commit order. It reads retained posting facts:
// edits, retractions, and hidden echoes do not change activity. Historical
// imports and threads that started at or before the membership cutoff are
// excluded. A non-nil visible predicate limits both times to
// readable threads. It runs under the timeline read lock and must not acquire
// another projection lock or call back into this projection. Zero means no
// qualifying post.
func (p *RoomTimelineProjection) LastPostedMessageTimes(roomID string, cutoff uint64, visible func(*TimelineEntry) bool) (time.Time, time.Time) {
	p.RLock()
	defer p.RUnlock()
	latest := func(indexes []uint32) time.Time {
		for _, index := range slices.Backward(indexes) {
			entry := p.entryAtLocked(int(index))
			if cutoff != 0 && entry.StreamSeq <= cutoff {
				break
			}
			if !entry.IsMessagePost() || entry.HistoricalImport || !p.historyVisibleLocked(entry, cutoff) {
				continue
			}
			if visible == nil || visible(entry) {
				return entry.CreatedAt
			}
		}
		return time.Time{}
	}
	return latest(p.messagePostsByRoom[roomID]), latest(p.byRoom[roomID])
}

// LatestRootPostAt returns the latest committed non-echo root message time for
// one actor in one room. The timestamp remains authoritative after edits or
// retractions so those actions cannot evade slow mode.
func (p *RoomTimelineProjection) LatestRootPostAt(roomID, actorID string) (time.Time, bool) {
	p.RLock()
	defer p.RUnlock()
	value, ok := p.latestRootPostAt[roomActorKey{roomID: roomID, actorID: actorID}]
	return value, ok && !value.IsZero()
}

// originalPostAt reads retained creation facts without hydrating a message.
// Deletion and edits do not change these facts; echoes and imports are excluded.
func (p *RoomTimelineProjection) originalPostAt(roomID, eventID, actorID string) (time.Time, bool) {
	p.RLock()
	defer p.RUnlock()
	idx, ok := p.rowIndexLocked(eventID)
	if !ok || actorID == "" {
		return time.Time{}, false
	}
	row := p.entries[idx]
	if row.kind != timelineMessagePosted || row.flags.has(timelineImported) || row.echoOf != 0 || p.rooms.Resolve(row.room) != roomID || p.users.Resolve(row.actor) != actorID {
		return time.Time{}, false
	}
	return projectionTime(row.createdAt), true
}

// EventRoomID returns the room of a timeline event of any kind. It copies no
// entry, so callers that need only the room can check many events cheaply.
func (p *RoomTimelineProjection) EventRoomID(eventID string) (string, bool) {
	p.RLock()
	defer p.RUnlock()
	row := p.rowLocked(eventID)
	if row == nil {
		return "", false
	}
	return p.rooms.Resolve(row.room), true
}

// inThreadEventIDLocked is TimelineEntry.InThreadEventID for row.
func (p *RoomTimelineProjection) inThreadEventIDLocked(row *timelineRow) string {
	if !row.reply {
		return ""
	}
	return p.eventIDs.Resolve(row.threadRoot)
}

func (p *RoomTimelineProjection) echoOriginalIDLocked(eventID string) string {
	row := p.rowLocked(eventID)
	if row == nil {
		return ""
	}
	return p.eventIDs.Resolve(row.echoOf)
}

// IsEcho reports whether eventID is a MessagePostedEvent echo.
func (p *RoomTimelineProjection) IsEcho(eventID string) bool {
	p.RLock()
	defer p.RUnlock()
	return p.echoOriginalIDLocked(eventID) != ""
}

// IsHiddenEcho reports whether an echo has been directly retracted from the
// room timeline.
func (p *RoomTimelineProjection) IsHiddenEcho(eventID string) bool {
	p.RLock()
	defer p.RUnlock()
	_, ok := p.hiddenEchoes[eventID]
	return ok
}

// ChannelEchoEventID returns the first visible echo event for an original
// thread reply, if one exists. Hidden/retracted echoes are ignored.
func (p *RoomTimelineProjection) ChannelEchoEventID(originalEventID string) (string, bool) {
	p.RLock()
	defer p.RUnlock()
	return p.channelEchoEventIDLocked(originalEventID, false)
}

func (p *RoomTimelineProjection) channelEchoEventIDLocked(originalEventID string, includeRetracted bool) (string, bool) {
	if originalEventID == "" {
		return "", false
	}
	for _, echoID := range p.echoLinks[originalEventID] {
		if echoID == "" {
			continue
		}
		if _, hidden := p.hiddenEchoes[echoID]; hidden {
			continue
		}
		if _, retracted := p.retractedFlags[echoID]; retracted && !includeRetracted {
			continue
		}
		if origID := p.echoOriginalIDLocked(echoID); origID != originalEventID {
			continue
		}
		return echoID, true
	}
	return "", false
}

// MessageHydrationState returns the timeline metadata needed to render one
// message. The detached result is captured under one projection read lock so
// deletion, channel-echo, and pin metadata come from the same projection
// moment. Echoes inherit the pin and UI state of their canonical thread reply.
func (p *RoomTimelineProjection) MessageHydrationState(eventID string) RoomTimelineMessageHydrationState {
	p.RLock()
	defer p.RUnlock()

	deletedAt, hasDeletedAt := p.messageTombstonedAtLocked(eventID)
	channelEchoEventID, _ := p.channelEchoEventIDLocked(eventID, false)
	canonicalEventID := eventID
	roomID := ""
	if row := p.rowLocked(eventID); row != nil {
		roomID = p.rooms.Resolve(row.room)
		if original := p.eventIDs.Resolve(row.echoOf); original != "" {
			canonicalEventID = original
		}
	}
	row := p.rowLocked(canonicalEventID)
	_, pinned := p.pinnedMessageLocked(roomID, canonicalEventID)
	return RoomTimelineMessageHydrationState{
		DeletedAt:          deletedAt,
		HasDeletedAt:       hasDeletedAt,
		ChannelEchoEventID: channelEchoEventID,
		Pinned:             pinned,
		HasUI:              row != nil && row.flags.has(timelineUIAttached) && !hasDeletedAt,
	}
}

// LinkedChannelEchoEventID returns the first non-hidden echo linked to an
// original reply, including a retracted echo that must render as a tombstone.
func (p *RoomTimelineProjection) LinkedChannelEchoEventID(originalEventID string) (string, bool) {
	p.RLock()
	defer p.RUnlock()
	return p.channelEchoEventIDLocked(originalEventID, true)
}

// entriesAfterLocked skips rows at or before the stream position. Room
// entries are appended in stream order, including during snapshot restore.
func (p *RoomTimelineProjection) entriesAfterLocked(roomID string, after uint64) []uint32 {
	entries := p.byRoom[roomID]
	if after == 0 {
		return entries
	}
	start := sort.Search(len(entries), func(i int) bool {
		return p.entries[entries[i]].streamSeq > after
	})
	return entries[start:]
}

// LastVisibleRoomEntry walks the room's timeline newest-first and
// returns the first entry that passes `visible`. Useful for
// "last root message", "last activity", and similar single-entry
// lookups that don't need to materialise a full slice. Returns
// (nil, false) if no entry matches.
func (p *RoomTimelineProjection) LastVisibleRoomEntry(
	roomID string,
	afterStreamSeq uint64,
	visible func(*TimelineEntry) bool,
) (*TimelineEntry, bool) {
	return p.lastVisibleRoomEntryThrough(roomID, afterStreamSeq, 0, visible)
}

// lastVisibleRoomEntryThrough limits the search to (after, through]. Zero
// means no upper bound. Seek past newer messages before checking visibility.
func (p *RoomTimelineProjection) lastVisibleRoomEntryThrough(roomID string, after, through uint64, visible func(*TimelineEntry) bool) (*TimelineEntry, bool) {
	p.RLock()
	defer p.RUnlock()
	entryIndexes := p.entriesAfterLocked(roomID, after)
	if through != 0 {
		end := sort.Search(len(entryIndexes), func(i int) bool {
			return p.entries[entryIndexes[i]].streamSeq > through
		})
		entryIndexes = entryIndexes[:end]
	}
	for _, entryIndex := range slices.Backward(entryIndexes) {
		e := p.entryAtLocked(int(entryIndex))
		if !p.visibleEntryLocked(e, visible) {
			continue
		}
		return e, true
	}
	return nil, false
}

// VisibleRoomTimeline walks the room's visible timeline newest-first, applying
// `visible` as an optional per-entry filter, and returns up to `limit` matching
// entries. `beforeStreamSeq > 0` excludes entries with stream seq >= that value
// (exclusive upper bound for pagination).
//
// Stops as soon as `limit` visible entries are accumulated — no full-slice
// materialisation. Caller may inspect more than `limit` entries when a custom
// visibility filter rejects some of them.
//
// Returns entries in newest-first order. Caller reverses to
// oldest-first if needed.
func (p *RoomTimelineProjection) VisibleRoomTimeline(
	roomID string,
	limit int,
	beforeStreamSeq, afterStreamSeq uint64,
	visible func(*TimelineEntry) bool,
) []*TimelineEntry {
	if limit <= 0 {
		return nil
	}
	p.RLock()
	defer p.RUnlock()
	entryIndexes := p.entriesAfterLocked(roomID, afterStreamSeq)
	out := make([]*TimelineEntry, 0, limit)
	for i := len(entryIndexes) - 1; i >= 0 && len(out) < limit; i-- {
		e := p.entryAtLocked(int(entryIndexes[i]))
		if beforeStreamSeq > 0 && e != nil && e.StreamSeq >= beforeStreamSeq {
			continue
		}
		if !p.visibleEntryLocked(e, visible) {
			continue
		}
		out = append(out, e)
	}
	return out
}

// VisibleRoomTimelineAfter walks the room's timeline oldest-first,
// applying `visible` as a per-entry filter, and returns up to `limit`
// matching entries with stream seq > afterStreamSeq. This is the
// forward-pagination counterpart to VisibleRoomTimeline.
func (p *RoomTimelineProjection) VisibleRoomTimelineAfter(
	roomID string,
	limit int,
	afterStreamSeq uint64,
	visible func(*TimelineEntry) bool,
) []*TimelineEntry {
	if limit <= 0 {
		return nil
	}
	p.RLock()
	defer p.RUnlock()
	entryIndexes := p.entriesAfterLocked(roomID, afterStreamSeq)
	out := make([]*TimelineEntry, 0, limit)
	for _, idx := range entryIndexes {
		e := p.entryAtLocked(int(idx))
		if !p.visibleEntryLocked(e, visible) {
			continue
		}
		out = append(out, e)
		if len(out) >= limit {
			break
		}
	}
	return out
}

// VisibleRoomTimelineAround returns a room-visible window centered on eventID
// in oldest-first order. It walks the visible room slice, so edits/reactions/
// assets/thread replies are not revisited when serving "jump to message" style
// reads.
func (p *RoomTimelineProjection) VisibleRoomTimelineAround(
	roomID string,
	eventID string,
	limit int,
	afterStreamSeq uint64,
	visible func(*TimelineEntry) bool,
) (entries []*TimelineEntry, targetIndex int, hasOlder bool, hasNewer bool, ok bool) {
	if limit <= 0 || eventID == "" {
		return nil, 0, false, false, false
	}
	p.RLock()
	defer p.RUnlock()
	roomEntries := p.entriesAfterLocked(roomID, afterStreamSeq)
	targetVisibleIndex := -1
	visibleCount := 0
	for _, idx := range roomEntries {
		entry := p.entryAtLocked(int(idx))
		if !p.visibleEntryLocked(entry, visible) {
			continue
		}
		if entry.EventID == eventID {
			targetVisibleIndex = visibleCount
		}
		visibleCount++
	}
	if targetVisibleIndex == -1 {
		return nil, 0, false, false, false
	}

	start := max(targetVisibleIndex-(limit-1)/2, 0)
	end := start + limit
	if end > visibleCount {
		end = visibleCount
		start = max(end-limit, 0)
	}

	out := make([]*TimelineEntry, 0, end-start)
	visibleIndex := 0
	for _, idx := range roomEntries {
		entry := p.entryAtLocked(int(idx))
		if !p.visibleEntryLocked(entry, visible) {
			continue
		}
		if visibleIndex >= start && visibleIndex < end {
			out = append(out, entry)
		}
		visibleIndex++
		if visibleIndex >= end {
			break
		}
	}
	return out, targetVisibleIndex - start, start > 0, end < visibleCount, true
}

func (p *RoomTimelineProjection) visibleEntryLocked(entry *TimelineEntry, visible func(*TimelineEntry) bool) bool {
	if entry == nil {
		return false
	}
	_, hidden := p.hiddenEchoes[entry.EventID]
	return !hidden && (visible == nil || visible(entry))
}
