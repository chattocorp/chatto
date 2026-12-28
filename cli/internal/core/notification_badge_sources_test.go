package core

import (
	"fmt"
	"reflect"
	"slices"
	"testing"
	"time"

	"google.golang.org/protobuf/types/known/timestamppb"

	evtv1 "github.com/chattocorp/chatto/cli/internal/pb/chatto/core/evt/v1"
)

// badgeTestFixture drives a decisionTestView with stream
// sequences and answers Badge queries against it.
type badgeTestFixture struct {
	t    *testing.T
	p    *decisionTestView
	seq  uint64
	read map[string]notificationReadBoundary
}

func newBadgeTestFixture(t *testing.T) *badgeTestFixture {
	t.Helper()
	return newBadgeTestFixtureFor(t, newDecisionTestView(nil))
}

// newBadgeTestFixtureFor prepares a room with two members in p.
func newBadgeTestFixtureFor(t *testing.T, p *decisionTestView) *badgeTestFixture {
	t.Helper()
	f := &badgeTestFixture{t: t, p: p, read: make(map[string]notificationReadBoundary)}
	f.apply(&evtv1.Event{Event: &evtv1.Event_RbacPermissionGranted{RbacPermissionGranted: rbacRolePermissionGrantedEvent(ScopeServer, "", RoleEveryone, PermMessageRead)}})
	f.apply(&evtv1.Event{Event: &evtv1.Event_RoomCreated{RoomCreated: &evtv1.RoomCreatedEvent{RoomId: "R1", Kind: evtv1.RoomKind_ROOM_KIND_CHANNEL}}})
	for _, userID := range []string{"U1", "U2"} {
		f.apply(&evtv1.Event{Event: &evtv1.Event_UserAccountCreated{UserAccountCreated: &evtv1.UserAccountCreatedEvent{UserId: userID}}})
		f.apply(&evtv1.Event{ActorId: userID, Event: &evtv1.Event_UserJoinedRoom{UserJoinedRoom: &evtv1.UserJoinedRoomEvent{RoomId: "R1"}}})
	}
	return f
}

// apply appends one fact and returns its stream sequence.
func (f *badgeTestFixture) apply(event *evtv1.Event) uint64 {
	f.t.Helper()
	f.seq++
	if event.CreatedAt == nil {
		event.CreatedAt = timestamppb.Now()
	}
	if err := f.p.Apply(event, f.seq); err != nil {
		f.t.Fatalf("apply %T: %v", event.GetEvent(), err)
	}
	return f.seq
}

func (f *badgeTestFixture) post(id, actorID, inThread string, mentions ...*evtv1.MessageMention) uint64 {
	f.t.Helper()
	return f.apply(&evtv1.Event{Id: id, ActorId: actorID, Event: &evtv1.Event_MessagePosted{MessagePosted: &evtv1.MessagePostedEvent{
		RoomId: "R1", InThread: inThread, AuthorId: actorID, Mentions: mentions,
	}}})
}

func (f *badgeTestFixture) setMode(userID string, modes *evtv1.NotificationDeliveryModes) {
	f.t.Helper()
	room := "R1"
	f.apply(&evtv1.Event{Event: &evtv1.Event_UserNotificationPolicyChanged{UserNotificationPolicyChanged: &evtv1.UserNotificationPolicyChangedEvent{
		UserId: userID, RoomId: &room, Overrides: modes,
	}}})
}

func (f *badgeTestFixture) unread(userID, threadRootEventID string) bool {
	f.t.Helper()
	return badgeUnread(f.t, f.p, badgeQuery{
		userID: userID, roomID: "R1", threadRootEventID: threadRootEventID, now: time.Now(),
		readBoundary: func(thread string) (notificationReadBoundary, bool) {
			boundary, ok := f.read[userID+"/"+thread]
			return boundary, ok
		},
	})
}

func badgeUnread(t *testing.T, p *decisionTestView, query badgeQuery) bool {
	t.Helper()
	var unread bool
	if err := p.withCurrent(query.now, func(snapshot *notificationDecisionSnapshot) error {
		unread = snapshot.hasBadgeAttention(query)
		return nil
	}); err != nil {
		t.Fatalf("withCurrent: %v", err)
	}
	return unread
}

var badgeMode = evtv1.NotificationDeliveryMode_NOTIFICATION_DELIVERY_MODE_UNREAD_BADGE.Enum()

func TestBadgeRootMessageAttentionFollowsCurrentState(t *testing.T) {
	f := newBadgeTestFixture(t)
	if f.unread("U1", "") {
		t.Fatal("empty room has Badge attention")
	}
	own := f.post("OWN", "U1", "")
	if f.unread("U1", "") {
		t.Fatal("the user's own message gave Badge attention")
	}
	f.post("OTHER", "U2", "")
	if !f.unread("U1", "") {
		t.Fatal("another member's root message gave no Badge attention")
	}
	f.setMode("U1", &evtv1.NotificationDeliveryModes{RoomMessages: evtv1.NotificationDeliveryMode_NOTIFICATION_DELIVERY_MODE_OFF.Enum()})
	if f.unread("U1", "") {
		t.Fatal("Badge attention remained after switching room messages Off")
	}
	f.setMode("U1", &evtv1.NotificationDeliveryModes{})
	if !f.unread("U1", "") {
		t.Fatal("Badge attention did not return with the default policy")
	}
	f.read["U1/"] = notificationReadBoundary{targetSequence: f.seq}
	if f.unread("U1", "") {
		t.Fatal("read boundary did not cover the root message")
	}
	delete(f.read, "U1/")
	f.apply(&evtv1.Event{Event: &evtv1.Event_MessageRetracted{MessageRetracted: &evtv1.MessageRetractedEvent{RoomId: "R1", EventId: "OTHER"}}})
	if f.unread("U1", "") {
		t.Fatal("retracted root message still gave Badge attention")
	}
	_ = own
}

