package core

import (
	"context"
	"fmt"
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
	if isBot, owner, exists := r.users.isBotAndOwner(userID); exists && isBot {
		r.resolveBot(ctx, userID, owner, target, perm, exp)
	} else {
		exp.applyResult(r.resolveHuman(ctx, userID, target, perm))
	}
	return nil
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
