package core

import (
	"time"

	"github.com/chattocorp/chatto/cli/internal/evtstream"
	evtv1 "github.com/chattocorp/chatto/cli/internal/pb/chatto/core/evt/v1"
	"github.com/chattocorp/chatto/pkg/events"
)

// RoomTimelineProjection holds the visible append-only event log per room.
//
// It consumes the full evt.room.> firehose, but only room-visible events land
// in the owning room's timeline slice. Folded state such as edits, retractions,
// thread replies, reactions, and asset-processing events is maintained through
// focused derived indexes or sibling projections rather than bloating the room
// timeline readers walk on every page load.
type RoomTimelineProjection struct {
	events.MemoryProjection
	// eventIDs interns the event IDs that rows and message references use. The
	// ServerContentView shares one table with the thread and reaction
	// components; a standalone projection owns a private table. It does not
	// change after construction.
	eventIDs       *eventIDTable
	sharedEventIDs bool
	roomTimelineState
}

// roomTimelineState is the snapshot-restorable state of a
// RoomTimelineProjection. Restore builds a new value and replaces the complete
// state at once.
type roomTimelineState struct {
	retainedBodies     map[string]time.Time
	nextRetentionSweep time.Time
	entries            []timelineRow
	// rowByEvent maps an eventIDs handle to its one-based row index.
	rowByEvent handleSlice[uint32]
	// rooms and users intern the room and user IDs of rows and body states.
	rooms projectionIDTable[roomIDKind]
	users projectionIDTable[userIDKind]
	// byRoom and messagePostsByRoom hold row indexes in stream order.
	byRoom             map[string][]uint32
	messagePostsByRoom map[string][]uint32
	// latestRootPostAt retains the newest committed non-echo root post
	// timestamp per room and actor. Slow mode reads this O(1) index; edits and
	// retractions intentionally do not change it.
	latestRootPostAt map[roomActorKey]time.Time
	replayGuard      projectionReplayGuard
	// bodyStates is a dense array addressed by message rows. Only bodies that
	// arrive before their post need an event-ID map until that post is indexed.
	// Complete encrypted bodies remain in EVT.
	bodyStates       []timelineBodyState
	orphanBodyStates map[string]timelineBodyState
	// bodyEventIDs stores the body event IDs that body states locate. Replaced
	// body IDs stay in the arena until a snapshot restore rebuilds it; edits
	// are rare enough that this costs less than per-ID string headers.
	bodyEventIDs *idArena
	// Superseded body sequences exist only after a second body event. Orphan history
	// moves to the dense body's one-based index when its post arrives.
	bodyHistory       map[uint32][]uint64
	orphanBodyHistory map[string][]uint64
	retractedFlags    map[string]struct{}
	// tombstonedAt records when message content first became unavailable
	// through a durable retraction or user key-shred fact. It deliberately does
	// not cover missing/corrupt body payloads so clients can distinguish those
	// states from deletions.
	tombstonedAt map[string]time.Time
	shreddedAt   map[string]time.Time
	// attachmentMessageIDsByRoom tracks messages whose current body contains
	// attachment/asset references. It lets room file reads page over current
	// file-bearing messages instead of decrypting every message body in a room.
	attachmentMessageIDsByRoom map[string][]string
	// The reverse lookup skips a room scan for messages without attachments.
	attachmentMessageRoom map[string]string
	// echoLinks maps an original message's event_id to the event_ids
	// of any echoes pointing at it. Maintained as MessagePostedEvents
	// with EchoOfEventId arrive. Content reads resolve the original;
	// physical body history remains separate for legacy secure deletion.
	echoLinks map[string][]string
	// hiddenEchoes tracks echo MessagePostedEvents that were directly
	// retracted. A direct echo retract removes the room-timeline copy
	// without deleting the original thread reply's content.
	hiddenEchoes         map[string]struct{}
	shreddedUsers        map[string]struct{}
	pinnedMessagesByRoom map[string]map[string]PinnedMessageState
	latestPinByRoom      map[string]latestRoomPinState
}

