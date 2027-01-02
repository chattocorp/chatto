package core

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/nats-io/nats.go"
	"github.com/nats-io/nats.go/jetstream"
	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/proto"

	"github.com/chattocorp/chatto/cli/internal/core/subjects"
	"github.com/chattocorp/chatto/cli/internal/notificationstream"
	evtv1 "github.com/chattocorp/chatto/cli/internal/pb/chatto/core/evt/v1"
	"github.com/chattocorp/chatto/cli/internal/pb/chatto/core/notification/v1"
	pubsubv1 "github.com/chattocorp/chatto/cli/internal/pb/chatto/core/pubsub/v1"
	"github.com/chattocorp/chatto/cli/internal/testutil"
)

func TestNotificationWaitChecksUnchangedStreamOnce(t *testing.T) {
	// No background workers or writes. The first wait establishes the four
	// subject positions, the second needs only fresh stream metadata.
	c, nc := newTestCore(t)
	ctx := testContext(t)
	model := c.NotificationOccurrences()
	require.NoError(t, model.WaitCurrent(ctx))
	before := nc.Stats().OutMsgs
	require.NoError(t, model.WaitCurrent(ctx))
	require.Equal(t, uint64(1), nc.Stats().OutMsgs-before)
}

func TestNotificationOccurrenceLifecycleUsesStreamFacts(t *testing.T) {
	// The alert worker consumes the signal concurrently. This recipient has no
	// visible room, so the worker resolves the alert as undelivered before any
	// handler runs. The returned occurrence is current projected state and can
	// already contain that resolution. The immutable signal records the start
	// state, so the pending-alert assertion reads the signal.
	chattoCore, _ := newTestCore(t)
	startCoreServices(t, chattoCore)
	ctx := testContext(t)
	model := chattoCore.NotificationOccurrences()
	now := time.Now().UTC().Truncate(time.Millisecond)
	input := CreateNotificationOccurrenceInput{
		RecipientID:   "U-notification-recipient",
		SourceEventID: "E-notification-source",
		SourceCreated: now,
		ActorID:       "U-notification-actor",
		Signal: testNotificationSignal(
			notificationTestSignalDirectMention,
			"R-notification-room",
			"E-notification-source",
		),
		Mode:           evtv1.NotificationDeliveryMode_NOTIFICATION_DELIVERY_MODE_PUSH_NOTIFICATION,
		AttentionLevel: notificationv1.NotificationAttentionLevel_NOTIFICATION_ATTENTION_LEVEL_IMPORTANT,
		SkipReadLookup: true,
	}

	created, wasCreated, err := model.Create(ctx, input)
	if err != nil || !wasCreated || created == nil {
		t.Fatalf("Create = (%+v, %v, %v), want new occurrence", created, wasCreated, err)
	}
	wantID := notificationOccurrenceID(input.RecipientID, input.SourceEventID, "direct_mention_received")
	if created.GetId() != wantID || created.GetNotificationStreamSequence() == 0 {
		t.Fatalf("created occurrence = %+v, want deterministic ID and stream sequence", created)
	}
	if created.GetAlertExpiresAt() == nil || created.GetRead() {
		t.Fatalf("created delivery state = %+v, want unread with an alert deadline", created)
	}
	storedSignal, err := chattoCore.storage.notificationStream.GetMsg(ctx, created.GetNotificationStreamSequence())
	if err != nil {
		t.Fatalf("read stored signal: %v", err)
	}
	var signalEvent notificationv1.NotificationEvent
	if err := proto.Unmarshal(storedSignal.Data, &signalEvent); err != nil {
		t.Fatalf("decode stored signal: %v", err)
	}
	if got := signalEvent.GetSignalled(); signalEvent.GetNotificationId() != wantID || got.GetSourceEventId() != input.SourceEventID || got.GetSignal() == nil {
		t.Fatalf("stored immutable signal = %+v", got)
	}
	if got := signalEvent.GetSignalled(); got.GetAlertExpiresAt() == nil || got.GetInitiallyRead() {
		t.Fatalf("stored immutable signal = %+v, want pending alert", got)
	}
	duplicate, wasCreated, err := model.Create(ctx, input)
	if err != nil || wasCreated || duplicate.GetId() != wantID {
		t.Fatalf("duplicate Create = (%+v, %v, %v)", duplicate, wasCreated, err)
	}
	read, err := model.MarkRead(ctx, input.RecipientID, wantID)
	if err != nil || !read.GetRead() || read.AlertDelivered == nil || read.GetAlertDelivered() {
		t.Fatalf("MarkRead = (%+v, %v)", read, err)
	}
	deleted, err := model.Delete(ctx, input.RecipientID, wantID)
	if err != nil || !deleted {
		t.Fatalf("Delete = (%v, %v)", deleted, err)
	}
	if _, err := model.Get(ctx, input.RecipientID, wantID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("Get after delete = %v, want not found", err)
	}
	if _, err := chattoCore.storage.notificationStream.GetMsg(ctx, created.GetNotificationStreamSequence()); !streamMessageAlreadyAbsent(err) {
		t.Fatalf("rich signal after delete = %v, want securely deleted", err)
	}
	// Model a restart or another replica, which does not share this process's
	// successful-delete cache. Cleanup must converge when the signal is already
	// absent instead of retrying it for the tombstone's full grace period.
	model.cleanedMu.Lock()
	model.cleaned = make(map[uint64]time.Time)
	model.cleanedMu.Unlock()
	model.cleanupDismissedSignals(ctx, now)
	model.cleanedMu.Lock()
	_, cleanedAfterRestart := model.cleaned[created.GetNotificationStreamSequence()]
	model.cleanedMu.Unlock()
	if !cleanedAfterRestart {
		t.Fatal("already-absent signal was not recorded as successfully cleaned")
	}
	if recreated, wasCreated, err := model.Create(ctx, input); err != nil || wasCreated || recreated != nil {
		t.Fatalf("Create after tombstone = (%+v, %v, %v), want suppressed", recreated, wasCreated, err)
	}
	model.cleanupDismissedSignals(ctx, input.SourceCreated.Add(notificationTTL+notificationPhysicalCleanupGrace+time.Second))
	model.cleanedMu.Lock()
	cleanedCount := len(model.cleaned)
	model.cleanedMu.Unlock()
	if cleanedCount != 0 {
		t.Fatalf("expired secure-delete results = %d, want none", cleanedCount)
	}
}

