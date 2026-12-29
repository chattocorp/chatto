// SPDX-FileCopyrightText: 2026-present Chatto contributors
// SPDX-License-Identifier: AGPL-3.0-or-later

package readmodel

import (
	"bytes"
	"cmp"
	"encoding/json"
	"errors"
	"slices"
)

// RoleAssignmentScope identifies a group, room or thread. Only the zero
// value represents the server. Validate presence before reducing wire data.
type RoleAssignmentScope struct {
	GroupID           string `json:"group_id,omitempty"`
	RoomID            string `json:"room_id,omitempty"`
	ThreadRootEventID string `json:"thread_root_event_id,omitempty"`
}

// RoleAssignment is the comparable key shared by projections and sessions.
type RoleAssignment struct {
	RoleName string              `json:"role_name"`
	Scope    RoleAssignmentScope `json:"scope,omitzero"`
}

func (a RoleAssignment) Server() bool { return a.Scope == (RoleAssignmentScope{}) }

// CompareRoleAssignments orders exact keys by role name and scope IDs.
func CompareRoleAssignments(a, b RoleAssignment) int {
	return cmp.Or(cmp.Compare(a.RoleName, b.RoleName), cmp.Compare(a.Scope.GroupID, b.Scope.GroupID), cmp.Compare(a.Scope.RoomID, b.Scope.RoomID), cmp.Compare(a.Scope.ThreadRootEventID, b.Scope.ThreadRootEventID))
}

// PrivilegedSelection is an immutable selection of exact assignment keys.
type PrivilegedSelection []RoleAssignment

// ServerSelection converts a legacy server-only name list at the boundary.
func ServerSelection(names ...string) PrivilegedSelection {
	var keys PrivilegedSelection
	for _, name := range names {
		keys = append(keys, RoleAssignment{RoleName: name})
	}
	return keys
}

// Normalized returns a sorted selection without duplicates or shared storage.
func (s PrivilegedSelection) Normalized() PrivilegedSelection {
	keys := slices.Clone(s)
	slices.SortFunc(keys, CompareRoleAssignments)
	return slices.Compact(keys)
}

func (s PrivilegedSelection) Empty() bool { return len(s) == 0 }

func (s PrivilegedSelection) HasScope() bool {
	for _, a := range s {
		if !a.Server() {
			return true
		}
	}
	return false
}

func (s PrivilegedSelection) Equal(other PrivilegedSelection) bool {
	return slices.Equal(s, other) || slices.Equal(s.Normalized(), other.Normalized())
}

// Key identifies an exact set for realtime visibility sharing.
func (s PrivilegedSelection) Key() string {
	if s.Empty() {
		return ""
	}
	key, err := json.Marshal(s.Normalized())
	if err != nil {
		panic(err)
	}
	return string(key)
}

func (s PrivilegedSelection) Allows(a RoleAssignment) bool { return slices.Contains(s, a) }

// UnmarshalJSON rejects unknown fields inside a stored selection. A dropped
// field could turn a thread into a room or a room into the whole server.
func (s *PrivilegedSelection) UnmarshalJSON(data []byte) error {
	var keys []RoleAssignment
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&keys); err != nil {
		return err
	}
	*s = keys
	return nil
}

// UnmarshalJSON distinguishes an absent or null scope from a damaged key.
func (s *RoleAssignmentScope) UnmarshalJSON(data []byte) error {
	var fields map[string]string
	if err := json.Unmarshal(data, &fields); err != nil {
		return err
	}
	if fields == nil {
		*s = RoleAssignmentScope{}
		return nil
	}
	scope := RoleAssignmentScope{GroupID: fields["group_id"], RoomID: fields["room_id"], ThreadRootEventID: fields["thread_root_event_id"]}
	if !(len(fields) == 1 && (scope.GroupID != "" || scope.RoomID != "") || len(fields) == 2 && scope.RoomID != "" && scope.ThreadRootEventID != "") {
		return errors.New("invalid role assignment scope")
	}
	*s = scope
	return nil
}