type latestRoomPinState struct {
	PinEventID  string
	PinSequence uint64
}

type roomActorKey struct {
	roomID  string
	actorID string
}

// TimelineEntry is a detached read reference for one projected room event.
// It carries values needed to select, authorize, order, and validate EVT
// hydration. The projection retains timelineRow values; complete event
// payloads remain in EVT.
type TimelineEntry struct {
	StreamSeq             uint64
	EventID               string
	RoomID                string
	ActorID               string
	MessageAuthorID       string
	CreatedAt             time.Time
	EventType             string
	ThreadRootEventID     string
	InThreadEventID       string
	EchoOfEventID         string
	HistoricalImport      bool
	UIAttached, UIRemoved bool
}

type timelineFlags uint8

const (
	timelineImported timelineFlags = 1 << iota
	timelineUIAttached
	timelineUIRemoved
)

func (f timelineFlags) has(bit timelineFlags) bool { return f&bit != 0 }

func postFlags(imported, attached, removed bool) timelineFlags {
	var f timelineFlags
	if imported {
		f |= timelineImported
	}
	if removed {
		f |= timelineUIRemoved
	} else if attached {
		f |= timelineUIAttached
	}
	return f
}

// timelineRow stores only projection-owned data. Public reads reconstruct a
// detached TimelineEntry; room and user names are shared across all rows.
//
// The row contains no Go pointers, so the garbage collector does not scan the
// entries slice.
type timelineRow struct {
	streamSeq uint64
	// createdAt is the event's compact creation time (see projectionTime).
	createdAt int64
	// event, threadRoot, and echoOf are eventIDs handles; zero means no
	// reference. A reference can name an event that has no row.
	event      eventHandle
	threadRoot eventHandle
	echoOf     eventHandle
	room       roomHandle
	actor      userHandle
	author     userHandle
	bodyIndex  uint32 // one-based index into bodyStates; zero for non-posts
	kind       timelineEventKind
	// reply marks a thread reply. Its in-thread reference is threadRoot.
	reply bool

	flags timelineFlags
	// Only a MessageRetracted fact after this post suppresses Badge attention.
	explicitlyRetracted bool
}

type timelineEventKind uint8

const (
	timelineUnknown timelineEventKind = iota
	timelineMessagePosted
	timelineRoomCreated
	timelineRoomUpdated
	timelineRoomDeleted
	timelineRoomArchived
	timelineRoomUnarchived
	timelineRoomThreadingModeChanged
	timelineUserJoinedRoom
	timelineUserLeftRoom
	timelineCallStarted
	timelineCallEnded
	// Hydration verifies the original EVT subject and actor before the
	// public mapper turns standalone removals into ordinary leave events.
	timelineRoomMemberRemoved
	timelineRoomInvitationCreated
)

func timelineKind(eventType string) timelineEventKind {
	switch eventType {
	case evtstream.EventMessagePosted:
		return timelineMessagePosted
	case evtstream.EventRoomCreated:
		return timelineRoomCreated
	case evtstream.EventRoomUpdated:
		return timelineRoomUpdated
	case evtstream.EventRoomDeleted:
		return timelineRoomDeleted
	case evtstream.EventRoomArchived:
		return timelineRoomArchived
	case evtstream.EventRoomUnarchived:
		return timelineRoomUnarchived
	case evtstream.EventRoomThreadingModeChanged:
		return timelineRoomThreadingModeChanged
	case evtstream.EventUserJoinedRoom:
		return timelineUserJoinedRoom
	case evtstream.EventRoomInvitationCreated:
		return timelineRoomInvitationCreated
	case evtstream.EventUserLeftRoom:
		return timelineUserLeftRoom
	case evtstream.EventRoomMemberRemoved:
		return timelineRoomMemberRemoved
	case evtstream.EventCallStarted:
		return timelineCallStarted
	case evtstream.EventCallEnded:
		return timelineCallEnded
	default:
		return timelineUnknown
	}
}

