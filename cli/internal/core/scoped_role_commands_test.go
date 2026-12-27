// SPDX-FileCopyrightText: 2026-present Chatto contributors
// SPDX-License-Identifier: AGPL-3.0-or-later

package core

import (
	"context"
	"testing"

	"github.com/chattocorp/chatto/cli/internal/evtstream"
	evtv1 "github.com/chattocorp/chatto/cli/internal/pb/chatto/core/evt/v1"
	"github.com/chattocorp/chatto/pkg/events"
	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/proto"
)

// The production publisher refuses scoped events. Only this fixture writes
// version 1 records through the same EVT log, guards and running projector.
type localRoleFixture struct {
	*ChattoCore
	ctx                    context.Context
	owner, manager, member string
	group, room            RoleAssignmentTarget
}

func localRoles(t *testing.T) *localRoleFixture {
	t.Helper()
	c, _ := newTestCore(t)
	c.rbacModel.rbac.Projection().acceptScoped = true
	startCoreServices(t, c)
	ctx := testContext(t)
	f := &localRoleFixture{ChattoCore: c, ctx: ctx}
	f.owner = mustCreateUser(t, ctx, c, SystemActorID, "server-owner", "Owner", "password123").Id
	f.manager = mustCreateUser(t, ctx, c, SystemActorID, "local-manager", "Manager", "password123").Id
	f.member = mustCreateUser(t, ctx, c, SystemActorID, "local-member", "Member", "password123").Id
	require.NoError(t, c.AssignOwnerRole(ctx, f.owner))
	f.group.GroupID = mustCreateRoomGroup(t, ctx, c, SystemActorID, "Team", "").Id
	f.room.RoomID = mustCreateRoom(t, ctx, c, SystemActorID, KindChannel, f.group.GroupID, "general", "").Id
	_, err := c.CreateServerRole(ctx, SystemActorID, "helper", "Helper", "")
	require.NoError(t, err)
	return f
}

func (f *localRoleFixture) append(ctx context.Context, subject string, event *evtv1.Event, expect events.Expectation) (uint64, error) {
	data, err := proto.MarshalOptions{}.MarshalAppend([]byte{0, 1}, event)
	if err != nil {
		return 0, err
	}
	return f.EventPublisher.EncodedEventLog.AppendAt(ctx, subject, events.EncodedRecord{ID: event.Id, Data: data}, expect)
}

func (f *localRoleFixture) change(actor, user, role string, target RoleAssignmentTarget, revoke bool) error {
	return f.changeScopedRole(f.ctx, actor, scopedRoleAssignment{user, role, target}, revoke, f.append)
}

func (f *localRoleFixture) thread(t *testing.T) (RoleAssignmentTarget, string) {
	t.Helper()
	_, err := f.JoinRoom(f.ctx, f.member, KindChannel, f.member, f.room.RoomID)
	require.NoError(t, err)
	root, err := f.PostMessage(f.ctx, KindChannel, f.room.RoomID, f.member, "root", nil, "", "", nil, false)
	require.NoError(t, err)
	reply, err := f.PostMessage(f.ctx, KindChannel, f.room.RoomID, f.member, "reply", nil, root.Id, "", nil, false)
	require.NoError(t, err)
	return RoleAssignmentTarget{RoomID: f.room.RoomID, ThreadRootEventID: root.Id}, reply.Id
}

