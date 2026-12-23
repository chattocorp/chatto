package core

import (
	"cmp"
	"fmt"
	"slices"
	"time"
	"unsafe"

	evtv1 "github.com/chattocorp/chatto/cli/internal/pb/chatto/core/evt/v1"
	notificationv1 "github.com/chattocorp/chatto/cli/internal/pb/chatto/core/notification/v1"
	projectionv1 "github.com/chattocorp/chatto/cli/internal/pb/chatto/core/projection/v1"
)

// badgeCause is one notification cause that can resolve to Badge.
type badgeCause uint8

const (
	badgeCauseRoomMessage badgeCause = iota
	badgeCauseDirectMessage
	badgeCauseFollowedThread
	badgeCauseDirectMention
	badgeCauseRoleMention
	badgeCauseHereMention
	badgeCauseAllMention
	badgeCauseReply
	badgeCauseCount
)

// badgeCauseSignals holds one content-free signal per cause. The delivery-mode
// lookup only inspects the signal variant, so these values avoid allocating a
// signal for every evaluated source.
var badgeCauseSignals = [badgeCauseCount]*notificationv1.NotificationSignal{
	badgeCauseRoomMessage:    {Kind: &notificationv1.NotificationSignal_RoomMessageReceived{RoomMessageReceived: &notificationv1.RoomMessageReceived{}}},
	badgeCauseDirectMessage:  {Kind: &notificationv1.NotificationSignal_DirectMessageReceived{DirectMessageReceived: &notificationv1.DirectMessageReceived{}}},
	badgeCauseFollowedThread: {Kind: &notificationv1.NotificationSignal_FollowedThreadActivity{FollowedThreadActivity: &notificationv1.FollowedThreadActivity{}}},
	badgeCauseDirectMention:  {Kind: &notificationv1.NotificationSignal_DirectMentionReceived{DirectMentionReceived: &notificationv1.DirectMentionReceived{}}},
	badgeCauseRoleMention:    {Kind: &notificationv1.NotificationSignal_RoleMentionReceived{RoleMentionReceived: &notificationv1.RoleMentionReceived{}}},
	badgeCauseHereMention:    {Kind: &notificationv1.NotificationSignal_HereMentionReceived{HereMentionReceived: &notificationv1.HereMentionReceived{}}},
	badgeCauseAllMention:     {Kind: &notificationv1.NotificationSignal_AllMentionReceived{AllMentionReceived: &notificationv1.AllMentionReceived{}}},
	badgeCauseReply:          {Kind: &notificationv1.NotificationSignal_ReplyReceived{ReplyReceived: &notificationv1.ReplyReceived{}}},
}

// badgeSourceKind identifies the cause of one targeted Badge source. Root
// messages and followed-thread replies are not targeted; they are found
// through the room's root and reply lists.
type badgeSourceKind uint8

const (
	badgeSourceDirectMention badgeSourceKind = iota + 1
	badgeSourceRoleMention
	badgeSourceHereMention
	badgeSourceAllMention
	badgeSourceReply
	legacyBadgeSourceReaction // Reserved for snapshots that indexed reactions.
	// badgeSourceFirstThreadReply is the first reply in a thread, addressed to
	// the thread root's author. Posting that reply auto-follows the author
	// only after the reply, so the follow range misses it; this source covers
	// it unless the author has explicitly unfollowed the thread.
	badgeSourceFirstThreadReply
)

func (kind badgeSourceKind) cause() (badgeCause, bool) {
	switch kind {
	case badgeSourceDirectMention:
		return badgeCauseDirectMention, true
	case badgeSourceRoleMention:
		return badgeCauseRoleMention, true
	case badgeSourceHereMention:
		return badgeCauseHereMention, true
	case badgeSourceAllMention:
		return badgeCauseAllMention, true
	case badgeSourceReply:
		return badgeCauseReply, true
	case badgeSourceFirstThreadReply:
		return badgeCauseFollowedThread, true
	default:
		return 0, false
	}
}

func badgeSourceKindForMention(mention *evtv1.MessageMention) badgeSourceKind {
	switch mention.GetCause().(type) {
	case *evtv1.MessageMention_Direct:
		return badgeSourceDirectMention
	case *evtv1.MessageMention_Role:
		return badgeSourceRoleMention
	case *evtv1.MessageMention_Here:
		return badgeSourceHereMention
	case *evtv1.MessageMention_All:
		return badgeSourceAllMention
	default:
		return 0
	}
}

// badgeMessageSource keeps the fields needed to trim and scan recent posts.
// Timeline owns the post metadata beyond the attention window.
type badgeMessageSource struct {
	seq       uint64
	createdAt int64
	message   eventHandle
	actor     badgeHandle
}

