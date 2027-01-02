package core

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/nats-io/nats.go/jetstream"
	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/fieldmaskpb"
	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/chattocorp/chatto/cli/internal/evtstream"
	"github.com/chattocorp/chatto/cli/internal/natsresources"
	evtv1 "github.com/chattocorp/chatto/cli/internal/pb/chatto/core/evt/v1"
	"github.com/chattocorp/chatto/cli/internal/testutil"
	"github.com/chattocorp/chatto/pkg/events"
)

func TestNotificationConsumerStart(t *testing.T) {
	_, nc := testutil.StartNATS(t)
	ctx := testContext(t)
	js, err := jetstream.New(nc)
	require.NoError(t, err)
	stream, err := js.CreateStream(ctx, jetstream.StreamConfig{Name: "NOTIFY", Subjects: []string{"evt.>"}, Storage: jetstream.MemoryStorage})
	require.NoError(t, err)
	for i := range 3 {
		_, err = js.Publish(ctx, fmt.Sprintf("evt.%d", i), nil)
		require.NoError(t, err)
	}

	// The consumer starts with new facts, also while a retired consumer has
	// pending work.
	_, err = stream.CreateConsumer(ctx, jetstream.ConsumerConfig{Durable: retiredNotificationConsumerNames[0], AckPolicy: jetstream.AckExplicitPolicy})
	require.NoError(t, err)
	var consumer jetstream.Consumer
	for range 2 { // The second call returns the existing consumer.
		consumer, err = ensureNotificationConsumer(ctx, stream)
		require.NoError(t, err)
		require.Equal(t, jetstream.DeliverNewPolicy, consumer.CachedInfo().Config.DeliverPolicy)
	}

	// A filter change needs a new consumer generation.
	config := consumer.CachedInfo().Config
	config.FilterSubjects = config.FilterSubjects[1:]
	_, err = stream.UpdateConsumer(ctx, config)
	require.NoError(t, err)
	_, err = ensureNotificationConsumer(ctx, stream)
	require.ErrorContains(t, err, "filter contract changed")
}

