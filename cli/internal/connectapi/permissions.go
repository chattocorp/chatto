package connectapi

import (
	"context"
	"strings"

	"connectrpc.com/connect"
	"github.com/chattocorp/chatto/cli/internal/core"
	adminv1 "github.com/chattocorp/chatto/cli/internal/pb/chatto/admin/v1"
	apiv1 "github.com/chattocorp/chatto/cli/internal/pb/chatto/api/v1"
)

type permissionService struct {
	api *API
}

func (s *permissionService) GetRolePermissionTierMatrix(ctx context.Context, req *connect.Request[adminv1.GetRolePermissionTierMatrixRequest]) (*connect.Response[adminv1.GetRolePermissionTierMatrixResponse], error) {
	caller, err := requireCaller(ctx)
	if err != nil {
		return nil, err
	}
	if scope := req.Msg.GetScope(); scope.GetKind() == adminv1.PermissionScopeKind_PERMISSION_SCOPE_KIND_DM {
		if scope.GetId() != "" {
			return nil, invalidArgument("direct-message scope id must be empty")
		}
		matrix, err := s.api.core.GetRolePermissionDMTierMatrix(ctx, caller.UserID)
		if err != nil {
			return nil, err
		}
		return connect.NewResponse(&adminv1.GetRolePermissionTierMatrixResponse{Matrix: apiTierRoles(matrix)}), nil
	}
	roomID, groupID, err := permissionScopeIDs(req.Msg.GetScope())
	if err != nil {
		return nil, err
	}
	matrix, err := s.api.core.GetRolePermissionTierMatrix(ctx, caller.UserID, roomID, groupID)
	if err != nil {
		return nil, err
	}
	return connect.NewResponse(&adminv1.GetRolePermissionTierMatrixResponse{Matrix: apiTierRoles(matrix)}), nil
}

func (s *permissionService) GetRolePermissionMatrix(ctx context.Context, req *connect.Request[adminv1.GetRolePermissionMatrixRequest]) (*connect.Response[adminv1.GetRolePermissionMatrixResponse], error) {
	caller, err := requireCaller(ctx)
	if err != nil {
		return nil, err
	}
	query, err := permissionScopeQuery(nil, req.Msg.GetScope())
	if err != nil {
		return nil, err
	}
	query.All = true
	matrix, err := s.api.core.GetRolePermissionMatrixPage(ctx, caller.UserID, req.Msg.GetRoleName(), req.Msg.GetIncludeDirectMessageScope(), query)
	if err != nil {
		return nil, err
	}
	return connect.NewResponse(&adminv1.GetRolePermissionMatrixResponse{Matrix: apiRolePermissionMatrix(matrix)}), nil
}

func (s *permissionService) ListRolePermissionDecisions(ctx context.Context, req *connect.Request[adminv1.ListRolePermissionDecisionsRequest]) (*connect.Response[adminv1.ListRolePermissionDecisionsResponse], error) {
	caller, err := requireCaller(ctx)
	if err != nil {
		return nil, err
	}
	query, err := permissionScopeQuery(req.Msg.GetPage(), req.Msg.GetScope())
	if err != nil {
		return nil, err
	}
	matrix, err := s.api.core.GetRolePermissionMatrixPage(ctx, caller.UserID, req.Msg.GetRoleName(), req.Msg.GetIncludeDirectMessageScope(), query)
	if err != nil {
		return nil, err
	}
	return connect.NewResponse(&adminv1.ListRolePermissionDecisionsResponse{
		RoleName:  matrix.RoleName,
		Decisions: apiPermissionDecisionEntries(matrix.Scopes, matrix.Cells),
		Page:      apiPermissionScopePage(matrix.Page),
		Scopes:    apiPermissionScopes(matrix.Scopes),
	}), nil
}

func (s *permissionService) GetUserPermissionMatrix(ctx context.Context, req *connect.Request[adminv1.GetUserPermissionMatrixRequest]) (*connect.Response[adminv1.GetUserPermissionMatrixResponse], error) {
	caller, err := requireCaller(ctx)
	if err != nil {
		return nil, err
	}
	query, err := permissionScopeQuery(nil, req.Msg.GetScope())
	if err != nil {
		return nil, err
	}
	query.All = true
	matrix, err := s.api.core.GetUserPermissionMatrixPage(ctx, caller.UserID, req.Msg.GetUserId(), req.Msg.GetIncludeDirectMessageScope(), query)
	if err != nil {
		return nil, err
	}
	return connect.NewResponse(&adminv1.GetUserPermissionMatrixResponse{Matrix: apiUserPermissionMatrix(matrix)}), nil
}