// badgeTargetedSource is one source addressed to one user. Its scope is the
// thread of its message.
type badgeTargetedSource struct {
	seq       uint64
	createdAt int64
	message   eventHandle
	kind      badgeSourceKind
}

// badgeRoomSources holds one room's Badge sources. Every list is in stream
// order and holds only sources younger than notificationTTL at the time of the
// latest append. Message and thread handles are eventIDs handles; user handles
// are ids handles.
type badgeRoomSources struct {
	roots   []badgeMessageSource
	replies map[eventHandle][]badgeMessageSource
	// targeted maps a user to their sources per scope: zero for the room, or
	// a thread root handle.
	targeted map[badgeHandle]map[eventHandle][]badgeTargetedSource
	// appends counts appends since the room's last sweep of quiet lists.
	appends int
}

// badgeSweepInterval is the number of appends to a room after which its
// reply and targeted lists are swept for expired sources. Appending only trims
// the list that grows, so quiet threads need the sweep.
const badgeSweepInterval = 512

type badgeMembershipKey struct {
	user badgeHandle
	room badgeHandle
}

// notificationBadgeSources indexes recent sources of Badge attention.
// Timeline supplies post metadata, including authors of older messages.
// Decisions read under the content-view barrier. The component lock also
// protects snapshots and admin estimates from concurrent writes.
type notificationBadgeSources struct {
	// ids interns user and room IDs.
	ids projectionIDTable[badgeIDKind]
	// Timeline, Threads and notification sources share message and root handles.
	eventIDs *eventIDTable
	timeline *RoomTimelineProjection
	rooms    map[badgeHandle]*badgeRoomSources
	// memberSince holds the sequence of each current explicit membership's
	// first join. Sources at or before it predate the membership.
	memberSince map[badgeMembershipKey]uint64
	// accountSince and universalSince bound implicit universal-room
	// membership: it starts when both the account and universal access exist.
	accountSince   map[badgeHandle]uint64
	universalSince map[badgeHandle]uint64
	// latestCreatedAt is the creation time of the newest indexed source. The
	// sweep and the snapshot drop sources that are expired relative to it.
	latestCreatedAt int64
}

func newNotificationBadgeSources(timeline *RoomTimelineProjection) *notificationBadgeSources {
	return &notificationBadgeSources{
		eventIDs:       timeline.eventIDs,
		timeline:       timeline,
		rooms:          make(map[badgeHandle]*badgeRoomSources),
		memberSince:    make(map[badgeMembershipKey]uint64),
		accountSince:   make(map[badgeHandle]uint64),
		universalSince: make(map[badgeHandle]uint64),
	}
}

func (b *notificationBadgeSources) room(room badgeHandle) *badgeRoomSources {
	sources := b.rooms[room]
	if sources == nil {
		sources = &badgeRoomSources{replies: make(map[eventHandle][]badgeMessageSource), targeted: make(map[badgeHandle]map[eventHandle][]badgeTargetedSource)}
		b.rooms[room] = sources
	}
	return sources
}

// noteSource records a new source's creation time and sweeps the room's quiet
// lists every badgeSweepInterval appends.
func (b *notificationBadgeSources) noteSource(sources *badgeRoomSources, createdAt int64) {
	b.latestCreatedAt = max(b.latestCreatedAt, createdAt)
	sources.appends++
	if sources.appends < badgeSweepInterval {
		return
	}
	sources.appends = 0
	cutoff := expiredBefore(b.latestCreatedAt)
	for thread, replies := range sources.replies {
		drop := 0
		for drop < len(replies) && replies[drop].createdAt <= cutoff {
			drop++
		}
		if drop == len(replies) {
			delete(sources.replies, thread)
		} else if drop > 0 {
			sources.replies[thread] = slices.Clone(replies[drop:])
		}
	}
	for user, scopes := range sources.targeted {
		for scope, targeted := range scopes {
			drop := 0
			for drop < len(targeted) && targeted[drop].createdAt <= cutoff {
				drop++
			}
			if drop == len(targeted) {
				delete(scopes, scope)
			} else if drop > 0 {
				scopes[scope] = slices.Clone(targeted[drop:])
			}
		}
		if len(scopes) == 0 {
			delete(sources.targeted, user)
		}
	}
}

// expiredBefore returns the creation time at or before which a source is
// older than notificationTTL relative to now.
func expiredBefore(now int64) int64 {
	return now - int64(notificationTTL)
}

