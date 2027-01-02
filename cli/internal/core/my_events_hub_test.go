package core

import (
	"context"
	"errors"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/chattocorp/chatto/cli/internal/authctx"
	"github.com/chattocorp/chatto/cli/internal/evtstream"
	configv1 "github.com/chattocorp/chatto/cli/internal/pb/chatto/config/v1"
	evtv1 "github.com/chattocorp/chatto/cli/internal/pb/chatto/core/evt/v1"
	pubsubv1 "github.com/chattocorp/chatto/cli/internal/pb/chatto/core/pubsub/v1"
	realtimev1 "github.com/chattocorp/chatto/cli/internal/pb/chatto/realtime/v1"
	"github.com/chattocorp/chatto/cli/internal/testutil"
	"github.com/nats-io/nats-server/v2/server"
	"github.com/nats-io/nats.go"
	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/encoding/protowire"
	"google.golang.org/protobuf/proto"
)

func TestMyEventsHubPrefiltersMessageBodiesBeforeDecode(t *testing.T) {
	core := &ChattoCore{logger: testCoreLogger()}
	model := NewMyEventsModel(core)
	msg := &nats.Msg{
		Subject: evtstream.LiveSubjectRoot + evtstream.AggregateRoom + ".room-1." + evtstream.EventMessageBody,
		Data:    []byte("not a protobuf event"),
	}

	if discontinuity := model.hub.handleLiveEVT(context.Background(), msg); discontinuity {
		t.Fatal("private message body caused a delivery discontinuity")
	}
	if got := model.hub.decoded.Load(); got != 0 {
		t.Fatalf("decoded events = %d, want 0", got)
	}
	if got := model.hub.prefiltered.Load(); got != 1 {
		t.Fatalf("prefiltered events = %d, want 1", got)
	}
}

func TestMyEventsHubResetsForUnknownFutureRoomEvent(t *testing.T) {
	core := &ChattoCore{logger: testCoreLogger()}
	hub := NewMyEventsModel(core).hub
	data := protowire.AppendTag(nil, 19_999, protowire.BytesType)
	data = protowire.AppendBytes(data, nil)
	msg := &nats.Msg{
		Subject: evtstream.LiveSubjectRoot + evtstream.AggregateRoom + ".room-1.future_room_fact",
		Header:  nats.Header{nats.JSSequence: []string{"42"}},
		Data:    data,
	}

	if discontinuity := hub.handleLiveEVT(context.Background(), msg); !discontinuity {
		t.Fatal("unknown future room event did not require a snapshot")
	}
	if got := hub.decoded.Load(); got != 1 {
		t.Fatalf("decoded events = %d, want unknown event classification after decode", got)
	}
}

func TestMyEventsHubDiscardsKnownPrivateUserEventAfterValidation(t *testing.T) {
	core := &ChattoCore{logger: testCoreLogger()}
	hub := NewMyEventsModel(core).hub
	event := &evtv1.Event{
		Event: &evtv1.Event_UserPasswordHashChanged{
			UserPasswordHashChanged: &evtv1.UserPasswordHashChangedEvent{},
		},
	}
	data, err := proto.Marshal(event)
	if err != nil {
		t.Fatalf("marshal private user event: %v", err)
	}
	msg := &nats.Msg{
		Subject: evtstream.LiveSubjectRoot + evtstream.AggregateUser + ".user-1." + evtstream.EventUserPasswordHashChanged,
		Header:  nats.Header{nats.JSSequence: []string{"42"}},
		Data:    data,
	}

	if discontinuity := hub.handleLiveEVT(context.Background(), msg); discontinuity {
		t.Fatal("known private user event caused a delivery discontinuity")
	}
	if got := hub.decoded.Load(); got != 1 {
		t.Fatalf("decoded events = %d, want one validated private event", got)
	}
}

func TestMyEventsHubResetsForUnknownAggregateNamespace(t *testing.T) {
	core := &ChattoCore{logger: testCoreLogger()}
	hub := NewMyEventsModel(core).hub
	msg := &nats.Msg{Subject: evtstream.LiveSubjectRoot + "future.resource-1.changed"}

	if discontinuity := hub.handleLiveEVT(context.Background(), msg); !discontinuity {
		t.Fatal("unknown aggregate namespace did not require a snapshot")
	}
	if got := hub.decoded.Load(); got != 0 {
		t.Fatalf("decoded events = %d, want namespace classification before decode", got)
	}
}

func TestMyEventsHubResetsForMismatchedUserSubject(t *testing.T) {
	core := &ChattoCore{logger: testCoreLogger()}
	hub := NewMyEventsModel(core).hub
	event := &evtv1.Event{
		Event: &evtv1.Event_UserCustomStatusSet{
			UserCustomStatusSet: &evtv1.UserCustomStatusSetEvent{UserId: "user-2"},
		},
	}
	data, err := proto.Marshal(event)
	if err != nil {
		t.Fatalf("marshal user event: %v", err)
	}
	msg := &nats.Msg{
		Subject: evtstream.LiveSubjectRoot + evtstream.AggregateUser + ".user-1." + evtstream.EventUserCustomStatusSet,
		Header:  nats.Header{nats.JSSequence: []string{"42"}},
		Data:    data,
	}

	if discontinuity := hub.handleLiveEVT(context.Background(), msg); !discontinuity {
		t.Fatal("mismatched user subject did not require a snapshot")
	}
}

func TestMyEventsHubResetsForUnprojectedServerConfigFacts(t *testing.T) {
	core := &ChattoCore{logger: testCoreLogger()}
	hub := NewMyEventsModel(core).hub
	subject := evtstream.LiveSubjectRoot + evtstream.AggregateConfig + "." + evtstream.ConfigSingletonID + "." + evtstream.EventServerNameChanged
	if discontinuity := hub.handleLiveEVT(context.Background(), &nats.Msg{Subject: subject}); !discontinuity {
		t.Errorf("content fact %q did not require a snapshot", subject)
	}
	if got := hub.decoded.Load(); got != 0 {
		t.Fatalf("decoded events = %d, want reset classification before decode", got)
	}
}

func TestMyEventsHubDeliversRoomGroupFactAfterProjection(t *testing.T) {
	core, _ := setupTestCore(t)
	ctx := testContext(t)
	viewer, err := core.CreateUser(ctx, SystemActorID, "group-viewer", "Group Viewer", "password123")
	if err != nil {
		t.Fatalf("CreateUser viewer: %v", err)
	}
	stream, err := core.StreamMyEventsWithOptions(ctx, viewer.Id, StreamMyEventsOptions{})
	if err != nil {
		t.Fatalf("StreamMyEvents: %v", err)
	}
	group, err := core.roomLayout.CreateRoomGroup(ctx, viewer.Id, "Engineering", "Product engineering")
	if err != nil {
		t.Fatalf("CreateRoomGroup: %v", err)
	}

	timer := time.NewTimer(2 * time.Second)
	defer timer.Stop()
	for {
		select {
		case envelope, ok := <-stream:
			if !ok {
				t.Fatal("myEvents stream closed before room-group delivery")
			}
			event := envelope.EVTEvent()
			created := event.GetRoomGroupCreated()
			if created == nil || created.GetGroupId() != group.Id {
				continue
			}
			if got, ok := core.roomModel.roomGroup(group.Id); !ok || got.GetName() != "Engineering" {
				t.Fatalf("room-group projection at delivery = %+v, want Engineering", got)
			}
			return
		case <-timer.C:
			t.Fatal("timed out waiting for durable room-group event")
		}
	}
}

