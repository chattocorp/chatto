package core

import (
	"cmp"
	"fmt"
	"slices"
	"testing"
	"time"

	"github.com/nats-io/nats.go/jetstream"
	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/fieldmaskpb"

	"github.com/chattocorp/chatto/cli/internal/evtstream"
	"github.com/chattocorp/chatto/cli/internal/natsresources"
	evtv1 "github.com/chattocorp/chatto/cli/internal/pb/chatto/core/evt/v1"
	notificationv1 "github.com/chattocorp/chatto/cli/internal/pb/chatto/core/notification/v1"
	"github.com/chattocorp/chatto/pkg/events"
	jobqueue "github.com/chattocorp/chatto/pkg/jobs"
)

// unknownNotificationFact is a fact of an event type that this version does
// not know. Each attempt to handle it fails.
func unknownNotificationFact(t *testing.T) []byte {
	t.Helper()
	data, err := proto.Marshal(&evtv1.Event{Id: "future"})
	require.NoError(t, err)
	return append(data, 0xfa, 0xff, 0x7f, 0x00) // an unknown field
}

// TestFailingNotificationFactDoesNotBlockLaterFacts runs the real worker: a
// fact that keeps failing becomes a job, and a later message still notifies.
func TestFailingNotificationFactDoesNotBlockLaterFacts(t *testing.T) {
	c, _ := newTestCore(t)
	c.notificationMaterializer.retryDelay = 10 * time.Millisecond
	startCoreServices(t, c)
	ctx := testContext(t)
	author, room, members := badgeTestRoom(t, c, "set-aside", 1)
	_, err := c.NotificationPolicy().SetRoomNotificationMode(ctx, members[0].Id, room.Id, notificationTestSignalRoomMessage, evtv1.NotificationDeliveryMode_NOTIFICATION_DELIVERY_MODE_IN_APP_NOTIFICATION)
	require.NoError(t, err)

	_, err = c.js.Publish(ctx, evtstream.RoomAggregate(room.Id).Subject(evtstream.EventMessagePosted), unknownNotificationFact(t))
	require.NoError(t, err)
	_, err = c.PostMessage(ctx, KindChannel, room.Id, author.Id, "later", nil, "", "", nil, false)
	require.NoError(t, err)
	require.Len(t, testNotificationOccurrences(t, c, members[0].Id), 1)

	// The job keeps the fact and continues to try it.
	require.Eventually(t, func() bool {
		jobs := jobsOfType(t, ctx, c, jobTypeNotificationUpdate)
		return len(jobs) == 1 && jobs[0].Status == jobqueue.Queued && jobs[0].Attempts == 1
	}, 5*time.Second, 10*time.Millisecond)
}

func TestNotificationFactIsSetAsideAfterRepeatedFailures(t *testing.T) {
	c, _ := newTestCore(t)
	ctx := testContext(t)
	accepted := func() int {
		t.Helper()
		info, err := c.storage.jobsStream.Info(ctx, jetstream.WithSubjectFilter("jobs."+jobTypeNotificationUpdate+".>"))
		require.NoError(t, err)
		return len(info.State.Subjects)
	}
	delivery := events.DurableDelivery{Subject: "evt.room.test", Data: unknownNotificationFact(t), StreamSequence: 1}
	for attempt := 1; attempt < notificationWorkerMaxAttempts; attempt++ {
		delivery.NumDelivered = uint64(attempt)
		require.ErrorIs(t, c.notificationMaterializer.processOrSetAside(ctx, delivery), errUnsupportedNotificationEvent)
	}
	require.Zero(t, accepted())
	// A lost acknowledgement repeats the last attempt.
	for range 2 {
		delivery.NumDelivered++
		require.NoError(t, c.notificationMaterializer.processOrSetAside(ctx, delivery))
		require.Equal(t, 1, accepted())
	}

	// An invalid fact is dropped, not set aside.
	invalid := events.DurableDelivery{Subject: "evt.room.test", Data: []byte{0xff}, StreamSequence: 2, NumDelivered: notificationWorkerMaxAttempts}
	_, terminated := events.TerminationReason(c.notificationMaterializer.processOrSetAside(ctx, invalid))
	require.True(t, terminated)
	require.Equal(t, 1, accepted())

	// The fact stays with the worker when the queue cannot accept it.
	require.NoError(t, c.js.DeleteStream(ctx, natsresources.Jobs))
	delivery.StreamSequence = 3
	require.ErrorIs(t, c.notificationMaterializer.processOrSetAside(ctx, delivery), errUnsupportedNotificationEvent)
}