func appendBadgeMessage(list []badgeMessageSource, source badgeMessageSource) []badgeMessageSource {
	cutoff := expiredBefore(source.createdAt)
	for len(list) > 0 && list[0].createdAt <= cutoff {
		list = list[1:]
	}
	return append(list, source)
}

// addTargeted appends a targeted source and drops expired sources from the
// front of the list.
func (b *notificationBadgeSources) addTargeted(sources *badgeRoomSources, user badgeHandle, scope eventHandle, source badgeTargetedSource) {
	scopes := sources.targeted[user]
	if scopes == nil {
		scopes = make(map[eventHandle][]badgeTargetedSource)
		sources.targeted[user] = scopes
	}
	list := scopes[scope]
	cutoff := expiredBefore(source.createdAt)
	drop := 0
	for drop < len(list) && list[drop].createdAt <= cutoff {
		drop++
	}
	scopes[scope] = append(list[drop:], source)
}

// apply indexes one decision-projection fact.
func (b *notificationBadgeSources) apply(event *evtv1.Event, seq uint64, firstReply bool) {
	switch payload := event.GetEvent().(type) {
	case *evtv1.Event_MessagePosted:
		b.applyMessagePosted(event, payload.MessagePosted, seq, firstReply)
	case *evtv1.Event_UserJoinedRoom:
		if event.GetActorId() != "" && payload.UserJoinedRoom.GetRoomId() != "" {
			key := badgeMembershipKey{user: b.ids.Intern(event.GetActorId()), room: b.ids.Intern(payload.UserJoinedRoom.GetRoomId())}
			if _, member := b.memberSince[key]; !member {
				b.memberSince[key] = seq
			}
		}
	case *evtv1.Event_UserLeftRoom, *evtv1.Event_RoomMemberRemoved:
		if left, ok := RoomDepartureOf(event); ok {
			b.endMembership(left.UserID, left.RoomID)
		}
	case *evtv1.Event_RoomMemberBanned:
		b.endMembership(payload.RoomMemberBanned.GetUserId(), payload.RoomMemberBanned.GetRoomId())
	case *evtv1.Event_RoomUniversalChanged:
		if roomID := payload.RoomUniversalChanged.GetRoomId(); roomID != "" {
			room := b.ids.Intern(roomID)
			if payload.RoomUniversalChanged.GetUniversal() {
				if _, exists := b.universalSince[room]; !exists {
					b.universalSince[room] = seq
				}
			} else {
				delete(b.universalSince, room)
			}
		}
	case *evtv1.Event_RoomCreated:
		if room := payload.RoomCreated; room.GetUniversal() && room.GetRoomId() != "" {
			b.universalSince[b.ids.Intern(room.GetRoomId())] = seq
		}
	case *evtv1.Event_RoomDeleted:
		if room, ok := b.ids.Lookup(payload.RoomDeleted.GetRoomId()); ok {
			b.deleteRoom(room)
		}
	case *evtv1.Event_UserAccountCreated:
		if userID := payload.UserAccountCreated.GetUserId(); userID != "" {
			b.accountSince[b.ids.Intern(userID)] = seq
		}
	case *evtv1.Event_UserAccountDeleted:
		if user, ok := b.ids.Lookup(payload.UserAccountDeleted.GetUserId()); ok {
			b.deleteUser(user)
		}
	}
}

// followedThreadRecipientIDs returns the users for whom a thread reply is
// followed-thread activity, sorted: the users whose follow began before the
// reply, and for the first reply, the root author unless they unfollowed the
// thread. A follow that the reply causes, such as the automatic follow of a
// mentioned user or of the root author, begins after the reply. Thus facts
// that the index applies after the reply do not add recipients.
func (s *notificationDecisionSnapshot) followedThreadRecipientIDs(messageEventID string) []string {
	b := s.badges
	message, ok := b.eventIDs.Lookup(messageEventID)
	if !ok {
		return nil
	}
	record, exists := b.timeline.notificationPost(message)
	if !exists || record.thread == 0 {
		return nil
	}
	roomID, rootID := record.roomID, b.eventIDs.Resolve(record.thread)
	userIDs := s.threads.threadFollowersBefore(roomID, rootID, record.seq)
	if root, exists := b.timeline.notificationPost(record.thread); exists && s.threads.FollowState(root.authorID, roomID, rootID) != ThreadFollowStateUnfollowed {
		room, _ := b.ids.Lookup(record.roomID)
		author, _ := b.ids.Lookup(root.authorID)
		if sources := b.rooms[room]; sources != nil && slices.ContainsFunc(sources.targeted[author][record.thread], func(source badgeTargetedSource) bool {
			return source.kind == badgeSourceFirstThreadReply && source.message == message
		}) {
			userIDs = append(userIDs, root.authorID)
		}
	}
	slices.Sort(userIDs)
	return slices.Compact(userIDs)
}