func TestMyEventsHubSharesDecodedEventAcrossUserSessions(t *testing.T) {
	// Keep the server so that the test can read this connection's
	// subscriptions from it.
	ns, nc := testutil.StartNATS(t)
	ctx := testContext(t)
	core, err := NewChattoCore(ctx, nc, testCoreConfig())
	if err != nil {
		t.Fatalf("NewChattoCore: %v", err)
	}
	startCoreServices(t, core)

	author, err := core.CreateUser(ctx, SystemActorID, "hub-author", "Hub Author", "password123")
	if err != nil {
		t.Fatalf("CreateUser author: %v", err)
	}
	viewer, err := core.CreateUser(ctx, SystemActorID, "hub-viewer", "Hub Viewer", "password123")
	if err != nil {
		t.Fatalf("CreateUser viewer: %v", err)
	}
	room, err := core.CreateRoom(ctx, author.Id, KindChannel, "", "hub-room", "")
	if err != nil {
		t.Fatalf("CreateRoom: %v", err)
	}
	if _, err := core.JoinRoom(ctx, author.Id, KindChannel, author.Id, room.Id); err != nil {
		t.Fatalf("JoinRoom author: %v", err)
	}
	if _, err := core.JoinRoom(ctx, viewer.Id, KindChannel, viewer.Id, room.Id); err != nil {
		t.Fatalf("JoinRoom viewer: %v", err)
	}

	select {
	case <-core.myEventsModel.hub.ready:
	case <-ctx.Done():
		t.Fatal("myEvents hub did not become ready")
	}
	baselineSubscriptions := liveSubscriptionCount(t, ns, nc)
	streamCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	stream1, err := core.StreamMyEventsWithOptions(streamCtx, viewer.Id, StreamMyEventsOptions{})
	if err != nil {
		t.Fatalf("StreamMyEvents first session: %v", err)
	}
	stream2, err := core.StreamMyEventsWithOptions(streamCtx, viewer.Id, StreamMyEventsOptions{})
	if err != nil {
		t.Fatalf("StreamMyEvents second session: %v", err)
	}
	if got := liveSubscriptionCount(t, ns, nc); got != baselineSubscriptions {
		t.Fatalf("live NATS subscriptions after opening streams = %d, want %d", got, baselineSubscriptions)
	}

	core.myEventsModel.hub.mu.Lock()
	state := core.myEventsModel.hub.users[entitledMyEventsPrincipal(viewer.Id)]
	if state == nil || len(state.subscribers) != 2 {
		core.myEventsModel.hub.mu.Unlock()
		t.Fatalf("shared user state = %#v, want two subscribers", state)
	}
	core.myEventsModel.hub.mu.Unlock()

	posted, err := core.PostMessage(ctx, KindChannel, room.Id, author.Id, "shared decode", nil, "", "", nil, false)
	if err != nil {
		t.Fatalf("PostMessage: %v", err)
	}
	event1 := receiveEVTEventByID(t, stream1, posted.Id)
	event2 := receiveEVTEventByID(t, stream2, posted.Id)
	if event1 != event2 {
		t.Fatal("sessions received different decoded event pointers")
	}
}

// TestMyEventsHubSharesEnvelopeAcrossUsers protects an assumption of the
// realtime API: the hub gives the same envelope to every user that can receive
// a fact, so per-event work on the envelope runs once for all users. The
// realtime fanout benchmark passes one envelope to all viewers for this reason.
func TestMyEventsHubSharesEnvelopeAcrossUsers(t *testing.T) {
	core, _ := setupTestCore(t)
	ctx := testContext(t)
	author, err := core.CreateUser(ctx, SystemActorID, "envelope-author", "Envelope Author", "password123")
	if err != nil {
		t.Fatalf("CreateUser author: %v", err)
	}
	viewer, err := core.CreateUser(ctx, SystemActorID, "envelope-viewer", "Envelope Viewer", "password123")
	if err != nil {
		t.Fatalf("CreateUser viewer: %v", err)
	}
	room, err := core.CreateRoom(ctx, author.Id, KindChannel, "", "envelope-room", "")
	if err != nil {
		t.Fatalf("CreateRoom: %v", err)
	}
	for _, id := range []string{author.Id, viewer.Id} {
		if _, err := core.JoinRoom(ctx, id, KindChannel, id, room.Id); err != nil {
			t.Fatalf("JoinRoom: %v", err)
		}
	}
	streamCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	authorStream, err := core.StreamMyEventsWithOptions(streamCtx, author.Id, StreamMyEventsOptions{})
	if err != nil {
		t.Fatalf("StreamMyEvents author: %v", err)
	}
	viewerStream, err := core.StreamMyEventsWithOptions(streamCtx, viewer.Id, StreamMyEventsOptions{})
	if err != nil {
		t.Fatalf("StreamMyEvents viewer: %v", err)
	}

	posted, err := core.PostMessage(ctx, KindChannel, room.Id, author.Id, "shared envelope", nil, "", "", nil, false)
	if err != nil {
		t.Fatalf("PostMessage: %v", err)
	}
	authorEnvelope := receiveEnvelopeByID(t, authorStream, posted.Id)
	viewerEnvelope := receiveEnvelopeByID(t, viewerStream, posted.Id)
	if authorEnvelope != viewerEnvelope {
		t.Fatal("users received different envelopes for one event")
	}
}

// liveSubscriptionCount returns the number of subscriptions that nc has on
// ns for the realtime live subjects. It does not use nc.NumSubscriptions:
// durable workers on the same connection open and close an inbox
// subscription for each JetStream pull, so the total changes at any time.
func liveSubscriptionCount(t *testing.T, ns *server.Server, nc *nats.Conn) int {
	t.Helper()
	// Flush, so that the server has processed every SUB that nc sent.
	if err := nc.Flush(); err != nil {
		t.Fatalf("flush NATS connection: %v", err)
	}
	cid, err := nc.GetClientID()
	if err != nil {
		t.Fatalf("NATS client ID: %v", err)
	}
	connz, err := ns.Connz(&server.ConnzOptions{CID: cid, SubscriptionsDetail: true})
	if err != nil {
		t.Fatalf("NATS connection info: %v", err)
	}
	if len(connz.Conns) != 1 {
		t.Fatalf("NATS connections with client ID %d = %d, want 1", cid, len(connz.Conns))
	}
	const liveSyncRoot = "live.sync."
	count := 0
	for _, sub := range connz.Conns[0].SubsDetail {
		if sub.Subject == myEventsIngressSubject || strings.HasPrefix(sub.Subject, evtstream.LiveSubjectRoot) || strings.HasPrefix(sub.Subject, liveSyncRoot) {
			count++
		}
	}
	return count
}

func TestMyEventsHubDeliversServerMOTDChangedEvent(t *testing.T) {
	core, _ := setupTestCore(t)
	ctx := testContext(t)
	viewer, err := core.CreateUser(ctx, SystemActorID, "motd-viewer", "MOTD Viewer", "password123")
	if err != nil {
		t.Fatalf("CreateUser viewer: %v", err)
	}
	stream, err := core.StreamMyEventsWithOptions(ctx, viewer.Id, StreamMyEventsOptions{})
	if err != nil {
		t.Fatalf("StreamMyEvents: %v", err)
	}
	if err := core.configModel.SetServerConfig(ctx, SystemActorID, &configv1.ServerConfig{Motd: "Public MOTD"}); err != nil {
		t.Fatalf("SetServerConfig: %v", err)
	}

	timer := time.NewTimer(2 * time.Second)
	defer timer.Stop()
	for {
		select {
		case envelope, ok := <-stream:
			if !ok {
				t.Fatal("myEvents stream closed before server MOTD delivery")
			}
			event := envelope.EVTEvent()
			if event == nil || event.GetServerMotdChanged() == nil {
				continue
			}
			if got := event.GetServerMotdChanged().GetMotd(); got != "Public MOTD" {
				t.Fatalf("MOTD = %q, want Public MOTD", got)
			}
			return
		case <-timer.C:
			t.Fatal("server MOTD event was not delivered")
		}
	}
}

func TestRealtimeEVTRequiresSnapshotClassifiesServerConfig(t *testing.T) {
	tests := []struct {
		name      string
		eventType string
		want      bool
	}{
		{name: "public profile", eventType: evtstream.EventServerNameChanged, want: false},
		{name: "public event", eventType: evtstream.EventServerMotdChanged, want: false},
		{name: "private blocked usernames", eventType: evtstream.EventServerBlockedUsernamesChanged, want: false},
		{name: "private registration admission", eventType: evtstream.EventServerRegistrationAdmissionChanged, want: false},
		{name: "separate neighbor resource", eventType: evtstream.EventServerNeighborCreated, want: false},
		{name: "unknown future event", eventType: "future_server_setting_changed", want: true},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			subject := evtstream.ConfigSubjectAggregate(evtstream.ConfigSingletonID).Subject(test.eventType)
			if got := realtimeEVTRequiresSnapshot(subject, test.eventType); got != test.want {
				t.Fatalf("realtimeEVTRequiresSnapshot(%q, %q) = %t, want %t", subject, test.eventType, got, test.want)
			}
		})
	}
}