func TestNotificationIdentitySeparatesSignalKinds(t *testing.T) {
	recipientID, sourceID := "U1", "E1"
	mention := notificationOccurrenceID(recipientID, sourceID, "direct_mention_received")
	reply := notificationOccurrenceID(recipientID, sourceID, "reply_received")
	if mention == reply {
		t.Fatalf("different signal kinds shared ID %q", mention)
	}
}

func TestNotificationCreationHintsReportEveryNewID(t *testing.T) {
	chattoCore, nc := newTestCore(t)
	startCoreServices(t, chattoCore)
	ctx := testContext(t)
	const recipientID = "U-creation-hints"
	sub, err := nc.SubscribeSync(subjects.LiveSyncUserEvent(recipientID, "notification_v2"))
	if err != nil {
		t.Fatal(err)
	}
	defer sub.Unsubscribe()
	if err := nc.Flush(); err != nil {
		t.Fatal(err)
	}
	inputs := make([]CreateNotificationOccurrenceInput, 2)
	want := make(map[string]bool)
	for i := range inputs {
		sourceID := fmt.Sprintf("E-creation-hint-%d", i)
		inputs[i] = CreateNotificationOccurrenceInput{
			RecipientID: recipientID, SourceEventID: sourceID, SourceCreated: time.Now().UTC(),
			ActorID: "U-actor", Signal: testNotificationSignal(notificationTestSignalAll, "R-hints", sourceID),
			Mode:           evtv1.NotificationDeliveryMode_NOTIFICATION_DELIVERY_MODE_IN_APP_NOTIFICATION,
			AttentionLevel: notificationv1.NotificationAttentionLevel_NOTIFICATION_ATTENTION_LEVEL_IMPORTANT,
			InitiallyRead:  i == 1, SkipReadLookup: true,
		}
		want[notificationOccurrenceID(recipientID, sourceID, "all_mention_received")] = true
	}
	model := chattoCore.NotificationOccurrences()
	if err := model.CreateMany(ctx, inputs); err != nil {
		t.Fatal(err)
	}
	readHint := func() *pubsubv1.PubSubEvent {
		t.Helper()
		msg, err := sub.NextMsg(2 * time.Second)
		if err != nil {
			t.Fatal(err)
		}
		var event pubsubv1.PubSubEvent
		if err := proto.Unmarshal(msg.Data, &event); err != nil {
			t.Fatal(err)
		}
		return &event
	}
	for range inputs {
		id := readHint().GetNotificationOccurrencesChanged().GetCreatedNotificationId()
		if !want[id] {
			t.Fatalf("unexpected or duplicate created ID %q", id)
		}
		delete(want, id)
		if _, err := model.Get(ctx, recipientID, id); err != nil {
			t.Fatal(err)
		}
	}
	if err := model.CreateMany(ctx, inputs); err != nil {
		t.Fatal(err)
	}
	// Retry publishes no creation. A later read-state hint is an ordered barrier.
	id := notificationOccurrenceID(recipientID, inputs[0].SourceEventID, "all_mention_received")
	if _, err := model.MarkRead(ctx, recipientID, id); err != nil {
		t.Fatal(err)
	}
	if event := readHint().GetNotificationOccurrencesChanged(); event == nil || event.CreatedNotificationId != nil {
		t.Fatalf("read update must not claim a creation: %v", event)
	}
	if _, err := sub.NextMsg(50 * time.Millisecond); !errors.Is(err, nats.ErrTimeout) {
		t.Fatalf("unexpected extra hint after retry and read: %v", err)
	}
}

