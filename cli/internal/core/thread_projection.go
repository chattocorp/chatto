package core

import (
	"cmp"
	"slices"
	"sort"
	"time"

	"github.com/chattocorp/chatto/cli/internal/evtstream"
	evtv1 "github.com/chattocorp/chatto/cli/internal/pb/chatto/core/evt/v1"
	"github.com/chattocorp/chatto/pkg/events"
)

// threadEntry is one reply in a thread timeline and its retained state. event
// is an eventIDs handle and actor is a principalIDs handle. The entry contains
// no Go pointers.
type threadEntry struct {
	streamSeq uint64
	// createdAt is the reply's compact creation time (see projectionTime).
	createdAt int64
	event     eventHandle
	actor     principalHandle
	retracted bool
}

// latestPostAt reuses the retained thread rows, including retracted replies.
// Timeline facts exclude imports and echoes and provide the root before its
// first reply. Both components must have reached the command's OCC position.
// The scan is bounded by this thread, not by the room's history.
// Reads that need both projections must acquire threads before the timeline.
func (p *ThreadProjection) latestPostAt(timeline *RoomTimelineProjection, roomID, threadID, actorID string) (time.Time, bool) {
	p.RLock()
	defer p.RUnlock()
	root, knownRoot := p.eventIDs.Lookup(threadID)
	actor, knownActor := p.principalIDs.Lookup(actorID)
	if knownRoot && knownActor {
		for _, entry := range slices.Backward(p.byThread[root]) {
			if entry.actor != actor {
				continue
			}
			if at, ok := timeline.originalPostAt(roomID, p.eventIDs.Resolve(entry.event), actorID); ok {
				return at, true
			}
		}
	}
	return timeline.originalPostAt(roomID, threadID, actorID)
}

// lastInteractionPostedMessageTimes limits activity to related threads. Hold
// the thread read lock before the timeline read lock, as latestPostAt does.
// The timeline predicate must use the thread lock already held. Calling
// HasInteraction would try to acquire that lock again.
func (p *ThreadProjection) lastInteractionPostedMessageTimes(timeline *RoomTimelineProjection, userID, roomID string, cutoff uint64) (time.Time, time.Time) {
	p.RLock()
	defer p.RUnlock()
	return timeline.LastPostedMessageTimes(roomID, cutoff, func(entry *TimelineEntry) bool {
		return p.hasInteractionLocked(userID, roomID, entry.ThreadRootEventID)
	})
}

// threadSummary caches display metadata for one thread. It is derived from
// the thread's entries and is rebuilt when a retraction or key shredding
// changes which replies are visible.
type threadSummary struct {
	replyCount int
	// lastReplyAt is the latest visible reply's compact creation time (see
	// projectionTime).
	lastReplyAt int64
	// latestReply is an eventIDs handle.
	latestReply eventHandle
	// participants counts visible replies per author in first-reply order.
	// The first maxThreadParticipants entries form the display preview.
	participants []threadParticipant
	// participantIndex locates an author in participants once the thread has
	// more than threadParticipantIndexMin authors. Smaller threads scan the
	// slice, which costs less memory than a map.
	participantIndex map[principalHandle]int
}

// threadParticipantIndexMin is the author count above which a thread summary
// indexes its participants.
const threadParticipantIndexMin = 32

// countReply adds one visible reply by actor.
func (s *threadSummary) countReply(actor principalHandle) {
	index, ok := s.participantIndex[actor]
	if s.participantIndex == nil {
		index = slices.IndexFunc(s.participants, func(participant threadParticipant) bool { return participant.actor == actor })
		ok = index >= 0
	}
	if !ok {
		s.participants = append(s.participants, threadParticipant{actor: actor})
		index = len(s.participants) - 1
		if s.participantIndex != nil {
			s.participantIndex[actor] = index
		} else if len(s.participants) > threadParticipantIndexMin {
			s.participantIndex = make(map[principalHandle]int, len(s.participants))
			for i, participant := range s.participants {
				s.participantIndex[participant.actor] = i
			}
		}
	}
	s.participants[index].replies++
}

// threadParticipant counts one author's visible replies in a thread. actor is
// a principalIDs handle.
type threadParticipant struct {
	actor   principalHandle
	replies uint32
}

type ThreadFollowState string

const (
	ThreadFollowStateNone       ThreadFollowState = ""
	ThreadFollowStateFollowing  ThreadFollowState = "following"
	ThreadFollowStateUnfollowed ThreadFollowState = "unfollowed"
)

type threadFollowRef struct {
	roomID            string
	threadRootEventID string
}

