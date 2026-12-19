package connectapi

import (
	"bytes"
	"context"
	"errors"
	"github.com/chattocorp/chatto/cli/internal/pb/chatto/core/notification/v1"
	"github.com/chattocorp/chatto/cli/internal/pb/chatto/core/runtime_state/v1"
	"slices"
	"strings"
	"testing"
	"time"

	"connectrpc.com/connect"
	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/chattocorp/chatto/cli/internal/core"
	"github.com/chattocorp/chatto/cli/internal/encryption"
	"github.com/chattocorp/chatto/cli/internal/evtstream"
	apiv1 "github.com/chattocorp/chatto/cli/internal/pb/chatto/api/v1"
	evtv1 "github.com/chattocorp/chatto/cli/internal/pb/chatto/core/evt/v1"
	"google.golang.org/protobuf/types/known/fieldmaskpb"
)

func TestThreadSlowModeViewerStateAndRoomPatch(t *testing.T) {
	env := newConnectAPITestEnv(t)
	room := env.createJoinedRoom("thread-slow-mode-api")
	manager, err := env.core.CreateUser(env.ctx, core.SystemActorID, "thread-settings-manager", "Manager", "password")
	require.NoError(t, err)
	_, err = env.core.JoinRoom(env.ctx, manager.Id, core.KindChannel, manager.Id, room.Id)
	require.NoError(t, err)
	env.grantRoomManage(t, room.Id, manager.Id)
	managerCtx := withCaller(env.ctx, manager)
	root := env.post(room.Id, env.viewer.Id, "root with no replies", "")
	updated, err := env.rooms.UpdateRoom(managerCtx, connect.NewRequest(&apiv1.UpdateRoomRequest{
		RoomId: room.Id, SlowModeSeconds: new(uint32(30)), ThreadSlowModeSeconds: new(uint32(60)),
	}))
	require.NoError(t, err)
	require.Equal(t, uint32(60), updated.Msg.Room.GetThreadSlowModeSeconds())
	ctx := withCaller(env.ctx, env.viewer)
	page, err := env.threads.GetThreadEvents(ctx, connect.NewRequest(&apiv1.GetThreadEventsRequest{RoomId: room.Id, ThreadRootEventId: root.Id}))
	require.NoError(t, err)
	deadline := root.CreatedAt.AsTime().Add(time.Minute)
	require.Equal(t, deadline, page.Msg.ViewerState.SlowModeNextPostAt.AsTime())
	message := timelinePageEvent(page.Msg.Page, root.Id).GetMessagePosted().GetMessage()
	require.Equal(t, deadline, message.ViewerState.ThreadSlowModeNextPostAt.AsTime())
	around, err := env.threads.GetThreadEventsAround(ctx, connect.NewRequest(&apiv1.GetThreadEventsAroundRequest{RoomId: room.Id, ThreadRootEventId: root.Id, EventId: root.Id}))
	require.NoError(t, err)
	require.Equal(t, deadline, around.Msg.ViewerState.SlowModeNextPostAt.AsTime())
	cleared, err := env.rooms.UpdateRoom(managerCtx, connect.NewRequest(&apiv1.UpdateRoomRequest{
		RoomId: room.Id, UpdateMask: &fieldmaskpb.FieldMask{Paths: []string{"thread_slow_mode_seconds"}},
	}))
	require.NoError(t, err)
	require.NotNil(t, cleared.Msg.Room.ThreadSlowModeSeconds)
	require.Zero(t, cleared.Msg.Room.GetThreadSlowModeSeconds())
	require.Equal(t, uint32(30), cleared.Msg.Room.SlowModeSeconds)
	page, err = env.threads.GetThreadEvents(ctx, connect.NewRequest(&apiv1.GetThreadEventsRequest{RoomId: room.Id, ThreadRootEventId: root.Id}))
	require.NoError(t, err)
	require.NotNil(t, page.Msg.ViewerState)
	require.Nil(t, page.Msg.ViewerState.SlowModeNextPostAt)
	// A new response must pick up settings changed after an Off response.
	// Multiple replies exercise concurrent hydration of one cached deadline.
	posts := []*evtv1.Event{root}
	for range 16 {
		posts = append(posts, env.post(room.Id, env.viewer.Id, "follow-up", root.Id))
	}
	_, err = env.rooms.UpdateRoom(managerCtx, connect.NewRequest(&apiv1.UpdateRoomRequest{
		RoomId: room.Id, ThreadSlowModeSeconds: new(uint32(60)),
	}))
	require.NoError(t, err)
	page, err = env.threads.GetThreadEvents(ctx, connect.NewRequest(&apiv1.GetThreadEventsRequest{RoomId: room.Id, ThreadRootEventId: root.Id}))
	require.NoError(t, err)
	deadline = posts[len(posts)-1].CreatedAt.AsTime().Add(time.Minute)
	require.Equal(t, deadline, page.Msg.ViewerState.SlowModeNextPostAt.AsTime())
	for _, post := range posts {
		message := timelinePageEvent(page.Msg.Page, post.Id).GetMessagePosted().GetMessage()
		require.Equal(t, deadline, message.GetViewerState().GetThreadSlowModeNextPostAt().AsTime())
	}
}

func TestTimelineIncludesDistinguishMissingAndDeletedUsers(t *testing.T) {
	env := newConnectAPITestEnv(t)
	user, err := env.core.CreateUser(env.ctx, core.SystemActorID, "timeline-includes", "Timeline Includes", "password")
	if err != nil {
		t.Fatalf("CreateUser: %v", err)
	}

	read := func() map[string]*apiv1.User {
		t.Helper()
		users, err := (&timelineHydrator{
			api:     env.api,
			ctx:     env.ctx,
			userIDs: map[string]struct{}{user.Id: {}, "not-projected": {}},
		}).users()
		if err != nil {
			t.Fatalf("hydrate timeline users: %v", err)
		}
		return users
	}

	users := read()
	if users[user.Id] == nil || users[user.Id].GetDeleted() {
		t.Fatalf("active user reference = %+v, want active", users[user.Id])
	}
	if _, exists := users["not-projected"]; exists {
		t.Fatal("missing projection was included as a deleted account")
	}

	if err := env.core.DeleteUser(env.ctx, core.SystemActorID, user.Id); err != nil {
		t.Fatalf("DeleteUser: %v", err)
	}
	users = read()
	if users[user.Id] == nil || !users[user.Id].GetDeleted() {
		t.Fatalf("deleted user reference = %+v, want tombstone", users[user.Id])
	}
}

func TestRoomTimelineKeepsDMReadableWhenMessageBodyCannotHydrate(t *testing.T) {
	env := newConnectAPITestEnv(t)
	testCtx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	ctx := withCaller(testCtx, env.viewer)

	participant, err := env.core.CreateUser(testCtx, core.SystemActorID, "timeline-dm-corrupt", "Timeline DM Corrupt", "password")
	if err != nil {
		t.Fatalf("CreateUser participant: %v", err)
	}
	start, err := env.rooms.StartDM(ctx, connect.NewRequest(&apiv1.StartDMRequest{
		ParticipantIds: []string{participant.Id},
	}))
	if err != nil {
		t.Fatalf("StartDM: %v", err)
	}
	dm := start.Msg.GetRoom()

	bad, err := env.core.PostMessage(testCtx, core.KindDM, dm.Id, env.viewer.Id, "body that will be superseded", nil, "", "", nil, false)
	if err != nil {
		t.Fatalf("PostMessage bad: %v", err)
	}
	corruptMessageBody(t, testCtx, env, dm.Id, bad.Id, env.viewer.Id)
	if _, err := env.core.GetFullMessageBody(testCtx, bad.Id); !errors.Is(err, core.ErrMessageBodyCorrupt) {
		t.Fatalf("corrupt message body hydration error = %v, want ErrMessageBodyCorrupt", err)
	}

	goodResp, err := env.messages.CreateMessage(ctx, connect.NewRequest(&apiv1.CreateMessageRequest{
		RoomId: dm.Id,
		Body:   "good DM message",
	}))
	if err != nil {
		t.Fatalf("CreateMessage good: %v", err)
	}
	good := goodResp.Msg.GetMessage()
	if good == nil {
		t.Fatalf("CreateMessage good message = nil")
	}

	resp, err := env.rooms.GetRoomEvents(ctx, connect.NewRequest(&apiv1.GetRoomEventsRequest{
		RoomId: dm.Id,
		Limit:  20,
	}))
	if err != nil {
		t.Fatalf("GetRoomEvents with corrupt body: %v", err)
	}

	badTimelineEvent := timelinePageEvent(resp.Msg.GetPage(), bad.Id)
	if badTimelineEvent == nil {
		t.Fatalf("corrupt message %s missing from timeline", bad.Id)
	}
	badMessage := badTimelineEvent.GetMessagePosted().GetMessage()
	if badMessage == nil {
		t.Fatalf("corrupt message payload = nil")
	}
	if badMessage.Body != nil {
		t.Fatalf("corrupt message body present = %q, want unavailable body", badMessage.GetBody())
	}
	if badMessage.GetDeletedAt() != nil {
		t.Fatalf("corrupt non-deleted message deleted_at = %v, want nil", badMessage.GetDeletedAt())
	}

	goodTimelineEvent := timelinePageEvent(resp.Msg.GetPage(), good.GetId())
	if goodTimelineEvent == nil {
		t.Fatalf("good message %s missing from timeline", good.GetId())
	}
	goodMessage := goodTimelineEvent.GetMessagePosted().GetMessage()
	if goodMessage == nil || goodMessage.GetBody() != "good DM message" {
		t.Fatalf("good message = %+v, want body", goodMessage)
	}
}

func TestRoomTimelineBodyHydrationPropagatesRequestErrors(t *testing.T) {
	env := newConnectAPITestEnv(t)

	room := env.createJoinedRoom("timeline-body-canceled")
	posted, err := env.core.PostMessage(env.ctx, core.KindChannel, room.Id, env.viewer.Id, "body should require hydration", nil, "", "", nil, false)
	if err != nil {
		t.Fatalf("PostMessage: %v", err)
	}

	ctx, cancel := context.WithCancel(env.ctx)
	cancel()

	h := &timelineHydrator{
		api:                  env.api,
		kind:                 core.KindChannel,
		reactionsByMessageID: make(map[string][]core.ReactionSummary),
		userIDs:              make(map[string]struct{}),
	}
	_, err = h.messagePosted(ctx, &core.RoomEvent{Event: posted}, posted.GetMessagePosted())
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("messagePosted error = %v, want context cancellation", err)
	}
}

func corruptMessageBody(t *testing.T, ctx context.Context, env *connectAPITestEnv, roomID, eventID, authorID string) {
	t.Helper()

	bodyEventID := core.NewEventID()
	bodyEvent := &evtv1.Event{
		Id:        bodyEventID,
		ActorId:   authorID,
		CreatedAt: timestamppb.Now(),
		Event: &evtv1.Event_MessageBody{
			MessageBody: &evtv1.MessageBodyEvent{
				RoomId:  roomID,
				EventId: eventID,
				Body: &evtv1.MessageBody{
					CreatedAt:         timestamppb.Now(),
					AuthorId:          authorID,
					EncryptedBody:     []byte("not a valid ciphertext"),
					EncryptionNonce:   []byte("bad nonce"),
					EncryptionVersion: encryption.EnvelopeVersionV2,
					ContentKeyEpoch:   1,
					BodyEventId:       bodyEventID,
				},
			},
		},
	}
	subject := evtstream.RoomAggregate(roomID).SubjectFor(bodyEvent)
	seq, err := env.core.EventPublisher.AppendEventually(ctx, subject, bodyEvent)
	if err != nil {
		t.Fatalf("Append corrupt MessageBodyEvent: %v", err)
	}
	if err := env.core.WaitForProjectionsCurrent(ctx); err != nil {
		t.Fatalf("WaitForProjectionsCurrent after corrupt MessageBodyEvent at sequence %d: %v", seq, err)
	}
}

