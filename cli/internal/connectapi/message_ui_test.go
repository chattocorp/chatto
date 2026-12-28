package connectapi

import (
	"testing"

	"connectrpc.com/connect"
	"github.com/chattocorp/chatto/cli/internal/core"
	api "github.com/chattocorp/chatto/cli/internal/pb/chatto/api/v1"
	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/types/known/emptypb"
)

func TestMessageUIOnlyPost(t *testing.T) {
	env := newConnectAPITestEnv(t)
	room := env.createJoinedRoom("ui-only").Id
	ctx := withCaller(env.ctx, env.viewer)
	require.NoError(t, env.core.GrantRoomPermission(ctx, core.SystemActorID, room, core.RoleEveryone, core.PermGenUIPublish))
	_, err := env.messages.CreateMessage(ctx, connect.NewRequest(&api.CreateMessageRequest{RoomId: room, Body: "  "}))
	require.Equal(t, connect.CodeInvalidArgument, errorCode(err))
	doc := &api.GenUIDocument{Json: `{"version":1,"root":{"type":"text","text":"shared"}}`}
	req := connect.NewRequest(&api.CreateMessageRequest{RoomId: room, Ui: doc, IdempotencyKey: new("cadbab4c-42d2-48f5-8482-1c2a7b3b208f")})
	post, err := env.messages.CreateMessage(ctx, req)
	require.NoError(t, err)
	retry, err := env.messages.CreateMessage(ctx, req)
	require.NoError(t, err)
	require.Equal(t, post.Msg.Message.Id, retry.Msg.Message.Id)
	require.True(t, retry.Msg.Message.HasUi)
	require.Empty(t, retry.Msg.Message.GetBody())
	view, err := env.messages.GetMessageUI(ctx, connect.NewRequest(&api.GetMessageUIRequest{RoomId: room, EventId: post.Msg.Message.Id}))
	require.NoError(t, err)
	require.Equal(t, doc.Json, view.Msg.Ui.View.Document.Json)
}

func TestMessageUIService(t *testing.T) {
	env := newConnectAPITestEnv(t)
	room := env.createJoinedRoom("ui-test").Id
	ctx := withCaller(env.ctx, env.viewer)
	require.NoError(t, env.core.GrantRoomPermission(ctx, core.SystemActorID, room, core.RoleEveryone, core.PermGenUIPublish))
	_, err := env.messages.CreateMessage(ctx, connect.NewRequest(&api.CreateMessageRequest{RoomId: room, Body: "fallback", Ui: &api.GenUIDocument{}}))
	require.Equal(t, connect.CodeInvalidArgument, errorCode(err))
	doc := &api.GenUIDocument{Json: `{"version":1,"root":{"type":"text","text":"shared"}}`}
	post, err := env.messages.CreateMessage(ctx, connect.NewRequest(&api.CreateMessageRequest{RoomId: room, Body: "fallback", Ui: doc}))
	require.NoError(t, err)
	require.True(t, post.Msg.Message.HasUi)
	require.NotEmpty(t, post.Msg.UiPublication.GetRevision())
	id := post.Msg.Message.Id
	read := connect.NewRequest(&api.GetMessageUIRequest{RoomId: room, EventId: id})
	_, err = env.messages.GetMessageUI(env.ctx, read)
	require.Equal(t, connect.CodeUnauthenticated, errorCode(err))
	view, err := env.messages.GetMessageUI(ctx, read)
	require.NoError(t, err)
	require.Equal(t, doc.Json, view.Msg.Ui.View.Document.Json)
	batch, err := env.messages.BatchGetMessageUIs(ctx, connect.NewRequest(&api.BatchGetMessageUIsRequest{RoomId: room, EventIds: []string{"absent", id}}))
	require.NoError(t, err)
	require.Len(t, batch.Msg.Uis, 1)
	require.NotEmpty(t, view.Msg.Ui.InstanceId)
	require.Equal(t, view.Msg.Ui.InstanceId, batch.Msg.Uis[0].InstanceId)
	require.Equal(t, view.Msg.Ui.View.GetId(), batch.Msg.Uis[0].View.GetId())
	clear := &api.MessageUIChange{Audience: &api.MessageUIChange_Shared{Shared: &emptypb.Empty{}}, Operation: &api.MessageUIChange_Clear{Clear: &emptypb.Empty{}}}
	update := &api.SetMessageUIRequest{RoomId: room, EventId: id, ExpectedRevision: post.Msg.UiPublication.Revision, Changes: []*api.MessageUIChange{clear, clear}}
	_, err = env.messages.SetMessageUI(ctx, connect.NewRequest(update))
	require.Error(t, err)
	update.Changes = update.Changes[:1]
	result, err := env.messages.SetMessageUI(ctx, connect.NewRequest(update))
	require.NoError(t, err)
	meta, err := env.messages.GetMessageUIPublication(ctx, connect.NewRequest(&api.GetMessageUIPublicationRequest{RoomId: room, EventId: id}))
	require.NoError(t, err)
	require.Equal(t, result.Msg.Publication.GetRevision(), meta.Msg.Publication.GetRevision())
	_, err = env.messages.DeleteMessageUI(ctx, connect.NewRequest(&api.DeleteMessageUIRequest{RoomId: room, EventId: id}))
	require.NoError(t, err)
	msg, err := env.messages.GetMessage(ctx, connect.NewRequest(&api.GetMessageRequest{RoomId: room, EventId: id}))
	require.NoError(t, err)
	require.False(t, msg.Msg.Message.HasUi)
	require.Equal(t, "fallback", msg.Msg.Message.GetBody())
}