// threadFollowTarget identifies a followed thread by its principalIDs room
// handle and eventIDs root handle.
type threadFollowTarget struct {
	room principalHandle
	root eventHandle
}

// threadFollowKey identifies one user's follow relationship with one thread.
// user is a principalIDs handle.
type threadFollowKey struct {
	user principalHandle
	threadFollowTarget
}

type compactThreadFollowState uint8

const (
	compactThreadFollowNone compactThreadFollowState = iota
	compactThreadFollowFollowing
	compactThreadFollowUnfollowed
)

func compactFollowState(state ThreadFollowState) compactThreadFollowState {
	if state == ThreadFollowStateFollowing {
		return compactThreadFollowFollowing
	}
	if state == ThreadFollowStateUnfollowed {
		return compactThreadFollowUnfollowed
	}
	return compactThreadFollowNone
}

func (state compactThreadFollowState) public() ThreadFollowState {
	if state == compactThreadFollowFollowing {
		return ThreadFollowStateFollowing
	}
	if state == compactThreadFollowUnfollowed {
		return ThreadFollowStateUnfollowed
	}
	return ThreadFollowStateNone
}

// threadMessageRef maps one projected message to its room and canonical
// thread root. room is a principalIDs handle and root is an eventIDs handle;
// a zero room means the handle does not name a projected message.
type threadMessageRef struct {
	room principalHandle
	root eventHandle
}

// threadInteractionKey identifies one account-to-thread relationship by a
// principalIDs user handle and an eventIDs root handle. Event IDs are globally
// unique, so the root determines the room; the interactions map stores the
// room handle as its value. A relationship is a durable post-time fact; the
// projection keeps only its existence because reads ask only whether it
// exists (FDR-039).
type threadInteractionKey struct {
	user principalHandle
	root eventHandle
}

// ThreadTimelineEntry is one detached reply reference returned by
// ThreadEvents.
type ThreadTimelineEntry struct {
	EventID   string
	StreamSeq uint64
}

// ThreadProjection holds an append-only event log per thread,
// derived from the same evt.room.> firehose RoomTimelineProjection
// consumes.
//
// "Per thread" means: reply posts (MessagePostedEvent with in_thread != "").
// The thread root message itself is NOT stored here; the thread-view resolver
// fetches the root from RoomTimelineProjection.Get(rootEventID) and
// concatenates. Reply rows retain only event IDs and stream sequences, and
// resolvers hydrate the full event from RoomTimelineProjection.
//
// To route edits and retracts to the right thread, we maintain a
// secondary index mapping reply event_id → thread root event_id,
// populated as MessagePostedEvent replies arrive. Edits and
// retracts of root messages (which aren't in any thread bucket)
// are silently skipped here; they'll be handled at the room-
// timeline level.
//
// Edits and retractions targeting replies are folded into cached summaries and
// latest-body state instead of being retained as separate thread rows.
type ThreadProjection struct {
	events.MemoryProjection
	// eventIDs interns message and thread-root event IDs. The ServerContentView
	// shares one table with the room timeline and reaction components; a
	// standalone projection owns a private table. It does not change after
	// construction.
	eventIDs       *eventIDTable
	sharedEventIDs bool
	threadProjectionState
}

// threadProjectionState is the snapshot-restorable state of a ThreadProjection. Restore
// builds a new value and replaces the complete state at once.
type threadProjectionState struct {
	// byThread maps a thread root handle to its replies in stream order. An
	// entry without replies records an explicitly created thread.
	byThread map[eventHandle][]threadEntry
	// replyRoots maps a reply handle to its thread root handle.
	replyRoots   map[eventHandle]eventHandle
	channelRooms map[string]struct{}
	// dmRooms retains membership at the current replay position so a DM post
	// establishes relationships only for accounts that received it.
	dmRooms map[string]map[string]struct{}
	// principalIDs interns user and room IDs. The table stays small, so the
	// lookups on authorization read paths stay cache-resident.
	principalIDs projectionIDTable[principalIDKind]
	// messageRefs is indexed by eventIDs handle minus one.
	messageRefs handleSlice[threadMessageRef]
	// interactions maps each relationship to its room handle.
	interactions    map[threadInteractionKey]principalHandle
	summaryByThread map[eventHandle]*threadSummary
	// followState holds the latest explicit follow state of each user and
	// thread. Reads sort current followers and followed threads by ID.
	followState map[threadFollowKey]compactThreadFollowState
	followers   map[threadFollowTarget][]principalHandle
	// followedByUser indexes the start sequence of each current follow by user, room and root.
	followedByUser map[principalHandle]map[principalHandle]map[eventHandle]uint64
	replayGuard    projectionReplayGuard
	shreddedUsers  map[string]struct{}
}