func TestRoomAndThreadTimelineGetThreadEventsIncludesRootAndPaginatesReplies(t *testing.T) {
	env := newConnectAPITestEnv(t)
	room := env.createJoinedRoom("timeline-thread")

	root := env.post(room.Id, env.viewer.Id, "root", "")
	reply1 := env.post(room.Id, env.viewer.Id, "reply one", root.Id)
	reply2 := env.post(room.Id, env.viewer.Id, "reply two", root.Id)
	reply3 := env.post(room.Id, env.viewer.Id, "reply three", root.Id)

	ctx := withCaller(env.ctx, env.viewer)
	resp, err := env.threads.GetThreadEvents(ctx, connect.NewRequest(&apiv1.GetThreadEventsRequest{
		RoomId:            room.Id,
		ThreadRootEventId: root.Id,
		Limit:             2,
	}))
	if err != nil {
		t.Fatalf("GetThreadEvents latest: %v", err)
	}
	page := resp.Msg.GetPage()
	gotIDs := timelinePageEventIDs(page)
	wantIDs := []string{root.Id, reply2.Id, reply3.Id}
	if strings.Join(gotIDs, ",") != strings.Join(wantIDs, ",") {
		t.Fatalf("thread latest event IDs = %v, want %v", gotIDs, wantIDs)
	}
	if !page.HasOlder || page.HasNewer {
		t.Fatalf("thread latest HasOlder/HasNewer = %v/%v, want true/false", page.HasOlder, page.HasNewer)
	}
	if page.StartCursor == "" || page.EndCursor == "" {
		t.Fatalf("thread reply cursors are empty, want reply-window cursors")
	}

	olderResp, err := env.threads.GetThreadEvents(ctx, connect.NewRequest(&apiv1.GetThreadEventsRequest{
		RoomId:            room.Id,
		ThreadRootEventId: root.Id,
		Limit:             10,
		Cursor:            &apiv1.GetThreadEventsRequest_Before{Before: page.StartCursor},
	}))
	if err != nil {
		t.Fatalf("GetThreadEvents before: %v", err)
	}
	olderIDs := timelinePageEventIDs(olderResp.Msg.GetPage())
	wantOlderIDs := []string{reply1.Id}
	if strings.Join(olderIDs, ",") != strings.Join(wantOlderIDs, ",") {
		t.Fatalf("thread older event IDs = %v, want %v", olderIDs, wantOlderIDs)
	}
	if olderResp.Msg.GetPage().HasOlder {
		t.Fatalf("older thread page HasOlder = true, want false")
	}
}

func TestRoomAndThreadTimelineGetThreadEventsAroundRootAndReply(t *testing.T) {
	env := newConnectAPITestEnv(t)
	room := env.createJoinedRoom("timeline-thread-around")

	root := env.post(room.Id, env.viewer.Id, "root", "")
	reply1 := env.post(room.Id, env.viewer.Id, "reply one", root.Id)
	reply2 := env.post(room.Id, env.viewer.Id, "reply two", root.Id)
	reply3 := env.post(room.Id, env.viewer.Id, "reply three", root.Id)

	ctx := withCaller(env.ctx, env.viewer)
	rootResp, err := env.threads.GetThreadEventsAround(ctx, connect.NewRequest(&apiv1.GetThreadEventsAroundRequest{
		RoomId:            room.Id,
		ThreadRootEventId: root.Id,
		EventId:           root.Id,
		Limit:             2,
	}))
	if err != nil {
		t.Fatalf("GetThreadEventsAround root: %v", err)
	}
	rootIDs := timelinePageEventIDs(rootResp.Msg.GetPage())
	wantRootIDs := []string{root.Id, reply1.Id, reply2.Id}
	if strings.Join(rootIDs, ",") != strings.Join(wantRootIDs, ",") {
		t.Fatalf("root-anchored thread IDs = %v, want %v", rootIDs, wantRootIDs)
	}
	if rootResp.Msg.TargetIndex != 0 {
		t.Fatalf("root target index = %d, want 0", rootResp.Msg.TargetIndex)
	}
	if rootResp.Msg.GetPage().HasOlder || !rootResp.Msg.GetPage().HasNewer {
		t.Fatalf("root-anchored HasOlder/HasNewer = %v/%v, want false/true", rootResp.Msg.GetPage().HasOlder, rootResp.Msg.GetPage().HasNewer)
	}

	replyResp, err := env.threads.GetThreadEventsAround(ctx, connect.NewRequest(&apiv1.GetThreadEventsAroundRequest{
		RoomId:            room.Id,
		ThreadRootEventId: root.Id,
		EventId:           reply2.Id,
		Limit:             3,
	}))
	if err != nil {
		t.Fatalf("GetThreadEventsAround reply: %v", err)
	}
	replyIDs := timelinePageEventIDs(replyResp.Msg.GetPage())
	wantReplyIDs := []string{root.Id, reply1.Id, reply2.Id, reply3.Id}
	if strings.Join(replyIDs, ",") != strings.Join(wantReplyIDs, ",") {
		t.Fatalf("reply-anchored thread IDs = %v, want %v", replyIDs, wantReplyIDs)
	}
	if replyResp.Msg.TargetIndex != 2 {
		t.Fatalf("reply target index = %d, want 2", replyResp.Msg.TargetIndex)
	}

	_, err = env.threads.GetThreadEventsAround(ctx, connect.NewRequest(&apiv1.GetThreadEventsAroundRequest{
		RoomId:            room.Id,
		ThreadRootEventId: root.Id,
		EventId:           "missing-anchor",
		Limit:             3,
	}))
	if got := errorCode(err); got != connect.CodeNotFound {
		t.Fatalf("missing anchor code = %v, want %v", got, connect.CodeNotFound)
	}
}

func TestRoomAndThreadTimelineGetMessageForPermalinks(t *testing.T) {
	env := newConnectAPITestEnv(t)
	room := env.createJoinedRoom("timeline-message-link")

	root := env.post(room.Id, env.viewer.Id, "root", "")
	reply := env.post(room.Id, env.viewer.Id, "reply", root.Id)

	req := connect.NewRequest(&apiv1.GetMessageRequest{
		RoomId:  room.Id,
		EventId: reply.Id,
	})
	if _, err := env.messages.GetMessage(env.ctx, req); errorCode(err) != connect.CodeUnauthenticated {
		t.Fatalf("unauthenticated GetMessage code = %v, want %v", errorCode(err), connect.CodeUnauthenticated)
	}

	outsider, err := env.core.CreateUser(env.ctx, core.SystemActorID, "message-link-outsider", "Message Link Outsider", "password")
	if err != nil {
		t.Fatalf("CreateUser outsider: %v", err)
	}
	if _, err := env.messages.GetMessage(withCaller(env.ctx, outsider), req); errorCode(err) != connect.CodePermissionDenied {
		t.Fatalf("non-member GetMessage code = %v, want %v", errorCode(err), connect.CodePermissionDenied)
	}

	ctx := withCaller(env.ctx, env.viewer)
	rootResp, err := env.messages.GetMessage(ctx, connect.NewRequest(&apiv1.GetMessageRequest{
		RoomId:  room.Id,
		EventId: root.Id,
	}))
	if err != nil {
		t.Fatalf("GetMessage root: %v", err)
	}
	rootMessage := rootResp.Msg.GetMessage()
	if rootMessage.GetId() != root.Id || rootMessage.GetThreadRootEventId() != "" {
		t.Fatalf("root message = event %q thread %q, want event %q no thread", rootMessage.GetId(), rootMessage.GetThreadRootEventId(), root.Id)
	}
	if rootMessage.GetBody() != "root" {
		t.Fatalf("root body = %q, want root", rootMessage.GetBody())
	}

	replyResp, err := env.messages.GetMessage(ctx, connect.NewRequest(&apiv1.GetMessageRequest{
		RoomId:  room.Id,
		EventId: reply.Id,
	}))
	if err != nil {
		t.Fatalf("GetMessage reply: %v", err)
	}
	replyMessage := replyResp.Msg.GetMessage()
	if replyMessage.GetId() != reply.Id || replyMessage.GetThreadRootEventId() != root.Id {
		t.Fatalf("reply message = event %q thread %q, want event %q thread %q", replyMessage.GetId(), replyMessage.GetThreadRootEventId(), reply.Id, root.Id)
	}

	if _, err := env.messages.GetMessage(ctx, connect.NewRequest(&apiv1.GetMessageRequest{
		RoomId:  room.Id,
		EventId: "missing-anchor",
	})); errorCode(err) != connect.CodeNotFound {
		t.Fatalf("missing message code = %v, want %v", errorCode(err), connect.CodeNotFound)
	}
}

func TestRoomAndThreadTimelineGetThreadEventsRequiresMembership(t *testing.T) {
	env := newConnectAPITestEnv(t)
	room := env.createJoinedRoom("timeline-thread-authz")
	root := env.post(room.Id, env.viewer.Id, "root", "")

	req := connect.NewRequest(&apiv1.GetThreadEventsRequest{
		RoomId:            room.Id,
		ThreadRootEventId: root.Id,
	})
	if _, err := env.threads.GetThreadEvents(env.ctx, req); errorCode(err) != connect.CodeUnauthenticated {
		t.Fatalf("unauthenticated GetThreadEvents code = %v, want %v", errorCode(err), connect.CodeUnauthenticated)
	}

	outsider, err := env.core.CreateUser(env.ctx, core.SystemActorID, "thread-outsider", "Thread Outsider", "password")
	if err != nil {
		t.Fatalf("CreateUser outsider: %v", err)
	}
	if _, err := env.threads.GetThreadEvents(withCaller(env.ctx, outsider), req); errorCode(err) != connect.CodePermissionDenied {
		t.Fatalf("non-member GetThreadEvents code = %v, want %v", errorCode(err), connect.CodePermissionDenied)
	}
}

