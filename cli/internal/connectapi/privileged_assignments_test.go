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
	if !core.ScopedRoleAssignmentsEnabled() {
		_, err = env.viewerService.ListPrivilegedAssignments(ctx, connect.NewRequest(&apiv1.ListPrivilegedAssignmentsRequest{}))
		requireConnectCode(t, err, connect.CodeUnimplemented)
		_, err = env.viewerService.ActivatePrivilegedAssignments(ctx, connect.NewRequest(&apiv1.ActivatePrivilegedAssignmentsRequest{Selection: mode.ActiveSelection}))
		requireConnectCode(t, err, connect.CodeUnimplemented)
	}
}