// newThreadProjection returns an empty projection that interns event IDs in
// eventIDs. A nil table gives the projection a private table.
func newThreadProjection(eventIDs *eventIDTable) *ThreadProjection {
	shared := eventIDs != nil
	if !shared {
		eventIDs = newEventIDTable()
	}
	return &ThreadProjection{eventIDs: eventIDs, sharedEventIDs: shared, threadProjectionState: newThreadProjectionState()}
}

func newThreadProjectionState() threadProjectionState {
	return threadProjectionState{
		byThread:        make(map[eventHandle][]threadEntry),
		replyRoots:      make(map[eventHandle]eventHandle),
		channelRooms:    make(map[string]struct{}),
		dmRooms:         make(map[string]map[string]struct{}),
		interactions:    make(map[threadInteractionKey]principalHandle),
		summaryByThread: make(map[eventHandle]*threadSummary),
		followState:     make(map[threadFollowKey]compactThreadFollowState),
		followers:       make(map[threadFollowTarget][]principalHandle),
		followedByUser:  make(map[principalHandle]map[principalHandle]map[eventHandle]uint64),
		replayGuard:     newProjectionReplayGuard(),
		shreddedUsers:   make(map[string]struct{}),
	}
}

// Subjects implements evtstream.Projection. Room lifecycle, DM membership,
// and every message post supply the room and relationship indexes. Thread
// lifecycle, message mutation, and user key-shred facts supply the thread views.
func (p *ThreadProjection) Subjects() []string {
	return []string{
		evtstream.RoomEventTypeFilter(evtstream.EventRoomCreated),
		evtstream.RoomEventTypeFilter(evtstream.EventRoomDeleted),
		evtstream.RoomEventTypeFilter(evtstream.EventUserJoinedRoom),
		evtstream.RoomEventTypeFilter(evtstream.EventUserLeftRoom),
		evtstream.RoomEventTypeFilter(evtstream.EventRoomMemberBanned),
		evtstream.RoomEventTypeFilter(evtstream.EventThreadCreated),
		evtstream.RoomEventTypeFilter(evtstream.EventThreadFollowed),
		evtstream.RoomEventTypeFilter(evtstream.EventThreadUnfollowed),
		evtstream.RoomEventTypeFilter(evtstream.EventMessagePosted),
		evtstream.RoomEventTypeFilter(evtstream.EventMessageEdited),
		evtstream.RoomEventTypeFilter(evtstream.EventMessageRetracted),
		evtstream.UserEventTypeFilter(evtstream.EventUserKeyShreddingRequested),
		evtstream.UserEventTypeFilter(evtstream.EventUserKeyShredded),
	}
}

// ReplaySubjects uses one stream-wide physical filter because JetStream's
// multi-filter scan is expensive when it combines the broad room wildcard with
// the sparse user-key-shredded family. The Projector rejects unrelated subjects
// before decoding or applying them.
func (p *ThreadProjection) ReplaySubjects() []string {
	return []string{evtstream.EventSubjectFilter()}
}

