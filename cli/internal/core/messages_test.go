package core

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"
	"unicode/utf8"

	runtimestatev1 "github.com/chattocorp/chatto/cli/internal/pb/chatto/core/runtime_state/v1"

	"github.com/chattocorp/chatto/cli/internal/encryption"
	"github.com/chattocorp/chatto/cli/internal/evtstream"
	evtv1 "github.com/chattocorp/chatto/cli/internal/pb/chatto/core/evt/v1"
	"github.com/chattocorp/chatto/pkg/events"
	jobqueue "github.com/chattocorp/chatto/pkg/jobs"
	"github.com/nats-io/nats.go/jetstream"
	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/proto"
)

func TestChattoCore_PostMessage(t *testing.T) {
	core, _ := setupTestCore(t)
	ctx := testContext(t)

	// Create space, room, and user
	room := mustCreateRoom(t, ctx, core, "test-user", KindChannel, "", "General", "General discussion")
	user := mustCreateUser(t, ctx, core, "system", "testuser", "testuser", "password123")

	// Join space and room (required for posting messages)
	core.JoinRoom(ctx, user.Id, KindChannel, user.Id, room.Id)

	// Post a message
	messageBody := "Hello, world!"
	roomEvent, err := core.PostMessage(ctx, KindChannel, room.Id, user.Id, messageBody, nil, "", "", nil, false)
	if err != nil {
		t.Fatalf("Failed to post message: %v", err)
	}

	// Verify returned event metadata
	if roomEvent.ActorId != user.Id {
		t.Errorf("Event ActorId = %s, want %s", roomEvent.ActorId, user.Id)
	}

	// Verify it's a MessagePosted event
	messagePosted := roomEvent.GetMessagePosted()
	if messagePosted == nil {
		t.Fatal("Event should be a MessagePosted event")
	}

	// Verify room_id is set on the concrete event.
	if messagePosted.RoomId != room.Id {
		t.Errorf("MessagePosted.RoomId = %s, want %s", messagePosted.RoomId, room.Id)
	}

	// Body is lazy-loaded from the body projection using the message event ID.
	fetchedBody, err := core.GetMessageBody(ctx, roomEvent.Id)
	if err != nil {
		t.Fatalf("Failed to fetch message body: %v", err)
	}
	if fetchedBody != messageBody {
		t.Errorf("Message body = %s, want %s", fetchedBody, messageBody)
	}

}

func TestMessageModelPostMessageCreatesEmptyThreadAndFollowsAuthor(t *testing.T) {
	chatto, _ := setupTestCore(t)
	ctx := testContext(t)
	user, err := chatto.CreateUser(ctx, SystemActorID, "thread-root-author", "Thread Root Author", "password123")
	require.NoError(t, err)
	room, err := chatto.CreateRoom(ctx, user.Id, KindChannel, "", "thread-root-room", "")
	require.NoError(t, err)
	_, err = chatto.JoinRoom(ctx, user.Id, KindChannel, user.Id, room.Id)
	require.NoError(t, err)
	agg := evtstream.RoomAggregate(room.Id)
	beforeSeq, err := chatto.EventPublisher.LastSubjectSeq(ctx, agg.AllEventsFilter())
	require.NoError(t, err)

	result, err := chatto.Messages().PostMessage(ctx, MessagePostInput{
		ActorID:      user.Id,
		RoomID:       room.Id,
		Body:         "Please discuss this in a thread",
		CreateThread: true,
	})
	require.NoError(t, err)
	require.NotNil(t, result.Event)
	require.Empty(t, result.Event.GetMessagePosted().GetInThread())

	metadata := chatto.GetThreadMetadata(result.Event.Id)
	require.True(t, metadata.Exists)
	require.Zero(t, metadata.ReplyCount)
	following, err := chatto.IsFollowingThread(ctx, KindChannel, user.Id, room.Id, result.Event.Id)
	require.NoError(t, err)
	require.True(t, following)

	createdBatch, _, err := chatto.EventPublisher.SubjectEventsAfter(ctx, agg.AllEventsFilter(), beforeSeq)
	require.NoError(t, err)
	require.Len(t, createdBatch, 4)
	require.NotNil(t, createdBatch[0].GetMessageBody(), "the encrypted body must precede its public message")
	require.NotNil(t, createdBatch[1].GetMessagePosted())
	require.Equal(t, result.Event.Id, createdBatch[1].Id)
	require.NotNil(t, createdBatch[2].GetThreadFollowed(), "the author follow must precede thread publication")
	require.NotNil(t, createdBatch[3].GetThreadCreated(), "thread publication must follow the projected root")

	created, _, err := chatto.EventPublisher.SubjectEvents(ctx, agg.Subject(evtstream.EventThreadCreated))
	require.NoError(t, err)
	require.Len(t, created, 1)
	require.Equal(t, result.Event.Id, created[0].GetThreadCreated().GetThreadRootEventId())
	followed, _, err := chatto.EventPublisher.SubjectEvents(ctx, agg.Subject(evtstream.EventThreadFollowed))
	require.NoError(t, err)
	require.Len(t, followed, 1)
	require.Equal(t, evtv1.ThreadFollowSource_THREAD_FOLLOW_SOURCE_ROOT_AUTHOR_CREATED, followed[0].GetThreadFollowed().GetSource())
}

func TestExplicitThreadCreationRechecksAuthorizationAfterConcurrentRevocation(t *testing.T) {
	chatto, _ := setupTestCore(t)
	ctx := testContext(t)
	user, err := chatto.CreateUser(ctx, SystemActorID, "thread-revocation-author", "Thread Revocation Author", "password123")
	require.NoError(t, err)
	room, err := chatto.CreateRoom(ctx, user.Id, KindChannel, "", "thread-revocation-room", "")
	require.NoError(t, err)
	_, err = chatto.JoinRoom(ctx, user.Id, KindChannel, user.Id, room.Id)
	require.NoError(t, err)

	authorizationChecks := 0
	authorize := func(ctx context.Context) error {
		authorizationChecks++
		_, err := chatto.Messages().AuthorizePost(ctx, MessagePostAuthorizationInput{
			ActorID:      user.Id,
			RoomID:       room.Id,
			Body:         "must not be committed",
			CreateThread: true,
		})
		if err != nil {
			return err
		}
		if authorizationChecks == 1 {
			// Simulate a revocation landing immediately after the successful
			// authorization decision but before the message batch commits.
			return chatto.DenyUserRoomPermission(ctx, SystemActorID, room.Id, user.Id, PermMessagePost)
		}
		return nil
	}

	_, err = chatto.PostMessage(ctx, KindChannel, room.Id, user.Id, "must not be committed", nil, "", "", nil, false,
		WithThreadCreation(),
		withPostMessageCommitAuthorization(func(ctx context.Context, _ string) error { return authorize(ctx) }),
	)
	require.ErrorIs(t, err, ErrPermissionDenied)
	require.GreaterOrEqual(t, authorizationChecks, 2, "authorization must be rerun after its inputs change")

	agg := evtstream.RoomAggregate(room.Id)
	posted, _, err := chatto.EventPublisher.SubjectEvents(ctx, agg.Subject(evtstream.EventMessagePosted))
	require.NoError(t, err)
	require.Empty(t, posted, "the root message must not commit after permission revocation")
	created, _, err := chatto.EventPublisher.SubjectEvents(ctx, agg.Subject(evtstream.EventThreadCreated))
	require.NoError(t, err)
	require.Empty(t, created, "the thread must not commit after permission revocation")
}

func TestExplicitThreadCreationRechecksMembershipAfterConcurrentLeave(t *testing.T) {
	chatto, _ := setupTestCore(t)
	ctx := testContext(t)
	user, err := chatto.CreateUser(ctx, SystemActorID, "thread-leave-author", "Thread Leave Author", "password123")
	require.NoError(t, err)
	room, err := chatto.CreateRoom(ctx, user.Id, KindChannel, "", "thread-leave-room", "")
	require.NoError(t, err)
	_, err = chatto.JoinRoom(ctx, user.Id, KindChannel, user.Id, room.Id)
	require.NoError(t, err)

	authorizationChecks := 0
	authorize := func(ctx context.Context) error {
		authorizationChecks++
		_, err := chatto.Messages().AuthorizePost(ctx, MessagePostAuthorizationInput{
			ActorID:      user.Id,
			RoomID:       room.Id,
			Body:         "must not be committed",
			CreateThread: true,
		})
		if err != nil {
			return err
		}
		if authorizationChecks == 1 {
			// Simulate the actor leaving immediately after the successful
			// authorization decision but before the message batch commits.
			return chatto.LeaveRoom(ctx, user.Id, KindChannel, user.Id, room.Id)
		}
		return nil
	}

	_, err = chatto.PostMessage(ctx, KindChannel, room.Id, user.Id, "must not be committed", nil, "", "", nil, false,
		WithThreadCreation(),
		withPostMessageCommitAuthorization(func(ctx context.Context, _ string) error { return authorize(ctx) }),
	)
	require.ErrorIs(t, err, ErrNotRoomMember)
	require.GreaterOrEqual(t, authorizationChecks, 2, "authorization must be rerun after the room OCC conflict")

	agg := evtstream.RoomAggregate(room.Id)
	posted, _, err := chatto.EventPublisher.SubjectEvents(ctx, agg.Subject(evtstream.EventMessagePosted))
	require.NoError(t, err)
	require.Empty(t, posted, "the root message must not commit after the actor leaves")
	created, _, err := chatto.EventPublisher.SubjectEvents(ctx, agg.Subject(evtstream.EventThreadCreated))
	require.NoError(t, err)
	require.Empty(t, created, "the thread must not commit after the actor leaves")
}

func TestMessageModelRejectsCreateThreadForReply(t *testing.T) {
	chatto, _ := setupTestCore(t)
	ctx := testContext(t)
	user, err := chatto.CreateUser(ctx, SystemActorID, "thread-create-validation", "Thread Create Validation", "password123")
	require.NoError(t, err)
	room, err := chatto.CreateRoom(ctx, user.Id, KindChannel, "", "thread-create-validation", "")
	require.NoError(t, err)
	_, err = chatto.JoinRoom(ctx, user.Id, KindChannel, user.Id, room.Id)
	require.NoError(t, err)
	root, err := chatto.PostMessage(ctx, KindChannel, room.Id, user.Id, "root", nil, "", "", nil, false)
	require.NoError(t, err)

	_, err = chatto.Messages().PostMessage(ctx, MessagePostInput{
		ActorID:           user.Id,
		RoomID:            room.Id,
		Body:              "invalid",
		ThreadRootEventID: root.Id,
		CreateThread:      true,
	})
	require.ErrorIs(t, err, ErrInvalidArgument)

	reply, err := chatto.PostMessage(ctx, KindChannel, room.Id, user.Id, "reply", nil, root.Id, "", nil, false)
	require.NoError(t, err)
	_, err = chatto.Messages().PostMessage(ctx, MessagePostInput{
		ActorID:      user.Id,
		RoomID:       room.Id,
		Body:         "invalid inherited reply",
		InReplyTo:    reply.Id,
		CreateThread: true,
	})
	require.ErrorIs(t, err, ErrInvalidArgument)

	created, _, err := chatto.EventPublisher.SubjectEvents(ctx, evtstream.RoomAggregate(room.Id).Subject(evtstream.EventThreadCreated))
	require.NoError(t, err)
	require.Len(t, created, 1, "rejected nested thread creation must not persist another thread")
}

func TestPostMessageRejectsEchoAsThreadRoot(t *testing.T) {
	core, _ := setupTestCore(t)
	ctx := testContext(t)

	user, err := core.CreateUser(ctx, SystemActorID, "echo-root-user", "Echo Root User", "password123")
	require.NoError(t, err)
	room, err := core.CreateRoom(ctx, user.Id, KindChannel, "", "echo-root-room", "")
	require.NoError(t, err)
	_, err = core.JoinRoom(ctx, user.Id, KindChannel, user.Id, room.Id)
	require.NoError(t, err)

	root, err := core.PostMessage(ctx, KindChannel, room.Id, user.Id, "root", nil, "", "", nil, false)
	require.NoError(t, err)
	reply, err := core.PostMessage(ctx, KindChannel, room.Id, user.Id, "reply", nil, root.Id, "", nil, true)
	require.NoError(t, err)

	roomEvents, err := core.GetRoomEvents(ctx, KindChannel, room.Id, 50, nil)
	require.NoError(t, err)
	var echoID string
	for _, event := range roomEvents.Events {
		if message := event.GetMessagePosted(); message != nil && message.GetEchoOfEventId() == reply.Id {
			echoID = event.Id
			break
		}
	}
	require.NotEmpty(t, echoID)

	_, err = core.PostMessage(ctx, KindChannel, room.Id, user.Id, "invalid core reply", nil, echoID, echoID, nil, false)
	require.ErrorIs(t, err, ErrInvalidArgument)

	_, err = core.Messages().PostMessage(ctx, MessagePostInput{
		ActorID:           user.Id,
		RoomID:            room.Id,
		Body:              "invalid model reply",
		ThreadRootEventID: echoID,
		InReplyTo:         echoID,
	})
	require.ErrorIs(t, err, ErrInvalidArgument)
}

// postMessageAssetWaitKey marks the context of the PostMessage call under
// test, so the asset wait override ignores waits from background workers.
type postMessageAssetWaitKey struct{}

func TestPostMessageWaitsForAssetProjectionMessageBody(t *testing.T) {
	core, _ := newTestCore(t)
	// Install the override before startup: background workers also wait for
	// the asset projection, so the field must not change while they run.
	var (
		waitMu sync.Mutex
		waited events.StreamPosition
	)
	core.assetModel.waitForAssetsOverride = func(ctx context.Context, pos events.StreamPosition) error {
		if ctx.Value(postMessageAssetWaitKey{}) != nil {
			waitMu.Lock()
			waited = pos
			waitMu.Unlock()
		}
		return core.assetModel.assets.Projector().WaitFor(ctx, pos)
	}
	startCoreServices(t, core)
	ctx := testContext(t)
	user, err := core.CreateUser(ctx, SystemActorID, "asset-wait-user", "Asset Wait User", "password123")
	if err != nil {
		t.Fatalf("CreateUser: %v", err)
	}
	room, err := core.CreateRoom(ctx, user.Id, KindChannel, "", "asset-wait-room", "")
	if err != nil {
		t.Fatalf("CreateRoom: %v", err)
	}
	if _, err := core.JoinRoom(ctx, user.Id, KindChannel, user.Id, room.Id); err != nil {
		t.Fatalf("JoinRoom: %v", err)
	}

	postCtx := context.WithValue(ctx, postMessageAssetWaitKey{}, true)
	if _, err := core.PostMessage(postCtx, KindChannel, room.Id, user.Id, "hello", nil, "", "", nil, false); err != nil {
		t.Fatalf("PostMessage: %v", err)
	}
	waitMu.Lock()
	defer waitMu.Unlock()
	if waited.Seq == 0 || waited.SubjectFilter != evtstream.RoomAggregate(room.Id).Subject(evtstream.EventMessageBody) {
		t.Fatalf("asset projection wait = %+v, want message_body position", waited)
	}
}

func TestChattoCore_PostMessageRejectsAssetFromDifferentRoom(t *testing.T) {
	core, _ := setupTestCore(t)
	ctx := testContext(t)

	user, err := core.CreateUser(ctx, "system", "crossasset-user", "Cross Asset User", "password123")
	if err != nil {
		t.Fatalf("CreateUser: %v", err)
	}
	sourceRoom, err := core.CreateRoom(ctx, user.Id, KindChannel, "", "source-assets", "Source")
	if err != nil {
		t.Fatalf("CreateRoom source: %v", err)
	}
	targetRoom, err := core.CreateRoom(ctx, user.Id, KindChannel, "", "target-assets", "Target")
	if err != nil {
		t.Fatalf("CreateRoom target: %v", err)
	}
	if _, err := core.JoinRoom(ctx, user.Id, KindChannel, user.Id, sourceRoom.Id); err != nil {
		t.Fatalf("JoinRoom source: %v", err)
	}
	if _, err := core.JoinRoom(ctx, user.Id, KindChannel, user.Id, targetRoom.Id); err != nil {
		t.Fatalf("JoinRoom target: %v", err)
	}
	attachment, err := core.UploadAttachment(ctx, user.Id, sourceRoom.Id, "cross-room.txt", "text/plain", bytes.NewReader([]byte("cross-room")))
	if err != nil {
		t.Fatalf("UploadAttachment: %v", err)
	}

	if _, err := core.PostMessage(ctx, KindChannel, targetRoom.Id, user.Id, "", []string{attachment.Id}, "", "", nil, false); err == nil {
		t.Fatal("PostMessage with only a cross-room asset succeeded; want visible-content error")
	}
}

func TestChattoCore_EditMessageReconcilesThreadReplyEcho(t *testing.T) {
	core, _ := setupTestCore(t)
	ctx := testContext(t)

	room, err := core.CreateRoom(ctx, "system", KindChannel, "", "edit-echo", "Edit echo")
	if err != nil {
		t.Fatalf("CreateRoom: %v", err)
	}
	user, err := core.CreateUser(ctx, "system", "edit-echo-user", "Edit Echo User", "password123")
	if err != nil {
		t.Fatalf("CreateUser: %v", err)
	}
	if _, err := core.JoinRoom(ctx, user.Id, KindChannel, user.Id, room.Id); err != nil {
		t.Fatalf("JoinRoom: %v", err)
	}

	root, err := core.PostMessage(ctx, KindChannel, room.Id, user.Id, "root", nil, "", "", nil, false)
	if err != nil {
		t.Fatalf("Post root: %v", err)
	}
	reply, err := core.PostMessage(ctx, KindChannel, room.Id, user.Id, "reply", nil, root.Id, "", nil, false)
	if err != nil {
		t.Fatalf("Post reply: %v", err)
	}
	if _, ok := core.roomModel.channelEchoEventID(reply.Id); ok {
		t.Fatal("reply unexpectedly starts with a channel echo")
	}

	if err := core.EditMessage(ctx, user.Id, KindChannel, room.Id, reply.Id, "reply edited with echo", WithMessageChannelEcho(true)); err != nil {
		t.Fatalf("EditMessage add echo: %v", err)
	}
	echoID, ok := core.roomModel.channelEchoEventID(reply.Id)
	if !ok {
		t.Fatal("expected edit to create a channel echo")
	}
	echoText, err := core.GetMessageBody(ctx, echoID)
	if err != nil {
		t.Fatalf("Get echo body: %v", err)
	}
	if echoText != "reply edited with echo" {
		t.Fatalf("echo body = %q, want edited body", echoText)
	}

	if err := core.EditMessage(ctx, user.Id, KindChannel, room.Id, reply.Id, "reply edited again"); err != nil {
		t.Fatalf("EditMessage preserve echo: %v", err)
	}
	if gotEchoID, ok := core.roomModel.channelEchoEventID(reply.Id); !ok || gotEchoID != echoID {
		t.Fatalf("nil echo option should preserve echo; got id=%q ok=%v", gotEchoID, ok)
	}
	if err := core.EditMessage(ctx, user.Id, KindChannel, room.Id, reply.Id, "stale preflight text", withPreservedMessageBody()); err != nil {
		t.Fatalf("EditMessage preserve current body: %v", err)
	}
	preservedText, err := core.GetMessageBody(ctx, reply.Id)
	if err != nil {
		t.Fatalf("Get preserved reply body: %v", err)
	}
	if preservedText != "reply edited again" {
		t.Fatalf("preserved reply body = %q, want latest committed text", preservedText)
	}
	preservedEchoText, err := core.GetMessageBody(ctx, echoID)
	if err != nil {
		t.Fatalf("Get preserved echo body: %v", err)
	}
	if preservedEchoText != "reply edited again" {
		t.Fatalf("preserved echo body = %q, want the original reply text", preservedEchoText)
	}

	if err := core.EditMessage(ctx, user.Id, KindChannel, room.Id, reply.Id, "reply without echo", WithMessageChannelEcho(false)); err != nil {
		t.Fatalf("EditMessage remove echo: %v", err)
	}
	if _, ok := core.roomModel.channelEchoEventID(reply.Id); ok {
		t.Fatal("expected echo to be hidden after unchecking")
	}
	replyText, err := core.GetMessageBody(ctx, reply.Id)
	if err != nil {
		t.Fatalf("Get reply body: %v", err)
	}
	if replyText != "reply without echo" {
		t.Fatalf("reply body = %q, want latest edit", replyText)
	}
}

