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
	for _, item := range items {
		key, err := roleAssignment(item)
		if err != nil {
			return nil, err
		}
		result = append(result, key)
	}
	return result, nil
}

func roleAssignment(item *apiv1.RoleAssignment) (core.RoleAssignment, error) {
	if item.GetRoleName() == "" || len(item.ProtoReflect().GetUnknown()) > 0 {
		return core.RoleAssignment{}, core.ErrInvalidArgument
	}
	scope, err := roleAssignmentScope(item.Scope)
	return core.RoleAssignment{RoleName: item.RoleName, Scope: scope}, err
}

// Only absence means the server. Never drop an unknown or incomplete scope.
func roleAssignmentScope(t *apiv1.RoleAssignmentScope) (core.RoleAssignmentScope, error) {
	if t == nil {
		return core.RoleAssignmentScope{}, nil
	}
	if len(t.ProtoReflect().GetUnknown()) == 0 {
		switch {
		case t.GetGroupId() != "":
			return core.RoleAssignmentScope{GroupID: t.GetGroupId()}, nil
		case t.GetRoomId() != "":
			return core.RoleAssignmentScope{RoomID: t.GetRoomId()}, nil
		case t.GetThread().GetRoomId() != "" && t.GetThread().GetThreadRootEventId() != "" && len(t.GetThread().ProtoReflect().GetUnknown()) == 0:
			return core.RoleAssignmentScope{RoomID: t.GetThread().RoomId, ThreadRootEventID: t.GetThread().ThreadRootEventId}, nil
		}
	}
	return core.RoleAssignmentScope{}, core.ErrInvalidArgument
}

func apiRoleAssignmentScope(t core.RoleAssignmentScope) *apiv1.RoleAssignmentScope {
	if t == (core.RoleAssignmentScope{}) {
		return nil
	}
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

func apiRoleAssignment(a core.RoleAssignment) *apiv1.RoleAssignment {
	return &apiv1.RoleAssignment{RoleName: a.RoleName, Scope: apiRoleAssignmentScope(a.Scope)}
}

func apiRoleAssignments(keys []core.RoleAssignment) []*apiv1.RoleAssignment {
	var result []*apiv1.RoleAssignment
	for _, key := range keys {
		result = append(result, apiRoleAssignment(key))
	}
	return result
}