// TestHeldNotificationWorker pins that only notifications wait for the worker.
// Requests, reads, push checks, and owner assignment complete while a delivery
// is held, and use the current domain state. All facts share one in-flight
// delivery, so a handler that waits for a later message can never end.
func TestHeldNotificationWorker(t *testing.T) {
	c, _ := newTestCore(t)
	c.config.Owners.Emails = []string{"owner@example.test"}
	keepAlertsPending(c)
	startCoreServices(t, c)
	ctx := testContext(t)
	admin, err := c.CreateUser(ctx, SystemActorID, "alice", "Alice", "password")
	require.NoError(t, err)
	require.NoError(t, c.AssignOwnerRole(ctx, admin.Id))
	owner, err := c.CreateUser(ctx, SystemActorID, "bob", "Bob", "password")
	require.NoError(t, err)
	room, err := c.CreateRoom(ctx, admin.Id, KindChannel, "", "later-delivery", "")
	require.NoError(t, err)
	_, err = c.JoinRoom(ctx, admin.Id, KindChannel, admin.Id, room.Id)
	require.NoError(t, err)
	_, err = c.CreateServerRole(ctx, SystemActorID, "readers", "Readers", "")
	require.NoError(t, err)
	_, err = c.JoinRoom(ctx, owner.Id, KindChannel, owner.Id, room.Id)
	require.NoError(t, err)
	push := evtv1.NotificationDeliveryMode_NOTIFICATION_DELIVERY_MODE_PUSH_NOTIFICATION
	for _, kind := range []notificationTestSignalKind{notificationTestSignalDirectMention, notificationTestSignalReaction} {
		_, err = c.NotificationPolicy().SetServerNotificationMode(ctx, owner.Id, kind, push)
		require.NoError(t, err)
	}
	mention, err := c.PostMessage(ctx, KindChannel, room.Id, admin.Id, "hello @bob", nil, "", "", nil, false)
	require.NoError(t, err)
	own, err := c.PostMessage(ctx, KindChannel, room.Id, owner.Id, "own", nil, "", "", nil, false)
	require.NoError(t, err)
	reaction := ReactionMutationInput{ActorID: admin.Id, RoomID: room.Id, MessageEventID: own.Id, Emoji: "thumbsup"}
	_, err = c.ReactionModel().AddReaction(ctx, reaction)
	require.NoError(t, err)
	stored := testNotificationOccurrences(t, c, owner.Id)
	require.Len(t, stored, 2, "mention and reaction")
	for _, occurrence := range stored {
		eligible, err := c.NotificationAlertEligible(ctx, occurrence)
		require.NoError(t, err)
		require.True(t, eligible)
	}

	// Hold delivery without stopping the content view that serves requests.
	_, err = c.storage.serverEvtStream.PauseConsumer(ctx, notificationWorkerConsumerName, time.Now().Add(time.Minute))
	require.NoError(t, err)
	protected := true
	_, err = c.AdminUpdateServerRole(ctx, admin.Id, AdminRoleUpdateInput{Name: "readers", RequiresShieldMode: &protected})
	require.NoError(t, err)
	_, err = c.PostMessage(ctx, KindChannel, room.Id, admin.Id, "later", nil, "", "", nil, false)
	require.NoError(t, err)
	require.NoError(t, c.AddVerifiedEmailDirectAs(ctx, SystemActorID, owner.Id, "owner@example.test"))
	require.True(t, c.rbacModel.hasRole(owner.Id, RoleOwner))
	require.NoError(t, c.DeleteMessage(ctx, admin.Id, KindChannel, room.Id, mention.Id))
	_, err = c.ReactionModel().RemoveReaction(ctx, reaction)
	require.NoError(t, err)
	// The cleanup is still queued, but no read or push uses the old targets.
	require.NoError(t, c.NotificationOccurrences().WaitCurrent(ctx))
	stored, err = c.NotificationOccurrences().List(ctx, owner.Id)
	require.NoError(t, err)
	require.Len(t, stored, 2)
	visible, err := c.NotificationOccurrences().VisibleOccurrences(ctx, owner.Id, stored)
	require.NoError(t, err)
	require.Empty(t, visible)
	for _, occurrence := range stored {
		eligible, err := c.NotificationAlertEligible(ctx, occurrence)
		require.NoError(t, err)
		require.False(t, eligible)
	}
	_, err = c.storage.serverEvtStream.ResumeConsumer(ctx, notificationWorkerConsumerName)
	require.NoError(t, err)
	require.Empty(t, testNotificationOccurrences(t, c, owner.Id))
}

// TestNotificationReplayChangesNothing covers repeated deliveries of facts of
// every kind. They occur after a crash, and during a rolling upgrade, when
// replicas of two versions process the same facts through different consumers.
func TestNotificationReplayChangesNothing(t *testing.T) {
	c, _ := setupTestCore(t)
	ctx := testContext(t)
	sender, recipient, privateRoom := invitationNotificationFixture(t, c, ctx)
	require.NoError(t, c.AssignOwnerRole(ctx, sender))
	_, err := c.RoomInvitations().Create(ctx, sender, privateRoom, recipient, false)
	require.NoError(t, err)
	room, err := c.CreateRoom(ctx, sender, KindChannel, "", "replay", "")
	require.NoError(t, err)
	for _, id := range []string{sender, recipient} {
		_, err = c.JoinRoom(ctx, id, KindChannel, id, room.Id)
		require.NoError(t, err)
	}
	inApp := evtv1.NotificationDeliveryMode_NOTIFICATION_DELIVERY_MODE_IN_APP_NOTIFICATION
	_, err = c.NotificationPolicy().SetRoomNotificationMode(ctx, recipient, room.Id, notificationTestSignalRoomMessage, inApp)
	require.NoError(t, err)
	_, err = c.NotificationPolicy().UpdateNotificationPolicy(ctx, recipient, room.Id, &evtv1.NotificationDeliveryModes{RoomCalls: inApp.Enum()}, &fieldmaskpb.FieldMask{Paths: []string{"room_calls"}})
	require.NoError(t, err)
	_, err = c.PostMessage(ctx, KindChannel, room.Id, sender, "kept", nil, "", "", nil, false)
	require.NoError(t, err)
	retracted, err := c.PostMessage(ctx, KindChannel, room.Id, sender, "retracted", nil, "", "", nil, false)
	require.NoError(t, err)
	require.NoError(t, c.DeleteMessage(ctx, sender, KindChannel, room.Id, retracted.Id))
	require.NoError(t, c.JoinVoiceCall(ctx, sender, room.Id))

	before := testNotificationOccurrences(t, c, recipient)
	require.Len(t, before, 3, "invitation, message, and call")
	// Dismissed notifications must not return.
	_, err = c.NotificationOccurrences().Delete(ctx, recipient, before[0].GetId())
	require.NoError(t, err)
	before = testNotificationOccurrences(t, c, recipient)
	require.Len(t, before, 2)

	replayed := 0
	for _, filter := range notificationWorkerFilterSubjects() {
		page, err := c.EventPublisher.SubjectRecordsAfterPage(ctx, filter, 0, 1000, 8<<20)
		require.NoError(t, err)
		for _, record := range page.Records {
			require.NoError(t, c.notificationMaterializer.processDelivery(ctx, events.DurableDelivery{Subject: record.Subject, Data: record.Data, StreamSequence: record.Sequence}), record.Subject)
			replayed++
		}
	}
	require.Greater(t, replayed, 5)
	after := testNotificationOccurrences(t, c, recipient)
	require.Len(t, after, len(before))
	for i := range before {
		require.True(t, proto.Equal(before[i], after[i]))
	}
}

