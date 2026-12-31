package core

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/chattocorp/chatto/cli/internal/evtstream"
	evtv1 "github.com/chattocorp/chatto/cli/internal/pb/chatto/core/evt/v1"
	state "github.com/chattocorp/chatto/cli/internal/pb/chatto/core/runtime_state/v1"
	"github.com/chattocorp/chatto/cli/internal/testutil"
	"github.com/chattocorp/chatto/pkg/events"
	"github.com/nats-io/nats.go/jetstream"
	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/timestamppb"
)

const voteUI = `{"version":1,"root":{"type":"text","text":"vote now"}}`
const resultUI = `{"version":1,"root":{"type":"text","text":"private result"}}`

func TestMessageUIRejectsObsoleteSubmissionMode(t *testing.T) {
	const form = `{"version":1,"root":{"type":"form","id":"f","children":[{"type":"button","label":"Send","action":{"id":"send","submit":"draft"}}]}}`
	c, _, in := setupMessageRetry(t)
	ctx := testContext(t)
	require.NoError(t, c.GrantRoomPermission(ctx, SystemActorID, in.RoomID, RoleEveryone, PermGenUIPublish))
	in.InitialUI = form
	_, err := c.Messages().PostMessage(ctx, in)
	require.ErrorAs(t, err, new(*InvalidArgumentError))
	in.InitialUI = voteUI
	post, err := c.Messages().PostMessage(ctx, in)
	require.NoError(t, err)
	id := post.Event.Id
	pub, err := c.MessageUIPublication(ctx, in.ActorID, in.RoomID, id)
	require.NoError(t, err)
	for _, viewer := range []string{"", in.ActorID} {
		_, err = c.SetMessageUI(ctx, in.ActorID, in.RoomID, id, pub.Revision, []UIChange{{Viewer: viewer, Document: form}})
		require.ErrorAs(t, err, new(*InvalidArgumentError))
	}
	view, err := c.GetMessageUI(ctx, in.ActorID, in.RoomID, id)
	require.NoError(t, err)
	require.Equal(t, voteUI, view.Document)
}