func TestRealtimeEVTRequiresSnapshotAcceptsRoomGroupFacts(t *testing.T) {
	tests := []struct {
		subject   string
		eventType string
	}{
		{
			subject:   evtstream.GroupAggregate("group-1").Subject(evtstream.EventRoomGroupUpdated),
			eventType: evtstream.EventRoomGroupUpdated,
		},
		{
			subject:   evtstream.LayoutAggregate().Subject(evtstream.EventRoomGroupsReordered),
			eventType: evtstream.EventRoomGroupsReordered,
		},
	}
	for _, test := range tests {
		if realtimeEVTRequiresSnapshot(test.subject, test.eventType) {
			t.Errorf("realtimeEVTRequiresSnapshot(%q, %q) = true, want false", test.subject, test.eventType)
		}
	}
}

func TestMyEventsHubRegistersAfterMembershipBacklog(t *testing.T) {
	core, _ := setupTestCore(t)
	ctx := testContext(t)
	author, err := core.CreateUser(ctx, SystemActorID, "barrier-author", "Barrier Author", "password123")
	if err != nil {
		t.Fatalf("CreateUser author: %v", err)
	}
	viewer, err := core.CreateUser(ctx, SystemActorID, "barrier-viewer", "Barrier Viewer", "password123")
	if err != nil {
		t.Fatalf("CreateUser viewer: %v", err)
	}
	room, err := core.CreateRoom(ctx, author.Id, KindChannel, "", "barrier-room", "")
	if err != nil {
		t.Fatalf("CreateRoom: %v", err)
	}
	if _, err := core.JoinRoom(ctx, author.Id, KindChannel, author.Id, room.Id); err != nil {
		t.Fatalf("JoinRoom author: %v", err)
	}

	hub := core.myEventsModel.hub
	hub.mu.Lock()
	_, joinErr := core.JoinRoom(ctx, viewer.Id, KindChannel, viewer.Id, room.Id)
	leaveErr := core.LeaveRoom(ctx, viewer.Id, KindChannel, viewer.Id, room.Id)
	if joinErr != nil || leaveErr != nil {
		hub.mu.Unlock()
		t.Fatalf("queue membership backlog: join=%v leave=%v", joinErr, leaveErr)
	}
	result := make(chan *myEventsSubscription, 1)
	errs := make(chan error, 1)
	go func() {
		sub, err := hub.Subscribe(ctx, viewer.Id)
		result <- sub
		errs <- err
	}()
	hub.mu.Unlock()

	var sub *myEventsSubscription
	select {
	case sub = <-result:
	case <-ctx.Done():
		t.Fatal("subscription did not cross the dispatcher registration boundary")
	}
	if err := <-errs; err != nil {
		t.Fatalf("Subscribe: %v", err)
	}
	defer hub.Unsubscribe(sub)

	hub.mu.Lock()
	_, staleMember := hub.users[entitledMyEventsPrincipal(viewer.Id)].memberRooms[room.Id]
	hub.mu.Unlock()
	if staleMember {
		t.Fatal("pre-registration join backlog re-granted room visibility")
	}
}

func TestMyEventsHubSnapshotWithPendingInvitation(t *testing.T) {
	ns, nc := testutil.StartNATS(t)
	writer := startReplica(t, ns, testCoreConfig())
	ctx := testContext(t)
	sender := mustCreateUser(t, ctx, writer, SystemActorID, "sender", "Sender", "")
	viewer := mustCreateUser(t, ctx, writer, SystemActorID, "viewer", "Viewer", "")
	room, err := writer.CreateRoom(ctx, sender.Id, KindChannel, "", "invited", "")
	require.NoError(t, err)
	_, err = writer.JoinRoom(ctx, sender.Id, KindChannel, sender.Id, room.Id)
	require.NoError(t, err)
	require.NoError(t, writer.GrantUserRoomPermission(ctx, SystemActorID, room.Id, sender.Id, PermRoomInvite))
	invite, err := writer.RoomInvitations().Create(ctx, sender.Id, room.Id, viewer.Id, false)
	require.NoError(t, err)
	dm, _, err := writer.FindOrCreateDM(ctx, viewer.Id, []string{sender.Id})
	require.NoError(t, err)

	// Start only the reads needed by the directory on the measured connection.
	reader, err := NewChattoCore(ctx, nc, testCoreConfig())
	require.NoError(t, err)
	projector := reader.contentView.projector
	testutil.StartService(t, "content view", projector.Run, projector.WaitForStartup)
	boundaries := reader.notificationBoundaries
	testutil.StartService(t, "notification boundaries", boundaries.run, boundaries.waitReady)
	hub := reader.myEventsModel.hub
	before := nc.Stats().OutMsgs
	members, visible, _, err := hub.captureVisibilitySnapshot(ctx, viewer.Id)
	require.NoError(t, err)
	require.NotContains(t, members, room.Id)
	require.Contains(t, visible, room.Id)
	require.Contains(t, members, dm.Id)
	require.Contains(t, visible, dm.Id)
	require.Equal(t, uint64(1), nc.Stats().OutMsgs-before)

	// A later permission change cannot apply until this read releases the
	// barrier. The invitation must still use the captured permission here.
	require.NoError(t, reader.ReadServerContentView(ctx, func(readCtx context.Context, _ uint64) error {
		require.NoError(t, writer.DenyUserRoomPermission(ctx, SystemActorID, room.Id, sender.Id, PermRoomInvite))
		bounded, cancel := context.WithTimeout(readCtx, time.Second)
		defer cancel()
		// The full directory also assembles invitation actions. The hub
		// should see exactly its room IDs without doing that work.
		rooms, err := reader.RoomDirectoryReads().ListRooms(bounded, viewer.Id, RoomDirectoryListOptions{
			IncludeChannels: true, IncludeDMs: true, IncludeEmptyDMs: true,
		})
		require.NoError(t, err)
		require.Len(t, rooms, len(visible))
		for _, entry := range rooms {
			require.Contains(t, visible, entry.Room.Id)
			if entry.Room.Id == room.Id {
				require.True(t, entry.ViewerState.CanAcceptInvitation)
			}
		}
		return nil
	}))
	allowed, err := reader.RoomInvitations().CanAccept(ctx, viewer.Id, invite)
	require.NoError(t, err)
	require.False(t, allowed)
}

func TestMyEventsHubSnapshotIncludesOrdinaryRoomTraffic(t *testing.T) {
	core, _ := setupTestCore(t)
	ctx := testContext(t)
	user, err := core.CreateUser(ctx, SystemActorID, "tail-author", "Tail Author", "password123")
	if err != nil {
		t.Fatalf("CreateUser: %v", err)
	}
	room, err := core.CreateRoom(ctx, user.Id, KindChannel, "", "tail-room", "")
	if err != nil {
		t.Fatalf("CreateRoom: %v", err)
	}
	if _, err := core.JoinRoom(ctx, user.Id, KindChannel, user.Id, room.Id); err != nil {
		t.Fatalf("JoinRoom: %v", err)
	}
	hub := core.myEventsModel.hub
	if _, err := core.PostMessage(ctx, KindChannel, room.Id, user.Id, "ordinary traffic", nil, "", "", nil, false); err != nil {
		t.Fatalf("PostMessage: %v", err)
	}
	tail, err := core.contentView.projector.CurrentTargetSeq(ctx)
	if err != nil {
		t.Fatal(err)
	}
	members, visible, seq, err := hub.captureVisibilitySnapshot(ctx, user.Id)
	if err != nil {
		t.Fatal(err)
	}
	if seq < tail {
		t.Fatalf("snapshot sequence %d precedes the message at %d", seq, tail)
	}
	if _, ok := members[room.Id]; !ok {
		t.Fatal("snapshot omitted joined room")
	}
	if _, ok := visible[room.Id]; !ok {
		t.Fatal("snapshot omitted visible room")
	}
}