func TestNotificationCreateManyCommitsFanoutAsOneBatch(t *testing.T) {
	chattoCore, _ := newTestCore(t)
	startCoreServices(t, chattoCore)
	ctx := testContext(t)
	now := time.Now().UTC().Truncate(time.Millisecond)
	inputs := make([]CreateNotificationOccurrenceInput, 3)
	for i := range inputs {
		recipientID := fmt.Sprintf("U-batch-%d", i)
		inputs[i] = CreateNotificationOccurrenceInput{
			RecipientID: recipientID, SourceEventID: "E-batch-source", SourceCreated: now, ActorID: "U-actor",
			Signal: testNotificationSignal(notificationTestSignalAll, "R-batch", "E-batch-source"),
			Mode:   evtv1.NotificationDeliveryMode_NOTIFICATION_DELIVERY_MODE_IN_APP_NOTIFICATION, AttentionLevel: notificationv1.NotificationAttentionLevel_NOTIFICATION_ATTENTION_LEVEL_IMPORTANT,
			SkipReadLookup: true,
		}
	}
	if err := chattoCore.NotificationOccurrences().CreateMany(ctx, inputs); err != nil {
		t.Fatalf("CreateMany: %v", err)
	}
	var firstSequence uint64
	for i, input := range inputs {
		id := notificationOccurrenceID(input.RecipientID, input.SourceEventID, "all_mention_received")
		occurrence, err := chattoCore.NotificationOccurrences().Get(ctx, input.RecipientID, id)
		if err != nil {
			t.Fatalf("Get recipient %d: %v", i, err)
		}
		if i == 0 {
			firstSequence = occurrence.GetNotificationStreamSequence()
		}
		if got := occurrence.GetNotificationStreamSequence(); got != firstSequence+uint64(i) {
			t.Fatalf("recipient %d stream sequence = %d, want %d", i, got, firstSequence+uint64(i))
		}
	}
}