func TestLocalRoleExactUserAndTarget(t *testing.T) {
	f := localRoles(t)
	ctx := f.ctx
	require.ErrorIs(t, f.AssignScopedRole(ctx, f.owner, f.member, RoleOwner, f.room), ErrScopedRolesUnsupported)
	require.ErrorIs(t, f.RevokeScopedRole(ctx, f.owner, f.member, RoleOwner, f.room), ErrScopedRolesUnsupported)
	thread, reply := f.thread(t)
	other := mustCreateRoom(t, ctx, f.ChattoCore, SystemActorID, KindChannel, f.group.GroupID, "other", "")
	dm, _, err := f.RoomCommands().StartDM(ctx, RoomStartDMInput{ActorID: f.member, ParticipantIDs: []string{f.manager}})
	require.NoError(t, err)
	conversation, err := f.RoomCommands().CreateRoom(ctx, RoomCreateInput{ActorID: f.member, Private: true})
	require.NoError(t, err)
	for _, target := range []RoleAssignmentTarget{{}, {RoomID: f.room.RoomID, GroupID: f.group.GroupID}, {ThreadRootEventID: reply}, {GroupID: f.group.GroupID, ThreadRootEventID: reply}} {
		require.ErrorIs(t, f.change(f.owner, f.member, "helper", target, false), ErrInvalidArgument)
	}
	for _, target := range []RoleAssignmentTarget{{RoomID: dm.Id}, {RoomID: conversation.Id}, {RoomID: "missing"}, {RoomID: other.Id, ThreadRootEventID: thread.ThreadRootEventID}, {RoomID: f.room.RoomID, ThreadRootEventID: reply}} {
		require.ErrorIs(t, f.change(f.owner, f.member, "helper", target, false), ErrNotFound)
		require.ErrorIs(t, f.change(f.manager, f.member, "helper", target, false), ErrPermissionDenied)
	}
	require.ErrorIs(t, f.change(f.owner, f.member, RoleEveryone, f.group, false), ErrImplicitRole)
	require.ErrorIs(t, f.change(f.owner, f.member, "missing", f.room, false), ErrRoleNotFound)
	require.ErrorIs(t, f.change(f.owner, "missing", "helper", f.room, false), ErrNotFound)
	allowBotCreation(t, ctx, f.ChattoCore, f.manager)
	bot, err := f.CreateBot(ctx, f.manager, "local_bot", "Bot")
	require.NoError(t, err)
	require.ErrorIs(t, f.change(f.owner, bot.User.Id, "helper", f.room, false), ErrHumanAccountRequired)
	require.ErrorIs(t, f.change(bot.User.Id, f.member, "helper", f.room, false), ErrPermissionDenied)
	require.NoError(t, f.AssignServerRole(ctx, SystemActorID, f.member, "helper"))
	for _, target := range []RoleAssignmentTarget{f.group, f.room, thread} {
		require.NoError(t, f.change(f.owner, f.member, "helper", target, false))
	}
	for _, revoke := range []bool{false, true, true} {
		before, err := f.EventPublisher.LastSubjectSeq(ctx, evtstream.RBACSubjectFilter())
		require.NoError(t, err)
		assigned := len(f.rbacModel.rbac.Projection().ScopedRoles(f.member, thread)) > 0
		require.NoError(t, f.change(f.owner, f.member, "helper", thread, revoke))
		after, err := f.EventPublisher.LastSubjectSeq(ctx, evtstream.RBACSubjectFilter())
		require.NoError(t, err)
		require.Equal(t, assigned == revoke, after > before)
	}
	require.True(t, f.rbacModel.hasRole(f.member, "helper"))
	require.Empty(t, f.rbacModel.rbac.Projection().ScopedRoles(f.member, thread))
	for _, target := range []RoleAssignmentTarget{f.group, f.room} {
		require.Equal(t, []string{"helper"}, f.rbacModel.rbac.Projection().ScopedRoles(f.member, target))
	}
}

