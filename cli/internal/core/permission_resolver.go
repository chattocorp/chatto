package core

import (
	"context"
	"fmt"
	"slices"
	"time"

	"github.com/chattocorp/chatto/cli/internal/authctx"
)

// PermissionResolver handles permission resolution using a deliberately small
// model:
//
//  1. Effective owners are entitled to every known RBAC permission. The
//     override is effective only where privileged mode allows it; otherwise
//     owners resolve through the same rules as everyone else.
//  2. For everyone else, permissions outside the DM scope are denied in DMs.
//  3. Each direct-user or explicitly assigned role contributes its nearest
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

// systemAuthority scopes the bypass to the authenticated actor. Inspecting
// a different account must use that account's actual permissions.
func systemAuthority(ctx context.Context, actorID string) bool {
	p, state := authctx.PrincipalForContext(ctx)
	return actorID == SystemActorID && state == authctx.PrincipalValid && p.Kind == authctx.PrincipalSystem
}

// resolveWithGroupDetail is resolveWithGroup. It also reports whether a Deny
// comes only from grants that need privileged mode, not from a deny decision.
func (r *PermissionResolver) resolveWithGroupDetail(ctx context.Context, userID string, kind RoomKind, roomID, explicitGroupID string, perm Permission) (DecisionKind, bool, error) {
	if _, state := authctx.PrincipalForContext(ctx); state == authctx.PrincipalInvalid {
		return DecisionDeny, false, ErrNotAuthenticated
	}
	if systemAuthority(ctx, userID) {
		return DecisionAllow, false, nil
	}
	// A bot subject has no human session to arm, including during inspection.
	if isBot, ownerUserID, exists := r.users.isBotAndOwner(userID); exists && isBot {
		decision, err := r.resolveBotWithGroup(ctx, userID, ownerUserID, kind, roomID, explicitGroupID, perm)
		return decision, false, err
	}
	return r.resolveHumanWithGroupDetail(ctx, userID, kind, roomID, explicitGroupID, perm, privilegedRoleAllows(ctx, userID, RoleOwner))
}

// privilegedModeEvaluationKey carries a fixed privileged-mode state for work
// that is not bound to one request credential.
type privilegedModeEvaluationKey struct{}

// privilegedModeEvaluation is the fixed privileged-mode state of one human.
// Checks for any other user resolve as inactive.
type privilegedModeEvaluation struct {
	userID   string
	active   bool
	roles    []string
	allRoles bool
}

// withPrivilegedModeEvaluation fixes the privileged-mode state that effective
// authorization uses for userID. Realtime fan-out uses it to evaluate one
// class of sessions with the same state as their request credentials. It
// takes precedence over a request credential in ctx.
func withPrivilegedModeEvaluation(ctx context.Context, userID string, active bool, roles ...string) context.Context {
	return context.WithValue(ctx, privilegedModeEvaluationKey{}, privilegedModeEvaluation{userID: userID, active: active, roles: roles})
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
	principal, state := authctx.PrincipalForContext(ctx)
	if state == authctx.PrincipalInvalid || state == authctx.PrincipalAnonymous {
		return false
	}
	if evaluation, ok := ctx.Value(privilegedModeEvaluationKey{}).(privilegedModeEvaluation); ok {
		return evaluation.active && evaluation.userID == userID
	}
	if state == authctx.PrincipalAbsent {
		return true
	}
	if principal.UserID != userID {
		return false
	}
	if principal.Kind == authctx.PrincipalBot {
		return true
	}
	credential, _ := authctx.CredentialForContext(ctx)
	if credential.Kind == authctx.RuntimeCredentialKindPersonalAPIKey {
		return len(credential.PrivilegedRoles) > 0 && now.Before(credential.ExpiresAt)
	}
	return now.Before(credential.PrivilegedModeExpiresAt)
}

// privilegedRoleAllows checks the selected roles for a human session. Internal
// entitlement checks explicitly evaluate all currently assigned roles.
func privilegedRoleAllows(ctx context.Context, userID, role string) bool {
	if !privilegedModeAllows(ctx, userID, time.Now()) {
		return false
	}
	if evaluation, ok := ctx.Value(privilegedModeEvaluationKey{}).(privilegedModeEvaluation); ok {
		return evaluation.allRoles || slices.Contains(evaluation.roles, role)
	}
	credential, ok := authctx.CredentialForContext(ctx)
	return !ok || slices.Contains(credential.PrivilegedRoles, role)
}