func TestMyEventsHubIgnoresLateVisibilityFactsCoveredBySnapshot(t *testing.T) {
	core, _ := setupTestCore(t)
	ctx := testContext(t)
	viewer, err := core.CreateUser(ctx, SystemActorID, "snapshot-visibility-viewer", "Snapshot Visibility Viewer", "password123")
	if err != nil {
		t.Fatalf("CreateUser: %v", err)
	}
	room, err := core.CreateRoom(ctx, viewer.Id, KindChannel, "", "snapshot-visibility", "")
	if err != nil {
		t.Fatalf("CreateRoom: %v", err)
	}
	hub := NewMyEventsModel(core).hub
	ch := make(chan myEventsDelivery, 1)
	done := make(chan struct{})
	sub := &myEventsSubscription{C: ch, ch: ch, Done: done, done: done, id: 1, principal: entitledMyEventsPrincipal(viewer.Id)}
	state := &myEventsUserState{
		memberRooms:     map[string]struct{}{},
		visibleRooms:    map[string]struct{}{room.Id: {}},
		roomSnapshotSeq: 42,
		subscribers:     map[uint64]*myEventsSubscription{1: sub},
	}
	hub.addUserLocked(sub.principal, state)
	hub.subscribers[sub.id] = sub
	join := newEvent(sub.principal.userID, &evtv1.Event{
		Event: &evtv1.Event_UserJoinedRoom{UserJoinedRoom: &evtv1.UserJoinedRoomEvent{RoomId: room.Id}},
	})

	hub.fanoutReadyRoomEvent(context.Background(), room.Id, join, 42, 1)
	if _, ok := state.memberRooms[room.Id]; ok {
		t.Fatal("late pre-snapshot join re-granted room visibility")
	}
	select {
	case <-sub.C:
		t.Fatal("late pre-snapshot fact was delivered")
	default:
	}

	hub.fanoutReadyRoomEvent(context.Background(), room.Id, join, 43, 1)
	if _, ok := state.memberRooms[room.Id]; !ok {
		t.Fatal("post-snapshot join did not grant room visibility")
	}
	select {
	case <-sub.C:
	default:
		t.Fatal("post-snapshot fact was not delivered")
	}
}

func TestMyEventsHubRejectsSnapshotAcrossProcessedVisibilityChange(t *testing.T) {
	core := &ChattoCore{logger: testCoreLogger()}
	hub := NewMyEventsModel(core).hub
	hub.accepting = true
	hub.generation = 1
	hub.visibilityVersion = 2
	ch := make(chan myEventsDelivery, 1)
	done := make(chan struct{})
	sub := &myEventsSubscription{C: ch, ch: ch, Done: done, done: done, principal: entitledMyEventsPrincipal("viewer")}
	request := &myEventsRegistration{
		generation:        1,
		visibilityVersion: 1,
		principal:         sub.principal,
		memberRooms:       map[string]struct{}{},
		sub:               sub,
		ctx:               context.Background(),
		result:            make(chan error, 1),
	}

	hub.handleRegistration(request)
	if err := <-request.result; !errors.Is(err, errMyEventsIngressChanged) {
		t.Fatalf("registration error = %v, want ingress changed", err)
	}
	if len(hub.subscribers) != 0 {
		t.Fatal("stale visibility snapshot was admitted")
	}
}

func TestMyEventsHubQuarantineBlocksAdmissionUntilNextGeneration(t *testing.T) {
	core, _ := setupTestCore(t)
	ctx := testContext(t)
	hub := core.myEventsModel.hub
	hub.quarantine("test discontinuity")

	ch := make(chan myEventsDelivery, 1)
	done := make(chan struct{})
	sub := &myEventsSubscription{C: ch, ch: ch, Done: done, done: done, principal: entitledMyEventsPrincipal("user-1")}
	registered := make(chan error, 1)
	go func() {
		registered <- hub.registerAtIngressBoundary(ctx, sub, map[string]struct{}{}, nil, 0, hub.visibilityVersion)
	}()

	select {
	case err := <-registered:
		t.Fatalf("registration completed during quarantine: %v", err)
	case <-time.After(50 * time.Millisecond):
	}
	hub.beginGeneration()
	select {
	case err := <-registered:
		if err != nil {
			t.Fatalf("registration after fresh generation: %v", err)
		}
	case <-ctx.Done():
		t.Fatal("registration did not resume in fresh generation")
	}
	hub.Unsubscribe(sub)
}

func TestMyEventsHubQuarantineInterruptsPendingRegistration(t *testing.T) {
	core := &ChattoCore{logger: testCoreLogger()}
	hub := NewMyEventsModel(core).hub
	hub.beginGeneration()
	ctx := testContext(t)
	ch := make(chan myEventsDelivery, 1)
	done := make(chan struct{})
	sub := &myEventsSubscription{C: ch, ch: ch, Done: done, done: done, principal: entitledMyEventsPrincipal("user-1")}
	registered := make(chan error, 1)
	go func() {
		registered <- hub.registerAtIngressBoundary(ctx, sub, map[string]struct{}{}, nil, 0, hub.visibilityVersion)
	}()

	deadline := time.Now().Add(time.Second)
	for len(hub.registrations) == 0 && time.Now().Before(deadline) {
		time.Sleep(time.Millisecond)
	}
	if len(hub.registrations) == 0 {
		t.Fatal("registration did not reach dispatcher queue")
	}
	hub.quarantine("test discontinuity")
	select {
	case err := <-registered:
		if !errors.Is(err, errMyEventsIngressChanged) {
			t.Fatalf("registration error = %v, want ingress changed", err)
		}
	case <-time.After(time.Second):
		t.Fatal("quarantine did not interrupt pending registration")
	}
}

func TestMyEventsHubTerminationInterruptsBlockedForwarding(t *testing.T) {
	core, _ := setupTestCore(t)
	ctx := testContext(t)
	user, err := core.CreateUser(ctx, SystemActorID, "blocked-forwarder", "Blocked Forwarder", "password123")
	if err != nil {
		t.Fatalf("CreateUser: %v", err)
	}
	stream, err := core.StreamMyEventsWithOptions(ctx, user.Id, StreamMyEventsOptions{})
	if err != nil {
		t.Fatalf("StreamMyEvents: %v", err)
	}

	hub := core.myEventsModel.hub
	hub.mu.Lock()
	state := hub.users[entitledMyEventsPrincipal(user.Id)]
	var sub *myEventsSubscription
	for _, candidate := range state.subscribers {
		sub = candidate
	}
	hub.enqueueUserLocked(state, NewHeartbeatEventEnvelope("blocked", nil), 1)
	hub.mu.Unlock()

	deadline := time.Now().Add(time.Second)
	for sub.queuedBytes.Load() != 0 && time.Now().Before(deadline) {
		time.Sleep(time.Millisecond)
	}
	if sub.queuedBytes.Load() != 0 {
		t.Fatal("stream did not begin blocked downstream forwarding")
	}
	hub.quarantine("test terminal signal")
	select {
	case _, ok := <-stream:
		if ok {
			t.Fatal("blocked stream delivered after terminal signal")
		}
	case <-time.After(time.Second):
		t.Fatal("terminal signal did not interrupt blocked forwarding")
	}
}

func TestMyEventsHubDisconnectsOnlySubscriberOverByteLimit(t *testing.T) {
	core := &ChattoCore{logger: testCoreLogger()}
	model := NewMyEventsModel(core)
	hub := model.hub
	ch := make(chan myEventsDelivery, 1)
	done := make(chan struct{})
	sub := &myEventsSubscription{C: ch, ch: ch, Done: done, done: done, id: 1, principal: entitledMyEventsPrincipal("user-1")}
	state := &myEventsUserState{
		memberRooms: map[string]struct{}{},
		subscribers: map[uint64]*myEventsSubscription{1: sub},
	}
	hub.addUserLocked(sub.principal, state)
	hub.subscribers[sub.id] = sub

	hub.mu.Lock()
	hub.enqueueUserLocked(state, NewHeartbeatEventEnvelope("event-1", nil), myEventsSubscriberByteLimit+1)
	hub.mu.Unlock()

	if _, ok := <-sub.C; ok {
		t.Fatal("over-limit subscriber channel remained open")
	}
	select {
	case <-sub.Done:
	default:
		t.Fatal("over-limit subscriber did not signal termination")
	}
	if _, ok := hub.subscribers[sub.id]; ok {
		t.Fatal("over-limit subscriber remained registered")
	}
	if got := model.slowDisconnects.Load(); got != 1 {
		t.Fatalf("slow disconnects = %d, want 1", got)
	}
}

