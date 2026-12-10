package connectapi

import (
	"testing"

	"connectrpc.com/connect"
	"github.com/stretchr/testify/require"

	"github.com/chattocorp/chatto/cli/internal/core"
	adminv1 "github.com/chattocorp/chatto/cli/internal/pb/chatto/admin/v1"
	apiv1 "github.com/chattocorp/chatto/cli/internal/pb/chatto/api/v1"
)

func TestRoomServiceCreateRoomWithoutGroupRequiresServerScopeRoomCreate(t *testing.T) {
	env := newConnectAPITestEnv(t)
	groups, err := env.core.ListRoomGroupsOrdered(env.ctx, core.KindChannel)
	require.NoError(t, err)
	require.NotEmpty(t, groups)
	require.NoError(t, env.core.GrantUserGroupPermission(env.ctx, core.SystemActorID, groups[0].GetId(), env.viewer.Id, core.PermRoomCreate))

	_, err = env.rooms.CreateRoom(withCaller(env.ctx, env.viewer), connect.NewRequest(&apiv1.CreateRoomRequest{Name: "no-group"}))
	requireConnectCode(t, err, connect.CodePermissionDenied)

	require.NoError(t, env.core.GrantUserPermission(env.ctx, core.SystemActorID, env.viewer.Id, core.PermRoomCreate))
	created, err := env.rooms.CreateRoom(withCaller(env.ctx, env.viewer), connect.NewRequest(&apiv1.CreateRoomRequest{Name: "no-group"}))
	require.NoError(t, err)
	require.Empty(t, created.Msg.GetRoom().GetGroupId())
}

func TestAdminRoomLayoutServiceRemoveRoomFromGroup(t *testing.T) {
	env := newConnectAPITestEnv(t)
	groups, err := env.core.ListRoomGroupsOrdered(env.ctx, core.KindChannel)
	require.NoError(t, err)
	require.NotEmpty(t, groups)
	lobby := groups[0].GetId()
	room, err := env.core.CreateRoom(env.ctx, core.SystemActorID, core.KindChannel, lobby, "layout-room", "")
	require.NoError(t, err)
	request := connect.NewRequest(&adminv1.RemoveRoomFromGroupRequest{RoomId: room.GetId()})

	require.NoError(t, env.core.GrantUserGroupPermission(env.ctx, core.SystemActorID, lobby, env.viewer.Id, core.PermRoomManage))
	_, err = env.adminLayout.RemoveRoomFromGroup(withCaller(env.ctx, env.viewer), request)
	requireConnectCode(t, err, connect.CodePermissionDenied)

	require.NoError(t, env.core.GrantUserPermission(env.ctx, core.SystemActorID, env.viewer.Id, core.PermRoomManage))
	resp, err := env.adminLayout.RemoveRoomFromGroup(withCaller(env.ctx, env.viewer), request)
	require.NoError(t, err)
	require.Equal(t, room.GetId(), resp.Msg.GetRoom().GetId())
	require.Empty(t, resp.Msg.GetRoom().GetGroupId())

	group, err := env.core.GetRoomGroup(env.ctx, lobby)
	require.NoError(t, err)
	require.NotContains(t, group.GetRoomIds(), room.GetId())
}