func (k timelineEventKind) eventType() string {
	switch k {
	case timelineMessagePosted:
		return evtstream.EventMessagePosted
	case timelineRoomCreated:
		return evtstream.EventRoomCreated
	case timelineRoomUpdated:
		return evtstream.EventRoomUpdated
	case timelineRoomDeleted:
		return evtstream.EventRoomDeleted
	case timelineRoomArchived:
		return evtstream.EventRoomArchived
	case timelineRoomUnarchived:
		return evtstream.EventRoomUnarchived
	case timelineRoomThreadingModeChanged:
		return evtstream.EventRoomThreadingModeChanged
	case timelineUserJoinedRoom:
		return evtstream.EventUserJoinedRoom
	case timelineRoomInvitationCreated:
		return evtstream.EventRoomInvitationCreated
	case timelineUserLeftRoom:
		return evtstream.EventUserLeftRoom
	case timelineRoomMemberRemoved:
		return evtstream.EventRoomMemberRemoved
	case timelineCallStarted:
		return evtstream.EventCallStarted
	case timelineCallEnded:
		return evtstream.EventCallEnded
	default:
		return ""
	}
}

// IsMessagePost reports whether this reference points to a durable message
// post event.
func (e TimelineEntry) IsMessagePost() bool {
	return e.EventType == evtstream.EventMessagePosted
}

// PinnedMessageState is the current derived pin association for one canonical
// message. Message content remains owned by the timeline projection's normal
// message indexes and is never copied into this state.
type PinnedMessageState struct {
	PinEventID     string
	PinSequence    uint64
	RoomID         string
	MessageEventID string
}

func (p *RoomTimelineProjection) appendEntryLocked(seq uint64, event *evtv1.Event) int {
	idx := len(p.entries)
	eventID := event.GetId()
	entry := timelineRow{
		streamSeq: seq,
		event:     p.eventIDs.Intern(eventID),
		room:      p.rooms.Intern(roomIDOfEvent(event)),
		actor:     p.users.Intern(event.GetActorId()),
		createdAt: eventCreatedNanos(event),
		kind:      timelineKind(evtstream.EventTypeOf(event)),
	}
	if posted := event.GetMessagePosted(); posted != nil {
		entry.bodyIndex = uint32(len(p.bodyStates) + 1)
		entry.author = p.users.Intern(posted.GetAuthorId())
		entry.flags = postFlags(posted.GetHistoricalImport(), posted.GetHasUi(), false)
		inThreadID := posted.GetInThread()
		rootID := inThreadID
		if rootID == "" {
			rootID = posted.GetEchoFromThreadRootEventId()
		}
		if rootID == "" {
			rootID = eventID
		}
		entry.threadRoot = p.eventIDs.Intern(rootID)
		entry.reply = inThreadID != ""

		entry.echoOf = p.eventIDs.Intern(posted.GetEchoOfEventId())
	}
	p.entries = append(p.entries, entry)
	if entry.bodyIndex != 0 {
		p.bodyStates = append(p.bodyStates, p.orphanBodyStates[eventID])
		delete(p.orphanBodyStates, eventID)
		if history := p.orphanBodyHistory[eventID]; len(history) != 0 {
			if p.bodyHistory == nil {
				p.bodyHistory = make(map[uint32][]uint64)
			}
			p.bodyHistory[entry.bodyIndex] = history
			delete(p.orphanBodyHistory, eventID)
		}
	}
	return idx
}

// indexEventLocked makes row idx the event-ID lookup target for its event. A
// later row with the same ID replaces the earlier target.
func (p *RoomTimelineProjection) indexEventLocked(idx int) {
	if handle := p.entries[idx].event; handle != 0 {
		p.rowByEvent.set(handle, uint32(idx+1))
	}
}

// rowIndexLocked returns the row index that event-ID lookups resolve for
// eventID.
func (p *RoomTimelineProjection) rowIndexLocked(eventID string) (int, bool) {
	handle, ok := p.eventIDs.Lookup(eventID)
	if !ok {
		return 0, false
	}
	row, ok := p.rowByEvent.get(handle)
	return int(row) - 1, ok
}

