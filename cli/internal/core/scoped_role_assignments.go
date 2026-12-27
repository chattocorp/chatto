// SPDX-FileCopyrightText: 2026-present Chatto contributors
// SPDX-License-Identifier: AGPL-3.0-or-later

package core

import (
	"cmp"
	"slices"

	"github.com/chattocorp/chatto/cli/internal/readmodel"

	evtv1 "github.com/chattocorp/chatto/cli/internal/pb/chatto/core/evt/v1"
	"github.com/chattocorp/chatto/pkg/events/table"
)

// RoleAssignmentTarget is shared with the authenticated session selection.
type RoleAssignmentTarget = readmodel.RoleAssignmentTarget

type scopedRoleAssignment struct {
	userID   string
	roleName string
	target   RoleAssignmentTarget
}

type userRoleTarget struct {
	userID string
	target RoleAssignmentTarget
}

// Keep local rows out of every server index. A room owner must never appear
// as a server owner, including during provider reconciliation and boot.
type scopedRoleAssignments struct {
	*table.Table[scopedRoleAssignment, scopedRoleAssignment]
	// A room deletion also removes every assignment on its threads.
	byResource   *table.Index[RoleAssignmentTarget, scopedRoleAssignment]
	byUserTarget *table.Index[userRoleTarget, scopedRoleAssignment]
	byRole       *table.Index[string, scopedRoleAssignment]
	byUser       *table.Index[string, scopedRoleAssignment]
}

func newScopedRoleAssignments() scopedRoleAssignments {
	rows := table.New(func(a scopedRoleAssignment) scopedRoleAssignment { return a })
	return scopedRoleAssignments{
		Table: rows,
		byResource: table.NewIndex(rows, func(a scopedRoleAssignment) (RoleAssignmentTarget, bool) {
			return RoleAssignmentTarget{GroupID: a.target.GroupID, RoomID: a.target.RoomID}, true
		}),
		byUserTarget: table.NewIndex(rows, func(a scopedRoleAssignment) (userRoleTarget, bool) { return userRoleTarget{a.userID, a.target}, true }),
		byRole:       table.NewIndex(rows, func(a scopedRoleAssignment) (string, bool) { return a.roleName, true }),
		byUser:       table.NewIndex(rows, func(a scopedRoleAssignment) (string, bool) { return a.userID, true }),
	}
}

// ScopedRoles lists the user's roles at exactly one local target, in name
// order. Callers must resolve ancestry and activation for the requested action.
func (p *RBACProjection) ScopedRoles(userID string, target RoleAssignmentTarget) []string {
	p.RLock()
	defer p.RUnlock()
	var names []string
	for a := range p.scopedAssignments.byUserTarget.Find(userRoleTarget{userID, target}) {
		names = append(names, a.roleName)
	}
	slices.Sort(names)
	return names
}

// The caller must validate the key before converting it.
func scopedRoleFromProto(a *evtv1.RbacScopedRoleAssignment) scopedRoleAssignment {
	return scopedRoleAssignment{a.GetUserId(), a.GetRoleName(), roleTargetFromProto(a.GetTarget())}
}

func roleTargetFromProto(t *evtv1.RbacRoleAssignmentTarget) RoleAssignmentTarget {
	return RoleAssignmentTarget{
		GroupID:           t.GetGroupId(),
		RoomID:            cmp.Or(t.GetRoomId(), t.GetThread().GetRoomId()),
		ThreadRootEventID: t.GetThread().GetRootEventId(),
	}
}

func (a scopedRoleAssignment) toProto() *evtv1.RbacScopedRoleAssignment {
	return &evtv1.RbacScopedRoleAssignment{UserId: a.userID, RoleName: a.roleName, Target: roleTargetProto(a.target)}
}

func roleTargetProto(target RoleAssignmentTarget) *evtv1.RbacRoleAssignmentTarget {
	t := &evtv1.RbacRoleAssignmentTarget{}
	switch {
	case target.GroupID != "":
		t.Target = &evtv1.RbacRoleAssignmentTarget_GroupId{GroupId: target.GroupID}
	case target.ThreadRootEventID != "":
		t.Target = &evtv1.RbacRoleAssignmentTarget_Thread{Thread: &evtv1.RbacThreadTarget{RoomId: target.RoomID, RootEventId: target.ThreadRootEventID}}
	default:
		t.Target = &evtv1.RbacRoleAssignmentTarget_RoomId{RoomId: target.RoomID}
	}
	return t
}

func (a scopedRoleAssignment) local() readmodel.LocalRoleAssignment {
	return readmodel.LocalRoleAssignment{RoleName: a.roleName, Target: a.target}
}

func compareScopedRoles(a, b scopedRoleAssignment) int {
	return cmp.Or(cmp.Compare(a.userID, b.userID), readmodel.CompareLocalAssignments(a.local(), b.local()))
}

// LocalRoleAccessChanged reports whether a public role change or room move
// can affect the viewer through an assignment absent from server badges.
func (c *ChattoCore) LocalRoleAccessChanged(userID string, event *evtv1.Event, roleName string) bool {
	var groupID, roomID string
	switch {
	case event.GetRoomAddedToGroup() != nil:
		groupID, roomID = event.GetRoomAddedToGroup().GetGroupId(), event.GetRoomAddedToGroup().GetRoomId()
	case event.GetRoomRemovedFromGroup() != nil:
		groupID, roomID = event.GetRoomRemovedFromGroup().GetGroupId(), event.GetRoomRemovedFromGroup().GetRoomId()
	case roleName == "":
		return false
	}
	if bot, owner, _ := c.userModel.isBotAndOwner(userID); bot {
		userID = owner
	}
	p := c.rbacModel.rbac.Projection()
	p.RLock()
	defer p.RUnlock()
	for a := range p.scopedAssignments.byUser.Find(userID) {
		if roleName == RoleEveryone || a.roleName == roleName || groupID != "" && a.target.GroupID == groupID || roomID != "" && a.target.RoomID == roomID {
			return true
		}
	}
	return false
}

func (p *RBACProjection) userHasThreadAssignment(userID, roomID, rootID string) bool {
	p.RLock()
	defer p.RUnlock()
	return p.scopedAssignments.byUserTarget.Count(userRoleTarget{userID, RoleAssignmentTarget{RoomID: roomID, ThreadRootEventID: rootID}}) != 0
}

// hasAssignedThreadInRoom avoids scanning room activity for a restricted
// reader with no thread assignment. It includes inactive protected roles.
func (p *RBACProjection) hasAssignedThreadInRoom(userID, roomID string) bool {
	p.RLock()
	defer p.RUnlock()
	for a := range p.scopedAssignments.byUser.Find(userID) {
		if a.target.RoomID == roomID && a.target.ThreadRootEventID != "" {
			return true
		}
	}
	return false
}
