package core

import (
	"encoding/binary"
	"errors"
	"testing"
	"time"

	"github.com/nats-io/nats.go"
	"github.com/nats-io/nats.go/jetstream"
	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/proto"

	"github.com/chattocorp/chatto/cli/internal/core/subjects"
	evtv1 "github.com/chattocorp/chatto/cli/internal/pb/chatto/core/evt/v1"
	notificationv1 "github.com/chattocorp/chatto/cli/internal/pb/chatto/core/notification/v1"
	pubsubv1 "github.com/chattocorp/chatto/cli/internal/pb/chatto/core/pubsub/v1"
	"github.com/chattocorp/chatto/cli/internal/testutil"
)

func subscribeRoomReadPubSubEvents(t *testing.T, nc *nats.Conn, userID string) *nats.Subscription {
	t.Helper()

	sub, err := nc.SubscribeSync(subjects.LiveSyncUserEvent(userID, "room_read"))
	if err != nil {
		t.Fatalf("SubscribeSync room_read: %v", err)
	}
	if err := nc.Flush(); err != nil {
		t.Fatalf("Flush subscription: %v", err)
	}
	return sub
}

func expectRoomReadPubSubEvent(t *testing.T, sub *nats.Subscription, roomID string) bool {
	t.Helper()

	msg, err := sub.NextMsg(2 * time.Second)
	if err != nil {
		t.Fatalf("waiting for room_read pubsub event: %v", err)
	}
	var pubsub pubsubv1.PubSubEvent
	if err := proto.Unmarshal(msg.Data, &pubsub); err != nil {
		t.Fatalf("unmarshal room_read pubsub event: %v", err)
	}
	event := pubsub.GetRoomReadStateChanged()
	if event == nil {
		t.Fatalf("expected RoomReadStateChangedEvent, got %T", pubsub.Event)
	}
	if event.GetRoomId() != roomID {
		t.Fatalf("room_read room id = %q, want %q", event.GetRoomId(), roomID)
	}
	require.Equal(t, roomID == "", event.GetServerWide())
	return event.GetIncludesThreads()
}

func expectNoRoomReadPubSubEvent(t *testing.T, sub *nats.Subscription) {
	t.Helper()

	if msg, err := sub.NextMsg(200 * time.Millisecond); err == nil {
		var pubsub pubsubv1.PubSubEvent
		if unmarshalErr := proto.Unmarshal(msg.Data, &pubsub); unmarshalErr != nil {
			t.Fatalf("unexpected room_read pubsub event with invalid payload: %v", unmarshalErr)
		}
		t.Fatalf("unexpected room_read pubsub event: %T", pubsub.Event)
	} else if !errors.Is(err, nats.ErrTimeout) {
		t.Fatalf("waiting for absent room_read pubsub event: %v", err)
	}
}

func TestReadStateModel_ReplacesUnresolvableThreadMarkers(t *testing.T) {
	c, _ := setupTestCore(t)
	ctx := testContext(t)
	reader := mustCreateUser(t, ctx, c, SystemActorID, "marker-reader", "Reader", "password123")
	room := mustCreateRoom(t, ctx, c, reader.Id, KindChannel, "", "marker-room", "")
	_, err := c.JoinRoom(ctx, reader.Id, KindChannel, reader.Id, room.Id)
	require.NoError(t, err)
	root, err := c.PostMessage(ctx, KindChannel, room.Id, reader.Id, "root", nil, "", "", nil, false)
	require.NoError(t, err)
	reply, err := c.PostMessage(ctx, KindChannel, room.Id, reader.Id, "reply", nil, root.Id, "", nil, false)
	require.NoError(t, err)

	reads := c.ReadState()
	for _, scope := range []string{root.Id, roomAndThreadsScope} {
		key := threadLastOpenedKey(reader.Id, room.Id, scope)
		revision, err := reads.index.kv.Put(ctx, key, []byte("missing-event-id"))
		require.NoError(t, err)
		require.NoError(t, reads.index.waitForRevision(ctx, key, revision))

		if scope == roomAndThreadsScope {
			_, err = reads.MarkRoomAsRead(ctx, reader.Id, room.Id, "", true)
		} else {
			_, err = reads.MarkThreadAsRead(ctx, reader.Id, room.Id, root.Id, reply.Id)
		}
		require.NoError(t, err)
		// Check the exact key. The other marker can mask a failed repair.
		entry, err := reads.index.kv.Get(ctx, key)
		require.NoError(t, err)
		require.Equal(t, reply.Id, string(entry.Value()))
	}
}