func TestNotificationCreateRetryReconcilesExistingOccurrenceWithReadBoundary(t *testing.T) {
	chattoCore, _ := setupTestCore(t)
	ctx := testContext(t)
	poster, err := chattoCore.CreateUser(ctx, SystemActorID, "retry-read-poster", "Retry Read Poster", "password")
	if err != nil {
		t.Fatalf("CreateUser poster: %v", err)
	}
	reader, err := chattoCore.CreateUser(ctx, SystemActorID, "retry-read-reader", "Retry Read Reader", "password")
	if err != nil {
		t.Fatalf("CreateUser reader: %v", err)
	}
	room, err := chattoCore.CreateRoom(ctx, poster.Id, KindChannel, "", "retry-read-room", "")
	if err != nil {
		t.Fatalf("CreateRoom: %v", err)
	}
	for _, userID := range []string{poster.Id, reader.Id} {
		if _, err := chattoCore.JoinRoom(ctx, userID, KindChannel, userID, room.Id); err != nil {
			t.Fatalf("JoinRoom %s: %v", userID, err)
		}
	}
	posted, err := chattoCore.PostMessage(ctx, KindChannel, room.Id, poster.Id, "covered source", nil, "", "", nil, false)
	if err != nil {
		t.Fatalf("PostMessage: %v", err)
	}
	entry, ok := chattoCore.roomModel.timelineEntry(posted.GetId())
	if !ok {
		t.Fatal("posted message missing from timeline")
	}
	input := CreateNotificationOccurrenceInput{
		RecipientID: reader.Id, SourceEventID: posted.GetId(), SourceCreated: posted.GetCreatedAt().AsTime(), ActorID: poster.Id,
		Signal: testNotificationSignal(notificationTestSignalDirectMention, room.Id, posted.GetId()),
		Mode:   evtv1.NotificationDeliveryMode_NOTIFICATION_DELIVERY_MODE_IN_APP_NOTIFICATION, AttentionLevel: notificationv1.NotificationAttentionLevel_NOTIFICATION_ATTENTION_LEVEL_IMPORTANT,
		SourceStreamSequence: entry.StreamSeq, SkipReadLookup: true,
	}
	occurrence, created, err := chattoCore.NotificationOccurrences().Create(ctx, input)
	if err != nil || !created || occurrence.GetRead() {
		t.Fatalf("initial Create = (%+v, %v, %v), want new unread occurrence", occurrence, created, err)
	}

	// Model the crash window where read-boundary repair already consumed this
	// scope before the committed signal reached the projection. The materializer
	// retry must reconcile the existing occurrence without another watcher wake.
	scope := notificationReadBoundaryScope{userID: reader.Id, roomID: room.Id}
	key := notificationReadBoundaryKey(reader.Id, room.Id, "")
	index := chattoCore.notificationBoundaries
	index.mu.Lock()
	index.read[key] = notificationReadBoundaryEntry{
		boundary: notificationReadBoundary{targetSequence: entry.StreamSeq},
		revision: 1,
	}
	delete(index.readDirty, scope)
	index.mu.Unlock()

	input.SkipReadLookup = false
	retried, created, err := chattoCore.NotificationOccurrences().Create(ctx, input)
	if err != nil || created || !retried.GetRead() {
		t.Fatalf("retry Create = (%+v, %v, %v), want existing read occurrence", retried, created, err)
	}
	stored, err := chattoCore.NotificationOccurrences().Get(ctx, reader.Id, occurrence.GetId())
	if err != nil || !stored.GetRead() {
		t.Fatalf("stored retry occurrence = (%+v, %v), want read", stored, err)
	}
	visible, err := chattoCore.NotificationOccurrences().VisibleOccurrences(ctx, reader.Id, []*notificationv1.NotificationOccurrence{stored})
	if err != nil || len(visible) != 1 {
		t.Fatalf("visible occurrence before message.read denial = (%d, %v), want (1, nil)", len(visible), err)
	}
	if err := chattoCore.DenyRoomPermission(ctx, SystemActorID, room.Id, RoleEveryone, PermMessageRead); err != nil {
		t.Fatalf("DenyRoomPermission: %v", err)
	}
	visible, err = chattoCore.NotificationOccurrences().VisibleOccurrences(ctx, reader.Id, []*notificationv1.NotificationOccurrence{stored})
	if err != nil || len(visible) != 0 {
		t.Fatalf("visible occurrence after message.read denial = (%d, %v), want (0, nil)", len(visible), err)
	}
}

func TestConcurrentNotificationRemovalCountsOneCommit(t *testing.T) {
	chattoCore, _ := newTestCore(t)
	startCoreServices(t, chattoCore)
	ctx := testContext(t)
	now := time.Now().UTC().Truncate(time.Millisecond)
	occurrence, created, err := chattoCore.NotificationOccurrences().Create(ctx, CreateNotificationOccurrenceInput{
		RecipientID: "U-delete-race", SourceEventID: "E-delete-race", SourceCreated: now, ActorID: "U-actor",
		Signal: testNotificationSignal(notificationTestSignalDirectMention, "R-delete-race", "E-delete-race"),
		Mode:   evtv1.NotificationDeliveryMode_NOTIFICATION_DELIVERY_MODE_IN_APP_NOTIFICATION, AttentionLevel: notificationv1.NotificationAttentionLevel_NOTIFICATION_ATTENTION_LEVEL_IMPORTANT,
		SkipReadLookup: true,
	})
	if err != nil || !created {
		t.Fatalf("Create = (%+v, %v, %v), want new occurrence", occurrence, created, err)
	}

	start := make(chan struct{})
	results := make(chan int, 2)
	errs := make(chan error, 2)
	var ready sync.WaitGroup
	ready.Add(2)
	for range 2 {
		go func() {
			ready.Done()
			<-start
			count, deleteErr := chattoCore.NotificationOccurrences().deleteOccurrences(ctx, []*notificationv1.NotificationOccurrence{occurrence})
			results <- count
			errs <- deleteErr
		}()
	}
	ready.Wait()
	close(start)
	deleted := <-results + <-results
	for range 2 {
		if deleteErr := <-errs; deleteErr != nil {
			t.Fatalf("concurrent delete: %v", deleteErr)
		}
	}
	if deleted != 1 {
		t.Fatalf("combined concurrent delete count = %d, want 1", deleted)
	}
}

