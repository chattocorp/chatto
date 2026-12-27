package core

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
)

// PermissionExplanation captures the full resolution trace for a single
// permission check, including which level/role produced the winning decision.
//
// State is the overall outcome (allow/deny/none). DecidedAt and DecidedByRole
// identify the trace entry that determined State; both are zero-valued if no
// role had an explicit grant or deny.
type PermissionExplanation struct {
	Permission Permission
	// IncludedBy identifies the broader permission whose allow produced State.
	// It is empty when Permission was resolved directly.
	IncludedBy    Permission
	State         DecisionKind
	DecidedAt     PermissionLevel
	DecidedByRole string
	Trace         []TraceEntry
}

// ExplainServerPermission resolves a server-only permission (no room
// context) and returns the full decision trace.
func (r *PermissionResolver) ExplainServerPermission(ctx context.Context, userID string, perm Permission) (PermissionExplanation, error) {
	return r.explainInContentView(ctx, func(readCtx context.Context) (PermissionExplanation, error) {
		return r.explainServerPermission(readCtx, userID, perm)
	})
}

func (r *PermissionResolver) explainServerPermission(ctx context.Context, userID string, perm Permission) (PermissionExplanation, error) {
	exp := PermissionExplanation{Permission: perm, State: DecisionNone}

	if meta, known := GetPermissionMetadata(perm); known && !permissionMetadataHasScope(meta, ScopeServer) {
		return exp, fmt.Errorf("permission %s does not apply at server scope", perm)
	}

	err := r.collectFullTrace(ctx, userID, KindChannel, "", perm, &exp)
	return exp, err
}

func (r *PermissionResolver) explainServerKindPermission(ctx context.Context, userID string, kind RoomKind, perm Permission) (PermissionExplanation, error) {
	exp := PermissionExplanation{Permission: perm, State: DecisionNone}

	if meta, known := GetPermissionMetadata(perm); known {
		if kind != KindDM && !permissionMetadataHasScope(meta, ScopeServer) {
			return exp, fmt.Errorf("permission %s does not apply at server scope", perm)
		}
	}

	err := r.collectFullTrace(ctx, userID, kind, "", perm, &exp)
	return exp, err
}

// ExplainRoomPermission resolves a permission with a room context and returns
// the full decision trace.
func (r *PermissionResolver) ExplainRoomPermission(ctx context.Context, userID string, kind RoomKind, roomID string, perm Permission) (PermissionExplanation, error) {
	return r.explainInContentView(ctx, func(readCtx context.Context) (PermissionExplanation, error) {
		return r.explainRoomPermission(readCtx, userID, kind, roomID, perm)
	})
}

func (r *PermissionResolver) explainRoomPermission(ctx context.Context, userID string, kind RoomKind, roomID string, perm Permission) (PermissionExplanation, error) {
	exp := PermissionExplanation{Permission: perm, State: DecisionNone}

	if !PermissionAppliesAtScope(perm, ScopeRoom) && !PermissionAppliesAtScope(perm, ScopeDM) && !PermissionAppliesAtScope(perm, ScopeServer) {
		return exp, fmt.Errorf("permission %s does not apply at room scope", perm)
	}

	err := r.collectFullTrace(ctx, userID, kind, roomID, perm, &exp)
	return exp, err
}

// collectFullTrace uses the same ancestry and winning decision as Resolve.
func (r *PermissionResolver) collectFullTrace(ctx context.Context, userID string, kind RoomKind, roomID string, perm Permission, exp *PermissionExplanation) error {
	if _, known := GetPermissionMetadata(perm); !known {
		return nil
	}
	target, err := r.target(ctx, kind, roomID, "")
	if err != nil {
		return err
	}
	r.explainTarget(ctx, userID, target, perm, exp)
	return nil
}