func (p *RoomTimelineProjection) appendRestoredEntryLocked(entry TimelineEntry) int {
	idx := len(p.entries)
	row := timelineRow{
		streamSeq: entry.StreamSeq, event: p.eventIDs.Intern(entry.EventID), createdAt: projectionUnixNanos(entry.CreatedAt),
		threadRoot: p.eventIDs.Intern(entry.ThreadRootEventID),
		reply:      entry.InThreadEventID != "",
		flags:      postFlags(entry.HistoricalImport, entry.UIAttached, entry.UIRemoved),
		echoOf:     p.eventIDs.Intern(entry.EchoOfEventID),
		room:       p.rooms.Intern(entry.RoomID),
		actor:      p.users.Intern(entry.ActorID), author: p.users.Intern(entry.MessageAuthorID),
		kind: timelineKind(entry.EventType),
	}
	if row.kind == timelineMessagePosted {
		row.bodyIndex = uint32(len(p.bodyStates) + 1)
		p.bodyStates = append(p.bodyStates, timelineBodyState{})
	}
	p.entries = append(p.entries, row)
	return idx
}

// newRoomTimelineProjection returns an empty projection that interns event
// IDs in eventIDs. A nil table gives the projection a private table.
func newRoomTimelineProjection(eventIDs *eventIDTable) *RoomTimelineProjection {
	shared := eventIDs != nil
	if !shared {
		eventIDs = newEventIDTable()
	}
	return &RoomTimelineProjection{eventIDs: eventIDs, sharedEventIDs: shared, roomTimelineState: newRoomTimelineState()}
}

func newRoomTimelineState() roomTimelineState {
	return roomTimelineState{
		bodyEventIDs:               new(idArena),
		byRoom:                     make(map[string][]uint32),
		messagePostsByRoom:         make(map[string][]uint32),
		latestRootPostAt:           make(map[roomActorKey]time.Time),
		replayGuard:                newProjectionReplayGuard(),
		orphanBodyStates:           make(map[string]timelineBodyState),
		retractedFlags:             make(map[string]struct{}),
		tombstonedAt:               make(map[string]time.Time),
		shreddedAt:                 make(map[string]time.Time),
		attachmentMessageIDsByRoom: make(map[string][]string),
		attachmentMessageRoom:      make(map[string]string),
		echoLinks:                  make(map[string][]string),
		hiddenEchoes:               make(map[string]struct{}),
		shreddedUsers:              make(map[string]struct{}),
		pinnedMessagesByRoom:       make(map[string]map[string]PinnedMessageState),
		latestPinByRoom:            make(map[string]latestRoomPinState),
	}
}

// Subjects implements evtstream.Projection. The projection owns the
// "everything that happened in this room" surface, so it subscribes to the
// room aggregate namespace plus the extra user key-shred events it needs.
func (p *RoomTimelineProjection) Subjects() []string {
	return []string{
		evtstream.RoomSubjectFilter(),
		evtstream.UserEventTypeFilter(evtstream.EventUserKeyShreddingRequested),
		evtstream.UserEventTypeFilter(evtstream.EventUserKeyShredded),
	}
}

// ReplaySubjects uses one stream-wide physical filter because JetStream's
// multi-filter scan is expensive when it combines the broad room wildcard with
// the sparse user-key-shredded family. The Projector rejects unrelated subjects
// before decoding or applying them.
func (p *RoomTimelineProjection) ReplaySubjects() []string {
	return []string{evtstream.EventSubjectFilter()}
}

