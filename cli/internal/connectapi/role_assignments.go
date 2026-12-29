// SPDX-FileCopyrightText: 2026-present Chatto contributors
// SPDX-License-Identifier: AGPL-3.0-or-later

package connectapi

import (
	"context"
	"errors"

	"connectrpc.com/connect"
	"github.com/chattocorp/chatto/cli/internal/core"
	adminv1 "github.com/chattocorp/chatto/cli/internal/pb/chatto/admin/v1"
	"github.com/chattocorp/chatto/cli/internal/pb/chatto/admin/v1/adminv1connect"
	apiv1 "github.com/chattocorp/chatto/cli/internal/pb/chatto/api/v1"
	"github.com/chattocorp/chatto/cli/internal/pb/chatto/api/v1/apiv1connect"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"
)

func roleAssignmentFilter(msg *adminv1.ListRoleAssignmentsRequest) (core.RoleAssignmentFilter, error) {
	// Ignoring a future filter could turn a narrow query into a broader one.
	if len(msg.ProtoReflect().GetUnknown()) > 0 || msg.UserId != nil && *msg.UserId == "" || msg.RoleName != nil && *msg.RoleName == "" {
		return core.RoleAssignmentFilter{}, core.ErrInvalidArgument
	}
	filter := core.RoleAssignmentFilter{UserID: msg.GetUserId(), RoleName: msg.GetRoleName(), ScopedOnly: msg.ScopedOnly}
	if msg.Scope != nil {
		target, err := roleAssignmentTarget(msg.Scope)
		if err != nil {
			return core.RoleAssignmentFilter{}, err
		}
		filter.Target = &target
	}
	return filter, nil
}

func (s *adminUserManagementService) ListRoleAssignments(ctx context.Context, req *connect.Request[adminv1.ListRoleAssignmentsRequest]) (*connect.Response[adminv1.ListRoleAssignmentsResponse], error) {
	caller, err := requireCaller(ctx)
	if err != nil {
		return nil, err
	}
	filter, err := roleAssignmentFilter(req.Msg)
	if err != nil {
		return nil, err
	}
	limit, offset := apiPagination(req.Msg.Page, 50, 100)
	members, total, err := s.api.core.ListRoleAssignments(ctx, caller.UserID, filter, limit, offset)
	if err != nil {
		return nil, err
	}
	out := &adminv1.ListRoleAssignmentsResponse{Page: apiPageInfo(total, offset+len(members) < total)}
	for _, member := range members {
		var scope *apiv1.RoleAssignmentScope
		if member.Target != (core.RoleAssignmentTarget{}) {
			scope = apiRoleAssignmentTarget(member.Target)
		}
		out.Assignments = append(out.Assignments, &adminv1.RoleAssignmentMember{
			UserId: member.UserID,
			Assignment: &apiv1.RoleAssignment{
				RoleName: member.RoleName,
				Scope:    scope,
			},
		})
	}
	return connect.NewResponse(out), nil
}

// Connect normally discards unknown JSON fields. Dropping a misspelled
// scope would turn a limited assignment into server authority.
func roleJSONOptions(spec connect.Spec) []connect.HandlerOption {
	switch spec.Procedure {
	case adminv1connect.AdminUserServiceAssignRoleProcedure, adminv1connect.AdminUserServiceRevokeRoleProcedure, adminv1connect.AdminUserServiceListRoleAssignmentsProcedure, apiv1connect.ViewerServiceActivatePrivilegedRolesProcedure:
		return []connect.HandlerOption{connect.WithCodec(roleJSON("json")), connect.WithCodec(roleJSON("json; charset=utf-8"))}
	}
	return nil
}

type roleJSON string

func (c roleJSON) Name() string { return string(c) }
func (roleJSON) Marshal(v any) ([]byte, error) {
	msg, ok := v.(proto.Message)
	if !ok {
		return nil, errors.New("expected a protobuf message")
	}
	return protojson.Marshal(msg)
}
func (roleJSON) Unmarshal(data []byte, v any) error {
	msg, ok := v.(proto.Message)
	if !ok {
		return errors.New("expected a protobuf message")
	}
	return protojson.Unmarshal(data, msg)
}