func TestNotificationProjectionExpiresOccurrencesAndTombstones(t *testing.T) {
	p := NewNotificationProjection(nil)
	now := time.Now().UTC().Truncate(time.Millisecond)
	p.now = func() time.Time { return now }
	occurrence := &notificationv1.NotificationOccurrence{
		Id:              "N1",
		RecipientId:     "U1",
		SourceEventId:   "E1",
		SourceCreatedAt: timestamp(now.Add(-time.Hour)),
		Signal:          testNotificationSignal(notificationTestSignalReply, "R1", "E1"),
		ExpiresAt:       timestamp(now.Add(time.Minute)),
	}
	if err := p.Apply(notificationSignalledEvent("NE1", occurrence, now.Add(time.Minute)), 7); err != nil {
		t.Fatalf("Apply signal: %v", err)
	}
	if got, ok := p.occurrence("U1", "N1", now); !ok || got.GetNotificationStreamSequence() != 7 {
		t.Fatalf("projected occurrence = (%+v, %v)", got, ok)
	}
	scope := notificationReadBoundaryScope{userID: "U1", roomID: "R1"}
	if got := p.unreadScopeOccurrences(scope, now); len(got) != 1 || got[0].GetId() != "N1" {
		t.Fatalf("scope occurrences = %+v, want N1", got)
	}
	if err := p.Apply(&notificationv1.NotificationEvent{
		Id: "NE2", RecipientId: "U1", NotificationId: "N1", OccurredAt: timestamp(now), ExpiresAt: timestamp(now.Add(time.Minute)),
		Event: &notificationv1.NotificationEvent_Removed{Removed: &notificationv1.NotificationRemoved{SignalStreamSequence: 7}},
	}, 8); err != nil {
		t.Fatalf("Apply dismissal: %v", err)
	}
	if _, ok := p.occurrence("U1", "N1", now); ok {
		t.Fatal("dismissed occurrence remained visible")
	}
	ref := notificationOccurrenceRef{recipientID: "U1", notificationID: "N1"}
	states := p.occurrenceStates([]notificationOccurrenceRef{
		ref,
		{recipientID: "U2", notificationID: "N1"},
		{recipientID: "U1", notificationID: "missing"},
	}, now)
	if state := states[ref]; state.occurrence != nil || !state.tombstoned {
		t.Fatalf("dismissed occurrence state = %+v, want tombstone only", state)
	}
	if state := states[notificationOccurrenceRef{recipientID: "U2", notificationID: "N1"}]; state.occurrence != nil || state.tombstoned {
		t.Fatalf("cross-recipient occurrence state = %+v, want empty", state)
	}
	if got := p.unreadScopeOccurrences(scope, now); len(got) != 0 {
		t.Fatalf("dismissed scope occurrences = %+v, want none", got)
	}
	if got := p.pendingPhysicalDeletes(now)["N1"].signalSequence; got != 7 {
		t.Fatalf("pending physical delete sequence = %d, want 7", got)
	}
	now = now.Add(2 * time.Minute)
	if p.occurrenceStates([]notificationOccurrenceRef{ref}, now)[ref].tombstoned {
		t.Fatal("application-expired tombstone still suppressed semantic state")
	}
	if got := p.pendingPhysicalDeletes(now)["N1"].signalSequence; got != 7 {
		t.Fatalf("cleanup-grace tombstone sequence = %d, want 7", got)
	}
	now = now.Add(notificationPhysicalCleanupGrace)
	if got := p.pendingPhysicalDeletes(now); len(got) != 0 {
		t.Fatalf("physically expired tombstones = %+v, want none", got)
	}
}

