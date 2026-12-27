package core

import (
	"context"
	"fmt"
	"slices"
	"time"

	"github.com/chattocorp/chatto/cli/internal/authctx"
	"github.com/chattocorp/chatto/cli/internal/readmodel"
)

// PermissionResolver handles permission resolution using a deliberately small
// model:
//
//  1. Owners are entitled to every permission in their assignment scope. The
//     override is effective only where privileged mode allows it; otherwise
//     owners resolve through the same rules as everyone else.
//  2. For everyone else, permissions outside the DM scope are denied in DMs.
//  3. The direct user and each covering role contribute their nearest
//     decision (room, then group, then server). Across those decisions, any
//     deny wins; otherwise any allow grants the permission.
//  4. The implicit everyone role supplies the nearest scope baseline. A named
//     allow overrides an everyone deny only at the same or a nearer scope;
//     named denies always win.
//  5. An allow from an explicitly including permission satisfies the requested
//     permission. Denies do not propagate through an inclusion.
//  6. No decision is denied at the API boundary.
//
// This makes everyone a scoped baseline rather than an absolute restriction: a
// room allow can grant access that everyone lacks in that room, while an
// unrelated server-wide role grant cannot bypass a nearer room baseline. A
// deny from another named role (for example suspended) still blocks the action.
// Scope specificity is evaluated independently for each subject, so a room
// decision replaces that subject's group/server decision for the room.
//
// One resolution runs inside one ServerContentView read transaction, so
// account, room, membership, Room Group, and RBAC state come from one applied
// EVT position.
type PermissionResolver struct {
	rooms *RoomModel
	users *UserModel
	rbac  *RBACModel
	view  *ServerContentView
}

// NewPermissionResolver creates a new permission resolver.
func NewPermissionResolver(rooms *RoomModel, users *UserModel, rbac *RBACModel, view *ServerContentView) *PermissionResolver {
	return &PermissionResolver{rooms: rooms, users: users, rbac: rbac, view: view}
}

// PermissionLevel identifies the level at which a permission decision was reached.
type PermissionLevel string

const (
	LevelServer PermissionLevel = "server"
	LevelGroup  PermissionLevel = "group"
	LevelRoom   PermissionLevel = "room"
	LevelThread PermissionLevel = "thread"
	LevelDM     PermissionLevel = "dm"
)

// DecisionKind is the kind of decision a role contributed.
type DecisionKind string

const (
	DecisionAllow DecisionKind = "allow"
	DecisionDeny  DecisionKind = "deny"
	DecisionNone  DecisionKind = "none"
)

// TraceEntry is one step in the permission resolution trace.
// Only explicit projection-backed decisions are emitted (allow or deny);
// roles with no decision at the level being checked are silent.
type TraceEntry struct {
	Level    PermissionLevel
	RoleName string
	Decision DecisionKind // Allow or Deny only
	ObjectID string       // "any" for server scope; groupID for group scope; roomID for room overrides
}

// Resolve is the single resolver entry point. Returns the effective decision
// (allow / deny / none) for the user-permission pair. Both the bool authorizer
// (Has*Permission) and the inspector go through this — there is no parallel
// implementation.
//
// Order of operations:
//
//  1. Effective-owner override, when privileged mode allows it.
//  2. Permissions that do not apply at the direct-message scope are denied for
//     direct-message checks.
//  3. Resolve the nearest decision for the user and each named role. Any deny
//     beats any allow across those subjects.
//  4. Apply the implicit everyone baseline. A named allow beats an everyone
//     deny only when it is at least as specific; named denies always win.
//  5. Apply explicit permission inclusion to effective allows.
func (r *PermissionResolver) Resolve(ctx context.Context, userID string, kind RoomKind, roomID string, perm Permission) (DecisionKind, error) {
	return r.resolveInContentView(ctx, func(readCtx context.Context) (DecisionKind, error) {
		return r.resolveWithGroup(readCtx, userID, kind, roomID, "", perm)
	})
}