func (r *PermissionResolver) explainTarget(ctx context.Context, userID string, target permissionTarget, perm Permission, exp *PermissionExplanation) {
	if isBot, owner, exists := r.users.isBotAndOwner(userID); exists && isBot {
		r.resolveBot(ctx, userID, owner, target, perm, exp)
	} else {
		exp.applyResult(r.resolveHuman(ctx, userID, target, perm))
	}
}

func (exp *PermissionExplanation) applyResult(result permissionResult) {
	exp.State = result.state
	exp.IncludedBy = result.includedBy
	exp.DecidedAt = result.winner.Level
	exp.DecidedByRole = result.winner.RoleName
	decisions := result.decisions
	if result.winner.RoleName == "@privileged-mode" || result.winner.RoleName == "@dm-policy" || result.winner.RoleName == RoleOwner && result.state == DecisionAllow {
		exp.Trace = append(exp.Trace, result.winner)
	}
	exp.Trace = append(exp.Trace, decisions.named...)
	exp.Trace = append(exp.Trace, decisions.gated...)
	if decisions.everyone != nil {
		exp.Trace = append(exp.Trace, *decisions.everyone)
	}
}

// ExplainAllPermissions returns explanations for every permission applicable at
// the given scope:
//   - userID only → server-scoped permissions
//   - userID + KindDM → direct-message permissions with Server inheritance
//   - userID + kind + roomID → room-scoped permissions
//
// roomID without kind is invalid and returns an error.
func (r *PermissionResolver) ExplainAllPermissions(ctx context.Context, userID string, kind RoomKind, roomID string) ([]PermissionExplanation, error) {
	if r.view == nil {
		return r.explainAllPermissions(ctx, userID, kind, roomID)
	}
	var explanations []PermissionExplanation
	err := r.view.ReadContext(ctx, func(readCtx context.Context, _ uint64) error {
		var explainErr error
		explanations, explainErr = r.explainAllPermissions(readCtx, userID, kind, roomID)
		return explainErr
	})
	return explanations, err
}

func (r *PermissionResolver) explainAllPermissions(ctx context.Context, userID string, kind RoomKind, roomID string) ([]PermissionExplanation, error) {
	if roomID != "" && kind == "" {
		return nil, fmt.Errorf("roomID requires kind")
	}

	scope := ScopeServer
	if kind == KindDM {
		scope = ScopeDM
	} else if roomID != "" {
		scope = ScopeRoom
	}

	metas := PermissionsForScope(scope)
	results := make([]PermissionExplanation, 0, len(metas))
	for _, meta := range metas {
		var (
			exp PermissionExplanation
			err error
		)
		switch {
		case roomID != "":
			exp, err = r.explainRoomPermission(ctx, userID, kind, roomID, meta.Permission)
		case kind != "":
			exp, err = r.explainServerKindPermission(ctx, userID, kind, meta.Permission)
		default:
			exp, err = r.explainServerPermission(ctx, userID, meta.Permission)
		}
		if err != nil {
			return nil, fmt.Errorf("explain %s: %w", meta.Permission, err)
		}
		results = append(results, exp)
	}

	return results, nil
}

func (r *PermissionResolver) explainInContentView(ctx context.Context, explain func(context.Context) (PermissionExplanation, error)) (PermissionExplanation, error) {
	if r.view == nil {
		return explain(ctx)
	}
	var explanation PermissionExplanation
	err := r.view.ReadContext(ctx, func(readCtx context.Context, _ uint64) error {
		var explainErr error
		explanation, explainErr = explain(readCtx)
		return explainErr
	})
	return explanation, err
}

// applyDMApplicabilityDeny explains why a permission that is outside the
// direct-message scope is denied. The synthetic trace entry shows that the DM
// applicability rule, and not an RBAC decision, produced the result.
func (exp *PermissionExplanation) applyDMApplicabilityDeny(level PermissionLevel) {
	exp.State = DecisionDeny
	exp.DecidedAt = level
	exp.DecidedByRole = "@dm-policy"
	exp.Trace = []TraceEntry{{
		Level:    level,
		RoleName: "@dm-policy",
		Decision: DecisionDeny,
	}}
}

