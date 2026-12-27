// SPDX-FileCopyrightText: 2026-present Chatto contributors
// SPDX-License-Identifier: AGPL-3.0-or-later

package core

import (
	"context"
	"errors"

	"github.com/chattocorp/chatto/cli/internal/evtstream"
)

// assignmentTarget runs in the content view. A local command never falls
// back to server scope. Use the stored root and the thread's own room,
// independently of the message to which a reply is attributed.
func (c *ChattoCore) assignmentTarget(ctx context.Context, key RoleAssignmentTarget, revoke bool) (permissionTarget, error) {
	if key.GroupID != "" && (key.RoomID != "" || key.ThreadRootEventID != "") ||
		evtstream.ValidateScopedRoleTarget(roleTargetProto(key)) != nil {
		return permissionTarget{}, ErrInvalidArgument
	}
	t, err := c.PermResolver().target(ctx, KindChannel, key.RoomID, key.GroupID)
	if err != nil {
		return permissionTarget{}, err
	}
	if t.groupID == "" {
		return permissionTarget{}, ErrNotFound
	}
	if t.roomID != "" {
		if _, err := c.roomModel.GetRoomGroup(ctx, t.groupID); err != nil {
			return permissionTarget{}, err
		}
	}
	// Retraction does not revoke a thread assignment. A containing room
	// manager must still be able to remove the exact stored row.
	if root := key.ThreadRootEventID; root != "" && !revoke {
		entry, ok := c.roomModel.timelineEntry(root)
		if !ok || entry.RoomID != t.roomID || !entry.IsMessagePost() || entry.InThreadEventID != "" || entry.EchoOfEventID != "" ||
			!c.roomModel.threads.Projection().threadInRoom(t.roomID, root) {
			return permissionTarget{}, ErrNotFound
		}
	}
	t.threadRootEventID = key.ThreadRootEventID
	return t, nil
}

func (p *ThreadProjection) threadInRoom(roomID, rootID string) bool {
	p.RLock()
	defer p.RUnlock()
	summary := p.summaryLocked(rootID)
	return summary != nil && p.principalIDs.Resolve(summary.room) == roomID
}

// checkDelegation visits the target and all distinct decision contexts it
// covers. Only a thread with an assignment for the actor can give the actor
// less authority than its room. Never enumerate messages or all threads.
func (c *ChattoCore) checkDelegation(ctx context.Context, actor string, t permissionTarget, check func(permissionTarget) error) error {
	if err := check(t); err != nil || t.threadRootEventID != "" {
		return err
	}
	if t.roomID == "" {
		group, err := c.roomModel.GetRoomGroup(ctx, t.groupID)
		if err != nil {
			return err
		}
		for _, room := range group.GetRoomIds() {
			if err := check(permissionTarget{kind: KindChannel, groupID: t.groupID, roomID: room}); err != nil {
				return err
			}
		}
	}
	for key := range c.rbacModel.rbac.Projection().assignedThreads(actor, t.roomID) {
		if (t.roomID == "" || t.roomID == key.RoomID) && c.roomModel.roomGroupForRoom(key.RoomID) == t.groupID {
			if err := check(permissionTarget{kind: KindChannel, groupID: t.groupID, roomID: key.RoomID, threadRootEventID: key.ThreadRootEventID}); err != nil {
				return err
			}
		}
	}
	return nil
}

func (p *RBACProjection) assignedThreads(userID, roomID string) map[RoleAssignmentTarget]struct{} {
	p.RLock()
	defer p.RUnlock()
	var threads map[RoleAssignmentTarget]struct{}
	for a := range p.scopedAssignments.byUser.Find(userID) {
		if a.target.ThreadRootEventID != "" && (roomID == "" || a.target.RoomID == roomID) {
			if threads == nil {
				threads = make(map[RoleAssignmentTarget]struct{})
			}
			threads[a.target] = struct{}{}
		}
	}
	return threads
}

// A scopedRoleManager is valid only inside the content view that created it.
// The same target gate protects roster reads, hints and commands.
type scopedRoleManager struct {
	core           *ChattoCore
	actor          string
	serverAssigner bool
}

func (c *ChattoCore) scopedRoleManager(ctx context.Context, actor string) (scopedRoleManager, error) {
	if err := requireAuthenticatedActor(actor); err != nil {
		return scopedRoleManager{}, err
	}
	if !c.userModel.activeHuman(actor) {
		return scopedRoleManager{}, ErrPermissionDenied
	}
	server := c.PermResolver().resolveHuman(ctx, actor, permissionTarget{kind: KindChannel}, PermRoleAssign)
	return scopedRoleManager{c, actor, server.state == DecisionAllow}, nil
}

type scopedRoleAccess struct {
	scopedRoleManager
	target permissionTarget
	owner  bool
	// Hints check many roles against the same actor in one view.
	grants map[delegationCheck]bool
}