func TestReadStateModel_WaitsForThreadMarkerAheadOfTimeline(t *testing.T) {
	ctx := testContext(t)
	ns, _ := testutil.StartNATS(t)
	first := startReplica(t, ns, testCoreConfig())
	reader := mustCreateUser(t, ctx, first, SystemActorID, "lag-reader", "Reader", "password123")
	room := mustCreateRoom(t, ctx, first, reader.Id, KindChannel, "", "lag-room", "")
	_, err := first.JoinRoom(ctx, reader.Id, KindChannel, reader.Id, room.Id)
	require.NoError(t, err)
	post := func(rootID string) string {
		t.Helper()
		event, err := first.PostMessage(ctx, KindChannel, room.Id, reader.Id, "message", nil, rootID, "", nil, false)
		require.NoError(t, err)
		return event.Id
	}
	root := post("")
	older := post(root)
	second := startReplica(t, ns, first.config)
	for _, scope := range []struct{ name, room, root string }{
		{"thread", room.Id, root}, {"room", room.Id, roomAndThreadsScope}, {"server", allRoomsScope, roomAndThreadsScope},
	} {
		t.Run(scope.name, func(t *testing.T) {
			key := threadLastOpenedKey(reader.Id, scope.room, scope.root)
			var newer string
			err = checkWhileHeld(t, second.roomModel.timeline.Projector(), func() {
				newer = post(root)
				_, err := first.ReadState().advanceReadMarker(ctx, reader.Id, scope.room, scope.root, newer)
				require.NoError(t, err)
				entry, err := first.ReadState().index.kv.Get(ctx, key)
				require.NoError(t, err)
				require.NoError(t, second.ReadState().index.waitForRevision(ctx, key, entry.Revision()))
			}, func() error {
				_, err := second.ReadState().advanceReadMarker(ctx, reader.Id, room.Id, root, older)
				return err
			})
			require.NoError(t, err)
			entry, err := second.ReadState().index.kv.Get(ctx, key)
			require.NoError(t, err)
			require.Equal(t, newer, string(entry.Value()))
			marker, err := second.ReadState().GetThreadReadMarker(ctx, reader.Id, room.Id, root)
			require.NoError(t, err)
			require.Equal(t, newer, marker.EventID)
		})
	}
	t.Run("explicit room read waits for a new reply", func(t *testing.T) {
		var latest string
		err := checkWhileHeld(t, second.roomModel.timeline.Projector(), func() {
			latest = post(root)
		}, func() error {
			_, err := second.ReadState().MarkRoomAsRead(ctx, reader.Id, room.Id, "", true)
			return err
		})
		require.NoError(t, err)
		marker, err := second.ReadState().GetThreadReadMarker(ctx, reader.Id, room.Id, root)
		require.NoError(t, err)
		require.NotNil(t, marker)
		require.Equal(t, latest, marker.EventID)
	})
}