func TestBadgeIgnoresSourcesBeforeMembershipStarts(t *testing.T) {
	f := newBadgeTestFixture(t)
	f.post("BEFORE", "U2", "")
	f.apply(&evtv1.Event{Event: &evtv1.Event_UserAccountCreated{UserAccountCreated: &evtv1.UserAccountCreatedEvent{UserId: "U3"}}})
	f.apply(&evtv1.Event{ActorId: "U3", Event: &evtv1.Event_UserJoinedRoom{UserJoinedRoom: &evtv1.UserJoinedRoomEvent{RoomId: "R1"}}})
	if f.unread("U3", "") {
		t.Fatal("a message from before the join gave Badge attention")
	}
	f.post("AFTER", "U2", "")
	if !f.unread("U3", "") {
		t.Fatal("a message after the join gave no Badge attention")
	}
}

func TestBadgeUniversalMembershipStartsWithTheAccount(t *testing.T) {
	f := newBadgeTestFixture(t)
	f.apply(&evtv1.Event{Event: &evtv1.Event_RoomCreated{RoomCreated: &evtv1.RoomCreatedEvent{RoomId: "R2", Kind: evtv1.RoomKind_ROOM_KIND_CHANNEL, Universal: true}}})
	f.apply(&evtv1.Event{Event: &evtv1.Event_RbacPermissionGranted{RbacPermissionGranted: rbacRolePermissionGrantedEvent(ScopeServer, "", RoleEveryone, PermRoomJoin)}})
	f.apply(&evtv1.Event{Id: "OLD", ActorId: "U2", Event: &evtv1.Event_MessagePosted{MessagePosted: &evtv1.MessagePostedEvent{RoomId: "R2", AuthorId: "U2"}}})
	f.apply(&evtv1.Event{Event: &evtv1.Event_UserAccountCreated{UserAccountCreated: &evtv1.UserAccountCreatedEvent{UserId: "U3"}}})
	query := badgeQuery{userID: "U3", roomID: "R2", now: time.Now()}
	if badgeUnread(t, f.p, query) {
		t.Fatal("a universal-room message from before the account gave Badge attention")
	}
	f.apply(&evtv1.Event{Id: "NEW", ActorId: "U2", Event: &evtv1.Event_MessagePosted{MessagePosted: &evtv1.MessagePostedEvent{RoomId: "R2", AuthorId: "U2"}}})
	if !badgeUnread(t, f.p, query) {
		t.Fatal("a universal-room message after the account gave no Badge attention")
	}
}

func TestBadgeFollowedThreadCountsRepliesAfterTheFollow(t *testing.T) {
	f := newBadgeTestFixture(t)
	f.setMode("U1", &evtv1.NotificationDeliveryModes{RoomMessages: evtv1.NotificationDeliveryMode_NOTIFICATION_DELIVERY_MODE_OFF.Enum(), FollowedThreads: badgeMode})
	f.post("ROOT", "U2", "")
	f.post("EARLY", "U2", "ROOT")
	f.apply(&evtv1.Event{Event: &evtv1.Event_ThreadFollowed{ThreadFollowed: &evtv1.ThreadFollowedEvent{RoomId: "R1", ThreadRootEventId: "ROOT", UserId: "U1"}}})
	if f.unread("U1", "ROOT") || f.unread("U1", "") {
		t.Fatal("a reply from before the follow gave Badge attention")
	}
	f.post("LATE", "U2", "ROOT")
	if !f.unread("U1", "ROOT") || !f.unread("U1", "") {
		t.Fatal("a reply after the follow gave no thread and room Badge attention")
	}
	f.read["U1/ROOT"] = notificationReadBoundary{targetSequence: f.seq}
	if f.unread("U1", "") {
		t.Fatal("the thread read boundary did not cover the reply")
	}
	delete(f.read, "U1/ROOT")
	f.apply(&evtv1.Event{Event: &evtv1.Event_ThreadUnfollowed{ThreadUnfollowed: &evtv1.ThreadUnfollowedEvent{RoomId: "R1", ThreadRootEventId: "ROOT", UserId: "U1"}}})
	if f.unread("U1", "ROOT") {
		t.Fatal("followed-thread attention remained after the unfollow")
	}
}

func TestBadgeFirstReplyAddressesTheRootAuthor(t *testing.T) {
	f := newBadgeTestFixture(t)
	f.setMode("U1", &evtv1.NotificationDeliveryModes{FollowedThreads: badgeMode})
	f.post("ROOT", "U1", "")
	f.post("FIRST", "U2", "ROOT")
	// Posting the first reply auto-follows the root author after the reply.
	f.apply(&evtv1.Event{Event: &evtv1.Event_ThreadFollowed{ThreadFollowed: &evtv1.ThreadFollowedEvent{RoomId: "R1", ThreadRootEventId: "ROOT", UserId: "U1"}}})
	if !f.unread("U1", "ROOT") {
		t.Fatal("the first reply gave the root author no Badge attention")
	}
	f.apply(&evtv1.Event{Event: &evtv1.Event_ThreadUnfollowed{ThreadUnfollowed: &evtv1.ThreadUnfollowedEvent{RoomId: "R1", ThreadRootEventId: "ROOT", UserId: "U1"}}})
	if f.unread("U1", "ROOT") {
		t.Fatal("the first reply still gave attention after an explicit unfollow")
	}
}