func (b *notificationBadgeSources) endMembership(userID, roomID string) {
	user, userKnown := b.ids.Lookup(userID)
	room, roomKnown := b.ids.Lookup(roomID)
	if userKnown && roomKnown {
		delete(b.memberSince, badgeMembershipKey{user: user, room: room})
	}
}

// deleteRoom drops every indexed fact of a deleted room. Interned IDs stay in
// the append-only table.
func (b *notificationBadgeSources) deleteRoom(room badgeHandle) {
	delete(b.rooms, room)
	delete(b.universalSince, room)
	for key := range b.memberSince {
		if key.room == room {
			delete(b.memberSince, key)
		}
	}
}

// deleteUser drops the state of a deleted account. Its messages stay indexed
// as roots, replies, and reply parents for other users.
func (b *notificationBadgeSources) deleteUser(user badgeHandle) {
	delete(b.accountSince, user)
	for _, sources := range b.rooms {
		delete(sources.targeted, user)
	}
	for key := range b.memberSince {
		if key.user == user {
			delete(b.memberSince, key)
		}
	}
}

func (b *notificationBadgeSources) applyMessagePosted(event *evtv1.Event, posted *evtv1.MessagePostedEvent, seq uint64, firstReply bool) {
	if event.GetId() == "" || posted.GetRoomId() == "" {
		return
	}
	message := b.eventIDs.Intern(event.GetId())
	// The Timeline component can commit on either side of this component.
	if previous, exists := b.timeline.notificationPost(message); exists && previous.seq != seq {
		return
	}
	createdAt := eventCreatedNanos(event)
	if createdAt == 0 || posted.GetEchoOfEventId() != "" || posted.GetHistoricalImport() {
		return
	}
	thread := b.eventIDs.Intern(posted.GetInThread())
	source := badgeMessageSource{seq: seq, message: message, createdAt: createdAt, actor: b.ids.Intern(event.GetActorId())}
	sources := b.room(b.ids.Intern(posted.GetRoomId()))
	b.noteSource(sources, createdAt)
	if thread == 0 {
		sources.roots = appendBadgeMessage(sources.roots, source)
	} else {
		sources.replies[thread] = appendBadgeMessage(sources.replies[thread], source)
		if firstReply {
			if root, exists := b.timeline.notificationPost(thread); exists && root.authorID != "" && root.authorID != event.GetActorId() {
				b.addTargeted(sources, b.ids.Intern(root.authorID), thread, badgeTargetedSource{seq: seq, createdAt: createdAt, message: message, kind: badgeSourceFirstThreadReply})
			}
		}
	}
	for _, mention := range posted.GetMentions() {
		kind := badgeSourceKindForMention(mention)
		if kind == 0 || mention.GetUserId() == "" || mention.GetUserId() == event.GetActorId() {
			continue
		}
		b.addTargeted(sources, b.ids.Intern(mention.GetUserId()), thread, badgeTargetedSource{seq: seq, createdAt: createdAt, message: message, kind: kind})
	}
	if parentID := posted.GetInReplyTo(); parentID != "" {
		if parent, ok := b.eventIDs.Lookup(parentID); ok {
			if parentRecord, exists := b.timeline.notificationPost(parent); exists && parentRecord.authorID != "" && parentRecord.authorID != event.GetActorId() {
				b.addTargeted(sources, b.ids.Intern(parentRecord.authorID), thread, badgeTargetedSource{seq: seq, createdAt: createdAt, message: message, kind: badgeSourceReply})
			}
		}
	}
}

// badgeQuery asks whether a user has Badge attention in one room or thread.
type badgeQuery struct {
	userID string
	roomID string
	// threadRootEventID limits the query to one thread. An empty value asks
	// for the room, including all of its threads.
	threadRootEventID string
	// before excludes sources at or after this sequence when it is non-zero.
	// The materializer uses it to learn whether a new source turns attention
	// on.
	before uint64
	now    time.Time
	// readBoundary returns the user's read boundary for a scope of the room.
	// It must not block, because the content-view read barrier is held.
	readBoundary func(threadRootEventID string) (notificationReadBoundary, bool)
	// unretracted names a message handle that counts as not retracted. A
	// retraction compares attention with and without it to find the users
	// whose state changed.
	unretracted eventHandle
}