func (exp *PermissionExplanation) applyBotPolicyDeny(roomID, marker string) {
	level := LevelServer
	if roomID != "" {
		level = LevelRoom
	}
	exp.State = DecisionDeny
	exp.DecidedAt = level
	exp.DecidedByRole = marker
	exp.Trace = []TraceEntry{{
		Level:    level,
		RoleName: marker,
		Decision: DecisionDeny,
	}}
}

// ExplainedRoleAssignment lists every source of one covering role, independent
// of the nearest decision that the resolver chooses for each permission.
type ExplainedRoleAssignment struct {
	RoleName         string
	AssignedOnServer bool
	LocalTargets     []RoleAssignmentTarget
}

// ExplainLocalPermissions inspects another user's decisions and the assignments
// that cover the target. For bots, only the human owner has assignments.
func (c *ChattoCore) ExplainLocalPermissions(ctx context.Context, actor, userID string, key RoleAssignmentTarget) ([]PermissionExplanation, []ExplainedRoleAssignment, error) {
	var explanations []PermissionExplanation
	var assignments []ExplainedRoleAssignment
	err := c.readLocalRoles(ctx, func(ctx context.Context, _ uint64) error {
		if err := c.requirePermissionInspector(ctx, actor, userID); err != nil {
			return err
		}
		target, err := c.assignmentTarget(ctx, key, false)
		if errors.Is(err, ErrNotFound) || errors.Is(err, ErrRoomGroupNotFound) {
			return ErrPermissionDenied
		}
		if err != nil {
			return err
		}
		subject := userID
		if bot, owner, exists := c.userModel.isBotAndOwner(userID); !exists {
			return ErrNotFound
		} else if bot {
			subject = owner
		}
		assignments = c.rbacModel.rbac.Projection().explainedAssignments(subject, target)
		scope := ScopeGroup
		if target.roomID != "" {
			scope = ScopeRoom
		}
		for _, meta := range allPermissions {
			if !permissionMetadataHasScope(meta, scope) || target.threadRootEventID != "" && !threadPermission(meta.Permission) {
				continue
			}
			exp := PermissionExplanation{Permission: meta.Permission, State: DecisionNone}
			c.PermResolver().explainTarget(ctx, userID, target, meta.Permission, &exp)
			explanations = append(explanations, exp)
		}
		return nil
	})
	return explanations, assignments, err
}

func (p *RBACProjection) explainedAssignments(userID string, t permissionTarget) []ExplainedRoleAssignment {
	var roles []ExplainedRoleAssignment
	index := make(map[string]int)
	add := func(names []string, key RoleAssignmentTarget) {
		for _, name := range names {
			if name == RoleEveryone {
				continue
			}
			i, ok := index[name]
			if !ok {
				i = len(roles)
				index[name] = i
				roles = append(roles, ExplainedRoleAssignment{RoleName: name})
			}
			if key == (RoleAssignmentTarget{}) {
				roles[i].AssignedOnServer = true
			} else {
				roles[i].LocalTargets = append(roles[i].LocalTargets, key)
			}
		}
	}
	add(p.GetUserRoles(userID), RoleAssignmentTarget{})
	group := RoleAssignmentTarget{GroupID: t.groupID}
	add(p.ScopedRoles(userID, group), group)
	if t.roomID != "" {
		room := RoleAssignmentTarget{RoomID: t.roomID}
		add(p.ScopedRoles(userID, room), room)
		if t.threadRootEventID != "" {
			thread := RoleAssignmentTarget{RoomID: t.roomID, ThreadRootEventID: t.threadRootEventID}
			add(p.ScopedRoles(userID, thread), thread)
		}
	}
	slices.SortFunc(roles, func(a, b ExplainedRoleAssignment) int { return strings.Compare(a.RoleName, b.RoleName) })
	return roles
}
