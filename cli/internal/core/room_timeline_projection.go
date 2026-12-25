package core

import (
	"slices"
	"sort"
	"strings"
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
	attachmentMessageRoom      map[string]string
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

// RoomTimelineMessageHydrationState is the detached projection state needed to
// render one message in a public timeline response.
type RoomTimelineMessageHydrationState struct {
	DeletedAt          time.Time
	HasDeletedAt       bool
	ChannelEchoEventID string
	Pinned             bool
	HasUI              bool
}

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

// bodyStateLocked resolves a message's body through its existing event index.
// The fallback retains body facts that precede their MessagePosted fact.
func (p *RoomTimelineProjection) bodyStateLocked(eventID string) (timelineBodyState, bool) {
	if idx, ok := p.rowIndexLocked(eventID); ok {
		if bodyIndex := p.entries[idx].bodyIndex; bodyIndex != 0 {
			state := p.bodyStates[bodyIndex-1]
			return state, state.currentSequence != 0
		}
	}
	state, ok := p.orphanBodyStates[eventID]
	return state, ok
}

func (p *RoomTimelineProjection) putBodyStateLocked(eventID string, state timelineBodyState) {
	if idx, ok := p.rowIndexLocked(eventID); ok {
		if bodyIndex := p.entries[idx].bodyIndex; bodyIndex != 0 {
			p.bodyStates[bodyIndex-1] = state
			return
		}
	}
	p.orphanBodyStates[eventID] = state
}

func (p *RoomTimelineProjection) bodyHistoryLocked(eventID string) []uint64 {
	if idx, ok := p.rowIndexLocked(eventID); ok {
		if bodyIndex := p.entries[idx].bodyIndex; bodyIndex != 0 {
			return p.bodyHistory[bodyIndex]
		}
	}
	return p.orphanBodyHistory[eventID]
}

func (p *RoomTimelineProjection) putBodyHistoryLocked(eventID string, history []uint64) {
	if len(history) == 0 {
		return
	}
	if idx, ok := p.rowIndexLocked(eventID); ok {
		if bodyIndex := p.entries[idx].bodyIndex; bodyIndex != 0 {
			if p.bodyHistory == nil {
				p.bodyHistory = make(map[uint32][]uint64)
			}
			p.bodyHistory[bodyIndex] = history
			return
		}
	}
	if p.orphanBodyHistory == nil {
		p.orphanBodyHistory = make(map[string][]uint64)
	}
	p.orphanBodyHistory[eventID] = history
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
	if entry == nil {
		return nil, false
	}
	return entry, true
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
					p.clearCurrentBodyLocked(targetID)
					p.retractedFlags[targetID] = struct{}{}
					p.setTombstonedAtLocked(targetID, p.shreddedAt[authorID])
					p.removeAttachmentMessageLocked(targetID)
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

	entryIdx := -1
	if shouldIndexRoomTimelineEvent(event) {
		entryIdx = p.appendEntryLocked(seq, event)
		p.indexEventLocked(entryIdx)
	}
	if event.GetMessagePosted() != nil {
		if entryIdx < 0 {
			entryIdx = p.appendEntryLocked(seq, event)
		}
		p.messagePostsByRoom[roomID] = append(p.messagePostsByRoom[roomID], uint32(entryIdx))
		if posted := event.GetMessagePosted(); posted.GetInThread() == "" && posted.GetEchoOfEventId() == "" && !posted.GetHistoricalImport() && event.GetActorId() != "" {
			p.latestRootPostAt[roomActorKey{roomID: roomID, actorID: event.GetActorId()}] = eventCreatedAt(event)
		}
	}
	if isVisibleRoomTimelineEntry(event) {
		if entryIdx < 0 {
			entryIdx = p.appendEntryLocked(seq, event)
		}
		p.byRoom[roomID] = append(p.byRoom[roomID], uint32(entryIdx))
	}

	// Maintain the body-reference and retracted-flag indexes so current body
	// selection is O(1) instead of an O(room) walk per lookup.
	switch ev := event.GetEvent().(type) {
	case *evtv1.Event_MessagePosted:
		targetID := event.GetId()
		if targetID != "" {
			authorID := messageAuthorID(event)
			if _, shredded := p.shreddedUsers[authorID]; shredded {
				p.clearCurrentBodyLocked(targetID)
				p.retractedFlags[targetID] = struct{}{}
				p.setTombstonedAtLocked(targetID, p.shreddedAt[authorID])
				p.removeAttachmentMessageLocked(targetID)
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

// LatestPinEventID returns the opaque identity of the latest durable pin fact
// for a room. Unpinning does not move this marker backwards.
func (p *RoomTimelineProjection) LatestPinEventID(roomID string) string {
	p.RLock()
	defer p.RUnlock()
	return p.latestPinByRoom[roomID].PinEventID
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
	return shouldIndexRoomTimelineEvent(event) || isVisibleRoomTimelineEntry(event)
}

// PinnedMessages returns one room's active pins in newest-pin-first order.
func (p *RoomTimelineProjection) PinnedMessages(roomID string) []PinnedMessageState {
	pins, _ := p.PinnedMessagesWithLatest(roomID)
	return pins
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
	pin, ok := p.pinnedMessagesByRoom[roomID][messageEventID]
	if _, retracted := p.retractedFlags[messageEventID]; retracted {
		return PinnedMessageState{}, false
	}
	return pin, ok
}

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
		p.clearCurrentBodyLocked(eventID)
		p.retractedFlags[eventID] = struct{}{}
		p.setTombstonedAtLocked(eventID, at)
		p.removeAttachmentMessageLocked(eventID)
	}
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

func (p *RoomTimelineProjection) setTombstonedAtLocked(eventID string, at time.Time) {
	if eventID == "" || at.IsZero() {
		return
	}
	if existing, ok := p.tombstonedAt[eventID]; !ok || at.Before(existing) {
		p.tombstonedAt[eventID] = at
	}
}

// RoomEvents returns up to `limit` entries from a room's timeline in
// newest-first order, optionally bounded by an exclusive
// stream-sequence cursor (beforeStreamSeq == 0 means "from the
// newest"). It returns detached compact references that callers can inspect
// without holding the projection lock.
//
// Entries are the room-visible timeline; folded state such as edits, reactions,
// thread replies, asset processing, and directly hidden echoes is excluded.
func (p *RoomTimelineProjection) RoomEvents(roomID string, limit int, beforeStreamSeq uint64) []*TimelineEntry {
	if limit <= 0 {
		return nil
	}
	p.RLock()
	defer p.RUnlock()
	entryIndexes := p.byRoom[roomID]
	if len(entryIndexes) == 0 {
		return nil
	}
	out := make([]*TimelineEntry, 0, limit)
	for i := len(entryIndexes) - 1; i >= 0 && len(out) < limit; i-- {
		e := p.entryAtLocked(int(entryIndexes[i]))
		if e == nil {
			continue
		}
		if beforeStreamSeq > 0 && e.StreamSeq >= beforeStreamSeq {
			continue
		}
		out = append(out, e)
	}
	return out
}

// RoomEventCount returns the total number of non-hidden visible timeline
// entries in the room.
func (p *RoomTimelineProjection) RoomEventCount(roomID string) int {
	return p.VisibleRoomEventCount(roomID)
}

// VisibleRoomEventCount returns the total number of room-visible timeline
// entries in the room. Hidden echoes may still be present in the room slice and
// are excluded by the visible timeline readers.
func (p *RoomTimelineProjection) VisibleRoomEventCount(roomID string) int {
	p.RLock()
	defer p.RUnlock()
	n := 0
	for _, idx := range p.byRoom[roomID] {
		entry := p.entryAtLocked(int(idx))
		if p.isHiddenEchoEntryLocked(entry) {
			continue
		}
		n++
	}
	return n
}

// Stats returns aggregate counts useful for import/rollout diagnostics.
func (p *RoomTimelineProjection) Stats() (rooms int, entries int, messagePosts int) {
	p.RLock()
	defer p.RUnlock()
	rooms = len(p.byRoom)
	for _, roomEntries := range p.byRoom {
		entries += len(roomEntries)
	}
	for _, roomEntries := range p.messagePostsByRoom {
		messagePosts += len(roomEntries)
	}
	return rooms, entries, messagePosts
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

// Get returns a single timeline entry by its envelope id, or
// (nil, false) if no such event has been projected.
func (p *RoomTimelineProjection) Get(eventID string) (*TimelineEntry, bool) {
	p.RLock()
	defer p.RUnlock()
	entry, ok := p.entryByEventIDLocked(eventID)
	return entry, ok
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
		if e == nil {
			continue
		}
		if p.isHiddenEchoEntryLocked(e) {
			continue
		}
		if e.HistoricalImport {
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

// rowLocked returns the row of eventID, or nil. The pointer is valid only
// while the caller holds the projection lock.
func (p *RoomTimelineProjection) rowLocked(eventID string) *timelineRow {
	idx, ok := p.rowIndexLocked(eventID)
	if !ok || idx < 0 || idx >= len(p.entries) {
		return nil
	}
	return &p.entries[idx]
}

// inThreadEventIDLocked is TimelineEntry.InThreadEventID for row.
func (p *RoomTimelineProjection) inThreadEventIDLocked(row *timelineRow) string {
	if !row.reply {
		return ""
	}
	return p.eventIDs.Resolve(row.threadRoot)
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
		entry, _ := p.entryByEventIDLocked(eventID)
		if entry == nil || p.isHiddenEchoEntryLocked(entry) {
			continue
		}
		if _, retracted := p.retractedFlags[eventID]; retracted {
			continue
		}
		if origID := p.echoOriginalIDLocked(eventID); origID != "" {
			if _, originalRetracted := p.retractedFlags[origID]; originalRetracted {
				continue
			}
		}
		reference, retracted, _ := p.latestBodyReferenceLocked(eventID)
		if retracted || reference.StreamSeq == 0 || reference.AttachmentCount == 0 {
			continue
		}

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
	entry, _ := p.entryByEventIDLocked(eventID)
	if entry == nil {
		return
	}
	p.addAttachmentMessageLocked(roomID, eventID, entry.StreamSeq)
}

func (p *RoomTimelineProjection) addAttachmentMessageLocked(roomID, eventID string, streamSeq uint64) {
	if roomID == "" || eventID == "" {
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
	if len(ids) > 0 {
		last, _ := p.entryByEventIDLocked(ids[len(ids)-1])
		if last != nil && last.StreamSeq <= streamSeq {
			ids = append(ids, eventID)
			p.attachmentMessageIDsByRoom[roomID] = ids
			p.attachmentMessageRoom[eventID] = roomID
			return
		}
		for i, existingID := range ids {
			existing, _ := p.entryByEventIDLocked(existingID)
			if existing == nil || existing.StreamSeq > streamSeq {
				insertAt = i
				break
			}
		}
	}
	ids = append(ids, "")
	copy(ids[insertAt+1:], ids[insertAt:])
	ids[insertAt] = eventID
	p.attachmentMessageIDsByRoom[roomID] = ids
	p.attachmentMessageRoom[eventID] = roomID
}

func (p *RoomTimelineProjection) removeAttachmentMessageLocked(eventID string) {
	roomID := p.attachmentMessageRoom[eventID]
	if roomID == "" {
		return
	}
	ids := p.attachmentMessageIDsByRoom[roomID]
	for i, existingID := range ids {
		if existingID != eventID {
			continue
		}
		ids = append(ids[:i], ids[i+1:]...)
		break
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
	seqs = append(seqs, history...)
	seqs = append(seqs, state.currentSequence)
	return seqs, state.currentSequence, true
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
	if _, retracted := p.retractedFlags[eventID]; retracted {
		return appendBodySequences(nil, p.bodyHistoryLocked(eventID), state.currentSequence)
	}
	if _, hidden := p.hiddenEchoes[eventID]; hidden {
		return appendBodySequences(nil, p.bodyHistoryLocked(eventID), state.currentSequence)
	}
	return append([]uint64(nil), p.bodyHistoryLocked(eventID)...)
}

// AllObsoleteBodyEventSeqs returns every projected MessageBodyEvent seq
// whose payload is no longer needed for the current message state.
func (p *RoomTimelineProjection) AllObsoleteBodyEventSeqs() []uint64 {
	p.RLock()
	defer p.RUnlock()
	var out []uint64
	for _, row := range p.entries {
		if row.bodyIndex == 0 {
			continue
		}
		state := p.bodyStates[row.bodyIndex-1]
		if state.currentSequence == 0 {
			continue
		}
		eventID := p.eventIDs.Resolve(row.event)
		history := p.bodyHistory[row.bodyIndex]
		if _, retracted := p.retractedFlags[eventID]; retracted {
			out = appendBodySequences(out, history, state.currentSequence)
			continue
		}
		if _, hidden := p.hiddenEchoes[eventID]; hidden {
			out = appendBodySequences(out, history, state.currentSequence)
			continue
		}
		out = append(out, history...)
	}
	for eventID, state := range p.orphanBodyStates {
		history := p.orphanBodyHistory[eventID]
		if _, retracted := p.retractedFlags[eventID]; retracted {
			out = appendBodySequences(out, history, state.currentSequence)
			continue
		}
		if _, hidden := p.hiddenEchoes[eventID]; hidden {
			out = appendBodySequences(out, history, state.currentSequence)
			continue
		}
		out = append(out, history...)
	}
	return out
}

func appendBodySequences(dst, history []uint64, current uint64) []uint64 {
	dst = append(dst, history...)
	return append(dst, current)
}

func (p *RoomTimelineProjection) echoOriginalIDLocked(eventID string) string {
	entry, ok := p.entryByEventIDLocked(eventID)
	if !ok || entry == nil {
		return ""
	}
	return entry.EchoOfEventID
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
	return p.channelEchoEventIDLocked(originalEventID)
}

func (p *RoomTimelineProjection) channelEchoEventIDLocked(originalEventID string) (string, bool) {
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
		if _, retracted := p.retractedFlags[echoID]; retracted {
			continue
		}
		if _, ok := p.entryByEventIDLocked(echoID); !ok {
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
// moment. Echoes inherit the pin state of their canonical thread reply.
func (p *RoomTimelineProjection) MessageHydrationState(eventID string) RoomTimelineMessageHydrationState {
	p.RLock()
	defer p.RUnlock()

	deletedAt, hasDeletedAt := p.messageTombstonedAtLocked(eventID)
	channelEchoEventID, _ := p.channelEchoEventIDLocked(eventID)
	canonicalEventID := eventID
	if originalEventID := p.echoOriginalIDLocked(eventID); originalEventID != "" {
		canonicalEventID = originalEventID
	}
	roomID := ""
	if entry, ok := p.entryByEventIDLocked(eventID); ok && entry != nil {
		roomID = entry.RoomID
	}
	row := p.rowLocked(canonicalEventID)
	_, pinned := p.pinnedMessagesByRoom[roomID][canonicalEventID]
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
		if _, ok := p.entryByEventIDLocked(echoID); !ok {
			continue
		}
		if origID := p.echoOriginalIDLocked(echoID); origID == originalEventID {
			return echoID, true
		}
	}
	return "", false
}

func (p *RoomTimelineProjection) MessageTombstoned(eventID string) bool {
	p.RLock()
	defer p.RUnlock()
	_, ok := p.retractedFlags[eventID]
	return ok
}

// MessageDeletedAt returns when the message first became unavailable through
// retraction or account key shredding. Echoes inherit the original message's
// timestamp.
func (p *RoomTimelineProjection) MessageDeletedAt(eventID string) (time.Time, bool) {
	p.RLock()
	defer p.RUnlock()
	return p.messageTombstonedAtLocked(eventID)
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

func appendIfMissing(values []string, value string) []string {
	if slices.Contains(values, value) {
		return values
	}
	return append(values, value)
}

func removeString(values []string, value string) []string {
	out := values[:0]
	for _, existing := range values {
		if existing != value {
			out = append(out, existing)
		}
	}
	return out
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
		if e == nil {
			continue
		}
		if p.isHiddenEchoEntryLocked(e) {
			continue
		}
		if visible != nil && !visible(e) {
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
		if e == nil {
			continue
		}
		if beforeStreamSeq > 0 && e.StreamSeq >= beforeStreamSeq {
			continue
		}
		if p.isHiddenEchoEntryLocked(e) {
			continue
		}
		if visible != nil && !visible(e) {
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
		if e == nil {
			continue
		}
		if p.isHiddenEchoEntryLocked(e) {
			continue
		}
		if visible != nil && !visible(e) {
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
		if p.isHiddenEchoEntryLocked(entry) {
			continue
		}
		if visible != nil && (entry == nil || !visible(entry)) {
			continue
		}
		if entry != nil && entry.EventID == eventID {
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
		if p.isHiddenEchoEntryLocked(entry) {
			continue
		}
		if visible != nil && (entry == nil || !visible(entry)) {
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

func (p *RoomTimelineProjection) isHiddenEchoEntryLocked(entry *TimelineEntry) bool {
	if entry == nil {
		return false
	}
	_, hidden := p.hiddenEchoes[entry.EventID]
	return hidden
}
