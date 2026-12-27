// SPDX-FileCopyrightText: 2026-present Chatto contributors
// SPDX-License-Identifier: AGPL-3.0-or-later

package connectapi

import (
	"testing"
	"time"

	"connectrpc.com/connect"
	"github.com/chattocorp/chatto/cli/internal/authctx"
	"github.com/chattocorp/chatto/cli/internal/core"
	apiv1 "github.com/chattocorp/chatto/cli/internal/pb/chatto/api/v1"
	"github.com/chattocorp/chatto/cli/internal/readmodel"
	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/proto"
)

func TestPrivilegedAssignmentWireSelection(t *testing.T) {
	local := []readmodel.LocalRoleAssignment{
		{RoleName: "owner", Target: core.RoleAssignmentTarget{GroupID: "g"}},
		{RoleName: "owner", Target: core.RoleAssignmentTarget{RoomID: "r"}},
		{RoleName: "owner", Target: core.RoleAssignmentTarget{RoomID: "r", ThreadRootEventID: "root"}},
	}
	msg := &apiv1.PrivilegedAssignmentSelection{ServerRoleNames: []string{"owner"}, LocalAssignments: apiLocalRoleAssignments(local)}
	data, err := proto.Marshal(msg)
	require.NoError(t, err)
	var parsed apiv1.PrivilegedAssignmentSelection
	require.NoError(t, proto.Unmarshal(data, &parsed))
	got, err := privilegedSelection(&parsed)
	require.NoError(t, err)
	require.Equal(t, readmodel.PrivilegedSelection{Roles: []string{"owner"}, LocalAssignments: local}, got)

	future := apiRoleAssignmentTarget(core.RoleAssignmentTarget{RoomID: "r"})
	future.ProtoReflect().SetUnknown([]byte{0x20, 1})
	for _, target := range []*apiv1.RoleAssignmentTarget{nil, {}, future, {Target: &apiv1.RoleAssignmentTarget_Thread{Thread: &apiv1.RoleAssignmentThread{RoomId: "r"}}}} {
		msg.LocalAssignments[0].Target = target
		_, err = privilegedSelection(msg)
		require.ErrorIs(t, err, core.ErrInvalidArgument)
	}
	for _, selection := range []*apiv1.PrivilegedAssignmentSelection{nil, {}, {ServerRoleNames: make([]string, 65)}} {
		_, err = privilegedSelection(selection)
		require.ErrorIs(t, err, core.ErrInvalidArgument)
	}
}

func TestViewerPrivilegedAssignmentState(t *testing.T) {
	env := newConnectAPITestEnv(t)
	user := env.viewer
	selected := readmodel.PrivilegedSelection{Roles: []string{core.RoleModerator}, LocalAssignments: []readmodel.LocalRoleAssignment{{RoleName: core.RoleOwner, Target: core.RoleAssignmentTarget{RoomID: "r"}}}}
	ctx := authctx.WithCredential(withCaller(env.ctx, user), authctx.RuntimeCredential{UserID: user.Id, Handle: "fixture", Kind: authctx.RuntimeCredentialKindCookieSession, PrivilegedModeExpiresAt: time.Now().Add(time.Minute), PrivilegedSelection: selected})
	get := connect.NewRequest(&apiv1.GetViewerRequest{})
	response, err := env.viewerService.GetViewer(ctx, get)
	require.NoError(t, err)
	mode := response.Msg.PrivilegedMode
	require.False(t, mode.Available)
	require.True(t, mode.Active)
	got, err := privilegedSelection(mode.ActiveSelection)
	require.NoError(t, err)
	require.Equal(t, selected, got, "revoked entries stay selected until expiry")
	response, err = env.viewerService.GetViewer(privilegedModeContext(ctx, time.Now().Add(-time.Minute), selected), get)
	require.NoError(t, err)
	require.Nil(t, response.Msg.PrivilegedMode.ActiveSelection)
	require.False(t, response.Msg.PrivilegedMode.Active)
}