func TestBadgeIgnoresReactionsWithLegacyPolicy(t *testing.T) {
	f := newBadgeTestFixture(t)
	f.setMode("U1", &evtv1.NotificationDeliveryModes{Reactions: badgeMode})
	f.post("MINE", "U1", "")
	f.apply(&evtv1.Event{Id: "REACT", ActorId: "U2", Event: &evtv1.Event_ReactionAdded{ReactionAdded: &evtv1.ReactionAddedEvent{RoomId: "R1", MessageEventId: "MINE", Emoji: "star"}}})
	if f.unread("U1", "") {
		t.Fatal("a reaction gave Badge attention")
	}
}

func TestBadgeBeforeBoundExcludesLaterSources(t *testing.T) {
	f := newBadgeTestFixture(t)
	source := f.post("SOURCE", "U2", "")
	query := badgeQuery{userID: "U1", roomID: "R1", now: time.Now(), before: source}
	if badgeUnread(t, f.p, query) {
		t.Fatal("the before bound did not exclude the source")
	}
	query.before = 0
	if !badgeUnread(t, f.p, query) {
		t.Fatal("the source gave no Badge attention without a before bound")
	}
}

func TestBadgeSourcesSurviveSnapshotRestore(t *testing.T) {
	f := newBadgeTestFixture(t)
	f.setMode("U1", &evtv1.NotificationDeliveryModes{FollowedThreads: badgeMode, Reactions: badgeMode, DirectMentions: badgeMode})
	f.post("ROOT", "U1", "")
	f.post("REPLY", "U2", "ROOT", &evtv1.MessageMention{UserId: "U1", Cause: &evtv1.MessageMention_Direct{Direct: &evtv1.DirectUserMention{}}})
	f.apply(&evtv1.Event{Event: &evtv1.Event_ThreadFollowed{ThreadFollowed: &evtv1.ThreadFollowedEvent{RoomId: "R1", ThreadRootEventId: "ROOT", UserId: "U1"}}})
	f.apply(&evtv1.Event{Id: "REACT", ActorId: "U2", Event: &evtv1.Event_ReactionAdded{ReactionAdded: &evtv1.ReactionAddedEvent{RoomId: "R1", MessageEventId: "ROOT", Emoji: "tada"}}})
	f.post("ROOT2", "U2", "")
	f.apply(&evtv1.Event{Event: &evtv1.Event_MessageRetracted{MessageRetracted: &evtv1.MessageRetractedEvent{RoomId: "R1", EventId: "ROOT2"}}})

	data, err := f.p.view.SnapshotComponents()
	if err != nil {
		t.Fatalf("Snapshot: %v", err)
	}
	restored := newDecisionTestView(nil)
	if err := restored.view.RestoreComponents(data); err != nil {
		t.Fatalf("Restore: %v", err)
	}
	again, err := restored.view.SnapshotComponents()
	if err != nil {
		t.Fatalf("Snapshot after restore: %v", err)
	}
	if !reflect.DeepEqual(data, again) {
		t.Fatal("restored snapshot differs from the original")
	}
	for _, query := range []badgeQuery{
		{userID: "U1", roomID: "R1"},
		{userID: "U1", roomID: "R1", threadRootEventID: "ROOT"},
		{userID: "U2", roomID: "R1"},
	} {
		query.now = time.Now()
		if got, want := badgeUnread(t, restored, query), badgeUnread(t, f.p, query); got != want {
			t.Fatalf("restored Badge for %+v = %v, want %v", query, got, want)
		}
	}
}

// BenchmarkBadgeAttentionFromStore replays a real EVT stream into the
// content components for notifications and measures room-level Badge evaluation
// for every (member, room) pair, as a room list does. Set
// CHATTO_BENCH_EVT_STORE_DIR to a copied NATS data directory.
func BenchmarkBadgeAttentionFromStore(b *testing.B) {
	fixture := loadProjectionBenchmarkStoreFixture(b, projectionBenchmarkStoreDir(b))
	targets, err := replayProjectionBenchmarkFixture(fixture, "notification_decisions")
	if err != nil {
		b.Fatal(err)
	}
	p := targets[0].projection.(*decisionTestView)
	var queries []badgeQuery
	now := time.Now()
	if err := p.withCurrent(now, func(snapshot *notificationDecisionSnapshot) error {
		for room := range snapshot.badges.rooms {
			roomID := snapshot.badges.ids.Resolve(room)
			for _, userID := range uniqueSortedStrings(snapshot.roomCandidates(roomID)) {
				queries = append(queries, badgeQuery{userID: userID, roomID: roomID, now: now})
			}
		}
		return nil
	}); err != nil {
		b.Fatal(err)
	}
	if len(queries) == 0 {
		b.Skip("store has no rooms with Badge sources")
	}
	b.Logf("%d member-room pairs", len(queries))
	b.ReportAllocs()
	b.ResetTimer()
	for i := range b.N {
		query := queries[i%len(queries)]
		_ = p.withCurrent(now, func(snapshot *notificationDecisionSnapshot) error {
			snapshot.hasBadgeAttention(query)
			return nil
		})
	}
}