func (s *permissionService) ListUserPermissionDecisions(ctx context.Context, req *connect.Request[adminv1.ListUserPermissionDecisionsRequest]) (*connect.Response[adminv1.ListUserPermissionDecisionsResponse], error) {
	caller, err := requireCaller(ctx)
	if err != nil {
		return nil, err
	}
	query, err := permissionScopeQuery(req.Msg.GetPage(), req.Msg.GetScope())
	if err != nil {
		return nil, err
	}
	matrix, err := s.api.core.GetUserPermissionMatrixPage(ctx, caller.UserID, req.Msg.GetUserId(), req.Msg.GetIncludeDirectMessageScope(), query)
	if err != nil {
		return nil, err
	}
	return connect.NewResponse(&adminv1.ListUserPermissionDecisionsResponse{
		UserId:    matrix.UserID,
		Decisions: apiPermissionDecisionEntries(matrix.Scopes, matrix.Cells),
		Page:      apiPermissionScopePage(matrix.Page),
		Scopes:    apiPermissionScopes(matrix.Scopes),
	}), nil
}

func (s *permissionService) ExplainPermissions(ctx context.Context, req *connect.Request[adminv1.ExplainPermissionsRequest]) (*connect.Response[adminv1.ExplainPermissionsResponse], error) {
	caller, err := requireCaller(ctx)
	if err != nil {
		return nil, err
	}
	if req.Msg.AssignmentScope != nil {
		if req.Msg.Scope != nil || req.Msg.RoomId != "" {
			return nil, core.ErrInvalidArgument
		}
		key, err := roleAssignmentTarget(req.Msg.AssignmentScope)
		if err != nil {
			return nil, err
		}
		explanations, sources, err := s.api.core.ExplainLocalPermissions(ctx, caller.UserID, req.Msg.UserId, key)
		if err != nil {
			return nil, err
		}
		out := &adminv1.ExplainPermissionsResponse{Explanations: apiPermissionExplanations(explanations), AssignmentScope: apiRoleAssignmentTarget(key)}
		for _, a := range sources {
			if a.AssignedOnServer {
				out.Assignments = append(out.Assignments, &apiv1.RoleAssignment{RoleName: a.RoleName})
			}
			for _, target := range a.LocalTargets {
				out.Assignments = append(out.Assignments, &apiv1.RoleAssignment{RoleName: a.RoleName, Scope: apiRoleAssignmentTarget(target)})
			}
		}
		return connect.NewResponse(out), nil
	}
	target, err := explanationTarget(req.Msg)
	if err != nil {
		return nil, err
	}
	explanations, err := s.api.core.ExplainPermissionsAtScope(ctx, caller.UserID, req.Msg.GetUserId(), target)
	if err != nil {
		return nil, err
	}
	return connect.NewResponse(&adminv1.ExplainPermissionsResponse{Explanations: apiPermissionExplanations(explanations)}), nil
}

func (s *permissionService) SetRolePermission(ctx context.Context, req *connect.Request[adminv1.SetRolePermissionRequest]) (*connect.Response[adminv1.SetRolePermissionResponse], error) {
	caller, err := requireCaller(ctx)
	if err != nil {
		return nil, err
	}
	state, err := corePermissionState(req.Msg.GetDecision())
	if err != nil {
		return nil, err
	}
	scope, err := corePermissionTargetScope(req.Msg.GetScope())
	if err != nil {
		return nil, err
	}
	if err := s.api.core.SetRolePermissionState(ctx, caller.UserID, req.Msg.GetRoleName(), scope, core.Permission(req.Msg.GetPermission()), state); err != nil {
		return nil, err
	}
	return connect.NewResponse(&adminv1.SetRolePermissionResponse{
		Decision: apiPermissionDecisionUpdate(scope, core.Permission(req.Msg.GetPermission()), req.Msg.GetDecision()),
	}), nil
}