// Apply implements evtstream.Projection.
//
// Recognised events:
//
//   - MessagePostedEvent with in_thread != "" → append to the
//     thread's slice, remember its event_id → thread mapping.
//   - ThreadCreatedEvent → initialise the thread's bucket even before
//     replies land.
//   - MessageEditedEvent whose target event_id is a known thread reply → mark
//     the fact applied; latest body state lives in RoomTimelineProjection.
//   - MessageRetractedEvent whose target event_id is a known thread reply →
//     fold the retraction into the thread summary.
//
// Room lifecycle and DM membership establish the recipient set for message
// interactions. Edits/retracts of non-reply messages are silently ignored.
func (p *ThreadProjection) Apply(event *evtv1.Event, seq uint64) error {
	if event == nil {
		return nil
	}
	p.Lock()
	defer p.Unlock()

	if p.replayGuard.seen(event, seq) {
		return nil
	}
	markApplied := func() {
		p.replayGuard.mark(event, seq)
	}

	switch e := event.GetEvent().(type) {
	case *evtv1.Event_RoomCreated:
		room := e.RoomCreated
		if room.GetRoomId() == "" {
			return nil
		}
		switch room.GetKind() {
		case evtv1.RoomKind_ROOM_KIND_CHANNEL:
			p.channelRooms[room.GetRoomId()] = struct{}{}
		case evtv1.RoomKind_ROOM_KIND_DM:
			p.dmRooms[room.GetRoomId()] = make(map[string]struct{})
		default:
			return nil
		}
		markApplied()

	case *evtv1.Event_UserJoinedRoom:
		if members, dm := p.dmRooms[e.UserJoinedRoom.GetRoomId()]; dm && event.GetActorId() != "" {
			members[event.GetActorId()] = struct{}{}
			markApplied()
		}

	case *evtv1.Event_UserLeftRoom:
		if members, dm := p.dmRooms[e.UserLeftRoom.GetRoomId()]; dm {
			delete(members, event.GetActorId())
			markApplied()
		}

	case *evtv1.Event_RoomMemberBanned:
		if members, dm := p.dmRooms[e.RoomMemberBanned.GetRoomId()]; dm {
			delete(members, e.RoomMemberBanned.GetUserId())
			markApplied()
		}

	case *evtv1.Event_RoomDeleted:
		roomID := e.RoomDeleted.GetRoomId()
		_, channel := p.channelRooms[roomID]
		_, dm := p.dmRooms[roomID]
		if !channel && !dm {
			return nil
		}
		delete(p.channelRooms, roomID)
		delete(p.dmRooms, roomID)
		p.removeRoomInteractionStateLocked(roomID)
		markApplied()

	case *evtv1.Event_UserKeyShreddingRequested:
		p.applyUserKeyShreddedLocked(e.UserKeyShreddingRequested.GetUserId(), markApplied)
	case *evtv1.Event_UserKeyShredded:
		p.applyUserKeyShreddedLocked(e.UserKeyShredded.GetUserId(), markApplied)

	case *evtv1.Event_ThreadCreated:
		threadRootID := e.ThreadCreated.GetThreadRootEventId()
		if threadRootID == "" {
			return nil
		}
		threadRoot := p.eventIDs.Intern(threadRootID)
		if _, exists := p.byThread[threadRoot]; !exists {
			p.byThread[threadRoot] = nil
		}
		if _, exists := p.summaryByThread[threadRoot]; !exists {
			p.summaryByThread[threadRoot] = &threadSummary{}
		}
		markApplied()

	case *evtv1.Event_ThreadFollowed:
		follow := e.ThreadFollowed
		p.setThreadFollowStateLocked(follow.GetUserId(), follow.GetRoomId(), follow.GetThreadRootEventId(), ThreadFollowStateFollowing, seq)
		markApplied()

	case *evtv1.Event_ThreadUnfollowed:
		unfollow := e.ThreadUnfollowed
		p.setThreadFollowStateLocked(unfollow.GetUserId(), unfollow.GetRoomId(), unfollow.GetThreadRootEventId(), ThreadFollowStateUnfollowed, seq)
		markApplied()

	case *evtv1.Event_MessagePosted:
		m := e.MessagePosted
		if p.isInteractionRoomLocked(m.GetRoomId()) {
			p.applyMessageInteractionStateLocked(event, m)
		}
		threadRootID := m.GetInThread()
		if threadRootID == "" {
			if p.isInteractionRoomLocked(m.GetRoomId()) {
				markApplied()
			}
			return nil // root-level message; not in any thread bucket
		}
		if event.GetId() == "" {
			return nil
		}
		threadRoot := p.eventIDs.Intern(threadRootID)
		entry := threadEntry{
			streamSeq: seq,
			event:     p.eventIDs.Intern(event.GetId()),
			actor:     p.principalIDs.Intern(messageAuthorID(event)),
			createdAt: eventCreatedNanos(event),
		}
		p.byThread[threadRoot] = append(p.byThread[threadRoot], entry)
		p.replyRoots[entry.event] = threadRoot
		summary := p.summaryByThread[threadRoot]
		if summary == nil {
			summary = &threadSummary{}
			p.summaryByThread[threadRoot] = summary
		}
		p.applyReplyToSummaryLocked(summary, entry)
		markApplied()

	case *evtv1.Event_MessageEdited:
		if _, ok := p.replyRootLocked(e.MessageEdited.GetEventId()); !ok {
			return nil // target isn't a known thread reply
		}
		markApplied()

	case *evtv1.Event_MessageRetracted:
		handle, ok := p.eventIDs.Lookup(e.MessageRetracted.GetEventId())
		if !ok {
			return nil
		}
		root, ok := p.replyRoots[handle]
		if !ok {
			return nil
		}
		entries := p.byThread[root]
		for i := range entries {
			if entries[i].event == handle {
				entries[i].retracted = true
			}
		}
		// Retractions are rare and can invalidate last-reply or participant
		// ordering, so recomputing the affected thread keeps the hot reply
		// path O(1) without making removal bookkeeping subtle.
		p.recomputeSummaryLocked(root)
		markApplied()
	}
	return nil
}