// ResolveGroup is like Resolve but for group-scope checks (no room context).
// Used by CanCreateRoom and other group-scoped capability gates.
func (r *PermissionResolver) ResolveGroup(ctx context.Context, userID string, kind RoomKind, groupID string, perm Permission) (DecisionKind, error) {
	return r.resolveInContentView(ctx, func(readCtx context.Context) (DecisionKind, error) {
		return r.resolveWithGroup(readCtx, userID, kind, "", groupID, perm)
	})
}

func (r *PermissionResolver) resolveInContentView(ctx context.Context, resolve func(context.Context) (DecisionKind, error)) (DecisionKind, error) {
	decision := DecisionNone
	err := r.readInContentView(ctx, func(readCtx context.Context) error {
		var resolveErr error
		decision, resolveErr = resolve(readCtx)
		return resolveErr
	})
	return decision, err
}

// readInContentView runs read in one consistent content view, when the
// resolver has one.
func (r *PermissionResolver) readInContentView(ctx context.Context, read func(context.Context) error) error {
	if r.view == nil {
		return read(ctx)
	}
	return r.view.ReadContext(ctx, func(readCtx context.Context, _ uint64) error {
		return read(readCtx)
	})
}

// resolveWithGroup resolves effective authorization. For humans, privileged
// mode gates selected role grants and the owner override. An owner without active privileged mode resolves through direct
// grants, named roles, and the everyone baseline like any other human.
func (r *PermissionResolver) resolveWithGroup(ctx context.Context, userID string, kind RoomKind, roomID, explicitGroupID string, perm Permission) (DecisionKind, error) {
	decision, _, err := r.resolveWithGroupDetail(ctx, userID, kind, roomID, explicitGroupID, perm)
	return decision, err
}

// A permissionTarget is the current ancestry of the affected resource. A
// thread uses its containing room's decision chain (ADR-133). Room checks
// never set threadRootEventID, even for thread-related permissions.
type permissionTarget struct {
	kind              RoomKind
	groupID           string
	roomID            string
	threadRootEventID string
}

// target runs inside the caller's content view. A failed room read must
// never turn a scoped denial into a server grant.
func (r *PermissionResolver) target(ctx context.Context, kind RoomKind, roomID, groupID string) (permissionTarget, error) {
	t := permissionTarget{kind: kind, roomID: roomID}
	if kind != KindChannel {
		return t, nil
	}
	if roomID != "" {
		room, err := r.rooms.GetRoom(ctx, kind, roomID)
		if err != nil {
			return permissionTarget{}, err
		}
		t.groupID = room.GroupId
	} else if groupID != "" {
		if _, err := r.rooms.GetRoomGroup(ctx, groupID); err != nil {
			return permissionTarget{}, err
		}
		t.groupID = groupID
	}
	return t, nil
}

// resolveWithGroupDetail also reports whether a deny is due only to inactive
// grants. Conversation members may still invite in that case.
func (r *PermissionResolver) resolveWithGroupDetail(ctx context.Context, userID string, kind RoomKind, roomID, explicitGroupID string, perm Permission) (DecisionKind, bool, error) {
	target, err := r.target(ctx, kind, roomID, explicitGroupID)
	if err != nil {
		return DecisionNone, false, err
	}
	state, gated := r.resolveTargetDetail(ctx, userID, target, perm)
	return state, gated, nil
}

// resolveTargetDetail accepts a target whose ancestry the caller obtained
// inside the same content view. A thread target must use stored containment.
func (r *PermissionResolver) resolveTargetDetail(ctx context.Context, userID string, target permissionTarget, perm Permission) (DecisionKind, bool) {
	if isBot, ownerUserID, exists := r.users.isBotAndOwner(userID); exists && isBot {
		return r.resolveBot(ctx, userID, ownerUserID, target, perm, nil), false
	}
	result := r.resolveHuman(ctx, userID, target, perm)
	return result.state, result.winner.RoleName == "@privileged-mode"
}

// privilegedModeEvaluationKey carries a fixed privileged-mode state for work
// that is not bound to one request credential.
type privilegedModeEvaluationKey struct{}