func TestChattoCore_EditMessageRejectsInvalidEchoStateTargets(t *testing.T) {
	core, _ := setupTestCore(t)
	ctx := testContext(t)

	room, err := core.CreateRoom(ctx, "system", KindChannel, "", "invalid-edit-echo", "Invalid edit echo")
	if err != nil {
		t.Fatalf("CreateRoom: %v", err)
	}
	author, err := core.CreateUser(ctx, "system", "invalid-edit-echo-author", "Author", "password123")
	if err != nil {
		t.Fatalf("CreateUser author: %v", err)
	}
	other, err := core.CreateUser(ctx, "system", "invalid-edit-echo-other", "Other", "password123")
	if err != nil {
		t.Fatalf("CreateUser other: %v", err)
	}
	if _, err := core.JoinRoom(ctx, author.Id, KindChannel, author.Id, room.Id); err != nil {
		t.Fatalf("JoinRoom author: %v", err)
	}
	if _, err := core.JoinRoom(ctx, other.Id, KindChannel, other.Id, room.Id); err != nil {
		t.Fatalf("JoinRoom other: %v", err)
	}
	if err := core.GrantUserRoomPermission(ctx, SystemActorID, room.Id, other.Id, PermMessageManage); err != nil {
		t.Fatalf("Grant message.manage to other: %v", err)
	}

	root, err := core.PostMessage(ctx, KindChannel, room.Id, author.Id, "root", nil, "", "", nil, false)
	if err != nil {
		t.Fatalf("Post root: %v", err)
	}
	if err := core.EditMessage(ctx, author.Id, KindChannel, room.Id, root.Id, "root edited", WithMessageChannelEcho(true)); err == nil {
		t.Fatal("expected root message echo-state edit to fail")
	}

	reply, err := core.PostMessage(ctx, KindChannel, room.Id, author.Id, "reply", nil, root.Id, "", nil, false)
	if err != nil {
		t.Fatalf("Post reply: %v", err)
	}
	if err := core.EditMessage(ctx, other.Id, KindChannel, room.Id, reply.Id, "other edit", WithMessageChannelEcho(true), withEditMessageAuthorization()); !errors.Is(err, ErrNotMessageAuthor) {
		t.Fatalf("expected ErrNotMessageAuthor, got %v", err)
	}
	if body, err := core.GetMessageBody(ctx, reply.Id); err != nil || body != "reply" {
		t.Fatalf("invalid echo-state edit should not change body; body=%q err=%v", body, err)
	}
}

func TestPublishMessageEditRejectsRetractionCommittedDuringAttempt(t *testing.T) {
	chattoCore, _ := setupTestCore(t)
	ctx := testContext(t)

	user, err := chattoCore.CreateUser(ctx, SystemActorID, "edit-retract-race-user", "Edit Retract Race User", "password123")
	require.NoError(t, err)
	room, err := chattoCore.CreateRoom(ctx, user.Id, KindChannel, "", "edit-retract-race", "")
	require.NoError(t, err)
	_, err = chattoCore.JoinRoom(ctx, user.Id, KindChannel, user.Id, room.Id)
	require.NoError(t, err)
	posted, err := chattoCore.PostMessage(ctx, KindChannel, room.Id, user.Id, "original", nil, "", "", nil, false)
	require.NoError(t, err)

	agg := evtstream.RoomAggregate(room.Id)
	attempts := 0
	_, err = chattoCore.publishMessageEditWithAuthorization(ctx, user.Id, agg, room.Id, posted.Id, nil, nil, "", "", nil, func(_ context.Context, _ *evtv1.MessageBody, _ map[string]string) (string, error) {
		attempts++
		if attempts == 1 {
			_, published, err := chattoCore.publishMessageRetract(ctx, user.Id, KindChannel, agg, room.Id, posted.Id, nil)
			require.NoError(t, err)
			require.True(t, published)
		}
		return "late edit", nil
	})
	require.ErrorIs(t, err, ErrMessageNotFound)
	require.Equal(t, 1, attempts, "the retry must observe the tombstone before rebuilding a body")

	body, retracted, ok := chattoCore.roomModel.latestBodyReference(posted.Id)
	require.True(t, ok)
	require.True(t, retracted)
	require.Zero(t, body.StreamSeq)
	edits, _, err := chattoCore.EventPublisher.SubjectEvents(ctx, agg.Subject(evtstream.EventMessageEdited))
	require.NoError(t, err)
	require.Empty(t, edits, "the edit batch must be rejected when retraction advances the room lifecycle")
}

func TestPublishMessageEditRebuildsBodyAfterOCCConflict(t *testing.T) {
	chattoCore, _ := setupTestCore(t)
	ctx := testContext(t)

	user, err := chattoCore.CreateUser(ctx, SystemActorID, "edit-recompose-user", "Edit Recompose User", "password123")
	require.NoError(t, err)
	room, err := chattoCore.CreateRoom(ctx, user.Id, KindChannel, "", "edit-recompose", "")
	require.NoError(t, err)
	_, err = chattoCore.JoinRoom(ctx, user.Id, KindChannel, user.Id, room.Id)
	require.NoError(t, err)
	preview := &evtv1.LinkPreview{Url: "https://example.com/original"}
	posted, err := chattoCore.PostMessage(ctx, KindChannel, room.Id, user.Id, "original", nil, "", "", preview, false)
	require.NoError(t, err)

	agg := evtstream.RoomAggregate(room.Id)
	attempts := 0
	_, err = chattoCore.publishMessageEditWithAuthorization(ctx, user.Id, agg, room.Id, posted.Id, nil, nil, "", "", nil, func(_ context.Context, _ *evtv1.MessageBody, _ map[string]string) (string, error) {
		attempts++
		if attempts == 1 {
			require.NoError(t, chattoCore.DeleteLinkPreviewFromMessage(ctx, user.Id, KindChannel, room.Id, posted.Id, preview.GetUrl()))
		}
		return "edited after conflict", nil
	})
	require.NoError(t, err)
	require.Equal(t, 2, attempts)

	body, err := chattoCore.GetFullMessageBody(ctx, posted.Id)
	require.NoError(t, err)
	require.Equal(t, "edited after conflict", body.Body)
	require.Nil(t, body.LinkPreview, "the retry must not restore metadata removed by the conflicting edit")
}

func TestPartialEditsThroughEchoUseLatestCanonicalBody(t *testing.T) {
	chattoCore, _ := setupTestCore(t)
	ctx := testContext(t)

	user, err := chattoCore.CreateUser(ctx, SystemActorID, "linked-partial-edit-user", "Linked Partial Edit User", "password123")
	require.NoError(t, err)
	room, err := chattoCore.CreateRoom(ctx, user.Id, KindChannel, "", "linked-partial-edit", "")
	require.NoError(t, err)
	_, err = chattoCore.JoinRoom(ctx, user.Id, KindChannel, user.Id, room.Id)
	require.NoError(t, err)
	attachmentA, err := chattoCore.UploadAttachment(ctx, user.Id, room.Id, "a.png", "image/png", bytes.NewReader(createTestPNG(20, 20)))
	require.NoError(t, err)
	attachmentB, err := chattoCore.UploadAttachment(ctx, user.Id, room.Id, "b.png", "image/png", bytes.NewReader(createTestPNG(20, 20)))
	require.NoError(t, err)
	root, err := chattoCore.PostMessage(ctx, KindChannel, room.Id, user.Id, "root", nil, "", "", nil, false)
	require.NoError(t, err)
	reply, err := chattoCore.PostMessage(ctx, KindChannel, room.Id, user.Id, "reply", []string{attachmentA.Id, attachmentB.Id}, root.Id, "", nil, true)
	require.NoError(t, err)
	echoID, ok := chattoCore.roomModel.channelEchoEventID(reply.Id)
	require.True(t, ok)

	removeAsset := func(body *evtv1.MessageBody, assetID string) {
		ids := body.AssetIds[:0]
		for _, id := range body.GetAssetIds() {
			if id != assetID {
				ids = append(ids, id)
			}
		}
		body.AssetIds = ids
		attachments := body.Attachments[:0]
		for _, attachment := range body.GetAttachments() {
			if attachment.GetId() != assetID {
				attachments = append(attachments, attachment)
			}
		}
		body.Attachments = attachments
	}

	err = chattoCore.editEmbeddedBody(ctx, user.Id, KindChannel, room.Id, echoID, messageMutationAuthorization{authorOnly: true}, nil, func(body *evtv1.MessageBody, _ map[string]string) error {
		removeAsset(body, attachmentB.Id)
		return nil
	})
	require.NoError(t, err)

	err = chattoCore.editEmbeddedBody(ctx, user.Id, KindChannel, room.Id, reply.Id, messageMutationAuthorization{authorOnly: true}, nil, func(body *evtv1.MessageBody, _ map[string]string) error {
		removeAsset(body, attachmentA.Id)
		return nil
	})
	require.NoError(t, err)

	originalBody, err := chattoCore.currentMessageBody(ctx, reply.Id)
	require.NoError(t, err)
	require.Empty(t, originalBody.GetAssetIds())
	echoBody, err := chattoCore.currentMessageBody(ctx, echoID)
	require.NoError(t, err)
	require.Empty(t, echoBody.GetAssetIds(), "a later edit must not restore the previously removed attachment")
}

func TestChattoCore_PostMessageSchedulesVideoProcessing(t *testing.T) {
	core, _ := setupTestCore(t)
	ctx := testContext(t)

	room := mustCreateRoom(t, ctx, core, "test-user", KindChannel, "", "General", "General discussion")
	user := mustCreateUser(t, ctx, core, "system", "testuser", "testuser", "password123")
	core.JoinRoom(ctx, user.Id, KindChannel, user.Id, room.Id)

	attachment, err := core.UploadAttachment(ctx, user.Id, room.Id, "clip.mp4", "video/mp4", bytes.NewReader([]byte("video")))
	if err != nil {
		t.Fatalf("Failed to upload attachment: %v", err)
	}

	core.VideoUploadsEnabled = true

	roomEvent, err := core.PostMessage(ctx, KindChannel, room.Id, user.Id, "Video", []string{attachment.Id, attachment.Id}, "", "", nil, false, WithVideoProcessingAssets(attachment.Id))
	if err != nil {
		t.Fatalf("Failed to post message: %v", err)
	}
	body, err := core.currentMessageBody(ctx, roomEvent.Id)
	if err != nil || body == nil || len(body.GetAssetIds()) != 1 || body.GetAssetIds()[0] != attachment.Id {
		t.Fatalf("message body = %v, error = %v; want one asset %q", body, err, attachment.Id)
	}

	manifest, ok := core.assetModel.VideoAttachmentManifest(attachment.Id)
	if !ok || manifest.Started == nil {
		t.Fatalf("expected AssetProcessingStarted manifest, got %+v", manifest)
	}
	if manifest.Started.GetMessageEventId() != roomEvent.Id {
		t.Fatalf("queued message event id = %q, want %q", manifest.Started.GetMessageEventId(), roomEvent.Id)
	}
	startedEvents, _, err := core.EventPublisher.SubjectEvents(ctx, evtstream.AssetAggregate(attachment.Id).Subject(evtstream.EventAssetProcessingStarted))
	if err != nil {
		t.Fatalf("read processing markers: %v", err)
	}
	if len(startedEvents) != 1 {
		t.Fatalf("processing markers = %d, want 1", len(startedEvents))
	}
}

func TestChattoCore_ThreadCreationBatchIncludesVideoProcessing(t *testing.T) {
	chatto, _ := setupTestCore(t)
	ctx := testContext(t)
	chatto.VideoUploadsEnabled = true

	room, err := chatto.CreateRoom(ctx, SystemActorID, KindChannel, "", "video-thread", "")
	require.NoError(t, err)
	user, err := chatto.CreateUser(ctx, SystemActorID, "video-thread-user", "Video Thread User", "password123")
	require.NoError(t, err)
	_, err = chatto.JoinRoom(ctx, user.Id, KindChannel, user.Id, room.Id)
	require.NoError(t, err)
	root, err := chatto.PostMessage(ctx, KindChannel, room.Id, user.Id, "root", nil, "", "", nil, false)
	require.NoError(t, err)
	attachment, err := chatto.UploadAttachment(ctx, user.Id, room.Id, "reply.mp4", "video/mp4", bytes.NewReader([]byte("video")))
	require.NoError(t, err)

	reply, err := chatto.PostMessage(ctx, KindChannel, room.Id, user.Id, "reply", []string{attachment.Id}, root.Id, "", nil, false, WithVideoProcessingAssets(attachment.Id))
	require.NoError(t, err)
	require.NotNil(t, reply)

	manifest, ok := chatto.assetModel.VideoAttachmentManifest(attachment.Id)
	require.True(t, ok)
	require.NotNil(t, manifest.Started)
	require.Equal(t, reply.Id, manifest.Started.GetMessageEventId())
}

func TestChattoCore_PostMessage_BodyStoredInMessageBodyEvent(t *testing.T) {
	core, _ := setupTestCore(t)
	ctx := testContext(t)

	// Create space, room, and user
	room := mustCreateRoom(t, ctx, core, "test-user", KindChannel, "", "General", "General discussion")
	user := mustCreateUser(t, ctx, core, "system", "testuser", "testuser", "password123")

	// Join space and room (required for posting messages)
	core.JoinRoom(ctx, user.Id, KindChannel, user.Id, room.Id)

	// Post a message
	messageBody := "This is a test message for GDPR compliance!"
	roomEvent, err := core.PostMessage(ctx, KindChannel, room.Id, user.Id, messageBody, nil, "", "", nil, false)
	if err != nil {
		t.Fatalf("Failed to post message: %v", err)
	}

	// Get the message ID from the event
	messagePosted := roomEvent.GetMessagePosted()
	if messagePosted == nil {
		t.Fatal("Event should be a MessagePosted event")
	}

	// Verify the body can be fetched via GetMessageBody using the message event ID.
	fetchedBody, err := core.GetMessageBody(ctx, roomEvent.Id)
	if err != nil {
		t.Fatalf("Failed to fetch message body: %v", err)
	}
	if fetchedBody != messageBody {
		t.Errorf("Message body = %s, want %s", fetchedBody, messageBody)
	}

	storedBody, err := core.currentMessageBody(ctx, roomEvent.Id)
	if err != nil || storedBody == nil {
		t.Fatal("Expected projected message body from MessageBodyEvent")
	}

	// Messages are always encrypted - verify encrypted fields are set
	if len(storedBody.EncryptedBody) == 0 {
		t.Error("Expected encrypted body to be non-empty")
	}
	if len(storedBody.EncryptionNonce) == 0 {
		t.Error("Expected encryption nonce to be non-empty")
	}
	if storedBody.EncryptionVersion != encryption.EnvelopeVersionV2 {
		t.Errorf("EncryptionVersion = %d, want %d", storedBody.EncryptionVersion, encryption.EnvelopeVersionV2)
	}
	if storedBody.ContentKeyEpoch != 1 {
		t.Errorf("ContentKeyEpoch = %d, want 1", storedBody.ContentKeyEpoch)
	}
	if storedBody.BodyEventId == "" {
		t.Error("BodyEventId should be set")
	}
	// Verify timestamps are set correctly
	if storedBody.CreatedAt == nil {
		t.Error("CreatedAt should be set")
	}
	// UpdatedAt should be nil for new messages (only set when message is edited)
	if storedBody.UpdatedAt != nil {
		t.Error("UpdatedAt should be nil for new messages")
	}
}