func TestReadStateModel_SharedRoomAndThreadMarker(t *testing.T) {
	c, nc := setupTestCore(t)
	ctx := testContext(t)
	reader := mustCreateUser(t, ctx, c, SystemActorID, "shared-reader", "Reader", "password123")
	author := mustCreateUser(t, ctx, c, SystemActorID, "shared-author", "Author", "password123")
	room := mustCreateRoom(t, ctx, c, reader.Id, KindChannel, "", "shared", "")
	for _, user := range []string{author.Id, reader.Id} {
		_, err := c.JoinRoom(ctx, user, KindChannel, user, room.Id)
		require.NoError(t, err)
	}
	post := func(rootID string) *evtv1.Event {
		t.Helper()
		event, err := c.PostMessage(ctx, KindChannel, room.Id, author.Id, "message", nil, rootID, "", nil, false)
		require.NoError(t, err)
		return event
	}
	root, other := post(""), post("")
	first := post(root.Id)
	second := post(other.Id)
	reads := c.ReadState()
	markAll := func() {
		t.Helper()
		_, err := reads.MarkRoomAsRead(ctx, reader.Id, room.Id, "", true)
		require.NoError(t, err)
	}
	roomKey := func() readStateIndexEntry {
		t.Helper()
		entry, exists, err := reads.index.roomMarker(ctx, reader.Id, room.Id)
		require.NoError(t, err)
		require.True(t, exists)
		return entry
	}
	before := roomKey()
	sub := subscribeRoomReadPubSubEvents(t, nc, reader.Id)
	markAll()
	require.Equal(t, before, roomKey(), "an explicit read must leave the individual room key unchanged")
	require.True(t, expectRoomReadPubSubEvent(t, sub, room.Id))
	_, count := reads.index.entryCounts()
	require.Equal(t, 1, count, "only one shared marker for both threads")
	shared, ok, err := reads.index.threadMarker(ctx, reader.Id, room.Id, roomAndThreadsScope)
	require.NoError(t, err)
	require.True(t, ok)
	require.Equal(t, second.Id, string(shared.value))
	// One shared boundary covers roots and replies. No timeline-specific keys.
	through, ok := c.roomModel.timelineEntry(second.Id)
	require.True(t, ok)
	for _, id := range []string{"", root.Id, other.Id} {
		boundary, exists, err := c.notificationBoundaries.readBoundary(ctx, reader.Id, room.Id, id)
		require.NoError(t, err)
		require.True(t, exists)
		require.Equal(t, through.StreamSeq, boundary.targetSequence)
		_, err = c.notificationOccurrences.kv.Get(ctx, notificationReadBoundaryKey(reader.Id, room.Id, id))
		require.ErrorIs(t, err, jetstream.ErrKeyNotFound)
	}
	markAll()
	expectNoRoomReadPubSubEvent(t, sub)
	require.NoError(t, reads.Resync(ctx))
	check := func(want string) {
		t.Helper()
		marker, err := reads.GetThreadReadMarker(ctx, reader.Id, room.Id, root.Id)
		require.NoError(t, err)
		require.NotNil(t, marker)
		require.Equal(t, want, marker.EventID)
	}
	check(first.Id)
	checkRoom := func(want *evtv1.Event) {
		t.Helper()
		marker, err := reads.GetRoomReadMarker(ctx, reader.Id, room.Id)
		require.NoError(t, err)
		require.Equal(t, &ReadMarker{EventID: want.Id, LastReadAt: want.CreatedAt.AsTime()}, marker)
		id, err := reads.GetLastReadEventID(ctx, KindChannel, reader.Id, room.Id)
		require.NoError(t, err)
		require.Equal(t, want.Id, id)
	}
	checkRoom(other)
	staleRoom, err := reads.MarkRoomAsRead(ctx, reader.Id, room.Id, root.Id, false)
	require.NoError(t, err)
	require.Equal(t, other.CreatedAt.AsTime(), staleRoom.PreviousLastReadAt)
	require.Equal(t, other.CreatedAt.AsTime(), staleRoom.LastReadAt)
	require.Equal(t, before, roomKey(), "a stale automatic read must not create another write")

	_, err = c.notificationOccurrences.kv.Get(ctx, notificationReadBoundaryKey(reader.Id, room.Id, ""))
	require.ErrorIs(t, err, jetstream.ErrKeyNotFound, "an inherited position needs no individual boundary")

	// A signal materialized after the bulk read must inherit its boundary.
	signal := testNotificationSignal(notificationTestSignalDirectMention, room.Id, first.Id)
	notificationSignalMessage(signal).ThreadRootEventId = &root.Id
	entry, ok := c.roomModel.timelineEntry(first.Id)
	require.True(t, ok)
	input := CreateNotificationOccurrenceInput{
		RecipientID: reader.Id, SourceEventID: first.Id, SourceCreated: first.CreatedAt.AsTime(), ActorID: author.Id,
		Signal: signal, Mode: evtv1.NotificationDeliveryMode_NOTIFICATION_DELIVERY_MODE_IN_APP_NOTIFICATION,
		AttentionLevel:       notificationv1.NotificationAttentionLevel_NOTIFICATION_ATTENTION_LEVEL_IMPORTANT,
		SourceStreamSequence: entry.StreamSeq,
	}
	late, _, err := c.NotificationOccurrences().Create(ctx, input)
	require.NoError(t, err)
	require.True(t, late.GetRead())
	// Simulate interrupted writes for both the room and a thread.
	rootEntry, ok := c.roomModel.timelineEntry(other.Id)
	require.True(t, ok)
	input.Signal = testNotificationSignal(notificationTestSignalDirectMention, room.Id, other.Id)
	input.SourceEventID = other.Id
	input.SourceCreated = other.CreatedAt.AsTime()
	input.SourceStreamSequence = rootEntry.StreamSeq
	input.SkipReadLookup = true
	missedRoot, _, err := c.NotificationOccurrences().Create(ctx, input)
	require.NoError(t, err)
	require.False(t, missedRoot.GetRead())
	input.Signal = testNotificationSignal(notificationTestSignalReply, room.Id, second.Id)
	notificationSignalMessage(input.Signal).ThreadRootEventId = &other.Id
	input.SourceEventID = second.Id
	input.SourceCreated = second.CreatedAt.AsTime()
	secondEntry, ok := c.roomModel.timelineEntry(second.Id)
	require.True(t, ok)
	input.SourceStreamSequence = secondEntry.StreamSeq
	missed, _, err := c.NotificationOccurrences().Create(ctx, input)
	require.NoError(t, err)
	_, err = c.NotificationOccurrences().reconcileCoveredUnread(ctx, notificationReadBoundaryScope{userID: reader.Id, roomID: room.Id, threadRootEventID: roomAndThreadsScope})
	require.NoError(t, err)
	for _, id := range []string{missedRoot.Id, missed.Id} {
		repaired, err := c.NotificationOccurrences().Get(ctx, reader.Id, id)
		require.NoError(t, err)
		require.True(t, repaired.GetRead())
	}

	futureRoot := post("")
	checkRoom(other)
	automatic, err := reads.MarkRoomAsRead(ctx, reader.Id, room.Id, "", false)
	require.NoError(t, err)
	require.Equal(t, other.CreatedAt.AsTime(), automatic.PreviousLastReadAt)
	require.Equal(t, futureRoot.CreatedAt.AsTime(), automatic.LastReadAt)
	checkRoom(futureRoot)
	after := roomKey()
	require.Equal(t, futureRoot.Id, string(after.value))
	unchanged, _, err := reads.index.threadMarker(ctx, reader.Id, room.Id, roomAndThreadsScope)
	require.NoError(t, err)
	require.Equal(t, shared, unchanged)

	futureMarker, err := reads.GetThreadReadMarker(ctx, reader.Id, room.Id, futureRoot.Id)
	require.NoError(t, err)
	require.Nil(t, futureMarker)
	stale, err := reads.MarkThreadAsRead(ctx, reader.Id, room.Id, root.Id, root.Id)
	require.NoError(t, err)
	require.Equal(t, first.CreatedAt.AsTime(), stale.LastReadAt)
	_, count = reads.index.entryCounts()
	require.Equal(t, 1, count, "a stale read must not create an individual key")
	later := post(root.Id)
	unread, err := reads.HasUnreadReplies(ctx, reader.Id, room.Id, root.Id, later.Id)
	require.NoError(t, err)
	require.True(t, unread)
	check(first.Id)
	result, err := reads.MarkThreadAsRead(ctx, reader.Id, room.Id, root.Id, later.Id)
	require.NoError(t, err)
	require.Equal(t, first.CreatedAt.AsTime(), result.PreviousLastReadAt)
	check(later.Id)
	lastRoot := post("")
	newest := post(root.Id)
	markAll()
	checkRoom(lastRoot)
	require.Equal(t, after, roomKey())
	check(newest.Id)
	_, count = reads.index.entryCounts()
	require.Equal(t, 2, count, "shared and individual keys")
	unread, err = reads.HasUnreadReplies(ctx, reader.Id, room.Id, root.Id, newest.Id)
	require.NoError(t, err)
	require.False(t, unread)
}