// hasBadgeAttention reports whether a current source gives the user Badge
// attention. A source counts only when all of these hold:
//   - its cause resolves to Badge under the user's current notification policy;
//   - the user can currently see it;
//   - it is after the start of the user's current membership, and for a
//     followed thread after the follow;
//   - the read boundary of its scope does not cover it;
//   - it is not the user's own, not retracted, and younger than notificationTTL.
//
// Each list is scanned from its newest source and stops at the first
// qualifying source or at the first source that a bound excludes.
func (s *notificationDecisionSnapshot) hasBadgeAttention(q badgeQuery) bool {
	b := s.badges
	if active := s.activeUser(q.userID); !active {
		return false
	}
	room, roomKnown := b.ids.Lookup(q.roomID)
	sources := b.rooms[room]
	if !roomKnown || sources == nil {
		return false
	}
	kind, exists := s.roomKind(q.roomID)
	if !exists {
		return false
	}
	broad := s.notificationVisibilityExists(q.userID, q.roomID)
	interaction := !broad && s.notificationInteractionVisibilityExists(q.userID, q.roomID)
	if !broad && !interaction {
		return false
	}
	user, _ := b.ids.Lookup(q.userID)
	scopeThread := eventHandle(0)
	if q.threadRootEventID != "" {
		thread, ok := b.eventIDs.Lookup(q.threadRootEventID)
		if !ok {
			return false
		}
		scopeThread = thread
	}
	cutoff := s.rooms.Membership.historyCutoff(q.roomID, q.userID)
	includes := func(thread eventHandle) bool {
		if q.threadRootEventID != "" && thread != scopeThread {
			return false
		}
		if cutoff == 0 || thread == 0 {
			return true
		}
		root, ok := b.timeline.notificationPost(thread)
		return ok && root.source && root.seq > cutoff
	}
	lower := s.badgeMembershipStart(user, room, q.userID, q.roomID)
	expired := expiredBefore(q.now.UnixNano())
	var modes badgeModeCache
	badge := func(cause badgeCause) bool {
		return modes.badge(s, q.userID, q.roomID, kind, cause)
	}
	readBoundary := func(thread eventHandle) (notificationReadBoundary, bool) {
		if q.readBoundary == nil {
			return notificationReadBoundary{}, false
		}
		return q.readBoundary(b.eventIDs.Resolve(thread))
	}
	// floor returns the highest sequence at or below which a scope's messages
	// do not count.
	floor := func(thread eventHandle, since uint64) uint64 {
		result := max(lower, since)
		if boundary, ok := readBoundary(thread); ok {
			result = max(result, boundary.targetSequence)
		}
		return result
	}
	excluded := func(seq uint64) bool { return q.before != 0 && seq >= q.before }
	// newestMessage reports whether a message list has a qualifying message
	// above the floor.
	newestMessage := func(list []badgeMessageSource, floor uint64) bool {
		for _, message := range slices.Backward(list) {
			if message.seq <= floor || message.createdAt <= expired {
				return false
			}
			if excluded(message.seq) || message.actor == user {
				continue
			}
			if message.message == q.unretracted || b.timeline.liveBadgePost(message.message) {
				return true
			}
		}
		return false
	}

	// Root activity: every root message by another member.
	rootCause := badgeCauseRoomMessage
	if s.rootMessagesAreDirect(q.roomID) {
		rootCause = badgeCauseDirectMessage
	}
	if includes(0) && broad && badge(rootCause) && newestMessage(sources.roots, floor(0, 0)) {
		return true
	}

	// Sources addressed to this user: mentions, replies, and the
	// first reply in a thread that the user started.
	for thread, targeted := range sources.targeted[user] {
		if !includes(thread) || len(targeted) == 0 {
			continue
		}
		if newest := targeted[len(targeted)-1]; newest.seq <= lower || newest.createdAt <= expired {
			continue
		}
		stop := floor(thread, 0)
		for _, source := range slices.Backward(targeted) {
			if source.seq <= stop || source.createdAt <= expired {
				break
			}
			if excluded(source.seq) {
				continue
			}
			message, exists := b.timeline.notificationPost(source.message)
			if !exists || message.seq <= cutoff || (message.retracted && source.message != q.unretracted) {
				continue
			}
			if !broad && source.kind != badgeSourceDirectMention {
				continue
			}
			if source.kind == badgeSourceFirstThreadReply && s.threads.FollowState(q.userID, q.roomID, b.eventIDs.Resolve(thread)) == ThreadFollowStateUnfollowed {
				continue
			}
			if cause, ok := source.kind.cause(); !ok || !badge(cause) {
				continue
			}
			return true
		}
	}

	// Activity in threads that the user follows, after the follow began.
	if broad && user != 0 && badge(badgeCauseFollowedThread) {
		return s.threads.anyRoomFollow(q.userID, q.roomID, func(thread eventHandle, since uint64) bool {
			replies := sources.replies[thread]
			if !includes(thread) || len(replies) == 0 {
				return false
			}
			if newest := replies[len(replies)-1]; newest.seq <= max(lower, since) || newest.createdAt <= expired {
				return false
			}
			return newestMessage(replies, floor(thread, since))
		})
	}
	return false
}