func TestChattoCore_MessageBodyEventsKeepCanonicalPostedEventsBodyless(t *testing.T) {
	core, _ := setupTestCore(t)
	ctx := testContext(t)

	room := mustCreateRoom(t, ctx, core, "test-user", KindChannel, "", "General", "General discussion")
	user := mustCreateUser(t, ctx, core, "system", "bodyless-user", "Bodyless User", "password123")
	core.JoinRoom(ctx, user.Id, KindChannel, user.Id, room.Id)

	posted, err := core.PostMessage(ctx, KindChannel, room.Id, user.Id, "private body payload", nil, "", "", nil, false)
	if err != nil {
		t.Fatalf("PostMessage: %v", err)
	}
	if posted.GetMessagePosted() == nil {
		t.Fatal("expected MessagePostedEvent")
	}

	agg := evtstream.RoomAggregate(room.Id)
	bodyEvents, _, err := core.EventPublisher.SubjectEvents(ctx, agg.Subject(evtstream.EventMessageBody))
	if err != nil {
		t.Fatalf("SubjectEvents(message_body): %v", err)
	}
	if len(bodyEvents) != 1 {
		t.Fatalf("message_body events = %d, want 1", len(bodyEvents))
	}
	bodyEvent := bodyEvents[0].GetMessageBody()
	if bodyEvent == nil {
		t.Fatal("expected MessageBodyEvent")
	}
	if bodyEvent.GetEventId() != posted.Id {
		t.Fatalf("MessageBodyEvent.event_id = %q, want %q", bodyEvent.GetEventId(), posted.Id)
	}
	if bodyEvent.GetBody().GetBodyEventId() != bodyEvents[0].GetId() {
		t.Fatalf("body_event_id = %q, want body envelope id %q", bodyEvent.GetBody().GetBodyEventId(), bodyEvents[0].GetId())
	}

	postEvents, _, err := core.EventPublisher.SubjectEvents(ctx, agg.Subject(evtstream.EventMessagePosted))
	if err != nil {
		t.Fatalf("SubjectEvents(message_posted): %v", err)
	}
	if len(postEvents) != 1 || postEvents[0].GetMessagePosted() == nil {
		t.Fatalf("message_posted event should exist: %+v", postEvents)
	}

	if err := core.EditMessage(ctx, user.Id, KindChannel, room.Id, posted.Id, "edited private body payload"); err != nil {
		t.Fatalf("EditMessage: %v", err)
	}
	editEvents, _, err := core.EventPublisher.SubjectEvents(ctx, agg.Subject(evtstream.EventMessageEdited))
	if err != nil {
		t.Fatalf("SubjectEvents(message_edited): %v", err)
	}
	if len(editEvents) != 1 {
		t.Fatalf("message_edited events = %d, want 1", len(editEvents))
	}
	if editEvents[0].GetMessageEdited() == nil {
		t.Fatal("expected MessageEditedEvent")
	}
	body, err := core.GetMessageBody(ctx, posted.Id)
	if err != nil {
		t.Fatalf("GetMessageBody: %v", err)
	}
	if body != "edited private body payload" {
		t.Fatalf("body = %q, want edited content", body)
	}
}

func TestMessageAttachmentDescriptionsAreEncryptedAndFollowMessageEdits(t *testing.T) {
	chattoCore, _ := setupTestCore(t)
	ctx := testContext(t)
	author, err := chattoCore.CreateUser(ctx, SystemActorID, "attachment-description-author", "Attachment Description Author", "password123")
	require.NoError(t, err)
	manager, err := chattoCore.CreateUser(ctx, SystemActorID, "attachment-description-manager", "Attachment Description Manager", "password123")
	require.NoError(t, err)
	room, err := chattoCore.CreateRoom(ctx, author.Id, KindChannel, "", "attachment-descriptions", "")
	require.NoError(t, err)
	_, err = chattoCore.JoinRoom(ctx, author.Id, KindChannel, author.Id, room.Id)
	require.NoError(t, err)
	_, err = chattoCore.JoinRoom(ctx, manager.Id, KindChannel, manager.Id, room.Id)
	require.NoError(t, err)
	require.NoError(t, chattoCore.GrantUserRoomPermission(ctx, SystemActorID, room.Id, manager.Id, PermMessageManage))
	attachment, err := chattoCore.UploadAttachment(ctx, author.Id, room.Id, "diagram.png", "image/png", bytes.NewReader(createTestPNG(20, 20)))
	require.NoError(t, err)

	const initialDescription = "A release diagram with three connected services"
	result, err := chattoCore.Messages().PostMessage(ctx, MessagePostInput{
		ActorID:            author.Id,
		RoomID:             room.Id,
		Body:               "Architecture",
		AttachmentAssetIDs: []string{attachment.Id},
		AttachmentDescriptions: []MessageAttachmentDescriptionInput{{
			AssetID: attachment.Id, Description: "  " + initialDescription + "\n",
		}},
	})
	require.NoError(t, err)

	stored, err := chattoCore.currentMessageBody(ctx, result.Event.Id)
	require.NoError(t, err)
	require.Len(t, stored.GetAttachmentDescriptions(), 1)
	firstEnvelope := proto.Clone(stored.GetAttachmentDescriptions()[0]).(*evtv1.EncryptedAttachmentDescription)
	require.NotContains(t, string(firstEnvelope.GetEncryptedDescription()), initialDescription)
	encoded, err := proto.Marshal(stored)
	require.NoError(t, err)
	require.NotContains(t, string(encoded), initialDescription)

	body, err := chattoCore.GetFullMessageBody(ctx, result.Event.Id)
	require.NoError(t, err)
	require.Equal(t, initialDescription, body.AttachmentDescriptions[attachment.Id])

	require.NoError(t, chattoCore.EditMessage(ctx, author.Id, KindChannel, room.Id, result.Event.Id, "Updated architecture"))
	storedAfterBodyEdit, err := chattoCore.currentMessageBody(ctx, result.Event.Id)
	require.NoError(t, err)
	require.NotEqual(t, stored.GetBodyEventId(), storedAfterBodyEdit.GetBodyEventId())
	require.NotEqual(t, firstEnvelope.GetEncryptedDescription(), storedAfterBodyEdit.GetAttachmentDescriptions()[0].GetEncryptedDescription())
	body, err = chattoCore.GetFullMessageBody(ctx, result.Event.Id)
	require.NoError(t, err)
	require.Equal(t, initialDescription, body.AttachmentDescriptions[attachment.Id])

	const managedDescription = "A manager-provided description"
	_, _, err = chattoCore.Messages().SetAttachmentDescription(ctx, MessageAttachmentDescriptionSetInput{
		ActorID: manager.Id, RoomID: room.Id, EventID: result.Event.Id,
		AttachmentID: attachment.Id, Description: managedDescription,
	})
	require.NoError(t, err)
	body, err = chattoCore.GetFullMessageBody(ctx, result.Event.Id)
	require.NoError(t, err)
	require.Equal(t, managedDescription, body.AttachmentDescriptions[attachment.Id])

	_, _, err = chattoCore.Messages().SetAttachmentDescription(ctx, MessageAttachmentDescriptionSetInput{
		ActorID: author.Id, RoomID: room.Id, EventID: result.Event.Id,
		AttachmentID: attachment.Id, Description: " \n ",
	})
	require.NoError(t, err)
	body, err = chattoCore.GetFullMessageBody(ctx, result.Event.Id)
	require.NoError(t, err)
	require.NotContains(t, body.AttachmentDescriptions, attachment.Id)

	tampered := proto.Clone(storedAfterBodyEdit).(*evtv1.MessageBody)
	tampered.AttachmentDescriptions[0].EncryptionNonce[0] ^= 0xff
	_, err = chattoCore.decryptAttachmentDescriptions(ctx, result.Event.Id, room.Id, tampered)
	require.ErrorIs(t, err, ErrMessageBodyCorrupt)
	aadTampered := proto.Clone(storedAfterBodyEdit).(*evtv1.MessageBody)
	aadTampered.BodyEventId = "different-body-event"
	_, err = chattoCore.decryptAttachmentDescriptions(ctx, result.Event.Id, room.Id, aadTampered)
	require.ErrorIs(t, err, ErrMessageBodyCorrupt)
}

func TestAttachmentDescriptionValidation(t *testing.T) {
	assetID := "A1"
	_, err := normalizeAttachmentDescriptionInputs([]string{assetID}, []MessageAttachmentDescriptionInput{
		{AssetID: assetID, Description: "first"},
		{AssetID: assetID, Description: "second"},
	})
	require.ErrorIs(t, err, ErrInvalidArgument)

	_, err = normalizeAttachmentDescriptionInputs([]string{assetID}, []MessageAttachmentDescriptionInput{
		{AssetID: "A2", Description: "detached"},
	})
	require.ErrorIs(t, err, ErrInvalidArgument)

	valid, err := normalizeAttachmentDescription(strings.Repeat("界", MaxAttachmentDescriptionLength))
	require.NoError(t, err)
	require.Equal(t, MaxAttachmentDescriptionLength, utf8.RuneCountInString(valid))
	_, err = normalizeAttachmentDescription(strings.Repeat("界", MaxAttachmentDescriptionLength+1))
	require.ErrorIs(t, err, ErrInvalidArgument)
}

func TestSetAttachmentDescriptionUsesMessageEditWindowAndManagerOverride(t *testing.T) {
	chattoCore, _ := setupTestCore(t)
	ctx := testContext(t)
	author, err := chattoCore.CreateUser(ctx, SystemActorID, "attachment-description-window", "Attachment Description Window", "password123")
	require.NoError(t, err)
	room, err := chattoCore.CreateRoom(ctx, SystemActorID, KindChannel, "", "attachment-description-window", "")
	require.NoError(t, err)
	_, err = chattoCore.JoinRoom(ctx, author.Id, KindChannel, author.Id, room.Id)
	require.NoError(t, err)
	attachment, err := chattoCore.UploadAttachment(ctx, author.Id, room.Id, "diagram.png", "image/png", bytes.NewReader(createTestPNG(20, 20)))
	require.NoError(t, err)
	message, err := chattoCore.PostMessage(ctx, KindChannel, room.Id, author.Id, "diagram", []string{attachment.Id}, "", "", nil, false)
	require.NoError(t, err)
	expired := func() time.Time { return message.GetCreatedAt().AsTime().Add(MessageEditWindow).Add(time.Nanosecond) }

	err = chattoCore.SetAttachmentDescription(ctx, author.Id, KindChannel, room.Id, message.Id, attachment.Id, "too late", withEditMessageClock(expired))
	require.ErrorIs(t, err, ErrEditWindowExpired)
	require.NoError(t, chattoCore.GrantUserRoomPermission(ctx, SystemActorID, room.Id, author.Id, PermMessageManage))
	err = chattoCore.SetAttachmentDescription(ctx, author.Id, KindChannel, room.Id, message.Id, attachment.Id, "managed after window", withEditMessageClock(expired))
	require.NoError(t, err)
	body, err := chattoCore.GetFullMessageBody(ctx, message.Id)
	require.NoError(t, err)
	require.Equal(t, "managed after window", body.AttachmentDescriptions[attachment.Id])
}

func TestSetAttachmentDescriptionRebuildsDescriptionsAfterOCCConflict(t *testing.T) {
	chattoCore, _ := setupTestCore(t)
	ctx := testContext(t)
	author, err := chattoCore.CreateUser(ctx, SystemActorID, "description-occ-author", "Description OCC Author", "password123")
	require.NoError(t, err)
	room, err := chattoCore.CreateRoom(ctx, SystemActorID, KindChannel, "", "description-occ", "")
	require.NoError(t, err)
	_, err = chattoCore.JoinRoom(ctx, author.Id, KindChannel, author.Id, room.Id)
	require.NoError(t, err)
	attachmentA, err := chattoCore.UploadAttachment(ctx, author.Id, room.Id, "a.png", "image/png", bytes.NewReader(createTestPNG(20, 20)))
	require.NoError(t, err)
	attachmentB, err := chattoCore.UploadAttachment(ctx, author.Id, room.Id, "b.png", "image/png", bytes.NewReader(createTestPNG(20, 20)))
	require.NoError(t, err)
	message, err := chattoCore.Messages().PostMessage(ctx, MessagePostInput{
		ActorID: author.Id, RoomID: room.Id, AttachmentAssetIDs: []string{attachmentA.Id, attachmentB.Id},
	})
	require.NoError(t, err)

	attempts := 0
	err = chattoCore.SetAttachmentDescription(ctx, author.Id, KindChannel, room.Id, message.Event.Id, attachmentA.Id, "First attachment", withEditMessageCommitAuthorization(func(attemptCtx context.Context) error {
		attempts++
		if attempts == 1 {
			return chattoCore.SetAttachmentDescription(attemptCtx, author.Id, KindChannel, room.Id, message.Event.Id, attachmentB.Id, "Concurrent attachment")
		}
		return nil
	}))
	require.NoError(t, err)
	require.Equal(t, 2, attempts)
	body, err := chattoCore.GetFullMessageBody(ctx, message.Event.Id)
	require.NoError(t, err)
	require.Equal(t, "First attachment", body.AttachmentDescriptions[attachmentA.Id])
	require.Equal(t, "Concurrent attachment", body.AttachmentDescriptions[attachmentB.Id])
}

func TestAttachmentDescriptionsFollowLinkedEchoesAndAttachmentDeletion(t *testing.T) {
	chattoCore, _ := setupTestCore(t)
	ctx := testContext(t)
	author, err := chattoCore.CreateUser(ctx, SystemActorID, "attachment-description-echo", "Attachment Description Echo", "password123")
	require.NoError(t, err)
	room, err := chattoCore.CreateRoom(ctx, author.Id, KindChannel, "", "attachment-description-echo", "")
	require.NoError(t, err)
	_, err = chattoCore.JoinRoom(ctx, author.Id, KindChannel, author.Id, room.Id)
	require.NoError(t, err)
	root, err := chattoCore.PostMessage(ctx, KindChannel, room.Id, author.Id, "root", nil, "", "", nil, false)
	require.NoError(t, err)
	attachment, err := chattoCore.UploadAttachment(ctx, author.Id, room.Id, "diagram.png", "image/png", bytes.NewReader(createTestPNG(20, 20)))
	require.NoError(t, err)
	reply, err := chattoCore.Messages().PostMessage(ctx, MessagePostInput{
		ActorID: author.Id, RoomID: room.Id, Body: "reply", ThreadRootEventID: root.Id,
		AttachmentAssetIDs: []string{attachment.Id}, AlsoSendToChannel: true,
		AttachmentDescriptions: []MessageAttachmentDescriptionInput{{
			AssetID: attachment.Id, Description: "Original description",
		}},
	})
	require.NoError(t, err)
	echoID, ok := chattoCore.roomModel.channelEchoEventID(reply.Event.Id)
	require.True(t, ok)
	_, _, err = chattoCore.Messages().SetAttachmentDescription(ctx, MessageAttachmentDescriptionSetInput{
		ActorID: author.Id, RoomID: room.Id, EventID: echoID,
		AttachmentID: attachment.Id, Description: "Edit through echo",
	})
	require.NoError(t, err)

	for _, eventID := range []string{reply.Event.Id, echoID} {
		body, err := chattoCore.GetFullMessageBody(ctx, eventID)
		require.NoError(t, err)
		require.Equal(t, "Edit through echo", body.AttachmentDescriptions[attachment.Id])
	}

	err = chattoCore.SetAttachmentDescription(ctx, author.Id, KindChannel, room.Id, reply.Event.Id, attachment.Id, "Replacement description")
	require.NoError(t, err)
	for _, eventID := range []string{reply.Event.Id, echoID} {
		body, err := chattoCore.GetFullMessageBody(ctx, eventID)
		require.NoError(t, err)
		require.Equal(t, "Replacement description", body.AttachmentDescriptions[attachment.Id])
	}

	err = chattoCore.DeleteAttachmentFromMessage(ctx, author.Id, KindChannel, room.Id, echoID, attachment.Id)
	require.NoError(t, err)
	for _, eventID := range []string{reply.Event.Id, echoID} {
		body, err := chattoCore.GetFullMessageBody(ctx, eventID)
		require.NoError(t, err)
		require.Empty(t, body.Attachments)
		require.NotContains(t, body.AttachmentDescriptions, attachment.Id)
	}
}

func TestChattoCore_MessageBodyEventsAreSecureDeletedAfterEditAndDelete(t *testing.T) {
	core, _ := setupTestCore(t)
	ctx := testContext(t)

	room := mustCreateRoom(t, ctx, core, "test-user", KindChannel, "", "General", "General discussion")
	user := mustCreateUser(t, ctx, core, "system", "secure-delete-user", "Secure Delete User", "password123")
	core.JoinRoom(ctx, user.Id, KindChannel, user.Id, room.Id)

	posted, err := core.PostMessage(ctx, KindChannel, room.Id, user.Id, "original", nil, "", "", nil, false)
	if err != nil {
		t.Fatalf("PostMessage: %v", err)
	}
	seqs, current, ok := core.roomModel.bodyEventSeqs(posted.Id)
	if !ok || len(seqs) != 1 || current == 0 {
		t.Fatalf("BodyEventSeqs after post = (%v, %d, %v), want one current body event", seqs, current, ok)
	}
	originalSeq := current
	if _, err := core.storage.serverEvtStream.GetMsg(ctx, originalSeq); err != nil {
		t.Fatalf("original body event should exist before edit: %v", err)
	}
	if _, err := core.eventReader.EventAt(ctx, originalSeq); err != nil {
		t.Fatalf("prime original body event cache: %v", err)
	}

	if err := core.EditMessage(ctx, user.Id, KindChannel, room.Id, posted.Id, "edited"); err != nil {
		t.Fatalf("EditMessage: %v", err)
	}
	require.Eventually(t, func() bool {
		_, err := core.storage.serverEvtStream.GetMsg(ctx, originalSeq)
		return errors.Is(err, jetstream.ErrMsgNotFound)
	}, 3*time.Second, 10*time.Millisecond)
	if _, err := core.eventReader.EventAt(ctx, originalSeq); !errors.Is(err, jetstream.ErrMsgNotFound) {
		t.Fatalf("cached original body event after edit error = %v, want ErrMsgNotFound", err)
	}
	_, editedSeq, ok := core.roomModel.bodyEventSeqs(posted.Id)
	if !ok || editedSeq == 0 || editedSeq == originalSeq {
		t.Fatalf("current body seq after edit = %d (ok=%v), want new seq", editedSeq, ok)
	}
	if _, err := core.storage.serverEvtStream.GetMsg(ctx, editedSeq); err != nil {
		t.Fatalf("edited body event should exist before delete: %v", err)
	}
	if _, err := core.eventReader.EventAt(ctx, editedSeq); err != nil {
		t.Fatalf("prime edited body event cache: %v", err)
	}

	if err := core.DeleteMessage(ctx, user.Id, KindChannel, room.Id, posted.Id); err != nil {
		t.Fatalf("DeleteMessage: %v", err)
	}
	require.Eventually(t, func() bool {
		_, err := core.storage.serverEvtStream.GetMsg(ctx, editedSeq)
		return errors.Is(err, jetstream.ErrMsgNotFound)
	}, 3*time.Second, 10*time.Millisecond)
	if _, err := core.eventReader.EventAt(ctx, editedSeq); !errors.Is(err, jetstream.ErrMsgNotFound) {
		t.Fatalf("cached edited body event after delete error = %v, want ErrMsgNotFound", err)
	}
}