func TestTimelineAndAssetServicesHydrateProcessedVideoAttachments(t *testing.T) {
	env := newConnectAPITestEnv(t)
	room := env.createJoinedRoom("timeline-video")

	original, err := env.core.UploadAttachment(env.ctx, env.viewer.Id, room.Id, "clip.mp4", "video/mp4", bytes.NewReader([]byte("original video")))
	if err != nil {
		t.Fatalf("UploadAttachment original: %v", err)
	}
	thumbnail, err := env.core.UploadDerivativeAttachment(env.ctx, original.Id, evtv1.AssetDerivativeRole_ASSET_DERIVATIVE_ROLE_THUMBNAIL, room.Id, "clip.thumbnail", "application/octet-stream", bytes.NewReader([]byte("thumbnail")))
	if err != nil {
		t.Fatalf("UploadDerivativeAttachment thumbnail: %v", err)
	}
	variant, err := env.core.UploadDerivativeAttachment(env.ctx, original.Id, evtv1.AssetDerivativeRole_ASSET_DERIVATIVE_ROLE_VIDEO_VARIANT, room.Id, "clip-720p.mp4", "video/mp4", bytes.NewReader([]byte("variant video")))
	if err != nil {
		t.Fatalf("UploadDerivativeAttachment variant: %v", err)
	}
	event, err := env.core.PostMessage(env.ctx, core.KindChannel, room.Id, env.viewer.Id, "video", []string{original.Id}, "", "", nil, false)
	if err != nil {
		t.Fatalf("CreateMessage: %v", err)
	}
	if err := env.core.RecordAssetProcessedWithHLS(env.ctx, core.SystemActorID, room.Id, event.Id, original.Id, 1234, 1280, 720, thumbnail, []*runtimestatev1.VideoVariant{
		{
			AttachmentId: variant.Id,
			Quality:      "720p",
			Width:        1280,
			Height:       720,
			Size:         variant.Size,
			Attachment:   variant,
		},
	}, &evtv1.AssetProcessedHLS{Renditions: []*evtv1.AssetHLSRendition{{Width: 1280, Height: 720, Bandwidth: 1_000_000, Segments: []*evtv1.AssetHLSSegment{{AssetId: "A-segment", DurationMs: 1234}}}}}); err != nil {
		t.Fatalf("RecordAssetProcessedWithHLS: %v", err)
	}

	resp, err := env.rooms.GetRoomEvents(withCaller(env.ctx, env.viewer), connect.NewRequest(&apiv1.GetRoomEventsRequest{
		RoomId: room.Id,
		Limit:  10,
	}))
	if err != nil {
		t.Fatalf("GetRoomEvents: %v", err)
	}

	apiEvent := timelinePageEvent(resp.Msg.GetPage(), event.Id)
	if apiEvent == nil || apiEvent.GetMessagePosted() == nil {
		t.Fatalf("message event %s not found in page", event.Id)
	}
	attachments := apiEvent.GetMessagePosted().GetMessage().GetAttachments()
	if len(attachments) != 1 {
		t.Fatalf("attachments = %d, want 1", len(attachments))
	}
	if got := attachments[0].GetThumbnailAssetUrl().GetUrl(); !strings.Contains(got, "/960x400/contain") {
		t.Fatalf("attachment thumbnail URL = %q, want 960x400 contain transform", got)
	}
	processing := attachments[0].GetVideoProcessing()
	if processing == nil {
		t.Fatal("videoProcessing = nil, want completed manifest")
	}
	if processing.GetStatus() != apiv1.MessageVideoProcessingStatus_MESSAGE_VIDEO_PROCESSING_STATUS_COMPLETED {
		t.Fatalf("videoProcessing status = %v, want COMPLETED", processing.GetStatus())
	}
	if processing.GetDurationMs() != 1234 || processing.GetWidth() != 1280 || processing.GetHeight() != 720 {
		t.Fatalf("videoProcessing dimensions = %d/%d/%d, want 1234/1280/720", processing.GetDurationMs(), processing.GetWidth(), processing.GetHeight())
	}
	if processing.GetThumbnailAssetUrl().GetUrl() == "" {
		t.Fatal("videoProcessing thumbnail URL is empty")
	}
	if len(processing.GetVariants()) != 1 || processing.GetVariants()[0].GetQuality() != "720p" {
		t.Fatalf("videoProcessing variants = %+v, want one 720p variant", processing.GetVariants())
	}
	if processing.GetVariants()[0].GetAssetUrl().GetUrl() == "" {
		t.Fatal("videoProcessing variant URL is empty")
	}
	if got := processing.GetHls().GetMasterPlaylistUrl().GetUrl(); !strings.Contains(got, "/assets/hls/"+original.Id+"/master.m3u8?access=") {
		t.Fatalf("videoProcessing HLS master URL = %q", got)
	}

	assetResponse, err := env.assets.GetAsset(withCaller(env.ctx, env.viewer), connect.NewRequest(&apiv1.GetAssetRequest{
		RoomId:  room.Id,
		AssetId: original.Id,
	}))
	if err != nil {
		t.Fatalf("GetAsset: %v", err)
	}
	assetProcessing := assetResponse.Msg.GetAsset().GetVideoProcessing()
	if assetProcessing.GetStatus() != apiv1.MessageVideoProcessingStatus_MESSAGE_VIDEO_PROCESSING_STATUS_COMPLETED {
		t.Fatalf("asset videoProcessing status = %v, want COMPLETED", assetProcessing.GetStatus())
	}
	if assetProcessing.GetDurationMs() != 1234 || assetProcessing.GetWidth() != 1280 || assetProcessing.GetHeight() != 720 {
		t.Fatalf("asset videoProcessing dimensions = %d/%d/%d, want 1234/1280/720", assetProcessing.GetDurationMs(), assetProcessing.GetWidth(), assetProcessing.GetHeight())
	}
	if assetProcessing.GetThumbnailAssetUrl().GetUrl() == "" || len(assetProcessing.GetVariants()) != 1 || assetProcessing.GetVariants()[0].GetAssetUrl().GetUrl() == "" {
		t.Fatalf("asset videoProcessing derivative URLs missing: %+v", assetProcessing)
	}
	if got := assetProcessing.GetHls().GetMasterPlaylistUrl().GetUrl(); !strings.Contains(got, "/assets/hls/"+original.Id+"/master.m3u8?access=") {
		t.Fatalf("asset videoProcessing HLS master URL = %q", got)
	}
}

func TestRoomTimelineHydratorRejectsUnsupportedEvents(t *testing.T) {
	env := newConnectAPITestEnv(t)
	h := &timelineHydrator{
		api:      env.api,
		ctx:      env.ctx,
		viewerID: env.viewer.Id,
		kind:     core.KindChannel,
		userIDs:  make(map[string]struct{}),
	}

	_, err := h.event(env.ctx, &core.RoomEvent{Event: &evtv1.Event{
		Id:      "Eunsupported",
		ActorId: env.viewer.Id,
		Event: &evtv1.Event_RoomUniversalChanged{
			RoomUniversalChanged: &evtv1.RoomUniversalChangedEvent{RoomId: "Runsupported"},
		},
	}})
	if err == nil || !strings.Contains(err.Error(), "unsupported room timeline event") {
		t.Fatalf("unsupported event error = %v, want unsupported room timeline event", err)
	}
}

func TestRoomTimelineHydratorSupportsVisibleCoreEvents(t *testing.T) {
	env := newConnectAPITestEnv(t)
	room := env.createJoinedRoom("timeline-visible-events")
	posted := env.post(room.Id, env.viewer.Id, "visible root", "")

	h := &timelineHydrator{
		api:      env.api,
		ctx:      env.ctx,
		viewerID: env.viewer.Id,
		kind:     core.KindChannel,
		userIDs:  make(map[string]struct{}),
	}

	tests := []struct {
		name  string
		event *evtv1.Event
	}{
		{
			name:  "message posted",
			event: posted,
		},
		{
			name: "room created",
			event: &evtv1.Event{
				Id:      "Eroom-created",
				ActorId: env.viewer.Id,
				Event: &evtv1.Event_RoomCreated{
					RoomCreated: &evtv1.RoomCreatedEvent{RoomId: room.Id},
				},
			},
		},
		{
			name: "room updated",
			event: &evtv1.Event{
				Id:      "Eroom-updated",
				ActorId: env.viewer.Id,
				Event: &evtv1.Event_RoomUpdated{
					RoomUpdated: &evtv1.RoomUpdatedEvent{RoomId: room.Id},
				},
			},
		},
		{
			name: "room deleted",
			event: &evtv1.Event{
				Id:      "Eroom-deleted",
				ActorId: env.viewer.Id,
				Event: &evtv1.Event_RoomDeleted{
					RoomDeleted: &evtv1.RoomDeletedEvent{RoomId: room.Id},
				},
			},
		},
		{
			name: "room archived",
			event: &evtv1.Event{
				Id:      "Eroom-archived",
				ActorId: env.viewer.Id,
				Event: &evtv1.Event_RoomArchived{
					RoomArchived: &evtv1.RoomArchivedEvent{RoomId: room.Id},
				},
			},
		},
		{
			name: "room unarchived",
			event: &evtv1.Event{
				Id:      "Eroom-unarchived",
				ActorId: env.viewer.Id,
				Event: &evtv1.Event_RoomUnarchived{
					RoomUnarchived: &evtv1.RoomUnarchivedEvent{RoomId: room.Id},
				},
			},
		},
		{
			name: "room threading mode changed",
			event: &evtv1.Event{
				Id:      "Eroom-threading-mode-changed",
				ActorId: env.viewer.Id,
				Event: &evtv1.Event_RoomThreadingModeChanged{
					RoomThreadingModeChanged: &evtv1.RoomThreadingModeChangedEvent{
						RoomId: room.Id, ThreadingMode: evtv1.RoomThreadingMode_ROOM_THREADING_MODE_ENCOURAGED,
					},
				},
			},
		},
		{
			name: "user joined room",
			event: &evtv1.Event{
				Id:      "Euser-joined",
				ActorId: env.viewer.Id,
				Event: &evtv1.Event_UserJoinedRoom{
					UserJoinedRoom: &evtv1.UserJoinedRoomEvent{RoomId: room.Id},
				},
			},
		},
		{
			name: "user left room",
			event: &evtv1.Event{
				Id:      "Euser-left",
				ActorId: env.viewer.Id,
				Event: &evtv1.Event_UserLeftRoom{
					UserLeftRoom: &evtv1.UserLeftRoomEvent{RoomId: room.Id},
				},
			},
		},
		{
			name: "call started",
			event: &evtv1.Event{
				Id:      "Ecall-started",
				ActorId: env.viewer.Id,
				Event: &evtv1.Event_VoiceCallStarted{
					VoiceCallStarted: &evtv1.CallStartedEvent{RoomId: room.Id, CallId: "call-1"},
				},
			},
		},
		{
			name: "call ended",
			event: &evtv1.Event{
				Id:      "Ecall-ended",
				ActorId: env.viewer.Id,
				Event: &evtv1.Event_VoiceCallEnded{
					VoiceCallEnded: &evtv1.CallEndedEvent{RoomId: room.Id, CallId: "call-1"},
				},
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			hydrated, err := h.event(env.ctx, &core.RoomEvent{Event: tt.event})
			if err != nil {
				t.Fatalf("hydrate visible event: %v", err)
			}
			if hydrated.GetEvent() == nil {
				t.Fatalf("hydrated event = %+v, want a typed timeline event", hydrated)
			}
			if tt.event.GetRoomThreadingModeChanged() != nil {
				change := hydrated.GetRoomThreadingModeChanged()
				if change.GetRoomId() != room.Id || change.GetThreadingMode() != apiv1.RoomThreadingMode_ROOM_THREADING_MODE_ENCOURAGED {
					t.Fatalf("threading mode change = %+v", change)
				}
			}
		})
	}
}