// badgeModeCache resolves each cause's delivery mode at most once per query.
type badgeModeCache struct {
	known [badgeCauseCount]bool
	value [badgeCauseCount]bool
}

func (c *badgeModeCache) badge(s *notificationDecisionSnapshot, userID, roomID string, kind RoomKind, cause badgeCause) bool {
	if !c.known[cause] {
		c.known[cause] = true
		c.value[cause] = s.effectiveNotificationMode(userID, roomID, kind, badgeCauseSignals[cause]) == evtv1.NotificationDeliveryMode_NOTIFICATION_DELIVERY_MODE_UNREAD_BADGE
	}
	return c.value[cause]
}

// badgeMembershipStart returns the sequence at which the user's current
// membership of the room began. Sources at or before it never give Badge
// attention, so joining a room does not mark its history as unread.
func (s *notificationDecisionSnapshot) badgeMembershipStart(user, room badgeHandle, userID, roomID string) uint64 {
	b := s.badges
	if s.rooms.Membership.IsMember(roomID, userID) {
		return b.memberSince[badgeMembershipKey{user: user, room: room}]
	}
	// Implicit universal-room membership begins when both the account and the
	// room's universal access exist.
	return max(b.accountSince[user], b.universalSince[room])
}

// badgeAudience returns the users whose Badge attention a message could have
// given, with the message's scope and handle: room members for a root
// message; for a thread reply, the thread's followers and root author; and the
// users addressed by a current targeted source of the message. A targeted source older than
// notificationTTL at the snapshot time does not count: it cannot give
// attention, and a snapshot restore drops it. Only users who can currently see
// the room are returned, so the result never names a room to a user outside
// it.
func (s *notificationDecisionSnapshot) badgeAudience(messageEventID string) (roomID, threadRootEventID string, message eventHandle, userIDs []string) {
	b := s.badges
	message, ok := b.eventIDs.Lookup(messageEventID)
	if !ok {
		return "", "", 0, nil
	}
	record, exists := b.timeline.notificationPost(message)
	if !exists {
		return "", "", 0, nil
	}
	if _, ok := s.roomKind(record.roomID); !ok {
		return "", "", 0, nil
	}
	roomID, threadRootEventID = record.roomID, b.eventIDs.Resolve(record.thread)
	users := make(map[string]struct{})
	if record.thread == 0 {
		for _, userID := range s.roomMemberIDs(roomID) {
			users[userID] = struct{}{}
		}
	} else {
		for _, userID := range s.threads.ThreadFollowers(roomID, threadRootEventID) {
			users[userID] = struct{}{}
		}
		if root, exists := b.timeline.notificationPost(record.thread); exists && root.authorID != "" {
			users[root.authorID] = struct{}{}
		}
	}
	room, _ := b.ids.Lookup(record.roomID)
	if sources := b.rooms[room]; sources != nil {
		expired := expiredBefore(s.at.UnixNano())
		for user, scopes := range sources.targeted {
			if slices.ContainsFunc(scopes[record.thread], func(source badgeTargetedSource) bool {
				return source.message == message && source.createdAt > expired
			}) {
				users[b.ids.Resolve(user)] = struct{}{}
			}
		}
	}
	visible := make([]string, 0, len(users))
	for _, userID := range sortedMapKeys(users) {
		if s.badgeRoomVisible(userID, roomID) {
			visible = append(visible, userID)
		}
	}
	return roomID, threadRootEventID, message, visible
}

// badgeRoomVisible reports whether the user can currently see messages in the
// room, with broad or interaction-scoped read access.
func (s *notificationDecisionSnapshot) badgeRoomVisible(userID, roomID string) bool {
	return s.notificationVisibilityExists(userID, roomID) || s.notificationInteractionVisibilityExists(userID, roomID)
}

// badgeRoomsForUser lists the rooms where the user is an explicit member, plus
// the universal channel rooms that the user can currently join.
func (s *notificationDecisionSnapshot) badgeRoomsForUser(userID string) []string {
	rooms := make(map[string]struct{})
	for _, roomID := range s.rooms.Membership.Rooms(userID) {
		rooms[roomID] = struct{}{}
	}
	for _, room := range s.rooms.Catalog.AllByKind(evtv1.RoomKind_ROOM_KIND_CHANNEL) {
		if room.GetUniversal() && s.membershipExists(userID, room.GetId()) {
			rooms[room.GetId()] = struct{}{}
		}
	}
	return sortedMapKeys(rooms)
}