func TestBadgeRepeatedJoinKeepsTheMembershipStart(t *testing.T) {
	f := newBadgeTestFixture(t)
	f.post("AFTER-JOIN", "U2", "")
	f.apply(&evtv1.Event{ActorId: "U1", Event: &evtv1.Event_UserJoinedRoom{UserJoinedRoom: &evtv1.UserJoinedRoomEvent{RoomId: "R1"}}})
	if !f.unread("U1", "") {
		t.Fatal("a repeated join hid a message posted during the membership")
	}
}

func TestBadgeIgnoresSourcesWithoutCreationTime(t *testing.T) {
	f := newBadgeTestFixture(t)
	f.seq++
	if err := f.p.Apply(&evtv1.Event{Id: "UNDATED", ActorId: "U2", Event: &evtv1.Event_MessagePosted{MessagePosted: &evtv1.MessagePostedEvent{RoomId: "R1", AuthorId: "U2"}}}, f.seq); err != nil {
		t.Fatal(err)
	}
	if f.unread("U1", "") {
		t.Fatal("a message without a creation time gave Badge attention")
	}
}

func TestBadgeListsDropExpiredSources(t *testing.T) {
	f := newBadgeTestFixture(t)
	mention := &evtv1.MessageMention{UserId: "U1", Cause: &evtv1.MessageMention_Direct{Direct: &evtv1.DirectUserMention{}}}
	old := timestamppb.New(time.Now().Add(-notificationTTL - time.Hour))
	f.apply(&evtv1.Event{Id: "OLD", ActorId: "U2", CreatedAt: old, Event: &evtv1.Event_MessagePosted{MessagePosted: &evtv1.MessagePostedEvent{RoomId: "R1", AuthorId: "U2", Mentions: []*evtv1.MessageMention{mention}}}})
	f.post("NEW", "U2", "", mention)
	var roots, targeted int
	_ = f.p.withCurrent(time.Now(), func(snapshot *notificationDecisionSnapshot) error {
		b := snapshot.badges
		room, _ := b.ids.Lookup("R1")
		user, _ := b.ids.Lookup("U1")
		roots = len(b.rooms[room].roots)
		targeted = len(b.rooms[room].targeted[user][0])
		return nil
	})
	if roots != 1 || targeted != 1 {
		t.Fatalf("roots=%d targeted=%d, want expired sources dropped (1, 1)", roots, targeted)
	}
}

func TestBadgeSweepDropsExpiredSourcesOfQuietThreads(t *testing.T) {
	f := newBadgeTestFixture(t)
	old := timestamppb.New(time.Now().Add(-notificationTTL - time.Hour))
	f.apply(&evtv1.Event{Id: "ROOT", ActorId: "U1", CreatedAt: old, Event: &evtv1.Event_MessagePosted{MessagePosted: &evtv1.MessagePostedEvent{RoomId: "R1", AuthorId: "U1"}}})
	f.apply(&evtv1.Event{Id: "REPLY", ActorId: "U2", CreatedAt: old, Event: &evtv1.Event_MessagePosted{MessagePosted: &evtv1.MessagePostedEvent{
		RoomId: "R1", AuthorId: "U2", InThread: "ROOT",
		Mentions: []*evtv1.MessageMention{{UserId: "U1", Cause: &evtv1.MessageMention_Direct{Direct: &evtv1.DirectUserMention{}}}},
	}}})
	for i := range badgeSweepInterval {
		f.post(fmt.Sprintf("NEW-%d", i), "U2", "")
	}
	var replies, scopes int
	_ = f.p.withCurrent(time.Now(), func(snapshot *notificationDecisionSnapshot) error {
		b := snapshot.badges
		room, _ := b.ids.Lookup("R1")
		user, _ := b.ids.Lookup("U1")
		replies = len(b.rooms[room].replies)
		scopes = len(b.rooms[room].targeted[user])
		return nil
	})
	if replies != 0 || scopes != 0 {
		t.Fatalf("after a sweep: %d reply lists and %d targeted scopes, want the expired thread dropped", replies, scopes)
	}
}

func TestBadgeUnretractedQueryCountsTheRetractedMessage(t *testing.T) {
	f := newBadgeTestFixture(t)
	f.setMode("U1", &evtv1.NotificationDeliveryModes{DirectMentions: badgeMode})
	f.post("MENTION", "U2", "", &evtv1.MessageMention{UserId: "U1", Cause: &evtv1.MessageMention_Direct{Direct: &evtv1.DirectUserMention{}}})
	f.apply(&evtv1.Event{Event: &evtv1.Event_MessageRetracted{MessageRetracted: &evtv1.MessageRetractedEvent{RoomId: "R1", EventId: "MENTION"}}})
	if f.unread("U1", "") {
		t.Fatal("a retracted mention gave Badge attention")
	}
	var live bool
	_ = f.p.withCurrent(time.Now(), func(snapshot *notificationDecisionSnapshot) error {
		_, _, message, users := snapshot.badgeAudience("MENTION")
		if !slices.Contains(users, "U1") {
			t.Fatalf("audience %v omits the mentioned user", users)
		}
		live = snapshot.hasBadgeAttention(badgeQuery{
			userID: "U1", roomID: "R1", now: time.Now(), unretracted: message,
			readBoundary: func(thread string) (notificationReadBoundary, bool) {
				boundary, ok := f.read["U1/"+thread]
				return boundary, ok
			},
		})
		return nil
	})
	if !live {
		t.Fatal("attention with the message counted as live is off, so the retraction would send no hint")
	}
}