func (s *permissionService) SetUserPermission(ctx context.Context, req *connect.Request[adminv1.SetUserPermissionRequest]) (*connect.Response[adminv1.SetUserPermissionResponse], error) {
	caller, err := requireCaller(ctx)
	if err != nil {
		return nil, err
	}
	state, err := corePermissionState(req.Msg.GetDecision())
	if err != nil {
		return nil, err
	}
	scope, err := corePermissionTargetScope(req.Msg.GetScope())
	if err != nil {
		return nil, err
	}
	if err := s.api.core.SetUserPermissionState(ctx, caller.UserID, req.Msg.GetUserId(), scope, core.Permission(req.Msg.GetPermission()), state); err != nil {
		return nil, err
	}
	return connect.NewResponse(&adminv1.SetUserPermissionResponse{
		Decision: apiPermissionDecisionUpdate(scope, core.Permission(req.Msg.GetPermission()), req.Msg.GetDecision()),
	}), nil
}

func apiPermissionExplanations(explanations []core.PermissionExplanation) []*adminv1.PermissionExplanation {
	out := make([]*adminv1.PermissionExplanation, 0, len(explanations))
	for i := range explanations {
		out = append(out, apiPermissionExplanation(explanations[i]))
	}
	return out
}

func apiPermissionExplanation(explanation core.PermissionExplanation) *adminv1.PermissionExplanation {
	out := &adminv1.PermissionExplanation{
		Permission:           string(explanation.Permission),
		IncludedByPermission: string(explanation.IncludedBy),
		State:                apiPermissionExplanationDecision(explanation.State),
		DecidedAt:            apiPermissionDecisionLevel(explanation.DecidedAt, explanation.DecidedByRole),
		DecidedByRole:        explanation.DecidedByRole,
		Trace:                make([]*adminv1.PermissionTraceEntry, 0, len(explanation.Trace)),
	}
	for i, entry := range winningTraceFirst(explanation) {
		out.Trace = append(out.Trace, &adminv1.PermissionTraceEntry{
			Level:    apiPermissionDecisionLevel(entry.Level, entry.RoleName),
			RoleName: entry.RoleName,
			Decision: apiPermissionExplanationDecision(entry.Decision),
			Applied:  i == 0 && traceEntryWins(explanation, entry),
		})
	}
	return out
}

func winningTraceFirst(explanation core.PermissionExplanation) []core.TraceEntry {
	trace := append([]core.TraceEntry(nil), explanation.Trace...)
	winningIndex := -1
	for i, entry := range trace {
		if traceEntryWins(explanation, entry) {
			winningIndex = i
			break
		}
	}
	if winningIndex <= 0 {
		return trace
	}
	winning := trace[winningIndex]
	copy(trace[1:winningIndex+1], trace[:winningIndex])
	trace[0] = winning
	return trace
}

func traceEntryWins(explanation core.PermissionExplanation, entry core.TraceEntry) bool {
	return entry.Level == explanation.DecidedAt &&
		entry.RoleName == explanation.DecidedByRole &&
		entry.Decision == explanation.State
}

func apiPermissionExplanationDecision(decision core.DecisionKind) adminv1.PermissionDecision {
	switch decision {
	case core.DecisionAllow:
		return adminv1.PermissionDecision_PERMISSION_DECISION_ALLOW
	case core.DecisionDeny:
		return adminv1.PermissionDecision_PERMISSION_DECISION_DENY
	default:
		return adminv1.PermissionDecision_PERMISSION_DECISION_NONE
	}
}

func apiPermissionDecisionLevel(level core.PermissionLevel, subject string) adminv1.PermissionDecisionLevel {
	// A local owner override has an assignment target but no matrix cell.
	if subject == core.RoleOwner && level != core.LevelServer {
		return adminv1.PermissionDecisionLevel_PERMISSION_DECISION_LEVEL_UNSPECIFIED
	}
	switch level {
	case core.LevelServer:
		return adminv1.PermissionDecisionLevel_PERMISSION_DECISION_LEVEL_SERVER
	case core.LevelGroup:
		return adminv1.PermissionDecisionLevel_PERMISSION_DECISION_LEVEL_GROUP
	case core.LevelRoom:
		return adminv1.PermissionDecisionLevel_PERMISSION_DECISION_LEVEL_ROOM
	case core.LevelDM:
		return adminv1.PermissionDecisionLevel_PERMISSION_DECISION_LEVEL_DM
	default:
		return adminv1.PermissionDecisionLevel_PERMISSION_DECISION_LEVEL_UNSPECIFIED
	}
}