func TestViewerLocalAssignmentPagesAndActivation(t *testing.T) {
	env := newConnectAPITestEnv(t)
	owner, err := env.core.CreateUser(env.ctx, core.SystemActorID, "delegate", "Delegate", "password123")
	require.NoError(t, err)
	require.NoError(t, env.core.AssignOwnerRole(env.ctx, owner.Id))
	groupID := env.defaultRoomGroupID(t)
	room, err := env.core.CreateRoom(env.ctx, core.SystemActorID, core.KindChannel, groupID, "local", "")
	require.NoError(t, err)
	group := core.RoleAssignmentTarget{GroupID: groupID}
	local := core.RoleAssignmentTarget{RoomID: room.Id}
	for _, key := range []core.RoleAssignmentTarget{group, local} {
		require.NoError(t, env.core.AssignScopedRole(env.ctx, owner.Id, env.viewer.Id, core.RoleOwner, key))
	}
	require.NoError(t, env.core.AssignScopedRole(env.ctx, owner.Id, owner.Id, core.RoleModerator, local))
	session, err := env.core.CreateBearerSessionWithSource(env.ctx, env.viewer.Id, "password_login")
	require.NoError(t, err)
	ctx := withBearerCredential(env.ctx, env.viewer, session.AccessToken)
	viewer, err := env.viewerService.GetViewer(ctx, connect.NewRequest(&apiv1.GetViewerRequest{}))
	require.NoError(t, err)
	require.False(t, viewer.Msg.PrivilegedMode.Available)
	require.True(t, viewer.Msg.PrivilegedMode.RoleSelection.HasProtectedLocalAssignments)

	request := connect.NewRequest(&apiv1.ListPrivilegedAssignmentsRequest{})
	_, err = env.viewerService.ListPrivilegedAssignments(withCaller(ctx, owner), request)
	requireConnectCode(t, err, connect.CodeUnauthenticated)
	_, err = env.viewerService.ListPrivilegedAssignments(withCaller(env.ctx, env.viewer), request)
	requireConnectCode(t, err, connect.CodeUnauthenticated)
	bot := authctx.WithCredential(ctx, authctx.RuntimeCredential{Kind: authctx.RuntimeCredentialKindBotAPIKey, UserID: env.viewer.Id, Handle: "fixture"})
	_, err = env.viewerService.ListPrivilegedAssignments(bot, request)
	requireConnectCode(t, err, connect.CodeFailedPrecondition)
	for i, key := range []core.RoleAssignmentTarget{local, group} {
		request.Msg.Page = &apiv1.PageRequest{Limit: 1, Offset: int32(i)}
		page, err := env.viewerService.ListPrivilegedAssignments(ctx, request)
		require.NoError(t, err)
		require.EqualValues(t, 2, page.Msg.Page.TotalCount)
		require.Equal(t, i == 0, page.Msg.Page.HasMore)
		require.Len(t, page.Msg.Assignments, 1)
		require.Equal(t, core.RoleOwner, page.Msg.Assignments[0].RoleName)
		require.True(t, proto.Equal(apiRoleAssignmentTarget(key), page.Msg.Assignments[0].Target))
	}

	selection := &apiv1.PrivilegedAssignmentSelection{LocalAssignments: []*apiv1.LocalRoleAssignment{
		{RoleName: core.RoleModerator, Target: apiRoleAssignmentTarget(local)},
	}}
	activate := connect.NewRequest(&apiv1.ActivatePrivilegedAssignmentsRequest{Selection: selection})
	_, err = env.viewerService.ActivatePrivilegedAssignments(env.ctx, activate)
	requireConnectCode(t, err, connect.CodeUnauthenticated)
	_, err = env.viewerService.ActivatePrivilegedAssignments(bot, activate)
	requireConnectCode(t, err, connect.CodeFailedPrecondition)
	_, err = env.viewerService.ActivatePrivilegedAssignments(ctx, activate)
	requireConnectCode(t, err, connect.CodePermissionDenied)
	selection.LocalAssignments[0].RoleName = core.RoleOwner
	active, err := env.viewerService.ActivatePrivilegedAssignments(ctx, activate)
	require.NoError(t, err)
	require.True(t, proto.Equal(selection, active.Msg.PrivilegedMode.ActiveSelection))
	require.False(t, apiCapabilityGranted(active.Msg.Capabilities.Grants, viewerCapabilityAdminViewSystem))
	validated, err := env.core.ValidatePublicBearerCredential(env.ctx, session.AccessToken)
	require.NoError(t, err)
	require.Equal(t, readmodel.PrivilegedSelection{LocalAssignments: []readmodel.LocalRoleAssignment{
		{RoleName: core.RoleOwner, Target: local},
	}}, validated.PrivilegedSelection)
}

