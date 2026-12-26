// SPDX-FileCopyrightText: 2026-present Chatto contributors
// SPDX-License-Identifier: AGPL-3.0-or-later

package evtstream

import (
	"encoding/binary"
	"fmt"
	"strings"

	"google.golang.org/protobuf/proto"

	evtv1 "github.com/chattocorp/chatto/cli/internal/pb/chatto/core/evt/v1"
)

// Scoped events start with field zero (invalid protobuf), then the required
// reader version as a uvarint. A pre-frame projector must stop: silently
// skipping a role with a denial can expose messages. All other EVT records
// retain their original protobuf encoding.
const scopedRoleReaderVersion = 1

func marshalEvent(event *evtv1.Event) ([]byte, error) {
	var prefix []byte
	if assignment, scoped := ScopedRoleAssignment(event); scoped {
		if err := ValidateScopedRoleAssignment(assignment); err != nil {
			return nil, err
		}
		prefix = binary.AppendUvarint([]byte{0}, scopedRoleReaderVersion)
	}
	return proto.MarshalOptions{}.MarshalAppend(prefix, event)
}

// DecodeEvent reads one durable EVT record, including the version prefix
// when required. Never use a partial event after a decode error.
func DecodeEvent(data []byte, event *evtv1.Event) error {
	framed := len(data) > 0 && data[0] == 0
	if framed {
		version, n := binary.Uvarint(data[1:])
		if n <= 0 || version != scopedRoleReaderVersion {
			return fmt.Errorf("%w: unsupported or invalid EVT reader version", ErrInvalidEvent)
		}
		data = data[1+n:]
	}
	if err := proto.Unmarshal(data, event); err != nil {
		return err
	}
	assignment, scoped := ScopedRoleAssignment(event)
	if framed != scoped {
		return fmt.Errorf("%w: EVT frame does not match payload", ErrInvalidEvent)
	}
	if scoped {
		if event.GetId() == "" {
			return fmt.Errorf("%w: missing scoped event ID", ErrInvalidEvent)
		}
		return ValidateScopedRoleAssignment(assignment)
	}
	return nil
}

// ScopedRoleAssignment identifies both scoped variants, even if the required
// assignment is missing. A missing assignment must never imply server scope.
func ScopedRoleAssignment(event *evtv1.Event) (*evtv1.RbacScopedRoleAssignment, bool) {
	switch e := event.GetEvent().(type) {
	case *evtv1.Event_RbacScopedRoleAssigned:
		return e.RbacScopedRoleAssigned.GetAssignment(), true
	case *evtv1.Event_RbacScopedRoleRevoked:
		return e.RbacScopedRoleRevoked.GetAssignment(), true
	}
	return nil, false
}

// ValidateScopedRoleAssignment checks the stored key for both EVT and
// snapshots. The command must check the actual user, role and target.
func ValidateScopedRoleAssignment(a *evtv1.RbacScopedRoleAssignment) error {
	if a.GetUserId() == "" || a.GetRoleName() == "" || a.GetRoleName() == "everyone" {
		return fmt.Errorf("%w: invalid scoped role assignment", ErrInvalidEvent)
	}
	return ValidateScopedRoleTarget(a.GetTarget())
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