func apiTierRoles(matrix *core.TierRoles) *adminv1.TierRoles {
	if matrix == nil {
		return nil
	}
	out := &adminv1.TierRoles{
		ApplicablePermissions: append([]string(nil), matrix.ApplicablePermissions...),
		Roles:                 make([]*adminv1.TierRole, 0, len(matrix.Roles)),
	}
	for _, role := range matrix.Roles {
		out.Roles = append(out.Roles, &adminv1.TierRole{
			Override:         apiTierPermissions(role.Override),
			InheritedAllows:  append([]string(nil), role.InheritedAllows...),
			InheritedDenials: append([]string(nil), role.InheritedDenials...),
			Role: &apiv1.Role{
				Name:               role.RoleName,
				DisplayName:        role.DisplayName,
				Description:        role.Description,
				IsSystem:           role.IsSystem,
				Position:           role.Position,
				Pingable:           role.Pingable,
				RequiresShieldMode: role.RequiresShieldMode,
			},
		})
	}
	return out
}

func apiTierPermissions(perms core.TierPermissions) *adminv1.TierPermissions {
	return &adminv1.TierPermissions{
		Permissions:       append([]string(nil), perms.Permissions...),
		PermissionDenials: append([]string(nil), perms.PermissionDenials...),
	}
}

func apiRolePermissionMatrix(matrix *core.RolePermissionMatrix) *adminv1.RolePermissionMatrix {
	if matrix == nil {
		return nil
	}
	return &adminv1.RolePermissionMatrix{
		RoleName:              matrix.RoleName,
		ApplicablePermissions: append([]string(nil), matrix.ApplicablePermissions...),
		Scopes:                apiPermissionMatrixScopes(matrix.Scopes),
		Cells:                 apiPermissionMatrixCells(matrix.Cells),
	}
}

func apiUserPermissionMatrix(matrix *core.UserPermissionMatrix) *adminv1.UserPermissionMatrix {
	if matrix == nil {
		return nil
	}
	return &adminv1.UserPermissionMatrix{
		UserId:                matrix.UserID,
		ApplicablePermissions: append([]string(nil), matrix.ApplicablePermissions...),
		Scopes:                apiPermissionMatrixScopes(matrix.Scopes),
		Cells:                 apiPermissionMatrixCells(matrix.Cells),
	}
}

func apiPermissionDecisionEntries(scopes []core.PermissionMatrixScope, cells []core.PermissionMatrixCell) []*adminv1.ScopedPermissionDecision {
	scopesByID := make(map[string]core.PermissionMatrixScope, len(scopes))
	for _, scope := range scopes {
		scopesByID[scope.ID] = scope
	}
	out := make([]*adminv1.ScopedPermissionDecision, 0, len(cells))
	for _, cell := range cells {
		scope, ok := scopesByID[cell.ScopeID]
		if !ok {
			continue
		}
		out = append(out, &adminv1.ScopedPermissionDecision{
			Permission: cell.Permission,
			Scope:      apiPermissionEntryScope(scope),
			Override:   apiPermissionDecision(cell.Override),
			Effective:  apiPermissionDecision(cell.Effective),
		})
	}
	return out
}

func apiPermissionDecisionUpdate(scope core.PermissionTargetScope, permission core.Permission, decision adminv1.PermissionDecision) *adminv1.PermissionDecisionUpdate {
	return &adminv1.PermissionDecisionUpdate{
		Permission: string(permission),
		Scope:      apiPermissionTargetScope(scope),
		Decision:   decision,
	}
}

func apiPermissionTargetScope(scope core.PermissionTargetScope) *adminv1.PermissionScope {
	switch scope.Kind {
	case core.MatrixScopeGroup:
		return &adminv1.PermissionScope{
			Kind: adminv1.PermissionScopeKind_PERMISSION_SCOPE_KIND_GROUP,
			Id:   scope.ID,
		}
	case core.MatrixScopeRoom:
		return &adminv1.PermissionScope{
			Kind: adminv1.PermissionScopeKind_PERMISSION_SCOPE_KIND_ROOM,
			Id:   scope.ID,
		}
	case core.MatrixScopeDM:
		return &adminv1.PermissionScope{Kind: adminv1.PermissionScopeKind_PERMISSION_SCOPE_KIND_DM}
	default:
		return &adminv1.PermissionScope{
			Kind: adminv1.PermissionScopeKind_PERMISSION_SCOPE_KIND_SERVER,
		}
	}
}

