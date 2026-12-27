// SPDX-FileCopyrightText: 2026-present Chatto contributors
// SPDX-License-Identifier: AGPL-3.0-or-later

package core

import (
	"slices"

	"github.com/chattocorp/chatto/cli/internal/evtstream"
	evtv1 "github.com/chattocorp/chatto/cli/internal/pb/chatto/core/evt/v1"
	runtimestatev1 "github.com/chattocorp/chatto/cli/internal/pb/chatto/core/runtime_state/v1"
	"github.com/chattocorp/chatto/cli/internal/readmodel"
)

// ScopedRoleAssignmentsEnabled keeps scoped APIs unavailable until all
// authorization paths support local assignments (ADR-133).
func ScopedRoleAssignmentsEnabled() bool { return false }

// MaxPrivilegedAssignments bounds the complete selection in the new RPC.
const MaxPrivilegedAssignments = 64

// ProtectedRoleAvailability returns the server names and local picker hint
// without materializing the user's entire list of scoped assignments.
func (c *ChattoCore) ProtectedRoleAvailability(userID string) (server []string, local bool) {
	p := c.rbacModel.rbac.Projection()
	p.RLock()
	defer p.RUnlock()
	return p.protectedRolesLocked(userID), ScopedRoleAssignmentsEnabled() && p.hasProtectedLocalLocked(userID)
}

func (p *RBACProjection) hasProtectedLocalLocked(userID string) bool {
	for a := range p.scopedAssignments.byUser.Find(userID) {
		if role := p.roles[a.roleName]; role != nil && role.RequiresShieldMode {
			return true
		}
	}
	return false
}

// ProtectedLocalAssignments returns local keys sorted for pagination.
func (c *ChattoCore) ProtectedLocalAssignments(userID string) []readmodel.LocalRoleAssignment {
	p := c.rbacModel.rbac.Projection()
	var local []readmodel.LocalRoleAssignment
	p.RLock()
	for a := range p.scopedAssignments.byUser.Find(userID) {
		if role := p.roles[a.roleName]; role != nil && role.RequiresShieldMode {
			local = append(local, a.local())
		}
	}
	p.RUnlock()
	slices.SortFunc(local, readmodel.CompareLocalAssignments)
	return local
}

// Check the requested keys against one projection revision. Never resolve a
// target by ID here. The caller must not learn whether an unassigned ID exists.
func (p *RBACProjection) selectProtectedAssignments(userID string, action PrivilegedModeAction, requested readmodel.PrivilegedSelection) (readmodel.PrivilegedSelection, error) {
	p.RLock()
	defer p.RUnlock()
	server := p.protectedRolesLocked(userID)
	if len(server) == 0 && (action != ActivatePrivilegedAssignments || !p.hasProtectedLocalLocked(userID)) {
		return readmodel.PrivilegedSelection{}, ErrPrivilegedModeUnavailable
	}
	if action == ActivateAllPrivilegedRoles {
		return readmodel.PrivilegedSelection{Roles: server}, nil
	}
	if requested.Empty() || (action != ActivateSelectedPrivilegedRoles && action != ActivatePrivilegedAssignments) {
		return readmodel.PrivilegedSelection{}, ErrInvalidArgument
	}
	selected := requested.Normalized()
	for _, name := range selected.Roles {
		if _, ok := slices.BinarySearch(server, name); !ok {
			return readmodel.PrivilegedSelection{}, ErrPermissionDenied
		}
	}
	for _, a := range selected.LocalAssignments {
		role := p.roles[a.RoleName]
		_, assigned := p.scopedAssignments.Get(scopedRoleAssignment{userID, a.RoleName, a.Target})
		if !assigned || role == nil || !role.RequiresShieldMode {
			return readmodel.PrivilegedSelection{}, ErrPermissionDenied
		}
	}
	return selected, nil
}

func validLocalSelection(s readmodel.PrivilegedSelection) bool {
	if len(s.LocalAssignments) == 0 {
		return true
	}
	if len(s.LocalAssignments)+len(s.Roles) > MaxPrivilegedAssignments {
		return false
	}
	for _, a := range s.LocalAssignments {
		t := a.Target
		if a.RoleName == "" || a.RoleName == RoleEveryone || (t.GroupID != "" && (t.RoomID != "" || t.ThreadRootEventID != "")) || evtstream.ValidateScopedRoleTarget(roleTargetProto(t)) != nil {
			return false
		}
	}
	return true
}

func privilegedLocalRoles(s readmodel.PrivilegedSelection) []*evtv1.PrivilegedLocalRole {
	var result []*evtv1.PrivilegedLocalRole
	for _, a := range s.LocalAssignments {
		result = append(result, &evtv1.PrivilegedLocalRole{RoleName: a.RoleName, Target: roleTargetProto(a.Target)})
	}
	return result
}

// CookiePrivilegedSelection returns the verified cookie's complete selection.
func CookiePrivilegedSelection(record *runtimestatev1.CookieSession) readmodel.PrivilegedSelection {
	return storedPrivilegedSelection(record.GetPrivilegedRoles(), record.GetPrivilegedLocalAssignments())
}

func storedPrivilegedSelection(roles []string, local []*evtv1.PrivilegedLocalRole) readmodel.PrivilegedSelection {
	result := readmodel.PrivilegedSelection{Roles: roles}
	for _, a := range local {
		if a.GetRoleName() == "" || a.GetRoleName() == RoleEveryone || evtstream.ValidateScopedRoleTarget(a.GetTarget()) != nil {
			return readmodel.PrivilegedSelection{}
		}
		result.LocalAssignments = append(result.LocalAssignments, readmodel.LocalRoleAssignment{RoleName: a.RoleName, Target: roleTargetFromProto(a.Target)})
	}
	return result
}