func TestReadStateModel_ThreadAndRoomReadsPreserveReactionNotifications(t *testing.T) {
	c, _ := setupTestCore(t)
	ctx := testContext(t)
	reader := mustCreateUser(t, ctx, c, SystemActorID, "thread-reader", "Reader", "password123")
	reactor := mustCreateUser(t, ctx, c, SystemActorID, "thread-reactor", "Reactor", "password123")
	room := mustCreateRoom(t, ctx, c, reader.Id, KindChannel, "", "reaction-thread", "")
	for _, user := range []string{reactor.Id, reader.Id} {
		_, err := c.JoinRoom(ctx, user, KindChannel, user, room.Id)
		require.NoError(t, err)
	}
	root, err := c.PostMessage(ctx, KindChannel, room.Id, reader.Id, "root", nil, "", "", nil, false)
	require.NoError(t, err)
	reply, err := c.PostMessage(ctx, KindChannel, room.Id, reader.Id, "reply", nil, root.Id, "", nil, false)
	require.NoError(t, err)
	markAll := func() {
		t.Helper()
		_, err := c.ReadState().MarkRoomAsRead(ctx, reader.Id, room.Id, "", true)
		require.NoError(t, err)
	}
	markAll()
	added, err := c.ReactionModel().AddReaction(ctx, ReactionMutationInput{ActorID: reactor.Id, RoomID: room.Id, MessageEventID: reply.Id, Emoji: "thumbsup"})
	require.NoError(t, err)
	require.True(t, added)
	waitForNotificationMaterializer(t, c)
	occurrences, err := c.NotificationOccurrences().List(ctx, reader.Id)
	require.NoError(t, err)
	require.Len(t, occurrences, 1)
	require.False(t, occurrences[0].GetRead())
	_, err = c.ReadState().MarkThreadAsRead(ctx, reader.Id, room.Id, root.Id, reply.Id)
	require.NoError(t, err)
	markAll()
	// Even a later message and a repair pass cannot read the reaction.
	_, err = c.PostMessage(ctx, KindChannel, room.Id, reader.Id, "later", nil, root.Id, "", nil, false)
	require.NoError(t, err)
	markAll()
	require.NoError(t, c.ReadState().MarkServerAsRead(ctx, reader.Id))
	_, err = c.NotificationOccurrences().reconcileCoveredUnread(ctx)
	require.NoError(t, err)
	updated, err := c.NotificationOccurrences().Get(ctx, reader.Id, occurrences[0].Id)
	require.NoError(t, err)
	require.False(t, updated.GetRead())
	updated, err = c.NotificationOccurrences().MarkRead(ctx, reader.Id, occurrences[0].Id)
	require.NoError(t, err)
	require.True(t, updated.GetRead())
}

func TestReadStateModel_MarkRoomAsReadSkipsPubSubEventWhenCursorUnchanged(t *testing.T) {
	core, nc := setupTestCore(t)
	ctx := testContext(t)

	room := mustCreateRoom(t, ctx, core, "test-user", KindChannel, "", "General", "General discussion")
	poster := mustCreateUser(t, ctx, core, "system", "read-signal-poster", "Read Signal Poster", "password123")
	reader := mustCreateUser(t, ctx, core, "system", "read-signal-reader", "Read Signal Reader", "password123")
	if _, err := core.JoinRoom(ctx, poster.Id, KindChannel, poster.Id, room.Id); err != nil {
		t.Fatalf("JoinRoom poster: %v", err)
	}
	if _, err := core.JoinRoom(ctx, reader.Id, KindChannel, reader.Id, room.Id); err != nil {
		t.Fatalf("JoinRoom reader: %v", err)
	}
	if _, err := core.NotificationPolicy().SetRoomNotificationMode(
		ctx, reader.Id, room.Id, notificationTestSignalRoomMessage,
		evtv1.NotificationDeliveryMode_NOTIFICATION_DELIVERY_MODE_OFF,
	); err != nil {
		t.Fatalf("disable room-message Badge: %v", err)
	}

	posted, err := core.PostMessage(ctx, KindChannel, room.Id, poster.Id, "already read", nil, "", "", nil, false)
	if err != nil {
		t.Fatalf("PostMessage: %v", err)
	}
	if err := core.readStateModel.SetLastReadEventID(ctx, KindChannel, reader.Id, room.Id, posted.Id); err != nil {
		t.Fatalf("SetLastReadEventID: %v", err)
	}

	sub := subscribeRoomReadPubSubEvents(t, nc, reader.Id)
	if _, err := core.ReadState().MarkRoomAsRead(ctx, reader.Id, room.Id, "", false); err != nil {
		t.Fatalf("MarkRoomAsRead: %v", err)
	}

	expectNoRoomReadPubSubEvent(t, sub)
}