// TestLateNotificationFacts pins that a fact that was set aside gives a correct
// result when it runs after the facts that followed it.
func TestLateNotificationFacts(t *testing.T) {
	c, _ := newTestCore(t)
	ctx := testContext(t)
	// The worker gets no facts. The test chooses their order.
	idle, err := c.storage.serverEvtStream.CreateConsumer(ctx, jetstream.ConsumerConfig{FilterSubject: "evt.unused", AckPolicy: jetstream.AckExplicitPolicy})
	require.NoError(t, err)
	c.notificationMaterializer.consumer = idle
	startCoreServices(t, c)

	author, room, members := badgeTestRoom(t, c, "late", 3)
	stays, rejoins, deleted := members[0].Id, members[1].Id, members[2].Id
	inApp := evtv1.NotificationDeliveryMode_NOTIFICATION_DELIVERY_MODE_IN_APP_NOTIFICATION
	for _, member := range members {
		_, err = c.NotificationPolicy().SetRoomNotificationMode(ctx, member.Id, room.Id, notificationTestSignalRoomMessage, inApp)
		require.NoError(t, err)
		_, err = c.NotificationPolicy().UpdateNotificationPolicy(ctx, member.Id, room.Id, &evtv1.NotificationDeliveryModes{RoomCalls: inApp.Enum()}, &fieldmaskpb.FieldMask{Paths: []string{"room_calls"}})
		require.NoError(t, err)
	}
	post := func(actorID, text string) string {
		t.Helper()
		message, err := c.PostMessage(ctx, KindChannel, room.Id, actorID, text, nil, "", "", nil, false)
		require.NoError(t, err)
		return message.Id
	}
	react := func(messageID string) {
		t.Helper()
		_, err := c.ReactionModel().AddReaction(ctx, ReactionMutationInput{ActorID: author.Id, RoomID: room.Id, MessageEventID: messageID, Emoji: "thumbsup"})
		require.NoError(t, err)
	}
	before := post(author.Id, "before the departure")
	retracted := post(author.Id, "retracted")
	reacted := post(stays, "reacted, then retracted")
	react(reacted)
	require.NoError(t, c.JoinVoiceCall(ctx, author.Id, room.Id))
	require.NoError(t, c.RecordCallParticipantLeft(ctx, room.Id, author.Id, evtv1.CallParticipantEventSource_CALL_PARTICIPANT_EVENT_SOURCE_USER))
	require.NoError(t, c.DeleteMessage(ctx, author.Id, KindChannel, room.Id, retracted))
	require.NoError(t, c.DeleteMessage(ctx, stays, KindChannel, room.Id, reacted))
	require.NoError(t, c.LeaveRoom(ctx, rejoins, KindChannel, rejoins, room.Id))
	_, err = c.JoinRoom(ctx, rejoins, KindChannel, rejoins, room.Id)
	require.NoError(t, err)
	require.NoError(t, c.DeleteUser(ctx, deleted, deleted))
	after := post(author.Id, "after the departure")

	var facts []events.DurableDelivery
	for _, filter := range notificationWorkerFilterSubjects() {
		page, err := c.EventPublisher.SubjectRecordsAfterPage(ctx, filter, 0, 1000, 8<<20)
		require.NoError(t, err)
		for _, record := range page.Records {
			facts = append(facts, events.DurableDelivery{Subject: record.Subject, Data: record.Data, StreamSequence: record.Sequence})
		}
	}
	slices.SortFunc(facts, func(a, b events.DurableDelivery) int { return cmp.Compare(a.StreamSequence, b.StreamSequence) })
	creates := func(fact events.DurableDelivery) bool {
		var event evtv1.Event
		require.NoError(t, proto.Unmarshal(fact.Data, &event))
		return event.GetMessagePosted() != nil || event.GetReactionAdded() != nil || event.GetVoiceCallStarted() != nil
	}
	requireSources := func(userID string, want ...string) {
		t.Helper()
		require.NoError(t, c.NotificationOccurrences().WaitCurrent(ctx))
		stored, err := c.NotificationOccurrences().List(ctx, userID)
		require.NoError(t, err)
		var sources []string
		for _, occurrence := range stored {
			sources = append(sources, occurrence.GetSourceEventId())
		}
		require.ElementsMatch(t, want, sources)
	}

	// All facts that end notifications run first. The others run as jobs.
	created := 0
	for _, fact := range facts {
		if !creates(fact) {
			require.NoError(t, c.notificationMaterializer.processDelivery(ctx, fact))
		}
	}
	for _, fact := range facts {
		if creates(fact) {
			require.NoError(t, c.notificationMaterializer.setAside.Enqueue(ctx, fact))
			created++
		}
	}
	require.Greater(t, created, 5)
	require.Eventually(t, func() bool {
		done := 0
		for _, job := range jobsOfType(t, ctx, c, jobTypeNotificationUpdate) {
			if job.Status == jobqueue.Succeeded {
				done++
			}
		}
		return done == created
	}, 10*time.Second, 10*time.Millisecond)
	requireSources(stays, before, after)
	requireSources(rejoins, after)
	requireSources(deleted)

	// store puts back a notification that a cleanup has missed.
	source := facts[slices.IndexFunc(facts, func(fact events.DurableDelivery) bool {
		var event evtv1.Event
		require.NoError(t, proto.Unmarshal(fact.Data, &event))
		return event.GetId() == before
	})]
	store := func(userID string) {
		t.Helper()
		occurrence, _, err := c.NotificationOccurrences().Create(ctx, CreateNotificationOccurrenceInput{
			RecipientID: userID, SourceEventID: before, SourceCreated: time.Now(), ActorID: author.Id, Mode: inApp,
			Signal: testNotificationSignal(notificationTestSignalRoomMessage, room.Id, before), SourceStreamSequence: source.StreamSequence,
			AttentionLevel: notificationv1.NotificationAttentionLevel_NOTIFICATION_ATTENTION_LEVEL_IMPORTANT,
		})
		require.NoError(t, err)
		require.NotNil(t, occurrence)
	}

	// The cleanup can miss a notification that the job stores at the same time.
	// The job then removes it. A lost permission only hides a notification.
	store(rejoins)
	store(deleted)
	require.NoError(t, c.DenyRoomPermission(ctx, SystemActorID, room.Id, RoleEveryone, PermMessageRead))
	require.NoError(t, c.notificationMaterializer.runSetAside(ctx, source))
	requireSources(rejoins, after)
	requireSources(deleted)
	requireSources(stays, before, after)
}

