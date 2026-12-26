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

// ProtectedAssignments reads the eligible server names and optional local
// keys under one projection lock. Local keys never enter the server list.
func (c *ChattoCore) ProtectedAssignments(userID string, includeLocal bool) readmodel.PrivilegedSelection {
	p := c.rbacModel.rbac.Projection()
	p.RLock()
	defer p.RUnlock()
	available := readmodel.PrivilegedSelection{Roles: p.protectedRolesLocked(userID)}
	if includeLocal {
		for a := range p.scopedAssignments.byUser.Find(userID) {
			if role := p.roles[a.roleName]; role != nil && role.RequiresShieldMode {
				available.LocalAssignments = append(available.LocalAssignments, a.local())
			}
		}
		slices.SortFunc(available.LocalAssignments, readmodel.CompareLocalAssignments)
	}
	return available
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
