// SPDX-FileCopyrightText: 2026-present Chatto contributors
// SPDX-License-Identifier: AGPL-3.0-or-later

package connectapi

import (
	"context"
	"errors"

	"connectrpc.com/connect"
	"github.com/chattocorp/chatto/cli/internal/authctx"
	"github.com/chattocorp/chatto/cli/internal/core"
	apiv1 "github.com/chattocorp/chatto/cli/internal/pb/chatto/api/v1"
	"github.com/chattocorp/chatto/cli/internal/readmodel"
)

func requireScopedRoleAssignments() error {
	if !core.ScopedRoleAssignmentsEnabled() {
		return connect.NewError(connect.CodeUnimplemented, errors.New("scoped role assignments are unavailable"))
	}
	return nil
}

func (s *viewerService) ListPrivilegedAssignments(ctx context.Context, req *connect.Request[apiv1.ListPrivilegedAssignmentsRequest]) (*connect.Response[apiv1.ListPrivilegedAssignmentsResponse], error) {
	if err := requireScopedRoleAssignments(); err != nil {
		return nil, err
	}
	caller, err := requireCaller(ctx)
	if err != nil {
		return nil, err
	}
	if credential, ok := authctx.CredentialForContext(ctx); !ok || credential.UserID != caller.UserID {
		return nil, core.ErrNotAuthenticated
	} else if credential.Kind == authctx.RuntimeCredentialKindBotAPIKey {
		return nil, core.ErrHumanAccountRequired
	}
	available := s.api.core.ProtectedAssignments(caller.UserID, true)
	limit, offset := apiPagination(req.Msg.Page, 50, 100)
	items, total, more := apiSlicePage(available.LocalAssignments, limit, offset)
	return connect.NewResponse(&apiv1.ListPrivilegedAssignmentsResponse{Assignments: apiLocalRoleAssignments(items), Page: apiPageInfo(total, more)}), nil
}

func (s *viewerService) ActivatePrivilegedAssignments(ctx context.Context, req *connect.Request[apiv1.ActivatePrivilegedAssignmentsRequest]) (*connect.Response[apiv1.ActivatePrivilegedAssignmentsResponse], error) {
	if err := requireScopedRoleAssignments(); err != nil {
		return nil, err
	}
	selection, err := privilegedSelection(req.Msg.Selection)
	if err != nil {
		return nil, err
	}
	result, err := s.activatePrivilegedRoles(ctx, selection, core.ActivatePrivilegedAssignments)
	if err != nil {
		return nil, err
	}
	return connect.NewResponse(&apiv1.ActivatePrivilegedAssignmentsResponse{PrivilegedMode: result.PrivilegedMode, Capabilities: result.Capabilities, ViewerPermissions: result.ViewerPermissions}), nil
}

func privilegedSelection(msg *apiv1.PrivilegedAssignmentSelection) (readmodel.PrivilegedSelection, error) {
	size := len(msg.GetServerRoleNames()) + len(msg.GetLocalAssignments())
	if size == 0 || size > core.MaxPrivilegedAssignments || len(msg.ProtoReflect().GetUnknown()) > 0 {
		return readmodel.PrivilegedSelection{}, core.ErrInvalidArgument
	}
	result := readmodel.PrivilegedSelection{Roles: msg.ServerRoleNames}
	for _, a := range msg.LocalAssignments {
		target, err := roleAssignmentTarget(a.GetTarget())
		if err != nil || a.GetRoleName() == "" || len(a.ProtoReflect().GetUnknown()) > 0 {
			return readmodel.PrivilegedSelection{}, core.ErrInvalidArgument
		}
		result.LocalAssignments = append(result.LocalAssignments, readmodel.LocalRoleAssignment{RoleName: a.RoleName, Target: target})
	}
	return result, nil
}

// Reject unknown and incomplete targets before conversion. In particular,
// dropping an empty thread root must never turn a thread into a room.
func roleAssignmentTarget(t *apiv1.RoleAssignmentTarget) (core.RoleAssignmentTarget, error) {
	if t != nil && len(t.ProtoReflect().GetUnknown()) == 0 {
		switch {
		case t.GetGroupId() != "":
			return core.RoleAssignmentTarget{GroupID: t.GetGroupId()}, nil
		case t.GetRoomId() != "":
			return core.RoleAssignmentTarget{RoomID: t.GetRoomId()}, nil
		case t.GetThread().GetRoomId() != "" && t.GetThread().GetThreadRootEventId() != "" && len(t.GetThread().ProtoReflect().GetUnknown()) == 0:
			return core.RoleAssignmentTarget{RoomID: t.GetThread().RoomId, ThreadRootEventID: t.GetThread().ThreadRootEventId}, nil
		}
	}
	return core.RoleAssignmentTarget{}, core.ErrInvalidArgument
}

func apiRoleAssignmentTarget(t core.RoleAssignmentTarget) *apiv1.RoleAssignmentTarget {
	target := &apiv1.RoleAssignmentTarget{}
	switch {
	case t.GroupID != "":
		target.Target = &apiv1.RoleAssignmentTarget_GroupId{GroupId: t.GroupID}
	case t.ThreadRootEventID != "":
		target.Target = &apiv1.RoleAssignmentTarget_Thread{Thread: &apiv1.RoleAssignmentThread{RoomId: t.RoomID, ThreadRootEventId: t.ThreadRootEventID}}
	case t.RoomID != "":
		target.Target = &apiv1.RoleAssignmentTarget_RoomId{RoomId: t.RoomID}
	}
	return target
}

func apiLocalRoleAssignments(items []readmodel.LocalRoleAssignment) []*apiv1.LocalRoleAssignment {
	var result []*apiv1.LocalRoleAssignment
	for _, a := range items {
		result = append(result, &apiv1.LocalRoleAssignment{RoleName: a.RoleName, Target: apiRoleAssignmentTarget(a.Target)})
	}
	return result
}