func TestRoomAndThreadServicesRequiresAuthAndMembership(t *testing.T) {
	env := newConnectAPITestEnv(t)
	room := env.createJoinedRoom("read-state-authz")
	serverReq := connect.NewRequest(&apiv1.MarkServerAsReadRequest{})
	if _, err := env.rooms.MarkServerAsRead(env.ctx, serverReq); errorCode(err) != connect.CodeUnauthenticated {
		t.Fatalf("unauthenticated MarkServerAsRead: %v", err)
	}

	req := connect.NewRequest(&apiv1.MarkRoomAsReadRequest{RoomId: room.Id})
	if _, err := env.rooms.MarkRoomAsRead(env.ctx, req); errorCode(err) != connect.CodeUnauthenticated {
		t.Fatalf("unauthenticated MarkRoomAsRead code = %v, want %v", errorCode(err), connect.CodeUnauthenticated)
	}

	outsider, err := env.core.CreateUser(env.ctx, core.SystemActorID, "read-state-outsider", "Read State Outsider", "password")
	if err != nil {
		t.Fatalf("CreateUser outsider: %v", err)
	}
	if _, err := env.rooms.MarkServerAsRead(withCaller(env.ctx, outsider), serverReq); err != nil {
		t.Fatalf("MarkServerAsRead: %v", err)
	}
	if _, err := env.rooms.MarkRoomAsRead(withCaller(env.ctx, outsider), req); errorCode(err) != connect.CodePermissionDenied {
		t.Fatalf("non-member MarkRoomAsRead code = %v, want %v", errorCode(err), connect.CodePermissionDenied)
	}
}

func TestRoomAndThreadServicesMarkRoomAsReadAnchorsAndDoesNotRegress(t *testing.T) {
	env := newConnectAPITestEnv(t)
	room := env.createJoinedRoom("read-state-room")

	reader, err := env.core.CreateUser(env.ctx, core.SystemActorID, "read-state-reader", "Read State Reader", "password")
	if err != nil {
		t.Fatalf("CreateUser reader: %v", err)
	}
	if _, err := env.core.JoinRoom(env.ctx, reader.Id, core.KindChannel, reader.Id, room.Id); err != nil {
		t.Fatalf("JoinRoom reader: %v", err)
	}

	e1 := env.post(room.Id, env.viewer.Id, "one", "")
	if err := env.core.ReadState().SetLastReadEventID(env.ctx, core.KindChannel, reader.Id, room.Id, e1.Id); err != nil {
		t.Fatalf("seed read marker: %v", err)
	}
	e2 := env.post(room.Id, env.viewer.Id, "two", "")
	e3 := env.post(room.Id, env.viewer.Id, "three", "")
	roomMention := createReadTestOccurrence(t, env, reader.Id, env.viewer.Id, room.Id, e1, "", notificationTestSignalDirectMention)
	roomReply := createReadTestOccurrence(t, env, reader.Id, env.viewer.Id, room.Id, e2, "", notificationTestSignalReply)
	futureRoomNotification := createReadTestOccurrence(t, env, reader.Id, env.viewer.Id, room.Id, e3, "", notificationTestSignalFollowedRoom)
	threadRoot := env.post(room.Id, env.viewer.Id, "thread root", "")
	threadReply := env.post(room.Id, env.viewer.Id, "thread reply", threadRoot.Id)
	threadNotification := createReadTestOccurrence(t, env, reader.Id, env.viewer.Id, room.Id, threadReply, threadRoot.Id, notificationTestSignalReply)

	ctx := withCaller(env.ctx, reader)
	resp, err := env.rooms.MarkRoomAsRead(ctx, connect.NewRequest(&apiv1.MarkRoomAsReadRequest{
		RoomId:      room.Id,
		UpToEventId: e2.Id,
	}))
	if err != nil {
		t.Fatalf("MarkRoomAsRead e2: %v", err)
	}
	if resp.Msg.LastReadAt == nil || resp.Msg.PreviousLastReadAt == nil {
		t.Fatalf("timestamps = last %v previous %v, want both set", resp.Msg.LastReadAt, resp.Msg.PreviousLastReadAt)
	}
	if got, err := env.core.ReadState().GetLastReadEventID(env.ctx, core.KindChannel, reader.Id, room.Id); err != nil || got != e2.Id {
		t.Fatalf("marker after e2 = %q, %v; want %s", got, err, e2.Id)
	}
	assertAPINotificationStates(t, env, ctx,
		[]string{futureRoomNotification.Id, threadNotification.Id},
		[]string{roomMention.Id, roomReply.Id},
	)

	if _, err := env.rooms.MarkRoomAsRead(ctx, connect.NewRequest(&apiv1.MarkRoomAsReadRequest{
		RoomId:      room.Id,
		UpToEventId: e1.Id,
	})); err != nil {
		t.Fatalf("MarkRoomAsRead stale e1: %v", err)
	}
	if got, err := env.core.ReadState().GetLastReadEventID(env.ctx, core.KindChannel, reader.Id, room.Id); err != nil || got != e2.Id {
		t.Fatalf("marker after stale e1 = %q, %v; want %s", got, err, e2.Id)
	}
	assertAPINotificationStates(t, env, ctx,
		[]string{futureRoomNotification.Id, threadNotification.Id},
		[]string{roomMention.Id, roomReply.Id},
	)

	reply := env.post(room.Id, env.viewer.Id, "reply", e2.Id)
	if _, err := env.rooms.MarkRoomAsRead(ctx, connect.NewRequest(&apiv1.MarkRoomAsReadRequest{
		RoomId:      room.Id,
		UpToEventId: reply.Id,
	})); errorCode(err) != connect.CodeInvalidArgument {
		t.Fatalf("MarkRoomAsRead reply anchor code = %v, want %v", errorCode(err), connect.CodeInvalidArgument)
	}
	if got, err := env.core.ReadState().GetLastReadEventID(env.ctx, core.KindChannel, reader.Id, room.Id); err != nil || got != e2.Id {
		t.Fatalf("marker after reply anchor = %q, %v; want %s", got, err, e2.Id)
	}

	if _, err := env.rooms.MarkRoomAsRead(ctx, connect.NewRequest(&apiv1.MarkRoomAsReadRequest{
		RoomId:      room.Id,
		UpToEventId: "missing-event",
	})); errorCode(err) != connect.CodeNotFound {
		t.Fatalf("MarkRoomAsRead missing event code = %v, want %v", errorCode(err), connect.CodeNotFound)
	}
	if got, err := env.core.ReadState().GetLastReadEventID(env.ctx, core.KindChannel, reader.Id, room.Id); err != nil || got != e2.Id {
		t.Fatalf("marker after missing event = %q, %v; want %s", got, err, e2.Id)
	}

	if _, err := env.rooms.MarkRoomAsRead(ctx, connect.NewRequest(&apiv1.MarkRoomAsReadRequest{
		RoomId: room.Id,
	})); err != nil {
		t.Fatalf("MarkRoomAsRead omitted anchor: %v", err)
	}
	if got, err := env.core.ReadState().GetLastReadEventID(env.ctx, core.KindChannel, reader.Id, room.Id); err != nil || got != threadRoot.Id {
		t.Fatalf("marker after omitted anchor = %q, %v; want %s", got, err, threadRoot.Id)
	}
	assertAPINotificationStates(t, env, ctx,
		[]string{threadNotification.Id},
		[]string{futureRoomNotification.Id, roomMention.Id, roomReply.Id},
	)
	if _, err := env.rooms.MarkRoomAsRead(ctx, connect.NewRequest(&apiv1.MarkRoomAsReadRequest{
		RoomId: room.Id, IncludeThreads: true, UpToEventId: e2.Id,
	})); errorCode(err) != connect.CodeInvalidArgument {
		t.Fatalf("anchored room and thread read: %v", err)
	}
	for range 2 {
		if _, err := env.rooms.MarkRoomAsRead(ctx, connect.NewRequest(&apiv1.MarkRoomAsReadRequest{
			RoomId: room.Id, IncludeThreads: true,
		})); err != nil {
			t.Fatal(err)
		}
		assertAPINotificationStates(t, env, ctx, nil, []string{threadNotification.Id, futureRoomNotification.Id, roomMention.Id, roomReply.Id})
		for rootID, latest := range map[string]time.Time{threadRoot.Id: threadReply.CreatedAt.AsTime(), e2.Id: reply.CreatedAt.AsTime()} {
			got, err := env.core.ReadState().GetThreadReadMarker(ctx, reader.Id, room.Id, rootID)
			if err != nil || got == nil || !got.LastReadAt.Equal(latest) {
				t.Fatalf("thread %s marker = %v, %v, want %v", rootID, got, err, latest)
			}
		}
	}
}

func TestRoomAndThreadServicesMarkRoomAsReadRejectsMissingAnchorWithoutLazyMarker(t *testing.T) {
	env := newConnectAPITestEnv(t)
	room, err := env.core.CreateRoom(env.ctx, env.viewer.Id, core.KindChannel, "", "read-state-universal", "", core.WithUniversalRoom(true))
	if err != nil {
		t.Fatalf("CreateRoom universal: %v", err)
	}
	if _, err := env.core.JoinRoom(env.ctx, env.viewer.Id, core.KindChannel, env.viewer.Id, room.Id); err != nil {
		t.Fatalf("JoinRoom viewer: %v", err)
	}
	reader, err := env.core.CreateUser(env.ctx, core.SystemActorID, "read-state-lazy-reader", "Read State Lazy Reader", "password")
	if err != nil {
		t.Fatalf("CreateUser reader: %v", err)
	}

	e1 := env.post(room.Id, env.viewer.Id, "one", "")
	e2 := env.post(room.Id, env.viewer.Id, "two", "")
	if marker, exists, err := env.core.ReadState().PeekLastReadEventID(env.ctx, reader.Id, room.Id); err != nil || exists || marker != "" {
		t.Fatalf("reader marker before request = %q exists=%v err=%v, want absent", marker, exists, err)
	}

	ctx := withCaller(env.ctx, reader)
	if _, err := env.rooms.MarkRoomAsRead(ctx, connect.NewRequest(&apiv1.MarkRoomAsReadRequest{
		RoomId:      room.Id,
		UpToEventId: "missing-event",
	})); errorCode(err) != connect.CodeNotFound {
		t.Fatalf("MarkRoomAsRead missing event code = %v, want %v", errorCode(err), connect.CodeNotFound)
	}
	if marker, exists, err := env.core.ReadState().PeekLastReadEventID(env.ctx, reader.Id, room.Id); err != nil || exists || marker != "" {
		t.Fatalf("reader marker after rejected request = %q exists=%v err=%v, want absent", marker, exists, err)
	}

	resp, err := env.rooms.MarkRoomAsRead(ctx, connect.NewRequest(&apiv1.MarkRoomAsReadRequest{
		RoomId:      room.Id,
		UpToEventId: e1.Id,
	}))
	if err != nil {
		t.Fatalf("MarkRoomAsRead e1 after rejected request: %v", err)
	}
	if resp.Msg.PreviousLastReadAt != nil {
		t.Fatalf("PreviousLastReadAt after missing marker = %v, want nil", resp.Msg.PreviousLastReadAt)
	}
	if got, err := env.core.ReadState().GetLastReadEventID(env.ctx, core.KindChannel, reader.Id, room.Id); err != nil || got != e1.Id {
		t.Fatalf("marker after valid e1 = %q, %v; want %s", got, err, e1.Id)
	}
	if e2.Id == e1.Id {
		t.Fatal("test setup posted duplicate event IDs")
	}
}