// privilegedModeEvaluation is the fixed privileged-mode state of one human.
// Checks for any other user resolve as inactive.
type privilegedModeEvaluation struct {
	userID    string
	active    bool
	selection readmodel.PrivilegedSelection
	allRoles  bool
}

// withPrivilegedModeEvaluation fixes the privileged-mode state that effective
// authorization uses for userID. Realtime fan-out uses it to evaluate one
// class of sessions with the same state as their request credentials. It
// takes precedence over a request credential in ctx.
func withPrivilegedModeEvaluation(ctx context.Context, userID string, active bool, roles ...string) context.Context {
	return withPrivilegedSelection(ctx, userID, active, readmodel.PrivilegedSelection{Roles: roles})
}

func withPrivilegedSelection(ctx context.Context, userID string, active bool, selection readmodel.PrivilegedSelection) context.Context {
	return context.WithValue(ctx, privilegedModeEvaluationKey{}, privilegedModeEvaluation{userID: userID, active: active, selection: selection})
}

// withRoleEntitlement evaluates durable grants independent of a session.
func withRoleEntitlement(ctx context.Context, userID string) context.Context {
	return context.WithValue(ctx, privilegedModeEvaluationKey{}, privilegedModeEvaluation{userID: userID, active: true, allRoles: true})
}

// privilegedModeAllows reports whether privileged mode is active for userID.
// A fixed evaluation state wins. Otherwise, internal work without a credential
// keeps entitlement semantics. An authenticated request resolves checks for a
// different user as inactive. A human request uses its credential's
// activation deadline; bot API keys do not use privileged mode.
func privilegedModeAllows(ctx context.Context, userID string, now time.Time) bool {
	if evaluation, ok := ctx.Value(privilegedModeEvaluationKey{}).(privilegedModeEvaluation); ok {
		return evaluation.active && evaluation.userID == userID
	}
	credential, authenticated := authctx.CredentialForContext(ctx)
	if !authenticated {
		return true
	}
	if credential.UserID != userID {
		return false
	}
	if credential.Kind == authctx.RuntimeCredentialKindBotAPIKey {
		return true
	}
	return now.Before(credential.PrivilegedModeExpiresAt)
}

// Name-only checks and selections always refer to server assignments.
func privilegedRoleAllows(ctx context.Context, userID, role string) bool {
	return privilegedAssignmentAllows(ctx, userID, role, RoleAssignmentTarget{})
}

// privilegedAssignmentAllows checks one protected assignment. Only here the
// zero target denotes the server. Internal entitlement covers all assignments.
func privilegedAssignmentAllows(ctx context.Context, userID, role string, target RoleAssignmentTarget) bool {
	if !privilegedModeAllows(ctx, userID, time.Now()) {
		return false
	}
	if evaluation, ok := ctx.Value(privilegedModeEvaluationKey{}).(privilegedModeEvaluation); ok {
		return evaluation.allRoles || evaluation.selection.Allows(role, target)
	}
	credential, ok := authctx.CredentialForContext(ctx)
	return !ok || credential.PrivilegedSelection.Allows(role, target)
}

// resolveEntitlementWithGroup resolves durable RBAC entitlement without the
// human-session privileged-mode gate. Use it only for permission discovery,
// delegation ceilings, and other checks that must describe assigned authority.
func (r *PermissionResolver) resolveEntitlementWithGroup(ctx context.Context, userID string, kind RoomKind, roomID, explicitGroupID string, perm Permission) (DecisionKind, error) {
	return r.resolveWithGroup(withRoleEntitlement(ctx, userID), userID, kind, roomID, explicitGroupID, perm)
}

// permissionResult keeps the winning candidate for both authorization and
// inspection. Only the inspector needs to build a trace.
type permissionResult struct {
	state      DecisionKind
	winner     TraceEntry
	includedBy Permission
	decisions  applicablePermissionDecisions
}

