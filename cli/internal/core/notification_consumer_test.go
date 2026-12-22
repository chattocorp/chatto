package core

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/nats-io/nats-server/v2/server"
	"github.com/nats-io/nats.go"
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

// TestRetiredConsumersStartWithPendingRareFacts pins the start of a
// replacement when a consumer with rare facts has pending work. Its
// acknowledgement floor is far behind the stream tail, or zero when it never
// acknowledged a fact. The replacement must not read the facts between again.
// The broker reports other values for a new consumer after a restart, so the
// test covers both.
func TestRetiredConsumersStartWithPendingRareFacts(t *testing.T) {
	ctx := testContext(t)
	options := &server.Options{JetStream: true, DontListen: true, StoreDir: testutil.StoreDir(t), NoSigs: true}
	start := func() (*server.Server, *nats.Conn, jetstream.JetStream) {
		ns, err := server.NewServer(options)
		require.NoError(t, err)
		ns.Start()
		require.True(t, ns.ReadyForConnections(5*time.Second))
		nc, err := nats.Connect(nats.DefaultURL, nats.InProcessServer(ns))
		require.NoError(t, err)
		js, err := jetstream.New(nc)
		require.NoError(t, err)
		return ns, nc, js
	}
	stop := func(ns *server.Server, nc *nats.Conn) {
		nc.Close()
		ns.Shutdown()
		ns.WaitForShutdown()
	}

	ns, nc, js := start()
	stream, err := js.CreateStream(ctx, jetstream.StreamConfig{Name: "RARE", Subjects: []string{"evt.>"}, AllowDirect: true})
	require.NoError(t, err)
	publish := func(subject string, count int) {
		for range count {
			_, err := js.Publish(ctx, subject, nil)
			require.NoError(t, err)
		}
	}
	consumer := func(name string, filters ...string) jetstream.Consumer {
		config, err := evtstream.EffectConsumerConfig{
			Name: name, FilterSubjects: filters, AckWait: time.Minute, MaxAckPending: 1, DeliverPolicy: jetstream.DeliverNewPolicy,
		}.ConsumerConfig()
		require.NoError(t, err)
		c, err := stream.CreateConsumer(ctx, config)
		require.NoError(t, err)
		return c
	}

	publish("evt.call.a", 1) // 1: before every consumer
	publish("evt.message", 9)
	consumer("never-delivered", "evt.call.*", "evt.invite.*")
	held := consumer("first-delivery-held", "evt.call.*")
	acked := consumer("acknowledged-once", "evt.other", "evt.call.*")
	consumer("idle", "evt.none")
	publish("evt.other", 1) // 11
	msg, err := acked.Next()
	require.NoError(t, err)
	require.NoError(t, msg.DoubleAck(ctx))
	publish("evt.message", 9)
	publish("evt.call.a", 1) // 21
	publish("evt.message", 4)
	_, err = held.Next()
	require.NoError(t, err)

	check := func() {
		t.Helper()
		for name, want := range map[string]uint64{
			"never-delivered": 21, "first-delivery-held": 21, "acknowledged-once": 21, "idle": 26,
		} {
			got, found, err := retiredConsumersStart(ctx, js, stream, []string{"missing", name})
			require.NoError(t, err)
			require.True(t, found)
			require.Equal(t, want, got, name)
		}
		got, _, err := retiredConsumersStart(ctx, js, stream, []string{"idle", "acknowledged-once"})
		require.NoError(t, err)
		require.EqualValues(t, 21, got)
	}
	check()
	stop(ns, nc)
	ns, nc, js = start()
	t.Cleanup(func() { stop(ns, nc) })
	stream, err = js.Stream(ctx, "RARE")
	require.NoError(t, err)
	check()
}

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

	// A new server must not derive notifications from history.
	consumer, err := ensureNotificationConsumer(ctx, js, stream)
	require.NoError(t, err)
	require.Equal(t, jetstream.DeliverNewPolicy, consumer.CachedInfo().Config.DeliverPolicy)

	// An upgraded server continues after the retired consumers.
	require.NoError(t, stream.DeleteConsumer(ctx, notificationWorkerConsumerName))
	for _, name := range retiredNotificationConsumerNames {
		_, err = stream.CreateConsumer(ctx, jetstream.ConsumerConfig{Durable: name, FilterSubject: "evt.none", AckPolicy: jetstream.AckExplicitPolicy, DeliverPolicy: jetstream.DeliverNewPolicy})
		require.NoError(t, err)
	}
	for range 2 { // The second call returns the existing consumer.
		consumer, err = ensureNotificationConsumer(ctx, js, stream)
		require.NoError(t, err)
		require.Equal(t, jetstream.DeliverByStartSequencePolicy, consumer.CachedInfo().Config.DeliverPolicy)
		require.EqualValues(t, 4, consumer.CachedInfo().Config.OptStartSeq)
	}

	// A filter change needs a new consumer generation.
	config := consumer.CachedInfo().Config
	config.FilterSubjects = config.FilterSubjects[1:]
	_, err = stream.UpdateConsumer(ctx, config)
	require.NoError(t, err)
	_, err = ensureNotificationConsumer(ctx, js, stream)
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

// TestNotificationReplayChangesNothing covers the overlap after a migration:
// the replacement consumer delivers facts of every kind again that a retired
// consumer had handled.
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
