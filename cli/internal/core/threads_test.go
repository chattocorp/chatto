package core

import (
	"context"
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/chattocorp/chatto/cli/internal/config"
	"github.com/chattocorp/chatto/cli/internal/core/subjects"
	"github.com/chattocorp/chatto/cli/internal/evtstream"
	evtv1 "github.com/chattocorp/chatto/cli/internal/pb/chatto/core/evt/v1"
	notificationv1 "github.com/chattocorp/chatto/cli/internal/pb/chatto/core/notification/v1"
	"github.com/chattocorp/chatto/cli/internal/testutil"
	"github.com/chattocorp/chatto/pkg/events"
	"github.com/nats-io/nats.go/jetstream"
	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/proto"
)

// gatedThreadProjection is a ThreadProjection whose Apply waits while its
// gate is held. Tests use it to hold the room model's thread projection
// behind EVT without replacing the projection on a running core.
type gatedThreadProjection struct {
	*ThreadProjection
	gate *projectionApplyGate
}

// Apply waits for the gate and then applies the event to the embedded
// projection.
func (p *gatedThreadProjection) Apply(event *evtv1.Event, seq uint64) error {
	p.gate.wait()
	return p.ThreadProjection.Apply(event, seq)
}

// OwnsProjection lets the embedded projection bind to this projector.
func (p *gatedThreadProjection) OwnsProjection(projection events.SubjectProjection) bool {
	inner, ok := projection.(*ThreadProjection)
	return ok && inner == p.ThreadProjection
}

// projectionApplyGate blocks projection applies between hold and release.
// It starts open.
type projectionApplyGate struct {
	mu      sync.Mutex
	held    chan struct{}
	blocked chan struct{}
}

func newProjectionApplyGate() *projectionApplyGate {
	return &projectionApplyGate{blocked: make(chan struct{}, 1)}
}

// hold makes later applies wait until release.
func (g *projectionApplyGate) hold() {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.held == nil {
		g.held = make(chan struct{})
	}
}

// release lets waiting and later applies continue. It is idempotent.
func (g *projectionApplyGate) release() {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.held != nil {
		close(g.held)
		g.held = nil
	}
}

// wait returns at once when the gate is open. Otherwise it signals blocked
// and waits for release.
func (g *projectionApplyGate) wait() {
	g.mu.Lock()
	held := g.held
	g.mu.Unlock()
	if held == nil {
		return
	}
	select {
	case g.blocked <- struct{}{}:
	default:
	}
	<-held
}