func TestMyEventsHubFansDirectoryInvalidationsOnlyToProjectionSessions(t *testing.T) {
	core, _ := setupTestCore(t)
	ctx := testContext(t)
	actor, err := core.CreateUser(ctx, SystemActorID, "directory-actor", "Directory Actor", "password123")
	if err != nil {
		t.Fatalf("CreateUser actor: %v", err)
	}
	viewer, err := core.CreateUser(ctx, SystemActorID, "directory-viewer", "Directory Viewer", "password123")
	if err != nil {
		t.Fatalf("CreateUser viewer: %v", err)
	}
	room, err := core.CreateRoom(ctx, actor.Id, KindChannel, "", "directory-visible", "")
	if err != nil {
		t.Fatalf("CreateRoom: %v", err)
	}
	grantUniversalManagementForTest(t, ctx, core, actor.Id, room.Id)
	setRoomUniversalForTest(t, ctx, core, actor.Id, room.Id, true)
	model := NewMyEventsModel(core)
	hub := model.hub
	projection := newMyEventsSubscription(entitledMyEventsPrincipal(viewer.Id))
	projection.id = 1
	hub.addUserLocked(entitledMyEventsPrincipal(viewer.Id), &myEventsUserState{
		memberRooms:     map[string]struct{}{},
		visibleRooms:    map[string]struct{}{room.Id: {}},
		subscribers:     map[uint64]*myEventsSubscription{projection.id: projection},
		roomSnapshotSeq: 1,
	})
	hub.subscribers[projection.id] = projection

	event := &evtv1.Event{Id: "room-update-1", Event: &evtv1.Event_RoomUpdated{
		RoomUpdated: &evtv1.RoomUpdatedEvent{RoomId: room.Id},
	}}
	hub.fanoutReadyRoomEvent(ctx, room.Id, event, 2, 1)

	select {
	case delivery := <-projection.C:
		if delivery.event.ID() != event.Id {
			t.Fatalf("projection delivery = %q, want %q", delivery.event.ID(), event.Id)
		}
	default:
		t.Fatal("projection session did not receive directory invalidation")
	}
}

func TestMyEventsHubSuppressesHiddenDirectoryInvalidations(t *testing.T) {
	core, _ := setupTestCore(t)
	ctx := testContext(t)
	actor, err := core.CreateUser(ctx, SystemActorID, "hidden-directory-actor", "Hidden Directory Actor", "password123")
	if err != nil {
		t.Fatalf("CreateUser actor: %v", err)
	}
	viewer, err := core.CreateUser(ctx, SystemActorID, "hidden-directory-viewer", "Hidden Directory Viewer", "password123")
	if err != nil {
		t.Fatalf("CreateUser viewer: %v", err)
	}
	room, err := core.CreateRoom(ctx, actor.Id, KindChannel, "", "directory-hidden", "")
	if err != nil {
		t.Fatalf("CreateRoom: %v", err)
	}
	if err := core.DenyRoomPermission(ctx, SystemActorID, room.Id, RoleEveryone, PermRoomList); err != nil {
		t.Fatalf("DenyRoomPermission: %v", err)
	}

	model := NewMyEventsModel(core)
	hub := model.hub
	projection := newMyEventsSubscription(entitledMyEventsPrincipal(viewer.Id))
	projection.id = 1
	hub.addUserLocked(entitledMyEventsPrincipal(viewer.Id), &myEventsUserState{
		memberRooms:     map[string]struct{}{},
		visibleRooms:    map[string]struct{}{},
		subscribers:     map[uint64]*myEventsSubscription{projection.id: projection},
		roomSnapshotSeq: 1,
	})
	hub.subscribers[projection.id] = projection
	event := &evtv1.Event{Id: "hidden-room-update", Event: &evtv1.Event_RoomUpdated{
		RoomUpdated: &evtv1.RoomUpdatedEvent{RoomId: room.Id},
	}}

	hub.fanoutReadyRoomEvent(ctx, room.Id, event, 2, 1)

	select {
	case delivery := <-projection.C:
		t.Fatalf("hidden directory invalidation leaked as %q", delivery.event.ID())
	default:
	}
}

func TestMyEventsHubRemovesProjectionVisibilityAfterUniversalMembershipEnds(t *testing.T) {
	core, _ := setupTestCore(t)
	ctx := testContext(t)
	actor, err := core.CreateUser(ctx, SystemActorID, "visibility-loss-actor", "Visibility Loss Actor", "password123")
	if err != nil {
		t.Fatalf("CreateUser actor: %v", err)
	}
	viewer, err := core.CreateUser(ctx, SystemActorID, "visibility-loss-viewer", "Visibility Loss Viewer", "password123")
	if err != nil {
		t.Fatalf("CreateUser viewer: %v", err)
	}
	room, err := core.CreateRoom(ctx, actor.Id, KindChannel, "", "visibility-loss", "")
	if err != nil {
		t.Fatalf("CreateRoom: %v", err)
	}
	if err := core.DenyRoomPermission(ctx, SystemActorID, room.Id, RoleEveryone, PermRoomList); err != nil {
		t.Fatalf("DenyRoomPermission: %v", err)
	}
	grantUniversalManagementForTest(t, ctx, core, actor.Id, room.Id)
	setRoomUniversalForTest(t, ctx, core, actor.Id, room.Id, true)
	setRoomUniversalForTest(t, ctx, core, actor.Id, room.Id, false)

	model := NewMyEventsModel(core)
	hub := model.hub
	first := newMyEventsSubscription(entitledMyEventsPrincipal(viewer.Id))
	first.id = 1
	second := newMyEventsSubscription(entitledMyEventsPrincipal(viewer.Id))
	second.id = 2
	state := &myEventsUserState{
		memberRooms:     map[string]struct{}{room.Id: {}},
		visibleRooms:    map[string]struct{}{room.Id: {}},
		subscribers:     map[uint64]*myEventsSubscription{first.id: first, second.id: second},
		roomSnapshotSeq: 1,
	}
	hub.addUserLocked(entitledMyEventsPrincipal(viewer.Id), state)
	hub.subscribers[first.id] = first
	hub.subscribers[second.id] = second
	event := &evtv1.Event{Id: "universal-disabled", ActorId: actor.Id, Event: &evtv1.Event_RoomUniversalChanged{
		RoomUniversalChanged: &evtv1.RoomUniversalChangedEvent{RoomId: room.Id, Universal: false},
	}}

	hub.fanoutReadyRoomEvent(ctx, room.Id, event, 2, 1)

	for name, sub := range map[string]*myEventsSubscription{"first": first, "second": second} {
		select {
		case delivery := <-sub.C:
			if delivery.event.ID() != event.Id {
				t.Fatalf("%s delivery = %q, want %q", name, delivery.event.ID(), event.Id)
			}
		default:
			t.Fatalf("%s session did not receive universal-disable transition", name)
		}
	}
	if _, ok := state.visibleRooms[room.Id]; ok {
		t.Fatal("room remained in projection visibility cache after access loss")
	}
	if _, ok := state.memberRooms[room.Id]; ok {
		t.Fatal("room remained in membership cache after universal membership ended")
	}
}