func TestRoomAndThreadServicesMarkThreadAsReadAnchorsAndDoesNotRegress(t *testing.T) {
	env := newConnectAPITestEnv(t)
	room := env.createJoinedRoom("read-state-thread")

	reader, err := env.core.CreateUser(env.ctx, core.SystemActorID, "read-state-thread-reader", "Read State Thread Reader", "password")
	if err != nil {
		t.Fatalf("CreateUser reader: %v", err)
	}
	if _, err := env.core.JoinRoom(env.ctx, reader.Id, core.KindChannel, reader.Id, room.Id); err != nil {
		t.Fatalf("JoinRoom reader: %v", err)
	}

	root := env.post(room.Id, env.viewer.Id, "root", "")
	reply1 := env.post(room.Id, env.viewer.Id, "reply one", root.Id)
	reply2 := env.post(room.Id, env.viewer.Id, "reply two", root.Id)
	threadReplyNotification := createReadTestOccurrence(t, env, reader.Id, env.viewer.Id, room.Id, reply1, root.Id, notificationTestSignalReply)
	threadMentionNotification := createReadTestOccurrence(t, env, reader.Id, env.viewer.Id, room.Id, reply2, root.Id, notificationTestSignalDirectMention)
	reply3 := env.post(room.Id, env.viewer.Id, "reply three", root.Id)
	futureThreadNotification := createReadTestOccurrence(t, env, reader.Id, env.viewer.Id, room.Id, reply3, root.Id, notificationTestSignalReply)
	otherRoot := env.post(room.Id, env.viewer.Id, "other root", "")
	otherReply := env.post(room.Id, env.viewer.Id, "other reply", otherRoot.Id)
	otherThreadNotification := createReadTestOccurrence(t, env, reader.Id, env.viewer.Id, room.Id, otherReply, otherRoot.Id, notificationTestSignalReply)
	roomNotification := createReadTestOccurrence(t, env, reader.Id, env.viewer.Id, room.Id, root, "", notificationTestSignalDirectMention)

	ctx := withCaller(env.ctx, reader)
	resp, err := env.threads.MarkThreadAsRead(ctx, connect.NewRequest(&apiv1.MarkThreadAsReadRequest{
		RoomId:            room.Id,
		ThreadRootEventId: root.Id,
		UpToEventId:       reply2.Id,
	}))
	if err != nil {
		t.Fatalf("MarkThreadAsRead reply2: %v", err)
	}
	if resp.Msg.PreviousLastReadAt != nil {
		t.Fatalf("first previous read at = %v, want nil", resp.Msg.PreviousLastReadAt)
	}
	marker2, err := env.core.ReadState().GetThreadReadMarker(env.ctx, reader.Id, room.Id, root.Id)
	if err != nil {
		t.Fatalf("GetThreadReadMarker after reply2: %v", err)
	}
	if marker2 == nil || resp.Msg.LastReadAt == nil || !resp.Msg.LastReadAt.AsTime().Equal(marker2.LastReadAt) {
		t.Fatalf("first last_read_at = %v, want %v", resp.Msg.LastReadAt, marker2)
	}
	assertAPINotificationStates(t, env, ctx,
		[]string{futureThreadNotification.Id, otherThreadNotification.Id, roomNotification.Id},
		[]string{threadReplyNotification.Id, threadMentionNotification.Id},
	)

	resp, err = env.threads.MarkThreadAsRead(ctx, connect.NewRequest(&apiv1.MarkThreadAsReadRequest{
		RoomId:            room.Id,
		ThreadRootEventId: root.Id,
		UpToEventId:       reply1.Id,
	}))
	if err != nil {
		t.Fatalf("MarkThreadAsRead stale reply1: %v", err)
	}
	if resp.Msg.PreviousLastReadAt == nil {
		t.Fatalf("second previous read at = nil, want previous marker")
	}
	markerAfter, err := env.core.ReadState().GetThreadReadMarker(env.ctx, reader.Id, room.Id, root.Id)
	if err != nil {
		t.Fatalf("GetThreadReadMarker after stale reply1: %v", err)
	}
	if marker2 == nil || resp.Msg.LastReadAt == nil || !resp.Msg.LastReadAt.AsTime().Equal(marker2.LastReadAt) || !resp.Msg.PreviousLastReadAt.AsTime().Equal(marker2.LastReadAt) {
		t.Fatalf("stale response = %+v, want previous and current %v", resp.Msg, marker2)
	}
	if markerAfter == nil || markerAfter.EventID != marker2.EventID {
		t.Fatalf("thread marker regressed from %v to %v", marker2, markerAfter)
	}
	assertAPINotificationStates(t, env, ctx,
		[]string{futureThreadNotification.Id, otherThreadNotification.Id, roomNotification.Id},
		[]string{threadReplyNotification.Id, threadMentionNotification.Id},
	)

	if _, err := env.threads.MarkThreadAsRead(ctx, connect.NewRequest(&apiv1.MarkThreadAsReadRequest{
		RoomId:            room.Id,
		ThreadRootEventId: root.Id,
		UpToEventId:       otherReply.Id,
	})); errorCode(err) != connect.CodeInvalidArgument {
		t.Fatalf("MarkThreadAsRead cross-thread anchor code = %v, want %v", errorCode(err), connect.CodeInvalidArgument)
	}
	markerAfterInvalid, err := env.core.ReadState().GetThreadReadMarker(env.ctx, reader.Id, room.Id, root.Id)
	if err != nil {
		t.Fatalf("GetThreadReadMarker after invalid anchor: %v", err)
	}
	if markerAfterInvalid == nil || markerAfterInvalid.EventID != marker2.EventID {
		t.Fatalf("thread marker changed after invalid anchor from %v to %v", marker2, markerAfterInvalid)
	}

	if _, err := env.threads.MarkThreadAsRead(ctx, connect.NewRequest(&apiv1.MarkThreadAsReadRequest{
		RoomId:            room.Id,
		ThreadRootEventId: root.Id,
		UpToEventId:       "missing-event",
	})); errorCode(err) != connect.CodeNotFound {
		t.Fatalf("MarkThreadAsRead missing anchor code = %v, want %v", errorCode(err), connect.CodeNotFound)
	}
	markerAfterMissing, err := env.core.ReadState().GetThreadReadMarker(env.ctx, reader.Id, room.Id, root.Id)
	if err != nil {
		t.Fatalf("GetThreadReadMarker after missing anchor: %v", err)
	}
	if markerAfterMissing == nil || markerAfterMissing.EventID != marker2.EventID {
		t.Fatalf("thread marker changed after missing anchor from %v to %v", marker2, markerAfterMissing)
	}
	// An omitted anchor advances to the latest reply and reports the retained pair.
	resp, err = env.threads.MarkThreadAsRead(ctx, connect.NewRequest(&apiv1.MarkThreadAsReadRequest{RoomId: room.Id, ThreadRootEventId: root.Id}))
	if err != nil {
		t.Fatalf("MarkThreadAsRead latest: %v", err)
	}
	if resp.Msg.LastReadAt == nil || !resp.Msg.LastReadAt.AsTime().Equal(reply3.CreatedAt.AsTime()) || !resp.Msg.PreviousLastReadAt.AsTime().Equal(marker2.LastReadAt) {
		t.Fatalf("latest response = %+v, want previous %v and current %v", resp.Msg, marker2, reply3.CreatedAt)
	}

}

func createReadTestOccurrence(t *testing.T, env *connectAPITestEnv, recipientID, actorID, roomID string, event *evtv1.Event, threadRootID string, reason notificationTestSignalKind) *notificationv1.NotificationOccurrence {
	t.Helper()
	sequence, err := env.core.GetEventSequence(env.ctx, core.KindChannel, roomID, event.GetId())
	if err != nil {
		t.Fatalf("GetEventSequence: %v", err)
	}
	target := testNotificationRoomMessageTarget(roomID, event.GetId())
	if threadRootID != "" {
		target.ThreadRootEventId = &threadRootID
	}
	occurrence, _, err := env.core.NotificationOccurrences().Create(env.ctx, core.CreateNotificationOccurrenceInput{
		RecipientID:          recipientID,
		SourceEventID:        event.GetId(),
		SourceCreated:        event.GetCreatedAt().AsTime(),
		SourceStreamSequence: sequence,
		ActorID:              actorID,
		Signal:               testNotificationSignalWithMessage(reason, target),
		Mode:                 evtv1.NotificationDeliveryMode_NOTIFICATION_DELIVERY_MODE_IN_APP_NOTIFICATION,
		AttentionLevel:       notificationv1.NotificationAttentionLevel_NOTIFICATION_ATTENTION_LEVEL_IMPORTANT,
		InitiallyRead:        false,
		SkipReadLookup:       true,
	})
	if err != nil {
		t.Fatalf("Create notification occurrence: %v", err)
	}
	return occurrence
}

func assertAPINotificationStates(t *testing.T, env *connectAPITestEnv, ctx context.Context, unreadIDs []string, readIDs []string) {
	t.Helper()
	resp, err := env.notifications.ListNotificationOccurrences(ctx, connect.NewRequest(&apiv1.ListNotificationOccurrencesRequest{
		Page: &apiv1.PageRequest{Limit: 100},
	}))
	if err != nil {
		t.Fatalf("ListNotificationOccurrences: %v", err)
	}
	states := map[string]bool{}
	for _, notification := range resp.Msg.GetOccurrences() {
		states[notification.GetId()] = notification.GetUnread()
	}
	for _, id := range unreadIDs {
		if !states[id] {
			t.Fatalf("notification %s state = %v, want unread; got %v", id, states[id], states)
		}
	}
	for _, id := range readIDs {
		if states[id] {
			t.Fatalf("notification %s state = %v, want read; got %v", id, states[id], states)
		}
	}
}

func TestThreadServiceRequiresMembershipAndTogglesFollowState(t *testing.T) {
	env := newConnectAPITestEnv(t)
	room := env.createJoinedRoom("thread-follow")
	root := env.post(room.Id, env.viewer.Id, "root", "")
	reply := env.post(room.Id, env.viewer.Id, "reply", root.Id)

	req := connect.NewRequest(&apiv1.FollowThreadRequest{
		RoomId:            room.Id,
		ThreadRootEventId: root.Id,
	})
	if _, err := env.threads.FollowThread(env.ctx, req); errorCode(err) != connect.CodeUnauthenticated {
		t.Fatalf("unauthenticated FollowThread code = %v, want %v", errorCode(err), connect.CodeUnauthenticated)
	}

	outsider, err := env.core.CreateUser(env.ctx, core.SystemActorID, "thread-follow-outsider", "Thread Follow Outsider", "password")
	if err != nil {
		t.Fatalf("CreateUser outsider: %v", err)
	}
	if _, err := env.threads.FollowThread(withCaller(env.ctx, outsider), req); errorCode(err) != connect.CodePermissionDenied {
		t.Fatalf("non-member FollowThread code = %v, want %v", errorCode(err), connect.CodePermissionDenied)
	}

	ctx := withCaller(env.ctx, env.viewer)
	if _, err := env.threads.FollowThread(ctx, connect.NewRequest(&apiv1.FollowThreadRequest{
		RoomId:            room.Id,
		ThreadRootEventId: "missing-root",
	})); errorCode(err) != connect.CodeNotFound {
		t.Fatalf("missing root FollowThread code = %v, want %v", errorCode(err), connect.CodeNotFound)
	}
	if _, err := env.threads.FollowThread(ctx, connect.NewRequest(&apiv1.FollowThreadRequest{
		RoomId:            room.Id,
		ThreadRootEventId: reply.Id,
	})); errorCode(err) != connect.CodeInvalidArgument {
		t.Fatalf("reply root FollowThread code = %v, want %v", errorCode(err), connect.CodeInvalidArgument)
	}

	followResp, err := env.threads.FollowThread(ctx, req)
	if err != nil {
		t.Fatalf("FollowThread: %v", err)
	}
	if state := followResp.Msg.GetState(); state.GetRoomId() != room.Id || state.GetThreadRootEventId() != root.Id || !state.GetFollowing() {
		t.Fatalf("FollowThread state = %+v, want current followed thread", state)
	}
	isFollowing, err := env.core.IsFollowingThread(env.ctx, core.KindChannel, env.viewer.Id, room.Id, root.Id)
	if err != nil {
		t.Fatalf("IsFollowingThread after follow: %v", err)
	}
	if !isFollowing {
		t.Fatalf("core follow state = false, want true")
	}

	unfollowResp, err := env.threads.UnfollowThread(ctx, connect.NewRequest(&apiv1.UnfollowThreadRequest{
		RoomId:            room.Id,
		ThreadRootEventId: root.Id,
	}))
	if err != nil {
		t.Fatalf("UnfollowThread: %v", err)
	}
	if state := unfollowResp.Msg.GetState(); state.GetRoomId() != room.Id || state.GetThreadRootEventId() != root.Id || state.GetFollowing() {
		t.Fatalf("UnfollowThread state = %+v, want current unfollowed thread", state)
	}
	isFollowing, err = env.core.IsFollowingThread(env.ctx, core.KindChannel, env.viewer.Id, room.Id, root.Id)
	if err != nil {
		t.Fatalf("IsFollowingThread after unfollow: %v", err)
	}
	if isFollowing {
		t.Fatalf("core follow state = true, want false")
	}
}

