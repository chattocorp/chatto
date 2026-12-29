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
	local := []readmodel.RoleAssignment{
		{RoleName: "owner", Scope: core.RoleAssignmentScope{GroupID: "g"}},
		{RoleName: "owner", Scope: core.RoleAssignmentScope{RoomID: "r"}},
		{RoleName: "owner", Scope: core.RoleAssignmentScope{RoomID: "r", ThreadRootEventID: "root"}},
	}
	msg := &apiv1.ActivatePrivilegedRolesRequest{Assignments: apiRoleAssignments(append(readmodel.ServerSelection("owner"), local...))}
	data, err := proto.Marshal(msg)
	require.NoError(t, err)
	var parsed apiv1.ActivatePrivilegedRolesRequest
	require.NoError(t, proto.Unmarshal(data, &parsed))
	got, err := privilegedSelection(parsed.Assignments)
	require.NoError(t, err)
	require.Equal(t, append(readmodel.ServerSelection("owner"), local...), got)

	future := apiRoleAssignmentScope(core.RoleAssignmentScope{RoomID: "r"})
	future.ProtoReflect().SetUnknown([]byte{0x20, 1})
	for _, target := range []*apiv1.RoleAssignmentScope{{}, future, {Target: &apiv1.RoleAssignmentScope_Thread{Thread: &apiv1.RoleAssignmentThread{RoomId: "r"}}}} {
		msg.Assignments[1].Scope = target
		_, err = privilegedSelection(msg.Assignments)
		require.ErrorIs(t, err, core.ErrInvalidArgument)
	}
	for _, selection := range [][]*apiv1.RoleAssignment{nil, {}, {nil}, make([]*apiv1.RoleAssignment, 65)} {
		_, err = privilegedSelection(selection)
		require.ErrorIs(t, err, core.ErrInvalidArgument)
	}
}