// replyRootLocked returns the thread root handle of a known thread reply.
func (p *ThreadProjection) replyRootLocked(eventID string) (eventHandle, bool) {
	handle, ok := p.eventIDs.Lookup(eventID)
	if !ok {
		return 0, false
	}
	root, ok := p.replyRoots[handle]
	return root, ok
}

// lastReplyThrough locates the last post covered by a room-wide read.
// Replies stay in stream order, including retracted posts.
func (p *ThreadProjection) lastReplyThrough(rootID string, through uint64) string {
	p.RLock()
	defer p.RUnlock()
	root, _ := p.eventIDs.Lookup(rootID)
	replies := p.byThread[root]
	end := sort.Search(len(replies), func(i int) bool { return replies[i].streamSeq > through })
	if end == 0 {
		return rootID
	}
	return p.eventIDs.Resolve(replies[end-1].event)
}

// latestReplyLocked returns the last posted reply, including a retracted one.
// A read cursor records a position in the timeline. Retraction changes the
// visible summary but does not move that position backwards.
func (p *ThreadProjection) latestReplyLocked(root eventHandle) string {
	replies := p.byThread[root]
	if len(replies) == 0 {
		return ""
	}
	return p.eventIDs.Resolve(replies[len(replies)-1].event)
}

// summaryLocked returns the cached summary for a thread root ID.
func (p *ThreadProjection) summaryLocked(rootEventID string) *threadSummary {
	root, ok := p.eventIDs.Lookup(rootEventID)
	if !ok {
		return nil
	}
	return p.summaryByThread[root]
}

func (p *ThreadProjection) isInteractionRoomLocked(roomID string) bool {
	if _, channel := p.channelRooms[roomID]; channel {
		return true
	}
	_, dm := p.dmRooms[roomID]
	return dm
}

func (p *ThreadProjection) applyMessageInteractionStateLocked(event *evtv1.Event, message *evtv1.MessagePostedEvent) {
	if event == nil || message == nil || event.GetId() == "" || message.GetRoomId() == "" {
		return
	}
	rootID := message.GetInThread()
	if rootID == "" {
		rootID = message.GetEchoFromThreadRootEventId()
	}
	if rootID == "" {
		rootID = event.GetId()
	}
	room := p.principalIDs.Intern(message.GetRoomId())
	root := p.eventIDs.Intern(rootID)
	p.messageRefs.set(p.eventIDs.Intern(event.GetId()), threadMessageRef{room: room, root: root})
	if message.GetHistoricalImport() {
		return
	}

	// Either echo field identifies derived channel-echo state. Malformed or
	// partially upgraded echo facts must not create interactions.
	if message.GetEchoOfEventId() != "" || message.GetEchoFromThreadRootEventId() != "" {
		return
	}
	if message.GetInThread() == "" {
		p.addInteractionLocked(event.GetActorId(), room, root)
	}
	for userID := range p.dmRooms[message.GetRoomId()] {
		if userID == event.GetActorId() {
			continue
		}
		p.addInteractionLocked(userID, room, root)
	}
	for _, mention := range message.GetMentions() {
		if mention == nil || mention.GetUserId() == "" || mention.GetUserId() == event.GetActorId() {
			continue
		}
		if _, direct := mention.GetCause().(*evtv1.MessageMention_Direct); !direct {
			continue
		}
		p.addInteractionLocked(mention.GetUserId(), room, root)
	}
}

// addInteractionLocked records that userID has a relationship with the thread.
// Repeated causes for the same relationship are idempotent.
func (p *ThreadProjection) addInteractionLocked(userID string, room principalHandle, root eventHandle) {
	if userID == "" || room == 0 || root == 0 {
		return
	}
	key := threadInteractionKey{user: p.principalIDs.Intern(userID), root: root}
	// Posting validates that a thread root belongs to the reply's room, so the
	// first recorded room stays authoritative.
	if _, exists := p.interactions[key]; !exists {
		p.interactions[key] = room
	}
}

// removeRoomInteractionStateLocked drops the message refs and relationships of
// a deleted room. The room's message IDs stay in the append-only event ID
// table.
func (p *ThreadProjection) removeRoomInteractionStateLocked(roomID string) {
	room, ok := p.principalIDs.Lookup(roomID)
	if !ok {
		return
	}
	for i := range p.messageRefs {
		if p.messageRefs[i].room == room {
			p.messageRefs[i] = threadMessageRef{}
		}
	}
	for key, interactionRoom := range p.interactions {
		if interactionRoom == room {
			delete(p.interactions, key)
		}
	}
}