func TestLocalRoleOwners(t *testing.T) {
	f := localRoles(t)
	ctx := f.ctx
	thread, _ := f.thread(t)
	other := mustCreateRoom(t, ctx, f.ChattoCore, SystemActorID, KindChannel, f.group.GroupID, "other", "")
	require.NoError(t, f.change(f.owner, f.manager, RoleOwner, f.room, false))
	require.NoError(t, f.change(f.owner, f.manager, RoleOwner, f.group, false))
	require.NoError(t, f.change(f.owner, f.manager, RoleAdmin, f.room, false))
	f.ctx = withPrivilegedSelection(ctx, f.manager, true, localOwnerSelection(f.room))
	require.ErrorIs(t, f.change(f.manager, f.manager, RoleAdmin, f.room, true), ErrPermissionDenied)
	require.ErrorIs(t, f.change(f.manager, f.manager, RoleOwner, f.room, true), ErrPermissionDenied)
	require.ErrorIs(t, f.change(f.manager, f.manager, RoleOwner, f.group, true), ErrPermissionDenied)
	require.ErrorIs(t, f.change(f.manager, f.member, RoleOwner, RoleAssignmentTarget{RoomID: other.Id}, false), ErrPermissionDenied)
	require.NoError(t, f.change(f.manager, f.member, RoleOwner, thread, false))
	f.ctx = withPrivilegedSelection(ctx, f.member, true, localOwnerSelection(thread))
	require.ErrorIs(t, f.change(f.member, f.manager, RoleOwner, f.room, true), ErrPermissionDenied)
	require.NoError(t, f.change(f.member, f.manager, "helper", thread, false))
	f.ctx = withPrivilegedSelection(ctx, f.manager, true, localOwnerSelection(f.group))
	require.NoError(t, f.change(f.manager, f.manager, RoleAdmin, f.room, true))
	require.NoError(t, f.change(f.manager, f.manager, RoleOwner, f.room, true))
	require.NoError(t, f.change(f.manager, f.member, RoleOwner, thread, true))
	group := mustCreateRoomGroup(t, ctx, f.ChattoCore, SystemActorID, "Elsewhere", "")
	require.NoError(t, f.roomLayout.MoveRoomToGroup(ctx, SystemActorID, f.room.RoomID, group.Id))
	require.ErrorIs(t, f.change(f.manager, f.member, RoleOwner, f.room, false), ErrPermissionDenied)
	f.ctx = ctx
	require.NoError(t, f.change(f.owner, f.owner, RoleOwner, f.room, false))
	require.NoError(t, f.change(f.owner, f.owner, RoleOwner, f.room, true))
	require.True(t, f.rbacModel.hasRole(f.owner, RoleOwner))
}

func TestLocalRoleLifetime(t *testing.T) {
	f := localRoles(t)
	ctx := f.ctx
	thread, _ := f.thread(t)
	p := f.rbacModel.rbac.Projection()
	for _, target := range []RoleAssignmentTarget{f.group, f.room, thread} {
		require.NoError(t, f.change(f.owner, f.member, "helper", target, false))
	}
	require.NoError(t, f.RoomCommands().LeaveRoom(ctx, RoomIDInput{ActorID: f.member, RoomID: f.room.RoomID}))
	group := mustCreateRoomGroup(t, ctx, f.ChattoCore, SystemActorID, "Elsewhere", "")
	require.NoError(t, f.roomLayout.MoveRoomToGroup(ctx, SystemActorID, f.room.RoomID, group.Id))
	_, err := f.RoomCommands().ArchiveRoom(ctx, RoomIDInput{ActorID: f.owner, RoomID: f.room.RoomID})
	require.NoError(t, err)
	require.NoError(t, f.roomLayout.DeleteRoomGroup(ctx, SystemActorID, f.group.GroupID))
	require.Empty(t, p.ScopedRoles(f.member, f.group))
	for _, target := range []RoleAssignmentTarget{f.room, thread} {
		require.Equal(t, []string{"helper"}, p.ScopedRoles(f.member, target))
	}
	require.NoError(t, f.change(f.owner, f.member, "helper", RoleAssignmentTarget{GroupID: group.Id}, false))
	before, err := f.EventPublisher.LastSubjectSeq(ctx, evtstream.RBACSubjectFilter())
	require.NoError(t, err)
	require.NoError(t, f.RoomCommands().DeleteRoom(ctx, SystemActorID, KindChannel, f.room.RoomID))
	after, err := f.EventPublisher.LastSubjectSeq(ctx, evtstream.RBACSubjectFilter())
	require.NoError(t, err)
	require.Equal(t, before, after)
	require.Empty(t, p.ScopedRoles(f.member, f.room))
	require.Empty(t, p.ScopedRoles(f.member, thread))
	require.Equal(t, []string{"helper"}, p.ScopedRoles(f.member, RoleAssignmentTarget{GroupID: group.Id}))
}