func apiPermissionEntryScope(scope core.PermissionMatrixScope) *adminv1.PermissionScope {
	switch scope.Kind {
	case core.MatrixScopeGroup:
		return &adminv1.PermissionScope{
			Kind: adminv1.PermissionScopeKind_PERMISSION_SCOPE_KIND_GROUP,
			Id:   strings.TrimPrefix(scope.ID, "group:"),
		}
	case core.MatrixScopeRoom:
		return &adminv1.PermissionScope{
			Kind: adminv1.PermissionScopeKind_PERMISSION_SCOPE_KIND_ROOM,
			Id:   strings.TrimPrefix(scope.ID, "room:"),
		}
	case core.MatrixScopeDM:
		return &adminv1.PermissionScope{Kind: adminv1.PermissionScopeKind_PERMISSION_SCOPE_KIND_DM}
	default:
		return &adminv1.PermissionScope{
			Kind: adminv1.PermissionScopeKind_PERMISSION_SCOPE_KIND_SERVER,
		}
	}
}

func apiPermissionMatrixScopes(scopes []core.PermissionMatrixScope) []*adminv1.PermissionMatrixScope {
	out := make([]*adminv1.PermissionMatrixScope, 0, len(scopes))
	for _, scope := range scopes {
		out = append(out, &adminv1.PermissionMatrixScope{
			Id:            scope.ID,
			Label:         scope.Label,
			Kind:          apiPermissionScopeKind(scope.Kind),
			ParentGroupId: scope.ParentGroupID,
		})
	}
	return out
}

func apiPermissionMatrixCells(cells []core.PermissionMatrixCell) []*adminv1.PermissionMatrixCell {
	out := make([]*adminv1.PermissionMatrixCell, 0, len(cells))
	for _, cell := range cells {
		mapped := &adminv1.PermissionMatrixCell{
			Permission:     cell.Permission,
			ScopeId:        cell.ScopeID,
			Override:       apiPermissionDecision(cell.Override),
			Effective:      apiPermissionDecision(cell.Effective),
			AllowPermitted: cell.AllowPermitted,
		}
		out = append(out, mapped)
	}
	return out
}

func apiPermissionScopeKind(kind core.MatrixScopeKind) adminv1.PermissionScopeKind {
	switch kind {
	case core.MatrixScopeGroup:
		return adminv1.PermissionScopeKind_PERMISSION_SCOPE_KIND_GROUP
	case core.MatrixScopeRoom:
		return adminv1.PermissionScopeKind_PERMISSION_SCOPE_KIND_ROOM
	case core.MatrixScopeDM:
		return adminv1.PermissionScopeKind_PERMISSION_SCOPE_KIND_DM
	default:
		return adminv1.PermissionScopeKind_PERMISSION_SCOPE_KIND_SERVER
	}
}

func apiPermissionDecision(decision core.MatrixDecision) adminv1.PermissionDecision {
	switch decision {
	case core.MatrixDecisionAllow:
		return adminv1.PermissionDecision_PERMISSION_DECISION_ALLOW
	case core.MatrixDecisionDeny:
		return adminv1.PermissionDecision_PERMISSION_DECISION_DENY
	default:
		return adminv1.PermissionDecision_PERMISSION_DECISION_NONE
	}
}

func corePermissionState(decision adminv1.PermissionDecision) (core.PermissionState, error) {
	switch decision {
	case adminv1.PermissionDecision_PERMISSION_DECISION_ALLOW:
		return core.PermissionStateAllow, nil
	case adminv1.PermissionDecision_PERMISSION_DECISION_DENY:
		return core.PermissionStateDeny, nil
	case adminv1.PermissionDecision_PERMISSION_DECISION_NONE:
		return core.PermissionStateNone, nil
	default:
		return "", invalidArgument("decision is required")
	}
}

