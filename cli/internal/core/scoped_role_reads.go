// SPDX-FileCopyrightText: 2026-present Chatto contributors
// SPDX-License-Identifier: AGPL-3.0-or-later

package core

import (
	"cmp"
	"context"
	"errors"
	"iter"
	"slices"

	"github.com/chattocorp/chatto/cli/internal/readmodel"
)

// A roster or trace can reveal private assignments after a move or
// revocation. Catch up before taking the shared read barrier.
func (c *ChattoCore) readLocalRoles(ctx context.Context, read func(context.Context, uint64) error) error {
	if err := c.roomModel.waitForContentCurrent(ctx); err != nil {
		return err
	}
	return c.ReadServerContentView(ctx, read)
}

// A supplied thread must have a verified root in this room. If the root
// no longer qualifies, only existing assignments remain manageable.
func (m scopedRoleManager) readAccess(ctx context.Context, key RoleAssignmentScope) (scopedRoleAccess, bool, error) {
	access, err := m.access(ctx, key, true)
	if err != nil || key.ThreadRootEventID == "" {
		return access, err == nil, err
	}
	_, err = m.core.assignmentTarget(ctx, key, false)
	if errors.Is(err, ErrNotFound) {
		if m.core.rbacModel.rbac.Projection().hasThreadAssignment(key) {
			return access, false, nil
		}
		if !m.serverAssigner {
			return scopedRoleAccess{}, false, ErrPermissionDenied
		}
	}
	return access, err == nil, err
}

func (p *RBACProjection) hasThreadAssignment(key RoleAssignmentScope) bool {
	p.RLock()
	defer p.RUnlock()
	for row := range p.assignments.byResource.Find(RoleAssignmentScope{RoomID: key.RoomID}) {
		if row.Scope == key {
			return true
		}
	}
	return false
}

// RoleAssignmentFilter selects the intersection of the nonempty fields. At least
// one filter is required. Scope matches only the exact assignment.
type RoleAssignmentFilter struct {
	UserID, RoleName string
	Scope            *RoleAssignmentScope
	ScopedOnly       bool
}

// Copy candidates before resolving authority. The resolver also locks RBAC.
func (p *RBACProjection) roleAssignmentCandidates(filter RoleAssignmentFilter, server bool) []RoleAssignmentMember {
	p.RLock()
	defer p.RUnlock()
	var rows iter.Seq[rbacAssignment]
	switch {
	case filter.Scope != nil && filter.UserID != "":
		rows = p.assignments.byUserScope.Find(userRoleScope{filter.UserID, *filter.Scope})
	case filter.UserID != "":
		rows = p.assignments.byUser.Find(filter.UserID)
	case filter.Scope != nil:
		key := *filter.Scope
		key.ThreadRootEventID = ""
		rows = p.assignments.byResource.Find(key)
	default:
		rows = p.assignments.byRole.Find(filter.RoleName)
	}
	var candidates []RoleAssignmentMember
	for a := range rows {
		if filter.Scope != nil && a.Scope != *filter.Scope || filter.RoleName != "" && a.RoleName != filter.RoleName {
			continue
		}
		if a.RoleName == RoleEveryone || (a.Server() && (!server || filter.ScopedOnly)) {
			continue
		}
		candidates = append(candidates, a.RoleAssignmentMember)
	}
	return candidates
}

// ListRoleAssignments filters before pagination so hidden assignments
// cannot affect the total, order or page boundaries.
func (c *ChattoCore) ListRoleAssignments(ctx context.Context, actor string, filter RoleAssignmentFilter, limit, offset int) ([]RoleAssignmentMember, int, error) {
	if (filter.UserID == "" && filter.RoleName == "" && filter.Scope == nil) || limit < 1 || limit > 100 || offset < 0 {
		return nil, 0, ErrInvalidArgument
	}
	var visible []RoleAssignmentMember
	err := c.readLocalRoles(ctx, func(ctx context.Context, _ uint64) error {
		manager, err := c.scopedRoleManager(ctx, actor)
		if err != nil {
			return err
		}
		allowed := make(map[RoleAssignmentScope]bool)
		if filter.Scope != nil {
			if _, _, err := manager.readAccess(ctx, *filter.Scope); err != nil {
				return err
			}
			allowed[*filter.Scope] = true
		}
		candidates := c.rbacModel.rbac.Projection().roleAssignmentCandidates(filter, manager.serverAssigner)
		visible = candidates[:0]
		for _, row := range candidates {
			if err := ctx.Err(); err != nil {
				return err
			}
			target := row.Scope
			if target == (RoleAssignmentScope{}) {
				if bot, _, exists := c.userModel.isBotAndOwner(row.UserID); exists && !bot {
					visible = append(visible, row)
				}
				continue
			}
			if _, ok := allowed[target]; !ok {
				_, err := manager.access(ctx, target, true)
				if err != nil && !errors.Is(err, ErrPermissionDenied) && !errors.Is(err, ErrNotFound) && !errors.Is(err, ErrRoomGroupNotFound) {
					return err
				}
				allowed[target] = err == nil
			}
			if allowed[target] {
				visible = append(visible, row)
			}
		}
		return nil
	})
	if err != nil {
		return nil, 0, err
	}
	slices.SortFunc(visible, func(a, b RoleAssignmentMember) int {
		return cmp.Or(readmodel.CompareRoleAssignments(a.RoleAssignment, b.RoleAssignment), cmp.Compare(a.UserID, b.UserID))
	})
	total := len(visible)
	start := min(offset, total)
	return slices.Clone(visible[start : start+min(limit, total-start)]), total, nil
}

// GetUserRoleAssignments reads the same content generation for the
// caller's authority, the user's assignments and every delegation check.
func (c *ChattoCore) GetUserRoleAssignments(ctx context.Context, actor, userID string, target RoleAssignmentScope) (*UserRoleAssignments, error) {
	if target == (RoleAssignmentScope{}) {
		return c.serverRoleAssignments(ctx, actor, userID)
	}
	var result *UserRoleAssignments
	err := c.readLocalRoles(ctx, func(ctx context.Context, _ uint64) error {
		manager, err := c.scopedRoleManager(ctx, actor)
		if err != nil {
			return err
		}
		access, assignable, err := manager.readAccess(ctx, target)
		if err != nil {
			return err
		}
		if userID == "" {
			return ErrInvalidArgument
		}
		if err := c.requireHumanAssignee(userID); err != nil {
			return err
		}
		access.grants = make(map[delegationCheck]bool)
		p := c.rbacModel.rbac.Projection()
		out := &UserRoleAssignments{UserID: userID, Scope: target, RoleNames: p.RolesAtScope(userID, target)}
		for _, role := range p.ListRoles() {
			if err := ctx.Err(); err != nil {
				return err
			}
			if role.Name == RoleEveryone {
				continue
			}
			if assignable {
				if err := access.authorize(ctx, userID, role.Name, false); err == nil {
					out.AssignableRoleNames = append(out.AssignableRoleNames, role.Name)
				} else if !errors.Is(err, ErrPermissionDenied) {
					return err
				}
			}
			if err := access.authorize(ctx, userID, role.Name, true); err == nil {
				out.RevocableRoleNames = append(out.RevocableRoleNames, role.Name)
			} else if !errors.Is(err, ErrPermissionDenied) {
				return err
			}
		}
		result = out
		return nil
	})
	return result, err
}