func TestReadStateModel_MarkRoomAsReadPublishesPubSubEventWhenCursorAdvances(t *testing.T) {
	core, nc := setupTestCore(t)
	ctx := testContext(t)

	room := mustCreateRoom(t, ctx, core, "test-user", KindChannel, "", "General", "General discussion")
	poster := mustCreateUser(t, ctx, core, "system", "read-advance-poster", "Read Advance Poster", "password123")
	reader := mustCreateUser(t, ctx, core, "system", "read-advance-reader", "Read Advance Reader", "password123")
	if _, err := core.JoinRoom(ctx, poster.Id, KindChannel, poster.Id, room.Id); err != nil {
		t.Fatalf("JoinRoom poster: %v", err)
	}
	if _, err := core.JoinRoom(ctx, reader.Id, KindChannel, reader.Id, room.Id); err != nil {
		t.Fatalf("JoinRoom reader: %v", err)
	}

	first, err := core.PostMessage(ctx, KindChannel, room.Id, poster.Id, "first", nil, "", "", nil, false)
	if err != nil {
		t.Fatalf("PostMessage first: %v", err)
	}
	if err := core.readStateModel.SetLastReadEventID(ctx, KindChannel, reader.Id, room.Id, first.Id); err != nil {
		t.Fatalf("SetLastReadEventID: %v", err)
	}
	if _, err := core.PostMessage(ctx, KindChannel, room.Id, poster.Id, "second", nil, "", "", nil, false); err != nil {
		t.Fatalf("PostMessage second: %v", err)
	}

	sub := subscribeRoomReadPubSubEvents(t, nc, reader.Id)
	if _, err := core.ReadState().MarkRoomAsRead(ctx, reader.Id, room.Id, "", false); err != nil {
		t.Fatalf("MarkRoomAsRead: %v", err)
	}

	expectRoomReadPubSubEvent(t, sub, room.Id)
}

func TestReadStateModel_MarkRoomAsReadPublishesPubSubEventWhenOccurrencesBecomeRead(t *testing.T) {
	core, nc := setupTestCore(t)
	ctx := testContext(t)

	room := mustCreateRoom(t, ctx, core, "test-user", KindChannel, "", "General", "General discussion")
	poster := mustCreateUser(t, ctx, core, "system", "read-notify-poster", "Read Notify Poster", "password123")
	reader := mustCreateUser(t, ctx, core, "system", "read-notify-reader", "Read Notify Reader", "password123")
	if _, err := core.JoinRoom(ctx, poster.Id, KindChannel, poster.Id, room.Id); err != nil {
		t.Fatalf("JoinRoom poster: %v", err)
	}
	if _, err := core.JoinRoom(ctx, reader.Id, KindChannel, reader.Id, room.Id); err != nil {
		t.Fatalf("JoinRoom reader: %v", err)
	}

	first, err := core.PostMessage(ctx, KindChannel, room.Id, poster.Id, "first", nil, "", "", nil, false)
	if err != nil {
		t.Fatalf("PostMessage first: %v", err)
	}
	second, err := core.PostMessage(ctx, KindChannel, room.Id, poster.Id, "second", nil, "", "", nil, false)
	if err != nil {
		t.Fatalf("PostMessage second: %v", err)
	}
	if err := core.readStateModel.SetLastReadEventID(ctx, KindChannel, reader.Id, room.Id, second.Id); err != nil {
		t.Fatalf("SetLastReadEventID: %v", err)
	}
	firstEntry, ok := core.roomModel.timelineEntry(first.Id)
	if !ok {
		t.Fatal("first message missing from timeline")
	}
	notification, _, err := core.NotificationOccurrences().Create(ctx, CreateNotificationOccurrenceInput{
		RecipientID:          reader.Id,
		SourceEventID:        first.Id,
		SourceCreated:        first.GetCreatedAt().AsTime(),
		ActorID:              poster.Id,
		Signal:               testNotificationSignal(notificationTestSignalDirectMention, room.Id, first.Id),
		Mode:                 evtv1.NotificationDeliveryMode_NOTIFICATION_DELIVERY_MODE_IN_APP_NOTIFICATION,
		AttentionLevel:       notificationv1.NotificationAttentionLevel_NOTIFICATION_ATTENTION_LEVEL_IMPORTANT,
		SkipReadLookup:       true,
		SourceStreamSequence: firstEntry.StreamSeq,
	})
	if err != nil {
		t.Fatalf("Create occurrence: %v", err)
	}

	sub := subscribeRoomReadPubSubEvents(t, nc, reader.Id)
	if _, err := core.ReadState().MarkRoomAsRead(ctx, reader.Id, room.Id, "", false); err != nil {
		t.Fatalf("MarkRoomAsRead: %v", err)
	}

	expectRoomReadPubSubEvent(t, sub, room.Id)
	remaining, err := core.NotificationOccurrences().List(ctx, reader.Id)
	if err != nil {
		t.Fatalf("List occurrences: %v", err)
	}
	for _, item := range remaining {
		if item.GetId() == notification.GetId() && !item.GetRead() {
			t.Fatalf("notification %s remains unread", notification.GetId())
		}
	}
}