func TestMessageUIAudiences(t *testing.T) {
	c, nc, in := setupMessageRetry(t)
	ctx := testContext(t)
	owner, room := in.ActorID, in.RoomID
	in.InitialUI = voteUI
	_, err := c.Messages().PostMessage(ctx, in)
	require.Error(t, err)
	require.NoError(t, c.GrantRoomPermission(ctx, SystemActorID, room, RoleEveryone, PermGenUIPublish))
	post, err := c.Messages().PostMessage(ctx, in)
	require.NoError(t, err)
	id := post.Event.Id
	require.True(t, c.HasMessageUI(room, id))
	other, err := c.CreateUser(ctx, SystemActorID, "second-voter", "Second", "password123")
	require.NoError(t, err)
	_, err = c.JoinRoom(ctx, other.Id, KindChannel, other.Id, room)
	require.NoError(t, err)
	pub, err := c.MessageUIPublication(ctx, owner, room, id)
	require.NoError(t, err)
	require.True(t, pub.Available)
	get := func(c *ChattoCore, user string) UIView {
		t.Helper()
		v, err := c.GetMessageUI(ctx, user, room, id)
		require.NoError(t, err)
		return v
	}
	initial := get(c, other.Id)
	require.NotEmpty(t, initial.InstanceID)
	require.Equal(t, voteUI, initial.Document)
	_, err = c.MessageUIPublication(ctx, other.Id, room, id)
	require.Error(t, err)
	_, err = c.SetMessageUI(ctx, other.Id, room, id, pub.Revision, []UIChange{{Clear: true}})
	require.Error(t, err)
	tail := func() uint64 {
		seq, err := c.EventPublisher.LastSubjectSeq(ctx, evtstream.RoomAggregate(room).AllEventsFilter())
		require.NoError(t, err)
		return seq
	}
	before := tail()
	next, err := c.SetMessageUI(ctx, owner, room, id, pub.Revision, []UIChange{{Viewer: other.Id, Document: resultUI}})
	require.NoError(t, err)
	require.Equal(t, initial, get(c, owner))
	require.Equal(t, resultUI, get(c, other.Id).Document)
	raw, err := c.storage.runtimeStateKV.Get(ctx, uiKey(room, id))
	require.NoError(t, err)
	require.NotContains(t, string(raw.Value()), "private result")
	require.NotContains(t, string(raw.Value()), other.Id)
	replica, err := NewChattoCore(ctx, nc, c.config)
	require.NoError(t, err)
	startCoreServices(t, replica)
	require.Equal(t, resultUI, get(replica, other.Id).Document)
	require.Equal(t, initial.InstanceID, get(replica, other.Id).InstanceID)
	_, err = replica.SetMessageUI(ctx, owner, room, id, pub.Revision, []UIChange{{Clear: true}})
	require.ErrorIs(t, err, events.ErrConflict)
	cleared, err := c.SetMessageUI(ctx, owner, room, id, next.Revision, []UIChange{{Viewer: other.Id, Clear: true}})
	require.NoError(t, err)
	require.Equal(t, initial, get(c, owner))
	require.NotEqual(t, initial.ID, get(c, other.Id).ID)
	require.Equal(t, voteUI, get(c, other.Id).Document)
	paused, err := c.SetMessageUI(ctx, owner, room, id, cleared.Revision, []UIChange{{Clear: true}})
	require.NoError(t, err)
	retry, err := c.Messages().PostMessage(ctx, in)
	require.NoError(t, err)
	require.Equal(t, id, retry.Event.Id)
	require.Empty(t, get(c, owner).Document)
	_, err = c.SetMessageUI(ctx, owner, room, id, paused.Revision, []UIChange{{Document: voteUI}})
	require.NoError(t, err)
	resumed := get(c, owner)
	require.Equal(t, initial.InstanceID, resumed.InstanceID)
	require.NotEqual(t, initial.ID, resumed.ID)
	require.Equal(t, before, tail())
	in.InitialUI = resultUI
	_, err = c.Messages().PostMessage(ctx, in)
	require.ErrorIs(t, err, ErrMessageIdempotencyConflict)
	require.NoError(t, c.DeleteMessageUI(ctx, owner, room, id))
	in.InitialUI = voteUI
	_, err = c.Messages().PostMessage(ctx, in)
	require.NoError(t, err)
	require.False(t, c.HasMessageUI(room, id))
	require.Eventually(t, func() bool { return !replica.HasMessageUI(room, id) }, time.Second, time.Millisecond)
	require.NoError(t, replica.messageUI.resynchronize(ctx))
	require.False(t, replica.HasMessageUI(room, id))
	_, err = replica.SetMessageUI(ctx, owner, room, id, cleared.Revision, []UIChange{{Document: voteUI}})
	require.ErrorIs(t, err, events.ErrConflict)
	_, err = c.SetMessageUI(ctx, owner, room, id, "", []UIChange{{Document: voteUI}})
	require.NoError(t, err)
	reattached := get(c, owner)
	require.NotEmpty(t, reattached.InstanceID)
	require.NotEqual(t, initial.InstanceID, reattached.InstanceID)
	require.Eventually(t, func() bool { return replica.HasMessageUI(room, id) }, time.Second, time.Millisecond)
	require.Equal(t, before, tail())
}