// estimatedBytes approximates the retained size of the index. A shared event
// ID table is counted by the ServerContentView estimate instead.
func (b *notificationBadgeSources) estimatedBytes() int64 {
	// entry is the cost of one map entry with a key and value of these sizes.
	entry := func(key, value uintptr) int64 { return projectionCompactMapEntryOverhead + int64(key+value) }
	const (
		handle   = unsafe.Sizeof(badgeHandle(0))
		sequence = unsafe.Sizeof(uint64(0))
		list     = unsafe.Sizeof([]badgeHandle(nil))
		table    = unsafe.Sizeof(map[badgeHandle]uint64(nil))
	)
	bytes := b.ids.EstimatedBytes()
	const sourceSize = int(unsafe.Sizeof(badgeMessageSource{}))
	bytes += int64(len(b.memberSince)) * entry(unsafe.Sizeof(badgeMembershipKey{}), sequence)
	bytes += int64(len(b.accountSince)+len(b.universalSince)) * entry(handle, sequence)
	for _, sources := range b.rooms {
		bytes += entry(handle, unsafe.Sizeof(sources)) + int64(unsafe.Sizeof(*sources))
		bytes += int64(cap(sources.roots) * sourceSize)
		for _, replies := range sources.replies {
			bytes += entry(handle, list) + int64(cap(replies)*sourceSize)
		}
		for _, scopes := range sources.targeted {
			bytes += entry(handle, table) + projectionMapEntryOverhead
			for _, targeted := range scopes {
				bytes += entry(handle, list) + int64(cap(targeted)*int(unsafe.Sizeof(badgeTargetedSource{})))
			}
		}
	}
	return bytes
}

// snapshot encodes the index. Messages are in stream order and targeted
// sources are in stream order within each user, room, and scope, so restore
// rebuilds the same ordered lists.
func (b *notificationBadgeSources) snapshot() *projectionv1.NotificationBadgeSourcesSnapshot {
	snapshot := &projectionv1.NotificationBadgeSourcesSnapshot{LatestCreatedAtUnixNanos: b.latestCreatedAt}
	cutoff := expiredBefore(b.latestCreatedAt)
	appendList := func(room badgeHandle, thread eventHandle, list []badgeMessageSource) {
		var rows []*projectionv1.NotificationBadgeSourceSnapshot
		for _, source := range list {
			if source.createdAt <= cutoff {
				continue
			}
			rows = append(rows, &projectionv1.NotificationBadgeSourceSnapshot{EventId: b.eventIDs.Resolve(source.message), ActorId: b.ids.Resolve(source.actor), Sequence: source.seq, CreatedAtUnixNanos: source.createdAt})
		}
		if len(rows) > 0 {
			snapshot.Lists = append(snapshot.Lists, &projectionv1.NotificationBadgeListSnapshot{RoomId: b.ids.Resolve(room), ThreadRootEventId: b.eventIDs.Resolve(thread), Sources: rows})
		}
	}
	for _, room := range sortedHandleKeys(&b.ids, b.rooms) {
		sources := b.rooms[room]
		appendList(room, 0, sources.roots)
		for _, thread := range sortedHandleKeys(b.eventIDs, sources.replies) {
			appendList(room, thread, sources.replies[thread])
		}
		for _, user := range sortedHandleKeys(&b.ids, sources.targeted) {
			for _, thread := range sortedHandleKeys(b.eventIDs, sources.targeted[user]) {
				for _, source := range sources.targeted[user][thread] {
					if source.createdAt <= cutoff {
						continue
					}
					snapshot.Targets = append(snapshot.Targets, &projectionv1.NotificationBadgeTargetSnapshot{
						UserId: b.ids.Resolve(user), RoomId: b.ids.Resolve(room), MessageEventId: b.eventIDs.Resolve(source.message), ThreadRootEventId: b.eventIDs.Resolve(thread),
						Kind: uint32(source.kind), Sequence: source.seq, CreatedAtUnixNanos: source.createdAt,
					})
				}
			}
		}
	}
	memberships := make([]badgeMembershipKey, 0, len(b.memberSince))
	for key := range b.memberSince {
		memberships = append(memberships, key)
	}
	slices.SortFunc(memberships, b.compareMembershipKeys)
	for _, key := range memberships {
		snapshot.Memberships = append(snapshot.Memberships, &projectionv1.NotificationBadgeSinceSnapshot{
			UserId: b.ids.Resolve(key.user), RoomId: b.ids.Resolve(key.room), Sequence: b.memberSince[key],
		})
	}
	for _, user := range sortedHandleKeys(&b.ids, b.accountSince) {
		snapshot.Accounts = append(snapshot.Accounts, &projectionv1.NotificationBadgeSinceSnapshot{UserId: b.ids.Resolve(user), Sequence: b.accountSince[user]})
	}
	for _, room := range sortedHandleKeys(&b.ids, b.universalSince) {
		snapshot.UniversalRooms = append(snapshot.UniversalRooms, &projectionv1.NotificationBadgeSinceSnapshot{RoomId: b.ids.Resolve(room), Sequence: b.universalSince[room]})
	}
	return snapshot
}

