package core

import (
	"context"
	"fmt"
	"testing"

	"github.com/nats-io/nats.go/jetstream"
	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/fieldmaskpb"

	"github.com/chattocorp/chatto/cli/internal/config"
	"github.com/chattocorp/chatto/cli/internal/evtstream"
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

// TestRoleProtectionDoesNotWaitForLaterDeliveries pins that no handler waits
// for the consumer's own progress. All facts share one in-flight delivery, so
// such a wait for a later message can never end.
func TestRoleProtectionDoesNotWaitForLaterDeliveries(t *testing.T) {
	c, _ := newTestCore(t)
	c.config.Owners.Emails = []string{"owner@example.test"}
	blocked, release := make(chan struct{}), make(chan struct{})
	assign := c.notificationMaterializer.assignConfiguredOwnerRole
	c.notificationMaterializer.assignConfiguredOwnerRole = func(ctx context.Context, userID string) error {
		close(blocked)
		select {
		case <-release:
			return assign(ctx, userID)
		case <-ctx.Done():
			return ctx.Err()
		}
	}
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

	verified := make(chan error, 1)
	go func() { verified <- c.AddVerifiedEmailDirectAs(ctx, SystemActorID, owner.Id, "owner@example.test") }()
	select {
	case <-blocked:
	case <-ctx.Done():
		t.Fatal("the worker did not reach the owner assignment")
	}
	// Queue a protection change and a later message behind the held delivery.
	protected := true
	_, err = c.AdminUpdateServerRole(ctx, admin.Id, AdminRoleUpdateInput{Name: "readers", RequiresShieldMode: &protected})
	require.NoError(t, err)
	_, err = c.PostMessage(ctx, KindChannel, room.Id, admin.Id, "later", nil, "", "", nil, false)
	require.NoError(t, err)
	close(release)
	require.NoError(t, <-verified)
	require.NoError(t, c.notificationMaterializer.WaitCurrent(ctx))
}

// TestNotificationReplayChangesNothing covers repeated deliveries of facts of
// every kind. They occur after a crash, and during a rolling upgrade, when
// replicas of two versions process the same facts through different consumers.
func TestNotificationReplayChangesNothing(t *testing.T) {
	c, _ := newTestCore(t)
	c.config.AuthProviders = []config.AuthProviderConfig{{ID: "internet", Type: "atproto"}}
	c.config.Owners.DIDs = []string{"did:web:owner.example"}
	startCoreServices(t, c)
	ctx := testContext(t)
	sender, recipient, privateRoom := invitationNotificationFixture(t, c, ctx)
	require.NoError(t, c.AssignOwnerRole(ctx, sender))
	require.NoError(t, c.LinkExternalIdentity(ctx, "internet", "atproto", "internet", "did:web:owner.example", sender))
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
	_, err = c.CreateServerRole(ctx, SystemActorID, "readers", "Readers", "")
	require.NoError(t, err)
	protected := true
	_, err = c.AdminUpdateServerRole(ctx, sender, AdminRoleUpdateInput{Name: "readers", RequiresShieldMode: &protected})
	require.NoError(t, err)

	before := testNotificationOccurrences(t, c, recipient)
	require.Len(t, before, 3, "invitation, message, and call")
	// Dismissed notifications must not return.
	_, err = c.NotificationOccurrences().Delete(ctx, recipient, before[0].GetId())
	require.NoError(t, err)
	before = testNotificationOccurrences(t, c, recipient)
	require.Len(t, before, 2)
	facts, err := c.EventPublisher.LastSubjectPosition(ctx, evtstream.RBACSubjectFilter())
	require.NoError(t, err)

	replayed := 0
	for _, filter := range notificationWorkerFilterSubjects() {
		page, err := c.EventPublisher.SubjectRecordsAfterPage(ctx, filter, 0, 1000, 8<<20)
		require.NoError(t, err)
		for _, record := range page.Records {
			require.NoError(t, c.notificationMaterializer.processDelivery(ctx, events.DurableDelivery{Subject: record.Subject, Data: record.Data, StreamSequence: record.Sequence}), record.Subject)
			replayed++
		}
	}
	require.Greater(t, replayed, 8)
	after := testNotificationOccurrences(t, c, recipient)
	require.Len(t, after, len(before))
	for i := range before {
		require.True(t, proto.Equal(before[i], after[i]))
	}
	current, err := c.EventPublisher.LastSubjectPosition(ctx, evtstream.RBACSubjectFilter())
	require.NoError(t, err)
	require.Equal(t, facts, current, "a repeated identity fact must not assign the role again")
}
