// SPDX-FileCopyrightText: 2026-present Chatto contributors
// SPDX-License-Identifier: AGPL-3.0-or-later

package evtstream

import (
	"fmt"
	"strings"

	evtv1 "github.com/chattocorp/chatto/cli/internal/pb/chatto/core/evt/v1"
)

// ValidateRoleChange checks local assignments before append and replay.
// A missing target preserves the server semantics of all pre-0.7 records.
func ValidateRoleChange(event *evtv1.Event) error {
	switch e := event.GetEvent().(type) {
	case *evtv1.Event_RbacRoleAssigned:
		a := e.RbacRoleAssigned
		return validateRoleChange(a.GetUserId(), a.GetRoleName(), a.GetTarget(), a.GetReason())
	case *evtv1.Event_RbacRoleRevoked:
		a := e.RbacRoleRevoked
		return validateRoleChange(a.GetUserId(), a.GetRoleName(), a.GetTarget(), a.GetReason())
	}
	return nil
}

func validateRoleChange(userID, role string, target *evtv1.RbacRoleAssignmentTarget, reason *evtv1.RbacRoleChangeReason) error {
	if target == nil {
		return nil
	}
	if reason != nil {
		return fmt.Errorf("%w: automatic role changes require server scope", ErrInvalidEvent)
	}
	return ValidateScopedRoleAssignment(userID, role, target)
}

// ValidateScopedRoleAssignment checks the local key shared by events and snapshots.
func ValidateScopedRoleAssignment(userID, role string, target *evtv1.RbacRoleAssignmentTarget) error {
	if userID == "" || role == "" || role == "everyone" {
		return fmt.Errorf("%w: invalid scoped role assignment", ErrInvalidEvent)
	}
	return ValidateScopedRoleTarget(target)
}

// ValidateScopedRoleTarget rejects empty, unknown and reserved local targets.
func ValidateScopedRoleTarget(t *evtv1.RbacRoleAssignmentTarget) error {
	var id string
	switch target := t.GetTarget().(type) {
	case *evtv1.RbacRoleAssignmentTarget_GroupId:
		id = target.GroupId
	case *evtv1.RbacRoleAssignmentTarget_RoomId:
		id = target.RoomId
	case *evtv1.RbacRoleAssignmentTarget_Thread:
		if target.Thread.GetRootEventId() != "" && len(target.Thread.ProtoReflect().GetUnknown()) == 0 {
			id = target.Thread.GetRoomId()
		}
	}
	if id == "" || id == RBACServerID || id == RBACDMID || strings.ContainsAny(id, ".>* \t\r\n") || len(t.ProtoReflect().GetUnknown()) != 0 {
		return fmt.Errorf("%w: invalid scoped role target", ErrInvalidEvent)
	}
	return nil
}