func TestLocalRoleDelegation(t *testing.T) {
	f := localRoles(t)
	ctx := f.ctx
	_, err := f.CreateServerRole(ctx, SystemActorID, "delegate", "Delegate", "")
	require.NoError(t, err)
	require.NoError(t, f.GrantServerPermission(ctx, SystemActorID, "delegate", PermRoleAssign))
	require.NoError(t, f.change(f.owner, f.manager, "delegate", f.group, false))
	require.NoError(t, f.GrantServerPermission(ctx, SystemActorID, "helper", PermServerManage))
	require.ErrorIs(t, f.AdminAssignServerRole(ctx, f.manager, f.member, "helper"), ErrPermissionDenied)
	require.ErrorIs(t, f.change(f.manager, f.member, RoleOwner, f.room, false), ErrPermissionDenied)
	require.ErrorIs(t, f.change(f.manager, f.owner, RoleOwner, f.room, true), ErrPermissionDenied)
	require.NoError(t, f.change(f.manager, f.member, "helper", f.group, false))
	require.NoError(t, f.GrantServerPermission(ctx, SystemActorID, "helper", PermMessageManage))
	require.ErrorIs(t, f.change(f.manager, f.member, "helper", f.group, true), ErrPermissionDenied)
	require.NoError(t, f.GrantUserGroupPermission(ctx, SystemActorID, f.group.GroupID, f.manager, PermMessageManage))
	private, err := f.RoomCommands().CreateRoom(ctx, RoomCreateInput{ActorID: f.owner, GroupID: f.group.GroupID, Name: "hidden", Private: true})
	require.NoError(t, err)
	_, err = f.RoomCommands().ArchiveRoom(ctx, RoomIDInput{ActorID: f.owner, RoomID: private.Id})
	require.NoError(t, err)
	require.NoError(t, f.DenyUserRoomPermission(ctx, SystemActorID, private.Id, f.manager, PermMessageManage))
	require.ErrorIs(t, f.change(f.manager, f.member, "helper", f.group, true), ErrPermissionDenied)
	require.ErrorIs(t, f.change(f.manager, f.member, "helper", f.group, false), ErrPermissionDenied, "authorization precedes no-op")
	require.NoError(t, f.change(f.manager, f.member, "helper", f.room, false))
	require.NoError(t, f.ClearUserRoomPermissionState(ctx, SystemActorID, private.Id, f.manager, PermMessageManage))
	require.NoError(t, f.GrantRoomPermission(ctx, SystemActorID, private.Id, "helper", PermMessagePin))
	require.ErrorIs(t, f.change(f.manager, f.member, "helper", f.group, true), ErrPermissionDenied)
	require.NoError(t, f.GrantUserRoomPermission(ctx, SystemActorID, private.Id, f.manager, PermMessagePin))
	require.NoError(t, f.change(f.manager, f.member, "helper", f.group, true))
	require.False(t, f.rbacModel.hasRole(f.member, "helper"))

	_, err = f.CreateServerRole(ctx, SystemActorID, "restricted", "Restricted", "")
	require.NoError(t, err)
	require.NoError(t, f.DenyServerPermission(ctx, SystemActorID, "restricted", PermMessageManage))
	require.ErrorIs(t, f.change(f.manager, f.member, "restricted", f.room, false), ErrPermissionDenied)
	require.NoError(t, f.GrantUserPermission(ctx, SystemActorID, f.manager, PermRoleAssign))
	require.NoError(t, f.DenyUserRoomPermission(ctx, SystemActorID, f.room.RoomID, f.manager, PermMessageManage))
	require.ErrorIs(t, f.change(f.manager, f.member, "restricted", f.room, false), ErrPermissionDenied)
	require.NoError(t, f.ClearUserRoomPermissionState(ctx, SystemActorID, f.room.RoomID, f.manager, PermMessageManage))
	require.NoError(t, f.change(f.manager, f.member, "restricted", f.room, false))
	require.NoError(t, f.change(f.owner, f.manager, "restricted", f.room, false))
	require.ErrorIs(t, f.change(f.manager, f.manager, "restricted", f.room, true), ErrPermissionDenied)
	require.ErrorIs(t, f.change(f.manager, f.member, "restricted", f.room, true), ErrPermissionDenied)
}