func (b *notificationBadgeSources) compareMembershipKeys(a, c badgeMembershipKey) int {
	if byUser := cmp.Compare(b.ids.Resolve(a.user), b.ids.Resolve(c.user)); byUser != 0 {
		return byUser
	}
	return cmp.Compare(b.ids.Resolve(a.room), b.ids.Resolve(c.room))
}

// Restore the lists without reading Timeline. Components can restore in any order.
func restoreNotificationBadgeSources(snapshot *projectionv1.NotificationBadgeSourcesSnapshot, timeline *RoomTimelineProjection) (*notificationBadgeSources, error) {
	b := newNotificationBadgeSources(timeline)
	b.latestCreatedAt = snapshot.GetLatestCreatedAtUnixNanos()
	for _, group := range snapshot.GetLists() {
		if group.GetRoomId() == "" || len(group.GetSources()) == 0 {
			return nil, fmt.Errorf("invalid Badge source list")
		}
		room := b.room(b.ids.Intern(group.GetRoomId()))
		thread := b.eventIDs.Intern(group.GetThreadRootEventId())
		if (thread == 0 && len(room.roots) > 0) || (thread != 0 && len(room.replies[thread]) > 0) {
			return nil, fmt.Errorf("duplicate Badge source list")
		}
		list := make([]badgeMessageSource, 0, len(group.GetSources()))
		var previous uint64
		for _, row := range group.GetSources() {
			if row.GetEventId() == "" || row.GetCreatedAtUnixNanos() == 0 || row.GetSequence() <= previous {
				return nil, fmt.Errorf("invalid Badge source")
			}
			previous = row.GetSequence()
			list = append(list, badgeMessageSource{seq: previous, createdAt: row.GetCreatedAtUnixNanos(), message: b.eventIDs.Intern(row.GetEventId()), actor: b.ids.Intern(row.GetActorId())})
		}
		if thread == 0 {
			room.roots = list
		} else {
			room.replies[thread] = list
		}
	}
	for _, row := range snapshot.GetTargets() {
		kind := badgeSourceKind(row.GetKind())
		// Old snapshots can contain reaction rows. Keep the later source kinds stable.
		if kind == legacyBadgeSourceReaction {
			continue
		}
		if _, valid := kind.cause(); !valid || row.GetUserId() == "" || row.GetRoomId() == "" || row.GetMessageEventId() == "" || row.GetSequence() == 0 || row.GetCreatedAtUnixNanos() == 0 {
			return nil, fmt.Errorf("notification badge snapshot has an invalid targeted source")
		}
		source := badgeTargetedSource{
			seq: row.GetSequence(), createdAt: row.GetCreatedAtUnixNanos(), message: b.eventIDs.Intern(row.GetMessageEventId()),
			kind: kind,
		}
		b.addTargeted(b.room(b.ids.Intern(row.GetRoomId())), b.ids.Intern(row.GetUserId()), b.eventIDs.Intern(row.GetThreadRootEventId()), source)
	}
	for _, row := range snapshot.GetMemberships() {
		if row.GetUserId() == "" || row.GetRoomId() == "" {
			return nil, fmt.Errorf("notification badge snapshot has an invalid membership")
		}
		b.memberSince[badgeMembershipKey{user: b.ids.Intern(row.GetUserId()), room: b.ids.Intern(row.GetRoomId())}] = row.GetSequence()
	}
	for _, row := range snapshot.GetAccounts() {
		if row.GetUserId() == "" {
			return nil, fmt.Errorf("notification badge snapshot has an invalid account")
		}
		b.accountSince[b.ids.Intern(row.GetUserId())] = row.GetSequence()
	}
	for _, row := range snapshot.GetUniversalRooms() {
		if row.GetRoomId() == "" {
			return nil, fmt.Errorf("notification badge snapshot has an invalid universal room")
		}
		b.universalSince[b.ids.Intern(row.GetRoomId())] = row.GetSequence()
	}
	return b, nil
}