// TestInvalidNotificationDoesNotBlockLaterFacts pins that a fact with invalid
// output is dropped. An invitation that expires before its creation is still
// pending when its creation time is in the future, and never becomes valid.
func TestInvalidNotificationDoesNotBlockLaterFacts(t *testing.T) {
	c, _ := setupTestCore(t)
	ctx := testContext(t)
	sender, recipient, room := invitationNotificationFixture(t, c, ctx)
	invite, err := c.RoomInvitations().Create(ctx, sender, room, recipient, false)
	require.NoError(t, err)
	require.Len(t, testNotificationOccurrences(t, c, recipient), 1)

	event := newEvent(sender, &evtv1.Event{Event: &evtv1.Event_RoomInvitationCreated{RoomInvitationCreated: &evtv1.RoomInvitationCreatedEvent{
		InvitationId: invite.ID, RoomId: room, RecipientId: recipient,
	}}})
	event.CreatedAt = timestamppb.New(invite.ExpiresAt.Add(time.Hour))
	data, err := proto.Marshal(event)
	require.NoError(t, err)
	err = c.notificationMaterializer.processDelivery(ctx, events.DurableDelivery{Subject: "evt.room.test", Data: data, StreamSequence: 1})
	require.ErrorIs(t, err, ErrInvalidArgument)
	_, terminated := events.TerminationReason(err)
	require.True(t, terminated, "an invalid notification must not retry")

	// Other failures retry.
	unknown, err := proto.Marshal(&evtv1.Event{Id: "future"})
	require.NoError(t, err)
	unknown = append(unknown, 0xfa, 0xff, 0x7f, 0x00) // an unknown field
	err = c.notificationMaterializer.processDelivery(ctx, events.DurableDelivery{Subject: "evt.room.test", Data: unknown, StreamSequence: 1})
	require.Error(t, err)
	_, terminated = events.TerminationReason(err)
	require.False(t, terminated, "an event type of a newer version must retry")
}

