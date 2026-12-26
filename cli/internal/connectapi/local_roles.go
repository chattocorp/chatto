// SPDX-FileCopyrightText: 2026-present Chatto contributors
// SPDX-License-Identifier: AGPL-3.0-or-later

package connectapi

import (
	"context"

	"connectrpc.com/connect"
	"github.com/chattocorp/chatto/cli/internal/core"
	adminv1 "github.com/chattocorp/chatto/cli/internal/pb/chatto/admin/v1"
	apiv1 "github.com/chattocorp/chatto/cli/internal/pb/chatto/api/v1"
)

func (s *adminUserManagementService) GetUserLocalRoleAssignments(ctx context.Context, req *connect.Request[adminv1.GetUserLocalRoleAssignmentsRequest]) (*connect.Response[adminv1.GetUserLocalRoleAssignmentsResponse], error) {
	if err := requireScopedRoleAssignments(); err != nil {
		return nil, err
	}
	caller, err := requireCaller(ctx)
	if err != nil {
		return nil, err
	}
	target, err := roleAssignmentTarget(req.Msg.Target)
	if err != nil {
		return nil, err
	}
	a, err := s.api.core.GetUserLocalRoleAssignments(ctx, caller.UserID, req.Msg.UserId, target)
	if err != nil {
		return nil, err
	}
	return connect.NewResponse(&adminv1.GetUserLocalRoleAssignmentsResponse{
		Assignments: &adminv1.UserLocalRoleAssignments{
			UserId:              a.UserID,
			Target:              apiRoleAssignmentTarget(a.Target),
			RoleNames:           a.RoleNames,
			AssignableRoleNames: a.AssignableRoleNames,
			RevocableRoleNames:  a.RevocableRoleNames,
		},
	}), nil
}

func localRoleFilter(msg *adminv1.ListLocalRoleAssignmentsRequest) (core.LocalRoleFilter, error) {
	// Ignoring a future filter could turn a narrow query into a broader one.
	if len(msg.ProtoReflect().GetUnknown()) > 0 || msg.UserId != nil && *msg.UserId == "" || msg.RoleName != nil && *msg.RoleName == "" {
		return core.LocalRoleFilter{}, core.ErrInvalidArgument
	}
	filter := core.LocalRoleFilter{UserID: msg.GetUserId(), RoleName: msg.GetRoleName()}
	if msg.Target != nil {
		target, err := roleAssignmentTarget(msg.Target)
		if err != nil {
			return core.LocalRoleFilter{}, err
		}
		filter.Target = &target
	}
	return filter, nil
}

func (s *adminUserManagementService) ListLocalRoleAssignments(ctx context.Context, req *connect.Request[adminv1.ListLocalRoleAssignmentsRequest]) (*connect.Response[adminv1.ListLocalRoleAssignmentsResponse], error) {
	if err := requireScopedRoleAssignments(); err != nil {
		return nil, err
	}
	caller, err := requireCaller(ctx)
	if err != nil {
		return nil, err
	}
	filter, err := localRoleFilter(req.Msg)
	if err != nil {
		return nil, err
	}
	limit, offset := apiPagination(req.Msg.Page, 50, 100)
	members, total, err := s.api.core.ListLocalRoleAssignments(ctx, caller.UserID, filter, limit, offset)
	if err != nil {
		return nil, err
	}
	out := &adminv1.ListLocalRoleAssignmentsResponse{Page: apiPageInfo(total, offset+len(members) < total)}
	for _, member := range members {
		out.Assignments = append(out.Assignments, &adminv1.LocalRoleAssignmentMember{
			UserId: member.UserID,
			Assignment: &apiv1.LocalRoleAssignment{
				RoleName: member.Assignment.RoleName,
				Target:   apiRoleAssignmentTarget(member.Assignment.Target),
			},
		})
	}
	return connect.NewResponse(out), nil
}

func (s *permissionService) ExplainLocalPermissions(ctx context.Context, req *connect.Request[adminv1.ExplainLocalPermissionsRequest]) (*connect.Response[adminv1.ExplainLocalPermissionsResponse], error) {
	if err := requireScopedRoleAssignments(); err != nil {
		return nil, err
	}
	caller, err := requireCaller(ctx)
	if err != nil {
		return nil, err
	}
	target, err := roleAssignmentTarget(req.Msg.Target)
	if err != nil {
		return nil, err
	}
	explanations, assignments, err := s.api.core.ExplainLocalPermissions(ctx, caller.UserID, req.Msg.UserId, target)
	if err != nil {
		return nil, err
	}
	out := &adminv1.ExplainLocalPermissionsResponse{Explanations: apiPermissionExplanations(explanations)}
	for _, source := range assignments {
		row := &adminv1.ExplainedRoleAssignment{RoleName: source.RoleName, AssignedOnServer: source.AssignedOnServer}
		for _, key := range source.LocalTargets {
			row.LocalTargets = append(row.LocalTargets, apiRoleAssignmentTarget(key))
		}
		out.Assignments = append(out.Assignments, row)
	}
	return connect.NewResponse(out), nil
}
