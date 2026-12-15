package connectapi

import (
	"testing"

	"connectrpc.com/connect"
	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/types/known/fieldmaskpb"

	"github.com/chattocorp/chatto/cli/internal/core"
	apiv1 "github.com/chattocorp/chatto/cli/internal/pb/chatto/api/v1"
	evtv1 "github.com/chattocorp/chatto/cli/internal/pb/chatto/core/evt/v1"
)

func TestForumThreadTitlesAndListRoomThreads(t *testing.T) {
	env := newConnectAPITestEnv(t)
	room, err := env.core.CreateRoom(env.ctx, core.SystemActorID, core.KindChannel, "", "forum-api", "",
		core.WithRoomFormat(evtv1.RoomFormat_ROOM_FORMAT_FORUM))
	require.NoError(t, err)
	_, err = env.core.JoinRoom(env.ctx, env.viewer.Id, core.KindChannel, env.viewer.Id, room.Id)
	require.NoError(t, err)
	ctx := withCaller(env.ctx, env.viewer)

	posted, err := env.messages.CreateMessage(ctx, connect.NewRequest(&apiv1.CreateMessageRequest{
		RoomId: room.Id, Body: "topic body", ThreadTitle: new("Topic title"),
	}))
	require.NoError(t, err)
	rootID := posted.Msg.GetMessage().GetId()
	require.Equal(t, "Topic title", posted.Msg.GetMessage().GetThread().GetTitle())

	_, err = env.messages.CreateMessage(ctx, connect.NewRequest(&apiv1.CreateMessageRequest{RoomId: room.Id, Body: "untitled"}))
	require.Equal(t, connect.CodeInvalidArgument, errorCode(err))

	updated, err := env.threads.UpdateThread(ctx, connect.NewRequest(&apiv1.UpdateThreadRequest{
		RoomId: room.Id, ThreadRootEventId: rootID, Title: new("Renamed topic"),
	}))
	require.NoError(t, err)
	require.Equal(t, "Renamed topic", updated.Msg.GetThread().GetTitle())

	_, err = env.threads.UpdateThread(ctx, connect.NewRequest(&apiv1.UpdateThreadRequest{
		RoomId: room.Id, ThreadRootEventId: rootID, UpdateMask: &fieldmaskpb.FieldMask{Paths: []string{"title"}},
	}))
	require.Equal(t, connect.CodeInvalidArgument, errorCode(err), "a reset title is rejected in Forum rooms")

	_, err = env.threads.UpdateThread(ctx, connect.NewRequest(&apiv1.UpdateThreadRequest{
		RoomId: room.Id, ThreadRootEventId: rootID, UpdateMask: &fieldmaskpb.FieldMask{Paths: []string{"unknown"}},
	}))
	require.Equal(t, connect.CodeInvalidArgument, errorCode(err))

	page, err := env.threads.ListRoomThreads(ctx, connect.NewRequest(&apiv1.ListRoomThreadsRequest{
		RoomId: room.Id, Order: apiv1.ThreadOrder_THREAD_ORDER_CREATED,
	}))
	require.NoError(t, err)
	require.Len(t, page.Msg.GetRootMessages(), 1)
	root := page.Msg.GetRootMessages()[0]
	require.Equal(t, rootID, root.GetId())
	require.Equal(t, "Renamed topic", root.GetThread().GetTitle())
	require.Contains(t, page.Msg.GetIncludes().GetUsers(), env.viewer.Id)
	require.Equal(t, int64(1), page.Msg.GetPage().GetTotalCount())

	outsider, err := env.core.CreateUser(env.ctx, core.SystemActorID, "forum-api-outsider", "Outsider", "password")
	require.NoError(t, err)
	_, err = env.threads.ListRoomThreads(withCaller(env.ctx, outsider), connect.NewRequest(&apiv1.ListRoomThreadsRequest{RoomId: room.Id}))
	require.Error(t, err)
	_, err = env.threads.UpdateThread(withCaller(env.ctx, outsider), connect.NewRequest(&apiv1.UpdateThreadRequest{
		RoomId: room.Id, ThreadRootEventId: rootID, Title: new("Hijack"),
	}))
	require.Error(t, err)
}