func TestThreadServiceListFollowedThreadsRootAuthorFilter(t *testing.T) {
	env := newConnectAPITestEnv(t)
	ctx := withCaller(env.ctx, env.viewer)
	room := env.createJoinedRoom("root-author-filter")
	other, err := env.core.CreateUser(env.ctx, core.SystemActorID, "root-author", "Other Author", "password")
	require.NoError(t, err)
	_, err = env.core.JoinRoom(env.ctx, other.Id, core.KindChannel, other.Id, room.Id)
	require.NoError(t, err)
	mine := env.post(room.Id, env.viewer.Id, "my root", "")
	env.post(room.Id, other.Id, "reply by someone else", mine.Id)
	theirs := env.post(room.Id, other.Id, "their root", "")
	env.post(room.Id, env.viewer.Id, "my reply", theirs.Id)
	manual := env.post(room.Id, other.Id, "manually followed root", "")
	require.NoError(t, env.core.FollowThread(ctx, core.KindChannel, env.viewer.Id, room.Id, manual.Id))
	list := func(filter apiv1.ThreadRootAuthorFilter, offset int32, unread bool) *apiv1.ListFollowedThreadsResponse {
		t.Helper()
		response, err := env.threads.ListFollowedThreads(ctx, connect.NewRequest(&apiv1.ListFollowedThreadsRequest{
			RootAuthorFilter: filter, UnreadOnly: unread, Page: &apiv1.PageRequest{Limit: 1, Offset: offset},
		}))
		require.NoError(t, err)
		return response.Msg
	}
	viewer := apiv1.ThreadRootAuthorFilter_THREAD_ROOT_AUTHOR_FILTER_VIEWER
	others := apiv1.ThreadRootAuthorFilter_THREAD_ROOT_AUTHOR_FILTER_OTHERS
	// The viewer's root is behind both other roots in the unfiltered feed.
	page := list(viewer, 0, false)
	require.EqualValues(t, 1, page.Page.TotalCount)
	require.Len(t, page.Threads, 1)
	require.Equal(t, mine.Id, page.Threads[0].Thread.ThreadRootEventId)
	require.False(t, page.Page.HasMore)
	require.Empty(t, list(viewer, 1, false).Threads)
	require.Equal(t, mine.Id, list(viewer, 0, true).Threads[0].Thread.ThreadRootEventId)
	page = list(others, 0, false)
	require.EqualValues(t, 2, page.Page.TotalCount)
	require.True(t, page.Page.HasMore)
	require.Equal(t, manual.Id, page.Threads[0].Thread.ThreadRootEventId)
	require.Equal(t, theirs.Id, list(others, 1, false).Threads[0].Thread.ThreadRootEventId)
	require.EqualValues(t, 3, list(apiv1.ThreadRootAuthorFilter_THREAD_ROOT_AUTHOR_FILTER_UNSPECIFIED, 0, false).Page.TotalCount)
	for _, root := range []string{mine.Id, theirs.Id, manual.Id} {
		require.NoError(t, env.core.UnfollowThread(ctx, core.KindChannel, env.viewer.Id, room.Id, root))
	}
	require.Empty(t, list(viewer, 0, false).Threads)
	require.Empty(t, list(others, 0, false).Threads)
	_, err = env.threads.ListFollowedThreads(ctx, connect.NewRequest(&apiv1.ListFollowedThreadsRequest{RootAuthorFilter: 99}))
	require.Equal(t, connect.CodeInvalidArgument, errorCode(err))
	require.NoError(t, env.core.FollowThread(ctx, core.KindChannel, env.viewer.Id, room.Id, mine.Id))
	require.NoError(t, env.core.LeaveRoom(ctx, env.viewer.Id, core.KindChannel, env.viewer.Id, room.Id))
	require.Empty(t, list(viewer, 0, false).Threads)
}

func TestThreadServiceListFollowedThreadsOmitsFullyDeletedThreads(t *testing.T) {
	for _, kind := range []core.RoomKind{core.KindChannel, core.KindDM} {
		t.Run(string(kind), func(t *testing.T) {
			env := newConnectAPITestEnv(t)
			ctx := withCaller(env.ctx, env.viewer)
			room := env.createJoinedRoom("deleted-threads")
			if kind == core.KindDM {
				participant, err := env.core.CreateUser(env.ctx, core.SystemActorID, "thread-participant", "Participant", "password")
				require.NoError(t, err)
				room, _, err = env.core.FindOrCreateDM(env.ctx, env.viewer.Id, []string{participant.Id})
				require.NoError(t, err)
			}
			post := func(root string) string {
				t.Helper()
				event, err := env.core.PostMessage(env.ctx, kind, room.Id, env.viewer.Id, "thread content", nil, root, "", nil, false)
				require.NoError(t, err)
				return event.Id
			}
			remove := func(id string) {
				t.Helper()
				require.NoError(t, env.core.DeleteMessage(env.ctx, env.viewer.Id, kind, room.Id, id))
			}
			liveRoot := post("")
			remove(post(liveRoot))
			deletedRoot := post("")
			lastReply := post(deletedRoot)
			remove(deletedRoot)
			emptyRoot := post("")
			require.NoError(t, env.core.FollowThread(env.ctx, kind, env.viewer.Id, room.Id, emptyRoot))
			remove(emptyRoot)
			checkPages := func(want []string) {
				t.Helper()
				for _, order := range []apiv1.ThreadOrder{
					apiv1.ThreadOrder_THREAD_ORDER_UNSPECIFIED,
					apiv1.ThreadOrder_THREAD_ORDER_ACTIVITY,
					apiv1.ThreadOrder_THREAD_ORDER_CREATED,
				} {
					for offset := 0; offset <= len(want); offset++ {
						response, err := env.threads.ListFollowedThreads(ctx, connect.NewRequest(&apiv1.ListFollowedThreadsRequest{
							IncludeDirectMessageThreads: true, Order: order,
							Page: &apiv1.PageRequest{Limit: 1, Offset: int32(offset)},
						}))
						require.NoError(t, err)
						require.EqualValues(t, len(want), response.Msg.Page.TotalCount)
						require.Equal(t, offset+1 < len(want), response.Msg.Page.HasMore)
						if offset == len(want) {
							require.Empty(t, response.Msg.Threads)
						} else {
							require.Len(t, response.Msg.Threads, 1)
							require.Equal(t, want[offset], response.Msg.Threads[0].Thread.ThreadRootEventId)
						}
					}
				}
			}
			checkPages([]string{deletedRoot, liveRoot})
			remove(lastReply)
			checkPages([]string{liveRoot})
			remove(liveRoot)
			checkPages(nil)
			following, err := env.core.IsFollowingThread(env.ctx, kind, env.viewer.Id, room.Id, deletedRoot)
			require.NoError(t, err)
			require.True(t, following, "filtering must preserve durable follow state")
		})
	}
}

func TestThreadServiceListFollowedThreadsOrder(t *testing.T) {
	env := newConnectAPITestEnv(t)
	ctx := withCaller(env.ctx, env.viewer)
	room := env.createJoinedRoom("thread-order")
	oldRoot := env.post(room.Id, env.viewer.Id, "old root", "")
	newRoot := env.post(room.Id, env.viewer.Id, "new root without replies", "")
	require.NoError(t, env.core.FollowThread(ctx, core.KindChannel, env.viewer.Id, room.Id, newRoot.Id))
	env.post(room.Id, env.viewer.Id, "recent reply", oldRoot.Id)
	for _, test := range []struct {
		order apiv1.ThreadOrder
		roots []string
	}{
		{apiv1.ThreadOrder_THREAD_ORDER_UNSPECIFIED, []string{oldRoot.Id, newRoot.Id}},
		{apiv1.ThreadOrder_THREAD_ORDER_ACTIVITY, []string{oldRoot.Id, newRoot.Id}},
		{apiv1.ThreadOrder_THREAD_ORDER_CREATED, []string{newRoot.Id, oldRoot.Id}},
	} {
		for offset, root := range test.roots {
			response, err := env.threads.ListFollowedThreads(ctx, connect.NewRequest(&apiv1.ListFollowedThreadsRequest{
				Order: test.order, RootAuthorFilter: apiv1.ThreadRootAuthorFilter_THREAD_ROOT_AUTHOR_FILTER_VIEWER,
				Page: &apiv1.PageRequest{Limit: 1, Offset: int32(offset)},
			}))
			require.NoError(t, err)
			require.Len(t, response.Msg.Threads, 1)
			require.Equal(t, root, response.Msg.Threads[0].Thread.ThreadRootEventId)
			require.EqualValues(t, 2, response.Msg.Page.TotalCount)
			require.Equal(t, offset == 0, response.Msg.Page.HasMore)
		}
	}
	_, err := env.threads.ListFollowedThreads(ctx, connect.NewRequest(&apiv1.ListFollowedThreadsRequest{Order: 99}))
	require.Equal(t, connect.CodeInvalidArgument, errorCode(err))
}