func TestMessageUILateAttachment(t *testing.T) {
	c, _, in := setupMessageRetry(t)
	ctx := testContext(t)
	require.NoError(t, c.GrantRoomPermission(ctx, SystemActorID, in.RoomID, RoleEveryone, PermGenUIPublish))
	// Commit a real post older than the edit window, including its encrypted body.
	id, bodyID := NewEventID(), NewEventID()
	at := timestamppb.New(time.Now().Add(-MessageEditWindow - time.Hour))
	body := &evtv1.MessageBody{CreatedAt: at, AuthorId: in.ActorID}
	require.NoError(t, c.encryptMessageContent(ctx, body, in.RoomID, id, id, bodyID, in.Body, nil))
	bodyEvent := newEvent(in.ActorID, &evtv1.Event{Id: bodyID, CreatedAt: at, Event: &evtv1.Event_MessageBody{MessageBody: &evtv1.MessageBodyEvent{RoomId: in.RoomID, EventId: id, Body: body}}})
	post := newEvent(in.ActorID, &evtv1.Event{Id: id, CreatedAt: at, Event: &evtv1.Event_MessagePosted{MessagePosted: &evtv1.MessagePostedEvent{RoomId: in.RoomID}}})
	_, err := c.appendMessageWithOptionalThreadCreated(ctx, evtstream.RoomAggregate(in.RoomID), bodyEvent, post, nil, "", false, nil, nil, nil, nil, nil)
	require.NoError(t, err)
	require.NoError(t, c.roomModel.waitForContentCurrent(ctx))
	_, _, err = c.Messages().UpdateMessage(ctx, MessageUpdateInput{ActorID: in.ActorID, RoomID: in.RoomID, EventID: id, Body: new("edited")})
	require.ErrorIs(t, err, ErrEditWindowExpired)
	set := func(doc string) (UIPublication, error) {
		return c.SetMessageUI(ctx, in.ActorID, in.RoomID, id, "", []UIChange{{Document: doc}})
	}
	_, err = set("{}")
	require.Error(t, err)
	require.False(t, c.HasMessageUI(in.RoomID, id))
	p, err := set(voteUI)
	require.NoError(t, err)
	require.True(t, p.Available)
	require.True(t, c.HasMessageUI(in.RoomID, id))
	_, err = set(resultUI)
	require.ErrorIs(t, err, events.ErrConflict)
	require.NoError(t, c.storage.runtimeStateKV.Delete(ctx, uiKey(in.RoomID, id)))
	v, err := c.GetMessageUI(ctx, in.ActorID, in.RoomID, id)
	require.ErrorIs(t, err, ErrMessageNotFound)
	_, err = set(resultUI)
	require.NoError(t, err)
	require.NoError(t, c.DenyRoomPermission(ctx, SystemActorID, in.RoomID, RoleEveryone, PermGenUIPublish))
	v, err = c.GetMessageUI(ctx, in.ActorID, in.RoomID, id)
	require.NoError(t, err)
	require.Empty(t, v.Document)
}

func TestMessageUINoticesAndDeletion(t *testing.T) {
	f := newTypingFanoutFixture(t, 2, 1)
	ctx := testContext(t)
	c := f.core
	require.NoError(t, c.GrantRoomPermission(ctx, SystemActorID, f.room, RoleEveryone, PermGenUIPublish))
	msg, err := c.Messages().PostMessage(ctx, MessagePostInput{ActorID: f.author, RoomID: f.room, Body: "poll"})
	require.NoError(t, err)
	id := msg.Event.Id
	require.False(t, c.uiObsolete(f.room, id))
	require.False(t, c.uiObsolete(f.room, "unknown-message"))
	pub, err := c.SetMessageUI(ctx, f.author, f.room, id, "", []UIChange{{Viewer: f.viewers[0], Document: resultUI}})
	require.NoError(t, err)
	marker, err := c.Messages().PostMessage(ctx, MessagePostInput{ActorID: f.author, RoomID: f.room, Body: "shared marker", InitialUI: voteUI})
	require.NoError(t, err)
	next, err := c.SetMessageUI(ctx, f.author, f.room, id, pub.Revision, []UIChange{{Viewer: f.viewers[0], Document: resultUI}})
	require.NoError(t, err)
	pub = next
	// A different ID distinguishes the shared marker from a leaked private notice.
	for i, stream := range f.streams[:2] {
		count := 0
		for count < 3-i {
			select {
			case event := <-stream:
				require.NotNil(t, event)
				if n := event.PubSubEvent().GetMessageUiChanged(); n != nil {
					switch count {
					case 0:
						require.Equal(t, id, n.MessageEventId)
						require.True(t, n.GetPresenceChanged())
					case 1:
						require.Equal(t, marker.Event.Id, n.MessageEventId)
					case 2:
						require.Equal(t, id, n.MessageEventId)
						require.False(t, n.PresenceChanged)
					}
					count++
				}
			case <-time.After(5 * time.Second):
				t.Fatal("missing UI invalidation")
			}
		}
	}
	require.NoError(t, c.LeaveRoom(ctx, f.viewers[0], KindChannel, f.viewers[0], f.room))
	_, err = c.GetMessageUI(ctx, f.viewers[0], f.room, id)
	require.Error(t, err)
	_, err = c.SetMessageUI(ctx, f.author, f.room, id, pub.Revision, []UIChange{{Viewer: f.viewers[0], Clear: true}})
	require.NoError(t, err)
	require.NoError(t, c.Messages().DeleteMessage(ctx, MessageDeleteInput{ActorID: f.author, RoomID: f.room, EventID: id}))
	_, err = c.GetMessageUI(ctx, f.viewers[0], f.room, id)
	require.Error(t, err)
	require.NoError(t, c.cleanUI(ctx, c.messageUI.snapshot()))
	_, err = c.storage.runtimeStateKV.Get(ctx, uiKey(f.room, id))
	require.ErrorIs(t, err, jetstream.ErrKeyNotFound)
}