func TestPostThreadReplyWaitsForFollowProjectionBeforePlanningNotifications(t *testing.T) {
	chattoCore, _ := newTestCore(t)
	// Give the room model its own thread projection behind a gate before the
	// core starts. The core's workers read roomModel.threads, so the test
	// must not replace it later.
	gate := newProjectionApplyGate()
	gated := &gatedThreadProjection{ThreadProjection: NewThreadProjection(), gate: gate}
	gatedHandle := mustProjector(evtstream.NewProjectionHandle(
		chattoCore.js,
		chattoCore.storage.serverEvtStream,
		gated,
		events.ProjectorOptions{},
	))
	chattoCore.roomModel.threads = evtstream.BindProjectionHandle(gated.ThreadProjection, gatedHandle.Projector())
	testutil.StartService(t, "gated thread projector", gatedHandle.Projector().Run, gatedHandle.Projector().WaitForStartup)
	// Cleanups run in reverse order: release a held apply before the
	// projector stops.
	t.Cleanup(gate.release)
	startCoreServices(t, chattoCore)

	ctx := testContext(t)
	alice, err := chattoCore.CreateUser(ctx, SystemActorID, "thread-fence-alice", "Thread Fence Alice", "password")
	if err != nil {
		t.Fatalf("CreateUser alice: %v", err)
	}
	bob, err := chattoCore.CreateUser(ctx, SystemActorID, "thread-fence-bob", "Thread Fence Bob", "password")
	if err != nil {
		t.Fatalf("CreateUser bob: %v", err)
	}
	room, err := chattoCore.CreateRoom(ctx, alice.Id, KindChannel, "", "thread-fence-room", "")
	if err != nil {
		t.Fatalf("CreateRoom: %v", err)
	}
	for _, userID := range []string{alice.Id, bob.Id} {
		if _, err := chattoCore.JoinRoom(ctx, userID, KindChannel, userID, room.Id); err != nil {
			t.Fatalf("JoinRoom %s: %v", userID, err)
		}
	}
	root, err := chattoCore.PostMessage(ctx, KindChannel, room.Id, alice.Id, "thread fence root", nil, "", "", nil, false)
	if err != nil {
		t.Fatalf("PostMessage root: %v", err)
	}
	if _, err := chattoCore.PostMessage(ctx, KindChannel, room.Id, bob.Id, "first reply creates the thread", nil, root.Id, "", nil, false); err != nil {
		t.Fatalf("PostMessage first reply: %v", err)
	}
	// The first reply made alice follow the thread. Unfollow now, then
	// follow again behind the gate, so that only a projection that waited
	// for the follow tail sees alice as a follower.
	if err := chattoCore.UnfollowThread(ctx, KindChannel, alice.Id, room.Id, root.Id); err != nil {
		t.Fatalf("UnfollowThread alice: %v", err)
	}
	testDeleteAllNotificationOccurrences(t, chattoCore, alice.Id)

	gate.hold()
	follow := newEvent(alice.Id, &evtv1.Event{Event: &evtv1.Event_ThreadFollowed{ThreadFollowed: &evtv1.ThreadFollowedEvent{
		RoomId:            room.Id,
		ThreadRootEventId: root.Id,
		UserId:            alice.Id,
		Source:            evtv1.ThreadFollowSource_THREAD_FOLLOW_SOURCE_MANUAL,
	}}})
	agg := evtstream.RoomAggregate(room.Id)
	if _, err := chattoCore.EventPublisher.AppendEventually(ctx, agg.SubjectFor(follow), follow); err != nil {
		t.Fatalf("append thread follow: %v", err)
	}
	select {
	case <-gate.blocked:
	case <-ctx.Done():
		t.Fatalf("gated thread projection did not reach the held follow: %v", ctx.Err())
	}

	type postResult struct {
		event *evtv1.Event
		err   error
	}
	result := make(chan postResult, 1)
	go func() {
		event, err := chattoCore.PostMessage(ctx, KindChannel, room.Id, bob.Id, "second reply needs the follower snapshot", nil, root.Id, "", nil, false)
		result <- postResult{event: event, err: err}
	}()
	select {
	case early := <-result:
		t.Fatalf("PostMessage returned while the thread projection held the follow: (%+v, %v)", early.event, early.err)
	case <-time.After(50 * time.Millisecond):
	}

	gate.release()
	select {
	case posted := <-result:
		if posted.err != nil || posted.event == nil {
			t.Fatalf("PostMessage after thread projection catch-up = (%+v, %v)", posted.event, posted.err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("PostMessage did not finish after thread projection caught up")
	}

	occurrences := testNotificationOccurrences(t, chattoCore, alice.Id)
	if len(occurrences) != 1 || !testOccurrenceHasKind(occurrences[0], notificationTestSignalFollowedThread) {
		t.Fatalf("followed-thread occurrences after delayed catch-up = %+v, want one", occurrences)
	}
}

func TestChattoCore_PostMessage_Threading(t *testing.T) {
	core, _ := setupTestCore(t)
	ctx := testContext(t)

	// Create room and user
	room := mustCreateRoom(t, ctx, core, "test-user", KindChannel, "", "General", "General discussion")
	user := mustCreateUser(t, ctx, core, "system", "testuser", "testuser", "password123")
	core.JoinRoom(ctx, user.Id, KindChannel, user.Id, room.Id)

	t.Run("root message has empty inReplyTo", func(t *testing.T) {
		event, err := core.PostMessage(ctx, KindChannel, room.Id, user.Id, "Root message", nil, "", "", nil, false)
		if err != nil {
			t.Fatalf("Failed to post root message: %v", err)
		}

		msg := event.GetMessagePosted()
		if msg == nil {
			t.Fatal("Expected MessagePosted event")
		}
		if msg.InReplyTo != "" {
			t.Errorf("Root message should have empty InReplyTo, got %q", msg.InReplyTo)
		}
	})

	t.Run("first thread reply emits ThreadCreatedEvent", func(t *testing.T) {
		root, err := core.PostMessage(ctx, KindChannel, room.Id, user.Id, "Root for explicit thread creation", nil, "", "", nil, false)
		if err != nil {
			t.Fatalf("Post root: %v", err)
		}
		reply, err := core.PostMessage(ctx, KindChannel, room.Id, user.Id, "First explicit thread reply", nil, root.Id, "", nil, false)
		if err != nil {
			t.Fatalf("Post first reply: %v", err)
		}

		agg := evtstream.RoomAggregate(room.Id)
		threadCreatedEvents, _, err := core.EventPublisher.SubjectEvents(ctx, agg.Subject(evtstream.EventThreadCreated))
		if err != nil {
			t.Fatalf("SubjectEvents(thread_created): %v", err)
		}
		var created *evtv1.Event
		for _, event := range threadCreatedEvents {
			if event.GetThreadCreated().GetThreadRootEventId() == root.Id {
				created = event
				break
			}
		}
		if created == nil {
			t.Fatalf("expected ThreadCreatedEvent for root %s", root.Id)
		}
		if _, ok := core.roomModel.timelineEntry(created.Id); ok {
			t.Fatalf("ThreadCreatedEvent %s should not be retained in room timeline lookup", created.Id)
		}
		replyEntry, ok := core.roomModel.timelineEntry(reply.Id)
		if !ok {
			t.Fatalf("reply %s was not projected", reply.Id)
		}
		if replyEntry.InThreadEventID != root.Id {
			t.Fatalf("reply in_thread = %q, want %q", replyEntry.InThreadEventID, root.Id)
		}
		if !core.roomModel.threadExists(root.Id) {
			t.Fatalf("thread projection does not know root %s exists", root.Id)
		}

		if _, err := core.PostMessage(ctx, KindChannel, room.Id, user.Id, "Second explicit thread reply", nil, root.Id, "", nil, false); err != nil {
			t.Fatalf("Post second reply: %v", err)
		}
		threadCreatedEvents, _, err = core.EventPublisher.SubjectEvents(ctx, agg.Subject(evtstream.EventThreadCreated))
		if err != nil {
			t.Fatalf("SubjectEvents(thread_created) after second reply: %v", err)
		}
		countForRoot := 0
		for _, event := range threadCreatedEvents {
			if event.GetThreadCreated().GetThreadRootEventId() == root.Id {
				countForRoot++
			}
		}
		if countForRoot != 1 {
			t.Fatalf("ThreadCreatedEvent count for root %s = %d, want 1", root.Id, countForRoot)
		}
	})

	t.Run("thread reply has parent event ID", func(t *testing.T) {
		// Post a root message first
		rootEvent, err := core.PostMessage(ctx, KindChannel, room.Id, user.Id, "Thread root", nil, "", "", nil, false)
		if err != nil {
			t.Fatalf("Failed to post root message: %v", err)
		}
		rootEventID := rootEvent.Id

		// Post a reply to the root message
		replyEvent, err := core.PostMessage(ctx, KindChannel, room.Id, user.Id, "Thread reply", nil, rootEventID, "", nil, false)
		if err != nil {
			t.Fatalf("Failed to post reply: %v", err)
		}

		reply := replyEvent.GetMessagePosted()
		if reply == nil {
			t.Fatal("Expected MessagePosted event for reply")
		}
		if reply.InThread != rootEventID {
			t.Errorf("Reply should have InThread=%q, got %q", rootEventID, reply.InThread)
		}
		if reply.InReplyTo != "" {
			t.Errorf("Reply should have empty InReplyTo (no attribution), got %q", reply.InReplyTo)
		}
	})

	t.Run("thread replies are excluded from GetRoomEvents", func(t *testing.T) {
		// GetRoomEvents should only return root messages, not thread replies
		// Thread replies are retrieved separately via GetThreadEvents
		eventsResult, err := core.GetRoomEvents(ctx, KindChannel, room.Id, 50, nil)
		if err != nil {
			t.Fatalf("Failed to get room events: %v", err)
		}
		events := eventsResult.Events

		var rootCount, replyCount int
		for _, event := range events {
			if msg := event.GetMessagePosted(); msg != nil {
				if msg.InReplyTo == "" {
					rootCount++
				} else {
					replyCount++
				}
			}
		}

		if rootCount == 0 {
			t.Error("Expected at least one root message")
		}
		if replyCount != 0 {
			t.Errorf("Expected no thread replies in GetRoomEvents, got %d", replyCount)
		}
	})

	t.Run("GetThreadEvents returns root and replies", func(t *testing.T) {
		// Post a new root message
		rootEvent, err := core.PostMessage(ctx, KindChannel, room.Id, user.Id, "Thread root for GetThreadEvents test", nil, "", "", nil, false)
		if err != nil {
			t.Fatalf("Failed to post root message: %v", err)
		}
		rootEventID := rootEvent.Id

		// Post multiple replies
		for i := 1; i <= 3; i++ {
			_, err := core.PostMessage(ctx, KindChannel, room.Id, user.Id, fmt.Sprintf("Reply %d", i), nil, rootEventID, "", nil, false)
			if err != nil {
				t.Fatalf("Failed to post reply %d: %v", i, err)
			}
		}

		// Fetch thread events
		threadEvents, err := core.GetThreadEvents(ctx, KindChannel, room.Id, rootEventID)
		if err != nil {
			t.Fatalf("Failed to get thread events: %v", err)
		}

		// Should have 4 events: 1 root + 3 replies
		if len(threadEvents) != 4 {
			t.Errorf("Expected 4 thread events, got %d", len(threadEvents))
		}

		// First event should be the root
		if threadEvents[0].Id != rootEventID {
			t.Errorf("First event should be root (id %s), got id %s", rootEventID, threadEvents[0].Id)
		}

		// All subsequent events should be in the thread
		for i := 1; i < len(threadEvents); i++ {
			msg := threadEvents[i].GetMessagePosted()
			if msg == nil {
				t.Errorf("Event %d should be a MessagePosted event", i)
				continue
			}
			if msg.InThread != rootEventID {
				t.Errorf("Event %d should have InThread=%q, got %q", i, rootEventID, msg.InThread)
			}
		}
	})

	t.Run("GetThreadReplyEvents paginates replies", func(t *testing.T) {
		rootEvent, err := core.PostMessage(ctx, KindChannel, room.Id, user.Id, "Thread root for paged replies", nil, "", "", nil, false)
		if err != nil {
			t.Fatalf("Failed to post root message: %v", err)
		}

		replies := make([]*evtv1.Event, 0, 3)
		for i := 1; i <= 3; i++ {
			reply, err := core.PostMessage(ctx, KindChannel, room.Id, user.Id, fmt.Sprintf("Paged reply %d", i), nil, rootEvent.Id, "", nil, false)
			if err != nil {
				t.Fatalf("Failed to post reply %d: %v", i, err)
			}
			replies = append(replies, reply)
		}

		page, err := core.GetThreadReplyEvents(ctx, KindChannel, room.Id, rootEvent.Id, 2, nil, nil)
		if err != nil {
			t.Fatalf("GetThreadReplyEvents: %v", err)
		}
		if len(page.Events) != 2 {
			t.Fatalf("first page len = %d, want 2", len(page.Events))
		}
		if page.Events[0].Id != replies[1].Id || page.Events[1].Id != replies[2].Id {
			t.Fatalf("first page IDs = [%s, %s], want [%s, %s]", page.Events[0].Id, page.Events[1].Id, replies[1].Id, replies[2].Id)
		}
		if !page.HasOlder || page.HasNewer {
			t.Fatalf("first page hasOlder/hasNewer = %v/%v, want true/false", page.HasOlder, page.HasNewer)
		}

		older, err := core.GetThreadReplyEvents(ctx, KindChannel, room.Id, rootEvent.Id, 2, &page.StartCursorSeq, nil)
		if err != nil {
			t.Fatalf("GetThreadReplyEvents older: %v", err)
		}
		if len(older.Events) != 1 || older.Events[0].Id != replies[0].Id {
			t.Fatalf("older page = %v, want only %s", eventIDsForTest(older.Events), replies[0].Id)
		}
		if older.HasOlder || !older.HasNewer {
			t.Fatalf("older page hasOlder/hasNewer = %v/%v, want false/true", older.HasOlder, older.HasNewer)
		}

		newer, err := core.GetThreadReplyEvents(ctx, KindChannel, room.Id, rootEvent.Id, 2, nil, &older.EndCursorSeq)
		if err != nil {
			t.Fatalf("GetThreadReplyEvents newer: %v", err)
		}
		if len(newer.Events) != 2 || newer.Events[0].Id != replies[1].Id || newer.Events[1].Id != replies[2].Id {
			t.Fatalf("newer page = %v, want [%s, %s]", eventIDsForTest(newer.Events), replies[1].Id, replies[2].Id)
		}
	})

	t.Run("GetThreadReplyEventsAround centers reply window", func(t *testing.T) {
		rootEvent, err := core.PostMessage(ctx, KindChannel, room.Id, user.Id, "Thread root for around replies", nil, "", "", nil, false)
		if err != nil {
			t.Fatalf("Failed to post root message: %v", err)
		}

		replies := make([]*evtv1.Event, 0, 5)
		for i := 1; i <= 5; i++ {
			reply, err := core.PostMessage(ctx, KindChannel, room.Id, user.Id, fmt.Sprintf("Around reply %d", i), nil, rootEvent.Id, "", nil, false)
			if err != nil {
				t.Fatalf("Failed to post reply %d: %v", i, err)
			}
			replies = append(replies, reply)
		}

		page, err := core.GetThreadReplyEventsAround(ctx, KindChannel, room.Id, rootEvent.Id, replies[2].Id, 3)
		if err != nil {
			t.Fatalf("GetThreadReplyEventsAround: %v", err)
		}
		if got := eventIDsForTest(page.Events); len(got) != 3 || got[0] != replies[1].Id || got[1] != replies[2].Id || got[2] != replies[3].Id {
			t.Fatalf("around page = %v, want [%s, %s, %s]", got, replies[1].Id, replies[2].Id, replies[3].Id)
		}
		if !page.HasOlder || !page.HasNewer {
			t.Fatalf("around page hasOlder/hasNewer = %v/%v, want true/true", page.HasOlder, page.HasNewer)
		}

		nearStartPage, err := core.GetThreadReplyEventsAround(ctx, KindChannel, room.Id, rootEvent.Id, replies[0].Id, 3)
		if err != nil {
			t.Fatalf("GetThreadReplyEventsAround near start: %v", err)
		}
		if got := eventIDsForTest(nearStartPage.Events); len(got) != 3 || got[0] != replies[0].Id || got[1] != replies[1].Id || got[2] != replies[2].Id {
			t.Fatalf("near-start around page = %v, want [%s, %s, %s]", got, replies[0].Id, replies[1].Id, replies[2].Id)
		}
		if nearStartPage.HasOlder || !nearStartPage.HasNewer {
			t.Fatalf("near-start around page hasOlder/hasNewer = %v/%v, want false/true", nearStartPage.HasOlder, nearStartPage.HasNewer)
		}

		nearEndPage, err := core.GetThreadReplyEventsAround(ctx, KindChannel, room.Id, rootEvent.Id, replies[4].Id, 3)
		if err != nil {
			t.Fatalf("GetThreadReplyEventsAround near end: %v", err)
		}
		if got := eventIDsForTest(nearEndPage.Events); len(got) != 3 || got[0] != replies[2].Id || got[1] != replies[3].Id || got[2] != replies[4].Id {
			t.Fatalf("near-end around page = %v, want [%s, %s, %s]", got, replies[2].Id, replies[3].Id, replies[4].Id)
		}
		if !nearEndPage.HasOlder || nearEndPage.HasNewer {
			t.Fatalf("near-end around page hasOlder/hasNewer = %v/%v, want true/false", nearEndPage.HasOlder, nearEndPage.HasNewer)
		}

		rootPage, err := core.GetThreadReplyEventsAround(ctx, KindChannel, room.Id, rootEvent.Id, rootEvent.Id, 3)
		if err != nil {
			t.Fatalf("GetThreadReplyEventsAround root anchor: %v", err)
		}
		if got := eventIDsForTest(rootPage.Events); len(got) != 3 || got[0] != replies[0].Id || got[1] != replies[1].Id || got[2] != replies[2].Id {
			t.Fatalf("root anchor around page = %v, want [%s, %s, %s]", got, replies[0].Id, replies[1].Id, replies[2].Id)
		}
		if rootPage.HasOlder || !rootPage.HasNewer {
			t.Fatalf("root anchor around page hasOlder/hasNewer = %v/%v, want false/true", rootPage.HasOlder, rootPage.HasNewer)
		}
	})

	t.Run("GetThreadMetadata returns reply count and last reply time", func(t *testing.T) {
		// Post a new root message
		rootEvent, err := core.PostMessage(ctx, KindChannel, room.Id, user.Id, "Thread root for metadata test", nil, "", "", nil, false)
		if err != nil {
			t.Fatalf("Failed to post root message: %v", err)
		}
		rootEventID := rootEvent.Id

		// Initially, no replies
		metadata := core.GetThreadMetadata(rootEventID)
		if metadata.ReplyCount != 0 {
			t.Errorf("Expected ReplyCount=0 for new thread, got %d", metadata.ReplyCount)
		}
		if metadata.LastReplyAt != nil {
			t.Errorf("Expected LastReplyAt=nil for new thread, got %v", metadata.LastReplyAt)
		}

		// Post a reply
		time.Sleep(10 * time.Millisecond) // Ensure distinct timestamp
		reply1, err := core.PostMessage(ctx, KindChannel, room.Id, user.Id, "First reply", nil, rootEventID, "", nil, false)
		if err != nil {
			t.Fatalf("Failed to post reply: %v", err)
		}
		reply1Time := reply1.CreatedAt.AsTime()

		// Check metadata after first reply
		metadata = core.GetThreadMetadata(rootEventID)
		if metadata.ReplyCount != 1 {
			t.Errorf("Expected ReplyCount=1 after one reply, got %d", metadata.ReplyCount)
		}
		if metadata.LastReplyAt == nil {
			t.Error("Expected LastReplyAt to be set after reply")
		} else if !metadata.LastReplyAt.Equal(reply1Time) {
			// Allow small time difference due to serialization
			diff := metadata.LastReplyAt.Sub(reply1Time)
			if diff > time.Second || diff < -time.Second {
				t.Errorf("LastReplyAt should be close to reply time, got diff=%v", diff)
			}
		}

		// Post more replies
		time.Sleep(10 * time.Millisecond)
		_, err = core.PostMessage(ctx, KindChannel, room.Id, user.Id, "Second reply", nil, rootEventID, "", nil, false)
		if err != nil {
			t.Fatalf("Failed to post second reply: %v", err)
		}
		time.Sleep(10 * time.Millisecond)
		reply3, err := core.PostMessage(ctx, KindChannel, room.Id, user.Id, "Third reply", nil, rootEventID, "", nil, false)
		if err != nil {
			t.Fatalf("Failed to post third reply: %v", err)
		}
		reply3Time := reply3.CreatedAt.AsTime()

		// Check metadata after three replies
		metadata = core.GetThreadMetadata(rootEventID)
		if metadata.ReplyCount != 3 {
			t.Errorf("Expected ReplyCount=3 after three replies, got %d", metadata.ReplyCount)
		}
		if metadata.LastReplyAt == nil {
			t.Error("Expected LastReplyAt to be set")
		} else {
			diff := metadata.LastReplyAt.Sub(reply3Time)
			if diff > time.Second || diff < -time.Second {
				t.Errorf("LastReplyAt should be close to last reply time, got diff=%v", diff)
			}
		}
	})

	t.Run("GetThreadMetadata tracks participants", func(t *testing.T) {
		// Create a second user
		user2, err := core.CreateUser(ctx, "system", "user2", "User 2", "password123")
		if err != nil {
			t.Fatalf("Failed to create user2: %v", err)
		}
		core.JoinRoom(ctx, user.Id, KindChannel, user2.Id, room.Id)

		// Post a new root message
		rootEvent, err := core.PostMessage(ctx, KindChannel, room.Id, user.Id, "Thread for participants test", nil, "", "", nil, false)
		if err != nil {
			t.Fatalf("Failed to post root message: %v", err)
		}
		rootEventID := rootEvent.Id

		// User 1 replies
		_, err = core.PostMessage(ctx, KindChannel, room.Id, user.Id, "Reply from user 1", nil, rootEventID, "", nil, false)
		if err != nil {
			t.Fatalf("Failed to post reply 1: %v", err)
		}

		// Check participants (should include user 1)
		metadata := core.GetThreadMetadata(rootEventID)
		if len(metadata.ParticipantIDs) != 1 {
			t.Errorf("Expected 1 participant, got %d", len(metadata.ParticipantIDs))
		}
		if metadata.ParticipantIDs[0] != user.Id {
			t.Errorf("Expected participant to be %s, got %s", user.Id, metadata.ParticipantIDs[0])
		}

		// User 2 replies
		_, err = core.PostMessage(ctx, KindChannel, room.Id, user2.Id, "Reply from user 2", nil, rootEventID, "", nil, false)
		if err != nil {
			t.Fatalf("Failed to post reply 2: %v", err)
		}

		// Check participants (should include both users)
		metadata = core.GetThreadMetadata(rootEventID)
		if len(metadata.ParticipantIDs) != 2 {
			t.Errorf("Expected 2 participants, got %d", len(metadata.ParticipantIDs))
		}

		// User 1 replies again (should not duplicate)
		_, err = core.PostMessage(ctx, KindChannel, room.Id, user.Id, "Another reply from user 1", nil, rootEventID, "", nil, false)
		if err != nil {
			t.Fatalf("Failed to post reply 3: %v", err)
		}

		// Check participants (should still be 2)
		metadata = core.GetThreadMetadata(rootEventID)
		if len(metadata.ParticipantIDs) != 2 {
			t.Errorf("Expected 2 participants after duplicate reply, got %d", len(metadata.ParticipantIDs))
		}
		if metadata.ReplyCount != 3 {
			t.Errorf("Expected ReplyCount=3, got %d", metadata.ReplyCount)
		}
	})

	t.Run("inThread is derived from inReplyTo target when caller omits it", func(t *testing.T) {
		// Post a root message that starts a thread.
		rootEvent, err := core.PostMessage(ctx, KindChannel, room.Id, user.Id, "Inherit-thread root", nil, "", "", nil, false)
		if err != nil {
			t.Fatalf("Failed to post root message: %v", err)
		}

		// Post a thread reply (this is what the next message will reply to).
		threadReply, err := core.PostMessage(ctx, KindChannel, room.Id, user.Id, "Reply inside thread", nil, rootEvent.Id, "", nil, false)
		if err != nil {
			t.Fatalf("Failed to post thread reply: %v", err)
		}

		// Post a message with inReplyTo pointing into the thread but inThread empty,
		// simulating a bot/extension/older client that doesn't know about inThread.
		inherited, err := core.PostMessage(ctx, KindChannel, room.Id, user.Id, "Reply attribution-only", nil, "", threadReply.Id, nil, false)
		if err != nil {
			t.Fatalf("Failed to post reply with empty inThread: %v", err)
		}

		msg := inherited.GetMessagePosted()
		if msg == nil {
			t.Fatal("Expected MessagePosted event")
		}
		if msg.InThread != rootEvent.Id {
			t.Errorf("Expected InThread to be derived to %q, got %q", rootEvent.Id, msg.InThread)
		}
		if msg.InReplyTo != threadReply.Id {
			t.Errorf("Expected InReplyTo to be %q, got %q", threadReply.Id, msg.InReplyTo)
		}
	})

	t.Run("inThread stays empty when inReplyTo target is itself a root", func(t *testing.T) {
		// Post a plain root message (not part of any thread).
		root, err := core.PostMessage(ctx, KindChannel, room.Id, user.Id, "Plain root", nil, "", "", nil, false)
		if err != nil {
			t.Fatalf("Failed to post root: %v", err)
		}

		// Reply to it with attribution only — no thread should be inferred.
		reply, err := core.PostMessage(ctx, KindChannel, room.Id, user.Id, "Channel reply to root", nil, "", root.Id, nil, false)
		if err != nil {
			t.Fatalf("Failed to post reply: %v", err)
		}

		msg := reply.GetMessagePosted()
		if msg == nil {
			t.Fatal("Expected MessagePosted event")
		}
		if msg.InThread != "" {
			t.Errorf("Expected InThread to remain empty, got %q", msg.InThread)
		}
	})
}

func TestChattoCore_ThreadLastOpened(t *testing.T) {
	core, _ := setupTestCore(t)
	ctx := testContext(t)

	// Setup
	room := mustCreateRoom(t, ctx, core, "test-user", KindChannel, "", "General", "General discussion")
	user := mustCreateUser(t, ctx, core, "system", "testuser", "testuser", "password123")
	core.JoinRoom(ctx, user.Id, KindChannel, user.Id, room.Id)
	root, err := core.PostMessage(ctx, KindChannel, room.Id, user.Id, "Root message", nil, "", "", nil, false)
	if err != nil {
		t.Fatalf("Failed to post root message: %v", err)
	}
	threadRootEventId := root.Id

	marker, err := core.ReadState().GetThreadReadMarker(ctx, user.Id, room.Id, threadRootEventId)
	require.NoError(t, err)
	require.Nil(t, marker)

	first, err := core.ReadState().MarkThreadAsRead(ctx, user.Id, room.Id, threadRootEventId, "")
	require.NoError(t, err)
	require.True(t, first.PreviousLastReadAt.IsZero())
	marker, err = core.ReadState().GetThreadReadMarker(ctx, user.Id, room.Id, threadRootEventId)
	require.NoError(t, err)
	require.NotNil(t, marker)
	require.Equal(t, root.Id, marker.EventID)
	again, err := core.ReadState().MarkThreadAsRead(ctx, user.Id, room.Id, threadRootEventId, "")
	require.NoError(t, err)
	require.Equal(t, marker.LastReadAt, again.PreviousLastReadAt)
}

func TestChattoCore_PostMessagePreservesThreadLastOpened(t *testing.T) {
	core, _ := setupTestCore(t)
	ctx := testContext(t)

	// Setup
	room, err := core.CreateRoom(ctx, "test-user", KindChannel, "", "General", "General discussion")
	if err != nil {
		t.Fatal(err)
	}
	user, err := core.CreateUser(ctx, "system", "testuser", "testuser", "password123")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := core.JoinRoom(ctx, user.Id, KindChannel, user.Id, room.Id); err != nil {
		t.Fatal(err)
	}

	// Post a root message to create a thread
	rootMsg, err := core.PostMessage(ctx, KindChannel, room.Id, user.Id, "Root message", nil, "", "", nil, false)
	if err != nil {
		t.Fatalf("Failed to post root message: %v", err)
	}
	threadRootEventId := rootMsg.Id

	// Initially thread should not be "opened"
	lastOpened, err := core.ReadState().GetThreadReadMarker(ctx, user.Id, room.Id, threadRootEventId)
	if err != nil {
		t.Fatalf("Failed to get thread last opened: %v", err)
	}
	if lastOpened != nil {
		t.Errorf("Expected no marker for unopened thread, got %v", lastOpened)
	}

	// Post a thread reply
	reply, err := core.PostMessage(ctx, KindChannel, room.Id, user.Id, "Thread reply", nil, threadRootEventId, "", nil, false)
	if err != nil {
		t.Fatalf("Failed to post thread reply: %v", err)
	}

	// Posting does not imply that the thread or its parent room was read.
	lastOpened, err = core.ReadState().GetThreadReadMarker(ctx, user.Id, room.Id, threadRootEventId)
	if err != nil {
		t.Fatalf("Failed to get thread last opened after reply: %v", err)
	}
	if lastOpened != nil {
		t.Fatal("posting created a thread read marker")
	}
	if readID, _, err := core.readStateModel.PeekLastReadEventID(ctx, user.Id, room.Id); err != nil || readID != "" {
		t.Fatalf("posting a reply advanced the room marker: readID=%q err=%v", readID, err)
	}
	if _, err := core.ReadState().MarkThreadAsRead(ctx, user.Id, room.Id, threadRootEventId, reply.Id); err != nil {
		t.Fatal(err)
	}
	if _, err := core.PostMessage(ctx, KindChannel, room.Id, user.Id, "Later reply", nil, threadRootEventId, "", nil, true); err != nil {
		t.Fatal(err)
	}
	lastOpened, err = core.ReadState().GetThreadReadMarker(ctx, user.Id, room.Id, threadRootEventId)
	if err != nil || lastOpened == nil || lastOpened.EventID != reply.Id {
		t.Fatalf("posting advanced the thread marker: marker=%v err=%v", lastOpened, err)
	}
	if readID, _, err := core.readStateModel.PeekLastReadEventID(ctx, user.Id, room.Id); err != nil || readID != "" {
		t.Fatalf("echoing a reply advanced the room marker: readID=%q err=%v", readID, err)
	}
}

func TestChattoCore_ThreadFollow(t *testing.T) {
	core, _ := setupTestCore(t)
	ctx := testContext(t)

	room := mustCreateRoom(t, ctx, core, "test-user", KindChannel, "", "General", "General discussion")
	user := mustCreateUser(t, ctx, core, "system", "testuser", "testuser", "password123")
	threadRootEventId := "test-thread-root-123"

	t.Run("IsFollowingThread returns false for unfollowed thread", func(t *testing.T) {
		isFollowing, err := core.IsFollowingThread(ctx, KindChannel, user.Id, room.Id, threadRootEventId)
		if err != nil {
			t.Fatalf("Failed to check thread follow: %v", err)
		}
		if isFollowing {
			t.Error("Expected not following for new thread")
		}
	})

	t.Run("FollowThread then IsFollowingThread returns true", func(t *testing.T) {
		err := core.FollowThread(ctx, KindChannel, user.Id, room.Id, threadRootEventId)
		if err != nil {
			t.Fatalf("Failed to follow thread: %v", err)
		}

		followEvents, _, err := core.EventPublisher.SubjectEvents(ctx, evtstream.RoomAggregate(room.Id).Subject(evtstream.EventThreadFollowed))
		if err != nil {
			t.Fatalf("SubjectEvents(thread_followed): %v", err)
		}
		if len(followEvents) != 1 {
			t.Fatalf("Expected one thread_followed event, got %d", len(followEvents))
		}
		follow := followEvents[0].GetThreadFollowed()
		if follow == nil {
			t.Fatalf("Expected ThreadFollowed payload, got %#v", followEvents[0])
		}
		if follow.GetUserId() != user.Id || follow.GetRoomId() != room.Id || follow.GetThreadRootEventId() != threadRootEventId {
			t.Fatalf("Unexpected thread_followed payload: %#v", follow)
		}
		if got := follow.GetSource(); got != evtv1.ThreadFollowSource_THREAD_FOLLOW_SOURCE_MANUAL {
			t.Fatalf("ThreadFollowed source = %v, want manual", got)
		}

		isFollowing, err := core.IsFollowingThread(ctx, KindChannel, user.Id, room.Id, threadRootEventId)
		if err != nil {
			t.Fatalf("Failed to check thread follow: %v", err)
		}
		if !isFollowing {
			t.Error("Expected following after FollowThread")
		}
	})

	t.Run("FollowThread is idempotent", func(t *testing.T) {
		err := core.FollowThread(ctx, KindChannel, user.Id, room.Id, threadRootEventId)
		if err != nil {
			t.Fatalf("Failed to follow thread second time: %v", err)
		}
	})

	t.Run("UnfollowThread then IsFollowingThread returns false", func(t *testing.T) {
		err := core.UnfollowThread(ctx, KindChannel, user.Id, room.Id, threadRootEventId)
		if err != nil {
			t.Fatalf("Failed to unfollow thread: %v", err)
		}

		isFollowing, err := core.IsFollowingThread(ctx, KindChannel, user.Id, room.Id, threadRootEventId)
		if err != nil {
			t.Fatalf("Failed to check thread follow: %v", err)
		}
		if isFollowing {
			t.Error("Expected not following after UnfollowThread")
		}

		unfollowEvents, _, err := core.EventPublisher.SubjectEvents(ctx, evtstream.RoomAggregate(room.Id).Subject(evtstream.EventThreadUnfollowed))
		if err != nil {
			t.Fatalf("SubjectEvents(thread_unfollowed): %v", err)
		}
		if len(unfollowEvents) != 1 {
			t.Fatalf("Expected one thread_unfollowed event, got %d", len(unfollowEvents))
		}
		unfollow := unfollowEvents[0].GetThreadUnfollowed()
		if unfollow == nil {
			t.Fatalf("Expected ThreadUnfollowed payload, got %#v", unfollowEvents[0])
		}
		if unfollow.GetUserId() != user.Id || unfollow.GetRoomId() != room.Id || unfollow.GetThreadRootEventId() != threadRootEventId {
			t.Fatalf("Unexpected thread_unfollowed payload: %#v", unfollow)
		}
	})

	t.Run("UnfollowThread is idempotent", func(t *testing.T) {
		err := core.UnfollowThread(ctx, KindChannel, user.Id, room.Id, threadRootEventId)
		if err != nil {
			t.Fatalf("Failed to unfollow thread second time: %v", err)
		}
	})
}

func TestChattoCore_GetThreadFollowers(t *testing.T) {
	core, _ := setupTestCore(t)
	ctx := testContext(t)

	room := mustCreateRoom(t, ctx, core, "test-user", KindChannel, "", "General", "General discussion")
	userA := mustCreateUser(t, ctx, core, "system", "usera", "usera", "password123")
	userB := mustCreateUser(t, ctx, core, "system", "userb", "userb", "password123")
	userC := mustCreateUser(t, ctx, core, "system", "userc", "userc", "password123")
	threadRootEventId := "test-thread-root-456"

	t.Run("returns empty list for thread with no followers", func(t *testing.T) {
		followers, err := core.threadFollows.GetThreadFollowers(ctx, KindChannel, room.Id, threadRootEventId)
		if err != nil {
			t.Fatalf("Failed to get thread followers: %v", err)
		}
		if len(followers) != 0 {
			t.Errorf("Expected 0 followers, got %d", len(followers))
		}
	})

	t.Run("returns correct follower IDs", func(t *testing.T) {
		// Follow with multiple users
		core.FollowThread(ctx, KindChannel, userA.Id, room.Id, threadRootEventId)
		core.FollowThread(ctx, KindChannel, userB.Id, room.Id, threadRootEventId)
		core.FollowThread(ctx, KindChannel, userC.Id, room.Id, threadRootEventId)

		followers, err := core.threadFollows.GetThreadFollowers(ctx, KindChannel, room.Id, threadRootEventId)
		if err != nil {
			t.Fatalf("Failed to get thread followers: %v", err)
		}
		if len(followers) != 3 {
			t.Fatalf("Expected 3 followers, got %d", len(followers))
		}

		// Check all user IDs are present (order may vary)
		followerSet := map[string]bool{}
		for _, id := range followers {
			followerSet[id] = true
		}
		for _, expected := range []string{userA.Id, userB.Id, userC.Id} {
			if !followerSet[expected] {
				t.Errorf("Expected follower %s not found", expected)
			}
		}
	})

	t.Run("excludes unfollowed users", func(t *testing.T) {
		core.UnfollowThread(ctx, KindChannel, userB.Id, room.Id, threadRootEventId)

		followers, err := core.threadFollows.GetThreadFollowers(ctx, KindChannel, room.Id, threadRootEventId)
		if err != nil {
			t.Fatalf("Failed to get thread followers: %v", err)
		}
		if len(followers) != 2 {
			t.Fatalf("Expected 2 followers after unfollow, got %d", len(followers))
		}

		for _, id := range followers {
			if id == userB.Id {
				t.Error("Unfollowed user should not be in followers list")
			}
		}
	})
}

func TestChattoCore_ListFollowedThreads(t *testing.T) {
	core, _ := setupTestCore(t)
	ctx := testContext(t)

	room1 := mustCreateRoom(t, ctx, core, "test-user", KindChannel, "", "room-one", "First room")
	room2 := mustCreateRoom(t, ctx, core, "test-user", KindChannel, "", "room-two", "Second room")
	userA := mustCreateUser(t, ctx, core, "system", "usera", "usera", "password123")
	userB := mustCreateUser(t, ctx, core, "system", "userb", "userb", "password123")
	core.JoinRoom(ctx, userA.Id, KindChannel, userA.Id, room1.Id)
	core.JoinRoom(ctx, userA.Id, KindChannel, userA.Id, room2.Id)
	core.JoinRoom(ctx, userB.Id, KindChannel, userB.Id, room1.Id)
	core.JoinRoom(ctx, userB.Id, KindChannel, userB.Id, room2.Id)

	t.Run("returns empty list when no threads are followed", func(t *testing.T) {
		threads, err := core.threadFollows.listFollowedThreads(ctx, userA.Id, []RoomKind{KindChannel})
		if err != nil {
			t.Fatalf("Failed to list followed threads: %v", err)
		}
		if len(threads) != 0 {
			t.Errorf("Expected 0 followed threads, got %d", len(threads))
		}
	})

	// Create thread 1 in room1: User A posts root, User B replies
	rootMsg1, err := core.PostMessage(ctx, KindChannel, room1.Id, userA.Id, "Root message 1", nil, "", "", nil, false)
	require.NoError(t, err)
	time.Sleep(10 * time.Millisecond) // Ensure distinct timestamps
	_, err = core.PostMessage(ctx, KindChannel, room1.Id, userB.Id, "Reply to thread 1", nil, rootMsg1.Id, "", nil, false)
	require.NoError(t, err)

	// Create thread 2 in room2: User A posts root, User B replies twice (to get a newer lastReplyAt)
	rootMsg2, err := core.PostMessage(ctx, KindChannel, room2.Id, userA.Id, "Root message 2", nil, "", "", nil, false)
	require.NoError(t, err)
	time.Sleep(10 * time.Millisecond)
	_, err = core.PostMessage(ctx, KindChannel, room2.Id, userB.Id, "First reply to thread 2", nil, rootMsg2.Id, "", nil, false)
	require.NoError(t, err)
	time.Sleep(10 * time.Millisecond)
	_, err = core.PostMessage(ctx, KindChannel, room2.Id, userB.Id, "Second reply to thread 2", nil, rootMsg2.Id, "", nil, false)
	require.NoError(t, err)

	t.Run("returns followed threads sorted by last activity", func(t *testing.T) {
		// User A auto-follows both threads (root author auto-follow on first reply)
		threads, err := core.threadFollows.listFollowedThreads(ctx, userA.Id, []RoomKind{KindChannel})
		if err != nil {
			t.Fatalf("Failed to list followed threads: %v", err)
		}
		if len(threads) != 2 {
			t.Fatalf("Expected 2 followed threads, got %d", len(threads))
		}

		// Thread 2 should be first (more recent last reply)
		if threads[0].ThreadRootEventID != rootMsg2.Id {
			t.Errorf("Expected thread 2 first (newest), got %s", threads[0].ThreadRootEventID)
		}
		if threads[1].ThreadRootEventID != rootMsg1.Id {
			t.Errorf("Expected thread 1 second (older), got %s", threads[1].ThreadRootEventID)
		}
	})

	t.Run("returns a paged followed thread list", func(t *testing.T) {
		page, err := core.threadFollows.ListFollowedThreadsPage(ctx, userA.Id, []RoomKind{KindChannel}, false, 1, 0, ThreadRootAuthorAll, ThreadOrderDefault)
		if err != nil {
			t.Fatalf("Failed to list followed thread page: %v", err)
		}
		if page.TotalCount != 2 {
			t.Fatalf("TotalCount = %d, want 2", page.TotalCount)
		}
		if !page.HasMore {
			t.Fatal("HasMore = false, want true for first page")
		}
		if len(page.Threads) != 1 {
			t.Fatalf("page len = %d, want 1", len(page.Threads))
		}
		if page.Threads[0].ThreadRootEventID != rootMsg2.Id {
			t.Errorf("first page root = %q, want %q", page.Threads[0].ThreadRootEventID, rootMsg2.Id)
		}

		page, err = core.threadFollows.ListFollowedThreadsPage(ctx, userA.Id, []RoomKind{KindChannel}, false, 1, 1, ThreadRootAuthorAll, ThreadOrderDefault)
		if err != nil {
			t.Fatalf("Failed to list followed thread second page: %v", err)
		}
		if page.HasMore {
			t.Fatal("HasMore = true, want false for final page")
		}
		if len(page.Threads) != 1 {
			t.Fatalf("second page len = %d, want 1", len(page.Threads))
		}
		if page.Threads[0].ThreadRootEventID != rootMsg1.Id {
			t.Errorf("second page root = %q, want %q", page.Threads[0].ThreadRootEventID, rootMsg1.Id)
		}
	})

	t.Run("includes correct metadata", func(t *testing.T) {
		threads, err := core.threadFollows.listFollowedThreads(ctx, userA.Id, []RoomKind{KindChannel})
		if err != nil {
			t.Fatalf("Failed to list followed threads: %v", err)
		}

		// Thread 2 (first in list) has 2 replies
		thread2 := threads[0]
		if thread2.ReplyCount != 2 {
			t.Errorf("Expected 2 replies for thread 2, got %d", thread2.ReplyCount)
		}
		if thread2.RoomID != room2.Id {
			t.Errorf("Expected room2 ID, got %s", thread2.RoomID)
		}
		if thread2.Kind != KindChannel {
			t.Errorf("Expected channel kind, got %s", thread2.Kind)
		}
		if thread2.LastReplyAt == nil {
			t.Error("Expected LastReplyAt to be set for thread 2")
		}

		// Thread 1 has 1 reply
		thread1 := threads[1]
		if thread1.ReplyCount != 1 {
			t.Errorf("Expected 1 reply for thread 1, got %d", thread1.ReplyCount)
		}
	})

	t.Run("hasUnreadReplies is true when thread has activity after last opened", func(t *testing.T) {
		threads, err := core.threadFollows.listFollowedThreads(ctx, userA.Id, []RoomKind{KindChannel})
		if err != nil {
			t.Fatalf("Failed to list followed threads: %v", err)
		}

		// Both threads should be unread: auto-follow does not mark them read.
		for _, thread := range threads {
			if !thread.HasUnreadReplies {
				t.Errorf("Expected HasUnreadReplies=true for thread %s (user never opened it)", thread.ThreadRootEventID)
			}
		}
	})

	t.Run("hasUnreadReplies is false after opening the thread", func(t *testing.T) {
		// User A opens thread 2
		_, err := core.ReadState().MarkThreadAsRead(ctx, userA.Id, room2.Id, rootMsg2.Id, "")
		require.NoError(t, err)

		threads, err := core.threadFollows.listFollowedThreads(ctx, userA.Id, []RoomKind{KindChannel})
		if err != nil {
			t.Fatalf("Failed to list followed threads: %v", err)
		}

		for _, thread := range threads {
			if thread.ThreadRootEventID == rootMsg2.Id {
				if thread.HasUnreadReplies {
					t.Error("Expected HasUnreadReplies=false after opening thread 2")
				}
			} else if thread.ThreadRootEventID == rootMsg1.Id {
				if !thread.HasUnreadReplies {
					t.Error("Expected HasUnreadReplies=true for thread 1 (not opened)")
				}
			}
		}
	})

	t.Run("unread-only page counts and returns only unread threads", func(t *testing.T) {
		// Thread 2 was opened in the previous subtest; thread 1 remains unread.
		page, err := core.threadFollows.ListFollowedThreadsPage(ctx, userA.Id, []RoomKind{KindChannel}, true, 1, 0, ThreadRootAuthorAll, ThreadOrderDefault)
		if err != nil {
			t.Fatalf("Failed to list unread followed thread page: %v", err)
		}
		if page.TotalCount != 1 {
			t.Fatalf("TotalCount = %d, want 1", page.TotalCount)
		}
		if page.HasMore {
			t.Fatal("HasMore = true, want false")
		}
		if len(page.Threads) != 1 || page.Threads[0].ThreadRootEventID != rootMsg1.Id {
			t.Fatalf("unread page = %+v, want only thread 1", page.Threads)
		}
		if !page.Threads[0].HasUnreadReplies {
			t.Error("HasUnreadReplies = false, want true")
		}

		page, err = core.threadFollows.ListFollowedThreadsPage(ctx, userA.Id, []RoomKind{KindChannel}, false, 0, 0, ThreadRootAuthorAll, ThreadOrderDefault)
		if err != nil {
			t.Fatalf("Failed to list all followed threads: %v", err)
		}
		if page.TotalCount != 2 {
			t.Fatalf("unfiltered TotalCount = %d, want 2", page.TotalCount)
		}
	})

	t.Run("excludes unfollowed threads", func(t *testing.T) {
		// User A unfollows thread 1
		core.UnfollowThread(ctx, KindChannel, userA.Id, room1.Id, rootMsg1.Id)

		threads, err := core.threadFollows.listFollowedThreads(ctx, userA.Id, []RoomKind{KindChannel})
		if err != nil {
			t.Fatalf("Failed to list followed threads: %v", err)
		}
		if len(threads) != 1 {
			t.Fatalf("Expected 1 followed thread after unfollow, got %d", len(threads))
		}
		if threads[0].ThreadRootEventID != rootMsg2.Id {
			t.Errorf("Expected thread 2 to remain, got %s", threads[0].ThreadRootEventID)
		}
	})

	t.Run("only returns threads for the specified user", func(t *testing.T) {
		// User B followed both threads (auto-follow from posting replies)
		threadsB, err := core.threadFollows.listFollowedThreads(ctx, userB.Id, []RoomKind{KindChannel})
		if err != nil {
			t.Fatalf("Failed to list followed threads for user B: %v", err)
		}
		if len(threadsB) != 2 {
			t.Errorf("Expected 2 followed threads for user B, got %d", len(threadsB))
		}

		// User A should still only have 1 (unfollowed thread 1 above)
		threadsA, err := core.threadFollows.listFollowedThreads(ctx, userA.Id, []RoomKind{KindChannel})
		if err != nil {
			t.Fatalf("Failed to list followed threads for user A: %v", err)
		}
		if len(threadsA) != 1 {
			t.Errorf("Expected 1 followed thread for user A, got %d", len(threadsA))
		}
	})

	t.Run("orphaned follow key is skipped gracefully", func(t *testing.T) {
		// Manually follow a thread that has no metadata (orphaned)
		core.FollowThread(ctx, KindChannel, userA.Id, room1.Id, "nonexistent-thread-id")

		threads, err := core.threadFollows.listFollowedThreads(ctx, userA.Id, []RoomKind{KindChannel})
		if err != nil {
			t.Fatalf("Failed to list followed threads: %v", err)
		}

		// Should still work, including the orphaned thread (with zero metadata)
		foundOrphan := false
		for _, thread := range threads {
			if thread.ThreadRootEventID == "nonexistent-thread-id" {
				foundOrphan = true
				if thread.ReplyCount != 0 {
					t.Errorf("Expected 0 replies for orphaned thread, got %d", thread.ReplyCount)
				}
			}
		}
		if !foundOrphan {
			t.Error("Expected orphaned thread to still appear in list (with zero metadata)")
		}

		// Clean up
		core.UnfollowThread(ctx, KindChannel, userA.Id, room1.Id, "nonexistent-thread-id")
	})

	t.Run("returns empty list for empty kinds slice", func(t *testing.T) {
		threads, err := core.threadFollows.listFollowedThreads(ctx, userA.Id, []RoomKind{})
		if err != nil {
			t.Fatalf("Failed to list followed threads: %v", err)
		}
		if len(threads) != 0 {
			t.Errorf("Expected 0 followed threads for empty kinds, got %d", len(threads))
		}
	})

}

func TestChattoCore_ListFollowedThreadsUsesRootActivityForThreadsWithoutReplies(t *testing.T) {
	core, _ := setupTestCore(t)
	ctx := testContext(t)

	alice, err := core.CreateUser(ctx, SystemActorID, "thread-order-alice", "Thread Order Alice", "password")
	if err != nil {
		t.Fatalf("CreateUser alice: %v", err)
	}
	bob, err := core.CreateUser(ctx, SystemActorID, "thread-order-bob", "Thread Order Bob", "password")
	if err != nil {
		t.Fatalf("CreateUser bob: %v", err)
	}
	room, err := core.CreateRoom(ctx, alice.Id, KindChannel, "", "thread-order-room", "")
	if err != nil {
		t.Fatalf("CreateRoom: %v", err)
	}
	for _, userID := range []string{alice.Id, bob.Id} {
		if _, err := core.JoinRoom(ctx, userID, KindChannel, userID, room.Id); err != nil {
			t.Fatalf("JoinRoom %s: %v", userID, err)
		}
	}

	olderRoot, err := core.PostMessage(ctx, KindChannel, room.Id, alice.Id, "older root", nil, "", "", nil, false)
	if err != nil {
		t.Fatalf("PostMessage older root: %v", err)
	}
	if _, err := core.PostMessage(ctx, KindChannel, room.Id, bob.Id, "older reply", nil, olderRoot.Id, "", nil, false); err != nil {
		t.Fatalf("PostMessage older reply: %v", err)
	}
	time.Sleep(10 * time.Millisecond)
	newerRoot, err := core.PostMessage(ctx, KindChannel, room.Id, alice.Id, "newer root", nil, "", "", nil, false)
	if err != nil {
		t.Fatalf("PostMessage newer root: %v", err)
	}
	if err := core.FollowThread(ctx, KindChannel, alice.Id, room.Id, newerRoot.Id); err != nil {
		t.Fatalf("FollowThread newer root: %v", err)
	}

	threads, err := core.threadFollows.listFollowedThreads(ctx, alice.Id, []RoomKind{KindChannel})
	if err != nil {
		t.Fatalf("ListFollowedThreads: %v", err)
	}
	if len(threads) != 2 {
		t.Fatalf("followed threads = %d, want 2", len(threads))
	}
	if got := threads[0].ThreadRootEventID; got != newerRoot.Id {
		t.Fatalf("first followed thread = %q, want newer root %q", got, newerRoot.Id)
	}
	if threads[0].ActivityAt == nil || !threads[0].ActivityAt.Equal(newerRoot.GetCreatedAt().AsTime()) {
		t.Fatalf("newer root activity = %v, want %v", threads[0].ActivityAt, newerRoot.GetCreatedAt().AsTime())
	}
}

func TestChattoCore_PostMessage_AutoFollowsThread(t *testing.T) {
	core, _ := setupTestCore(t)
	ctx := testContext(t)

	room := mustCreateRoom(t, ctx, core, "test-user", KindChannel, "", "General", "General discussion")
	userA := mustCreateUser(t, ctx, core, "system", "usera", "usera", "password123")
	userB := mustCreateUser(t, ctx, core, "system", "userb", "userb", "password123")
	core.JoinRoom(ctx, userA.Id, KindChannel, userA.Id, room.Id)
	core.JoinRoom(ctx, userB.Id, KindChannel, userB.Id, room.Id)

	// User A posts root message
	rootMsg, err := core.PostMessage(ctx, KindChannel, room.Id, userA.Id, "Root message", nil, "", "", nil, false)
	if err != nil {
		t.Fatalf("Failed to post root message: %v", err)
	}

	// Neither user should be following yet (no thread exists)
	isFollowing, _ := core.IsFollowingThread(ctx, KindChannel, userA.Id, room.Id, rootMsg.Id)
	if isFollowing {
		t.Error("Root author should not be following before any replies")
	}

	// User B replies - both should be auto-followed
	_, err = core.PostMessage(ctx, KindChannel, room.Id, userB.Id, "Reply from B", nil, rootMsg.Id, "", nil, false)
	if err != nil {
		t.Fatalf("Failed to post reply: %v", err)
	}

	isFollowingA, _ := core.IsFollowingThread(ctx, KindChannel, userA.Id, room.Id, rootMsg.Id)
	isFollowingB, _ := core.IsFollowingThread(ctx, KindChannel, userB.Id, room.Id, rootMsg.Id)
	if !isFollowingA {
		t.Error("Root author should be auto-followed after first reply")
	}
	if !isFollowingB {
		t.Error("Reply author should be auto-followed after posting")
	}
}

func TestChattoCore_PostMessage_ReFollowsAfterUnfollow(t *testing.T) {
	core, _ := setupTestCore(t)
	ctx := testContext(t)

	room := mustCreateRoom(t, ctx, core, "test-user", KindChannel, "", "General", "General discussion")
	userA := mustCreateUser(t, ctx, core, "system", "usera", "usera", "password123")
	userB := mustCreateUser(t, ctx, core, "system", "userb", "userb", "password123")
	core.JoinRoom(ctx, userA.Id, KindChannel, userA.Id, room.Id)
	core.JoinRoom(ctx, userB.Id, KindChannel, userB.Id, room.Id)

	// Create thread
	rootMsg, err := core.PostMessage(ctx, KindChannel, room.Id, userA.Id, "Root", nil, "", "", nil, false)
	require.NoError(t, err)
	core.PostMessage(ctx, KindChannel, room.Id, userB.Id, "Reply 1", nil, rootMsg.Id, "", nil, false)

	// User B explicitly unfollows
	core.UnfollowThread(ctx, KindChannel, userB.Id, room.Id, rootMsg.Id)
	isFollowing, _ := core.IsFollowingThread(ctx, KindChannel, userB.Id, room.Id, rootMsg.Id)
	if isFollowing {
		t.Fatal("User B should not be following after unfollow")
	}

	// User B posts again - should be re-followed (posting always re-follows)
	_, err = core.PostMessage(ctx, KindChannel, room.Id, userB.Id, "Reply 2", nil, rootMsg.Id, "", nil, false)
	if err != nil {
		t.Fatalf("Failed to post second reply: %v", err)
	}

	isFollowing, _ = core.IsFollowingThread(ctx, KindChannel, userB.Id, room.Id, rootMsg.Id)
	if !isFollowing {
		t.Error("User B should be re-followed after posting again")
	}
}

func TestChattoCore_PostMessage_RootAuthorUnfollowRespected(t *testing.T) {
	core, _ := setupTestCore(t)
	ctx := testContext(t)

	room := mustCreateRoom(t, ctx, core, "test-user", KindChannel, "", "General", "General discussion")
	userA := mustCreateUser(t, ctx, core, "system", "usera", "usera", "password123")
	userB := mustCreateUser(t, ctx, core, "system", "userb", "userb", "password123")
	userC := mustCreateUser(t, ctx, core, "system", "userc", "userc", "password123")
	core.JoinRoom(ctx, userA.Id, KindChannel, userA.Id, room.Id)
	core.JoinRoom(ctx, userB.Id, KindChannel, userB.Id, room.Id)
	core.JoinRoom(ctx, userC.Id, KindChannel, userC.Id, room.Id)

	// User A posts root message, User B replies (auto-follows both)
	rootMsg, err := core.PostMessage(ctx, KindChannel, room.Id, userA.Id, "Root", nil, "", "", nil, false)
	require.NoError(t, err)
	core.PostMessage(ctx, KindChannel, room.Id, userB.Id, "Reply 1", nil, rootMsg.Id, "", nil, false)

	// Verify User A was auto-followed on first reply
	isFollowing, _ := core.IsFollowingThread(ctx, KindChannel, userA.Id, room.Id, rootMsg.Id)
	if !isFollowing {
		t.Fatal("Root author should be auto-followed after first reply")
	}

	// Root author explicitly unfollows
	core.UnfollowThread(ctx, KindChannel, userA.Id, room.Id, rootMsg.Id)
	isFollowing, _ = core.IsFollowingThread(ctx, KindChannel, userA.Id, room.Id, rootMsg.Id)
	if isFollowing {
		t.Fatal("Root author should not be following after explicit unfollow")
	}

	// Same user posts another reply — root author should NOT be re-followed (2-user case)
	_, err = core.PostMessage(ctx, KindChannel, room.Id, userB.Id, "Reply 2", nil, rootMsg.Id, "", nil, false)
	if err != nil {
		t.Fatalf("Failed to post reply: %v", err)
	}

	isFollowing, _ = core.IsFollowingThread(ctx, KindChannel, userA.Id, room.Id, rootMsg.Id)
	if isFollowing {
		t.Error("Root author should NOT be re-followed after explicit unfollow (2-user case)")
	}

	// A third user posts a reply — root author should still NOT be re-followed
	_, err = core.PostMessage(ctx, KindChannel, room.Id, userC.Id, "Reply 3", nil, rootMsg.Id, "", nil, false)
	if err != nil {
		t.Fatalf("Failed to post reply: %v", err)
	}

	isFollowing, _ = core.IsFollowingThread(ctx, KindChannel, userA.Id, room.Id, rootMsg.Id)
	if isFollowing {
		t.Error("Root author should NOT be re-followed after explicit unfollow (3-user case)")
	}
}

func TestChattoCore_PostMessage_DirectMentionAutoFollowsThread(t *testing.T) {
	core, _ := setupTestCore(t)
	ctx := testContext(t)

	room := mustCreateRoom(t, ctx, core, SystemActorID, KindChannel, "", "General", "General discussion")
	rootAuthor := mustCreateUser(t, ctx, core, SystemActorID, "mention-root", "Mention Root", "password123")
	replyAuthor := mustCreateUser(t, ctx, core, SystemActorID, "mention-reply", "Mention Reply", "password123")
	mentioned := mustCreateUser(t, ctx, core, SystemActorID, "mention-target", "Mention Target", "password123")
	core.JoinRoom(ctx, rootAuthor.Id, KindChannel, rootAuthor.Id, room.Id)
	core.JoinRoom(ctx, replyAuthor.Id, KindChannel, replyAuthor.Id, room.Id)
	core.JoinRoom(ctx, mentioned.Id, KindChannel, mentioned.Id, room.Id)
	// Isolate mention delivery from current-state thread-activity delivery.
	// The direct-mention policy must still cause the automatic follow.
	_, err := core.NotificationPolicy().SetServerNotificationMode(ctx, mentioned.Id,
		notificationTestSignalFollowedThread, evtv1.NotificationDeliveryMode_NOTIFICATION_DELIVERY_MODE_OFF)
	require.NoError(t, err)

	rootMsg, err := core.PostMessage(ctx, KindChannel, room.Id, rootAuthor.Id, "Root", nil, "", "", nil, false)
	if err != nil {
		t.Fatalf("Post root: %v", err)
	}
	if _, err := core.PostMessage(ctx, KindChannel, room.Id, replyAuthor.Id, "Looping in @mention-target", nil, rootMsg.Id, "", nil, false); err != nil {
		t.Fatalf("Post direct mention reply: %v", err)
	}

	isFollowing, err := core.IsFollowingThread(ctx, KindChannel, mentioned.Id, room.Id, rootMsg.Id)
	if err != nil {
		t.Fatalf("IsFollowingThread: %v", err)
	}
	if !isFollowing {
		t.Fatal("directly mentioned user should be auto-following the thread")
	}

	notifications := testNotificationOccurrences(t, core, mentioned.Id)
	if len(notifications) != 1 || !testOccurrenceHasKind(notifications[0], notificationTestSignalDirectMention) {
		t.Fatalf("expected one mention notification, got %#v", notifications)
	}
}

func TestChattoCore_PostMessage_DirectMentionRespectsExplicitUnfollow(t *testing.T) {
	core, _ := setupTestCore(t)
	ctx := testContext(t)

	room := mustCreateRoom(t, ctx, core, SystemActorID, KindChannel, "", "General", "General discussion")
	rootAuthor := mustCreateUser(t, ctx, core, SystemActorID, "unfollow-root", "Unfollow Root", "password123")
	replyAuthor := mustCreateUser(t, ctx, core, SystemActorID, "unfollow-reply", "Unfollow Reply", "password123")
	mentioned := mustCreateUser(t, ctx, core, SystemActorID, "unfollow-target", "Unfollow Target", "password123")
	core.JoinRoom(ctx, rootAuthor.Id, KindChannel, rootAuthor.Id, room.Id)
	core.JoinRoom(ctx, replyAuthor.Id, KindChannel, replyAuthor.Id, room.Id)
	core.JoinRoom(ctx, mentioned.Id, KindChannel, mentioned.Id, room.Id)

	rootMsg, err := core.PostMessage(ctx, KindChannel, room.Id, rootAuthor.Id, "Root", nil, "", "", nil, false)
	require.NoError(t, err)
	if err := core.FollowThread(ctx, KindChannel, mentioned.Id, room.Id, rootMsg.Id); err != nil {
		t.Fatalf("FollowThread: %v", err)
	}
	if err := core.UnfollowThread(ctx, KindChannel, mentioned.Id, room.Id, rootMsg.Id); err != nil {
		t.Fatalf("UnfollowThread: %v", err)
	}

	if _, err := core.PostMessage(ctx, KindChannel, room.Id, replyAuthor.Id, "Still need @unfollow-target here", nil, rootMsg.Id, "", nil, false); err != nil {
		t.Fatalf("Post direct mention reply: %v", err)
	}

	isFollowing, err := core.IsFollowingThread(ctx, KindChannel, mentioned.Id, room.Id, rootMsg.Id)
	if err != nil {
		t.Fatalf("IsFollowingThread: %v", err)
	}
	if isFollowing {
		t.Fatal("direct mention should not restore an explicitly unfollowed thread")
	}

	notifications := testNotificationOccurrences(t, core, mentioned.Id)
	if len(notifications) != 1 || !testOccurrenceHasKind(notifications[0], notificationTestSignalDirectMention) {
		t.Fatalf("expected mention notification despite explicit unfollow, got %#v", notifications)
	}

	if err := core.FollowThread(ctx, KindChannel, mentioned.Id, room.Id, rootMsg.Id); err != nil {
		t.Fatalf("FollowThread after unfollow: %v", err)
	}
	isFollowing, err = core.IsFollowingThread(ctx, KindChannel, mentioned.Id, room.Id, rootMsg.Id)
	if err != nil {
		t.Fatalf("IsFollowingThread after follow: %v", err)
	}
	if !isFollowing {
		t.Fatal("manual follow should clear explicit unfollow state")
	}
}

func TestChattoCore_PostMessage_BroadMentionsDoNotAutoFollowThread(t *testing.T) {
	core, _ := setupTestCore(t)
	ctx := testContext(t)

	room := mustCreateRoom(t, ctx, core, SystemActorID, KindChannel, "", "General", "General discussion")
	rootAuthor := mustCreateUser(t, ctx, core, SystemActorID, "broad-root", "Broad Root", "password123")
	replyAuthor := mustCreateUser(t, ctx, core, SystemActorID, "broad-reply", "Broad Reply", "password123")
	mentioned := mustCreateUser(t, ctx, core, SystemActorID, "broad-target", "Broad Target", "password123")
	core.JoinRoom(ctx, rootAuthor.Id, KindChannel, rootAuthor.Id, room.Id)
	core.JoinRoom(ctx, replyAuthor.Id, KindChannel, replyAuthor.Id, room.Id)
	core.JoinRoom(ctx, mentioned.Id, KindChannel, mentioned.Id, room.Id)
	if _, err := core.CreateServerRole(ctx, SystemActorID, "supportthread", "Support Thread", "Support thread responders", true); err != nil {
		t.Fatalf("CreateServerRole: %v", err)
	}
	if err := core.AssignServerRole(ctx, SystemActorID, mentioned.Id, "supportthread"); err != nil {
		t.Fatalf("AssignServerRole: %v", err)
	}

	rootMsg, err := core.PostMessage(ctx, KindChannel, room.Id, rootAuthor.Id, "Root", nil, "", "", nil, false)
	require.NoError(t, err)
	if _, err := core.PostMessage(ctx, KindChannel, room.Id, replyAuthor.Id, "@supportthread @all please look", nil, rootMsg.Id, "", nil, false); err != nil {
		t.Fatalf("Post broad mention reply: %v", err)
	}

	isFollowing, err := core.IsFollowingThread(ctx, KindChannel, mentioned.Id, room.Id, rootMsg.Id)
	if err != nil {
		t.Fatalf("IsFollowingThread: %v", err)
	}
	if isFollowing {
		t.Fatal("role and broadcast mentions should not auto-follow recipients")
	}
}

func TestChattoCore_PostMessage_DisabledDirectMentionDoesNotAutoFollowThread(t *testing.T) {
	core, _ := setupTestCore(t)
	ctx := testContext(t)

	room := mustCreateRoom(t, ctx, core, SystemActorID, KindChannel, "", "General", "General discussion")
	rootAuthor := mustCreateUser(t, ctx, core, SystemActorID, "muted-root", "Muted Root", "password123")
	replyAuthor := mustCreateUser(t, ctx, core, SystemActorID, "muted-reply", "Muted Reply", "password123")
	mentioned := mustCreateUser(t, ctx, core, SystemActorID, "muted-target", "Muted Target", "password123")
	core.JoinRoom(ctx, rootAuthor.Id, KindChannel, rootAuthor.Id, room.Id)
	core.JoinRoom(ctx, replyAuthor.Id, KindChannel, replyAuthor.Id, room.Id)
	core.JoinRoom(ctx, mentioned.Id, KindChannel, mentioned.Id, room.Id)
	if _, err := core.NotificationPolicy().SetRoomNotificationMode(ctx, mentioned.Id, room.Id, notificationTestSignalDirectMention, evtv1.NotificationDeliveryMode_NOTIFICATION_DELIVERY_MODE_OFF); err != nil {
		t.Fatalf("SetRoomNotificationMode: %v", err)
	}

	rootMsg, err := core.PostMessage(ctx, KindChannel, room.Id, rootAuthor.Id, "Root", nil, "", "", nil, false)
	require.NoError(t, err)
	if _, err := core.PostMessage(ctx, KindChannel, room.Id, replyAuthor.Id, "Muted ping @muted-target", nil, rootMsg.Id, "", nil, false); err != nil {
		t.Fatalf("Post muted direct mention reply: %v", err)
	}

	isFollowing, err := core.IsFollowingThread(ctx, KindChannel, mentioned.Id, room.Id, rootMsg.Id)
	if err != nil {
		t.Fatalf("IsFollowingThread: %v", err)
	}
	if isFollowing {
		t.Fatal("disabled direct mention should not auto-follow the recipient")
	}
	notifications := testNotificationOccurrences(t, core, mentioned.Id)
	if len(notifications) != 0 {
		t.Fatalf("expected no notifications for disabled direct mention, got %#v", notifications)
	}
}

func TestChattoCore_LegacyThreadFollowValueIsIgnored(t *testing.T) {
	ctx := testContext(t)
	_, nc := testutil.StartNATS(t)
	cfg := config.CoreConfig{
		SecretKey: "test-core-secret",
		Assets:    config.AssetsConfig{SigningSecret: "test-signing-secret"},
	}

	first, err := NewChattoCore(ctx, nc, cfg)
	if err != nil {
		t.Fatalf("NewChattoCore first: %v", err)
	}
	if _, err := first.storage.runtimeStateKV.Put(ctx, "thread_follow.U1.R1.ROOT", []byte{0x01}); err != nil {
		t.Fatalf("write retired thread follow marker: %v", err)
	}

	second, err := NewChattoCore(ctx, nc, cfg)
	if err != nil {
		t.Fatalf("NewChattoCore second: %v", err)
	}
	if got := second.roomModel.threadFollowState("U1", "R1", "ROOT"); got != ThreadFollowStateNone {
		t.Fatalf("retired thread follow marker was imported: %q", got)
	}
}

func TestChattoCore_NotifyThreadFollowers(t *testing.T) {
	core, _ := setupTestCore(t)
	ctx := testContext(t)

	room := mustCreateRoom(t, ctx, core, "test-user", KindChannel, "", "General", "General discussion")
	userA := mustCreateUser(t, ctx, core, "system", "usera", "usera", "password123")
	userB := mustCreateUser(t, ctx, core, "system", "userb", "userb", "password123")
	userC := mustCreateUser(t, ctx, core, "system", "userc", "userc", "password123")
	core.JoinRoom(ctx, userA.Id, KindChannel, userA.Id, room.Id)
	core.JoinRoom(ctx, userB.Id, KindChannel, userB.Id, room.Id)
	core.JoinRoom(ctx, userC.Id, KindChannel, userC.Id, room.Id)

	// User A creates thread, User B replies (both auto-followed)
	rootMsg, err := core.PostMessage(ctx, KindChannel, room.Id, userA.Id, "Root", nil, "", "", nil, false)
	require.NoError(t, err)
	core.PostMessage(ctx, KindChannel, room.Id, userB.Id, "Reply from B", nil, rootMsg.Id, "", nil, false)

	// User C also replies (auto-followed), then unfollows
	core.PostMessage(ctx, KindChannel, room.Id, userC.Id, "Reply from C", nil, rootMsg.Id, "", nil, false)
	core.UnfollowThread(ctx, KindChannel, userC.Id, room.Id, rootMsg.Id)

	// Clear all existing notifications
	testDeleteAllNotificationOccurrences(t, core, userA.Id)
	testDeleteAllNotificationOccurrences(t, core, userB.Id)
	testDeleteAllNotificationOccurrences(t, core, userC.Id)

	// User B posts another reply - should notify A (follower) but NOT C (unfollowed) or B (author)
	core.PostMessage(ctx, KindChannel, room.Id, userB.Id, "Another reply from B", nil, rootMsg.Id, "", nil, false)

	// Check notifications
	notifsA := testNotificationOccurrences(t, core, userA.Id)
	notifsB := testNotificationOccurrences(t, core, userB.Id)
	notifsC := testNotificationOccurrences(t, core, userC.Id)

	if len(notifsA) != 1 {
		t.Errorf("Expected 1 notification for user A (follower), got %d", len(notifsA))
	}
	if len(notifsB) != 0 {
		t.Errorf("Expected 0 notifications for user B (reply author), got %d", len(notifsB))
	}
	if len(notifsC) != 0 {
		t.Errorf("Expected 0 notifications for user C (unfollowed), got %d", len(notifsC))
	}
}

func TestChattoCore_PostMessage_ThreadReplyEcho(t *testing.T) {
	core, _ := setupTestCore(t)
	ctx := testContext(t)

	// Create room and user
	room := mustCreateRoom(t, ctx, core, "test-user", KindChannel, "", "General", "General discussion")
	user := mustCreateUser(t, ctx, core, "system", "echo-user", "Echo User", "password123")
	core.JoinRoom(ctx, user.Id, KindChannel, user.Id, room.Id)

	t.Run("echo publishes two events", func(t *testing.T) {
		// Post root message
		rootEvent, err := core.PostMessage(ctx, KindChannel, room.Id, user.Id, "Thread root", nil, "", "", nil, false)
		if err != nil {
			t.Fatalf("Failed to post root: %v", err)
		}

		// Post thread reply with echo
		replyEvent, err := core.PostMessage(ctx, KindChannel, room.Id, user.Id, "Thread reply echoed", nil, rootEvent.Id, "", nil, true)
		if err != nil {
			t.Fatalf("Failed to post echo reply: %v", err)
		}

		reply := replyEvent.GetMessagePosted()
		if reply == nil {
			t.Fatal("Expected MessagePosted event for reply")
		}

		// The reply should still be a thread reply (inThread contains the thread root event ID)
		if reply.InThread != rootEvent.Id {
			t.Errorf("Reply should have InThread=%q, got %q", rootEvent.Id, reply.InThread)
		}

		// GetRoomEvents should contain the echo event
		roomEventsResult, err := core.GetRoomEvents(ctx, KindChannel, room.Id, 50, nil)
		if err != nil {
			t.Fatalf("Failed to get room events: %v", err)
		}
		roomEvents := roomEventsResult.Events

		var foundEcho bool
		for _, e := range roomEvents {
			if msg := e.GetMessagePosted(); msg != nil && msg.EchoOfEventId != "" {
				foundEcho = true
				// The echo has its own envelope id. EchoOfEventId /
				// EchoFromThreadRootEventId are the shared identifiers.
				if msg.EchoOfEventId != replyEvent.Id {
					t.Errorf("Echo.EchoOfEventId should be %q, got %q", replyEvent.Id, msg.EchoOfEventId)
				}
				if msg.EchoFromThreadRootEventId != rootEvent.Id {
					t.Errorf("Echo.ThreadRootEventId should be %q, got %q", rootEvent.Id, msg.EchoFromThreadRootEventId)
				}
				break
			}
		}
		if !foundEcho {
			t.Error("Expected echo MessagePostedEvent in GetRoomEvents")
		}

		// GetThreadEvents should NOT contain the echo (only original reply)
		threadEvents, err := core.GetThreadEvents(ctx, KindChannel, room.Id, rootEvent.Id)
		if err != nil {
			t.Fatalf("Failed to get thread events: %v", err)
		}
		for _, e := range threadEvents {
			if msg := e.GetMessagePosted(); msg != nil && msg.EchoOfEventId != "" {
				t.Error("Echo MessagePostedEvent should NOT appear in GetThreadEvents")
			}
		}
	})

	t.Run("echo without thread reply is rejected", func(t *testing.T) {
		// alsoSendToChannel=true without inReplyTo doesn't make sense
		// but at the core layer, inReplyTo="" means root message, so echo is silently skipped
		event, err := core.PostMessage(ctx, KindChannel, room.Id, user.Id, "Not a reply", nil, "", "", nil, true)
		if err != nil {
			t.Fatalf("Should not fail: %v", err)
		}
		// Should be a normal message, no echo
		if event.GetMessagePosted() == nil {
			t.Fatal("Expected MessagePosted event")
		}
	})

	t.Run("reply_count only increments once with echo", func(t *testing.T) {
		// Post root
		rootEvent, err := core.PostMessage(ctx, KindChannel, room.Id, user.Id, "Root for count test", nil, "", "", nil, false)
		if err != nil {
			t.Fatalf("Failed to post root: %v", err)
		}

		// Post reply with echo
		_, err = core.PostMessage(ctx, KindChannel, room.Id, user.Id, "Reply with echo", nil, rootEvent.Id, "", nil, true)
		if err != nil {
			t.Fatalf("Failed to post reply: %v", err)
		}

		metadata := core.GetThreadMetadata(rootEvent.Id)
		if metadata.ReplyCount != 1 {
			t.Errorf("Expected ReplyCount=1 (echo should not increment), got %d", metadata.ReplyCount)
		}
	})

	t.Run("echo resolves the original body without storing a copy", func(t *testing.T) {
		// Post root and reply with echo.
		rootEvent, err := core.PostMessage(ctx, KindChannel, room.Id, user.Id, "Root for body test", nil, "", "", nil, false)
		require.NoError(t, err)
		replyEvent, err := core.PostMessage(ctx, KindChannel, room.Id, user.Id, "Shared body content", nil, rootEvent.Id, "", nil, true)
		if err != nil {
			t.Fatalf("Failed to post reply: %v", err)
		}

		// Echo and reply share the original body reference and encryption context.
		replyBody, err := core.currentMessageBody(ctx, replyEvent.Id)
		if err != nil || replyBody == nil {
			t.Fatal("reply has no projected body")
		}

		roomEventsResult, _ := core.GetRoomEvents(ctx, KindChannel, room.Id, 50, nil)
		var echoBody *evtv1.MessageBody
		var echoID string
		for _, e := range roomEventsResult.Events {
			if msg := e.GetMessagePosted(); msg != nil && msg.EchoOfEventId == replyEvent.Id {
				echoID = e.Id
				break
			}
		}
		if echoID != "" {
			echoBody, err = core.currentMessageBody(ctx, echoID)
			if err != nil {
				echoBody = nil
			}
		}
		if echoBody == nil {
			t.Fatal("Echo not found in room events (or has no projected body)")
		}
		if echoID == "" {
			t.Fatal("Echo event has no id")
		}
		if !proto.Equal(echoBody, replyBody) {
			t.Error("Echo must resolve the original body")
		}
		seqs, _, _ := core.roomModel.bodyEventSeqs(echoID)
		if len(seqs) != 0 {
			t.Fatalf("echo owns body sequences: %v", seqs)
		}
		posts, _, err := core.EventPublisher.SubjectEvents(ctx, evtstream.RoomAggregate(room.Id).Subject(evtstream.EventMessagePosted))
		require.NoError(t, err)
		for _, post := range posts {
			if post.Id == echoID {
				require.Empty(t, post.GetMessagePosted().GetMentions())
				require.Empty(t, post.GetMessagePosted().GetMentionedUserIds())
				require.Empty(t, post.GetMessagePosted().GetInReplyTo())
			}
		}
		before, _, err := core.EventPublisher.SubjectEvents(ctx, evtstream.RoomAggregate(room.Id).Subject(evtstream.EventMessageEdited))
		require.NoError(t, err)
		require.NoError(t, core.EditMessage(ctx, user.Id, KindChannel, room.Id, echoID, "Shared body content"))
		after, _, err := core.EventPublisher.SubjectEvents(ctx, evtstream.RoomAggregate(room.Id).Subject(evtstream.EventMessageEdited))
		require.NoError(t, err)
		require.Len(t, after, len(before)+1)
		require.Equal(t, replyEvent.Id, after[len(after)-1].GetMessageEdited().GetEventId())
		seqs, _, _ = core.roomModel.bodyEventSeqs(echoID)
		require.Empty(t, seqs)

		echoText, err := core.GetMessageBody(ctx, echoID)
		if err != nil {
			t.Fatalf("Failed to decrypt echo body: %v", err)
		}
		replyText, err := core.GetMessageBody(ctx, replyEvent.Id)
		if err != nil {
			t.Fatalf("Failed to decrypt reply body: %v", err)
		}
		if echoText != replyText || echoText != "Shared body content" {
			t.Errorf("Echo/reply body = %q/%q, want shared content", echoText, replyText)
		}
	})
}

func TestChattoCore_PostMessage_EchoMentionNotification(t *testing.T) {
	core, nc := setupTestCore(t)
	ctx := testContext(t)

	// Create room and two users
	room := mustCreateRoom(t, ctx, core, "system", KindChannel, "", "General", "General discussion")
	author := mustCreateUser(t, ctx, core, "system", "mention-author", "Author", "password123")
	target := mustCreateUser(t, ctx, core, "system", "mention-target", "Target", "password123")
	core.JoinRoom(ctx, author.Id, KindChannel, author.Id, room.Id)
	core.JoinRoom(ctx, target.Id, KindChannel, target.Id, room.Id)
	// Isolate the mention cause so current thread-follow state cannot add a
	// valid thread-activity occurrence to the exact-count assertions below.
	_, err := core.NotificationPolicy().SetServerNotificationMode(ctx, target.Id,
		notificationTestSignalFollowedThread, evtv1.NotificationDeliveryMode_NOTIFICATION_DELIVERY_MODE_OFF)
	require.NoError(t, err)

	t.Run("echo with mention produces exactly one notification", func(t *testing.T) {
		// Subscribe to occurrence invalidations for the target user.
		sub, err := nc.SubscribeSync(subjects.LiveSyncUserEvent(target.Id, "notification_v2"))
		if err != nil {
			t.Fatalf("Failed to subscribe: %v", err)
		}
		defer sub.Unsubscribe()
		if err := nc.Flush(); err != nil {
			t.Fatalf("Flush subscription: %v", err)
		}

		// Post root message
		rootEvent, err := core.PostMessage(ctx, KindChannel, room.Id, author.Id, "Thread root", nil, "", "", nil, false)
		if err != nil {
			t.Fatalf("Failed to post root: %v", err)
		}

		// Make thread activity eligible before posting to exercise the policy.
		require.NoError(t, core.FollowThread(ctx, KindChannel, target.Id, room.Id, rootEvent.Id))
		// Post thread reply with echo, mentioning the target user.
		reply, err := core.PostMessage(ctx, KindChannel, room.Id, author.Id, "Hey @mention-target check this out", nil, rootEvent.Id, rootEvent.Id, nil, true)
		if err != nil {
			t.Fatalf("Failed to post echo reply with mention: %v", err)
		}

		require.NotEmpty(t, reply.GetMessagePosted().GetMentions())
		echoID, ok := core.roomModel.channelEchoEventID(reply.Id)
		require.True(t, ok)
		facts, _, err := core.EventPublisher.SubjectEvents(ctx, evtstream.RoomAggregate(room.Id).Subject(evtstream.EventMessagePosted))
		require.NoError(t, err)
		var storedEcho *evtv1.Event
		for _, fact := range facts {
			if fact.Id == echoID {
				storedEcho = fact
			}
		}
		require.NotNil(t, storedEcho)
		require.Empty(t, storedEcho.GetMessagePosted().GetMentions())
		require.Empty(t, storedEcho.GetMessagePosted().GetMentionedUserIds())
		require.Empty(t, storedEcho.GetMessagePosted().GetInReplyTo())
		hydrated, err := core.HydrateMessagePost(ctx, storedEcho)
		require.NoError(t, err)
		require.Equal(t, rootEvent.Id, hydrated.GetInReplyTo())
		require.Equal(t, reply.GetMessagePosted().GetMentionedUserIds(), hydrated.GetMentionedUserIds())
		require.Len(t, hydrated.GetMentions(), len(reply.GetMessagePosted().GetMentions()))

		// The materializer is current after this, so every occurrence of the
		// reply and its echo exists.
		occurrences := testNotificationOccurrences(t, core, target.Id)
		if len(occurrences) != 1 || !testOccurrenceHasKind(occurrences[0], notificationTestSignalDirectMention) {
			t.Errorf("Expected exactly one persistent mention occurrence, got %+v", occurrences)
		}

		// Should have received exactly one occurrence creation (not one per echo).
		if _, err := sub.NextMsgWithContext(ctx); err != nil {
			t.Fatalf("wait for live mention event: %v", err)
		}
		if err := nc.Flush(); err != nil {
			t.Fatalf("Flush: %v", err)
		}
		if pending, _, _ := sub.Pending(); pending != 0 {
			t.Errorf("Expected exactly 1 live mention event, got %d more", pending)
		}
	})
}

func TestChattoCore_PostMessage_InReplyToNotification(t *testing.T) {
	core, _ := setupTestCore(t)
	ctx := testContext(t)

	// Setup: room, two users joined
	room := mustCreateRoom(t, ctx, core, "system", KindChannel, "", "general", "")
	alice := mustCreateUser(t, ctx, core, "system", "alice", "Alice", "password123")
	bob := mustCreateUser(t, ctx, core, "system", "bob", "Bob", "password123")
	core.JoinRoom(ctx, alice.Id, KindChannel, alice.Id, room.Id)
	core.JoinRoom(ctx, bob.Id, KindChannel, bob.Id, room.Id)

	t.Run("creates notification for in-reply-to author", func(t *testing.T) {
		// Alice posts a message
		aliceMsg, err := core.PostMessage(ctx, KindChannel, room.Id, alice.Id, "Hello world", nil, "", "", nil, false)
		if err != nil {
			t.Fatalf("Failed to post message: %v", err)
		}

		// Bob replies with inReplyTo (room-level reply, no thread)
		bobReply, err := core.PostMessage(ctx, KindChannel, room.Id, bob.Id, "Hi back", nil, "", aliceMsg.Id, nil, false)
		if err != nil {
			t.Fatalf("Failed to post reply: %v", err)
		}

		occurrences := testNotificationOccurrences(t, core, alice.Id)
		if len(occurrences) != 1 {
			t.Fatalf("expected exactly one occurrence for Alice, got %d", len(occurrences))
		}
		occurrence := occurrences[0]
		if !testOccurrenceHasKind(occurrence, notificationTestSignalReply) {
			t.Errorf("expected reply signal, got %+v", occurrence.GetSignal())
		}
		roomMessageTarget := NotificationOccurrenceMessageReference(occurrence)
		if roomMessageTarget.GetRoomId() != room.Id || roomMessageTarget.GetEventId() != bobReply.Id || roomMessageTarget.GetThreadRootEventId() != "" {
			t.Errorf("occurrence target = %+v, want room %q and event %q without thread", roomMessageTarget, room.Id, bobReply.Id)
		}
		if occurrence.GetActorId() != bob.Id {
			t.Errorf("occurrence actor = %q, want Bob %q", occurrence.GetActorId(), bob.Id)
		}

		// Bob should NOT have any notifications
		bobNotifs := testNotificationOccurrences(t, core, bob.Id)
		if len(bobNotifs) != 0 {
			t.Errorf("Expected 0 notifications for Bob, got %d", len(bobNotifs))
		}
	})

	t.Run("self-reply does not create notification", func(t *testing.T) {
		// Clear existing notifications
		testDeleteAllNotificationOccurrences(t, core, alice.Id)

		// Alice posts a message
		aliceMsg, err := core.PostMessage(ctx, KindChannel, room.Id, alice.Id, "Talking to myself", nil, "", "", nil, false)
		if err != nil {
			t.Fatalf("Failed to post message: %v", err)
		}

		// Alice replies to her own message
		_, err = core.PostMessage(ctx, KindChannel, room.Id, alice.Id, "Replying to myself", nil, "", aliceMsg.Id, nil, false)
		if err != nil {
			t.Fatalf("Failed to post self-reply: %v", err)
		}

		// Alice should have no reply notifications
		for _, occurrence := range testNotificationOccurrences(t, core, alice.Id) {
			if testOccurrenceHasKind(occurrence, notificationTestSignalReply) {
				t.Error("expected no reply occurrence for self-reply")
			}
		}
	})

	t.Run("disabled reply cause skips notification", func(t *testing.T) {
		// Clear existing notifications
		testDeleteAllNotificationOccurrences(t, core, alice.Id)

		if _, err := core.NotificationPolicy().SetRoomNotificationMode(ctx, alice.Id, room.Id, notificationTestSignalReply, evtv1.NotificationDeliveryMode_NOTIFICATION_DELIVERY_MODE_OFF); err != nil {
			t.Fatalf("SetRoomNotificationMode: %v", err)
		}
		defer func() {
			if _, err := core.NotificationPolicy().SetRoomNotificationMode(ctx, alice.Id, room.Id, notificationTestSignalReply, evtv1.NotificationDeliveryMode_NOTIFICATION_DELIVERY_MODE_UNSPECIFIED); err != nil {
				t.Errorf("restore reply notification mode: %v", err)
			}
		}()

		// Alice posts a message
		aliceMsg, err := core.PostMessage(ctx, KindChannel, room.Id, alice.Id, "Muted test", nil, "", "", nil, false)
		if err != nil {
			t.Fatalf("Failed to post message: %v", err)
		}

		// Bob replies
		_, err = core.PostMessage(ctx, KindChannel, room.Id, bob.Id, "Reply with notifications disabled", nil, "", aliceMsg.Id, nil, false)
		if err != nil {
			t.Fatalf("Failed to post reply: %v", err)
		}

		// Alice should have no reply occurrence while that cause is disabled.
		for _, occurrence := range testNotificationOccurrences(t, core, alice.Id) {
			if testOccurrenceHasKind(occurrence, notificationTestSignalReply) {
				t.Error("expected no reply occurrence when the reply cause is disabled")
			}
		}
	})

	t.Run("mention and reply create one occurrence", func(t *testing.T) {
		// Clear existing notifications
		testDeleteAllNotificationOccurrences(t, core, alice.Id)

		// Alice posts a message
		aliceMsg, err := core.PostMessage(ctx, KindChannel, room.Id, alice.Id, "Dedup test", nil, "", "", nil, false)
		if err != nil {
			t.Fatalf("Failed to post message: %v", err)
		}

		// Bob replies AND mentions Alice in the same message
		_, err = core.PostMessage(ctx, KindChannel, room.Id, bob.Id, "Hey @alice check this out", nil, "", aliceMsg.Id, nil, false)
		if err != nil {
			t.Fatalf("Failed to post reply with mention: %v", err)
		}

		occurrences := testNotificationOccurrences(t, core, alice.Id)
		if len(occurrences) != 1 {
			t.Fatalf("expected one occurrence, got %d", len(occurrences))
		}
		if !testOccurrenceHasKind(occurrences[0], notificationTestSignalDirectMention) {
			t.Errorf("expected one mention signal, got %+v", occurrences)
		}
	})

	t.Run("thread reply sets InThread field", func(t *testing.T) {
		// Clear existing notifications
		testDeleteAllNotificationOccurrences(t, core, alice.Id)

		// Alice posts a root message
		rootMsg, err := core.PostMessage(ctx, KindChannel, room.Id, alice.Id, "Thread root", nil, "", "", nil, false)
		if err != nil {
			t.Fatalf("Failed to post root: %v", err)
		}

		// Bob posts a thread reply
		_, err = core.PostMessage(ctx, KindChannel, room.Id, bob.Id, "Thread reply", nil, rootMsg.Id, "", nil, false)
		if err != nil {
			t.Fatalf("Failed to post thread reply: %v", err)
		}

		occurrences := testNotificationOccurrences(t, core, alice.Id)
		if len(occurrences) != 1 || !testOccurrenceHasKind(occurrences[0], notificationTestSignalFollowedThread) {
			t.Fatalf("expected one followed-thread occurrence, got %+v", occurrences)
		}
		if NotificationOccurrenceMessageReference(occurrences[0]).GetThreadRootEventId() != rootMsg.Id {
			t.Errorf("thread target = %q, want %q", NotificationOccurrenceMessageReference(occurrences[0]).GetThreadRootEventId(), rootMsg.Id)
		}
	})

	t.Run("thread mention and follower reason create one occurrence", func(t *testing.T) {
		// Clear existing notifications
		testDeleteAllNotificationOccurrences(t, core, alice.Id)

		// Alice posts a root message. The first thread reply auto-follows her
		// as root author before notifications are fanned out.
		rootMsg, err := core.PostMessage(ctx, KindChannel, room.Id, alice.Id, "Thread root with mention", nil, "", "", nil, false)
		if err != nil {
			t.Fatalf("Failed to post root: %v", err)
		}

		_, err = core.PostMessage(ctx, KindChannel, room.Id, bob.Id, "Hey @alice look at this", nil, rootMsg.Id, "", nil, false)
		if err != nil {
			t.Fatalf("Failed to post thread reply with mention: %v", err)
		}

		occurrences := testNotificationOccurrences(t, core, alice.Id)
		if len(occurrences) != 1 {
			t.Fatalf("expected one occurrence, got %d", len(occurrences))
		}
		if !testOccurrenceHasKind(occurrences[0], notificationTestSignalDirectMention) {
			t.Errorf("expected one mention signal, got %+v", occurrences)
		}
	})

	t.Run("in-thread inReplyTo notifies original author with InThread set", func(t *testing.T) {
		// Clear existing notifications
		testDeleteAllNotificationOccurrences(t, core, alice.Id)
		testDeleteAllNotificationOccurrences(t, core, bob.Id)

		// Create a third user for this test
		charlie := mustCreateUser(t, ctx, core, "system", "charlie", "Charlie", "password123")
		core.JoinRoom(ctx, charlie.Id, KindChannel, charlie.Id, room.Id)

		// Alice posts a root message (starts the thread)
		rootMsg, err := core.PostMessage(ctx, KindChannel, room.Id, alice.Id, "Thread root for inReplyTo test", nil, "", "", nil, false)
		if err != nil {
			t.Fatalf("Failed to post root: %v", err)
		}

		// Bob posts a reply in the thread
		bobMsg, err := core.PostMessage(ctx, KindChannel, room.Id, bob.Id, "Bob's thread msg", nil, rootMsg.Id, "", nil, false)
		if err != nil {
			t.Fatalf("Failed to post thread reply: %v", err)
		}

		// Clear notifications from thread participant notifications
		testDeleteAllNotificationOccurrences(t, core, alice.Id)
		testDeleteAllNotificationOccurrences(t, core, bob.Id)

		// Charlie replies to Bob's specific message within the thread (inThread + inReplyTo)
		charlieReply, err := core.PostMessage(ctx, KindChannel, room.Id, charlie.Id, "Replying to Bob in thread", nil, rootMsg.Id, bobMsg.Id, nil, false)
		if err != nil {
			t.Fatalf("Failed to post in-thread inReplyTo: %v", err)
		}

		bobOccurrences := testNotificationOccurrences(t, core, bob.Id)
		if len(bobOccurrences) != 1 || !testOccurrenceHasKind(bobOccurrences[0], notificationTestSignalReply) {
			t.Fatalf("expected Bob to get one reply occurrence, got %+v", bobOccurrences)
		}
		var target *notificationv1.NotificationMessageReference
		for _, occurrence := range bobOccurrences {
			if testOccurrenceHasKind(occurrence, notificationTestSignalReply) {
				target = NotificationOccurrenceMessageReference(occurrence)
			}
		}
		if target.GetEventId() != charlieReply.Id || target.GetThreadRootEventId() != rootMsg.Id {
			t.Errorf("occurrence target = %+v, want event %q and thread %q", target, charlieReply.Id, rootMsg.Id)
		}
	})

	t.Run("in-thread inReplyTo and followed-thread activity create one occurrence", func(t *testing.T) {
		// Clear existing notifications
		testDeleteAllNotificationOccurrences(t, core, alice.Id)
		testDeleteAllNotificationOccurrences(t, core, bob.Id)

		// Alice posts a root message
		rootMsg, err := core.PostMessage(ctx, KindChannel, room.Id, alice.Id, "Dedup thread root", nil, "", "", nil, false)
		if err != nil {
			t.Fatalf("Failed to post root: %v", err)
		}

		// Clear Alice's thread participant notification
		testDeleteAllNotificationOccurrences(t, core, alice.Id)

		// Bob replies to Alice's root message in the thread (both inThread and inReplyTo point to root)
		// Alice is both the thread root author (notifyThreadParticipants) and the inReplyTo author (notifyInReplyToAuthor)
		_, err = core.PostMessage(ctx, KindChannel, room.Id, bob.Id, "Replying to root in thread", nil, rootMsg.Id, rootMsg.Id, nil, false)
		if err != nil {
			t.Fatalf("Failed to post reply: %v", err)
		}

		occurrences := testNotificationOccurrences(t, core, alice.Id)
		if len(occurrences) != 1 {
			t.Fatalf("expected one occurrence, got %d", len(occurrences))
		}
		if !testOccurrenceHasKind(occurrences[0], notificationTestSignalReply) {
			t.Errorf("expected one reply signal, got %+v", occurrences)
		}
	})
}

func TestReadStateModel_ThreadReadDoesNotRegress(t *testing.T) {
	core, _ := setupTestCore(t)
	ctx := testContext(t)

	room := mustCreateRoom(t, ctx, core, "test-user", KindChannel, "", "General", "General discussion")
	user := mustCreateUser(t, ctx, core, "system", "threadreader", "threadreader", "password123")
	core.JoinRoom(ctx, user.Id, KindChannel, user.Id, room.Id)

	root, err := core.PostMessage(ctx, KindChannel, room.Id, user.Id, "Root message", nil, "", "", nil, false)
	if err != nil {
		t.Fatalf("PostMessage root: %v", err)
	}
	reply1, err := core.PostMessage(ctx, KindChannel, room.Id, user.Id, "First reply", nil, root.Id, "", nil, false)
	if err != nil {
		t.Fatalf("PostMessage reply1: %v", err)
	}
	reply2, err := core.PostMessage(ctx, KindChannel, room.Id, user.Id, "Second reply", nil, root.Id, "", nil, false)
	if err != nil {
		t.Fatalf("PostMessage reply2: %v", err)
	}
	if reply2.GetCreatedAt().AsTime().IsZero() {
		t.Fatal("reply2 created_at is zero")
	}
	if _, err := core.readStateModel.advanceReadMarker(ctx, user.Id, room.Id, root.Id, reply2.Id); err != nil {
		t.Fatal(err)
	}

	stale, err := core.readStateModel.advanceReadMarker(ctx, user.Id, room.Id, root.Id, reply1.Id)
	require.NoError(t, err)
	require.Equal(t, reply2.CreatedAt.AsTime(), stale.previous.at)
	marker, err := core.ReadState().GetThreadReadMarker(ctx, user.Id, room.Id, root.Id)
	require.NoError(t, err)
	require.NotNil(t, marker)
	require.Equal(t, reply2.Id, marker.EventID)
}

func eventIDsForTest(events []*RoomEvent) []string {
	ids := make([]string, 0, len(events))
	for _, event := range events {
		if event == nil || event.Event == nil {
			ids = append(ids, "")
			continue
		}
		ids = append(ids, event.Id)
	}
	return ids
}

// listFollowedThreads returns all threads followed by the user in rooms of
// the given kinds, sorted by last activity (newest first).
// The result includes only rooms where the user is still a member and has
// applicable message-read authority. Threads with a deleted root and no visible
// replies are omitted before pagination and total counts.
func (s *ThreadFollowModel) listFollowedThreads(ctx context.Context, userID string, kinds []RoomKind) ([]*FollowedThread, error) {
	page, err := s.ListFollowedThreadsPage(ctx, userID, kinds, false, 0, 0, ThreadRootAuthorAll, ThreadOrderDefault)
	if err != nil {
		return nil, err
	}
	return page.Threads, nil
}

// Delete the room after the follow decision but before JetStream checks the
// expected room sequence. Only this test's follow writer uses this client.
type deleteBeforeFollow struct {
	jetstream.JetStream
	remove func()
}

func (js *deleteBeforeFollow) Publish(ctx context.Context, subject string, data []byte, opts ...jetstream.PublishOpt) (*jetstream.PubAck, error) {
	if js.remove != nil {
		js.remove()
		js.remove = nil
	}
	return js.JetStream.Publish(ctx, subject, data, opts...)
}

func TestThreadFollowRetryAfterRoomDeletion(t *testing.T) {
	c, _ := setupTestCore(t)
	ctx := testContext(t)
	room := mustCreateRoom(t, ctx, c, "owner", KindChannel, "", "General", "")
	js := &deleteBeforeFollow{JetStream: c.js, remove: func() {
		require.NoError(t, c.roomCommands.DeleteRoom(ctx, "owner", KindChannel, room.Id))
	}}
	model := *c.threadFollows
	model.publisher = evtstream.NewPublisher(js, c.storage.serverEvtStream, testCoreLogger())
	err := model.followThread(ctx, KindChannel, "member", room.Id, "root")
	require.Nil(t, js.remove)
	require.ErrorIs(t, err, ErrNotFound)
	require.ErrorIs(t, model.unfollowThread(ctx, KindChannel, "member", room.Id, "root"), ErrNotFound)
	require.NoError(t, model.FollowThreadWithSource(ctx, KindChannel, "member", room.Id, "root", evtv1.ThreadFollowSource_THREAD_FOLLOW_SOURCE_POSTED_REPLY))
	changed, err := model.FollowThreadIfNeverSet(ctx, KindChannel, "member", room.Id, "root", evtv1.ThreadFollowSource_THREAD_FOLLOW_SOURCE_POSTED_REPLY)
	require.NoError(t, err)
	require.False(t, changed)
	for _, kind := range []string{evtstream.EventThreadFollowed, evtstream.EventThreadUnfollowed} {
		seq, err := c.EventPublisher.LastSubjectSeq(ctx, evtstream.RoomAggregate(room.Id).Subject(kind))
		require.NoError(t, err)
		require.Zero(t, seq)
	}
}

func TestThreadReplyRetryAfterRoomDeletion(t *testing.T) {
	c, _ := setupTestCore(t)
	ctx := testContext(t)
	user := mustCreateUser(t, ctx, c, SystemActorID, "author", "Author", "password")
	room := mustCreateRoom(t, ctx, c, user.Id, KindChannel, "", "General", "")
	root, err := c.PostMessage(ctx, KindChannel, room.Id, user.Id, "root", nil, "", "", nil, false)
	require.NoError(t, err)
	remove := sync.OnceValue(func() error { return c.roomCommands.DeleteRoom(ctx, user.Id, KindChannel, room.Id) })
	_, err = c.PostMessage(ctx, KindChannel, room.Id, user.Id, "reply", nil, root.Id, "", nil, false,
		withPostMessageAttemptPrepared(func(context.Context) error { return remove() }))
	require.ErrorIs(t, err, ErrNotFound)
	require.False(t, c.roomModel.threadExists(root.Id))
	require.ErrorIs(t, c.DeleteMessage(ctx, user.Id, KindChannel, room.Id, root.Id), ErrNotFound)
}