func TestNotificationProjectionColdReplayRetainsExpiredDismissalCleanupCoordinate(t *testing.T) {
	p := NewNotificationProjection(nil)
	now := time.Now().UTC().Truncate(time.Millisecond)
	p.now = func() time.Time { return now }
	expiresAt := now.Add(-time.Minute)
	occurrence := &notificationv1.NotificationOccurrence{
		Id: "N-expired", RecipientId: "U1", SourceEventId: "E1", SourceCreatedAt: timestamp(now.Add(-notificationTTL)),
		Signal: testNotificationSignal(notificationTestSignalReply, "R1", "E1"), ExpiresAt: timestamp(expiresAt),
	}
	if err := p.Apply(notificationSignalledEvent("signal-expired", occurrence, expiresAt), 7); err != nil {
		t.Fatalf("Apply expired signal: %v", err)
	}
	if _, visible := p.occurrence("U1", occurrence.GetId(), now); visible {
		t.Fatal("application-expired signal became visible during cold replay")
	}
	if err := p.Apply(&notificationv1.NotificationEvent{
		Id: "remove-expired", RecipientId: "U1", NotificationId: occurrence.GetId(), OccurredAt: timestamp(now), ExpiresAt: timestamp(expiresAt),
		Event: &notificationv1.NotificationEvent_Removed{Removed: &notificationv1.NotificationRemoved{SignalStreamSequence: 7}},
	}, 8); err != nil {
		t.Fatalf("Apply expired removal: %v", err)
	}
	if got := p.pendingPhysicalDeletes(now)[occurrence.GetId()].signalSequence; got != 7 {
		t.Fatalf("cold-replayed secure-delete sequence = %d, want 7", got)
	}
}

func TestNotificationProjectionKeepsFirstAlertResolution(t *testing.T) {
	p := NewNotificationProjection(nil)
	now := time.Now().UTC().Truncate(time.Millisecond)
	p.now = func() time.Time { return now }
	occurrence := &notificationv1.NotificationOccurrence{
		Id: "N1", RecipientId: "U1", SourceEventId: "E1", SourceCreatedAt: timestamp(now),
		Signal:    testNotificationSignal(notificationTestSignalDirectMention, "R1", "E1"),
		ExpiresAt: timestamp(now.Add(time.Hour)), AlertExpiresAt: timestamp(now.Add(time.Minute)),
	}
	if err := p.Apply(notificationSignalledEvent("signal", occurrence, now.Add(time.Hour)), 1); err != nil {
		t.Fatal(err)
	}
	resolved := func(id string, delivered bool) *notificationv1.NotificationEvent {
		return &notificationv1.NotificationEvent{
			Id: id, RecipientId: "U1", NotificationId: "N1", OccurredAt: timestamp(now), ExpiresAt: timestamp(now.Add(time.Hour)),
			Event: &notificationv1.NotificationEvent_AlertResolved{AlertResolved: &notificationv1.NotificationAlertResolved{Delivered: delivered}},
		}
	}
	if err := p.Apply(resolved("first", true), 2); err != nil {
		t.Fatal(err)
	}
	if err := p.Apply(resolved("late-contradiction", false), 3); err != nil {
		t.Fatal(err)
	}
	got, ok := p.occurrence("U1", "N1", now)
	if !ok || got.AlertDelivered == nil || !got.GetAlertDelivered() {
		t.Fatalf("terminal alert state = %+v, want first Delivered outcome", got)
	}
}

func notificationSignalledEvent(id string, occurrence *notificationv1.NotificationOccurrence, expires time.Time) *notificationv1.NotificationEvent {
	return &notificationv1.NotificationEvent{
		Id: id, RecipientId: occurrence.GetRecipientId(), NotificationId: occurrence.GetId(), OccurredAt: occurrence.GetSourceCreatedAt(), ExpiresAt: timestamp(expires),
		Event: &notificationv1.NotificationEvent_Signalled{Signalled: &notificationv1.NotificationSignalled{
			SourceEventId:        occurrence.GetSourceEventId(),
			SourceCreatedAt:      occurrence.GetSourceCreatedAt(),
			ActorId:              occurrence.GetActorId(),
			Signal:               occurrence.GetSignal(),
			InitiallyRead:        occurrence.GetRead(),
			SourceStreamSequence: occurrence.GetSourceStreamSequence(),
			AttentionLevel:       occurrence.GetAttentionLevel(),
			AlertExpiresAt:       occurrence.GetAlertExpiresAt(),
		}},
	}
}