// TestLateNotificationDeparture pins that a departure that was set aside
// removes only the notifications from before it.
func TestLateNotificationDeparture(t *testing.T) {
	c, _ := setupTestCore(t)
	ctx := testContext(t)
	model := c.NotificationOccurrences()
	for i, sequence := range []uint64{10, 30} {
		source := fmt.Sprintf("E-%d", i)
		_, _, err := model.Create(ctx, CreateNotificationOccurrenceInput{
			RecipientID: "U1", SourceEventID: source, SourceCreated: time.Now(), ActorID: "U2",
			Mode:   evtv1.NotificationDeliveryMode_NOTIFICATION_DELIVERY_MODE_IN_APP_NOTIFICATION,
			Signal: testNotificationSignal(notificationTestSignalRoomMessage, "R1", source), SourceStreamSequence: sequence,
			AttentionLevel: notificationv1.NotificationAttentionLevel_NOTIFICATION_ATTENTION_LEVEL_IMPORTANT,
		})
		require.NoError(t, err)
	}
	left := &evtv1.Event{Id: "left", ActorId: "U1", Event: &evtv1.Event_UserLeftRoom{UserLeftRoom: &evtv1.UserLeftRoomEvent{RoomId: "R1"}}}
	require.NoError(t, c.notificationMaterializer.materializeEvent(ctx, left, 20))
	stored, err := model.List(ctx, "U1")
	require.NoError(t, err)
	require.Len(t, stored, 1)
	require.Equal(t, "E-1", stored[0].GetSourceEventId())
}

// TestUniversalRoomRecipientLeft pins that only a suspension counts as a
// departure of an implicit member. The loss of room.join does not.
func TestUniversalRoomRecipientLeft(t *testing.T) {
	f := newBadgeTestFixture(t)
	f.apply(&evtv1.Event{Event: &evtv1.Event_RoomUniversalChanged{RoomUniversalChanged: &evtv1.RoomUniversalChangedEvent{RoomId: "R1", Universal: true}}})
	f.apply(&evtv1.Event{Event: &evtv1.Event_UserAccountCreated{UserAccountCreated: &evtv1.UserAccountCreatedEvent{UserId: "U3"}}})
	occurrence := &notificationv1.NotificationOccurrence{
		RecipientId: "U3", SourceStreamSequence: f.post("source", "U1", ""),
		Signal: testNotificationSignal(notificationTestSignalRoomMessage, "R1", "source"),
	}
	requireLeft := func(want bool) {
		t.Helper()
		require.NoError(t, f.p.withCurrent(time.Now(), func(snapshot *notificationDecisionSnapshot) error {
			require.Equal(t, want, snapshot.recipientLeft(occurrence))
			return nil
		}))
	}
	requireLeft(false)
	f.apply(&evtv1.Event{Event: &evtv1.Event_RbacPermissionDenied{RbacPermissionDenied: rbacRolePermissionDeniedEvent(ScopeRoom, "R1", RoleEveryone, PermRoomJoin)}})
	requireLeft(false)
	f.apply(&evtv1.Event{Event: &evtv1.Event_RoomMemberBanned{RoomMemberBanned: &evtv1.RoomMemberBannedEvent{RoomId: "R1", UserId: "U3", Reason: "test"}}})
	requireLeft(true)
}