func (p *ThreadProjection) postedReplyCount(rootID string) uint64 {
	p.RLock()
	defer p.RUnlock()
	root, _ := p.eventIDs.Lookup(rootID)
	return uint64(len(p.byThread[root]))
}

func threadFollowEvent(userID, rootID string, follow bool) *evtv1.Event {
	if follow {
		return &evtv1.Event{Event: &evtv1.Event_ThreadFollowed{ThreadFollowed: &evtv1.ThreadFollowedEvent{RoomId: "R1", ThreadRootEventId: rootID, UserId: userID}}}
	}
	return &evtv1.Event{Event: &evtv1.Event_ThreadUnfollowed{ThreadUnfollowed: &evtv1.ThreadUnfollowedEvent{RoomId: "R1", ThreadRootEventId: rootID, UserId: userID}}}
}

// threadState reads the follow state, followers, and reply count of ROOT.
func threadState(t *testing.T, p *decisionTestView, userID string) (ThreadFollowState, []string, uint64) {
	t.Helper()
	var (
		state     ThreadFollowState
		followers []string
		replies   uint64
	)
	if err := p.withCurrent(time.Now(), func(snapshot *notificationDecisionSnapshot) error {
		state = snapshot.threads.FollowState(userID, "R1", "ROOT")
		followers = snapshot.threads.ThreadFollowers("R1", "ROOT")
		replies = snapshot.threads.postedReplyCount("ROOT")
		return nil
	}); err != nil {
		t.Fatalf("withCurrent: %v", err)
	}
	return state, followers, replies
}

func TestNotificationThreadFollowStateTransitions(t *testing.T) {
	f := newBadgeTestFixture(t)
	f.post("ROOT", "U1", "")
	f.post("REPLY-1", "U2", "ROOT")
	f.post("REPLY-2", "U1", "ROOT")
	for _, event := range []*evtv1.Event{
		threadFollowEvent("U2", "ROOT", true),
		threadFollowEvent("U1", "ROOT", true),
		threadFollowEvent("U1", "ROOT", false),
		threadFollowEvent("U1", "ROOT", true),
		threadFollowEvent("U3", "ROOT", false),
	} {
		f.apply(event)
	}

	state, followers, replies := threadState(t, f.p, "U1")
	if state != ThreadFollowStateFollowing || !slices.Equal(followers, []string{"U1", "U2"}) || replies != 2 {
		t.Fatalf("U1 state=%q followers=%v replies=%d; want following, [U1 U2], 2", state, followers, replies)
	}
	if state, _, _ := threadState(t, f.p, "U3"); state != ThreadFollowStateUnfollowed {
		t.Fatalf("U3 state = %q, want unfollowed", state)
	}
	if state, _, _ := threadState(t, f.p, "U-UNKNOWN"); state != ThreadFollowStateNone {
		t.Fatalf("unknown user state = %q, want none", state)
	}
	f.apply(threadFollowEvent("U2", "ROOT", false))
	if _, followers, _ := threadState(t, f.p, "U2"); !slices.Equal(followers, []string{"U1"}) {
		t.Fatalf("followers after U2 unfollow = %v, want [U1]", followers)
	}
}

// TestNotificationDecisionsShareEventIDsAcrossRestore verifies that the
// source component adds no event IDs that the content view already holds
// and keeps sharing the table after a snapshot restore.
func TestNotificationDecisionsShareEventIDsAcrossRestore(t *testing.T) {
	eventIDs := newEventIDTable()
	timeline := newRoomTimelineProjection(eventIDs)
	f := newBadgeTestFixtureFor(t, newDecisionTestView(eventIDs))
	f.setMode("U1", &evtv1.NotificationDeliveryModes{FollowedThreads: badgeMode, Reactions: badgeMode})
	posts := []*evtv1.Event{
		postedEvent(postedOpts{envelopeID: "ROOT", roomID: "R1", actorID: "U1"}),
		postedEvent(postedOpts{envelopeID: "REPLY", roomID: "R1", actorID: "U2", inThread: "ROOT"}),
	}
	for i, event := range posts {
		event.CreatedAt = timestamppb.Now()
		if err := timeline.Apply(event, uint64(i+1)); err != nil {
			t.Fatalf("apply timeline: %v", err)
		}
	}
	known := eventIDs.Len()
	for _, event := range posts {
		f.apply(event)
	}
	f.apply(threadFollowEvent("U1", "ROOT", true))
	f.apply(&evtv1.Event{Id: "REACT", ActorId: "U2", Event: &evtv1.Event_ReactionAdded{ReactionAdded: &evtv1.ReactionAddedEvent{RoomId: "R1", MessageEventId: "ROOT", Emoji: "tada"}}})
	if got := eventIDs.Len(); got != known {
		t.Fatalf("shared event IDs after decision replay = %d, want %d", got, known)
	}

	data, err := f.p.view.SnapshotComponents()
	if err != nil {
		t.Fatalf("Snapshot: %v", err)
	}
	restored := newDecisionTestView(eventIDs)
	if err := restored.view.RestoreComponents(data); err != nil {
		t.Fatalf("Restore: %v", err)
	}
	if restored.badges.eventIDs != eventIDs || eventIDs.Len() != known {
		t.Fatalf("restore used table %p with %d IDs, want shared table with %d IDs", restored.badges.eventIDs, eventIDs.Len(), known)
	}
	again, err := restored.view.SnapshotComponents()
	if err != nil {
		t.Fatalf("Snapshot after restore: %v", err)
	}
	if !reflect.DeepEqual(data, again) {
		t.Fatal("restored snapshot differs from the original")
	}
	if state, followers, replies := threadState(t, restored, "U1"); state != ThreadFollowStateFollowing || !slices.Equal(followers, []string{"U1"}) || replies != 1 {
		t.Fatalf("restored thread state = %q, %v, %d; want following, [U1], 1", state, followers, replies)
	}
	query := badgeQuery{userID: "U1", roomID: "R1", now: time.Now()}
	if !badgeUnread(t, restored, query) || !badgeUnread(t, f.p, query) {
		t.Fatal("restored projection lost Badge attention from the reply")
	}
}