func TestThreadServiceListFollowedThreadsReturnsHydratedPage(t *testing.T) {
	env := newConnectAPITestEnv(t)
	room := env.createJoinedRoom("followed-thread-list")
	participant, err := env.core.CreateUser(env.ctx, core.SystemActorID, "thread-list-participant", "Thread List Participant", "password")
	if err != nil {
		t.Fatalf("CreateUser participant: %v", err)
	}
	if _, err := env.core.JoinRoom(env.ctx, participant.Id, core.KindChannel, participant.Id, room.Id); err != nil {
		t.Fatalf("JoinRoom participant: %v", err)
	}
	root := env.post(room.Id, env.viewer.Id, "root body", "")
	reply := env.post(room.Id, participant.Id, "reply body", root.Id)

	if _, err := env.threads.ListFollowedThreads(env.ctx, connect.NewRequest(&apiv1.ListFollowedThreadsRequest{
		Page: &apiv1.PageRequest{Limit: 20},
	})); errorCode(err) != connect.CodeUnauthenticated {
		t.Fatalf("unauthenticated ListFollowedThreads code = %v, want %v", errorCode(err), connect.CodeUnauthenticated)
	}

	ctx := withCaller(env.ctx, env.viewer)
	if _, err := env.threads.FollowThread(ctx, connect.NewRequest(&apiv1.FollowThreadRequest{
		RoomId:            room.Id,
		ThreadRootEventId: root.Id,
	})); err != nil {
		t.Fatalf("FollowThread: %v", err)
	}

	resp, err := env.threads.ListFollowedThreads(ctx, connect.NewRequest(&apiv1.ListFollowedThreadsRequest{
		Page: &apiv1.PageRequest{Limit: 20},
	}))
	if err != nil {
		t.Fatalf("ListFollowedThreads: %v", err)
	}
	if resp.Msg.GetPage().GetTotalCount() != 1 || resp.Msg.GetPage().GetHasMore() {
		t.Fatalf("ListFollowedThreads page metadata = total %d hasMore %v, want total 1 hasMore false", resp.Msg.GetPage().GetTotalCount(), resp.Msg.GetPage().GetHasMore())
	}
	if len(resp.Msg.GetThreads()) != 1 {
		t.Fatalf("ListFollowedThreads returned %d threads, want 1", len(resp.Msg.GetThreads()))
	}

	thread := resp.Msg.GetThreads()[0]
	if thread.GetRoom().GetId() != room.Id || thread.GetRoom().GetName() != room.Name || thread.GetThread().GetThreadRootEventId() != root.Id {
		t.Fatalf("followed thread identity = room %q name %q root %q, want room %q name %q root %q", thread.GetRoom().GetId(), thread.GetRoom().GetName(), thread.GetThread().GetThreadRootEventId(), room.Id, room.Name, root.Id)
	}
	if thread.GetThread().GetReplyCount() != 1 || !thread.GetThread().GetViewerState().GetHasUnreadReplies() || thread.GetThread().GetLastReplyAt() == nil {
		t.Fatalf("followed thread metadata = replies %d unread %v lastReplyAt %v, want replies 1 unread true lastReplyAt set", thread.GetThread().GetReplyCount(), thread.GetThread().GetViewerState().GetHasUnreadReplies(), thread.GetThread().GetLastReplyAt())
	}
	rootMessage := thread.GetRootMessage()
	if rootMessage == nil || rootMessage.GetId() != root.Id {
		t.Fatalf("root message = %+v, want hydrated message %s", rootMessage, root.Id)
	}
	if got := rootMessage.GetBody(); got != "root body" {
		t.Fatalf("root message body = %q, want root body", got)
	}
	latestReply := thread.GetLatestReply()
	if latestReply == nil || latestReply.GetId() != reply.Id || latestReply.GetBody() != "reply body" {
		t.Fatalf("latest reply = %+v, want hydrated reply %s", latestReply, reply.Id)
	}
	users := resp.Msg.GetIncludes().GetUsers()
	if users[env.viewer.Id] == nil || users[participant.Id] == nil {
		t.Fatalf("includes users missing viewer or participant: got %d included users", len(users))
	}
}

func TestThreadServiceListFollowedThreadsUnreadOnly(t *testing.T) {
	env := newConnectAPITestEnv(t)
	room := env.createJoinedRoom("followed-unread-only")
	participant, err := env.core.CreateUser(env.ctx, core.SystemActorID, "thread-unread-participant", "Thread Unread Participant", "password")
	if err != nil {
		t.Fatalf("CreateUser participant: %v", err)
	}
	if _, err := env.core.JoinRoom(env.ctx, participant.Id, core.KindChannel, participant.Id, room.Id); err != nil {
		t.Fatalf("JoinRoom participant: %v", err)
	}
	ctx := withCaller(env.ctx, env.viewer)
	var roots []string
	for _, body := range []string{"read root", "unread root", "newest read root"} {
		root := env.post(room.Id, env.viewer.Id, body, "")
		env.post(room.Id, participant.Id, "reply to "+body, root.Id)
		if _, err := env.threads.FollowThread(ctx, connect.NewRequest(&apiv1.FollowThreadRequest{
			RoomId:            room.Id,
			ThreadRootEventId: root.Id,
		})); err != nil {
			t.Fatalf("FollowThread: %v", err)
		}
		roots = append(roots, root.Id)
	}
	for _, rootID := range []string{roots[0], roots[2]} {
		if _, err := env.core.ReadState().MarkThreadAsRead(env.ctx, env.viewer.Id, room.Id, rootID, ""); err != nil {
			t.Fatalf("MarkThreadAsRead: %v", err)
		}
	}

	resp, err := env.threads.ListFollowedThreads(ctx, connect.NewRequest(&apiv1.ListFollowedThreadsRequest{
		Page:       &apiv1.PageRequest{Limit: 1},
		UnreadOnly: true,
	}))
	if err != nil {
		t.Fatalf("ListFollowedThreads unread only: %v", err)
	}
	if resp.Msg.GetPage().GetTotalCount() != 1 || resp.Msg.GetPage().GetHasMore() {
		t.Fatalf("unread page metadata = total %d hasMore %v, want total 1 hasMore false", resp.Msg.GetPage().GetTotalCount(), resp.Msg.GetPage().GetHasMore())
	}
	if len(resp.Msg.GetThreads()) != 1 || resp.Msg.GetThreads()[0].GetThread().GetThreadRootEventId() != roots[1] {
		t.Fatalf("unread page threads = %+v, want only %s", resp.Msg.GetThreads(), roots[1])
	}
	if !resp.Msg.GetThreads()[0].GetThread().GetViewerState().GetHasUnreadReplies() {
		t.Fatal("unread page thread has hasUnreadReplies = false")
	}

	resp, err = env.threads.ListFollowedThreads(ctx, connect.NewRequest(&apiv1.ListFollowedThreadsRequest{
		Page: &apiv1.PageRequest{Limit: 1},
	}))
	if err != nil {
		t.Fatalf("ListFollowedThreads all: %v", err)
	}
	if resp.Msg.GetPage().GetTotalCount() != 3 || !resp.Msg.GetPage().GetHasMore() {
		t.Fatalf("complete page metadata = total %d hasMore %v, want total 3 hasMore true", resp.Msg.GetPage().GetTotalCount(), resp.Msg.GetPage().GetHasMore())
	}
}

func TestThreadServiceListFollowedThreadsFiltersMembershipLoss(t *testing.T) {
	env := newConnectAPITestEnv(t)
	room := env.createJoinedRoom("followed-loss")
	participant, err := env.core.CreateUser(env.ctx, core.SystemActorID, "thread-loss-participant", "Thread Loss Participant", "password")
	if err != nil {
		t.Fatalf("CreateUser participant: %v", err)
	}
	if _, err := env.core.JoinRoom(env.ctx, participant.Id, core.KindChannel, participant.Id, room.Id); err != nil {
		t.Fatalf("JoinRoom participant: %v", err)
	}
	root := env.post(room.Id, env.viewer.Id, "root body", "")
	env.post(room.Id, participant.Id, "reply body", root.Id)

	ctx := withCaller(env.ctx, env.viewer)
	if _, err := env.threads.FollowThread(ctx, connect.NewRequest(&apiv1.FollowThreadRequest{
		RoomId:            room.Id,
		ThreadRootEventId: root.Id,
	})); err != nil {
		t.Fatalf("FollowThread: %v", err)
	}
	if err := env.core.LeaveRoom(env.ctx, env.viewer.Id, core.KindChannel, env.viewer.Id, room.Id); err != nil {
		t.Fatalf("LeaveRoom viewer: %v", err)
	}

	resp, err := env.threads.ListFollowedThreads(ctx, connect.NewRequest(&apiv1.ListFollowedThreadsRequest{
		Page: &apiv1.PageRequest{Limit: 20},
	}))
	if err != nil {
		t.Fatalf("ListFollowedThreads: %v", err)
	}
	if got := len(resp.Msg.GetThreads()); got != 0 {
		t.Fatalf("ListFollowedThreads returned %d threads after membership loss, want 0", got)
	}
	if resp.Msg.GetPage().GetTotalCount() != 0 || resp.Msg.GetPage().GetHasMore() {
		t.Fatalf("ListFollowedThreads page metadata = total %d hasMore %v, want total 0 hasMore false", resp.Msg.GetPage().GetTotalCount(), resp.Msg.GetPage().GetHasMore())
	}
}

func TestThreadServiceListFollowedThreadsRequiresDMOptIn(t *testing.T) {
	env := newConnectAPITestEnv(t)
	participant, err := env.core.CreateUser(env.ctx, core.SystemActorID, "thread-dm-participant", "Thread DM Participant", "password")
	if err != nil {
		t.Fatalf("CreateUser participant: %v", err)
	}
	dm, _, err := env.core.FindOrCreateDM(env.ctx, env.viewer.Id, []string{participant.Id})
	if err != nil {
		t.Fatalf("FindOrCreateDM: %v", err)
	}
	root, err := env.core.PostMessage(env.ctx, core.KindDM, dm.Id, env.viewer.Id, "root body", nil, "", "", nil, false)
	if err != nil {
		t.Fatalf("PostMessage root: %v", err)
	}
	if err := env.core.FollowThread(env.ctx, core.KindDM, env.viewer.Id, dm.Id, root.Id); err != nil {
		t.Fatalf("FollowThread: %v", err)
	}

	resp, err := env.threads.ListFollowedThreads(withCaller(env.ctx, env.viewer), connect.NewRequest(&apiv1.ListFollowedThreadsRequest{
		Page: &apiv1.PageRequest{Limit: 20},
	}))
	if err != nil {
		t.Fatalf("ListFollowedThreads: %v", err)
	}
	if got := len(resp.Msg.GetThreads()); got != 0 {
		t.Fatalf("ListFollowedThreads returned %d DM threads in the channel list, want 0", got)
	}
	if resp.Msg.GetPage().GetTotalCount() != 0 || resp.Msg.GetPage().GetHasMore() {
		t.Fatalf("ListFollowedThreads page metadata = total %d hasMore %v, want total 0 hasMore false", resp.Msg.GetPage().GetTotalCount(), resp.Msg.GetPage().GetHasMore())
	}

	resp, err = env.threads.ListFollowedThreads(withCaller(env.ctx, env.viewer), connect.NewRequest(&apiv1.ListFollowedThreadsRequest{
		Page:                        &apiv1.PageRequest{Limit: 20},
		IncludeDirectMessageThreads: true,
	}))
	if err != nil {
		t.Fatalf("ListFollowedThreads with DM opt-in: %v", err)
	}
	if got := len(resp.Msg.GetThreads()); got != 1 {
		t.Fatalf("ListFollowedThreads with DM opt-in returned %d threads, want 1", got)
	}
	thread := resp.Msg.GetThreads()[0]
	if thread.GetRoom().GetId() != dm.Id || thread.GetThread().GetThreadRootEventId() != root.Id {
		t.Fatalf("DM followed thread = %+v, want room %q root %q", thread, dm.Id, root.Id)
	}
	if got := thread.GetDirectMessageParticipantUserIds(); len(got) != 2 {
		t.Fatalf("DM participant IDs = %v, want two participants", got)
	}
	for _, filter := range []apiv1.ThreadRootAuthorFilter{
		apiv1.ThreadRootAuthorFilter_THREAD_ROOT_AUTHOR_FILTER_VIEWER,
		apiv1.ThreadRootAuthorFilter_THREAD_ROOT_AUTHOR_FILTER_OTHERS,
	} {
		response, err := env.threads.ListFollowedThreads(withCaller(env.ctx, env.viewer), connect.NewRequest(&apiv1.ListFollowedThreadsRequest{
			IncludeDirectMessageThreads: true, RootAuthorFilter: filter,
		}))
		require.NoError(t, err)
		if filter == apiv1.ThreadRootAuthorFilter_THREAD_ROOT_AUTHOR_FILTER_VIEWER {
			require.Len(t, response.Msg.Threads, 1)
			require.Equal(t, root.Id, response.Msg.Threads[0].Thread.ThreadRootEventId)
		} else {
			require.Empty(t, response.Msg.Threads)
		}
	}
}