func TestUnsupportedNotificationSignalDetection(t *testing.T) {
	if !NotificationOccurrenceHasUnsupportedSignal(&notificationv1.NotificationOccurrence{Signal: testUnsupportedNotificationSignal()}) {
		t.Fatal("future signal was not detected")
	}
	if NotificationOccurrenceHasUnsupportedSignal(&notificationv1.NotificationOccurrence{Signal: &notificationv1.NotificationSignal{}}) {
		t.Fatal("empty signal was treated as an unknown future signal")
	}
}

// A reply can match both reply and followed-thread policy. The source ID,
// rather than the shared thread target, must control suppression.
func TestNotificationFanoutGuardsReasonsButKeepsDistinctReplies(t *testing.T) {
	c, _ := newTestCore(t)
	startCoreServices(t, c)
	ctx := testContext(t)
	model := c.NotificationOccurrences()
	input := CreateNotificationOccurrenceInput{
		RecipientID: "U-dedupe", SourceEventID: "E-reply-1", SourceCreated: time.Now().UTC(), ActorID: "U-author",
		Signal:         testNotificationSignal(notificationTestSignalReply, "R-room", "E-reply-1"),
		Mode:           evtv1.NotificationDeliveryMode_NOTIFICATION_DELIVERY_MODE_IN_APP_NOTIFICATION,
		AttentionLevel: notificationv1.NotificationAttentionLevel_NOTIFICATION_ATTENTION_LEVEL_IMPORTANT, SkipReadLookup: true,
	}
	notificationSignalMessage(input.Signal).ThreadRootEventId = new("E-root")
	push := input
	push.Signal = testNotificationSignal(notificationTestSignalFollowedThread, "R-room", "E-reply-1")
	notificationSignalMessage(push.Signal).ThreadRootEventId = new("E-root")
	push.Mode = evtv1.NotificationDeliveryMode_NOTIFICATION_DELIVERY_MODE_PUSH_NOTIFICATION
	if err := model.CreateMany(ctx, []CreateNotificationOccurrenceInput{input, push}); err != nil {
		t.Fatal(err)
	}
	occurrences, err := model.List(ctx, input.RecipientID)
	if err != nil || len(occurrences) != 1 {
		t.Fatalf("List = (%v, %v), want one", occurrences, err)
	}
	first := occurrences[0]
	if first.GetRead() || first.GetAlertExpiresAt() == nil || !testOccurrenceHasKind(first, notificationTestSignalFollowedThread) {
		t.Fatalf("occurrence = %+v, want unread with strongest delivery mode", first)
	}
	// A separate call with a different reason exercises the broker guard.
	if _, created, err := model.Create(ctx, input); err != nil || created {
		t.Fatalf("duplicate = (%v, %v)", created, err)
	}
	// A retry after the broker window adds no other reason either.
	info, err := c.storage.notificationStream.Info(ctx)
	require.NoError(t, err)
	config := info.Config
	config.Duplicates = 100 * time.Millisecond
	_, err = c.js.UpdateStream(ctx, config)
	require.NoError(t, err)
	time.Sleep(2 * config.Duplicates)
	require.NoError(t, model.CreateMany(ctx, []CreateNotificationOccurrenceInput{input, push}))
	retried, err := model.List(ctx, input.RecipientID)
	require.NoError(t, err)
	require.Len(t, retried, 1)
	input.SourceEventID = "E-reply-2"
	input.Signal = testNotificationSignal(notificationTestSignalReply, "R-room", input.SourceEventID)
	notificationSignalMessage(input.Signal).ThreadRootEventId = new("E-root")
	if _, created, err := model.Create(ctx, input); err != nil || !created {
		t.Fatalf("distinct reply = (%v, %v)", created, err)
	}
	if count, err := model.UnreadCount(ctx, input.RecipientID); err != nil || count != 2 {
		t.Fatalf("UnreadCount = (%d, %v), want 2", count, err)
	}
	stored, err := model.Get(ctx, first.GetRecipientId(), first.GetId())
	if err != nil || stored.GetRead() {
		t.Fatalf("original pending notification = (%v, %v)", stored, err)
	}
}

// pendingReadPublish reproduces the clustered JetStream response while a
// competing replica owns the same message ID. The embedded broker stores
// the winning write and answers the subsequent duplicate publish itself.
type pendingReadPublish struct {
	jetstream.JetStream
	pending   chan struct{}
	committed chan struct{}
}