func (r *PermissionResolver) resolveHuman(ctx context.Context, userID string, target permissionTarget, perm Permission) permissionResult {
	if r.users.deactivated(userID) {
		return permissionResult{state: DecisionDeny}
	}
	if _, known := GetPermissionMetadata(perm); !known {
		return permissionResult{state: DecisionNone}
	}
	if target.kind == KindDM && !PermissionAppliesAtScope(perm, ScopeDM) {
		return permissionResult{state: DecisionDeny, winner: TraceEntry{Level: LevelDM, RoleName: "@dm-policy", Decision: DecisionDeny}}
	}
	return r.rbac.resolveAssigned(ctx, userID, target, perm)
}

func (m *RBACModel) resolveAssigned(ctx context.Context, userID string, target permissionTarget, perm Permission) permissionResult {
	p := m.rbac.Projection()
	subjects := p.coveringSubjects(userID, target, perm, func(role string, assignment RoleAssignmentTarget) bool {
		return privilegedAssignmentAllows(ctx, userID, role, assignment)
	})
	if subjects.owner.Decision == DecisionAllow {
		return permissionResult{state: DecisionAllow, winner: subjects.owner}
	}
	return p.resolveSubjects(subjects, target, perm)
}

// An including permission can supply an allow, never a denial. Preserve a
// gated grant only when no explicit decision settles the requested permission.
func (p *RBACProjection) resolveSubjects(subjects permissionSubjects, target permissionTarget, perm Permission) permissionResult {
	exact := func(candidate Permission) permissionResult {
		decisions := p.applicableDecisions(subjects, target.scopes(candidate), candidate)
		state, winner, _ := resolveApplicablePermissionDecisions(decisions)
		return permissionResult{state: state, winner: winner, decisions: decisions}
	}
	var gated permissionResult
	for _, candidate := range includingPermissions(perm) {
		result := exact(candidate)
		if result.state == DecisionAllow {
			result.includedBy = candidate
			return result
		}
		if result.winner.RoleName == "@privileged-mode" {
			gated = result
		}
	}
	result := exact(perm)
	if result.state == DecisionNone && gated.state == DecisionDeny {
		return gated
	}
	return result
}

// A bot needs both a direct allow and the human owner's entitlement for
// the same target. It receives no assignments of its own.
func (r *PermissionResolver) resolveBot(ctx context.Context, botID, ownerID string, target permissionTarget, perm Permission, exp *PermissionExplanation) DecisionKind {
	if target.kind == KindDM && !PermissionAppliesAtScope(perm, ScopeDM) {
		if exp != nil {
			exp.applyDMApplicabilityDeny(LevelDM)
		}
		return DecisionDeny
	}
	if bot, _, exists := r.users.isBotAndOwner(ownerID); !exists || bot {
		if exp != nil {
			exp.applyBotPolicyDeny(target.roomID, "@bot-owner-ceiling")
		}
		return DecisionDeny
	}
	source, entry := r.rbac.botDelegation(botID, target, perm)
	if entry.Decision != DecisionAllow {
		if exp != nil {
			if entry.Decision == DecisionDeny {
				exp.State, exp.DecidedAt, exp.DecidedByRole = DecisionDeny, entry.Level, entry.RoleName
				exp.Trace = []TraceEntry{entry}
			} else {
				exp.applyBotPolicyDeny(target.roomID, "@bot-allowlist")
			}
		}
		return DecisionDeny
	}
	owner := r.resolveHuman(withRoleEntitlement(ctx, ownerID), ownerID, target, perm)
	if exp != nil {
		if owner.state == DecisionAllow {
			exp.State, exp.DecidedAt, exp.DecidedByRole = DecisionAllow, entry.Level, entry.RoleName
			exp.Trace = []TraceEntry{entry}
			exp.IncludedBy = owner.includedBy
			if source != perm {
				exp.IncludedBy = source
			}
		} else {
			exp.applyBotPolicyDeny(target.roomID, "@bot-owner-ceiling")
		}
		var explanation PermissionExplanation
		explanation.applyResult(owner)
		exp.Trace = append(exp.Trace, explanation.Trace...)
	}
	if owner.state != DecisionAllow {
		return DecisionDeny
	}
	return DecisionAllow
}