func TestNotificationReadBoundaryReconciliationRepairsInterruptedHandshake(t *testing.T) {
	chattoCore, _ := setupTestCore(t)
	ctx := testContext(t)
	room := mustCreateRoom(t, ctx, chattoCore, "test-user", KindChannel, "", "Read repair", "")
	poster := mustCreateUser(t, ctx, chattoCore, SystemActorID, "read-repair-poster", "Read Repair Poster", "password123")
	reader := mustCreateUser(t, ctx, chattoCore, SystemActorID, "read-repair-reader", "Read Repair Reader", "password123")
	for _, userID := range []string{poster.Id, reader.Id} {
		if _, err := chattoCore.JoinRoom(ctx, userID, KindChannel, userID, room.Id); err != nil {
			t.Fatalf("JoinRoom %s: %v", userID, err)
		}
	}
	posted, err := chattoCore.PostMessage(ctx, KindChannel, room.Id, poster.Id, "covered", nil, "", "", nil, false)
	if err != nil {
		t.Fatalf("PostMessage: %v", err)
	}
	entry, ok := chattoCore.roomModel.timelineEntry(posted.Id)
	if !ok {
		t.Fatal("posted message missing from timeline")
	}
	occurrence, _, err := chattoCore.NotificationOccurrences().Create(ctx, CreateNotificationOccurrenceInput{
		RecipientID: reader.Id, SourceEventID: posted.Id, SourceCreated: posted.GetCreatedAt().AsTime(), ActorID: poster.Id,
		Signal: testNotificationSignal(notificationTestSignalDirectMention, room.Id, posted.Id),
		Mode:   evtv1.NotificationDeliveryMode_NOTIFICATION_DELIVERY_MODE_IN_APP_NOTIFICATION, AttentionLevel: notificationv1.NotificationAttentionLevel_NOTIFICATION_ATTENTION_LEVEL_IMPORTANT,
		SourceStreamSequence: entry.StreamSeq, SkipReadLookup: true,
	})
	if err != nil {
		t.Fatalf("Create occurrence: %v", err)
	}

	before, err := chattoCore.NotificationOccurrences().Get(ctx, reader.Id, occurrence.GetId())
	if err != nil || before.GetRead() {
		t.Fatalf("before repair = %+v, %v, want unread", before, err)
	}
	// Simulate a stop after the durable boundary write but before the matching
	// NOTIFICATIONS read fact was appended.
	if _, err := chattoCore.NotificationOccurrences().recordNotificationReadBoundary(ctx, reader.Id, room.Id, "", entry.StreamSeq); err != nil {
		t.Fatalf("record read boundary: %v", err)
	}
	for {
		after, err := chattoCore.NotificationOccurrences().Get(ctx, reader.Id, occurrence.GetId())
		if err == nil && after.GetRead() {
			break
		}
		select {
		case <-ctx.Done():
			t.Fatalf("watched boundary did not repair occurrence: %+v, %v", after, err)
		case <-time.After(time.Millisecond):
		}
	}
	if repaired, err := chattoCore.NotificationOccurrences().reconcileCoveredUnread(ctx); err != nil || repaired != 0 {
		t.Fatalf("idempotent reconcileCoveredUnread = (%d, %v), want (0, nil)", repaired, err)
	}
}

func TestReadStateModel_MarkRoomAsReadPreservesReactionToReadMessage(t *testing.T) {
	chattoCore, _ := setupTestCore(t)
	ctx := testContext(t)
	author, err := chattoCore.CreateUser(ctx, SystemActorID, "reaction-read-author", "Reaction Read Author", "password")
	if err != nil {
		t.Fatalf("CreateUser author: %v", err)
	}
	reactor, err := chattoCore.CreateUser(ctx, SystemActorID, "reaction-read-reactor", "Reaction Read Reactor", "password")
	if err != nil {
		t.Fatalf("CreateUser reactor: %v", err)
	}
	room, err := chattoCore.CreateRoom(ctx, author.Id, KindChannel, "", "reaction-read-room", "")
	if err != nil {
		t.Fatalf("CreateRoom: %v", err)
	}
	for _, userID := range []string{author.Id, reactor.Id} {
		if _, err := chattoCore.JoinRoom(ctx, userID, KindChannel, userID, room.Id); err != nil {
			t.Fatalf("JoinRoom %s: %v", userID, err)
		}
	}
	posted, err := chattoCore.PostMessage(ctx, KindChannel, room.Id, author.Id, "react here", nil, "", "", nil, false)
	if err != nil {
		t.Fatalf("PostMessage: %v", err)
	}
	if added, err := chattoCore.ReactionModel().AddReaction(ctx, ReactionMutationInput{
		ActorID: reactor.Id, RoomID: room.Id, MessageEventID: posted.Id, Emoji: "thumbsup",
	}); err != nil || !added {
		t.Fatalf("AddReaction = (%v, %v)", added, err)
	}
	waitForNotificationMaterializer(t, chattoCore)
	occurrences, err := chattoCore.NotificationOccurrences().List(ctx, author.Id)
	if err != nil || len(occurrences) != 1 {
		t.Fatalf("List reaction occurrences = (%d, %v), want one", len(occurrences), err)
	}
	if occurrences[0].GetRead() {
		t.Fatal("reaction occurrence starts read, want unread")
	}

	if _, err := chattoCore.ReadState().MarkRoomAsRead(ctx, author.Id, room.Id, posted.Id, false); err != nil {
		t.Fatalf("MarkRoomAsRead: %v", err)
	}
	updated, err := chattoCore.NotificationOccurrences().Get(ctx, author.Id, occurrences[0].GetId())
	if err != nil {
		t.Fatalf("Get reaction occurrence: %v", err)
	}
	if updated.GetRead() {
		t.Fatal("a room read marked a reaction read")
	}
}