func (p *ThreadProjection) applyUserKeyShreddedLocked(userID string, markApplied func()) {
	if userID == "" {
		return
	}
	p.shreddedUsers[userID] = struct{}{}
	for threadRoot := range p.summaryByThread {
		p.recomputeSummaryLocked(threadRoot)
	}
	markApplied()
}

func (p *ThreadProjection) CompleteStartupReplay() {
	p.Lock()
	defer p.Unlock()
	p.replayGuard.completeReplay()
}

func (p *ThreadProjection) setThreadFollowStateLocked(userID, roomID, threadRootEventID string, state ThreadFollowState, seq uint64) {
	if userID == "" || roomID == "" || threadRootEventID == "" {
		return
	}
	target := threadFollowTarget{room: p.principalIDs.Intern(roomID), root: p.eventIDs.Intern(threadRootEventID)}
	user := p.principalIDs.Intern(userID)
	key := threadFollowKey{user: user, threadFollowTarget: target}
	previous := p.followState[key]
	compactState := compactFollowState(state)
	if previous == compactState {
		return
	}

	if previous == compactThreadFollowFollowing {
		if followers := slices.DeleteFunc(p.followers[target], func(follower principalHandle) bool { return follower == user }); len(followers) == 0 {
			delete(p.followers, target)
		} else {
			p.followers[target] = followers
		}
		rooms := p.followedByUser[user]
		delete(rooms[target.room], target.root)
		if len(rooms[target.room]) == 0 {
			delete(rooms, target.room)
		}
		if len(rooms) == 0 {
			delete(p.followedByUser, user)
		}
	}

	p.followState[key] = compactState

	if state == ThreadFollowStateFollowing {
		p.followers[target] = append(p.followers[target], user)
		rooms := p.followedByUser[user]
		if rooms == nil {
			rooms = make(map[principalHandle]map[eventHandle]uint64)
			p.followedByUser[user] = rooms
		}
		if rooms[target.room] == nil {
			rooms[target.room] = make(map[eventHandle]uint64)
		}
		rooms[target.room][target.root] = seq
	}
}

// followTargetLocked returns the handles of a thread without interning its IDs.
func (p *ThreadProjection) followTargetLocked(roomID, threadRootEventID string) (threadFollowTarget, bool) {
	room, roomKnown := p.principalIDs.Lookup(roomID)
	root, rootKnown := p.eventIDs.Lookup(threadRootEventID)
	return threadFollowTarget{room: room, root: root}, roomKnown && rootKnown
}

func (p *ThreadProjection) recomputeSummaryLocked(threadRoot eventHandle) {
	summary := p.summaryByThread[threadRoot]
	if summary == nil {
		summary = &threadSummary{}
		p.summaryByThread[threadRoot] = summary
	}
	*summary = threadSummary{participants: summary.participants[:0]}
	for _, entry := range p.byThread[threadRoot] {
		p.applyReplyToSummaryLocked(summary, entry)
	}
	if len(summary.participants) == 0 {
		summary.participants = nil
	}
}

func (p *ThreadProjection) applyReplyToSummaryLocked(summary *threadSummary, entry threadEntry) {
	if summary == nil || entry.event == 0 || entry.retracted {
		return
	}
	if _, shredded := p.shreddedUsers[p.principalIDs.Resolve(entry.actor)]; shredded {
		return
	}

	summary.replyCount++
	summary.latestReply = entry.event
	summary.lastReplyAt = entry.createdAt
	if entry.actor != 0 {
		summary.countReply(entry.actor)
	}
}

// ThreadEvents returns reply event references for a thread in stream order.
// Edit and retract facts are folded into the projection's summaries and latest
// body state instead of being retained as separate rows.
//
// The root message is NOT included — resolvers fetch it from
// RoomTimelineProjection.Get(rootEventID) and prepend.
func (p *ThreadProjection) ThreadEvents(rootEventID string) []ThreadTimelineEntry {
	p.RLock()
	defer p.RUnlock()
	root, ok := p.eventIDs.Lookup(rootEventID)
	if !ok {
		return nil
	}
	entries := p.byThread[root]
	if len(entries) == 0 {
		return nil
	}
	out := make([]ThreadTimelineEntry, len(entries))
	for i, entry := range entries {
		out[i] = ThreadTimelineEntry{EventID: p.eventIDs.Resolve(entry.event), StreamSeq: entry.streamSeq}
	}
	return out
}