func TestLocalRoleProtectedDenialAndThreadException(t *testing.T) {
	f := localRoles(t)
	ctx := f.ctx
	thread, _ := f.thread(t)
	_, err := f.CreateServerRole(ctx, SystemActorID, "delegate", "Delegate", "")
	require.NoError(t, err)
	require.NoError(t, f.GrantServerPermission(ctx, SystemActorID, "delegate", PermRoleAssign))
	require.NoError(t, f.change(f.owner, f.manager, "delegate", f.room, false))
	require.NoError(t, f.DenyServerPermission(ctx, SystemActorID, RoleModerator, PermMessageRead))
	require.NoError(t, f.GrantRoomPermission(ctx, SystemActorID, f.room.RoomID, RoleModerator, PermMessageRead))
	for _, perm := range []Permission{PermRoomMemberRemove, PermMessageManage, PermMessagePin} {
		require.NoError(t, f.GrantUserRoomPermission(ctx, SystemActorID, f.room.RoomID, f.manager, perm))
	}
	require.ErrorIs(t, f.change(f.manager, f.member, RoleModerator, f.room, false), ErrPermissionDenied)
	require.NoError(t, f.GrantUserPermission(ctx, SystemActorID, f.manager, PermRoleAssign))
	require.NoError(t, f.change(f.manager, f.member, RoleModerator, f.room, false))
	require.NoError(t, f.DenyRoomPermission(ctx, SystemActorID, f.room.RoomID, "helper", PermMessageManage))
	require.NoError(t, f.change(f.owner, f.manager, "helper", thread, false))
	require.ErrorIs(t, f.change(f.manager, f.member, RoleModerator, f.room, true), ErrPermissionDenied)
}

func TestLocalRoleRetriesAfterConflict(t *testing.T) {
	for _, test := range []struct {
		name   string
		change func(*localRoleFixture) error
		want   error
	}{
		{"authority", func(f *localRoleFixture) error { return f.RevokeServerRole(f.ctx, SystemActorID, f.owner, RoleOwner) }, ErrPermissionDenied},
		{"room", func(f *localRoleFixture) error {
			return f.RoomCommands().DeleteRoom(f.ctx, SystemActorID, KindChannel, f.room.RoomID)
		}, ErrNotFound},
		{"user", func(f *localRoleFixture) error { return f.DeleteUser(f.ctx, SystemActorID, f.member) }, ErrNotFound},
		{"role", func(f *localRoleFixture) error { return f.DeleteServerRole(f.ctx, SystemActorID, "helper") }, ErrRoleNotFound},
		{"group", func(f *localRoleFixture) error {
			return f.roomLayout.DeleteRoomGroup(f.ctx, SystemActorID, f.group.GroupID)
		}, ErrRoomGroupNotFound},
	} {
		t.Run(test.name, func(t *testing.T) {
			f := localRoles(t)
			target := f.room
			if test.name == "group" {
				require.NoError(t, f.RoomCommands().DeleteRoom(f.ctx, SystemActorID, KindChannel, f.room.RoomID))
				target = f.group
			}
			calls := 0
			err := f.changeScopedRole(f.ctx, f.owner, scopedRoleAssignment{f.member, "helper", target}, false, func(ctx context.Context, subject string, e *evtv1.Event, expect events.Expectation) (uint64, error) {
				calls++
				require.Equal(t, 1, calls)
				require.NoError(t, test.change(f))
				return f.append(ctx, subject, e, expect)
			})
			require.Equal(t, 1, calls)
			require.ErrorIs(t, err, test.want)
			require.Empty(t, f.rbacModel.rbac.Projection().ScopedRoles(f.member, target))
		})
	}
}

