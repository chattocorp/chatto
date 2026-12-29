// SPDX-FileCopyrightText: 2026-present Chatto contributors
// SPDX-License-Identifier: AGPL-3.0-or-later

package core

import (
	"encoding/json"
	"slices"

	"github.com/chattocorp/chatto/cli/internal/evtstream"
	evtv1 "github.com/chattocorp/chatto/cli/internal/pb/chatto/core/evt/v1"
	runtimestatev1 "github.com/chattocorp/chatto/cli/internal/pb/chatto/core/runtime_state/v1"
	"github.com/chattocorp/chatto/cli/internal/readmodel"
)

// MaxPrivilegedAssignments bounds a nested assignment selection on the wire.
const MaxPrivilegedAssignments = 64

// ProtectedRoleAvailability returns the server names and local picker hint
// without materializing the user's entire list of scoped assignments.
func (c *ChattoCore) ProtectedRoleAvailability(userID string) (server []string, local bool) {
	p := c.rbacModel.rbac.Projection()
	p.RLock()
	defer p.RUnlock()
	return p.protectedRolesLocked(userID), p.hasProtectedLocalLocked(userID)
}

func (p *RBACProjection) hasProtectedLocalLocked(userID string) bool {
	for a := range p.assignments.byUser.Find(userID) {
		if a.Server() {
			continue
		}
		if role := p.roles[a.RoleName]; role != nil && role.RequiresShieldMode {
			return true
		}
	}
	return false
}

// ProtectedAssignments returns server assignments first, then scoped ones.
func (c *ChattoCore) ProtectedAssignments(userID string) readmodel.PrivilegedSelection {
	p := c.rbacModel.rbac.Projection()
	var keys readmodel.PrivilegedSelection
	p.RLock()
	for row := range p.assignments.byUser.Find(userID) {
		if role := p.roles[row.RoleName]; role != nil && role.RequiresShieldMode {
			keys = append(keys, row.RoleAssignment)
		}
	}
	p.RUnlock()
	slices.SortFunc(keys, func(a, b RoleAssignment) int {
		if a.Server() != b.Server() {
			if a.Server() {
				return -1
			}
			return 1
		}
		return readmodel.CompareRoleAssignments(a, b)
	})
	return keys
}

// Never resolve resource IDs here. The caller must not learn whether an
// unassigned resource exists.
func (p *RBACProjection) selectProtectedAssignments(userID string, action PrivilegedModeAction, requested readmodel.PrivilegedSelection) (readmodel.PrivilegedSelection, error) {
	p.RLock()
	defer p.RUnlock()
	server := p.protectedRolesLocked(userID)
	if len(server) == 0 && (!requested.HasScope() || !p.hasProtectedLocalLocked(userID)) {
		return nil, ErrPrivilegedModeUnavailable
	}
	if action == ActivateAllPrivilegedRoles {
		return readmodel.ServerSelection(server...), nil
	}
	if action != ActivateSelectedPrivilegedRoles || requested.Empty() {
		return nil, ErrInvalidArgument
	}
	selected := requested.Normalized()
	for _, key := range selected {
		role := p.roles[key.RoleName]
		_, assigned := p.assignments.Get(RoleAssignmentMember{userID, key})
		if !assigned || role == nil || !role.RequiresShieldMode {
			return nil, ErrPermissionDenied
		}
	}
	return selected, nil
}

func validSelection(keys readmodel.PrivilegedSelection) bool {
	if keys.HasScope() && len(keys) > MaxPrivilegedAssignments {
		return false
	}
	for _, a := range keys {
		if a.RoleName == "" || a.RoleName == RoleEveryone || !a.Server() && !validRoleScope(a.Scope) {
			return false
		}
	}
	return true
}

func validRoleScope(s RoleAssignmentScope) bool {
	return !(s.GroupID != "" && (s.RoomID != "" || s.ThreadRootEventID != "")) && evtstream.ValidateScopedRoleTarget(roleScopeProto(s)) == nil
}

func storedAssignment(a RoleAssignment) *evtv1.RbacRoleAssignment {
	return &evtv1.RbacRoleAssignment{RoleName: a.RoleName, Scope: roleScopeProto(a.Scope)}
}

func storedAssignments(keys readmodel.PrivilegedSelection) []*evtv1.RbacRoleAssignment {
	var result []*evtv1.RbacRoleAssignment
	for _, a := range keys {
		result = append(result, storedAssignment(a))
	}
	return result
}

func decodeStoredAssignment(a *evtv1.RbacRoleAssignment) (RoleAssignment, error) {
	if a.GetRoleName() == "" || len(a.ProtoReflect().GetUnknown()) != 0 || a.Scope != nil && (a.RoleName == RoleEveryone || evtstream.ValidateScopedRoleTarget(a.Scope) != nil) {
		return RoleAssignment{}, evtstream.ErrInvalidEvent
	}
	return RoleAssignment{RoleName: a.RoleName, Scope: validatedScope(a.Scope)}, nil
}

// CookiePrivilegedSelection returns the verified cookie's complete selection.
func CookiePrivilegedSelection(record *runtimestatev1.CookieSession) readmodel.PrivilegedSelection {
	return storedPrivilegedSelection(record.GetPrivilegedRoles(), record.GetPrivilegedAssignments())
}

// A 0.6 reader supplied only names. Never combine both representations or
// keep a partial selection when a key is malformed.
func storedPrivilegedSelection(names []string, items []*evtv1.RbacRoleAssignment) readmodel.PrivilegedSelection {
	if len(names) > 0 && len(items) > 0 {
		return nil
	}
	keys := readmodel.ServerSelection(names...)
	for _, a := range items {
		key, err := decodeStoredAssignment(a)
		if err != nil {
			return nil
		}
		keys = append(keys, key)
	}
	if !validSelection(keys) {
		return nil
	}
	return keys.Normalized()
}

// Decode legacy names only at the storage boundary. The next session write
// stores only exact assignments and preserves the original deadline.
func (v *AuthTokenData) UnmarshalJSON(data []byte) error {
	type record AuthTokenData
	var raw struct {
		record
		Names []string `json:"privileged_roles"`
	}
	if err := json.Unmarshal(data, &raw); err != nil {
		return err
	}
	*v = AuthTokenData(raw.record)
	return normalizeSessionSelection(&v.PrivilegedSelection, raw.Names)
}

func (v *RenewableSession) UnmarshalJSON(data []byte) error {
	type record RenewableSession
	var raw struct {
		record
		Names []string `json:"privileged_roles"`
	}
	if err := json.Unmarshal(data, &raw); err != nil {
		return err
	}
	*v = RenewableSession(raw.record)
	return normalizeSessionSelection(&v.PrivilegedSelection, raw.Names)
}

func normalizeSessionSelection(keys *readmodel.PrivilegedSelection, names []string) error {
	if len(names) > 0 {
		if len(*keys) > 0 {
			return ErrInvalidArgument
		}
		*keys = readmodel.ServerSelection(names...)
	}
	if !validSelection(*keys) {
		return ErrInvalidArgument
	}
	*keys = keys.Normalized()
	return nil
}
