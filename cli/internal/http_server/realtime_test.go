package http_server

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/binary"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/chattocorp/chatto/cli/internal/authctx"
	"github.com/chattocorp/chatto/cli/internal/core"
	"github.com/chattocorp/chatto/cli/internal/evtstream"
	evtv1 "github.com/chattocorp/chatto/cli/internal/pb/chatto/core/evt/v1"
	realtimev1 "github.com/chattocorp/chatto/cli/internal/pb/chatto/realtime/v1"
	"github.com/chattocorp/chatto/cli/internal/publiccursor"
	"github.com/chattocorp/chatto/cli/internal/readmodel"
	"github.com/gorilla/websocket"
	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/proto"
)

func TestRealtimeAuthenticatedUserPreservesAuthenticationValidationError(t *testing.T) {
	s := &HTTPServer{}
	want := errors.New("storage unavailable")
	ctx := context.WithValue(context.Background(), authenticationValidationErrorKey{}, want)

	_, user, err := s.realtimeAuthenticatedUser(ctx, &realtimev1.RealtimeSubscribe{})
	if user != nil || !errors.Is(err, want) {
		t.Fatalf("realtimeAuthenticatedUser = (%v, %v), want (nil, %v)", user, err, want)
	}
}

func (env *wsTestEnv) dialRealtime(t testing.TB) *websocket.Conn {
	return env.dialRealtimeWithOrigin(t, "")
}

func (env *wsTestEnv) dialRealtimeWithOrigin(t testing.TB, origin string) *websocket.Conn {
	t.Helper()
	wsURL := "ws" + strings.TrimPrefix(env.server.URL, "http") + realtimePath
	header := http.Header{}
	if origin != "" {
		header.Set("Origin", origin)
	}
	for _, cookie := range env.cookieJar.Cookies(mustParseURL(env.server.URL)) {
		header.Add("Cookie", cookie.String())
	}
	conn, response, err := websocket.DefaultDialer.Dial(wsURL, header)
	if err != nil {
		if response != nil {
			t.Fatalf("Realtime WebSocket dial failed with status %d: %v", response.StatusCode, err)
		}
		t.Fatalf("Realtime WebSocket dial failed: %v", err)
	}
	t.Cleanup(func() { _ = conn.Close() })
	return conn
}

func (env *wsTestEnv) connectRealtime(t testing.TB) *websocket.Conn {
	return env.dialRealtime(t)
}

func (env *wsTestEnv) dialCompressedRealtime(t testing.TB) *websocket.Conn {
	t.Helper()
	wsURL := "ws" + strings.TrimPrefix(env.server.URL, "http") + realtimePath
	dialer := *websocket.DefaultDialer
	dialer.EnableCompression = true
	conn, response, err := dialer.Dial(wsURL, nil)
	if err != nil {
		if response != nil {
			t.Fatalf("compressed realtime WebSocket dial failed with status %d: %v", response.StatusCode, err)
		}
		t.Fatalf("compressed realtime WebSocket dial failed: %v", err)
	}
	t.Cleanup(func() { _ = conn.Close() })
	return conn
}

func sendRealtimeSubscribe(
	t testing.TB,
	conn *websocket.Conn,
	token string,
	initialState realtimev1.RealtimeInitialState,
	resumeCursor string,
) {
	t.Helper()
	subscribe := &realtimev1.RealtimeSubscribe{
		ProtocolVersion: realtimeProtocolVersion,
		InitialState:    initialState,
	}
	if token != "" {
		subscribe.BearerToken = new(token)
	}
	if resumeCursor != "" {
		subscribe.ResumeCursor = new(resumeCursor)
	}
	sendRealtimeSubscribeMessage(t, conn, subscribe)
}

func sendRealtimeSubscribeMessage(t testing.TB, conn *websocket.Conn, subscribe *realtimev1.RealtimeSubscribe) {
	t.Helper()
	data, err := proto.Marshal(subscribe)
	if err != nil {
		t.Fatalf("marshal realtime subscription: %v", err)
	}
	if err := conn.WriteMessage(websocket.BinaryMessage, data); err != nil {
		t.Fatalf("write realtime subscription: %v", err)
	}
}

func readRealtimeServerFrame(t testing.TB, conn *websocket.Conn, timeout time.Duration) (*realtimev1.RealtimeServerFrame, bool) {
	t.Helper()
	if err := conn.SetReadDeadline(time.Now().Add(timeout)); err != nil {
		t.Fatalf("set realtime read deadline: %v", err)
	}
	messageType, data, err := conn.ReadMessage()
	if err != nil {
		if timeoutError, ok := err.(interface{ Timeout() bool }); ok && timeoutError.Timeout() {
			return nil, false
		}
		t.Fatalf("read realtime server frame: %v", err)
	}
	if messageType != websocket.BinaryMessage {
		t.Fatalf("realtime message type = %d, want binary", messageType)
	}
	var frame realtimev1.RealtimeServerFrame
	if err := proto.Unmarshal(data, &frame); err != nil {
		t.Fatalf("unmarshal realtime server frame: %v", err)
	}
	return &frame, true
}

func subscribeRealtime(
	t testing.TB,
	conn *websocket.Conn,
	token string,
	initialState realtimev1.RealtimeInitialState,
	resumeCursor string,
) {
	t.Helper()
	sendRealtimeSubscribe(t, conn, token, initialState, resumeCursor)
}

func readRealtimeCaughtUp(t testing.TB, conn *websocket.Conn) *realtimev1.RealtimeCaughtUp {
	t.Helper()
	for {
		frame, ok := readRealtimeServerFrame(t, conn, 5*time.Second)
		if !ok {
			t.Fatal("timed out waiting for realtime caught_up")
		}
		if close := frame.GetClose(); close != nil {
			t.Fatalf("realtime closed before caught_up: %v", close)
		}
		if caughtUp := frame.GetCaughtUp(); caughtUp != nil {
			return caughtUp
		}
	}
}

func readPublicRealtimeEvent(t testing.TB, conn *websocket.Conn) *realtimev1.RealtimeEvent {
	t.Helper()
	for {
		frame, ok := readRealtimeServerFrame(t, conn, 5*time.Second)
		if !ok {
			t.Fatal("timed out waiting for public realtime event")
		}
		if event := frame.GetEvent(); event != nil {
			return event
		}
	}
}

func TestRealtimeDurableEventHasPublicShapeAndOpaqueCursor(t *testing.T) {
	env := setupWebSocketTestServer(t)
	viewer, err := env.core.CreateUser(env.ctx, core.SystemActorID, "cursor-user", "Cursor User", "password123")
	if err != nil {
		t.Fatalf("CreateUser: %v", err)
	}
	if _, err := env.core.UpdateUserBio(env.ctx, viewer.Id, "new bio"); err != nil {
		t.Fatalf("UpdateUserBio: %v", err)
	}
	events, _, err := env.core.EventPublisher.SubjectEvents(
		env.ctx,
		evtstream.UserAggregate(viewer.Id).Subject(evtstream.EventUserBioChanged),
	)
	if err != nil || len(events) != 1 {
		t.Fatalf("SubjectEvents = (%d, %v), want one", len(events), err)
	}
	envelope := core.NewEVTEventEnvelopeWithDeliverySeq(events[0], 42)
	frame, err := env.httpServer.realtimeServerFrameForEvent(env.ctx, viewer.Id, envelope)
	if err != nil {
		t.Fatalf("realtimeServerFrameForEvent: %v", err)
	}
	profileChanged := frame.GetEvent().GetUserProfileChanged()
	if profileChanged == nil {
		t.Fatal("realtime event omitted public user_profile_changed hint")
	}
	if profileChanged.GetUserId() != viewer.GetId() {
		t.Fatalf("profile user_id = %q, want %q", profileChanged.GetUserId(), viewer.GetId())
	}
	if fields := profileChanged.ProtoReflect().Descriptor().Fields(); fields.Len() != 1 {
		t.Fatalf("user profile hint has %d fields, want only user_id", fields.Len())
	}
	resumeCursor := frame.GetEvent().GetCursor()
	if resumeCursor == "" || resumeCursor == "42" {
		t.Fatalf("resume cursor = %q, want sealed non-empty value", resumeCursor)
	}
	payload, err := base64.RawURLEncoding.DecodeString(resumeCursor)
	if err != nil {
		t.Fatalf("decode resume cursor payload: %v", err)
	}
	if strings.Contains(string(payload), `"s":42`) || strings.Contains(string(payload), viewer.GetId()) {
		t.Fatalf("resume cursor payload does not hide its sequence: %s", payload)
	}
}

func TestRealtimeInternalDurableEventIsOmitted(t *testing.T) {
	env := setupWebSocketTestServer(t)
	event := &evtv1.Event{Id: "internal-body",
		Event: &evtv1.Event_MessageBody{MessageBody: &evtv1.MessageBodyEvent{RoomId: "room", EventId: "message"}},
	}
	_, err := env.httpServer.realtimeServerFrameForEvent(
		env.ctx,
		"viewer",
		core.NewEVTEventEnvelopeWithDeliverySeq(event, 42),
	)
	if !errors.Is(err, errRealtimeEventOmitted) {
		t.Fatalf("realtimeServerFrameForEvent() error = %v, want intentional omission", err)
	}
}

func TestRealtimeRoomGroupEventsDoNotExposeHiddenRoomIDs(t *testing.T) {
	env := setupWebSocketTestServer(t)
	owner, err := env.core.CreateUser(env.ctx, core.SystemActorID, "group-owner", "Group Owner", "password123")
	if err != nil {
		t.Fatalf("CreateUser owner: %v", err)
	}
	if err := env.core.AssignServerRole(env.ctx, core.SystemActorID, owner.GetId(), core.RoleOwner); err != nil {
		t.Fatalf("AssignServerRole: %v", err)
	}
	viewer, err := env.core.CreateUser(env.ctx, core.SystemActorID, "group-viewer", "Group Viewer", "password123")
	if err != nil {
		t.Fatalf("CreateUser viewer: %v", err)
	}
	visibleRoom, err := env.core.CreateRoom(env.ctx, owner.GetId(), core.KindChannel, "", "Visible", "")
	if err != nil {
		t.Fatalf("CreateRoom visible: %v", err)
	}
	hiddenRoom, err := env.core.CreateRoom(env.ctx, owner.GetId(), core.KindChannel, "", "Hidden", "")
	if err != nil {
		t.Fatalf("CreateRoom hidden: %v", err)
	}
	if err := env.core.DenyRoomPermission(env.ctx, core.SystemActorID, hiddenRoom.GetId(), core.RoleEveryone, core.PermRoomList); err != nil {
		t.Fatalf("DenyRoomPermission: %v", err)
	}

	hiddenAdded := &evtv1.Event{Event: &evtv1.Event_RoomAddedToGroup{
		RoomAddedToGroup: &evtv1.RoomAddedToGroupEvent{GroupId: "group", RoomId: hiddenRoom.GetId()},
	}}
	hiddenFrame, err := env.httpServer.realtimeServerFrameForEvent(env.ctx, viewer.GetId(), core.NewEVTEventEnvelopeWithDeliverySeq(hiddenAdded, 42))
	if err != nil || hiddenFrame.GetEvent().GetRoomLayoutChanged() == nil {
		t.Fatalf("hidden room-added event should be a data-free layout hint: %v, %v", hiddenFrame, err)
	}

	mixedOrder := &evtv1.Event{Event: &evtv1.Event_SidebarGroupEntriesReordered{
		SidebarGroupEntriesReordered: &evtv1.SidebarGroupEntriesReorderedEvent{
			GroupId: "group",
			Entries: []*evtv1.SidebarGroupEntry{
				{Kind: evtv1.SidebarGroupEntry_ROOM, Id: visibleRoom.GetId()},
				{Kind: evtv1.SidebarGroupEntry_ROOM, Id: hiddenRoom.GetId()},
				{Kind: evtv1.SidebarGroupEntry_SIDEBAR_LINK, Id: "link"},
			},
		},
	}}
	frame, err := env.httpServer.realtimeServerFrameForEvent(env.ctx, viewer.GetId(), core.NewEVTEventEnvelopeWithDeliverySeq(mixedOrder, 43))
	if err != nil {
		t.Fatalf("mixed room-group event: %v", err)
	}
	if frame.GetEvent().GetRoomLayoutChanged() == nil {
		t.Fatalf("expected layout hint, got %v", frame)
	}
	if fields := frame.GetEvent().GetRoomLayoutChanged().ProtoReflect().Descriptor().Fields(); fields.Len() != 0 {
		t.Fatalf("layout hint has %d fields, want no layout details", fields.Len())
	}
}