type delegationCheck struct {
	target     permissionTarget
	permission Permission
}

func (m scopedRoleManager) access(ctx context.Context, key RoleAssignmentTarget, revoke bool) (scopedRoleAccess, error) {
	t, err := m.core.assignmentTarget(ctx, key, revoke)
	if err != nil {
		if !m.serverAssigner && (errors.Is(err, ErrNotFound) || errors.Is(err, ErrRoomGroupNotFound)) {
			return scopedRoleAccess{}, ErrPermissionDenied
		}
		return scopedRoleAccess{}, err
	}
	assign := m.core.PermResolver().resolveHuman(ctx, m.actor, t, PermRoleAssign)
	if assign.state != DecisionAllow {
		return scopedRoleAccess{}, ErrPermissionDenied
	}
	return scopedRoleAccess{scopedRoleManager: m, target: t, owner: assign.winner.RoleName == RoleOwner}, nil
}

func (c *ChattoCore) scopedRoleAuthority(ctx context.Context, actor string, a scopedRoleAssignment, revoke bool) error {
	manager, err := c.scopedRoleManager(ctx, actor)
	if err != nil {
		return err
	}
	if a.userID == "" || a.roleName == "" {
		return ErrInvalidArgument
	}
	access, err := manager.access(ctx, a.target, revoke)
	if err != nil {
		return err
	}
	if a.roleName == RoleEveryone {
		return ErrImplicitRole
	}
	if !c.rbacModel.roleExists(a.roleName) {
		return ErrRoleNotFound
	}
	if err := c.requireHumanAssignee(a.userID); err != nil {
		return err
	}
	return access.authorize(ctx, a.userID, a.roleName, revoke)
}

func (c *ChattoCore) requireHumanAssignee(userID string) error {
	if bot, _, exists := c.userModel.isBotAndOwner(userID); !exists {
		return ErrNotFound
	} else if bot {
		return ErrHumanAccountRequired
	}
	return nil
}

func (access scopedRoleAccess) allows(ctx context.Context, at permissionTarget, perm Permission) bool {
	key := delegationCheck{at, perm}
	if granted, ok := access.grants[key]; ok {
		return granted
	}
	granted := access.core.PermResolver().resolveHuman(ctx, access.actor, at, perm).state == DecisionAllow
	if access.grants != nil {
		access.grants[key] = granted
	}
	return granted
}

// authorize checks a known human and explicit role at an authorized target.
func (access scopedRoleAccess) authorize(ctx context.Context, userID, roleName string, revoke bool) error {
	c, actor, t := access.core, access.actor, access.target
	if revoke && isProtectedSelfRoleRevocation(actor, userID, roleName) {
		// The narrower assignment cannot authorize its own removal.
		parent := t
		switch {
		case t.threadRootEventID != "":
			parent.threadRootEventID = ""
		case t.roomID != "":
			parent.roomID = ""
		default:
			parent.groupID = ""
		}
		if c.PermResolver().resolveHuman(ctx, actor, parent, PermRoleAssign).winner.RoleName != RoleOwner {
			return ErrPermissionDenied
		}
	}
	if access.owner {
		return nil
	}
	if roleName == RoleOwner {
		return ErrPermissionDenied
	}
	p := c.rbacModel.rbac.Projection()
	protected := p.RoleRequiresShieldMode(roleName)
	return c.checkDelegation(ctx, actor, t, func(at permissionTarget) error {
		if at != t && !access.allows(ctx, at, PermRoleAssign) {
			return ErrPermissionDenied
		}
		scope := ScopeGroup
		if at.roomID != "" {
			scope = ScopeRoom
		}
		var chain [3]permissionScopeTarget
		for _, meta := range allPermissions {
			if !permissionMetadataHasScope(meta, scope) {
				continue
			}
			perm := meta.Permission
			scopes := at.appendScopes(chain[:0], perm)
			active, _ := p.nearestDecision(permissionSubject{roleName, true}, perm, scopes)
			effects := at.permissionEffects(perm, active.Decision)
			if active.Decision == "" || len(effects) == 0 {
				continue
			}
			// A nearer protected allow can hide an inherited denial until
			// the assignee leaves privileged mode.
			if !revoke && !access.serverAssigner {
				if active.Decision == DecisionDeny {
					return ErrPermissionDenied
				}
				if protected {
					inactive, _ := p.nearestDecision(permissionSubject{roleName, false}, perm, scopes)
					if inactive.Decision == DecisionDeny && len(at.permissionEffects(perm, DecisionDeny)) > 0 {
						return ErrPermissionDenied
					}
				}
			}
			for _, effect := range effects {
				if effect != PermRoleAssign && !access.allows(ctx, at, effect) {
					return ErrPermissionDenied
				}
			}
		}
		return nil
	})
}