func TestChattoCore_PostMessage_ConcurrentOCC(t *testing.T) {
	core, _ := setupTestCore(t)
	ctx := testContext(t)

	// Create space, room, and user
	room := mustCreateRoom(t, ctx, core, "test-user", KindChannel, "", "General", "General discussion")
	user := mustCreateUser(t, ctx, core, "system", "testuser", "testuser", "password123")

	// Join space and room
	core.JoinRoom(ctx, user.Id, KindChannel, user.Id, room.Id)

	// Post multiple messages concurrently to test OCC retry logic.
	// 5 concurrent publishes is a realistic stress test - in practice,
	// even this level of concurrency to the exact same subject is rare.
	const numMessages = 5
	errChan := make(chan error, numMessages)
	idChan := make(chan string, numMessages)

	for i := range numMessages {
		go func(msgNum int) {
			body := fmt.Sprintf("Concurrent message %d", msgNum)
			roomEvent, err := core.PostMessage(ctx, KindChannel, room.Id, user.Id, body, nil, "", "", nil, false)
			if err != nil {
				errChan <- err
				return
			}
			idChan <- roomEvent.Id
		}(i)
	}

	// Collect results
	var errs []error
	eventIDs := make(map[string]bool)
	for range numMessages {
		select {
		case err := <-errChan:
			errs = append(errs, err)
		case id := <-idChan:
			eventIDs[id] = true
		}
	}

	// All messages should succeed
	if len(errs) > 0 {
		t.Errorf("Expected no errors, got %d: %v", len(errs), errs)
	}

	// All event IDs should be unique (no duplicates from OCC retries)
	if len(eventIDs) != numMessages {
		t.Errorf("Expected %d unique event IDs, got %d", numMessages, len(eventIDs))
	}
}

func TestEditMessageReauthorizesAfterMemberRemoval(t *testing.T) {
	core, _ := setupTestCore(t)
	ctx := testContext(t)
	author, err := core.CreateUser(ctx, SystemActorID, "edit-member-race", "Edit Member Race", "password123")
	require.NoError(t, err)
	room, err := core.CreateRoom(ctx, SystemActorID, KindChannel, "", "edit-member-race", "")
	require.NoError(t, err)
	_, err = core.JoinRoom(ctx, author.Id, KindChannel, author.Id, room.Id)
	require.NoError(t, err)
	message, err := core.PostMessage(ctx, KindChannel, room.Id, author.Id, "original", nil, "", "", nil, false)
	require.NoError(t, err)

	checks := 0
	err = core.EditMessage(ctx, author.Id, KindChannel, room.Id, message.Id, "must not land",
		withEditMessageAuthorization(),
		withEditMessageCommitAuthorization(func(attemptCtx context.Context) error {
			checks++
			removed, err := core.roomMemberships.RemoveMember(attemptCtx, SystemActorID, KindChannel, room.Id, author.Id)
			if err != nil {
				return err
			}
			if !removed {
				return errors.New("member was not removed")
			}
			return nil
		}),
	)
	require.ErrorIs(t, err, ErrNotRoomMember)
	require.Equal(t, 1, checks)
	assertNoMessageMutationEvents(t, core, ctx, room.Id)
}

func TestEditMessageReauthorizesAfterRoomArchive(t *testing.T) {
	core, _ := setupTestCore(t)
	ctx := testContext(t)
	author, err := core.CreateUser(ctx, SystemActorID, "edit-archive-race", "Edit Archive Race", "password123")
	require.NoError(t, err)
	room, err := core.CreateRoom(ctx, SystemActorID, KindChannel, "", "edit-archive-race", "")
	require.NoError(t, err)
	_, err = core.JoinRoom(ctx, author.Id, KindChannel, author.Id, room.Id)
	require.NoError(t, err)
	message, err := core.PostMessage(ctx, KindChannel, room.Id, author.Id, "original", nil, "", "", nil, false)
	require.NoError(t, err)

	checks := 0
	err = core.EditMessage(ctx, author.Id, KindChannel, room.Id, message.Id, "must not land",
		withEditMessageAuthorization(),
		withEditMessageCommitAuthorization(func(attemptCtx context.Context) error {
			checks++
			_, err := core.ArchiveRoom(attemptCtx, SystemActorID, KindChannel, room.Id)
			return err
		}),
	)
	require.ErrorIs(t, err, ErrRoomArchived)
	require.Equal(t, 1, checks)
	assertNoMessageMutationEvents(t, core, ctx, room.Id)
}

func TestEditMessageRejectsInFlightManageRevocation(t *testing.T) {
	core, _ := setupTestCore(t)
	ctx := testContext(t)
	author, err := core.CreateUser(ctx, SystemActorID, "edit-manage-author", "Edit Manage Author", "password123")
	require.NoError(t, err)
	manager, err := core.CreateUser(ctx, SystemActorID, "edit-manage-race", "Edit Manage Race", "password123")
	require.NoError(t, err)
	room, err := core.CreateRoom(ctx, SystemActorID, KindChannel, "", "edit-manage-race", "")
	require.NoError(t, err)
	_, err = core.JoinRoom(ctx, author.Id, KindChannel, author.Id, room.Id)
	require.NoError(t, err)
	_, err = core.JoinRoom(ctx, manager.Id, KindChannel, manager.Id, room.Id)
	require.NoError(t, err)
	require.NoError(t, core.GrantUserRoomPermission(ctx, SystemActorID, room.Id, manager.Id, PermMessageManage))
	message, err := core.PostMessage(ctx, KindChannel, room.Id, author.Id, "original", nil, "", "", nil, false)
	require.NoError(t, err)

	checks := 0
	err = core.EditMessage(ctx, manager.Id, KindChannel, room.Id, message.Id, "must not land",
		withEditMessageAuthorization(),
		withEditMessageCommitAuthorization(func(attemptCtx context.Context) error {
			checks++
			return core.DenyUserRoomPermission(attemptCtx, SystemActorID, room.Id, manager.Id, PermMessageManage)
		}),
	)
	require.ErrorIs(t, err, ErrPermissionDenied)
	require.Equal(t, 1, checks)
	assertNoMessageMutationEvents(t, core, ctx, room.Id)
	body, err := core.GetFullMessageBody(ctx, message.Id)
	require.NoError(t, err)
	require.Equal(t, "original", body.Body)
}

func TestEditMessageIgnoresUnrelatedEVTMutation(t *testing.T) {
	core, _ := setupTestCore(t)
	ctx := testContext(t)
	author, err := core.CreateUser(ctx, SystemActorID, "edit-unrelated-event", "Edit Unrelated Event", "password123")
	require.NoError(t, err)
	room, err := core.CreateRoom(ctx, SystemActorID, KindChannel, "", "edit-unrelated-event", "")
	require.NoError(t, err)
	unrelatedRoom, err := core.CreateRoom(ctx, SystemActorID, KindChannel, "", "edit-unrelated-event-room", "")
	require.NoError(t, err)
	_, err = core.JoinRoom(ctx, author.Id, KindChannel, author.Id, room.Id)
	require.NoError(t, err)
	_, err = core.JoinRoom(ctx, author.Id, KindChannel, author.Id, unrelatedRoom.Id)
	require.NoError(t, err)
	message, err := core.PostMessage(ctx, KindChannel, room.Id, author.Id, "original", nil, "", "", nil, false)
	require.NoError(t, err)

	checks := 0
	err = core.EditMessage(ctx, author.Id, KindChannel, room.Id, message.Id, "edited after retry",
		withEditMessageAuthorization(),
		withEditMessageCommitAuthorization(func(attemptCtx context.Context) error {
			checks++
			_, err := core.PostMessage(attemptCtx, KindChannel, unrelatedRoom.Id, author.Id, "unrelated EVT mutation", nil, "", "", nil, false)
			return err
		}),
	)
	require.NoError(t, err)
	require.Equal(t, 1, checks, "unrelated EVT fact must not contend with the edit")

	body, err := core.GetFullMessageBody(ctx, message.Id)
	require.NoError(t, err)
	require.Equal(t, "edited after retry", body.Body)
	edits, _, err := core.EventPublisher.SubjectEvents(ctx, evtstream.RoomAggregate(room.Id).Subject(evtstream.EventMessageEdited))
	require.NoError(t, err)
	require.Len(t, edits, 1, "the mutation must commit one logical edit")
	require.Eventually(t, func() bool {
		jobs := jobsOfType(t, ctx, core, jobTypeMessageBodyErasure)
		return len(jobs) == 1 && jobs[0].Status == jobqueue.Succeeded
	}, 3*time.Second, 10*time.Millisecond)
	bodyEvents, _, err := core.EventPublisher.SubjectEvents(ctx, evtstream.RoomAggregate(room.Id).Subject(evtstream.EventMessageBody))
	require.NoError(t, err)
	require.Len(t, bodyEvents, 1, "the mutation must commit one replacement body after obsolete-body cleanup")
}

func TestEditMessageReauthorizesAfterRoomConflictFollowingManageRevocation(t *testing.T) {
	core, _ := setupTestCore(t)
	ctx := testContext(t)
	author, err := core.CreateUser(ctx, SystemActorID, "edit-manage-retry-author", "Edit Manage Retry Author", "password123")
	require.NoError(t, err)
	manager, err := core.CreateUser(ctx, SystemActorID, "edit-manage-retry", "Edit Manage Retry", "password123")
	require.NoError(t, err)
	room, err := core.CreateRoom(ctx, SystemActorID, KindChannel, "", "edit-manage-retry", "")
	require.NoError(t, err)
	_, err = core.JoinRoom(ctx, author.Id, KindChannel, author.Id, room.Id)
	require.NoError(t, err)
	_, err = core.JoinRoom(ctx, manager.Id, KindChannel, manager.Id, room.Id)
	require.NoError(t, err)
	require.NoError(t, core.GrantUserRoomPermission(ctx, SystemActorID, room.Id, manager.Id, PermMessageManage))
	message, err := core.PostMessage(ctx, KindChannel, room.Id, author.Id, "original", nil, "", "", nil, false)
	require.NoError(t, err)

	checks := 0
	err = core.EditMessage(ctx, manager.Id, KindChannel, room.Id, message.Id, "must not land",
		withEditMessageAuthorization(),
		withEditMessageCommitAuthorization(func(attemptCtx context.Context) error {
			checks++
			if err := core.DenyUserRoomPermission(attemptCtx, SystemActorID, room.Id, manager.Id, PermMessageManage); err != nil {
				return err
			}
			_, err := core.PostMessage(attemptCtx, KindChannel, room.Id, author.Id, "forces room OCC retry", nil, "", "", nil, false)
			return err
		}),
	)
	require.ErrorIs(t, err, ErrPermissionDenied)
	require.Equal(t, 1, checks)
	assertNoMessageMutationEvents(t, core, ctx, room.Id)
}

func TestDeleteMessageRejectsManageRevocationDuringAuthorization(t *testing.T) {
	core, _ := setupTestCore(t)
	ctx := testContext(t)
	author, err := core.CreateUser(ctx, SystemActorID, "delete-manage-author", "Delete Manage Author", "password123")
	require.NoError(t, err)
	manager, err := core.CreateUser(ctx, SystemActorID, "delete-manage-race", "Delete Manage Race", "password123")
	require.NoError(t, err)
	room, err := core.CreateRoom(ctx, SystemActorID, KindChannel, "", "delete-manage-race", "")
	require.NoError(t, err)
	_, err = core.JoinRoom(ctx, author.Id, KindChannel, author.Id, room.Id)
	require.NoError(t, err)
	_, err = core.JoinRoom(ctx, manager.Id, KindChannel, manager.Id, room.Id)
	require.NoError(t, err)
	require.NoError(t, core.GrantUserRoomPermission(ctx, SystemActorID, room.Id, manager.Id, PermMessageManage))
	message, err := core.PostMessage(ctx, KindChannel, room.Id, author.Id, "original", nil, "", "", nil, false)
	require.NoError(t, err)

	checks := 0
	err = core.DeleteMessage(ctx, manager.Id, KindChannel, room.Id, message.Id,
		withDeleteMessageCommitAuthorization(func(attemptCtx context.Context) error {
			if err := core.authorizeMessageMutation(attemptCtx, manager.Id, KindChannel, room.Id, message.Id, messageMutationAuthorization{}, time.Now()); err != nil {
				return err
			}
			checks++
			return core.DenyUserRoomPermission(attemptCtx, SystemActorID, room.Id, manager.Id, PermMessageManage)
		}),
	)
	require.ErrorIs(t, err, ErrPermissionDenied)
	require.Equal(t, 1, checks)
	retractions, _, err := core.EventPublisher.SubjectEvents(ctx, evtstream.RoomAggregate(room.Id).Subject(evtstream.EventMessageRetracted))
	require.NoError(t, err)
	require.Empty(t, retractions)
}

func TestDeleteMessageReauthorizesAfterMemberRemoval(t *testing.T) {
	core, _ := setupTestCore(t)
	ctx := testContext(t)
	author, err := core.CreateUser(ctx, SystemActorID, "delete-member-race", "Delete Member Race", "password123")
	require.NoError(t, err)
	room, err := core.CreateRoom(ctx, SystemActorID, KindChannel, "", "delete-member-race", "")
	require.NoError(t, err)
	_, err = core.JoinRoom(ctx, author.Id, KindChannel, author.Id, room.Id)
	require.NoError(t, err)
	message, err := core.PostMessage(ctx, KindChannel, room.Id, author.Id, "original", nil, "", "", nil, false)
	require.NoError(t, err)

	checks := 0
	err = core.DeleteMessage(ctx, author.Id, KindChannel, room.Id, message.Id,
		withDeleteMessageCommitAuthorization(func(attemptCtx context.Context) error {
			if err := core.authorizeMessageMutation(attemptCtx, author.Id, KindChannel, room.Id, message.Id, messageMutationAuthorization{}, time.Now()); err != nil {
				return err
			}
			checks++
			removed, err := core.roomMemberships.RemoveMember(attemptCtx, SystemActorID, KindChannel, room.Id, author.Id)
			if err != nil {
				return err
			}
			if !removed {
				return errors.New("member was not removed")
			}
			return nil
		}),
	)
	require.ErrorIs(t, err, ErrNotRoomMember)
	require.Equal(t, 1, checks)
	assertNoMessageMutationEvents(t, core, ctx, room.Id)
}

func TestDeleteMessageReauthorizesAfterRoomArchive(t *testing.T) {
	core, _ := setupTestCore(t)
	ctx := testContext(t)
	author, err := core.CreateUser(ctx, SystemActorID, "delete-archive-race", "Delete Archive Race", "password123")
	require.NoError(t, err)
	room, err := core.CreateRoom(ctx, SystemActorID, KindChannel, "", "delete-archive-race", "")
	require.NoError(t, err)
	_, err = core.JoinRoom(ctx, author.Id, KindChannel, author.Id, room.Id)
	require.NoError(t, err)
	message, err := core.PostMessage(ctx, KindChannel, room.Id, author.Id, "original", nil, "", "", nil, false)
	require.NoError(t, err)

	checks := 0
	err = core.DeleteMessage(ctx, author.Id, KindChannel, room.Id, message.Id,
		withDeleteMessageCommitAuthorization(func(attemptCtx context.Context) error {
			if err := core.authorizeMessageMutation(attemptCtx, author.Id, KindChannel, room.Id, message.Id, messageMutationAuthorization{}, time.Now()); err != nil {
				return err
			}
			checks++
			_, err := core.ArchiveRoom(attemptCtx, SystemActorID, KindChannel, room.Id)
			return err
		}),
	)
	require.ErrorIs(t, err, ErrRoomArchived)
	require.Equal(t, 1, checks)
	assertNoMessageMutationEvents(t, core, ctx, room.Id)
}

func TestEditMessageRejectsExpiredAuthorWithoutManage(t *testing.T) {
	core, _ := setupTestCore(t)
	ctx := testContext(t)
	author, err := core.CreateUser(ctx, SystemActorID, "edit-expired-author", "Edit Expired Author", "password123")
	require.NoError(t, err)
	room, err := core.CreateRoom(ctx, SystemActorID, KindChannel, "", "edit-expired-author", "")
	require.NoError(t, err)
	_, err = core.JoinRoom(ctx, author.Id, KindChannel, author.Id, room.Id)
	require.NoError(t, err)
	message, err := core.PostMessage(ctx, KindChannel, room.Id, author.Id, "original", nil, "", "", nil, false)
	require.NoError(t, err)

	expiresAt := message.GetCreatedAt().AsTime().Add(MessageEditWindow)
	err = core.EditMessage(ctx, author.Id, KindChannel, room.Id, message.Id, "must not land",
		withEditMessageAuthorization(),
		withEditMessageClock(func() time.Time { return expiresAt.Add(time.Nanosecond) }),
	)
	require.ErrorIs(t, err, ErrEditWindowExpired)
	assertNoMessageMutationEvents(t, core, ctx, room.Id)
}

func TestEditMessageAllowsExpiredAuthorWithManage(t *testing.T) {
	core, _ := setupTestCore(t)
	ctx := testContext(t)
	author, err := core.CreateUser(ctx, SystemActorID, "edit-expired-manager", "Edit Expired Manager", "password123")
	require.NoError(t, err)
	room, err := core.CreateRoom(ctx, SystemActorID, KindChannel, "", "edit-expired-manager", "")
	require.NoError(t, err)
	_, err = core.JoinRoom(ctx, author.Id, KindChannel, author.Id, room.Id)
	require.NoError(t, err)
	require.NoError(t, core.GrantUserRoomPermission(ctx, SystemActorID, room.Id, author.Id, PermMessageManage))
	message, err := core.PostMessage(ctx, KindChannel, room.Id, author.Id, "original", nil, "", "", nil, false)
	require.NoError(t, err)

	expiresAt := message.GetCreatedAt().AsTime().Add(MessageEditWindow)
	err = core.EditMessage(ctx, author.Id, KindChannel, room.Id, message.Id, "managed edit",
		withEditMessageAuthorization(),
		withEditMessageClock(func() time.Time { return expiresAt.Add(time.Nanosecond) }),
	)
	require.NoError(t, err)
	body, err := core.GetMessageBody(ctx, message.Id)
	require.NoError(t, err)
	require.Equal(t, "managed edit", body)
}

func TestEditMessageRejectsExpiredAuthorAfterManageRevocation(t *testing.T) {
	core, _ := setupTestCore(t)
	ctx := testContext(t)
	author, err := core.CreateUser(ctx, SystemActorID, "edit-expired-revoked-manager", "Edit Expired Revoked Manager", "password123")
	require.NoError(t, err)
	room, err := core.CreateRoom(ctx, SystemActorID, KindChannel, "", "edit-expired-revoked-manager", "")
	require.NoError(t, err)
	_, err = core.JoinRoom(ctx, author.Id, KindChannel, author.Id, room.Id)
	require.NoError(t, err)
	require.NoError(t, core.GrantUserRoomPermission(ctx, SystemActorID, room.Id, author.Id, PermMessageManage))
	message, err := core.PostMessage(ctx, KindChannel, room.Id, author.Id, "original", nil, "", "", nil, false)
	require.NoError(t, err)

	expiresAt := message.GetCreatedAt().AsTime().Add(MessageEditWindow)
	hookCalls := 0
	err = core.EditMessage(ctx, author.Id, KindChannel, room.Id, message.Id, "must not land",
		withEditMessageAuthorization(),
		withEditMessageClock(func() time.Time { return expiresAt.Add(time.Nanosecond) }),
		withEditMessageCommitAuthorization(func(attemptCtx context.Context) error {
			hookCalls++
			return core.DenyUserRoomPermission(attemptCtx, SystemActorID, room.Id, author.Id, PermMessageManage)
		}),
	)
	require.ErrorIs(t, err, ErrEditWindowExpired)
	require.Equal(t, 1, hookCalls)
	assertNoMessageMutationEvents(t, core, ctx, room.Id)
}

