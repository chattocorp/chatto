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

// RoleAssignmentScope is shared with the authenticated session selection.
type RoleAssignmentScope = readmodel.RoleAssignmentScope

// RoleAssignment is the shared key for one user.
type RoleAssignment = readmodel.RoleAssignment

// RoleAssignmentMember identifies one exact assignment without private account data.
type RoleAssignmentMember struct {
	UserID string
	RoleAssignment
}

func assignmentMember(userID, name string, scope RoleAssignmentScope) RoleAssignmentMember {
	return RoleAssignmentMember{userID, RoleAssignment{RoleName: name, Scope: scope}}
}

type userRoleScope struct {
	userID string
	scope  RoleAssignmentScope
}

type rbacAssignment struct {
	RoleAssignmentMember
	ownerIssuer string // Provider metadata belongs only to a server assignment.
}

// All-scope indexes serve rosters and deletion. Membership and authority
// reads use an exact scope or the server-only index.
type rbacAssignments struct {
	*table.Table[RoleAssignmentMember, rbacAssignment]
	byUser       *table.Index[string, rbacAssignment]
	byRole       *table.Index[string, rbacAssignment]
	byServerRole *table.Index[string, rbacAssignment]
	byUserScope  *table.Index[userRoleScope, rbacAssignment]
	byResource   *table.Index[RoleAssignmentScope, rbacAssignment]
}

func newRBACAssignments() rbacAssignments {
	rows := table.New(func(a rbacAssignment) RoleAssignmentMember { return a.RoleAssignmentMember })
	return rbacAssignments{
		Table:        rows,
		byUser:       table.NewIndex(rows, func(a rbacAssignment) (string, bool) { return a.UserID, true }),
		byRole:       table.NewIndex(rows, func(a rbacAssignment) (string, bool) { return a.RoleName, true }),
		byServerRole: table.NewIndex(rows, func(a rbacAssignment) (string, bool) { return a.RoleName, a.Server() }),
		byUserScope:  table.NewIndex(rows, func(a rbacAssignment) (userRoleScope, bool) { return userRoleScope{a.UserID, a.Scope}, true }),
		byResource: table.NewIndex(rows, func(a rbacAssignment) (RoleAssignmentScope, bool) {
			scope := a.Scope
			scope.ThreadRootEventID = ""
			return scope, !a.Server()
		}),
	}
}

// RolesAtScope lists the user's roles at one scope, including the server, in name
// order. Callers must resolve ancestry and activation for the requested action.
func (p *RBACProjection) RolesAtScope(userID string, target RoleAssignmentScope) []string {
	p.RLock()
	defer p.RUnlock()
	key := userRoleScope{userID, target}
	names := make([]string, 0, p.assignments.byUserScope.Count(key))
	for a := range p.assignments.byUserScope.Find(key) {
		names = append(names, a.RoleName)
	}
	slices.Sort(names)
	return names
}

// validatedScope is called only after event, selection or snapshot validation.
func validatedScope(t *evtv1.RbacRoleAssignmentScope) RoleAssignmentScope {
	return RoleAssignmentScope{
		GroupID:           t.GetGroupId(),
		RoomID:            cmp.Or(t.GetRoomId(), t.GetThread().GetRoomId()),
		ThreadRootEventID: t.GetThread().GetRootEventId(),
	}
}

func roleScopeProto(target RoleAssignmentScope) *evtv1.RbacRoleAssignmentScope {
	if target == (RoleAssignmentScope{}) {
		return nil
	}
	t := &evtv1.RbacRoleAssignmentScope{}
	switch {
	case target.GroupID != "":
		t.Target = &evtv1.RbacRoleAssignmentScope_GroupId{GroupId: target.GroupID}
	case target.ThreadRootEventID != "":
		t.Target = &evtv1.RbacRoleAssignmentScope_Thread{Thread: &evtv1.RbacThreadTarget{RoomId: target.RoomID, RootEventId: target.ThreadRootEventID}}
	default:
		t.Target = &evtv1.RbacRoleAssignmentScope_RoomId{RoomId: target.RoomID}
	}
	return t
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
	for a := range p.assignments.byUser.Find(userID) {
		if a.Server() {
			continue
		}
		if roleName == RoleEveryone || a.RoleName == roleName || groupID != "" && a.Scope.GroupID == groupID || roomID != "" && a.Scope.RoomID == roomID {
			return true
		}
	}
	return false
}

func (p *RBACProjection) userHasThreadAssignment(userID, roomID, rootID string) bool {
	p.RLock()
	defer p.RUnlock()
	return p.assignments.byUserScope.Count(userRoleScope{userID, RoleAssignmentScope{RoomID: roomID, ThreadRootEventID: rootID}}) != 0
}

// hasAssignedThreadInRoom avoids scanning room activity for a restricted
// reader with no thread assignment. It includes inactive protected roles.
func (p *RBACProjection) hasAssignedThreadInRoom(userID, roomID string) bool {
	p.RLock()
	defer p.RUnlock()
	for a := range p.assignments.byUser.Find(userID) {
		if a.Scope.RoomID == roomID && a.Scope.ThreadRootEventID != "" {
			return true
		}
	}
	return false
}
