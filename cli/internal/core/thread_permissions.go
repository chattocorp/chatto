// SPDX-FileCopyrightText: 2026-present Chatto contributors
// SPDX-License-Identifier: AGPL-3.0-or-later

package core

import "context"

// A thread selects assignments, never a new column of decisions. Check
// this list before applying even the owner override. message.post can
// supply an included reply grant but is itself a room operation.
func threadPermission(perm Permission) bool {
	switch perm {
	case PermMessageRead, PermMessageReadInteractions, PermMessagePostInThread,
		PermMessagePostInInteractions, PermMessageAttach, PermMessageManage,
		PermMessageReact, PermRoleAssign:
		return true
	}
	return false
}

// A role can confer a reply grant through message.post even though the
// thread cannot confer the right to post a room root. Only allows include
// other permissions (ADR-040).
func (t permissionTarget) permissionEffects(perm Permission, decision DecisionKind) []Permission {
	if t.threadRootEventID == "" {
		return []Permission{perm}
	}
	var effects []Permission
	if threadPermission(perm) {
		effects = append(effects, perm)
	}
	if decision == DecisionAllow {
		meta, _ := GetPermissionMetadata(perm)
		for _, included := range meta.Includes {
			if threadPermission(included) {
				effects = append(effects, included)
			}
		}
	}
	return effects
}

// threadTarget accepts a room root before the first reply. Only an
// established thread in the same grouped room can contribute assignments.
func (a *AuthorizationModel) threadTarget(ctx context.Context, kind RoomKind, roomID, root string) (permissionTarget, error) {
	t, err := a.resolver.target(ctx, kind, roomID, "")
	if err != nil || root == "" {
		return t, err
	}
	stored, ok := a.rooms.threadRootForMessage(roomID, root)
	if !ok {
		return permissionTarget{}, ErrNotFound
	}
	if stored != root {
		return permissionTarget{}, invalidArgument("thread_root_event_id must identify a root message")
	}
	if t.groupID != "" && a.rooms.threads.Projection().threadInRoom(roomID, root) {
		t.threadRootEventID = root
	}
	return t, nil
}

func (a *AuthorizationModel) allowedAt(ctx context.Context, userID string, t permissionTarget, perm Permission) bool {
	state, _ := a.resolver.resolveTargetDetail(ctx, userID, t, perm)
	return state == DecisionAllow
}

// Single-message checks use the exact index, including during fan-out.
// A scan takes one detached set of exceptions outside the timeline lock.
func (a *AuthorizationModel) readAccessAt(ctx context.Context, userID string, t permissionTarget) roomMessageReadAccess {
	var access roomMessageReadAccess
	if t.kind == KindChannel {
		if room, ok := a.rooms.room(t.roomID); ok && room.Private {
			cutoff, member := a.rooms.directory.Projection().Membership.historyAccess(t.roomID, userID)
			if !member {
				return access
			}
			access.historyCutoff = cutoff
		}
	}
	access.broad = a.allowedAt(ctx, userID, t, PermMessageRead)
	access.interactions = !access.broad && a.allowedAt(ctx, userID, t, PermMessageReadInteractions)
	return access
}

func (a *AuthorizationModel) assignedRoomThreads(userID string, t permissionTarget) map[RoleAssignmentTarget]struct{} {
	if t.groupID == "" {
		return nil
	}
	if bot, owner, _ := a.users.isBotAndOwner(userID); bot {
		userID = owner
	}
	return a.rbac.rbac.Projection().assignedThreads(userID, t.roomID)
}

func (a *AuthorizationModel) roomMessageReadAccess(ctx context.Context, userID string, kind RoomKind, roomID string) (roomMessageReadAccess, error) {
	t, err := a.resolver.target(ctx, kind, roomID, "")
	if err != nil {
		return roomMessageReadAccess{}, err
	}
	access := a.readAccessAt(ctx, userID, t)
	for key := range a.assignedRoomThreads(userID, t) {
		root := key.ThreadRootEventID
		allowed, err := a.canReadThreadMessages(ctx, userID, kind, roomID, root)
		if err != nil {
			return roomMessageReadAccess{}, err
		}
		if allowed != access.broad || access.interactions {
			if access.exceptions == nil {
				access.exceptions = make(map[string]bool)
			}
			access.exceptions[root] = allowed
		}
	}
	return access, nil
}

func (access roomMessageReadAccess) full() bool {
	return access.broad && access.historyCutoff == 0 && len(access.exceptions) == 0
}

func (a *AuthorizationModel) canReadFullHistory(ctx context.Context, userID string, kind RoomKind, roomID string) (bool, error) {
	return a.readContentDecision(ctx, func(ctx context.Context) (bool, error) {
		access, err := a.roomMessageReadAccess(ctx, userID, kind, roomID)
		return access.full(), err
	})
}

// A reply with a visible echo shares its body and reactions with the room.
// Authorize against current visibility again on each room write attempt.
func (a *AuthorizationModel) messageMutationTarget(ctx context.Context, kind RoomKind, roomID, eventID string) (permissionTarget, error) {
	entry, ok := a.rooms.timelineEntry(eventID)
	if !ok || entry.RoomID != roomID || !entry.IsMessagePost() {
		return permissionTarget{}, ErrMessageNotFound
	}
	root := entry.InThreadEventID
	if _, shown := a.rooms.channelEchoEventID(eventID); shown {
		root = ""
	}
	return a.threadTarget(ctx, kind, roomID, root)
}