// ReplyCount returns how many visible MessagePostedEvent replies the thread
// has accumulated. Edits don't bump the count; retractions and key-shredded
// authors remove replies from the visible summary.
func (p *ThreadProjection) ReplyCount(rootEventID string) int {
	p.RLock()
	defer p.RUnlock()
	summary := p.summaryLocked(rootEventID)
	if summary == nil {
		return 0
	}
	return summary.replyCount
}

// ThreadMetadata reads the cached reply summary. If the root author has replied,
// put that author first so bounded previews can identify their contribution.
// Pass an empty rootAuthorID when the root author is unavailable.
func (p *ThreadProjection) ThreadMetadata(rootEventID, rootAuthorID string) *ThreadMetadata {
	p.RLock()
	defer p.RUnlock()
	summary := p.summaryLocked(rootEventID)
	if summary == nil {
		return &ThreadMetadata{}
	}
	metadata := &ThreadMetadata{
		Exists:             true,
		ReplyCount:         summary.replyCount,
		LatestReplyEventID: p.eventIDs.Resolve(summary.latestReply),
	}
	metadata.ParticipantIDs, metadata.ParticipantCount = p.replyParticipantsLocked(summary, rootAuthorID, maxThreadParticipants)
	if summary.lastReplyAt != 0 {
		at := projectionTime(summary.lastReplyAt)
		metadata.LastReplyAt = &at
	}
	return metadata
}

func (p *ThreadProjection) FollowState(userID, roomID, threadRootEventID string) ThreadFollowState {
	p.RLock()
	defer p.RUnlock()
	user, userKnown := p.principalIDs.Lookup(userID)
	target, targetKnown := p.followTargetLocked(roomID, threadRootEventID)
	if !userKnown || !targetKnown {
		return ThreadFollowStateNone
	}
	return p.followState[threadFollowKey{user: user, threadFollowTarget: target}].public()
}

// firstPostedReply works on either side of the Threads commit for this
// event. Imported and retracted replies still occupy their original position.
func (p *ThreadProjection) firstPostedReply(rootID, messageID string) bool {
	p.RLock()
	defer p.RUnlock()
	root, _ := p.eventIDs.Lookup(rootID)
	entries := p.byThread[root]
	return len(entries) == 0 || p.eventIDs.Resolve(entries[0].event) == messageID
}

// anyRoomFollow checks current follows in one room. The predicate must not
// call back into Threads while its read lock is held.
func (p *ThreadProjection) anyRoomFollow(userID, roomID string, matches func(eventHandle, uint64) bool) bool {
	p.RLock()
	defer p.RUnlock()
	user, _ := p.principalIDs.Lookup(userID)
	room, _ := p.principalIDs.Lookup(roomID)
	for root, since := range p.followedByUser[user][room] {
		if matches(root, since) {
			return true
		}
	}
	return false
}

// ThreadFollowers returns the users who currently follow a thread, sorted by
// user ID. A restore does not keep the follow order, so reads do not expose
// it.
func (p *ThreadProjection) ThreadFollowers(roomID, threadRootEventID string) []string {
	ids := p.threadFollowerIDs(roomID, threadRootEventID)
	slices.Sort(ids)
	return ids
}

func (p *ThreadProjection) threadFollowerIDs(roomID, threadRootEventID string) []string {
	p.RLock()
	defer p.RUnlock()
	target, known := p.followTargetLocked(roomID, threadRootEventID)
	followers := p.followers[target]
	if !known || len(followers) == 0 {
		return nil
	}
	userIDs := make([]string, 0, len(followers))
	for _, user := range followers {
		userIDs = append(userIDs, p.principalIDs.Resolve(user))
	}
	return userIDs
}

func (p *ThreadProjection) followsBefore(userID, roomID, rootID string, seq uint64) bool {
	p.RLock()
	defer p.RUnlock()
	user, _ := p.principalIDs.Lookup(userID)
	target, known := p.followTargetLocked(roomID, rootID)
	since, follows := p.followedByUser[user][target.room][target.root]
	return known && follows && since < seq
}

// FollowedThreadsForUser returns the threads that a user currently follows,
// sorted by room ID and then thread root ID.
func (p *ThreadProjection) FollowedThreadsForUser(userID string) []threadFollowRef {
	p.RLock()
	defer p.RUnlock()
	user, known := p.principalIDs.Lookup(userID)
	followed := p.followedByUser[user]
	if !known || len(followed) == 0 {
		return nil
	}
	var refs []threadFollowRef
	for room, roots := range followed {
		for root := range roots {
			refs = append(refs, threadFollowRef{roomID: p.principalIDs.Resolve(room), threadRootEventID: p.eventIDs.Resolve(root)})
		}
	}
	slices.SortFunc(refs, func(a, b threadFollowRef) int {
		return cmp.Or(cmp.Compare(a.roomID, b.roomID), cmp.Compare(a.threadRootEventID, b.threadRootEventID))
	})
	return refs
}