func (m *RBACModel) botDelegation(botID string, target permissionTarget, perm Permission) (Permission, TraceEntry) {
	for _, candidate := range append(includingPermissions(perm), perm) {
		entry, _ := m.rbac.Projection().nearestDecision(permissionSubject{botID, true}, candidate, target.scopes(candidate))
		if entry.Decision == DecisionAllow || candidate == perm {
			return candidate, entry
		}
	}
	return perm, TraceEntry{}
}

// HasServerPermission checks a server-only permission (no room context).
func (r *PermissionResolver) HasServerPermission(ctx context.Context, userID string, perm Permission) (bool, error) {
	if meta, known := GetPermissionMetadata(perm); known && !permissionMetadataHasScope(meta, ScopeServer) {
		return false, fmt.Errorf("permission %s does not apply at instance scope", perm)
	}
	decision, err := r.Resolve(ctx, userID, KindChannel, "", perm)
	return decision == DecisionAllow, err
}

// HasKindPermission is a kind-aware singleton-scope check. KindDM resolves
// the direct-message scope before the inherited server scope.
func (r *PermissionResolver) HasKindPermission(ctx context.Context, userID string, kind RoomKind, perm Permission) (bool, error) {
	if meta, known := GetPermissionMetadata(perm); known {
		if kind != KindDM && !permissionMetadataHasScope(meta, ScopeServer) {
			return false, fmt.Errorf("permission %s does not apply at server scope", perm)
		}
	}
	decision, err := r.Resolve(ctx, userID, kind, "", perm)
	return decision == DecisionAllow, err
}

// HasRoomPermission checks a permission with a room context. The room kind
// selects either the direct-message chain or the channel room and group chain.
func (r *PermissionResolver) HasRoomPermission(ctx context.Context, userID string, kind RoomKind, roomID string, perm Permission) (bool, error) {
	if !PermissionAppliesAtScope(perm, ScopeRoom) && !PermissionAppliesAtScope(perm, ScopeGroup) && !PermissionAppliesAtScope(perm, ScopeDM) && !PermissionAppliesAtScope(perm, ScopeServer) {
		return false, fmt.Errorf("permission %s does not apply at room scope", perm)
	}
	decision, err := r.Resolve(ctx, userID, kind, roomID, perm)
	return decision == DecisionAllow, err
}

// CanInviteToRoom decides room.invite in a channel room. In a conversation, a
// private room without a room group (ADR-134), every human member can add people
// unless a decision denies room.invite. Other rooms need an allow. isMember
// tells whether userID is a member of the room.
//
// A grant that needs an inactive privileged mode is not a deny decision. A
// member with such a grant, for example an admin, can still add people as a
// member of a conversation.
func (r *PermissionResolver) CanInviteToRoom(ctx context.Context, userID, roomID string, isMember bool) (bool, error) {
	decision := DecisionNone
	privilegedModeOnly := false
	err := r.readInContentView(ctx, func(readCtx context.Context) error {
		var resolveErr error
		decision, privilegedModeOnly, resolveErr = r.resolveWithGroupDetail(readCtx, userID, KindChannel, roomID, "", PermRoomInvite)
		return resolveErr
	})
	if err != nil || decision == DecisionAllow {
		return decision == DecisionAllow, err
	}
	if (decision == DecisionDeny && !privilegedModeOnly) || !isMember {
		return false, nil
	}
	if isBot, _, _ := r.users.isBotAndOwner(userID); isBot {
		return false, nil
	}
	room, err := r.rooms.GetRoom(ctx, KindChannel, roomID)
	if err != nil {
		return false, err
	}
	return isConversation(room), nil
}

// permissionMetadataHasScope checks if a permission applies at the given scope.
func permissionMetadataHasScope(meta PermissionMetadata, scope PermissionScope) bool {
	return slices.Contains(meta.Scopes, scope)
}

// ============================================================================
// Decision Collector (single source of truth for resolution inputs)
// ============================================================================

type permissionScopeTarget struct {
	scope PermissionScope
	level PermissionLevel
	id    string
}