func TestEditMessageAllowsExpiredManagingAuthorToCreateChannelEcho(t *testing.T) {
	core, _ := setupTestCore(t)
	ctx := testContext(t)
	author, err := core.CreateUser(ctx, SystemActorID, "edit-expired-echo-manager", "Edit Expired Echo Manager", "password123")
	require.NoError(t, err)
	room, err := core.CreateRoom(ctx, SystemActorID, KindChannel, "", "edit-expired-echo-manager", "")
	require.NoError(t, err)
	_, err = core.JoinRoom(ctx, author.Id, KindChannel, author.Id, room.Id)
	require.NoError(t, err)
	require.NoError(t, core.GrantUserRoomPermission(ctx, SystemActorID, room.Id, author.Id, PermMessageManage))
	root, err := core.PostMessage(ctx, KindChannel, room.Id, author.Id, "root", nil, "", "", nil, false)
	require.NoError(t, err)
	reply, err := core.PostMessage(ctx, KindChannel, room.Id, author.Id, "reply", nil, root.Id, "", nil, false)
	require.NoError(t, err)

	expiresAt := reply.GetCreatedAt().AsTime().Add(MessageEditWindow)
	err = core.EditMessage(ctx, author.Id, KindChannel, room.Id, reply.Id, "managed reply edit",
		WithMessageChannelEcho(true),
		withEditMessageAuthorization(),
		withEditMessageClock(func() time.Time { return expiresAt.Add(time.Nanosecond) }),
	)
	require.NoError(t, err)
	echoID, ok := core.roomModel.channelEchoEventID(reply.Id)
	require.True(t, ok)
	echoBody, err := core.GetMessageBody(ctx, echoID)
	require.NoError(t, err)
	require.Equal(t, "managed reply edit", echoBody)
}

func TestEditMessageRechecksExactWindowAfterOCCConflict(t *testing.T) {
	core, _ := setupTestCore(t)
	ctx := testContext(t)
	author, err := core.CreateUser(ctx, SystemActorID, "edit-window-race", "Edit Window Race", "password123")
	require.NoError(t, err)
	room, err := core.CreateRoom(ctx, SystemActorID, KindChannel, "", "edit-window-race", "")
	require.NoError(t, err)
	_, err = core.JoinRoom(ctx, author.Id, KindChannel, author.Id, room.Id)
	require.NoError(t, err)
	message, err := core.PostMessage(ctx, KindChannel, room.Id, author.Id, "original", nil, "", "", nil, false)
	require.NoError(t, err)

	expiresAt := message.GetCreatedAt().AsTime().Add(MessageEditWindow)
	clockCalls := 0
	clock := func() time.Time {
		clockCalls++
		if clockCalls <= 3 {
			return expiresAt
		}
		return expiresAt.Add(time.Nanosecond)
	}
	hookCalls := 0
	err = core.EditMessage(ctx, author.Id, KindChannel, room.Id, message.Id, "must not land",
		withEditMessageAuthorization(),
		withEditMessageClock(clock),
		withEditMessageCommitAuthorization(func(attemptCtx context.Context) error {
			hookCalls++
			_, err := core.PostMessage(attemptCtx, KindChannel, room.Id, author.Id, "forces room OCC retry", nil, "", "", nil, false)
			return err
		}),
	)
	require.ErrorIs(t, err, ErrEditWindowExpired)
	require.Equal(t, 1, hookCalls)
	assertNoMessageMutationEvents(t, core, ctx, room.Id)
}

func TestEditMessageEchoRejectsInFlightPermissionRevocation(t *testing.T) {
	core, _ := setupTestCore(t)
	ctx := testContext(t)
	author, err := core.CreateUser(ctx, SystemActorID, "edit-echo-race", "Edit Echo Race", "password123")
	require.NoError(t, err)
	room, err := core.CreateRoom(ctx, SystemActorID, KindChannel, "", "edit-echo-race", "")
	require.NoError(t, err)
	_, err = core.JoinRoom(ctx, author.Id, KindChannel, author.Id, room.Id)
	require.NoError(t, err)
	root, err := core.PostMessage(ctx, KindChannel, room.Id, author.Id, "root", nil, "", "", nil, false)
	require.NoError(t, err)
	reply, err := core.PostMessage(ctx, KindChannel, room.Id, author.Id, "reply", nil, root.Id, "", nil, false)
	require.NoError(t, err)

	enabled := true
	checks := 0
	err = core.EditMessage(ctx, author.Id, KindChannel, room.Id, reply.Id, "must not land",
		WithMessageChannelEcho(enabled),
		withEditMessageAuthorization(),
		withEditMessageCommitAuthorization(func(attemptCtx context.Context) error {
			checks++
			return core.DenyUserRoomPermission(attemptCtx, SystemActorID, room.Id, author.Id, PermMessageEcho)
		}),
	)
	require.ErrorIs(t, err, ErrPermissionDenied)
	require.Equal(t, 1, checks)
	assertNoMessageMutationEvents(t, core, ctx, room.Id)
	posted, _, err := core.EventPublisher.SubjectEvents(ctx, evtstream.RoomAggregate(room.Id).Subject(evtstream.EventMessagePosted))
	require.NoError(t, err)
	require.Len(t, posted, 2, "rejected edit must not create its channel echo")
}

func TestEditMessageEchoRemovalSharesParentRoomOCC(t *testing.T) {
	core, _ := setupTestCore(t)
	ctx := testContext(t)
	author, err := core.CreateUser(ctx, SystemActorID, "edit-echo-remove-race", "Edit Echo Remove Race", "password123")
	require.NoError(t, err)
	room, err := core.CreateRoom(ctx, SystemActorID, KindChannel, "", "edit-echo-remove-race", "")
	require.NoError(t, err)
	_, err = core.JoinRoom(ctx, author.Id, KindChannel, author.Id, room.Id)
	require.NoError(t, err)
	root, err := core.PostMessage(ctx, KindChannel, room.Id, author.Id, "root", nil, "", "", nil, false)
	require.NoError(t, err)
	reply, err := core.PostMessage(ctx, KindChannel, room.Id, author.Id, "reply", nil, root.Id, "", nil, true)
	require.NoError(t, err)
	echoID, ok := core.roomModel.channelEchoEventID(reply.Id)
	require.True(t, ok)

	disabled := false
	err = core.EditMessage(ctx, author.Id, KindChannel, room.Id, reply.Id, "must not land",
		WithMessageChannelEcho(disabled),
		withEditMessageAuthorization(),
		withEditMessageCommitAuthorization(func(attemptCtx context.Context) error {
			removed, err := core.roomMemberships.RemoveMember(attemptCtx, SystemActorID, KindChannel, room.Id, author.Id)
			if err != nil {
				return err
			}
			if !removed {
				return errors.New("member was not removed")
			}
			return nil
		}),
	)
	require.ErrorIs(t, err, ErrNotRoomMember)
	assertNoMessageMutationEvents(t, core, ctx, room.Id)
	require.False(t, core.roomModel.isHiddenEcho(echoID), "echo removal must not escape the rejected parent edit")
}

func TestPartialMessageEditReauthorizesAfterMemberRemoval(t *testing.T) {
	core, _ := setupTestCore(t)
	ctx := testContext(t)
	author, err := core.CreateUser(ctx, SystemActorID, "partial-edit-member-race", "Partial Edit Member Race", "password123")
	require.NoError(t, err)
	room, err := core.CreateRoom(ctx, SystemActorID, KindChannel, "", "partial-edit-member-race", "")
	require.NoError(t, err)
	_, err = core.JoinRoom(ctx, author.Id, KindChannel, author.Id, room.Id)
	require.NoError(t, err)
	preview := &evtv1.LinkPreview{Url: "https://example.com/race"}
	message, err := core.PostMessage(ctx, KindChannel, room.Id, author.Id, "original", nil, "", "", preview, false)
	require.NoError(t, err)

	err = core.editEmbeddedBody(ctx, author.Id, KindChannel, room.Id, message.Id,
		messageMutationAuthorization{authorOnly: true},
		func(attemptCtx context.Context) error {
			removed, err := core.roomMemberships.RemoveMember(attemptCtx, SystemActorID, KindChannel, room.Id, author.Id)
			if err != nil {
				return err
			}
			if !removed {
				return errors.New("member was not removed")
			}
			return nil
		},
		func(body *evtv1.MessageBody, _ map[string]string) error {
			body.LinkPreview = nil
			return nil
		},
	)
	require.ErrorIs(t, err, ErrNotRoomMember)
	assertNoMessageMutationEvents(t, core, ctx, room.Id)
	body, err := core.GetFullMessageBody(ctx, message.Id)
	require.NoError(t, err)
	require.Equal(t, preview.GetUrl(), body.LinkPreview.GetUrl())
}

func assertNoMessageMutationEvents(t *testing.T, core *ChattoCore, ctx context.Context, roomID string) {
	t.Helper()
	agg := evtstream.RoomAggregate(roomID)
	for _, eventType := range []string{evtstream.EventMessageEdited, evtstream.EventMessageRetracted} {
		events, _, err := core.EventPublisher.SubjectEvents(ctx, agg.Subject(eventType))
		require.NoError(t, err)
		require.Empty(t, events, "rejected mutation appended %s", eventType)
	}
}

func TestMessageModel_PostMessageCommitAuthorizationUsesInferredThread(t *testing.T) {
	core, _ := setupTestCore(t)
	ctx := testContext(t)

	user, err := core.CreateUser(ctx, SystemActorID, "post-inferred-thread", "Post Inferred Thread", "password123")
	require.NoError(t, err)
	room, err := core.CreateRoom(ctx, SystemActorID, KindChannel, "", "post-inferred-thread", "")
	require.NoError(t, err)
	_, err = core.JoinRoom(ctx, user.Id, KindChannel, user.Id, room.Id)
	require.NoError(t, err)
	root, err := core.PostMessage(ctx, KindChannel, room.Id, user.Id, "root", nil, "", "", nil, false)
	require.NoError(t, err)
	reply, err := core.PostMessage(ctx, KindChannel, room.Id, user.Id, "reply", nil, root.Id, "", nil, false)
	require.NoError(t, err)
	require.NoError(t, core.DenyRoomPermission(ctx, SystemActorID, room.Id, RoleEveryone, PermMessagePostInThread))
	require.NoError(t, core.DenyRoomPermission(ctx, SystemActorID, room.Id, RoleEveryone, PermMessagePost))

	_, err = core.Messages().PostMessage(ctx, MessagePostInput{
		ActorID:   user.Id,
		RoomID:    room.Id,
		Body:      "implicit thread reply",
		InReplyTo: reply.Id,
	})
	require.ErrorIs(t, err, ErrPermissionDenied)

	posted, _, err := core.EventPublisher.SubjectEvents(ctx, evtstream.RoomAggregate(room.Id).Subject(evtstream.EventMessagePosted))
	require.NoError(t, err)
	require.Len(t, posted, 2, "the inferred thread reply must be authorized as a thread post before commit")
}

func TestChattoCore_PostMessageCommitAuthorizationRetriesAfterMemberRemoval(t *testing.T) {
	core, _ := setupTestCore(t)
	ctx := testContext(t)

	user, err := core.CreateUser(ctx, SystemActorID, "post-remove-race", "Post Remove Race", "password123")
	require.NoError(t, err)
	room, err := core.CreateRoom(ctx, SystemActorID, KindChannel, "", "post-remove-race", "")
	require.NoError(t, err)
	_, err = core.JoinRoom(ctx, user.Id, KindChannel, user.Id, room.Id)
	require.NoError(t, err)
	attachment, err := core.UploadAttachment(ctx, user.Id, room.Id, "orphan.mp4", "video/mp4", bytes.NewReader([]byte("video")))
	require.NoError(t, err)
	core.VideoUploadsEnabled = true

	authorizationInput := MessagePostAuthorizationInput{
		ActorID: user.Id,
		RoomID:  room.Id,
		Body:    "must not land after removal",
	}
	attempts := 0
	authorize := func(attemptCtx context.Context, _ string) error {
		attempts++
		if _, err := core.Messages().AuthorizePost(attemptCtx, authorizationInput); err != nil {
			return err
		}
		if attempts == 1 {
			removed, err := core.roomMemberships.RemoveMember(attemptCtx, SystemActorID, KindChannel, room.Id, user.Id)
			if err != nil {
				return fmt.Errorf("remove member between authorization and append: %w", err)
			}
			if !removed {
				return errors.New("member was not removed")
			}
		}
		return nil
	}

	_, err = core.PostMessage(
		ctx,
		KindChannel,
		room.Id,
		user.Id,
		authorizationInput.Body,
		[]string{attachment.Id},
		"",
		"",
		nil,
		false,
		withPostMessageCommitAuthorization(authorize),
		WithVideoProcessingAssets(attachment.Id),
	)
	require.ErrorIs(t, err, ErrNotRoomMember)
	require.Equal(t, 2, attempts, "authorization should rerun after the room OCC conflict")

	posted, _, err := core.EventPublisher.SubjectEvents(ctx, evtstream.RoomAggregate(room.Id).Subject(evtstream.EventMessagePosted))
	require.NoError(t, err)
	require.Empty(t, posted, "the rejected post must not leave a MessagePostedEvent")
	if manifest, ok := core.assetModel.VideoAttachmentManifest(attachment.Id); ok && manifest.Started != nil {
		t.Fatalf("the rejected post must not record AssetProcessingStarted, got %+v", manifest.Started)
	}
	require.Empty(t, core.assetModel.UnmanifestedVideoAttachments(), "the rejected post must not leave recoverable work for an orphan message")
}

func TestChattoCore_PostMessageRejectsAssetDeletedBeforeCommit(t *testing.T) {
	chatto, _ := setupTestCore(t)
	ctx := testContext(t)

	user, err := chatto.CreateUser(ctx, SystemActorID, "post-asset-delete-race", "Post Asset Delete Race", "password123")
	require.NoError(t, err)
	room, err := chatto.CreateRoom(ctx, SystemActorID, KindChannel, "", "post-asset-delete-race", "")
	require.NoError(t, err)
	_, err = chatto.JoinRoom(ctx, user.Id, KindChannel, user.Id, room.Id)
	require.NoError(t, err)
	attachment, err := chatto.UploadAttachment(ctx, user.Id, room.Id, "deleted.mp4", "video/mp4", bytes.NewReader([]byte("video")))
	require.NoError(t, err)
	chatto.VideoUploadsEnabled = true

	deleted := false
	authorize := func(attemptCtx context.Context, _ string) error {
		if deleted {
			return nil
		}
		deleted = true
		return chatto.RecordAssetDeleted(attemptCtx, SystemActorID, room.Id, attachment.Id)
	}
	_, err = chatto.PostMessage(
		ctx,
		KindChannel,
		room.Id,
		user.Id,
		"must not reference a concurrently deleted asset",
		[]string{attachment.Id},
		"",
		"",
		nil,
		false,
		withPostMessageCommitAuthorization(authorize),
		WithVideoProcessingAssets(attachment.Id),
	)
	require.ErrorIs(t, err, ErrAssetNotAttachable)

	posted, _, err := chatto.EventPublisher.SubjectEvents(ctx, evtstream.RoomAggregate(room.Id).Subject(evtstream.EventMessagePosted))
	require.NoError(t, err)
	require.Empty(t, posted)
	manifest, ok := chatto.assetModel.VideoAttachmentManifest(attachment.Id)
	require.False(t, ok)
	require.Nil(t, manifest)
}

func TestChattoCore_PostMessageCommitAuthorizationRetriesAfterRBACChange(t *testing.T) {
	core, _ := setupTestCore(t)
	ctx := testContext(t)

	user, err := core.CreateUser(ctx, SystemActorID, "post-rbac-race", "Post RBAC Race", "password123")
	require.NoError(t, err)
	room, err := core.CreateRoom(ctx, SystemActorID, KindChannel, "", "post-rbac-race", "")
	require.NoError(t, err)
	_, err = core.JoinRoom(ctx, user.Id, KindChannel, user.Id, room.Id)
	require.NoError(t, err)
	const deniedRole = "post-race-denied"
	_, err = core.CreateServerRole(ctx, SystemActorID, deniedRole, "Post Race Denied", "")
	require.NoError(t, err)
	require.NoError(t, core.DenyServerPermission(ctx, SystemActorID, deniedRole, PermMessagePost))

	authorizationInput := MessagePostAuthorizationInput{
		ActorID: user.Id,
		RoomID:  room.Id,
		Body:    "must not land after RBAC denial",
	}
	attempts := 0
	authorize := func(attemptCtx context.Context, _ string) error {
		attempts++
		if _, err := core.Messages().AuthorizePost(attemptCtx, authorizationInput); err != nil {
			return err
		}
		if attempts == 1 {
			if err := core.AssignServerRole(attemptCtx, SystemActorID, user.Id, deniedRole); err != nil {
				return fmt.Errorf("assign denying role between authorization and append: %w", err)
			}
		}
		return nil
	}

	_, err = core.PostMessage(
		ctx,
		KindChannel,
		room.Id,
		user.Id,
		authorizationInput.Body,
		nil,
		"",
		"",
		nil,
		false,
		withPostMessageCommitAuthorization(authorize),
	)
	require.ErrorIs(t, err, ErrPermissionDenied)
	require.Equal(t, 2, attempts, "authorization should rerun after the RBAC inputs change")

	posted, _, err := core.EventPublisher.SubjectEvents(ctx, evtstream.RoomAggregate(room.Id).Subject(evtstream.EventMessagePosted))
	require.NoError(t, err)
	require.Empty(t, posted, "the rejected post must not leave a MessagePostedEvent")
}