// resolveEntitlementWithGroup resolves durable RBAC entitlement without the
// human-session privileged-mode gate. Use it only for permission discovery,
// delegation ceilings, and other checks that must describe assigned authority.
func (r *PermissionResolver) resolveEntitlementWithGroup(ctx context.Context, userID string, kind RoomKind, roomID, explicitGroupID string, perm Permission) (DecisionKind, error) {
	if _, state := authctx.PrincipalForContext(ctx); state == authctx.PrincipalInvalid {
		return DecisionDeny, ErrNotAuthenticated
	}
	if systemAuthority(ctx, userID) {
		return DecisionAllow, nil
	}
	isBot, ownerUserID, accountExists := r.users.isBotAndOwner(userID)
	if accountExists && isBot {
		return r.resolveBotWithGroup(ctx, userID, ownerUserID, kind, roomID, explicitGroupID, perm)
	}
	return r.resolveHumanWithGroup(withRoleEntitlement(ctx, userID), userID, kind, roomID, explicitGroupID, perm, true)
}

// resolveHumanWithGroup resolves a human's decision. ownerOverride selects
// whether an effective owner is allowed every known permission or resolves
// through ordinary RBAC decisions.
func (r *PermissionResolver) resolveHumanWithGroup(ctx context.Context, userID string, kind RoomKind, roomID, explicitGroupID string, perm Permission, ownerOverride bool) (DecisionKind, error) {
	decision, _, err := r.resolveHumanWithGroupDetail(ctx, userID, kind, roomID, explicitGroupID, perm, ownerOverride)
	return decision, err
}

// resolveHumanWithGroupDetail is resolveHumanWithGroup. It also reports
// whether a Deny comes only from grants that need privileged mode: no
// decision denies the permission, but an inactive privileged mode gates the
// grants that would allow it.
func (r *PermissionResolver) resolveHumanWithGroupDetail(ctx context.Context, userID string, kind RoomKind, roomID, explicitGroupID string, perm Permission, ownerOverride bool) (DecisionKind, bool, error) {
	// Retain assigned roles while denying use, including background call
	// reconciliation and the authority ceiling for this human's bots.
	if r.users.deactivated(userID) {
		return DecisionDeny, false, nil
	}
	if _, known := GetPermissionMetadata(perm); known {
		if kind == KindDM && !PermissionAppliesAtScope(perm, ScopeDM) {
			return DecisionDeny, false, nil
		}
		if ownerOverride && r.rbac.hasRole(userID, RoleOwner) {
			return DecisionAllow, false, nil
		}
	}

	// For channel rooms with a room-scope permission, look up the room's group
	// once so the decision collector can include group-scope decisions.
	groupID := explicitGroupID
	if kind == KindChannel && roomID != "" && PermissionAppliesAtScope(perm, ScopeRoom) && groupID == "" {
		if room, err := r.rooms.GetRoom(ctx, KindChannel, roomID); err == nil && room != nil {
			groupID = room.GroupId
		}
	}

	gatedInclusion := false
	explicitDeny := false
	decision, err := resolvePermissionWithInclusions(perm, func(candidate Permission) (DecisionKind, error) {
		decisions, err := r.applicableDecisions(ctx, userID, kind, roomID, groupID, candidate)
		if err != nil {
			return DecisionNone, err
		}
		result, winner, _ := resolveApplicablePermissionDecisions(decisions)
		if winner.RoleName == "@privileged-mode" {
			gatedInclusion = true
		} else if result == DecisionDeny && candidate == perm {
			explicitDeny = true
		}
		return result, nil
	})
	if decision == DecisionNone && gatedInclusion {
		return DecisionDeny, true, err
	}
	return decision, decision == DecisionDeny && gatedInclusion && !explicitDeny, err
}

func (r *PermissionResolver) resolveBotWithGroup(ctx context.Context, botUserID, ownerUserID string, kind RoomKind, roomID, explicitGroupID string, perm Permission) (DecisionKind, error) {
	if kind == KindDM && !PermissionAppliesAtScope(perm, ScopeDM) {
		return DecisionDeny, nil
	}
	ownerIsBot, _, ownerExists := r.users.isBotAndOwner(ownerUserID)
	if !ownerExists || ownerIsBot {
		return DecisionDeny, nil
	}

	groupID := explicitGroupID
	if kind == KindChannel && roomID != "" && PermissionAppliesAtScope(perm, ScopeRoom) && groupID == "" {
		if room, err := r.rooms.GetRoom(ctx, KindChannel, roomID); err == nil && room != nil {
			groupID = room.GroupId
		}
	}
	delegated := r.botDelegatedDecision(botUserID, kind, roomID, groupID, perm)
	if delegated != DecisionAllow {
		return DecisionDeny, nil
	}
	ownerDecision, err := r.resolveEntitlementWithGroup(ctx, ownerUserID, kind, roomID, groupID, perm)
	if err != nil {
		return DecisionNone, err
	}
	if ownerDecision != DecisionAllow {
		return DecisionDeny, nil
	}
	return DecisionAllow, nil
}