func TestBadgeRoomDeletionClearsMessageRecords(t *testing.T) {
	f := newBadgeTestFixture(t)
	f.post("ROOT", "U1", "")
	f.apply(&evtv1.Event{Id: "REACT", ActorId: "U2", Event: &evtv1.Event_ReactionAdded{ReactionAdded: &evtv1.ReactionAddedEvent{RoomId: "R1", MessageEventId: "ROOT", Emoji: "tada"}}})
	f.apply(&evtv1.Event{Event: &evtv1.Event_RoomDeleted{RoomDeleted: &evtv1.RoomDeletedEvent{RoomId: "R1"}}})

	if err := f.p.withCurrent(time.Now(), func(snapshot *notificationDecisionSnapshot) error {
		if roomID, _, _, users := snapshot.badgeAudience("ROOT"); roomID != "" || len(users) != 0 {
			t.Fatalf("badgeAudience after room deletion = %q, %v; want none", roomID, users)
		}
		if got := len(snapshot.badges.snapshot().GetLists()); got != 0 {
			t.Fatalf("snapshot messages after room deletion = %d, want 0", got)
		}
		return nil
	}); err != nil {
		t.Fatalf("withCurrent: %v", err)
	}
}

func TestBadgeAccountDeletionForgetsTheAccountsSources(t *testing.T) {
	f := newBadgeTestFixture(t)
	f.post("ROOT", "U1", "")
	f.apply(&evtv1.Event{Id: "REACT", ActorId: "U2", Event: &evtv1.Event_ReactionAdded{ReactionAdded: &evtv1.ReactionAddedEvent{RoomId: "R1", MessageEventId: "ROOT", Emoji: "tada"}}})
	f.post("MENTION", "U2", "", &evtv1.MessageMention{UserId: "U1", Cause: &evtv1.MessageMention_Direct{Direct: &evtv1.DirectUserMention{}}})
	f.apply(&evtv1.Event{Event: &evtv1.Event_ThreadFollowed{ThreadFollowed: &evtv1.ThreadFollowedEvent{RoomId: "R1", ThreadRootEventId: "ROOT", UserId: "U1"}}})
	f.apply(&evtv1.Event{Event: &evtv1.Event_UserAccountDeleted{UserAccountDeleted: &evtv1.UserAccountDeletedEvent{UserId: "U1"}}})

	if err := f.p.withCurrent(time.Now(), func(snapshot *notificationDecisionSnapshot) error {
		encoded := snapshot.badges.snapshot()
		for _, row := range encoded.GetMemberships() {
			if row.GetUserId() == "U1" {
				t.Fatalf("snapshot keeps the membership start of the deleted account in %s", row.GetRoomId())
			}
		}
		for _, row := range encoded.GetAccounts() {
			if row.GetUserId() == "U1" {
				t.Fatal("snapshot keeps the deleted account")
			}
		}
		if snapshot.activeUser("U1") {
			t.Fatal("deleted follower is still active")
		}
		for _, row := range encoded.GetTargets() {
			if row.GetUserId() == "U1" {
				t.Fatalf("snapshot keeps a source addressed to the deleted account: %s", row.GetMessageEventId())
			}
		}
		// The account's messages stay indexed as reply parents and roots for
		// other users.
		if roomID, _, _, _ := snapshot.badgeAudience("ROOT"); roomID != "R1" {
			t.Fatalf("badgeAudience(ROOT) room = %q, want R1", roomID)
		}
		return nil
	}); err != nil {
		t.Fatalf("withCurrent: %v", err)
	}
}

func TestBadgeAudienceIgnoresExpiredTargetedSources(t *testing.T) {
	f := newBadgeTestFixture(t)
	mentionU2 := []*evtv1.MessageMention{{UserId: "U2", Cause: &evtv1.MessageMention_Direct{Direct: &evtv1.DirectUserMention{}}}}
	f.apply(&evtv1.Event{Id: "ROOT", ActorId: "U1", CreatedAt: timestamppb.New(time.Now().Add(-notificationTTL - 2*time.Hour)), Event: &evtv1.Event_MessagePosted{MessagePosted: &evtv1.MessagePostedEvent{
		RoomId: "R1", AuthorId: "U1",
	}}})
	f.apply(&evtv1.Event{Id: "OLD", ActorId: "U1", CreatedAt: timestamppb.New(time.Now().Add(-notificationTTL - time.Hour)), Event: &evtv1.Event_MessagePosted{MessagePosted: &evtv1.MessagePostedEvent{
		RoomId: "R1", InThread: "ROOT", AuthorId: "U1", Mentions: mentionU2,
	}}})
	// A new mention in another thread keeps the expired source in the live
	// list of ROOT, while the snapshot drops it.
	f.post("ROOT2", "U1", "")
	f.post("NEW", "U1", "ROOT2", mentionU2...)

	audience := func(p *decisionTestView, messageEventID string) []string {
		t.Helper()
		var users []string
		if err := p.withCurrent(time.Now(), func(snapshot *notificationDecisionSnapshot) error {
			_, _, _, users = snapshot.badgeAudience(messageEventID)
			users = uniqueSortedStrings(users)
			return nil
		}); err != nil {
			t.Fatalf("withCurrent: %v", err)
		}
		return users
	}
	data, err := f.p.view.SnapshotComponents()
	if err != nil {
		t.Fatal(err)
	}
	restored := newDecisionTestView(nil)
	if err := restored.view.RestoreComponents(data); err != nil {
		t.Fatal(err)
	}
	for name, p := range map[string]*decisionTestView{"live": f.p, "restored": restored} {
		// The root author U1 is in the audience of every reply. The expired
		// mention no longer adds U2; the current one does.
		if got := audience(p, "OLD"); !slices.Equal(got, []string{"U1"}) {
			t.Fatalf("%s badgeAudience(OLD) = %v, want [U1]", name, got)
		}
		if got := audience(p, "NEW"); !slices.Equal(got, []string{"U1", "U2"}) {
			t.Fatalf("%s badgeAudience(NEW) = %v, want [U1 U2]", name, got)
		}
	}
}