func TestChattoCore_PostMessageCommitAuthorizationRetriesAfterRoomGroupChange(t *testing.T) {
	core, _ := setupTestCore(t)
	ctx := testContext(t)

	user, err := core.CreateUser(ctx, SystemActorID, "post-group-race", "Post Group Race", "password123")
	require.NoError(t, err)
	sourceGroup, err := core.roomLayout.CreateRoomGroup(ctx, SystemActorID, "Post Source", "")
	require.NoError(t, err)
	targetGroup, err := core.roomLayout.CreateRoomGroup(ctx, SystemActorID, "Post Denied", "")
	require.NoError(t, err)
	room, err := core.CreateRoom(ctx, SystemActorID, KindChannel, sourceGroup.Id, "post-group-race", "")
	require.NoError(t, err)
	_, err = core.JoinRoom(ctx, user.Id, KindChannel, user.Id, room.Id)
	require.NoError(t, err)
	require.NoError(t, core.DenyGroupPermission(ctx, SystemActorID, targetGroup.Id, RoleEveryone, PermMessagePostInThread))
	require.NoError(t, core.DenyGroupPermission(ctx, SystemActorID, targetGroup.Id, RoleEveryone, PermMessagePost))

	root, err := core.PostMessage(ctx, KindChannel, room.Id, user.Id, "thread root", nil, "", "", nil, false)
	require.NoError(t, err)
	authorizationInput := MessagePostAuthorizationInput{
		ActorID:           user.Id,
		RoomID:            room.Id,
		Body:              "must not land after the room moves",
		ThreadRootEventID: root.Id,
	}
	attempts := 0
	authorize := func(attemptCtx context.Context, effectiveThreadRootEventID string) error {
		attempts++
		if effectiveThreadRootEventID != root.Id {
			return fmt.Errorf("effective thread root = %q, want %q", effectiveThreadRootEventID, root.Id)
		}
		if _, err := core.Messages().AuthorizePost(attemptCtx, authorizationInput); err != nil {
			return err
		}
		if attempts == 1 {
			if err := core.roomLayout.MoveRoomToGroup(attemptCtx, SystemActorID, room.Id, targetGroup.Id); err != nil {
				return fmt.Errorf("move room between authorization and append: %w", err)
			}
		}
		return nil
	}

	_, err = core.PostMessage(
		ctx,
		KindChannel,
		room.Id,
		user.Id,
		authorizationInput.Body,
		nil,
		authorizationInput.ThreadRootEventID,
		"",
		nil,
		false,
		withPostMessageCommitAuthorization(authorize),
	)
	require.ErrorIs(t, err, ErrPermissionDenied)
	require.Equal(t, 2, attempts, "authorization should rerun after its inputs change")

	posted, _, err := core.EventPublisher.SubjectEvents(ctx, evtstream.RoomAggregate(room.Id).Subject(evtstream.EventMessagePosted))
	require.NoError(t, err)
	require.Len(t, posted, 1, "the rejected reply must not leave a MessagePostedEvent")
	require.Equal(t, root.Id, posted[0].Id)
	threadCreated, _, err := core.EventPublisher.SubjectEvents(ctx, evtstream.RoomAggregate(room.Id).Subject(evtstream.EventThreadCreated))
	require.NoError(t, err)
	require.Empty(t, threadCreated, "the rejected reply must not leave a ThreadCreatedEvent")
}

func TestChattoCore_PostMessage_InvalidRoom(t *testing.T) {
	core, _ := setupTestCore(t)
	ctx := testContext(t)

	// Create space

	// Try to post to non-existent room
	_, err := core.PostMessage(ctx, KindChannel, "nonexistent", "user123", "Hello", nil, "", "", nil, false)
	if err == nil {
		t.Error("Expected error when posting to nonexistent room")
	}
}

// TestChattoCore_PostMessage_BodyTooLong tests that oversized message bodies are rejected.
// This is a security test to prevent DoS via oversized messages.
func TestChattoCore_PostMessage_BodyTooLong(t *testing.T) {
	core, _ := setupTestCore(t)
	ctx := testContext(t)

	// Create space, room, and user
	room := mustCreateRoom(t, ctx, core, "test-user", KindChannel, "", "General", "General discussion")
	user := mustCreateUser(t, ctx, core, "system", "testuser", "testuser", "password123")

	// Join space and room
	core.JoinRoom(ctx, user.Id, KindChannel, user.Id, room.Id)

	t.Run("message at max length succeeds", func(t *testing.T) {
		// Create a message body at exactly the max length
		maxBody := make([]byte, MaxMessageBodyLength)
		for i := range maxBody {
			maxBody[i] = 'a'
		}

		_, err := core.PostMessage(ctx, KindChannel, room.Id, user.Id, string(maxBody), nil, "", "", nil, false)
		if err != nil {
			t.Errorf("Expected success for message at max length, got: %v", err)
		}
	})

	t.Run("message over max length fails", func(t *testing.T) {
		// Create a message body over the max length
		oversizedBody := make([]byte, MaxMessageBodyLength+1)
		for i := range oversizedBody {
			oversizedBody[i] = 'a'
		}

		_, err := core.PostMessage(ctx, KindChannel, room.Id, user.Id, string(oversizedBody), nil, "", "", nil, false)
		if err == nil {
			t.Error("Expected error for oversized message body")
		}
		if err != ErrMessageTooLong {
			t.Errorf("Expected ErrMessageTooLong, got: %v", err)
		}
	})
}

func TestValidateMessageAttachmentAssetIDs(t *testing.T) {
	maxIDs := make([]string, MaxMessageAttachmentAssetIDs)
	for i := range maxIDs {
		maxIDs[i] = strings.Repeat("A", MaxMessageAttachmentAssetIDLength)
	}

	tests := []struct {
		name     string
		assetIDs []string
		wantErr  bool
	}{
		{name: "none"},
		{name: "at limits", assetIDs: maxIDs},
		{name: "too many", assetIDs: append(append([]string(nil), maxIDs...), "A"), wantErr: true},
		{name: "empty", assetIDs: []string{""}, wantErr: true},
		{name: "too long", assetIDs: []string{strings.Repeat("A", MaxMessageAttachmentAssetIDLength+1)}, wantErr: true},
		{name: "too many multibyte bytes", assetIDs: []string{strings.Repeat("é", MaxMessageAttachmentAssetIDLength/2+1)}, wantErr: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := validateMessageAttachmentAssetIDs(tt.assetIDs)
			if (err != nil) != tt.wantErr {
				t.Fatalf("validateMessageAttachmentAssetIDs() error = %v, wantErr %v", err, tt.wantErr)
			}
			if tt.wantErr && !errors.Is(err, ErrInvalidArgument) {
				t.Fatalf("validateMessageAttachmentAssetIDs() error = %v, want ErrInvalidArgument", err)
			}
		})
	}
}

func TestChattoCore_PostMessageRejectsInvalidAttachmentAssetIDs(t *testing.T) {
	core, _ := setupTestCore(t)
	ctx := testContext(t)

	tests := []struct {
		name     string
		assetIDs []string
	}{
		{name: "too many", assetIDs: make([]string, MaxMessageAttachmentAssetIDs+1)},
		{name: "too long", assetIDs: []string{strings.Repeat("A", MaxMessageAttachmentAssetIDLength+1)}},
		{name: "too many multibyte bytes", assetIDs: []string{strings.Repeat("é", MaxMessageAttachmentAssetIDLength/2+1)}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := core.PostMessage(ctx, KindChannel, "missing-room", "missing-user", "body", tt.assetIDs, "", "", nil, false)
			if !errors.Is(err, ErrInvalidArgument) {
				t.Fatalf("PostMessage() error = %v, want ErrInvalidArgument", err)
			}
		})
	}
}

func TestChattoCore_EditMessage_BodyTooLong(t *testing.T) {
	core, _ := setupTestCore(t)
	ctx := testContext(t)

	room := mustCreateRoom(t, ctx, core, "test-user", KindChannel, "", "General", "General discussion")
	user := mustCreateUser(t, ctx, core, "system", "editlength", "editlength", "password123")
	core.JoinRoom(ctx, user.Id, KindChannel, user.Id, room.Id)
	posted, err := core.PostMessage(ctx, KindChannel, room.Id, user.Id, "original", nil, "", "", nil, false)
	if err != nil {
		t.Fatalf("PostMessage: %v", err)
	}

	t.Run("edit at max length succeeds", func(t *testing.T) {
		if err := core.EditMessage(ctx, user.Id, KindChannel, room.Id, posted.Id, strings.Repeat("a", MaxMessageBodyLength)); err != nil {
			t.Fatalf("EditMessage at max length: %v", err)
		}
	})

	t.Run("edit over max length fails", func(t *testing.T) {
		err := core.EditMessage(ctx, user.Id, KindChannel, room.Id, posted.Id, strings.Repeat("a", MaxMessageBodyLength+1))
		if !errors.Is(err, ErrMessageTooLong) {
			t.Fatalf("EditMessage error = %v, want ErrMessageTooLong", err)
		}
	})
}

func TestChattoCore_PostMessage_LinkPreviewLengthLimits(t *testing.T) {
	core, _ := setupTestCore(t)
	ctx := testContext(t)

	room := mustCreateRoom(t, ctx, core, "test-user", KindChannel, "", "Previews", "Preview discussion")
	user := mustCreateUser(t, ctx, core, "system", "previewuser", "previewuser", "password123")
	core.JoinRoom(ctx, user.Id, KindChannel, user.Id, room.Id)

	t.Run("link preview at max lengths succeeds", func(t *testing.T) {
		embedID := strings.Repeat("i", MaxLinkPreviewEmbedIDLength)
		imageAssetID := strings.Repeat("a", MaxLinkPreviewImageAssetIDLength)
		preview := &evtv1.LinkPreview{
			Url:          strings.Repeat("u", MaxLinkPreviewURLLength),
			Title:        strings.Repeat("t", MaxLinkPreviewTitleLength),
			Description:  strings.Repeat("d", MaxLinkPreviewDescriptionLength),
			ImageAssetId: &imageAssetID,
			ImageAsset: &evtv1.AssetRecord{
				Id:      imageAssetID,
				Storage: &evtv1.AssetRecord_Nats{Nats: &evtv1.NATSAsset{Key: imageAssetID}},
			},
			SiteName:  strings.Repeat("s", MaxLinkPreviewSiteNameLength),
			EmbedType: strings.Repeat("e", MaxLinkPreviewEmbedTypeLength),
			EmbedId:   &embedID,
		}
		if _, err := core.PostMessage(ctx, KindChannel, room.Id, user.Id, "preview", nil, "", "", preview, false); err != nil {
			t.Fatalf("PostMessage with max-length link preview: %v", err)
		}
	})

	overLimitEmbedID := strings.Repeat("i", MaxLinkPreviewEmbedIDLength+1)
	overLimitImageAssetID := strings.Repeat("a", MaxLinkPreviewImageAssetIDLength+1)
	tests := []struct {
		name    string
		preview *evtv1.LinkPreview
		field   string
		max     int
	}{
		{
			name:    "URL",
			preview: &evtv1.LinkPreview{Url: strings.Repeat("u", MaxLinkPreviewURLLength+1)},
			field:   "link preview URL",
			max:     MaxLinkPreviewURLLength,
		},
		{
			name:    "title",
			preview: &evtv1.LinkPreview{Title: strings.Repeat("t", MaxLinkPreviewTitleLength+1)},
			field:   "link preview title",
			max:     MaxLinkPreviewTitleLength,
		},
		{
			name:    "description",
			preview: &evtv1.LinkPreview{Description: strings.Repeat("d", MaxLinkPreviewDescriptionLength+1)},
			field:   "link preview description",
			max:     MaxLinkPreviewDescriptionLength,
		},
		{
			name:    "image asset ID",
			preview: &evtv1.LinkPreview{ImageAssetId: &overLimitImageAssetID},
			field:   "link preview image asset ID",
			max:     MaxLinkPreviewImageAssetIDLength,
		},
		{
			name:    "site name",
			preview: &evtv1.LinkPreview{SiteName: strings.Repeat("s", MaxLinkPreviewSiteNameLength+1)},
			field:   "link preview site name",
			max:     MaxLinkPreviewSiteNameLength,
		},
		{
			name:    "embed type",
			preview: &evtv1.LinkPreview{EmbedType: strings.Repeat("e", MaxLinkPreviewEmbedTypeLength+1)},
			field:   "link preview embed type",
			max:     MaxLinkPreviewEmbedTypeLength,
		},
		{
			name:    "embed ID",
			preview: &evtv1.LinkPreview{EmbedId: &overLimitEmbedID},
			field:   "link preview embed ID",
			max:     MaxLinkPreviewEmbedIDLength,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := core.PostMessage(ctx, KindChannel, room.Id, user.Id, "preview", nil, "", "", tt.preview, false)
			assertStringLengthError(t, err, tt.field, tt.max)
		})
	}
}

func TestValidateLinkPreviewSocialPost(t *testing.T) {
	valid := func() *evtv1.LinkPreview {
		return &evtv1.LinkPreview{
			SocialPost: &evtv1.SocialPostPreview{
				Provider: "bluesky",
				Author: &evtv1.SocialPostAuthor{
					DisplayName: "Bluesky",
					Handle:      "bsky.app",
				},
				Text: "A post rendered by Chatto.",
			},
		}
	}

	require.NoError(t, validateLinkPreview(valid()))

	tests := []struct {
		name   string
		mutate func(*evtv1.SocialPostPreview)
		match  string
	}{
		{
			name:   "provider required",
			mutate: func(post *evtv1.SocialPostPreview) { post.Provider = "" },
			match:  "provider is required",
		},
		{
			name:   "author required",
			mutate: func(post *evtv1.SocialPostPreview) { post.Author = nil },
			match:  "author is required",
		},
		{
			name: "external URL required",
			mutate: func(post *evtv1.SocialPostPreview) {
				post.ExternalLink = &evtv1.SocialPostExternalLink{Title: "Missing URL"}
			},
			match: "external URL is required",
		},
		{
			name: "image asset required",
			mutate: func(post *evtv1.SocialPostPreview) {
				post.Images = []*evtv1.SocialPostImage{{Alt: "Missing asset"}}
			},
			match: "image asset is required",
		},
		{
			name: "image count bounded",
			mutate: func(post *evtv1.SocialPostPreview) {
				post.Images = make([]*evtv1.SocialPostImage, 5)
			},
			match: "more than 4 images",
		},
		{
			name: "quoted post URL required",
			mutate: func(post *evtv1.SocialPostPreview) {
				post.QuotedPost = &evtv1.SocialPostPreview{
					Provider: "bluesky",
					Author:   &evtv1.SocialPostAuthor{Handle: "quoted.example"},
				}
			},
			match: "quoted social post URL is required",
		},
		{
			name: "quote nesting bounded",
			mutate: func(post *evtv1.SocialPostPreview) {
				post.QuotedPost = &evtv1.SocialPostPreview{
					Provider: "bluesky",
					Url:      "https://bsky.app/profile/quoted.example/post/one",
					Author:   &evtv1.SocialPostAuthor{Handle: "quoted.example"},
					QuotedPost: &evtv1.SocialPostPreview{
						Provider: "bluesky",
						Url:      "https://bsky.app/profile/nested.example/post/two",
						Author:   &evtv1.SocialPostAuthor{Handle: "nested.example"},
					},
				}
			},
			match: "quote nesting exceeds 1",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			preview := valid()
			tt.mutate(preview.SocialPost)
			require.ErrorContains(t, validateLinkPreview(preview), tt.match)
		})
	}
}

func TestLinkPreviewSocialPostFieldNumbers(t *testing.T) {
	fields := (&evtv1.LinkPreview{}).ProtoReflect().Descriptor().Fields()
	require.EqualValues(t, 9, fields.ByName("social_post").Number())
	socialFields := (&evtv1.SocialPostPreview{}).ProtoReflect().Descriptor().Fields()
	require.EqualValues(t, 8, socialFields.ByName("url").Number())
	require.EqualValues(t, 9, socialFields.ByName("quoted_post").Number())
}

// TestChattoCore_PostMessage_InvisibleChars tests that messages with only invisible Unicode
// characters are rejected. This prevents blank-looking messages that would confuse users.
func TestChattoCore_PostMessage_InvisibleChars(t *testing.T) {
	core, _ := setupTestCore(t)
	ctx := testContext(t)

	// Create space, room, and user
	room, err := core.CreateRoom(ctx, "test-user", KindChannel, "", "invisible-characters", "Invisible character validation")
	require.NoError(t, err)
	user, err := core.CreateUser(ctx, "system", "invisiblechars", "Invisible Characters", "password123")
	require.NoError(t, err)

	// Join space and room
	_, err = core.JoinRoom(ctx, user.Id, KindChannel, user.Id, room.Id)
	require.NoError(t, err)

	t.Run("zero-width spaces only is rejected", func(t *testing.T) {
		_, err := core.PostMessage(ctx, KindChannel, room.Id, user.Id, "\u200B\u200B\u200B", nil, "", "", nil, false)
		if err == nil {
			t.Error("Expected error for message with only zero-width spaces")
		}
	})

	t.Run("mixed invisible chars only is rejected", func(t *testing.T) {
		// Mix of: zero-width space, ZWNJ, ZWJ, word joiner, BOM
		_, err := core.PostMessage(ctx, KindChannel, room.Id, user.Id, "\u200B\u200C\u200D\u2060\uFEFF", nil, "", "", nil, false)
		if err == nil {
			t.Error("Expected error for message with only invisible characters")
		}
	})

	t.Run("whitespace and invisible chars only is rejected", func(t *testing.T) {
		_, err := core.PostMessage(ctx, KindChannel, room.Id, user.Id, "  \u200B  \t\u200C\n", nil, "", "", nil, false)
		if err == nil {
			t.Error("Expected error for message with only whitespace and invisible chars")
		}
	})

	t.Run("visible text with invisible chars is allowed", func(t *testing.T) {
		_, err := core.PostMessage(ctx, KindChannel, room.Id, user.Id, "\u200BHello\u200B", nil, "", "", nil, false)
		if err != nil {
			t.Errorf("Expected success for message with visible text, got: %v", err)
		}
	})

	t.Run("emoji only is allowed", func(t *testing.T) {
		_, err := core.PostMessage(ctx, KindChannel, room.Id, user.Id, "😀", nil, "", "", nil, false)
		if err != nil {
			t.Errorf("Expected success for emoji-only message, got: %v", err)
		}
	})

	t.Run("attachment-only with unknown asset is rejected", func(t *testing.T) {
		_, err := core.PostMessage(ctx, KindChannel, room.Id, user.Id, "", []string{"missing-asset"}, "", "", nil, false)
		if err == nil {
			t.Error("Expected error for attachment-only message with no resolved attachments")
		}
	})
}