type applicablePermissionDecisions struct {
	gated    []TraceEntry
	named    []TraceEntry
	everyone *TraceEntry
}

type permissionSubject struct {
	name   string
	allows bool
}

type permissionSubjects struct {
	named []permissionSubject
	owner TraceEntry
}

// coveringSubjects filters assignments before ADR-052 ranks decisions.
// Include each role once, retaining its denials even when no covering
// assignment is active. A nil selection is the inactive notification view.
func (p *RBACProjection) coveringSubjects(userID string, t permissionTarget, perm Permission, selected func(string, RoleAssignmentTarget) bool) permissionSubjects {
	out := permissionSubjects{named: []permissionSubject{{userID, true}}}
	index := make(map[string]int)
	add := func(roles []string, assignment RoleAssignmentTarget, level PermissionLevel, id string) {
		for _, role := range roles {
			if role == RoleEveryone {
				continue
			}
			protected := role == RoleOwner || p.RoleRequiresShieldMode(role)
			allows := !protected || selected != nil && selected(role, assignment)
			if role == RoleOwner && allows {
				out.owner = TraceEntry{Level: level, RoleName: role, Decision: DecisionAllow, ObjectID: id}
			}
			if i, ok := index[role]; ok {
				out.named[i].allows = out.named[i].allows || allows
				continue
			}
			index[role] = len(out.named)
			out.named = append(out.named, permissionSubject{role, allows})
		}
	}
	add(p.GetUserRoles(userID), RoleAssignmentTarget{}, LevelServer, ObjectIdAny)
	// Only grouped channels have local assignments. A room context cannot
	// turn a server-only permission into a local permission.
	if t.kind != KindChannel || t.groupID == "" {
		return out
	}
	if PermissionAppliesAtScope(perm, ScopeGroup) {
		group := RoleAssignmentTarget{GroupID: t.groupID}
		add(p.ScopedRoles(userID, group), group, LevelGroup, t.groupID)
	}
	if t.roomID != "" && PermissionAppliesAtScope(perm, ScopeRoom) {
		room := RoleAssignmentTarget{RoomID: t.roomID}
		add(p.ScopedRoles(userID, room), room, LevelRoom, t.roomID)
		if t.threadRootEventID != "" && threadPermission(perm) {
			thread := RoleAssignmentTarget{RoomID: t.roomID, ThreadRootEventID: t.threadRootEventID}
			add(p.ScopedRoles(userID, thread), thread, LevelThread, t.threadRootEventID)
		}
	}
	return out
}

func (p *RBACProjection) applicableDecisions(subjects permissionSubjects, scopes []permissionScopeTarget, perm Permission) applicablePermissionDecisions {
	var out applicablePermissionDecisions
	for _, subject := range subjects.named {
		entry, gated := p.nearestDecision(subject, perm, scopes)
		if entry.Decision != "" {
			out.named = append(out.named, entry)
		}
		if gated.Decision != "" {
			out.gated = append(out.gated, gated)
		}
	}
	if entry, _ := p.nearestDecision(permissionSubject{RoleEveryone, true}, perm, scopes); entry.Decision != "" {
		out.everyone = &entry
	}
	return out
}

func (p *RBACProjection) nearestDecision(subject permissionSubject, perm Permission, scopes []permissionScopeTarget) (TraceEntry, TraceEntry) {
	return nearestSubjectDecision(scopes, subject.name, subject.allows, func(target permissionScopeTarget) DecisionKind {
		if subject.name == "" {
			return DecisionNone
		}
		return p.GetDecision(target.scope, target.id, subject.name, perm)
	})
}

// nearestSubjectDecision skips inactive grants before resolving scope precedence.
// A room grant on an inactive role cannot mask the same role's server deny.
func nearestSubjectDecision(scopes []permissionScopeTarget, subject string, allows bool, read func(permissionScopeTarget) DecisionKind) (effective, gated TraceEntry) {
	for _, target := range scopes {
		decision := read(target)
		if decision == DecisionNone {
			continue
		}
		entry := TraceEntry{Level: target.level, RoleName: subject, Decision: decision, ObjectID: target.objectID()}
		if decision == DecisionAllow && !allows {
			if gated.Decision == "" {
				gated = entry
			}
			continue
		}
		return entry, gated
	}
	return effective, gated
}