func (a *AuthorizationModel) messagePermission(ctx context.Context, userID string, kind RoomKind, roomID, eventID string, perm Permission) (bool, error) {
	return a.readContentDecision(ctx, func(ctx context.Context) (bool, error) {
		t, err := a.messageMutationTarget(ctx, kind, roomID, eventID)
		if err != nil {
			return false, err
		}
		if t.threadRootEventID != "" && !a.canReadThreadWithAccess(a.readAccessAt(ctx, userID, t), userID, roomID, t.threadRootEventID) {
			return false, nil
		}
		return a.allowedAt(ctx, userID, t, perm), nil
	})
}

func (a *AuthorizationModel) threadAllowed(ctx context.Context, userID string, kind RoomKind, roomID, root string, perm Permission) (bool, error) {
	return a.readContentDecision(ctx, func(ctx context.Context) (bool, error) {
		t, err := a.threadTarget(ctx, kind, roomID, root)
		if err != nil {
			return false, err
		}
		return a.allowedAt(ctx, userID, t, perm), nil
	})
}

// Upload sessions have no destination thread. A pending upload has no
// audience. Authorize the exact destination when the post commits.
func (a *AuthorizationModel) canUpload(ctx context.Context, userID string, kind RoomKind, roomID string) (bool, error) {
	return a.readContentDecision(ctx, func(ctx context.Context) (bool, error) {
		t, err := a.resolver.target(ctx, kind, roomID, "")
		if err != nil {
			return false, err
		}
		if a.allowedAt(ctx, userID, t, PermMessageAttach) {
			return true, nil
		}
		for key := range a.assignedRoomThreads(userID, t) {
			root := key.ThreadRootEventID
			allowed, err := a.canReadThreadMessages(ctx, userID, kind, roomID, root)
			if err != nil {
				return false, err
			}
			if !allowed {
				continue
			}
			target, err := a.threadTarget(ctx, kind, roomID, root)
			if err != nil {
				return false, err
			}
			if a.allowedAt(ctx, userID, target, PermMessageAttach) {
				return true, nil
			}
		}
		return false, nil
	})
}

// canReadAssignedThreads is independent of room grants. It is a discovery
// hint for members, never authority to read a particular message.
func (a *AuthorizationModel) canReadAssignedThreads(ctx context.Context, userID string, kind RoomKind, roomID string) (bool, error) {
	return a.readContentDecision(ctx, func(ctx context.Context) (bool, error) {
		t, err := a.resolver.target(ctx, kind, roomID, "")
		if err != nil {
			return false, err
		}
		return a.readableAssignment(ctx, userID, t)
	})
}

func (a *AuthorizationModel) readableAssignment(ctx context.Context, userID string, t permissionTarget) (bool, error) {
	for key := range a.assignedRoomThreads(userID, t) {
		allowed, err := a.canReadThreadMessages(ctx, userID, t.kind, t.roomID, key.ThreadRootEventID)
		if err != nil || allowed {
			return allowed, err
		}
	}
	return false, nil
}

// MessageGrants reports authority on a readable message. An absent result
// uses room grants. Thread roles cannot govern a visible room artifact.
type MessageGrants struct{ Manage, React bool }

func (s *RoomTimelineReadModel) MessageGrants(ctx context.Context, viewer, roomID, eventID string) (*MessageGrants, error) {
	a := s.core.authorization
	var grants *MessageGrants
	err := a.view.ReadContext(ctx, func(ctx context.Context, _ uint64) error {
		t, err := a.messageMutationTarget(ctx, KindChannel, roomID, eventID)
		if err != nil || t.threadRootEventID == "" {
			return err
		}
		holder := viewer
		if bot, owner, _ := a.users.isBotAndOwner(viewer); bot {
			holder = owner
		}
		if !a.rbac.rbac.Projection().userHasThreadAssignment(holder, roomID, t.threadRootEventID) {
			return nil
		}
		grants = &MessageGrants{Manage: a.allowedAt(ctx, viewer, t, PermMessageManage), React: a.allowedAt(ctx, viewer, t, PermMessageReact)}
		return nil
	})
	return grants, err
}

// ThreadGrants describes reply authority. Roster access additionally
// requires support for local role APIs and an active human account.
type ThreadGrants struct{ Attach, Manage, Assign bool }

// ThreadGrants reads the established thread's permissions after membership
// and read checks. A root without a thread still uses room grants.
func (s *RoomTimelineReadModel) ThreadGrants(ctx context.Context, viewer, roomID, root string) (*ThreadGrants, error) {
	a := s.core.authorization
	var grants *ThreadGrants
	err := a.view.ReadContext(ctx, func(ctx context.Context, _ uint64) error {
		t, err := a.threadTarget(ctx, KindChannel, roomID, root)
		if err != nil || t.threadRootEventID == "" {
			return err
		}
		grants = &ThreadGrants{Attach: a.allowedAt(ctx, viewer, t, PermMessageAttach), Manage: a.allowedAt(ctx, viewer, t, PermMessageManage),
			Assign: ScopedRoleAssignmentsEnabled() && a.users.activeHuman(viewer) && a.allowedAt(ctx, viewer, t, PermRoleAssign)}
		return nil
	})
	return grants, err
}