func TestChattoCore_DeleteMessage_GDPR(t *testing.T) {
	core, _ := setupTestCore(t)
	ctx := testContext(t)

	// Create space, room, and user
	room := mustCreateRoom(t, ctx, core, "test-user", KindChannel, "", "General", "General discussion")
	user := mustCreateUser(t, ctx, core, "system", "testuser", "testuser", "password123")

	// Join space and room (required for posting messages)
	core.JoinRoom(ctx, user.Id, KindChannel, user.Id, room.Id)

	// Post a message
	messageBody := "This message will be deleted for GDPR compliance"
	roomEvent, err := core.PostMessage(ctx, KindChannel, room.Id, user.Id, messageBody, nil, "", "", nil, false)
	if err != nil {
		t.Fatalf("Failed to post message: %v", err)
	}

	// Get the message ID
	messagePosted := roomEvent.GetMessagePosted()
	if messagePosted == nil {
		t.Fatal("Event should be a MessagePosted event")
	}

	// Pre-deletion: GetMessageBody returns the plaintext.
	bodyText, err := core.GetMessageBody(ctx, roomEvent.Id)
	if err != nil {
		t.Fatalf("Failed to fetch message body before deletion: %v", err)
	}
	if bodyText == "" {
		t.Fatal("Message body should be non-empty before deletion")
	}

	// Delete the message (author can delete own messages).
	err = core.DeleteMessage(ctx, user.Id, KindChannel, room.Id, roomEvent.Id)
	if err != nil {
		t.Fatalf("Failed to delete message: %v", err)
	}

	// Post-deletion: projection tombstones the message, body
	// disappears from GetMessageBody.
	bodyText, err = core.GetMessageBody(ctx, roomEvent.Id)
	if err != nil {
		t.Fatalf("GetMessageBody on retracted message returned error: %v", err)
	}
	if bodyText != "" {
		t.Errorf("Retracted message body should be empty, got %q", bodyText)
	}

	// Idempotent: deleting again is a no-op.
	err = core.DeleteMessage(ctx, "test-user", KindChannel, room.Id, roomEvent.Id)
	if err != nil {
		t.Errorf("Deleting already deleted message should not error: %v", err)
	}
}

func TestChattoCore_DeleteEcho_HidesEchoOnly(t *testing.T) {
	core, _ := setupTestCore(t)
	ctx := testContext(t)

	room := mustCreateRoom(t, ctx, core, "test-user", KindChannel, "", "General", "General discussion")
	user := mustCreateUser(t, ctx, core, "system", "echo-delete-user", "Echo Delete User", "password123")
	core.JoinRoom(ctx, user.Id, KindChannel, user.Id, room.Id)

	rootEvent, err := core.PostMessage(ctx, KindChannel, room.Id, user.Id, "Thread root", nil, "", "", nil, false)
	if err != nil {
		t.Fatalf("Post root: %v", err)
	}
	replyEvent, err := core.PostMessage(ctx, KindChannel, room.Id, user.Id, "Thread reply echoed", nil, rootEvent.Id, "", nil, true)
	if err != nil {
		t.Fatalf("Post reply with echo: %v", err)
	}

	echoID := ""
	before, err := core.GetRoomEvents(ctx, KindChannel, room.Id, 50, nil)
	if err != nil {
		t.Fatalf("GetRoomEvents before delete: %v", err)
	}
	for _, event := range before.Events {
		if msg := event.GetMessagePosted(); msg != nil && msg.GetEchoOfEventId() == replyEvent.Id {
			echoID = event.Id
			break
		}
	}
	if echoID == "" {
		t.Fatal("expected echoed reply in room timeline")
	}

	if err := core.DeleteMessage(ctx, user.Id, KindChannel, room.Id, echoID); err != nil {
		t.Fatalf("Delete echo: %v", err)
	}

	after, err := core.GetRoomEvents(ctx, KindChannel, room.Id, 50, nil)
	if err != nil {
		t.Fatalf("GetRoomEvents after delete: %v", err)
	}
	for _, event := range after.Events {
		if event.Id == echoID {
			t.Fatal("hidden echo should not appear in room timeline")
		}
	}
	if event, err := core.GetRoomEventByEventID(ctx, KindChannel, room.Id, echoID); err != nil {
		t.Fatalf("GetRoomEventByEventID hidden echo: %v", err)
	} else if event != nil {
		t.Fatal("hidden echo should not be directly loadable from room event API")
	}

	body, err := core.GetMessageBody(ctx, replyEvent.Id)
	if err != nil {
		t.Fatalf("Get original reply body: %v", err)
	}
	if body != "Thread reply echoed" {
		t.Fatalf("original thread reply body = %q, want %q", body, "Thread reply echoed")
	}
	threadEvents, err := core.GetThreadEvents(ctx, KindChannel, room.Id, rootEvent.Id)
	if err != nil {
		t.Fatalf("GetThreadEvents: %v", err)
	}
	foundReply := false
	for _, event := range threadEvents {
		if event.Id == replyEvent.Id {
			foundReply = true
			break
		}
	}
	if !foundReply {
		t.Fatal("original thread reply should remain in thread")
	}
}

func TestChattoCore_DeleteEcho_PreservesOriginalAttachment(t *testing.T) {
	core, _ := setupTestCore(t)
	ctx := testContext(t)

	room := mustCreateRoom(t, ctx, core, "test-user", KindChannel, "", "General", "General discussion")
	user := mustCreateUser(t, ctx, core, "system", "echo-attachment-delete-user", "Echo Attachment Delete User", "password123")
	core.JoinRoom(ctx, user.Id, KindChannel, user.Id, room.Id)

	attachment, err := core.UploadAttachment(ctx, user.Id, room.Id, "echo-attachment.png", "image/png", bytes.NewReader(createTestPNG(100, 100)))
	if err != nil {
		t.Fatalf("UploadAttachment: %v", err)
	}
	store, err := core.mediaModel.GetAttachmentsStore(ctx)
	if err != nil {
		t.Fatalf("GetAttachmentsStore: %v", err)
	}

	rootEvent, err := core.PostMessage(ctx, KindChannel, room.Id, user.Id, "Thread root", nil, "", "", nil, false)
	if err != nil {
		t.Fatalf("Post root: %v", err)
	}
	replyEvent, err := core.PostMessage(ctx, KindChannel, room.Id, user.Id, "Thread reply with attachment", []string{attachment.Id}, rootEvent.Id, "", nil, true)
	if err != nil {
		t.Fatalf("Post reply with echo: %v", err)
	}
	echoID := ""
	roomEvents, err := core.GetRoomEvents(ctx, KindChannel, room.Id, 50, nil)
	if err != nil {
		t.Fatalf("GetRoomEvents: %v", err)
	}
	for _, event := range roomEvents.Events {
		if msg := event.GetMessagePosted(); msg != nil && msg.GetEchoOfEventId() == replyEvent.Id {
			echoID = event.Id
			break
		}
	}
	if echoID == "" {
		t.Fatal("expected echoed reply in room timeline")
	}

	if err := core.DeleteMessage(ctx, user.Id, KindChannel, room.Id, echoID); err != nil {
		t.Fatalf("Delete echo: %v", err)
	}

	if _, err := store.Get(ctx, attachment.Id); err != nil {
		t.Fatalf("echo delete should preserve backing attachment: %v", err)
	}
	body, err := core.GetFullMessageBody(ctx, replyEvent.Id)
	if err != nil {
		t.Fatalf("Get original reply body: %v", err)
	}
	if body == nil {
		t.Fatal("original reply body should remain readable")
	}
	if len(body.Attachments) != 1 || body.Attachments[0].Id != attachment.Id {
		t.Fatalf("original reply attachments = %+v, want %s", body.Attachments, attachment.Id)
	}
}

func TestChattoCore_DeleteOriginalReply_TombstonesEcho(t *testing.T) {
	core, _ := setupTestCore(t)
	ctx := testContext(t)

	room := mustCreateRoom(t, ctx, core, "test-user", KindChannel, "", "General", "General discussion")
	user := mustCreateUser(t, ctx, core, "system", "echo-original-delete-user", "Echo Original Delete User", "password123")
	core.JoinRoom(ctx, user.Id, KindChannel, user.Id, room.Id)

	rootEvent, err := core.PostMessage(ctx, KindChannel, room.Id, user.Id, "Thread root", nil, "", "", nil, false)
	if err != nil {
		t.Fatalf("Post root: %v", err)
	}
	replyEvent, err := core.PostMessage(ctx, KindChannel, room.Id, user.Id, "Thread reply echoed", nil, rootEvent.Id, "", nil, true)
	if err != nil {
		t.Fatalf("Post reply with echo: %v", err)
	}
	roomEvents, err := core.GetRoomEvents(ctx, KindChannel, room.Id, 50, nil)
	if err != nil {
		t.Fatalf("GetRoomEvents before delete: %v", err)
	}
	echoID := ""
	for _, event := range roomEvents.Events {
		if msg := event.GetMessagePosted(); msg != nil && msg.GetEchoOfEventId() == replyEvent.Id {
			echoID = event.Id
			break
		}
	}
	if echoID == "" {
		t.Fatal("expected echoed reply in room timeline")
	}

	if err := core.DeleteMessage(ctx, user.Id, KindChannel, room.Id, replyEvent.Id); err != nil {
		t.Fatalf("Delete original reply: %v", err)
	}

	roomEvents, err = core.GetRoomEvents(ctx, KindChannel, room.Id, 50, nil)
	if err != nil {
		t.Fatalf("GetRoomEvents after delete: %v", err)
	}
	foundEcho := false
	for _, event := range roomEvents.Events {
		if event.Id == echoID {
			foundEcho = true
			break
		}
	}
	if !foundEcho {
		t.Fatal("echo should remain visible as a tombstone when original is deleted")
	}
	replyBody, err := core.GetMessageBody(ctx, replyEvent.Id)
	if err != nil {
		t.Fatalf("Get original reply body: %v", err)
	}
	if replyBody != "" {
		t.Fatalf("deleted original reply body = %q, want empty", replyBody)
	}
	echoBody, err := core.GetMessageBody(ctx, echoID)
	if err != nil {
		t.Fatalf("Get echo body: %v", err)
	}
	if echoBody != "" {
		t.Fatalf("echo body after original delete = %q, want empty", echoBody)
	}
}

func TestChattoCore_DeleteMessage_DeletesAttachments(t *testing.T) {
	core, _ := setupTestCore(t)
	ctx := testContext(t)

	// Create space, room, and user
	room := mustCreateRoom(t, ctx, core, "test-user", KindChannel, "", "General", "General discussion")
	user := mustCreateUser(t, ctx, core, "system", "testuser", "testuser", "password123")

	// Join space and room (required for posting messages)
	core.JoinRoom(ctx, user.Id, KindChannel, user.Id, room.Id)

	// Upload an attachment (using createTestPNG from attachments_test.go)
	imageData := createTestPNG(100, 100)
	attachment, err := core.UploadAttachment(ctx, user.Id, room.Id, "test.png", "image/png", bytes.NewReader(imageData))
	if err != nil {
		t.Fatalf("Failed to upload attachment: %v", err)
	}

	// Post a message with the attachment
	roomEvent, err := core.PostMessage(ctx, KindChannel, room.Id, user.Id, "Message with attachment", []string{attachment.Id}, "", "", nil, false)
	if err != nil {
		t.Fatalf("Failed to post message: %v", err)
	}

	postedMessage := roomEvent.GetMessagePosted()
	if postedMessage == nil {
		t.Fatal("Event should be a MessagePosted event")
	}

	// Verify attachment exists in ObjectStore
	store, err := core.mediaModel.GetAttachmentsStore(ctx)
	if err != nil {
		t.Fatalf("Failed to get attachments store: %v", err)
	}

	_, err = store.Get(ctx, attachment.Id)
	if err != nil {
		t.Fatalf("Attachment should exist before deletion: %v", err)
	}

	// Delete the message
	err = core.DeleteMessage(ctx, "test-user", KindChannel, room.Id, roomEvent.Id)
	if err != nil {
		t.Fatalf("Failed to delete message: %v", err)
	}

	// Verify attachment is also deleted
	_, err = store.Get(ctx, attachment.Id)
	if err == nil {
		t.Error("Attachment should be deleted along with the message")
	}

	// Verify message body is deleted
	body, err := core.GetMessageBody(ctx, roomEvent.Id)
	if err != nil {
		t.Fatalf("Failed to get message body: %v", err)
	}
	if body != "" {
		t.Error("Message body should be empty after deletion")
	}
}

func TestChattoCore_DeleteAttachmentFromMessage(t *testing.T) {
	core, _ := setupTestCore(t)
	ctx := testContext(t)

	// Create space, room, and user
	room := mustCreateRoom(t, ctx, core, "test-user", KindChannel, "", "General", "General discussion")
	user := mustCreateUser(t, ctx, core, "system", "testuser", "testuser", "password123")

	// Join space and room (required for posting messages)
	core.JoinRoom(ctx, user.Id, KindChannel, user.Id, room.Id)

	// Upload two attachments
	imageData := createTestPNG(100, 100)
	attachment1, err := core.UploadAttachment(ctx, user.Id, room.Id, "test1.png", "image/png", bytes.NewReader(imageData))
	if err != nil {
		t.Fatalf("Failed to upload attachment 1: %v", err)
	}
	attachment2, err := core.UploadAttachment(ctx, user.Id, room.Id, "test2.png", "image/png", bytes.NewReader(imageData))
	if err != nil {
		t.Fatalf("Failed to upload attachment 2: %v", err)
	}

	// Post a message with both attachments
	roomEvent, err := core.PostMessage(ctx, KindChannel, room.Id, user.Id, "Message with attachments", []string{attachment1.Id, attachment2.Id}, "", "", nil, false)
	if err != nil {
		t.Fatalf("Failed to post message: %v", err)
	}

	postedMessage := roomEvent.GetMessagePosted()
	if postedMessage == nil {
		t.Fatal("Event should be a MessagePosted event")
	}

	// Verify both attachments exist
	store, err := core.mediaModel.GetAttachmentsStore(ctx)
	if err != nil {
		t.Fatalf("Failed to get attachments store: %v", err)
	}
	if _, err := store.Get(ctx, attachment1.Id); err != nil {
		t.Fatalf("Attachment 1 should exist: %v", err)
	}
	if _, err := store.Get(ctx, attachment2.Id); err != nil {
		t.Fatalf("Attachment 2 should exist: %v", err)
	}

	// Delete only attachment 1
	err = core.DeleteAttachmentFromMessage(ctx, user.Id, KindChannel, room.Id, roomEvent.Id, attachment1.Id)
	if err != nil {
		t.Fatalf("Failed to delete attachment: %v", err)
	}

	// Verify attachment 1 is deleted from ObjectStore
	if _, err := store.Get(ctx, attachment1.Id); err == nil {
		t.Error("Attachment 1 should be deleted from ObjectStore")
	}

	// Verify attachment 2 still exists
	if _, err := store.Get(ctx, attachment2.Id); err != nil {
		t.Error("Attachment 2 should still exist")
	}

	// Verify message body still has attachment 2 but not attachment 1
	messageBody, err := core.GetFullMessageBody(ctx, roomEvent.Id)
	if err != nil {
		t.Fatalf("Failed to get message body: %v", err)
	}
	if len(messageBody.Attachments) != 1 {
		t.Errorf("Expected 1 attachment, got %d", len(messageBody.Attachments))
	}
	if messageBody.Attachments[0].Id != attachment2.Id {
		t.Error("Remaining attachment should be attachment 2")
	}
}

func TestChattoCore_DeleteAttachmentFromMessage_DeletesVideoDerivatives(t *testing.T) {
	core, _ := setupTestCore(t)
	ctx := testContext(t)

	room := mustCreateRoom(t, ctx, core, "test-user", KindChannel, "", "General", "General discussion")
	user := mustCreateUser(t, ctx, core, "system", "testuser", "testuser", "password123")
	core.JoinRoom(ctx, user.Id, KindChannel, user.Id, room.Id)

	original, err := core.UploadAttachment(ctx, user.Id, room.Id, "original.mp4", "video/mp4", bytes.NewReader([]byte("original")))
	if err != nil {
		t.Fatalf("Failed to upload original: %v", err)
	}
	thumb, err := core.UploadAttachment(ctx, SystemActorID, room.Id, "thumb.png", "image/png", bytes.NewReader(createTestPNG(32, 18)))
	if err != nil {
		t.Fatalf("Failed to upload thumbnail: %v", err)
	}
	variantAttachment, err := core.UploadAttachment(ctx, SystemActorID, room.Id, "video-720p.mp4", "video/mp4", bytes.NewReader([]byte("variant")))
	if err != nil {
		t.Fatalf("Failed to upload variant: %v", err)
	}

	roomEvent, err := core.PostMessage(ctx, KindChannel, room.Id, user.Id, "Video", []string{original.Id}, "", "", nil, false)
	if err != nil {
		t.Fatalf("Failed to post message: %v", err)
	}

	if err := core.assetModel.RecordAssetProcessed(ctx, SystemActorID, room.Id, roomEvent.Id, original.Id, 1234, 640, 360, thumb, []*runtimestatev1.VideoVariant{
		{
			AttachmentId: variantAttachment.Id,
			Quality:      "720p",
			Width:        640,
			Height:       360,
			Size:         variantAttachment.Size,
			Attachment:   variantAttachment,
		},
	}); err != nil {
		t.Fatalf("Failed to record processed video manifest: %v", err)
	}

	store, err := core.mediaModel.GetAttachmentsStore(ctx)
	if err != nil {
		t.Fatalf("Failed to get attachments store: %v", err)
	}
	for _, attachment := range []*evtv1.Attachment{original, thumb, variantAttachment} {
		if _, err := store.Get(ctx, attachment.Id); err != nil {
			t.Fatalf("Attachment %s should exist before deletion: %v", attachment.Id, err)
		}
	}

	if err := core.DeleteAttachmentFromMessage(ctx, user.Id, KindChannel, room.Id, roomEvent.Id, original.Id); err != nil {
		t.Fatalf("Failed to delete video attachment: %v", err)
	}

	for _, attachment := range []*evtv1.Attachment{original, thumb, variantAttachment} {
		if _, err := store.Get(ctx, attachment.Id); err == nil {
			t.Fatalf("Attachment %s should be deleted", attachment.Id)
		}
	}
}

