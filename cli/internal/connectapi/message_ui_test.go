package connectapi

import (
	"testing"

	"connectrpc.com/connect"
	"github.com/chattocorp/chatto/cli/internal/core"
	api "github.com/chattocorp/chatto/cli/internal/pb/chatto/api/v1"
	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/types/known/emptypb"
)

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
	require.Equal(t, doc.Json, view.Msg.View.Document.Json)
	require.Equal(t, api.MessageUIInteraction_MESSAGE_UI_INTERACTION_UNAVAILABLE, view.Msg.View.Interaction)
	batch, err := env.messages.BatchGetMessageUIs(ctx, connect.NewRequest(&api.BatchGetMessageUIsRequest{RoomId: room, EventIds: []string{"absent", id}}))
	require.NoError(t, err)
	require.Len(t, batch.Msg.Views, 1)
	require.Equal(t, view.Msg.View.GetViewId(), batch.Msg.Views[0].GetViewId())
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