// ThreadRootForMessage returns the canonical thread root for one projected
// channel-room message, including roots, replies, and channel echoes.
func (p *ThreadProjection) ThreadRootForMessage(roomID, eventID string) (string, bool) {
	p.RLock()
	defer p.RUnlock()
	handle, ok := p.eventIDs.Lookup(eventID)
	if !ok {
		return "", false
	}
	ref, ok := p.messageRefs.get(handle)
	if !ok || ref.root == 0 || p.principalIDs.Resolve(ref.room) != roomID {
		return "", false
	}
	return p.eventIDs.Resolve(ref.root), true
}

// HasInteraction reports whether userID has a derived relationship with one
// channel-room or DM thread.
func (p *ThreadProjection) HasInteraction(userID, roomID, threadRootEventID string) bool {
	p.RLock()
	defer p.RUnlock()
	return p.hasInteractionLocked(userID, roomID, threadRootEventID)
}

// hasInteractionLocked requires the thread read or write lock to be held.
func (p *ThreadProjection) hasInteractionLocked(userID, roomID, threadRootEventID string) bool {
	user, userKnown := p.principalIDs.Lookup(userID)
	root, rootKnown := p.eventIDs.Lookup(threadRootEventID)
	if !userKnown || !rootKnown {
		return false
	}
	room, ok := p.interactions[threadInteractionKey{user: user, root: root}]
	return ok && p.principalIDs.Resolve(room) == roomID
}

// ThreadCount returns how many threads are currently in the
// projection. Diagnostics only.
func (p *ThreadProjection) ThreadCount() int {
	p.RLock()
	defer p.RUnlock()
	return len(p.byThread)
}

// ThreadExists reports whether an explicit ThreadCreatedEvent or at least one
// reply has established this thread in the projection.
func (p *ThreadProjection) ThreadExists(rootEventID string) bool {
	p.RLock()
	defer p.RUnlock()
	root, ok := p.eventIDs.Lookup(rootEventID)
	if !ok {
		return false
	}
	_, ok = p.byThread[root]
	return ok
}

// Stats returns aggregate counts useful for import/rollout diagnostics.
func (p *ThreadProjection) Stats() (threads int, entries int, replies int) {
	p.RLock()
	defer p.RUnlock()
	threads = len(p.byThread)
	for _, threadEntries := range p.byThread {
		entries += len(threadEntries)
		for _, entry := range threadEntries {
			if entry.event != 0 {
				replies++
			}
		}
	}
	return threads, entries, replies
}

// ParticipantIDs returns current reply authors once each,
// independent of the bounded display preview. Erased authors are excluded.
// Pass an empty rootAuthorID when Room Timeline cannot resolve the root author.
func (p *ThreadProjection) ParticipantIDs(rootEventID, rootAuthorID string) []string {
	p.RLock()
	defer p.RUnlock()
	summary := p.summaryLocked(rootEventID)
	if summary == nil {
		return nil
	}
	ids, _ := p.replyParticipantsLocked(summary, rootAuthorID, len(summary.participants))
	return ids
}

// replyParticipantsLocked returns distinct current reply authors. Put the root
// author first only if they replied, so a caller can add the root author to a
// bounded preview without counting them twice. The caller holds p.RLock.
func (p *ThreadProjection) replyParticipantsLocked(summary *threadSummary, rootAuthorID string, limit int) ([]string, int) {
	count := len(summary.participants)
	if count == 0 {
		return nil, 0
	}
	rootActor, _ := p.principalIDs.Lookup(rootAuthorID)
	_, rootReplied := summary.participantIndex[rootActor]
	if summary.participantIndex == nil {
		rootReplied = slices.ContainsFunc(summary.participants, func(participant threadParticipant) bool {
			return participant.actor == rootActor
		})
	}
	ids := make([]string, 0, min(count, limit))
	if rootReplied {
		ids = append(ids, rootAuthorID)
	}
	for _, participant := range summary.participants {
		if len(ids) == limit {
			break
		}
		id := p.principalIDs.Resolve(participant.actor)
		if !rootReplied || id != rootAuthorID {
			ids = append(ids, id)
		}
	}
	return ids, count
}
