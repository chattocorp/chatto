package core

import (
	"fmt"
	"slices"
	"sort"
	"strings"

	"github.com/chattocorp/chatto/cli/internal/evtstream"
	projectionv1 "github.com/chattocorp/chatto/cli/internal/pb/chatto/core/projection/v1"
	"github.com/chattocorp/chatto/cli/internal/readmodel"

	"google.golang.org/protobuf/proto"

	evtv1 "github.com/chattocorp/chatto/cli/internal/pb/chatto/core/evt/v1"
)

var rbacSnapshotContractID = snapshotContractID("v2", &projectionv1.RBACProjectionSnapshot{})

func (*RBACProjection) SnapshotContractID() string { return rbacSnapshotContractID }

func (p *RBACProjection) Snapshot() ([]byte, error) {
	p.RLock()
	defer p.RUnlock()
	snapshot := &projectionv1.RBACProjectionSnapshot{ReplayGuard: snapshotReplayGuard(p.replayGuard)}
	for _, roleName := range sortedMapKeys(p.roles) {
		snapshot.Roles = append(snapshot.Roles, snapshotRole(p.roles[roleName]))
	}
	for _, userID := range slices.Sorted(p.assignments.byUser.Keys()) {
		row := &projectionv1.RBACAssignmentSnapshot{UserId: userID}
		for _, assignment := range slices.SortedFunc(p.assignments.byUser.Find(userID), func(a, b rbacAssignment) int { return strings.Compare(a.roleName, b.roleName) }) {
			row.RoleNames = append(row.RoleNames, assignment.roleName)
			if assignment.ownerIssuer != "" {
				row.ProviderAssignments = append(row.ProviderAssignments, &projectionv1.RBACProviderAssignmentSnapshot{RoleName: assignment.roleName, Issuer: assignment.ownerIssuer})
			}
		}
		snapshot.Assignments = append(snapshot.Assignments, row)
	}
	for _, a := range slices.SortedFunc(p.scopedAssignments.All(), compareScopedRoles) {
		snapshot.ScopedAssignments = append(snapshot.ScopedAssignments, &projectionv1.RBACLocalAssignmentSnapshot{UserId: a.userID, RoleName: a.roleName, Target: roleTargetProto(a.target)})
	}
	keys := make([]rbacDecisionKey, 0, len(p.decisions))
	for key := range p.decisions {
		keys = append(keys, key)
	}
	sort.Slice(keys, func(i, j int) bool {
		a, b := keys[i], keys[j]
		if a.scope != b.scope {
			return a.scope < b.scope
		}
		if a.scopeID != b.scopeID {
			return a.scopeID < b.scopeID
		}
		if a.subjectKind != b.subjectKind {
			return a.subjectKind < b.subjectKind
		}
		if a.subject != b.subject {
			return a.subject < b.subject
		}
		return a.permission < b.permission
	})
	for _, key := range keys {
		snapshot.Decisions = append(snapshot.Decisions, &projectionv1.RBACDecisionSnapshot{Scope: string(key.scope), ScopeId: key.scopeID, SubjectKind: key.subjectKind, Subject: key.subject, Permission: string(key.permission), Decision: string(p.decisions[key])})
	}
	return proto.MarshalOptions{Deterministic: true}.Marshal(snapshot)
}