func TestMessageUIConcurrentWritersAndRecovery(t *testing.T) {
	c, nc, in := setupMessageRetry(t)
	ctx := testContext(t)
	require.NoError(t, c.GrantRoomPermission(ctx, SystemActorID, in.RoomID, RoleEveryone, PermGenUIPublish))
	in.InitialUI = voteUI
	msg, err := c.Messages().PostMessage(ctx, in)
	require.NoError(t, err)
	id := msg.Event.Id
	replica, err := NewChattoCore(ctx, nc, c.config)
	require.NoError(t, err)
	startCoreServices(t, replica)
	publication := func() UIPublication {
		p, err := c.MessageUIPublication(ctx, in.ActorID, in.RoomID, id)
		require.NoError(t, err)
		return p
	}
	p := publication()
	results := make(chan error, 2)
	start := make(chan struct{})
	for i, server := range []*ChattoCore{c, replica} {
		go func() {
			<-start
			_, err := server.SetMessageUI(ctx, in.ActorID, in.RoomID, id, p.Revision, []UIChange{{Document: []string{voteUI, resultUI}[i]}})
			results <- err
		}()
	}
	close(start)
	first, second := <-results, <-results
	if first != nil {
		first, second = second, first
	}
	require.NoError(t, first)
	require.ErrorIs(t, second, events.ErrConflict)
	current := publication()
	original, err := c.GetMessageUI(ctx, in.ActorID, in.RoomID, id)
	require.NoError(t, err)
	_, err = c.storage.runtimeStateKV.Put(ctx, uiKey(in.RoomID, id), []byte("unreadable"))
	require.NoError(t, err)
	broken := publication()
	require.False(t, broken.Available)
	require.NotEmpty(t, broken.Revision)
	_, err = c.SetMessageUI(ctx, in.ActorID, in.RoomID, id, current.Revision, []UIChange{{Clear: true}})
	require.ErrorIs(t, err, events.ErrConflict)
	_, err = c.SetMessageUI(ctx, in.ActorID, in.RoomID, id, broken.Revision, []UIChange{{Document: voteUI}})
	require.NoError(t, err)
	require.True(t, publication().Available)
	recovered, err := c.GetMessageUI(ctx, in.ActorID, in.RoomID, id)
	require.NoError(t, err)
	require.NotEmpty(t, recovered.InstanceID)
	require.NotEqual(t, original.InstanceID, recovered.InstanceID)
	in.IdempotencyKey = ""
	next, err := c.Messages().PostMessage(ctx, in)
	require.NoError(t, err)
	item, err := c.storage.runtimeStateKV.Get(ctx, uiKey(in.RoomID, id))
	require.NoError(t, err)
	// A well-formed record with a different authenticated context must not
	// become an available but empty snapshot.
	other, err := c.storage.runtimeStateKV.Get(ctx, uiKey(in.RoomID, next.Event.Id))
	require.NoError(t, err)
	_, err = c.storage.runtimeStateKV.Put(ctx, uiKey(in.RoomID, id), other.Value())
	require.NoError(t, err)
	broken = publication()
	require.False(t, broken.Available)
	require.NotEmpty(t, broken.Revision)

	var envelope state.MessageUIEnvelope
	require.NoError(t, proto.Unmarshal(item.Value(), &envelope))
	envelope.Nonce = []byte{1}
	damaged, err := proto.Marshal(&envelope)
	require.NoError(t, err)
	_, err = c.storage.runtimeStateKV.Put(ctx, uiKey(in.RoomID, id), damaged)
	require.NoError(t, err)
	views, err := c.BatchGetMessageUIs(ctx, in.ActorID, in.RoomID, []string{id, next.Event.Id})
	require.NoError(t, err)
	require.Len(t, views, 2)
	require.Empty(t, views[0].Document)
	require.Equal(t, voteUI, views[1].Document)
	broken = publication()
	require.False(t, broken.Available)
	require.NotEmpty(t, broken.Revision)
	_, err = c.ArchiveRoom(ctx, SystemActorID, KindChannel, in.RoomID)
	require.NoError(t, err)
	require.ErrorIs(t, c.DeleteMessageUI(ctx, in.ActorID, in.RoomID, id), ErrRoomArchived)
}