func TestLocalRoleMoveAndRevocationRaces(t *testing.T) {
	f := localRoles(t)
	next := mustCreateRoomGroup(t, f.ctx, f.ChattoCore, SystemActorID, "Other", "")
	require.NoError(t, f.change(f.owner, f.manager, RoleOwner, f.group, false))
	a := scopedRoleAssignment{f.member, "helper", f.room}
	err := f.changeScopedRole(f.ctx, f.manager, a, false, func(ctx context.Context, subject string, e *evtv1.Event, expect events.Expectation) (uint64, error) {
		require.NoError(t, f.roomLayout.MoveRoomToGroup(ctx, SystemActorID, f.room.RoomID, next.Id))
		return f.append(ctx, subject, e, expect)
	})
	require.ErrorIs(t, err, ErrPermissionDenied)
	p := f.rbacModel.rbac.Projection()
	require.Empty(t, p.ScopedRoles(f.member, f.room))

	require.NoError(t, f.change(f.owner, f.manager, RoleOwner, f.room, false))
	require.NoError(t, f.change(f.owner, f.member, "helper", f.room, false))
	err = f.changeScopedRole(f.ctx, f.manager, a, true, func(ctx context.Context, subject string, e *evtv1.Event, expect events.Expectation) (uint64, error) {
		require.NoError(t, f.change(f.owner, f.manager, RoleOwner, f.room, true))
		return f.append(ctx, subject, e, expect)
	})
	require.ErrorIs(t, err, ErrPermissionDenied)
	require.Equal(t, []string{"helper"}, p.ScopedRoles(f.member, f.room))
}

func TestLocalRoleRevokeDoesNotConflictWithChat(t *testing.T) {
	f := localRoles(t)
	thread, _ := f.thread(t)
	require.NoError(t, f.change(f.owner, f.member, "helper", thread, false))
	require.NoError(t, f.DeleteMessage(f.ctx, f.member, KindChannel, f.room.RoomID, thread.ThreadRootEventID))
	require.Equal(t, []string{"helper"}, f.rbacModel.rbac.Projection().ScopedRoles(f.member, thread))
	err := f.changeScopedRole(f.ctx, f.owner, scopedRoleAssignment{f.member, "helper", thread}, true, func(ctx context.Context, subject string, e *evtv1.Event, expect events.Expectation) (uint64, error) {
		_, err := f.PostMessage(ctx, KindChannel, f.room.RoomID, f.member, "traffic", nil, "", "", nil, false)
		require.NoError(t, err)
		return f.append(ctx, subject, e, expect)
	})
	require.NoError(t, err)
	require.Empty(t, f.rbacModel.rbac.Projection().ScopedRoles(f.member, thread))
}

func TestLocalRoleSuspensionCannotBeLiftedThroughBot(t *testing.T) {
	f := localRoles(t)
	ctx := f.ctx
	allowBotCreation(t, ctx, f.ChattoCore, f.manager)
	bot, err := f.CreateBot(ctx, f.manager, "moderator_bot", "Bot")
	require.NoError(t, err)
	require.NoError(t, f.change(f.owner, f.manager, RoleOwner, f.room, false))
	require.NoError(t, f.GrantUserRoomPermission(ctx, SystemActorID, f.room.RoomID, bot.User.Id, PermRoomMemberRemove))
	_, err = f.JoinRoom(ctx, f.manager, KindChannel, f.manager, f.room.RoomID)
	require.NoError(t, err)
	require.NoError(t, f.RoomCommands().RemoveUser(ctx, RoomRemoveUserInput{ActorID: f.owner, RoomID: f.room.RoomID, UserID: f.manager, Suspension: true, Reason: "test"}))
	for _, actor := range []string{f.manager, bot.User.Id} {
		can, err := f.PermResolver().HasRoomPermission(ctx, actor, KindChannel, f.room.RoomID, PermRoomMemberRemove)
		require.NoError(t, err)
		require.True(t, can)
		require.ErrorIs(t, f.RoomCommands().LiftSuspension(ctx, RoomUnbanInput{ActorID: actor, RoomID: f.room.RoomID, UserID: f.manager, Reason: "lift"}), ErrPermissionDenied)
	}
	require.NoError(t, f.RoomCommands().LiftSuspension(ctx, RoomUnbanInput{ActorID: f.owner, RoomID: f.room.RoomID, UserID: f.manager, Reason: "lift"}))
}