func TestBadgeFirstReplySurvivesHistoryChanges(t *testing.T) {
	for _, imported := range []bool{false, true} {
		f := newBadgeTestFixture(t)
		f.setMode("U1", &evtv1.NotificationDeliveryModes{FollowedThreads: badgeMode})
		f.post("ROOT", "U1", "")
		f.apply(&evtv1.Event{Id: "created", Event: &evtv1.Event_ThreadCreated{ThreadCreated: &evtv1.ThreadCreatedEvent{RoomId: "R1", ThreadRootEventId: "ROOT"}}})
		first := &evtv1.Event{Id: "first", ActorId: "U2", Event: &evtv1.Event_MessagePosted{MessagePosted: &evtv1.MessagePostedEvent{RoomId: "R1", InThread: "ROOT", HistoricalImport: imported}}}
		f.apply(first)
		if f.unread("U1", "ROOT") == imported {
			t.Fatalf("wrong first reply attention for imported=%t", imported)
		}
		f.apply(first)
		f.apply(&evtv1.Event{Id: "retract", Event: &evtv1.Event_MessageRetracted{MessageRetracted: &evtv1.MessageRetractedEvent{RoomId: "R1", EventId: "first"}}})
		data, err := f.p.view.SnapshotComponents()
		if err != nil {
			t.Fatal(err)
		}
		f.p = newDecisionTestView(nil)
		if err := f.p.view.RestoreComponents(data); err != nil {
			t.Fatal(err)
		}
		f.post("later", "U2", "ROOT")
		if f.unread("U1", "ROOT") {
			t.Fatalf("later reply counted as first for imported=%t", imported)
		}
	}
}

func TestBadgeReplayIgnoresDuplicateFollow(t *testing.T) {
	f := newBadgeTestFixture(t)
	f.setMode("U1", &evtv1.NotificationDeliveryModes{FollowedThreads: badgeMode})
	f.post("ROOT", "U2", "")
	follow := threadFollowSnapshotTestEvent("start", "R1", "ROOT", "U1", true)
	f.apply(follow)
	f.apply(threadFollowSnapshotTestEvent("stop", "R1", "ROOT", "U1", false))
	f.apply(follow)
	f.post("reply", "U2", "ROOT")
	if f.unread("U1", "ROOT") || f.p.threads.FollowState("U1", "R1", "ROOT") != ThreadFollowStateUnfollowed {
		t.Fatal("a repeated follow ID undid the unfollow during replay")
	}
}

func TestBadgeFirstReplyAcrossComponentOrders(t *testing.T) {
	for _, threadsFirst := range []bool{false, true} {
		c := newSharedCompactProjections(3)
		for i, id := range []string{"ROOT", "first", "second"} {
			event := postedEvent(postedOpts{envelopeID: id, roomID: "R1", actorID: "U2", inThread: "ROOT"})
			if i == 0 {
				event = postedEvent(postedOpts{envelopeID: id, roomID: "R1", actorID: "U1"})
			}
			event.CreatedAt = timestamppb.Now()
			apply := func(fn func(*evtv1.Event, uint64) error) {
				t.Helper()
				if err := fn(event, uint64(i+1)); err != nil {
					t.Fatal(err)
				}
			}
			if threadsFirst {
				apply(c.threads.Apply)
			}
			apply(c.decisions.NotificationSourceProjection.Apply)
			apply(c.timeline.Apply)
			if !threadsFirst {
				apply(c.threads.Apply)
			}
		}
		s := notificationDecisionSnapshot{threads: c.threads, badges: c.decisions.badges}
		if !s.followedThreadRecipient("U1", "first") || s.followedThreadRecipient("U1", "second") {
			t.Fatalf("incorrect root author recipients with threadsFirst=%t", threadsFirst)
		}
	}
}