// resolveDecisionEntries applies deny-wins across direct-user and named-role
// decisions. It returns the winning entry so the explainer can identify the
// exact subject and scope that determined the result.
func resolveDecisionEntries(entries []TraceEntry) (DecisionKind, TraceEntry, bool) {
	var nearestAllow *TraceEntry
	for i := range entries {
		entry := entries[i]
		if entry.Decision == DecisionDeny {
			return DecisionDeny, entry, true
		}
		if entry.Decision == DecisionAllow && (nearestAllow == nil || permissionLevelSpecificity(entry.Level) > permissionLevelSpecificity(nearestAllow.Level)) {
			nearestAllow = &entries[i]
		}
	}
	if nearestAllow != nil {
		return DecisionAllow, *nearestAllow, true
	}
	return DecisionNone, TraceEntry{}, false
}

// resolveApplicablePermissionDecisions combines named subjects with the scoped
// everyone baseline. Named denies always win. A named allow can override an
// everyone deny only at the same or a nearer scope; this lets a room-specific
// role allowlist work without letting unrelated server grants bypass it.
func resolveApplicablePermissionDecisions(decisions applicablePermissionDecisions) (DecisionKind, TraceEntry, bool) {
	state, winner, decided := resolveDecisionEntries(decisions.named)
	if state == DecisionDeny {
		return state, winner, decided
	}
	if state == DecisionNone && decisions.everyone == nil && len(decisions.gated) > 0 {
		return DecisionDeny, TraceEntry{Level: LevelServer, RoleName: "@privileged-mode", Decision: DecisionDeny, ObjectID: ObjectIdAny}, true
	}
	if decisions.everyone == nil {
		return state, winner, decided
	}
	baseline := *decisions.everyone
	if state == DecisionNone {
		return baseline.Decision, baseline, true
	}
	if baseline.Decision == DecisionDeny && permissionLevelSpecificity(winner.Level) < permissionLevelSpecificity(baseline.Level) {
		return DecisionDeny, baseline, true
	}
	if baseline.Decision == DecisionAllow && permissionLevelSpecificity(baseline.Level) > permissionLevelSpecificity(winner.Level) {
		return DecisionAllow, baseline, true
	}
	return state, winner, true
}

func permissionLevelSpecificity(level PermissionLevel) int {
	switch level {
	case LevelRoom:
		return 3
	case LevelDM:
		return 2
	case LevelGroup:
		return 2
	case LevelServer:
		return 1
	default:
		return 0
	}
}

func (t permissionTarget) scopes(perm Permission) []permissionScopeTarget {
	return t.appendScopes(nil, perm)
}

// Delegation can reuse storage when it checks many permissions in one view.
func (t permissionTarget) appendScopes(targets []permissionScopeTarget, perm Permission) []permissionScopeTarget {
	kind, roomID, groupID := t.kind, t.roomID, t.groupID
	if kind == KindDM && PermissionAppliesAtScope(perm, ScopeDM) {
		targets = append(targets, permissionScopeTarget{scope: ScopeDM, level: LevelDM})
	} else if roomID != "" && PermissionAppliesAtScope(perm, ScopeRoom) {
		targets = append(targets, permissionScopeTarget{scope: ScopeRoom, level: LevelRoom, id: roomID})
	}
	if kind == KindChannel && groupID != "" && PermissionAppliesAtScope(perm, ScopeGroup) {
		targets = append(targets, permissionScopeTarget{scope: ScopeGroup, level: LevelGroup, id: groupID})
	}
	if PermissionAppliesAtScope(perm, ScopeServer) {
		targets = append(targets, permissionScopeTarget{scope: ScopeServer, level: LevelServer})
	}
	return targets
}

func (t permissionScopeTarget) objectID() string {
	if t.id == "" {
		return ObjectIdAny
	}
	return t.id
}