func TestReadStateModel_MarkRoomAsReadDoesNotRewriteUnchangedRoomState(t *testing.T) {
	c, _ := setupTestCore(t)
	ctx := testContext(t)
	reader, err := c.CreateUser(ctx, SystemActorID, "unchanged-reader", "Unchanged Reader", "password123")
	if err != nil {
		t.Fatal(err)
	}
	author, err := c.CreateUser(ctx, SystemActorID, "unchanged-author", "Unchanged Author", "password123")
	if err != nil {
		t.Fatal(err)
	}
	quiet, err := c.CreateRoom(ctx, SystemActorID, KindChannel, "", "quiet-room", "")
	if err != nil {
		t.Fatal(err)
	}
	busy, err := c.CreateRoom(ctx, SystemActorID, KindChannel, "", "busy-room", "")
	if err != nil {
		t.Fatal(err)
	}
	for _, roomID := range []string{quiet.GetId(), busy.GetId()} {
		for _, userID := range []string{reader.GetId(), author.GetId()} {
			if _, err := c.JoinRoom(ctx, userID, KindChannel, userID, roomID); err != nil {
				t.Fatal(err)
			}
		}
	}
	if _, err := c.PostMessage(ctx, KindChannel, quiet.GetId(), author.GetId(), "quiet", nil, "", "", nil, false); err != nil {
		t.Fatal(err)
	}
	if _, err := c.ReadState().MarkRoomAsRead(ctx, reader.GetId(), quiet.GetId(), "", false); err != nil {
		t.Fatal(err)
	}

	// Activity elsewhere advances every server-wide horizon but changes nothing
	// in the quiet room.
	if _, err := c.PostMessage(ctx, KindChannel, busy.GetId(), author.GetId(), "elsewhere", nil, "", "", nil, false); err != nil {
		t.Fatal(err)
	}
	waitForNotificationMaterializer(t, c)
	lastSeq := func() uint64 {
		t.Helper()
		status, err := c.storage.runtimeStateKV.Status(ctx)
		if err != nil {
			t.Fatal(err)
		}
		return status.(interface{ StreamInfo() *jetstream.StreamInfo }).StreamInfo().State.LastSeq
	}
	boundaryKey := notificationReadBoundaryKey(reader.GetId(), quiet.GetId(), "")
	boundaryRevision := func() uint64 {
		t.Helper()
		entry, err := c.storage.runtimeStateKV.Get(ctx, boundaryKey)
		if err != nil {
			t.Fatal(err)
		}
		return entry.Revision()
	}
	beforeRevision := boundaryRevision()
	before := lastSeq()
	if _, err := c.ReadState().MarkRoomAsRead(ctx, reader.GetId(), quiet.GetId(), "", false); err != nil {
		t.Fatal(err)
	}
	if after := boundaryRevision(); after != beforeRevision {
		t.Fatalf("re-reading an unchanged room rewrote its read boundary (revision %d -> %d)", beforeRevision, after)
	}
	if after := lastSeq(); after != before {
		t.Fatalf("re-reading an unchanged room wrote %d RUNTIME_STATE entries, want 0", after-before)
	}
}