func TestLocalRoleDirectoryViewerGrants(t *testing.T) {
	env := newConnectAPITestEnv(t)
	owner, err := env.core.CreateUser(env.ctx, core.SystemActorID, "directory-delegate", "Delegate", "password123")
	require.NoError(t, err)
	require.NoError(t, env.core.AssignOwnerRole(env.ctx, owner.Id))
	groupID := env.defaultRoomGroupID(t)
	room, err := env.core.CreateRoom(env.ctx, core.SystemActorID, core.KindChannel, groupID, "delegated", "")
	require.NoError(t, err)
	group := core.RoleAssignmentTarget{GroupID: groupID}
	local := core.RoleAssignmentTarget{RoomID: room.Id}
	for _, key := range []core.RoleAssignmentTarget{group, local} {
		require.NoError(t, env.core.AssignScopedRole(env.ctx, owner.Id, env.viewer.Id, core.RoleOwner, key))
	}

	check := func(target core.RoleAssignmentTarget, groupGrant, roomGrant bool) {
		t.Helper()
		ctx := withBearerCredential(env.ctx, env.viewer, "directory")
		if target != (core.RoleAssignmentTarget{}) {
			ctx = privilegedModeContext(ctx, time.Now().Add(time.Minute), readmodel.PrivilegedSelection{
				LocalAssignments: []readmodel.LocalRoleAssignment{{RoleName: core.RoleOwner, Target: target}},
			})
		}
		groups, err := env.directory.ListRoomGroups(ctx, connect.NewRequest(&apiv1.ListRoomGroupsRequest{}))
		require.NoError(t, err)
		g := findDirectoryGroup(groups.Msg.Groups, groupID)
		require.NotNil(t, g)
		require.True(t, apiPermissionGrantPresent(g.GetViewerState().GetPermissions(), string(core.PermRoleAssign)))
		require.Equal(t, groupGrant, apiRoomGroupPermissionGranted(g, core.PermRoleAssign))
		rooms, err := env.directory.ListRooms(ctx, connect.NewRequest(&apiv1.ListRoomsRequest{}))
		require.NoError(t, err)
		for _, rows := range [][]*apiv1.RoomWithViewerState{groupedDirectoryRooms(g), rooms.Msg.Rooms} {
			r := directoryRoomsByID(rows)[room.Id]
			require.NotNil(t, r)
			require.True(t, apiPermissionGrantPresent(r.GetViewerState().GetPermissions(), string(core.PermRoleAssign)))
			require.Equal(t, roomGrant, apiRoomPermissionGranted(r, core.PermRoleAssign))
		}
	}
	check(core.RoleAssignmentTarget{}, false, false)
	check(local, false, true)
	check(group, true, true)
	require.NoError(t, env.core.RevokeScopedRole(env.ctx, owner.Id, env.viewer.Id, core.RoleOwner, local))
	check(local, false, false)
	check(group, true, true)
}