func (js *pendingReadPublish) Publish(ctx context.Context, subject string, data []byte, opts ...jetstream.PublishOpt) (*jetstream.PubAck, error) {
	if subject == notificationstream.ReadSubject {
		select {
		case <-js.pending:
			select {
			case <-js.committed:
			case <-ctx.Done():
				return nil, ctx.Err()
			}
		default:
			close(js.pending)
			return nil, &jetstream.APIError{Code: 409, ErrorCode: 10158, Description: "duplicate message id is in process"}
		}
	}
	return js.JetStream.Publish(ctx, subject, data, opts...)
}

func TestMarkReadAcrossTwoReplicasWaitsForPendingDuplicate(t *testing.T) {
	ctx := testContext(t)
	ns, _ := testutil.StartNATS(t)
	first := startReplica(t, ns, testCoreConfig())
	poster, err := first.CreateUser(ctx, SystemActorID, "retry-read-poster", "Retry Read Poster", "password")
	if err != nil {
		t.Fatalf("CreateUser poster: %v", err)
	}
	reader, err := first.CreateUser(ctx, SystemActorID, "retry-read-reader", "Retry Read Reader", "password")
	if err != nil {
		t.Fatalf("CreateUser reader: %v", err)
	}
	room, err := first.CreateRoom(ctx, poster.Id, KindChannel, "", "retry-read-room", "")
	if err != nil {
		t.Fatalf("CreateRoom: %v", err)
	}
	for _, userID := range []string{poster.Id, reader.Id} {
		if _, err := first.JoinRoom(ctx, userID, KindChannel, userID, room.Id); err != nil {
			t.Fatalf("JoinRoom %s: %v", userID, err)
		}
	}
	posted, err := first.PostMessage(ctx, KindChannel, room.Id, poster.Id, "covered source", nil, "", "", nil, false)
	if err != nil {
		t.Fatalf("PostMessage: %v", err)
	}
	entry, ok := first.roomModel.timelineEntry(posted.GetId())
	if !ok {
		t.Fatal("posted message missing from timeline")
	}
	model := first.NotificationOccurrences()
	occurrence, _, err := model.Create(ctx, CreateNotificationOccurrenceInput{
		RecipientID: reader.Id, SourceEventID: posted.Id, SourceCreated: posted.GetCreatedAt().AsTime(), ActorID: poster.Id,
		SourceStreamSequence: entry.StreamSeq,
		Signal:               testNotificationSignal(notificationTestSignalDirectMention, room.Id, posted.Id),
		Mode:                 evtv1.NotificationDeliveryMode_NOTIFICATION_DELIVERY_MODE_IN_APP_NOTIFICATION,
		AttentionLevel:       notificationv1.NotificationAttentionLevel_NOTIFICATION_ATTENTION_LEVEL_IMPORTANT,
		SkipReadLookup:       true,
	})
	if err != nil {
		t.Fatal(err)
	}
	second, err := NewChattoCore(ctx, newReplicaConn(t, ns), testCoreConfig())
	if err != nil {
		t.Fatal(err)
	}
	js := &pendingReadPublish{JetStream: second.js, pending: make(chan struct{}), committed: make(chan struct{})}
	other := second.NotificationOccurrences()
	other.publisher = notificationstream.NewPublisher(js, other.stream, notificationPhysicalCleanupGrace, testCoreLogger())
	startCoreServices(t, second)
	result := make(chan error, 1)
	go func() {
		read, err := other.MarkRead(ctx, occurrence.GetRecipientId(), occurrence.GetId())
		if err == nil && !read.GetRead() {
			err = errors.New("second replica returned an unread occurrence")
		}
		result <- err
	}()
	select {
	case <-js.pending:
	case err := <-result:
		t.Fatalf("second replica returned before publishing: %v", err)
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	_, err = first.ReadState().MarkRoomAsRead(ctx, reader.Id, room.Id, posted.Id, false)
	close(js.committed)
	if err != nil {
		t.Fatalf("first replica MarkRoomAsRead: %v", err)
	}
	if err := <-result; err != nil {
		t.Fatalf("second replica MarkRead: %v", err)
	}
	info, err := model.stream.Info(ctx, jetstream.WithSubjectFilter(notificationstream.ReadSubject))
	if err != nil {
		t.Fatal(err)
	}
	if got := info.State.Subjects[notificationstream.ReadSubject]; got != 1 {
		t.Fatalf("read facts = %d, want 1", got)
	}
}
