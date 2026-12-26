// SPDX-FileCopyrightText: 2026-present Chatto contributors
// SPDX-License-Identifier: AGPL-3.0-or-later

package readmodel

import (
	"cmp"
	"encoding/json"
	"slices"
)

// RoleAssignmentTarget identifies a group, a room or a thread by room and
// root event. The zero value is invalid for a local assignment.
type RoleAssignmentTarget struct {
	GroupID           string `json:"group_id,omitempty"`
	RoomID            string `json:"room_id,omitempty"`
	ThreadRootEventID string `json:"thread_root_event_id,omitempty"`
}

// LocalRoleAssignment is an exact key for the user of the enclosing session.
type LocalRoleAssignment struct {
	RoleName string               `json:"role_name"`
	Target   RoleAssignmentTarget `json:"target"`
}

// CompareLocalAssignments defines the order for storage and pagination.
func CompareLocalAssignments(a, b LocalRoleAssignment) int {
	return cmp.Or(
		cmp.Compare(a.RoleName, b.RoleName),
		cmp.Compare(a.Target.GroupID, b.Target.GroupID),
		cmp.Compare(a.Target.RoomID, b.Target.RoomID),
		cmp.Compare(a.Target.ThreadRootEventID, b.Target.ThreadRootEventID),
	)
}

// PrivilegedSelection is immutable after activation. Its JSON fields are part
// of the cookie and renewable session contracts. Legacy names are server-only.
type PrivilegedSelection struct {
	Roles            []string              `json:"privileged_roles,omitempty"`
	LocalAssignments []LocalRoleAssignment `json:"privileged_local_assignments,omitempty"`
}

// Normalized returns a sorted selection without duplicates or shared slices.
func (s PrivilegedSelection) Normalized() PrivilegedSelection {
	roles := slices.Clone(s.Roles)
	slices.Sort(roles)
	local := slices.Clone(s.LocalAssignments)
	slices.SortFunc(local, CompareLocalAssignments)
	return PrivilegedSelection{Roles: slices.Compact(roles), LocalAssignments: slices.Compact(local)}
}

// Empty reports whether no assignment was selected.
func (s PrivilegedSelection) Empty() bool { return len(s.Roles) == 0 && len(s.LocalAssignments) == 0 }

// Equal compares two normalized selections.
func (s PrivilegedSelection) Equal(other PrivilegedSelection) bool {
	return slices.Equal(s.Roles, other.Roles) && slices.Equal(s.LocalAssignments, other.LocalAssignments)
}

// Key is a comparable, unambiguous identity for realtime visibility sharing.
func (s PrivilegedSelection) Key() string {
	if s.Empty() {
		return ""
	}
	// Only strings and slices of strings or structs can occur in the selection.
	key, err := json.Marshal(s)
	if err != nil {
		panic(err)
	}
	return string(key)
}

// Allows checks the exact assignment. A zero target means server scope.
func (s PrivilegedSelection) Allows(role string, target RoleAssignmentTarget) bool {
	if target == (RoleAssignmentTarget{}) {
		return slices.Contains(s.Roles, role)
	}
	return slices.Contains(s.LocalAssignments, LocalRoleAssignment{RoleName: role, Target: target})
}
