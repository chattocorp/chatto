package core

import (
	"context"
	"testing"
	"time"

	"github.com/chattocorp/chatto/cli/internal/evtstream"
	pub "github.com/chattocorp/chatto/cli/internal/pb/chatto/core/pubsub/v1"
	rt "github.com/chattocorp/chatto/cli/internal/pb/chatto/realtime/v1"
	"github.com/google/uuid"
	"github.com/nats-io/nats.go"
	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/proto"
)

const buttonUI = `{"version":1,"root":{"type":"stack","children":[{"type":"button","label":"Pizza","action":{"id":"vote","data":{"option": "pizza", "n":1.0}}},{"type":"button","label":"Closed","disabled":true,"action":{"id":"closed"}}]}}`

func TestMessageUIInteractionFanout(t *testing.T) {
	f := newTypingFanoutFixture(t, 2, 0)
	ctx := testContext(t)
	c, author, actor := f.core, f.author, f.viewers[0]
	require.NoError(t, c.GrantRoomPermission(ctx, SystemActorID, f.room, RoleEveryone, PermGenUIPublish))
	post, err := c.Messages().PostMessage(ctx, MessagePostInput{ActorID: author, RoomID: f.room, Body: "poll", InitialUI: voteUI})
	require.NoError(t, err)
	id := post.Event.Id
	p, err := c.MessageUIPublication(ctx, author, f.room, id)
	require.NoError(t, err)
	p, err = c.SetMessageUI(ctx, author, f.room, id, p.Revision, []UIChange{{Viewer: actor, Document: buttonUI}})
	require.NoError(t, err)
	view, err := c.GetMessageUI(ctx, actor, f.room, id)
	require.NoError(t, err)
	a, err := c.StreamMyEventsWithOptions(ctx, author, StreamMyEventsOptions{})
	require.NoError(t, err)
	b, err := c.StreamMyEventsWithOptions(ctx, author, StreamMyEventsOptions{})
	require.NoError(t, err)
	replica, err := NewChattoCore(ctx, f.nc, c.config)
	require.NoError(t, err)
	startCoreServices(t, replica)
	input := UIActionInput{RoomID: f.room, EventID: id, ViewID: view.ID, ActionID: "vote", IdempotencyKey: uuid.NewString()}
	tail := func() uint64 {
		seq, err := c.EventPublisher.LastSubjectSeq(ctx, evtstream.RoomAggregate(f.room).AllEventsFilter())
		require.NoError(t, err)
		return seq
	}
	before := tail()
	_, err = c.SubmitMessageUIAction(ctx, f.viewers[1], input)
	require.ErrorIs(t, err, ErrUIActionUnavailable)
	for _, bad := range []string{"closed", "invented"} {
		changed := input
		changed.ActionID = bad
		_, err = c.SubmitMessageUIAction(ctx, actor, changed)
		require.ErrorIs(t, err, ErrUIActionUnavailable)
	}
	interaction, err := replica.SubmitMessageUIAction(ctx, actor, input)
	require.NoError(t, err)
	require.NotEmpty(t, interaction)
	var event *pub.PubSubEvent
	for _, stream := range []<-chan EventEnvelope{a, b} {
		nextEvent(t, stream, func(e EventEnvelope) bool {
			event = e.PubSubEvent()
			return event.GetMessageUiInteractionRequested() != nil
		})
		click := event.GetMessageUiInteractionRequested()
		require.Equal(t, actor, event.ActorId)
		require.Equal(t, interaction, click.InteractionId)
		require.Equal(t, buttonUI, click.Document.Json)
		require.Equal(t, `{"option": "pizza", "n":1.0}`, click.GetDataJson())
		require.Equal(t, id, click.MessageEventId)
		require.Equal(t, view.ID, click.ViewId)
		require.Equal(t, input.ActionID, click.ActionId)
	}
	retry, err := c.SubmitMessageUIAction(ctx, actor, input)
	require.NoError(t, err)
	require.Equal(t, interaction, retry)
	input.IdempotencyKey = uuid.NewString()
	another, err := c.SubmitMessageUIAction(ctx, actor, input)
	require.NoError(t, err)
	require.NotEqual(t, interaction, another)
	require.Equal(t, before, tail())
	marker := f.publishTyping(t, author)
	for _, stream := range f.streams {
		nextEvent(t, stream, func(e EventEnvelope) bool {
			require.Nil(t, e.PubSubEvent().GetMessageUiInteractionRequested())
			return e.ID() == marker
		})
	}
	// A valid accepted click retains its context even after a replacement.
	_, err = c.SetMessageUI(ctx, author, f.room, id, p.Revision, []UIChange{{Viewer: actor, Clear: true}})
	require.NoError(t, err)
	_, err = c.SubmitMessageUIAction(ctx, actor, input)
	require.ErrorIs(t, err, ErrUIActionUnavailable)
	deliver := func(target string) bool {
		subject, err := userPubSubEventPublication(target, event).subject()
		require.NoError(t, err)
		_, ok := c.filterPubSubEvent(ctx, target, map[string]struct{}{f.room: {}}, &nats.Msg{Subject: subject}, event)
		return ok
	}
	require.True(t, deliver(author))
	require.False(t, deliver(f.viewers[1]))
	require.NoError(t, c.DenyUserRoomPermission(ctx, SystemActorID, f.room, author, PermGenUIPublish))
	require.False(t, deliver(author))
	require.NoError(t, c.GrantUserRoomPermission(ctx, SystemActorID, f.room, author, PermGenUIPublish))
	require.True(t, deliver(author))
	require.NoError(t, c.LeaveRoom(ctx, actor, KindChannel, actor, f.room))
	require.False(t, deliver(author))
	_, err = c.SubmitMessageUIAction(ctx, actor, input)
	require.Error(t, err)
}