func TestMessageUIBotDelegation(t *testing.T) {
	c, _, in := setupMessageRetry(t)
	ctx := testContext(t)
	allowBotCreation(t, ctx, c, in.ActorID)
	bot, err := c.CreateBot(ctx, in.ActorID, "poll_bot", "Poll Bot")
	require.NoError(t, err)
	id := bot.User.Id
	require.NoError(t, c.GrantUserRoomPermission(ctx, SystemActorID, in.RoomID, in.ActorID, PermGenUIPublish))
	require.Error(t, c.requireUIPublisher(ctx, id, KindChannel, in.RoomID))
	require.NoError(t, c.GrantUserRoomPermission(ctx, SystemActorID, in.RoomID, id, PermGenUIPublish))
	require.NoError(t, c.requireUIPublisher(ctx, id, KindChannel, in.RoomID))
	require.NoError(t, c.DenyUserRoomPermission(ctx, SystemActorID, in.RoomID, in.ActorID, PermGenUIPublish))
	require.Error(t, c.requireUIPublisher(ctx, id, KindChannel, in.RoomID))
}

func TestMessageUIOnAttachmentOnlyPost(t *testing.T) {
	c, _, in := setupMessageRetry(t)
	ctx := testContext(t)
	require.NoError(t, c.GrantRoomPermission(ctx, SystemActorID, in.RoomID, RoleEveryone, PermGenUIPublish))
	asset := uploadRoomAttachment(t, c, ctx, in.ActorID, in.RoomID, "poll.png")
	in.Body = ""
	in.AttachmentAssetIDs = []string{asset.Id}
	post, err := c.Messages().PostMessage(ctx, in)
	require.NoError(t, err)
	pub, err := c.SetMessageUI(ctx, in.ActorID, in.RoomID, post.Event.Id, "", []UIChange{{Document: voteUI}})
	require.NoError(t, err)
	require.True(t, pub.Available)
}

func TestMessageUIReattachmentAndEmptyBody(t *testing.T) {
	c, _, in := setupMessageRetry(t)
	ctx := testContext(t)
	require.NoError(t, c.GrantRoomPermission(ctx, SystemActorID, in.RoomID, RoleEveryone, PermGenUIPublish))
	post, err := c.Messages().PostMessage(ctx, in)
	require.NoError(t, err)
	id := post.Event.Id
	_, err = c.SetMessageUI(ctx, in.ActorID, in.RoomID, id, "", []UIChange{{Clear: true}})
	require.Error(t, err)
	require.False(t, c.HasMessageUI(in.RoomID, id))
	_, err = c.SetMessageUI(ctx, in.ActorID, in.RoomID, id, "", []UIChange{{Document: voteUI}})
	require.NoError(t, err)
	edit := func() error {
		_, _, err := c.Messages().UpdateMessage(ctx, MessageUpdateInput{ActorID: in.ActorID, RoomID: in.RoomID, EventID: id, Body: new("")})
		return err
	}
	require.NoError(t, edit())
	require.NoError(t, c.DeleteMessageUI(ctx, in.ActorID, in.RoomID, id))
	require.NoError(t, edit())
	_, err = c.SetMessageUI(ctx, in.ActorID, in.RoomID, id, "", []UIChange{{Document: resultUI}})
	require.NoError(t, err)
}

