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
	for key := range c.rbacModel.rbac.Projection().assignedThreads(actor) {
		if (t.roomID == "" || t.roomID == key.RoomID) && c.roomModel.roomGroupForRoom(key.RoomID) == t.groupID {
			if err := check(permissionTarget{kind: KindChannel, groupID: t.groupID, roomID: key.RoomID, threadRootEventID: key.ThreadRootEventID}); err != nil {
				return err
			}
		}
	}
	return nil
}

func (p *RBACProjection) assignedThreads(userID string) map[RoleAssignmentTarget]struct{} {
	p.RLock()
	defer p.RUnlock()
	var threads map[RoleAssignmentTarget]struct{}
	for a := range p.scopedAssignments.byUser.Find(userID) {
		if a.target.ThreadRootEventID != "" {
			if threads == nil {
				threads = make(map[RoleAssignmentTarget]struct{})
			}
			threads[a.target] = struct{}{}
		}
	}
	return threads
}

// scopedRoleAuthority is shared by writes and assignment hints. Call it
// inside one content view, before checking if the write is a no-op.
func (c *ChattoCore) scopedRoleAuthority(ctx context.Context, actor string, a scopedRoleAssignment, revoke bool) error {
	if err := requireAuthenticatedActor(actor); err != nil {
		return err
	}
	if !c.userModel.activeHuman(actor) {
		return ErrPermissionDenied
	}
	if a.userID == "" || a.roleName == "" {
		return ErrInvalidArgument
	}
	r := c.PermResolver()
	serverAssigner := r.resolveHuman(ctx, actor, permissionTarget{kind: KindChannel}, PermRoleAssign).state == DecisionAllow
	t, err := c.assignmentTarget(ctx, a.target, revoke)
	if err != nil {
		if !serverAssigner && (errors.Is(err, ErrNotFound) || errors.Is(err, ErrRoomGroupNotFound)) {
			return ErrPermissionDenied
		}
		return err
	}
	assign := r.resolveHuman(ctx, actor, t, PermRoleAssign)
	if assign.state != DecisionAllow {
		return ErrPermissionDenied
	}
	if a.roleName == RoleEveryone {
		return ErrImplicitRole
	}
	if !c.rbacModel.roleExists(a.roleName) {
		return ErrRoleNotFound
	}
	if bot, _, exists := c.userModel.isBotAndOwner(a.userID); !exists {
		return ErrNotFound
	} else if bot {
		return ErrHumanAccountRequired
	}
	if revoke && isProtectedSelfRoleRevocation(actor, a.userID, a.roleName) {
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
		if r.resolveHuman(ctx, actor, parent, PermRoleAssign).winner.RoleName != RoleOwner {
			return ErrPermissionDenied
		}
	}
	if assign.winner.RoleName == RoleOwner {
		return nil
	}
	if a.roleName == RoleOwner {
		return ErrPermissionDenied
	}
	p := c.rbacModel.rbac.Projection()
	protected := p.RoleRequiresShieldMode(a.roleName)
	return c.checkDelegation(ctx, actor, t, func(at permissionTarget) error {
		if at != t && r.resolveHuman(ctx, actor, at, PermRoleAssign).state != DecisionAllow {
			return ErrPermissionDenied
		}
		scope := ScopeGroup
		if at.roomID != "" {
			scope = ScopeRoom
		}
		for _, meta := range allPermissions {
			perm := meta.Permission
			if !PermissionAppliesAtScope(perm, scope) {
				continue
			}
			scopes := at.scopes(perm)
			active, _ := p.nearestDecision(permissionSubject{a.roleName, true}, perm, scopes)
			if active.Decision == "" {
				continue
			}
			// A nearer protected allow can hide an inherited denial until
			// the assignee leaves privileged mode.
			if !revoke && !serverAssigner {
				if active.Decision == DecisionDeny {
					return ErrPermissionDenied
				}
				if protected {
					inactive, _ := p.nearestDecision(permissionSubject{a.roleName, false}, perm, scopes)
					if inactive.Decision == DecisionDeny {
						return ErrPermissionDenied
					}
				}
			}
			if perm != PermRoleAssign && r.resolveHuman(ctx, actor, at, perm).state != DecisionAllow {
				return ErrPermissionDenied
			}
		}
		return nil
	})
}