func TestMessageUIInteractionEchoAndArchive(t *testing.T) {
	c, _, in := setupMessageRetry(t)
	ctx := testContext(t)
	require.NoError(t, c.GrantRoomPermission(ctx, SystemActorID, in.RoomID, RoleEveryone, PermGenUIPublish))
	root, err := c.Messages().PostMessage(ctx, in)
	require.NoError(t, err)
	in.IdempotencyKey = ""
	in.ThreadRootEventID = root.Event.Id
	in.AlsoSendToChannel = true
	in.InitialUI = buttonUI
	reply, err := c.Messages().PostMessage(ctx, in)
	require.NoError(t, err)
	id := reply.Event.Id
	echo, ok := c.roomModel.channelEchoEventID(id)
	require.True(t, ok)
	v, err := c.GetMessageUI(ctx, in.ActorID, in.RoomID, echo)
	require.NoError(t, err)
	input := UIActionInput{RoomID: in.RoomID, EventID: echo, ViewID: v.ID, ActionID: "vote", IdempotencyKey: uuid.NewString()}
	_, err = c.submitMessageUIAction(ctx, in.ActorID, input, func(context.Context, string, *pub.PubSubEvent) error { return nats.ErrConnectionClosed })
	require.ErrorIs(t, err, ErrUIActionDelivery)
	first, err := c.SubmitMessageUIAction(ctx, in.ActorID, input)
	require.NoError(t, err)
	input.EventID = id
	second, err := c.SubmitMessageUIAction(ctx, in.ActorID, input)
	require.NoError(t, err)
	require.Equal(t, first, second)
	var accepted *pub.PubSubEvent
	_, err = c.submitMessageUIAction(ctx, in.ActorID, input, func(_ context.Context, _ string, e *pub.PubSubEvent) error { accepted = e; return nil })
	require.NoError(t, err)
	_, err = c.ArchiveRoom(ctx, SystemActorID, KindChannel, in.RoomID)
	require.NoError(t, err)
	_, err = c.SubmitMessageUIAction(ctx, in.ActorID, input)
	require.ErrorIs(t, err, ErrRoomArchived)
	delivery := pubSubDelivery{event: accepted, targetUserID: in.ActorID}
	require.False(t, c.myEventsModel.prepareUIChange(ctx, &delivery))
}

func TestMessageUIHubSkipsAbsentAudience(t *testing.T) {
	// No core is installed. Any attempt to load content or wait would panic.
	h := MyEventsHub{model: &MyEventsModel{}}
	for _, event := range []*pub.PubSubEvent{
		{Event: &pub.PubSubEvent_MessageUiChanged{MessageUiChanged: &rt.MessageUIChangedEvent{RoomId: "R"}}},
		{Event: &pub.PubSubEvent_MessageUiInteractionRequested{MessageUiInteractionRequested: &rt.MessageUIInteractionRequestedEvent{RoomId: "R"}}},
	} {
		subject, err := userPubSubEventPublication("U", event).subject()
		require.NoError(t, err)
		data, err := proto.Marshal(event)
		require.NoError(t, err)
		require.False(t, h.handlePubSub(t.Context(), &nats.Msg{Subject: subject, Data: data}))
	}
}

func TestMessageUIActionLimits(t *testing.T) {
	f := newTypingFanoutFixture(t, 5, 0)
	ctx := testContext(t)
	c := f.core
	require.NoError(t, c.GrantRoomPermission(ctx, SystemActorID, f.room, RoleEveryone, PermGenUIPublish))
	post, err := c.Messages().PostMessage(ctx, MessagePostInput{ActorID: f.author, RoomID: f.room, Body: "poll", InitialUI: buttonUI})
	require.NoError(t, err)
	view, err := c.GetMessageUI(ctx, f.author, f.room, post.Event.Id)
	require.NoError(t, err)
	fixed := time.Now()
	c.rateLimiter = newRateLimiter(c.storage.memoryCacheKV, func() time.Time { return fixed })
	click := func(actor string) error {
		_, err := c.SubmitMessageUIAction(ctx, actor, UIActionInput{RoomID: f.room, EventID: view.EventID, ViewID: view.ID, ActionID: "vote", IdempotencyKey: uuid.NewString()})
		return err
	}
	for range 12 {
		require.NoError(t, click(f.viewers[0]))
	}
	var limited *RateLimitedError
	require.ErrorAs(t, click(f.viewers[0]), &limited)
	for i := range 28 {
		require.NoError(t, click(f.viewers[1+i%3]))
	}
	// This actor has a fresh allowance. Only the recipient limit is exhausted.
	require.ErrorAs(t, click(f.viewers[4]), &limited)
}