func TestViewerPrivilegedAssignmentState(t *testing.T) {
	env := newConnectAPITestEnv(t)
	user := env.viewer
	selected := readmodel.PrivilegedSelection{{RoleName: core.RoleModerator}, {RoleName: core.RoleOwner, Scope: core.RoleAssignmentScope{RoomID: "r"}}}
	ctx := authctx.WithCredential(withCaller(env.ctx, user), authctx.RuntimeCredential{UserID: user.Id, Handle: "fixture", Kind: authctx.RuntimeCredentialKindCookieSession, PrivilegedModeExpiresAt: time.Now().Add(time.Minute), PrivilegedSelection: selected})
	get := connect.NewRequest(&apiv1.GetViewerRequest{})
	response, err := env.viewerService.GetViewer(ctx, get)
	require.NoError(t, err)
	mode := response.Msg.PrivilegedMode
	require.False(t, mode.Available)
	require.True(t, mode.Active)
	got, err := privilegedSelection(mode.ActiveAssignments)
	require.NoError(t, err)
	require.Equal(t, selected, got, "revoked entries stay selected until expiry")
	response, err = env.viewerService.GetViewer(privilegedModeContext(ctx, time.Now().Add(-time.Minute), selected), get)
	require.NoError(t, err)
	require.Nil(t, response.Msg.PrivilegedMode.ActiveAssignments)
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
	group := core.RoleAssignmentScope{GroupID: groupID}
	local := core.RoleAssignmentScope{RoomID: room.Id}
	for _, key := range []core.RoleAssignmentScope{group, local} {
		require.NoError(t, env.core.ChangeRoleAssignment(env.ctx, owner.Id, core.RoleAssignmentMember{UserID: env.viewer.Id, RoleAssignment: core.RoleAssignment{RoleName: core.RoleOwner, Scope: key}}, false))
	}
	require.NoError(t, env.core.ChangeRoleAssignment(env.ctx, owner.Id, core.RoleAssignmentMember{UserID: owner.Id, RoleAssignment: core.RoleAssignment{RoleName: core.RoleModerator, Scope: local}}, false))
	session, err := env.core.CreateBearerSessionWithSource(env.ctx, env.viewer.Id, "password_login")
	require.NoError(t, err)
	ctx := withBearerCredential(env.ctx, env.viewer, session.AccessToken)
	viewer, err := env.viewerService.GetViewer(ctx, connect.NewRequest(&apiv1.GetViewerRequest{}))
	require.NoError(t, err)
	require.False(t, viewer.Msg.PrivilegedMode.Available)
	require.True(t, viewer.Msg.PrivilegedMode.RoleSelection.HasProtectedScopedAssignments)

	request := connect.NewRequest(&apiv1.ListPrivilegedAssignmentsRequest{})
	_, err = env.viewerService.ListPrivilegedAssignments(withCaller(ctx, owner), request)
	requireConnectCode(t, err, connect.CodeUnauthenticated)
	_, err = env.viewerService.ListPrivilegedAssignments(withCaller(env.ctx, env.viewer), request)
	requireConnectCode(t, err, connect.CodeUnauthenticated)
	bot := authctx.WithCredential(ctx, authctx.RuntimeCredential{Kind: authctx.RuntimeCredentialKindBotAPIKey, UserID: env.viewer.Id, Handle: "fixture"})
	_, err = env.viewerService.ListPrivilegedAssignments(bot, request)
	requireConnectCode(t, err, connect.CodeFailedPrecondition)
	for i, key := range []core.RoleAssignmentScope{local, group} {
		request.Msg.Page = &apiv1.PageRequest{Limit: 1, Offset: int32(i)}
		page, err := env.viewerService.ListPrivilegedAssignments(ctx, request)
		require.NoError(t, err)
		require.EqualValues(t, 2, page.Msg.Page.TotalCount)
		require.Equal(t, i == 0, page.Msg.Page.HasMore)
		require.Len(t, page.Msg.Assignments, 1)
		require.Equal(t, core.RoleOwner, page.Msg.Assignments[0].RoleName)
		require.True(t, proto.Equal(apiRoleAssignmentScope(key), page.Msg.Assignments[0].Scope))
	}

	selection := []*apiv1.RoleAssignment{
		{RoleName: core.RoleModerator, Scope: apiRoleAssignmentScope(local)},
	}
	activate := connect.NewRequest(&apiv1.ActivatePrivilegedRolesRequest{Assignments: selection})
	_, err = env.viewerService.ActivatePrivilegedRoles(env.ctx, activate)
	requireConnectCode(t, err, connect.CodeUnauthenticated)
	_, err = env.viewerService.ActivatePrivilegedRoles(bot, activate)
	requireConnectCode(t, err, connect.CodeFailedPrecondition)
	_, err = env.viewerService.ActivatePrivilegedRoles(ctx, activate)
	requireConnectCode(t, err, connect.CodePermissionDenied)
	selection[0].RoleName = core.RoleOwner
	activate.Msg.RoleNames = []string{core.RoleOwner}
	_, err = env.viewerService.ActivatePrivilegedRoles(ctx, activate)
	requireConnectCode(t, err, connect.CodeInvalidArgument)
	activate.Msg.RoleNames = nil
	active, err := env.viewerService.ActivatePrivilegedRoles(ctx, activate)
	require.NoError(t, err)
	require.True(t, proto.Equal(selection[0], active.Msg.PrivilegedMode.ActiveAssignments[0]))
	require.False(t, apiCapabilityGranted(active.Msg.Capabilities.Grants, viewerCapabilityAdminViewSystem))
	validated, err := env.core.ValidatePublicBearerCredential(env.ctx, session.AccessToken)
	require.NoError(t, err)
	require.Equal(t, readmodel.PrivilegedSelection{
		{RoleName: core.RoleOwner, Scope: local},
	}, validated.PrivilegedSelection)
}