// botDelegatedDecision resolves only the bot's explicit direct-user decisions.
// An explicit including permission can satisfy the requested permission. Bots
// never receive named-role, everyone, owner, or DM-default grants.
func (r *PermissionResolver) botDelegatedDecision(botUserID string, kind RoomKind, roomID, groupID string, perm Permission) DecisionKind {
	decision, _ := resolvePermissionWithInclusions(perm, func(candidate Permission) (DecisionKind, error) {
		return r.botDelegatedExactDecision(botUserID, kind, roomID, groupID, candidate), nil
	})
	return decision
}

func (r *PermissionResolver) botDelegatedExactDecision(botUserID string, kind RoomKind, roomID, groupID string, perm Permission) DecisionKind {
	if _, known := GetPermissionMetadata(perm); !known {
		return DecisionNone
	}
	scopes := r.applicableScopeTargets(kind, roomID, groupID, perm)
	entry, ok := r.nearestDecision(botUserID, perm, scopes)
	if !ok {
		return DecisionNone
	}
	return entry.Decision
}

// resolvePermissionWithInclusions applies explicit permission inclusion to an
// effective decision. An allow from an including permission wins. A deny or
// absent decision on an including permission does not restrict a separately
// allowed included permission.
func resolvePermissionWithInclusions(perm Permission, resolveExact func(Permission) (DecisionKind, error)) (DecisionKind, error) {
	for _, including := range includingPermissions(perm) {
		decision, err := resolveExact(including)
		if err != nil {
			return DecisionNone, err
		}
		if decision == DecisionAllow {
			return DecisionAllow, nil
		}
	}
	return resolveExact(perm)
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

// applicableDecisions returns at most one decision per subject: the nearest
// explicit decision at room, group, or server scope. Direct-user and named-role
// decisions are kept separate from the implicit everyone baseline because its
// scope participates differently: a named allow must be at least as specific
// as an everyone deny to override it.
func (r *PermissionResolver) applicableDecisions(
	ctx context.Context, userID string, kind RoomKind, roomID, groupID string, perm Permission,
) (applicablePermissionDecisions, error) {
	var out applicablePermissionDecisions
	_, known := GetPermissionMetadata(perm)
	if !known {
		return out, nil
	}

	scopes := r.applicableScopeTargets(kind, roomID, groupID, perm)
	if len(scopes) == 0 {
		return out, nil
	}
	roles, err := r.rbac.GetUserRoles(ctx, userID)
	if err != nil {
		return out, fmt.Errorf("failed to get user roles: %w", err)
	}
	subjects := append([]string{userID}, roles...)

	for _, subject := range subjects {
		allows := true
		if subject != userID && r.rbac.roleRequiresShieldMode(subject) {
			allows = privilegedRoleAllows(ctx, userID, subject)
		}
		entry, gated := nearestSubjectDecision(scopes, subject, allows, func(target permissionScopeTarget) DecisionKind {
			return r.decisionFor(target.scope, target.id, subject, perm)
		})
		if entry.Decision != "" {
			out.named = append(out.named, entry)
		}
		if gated.Decision != "" {
			out.gated = append(out.gated, gated)
		}
	}

	if entry, ok := r.nearestDecision(RoleEveryone, perm, scopes); ok {
		out.everyone = &entry
	}
	return out, nil
}

func (r *PermissionResolver) nearestDecision(subject string, perm Permission, scopes []permissionScopeTarget) (TraceEntry, bool) {
	entry, _ := nearestSubjectDecision(scopes, subject, true, func(target permissionScopeTarget) DecisionKind {
		return r.decisionFor(target.scope, target.id, subject, perm)
	})
	return entry, entry.Decision != ""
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

func (r *PermissionResolver) applicableScopeTargets(kind RoomKind, roomID, groupID string, perm Permission) []permissionScopeTarget {
	var targets []permissionScopeTarget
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

// ============================================================================
// Helper Methods
// ============================================================================

// decisionFor returns the current projection-backed RBAC decision for a
// subject at a specific scope.
func (r *PermissionResolver) decisionFor(scope PermissionScope, scopeID, subject string, perm Permission) DecisionKind {
	if subject == "" {
		return DecisionNone
	}
	if _, known := GetPermissionMetadata(perm); !known {
		return DecisionNone
	}
	return r.rbac.decision(scope, scopeID, subject, perm)
}