func TestMessageUIModeratorRemoval(t *testing.T) {
	f := newTypingFanoutFixture(t, 2, 0)
	ctx := testContext(t)
	c, mod := f.core, f.viewers[0]
	require.NoError(t, c.GrantUserRoomPermission(ctx, SystemActorID, f.room, f.author, PermGenUIPublish))
	post, err := c.Messages().PostMessage(ctx, MessagePostInput{ActorID: f.author, RoomID: f.room, InitialUI: voteUI})
	require.NoError(t, err)
	id := post.Event.Id
	pub, err := c.MessageUIPublication(ctx, f.author, f.room, id)
	require.NoError(t, err)
	require.NoError(t, c.GrantUserRoomPermission(ctx, SystemActorID, f.room, mod, PermMessageManage))
	require.NoError(t, c.DeleteMessageUI(ctx, mod, f.room, id))
	nextEvent(t, f.streams[1], func(e EventEnvelope) bool {
		notice := e.PubSubEvent().GetMessageUiChanged()
		return e.PubSubEvent().GetActorId() == mod && notice != nil && notice.MessageEventId == id && notice.GetPresenceChanged()
	})
	_, err = c.MessageUIPublication(ctx, f.author, f.room, id)
	require.ErrorIs(t, err, ErrMessageNotFound)
	_, err = c.SetMessageUI(ctx, f.author, f.room, id, pub.Revision, []UIChange{{Document: resultUI}})
	require.ErrorIs(t, err, events.ErrConflict)
	require.False(t, c.HasMessageUI(f.room, id))
}

type interruptedUIWatch struct {
	jetstream.KeyValue
	attempts int
	failed   chan struct{}
}

func (kv *interruptedUIWatch) WatchFiltered(ctx context.Context, filters []string, options ...jetstream.WatchOpt) (jetstream.KeyWatcher, error) {
	kv.attempts++
	if kv.attempts == 2 {
		close(kv.failed)
		return nil, errors.New("connection lost during resync")
	}
	return kv.KeyValue.WatchFiltered(ctx, filters, options...)
}

func TestMessageUIIndexRetriesRecovery(t *testing.T) {
	ctx := testContext(t)
	kv := &interruptedUIWatch{KeyValue: newRuntimeStateTestKV(t), failed: make(chan struct{})}
	_, err := kv.Put(ctx, uiKey("room", "post"), []byte("encrypted"))
	require.NoError(t, err)
	i := newMessageUIIndex(kv)
	testutil.StartService(t, "UI index", i.run, i.waitReady)
	c := &ChattoCore{messageUI: i}
	require.True(t, c.HasMessageUI("room", "post"))
	done := make(chan error, 1)
	go func() { done <- i.resynchronize(ctx) }()
	select {
	case <-kv.failed:
	case <-time.After(5 * time.Second):
		t.Fatal("no replacement watch")
	}
	require.True(t, c.HasMessageUI("room", "post"))
	require.NoError(t, <-done)
	require.True(t, c.HasMessageUI("room", "post"))
}

func TestMessageUICleanupUsesOnlyIndexedRevisions(t *testing.T) {
	// Start only the index and its projection so the boot pass cannot
	// remove test keys before we simulate the concurrent replacement.
	c, _ := newTestCore(t)
	startTestProjector(t, c.roomModel.directory.Projector())
	testutil.StartService(t, "message UI", c.messageUI.run, c.messageUI.waitReady)
	ctx := testContext(t)
	kv := c.storage.runtimeStateKV
	key := uiKey("missing-room", "replaced")
	other := uiKey("missing-room", "obsolete")
	future := uiPrefix + "v2.room.id"
	for _, k := range []string{key, other, future} {
		rev, err := kv.Put(ctx, k, []byte("original"))
		require.NoError(t, err)
		require.NoError(t, c.messageUI.wait(ctx, rev))
	}
	snapshot := c.messageUI.snapshot()
	require.Contains(t, snapshot, future)
	rev, err := kv.Put(ctx, key, []byte("replacement"))
	require.NoError(t, err)
	require.NoError(t, c.messageUI.wait(ctx, rev))
	require.NoError(t, c.cleanUI(ctx, snapshot))
	entry, err := kv.Get(ctx, key)
	require.NoError(t, err)
	require.Equal(t, rev, entry.Revision())
	_, err = kv.Get(ctx, other)
	require.ErrorIs(t, err, jetstream.ErrKeyNotFound)
	_, err = kv.Get(ctx, future)
	require.NoError(t, err)
}

func TestMessageUICleanupEmptyIndexNeedsNoBrokerRequests(t *testing.T) {
	c, nc := newTestCore(t)
	before := nc.Stats().OutMsgs
	require.NoError(t, c.cleanUI(testContext(t), c.messageUI.snapshot()))
	require.Equal(t, before, nc.Stats().OutMsgs)
}