func TestChattoCore_DeleteAttachmentFromMessage_NotAuthor(t *testing.T) {
	core, _ := setupTestCore(t)
	ctx := testContext(t)

	// Create space, room, and two users
	room := mustCreateRoom(t, ctx, core, "test-user", KindChannel, "", "General", "General discussion")
	author := mustCreateUser(t, ctx, core, "system", "author", "author", "password123")
	otherUser := mustCreateUser(t, ctx, core, "system", "other", "other", "password123")

	// Both users join space and room
	core.JoinRoom(ctx, author.Id, KindChannel, author.Id, room.Id)
	core.JoinRoom(ctx, otherUser.Id, KindChannel, otherUser.Id, room.Id)

	// Upload attachment and post message as author
	imageData := createTestPNG(100, 100)
	attachment, err := core.UploadAttachment(ctx, author.Id, room.Id, "test.png", "image/png", bytes.NewReader(imageData))
	if err != nil {
		t.Fatalf("Failed to upload attachment: %v", err)
	}

	roomEvent, err := core.PostMessage(ctx, KindChannel, room.Id, author.Id, "Message with attachment", []string{attachment.Id}, "", "", nil, false)
	if err != nil {
		t.Fatalf("Failed to post message: %v", err)
	}

	// Try to delete attachment as other user - should fail
	err = core.DeleteAttachmentFromMessage(ctx, otherUser.Id, KindChannel, room.Id, roomEvent.Id, attachment.Id)
	if err == nil {
		t.Error("Expected error when non-author tries to delete attachment")
	}
	if err != ErrNotMessageAuthor {
		t.Errorf("Expected ErrNotMessageAuthor, got: %v", err)
	}

	// Verify attachment still exists
	store, _ := core.mediaModel.GetAttachmentsStore(ctx)
	if _, err := store.Get(ctx, attachment.Id); err != nil {
		t.Error("Attachment should still exist after failed deletion")
	}
}

// S3 Attachment Deletion Integration Tests
// ============================================================================

func TestChattoCore_DeleteMessage_DeletesS3Attachments(t *testing.T) {
	core, _, s3Client := setupTestCoreWithS3(t)
	ctx := testContext(t)

	room := mustCreateRoom(t, ctx, core, "test-user", KindChannel, "", "General", "General discussion")
	user := mustCreateUser(t, ctx, core, "system", "testuser", "testuser", "password123")
	core.JoinRoom(ctx, user.Id, KindChannel, user.Id, room.Id)

	// Upload attachment (stored in S3)
	imageData := createTestPNG(100, 100)
	attachment, err := core.UploadAttachment(ctx, user.Id, room.Id, "test.png", "image/png", bytes.NewReader(imageData))
	if err != nil {
		t.Fatalf("Failed to upload attachment: %v", err)
	}

	s3Key := attachment.Storage.GetS3().Key

	// Post message with attachment
	roomEvent, err := core.PostMessage(ctx, KindChannel, room.Id, user.Id, "Message with S3 attachment", []string{attachment.Id}, "", "", nil, false)
	if err != nil {
		t.Fatalf("Failed to post message: %v", err)
	}

	// Verify S3 object exists
	_, err = s3Client.StatObject(ctx, s3Key)
	if err != nil {
		t.Fatalf("S3 object should exist before deletion: %v", err)
	}

	// Delete the message
	err = core.DeleteMessage(ctx, user.Id, KindChannel, room.Id, roomEvent.Id)
	if err != nil {
		t.Fatalf("Failed to delete message: %v", err)
	}

	// Verify S3 object is also deleted
	_, err = s3Client.StatObject(ctx, s3Key)
	if err == nil {
		t.Error("S3 object should be deleted along with the message")
	}
}

func TestChattoCore_DeleteAttachmentFromMessage_S3(t *testing.T) {
	core, _, s3Client := setupTestCoreWithS3(t)
	ctx := testContext(t)

	room := mustCreateRoom(t, ctx, core, "test-user", KindChannel, "", "General", "General discussion")
	user := mustCreateUser(t, ctx, core, "system", "testuser", "testuser", "password123")
	core.JoinRoom(ctx, user.Id, KindChannel, user.Id, room.Id)

	// Upload two attachments (stored in S3)
	imageData := createTestPNG(100, 100)
	attachment1, err := core.UploadAttachment(ctx, user.Id, room.Id, "test1.png", "image/png", bytes.NewReader(imageData))
	if err != nil {
		t.Fatalf("Failed to upload attachment 1: %v", err)
	}
	attachment2, err := core.UploadAttachment(ctx, user.Id, room.Id, "test2.png", "image/png", bytes.NewReader(imageData))
	if err != nil {
		t.Fatalf("Failed to upload attachment 2: %v", err)
	}

	s3Key1 := attachment1.Storage.GetS3().Key
	s3Key2 := attachment2.Storage.GetS3().Key

	// Post message with both attachments
	roomEvent, err := core.PostMessage(ctx, KindChannel, room.Id, user.Id, "Message with S3 attachments", []string{attachment1.Id, attachment2.Id}, "", "", nil, false)
	if err != nil {
		t.Fatalf("Failed to post message: %v", err)
	}

	// Delete only attachment 1
	err = core.DeleteAttachmentFromMessage(ctx, user.Id, KindChannel, room.Id, roomEvent.Id, attachment1.Id)
	if err != nil {
		t.Fatalf("Failed to delete attachment from message: %v", err)
	}

	// Verify attachment 1 is deleted from S3
	_, err = s3Client.StatObject(ctx, s3Key1)
	if err == nil {
		t.Error("Attachment 1 should be deleted from S3")
	}

	// Verify attachment 2 still exists in S3
	_, err = s3Client.StatObject(ctx, s3Key2)
	if err != nil {
		t.Error("Attachment 2 should still exist in S3")
	}

	// Verify message body still has attachment 2 but not attachment 1
	messageBody, err := core.GetFullMessageBody(ctx, roomEvent.Id)
	if err != nil {
		t.Fatalf("Failed to get message body: %v", err)
	}
	if len(messageBody.Attachments) != 1 {
		t.Errorf("Expected 1 attachment remaining, got %d", len(messageBody.Attachments))
	}
	if messageBody.Attachments[0].Id != attachment2.Id {
		t.Error("Remaining attachment should be attachment 2")
	}
}

// ============================================================================
// Archive blocks writes
// ============================================================================

func TestChattoCore_ArchiveRoom_BlocksWrites(t *testing.T) {
	t.Run("cannot post in archived room", func(t *testing.T) {
		core, _ := setupTestCore(t)
		ctx := testContext(t)

		user := mustCreateUser(t, ctx, core, "system", "poster", "poster", "password123")
		room := mustCreateRoom(t, ctx, core, user.Id, KindChannel, "", "general", "")
		core.JoinRoom(ctx, user.Id, KindChannel, user.Id, room.Id)
		if _, err := core.ArchiveRoom(ctx, user.Id, KindChannel, room.Id); err != nil {
			t.Fatalf("ArchiveRoom failed: %v", err)
		}

		_, err := core.PostMessage(ctx, KindChannel, room.Id, user.Id, "hello", nil, "", "", nil, false)
		if !errors.Is(err, ErrRoomArchived) {
			t.Errorf("Expected ErrRoomArchived posting to archived room, got: %v", err)
		}
	})

	t.Run("message preflight rejects archived room before uploads", func(t *testing.T) {
		core, _ := setupTestCore(t)
		ctx := testContext(t)

		room := mustCreateRoom(t, ctx, core, "test-user", KindChannel, "", "Archived", "Archived room")
		user := mustCreateUser(t, ctx, core, "system", "preflight-archived", "Preflight Archived", "password123")
		core.JoinRoom(ctx, user.Id, KindChannel, user.Id, room.Id)
		if _, err := core.ArchiveRoom(ctx, user.Id, KindChannel, room.Id); err != nil {
			t.Fatalf("Failed to archive room: %v", err)
		}

		_, err := core.Messages().PreflightPost(ctx, MessagePostInput{
			ActorID:               user.Id,
			RoomID:                room.Id,
			Body:                  "with file",
			HasPendingAttachments: true,
		})
		if !errors.Is(err, ErrRoomArchived) {
			t.Errorf("Expected ErrRoomArchived preflighting archived room, got: %v", err)
		}
	})

	t.Run("cannot edit message in archived room", func(t *testing.T) {
		core, _ := setupTestCore(t)
		ctx := testContext(t)

		user := mustCreateUser(t, ctx, core, "system", "editor", "editor", "password123")
		room := mustCreateRoom(t, ctx, core, user.Id, KindChannel, "", "general", "")
		core.JoinRoom(ctx, user.Id, KindChannel, user.Id, room.Id)
		event, err := core.PostMessage(ctx, KindChannel, room.Id, user.Id, "hello", nil, "", "", nil, false)
		if err != nil {
			t.Fatalf("PostMessage failed: %v", err)
		}
		msgBodyKey := event.Id

		if _, err := core.ArchiveRoom(ctx, user.Id, KindChannel, room.Id); err != nil {
			t.Fatalf("ArchiveRoom failed: %v", err)
		}

		err = core.EditMessage(ctx, user.Id, KindChannel, room.Id, msgBodyKey, "edited")
		if !errors.Is(err, ErrRoomArchived) {
			t.Errorf("Expected ErrRoomArchived editing in archived room, got: %v", err)
		}
	})

	t.Run("cannot react in archived room", func(t *testing.T) {
		core, _ := setupTestCore(t)
		ctx := testContext(t)

		user := mustCreateUser(t, ctx, core, "system", "reactor", "reactor", "password123")
		room := mustCreateRoom(t, ctx, core, user.Id, KindChannel, "", "general", "")
		core.JoinRoom(ctx, user.Id, KindChannel, user.Id, room.Id)
		event, err := core.PostMessage(ctx, KindChannel, room.Id, user.Id, "hello", nil, "", "", nil, false)
		if err != nil {
			t.Fatalf("PostMessage failed: %v", err)
		}
		eventID := event.Id

		if _, err := core.ArchiveRoom(ctx, user.Id, KindChannel, room.Id); err != nil {
			t.Fatalf("ArchiveRoom failed: %v", err)
		}

		_, err = core.ReactionModel().AddReaction(ctx, ReactionMutationInput{ActorID: user.Id, RoomID: room.Id, MessageEventID: eventID, Emoji: "thumbsup"})
		if !errors.Is(err, ErrRoomArchived) {
			t.Errorf("Expected ErrRoomArchived reacting in archived room, got: %v", err)
		}
	})
}

func TestMessageModel_PostMessageValidatesInReplyTo(t *testing.T) {
	core, _ := setupTestCore(t)
	ctx := testContext(t)

	user, err := core.CreateUser(ctx, SystemActorID, "reply-target-user", "Reply Target User", "password123")
	if err != nil {
		t.Fatalf("CreateUser: %v", err)
	}
	room, err := core.CreateRoom(ctx, user.Id, KindChannel, "", "reply-target-room", "")
	if err != nil {
		t.Fatalf("CreateRoom room: %v", err)
	}
	if _, err := core.JoinRoom(ctx, user.Id, KindChannel, user.Id, room.Id); err != nil {
		t.Fatalf("JoinRoom room: %v", err)
	}
	otherRoom, err := core.CreateRoom(ctx, user.Id, KindChannel, "", "reply-target-other-room", "")
	if err != nil {
		t.Fatalf("CreateRoom otherRoom: %v", err)
	}
	if _, err := core.JoinRoom(ctx, user.Id, KindChannel, user.Id, otherRoom.Id); err != nil {
		t.Fatalf("JoinRoom otherRoom: %v", err)
	}

	root, err := core.Messages().PostMessage(ctx, MessagePostInput{
		ActorID: user.Id,
		RoomID:  room.Id,
		Body:    "root",
	})
	if err != nil {
		t.Fatalf("PostMessage root: %v", err)
	}
	threadReply, err := core.Messages().PostMessage(ctx, MessagePostInput{
		ActorID:           user.Id,
		RoomID:            room.Id,
		Body:              "thread reply",
		ThreadRootEventID: root.Event.Id,
	})
	if err != nil {
		t.Fatalf("PostMessage thread reply: %v", err)
	}
	otherRoomMessage, err := core.Messages().PostMessage(ctx, MessagePostInput{
		ActorID: user.Id,
		RoomID:  otherRoom.Id,
		Body:    "other room",
	})
	if err != nil {
		t.Fatalf("PostMessage other room: %v", err)
	}

	tests := []struct {
		name      string
		inReplyTo string
		wantErr   bool
	}{
		{
			name:      "valid room reply",
			inReplyTo: root.Event.Id,
		},
		{
			name:      "valid thread reply target",
			inReplyTo: threadReply.Event.Id,
		},
		{
			name:      "missing target",
			inReplyTo: "missing-reply-target",
			wantErr:   true,
		},
		{
			name:      "other room target",
			inReplyTo: otherRoomMessage.Event.Id,
			wantErr:   true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			beforeID, _, beforeExists, err := core.GetRoomLastEvent(ctx, KindChannel, room.Id)
			if err != nil {
				t.Fatalf("GetRoomLastEvent before post: %v", err)
			}
			result, err := core.Messages().PostMessage(ctx, MessagePostInput{
				ActorID:   user.Id,
				RoomID:    room.Id,
				Body:      "reply",
				InReplyTo: tt.inReplyTo,
			})
			if tt.wantErr {
				if !errors.Is(err, ErrInvalidArgument) {
					t.Fatalf("PostMessage error = %v, want ErrInvalidArgument", err)
				}
				afterID, _, afterExists, err := core.GetRoomLastEvent(ctx, KindChannel, room.Id)
				if err != nil {
					t.Fatalf("GetRoomLastEvent after rejected post: %v", err)
				}
				if afterExists != beforeExists || afterID != beforeID {
					t.Fatalf("last room event after rejected post = %q/%v, want unchanged %q/%v", afterID, afterExists, beforeID, beforeExists)
				}
				return
			}
			if err != nil {
				t.Fatalf("PostMessage: %v", err)
			}
			if result == nil || result.Event == nil {
				t.Fatalf("PostMessage result = %+v, want event", result)
			}
			if got := result.Event.GetMessagePosted().GetInReplyTo(); got != tt.inReplyTo {
				t.Fatalf("InReplyTo = %q, want %q", got, tt.inReplyTo)
			}
		})
	}
}

func TestHistoricalEchoBodyIsIgnoredAndDeletedWithoutErasingOriginal(t *testing.T) {
	c, _ := setupTestCore(t)
	ctx := testContext(t)
	user, err := c.CreateUser(ctx, SystemActorID, "legacy-echo-owner", "Legacy Echo Owner", "password123")
	require.NoError(t, err)
	room, err := c.CreateRoom(ctx, user.Id, KindChannel, "", "legacy-echo", "")
	require.NoError(t, err)
	_, err = c.JoinRoom(ctx, user.Id, KindChannel, user.Id, room.Id)
	require.NoError(t, err)
	root, err := c.PostMessage(ctx, KindChannel, room.Id, user.Id, "root", nil, "", "", nil, false)
	require.NoError(t, err)
	reply, err := c.PostMessage(ctx, KindChannel, room.Id, user.Id, "canonical content", nil, root.Id, "", nil, true)
	require.NoError(t, err)
	echoID, ok := c.roomModel.channelEchoEventID(reply.Id)
	require.True(t, ok)
	// Reproduce a historical independent body update directly in EVT. Production
	// mutations must reject an echo as a physical body owner.
	body, err := c.currentMessageBody(ctx, reply.Id)
	require.NoError(t, err)
	legacyBodyID := NewEventID()
	require.NoError(t, c.encryptMessageContent(ctx, body, room.Id, echoID, reply.Id, legacyBodyID, "stale historical copy", map[string]string{}))
	fact := newEvent(user.Id, &evtv1.Event{
		Id:    legacyBodyID,
		Event: &evtv1.Event_MessageBody{MessageBody: &evtv1.MessageBodyEvent{RoomId: room.Id, EventId: echoID, Body: body}},
	})
	subject := evtstream.RoomAggregate(room.Id).Subject(evtstream.EventMessageBody)
	filter := evtstream.RoomAggregate(room.Id).AllEventsFilter()
	tail, err := c.EventPublisher.LastSubjectSeq(ctx, filter)
	require.NoError(t, err)
	seqs, err := c.EventPublisher.AppendBatch(ctx, []evtstream.BatchEntry{{Subject: subject, Event: fact, Expect: events.ExpectFilterSeq(filter, tail)}})
	require.NoError(t, err)
	require.NoError(t, c.roomModel.waitForTimeline(ctx, events.SubjectPosition(subject, seqs[0])))
	text, err := c.GetMessageBody(ctx, echoID)
	require.NoError(t, err)
	require.Equal(t, "canonical content", text)
	require.NoError(t, c.EditMessage(ctx, user.Id, KindChannel, room.Id, echoID, "current original"))
	text, err = c.GetMessageBody(ctx, echoID)
	require.NoError(t, err)
	require.Equal(t, "current original", text)
	// Historical copies remain until deletion, rather than an upgrade sweep.
	_, err = c.storage.serverEvtStream.GetMsg(ctx, seqs[0])
	require.NoError(t, err)
	require.NoError(t, c.DeleteMessage(ctx, user.Id, KindChannel, room.Id, echoID))
	require.Eventually(t, func() bool {
		_, err := c.storage.serverEvtStream.GetMsg(ctx, seqs[0])
		return errors.Is(err, jetstream.ErrMsgNotFound)
	}, 3*time.Second, 10*time.Millisecond)
	text, err = c.GetMessageBody(ctx, reply.Id)
	require.NoError(t, err)
	require.Equal(t, "current original", text)
	text, err = c.GetMessageBody(ctx, echoID)
	require.NoError(t, err)
	require.Empty(t, text)
}

func TestDeleteEchoDoesNotReadOriginalBody(t *testing.T) {
	for _, missing := range []bool{false, true} {
		t.Run(fmt.Sprintf("missing=%v", missing), func(t *testing.T) {
			c, _ := setupTestCore(t)
			ctx := testContext(t)
			room, author := setupRoomAttachmentTest(t, c, ctx)
			root, err := c.PostMessage(ctx, KindChannel, room.Id, author.Id, "root", nil, "", "", nil, false)
			require.NoError(t, err)
			reply, err := c.PostMessage(ctx, KindChannel, room.Id, author.Id, "reply", nil, root.Id, "", nil, true)
			require.NoError(t, err)
			echoID, ok := c.ChannelEchoEventID(reply.Id)
			require.True(t, ok)
			reference, _, _ := c.roomModel.latestBodyReference(reply.Id)
			if missing {
				require.NoError(t, c.storage.serverEvtStream.DeleteMsg(ctx, reference.StreamSeq))
			}
			reader := &recordingTimelineEventReader{delegate: c.timelineHydrator.reader}
			c.timelineHydrator = newRoomTimelineHydrator(reader)
			require.NoError(t, c.Messages().DeleteMessage(ctx, MessageDeleteInput{ActorID: author.Id, RoomID: room.Id, EventID: echoID}))
			require.True(t, c.roomModel.isHiddenEcho(echoID))
			_, retracted, _ := c.roomModel.latestBodyReference(reply.Id)
			require.False(t, retracted)
			reader.mu.Lock()
			reads := append([][]uint64(nil), reader.reads...)
			reader.mu.Unlock()
			for _, sequences := range reads {
				require.NotContains(t, sequences, reference.StreamSeq)
			}
			if !missing {
				body, err := c.GetMessageBody(ctx, reply.Id)
				require.NoError(t, err)
				require.Equal(t, "reply", body)
			}
		})
	}
}