func TestRealtimeInternalEncryptedEventIsOmitted(t *testing.T) {
	env := setupWebSocketTestServer(t)
	viewer, err := env.core.CreateUser(env.ctx, core.SystemActorID, "internal-email", "Internal Email", "password123")
	if err != nil {
		t.Fatalf("CreateUser: %v", err)
	}
	event := &evtv1.Event{
		Id: "internal-email-event",
		Event: &evtv1.Event_UserVerifiedEmailAdded{
			UserVerifiedEmailAdded: &evtv1.UserVerifiedEmailAddedEvent{
				UserId: viewer.GetId(),
				EncryptedEmail: &evtv1.EncryptedUserString{
					EncryptedValue:  []byte("invalid ciphertext"),
					Nonce:           []byte("invalid nonce"),
					ContentKeyEpoch: 1,
				},
			},
		},
	}
	_, err = env.httpServer.realtimeServerFrameForEvent(
		env.ctx,
		viewer.GetId(),
		core.NewEVTEventEnvelopeWithDeliverySeq(event, 42),
	)
	if !errors.Is(err, errRealtimeEventOmitted) {
		t.Fatalf("realtimeServerFrameForEvent() error = %v, want internal event omission", err)
	}
}

func TestRealtimeRBACEventUsesNormalPermissionEvent(t *testing.T) {
	env := setupWebSocketTestServer(t)
	event := &evtv1.Event{
		Id: "rbac-change",
		Event: &evtv1.Event_RbacPermissionDenied{
			RbacPermissionDenied: &evtv1.RbacPermissionDeniedEvent{Subject: &evtv1.RbacPermissionSubject{Kind: evtv1.RbacPermissionSubjectKind_RBAC_PERMISSION_SUBJECT_KIND_USER, Id: "viewer"}},
		},
	}
	frame, err := env.httpServer.realtimeServerFrameForEvent(
		env.ctx,
		"viewer",
		core.NewEVTEventEnvelopeWithDeliverySeq(event, 42),
	)
	if err != nil {
		t.Fatalf("realtimeServerFrameForEvent() error = %v", err)
	}
	if frame.GetClose() != nil || frame.GetEvent().GetViewerPermissionsChanged() == nil {
		t.Fatalf("realtimeServerFrameForEvent() = %+v, want viewer permission event", frame)
	}
}

func TestRealtimeWebSocketCompactMentionsAndAssetRoutingSurviveReplay(t *testing.T) {
	env := setupWebSocketTestServer(t)
	ctx := env.ctx
	author, err := env.core.CreateUser(ctx, core.SystemActorID, "compact-author", "Author", "password123")
	if err != nil {
		t.Fatal(err)
	}
	viewer, err := env.core.CreateUser(ctx, core.SystemActorID, "compact-viewer", "Viewer", "password123")
	if err != nil {
		t.Fatal(err)
	}
	room, err := env.core.CreateRoom(ctx, author.Id, core.KindChannel, "", "compact-room", "")
	if err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{author.Id, viewer.Id} {
		if _, err := env.core.JoinRoom(ctx, id, core.KindChannel, id, room.Id); err != nil {
			t.Fatal(err)
		}
	}
	original, err := env.core.UploadAttachment(ctx, author.Id, room.Id, "original.bin", "application/octet-stream", bytes.NewReader([]byte("original")))
	if err != nil {
		t.Fatal(err)
	}
	failedAsset, err := env.core.UploadAttachment(ctx, author.Id, room.Id, "failed.bin", "application/octet-stream", bytes.NewReader([]byte("failed")))
	if err != nil {
		t.Fatal(err)
	}
	thumbnail, err := env.core.UploadDerivativeAttachment(ctx, original.Id, evtv1.AssetDerivativeRole_ASSET_DERIVATIVE_ROLE_THUMBNAIL, room.Id, "thumbnail.bin", "application/octet-stream", bytes.NewReader([]byte("thumbnail")))
	if err != nil {
		t.Fatal(err)
	}
	token, err := env.core.CreateAuthToken(ctx, viewer.Id)
	if err != nil {
		t.Fatal(err)
	}
	conn := env.dialRealtime(t)
	subscribeRealtime(t, conn, token, realtimev1.RealtimeInitialState_REALTIME_INITIAL_STATE_LIVE_ONLY, "")
	boundary := readRealtimeCaughtUp(t, conn).GetCursor()
	if len(boundary) != 99 {
		t.Fatalf("cursor size = %d", len(boundary))
	}
	message, err := env.core.PostMessage(ctx, core.KindChannel, room.Id, author.Id, "@compact-viewer @all hello", []string{original.Id, failedAsset.Id}, "", "", nil, false)
	if err != nil {
		t.Fatal(err)
	}
	var posted *realtimev1.RealtimeEvent
	for posted == nil {
		event := readPublicRealtimeEvent(t, conn)
		if event.GetMessagePosted() != nil {
			posted = event
		}
	}
	mentions := posted.GetMessagePosted().GetMentions()
	if len(mentions) != 2 {
		t.Fatalf("mentions = %v, want direct target and one broadcast", mentions)
	}
	for _, mention := range mentions {
		if !mention.GetIncludesViewer() {
			t.Fatal("viewer lost original mention resolution")
		}
		if direct := mention.GetDirect(); direct != nil && direct.GetUserId() != viewer.Id {
			t.Fatal("wrong direct target")
		}
	}
	// Each event is read from the receiver's socket after a real EVT append.
	live := map[string]*realtimev1.RealtimeEvent{posted.Id: posted}
	steps := []struct {
		name    string
		publish func() error
		target  func(*realtimev1.RealtimeEvent) (string, string, string)
	}{
		{"started", func() error {
			return env.core.RecordAssetProcessingStarted(ctx, core.SystemActorID, room.Id, message.Id, original.Id)
		}, func(e *realtimev1.RealtimeEvent) (string, string, string) {
			p := e.GetAssetProcessingStarted()
			return p.GetAssetId(), p.GetRoomId(), p.GetMessageEventId()
		}},
		{"failed", func() error {
			return env.core.RecordAssetProcessingFailed(ctx, core.SystemActorID, room.Id, message.Id, failedAsset.Id, evtv1.AssetProcessingFailureCode_ASSET_PROCESSING_FAILURE_CODE_PROCESSING_FAILED)
		}, func(e *realtimev1.RealtimeEvent) (string, string, string) {
			p := e.GetAssetProcessingFailed()
			return p.GetAssetId(), p.GetRoomId(), p.GetMessageEventId()
		}},
		{"succeeded", func() error {
			return env.core.RecordAssetProcessedWithHLS(ctx, core.SystemActorID, room.Id, message.Id, original.Id, 1000, 640, 360, thumbnail, nil, nil)
		}, func(e *realtimev1.RealtimeEvent) (string, string, string) {
			p := e.GetAssetProcessingSucceeded()
			return p.GetAssetId(), p.GetRoomId(), p.GetMessageEventId()
		}},
		{"deleted derivative", func() error { return env.core.RecordAssetDeleted(ctx, core.SystemActorID, room.Id, thumbnail.Id) }, func(e *realtimev1.RealtimeEvent) (string, string, string) {
			p := e.GetAssetDeleted()
			return p.GetAssetId(), p.GetRoomId(), p.GetMessageEventId()
		}},
	}
	for _, step := range steps {
		if err := step.publish(); err != nil {
			t.Fatalf("%s: %v", step.name, err)
		}
		for {
			event := readPublicRealtimeEvent(t, conn)
			assetID, roomID, messageID := step.target(event)
			if assetID == "" {
				continue
			}
			if roomID != room.Id || messageID != message.Id {
				t.Fatalf("%s: wrong asset target", step.name)
			}
			live[event.Id] = event
			break
		}
	}
	_ = conn.Close()
	resumed := env.dialRealtime(t)
	subscribeRealtime(t, resumed, token, realtimev1.RealtimeInitialState_REALTIME_INITIAL_STATE_LIVE_ONLY, boundary)
	for {
		frame, ok := readRealtimeServerFrame(t, resumed, 5*time.Second)
		if !ok {
			t.Fatal("replay timed out")
		}
		if caughtUp := frame.GetCaughtUp(); caughtUp != nil {
			if caughtUp.GetRecovery() != realtimev1.RealtimeRecovery_REALTIME_RECOVERY_RESUMED {
				t.Fatal("replay used fallback")
			}
			break
		}
		event := frame.GetEvent()
		if previous := live[event.GetId()]; previous != nil {
			// Tokens contain fresh nonces; event payloads must remain equal.
			previous.Cursor, event.Cursor = nil, nil
			if !proto.Equal(previous, event) {
				t.Fatalf("replay changed public payload: %v", event)
			}
			delete(live, event.Id)
		}
	}
	if len(live) != 0 {
		t.Fatalf("replay omitted %d expected events", len(live))
	}
}

func TestRealtimeWebSocketSnapshotLifecycle(t *testing.T) {
	env := setupWebSocketTestServer(t)
	viewer, err := env.core.CreateUser(env.ctx, core.SystemActorID, "socket-user", "Socket User", "password123")
	if err != nil {
		t.Fatalf("CreateUser: %v", err)
	}
	token, err := env.core.CreateAuthToken(env.ctx, viewer.Id)
	if err != nil {
		t.Fatalf("CreateAuthToken: %v", err)
	}
	conn := env.dialRealtime(t)
	subscribeRealtime(t, conn, token, realtimev1.RealtimeInitialState_REALTIME_INITIAL_STATE_SNAPSHOT, "")
	frame, ok := readRealtimeServerFrame(t, conn, 5*time.Second)
	snapshot := frame.GetSnapshot()
	if !ok || snapshot == nil {
		t.Fatalf("first frame = %+v, want atomic snapshot", frame)
	}
	if snapshot.GetServer() == nil || len(snapshot.GetUsers()) == 0 {
		t.Fatalf("snapshot = %+v, want server and referenced users", snapshot)
	}
	if caughtUp := readRealtimeCaughtUp(t, conn); caughtUp.GetCursor() == "" {
		t.Fatal("snapshot caught_up omitted cursor")
	}
	if got := env.httpServer.metrics.realtimeSnapshotBytes.Load(); got == 0 {
		t.Fatal("snapshot byte measurement was not recorded")
	}
}

func TestRealtimeWebSocketReplaysRoomMessageBeforeVisibilitySnapshot(t *testing.T) {
	env := setupWebSocketTestServer(t)
	ctx := env.ctx
	viewer, err := env.core.CreateUser(ctx, core.SystemActorID, "resume-viewer", "Viewer", "password123")
	require.NoError(t, err)
	token, err := env.core.CreateAuthToken(ctx, viewer.Id)
	require.NoError(t, err)
	room, err := env.core.CreateRoom(ctx, viewer.Id, core.KindChannel, "", "resume-room", "")
	require.NoError(t, err)
	_, err = env.core.JoinRoom(ctx, viewer.Id, core.KindChannel, viewer.Id, room.Id)
	require.NoError(t, err)
	plan, err := env.core.PlanRealtimeReplay(ctx, viewer.Id, "", nil)
	require.NoError(t, err)
	post := func(body string) string {
		t.Helper()
		message, err := env.core.PostMessage(ctx, core.KindChannel, room.Id, viewer.Id, body, nil, "", "", nil, false)
		require.NoError(t, err)
		return message.Id
	}

	// The first message precedes registration and is covered by the hub's
	// snapshot. It must arrive once in replay and never again in live delivery.
	first := post("before registration")
	conn := env.dialRealtime(t)
	subscribeRealtime(t, conn, token, realtimev1.RealtimeInitialState_REALTIME_INITIAL_STATE_LIVE_ONLY, plan.BoundaryCursor)
	var messages []string
	for {
		frame, ok := readRealtimeServerFrame(t, conn, 5*time.Second)
		require.True(t, ok)
		if frame.GetCaughtUp() != nil {
			break
		}
		if frame.GetEvent().GetMessagePosted() != nil {
			messages = append(messages, frame.GetEvent().Id)
		}
	}
	require.Equal(t, []string{first}, messages)
	second := post("after registration")
	for {
		event := readPublicRealtimeEvent(t, conn)
		if event.GetMessagePosted() != nil {
			require.Equal(t, second, event.Id)
			break
		}
	}
}