func permissionScopeIDs(scope *adminv1.PermissionScope) (roomID string, groupID string, err error) {
	if scope == nil {
		return "", "", nil
	}
	switch scope.GetKind() {
	case adminv1.PermissionScopeKind_PERMISSION_SCOPE_KIND_UNSPECIFIED:
		if scope.GetId() != "" {
			return "", "", invalidArgument("server scope id must be empty")
		}
		return "", "", nil
	case adminv1.PermissionScopeKind_PERMISSION_SCOPE_KIND_SERVER:
		if scope.GetId() != "" {
			return "", "", invalidArgument("server scope id must be empty")
		}
		return "", "", nil
	case adminv1.PermissionScopeKind_PERMISSION_SCOPE_KIND_GROUP:
		if scope.GetId() == "" {
			return "", "", invalidArgument("group scope id is required")
		}
		return "", scope.GetId(), nil
	case adminv1.PermissionScopeKind_PERMISSION_SCOPE_KIND_ROOM:
		if scope.GetId() == "" {
			return "", "", invalidArgument("room scope id is required")
		}
		return scope.GetId(), "", nil
	case adminv1.PermissionScopeKind_PERMISSION_SCOPE_KIND_DM:
		if scope.GetId() != "" {
			return "", "", invalidArgument("direct-message scope id must be empty")
		}
		return "", "", invalidArgument("direct-message scope is not a channel scope")
	default:
		return "", "", invalidArgument("unsupported permission scope kind")
	}
}

func corePermissionTargetScope(scope *adminv1.PermissionScope) (core.PermissionTargetScope, error) {
	if scope != nil && scope.GetKind() == adminv1.PermissionScopeKind_PERMISSION_SCOPE_KIND_DM {
		if scope.GetId() != "" {
			return core.PermissionTargetScope{}, invalidArgument("direct-message scope id must be empty")
		}
		return core.PermissionTargetScope{Kind: core.MatrixScopeDM}, nil
	}
	roomID, groupID, err := permissionScopeIDs(scope)
	if err != nil {
		return core.PermissionTargetScope{}, err
	}
	switch {
	case roomID != "":
		return core.PermissionTargetScope{Kind: core.MatrixScopeRoom, ID: roomID}, nil
	case groupID != "":
		return core.PermissionTargetScope{Kind: core.MatrixScopeGroup, ID: groupID}, nil
	default:
		return core.PermissionTargetScope{}, nil
	}
}

func explanationTarget(req *adminv1.ExplainPermissionsRequest) (core.PermissionTargetScope, error) {
	if req.GetScope() == nil {
		if req.GetRoomId() == "" {
			return core.PermissionTargetScope{Kind: core.MatrixScopeServer}, nil
		}
		return core.PermissionTargetScope{Kind: core.MatrixScopeRoom, ID: req.GetRoomId()}, nil
	}
	target, err := corePermissionTargetScope(req.GetScope())
	if err != nil {
		return core.PermissionTargetScope{}, err
	}
	if req.GetRoomId() != "" && (target.Kind != core.MatrixScopeRoom || target.ID != req.GetRoomId()) {
		return core.PermissionTargetScope{}, invalidArgument("room_id and scope identify different targets")
	}
	return target, nil
}

// permissionScopeQuery decodes the shared scope-page contract without applying policy.
func permissionScopeQuery(page *apiv1.PageRequest, scope *adminv1.PermissionScope) (core.PermissionScopeQuery, error) {
	query := core.PermissionScopeQuery{Limit: int(page.GetLimit()), Offset: int(page.GetOffset())}
	if scope != nil {
		if scope.GetKind() == adminv1.PermissionScopeKind_PERMISSION_SCOPE_KIND_UNSPECIFIED {
			return query, invalidArgument("explicit scope kind is required")
		}
		target, err := corePermissionTargetScope(scope)
		if err != nil {
			return query, err
		}
		if target.Kind == "" {
			target.Kind = core.MatrixScopeServer
		}
		query.Scope = &target
	}
	return query, nil
}

func apiPermissionScopePage(page core.PermissionScopePage) *apiv1.PageInfo {
	return &apiv1.PageInfo{TotalCount: int64(page.TotalCount), HasMore: page.HasMore}
}

func apiPermissionScopes(scopes []core.PermissionMatrixScope) []*adminv1.PermissionScope {
	out := make([]*adminv1.PermissionScope, 0, len(scopes))
	for _, scope := range scopes {
		out = append(out, apiPermissionEntryScope(scope))
	}
	return out
}