// TestNotificationWorkerStallsOnOneFailingDelivery checks the attempt count
// against the consumer state of a real broker, also after recovery.
func TestNotificationWorkerStallsOnOneFailingDelivery(t *testing.T) {
	_, nc := testutil.StartNATS(t)
	ctx := testContext(t)
	js, err := jetstream.New(nc)
	require.NoError(t, err)
	stream, err := js.CreateStream(ctx, jetstream.StreamConfig{Name: natsresources.EVT, Subjects: []string{"evt.>"}, Storage: jetstream.MemoryStorage})
	require.NoError(t, err)
	consumer, err := ensureNotificationConsumer(ctx, stream)
	require.NoError(t, err)
	health := func() DurableWorkerHealth {
		t.Helper()
		info, err := consumer.Info(ctx)
		require.NoError(t, err)
		statuses := durableWorkerAdminStatuses(&JetStreamStats{Consumers: []ConsumerStats{{
			Stream: info.Stream, Name: info.Name, Pending: info.NumPending, AckPending: info.NumAckPending, Waiting: 1,
			DeliveredConsumerSeq: info.Delivered.Consumer, AckFloorConsumerSeq: info.AckFloor.Consumer,
		}}}, false)
		for _, status := range statuses {
			if status.Key == "notification_materializer" {
				return status.Health
			}
		}
		t.Fatal("notification worker status is missing")
		return 0
	}
	next := func() jetstream.Msg {
		t.Helper()
		msg, err := consumer.Next(jetstream.FetchMaxWait(5 * time.Second))
		require.NoError(t, err)
		return msg
	}
	// Many successful deliveries do not count as attempts.
	subject := evtstream.RoomAggregate("R1").Subject(evtstream.EventMessagePosted)
	for range 2 * notificationWorkerStalledAttempts {
		_, err = js.Publish(ctx, subject, nil)
		require.NoError(t, err)
		require.NoError(t, next().DoubleAck(ctx))
	}
	require.Equal(t, DurableWorkerHealthHealthy, health())

	_, err = js.Publish(ctx, subject, nil)
	require.NoError(t, err)
	var failing jetstream.Msg
	for attempt := 1; attempt <= notificationWorkerStalledAttempts; attempt++ {
		require.NotEqual(t, DurableWorkerHealthStalled, health(), "attempt %d", attempt)
		failing = next()
		if attempt < notificationWorkerStalledAttempts {
			require.NoError(t, failing.Nak())
		}
	}
	require.Equal(t, DurableWorkerHealthStalled, health())

	// The next failure starts from zero after a success or a termination.
	require.NoError(t, failing.DoubleAck(ctx))
	require.Equal(t, DurableWorkerHealthHealthy, health())
	_, err = js.Publish(ctx, subject, nil)
	require.NoError(t, err)
	failing = next()
	require.Equal(t, DurableWorkerHealthWorking, health())
	require.NoError(t, failing.Nak())
	require.NoError(t, next().TermWithReason("invalid"))
	require.Eventually(t, func() bool { return health() == DurableWorkerHealthHealthy }, 5*time.Second, 10*time.Millisecond)
}

// TestNotificationRemovalWaitsForOtherReplicas pins that a removal does not
// succeed before this replica has applied the notifications that another one
// stored. The worker acknowledges the departure after that, and nothing else
// removes them.
func TestNotificationRemovalWaitsForOtherReplicas(t *testing.T) {
	ns, _ := testutil.StartNATS(t)
	ctx := testContext(t)
	first, err := NewChattoCore(ctx, newReplicaConn(t, ns), testCoreConfig())
	require.NoError(t, err)
	startCoreServices(t, first)
	author, room, members := badgeTestRoom(t, first, "late-removal", 1)
	_, err = first.NotificationPolicy().SetRoomNotificationMode(ctx, members[0].Id, room.Id, notificationTestSignalRoomMessage, evtv1.NotificationDeliveryMode_NOTIFICATION_DELIVERY_MODE_IN_APP_NOTIFICATION)
	require.NoError(t, err)
	// Warm the second replica's source check before the write. Its
	// projectors have not started, so a stale target would let removal
	// succeed without seeing the new occurrence.
	second, err := NewChattoCore(ctx, newReplicaConn(t, ns), testCoreConfig())
	require.NoError(t, err)
	require.NoError(t, second.NotificationOccurrences().WaitCurrent(ctx))
	_, err = first.PostMessage(ctx, KindChannel, room.Id, author.Id, "before", nil, "", "", nil, false)
	require.NoError(t, err)
	require.Len(t, testNotificationOccurrences(t, first, members[0].Id), 1)

	early, cancel := context.WithTimeout(ctx, 100*time.Millisecond)
	defer cancel()
	_, err = second.NotificationOccurrences().RemoveRoomForUser(early, members[0].Id, room.Id, 0)
	require.ErrorIs(t, err, context.DeadlineExceeded)
	startCoreServices(t, second)
	removed, err := second.NotificationOccurrences().RemoveRoomForUser(ctx, members[0].Id, room.Id, 0)
	require.NoError(t, err)
	require.Equal(t, 1, removed)
	require.Empty(t, testNotificationOccurrences(t, first, members[0].Id))
}