func TestLocalRoleDirectoryViewerGrants(t *testing.T) {
	env := newConnectAPITestEnv(t)
	owner, err := env.core.CreateUser(env.ctx, core.SystemActorID, "directory-delegate", "Delegate", "password123")
	require.NoError(t, err)
	require.NoError(t, env.core.AssignOwnerRole(env.ctx, owner.Id))
	groupID := env.defaultRoomGroupID(t)
	room, err := env.core.CreateRoom(env.ctx, core.SystemActorID, core.KindChannel, groupID, "delegated", "")
	require.NoError(t, err)
	group := core.RoleAssignmentScope{GroupID: groupID}
	local := core.RoleAssignmentScope{RoomID: room.Id}
	for _, key := range []core.RoleAssignmentScope{group, local} {
		require.NoError(t, env.core.ChangeRoleAssignment(env.ctx, owner.Id, core.RoleAssignmentMember{UserID: env.viewer.Id, RoleAssignment: core.RoleAssignment{RoleName: core.RoleOwner, Scope: key}}, false))
	}

	check := func(target core.RoleAssignmentScope, groupGrant, roomGrant bool) {
		t.Helper()
		ctx := withBearerCredential(env.ctx, env.viewer, "directory")
		if target != (core.RoleAssignmentScope{}) {
			ctx = privilegedModeContext(ctx, time.Now().Add(time.Minute), readmodel.PrivilegedSelection{
				{RoleName: core.RoleOwner, Scope: target},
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
	check(core.RoleAssignmentScope{}, false, false)
	check(local, false, true)
	check(group, true, true)
	require.NoError(t, env.core.ChangeRoleAssignment(env.ctx, owner.Id, core.RoleAssignmentMember{UserID: env.viewer.Id, RoleAssignment: core.RoleAssignment{RoleName: core.RoleOwner, Scope: local}}, true))
	check(local, false, false)
	check(group, true, true)
}

func TestPrivilegedRoleServerAndScopedKeys(t *testing.T) {
	env := newConnectAPITestEnv(t)
	user := env.viewer.Id
	require.NoError(t, env.core.AssignOwnerRole(env.ctx, user))
	group := core.RoleAssignmentScope{GroupID: env.defaultRoomGroupID(t)}
	require.NoError(t, env.core.ChangeRoleAssignment(env.ctx, user, core.RoleAssignmentMember{UserID: user, RoleAssignment: core.RoleAssignment{RoleName: core.RoleOwner, Scope: group}}, false))
	session, err := env.core.CreateBearerSessionWithSource(env.ctx, user, "password_login")
	require.NoError(t, err)
	ctx := withBearerCredential(env.ctx, env.viewer, session.AccessToken)
	page, err := env.viewerService.ListPrivilegedAssignments(ctx, connect.NewRequest(&apiv1.ListPrivilegedAssignmentsRequest{}))
	require.NoError(t, err)
	require.Len(t, page.Msg.Assignments, 2)
	require.Nil(t, page.Msg.Assignments[0].Scope)
	require.True(t, proto.Equal(apiRoleAssignmentScope(group), page.Msg.Assignments[1].Scope))
	activate := func(req *apiv1.ActivatePrivilegedRolesRequest) *apiv1.PrivilegedModeState {
		t.Helper()
		result, err := env.viewerService.ActivatePrivilegedRoles(ctx, connect.NewRequest(req))
		require.NoError(t, err)
		return result.Msg.PrivilegedMode
	}
	first := activate(&apiv1.ActivatePrivilegedRolesRequest{Assignments: page.Msg.Assignments[:1]})
	retry := activate(&apiv1.ActivatePrivilegedRolesRequest{RoleNames: []string{core.RoleOwner}})
	require.True(t, proto.Equal(first.ExpiresAt, retry.ExpiresAt))
	_, err = env.viewerService.DeactivatePrivilegedMode(ctx, connect.NewRequest(&apiv1.DeactivatePrivilegedModeRequest{}))
	require.NoError(t, err)
	mixed := activate(&apiv1.ActivatePrivilegedRolesRequest{Assignments: page.Msg.Assignments})
	require.Len(t, mixed.ActiveAssignments, 2)
	for i, a := range page.Msg.Assignments {
		require.True(t, proto.Equal(a, mixed.ActiveAssignments[i]))
	}
}