// Apply implements evtstream.Projection. Extracts the room_id from whichever
// room-scoped event variant we recognise and appends visible entries to that
// room's slice. Events that don't carry a room_id (shouldn't appear on
// evt.room.>, but defensive) are silently skipped — projections forward-compat
// by ignoring what they don't understand.
func (p *RoomTimelineProjection) Apply(event *evtv1.Event, seq uint64) error {
	if event == nil {
		return nil
	}
	p.Lock()
	defer p.Unlock()
	if requested := event.GetUserKeyShreddingRequested(); requested != nil {
		p.revokeBodiesLocked(requested.GetUserId(), eventCreatedAt(event), requested.GetEraseAt().AsTime())
		return nil
	}
	if shredded := event.GetUserKeyShredded(); shredded != nil {
		p.applyUserKeyShreddedLocked(shredded.GetUserId(), eventCreatedAt(event))
		return nil
	}

	if x := messageErasure(event); x != nil {
		p.retainBodyLocked(x.BodyEventId, x.GetEraseAt().AsTime())
	}
	roomID := roomIDOfEvent(event)
	if roomID == "" {
		return nil
	}
	if !eventMutatesRoomTimelineProjection(event) {
		return nil
	}

	// Idempotency is envelope-ID based during startup replay. A clean history
	// switches to the monotonic stream-sequence guard once replay completes.
	if p.replayGuard.seenOrMark(event, seq) {
		return nil
	}

	if ev := event.GetMessageBody(); ev != nil {
		targetID := ev.GetEventId()
		body := ev.GetBody()
		if targetID != "" && body != nil {
			if body.GetBodyEventId() != "" && body.GetBodyEventId() != event.GetId() {
				return nil
			}
			if authorID := body.GetAuthorId(); authorID != "" {
				if _, shredded := p.shreddedUsers[authorID]; shredded {
					p.tombstoneShreddedMessageLocked(targetID, p.shreddedAt[authorID])
				} else {
					bodyEventID := body.GetBodyEventId()
					if bodyEventID == "" {
						bodyEventID = event.GetId()
					}
					p.setCurrentBodyLocked(targetID, bodyEventID, authorID, messageBodyAttachmentCount(body), seq)
					// Retractions are monotonic. Mixed-version replicas or historical
					// replay can present a late body after the tombstone. Retain its
					// sequence for secure deletion without making it active again.
					if _, retracted := p.retractedFlags[targetID]; retracted {
						p.clearCurrentBodyLocked(targetID)
						p.removeAttachmentMessageLocked(targetID)
					} else {
						p.refreshAttachmentMessageLocked(roomID, targetID)
					}
				}
			}
		}
		for _, echoID := range p.echoLinks[targetID] {
			p.refreshAttachmentMessageLocked(roomID, echoID)
		}
		return nil
	}

	if shouldIndexRoomTimelineEvent(event) {
		entryIdx := p.appendEntryLocked(seq, event)
		p.indexEventLocked(entryIdx)
		if posted := event.GetMessagePosted(); posted != nil {
			p.messagePostsByRoom[roomID] = append(p.messagePostsByRoom[roomID], uint32(entryIdx))
			if posted.GetInThread() == "" && posted.GetEchoOfEventId() == "" && !posted.GetHistoricalImport() && event.GetActorId() != "" {
				p.latestRootPostAt[roomActorKey{roomID: roomID, actorID: event.GetActorId()}] = eventCreatedAt(event)
			}
		}
		if isVisibleRoomTimelineEntry(event) {
			p.byRoom[roomID] = append(p.byRoom[roomID], uint32(entryIdx))
		}
	}

	// Maintain the body-reference and retracted-flag indexes so current body
	// selection is O(1) instead of an O(room) walk per lookup.
	switch ev := event.GetEvent().(type) {
	case *evtv1.Event_MessagePosted:
		targetID := event.GetId()
		if targetID != "" {
			authorID := messageAuthorID(event)
			if _, shredded := p.shreddedUsers[authorID]; shredded {
				p.tombstoneShreddedMessageLocked(targetID, p.shreddedAt[authorID])
			}
		}
		if state, ok := p.bodyStateLocked(targetID); ok && state.active() {
			p.refreshAttachmentMessageLocked(roomID, targetID)
		}
		// Track timeline placements so content and attachment reads can
		// resolve the original without separate echo body state.
		if origID := ev.MessagePosted.GetEchoOfEventId(); origID != "" && targetID != "" {
			p.echoLinks[origID] = append(p.echoLinks[origID], targetID)
			p.refreshAttachmentMessageLocked(roomID, targetID)
		}
	case *evtv1.Event_MessageRetracted:
		targetID := ev.MessageRetracted.GetEventId()
		if targetID != "" {
			if index, ok := p.rowIndexLocked(targetID); ok && p.entries[index].kind == timelineMessagePosted {
				p.entries[index].explicitlyRetracted = true
			}
			p.setTombstonedAtLocked(targetID, eventCreatedAt(event))
			if origID := p.echoOriginalIDLocked(targetID); origID != "" {
				if _, originalRetracted := p.retractedFlags[origID]; !originalRetracted {
					p.clearCurrentBodyLocked(targetID)
					p.hiddenEchoes[targetID] = struct{}{}
					p.removeAttachmentMessageLocked(targetID)
					return nil
				}
			}
			p.clearCurrentBodyLocked(targetID)
			p.retractedFlags[targetID] = struct{}{}
			p.removeAttachmentMessageLocked(targetID)
			if pins := p.pinnedMessagesByRoom[roomID]; pins != nil {
				delete(pins, targetID)
			}
		}
	case *evtv1.Event_MessageUiAttachmentChanged:
		change := ev.MessageUiAttachmentChanged
		if row := p.rowLocked(change.GetMessageEventId()); row != nil && !row.flags.has(timelineUIRemoved) {
			row.flags = postFlags(row.flags.has(timelineImported), !change.GetRemoved(), change.GetRemoved())
		}
	case *evtv1.Event_MessagePinned:
		messageID := ev.MessagePinned.GetMessageEventId()
		if messageID != "" {
			if latest := p.latestPinByRoom[roomID]; seq > latest.PinSequence {
				p.latestPinByRoom[roomID] = latestRoomPinState{PinEventID: event.GetId(), PinSequence: seq}
			}
			pins := p.pinnedMessagesByRoom[roomID]
			if pins == nil {
				pins = make(map[string]PinnedMessageState)
				p.pinnedMessagesByRoom[roomID] = pins
			}
			pins[messageID] = PinnedMessageState{PinEventID: event.GetId(), PinSequence: seq, RoomID: roomID, MessageEventID: messageID}
		}
	case *evtv1.Event_MessageUnpinned:
		if pins := p.pinnedMessagesByRoom[roomID]; pins != nil {
			delete(pins, ev.MessageUnpinned.GetMessageEventId())
		}
	}
	return nil
}