func TestReadStateModel_ServerReadCascade(t *testing.T) {
	c, nc := setupTestCore(t)
	ctx := testContext(t)
	reader := mustCreateUser(t, ctx, c, SystemActorID, "server-reader", "Reader", "password123")
	author := mustCreateUser(t, ctx, c, SystemActorID, "server-author", "Author", "password123")
	reads := c.ReadState()
	post := func(room, root string) string {
		t.Helper()
		e, err := c.PostMessage(ctx, KindChannel, room, author.Id, "message", nil, root, "", nil, false)
		require.NoError(t, err)
		return e.Id
	}
	type timeline struct{ room, root, reply string }
	var rooms []timeline
	for _, name := range []string{"first", "second"} {
		room := mustCreateRoom(t, ctx, c, reader.Id, KindChannel, "", name, "")
		for _, user := range []string{author.Id, reader.Id} {
			_, err := c.JoinRoom(ctx, user, KindChannel, user, room.Id)
			require.NoError(t, err)
		}
		root := post(room.Id, "")
		rooms = append(rooms, timeline{room.Id, root, post(room.Id, root)})
	}
	notify := func(row timeline, id string) string {
		t.Helper()
		entry, ok := c.roomModel.timelineEntry(id)
		require.True(t, ok)
		signal := testNotificationSignal(notificationTestSignalDirectMention, row.room, id)
		if id != row.root {
			notificationSignalMessage(signal).ThreadRootEventId = &row.root
		}
		occurrence, _, err := c.NotificationOccurrences().Create(ctx, CreateNotificationOccurrenceInput{
			RecipientID: reader.Id, SourceEventID: id, SourceCreated: entry.CreatedAt, ActorID: author.Id,
			Signal: signal, Mode: evtv1.NotificationDeliveryMode_NOTIFICATION_DELIVERY_MODE_IN_APP_NOTIFICATION,
			AttentionLevel: notificationv1.NotificationAttentionLevel_NOTIFICATION_ATTENTION_LEVEL_IMPORTANT, SourceStreamSequence: entry.StreamSeq,
		})
		require.NoError(t, err)
		return occurrence.Id
	}
	checkRead := func(id string, want bool) {
		t.Helper()
		occurrence, err := c.NotificationOccurrences().Get(ctx, reader.Id, id)
		require.NoError(t, err)
		require.Equal(t, want, occurrence.GetRead())
	}
	rootNotice := notify(rooms[0], rooms[0].root)
	replyNotice := notify(rooms[1], rooms[1].reply)
	checkRead(rootNotice, false)
	checkRead(replyNotice, false)
	sub := subscribeRoomReadPubSubEvents(t, nc, reader.Id)
	require.NoError(t, reads.MarkServerAsRead(ctx, reader.Id))
	require.True(t, expectRoomReadPubSubEvent(t, sub, ""))
	require.NoError(t, reads.MarkServerAsRead(ctx, reader.Id))
	expectNoRoomReadPubSubEvent(t, sub)
	checkRead(rootNotice, true)
	checkRead(replyNotice, true)
	checkRead(notify(rooms[0], rooms[0].reply), true)
	require.NoError(t, reads.Resync(ctx))
	_, count := reads.index.entryCounts()
	require.Equal(t, 1, count)
	check := func(row timeline) {
		t.Helper()
		room, err := reads.GetRoomReadMarker(ctx, reader.Id, row.room)
		require.NoError(t, err)
		require.NotNil(t, room)
		require.Equal(t, row.root, room.EventID)
		thread, err := reads.GetThreadReadMarker(ctx, reader.Id, row.room, row.root)
		require.NoError(t, err)
		require.NotNil(t, thread)
		require.Equal(t, row.reply, thread.EventID)
	}
	for _, row := range rooms {
		check(row)
		for _, scope := range []string{"", row.root} {
			_, ok, err := c.notificationBoundaries.readBoundary(ctx, reader.Id, row.room, scope)
			require.NoError(t, err)
			require.True(t, ok)
			_, err = c.notificationOccurrences.kv.Get(ctx, notificationReadBoundaryKey(reader.Id, row.room, scope))
			require.ErrorIs(t, err, jetstream.ErrKeyNotFound)
		}
	}
	first := rooms[0]
	// A room read must not cover an earlier unread message in another room.
	otherRoot := post(rooms[1].room, "")
	otherNotice := notify(timeline{room: rooms[1].room, root: otherRoot}, otherRoot)
	next := post(first.room, first.root)
	nextNotice := notify(first, next)
	checkRead(nextNotice, false)
	unread, err := reads.HasUnreadReplies(ctx, reader.Id, first.room, first.root, next)
	require.NoError(t, err)
	require.True(t, unread)
	check(first)
	_, err = reads.MarkRoomAsRead(ctx, reader.Id, first.room, "", false)
	require.NoError(t, err)
	check(first)
	_, err = reads.MarkRoomAsRead(ctx, reader.Id, first.room, "", true)
	require.NoError(t, err)
	checkRead(nextNotice, true)
	checkRead(otherNotice, false)
	first.reply = next
	check(first)
	check(rooms[1])
}

func TestReadStateModel_ThreadReadAdvancesLegacyMarkerAndSkipsRepeatedHint(t *testing.T) {
	c, nc := setupTestCore(t)
	ctx := testContext(t)
	user := mustCreateUser(t, ctx, c, SystemActorID, "legacy-reader", "Reader", "password123")
	room := mustCreateRoom(t, ctx, c, user.Id, KindChannel, "", "legacy-read", "")
	_, err := c.JoinRoom(ctx, user.Id, KindChannel, user.Id, room.Id)
	require.NoError(t, err)
	root, err := c.PostMessage(ctx, KindChannel, room.Id, user.Id, "root", nil, "", "", nil, false)
	require.NoError(t, err)
	reply, err := c.PostMessage(ctx, KindChannel, room.Id, user.Id, "reply", nil, root.Id, "", nil, false)
	require.NoError(t, err)
	reads := c.ReadState()
	key := threadLastOpenedKey(user.Id, room.Id, root.Id)
	legacy := reply.CreatedAt.AsTime().Add(-time.Second)
	revision, err := reads.index.kv.Put(ctx, key, binary.BigEndian.AppendUint64(nil, uint64(legacy.UnixNano())))
	require.NoError(t, err)
	require.NoError(t, reads.index.waitForRevision(ctx, key, revision))
	sub, err := nc.SubscribeSync(subjects.LiveSyncUserEvent(user.Id, "notification_unread"))
	require.NoError(t, err)
	defer sub.Unsubscribe()
	require.NoError(t, nc.Flush())
	mark := func() *MarkReadResult {
		t.Helper()
		result, err := reads.MarkThreadAsRead(ctx, user.Id, room.Id, root.Id, reply.Id)
		require.NoError(t, err)
		return result
	}
	require.Equal(t, legacy, mark().PreviousLastReadAt.UTC())
	_, err = sub.NextMsg(2 * time.Second)
	require.NoError(t, err)
	require.Equal(t, reply.CreatedAt.AsTime(), mark().PreviousLastReadAt)
	_, err = sub.NextMsg(200 * time.Millisecond)
	require.ErrorIs(t, err, nats.ErrTimeout)
}