func TestThreadServiceListFollowedThreadsLabelsDeletedDMParticipant(t *testing.T) {
	env := newConnectAPITestEnv(t)
	participant, err := env.core.CreateUser(env.ctx, core.SystemActorID, "thread-dm-deleted", "Thread DM Deleted", "password")
	if err != nil {
		t.Fatalf("CreateUser participant: %v", err)
	}
	dm, _, err := env.core.FindOrCreateDM(env.ctx, env.viewer.Id, []string{participant.Id})
	if err != nil {
		t.Fatalf("FindOrCreateDM: %v", err)
	}
	root, err := env.core.PostMessage(env.ctx, core.KindDM, dm.Id, env.viewer.Id, "root body", nil, "", "", nil, false)
	if err != nil {
		t.Fatalf("PostMessage root: %v", err)
	}
	if err := env.core.FollowThread(env.ctx, core.KindDM, env.viewer.Id, dm.Id, root.Id); err != nil {
		t.Fatalf("FollowThread: %v", err)
	}
	if err := env.core.DeleteUser(env.ctx, participant.Id, participant.Id); err != nil {
		t.Fatalf("DeleteUser: %v", err)
	}

	resp, err := env.threads.ListFollowedThreads(withCaller(env.ctx, env.viewer), connect.NewRequest(&apiv1.ListFollowedThreadsRequest{
		Page:                        &apiv1.PageRequest{Limit: 20},
		IncludeDirectMessageThreads: true,
	}))
	if err != nil {
		t.Fatalf("ListFollowedThreads: %v", err)
	}
	if got := len(resp.Msg.GetThreads()); got != 1 {
		t.Fatalf("ListFollowedThreads returned %d threads, want 1", got)
	}
	got := resp.Msg.GetThreads()[0].GetDirectMessageParticipantUserIds()
	if !slices.Contains(got, env.viewer.Id) || !slices.Contains(got, participant.Id) || len(got) != 2 {
		t.Fatalf("DM participant IDs = %v, want the viewer and the deleted participant", got)
	}
	deleted := resp.Msg.GetIncludes().GetUsers()[participant.Id]
	if deleted == nil || !deleted.GetDeleted() {
		t.Fatalf("included deleted participant = %+v, want a deleted user", deleted)
	}
}

func TestFollowedThreadsResponseOmitsUnavailableRooms(t *testing.T) {
	env := newConnectAPITestEnv(t)
	page := &core.FollowedThreadsPage{
		Threads: []*core.FollowedThread{{
			Kind:              core.KindChannel,
			RoomID:            "missing-room",
			ThreadRootEventID: "missing-root",
		}},
		TotalCount: 1,
	}

	resp, err := followedThreadsResponse(env.ctx, env.api, env.viewer.Id, page)
	if err != nil {
		t.Fatalf("followedThreadsResponse: %v", err)
	}
	if got := len(resp.GetThreads()); got != 0 {
		t.Fatalf("followedThreadsResponse returned %d unavailable threads, want 0", got)
	}
}

func TestRoomTimelineEchoUsesUnavailableOriginalWithoutStaleContent(t *testing.T) {
	env := newConnectAPITestEnv(t)
	ctx := withCaller(env.ctx, env.viewer)
	room := env.createJoinedRoom("echo-unavailable")
	root := env.post(room.Id, env.viewer.Id, "root", "")
	reply, err := env.core.PostMessage(env.ctx, core.KindChannel, room.Id, env.viewer.Id, "original", nil, root.Id, "", nil, true)
	if err != nil {
		t.Fatal(err)
	}
	echoID, ok := env.core.ChannelEchoEventID(reply.Id)
	if !ok {
		t.Fatal("missing echo")
	}
	corruptMessageBody(t, env.ctx, env, room.Id, reply.Id, env.viewer.Id)
	response, err := env.rooms.GetRoomEvents(ctx, connect.NewRequest(&apiv1.GetRoomEventsRequest{RoomId: room.Id, Limit: 20}))
	if err != nil {
		t.Fatal(err)
	}
	echo := timelinePageEvent(response.Msg.GetPage(), echoID)
	if echo == nil {
		t.Fatal("missing echo row")
	}
	message := echo.GetMessagePosted().GetMessage()
	if message == nil || message.Body != nil || message.DeletedAt != nil {
		t.Fatalf("echo should be unavailable without a deletion: %v", message)
	}
}

func TestMessageBatchHydratesEchoAndOriginalAfterAuthorizedAliasEdit(t *testing.T) {
	env := newConnectAPITestEnv(t)
	ctx := withCaller(env.ctx, env.viewer)
	room := env.createJoinedRoom("echo-batch")
	root := env.post(room.Id, env.viewer.Id, "root", "")
	reply, err := env.core.PostMessage(env.ctx, core.KindChannel, room.Id, env.viewer.Id, "original", nil, root.Id, root.Id, nil, true)
	require.NoError(t, err)
	echoID, ok := env.core.ChannelEchoEventID(reply.Id)
	require.True(t, ok)
	other, err := env.core.CreateUser(env.ctx, core.SystemActorID, "echo-other", "Echo Other", "password123")
	require.NoError(t, err)
	_, err = env.core.JoinRoom(env.ctx, other.Id, core.KindChannel, other.Id, room.Id)
	require.NoError(t, err)
	text := "alias edit"
	_, err = env.messages.UpdateMessage(withCaller(env.ctx, other), connect.NewRequest(&apiv1.UpdateMessageRequest{RoomId: room.Id, EventId: echoID, Body: &text}))
	require.Equal(t, connect.CodePermissionDenied, errorCode(err))
	_, err = env.messages.UpdateMessage(ctx, connect.NewRequest(&apiv1.UpdateMessageRequest{RoomId: room.Id, EventId: echoID, Body: &text}))
	require.NoError(t, err)
	batch, err := env.messages.BatchGetMessages(ctx, connect.NewRequest(&apiv1.BatchGetMessagesRequest{RoomId: room.Id, EventIds: []string{reply.Id, echoID}}))
	require.NoError(t, err)
	require.Len(t, batch.Msg.GetMessages(), 2)
	for _, message := range batch.Msg.GetMessages() {
		require.Equal(t, text, message.GetBody())
		require.Equal(t, root.Id, message.GetInReplyTo())
		require.NotNil(t, message.GetUpdatedAt())
	}
}

func TestRoomTimelineDeparturePrivacy(t *testing.T) {
	env := newConnectAPITestEnv(t)
	ctx := env.ctx
	moderator, err := env.core.CreateUser(ctx, core.SystemActorID, "departure-mod", "Moderator", "password")
	require.NoError(t, err)
	target, err := env.core.CreateUser(ctx, core.SystemActorID, "departure-target", "Target", "password")
	require.NoError(t, err)

	read := func(roomID string) *apiv1.RoomTimelinePage {
		t.Helper()
		resp, err := env.rooms.GetRoomEvents(withCaller(ctx, env.viewer), connect.NewRequest(&apiv1.GetRoomEventsRequest{RoomId: roomID, Limit: 20}))
		require.NoError(t, err)
		return resp.Msg.GetPage()
	}
	const reason = "private moderation detail"
	room := env.createJoinedRoom("departure-privacy")
	env.grantRoomManage(t, room.Id, moderator.Id)
	require.NoError(t, env.core.GrantUserRoomPermission(ctx, core.SystemActorID, room.Id, moderator.Id, core.PermRoomMemberRemove))
	for _, action := range []string{"manage", "moderate", "suspend"} {
		_, err = env.core.RoomCommands().AddMember(ctx, core.RoomUserInput{ActorID: moderator.Id, RoomID: room.Id, UserID: target.Id})
		require.NoError(t, err)
		if action == "manage" {
			_, err = env.core.RoomCommands().RemoveMember(ctx, core.RoomUserInput{ActorID: moderator.Id, RoomID: room.Id, UserID: target.Id})
		} else {
			err = env.core.RoomCommands().RemoveUser(ctx, core.RoomRemoveUserInput{ActorID: moderator.Id, RoomID: room.Id, UserID: target.Id, Reason: reason, Suspension: action == "suspend"})
		}
		require.NoError(t, err)
	}
	page := read(room.Id)
	var leaves int
	for _, event := range page.GetEvents() {
		if joined := event.GetUserJoinedRoom(); joined != nil {
			require.Nil(t, joined.AddedByUserId)
		}
		if left := event.GetUserLeftRoom(); left != nil {
			leaves++
			require.Equal(t, target.Id, event.GetActorId())
			require.Empty(t, left.GetRemovedByUserId())
		}
	}
	require.Equal(t, 3, leaves)
	require.Contains(t, page.GetIncludes().GetUsers(), target.Id)
	require.NotContains(t, page.GetIncludes().GetUsers(), moderator.Id)
	data, err := proto.Marshal(page)
	require.NoError(t, err)
	require.False(t, bytes.Contains(data, []byte(moderator.Id)))
	require.False(t, bytes.Contains(data, []byte(reason)))
	stored, _, err := env.core.EventPublisher.SubjectEvents(ctx, evtstream.RoomAggregate(room.Id).Subject(evtstream.EventUserLeftRoom))
	require.NoError(t, err)
	require.Empty(t, stored)

	// A later group move must not erase the original peer attribution.
	conversation, err := env.core.RoomCommands().CreateRoom(ctx, core.RoomCreateInput{ActorID: env.viewer.Id, Private: true})
	require.NoError(t, err)
	_, err = env.core.RoomCommands().AddMember(ctx, core.RoomUserInput{ActorID: env.viewer.Id, RoomID: conversation.Id, UserID: target.Id})
	require.NoError(t, err)
	removed, err := env.core.RoomCommands().RemoveMember(ctx, core.RoomUserInput{ActorID: env.viewer.Id, RoomID: conversation.Id, UserID: target.Id})
	require.NoError(t, err)
	require.True(t, removed)
	groups, err := env.core.ListRoomGroupsOrdered(ctx, core.KindChannel)
	require.NoError(t, err)
	require.NotEmpty(t, groups)
	require.NoError(t, env.core.RoomLayout().MoveRoomToGroup(ctx, core.SystemActorID, conversation.Id, groups[0].Id))
	for range 2 {
		page := read(conversation.Id)
		var adds int
		for _, row := range page.GetEvents() {
			if row.GetUserJoinedRoom() != nil && row.GetActorId() == target.Id {
				adds++
				require.Equal(t, env.viewer.Id, row.GetUserJoinedRoom().GetAddedByUserId())
			}
		}
		require.Equal(t, 1, adds)
		require.Contains(t, page.GetIncludes().GetUsers(), env.viewer.Id)
	}
	rows := read(conversation.Id).GetEvents()
	require.NotEmpty(t, rows)
	last := rows[len(rows)-1]
	require.Equal(t, target.Id, last.GetActorId())
	require.Equal(t, env.viewer.Id, last.GetUserLeftRoom().GetRemovedByUserId())
}