func (p *RoomTimelineProjection) CompleteStartupReplay() {
	p.Lock()
	defer p.Unlock()
	p.replayGuard.completeReplay()
}

func eventMutatesRoomTimelineProjection(event *evtv1.Event) bool {
	if event == nil {
		return false
	}
	if event.GetMessageBody() != nil || event.GetMessageRetracted() != nil || event.GetMessageUiAttachmentChanged() != nil || event.GetMessagePinned() != nil || event.GetMessageUnpinned() != nil {
		return true
	}
	return shouldIndexRoomTimelineEvent(event)
}

func shouldIndexRoomTimelineEvent(event *evtv1.Event) bool {
	if event == nil {
		return false
	}
	switch event.GetEvent().(type) {
	case *evtv1.Event_MessagePosted:
		return true
	default:
		return isVisibleRoomTimelineEntry(event)
	}
}

func isIndexedRoomTimelineEventType(eventType string) bool {
	return timelineKind(eventType) != timelineUnknown
}

// rowLocked returns the row of eventID, or nil. The pointer is valid only
// while the caller holds the projection lock.
func (p *RoomTimelineProjection) rowLocked(eventID string) *timelineRow {
	idx, ok := p.rowIndexLocked(eventID)
	if !ok || idx < 0 || idx >= len(p.entries) {
		return nil
	}
	return &p.entries[idx]
}
