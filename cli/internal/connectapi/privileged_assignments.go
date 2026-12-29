// SPDX-FileCopyrightText: 2026-present Chatto contributors
// SPDX-License-Identifier: AGPL-3.0-or-later

package connectapi

import (
	"context"

	"connectrpc.com/connect"
	"github.com/chattocorp/chatto/cli/internal/authctx"
	"github.com/chattocorp/chatto/cli/internal/core"
	apiv1 "github.com/chattocorp/chatto/cli/internal/pb/chatto/api/v1"
	"github.com/chattocorp/chatto/cli/internal/readmodel"
)

func (s *viewerService) ListPrivilegedAssignments(ctx context.Context, req *connect.Request[apiv1.ListPrivilegedAssignmentsRequest]) (*connect.Response[apiv1.ListPrivilegedAssignmentsResponse], error) {
	caller, err := requireCaller(ctx)
	if err != nil {
		return nil, err
	}
	if credential, ok := authctx.CredentialForContext(ctx); !ok || credential.UserID != caller.UserID {
		return nil, core.ErrNotAuthenticated
	} else if credential.Kind == authctx.RuntimeCredentialKindBotAPIKey {
		return nil, core.ErrHumanAccountRequired
	}
	available := apiRoleAssignments(s.api.core.ProtectedAssignments(caller.UserID))
	limit, offset := apiPagination(req.Msg.Page, 50, 100)
	items, total, more := apiSlicePage(available, limit, offset)
	return connect.NewResponse(&apiv1.ListPrivilegedAssignmentsResponse{Assignments: items, Page: apiPageInfo(total, more)}), nil
}

func privilegedSelection(items []*apiv1.RoleAssignment) (readmodel.PrivilegedSelection, error) {
	if len(items) == 0 || len(items) > core.MaxPrivilegedAssignments {
		return readmodel.PrivilegedSelection{}, core.ErrInvalidArgument
	}
	var result readmodel.PrivilegedSelection
	for _, a := range items {
		if a.GetRoleName() == "" || len(a.ProtoReflect().GetUnknown()) > 0 {
			return readmodel.PrivilegedSelection{}, core.ErrInvalidArgument
		}
		if a.Scope == nil {
			result.Roles = append(result.Roles, a.RoleName)
			continue
		}
		target, err := roleAssignmentTarget(a.Scope)
		if err != nil {
			return readmodel.PrivilegedSelection{}, err
		}
		result.LocalAssignments = append(result.LocalAssignments, readmodel.LocalRoleAssignment{RoleName: a.RoleName, Target: target})
	}
	return result, nil
}

// Reject unknown and incomplete targets before conversion. In particular,
// dropping an empty thread root must never turn a thread into a room.
func roleAssignmentTarget(t *apiv1.RoleAssignmentScope) (core.RoleAssignmentTarget, error) {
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

func apiRoleAssignmentTarget(t core.RoleAssignmentTarget) *apiv1.RoleAssignmentScope {
	target := &apiv1.RoleAssignmentScope{}
	switch {
	case t.GroupID != "":
		target.Target = &apiv1.RoleAssignmentScope_GroupId{GroupId: t.GroupID}
	case t.ThreadRootEventID != "":
		target.Target = &apiv1.RoleAssignmentScope_Thread{Thread: &apiv1.RoleAssignmentThread{RoomId: t.RoomID, ThreadRootEventId: t.ThreadRootEventID}}
	case t.RoomID != "":
		target.Target = &apiv1.RoleAssignmentScope_RoomId{RoomId: t.RoomID}
	}
	return target
}

func apiRoleAssignments(s readmodel.PrivilegedSelection) []*apiv1.RoleAssignment {
	var result []*apiv1.RoleAssignment
	for _, name := range s.Roles {
		result = append(result, &apiv1.RoleAssignment{RoleName: name})
	}
	for _, a := range s.LocalAssignments {
		result = append(result, &apiv1.RoleAssignment{RoleName: a.RoleName, Scope: apiRoleAssignmentTarget(a.Target)})
	}
	return result
}