func TestMessageUIActionSubmissionWithoutListener(t *testing.T) {
	env := newConnectAPITestEnv(t)
	room := env.createJoinedRoom("ui-click").Id
	ctx := withCaller(env.ctx, env.viewer)
	require.NoError(t, env.core.GrantRoomPermission(ctx, core.SystemActorID, room, core.RoleEveryone, core.PermGenUIPublish))
	post, err := env.messages.CreateMessage(ctx, connect.NewRequest(&api.CreateMessageRequest{
		RoomId: room, Body: "Vote", Ui: &api.GenUIDocument{Json: `{"version":1,"root":{"type":"button","label":"A","action":{"id":"a"}}}`},
	}))
	require.NoError(t, err)
	id := post.Msg.Message.Id
	view, err := env.messages.GetMessageUI(ctx, connect.NewRequest(&api.GetMessageUIRequest{RoomId: room, EventId: id}))
	require.NoError(t, err)
	submit := connect.NewRequest(&api.SubmitMessageUIActionRequest{RoomId: room, EventId: id, ActionId: "a", ViewId: view.Msg.Ui.View.GetId()})
	_, err = env.messages.SubmitMessageUIAction(env.ctx, submit)
	require.Equal(t, connect.CodeUnauthenticated, errorCode(err))
	_, err = env.messages.SubmitMessageUIAction(ctx, submit)
	require.Equal(t, connect.CodeInvalidArgument, errorCode(err))
	submit.Msg.IdempotencyKey = "c6a5a14b-c5d3-40c1-b40a-9bea3ae72518"
	sent, err := env.messages.SubmitMessageUIAction(ctx, submit)
	require.NoError(t, err)
	require.NotEmpty(t, sent.Msg.InteractionId)
	submit.Msg.ViewId = "stale"
	_, err = env.messages.SubmitMessageUIAction(ctx, submit)
	require.Equal(t, connect.CodeFailedPrecondition, errorCode(err))
	_, err = env.messages.DeleteMessageUI(ctx, connect.NewRequest(&api.DeleteMessageUIRequest{RoomId: room, EventId: id}))
	require.NoError(t, err)
	submit.Msg.ViewId = view.Msg.Ui.View.GetId()
	_, err = env.messages.SubmitMessageUIAction(ctx, submit)
	require.Equal(t, connect.CodeNotFound, errorCode(err))
	require.Equal(t, connect.CodeUnavailable, errorCode(core.ErrUIActionDelivery))
}