func (p *RBACProjection) Restore(data []byte) error {
	snapshot := &projectionv1.RBACProjectionSnapshot{}
	if len(data) > 0 {
		if err := proto.Unmarshal(data, snapshot); err != nil {
			return fmt.Errorf("unmarshal RBAC snapshot: %w", err)
		}
	}
	guard, err := restoreReplayGuard(snapshot.GetReplayGuard())
	if err != nil {
		return fmt.Errorf("RBAC snapshot replay guard: %w", err)
	}
	roles := make(map[string]*readmodel.Role, len(snapshot.GetRoles()))
	for _, role := range snapshot.GetRoles() {
		if role.GetName() == "" {
			return fmt.Errorf("RBAC snapshot has empty role name")
		}
		if !insertUnique(roles, role.GetName(), restoreRole(role)) {
			return fmt.Errorf("RBAC snapshot repeats role %q", role.GetName())
		}
	}
	assignments := newRBACAssignments()
	for _, assignment := range snapshot.GetAssignments() {
		if assignment.GetUserId() == "" {
			return fmt.Errorf("RBAC snapshot has empty assignment user ID")
		}
		if assignments.byUser.Count(assignment.GetUserId()) != 0 {
			return fmt.Errorf("RBAC snapshot repeats assignments for user %q", assignment.GetUserId())
		}
		for _, roleName := range assignment.GetRoleNames() {
			if roleName == "" {
				return fmt.Errorf("RBAC snapshot has empty assigned role")
			}
			if !assignments.Insert(rbacAssignment{rbacAssignmentKey: rbacAssignmentKey{assignment.GetUserId(), roleName}}) {
				return fmt.Errorf("RBAC snapshot repeats assigned role %q", roleName)
			}
		}
		for _, owned := range assignment.GetProviderAssignments() {
			row, assigned := assignments.Get(rbacAssignmentKey{assignment.GetUserId(), owned.GetRoleName()})
			if !assigned || owned.GetIssuer() == "" || row.ownerIssuer != "" {
				return fmt.Errorf("RBAC snapshot has invalid provider assignment for role %q", owned.GetRoleName())
			}
			row.ownerIssuer = owned.GetIssuer()
			assignments.Put(row)
		}
	}
	scoped := newScopedRoleAssignments()
	for _, a := range snapshot.GetScopedAssignments() {
		if err := evtstream.ValidateScopedRoleAssignment(a.GetUserId(), a.GetRoleName(), a.GetTarget()); err != nil {
			return fmt.Errorf("RBAC snapshot: %w", err)
		}
		if !scoped.Insert(scopedRoleAssignment{a.GetUserId(), a.GetRoleName(), roleTargetFromProto(a.GetTarget())}) {
			return fmt.Errorf("RBAC snapshot repeats scoped assignment")
		}
	}
	decisions := make(map[rbacDecisionKey]DecisionKind, len(snapshot.GetDecisions()))
	for _, row := range snapshot.GetDecisions() {
		scope := PermissionScope(row.GetScope())
		if scope != ScopeServer && scope != ScopeGroup && scope != ScopeRoom && scope != ScopeDM {
			return fmt.Errorf("RBAC snapshot has invalid scope %q", scope)
		}
		if (scope == ScopeGroup || scope == ScopeRoom) && row.GetScopeId() == "" {
			return fmt.Errorf("RBAC snapshot has empty scoped object ID")
		}
		if (scope == ScopeServer || scope == ScopeDM) && row.GetScopeId() != "" {
			return fmt.Errorf("RBAC snapshot has unexpected singleton scope ID")
		}
		if row.GetSubjectKind() == evtv1.RbacPermissionSubjectKind_RBAC_PERMISSION_SUBJECT_KIND_UNSPECIFIED || row.GetSubject() == "" || row.GetPermission() == "" {
			return fmt.Errorf("RBAC snapshot has invalid decision")
		}
		decision := DecisionKind(row.GetDecision())
		if decision != DecisionAllow && decision != DecisionDeny {
			return fmt.Errorf("RBAC snapshot has invalid decision %q", decision)
		}
		key := rbacDecisionKey{scope: scope, scopeID: row.GetScopeId(), subjectKind: row.GetSubjectKind(), subject: row.GetSubject(), permission: Permission(row.GetPermission())}
		if !insertUnique(decisions, key, decision) {
			return fmt.Errorf("RBAC snapshot repeats decision")
		}
	}
	p.Lock()
	p.roles, p.assignments, p.decisions, p.replayGuard = roles, assignments, decisions, guard
	p.scopedAssignments = scoped
	p.Unlock()
	return nil
}