func TestMyEventsHubReconcilesVisibilityOnViewerLeave(t *testing.T) {
	core, _ := setupTestCore(t)
	ctx := testContext(t)
	actor, err := core.CreateUser(ctx, SystemActorID, "leave-visibility-actor", "Leave Visibility Actor", "password123")
	if err != nil {
		t.Fatalf("CreateUser actor: %v", err)
	}
	viewer, err := core.CreateUser(ctx, SystemActorID, "leave-visibility-viewer", "Leave Visibility Viewer", "password123")
	if err != nil {
		t.Fatalf("CreateUser viewer: %v", err)
	}
	room, err := core.CreateRoom(ctx, actor.Id, KindChannel, "", "leave-visibility", "")
	if err != nil {
		t.Fatalf("CreateRoom: %v", err)
	}
	if _, err := core.JoinRoom(ctx, viewer.Id, KindChannel, viewer.Id, room.Id); err != nil {
		t.Fatalf("JoinRoom: %v", err)
	}
	if err := core.DenyRoomPermission(ctx, SystemActorID, room.Id, RoleEveryone, PermRoomList); err != nil {
		t.Fatalf("DenyRoomPermission: %v", err)
	}
	if err := core.LeaveRoom(ctx, viewer.Id, KindChannel, viewer.Id, room.Id); err != nil {
		t.Fatalf("LeaveRoom: %v", err)
	}

	model := NewMyEventsModel(core)
	hub := model.hub
	first := newMyEventsSubscription(entitledMyEventsPrincipal(viewer.Id))
	first.id = 1
	second := newMyEventsSubscription(entitledMyEventsPrincipal(viewer.Id))
	second.id = 2
	state := &myEventsUserState{
		memberRooms:     map[string]struct{}{room.Id: {}},
		visibleRooms:    map[string]struct{}{room.Id: {}},
		subscribers:     map[uint64]*myEventsSubscription{first.id: first, second.id: second},
		roomSnapshotSeq: 1,
	}
	hub.addUserLocked(entitledMyEventsPrincipal(viewer.Id), state)
	hub.subscribers[first.id] = first
	hub.subscribers[second.id] = second
	leave := &evtv1.Event{Id: "viewer-left", ActorId: viewer.Id, Event: &evtv1.Event_UserLeftRoom{
		UserLeftRoom: &evtv1.UserLeftRoomEvent{RoomId: room.Id},
	}}

	hub.fanoutReadyRoomEvent(ctx, room.Id, leave, 2, 1)
	for name, sub := range map[string]*myEventsSubscription{"first": first, "second": second} {
		select {
		case <-sub.C:
		default:
			t.Fatalf("%s session did not receive viewer leave transition", name)
		}
	}
	if _, ok := state.visibleRooms[room.Id]; ok {
		t.Fatal("room remained visible after viewer leave")
	}

	updated := &evtv1.Event{Id: "post-leave-update", ActorId: actor.Id, Event: &evtv1.Event_RoomUpdated{
		RoomUpdated: &evtv1.RoomUpdatedEvent{RoomId: room.Id},
	}}
	hub.fanoutReadyRoomEvent(ctx, room.Id, updated, 3, 1)
	select {
	case delivery := <-second.C:
		t.Fatalf("post-leave room fact leaked as %q", delivery.event.ID())
	default:
	}
}

func TestPresenceHubOverflowMarksSubscriptionLagged(t *testing.T) {
	core, _ := setupTestCore(t)
	ctx := testContext(t)
	sub, err := core.PresenceHub.Subscribe(ctx)
	if err != nil {
		t.Fatalf("Subscribe: %v", err)
	}
	defer core.PresenceHub.Unsubscribe(sub)

	for i := 0; i < cap(sub.ch); i++ {
		sub.ch <- PresenceUpdate{UserID: "buffered-" + strconv.Itoa(i), Status: PresenceStatusOnline}
	}
	if err := core.SetPresence(ctx, "overflow-user", PresenceStatusOnline); err != nil {
		t.Fatalf("SetPresence: %v", err)
	}

	deadline := time.Now().Add(2 * time.Second)
	for !sub.Lagged() && time.Now().Before(deadline) {
		time.Sleep(time.Millisecond)
	}
	if !sub.Lagged() {
		t.Fatal("overflowed presence subscription was not marked lagged")
	}
}

// An owner's sessions with and without privileged mode must not share room
// visibility, because only the privileged session has the owner override.
func TestMyEventsHubSeparatesOwnerSessionsByPrivilegedMode(t *testing.T) {
	core, _ := setupTestCore(t)
	ctx := testContext(t)

	owner, err := core.CreateUser(ctx, SystemActorID, "hub-owner", "Hub Owner", "password123")
	if err != nil {
		t.Fatalf("CreateUser owner: %v", err)
	}
	if err := core.AssignOwnerRole(ctx, owner.Id); err != nil {
		t.Fatalf("AssignOwnerRole: %v", err)
	}
	author, err := core.CreateUser(ctx, SystemActorID, "hub-restricted-author", "Hub Author", "password123")
	if err != nil {
		t.Fatalf("CreateUser author: %v", err)
	}
	restrict := func(roomID string) {
		t.Helper()
		for _, perm := range []Permission{PermRoomList, PermRoomJoin, PermMessageRead} {
			if err := core.DenyRoomPermission(ctx, SystemActorID, roomID, RoleEveryone, perm); err != nil {
				t.Fatalf("DenyRoomPermission %s: %v", perm, err)
			}
			if err := core.GrantUserRoomPermission(ctx, SystemActorID, roomID, author.Id, perm); err != nil {
				t.Fatalf("GrantUserRoomPermission %s: %v", perm, err)
			}
		}
	}
	joined, err := core.CreateRoom(ctx, SystemActorID, KindChannel, "", "hub-joined-restricted", "")
	if err != nil {
		t.Fatalf("CreateRoom joined: %v", err)
	}
	restrict(joined.Id)
	universal, err := core.CreateRoom(ctx, SystemActorID, KindChannel, "", "hub-universal-restricted", "", WithUniversalRoom(true))
	if err != nil {
		t.Fatalf("CreateRoom universal: %v", err)
	}
	restrict(universal.Id)
	open, err := core.CreateRoom(ctx, SystemActorID, KindChannel, "", "hub-open", "")
	if err != nil {
		t.Fatalf("CreateRoom open: %v", err)
	}
	for _, roomID := range []string{joined.Id, open.Id} {
		for _, userID := range []string{owner.Id, author.Id} {
			if _, err := core.AddMember(ctx, SystemActorID, KindChannel, roomID, userID); err != nil {
				t.Fatalf("AddMember: %v", err)
			}
		}
	}

	session := func(deadline time.Time, role string) context.Context {
		return authctx.WithCredential(ctx, authctx.RuntimeCredential{
			Kind:                    authctx.RuntimeCredentialKindCookieSession,
			UserID:                  owner.Id,
			Handle:                  "hub-owner-session",
			PrivilegedRoles:         []string{role},
			PrivilegedModeExpiresAt: deadline,
		})
	}
	streamCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	privileged, err := core.StreamMyEventsWithOptions(session(time.Now().Add(time.Minute), RoleOwner), owner.Id, StreamMyEventsOptions{})
	if err != nil {
		t.Fatalf("StreamMyEvents privileged: %v", err)
	}
	unprivileged, err := core.StreamMyEventsWithOptions(authctx.WithCredential(streamCtx, authctx.RuntimeCredential{
		Kind:   authctx.RuntimeCredentialKindCookieSession,
		UserID: owner.Id,
		Handle: "hub-owner-session",
	}), owner.Id, StreamMyEventsOptions{})
	if err != nil {
		t.Fatalf("StreamMyEvents unprivileged: %v", err)
	}

	if err := core.AssignServerRole(ctx, SystemActorID, owner.Id, RoleModerator); err != nil {
		t.Fatal(err)
	}
	limited, err := core.StreamMyEventsWithOptions(session(time.Now().Add(time.Minute), RoleModerator), owner.Id, StreamMyEventsOptions{})
	if err != nil {
		t.Fatal(err)
	}
	hub := core.myEventsModel.hub
	hub.mu.Lock()
	privilegedState := hub.users[myEventsPrincipal{userID: owner.Id, privileged: true, roles: RoleOwner}]
	unprivilegedState := hub.users[myEventsPrincipal{userID: owner.Id, privileged: false}]
	if privilegedState == nil || unprivilegedState == nil || privilegedState == unprivilegedState {
		hub.mu.Unlock()
		t.Fatalf("owner states = %p, %p; want two separate states", privilegedState, unprivilegedState)
	}
	_, privilegedUniversal := privilegedState.memberRooms[universal.Id]
	_, unprivilegedUniversal := unprivilegedState.memberRooms[universal.Id]
	_, unprivilegedVisible := unprivilegedState.visibleRooms[universal.Id]
	hub.mu.Unlock()
	if !privilegedUniversal || unprivilegedUniversal || unprivilegedVisible {
		t.Fatalf("universal membership privileged=%v unprivileged=%v unprivileged visible=%v; want true, false, false", privilegedUniversal, unprivilegedUniversal, unprivilegedVisible)
	}

	var restrictedIDs []string
	for _, roomID := range []string{joined.Id, universal.Id} {
		posted, err := core.PostMessage(ctx, KindChannel, roomID, author.Id, "restricted", nil, "", "", nil, false)
		if err != nil {
			t.Fatalf("PostMessage restricted: %v", err)
		}
		restrictedIDs = append(restrictedIDs, posted.Id)
	}
	sentinel, err := core.PostMessage(ctx, KindChannel, open.Id, author.Id, "sentinel", nil, "", "", nil, false)
	if err != nil {
		t.Fatalf("PostMessage sentinel: %v", err)
	}

	for _, id := range restrictedIDs {
		receiveEVTEventByID(t, privileged, id)
	}
	assertRestrictedEventsHidden := func(stream <-chan EventEnvelope) {
		t.Helper()
		timer := time.NewTimer(2 * time.Second)
		defer timer.Stop()
		for {
			select {
			case envelope, ok := <-stream:
				if !ok {
					t.Fatal("unprivileged stream closed")
				}
				if slices.Contains(restrictedIDs, envelope.ID()) {
					t.Fatalf("unprivileged owner session received restricted event %s", envelope.ID())
				}
				if envelope.ID() == sentinel.Id {
					return
				}
			case <-timer.C:
				t.Fatal("unprivileged owner session did not receive the sentinel")
			}
		}
	}
	assertRestrictedEventsHidden(unprivileged)
	assertRestrictedEventsHidden(limited)
}

