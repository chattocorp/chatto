// SPDX-FileCopyrightText: 2026-present Chatto contributors
// SPDX-License-Identifier: AGPL-3.0-or-later

package core

import (
	"cmp"
	"slices"
	"strings"

	evtv1 "github.com/chattocorp/chatto/cli/internal/pb/chatto/core/evt/v1"
	"github.com/chattocorp/chatto/pkg/events/table"
)

// RoleAssignmentTarget identifies a group, a room or a thread. Set GroupID
// alone, RoomID alone, or RoomID and ThreadRootEventID together. The zero
// value never selects a server assignment.
type RoleAssignmentTarget struct {
	GroupID           string
	RoomID            string
	ThreadRootEventID string
}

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
	byUserTarget *table.Index[userRoleTarget, scopedRoleAssignment]
	byRole       *table.Index[string, scopedRoleAssignment]
	byUser       *table.Index[string, scopedRoleAssignment]
}

func newScopedRoleAssignments() scopedRoleAssignments {
	rows := table.New(func(a scopedRoleAssignment) scopedRoleAssignment { return a })
	return scopedRoleAssignments{
		Table:        rows,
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
	t := a.GetTarget()
	return scopedRoleAssignment{a.GetUserId(), a.GetRoleName(), RoleAssignmentTarget{
		GroupID:           t.GetGroupId(),
		RoomID:            cmp.Or(t.GetRoomId(), t.GetThread().GetRoomId()),
		ThreadRootEventID: t.GetThread().GetRootEventId(),
	}}
}

func (a scopedRoleAssignment) toProto() *evtv1.RbacScopedRoleAssignment {
	t := &evtv1.RbacRoleAssignmentTarget{}
	switch {
	case a.target.GroupID != "":
		t.Target = &evtv1.RbacRoleAssignmentTarget_GroupId{GroupId: a.target.GroupID}
	case a.target.ThreadRootEventID != "":
		t.Target = &evtv1.RbacRoleAssignmentTarget_Thread{Thread: &evtv1.RbacThreadTarget{RoomId: a.target.RoomID, RootEventId: a.target.ThreadRootEventID}}
	default:
		t.Target = &evtv1.RbacRoleAssignmentTarget_RoomId{RoomId: a.target.RoomID}
	}
	return &evtv1.RbacScopedRoleAssignment{UserId: a.userID, RoleName: a.roleName, Target: t}
}

func compareScopedRoles(a, b scopedRoleAssignment) int {
	return cmp.Or(
		strings.Compare(a.userID, b.userID),
		strings.Compare(a.roleName, b.roleName),
		strings.Compare(a.target.GroupID, b.target.GroupID),
		strings.Compare(a.target.RoomID, b.target.RoomID),
		strings.Compare(a.target.ThreadRootEventID, b.target.ThreadRootEventID),
	)
}