func TestRealtimeWebSocketCatchUpOnly(t *testing.T) {
	env := setupWebSocketTestServer(t)
	viewer, err := env.core.CreateUser(env.ctx, core.SystemActorID, "poll-viewer", "Poll Viewer", "password123")
	require.NoError(t, err)
	token, err := env.core.CreateAuthToken(env.ctx, viewer.Id)
	require.NoError(t, err)
	poll := func(cursor string, initial realtimev1.RealtimeInitialState) *websocket.Conn {
		t.Helper()
		conn := env.dialRealtime(t)
		sendRealtimeSubscribeMessage(t, conn, &realtimev1.RealtimeSubscribe{
			ProtocolVersion: realtimeProtocolVersion, BearerToken: new(token),
			ResumeCursor: new(cursor), InitialState: initial, CatchUpOnly: true,
		})
		return conn
	}
	finish := func(conn *websocket.Conn, recovery realtimev1.RealtimeRecovery) string {
		t.Helper()
		frame, ok := readRealtimeServerFrame(t, conn, 5*time.Second)
		require.True(t, ok)
		end := frame.GetCaughtUp()
		require.True(t, end.GetCatchUpOnly())
		require.Empty(t, env.httpServer.realtimeCatchUps.global)
		require.Equal(t, recovery, end.GetRecovery())
		require.NotEmpty(t, end.GetCursor())
		_, _, err := conn.ReadMessage()
		require.True(t, websocket.IsCloseError(err, websocket.CloseNormalClosure), "expected normal close, got %v", err)
		return end.GetCursor()
	}

	conn := poll("invalid", realtimev1.RealtimeInitialState_REALTIME_INITIAL_STATE_SNAPSHOT)
	frame, ok := readRealtimeServerFrame(t, conn, 5*time.Second)
	require.True(t, ok)
	require.NotNil(t, frame.GetSnapshot())
	cursor := finish(conn, realtimev1.RealtimeRecovery_REALTIME_RECOVERY_SNAPSHOT)
	const liveOnly = realtimev1.RealtimeInitialState_REALTIME_INITIAL_STATE_LIVE_ONLY
	finish(poll("", liveOnly), realtimev1.RealtimeRecovery_REALTIME_RECOVERY_LIVE_ONLY)
	cursor = finish(poll(cursor, liveOnly), realtimev1.RealtimeRecovery_REALTIME_RECOVERY_RESUMED)

	// A later poll must replay a change after the previous boundary.
	_, err = env.core.UpdateUserBio(env.ctx, viewer.Id, "after the poll")
	require.NoError(t, err)
	conn = poll(cursor, liveOnly)
	require.Equal(t, viewer.Id, readPublicRealtimeEvent(t, conn).GetUserProfileChanged().GetUserId())
	cursor = finish(conn, realtimev1.RealtimeRecovery_REALTIME_RECOVERY_RESUMED)

	// Go live from the last poll, including events committed in the gap.
	_, err = env.core.UpdateUserBio(env.ctx, viewer.Id, "before going live")
	require.NoError(t, err)
	conn = env.dialRealtime(t)
	subscribeRealtime(t, conn, token, liveOnly, cursor)
	require.Equal(t, viewer.Id, readPublicRealtimeEvent(t, conn).GetUserProfileChanged().GetUserId())
	end := readRealtimeCaughtUp(t, conn)
	require.False(t, end.GetCatchUpOnly())
	require.Equal(t, realtimev1.RealtimeRecovery_REALTIME_RECOVERY_RESUMED, end.GetRecovery())
	_, err = env.core.UpdateUserBio(env.ctx, viewer.Id, "live")
	require.NoError(t, err)
	require.Equal(t, viewer.Id, readPublicRealtimeEvent(t, conn).GetUserProfileChanged().GetUserId())
}

func TestRealtimePollRevokedDuringReplayPlanning(t *testing.T) {
	env := setupWebSocketTestServer(t)
	viewer, err := env.core.CreateUser(env.ctx, core.SystemActorID, "poll-account", "Poll Account", "password123")
	require.NoError(t, err)
	manager, err := env.core.CreateUser(env.ctx, core.SystemActorID, "poll-manager", "Poll Manager", "password123")
	require.NoError(t, err)
	require.NoError(t, env.core.GrantUserPermission(env.ctx, core.SystemActorID, manager.Id, core.PermUserManageAccounts))
	token, err := env.core.CreateAuthToken(env.ctx, viewer.Id)
	require.NoError(t, err)

	// An invalid cursor charges the replay budget after general admission.
	// Pause there, while a live request would already have a hub stream.
	planning, release := make(chan struct{}, 1), make(chan struct{})
	defer close(release)
	env.httpServer.realtimeCatchUps = newRealtimeCatchUpAdmissionWithLimits(1, 3, time.Minute, func() time.Time {
		if env.httpServer.metrics.realtimeCatchUps.Load() != 0 {
			planning <- struct{}{}
			<-release
		}
		return time.Now()
	})
	conn := env.dialRealtime(t)
	sendRealtimeSubscribeMessage(t, conn, &realtimev1.RealtimeSubscribe{
		ProtocolVersion: realtimeProtocolVersion, BearerToken: new(token),
		InitialState: realtimev1.RealtimeInitialState_REALTIME_INITIAL_STATE_SNAPSHOT,
		ResumeCursor: new("invalid"), CatchUpOnly: true,
	})
	select {
	case <-planning:
	case <-time.After(5 * time.Second):
		t.Fatal("poll did not reach replay admission")
	}
	require.Zero(t, env.core.MyEventsMetrics().ActiveStreams)
	require.NoError(t, env.core.SetUserDeactivated(env.ctx, manager.Id, viewer.Id, true))
	frame, ok := readRealtimeServerFrame(t, conn, 5*time.Second)
	require.True(t, ok)
	require.Equal(t, realtimev1.RealtimeCloseCode_REALTIME_CLOSE_CODE_AUTHENTICATION_REQUIRED, frame.GetClose().GetCode())
	require.False(t, frame.GetClose().GetReconnect())
}