func TestBadgeFollowEndsWithAccountOrRoomAccess(t *testing.T) {
	for _, event := range []*evtv1.Event{
		{Event: &evtv1.Event_UserAccountDeleted{UserAccountDeleted: &evtv1.UserAccountDeletedEvent{UserId: "U1"}}},
		{Event: &evtv1.Event_RoomDeleted{RoomDeleted: &evtv1.RoomDeletedEvent{RoomId: "R1"}}},
	} {
		f := newBadgeTestFixture(t)
		f.setMode("U1", &evtv1.NotificationDeliveryModes{FollowedThreads: badgeMode})
		f.post("ROOT", "U2", "")
		f.apply(threadFollowEvent("U1", "ROOT", true))
		f.post("reply", "U2", "ROOT")
		if !f.unread("U1", "ROOT") {
			t.Fatal("missing attention before deletion")
		}
		f.apply(event)
		if f.unread("U1", "ROOT") {
			t.Fatalf("attention survived %T", event.GetEvent())
		}
	}
}

func TestBadgeExplicitRetractionAfterPost(t *testing.T) {
	f := newBadgeTestFixture(t)
	retract := func(id string) {
		f.apply(&evtv1.Event{Id: id, Event: &evtv1.Event_MessageRetracted{MessageRetracted: &evtv1.MessageRetractedEvent{RoomId: "R1", EventId: "post"}}})
	}
	retract("early")
	f.post("post", "U2", "")
	f.apply(userKeyShreddedSnapshotTestEvent("shred", "U2"))
	for _, want := range []bool{true, false} {
		if !want {
			retract("late")
		}
		data, err := f.p.view.SnapshotComponents()
		if err != nil {
			t.Fatal(err)
		}
		f.p = newDecisionTestView(nil)
		if err := f.p.view.RestoreComponents(data); err != nil {
			t.Fatal(err)
		}
		if got := f.unread("U1", ""); got != want {
			t.Fatalf("attention after restore=%t, want %t", got, want)
		}
	}
}

func TestBadgeReplyToExpiredLegacyParentAfterRestore(t *testing.T) {
	for _, imported := range []bool{false, true} {
		f := newBadgeTestFixture(t)
		f.setMode("U1", &evtv1.NotificationDeliveryModes{RoomMessages: evtv1.NotificationDeliveryMode_NOTIFICATION_DELIVERY_MODE_OFF.Enum(), Replies: badgeMode})
		f.apply(&evtv1.Event{Id: "parent", ActorId: "U1", CreatedAt: timestamppb.New(time.Now().Add(-2 * notificationTTL)), Event: &evtv1.Event_MessagePosted{MessagePosted: &evtv1.MessagePostedEvent{RoomId: "R1", HistoricalImport: imported}}})
		f.post("recent", "U1", "")
		data, err := f.p.view.SnapshotComponents()
		if err != nil {
			t.Fatal(err)
		}
		f.p = newDecisionTestView(nil)
		if err := f.p.view.RestoreComponents(data); err != nil {
			t.Fatal(err)
		}
		if f.unread("U1", "") {
			t.Fatal("unexpected attention before reply")
		}
		f.apply(&evtv1.Event{Id: "reply", ActorId: "U2", Event: &evtv1.Event_MessagePosted{MessagePosted: &evtv1.MessagePostedEvent{RoomId: "R1", InReplyTo: "parent"}}})
		if !f.unread("U1", "") {
			t.Fatal("reply lost the parent actor after restore")
		}
	}
}

func TestBadgeDuplicatePostInEitherCommitOrder(t *testing.T) {
	for _, first := range []bool{false, true} {
		p := newDecisionTestView(nil)
		event := &evtv1.Event{Id: "post", CreatedAt: timestamppb.Now(), ActorId: "U", Event: &evtv1.Event_MessagePosted{MessagePosted: &evtv1.MessagePostedEvent{RoomId: "R"}}}
		a, b := p.timeline.Apply, p.NotificationSourceProjection.Apply
		if !first {
			a, b = b, a
		}
		for _, seq := range []uint64{1, 2} {
			if err := a(event, seq); err != nil {
				t.Fatal(err)
			}
			if err := b(event, seq); err != nil {
				t.Fatal(err)
			}
		}
		count, _, _ := p.adminProjectionEstimate()
		if count != 1 {
			t.Fatalf("Timeline first=%t: got %d sources", first, count)
		}
	}
}

func TestBadgeTimelineExplicitRetractionSurvivesShredding(t *testing.T) {
	f := newBadgeTestFixture(t)
	f.post("root", "U1", "")
	f.post("post", "U2", "root")
	f.apply(&evtv1.Event{Id: "echo", ActorId: "U2", Event: &evtv1.Event_MessagePosted{MessagePosted: &evtv1.MessagePostedEvent{RoomId: "R1", EchoOfEventId: "post", EchoFromThreadRootEventId: "root"}}})
	for _, id := range []string{"echo", "post"} {
		f.apply(&evtv1.Event{Id: "retract-" + id, Event: &evtv1.Event_MessageRetracted{MessageRetracted: &evtv1.MessageRetractedEvent{RoomId: "R1", EventId: id}}})
		if id == "echo" {
			post, _ := f.p.timeline.eventIDs.Lookup("post")
			if !f.p.timeline.liveBadgePost(post) {
				t.Fatal("echo retraction suppressed original")
			}
		}
	}
	f.apply(userKeyShreddedSnapshotTestEvent("shred", "U2"))
	data, err := f.p.view.SnapshotComponents()
	if err != nil {
		t.Fatal(err)
	}
	f.p = newDecisionTestView(nil)
	if err := f.p.view.RestoreComponents(data); err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"echo", "post"} {
		handle, _ := f.p.timeline.eventIDs.Lookup(id)
		row, ok := f.p.timeline.notificationPost(handle)
		if !ok || !row.retracted {
			t.Fatalf("missing explicit retraction for %s", id)
		}
	}
}