func receiveEVTEventByID(t *testing.T, stream <-chan EventEnvelope, eventID string) *evtv1.Event {
	t.Helper()
	return receiveEnvelopeByID(t, stream, eventID).EVTEvent()
}

// receiveEnvelopeByID returns the first durable envelope with eventID.
func receiveEnvelopeByID(t *testing.T, stream <-chan EventEnvelope, eventID string) EventEnvelope {
	t.Helper()
	timer := time.NewTimer(2 * time.Second)
	defer timer.Stop()
	for {
		select {
		case envelope, ok := <-stream:
			if !ok {
				t.Fatal("event stream closed")
			}
			if envelope.ID() == eventID && envelope.EVTEvent() != nil {
				return envelope
			}
		case <-timer.C:
			t.Fatalf("event %q was not delivered", eventID)
		}
	}
}

// entitledMyEventsPrincipal is the principal of a stream opened without a
// human credential, which keeps entitlement semantics.
func entitledMyEventsPrincipal(userID string) myEventsPrincipal {
	return myEventsPrincipal{userID: userID, privileged: true, allRoles: true}
}

// publishHubBurst publishes count live messages while the hub cannot process
// them: it holds the hub lock, which the hub needs to fan out a live sync
// event. The burst therefore waits in the hub's ingress. Half of the burst is
// user-scoped live sync hints for burstUserID, which is the shape of the
// unread-state invalidations of one message post in a large room. The other
// half is prefiltered live EVT facts. The function returns after the hub
// decoded or prefiltered every message, or after it ended the generation.
func publishHubBurst(t *testing.T, ctx context.Context, core *ChattoCore, burstUserID string, count int) {
	t.Helper()
	hub := core.myEventsModel.hub
	decodedBefore := hub.decoded.Load()
	prefilteredBefore := hub.prefiltered.Load()
	hub.mu.Lock()
	generationBefore := hub.generation
	publications := make([]pubsubEventPublication, 0, count/2)
	for range count / 2 {
		publications = append(publications, userPubSubEventPublication(burstUserID, newPubSubEvent(SystemActorID, &pubsubv1.PubSubEvent{
			Event: &pubsubv1.PubSubEvent_NotificationUnreadStateChanged{
				NotificationUnreadStateChanged: &realtimev1.NotificationUnreadStateChangedEvent{RoomId: "burst-room"},
			},
		})))
	}
	if err := core.publishPubSubEvents(ctx, publications); err != nil {
		hub.mu.Unlock()
		t.Fatalf("publish live sync burst: %v", err)
	}
	evtSubject := evtstream.LiveSubjectRoot + evtstream.AggregateRoom + ".burst-room." + evtstream.EventMessageBody
	for range count - count/2 {
		if err := core.nc.Publish(evtSubject, []byte("private body")); err != nil {
			hub.mu.Unlock()
			t.Fatalf("publish live EVT burst: %v", err)
		}
	}
	if err := core.nc.Flush(); err != nil {
		hub.mu.Unlock()
		t.Fatalf("flush burst: %v", err)
	}
	// Give the NATS client time to receive the burst before the hub drains it.
	time.Sleep(200 * time.Millisecond)
	hub.mu.Unlock()

	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		processed := hub.decoded.Load() - decodedBefore + hub.prefiltered.Load() - prefilteredBefore
		hub.mu.Lock()
		ended := !hub.accepting || hub.generation != generationBefore
		hub.mu.Unlock()
		if processed >= uint64(count) || ended {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatal("hub did not process the burst")
}

// TestMyEventsHubBurstDoesNotCloseUnrelatedSubscribers covers issue #3828:
// a burst of live messages larger than the hub's ingress channel must wait
// in the NATS pending queue. It must not close every realtime connection.
func TestMyEventsHubBurstDoesNotCloseUnrelatedSubscribers(t *testing.T) {
	core, _ := setupTestCore(t)
	ctx := testContext(t)
	viewer, err := core.CreateUser(ctx, SystemActorID, "burst-viewer", "Burst Viewer", "password123")
	if err != nil {
		t.Fatalf("CreateUser: %v", err)
	}
	stream, err := core.StreamMyEventsWithOptions(ctx, viewer.Id, StreamMyEventsOptions{})
	if err != nil {
		t.Fatalf("StreamMyEvents: %v", err)
	}

	publishHubBurst(t, ctx, core, "burst-recipient", 8*myEventsIngressBuffer)

	// Session termination after the burst still arrives and ends the stream.
	if err := core.PublishSessionTerminated(ctx, viewer.Id, "logout"); err != nil {
		t.Fatalf("PublishSessionTerminated: %v", err)
	}
	for {
		select {
		case event, ok := <-stream:
			if !ok {
				t.Fatal("stream closed before session termination arrived")
			}
			if terminated := EventSessionTerminated(event); terminated != nil {
				if terminated.GetReason() != "logout" {
					t.Fatalf("termination reason = %q, want logout", terminated.GetReason())
				}
				return
			}
		case <-ctx.Done():
			t.Fatal("session termination did not arrive after the burst")
		}
	}
}

// TestMyEventsHubIngressGapClosesSubscribersForRecovery checks that a real
// ingress gap still fails closed: a dropped message can be a durable fact or
// a session termination, so every subscriber closes and can reconnect.
func TestMyEventsHubIngressGapClosesSubscribersForRecovery(t *testing.T) {
	previous := myEventsIngressPendingBytes
	myEventsIngressPendingBytes = 1024
	t.Cleanup(func() { myEventsIngressPendingBytes = previous })

	core, _ := setupTestCore(t)
	ctx := testContext(t)
	viewer, err := core.CreateUser(ctx, SystemActorID, "gap-viewer", "Gap Viewer", "password123")
	if err != nil {
		t.Fatalf("CreateUser: %v", err)
	}
	stream, err := core.StreamMyEventsWithOptions(ctx, viewer.Id, StreamMyEventsOptions{})
	if err != nil {
		t.Fatalf("StreamMyEvents: %v", err)
	}

	publishHubBurst(t, ctx, core, "gap-recipient", 8*myEventsIngressBuffer)

	for {
		select {
		case _, ok := <-stream:
			if !ok {
				// The hub starts a new generation, so the client can reconnect
				// and catch up through resume or snapshot.
				if _, err := core.StreamMyEventsWithOptions(ctx, viewer.Id, StreamMyEventsOptions{}); err != nil {
					t.Fatalf("reconnect after ingress gap: %v", err)
				}
				return
			}
		case <-ctx.Done():
			t.Fatal("ingress gap did not close the subscriber")
		}
	}
}

// TestMyEventsHubDrainsPendingQueueBeforeAdmission checks the admission
// boundary: the drain includes messages in the NATS pending queue, not only
// in the hub channel, and it does not wait for messages that do not exist.
func TestMyEventsHubDrainsPendingQueueBeforeAdmission(t *testing.T) {
	_, nc := testutil.StartNATS(t)
	hub := NewMyEventsModel(&ChattoCore{logger: testCoreLogger()}).hub
	const total = 100
	subject := "live.sync.user.backlog.test"
	msgChan := make(chan *nats.Msg, 4)
	stop := make(chan struct{})
	defer close(stop)
	sub, err := nc.Subscribe(subject, func(msg *nats.Msg) {
		select {
		case msgChan <- msg:
		case <-stop:
		}
	})
	if err != nil {
		t.Fatalf("Subscribe: %v", err)
	}
	defer sub.Unsubscribe()
	for range total {
		if err := nc.Publish(subject, []byte("not a protobuf")); err != nil {
			t.Fatalf("Publish: %v", err)
		}
	}
	if err := nc.Flush(); err != nil {
		t.Fatalf("Flush: %v", err)
	}
	deadline := time.Now().Add(5 * time.Second)
	for hub.decoded.Load() == 0 {
		pending, _, _ := sub.Pending()
		if len(msgChan)+pending >= total || time.Now().After(deadline) {
			break
		}
		time.Sleep(time.Millisecond)
	}

	done := make(chan struct{})
	go func() {
		defer close(done)
		if _, discontinuous, err := hub.drainIngressBacklog(testContext(t), msgChan, sub); discontinuous || err != nil {
			t.Errorf("drain = discontinuous %v, error %v", discontinuous, err)
		}
	}()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("drain did not return")
	}
	if got := hub.decoded.Load(); got != total {
		t.Fatalf("drained messages = %d, want %d", got, total)
	}
}