func TestRealtimeWebSocketReportsActualRecoveryIncludingEmptyResume(t *testing.T) {
	env := setupWebSocketTestServer(t)
	viewer, err := env.core.CreateUser(env.ctx, core.SystemActorID, "recovery-viewer", "Recovery Viewer", "password123")
	if err != nil {
		t.Fatal(err)
	}
	token, err := env.core.CreateAuthToken(env.ctx, viewer.GetId())
	if err != nil {
		t.Fatal(err)
	}
	boundary, err := env.core.PlanRealtimeReplay(env.ctx, viewer.GetId(), "", nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, tt := range []struct {
		name, cursor string
		fallback     realtimev1.RealtimeInitialState
		want         realtimev1.RealtimeRecovery
	}{
		{"fresh live", "", realtimev1.RealtimeInitialState_REALTIME_INITIAL_STATE_LIVE_ONLY, realtimev1.RealtimeRecovery_REALTIME_RECOVERY_LIVE_ONLY},
		{"fresh snapshot", "", realtimev1.RealtimeInitialState_REALTIME_INITIAL_STATE_SNAPSHOT, realtimev1.RealtimeRecovery_REALTIME_RECOVERY_SNAPSHOT},
		{"empty resume", boundary.BoundaryCursor, realtimev1.RealtimeInitialState_REALTIME_INITIAL_STATE_SNAPSHOT, realtimev1.RealtimeRecovery_REALTIME_RECOVERY_RESUMED},
		{"bad cursor live fallback", "invalid", realtimev1.RealtimeInitialState_REALTIME_INITIAL_STATE_LIVE_ONLY, realtimev1.RealtimeRecovery_REALTIME_RECOVERY_LIVE_ONLY},
		{"bad cursor snapshot fallback", "invalid", realtimev1.RealtimeInitialState_REALTIME_INITIAL_STATE_SNAPSHOT, realtimev1.RealtimeRecovery_REALTIME_RECOVERY_SNAPSHOT},
	} {
		t.Run(tt.name, func(t *testing.T) {
			conn := env.dialRealtime(t)
			subscribeRealtime(t, conn, token, tt.fallback, tt.cursor)
			sawSnapshot := false
			for {
				frame, ok := readRealtimeServerFrame(t, conn, 5*time.Second)
				if !ok {
					t.Fatal("recovery did not finish")
				}
				if frame.GetSnapshot() != nil {
					sawSnapshot = true
				}
				if frame.GetEvent() != nil {
					t.Fatal("empty recovery unexpectedly delivered an event")
				}
				if caughtUp := frame.GetCaughtUp(); caughtUp != nil {
					if caughtUp.GetRecovery() != tt.want || caughtUp.GetCursor() == "" {
						t.Fatalf("caught_up = %v, want %v and cursor", caughtUp, tt.want)
					}
					if sawSnapshot != (tt.want == realtimev1.RealtimeRecovery_REALTIME_RECOVERY_SNAPSHOT) {
						t.Fatal("snapshot delivery disagrees with recovery outcome")
					}
					break
				}
			}
		})
	}
}

func TestRealtimeWebSocketSnapshotOmitsUnreferencedUserDirectory(t *testing.T) {
	env := setupWebSocketTestServer(t)
	viewer, err := env.core.CreateUser(env.ctx, core.SystemActorID, "snapshot-user", "Snapshot User", "password123")
	if err != nil {
		t.Fatalf("CreateUser: %v", err)
	}
	token, err := env.core.CreateAuthToken(env.ctx, viewer.Id)
	if err != nil {
		t.Fatalf("CreateAuthToken: %v", err)
	}
	unreferenced, err := env.core.CreateUser(env.ctx, core.SystemActorID, "unreferenced-user", "Unreferenced User", "password123")
	if err != nil {
		t.Fatalf("CreateUser unreferenced: %v", err)
	}
	conn := env.dialRealtime(t)
	subscribeRealtime(t, conn, token, realtimev1.RealtimeInitialState_REALTIME_INITIAL_STATE_SNAPSHOT, "")
	foundViewer := false
	frame, ok := readRealtimeServerFrame(t, conn, 5*time.Second)
	if !ok || frame.GetSnapshot() == nil {
		t.Fatalf("first frame = %+v, want snapshot", frame)
	}
	for _, member := range frame.GetSnapshot().GetUsers() {
		if member.GetUser().GetId() == unreferenced.GetId() {
			t.Fatal("snapshot disclosed unreferenced server-directory user")
		}
		if member.GetUser().GetId() == viewer.GetId() {
			foundViewer = true
		}
	}
	readRealtimeCaughtUp(t, conn)
	if !foundViewer {
		t.Fatal("snapshot omitted its viewer from referenced users")
	}
}

func TestRealtimeWebSocketSnapshotHandsOffToSubsequentBufferedEvent(t *testing.T) {
	env := setupWebSocketTestServer(t)
	viewer, err := env.core.CreateUser(env.ctx, core.SystemActorID, "snapshot-handoff-user", "Snapshot Handoff User", "password123")
	if err != nil {
		t.Fatalf("CreateUser: %v", err)
	}
	token, err := env.core.CreateAuthToken(env.ctx, viewer.GetId())
	if err != nil {
		t.Fatalf("CreateAuthToken: %v", err)
	}
	conn := env.dialRealtime(t)
	subscribeRealtime(t, conn, token, realtimev1.RealtimeInitialState_REALTIME_INITIAL_STATE_SNAPSHOT, "")
	frame, ok := readRealtimeServerFrame(t, conn, 5*time.Second)
	if !ok || frame.GetSnapshot() == nil {
		t.Fatalf("first frame = %+v, want snapshot", frame)
	}

	if _, err := env.core.UpdateUserBio(env.ctx, viewer.GetId(), "after snapshot boundary"); err != nil {
		t.Fatalf("UpdateUserBio: %v", err)
	}
	caughtUp := readRealtimeCaughtUp(t, conn)
	if caughtUp.GetCursor() == "" {
		t.Fatal("snapshot handoff omitted boundary cursor")
	}

	for {
		event := readPublicRealtimeEvent(t, conn)
		profile := event.GetUserProfileChanged()
		if profile == nil {
			continue
		}
		if profile.GetUserId() != viewer.GetId() || event.GetCursor() == "" {
			t.Fatalf("buffered event = %+v, want post-snapshot profile hint with cursor", event)
		}
		return
	}
}

func TestRealtimeWebSocketDeliversDurableViewerAndPublicPreferenceHints(t *testing.T) {
	env := setupWebSocketTestServer(t)
	owner, err := env.core.CreateUser(env.ctx, core.SystemActorID, "preference-owner", "Preference Owner", "password123")
	if err != nil {
		t.Fatalf("CreateUser owner: %v", err)
	}
	other, err := env.core.CreateUser(env.ctx, core.SystemActorID, "preference-other", "Preference Other", "password123")
	if err != nil {
		t.Fatalf("CreateUser other: %v", err)
	}
	ownerToken, err := env.core.CreateAuthToken(env.ctx, owner.GetId())
	if err != nil {
		t.Fatalf("CreateAuthToken owner: %v", err)
	}
	otherToken, err := env.core.CreateAuthToken(env.ctx, other.GetId())
	if err != nil {
		t.Fatalf("CreateAuthToken other: %v", err)
	}
	ownerConn := env.dialRealtime(t)
	subscribeRealtime(t, ownerConn, ownerToken, realtimev1.RealtimeInitialState_REALTIME_INITIAL_STATE_LIVE_ONLY, "")
	readRealtimeCaughtUp(t, ownerConn)
	otherConn := env.dialRealtime(t)
	subscribeRealtime(t, otherConn, otherToken, realtimev1.RealtimeInitialState_REALTIME_INITIAL_STATE_LIVE_ONLY, "")
	readRealtimeCaughtUp(t, otherConn)

	format := evtv1.TimeFormat_TIME_FORMAT_24H
	if _, err := env.core.UpdateUserSettings(env.ctx, owner.GetId(), core.UserSettingsInput{TimeFormat: &format}); err != nil {
		t.Fatalf("UpdateUserSettings time format: %v", err)
	}
	privateEvent := readPublicRealtimeEvent(t, ownerConn)
	if privateEvent.GetViewerPreferencesChanged() == nil || privateEvent.GetCursor() == "" {
		t.Fatalf("owner event = %+v, want cursor-bearing viewer preference hint", privateEvent)
	}

	share := true
	if _, err := env.core.UpdateUserSettings(env.ctx, owner.GetId(), core.UserSettingsInput{ShareTimezone: &share}); err != nil {
		t.Fatalf("UpdateUserSettings sharing: %v", err)
	}
	ownerEvent := readPublicRealtimeEvent(t, ownerConn)
	if ownerEvent.GetViewerPreferencesChanged() == nil || ownerEvent.GetCursor() == "" {
		t.Fatalf("owner sharing event = %+v, want cursor-bearing viewer hint", ownerEvent)
	}
	publicEvent := readPublicRealtimeEvent(t, otherConn)
	if publicEvent.GetUserProfileChanged().GetUserId() != owner.GetId() || publicEvent.GetCursor() == "" {
		t.Fatalf("other sharing event = %+v, want cursor-bearing public profile hint", publicEvent)
	}
}

func TestRealtimeWebSocketRejectsUnexpectedControlFrame(t *testing.T) {
	env := setupWebSocketTestServer(t)
	viewer, err := env.core.CreateUser(env.ctx, core.SystemActorID, "catch-up-control-user", "Catch Up Control User", "password123")
	if err != nil {
		t.Fatalf("CreateUser: %v", err)
	}
	token, err := env.core.CreateAuthToken(env.ctx, viewer.GetId())
	if err != nil {
		t.Fatalf("CreateAuthToken: %v", err)
	}
	conn := env.dialRealtime(t)
	subscribeRealtime(t, conn, token, realtimev1.RealtimeInitialState_REALTIME_INITIAL_STATE_LIVE_ONLY, "")
	readRealtimeCaughtUp(t, conn)
	sendRealtimeSubscribe(t, conn, token, realtimev1.RealtimeInitialState_REALTIME_INITIAL_STATE_LIVE_ONLY, "")

	for {
		frame, ok := readRealtimeServerFrame(t, conn, 5*time.Second)
		if !ok {
			t.Fatal("timed out waiting for unexpected control-frame rejection")
		}
		if closeFrame := frame.GetClose(); closeFrame != nil {
			if closeFrame.GetCode() != realtimev1.RealtimeCloseCode_REALTIME_CLOSE_CODE_INVALID_REQUEST || closeFrame.GetReconnect() {
				t.Fatalf("control-frame close = %+v, want terminal invalid_request", closeFrame)
			}
			return
		}
	}
}

func TestRealtimeWebSocketAuthenticationAndProtocolBoundaries(t *testing.T) {
	t.Run("rejects unauthenticated subscription", func(t *testing.T) {
		env := setupWebSocketTestServer(t)
		conn := env.dialRealtime(t)
		sendRealtimeSubscribe(t, conn, "", realtimev1.RealtimeInitialState_REALTIME_INITIAL_STATE_LIVE_ONLY, "")
		frame, ok := readRealtimeServerFrame(t, conn, 5*time.Second)
		if !ok || frame.GetClose().GetCode() != realtimev1.RealtimeCloseCode_REALTIME_CLOSE_CODE_AUTHENTICATION_REQUIRED || frame.GetClose().GetReconnect() {
			t.Fatalf("unauthenticated response = %+v, want terminal authentication_required", frame)
		}
	})

	t.Run("rejects unsupported protocol", func(t *testing.T) {
		env := setupWebSocketTestServer(t)
		conn := env.dialRealtime(t)
		sendRealtimeSubscribeMessage(t, conn, &realtimev1.RealtimeSubscribe{
			ProtocolVersion: realtimeProtocolVersion + 1,
			InitialState:    realtimev1.RealtimeInitialState_REALTIME_INITIAL_STATE_LIVE_ONLY,
		})
		frame, ok := readRealtimeServerFrame(t, conn, 5*time.Second)
		if !ok || frame.GetClose().GetCode() != realtimev1.RealtimeCloseCode_REALTIME_CLOSE_CODE_UNSUPPORTED_PROTOCOL || frame.GetClose().GetReconnect() {
			t.Fatalf("unsupported protocol response = %+v, want terminal unsupported_protocol", frame)
		}
	})

	t.Run("accepts bearer credential", func(t *testing.T) {
		env := setupWebSocketTestServer(t)
		viewer, err := env.core.CreateUser(env.ctx, core.SystemActorID, "rt-bearer", "RT Bearer", "password123")
		if err != nil {
			t.Fatalf("CreateUser: %v", err)
		}
		token, err := env.core.CreateAuthToken(env.ctx, viewer.GetId())
		if err != nil {
			t.Fatalf("CreateAuthToken: %v", err)
		}
		conn := env.dialRealtime(t)
		subscribeRealtime(t, conn, token, realtimev1.RealtimeInitialState_REALTIME_INITIAL_STATE_LIVE_ONLY, "")
		readRealtimeCaughtUp(t, conn)
	})

	t.Run("accepts same-origin cookie", func(t *testing.T) {
		env := setupWebSocketTestServer(t)
		if _, err := env.core.CreateUser(env.ctx, core.SystemActorID, "rt-cookie", "RT Cookie", "password123"); err != nil {
			t.Fatalf("CreateUser: %v", err)
		}
		env.login(t, "rt-cookie", "password123")
		conn := env.dialRealtime(t)
		subscribeRealtime(t, conn, "", realtimev1.RealtimeInitialState_REALTIME_INITIAL_STATE_LIVE_ONLY, "")
		readRealtimeCaughtUp(t, conn)
	})

	t.Run("requires bearer across origins", func(t *testing.T) {
		env := setupWebSocketTestServer(t)
		viewer, err := env.core.CreateUser(env.ctx, core.SystemActorID, "rt-cross-origin", "RT Cross Origin", "password123")
		if err != nil {
			t.Fatalf("CreateUser: %v", err)
		}
		env.login(t, "rt-cross-origin", "password123")

		cookieConn := env.dialRealtimeWithOrigin(t, "https://client.example")
		sendRealtimeSubscribe(t, cookieConn, "", realtimev1.RealtimeInitialState_REALTIME_INITIAL_STATE_LIVE_ONLY, "")
		frame, ok := readRealtimeServerFrame(t, cookieConn, 5*time.Second)
		if !ok || frame.GetClose().GetCode() != realtimev1.RealtimeCloseCode_REALTIME_CLOSE_CODE_AUTHENTICATION_REQUIRED {
			t.Fatalf("cross-origin cookie response = %+v, want authentication_required", frame)
		}

		token, err := env.core.CreateAuthToken(env.ctx, viewer.GetId())
		if err != nil {
			t.Fatalf("CreateAuthToken: %v", err)
		}
		bearerConn := env.dialRealtimeWithOrigin(t, "https://client.example")
		subscribeRealtime(t, bearerConn, token, realtimev1.RealtimeInitialState_REALTIME_INITIAL_STATE_LIVE_ONLY, "")
		readRealtimeCaughtUp(t, bearerConn)
	})
}

func TestRealtimeWebSocketClosesAtBearerExpiry(t *testing.T) {
	env := setupWebSocketTestServerWithAccessTokenTTL(t, 2*time.Second)
	viewer, err := env.core.CreateUser(env.ctx, core.SystemActorID, "rt-expiry", "RT Expiry", "password123")
	if err != nil {
		t.Fatalf("CreateUser: %v", err)
	}
	token, err := env.core.CreateAuthToken(env.ctx, viewer.GetId())
	if err != nil {
		t.Fatalf("CreateAuthToken: %v", err)
	}
	conn := env.dialRealtime(t)
	subscribeRealtime(t, conn, token, realtimev1.RealtimeInitialState_REALTIME_INITIAL_STATE_LIVE_ONLY, "")
	readRealtimeCaughtUp(t, conn)
	frame, ok := readRealtimeServerFrame(t, conn, 5*time.Second)
	if !ok || frame.GetClose().GetCode() != realtimev1.RealtimeCloseCode_REALTIME_CLOSE_CODE_AUTHENTICATION_REQUIRED || !frame.GetClose().GetReconnect() {
		t.Fatalf("expiry response = %+v, want reconnecting authentication_required", frame)
	}
}

func TestRealtimeWebSocketClosesAfterCookieRevocation(t *testing.T) {
	env := setupWebSocketTestServer(t)
	env.httpServer.realtimeCredentialCheckEvery = 25 * time.Millisecond
	if _, err := env.core.CreateUser(env.ctx, core.SystemActorID, "rt-cookie-revoke", "RT Cookie Revoke", "password123"); err != nil {
		t.Fatalf("CreateUser: %v", err)
	}
	env.login(t, "rt-cookie-revoke", "password123")
	var sessionID string
	for _, cookie := range env.cookieJar.Cookies(mustParseURL(env.server.URL)) {
		if isBrowserSessionCookieName(cookie.Name) {
			sessionID = cookie.Value
			break
		}
	}
	if sessionID == "" {
		t.Fatal("login did not set browser session cookie")
	}
	conn := env.dialRealtime(t)
	subscribeRealtime(t, conn, "", realtimev1.RealtimeInitialState_REALTIME_INITIAL_STATE_LIVE_ONLY, "")
	readRealtimeCaughtUp(t, conn)
	if err := env.core.RevokeCookieSession(env.ctx, sessionID); err != nil {
		t.Fatalf("RevokeCookieSession: %v", err)
	}
	frame, ok := readRealtimeServerFrame(t, conn, 2*time.Second)
	if !ok || frame.GetClose().GetCode() != realtimev1.RealtimeCloseCode_REALTIME_CLOSE_CODE_AUTHENTICATION_REQUIRED || frame.GetClose().GetReconnect() {
		t.Fatalf("revocation response = %+v, want terminal authentication_required", frame)
	}
}

// Privilege audit events create small resume gaps. They must not exhaust the
// stricter large-replay budget during normal use of the toggle.
func TestRealtimeRapidPrivilegedModeChangesKeepResuming(t *testing.T) {
	env := setupWebSocketTestServer(t)
	// Freeze admission time so the test cannot pass by refilling replay tokens.
	now := time.Now()
	env.httpServer.realtimeCatchUps = newRealtimeCatchUpAdmissionWithLimits(8, 3, 20*time.Second, func() time.Time { return now })
	user, err := env.core.CreateUser(env.ctx, core.SystemActorID, "rapid-privilege", "Rapid Privilege", "password123")
	if err != nil {
		t.Fatal(err)
	}
	if err := env.core.AssignServerRole(env.ctx, core.SystemActorID, user.Id, core.RoleModerator); err != nil {
		t.Fatal(err)
	}
	env.login(t, "rapid-privilege", "password123")
	var sessionID string
	for _, cookie := range env.cookieJar.Cookies(mustParseURL(env.server.URL)) {
		if isBrowserSessionCookieName(cookie.Name) {
			sessionID = cookie.Value
			break
		}
	}
	if sessionID == "" {
		t.Fatal("login did not set browser session cookie")
	}
	conn := env.dialRealtime(t)
	subscribeRealtime(t, conn, "", realtimev1.RealtimeInitialState_REALTIME_INITIAL_STATE_SNAPSHOT, "")
	cursor := readRealtimeCaughtUp(t, conn).GetCursor()
	if err := conn.Close(); err != nil {
		t.Fatal(err)
	}
	for change := range 8 {
		action := core.DeactivatePrivilegedMode
		if change%2 == 0 {
			action = core.ActivateAllPrivilegedRoles
		}
		if _, err := env.core.SetCookiePrivilegedMode(env.ctx, sessionID, action); err != nil {
			t.Fatalf("privilege change %d: %v", change, err)
		}
		conn = env.dialRealtime(t)
		subscribeRealtime(t, conn, "", realtimev1.RealtimeInitialState_REALTIME_INITIAL_STATE_SNAPSHOT, cursor)
		caughtUp := readRealtimeCaughtUp(t, conn)
		if caughtUp.GetRecovery() != realtimev1.RealtimeRecovery_REALTIME_RECOVERY_RESUMED {
			t.Fatalf("change %d recovery = %v, want resumed", change, caughtUp.GetRecovery())
		}
		cursor = caughtUp.GetCursor()
		if err := conn.Close(); err != nil {
			t.Fatal(err)
		}
	}
}

func TestRealtimeLargeReplayStillUsesStrictBudget(t *testing.T) {
	env := setupWebSocketTestServer(t)
	now := time.Now()
	env.httpServer.realtimeCatchUps = newRealtimeCatchUpAdmissionWithLimits(8, 3, 20*time.Second, func() time.Time { return now })
	user, err := env.core.CreateUser(env.ctx, core.SystemActorID, "large-replay", "Large Replay", "password123")
	if err != nil {
		t.Fatal(err)
	}
	env.login(t, "large-replay", "password123")
	conn := env.dialRealtime(t)
	subscribeRealtime(t, conn, "", realtimev1.RealtimeInitialState_REALTIME_INITIAL_STATE_SNAPSHOT, "")
	cursor := readRealtimeCaughtUp(t, conn).GetCursor()
	if err := conn.Close(); err != nil {
		t.Fatal(err)
	}
	// A 33-sequence gap exceeds the small-replay bound. Reusing this cursor
	// must consume the stricter replay bucket on every attempt.
	for index := range 33 {
		if _, err := env.core.UpdateUserBio(env.ctx, user.Id, fmt.Sprintf("revision %d", index)); err != nil {
			t.Fatal(err)
		}
	}
	for attempt := range 4 {
		conn = env.dialRealtime(t)
		subscribeRealtime(t, conn, "", realtimev1.RealtimeInitialState_REALTIME_INITIAL_STATE_SNAPSHOT, cursor)
		if attempt < 3 {
			if caughtUp := readRealtimeCaughtUp(t, conn); caughtUp.GetRecovery() != realtimev1.RealtimeRecovery_REALTIME_RECOVERY_RESUMED {
				t.Fatalf("attempt %d recovery = %v, want resumed", attempt, caughtUp.GetRecovery())
			}
		} else {
			// Admission must reject before any snapshot or event frame is sent.
			frame, ok := readRealtimeServerFrame(t, conn, 5*time.Second)
			if !ok {
				t.Fatal("rate-limited attempt did not close")
			}
			if close := frame.GetClose(); close.GetCode() != realtimev1.RealtimeCloseCode_REALTIME_CLOSE_CODE_TEMPORARILY_UNAVAILABLE || close.GetRetryAfter().AsDuration() != 20*time.Second {
				t.Fatalf("unexpected rate-limit frame: %v", frame)
			}
			if _, _, err := conn.ReadMessage(); !websocket.IsCloseError(err, websocket.CloseTryAgainLater) {
				t.Fatalf("WebSocket close = %v, want retryable close", err)
			}
		}
		if err := conn.Close(); err != nil {
			t.Fatal(err)
		}
	}
}

// Deactivation through another connection of the same session must end the
// privileged fan-out state of this socket.
func TestRealtimeWebSocketReconnectsAfterSessionPrivilegedModeDeactivation(t *testing.T) {
	env := setupWebSocketTestServer(t)
	env.httpServer.realtimeCredentialCheckEvery = 25 * time.Millisecond
	user, err := env.core.CreateUser(env.ctx, core.SystemActorID, "rt-privileged-tabs", "RT Privileged Tabs", "password123")
	if err != nil {
		t.Fatalf("CreateUser: %v", err)
	}
	if err := env.core.AssignServerRole(env.ctx, core.SystemActorID, user.Id, core.RoleModerator); err != nil {
		t.Fatal(err)
	}
	env.login(t, "rt-privileged-tabs", "password123")
	var sessionID string
	for _, cookie := range env.cookieJar.Cookies(mustParseURL(env.server.URL)) {
		if isBrowserSessionCookieName(cookie.Name) {
			sessionID = cookie.Value
			break
		}
	}
	if sessionID == "" {
		t.Fatal("login did not set browser session cookie")
	}
	if _, err := env.core.SetCookiePrivilegedMode(env.ctx, sessionID, core.ActivateAllPrivilegedRoles); err != nil {
		t.Fatalf("activate privileged mode: %v", err)
	}
	conn := env.dialRealtime(t)
	subscribeRealtime(t, conn, "", realtimev1.RealtimeInitialState_REALTIME_INITIAL_STATE_LIVE_ONLY, "")
	readRealtimeCaughtUp(t, conn)
	// Several credential checks pass while the session stays privileged.
	time.Sleep(100 * time.Millisecond)
	other, err := env.core.CreateUser(env.ctx, core.SystemActorID, "rt-privileged-peer", "RT Privileged Peer", "password123")
	if err != nil {
		t.Fatalf("CreateUser peer: %v", err)
	}
	if err := env.core.SetPresence(env.ctx, other.GetId(), core.PresenceStatusOnline); err != nil {
		t.Fatalf("SetPresence: %v", err)
	}
	if frame, ok := readRealtimeServerFrame(t, conn, 2*time.Second); !ok || frame.GetClose() != nil {
		t.Fatalf("frame before deactivation = %+v, want a live event on the open socket", frame)
	}
	if _, err := env.core.SetCookiePrivilegedMode(env.ctx, sessionID, core.DeactivatePrivilegedMode); err != nil {
		t.Fatalf("deactivate privileged mode: %v", err)
	}
	deadline := time.Now().Add(2 * time.Second)
	for {
		frame, ok := readRealtimeServerFrame(t, conn, time.Until(deadline))
		if !ok {
			t.Fatal("socket stayed open after privileged mode deactivation")
		}
		if frame.GetClose() == nil {
			continue
		}
		if frame.GetClose().GetCode() != realtimev1.RealtimeCloseCode_REALTIME_CLOSE_CODE_PRIVILEGED_MODE_EXPIRED || !frame.GetClose().GetReconnect() {
			t.Fatalf("deactivation response = %+v, want reconnecting privileged_mode_expired", frame)
		}
		return
	}
}

func TestRealtimeRevalidationDetectsRoleChangeAtSameSessionDeadline(t *testing.T) {
	env := setupWebSocketTestServerWithTTLs(t, 0, 5*time.Minute)
	user, err := env.core.CreateUser(env.ctx, core.SystemActorID, "rt-selection", "Role selection", "password123")
	require.NoError(t, err)
	require.NoError(t, env.core.AssignOwnerRole(env.ctx, user.Id))
	require.NoError(t, env.core.AssignServerRole(env.ctx, core.SystemActorID, user.Id, core.RoleModerator))
	handle, _, err := env.core.CreateCookieSession(env.ctx, user.Id, "password_login")
	require.NoError(t, err)
	deadline, err := env.core.SetCookiePrivilegedMode(env.ctx, handle, core.ActivateSelectedPrivilegedRoles, core.RoleOwner)
	require.NoError(t, err)
	env.cookieJar.SetCookies(mustParseURL(env.server.URL), []*http.Cookie{{Name: browserSessionCookieName, Value: handle}})
	conn := env.dialRealtime(t)
	// The handshake captured the owner role. Change the selection before the socket
	// subscribes so its next credential check observes only the final session state.
	_, err = env.core.SetCookiePrivilegedMode(env.ctx, handle, core.DeactivatePrivilegedMode)
	require.NoError(t, err)
	next, err := env.core.SetCookiePrivilegedMode(env.ctx, handle, core.ActivateSelectedPrivilegedRoles, core.RoleModerator)
	require.NoError(t, err)
	require.True(t, deadline.ExpiresAt.Equal(next.ExpiresAt))
	subscribeRealtime(t, conn, "", realtimev1.RealtimeInitialState_REALTIME_INITIAL_STATE_LIVE_ONLY, "")
	frame, ok := readRealtimeServerFrame(t, conn, 2*time.Second)
	require.True(t, ok)
	require.Equal(t, realtimev1.RealtimeCloseCode_REALTIME_CLOSE_CODE_PRIVILEGED_MODE_EXPIRED, frame.GetClose().GetCode())
	require.True(t, frame.GetClose().GetReconnect())
}

func TestRealtimeWebSocketClosesOnlyForRevokedBotAPIKey(t *testing.T) {
	env := setupWebSocketTestServer(t)
	owner, err := env.core.CreateUser(env.ctx, core.SystemActorID, "rt-multi-key-owner", "RT Multi-key Owner", "password123")
	if err != nil {
		t.Fatalf("CreateUser: %v", err)
	}
	allowBotCreation(t, env.ctx, env.core, owner.GetId())
	bot, err := env.core.CreateBot(env.ctx, owner.GetId(), "rt_multi_key_bot", "RT Multi-key Bot")
	if err != nil {
		t.Fatalf("CreateBot: %v", err)
	}
	first, err := env.core.CreateBotAPIKey(env.ctx, owner.GetId(), bot.User.GetId(), "First worker")
	if err != nil {
		t.Fatalf("CreateBotAPIKey first: %v", err)
	}
	second, err := env.core.CreateBotAPIKey(env.ctx, owner.GetId(), bot.User.GetId(), "Second worker")
	if err != nil {
		t.Fatalf("CreateBotAPIKey second: %v", err)
	}

	firstConn := env.dialRealtime(t)
	subscribeRealtime(t, firstConn, first.Credential, realtimev1.RealtimeInitialState_REALTIME_INITIAL_STATE_LIVE_ONLY, "")
	readRealtimeCaughtUp(t, firstConn)
	secondConn := env.dialRealtime(t)
	subscribeRealtime(t, secondConn, second.Credential, realtimev1.RealtimeInitialState_REALTIME_INITIAL_STATE_LIVE_ONLY, "")
	readRealtimeCaughtUp(t, secondConn)

	if _, err := env.core.RevokeBotAPIKey(env.ctx, owner.GetId(), bot.User.GetId(), first.KeyID); err != nil {
		t.Fatalf("RevokeBotAPIKey first: %v", err)
	}
	frame, ok := readRealtimeServerFrame(t, firstConn, 5*time.Second)
	if !ok || frame.GetClose().GetCode() != realtimev1.RealtimeCloseCode_REALTIME_CLOSE_CODE_AUTHENTICATION_REQUIRED || frame.GetClose().GetMessage() != "the bot API key is no longer valid" || frame.GetClose().GetReconnect() {
		t.Fatalf("first revoked socket frame = %+v, want terminal authentication_required", frame)
	}
	if _, err := env.core.UpdateUserBio(env.ctx, bot.User.GetId(), "second key still active"); err != nil {
		t.Fatalf("UpdateUserBio: %v", err)
	}
	for {
		event := readPublicRealtimeEvent(t, secondConn)
		if event.GetUserProfileChanged() == nil {
			continue
		}
		if event.GetUserProfileChanged().GetUserId() != bot.User.GetId() {
			t.Fatalf("second bot API key socket event = %+v, want continued delivery", event)
		}
		break
	}

	if _, err := env.core.RevokeBotAPIKey(env.ctx, owner.GetId(), bot.User.GetId(), second.KeyID); err != nil {
		t.Fatalf("RevokeBotAPIKey second: %v", err)
	}
	for {
		frame, ok = readRealtimeServerFrame(t, secondConn, 5*time.Second)
		if !ok {
			t.Fatal("timed out waiting for second bot API key revocation")
		}
		if frame.GetClose() == nil {
			continue
		}
		if frame.GetClose().GetCode() != realtimev1.RealtimeCloseCode_REALTIME_CLOSE_CODE_AUTHENTICATION_REQUIRED || frame.GetClose().GetReconnect() {
			t.Fatalf("second revoked socket frame = %+v, want terminal authentication_required", frame)
		}
		break
	}
}

func TestRealtimeWebSocketOmitsUnauthorizedRoomEventAndContinues(t *testing.T) {
	env := setupWebSocketTestServer(t)
	member, err := env.core.CreateUser(env.ctx, core.SystemActorID, "rt-member", "RT Member", "password123")
	if err != nil {
		t.Fatalf("CreateUser member: %v", err)
	}
	outsider, err := env.core.CreateUser(env.ctx, core.SystemActorID, "rt-outsider", "RT Outsider", "password123")
	if err != nil {
		t.Fatalf("CreateUser outsider: %v", err)
	}
	privateRoom, err := env.core.CreateRoom(env.ctx, member.GetId(), core.KindChannel, "", "rt-private", "")
	if err != nil {
		t.Fatalf("CreateRoom private: %v", err)
	}
	visibleRoom, err := env.core.CreateRoom(env.ctx, outsider.GetId(), core.KindChannel, "", "rt-visible", "")
	if err != nil {
		t.Fatalf("CreateRoom visible: %v", err)
	}
	for userID, roomID := range map[string]string{member.GetId(): privateRoom.GetId(), outsider.GetId(): visibleRoom.GetId()} {
		if _, err := env.core.JoinRoom(env.ctx, userID, core.KindChannel, userID, roomID); err != nil {
			t.Fatalf("JoinRoom: %v", err)
		}
	}
	token, err := env.core.CreateAuthToken(env.ctx, outsider.GetId())
	if err != nil {
		t.Fatalf("CreateAuthToken: %v", err)
	}
	conn := env.dialRealtime(t)
	subscribeRealtime(t, conn, token, realtimev1.RealtimeInitialState_REALTIME_INITIAL_STATE_LIVE_ONLY, "")
	readRealtimeCaughtUp(t, conn)

	hidden, err := env.core.PostMessage(env.ctx, core.KindChannel, privateRoom.GetId(), member.GetId(), "hidden", nil, "", "", nil, false)
	if err != nil {
		t.Fatalf("PostMessage hidden: %v", err)
	}
	visible, err := env.core.PostMessage(env.ctx, core.KindChannel, visibleRoom.GetId(), outsider.GetId(), "visible", nil, "", "", nil, false)
	if err != nil {
		t.Fatalf("PostMessage visible: %v", err)
	}
	for {
		delivery := readPublicRealtimeEvent(t, conn)
		event := delivery
		if event.GetId() == hidden.GetId() {
			t.Fatalf("outsider received unauthorized event: %+v", event)
		}
		if event.GetId() == visible.GetId() {
			if got := event.GetMessagePosted().GetBodyPlaintext(); got != "visible" {
				t.Fatalf("visible body_plaintext = %q, want visible", got)
			}
			if delivery.GetCursor() == "" {
				t.Fatal("authorized durable event omitted resume cursor")
			}
			return
		}
	}
}

func TestRealtimeWebSocketDeliversPublicCursorlessEvent(t *testing.T) {
	env := setupWebSocketTestServer(t)
	viewer, err := env.core.CreateUser(env.ctx, core.SystemActorID, "rt-typing-viewer", "RT Typing Viewer", "password123")
	if err != nil {
		t.Fatalf("CreateUser viewer: %v", err)
	}
	actor, err := env.core.CreateUser(env.ctx, core.SystemActorID, "rt-typing-actor", "RT Typing Actor", "password123")
	if err != nil {
		t.Fatalf("CreateUser actor: %v", err)
	}
	room, err := env.core.CreateRoom(env.ctx, actor.GetId(), core.KindChannel, "", "rt-typing", "")
	if err != nil {
		t.Fatalf("CreateRoom: %v", err)
	}
	for _, userID := range []string{viewer.GetId(), actor.GetId()} {
		if _, err := env.core.JoinRoom(env.ctx, userID, core.KindChannel, userID, room.GetId()); err != nil {
			t.Fatalf("JoinRoom: %v", err)
		}
	}
	token, err := env.core.CreateAuthToken(env.ctx, viewer.GetId())
	if err != nil {
		t.Fatalf("CreateAuthToken: %v", err)
	}
	conn := env.dialRealtime(t)
	subscribeRealtime(t, conn, token, realtimev1.RealtimeInitialState_REALTIME_INITIAL_STATE_LIVE_ONLY, "")
	readRealtimeCaughtUp(t, conn)
	if err := env.core.PublishTypingIndicator(env.ctx, actor.GetId(), core.KindChannel, room.GetId(), nil); err != nil {
		t.Fatalf("PublishTypingIndicator: %v", err)
	}
	for {
		delivery := readPublicRealtimeEvent(t, conn)
		typing := delivery.GetUserTyping()
		if typing == nil || delivery.GetActorId() != actor.GetId() {
			continue
		}
		if typing.GetRoomId() != room.GetId() {
			t.Fatalf("typing room = %q, want %q", typing.GetRoomId(), room.GetId())
		}
		if delivery.GetCursor() != "" {
			t.Fatal("cursorless event unexpectedly carried a resume cursor")
		}
		return
	}
}

func TestRealtimeAccountDeactivationUpdatesOtherViewersAndReplays(t *testing.T) {
	env := setupWebSocketTestServer(t)
	manager, err := env.core.CreateUser(env.ctx, core.SystemActorID, "status-manager", "Manager", "password123")
	if err != nil {
		t.Fatal(err)
	}
	target, err := env.core.CreateUser(env.ctx, core.SystemActorID, "status-target", "Target", "password123")
	if err != nil {
		t.Fatal(err)
	}
	if err := env.core.GrantUserPermission(env.ctx, core.SystemActorID, manager.Id, core.PermUserManageAccounts); err != nil {
		t.Fatal(err)
	}
	token, err := env.core.CreateAuthToken(env.ctx, manager.Id)
	if err != nil {
		t.Fatal(err)
	}
	conn := env.dialRealtime(t)
	subscribeRealtime(t, conn, token, realtimev1.RealtimeInitialState_REALTIME_INITIAL_STATE_LIVE_ONLY, "")
	readRealtimeCaughtUp(t, conn)
	if err := env.core.SetUserDeactivated(env.ctx, manager.Id, target.Id, true); err != nil {
		t.Fatal(err)
	}
	event := readPublicRealtimeEvent(t, conn)
	if event.GetUserAccountDeactivationChanged().GetUserId() != target.Id || !event.GetUserAccountDeactivationChanged().GetDeactivated() || event.GetActorId() != "" {
		t.Fatalf("unexpected event: %v", event)
	}
	cursor := event.GetCursor()
	conn.Close()
	if err := env.core.SetUserDeactivated(env.ctx, manager.Id, target.Id, false); err != nil {
		t.Fatal(err)
	}
	resumed := env.dialRealtime(t)
	subscribeRealtime(t, resumed, token, realtimev1.RealtimeInitialState_REALTIME_INITIAL_STATE_LIVE_ONLY, cursor)
	event = readPublicRealtimeEvent(t, resumed)
	if event.GetUserAccountDeactivationChanged().GetUserId() != target.Id || event.GetUserAccountDeactivationChanged().GetDeactivated() {
		t.Fatalf("unexpected reactivation replay: %v", event)
	}
}

func TestRealtimeAccountWatchRejectsCredentialAfterReactivation(t *testing.T) {
	env := setupWebSocketTestServer(t)
	viewer, err := env.core.CreateUser(env.ctx, core.SystemActorID, "watch-viewer", "Viewer", "password123")
	if err != nil {
		t.Fatal(err)
	}
	manager, err := env.core.CreateUser(env.ctx, core.SystemActorID, "watch-manager", "Manager", "password123")
	if err != nil {
		t.Fatal(err)
	}
	if err := env.core.GrantUserPermission(env.ctx, core.SystemActorID, manager.Id, core.PermUserManageAccounts); err != nil {
		t.Fatal(err)
	}
	token, err := env.core.CreateAuthToken(env.ctx, viewer.Id)
	if err != nil {
		t.Fatal(err)
	}
	ctx := authctx.WithCredential(env.ctx, authctx.RuntimeCredential{
		Kind: authctx.RuntimeCredentialKindBearerToken, UserID: viewer.Id, Handle: token,
	})
	s := &HTTPServer{core: env.core}
	if _, err := s.revalidateRealtimeCredential(ctx); err != nil {
		t.Fatal(err)
	}
	// Model a complete account transition after initial authentication but
	// before the long-lived connection registers its invalidation watch.
	for _, deactivated := range []bool{true, false} {
		if err := env.core.SetUserDeactivated(env.ctx, manager.Id, viewer.Id, deactivated); err != nil {
			t.Fatal(err)
		}
	}
	_, stop, err := s.watchRealtimeAccountAccess(ctx, viewer.Id)
	if stop != nil {
		stop()
	}
	if !errors.Is(err, core.ErrNotAuthenticated) {
		t.Fatalf("old credential accepted after reactivation: %v", err)
	}
}

func TestRealtimeEventStreamClosureDuringCredentialRevocation(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	var frames []*realtimev1.RealtimeServerFrame
	writeFrame := func(frame *realtimev1.RealtimeServerFrame) error {
		frames = append(frames, frame)
		return nil
	}
	terminateRealtimeForCredentialRevocation(func() {
		cancel()
		// Force the event loop to observe stream closure before the watcher
		// writes its terminal frame. This ordering caused the CI failure.
		closeRealtimeForEventStream(ctx, writeFrame)
	}, writeFrame, func() {})
	if len(frames) != 1 {
		t.Fatalf("got %d close frames, want only the credential close", len(frames))
	}
	if close := frames[0].GetClose(); close.GetCode() != realtimev1.RealtimeCloseCode_REALTIME_CLOSE_CODE_AUTHENTICATION_REQUIRED || close.GetReconnect() {
		t.Fatalf("close = %v, want terminal authentication_required", close)
	}
}

func TestRealtimeUnexpectedEventStreamClosure(t *testing.T) {
	var frames []*realtimev1.RealtimeServerFrame
	closeRealtimeForEventStream(context.Background(), func(frame *realtimev1.RealtimeServerFrame) error {
		frames = append(frames, frame)
		return nil
	})
	if len(frames) != 1 {
		t.Fatalf("got %d close frames, want one retryable close", len(frames))
	}
	if close := frames[0].GetClose(); close.GetCode() != realtimev1.RealtimeCloseCode_REALTIME_CLOSE_CODE_TEMPORARILY_UNAVAILABLE || !close.GetReconnect() || close.GetRetryAfter().AsDuration() != time.Second {
		t.Fatalf("close = %v, want temporarily_unavailable with retry", close)
	}
}

func TestRealtimeWebSocketClosesForAccountDeactivation(t *testing.T) {
	env := setupWebSocketTestServer(t)
	viewer, err := env.core.CreateUser(env.ctx, core.SystemActorID, "rt-deactivated", "RT Deactivated", "password123")
	if err != nil {
		t.Fatal(err)
	}
	manager, err := env.core.CreateUser(env.ctx, core.SystemActorID, "rt-manager", "RT Manager", "password123")
	if err != nil {
		t.Fatal(err)
	}
	if err := env.core.GrantUserPermission(env.ctx, core.SystemActorID, manager.GetId(), core.PermUserManageAccounts); err != nil {
		t.Fatal(err)
	}
	token, err := env.core.CreateAuthToken(env.ctx, viewer.GetId())
	if err != nil {
		t.Fatal(err)
	}
	conn := env.dialRealtime(t)
	subscribeRealtime(t, conn, token, realtimev1.RealtimeInitialState_REALTIME_INITIAL_STATE_LIVE_ONLY, "")
	readRealtimeCaughtUp(t, conn)
	if err := env.core.SetUserDeactivated(env.ctx, manager.GetId(), viewer.GetId(), true); err != nil {
		t.Fatal(err)
	}
	// Live frames can already be queued when account invalidation closes the
	// stream. Require the terminal close within one deadline, not as the next frame.
	deadline := time.Now().Add(5 * time.Second)
	for {
		frame, ok := readRealtimeServerFrame(t, conn, time.Until(deadline))
		if !ok {
			t.Fatal("deactivation did not promptly close the authenticated socket")
		}
		if frame.GetClose() == nil {
			continue
		}
		if frame.GetClose().GetCode() != realtimev1.RealtimeCloseCode_REALTIME_CLOSE_CODE_AUTHENTICATION_REQUIRED || frame.GetClose().GetReconnect() {
			t.Fatalf("deactivation close = %+v, want terminal authentication_required", frame.GetClose())
		}
		return
	}
}

func TestRealtimeWebSocketUsesCloseFrameForSessionTermination(t *testing.T) {
	env := setupWebSocketTestServer(t)
	viewer, err := env.core.CreateUser(env.ctx, core.SystemActorID, "rt-terminated", "RT Terminated", "password123")
	if err != nil {
		t.Fatalf("CreateUser: %v", err)
	}
	token, err := env.core.CreateAuthToken(env.ctx, viewer.GetId())
	if err != nil {
		t.Fatalf("CreateAuthToken: %v", err)
	}
	conn := env.dialRealtime(t)
	subscribeRealtime(t, conn, token, realtimev1.RealtimeInitialState_REALTIME_INITIAL_STATE_LIVE_ONLY, "")
	readRealtimeCaughtUp(t, conn)

	if err := env.core.PublishSessionTerminated(env.ctx, viewer.GetId(), "admin_boot"); err != nil {
		t.Fatalf("PublishSessionTerminated: %v", err)
	}
	frame, ok := readRealtimeServerFrame(t, conn, 5*time.Second)
	if !ok {
		t.Fatal("timed out waiting for session-termination close")
	}
	closeFrame := frame.GetClose()
	if closeFrame == nil {
		t.Fatalf("frame = %T, want close", frame.GetFrame())
	}
	if closeFrame.GetCode() != realtimev1.RealtimeCloseCode_REALTIME_CLOSE_CODE_SESSION_TERMINATED {
		t.Fatalf("close code = %v, want SESSION_TERMINATED", closeFrame.GetCode())
	}
	if closeFrame.GetReconnect() {
		t.Fatal("session-termination close unexpectedly permits reconnect")
	}
}

func TestRealtimeWebSocketExpiredCursorUsesSnapshotFallback(t *testing.T) {
	env := setupWebSocketTestServer(t)
	viewer, err := env.core.CreateUser(env.ctx, core.SystemActorID, "rt-expired", "RT Expired", "password123")
	if err != nil {
		t.Fatalf("CreateUser: %v", err)
	}
	token, err := env.core.CreateAuthToken(env.ctx, viewer.GetId())
	if err != nil {
		t.Fatalf("CreateAuthToken: %v", err)
	}
	boundaryConn := env.dialRealtime(t)
	subscribeRealtime(t, boundaryConn, token, realtimev1.RealtimeInitialState_REALTIME_INITIAL_STATE_LIVE_ONLY, "")
	boundary := readRealtimeCaughtUp(t, boundaryConn).GetCursor()
	_ = boundaryConn.Close()

	payload, err := publiccursor.Open("test-core-secret", "chatto-realtime-resume-v4", "all-events\x00"+viewer.GetId(), boundary)
	if err != nil {
		t.Fatal(err)
	}
	if len(payload) != 33 {
		t.Fatalf("unexpected cursor payload size: %d", len(payload))
	}
	issuedAt := time.Now().Add(-16 * time.Minute)
	// The compact record stores its issue time at bytes 9..16. Lifetime is
	// fixed by the payload version, so there is no separate expiry field.
	binary.BigEndian.PutUint64(payload[9:17], uint64(issuedAt.Unix()))
	expired, err := publiccursor.Seal("test-core-secret", "chatto-realtime-resume-v4", "all-events\x00"+viewer.GetId(), payload)
	if err != nil {
		t.Fatal(err)
	}

	conn := env.dialRealtime(t)
	subscribeRealtime(t, conn, token, realtimev1.RealtimeInitialState_REALTIME_INITIAL_STATE_SNAPSHOT, expired)
	frame, ok := readRealtimeServerFrame(t, conn, 5*time.Second)
	if !ok || frame.GetSnapshot() == nil {
		t.Fatalf("expired cursor response = %+v, want snapshot fallback", frame)
	}
	readRealtimeCaughtUp(t, conn)
}

func TestRealtimeWebSocketNegotiatedCompressionSupportsLargeFrames(t *testing.T) {
	env := setupWebSocketTestServer(t)
	viewer, err := env.core.CreateUser(env.ctx, core.SystemActorID, "rt-compression", "RT Compression", "password123")
	if err != nil {
		t.Fatalf("CreateUser: %v", err)
	}
	token, err := env.core.CreateAuthToken(env.ctx, viewer.GetId())
	if err != nil {
		t.Fatalf("CreateAuthToken: %v", err)
	}
	conn := env.dialCompressedRealtime(t)
	subscribeRealtime(t, conn, token, realtimev1.RealtimeInitialState_REALTIME_INITIAL_STATE_LIVE_ONLY, "")
	readRealtimeCaughtUp(t, conn)
	room, err := env.core.CreateRoom(env.ctx, viewer.GetId(), core.KindChannel, "", "compression-room", "")
	if err != nil {
		t.Fatalf("CreateRoom: %v", err)
	}
	if _, err := env.core.JoinRoom(env.ctx, viewer.GetId(), core.KindChannel, viewer.GetId(), room.GetId()); err != nil {
		t.Fatalf("JoinRoom: %v", err)
	}
	body := strings.Repeat("0123456789abcdef", 256)
	posted, err := env.core.PostMessage(env.ctx, core.KindChannel, room.GetId(), viewer.GetId(), body, nil, "", "", nil, false)
	if err != nil {
		t.Fatalf("PostMessage: %v", err)
	}
	for {
		event := readPublicRealtimeEvent(t, conn)
		if event.GetId() != posted.GetId() {
			continue
		}
		if event.GetMessagePosted().GetBodyPlaintext() != body {
			t.Fatalf("large compressed event = %+v, want complete message", event)
		}
		break
	}
}

func TestShouldCompressRealtimeFrame(t *testing.T) {
	if shouldCompressRealtimeFrame(false, realtimeCompressionMinBytes) {
		t.Fatal("disabled compression was selected")
	}
	if shouldCompressRealtimeFrame(true, realtimeCompressionMinBytes-1) {
		t.Fatal("small frame was selected for compression")
	}
	if !shouldCompressRealtimeFrame(true, realtimeCompressionMinBytes) {
		t.Fatal("large frame did not select compression")
	}
}

func TestPrivilegedModeExpiryCancelsAuthorizationAndRequestsReconnect(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	var written *realtimev1.RealtimeServerFrame
	closed := false

	terminateRealtimeForPrivilegedModeExpiry(
		cancel,
		func(frame *realtimev1.RealtimeServerFrame) error {
			written = frame
			return nil
		},
		func() { closed = true },
	)

	select {
	case <-ctx.Done():
	default:
		t.Fatal("authorized context remained active at the privileged-mode deadline")
	}
	if !closed {
		t.Fatal("connection remained open at the privileged-mode deadline")
	}
	if written.GetClose().GetCode() != realtimev1.RealtimeCloseCode_REALTIME_CLOSE_CODE_PRIVILEGED_MODE_EXPIRED || !written.GetClose().GetReconnect() {
		t.Fatalf("expiry frame = %+v, want reconnecting privileged_mode_expired", written)
	}
}

// A cookie session cannot renew itself, so a failed user lookup for a valid
// session must ask the browser to reconnect instead of to sign in again.
func TestRealtimeWebSocketReportsCookieUserLookupFailureAsTemporary(t *testing.T) {
	env := setupWebSocketTestServer(t)
	if _, err := env.core.CreateUser(env.ctx, core.SystemActorID, "rt-cookie-lookup", "RT Cookie Lookup", "password123"); err != nil {
		t.Fatalf("CreateUser: %v", err)
	}
	env.login(t, "rt-cookie-lookup", "password123")
	env.httpServer.credentialUserLookup = func(context.Context, string) (*readmodel.User, error) {
		return nil, errors.New("key store unavailable")
	}

	conn := env.dialRealtime(t)
	subscribeRealtime(t, conn, "", realtimev1.RealtimeInitialState_REALTIME_INITIAL_STATE_LIVE_ONLY, "")
	frame, ok := readRealtimeServerFrame(t, conn, 2*time.Second)
	if !ok || frame.GetClose().GetCode() != realtimev1.RealtimeCloseCode_REALTIME_CLOSE_CODE_TEMPORARILY_UNAVAILABLE || !frame.GetClose().GetReconnect() {
		t.Fatalf("user lookup failure response = %+v, want reconnecting temporarily_unavailable", frame)
	}

	env.httpServer.credentialUserLookup = nil
	conn = env.dialRealtime(t)
	subscribeRealtime(t, conn, "", realtimev1.RealtimeInitialState_REALTIME_INITIAL_STATE_LIVE_ONLY, "")
	readRealtimeCaughtUp(t, conn)
}

// The periodic credential validation of a realtime connection uses the fast
// auth generation check inside the auth generation check window, as request
// validation does (ADR-127 section 5).
func TestRealtimeCredentialRevalidationIsFastInsideWindow(t *testing.T) {
	env := setupWebSocketTestServer(t)
	user, err := env.core.CreateUser(env.ctx, core.SystemActorID, "strict-realtime", "Strict Realtime", "password123")
	if err != nil {
		t.Fatal(err)
	}
	cookie, _, err := env.core.CreateCookieSession(env.ctx, user.Id, "password_login")
	if err != nil {
		t.Fatal(err)
	}
	token, err := env.core.CreateAuthToken(env.ctx, user.Id)
	if err != nil {
		t.Fatal(err)
	}
	s := &HTTPServer{core: env.core}
	for name, credential := range map[string]authctx.RuntimeCredential{
		"cookie": {Kind: authctx.RuntimeCredentialKindCookieSession, UserID: user.Id, Handle: cookie},
		"bearer": {Kind: authctx.RuntimeCredentialKindBearerToken, UserID: user.Id, Handle: token},
	} {
		t.Run(name, func(t *testing.T) {
			// Issuance started a window, so request validation is fast.
			before := env.core.AuthGenerationCheckMetrics()
			if _, err := env.core.ValidateCookieCredential(env.ctx, cookie); err != nil {
				t.Fatal(err)
			}
			if after := env.core.AuthGenerationCheckMetrics(); after.Fast != before.Fast+1 {
				t.Fatalf("request validation: fast checks %d -> %d, want one fast check", before.Fast, after.Fast)
			}

			before = env.core.AuthGenerationCheckMetrics()
			if _, err := s.revalidateRealtimeCredential(authctx.WithCredential(env.ctx, credential)); err != nil {
				t.Fatal(err)
			}
			after := env.core.AuthGenerationCheckMetrics()
			if after.Fast != before.Fast+1 || after.Strict["path"] != before.Strict["path"] {
				t.Fatalf("realtime revalidation: fast %d -> %d, strict path %d -> %d; want one fast check", before.Fast, after.Fast, before.Strict["path"], after.Strict["path"])
			}

			// Connection setup registers the account watch with the same check.
			before = env.core.AuthGenerationCheckMetrics()
			_, stop, err := s.watchRealtimeAccountAccess(authctx.WithCredential(env.ctx, credential), user.Id)
			if err != nil {
				t.Fatal(err)
			}
			stop()
			after = env.core.AuthGenerationCheckMetrics()
			if after.Fast != before.Fast+1 || after.Strict["path"] != before.Strict["path"] {
				t.Fatalf("connection setup: fast %d -> %d, strict path %d -> %d; want one fast check", before.Fast, after.Fast, before.Strict["path"], after.Strict["path"])
			}
		})
	}
}

// waitForAuthProjection waits until the User Auth projection has applied the
// newest auth generation events of the user. A validation after it reads the
// current auth generation, also inside the auth generation check window.
func waitForAuthProjection(t *testing.T, ctx context.Context, c *core.ChattoCore, userID string) {
	t.Helper()
	if _, err := c.CurrentAuthGeneration(ctx, userID); err != nil {
		t.Fatalf("CurrentAuthGeneration: %v", err)
	}
}

func TestLogoutSessionScope(t *testing.T) {
	for _, mode := range []string{"plain", "all", "refresh_all", "missing", "invalid", "revoked", "invalid_refresh"} {
		t.Run(mode, func(t *testing.T) {
			env := setupWebSocketTestServer(t)
			user, err := env.core.CreateUser(env.ctx, core.SystemActorID, "logout-scope", "Logout Scope", "password123")
			require.NoError(t, err)
			first, err := env.core.CreateAuthToken(env.ctx, user.Id)
			require.NoError(t, err)
			second, err := env.core.CreateAuthToken(env.ctx, user.Id)
			require.NoError(t, err)
			conn := env.dialRealtime(t)
			subscribeRealtime(t, conn, second, realtimev1.RealtimeInitialState_REALTIME_INITIAL_STATE_LIVE_ONLY, "")
			readRealtimeCaughtUp(t, conn)
			body := "{}"
			if mode != "plain" {
				body = `{"allSessions":true}`
			}
			if mode == "refresh_all" {
				credentials, err := env.core.CreateBearerSessionWithSource(env.ctx, user.Id, "password_login")
				require.NoError(t, err)
				body = fmt.Sprintf(`{"allSessions":true,"refreshToken":%q}`, credentials.RefreshToken)
				first = ""
			}
			if mode == "missing" {
				first = ""
			}
			if mode == "invalid_refresh" {
				first = ""
				body = `{"allSessions":true,"refreshToken":"invalid"}`
			}
			if mode == "invalid" {
				first = "invalid"
			}
			if mode == "revoked" {
				_, _, err = env.core.RevokePresentedRuntimeCredentialWithReason(env.ctx, first, core.AuthTokenPresentationBearer, "logout")
				require.NoError(t, err)
			}
			req, err := http.NewRequest(http.MethodPost, env.server.URL+"/auth/logout", strings.NewReader(body))
			require.NoError(t, err)
			req.Header.Set("Content-Type", "application/json")
			req.Header.Set("Authorization", "Bearer "+first)
			resp, err := http.DefaultClient.Do(req)
			require.NoError(t, err)
			resp.Body.Close()
			if mode == "plain" || mode == "all" || mode == "refresh_all" {
				require.Equal(t, http.StatusOK, resp.StatusCode)
			} else {
				require.Equal(t, http.StatusUnauthorized, resp.StatusCode)
			}
			waitForAuthProjection(t, env.ctx, env.core, user.Id)
			if mode == "plain" {
				_, err = env.core.ValidateAuthToken(env.ctx, first)
				require.ErrorIs(t, err, core.ErrAuthTokenNotFound)
			}
			_, err = env.core.ValidateAuthToken(env.ctx, second)
			if mode == "all" || mode == "refresh_all" {
				require.ErrorIs(t, err, core.ErrAuthTokenNotFound)
			} else {
				require.NoError(t, err)
				// An ordered user-scoped termination is the sentinel. If plain logout
				// emitted one, its earlier reason is observed instead. No sleeps needed.
				require.NoError(t, env.core.PublishSessionTerminated(env.ctx, user.Id, "test_sentinel"))
			}
			frame, ok := readRealtimeServerFrame(t, conn, 5*time.Second)
			require.True(t, ok)
			require.NotNil(t, frame.GetClose())
			require.Equal(t, realtimev1.RealtimeCloseCode_REALTIME_CLOSE_CODE_SESSION_TERMINATED, frame.GetClose().GetCode())
			// The close payload carries the termination reason in its message.
			want := "test_sentinel"
			if mode == "all" || mode == "refresh_all" {
				want = "logout_all"
			}
			require.Equal(t, "session terminated: "+want, frame.GetClose().GetMessage())
		})
	}
}

func TestLogoutScopedRefreshToken(t *testing.T) {
	for _, all := range []bool{false, true} {
		t.Run(fmt.Sprint(all), func(t *testing.T) {
			env := setupWebSocketTestServer(t)
			user, err := env.core.CreateUser(env.ctx, core.SystemActorID, "scoped-logout", "Scoped Logout", "password123")
			require.NoError(t, err)
			generation, err := env.core.CurrentAuthGeneration(env.ctx, user.Id)
			require.NoError(t, err)
			scoped, err := env.core.CreateOAuthBearerSessionForClientGrant(env.ctx, user.Id, "https://client.example.test", "https://server.example.test/mcp", []string{"chatto:rooms:read"}, generation)
			require.NoError(t, err)
			other, err := env.core.CreateAuthToken(env.ctx, user.Id)
			require.NoError(t, err)
			conn := env.dialRealtime(t)
			subscribeRealtime(t, conn, other, realtimev1.RealtimeInitialState_REALTIME_INITIAL_STATE_LIVE_ONLY, "")
			readRealtimeCaughtUp(t, conn)
			body := fmt.Sprintf(`{"allSessions":%t,"refreshToken":%q}`, all, scoped.RefreshToken)
			resp, err := http.Post(env.server.URL+"/auth/logout", "application/json", strings.NewReader(body))
			require.NoError(t, err)
			resp.Body.Close()
			wantStatus := http.StatusOK
			if all {
				wantStatus = http.StatusUnauthorized
			}
			require.Equal(t, wantStatus, resp.StatusCode)
			waitForAuthProjection(t, env.ctx, env.core, user.Id)
			_, err = env.core.ValidateAuthToken(env.ctx, other)
			require.NoError(t, err)
			_, err = env.core.ValidatePresentedRuntimeCredential(env.ctx, scoped.AccessToken, core.AuthTokenPresentationResourceBearer)
			if all {
				require.NoError(t, err)
			} else {
				require.ErrorIs(t, err, core.ErrAuthTokenNotFound)
			}
			// Neither a rejected global request nor scoped logout may terminate
			// another session. An ordered sentinel detects an earlier close.
			require.NoError(t, env.core.PublishSessionTerminated(env.ctx, user.Id, "test_sentinel"))
			frame, ok := readRealtimeServerFrame(t, conn, 5*time.Second)
			require.True(t, ok)
			require.Equal(t, "session terminated: test_sentinel", frame.GetClose().GetMessage())
		})
	}
}

// An account deletion keeps the connection of another user open. The viewer
// gets user_account_deleted with a resume cursor and no close frame, and a
// resume from before the deletion replays the event without a snapshot.
func TestRealtimeAccountDeletionKeepsConnectionAndResumes(t *testing.T) {
	env := setupWebSocketTestServer(t)
	viewer, err := env.core.CreateUser(env.ctx, core.SystemActorID, "deletion-viewer", "Viewer", "password123")
	require.NoError(t, err)
	author, err := env.core.CreateUser(env.ctx, core.SystemActorID, "deletion-author", "Author", "password123")
	require.NoError(t, err)
	room, err := env.core.CreateRoom(env.ctx, viewer.Id, core.KindChannel, "", "deletion-room", "")
	require.NoError(t, err)
	for _, userID := range []string{viewer.Id, author.Id} {
		_, err = env.core.JoinRoom(env.ctx, userID, core.KindChannel, userID, room.Id)
		require.NoError(t, err)
	}
	_, err = env.core.PostMessage(env.ctx, core.KindChannel, room.Id, author.Id, "must be purged", nil, "", "", nil, false)
	require.NoError(t, err)
	token, err := env.core.CreateAuthToken(env.ctx, viewer.Id)
	require.NoError(t, err)

	conn := env.dialRealtime(t)
	subscribeRealtime(t, conn, token, realtimev1.RealtimeInitialState_REALTIME_INITIAL_STATE_SNAPSHOT, "")
	before := readRealtimeCaughtUp(t, conn).GetCursor()
	require.NotEmpty(t, before)

	require.NoError(t, env.core.DeleteUser(env.ctx, core.SystemActorID, author.Id))

	// The request and the deletion fact both map to user_account_deleted. The
	// viewer also gets the author's leave. No frame closes the connection.
	deletions := 0
	for deletions < 2 {
		frame, ok := readRealtimeServerFrame(t, conn, 5*time.Second)
		require.True(t, ok, "timed out after %d account-deleted events", deletions)
		require.Nil(t, frame.GetClose(), "account deletion closed another user's connection")
		require.Nil(t, frame.GetSnapshot())
		if deleted := frame.GetEvent().GetUserAccountDeleted(); deleted != nil {
			require.Equal(t, author.Id, deleted.GetUserId())
			require.NotEmpty(t, frame.GetEvent().GetCursor())
			deletions++
		}
	}

	resumed := env.dialRealtime(t)
	subscribeRealtime(t, resumed, token, realtimev1.RealtimeInitialState_REALTIME_INITIAL_STATE_SNAPSHOT, before)
	replayed := 0
	for {
		frame, ok := readRealtimeServerFrame(t, resumed, 5*time.Second)
		require.True(t, ok, "timed out waiting for resumed caught_up")
		require.Nil(t, frame.GetClose())
		require.Nil(t, frame.GetSnapshot(), "resume across an account deletion sent a snapshot")
		if frame.GetEvent().GetUserAccountDeleted().GetUserId() == author.Id {
			replayed++
		}
		if caughtUp := frame.GetCaughtUp(); caughtUp != nil {
			require.Equal(t, realtimev1.RealtimeRecovery_REALTIME_RECOVERY_RESUMED, caughtUp.GetRecovery())
			break
		}
	}
	require.Equal(t, 2, replayed)
}

// The removed viewer must receive the closing event even after access ends.
// Check the public WebSocket payload both live and after resuming the stream.
func TestRealtimeRoomDeparturePrivacy(t *testing.T) {
	t.Run("removal", func(t *testing.T) { testRealtimeRoomDeparturePrivacy(t, false) })
	t.Run("suspension", func(t *testing.T) { testRealtimeRoomDeparturePrivacy(t, true) })
}

func testRealtimeRoomDeparturePrivacy(t *testing.T, suspend bool) {
	env := setupWebSocketTestServer(t)
	ctx := env.ctx
	manager, err := env.core.CreateUser(ctx, core.SystemActorID, "departure-manager", "Manager", "password123")
	require.NoError(t, err)
	target, err := env.core.CreateUser(ctx, core.SystemActorID, "departure-target", "Target", "password123")
	require.NoError(t, err)
	room, err := env.core.CreateRoom(ctx, core.SystemActorID, core.KindChannel, "", "departure", "")
	require.NoError(t, err)
	_, err = env.core.JoinRoom(ctx, target.Id, core.KindChannel, target.Id, room.Id)
	require.NoError(t, err)
	require.NoError(t, env.core.GrantUserRoomPermission(ctx, core.SystemActorID, room.Id, manager.Id, core.PermRoomMemberRemove))
	token, err := env.core.CreateAuthToken(ctx, target.Id)
	require.NoError(t, err)
	const live = realtimev1.RealtimeInitialState_REALTIME_INITIAL_STATE_LIVE_ONLY
	conn := env.dialRealtime(t)
	subscribeRealtime(t, conn, token, live, "")
	cursor := readRealtimeCaughtUp(t, conn).GetCursor()
	require.NotEmpty(t, cursor)

	const reason = "private moderation detail"
	require.NoError(t, env.core.RoomCommands().RemoveUser(ctx, core.RoomRemoveUserInput{
		ActorID: manager.Id, RoomID: room.Id, UserID: target.Id, Reason: reason, Suspension: suspend,
	}))
	check := func(conn *websocket.Conn) string {
		t.Helper()
		event := readPublicRealtimeEvent(t, conn)
		require.Equal(t, room.Id, event.GetUserLeftRoom().GetRoomId())
		require.Equal(t, target.Id, event.GetActorId())
		wire, err := proto.Marshal(event)
		require.NoError(t, err)
		require.False(t, bytes.Contains(wire, []byte(manager.Id)))
		require.False(t, bytes.Contains(wire, []byte(reason)))
		return event.GetId()
	}
	id := check(conn)
	require.NotEmpty(t, id)
	require.NoError(t, conn.Close())
	resumed := env.dialRealtime(t)
	subscribeRealtime(t, resumed, token, live, cursor)
	require.Equal(t, id, check(resumed))
	frame, ok := readRealtimeServerFrame(t, resumed, 5*time.Second)
	require.True(t, ok)
	require.Equal(t, realtimev1.RealtimeRecovery_REALTIME_RECOVERY_RESUMED, frame.GetCaughtUp().GetRecovery())
}