func TestMyEventsHubDiscardsSessionsRevoked(t *testing.T) {
	core := &ChattoCore{logger: testCoreLogger()}
	hub := NewMyEventsModel(core).hub
	event := &evtv1.Event{
		Event: &evtv1.Event_UserSessionsRevoked{
			UserSessionsRevoked: &evtv1.UserSessionsRevokedEvent{},
		},
	}
	data, err := proto.Marshal(event)
	if err != nil {
		t.Fatalf("marshal private user event: %v", err)
	}
	msg := &nats.Msg{
		Subject: evtstream.LiveSubjectRoot + evtstream.AggregateUser + ".user-1." + evtstream.EventUserSessionsRevoked,
		Header:  nats.Header{nats.JSSequence: []string{"42"}},
		Data:    data,
	}

	if discontinuity := hub.handleLiveEVT(context.Background(), msg); discontinuity {
		t.Fatal("known private user event caused a delivery discontinuity")
	}
	if got := hub.decoded.Load(); got != 1 {
		t.Fatalf("decoded events = %d, want one validated private event", got)
	}
}

// An account deletion must not close the sessions of other users. The hub
// delivers the key-shredding request after the timeline holds the tombstones,
// keeps the stream open, and does not deliver the internal completion fact.
func TestMyEventsHubKeepsSessionsThroughAccountDeletion(t *testing.T) {
	core, _ := setupTestCore(t)
	ctx := testContext(t)
	viewer, err := core.CreateUser(ctx, SystemActorID, "shred-live-viewer", "Viewer", "password123")
	if err != nil {
		t.Fatalf("CreateUser viewer: %v", err)
	}
	author, err := core.CreateUser(ctx, SystemActorID, "shred-live-author", "Author", "password123")
	if err != nil {
		t.Fatalf("CreateUser author: %v", err)
	}
	room, err := core.CreateRoom(ctx, viewer.Id, KindChannel, "", "shred-live-room", "")
	if err != nil {
		t.Fatalf("CreateRoom: %v", err)
	}
	for _, userID := range []string{viewer.Id, author.Id} {
		if _, err := core.JoinRoom(ctx, userID, KindChannel, userID, room.Id); err != nil {
			t.Fatalf("JoinRoom %q: %v", userID, err)
		}
	}
	message, err := core.PostMessage(ctx, KindChannel, room.Id, author.Id, "must be purged", nil, "", "", nil, false)
	if err != nil {
		t.Fatalf("PostMessage: %v", err)
	}
	stream, err := core.StreamMyEventsWithOptions(ctx, viewer.Id, StreamMyEventsOptions{})
	if err != nil {
		t.Fatalf("StreamMyEvents: %v", err)
	}
	if err := core.DeleteUser(ctx, SystemActorID, author.Id); err != nil {
		t.Fatalf("DeleteUser: %v", err)
	}

	timer := time.NewTimer(5 * time.Second)
	defer timer.Stop()
	requested := false
	for {
		select {
		case envelope, ok := <-stream:
			if !ok {
				t.Fatal("account deletion closed the stream of another user")
			}
			event := envelope.EVTEvent()
			if event.GetUserKeyShredded() != nil {
				t.Fatal("hub delivered the internal key-shredding completion fact")
			}
			if event.GetUserKeyShreddingRequested().GetUserId() == author.Id {
				requested = true
				// The client reads its timelines again after this event.
				if !core.roomModel.timeline.Projection().MessageTombstoned(message.Id) {
					t.Fatal("timeline does not hold the tombstone when the request is delivered")
				}
			}
			// The deletion fact follows the request in the same operation.
			if event.GetUserAccountDeleted().GetUserId() == author.Id {
				if !requested {
					t.Fatal("account deletion arrived before the key-shredding request")
				}
				return
			}
		case <-timer.C:
			t.Fatalf("timed out waiting for account deletion events (request delivered: %t)", requested)
		}
	}
}

// On a second replica, the hub must not deliver the key-shredding request
// before its own room timeline holds the tombstones: the client reads its
// loaded timelines again when it gets the event, possibly from this replica.
// The deletion runs on the first replica, and the viewer's session on the
// second replica stays open.
func TestMyEventsHubDeliversAccountDeletionAfterReplicaTombstones(t *testing.T) {
	ns, _ := testutil.StartNATS(t)
	first := startReplica(t, ns, testCoreConfig())
	second := startReplica(t, ns, testCoreConfig())
	ctx := testContext(t)
	viewer, err := first.CreateUser(ctx, SystemActorID, "shred-replica-viewer", "Viewer", "password123")
	if err != nil {
		t.Fatalf("CreateUser viewer: %v", err)
	}
	author, err := first.CreateUser(ctx, SystemActorID, "shred-replica-author", "Author", "password123")
	if err != nil {
		t.Fatalf("CreateUser author: %v", err)
	}
	room, err := first.CreateRoom(ctx, viewer.Id, KindChannel, "", "shred-replica-room", "")
	if err != nil {
		t.Fatalf("CreateRoom: %v", err)
	}
	for _, userID := range []string{viewer.Id, author.Id} {
		if _, err := first.JoinRoom(ctx, userID, KindChannel, userID, room.Id); err != nil {
			t.Fatalf("JoinRoom %q: %v", userID, err)
		}
	}
	message, err := first.PostMessage(ctx, KindChannel, room.Id, author.Id, "must be purged", nil, "", "", nil, false)
	if err != nil {
		t.Fatalf("PostMessage: %v", err)
	}
	stream, err := second.StreamMyEventsWithOptions(ctx, viewer.Id, StreamMyEventsOptions{})
	if err != nil {
		t.Fatalf("StreamMyEvents on second replica: %v", err)
	}

	// next reads the stream until it finds an event that match accepts.
	next := func(what string, match func(*evtv1.Event) bool) {
		t.Helper()
		timer := time.NewTimer(5 * time.Second)
		defer timer.Stop()
		for {
			select {
			case envelope, ok := <-stream:
				if !ok {
					t.Fatalf("account deletion closed the stream on the second replica before %s", what)
				}
				event := envelope.EVTEvent()
				if event.GetUserKeyShredded() != nil {
					t.Fatal("hub delivered the internal key-shredding completion fact")
				}
				if match(event) {
					return
				}
			case <-timer.C:
				t.Fatalf("timed out waiting for %s", what)
			}
		}
	}

	// checkWhileHeld fails the test if the request arrives while the second
	// replica cannot apply the fact. The room timeline is a component of the
	// Server Content View projector, so the hold stops that projector.
	tombstoned := checkWhileHeld(t, second.roomModel.timeline.Projector(), func() {
		if err := first.DeleteUser(ctx, SystemActorID, author.Id); err != nil {
			t.Errorf("DeleteUser on first replica: %v", err)
		}
	}, func() bool {
		next("the key-shredding request", func(event *evtv1.Event) bool {
			return event.GetUserKeyShreddingRequested().GetUserId() == author.Id
		})
		return second.roomModel.timeline.Projection().MessageTombstoned(message.Id)
	})
	if !tombstoned {
		t.Fatal("second replica delivered the request before its timeline held the tombstone")
	}
	next("the account deletion", func(event *evtv1.Event) bool {
		return event.GetUserAccountDeleted().GetUserId() == author.Id
	})
}
