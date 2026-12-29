// SPDX-FileCopyrightText: 2026-present Chatto contributors
// SPDX-License-Identifier: AGPL-3.0-or-later

package core

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestLocalRoleRosterFiltersBeforePaging(t *testing.T) {
	f := localRoles(t)
	ctx := f.ctx
	thread, _ := f.thread(t)
	sibling := RoleAssignmentTarget{RoomID: mustCreateRoom(t, ctx, f.ChattoCore, SystemActorID, KindChannel, f.group.GroupID, "other", "").Id}
	wrongRoom := RoleAssignmentTarget{RoomID: sibling.RoomID, ThreadRootEventID: thread.ThreadRootEventID}
	_, err := f.GetUserLocalRoleAssignments(ctx, f.owner, f.member, wrongRoom)
	require.ErrorIs(t, err, ErrNotFound)
	_, _, err = f.ListRoleAssignments(ctx, f.owner, RoleAssignmentFilter{Target: &wrongRoom}, 50, 0)
	require.ErrorIs(t, err, ErrNotFound)
	require.NoError(t, f.AssignServerRole(ctx, SystemActorID, f.member, "helper"))
	for _, key := range []RoleAssignmentTarget{f.group, f.room, sibling, thread} {
		require.NoError(t, f.change(f.owner, f.member, "helper", key, false))
	}
	for _, key := range []RoleAssignmentTarget{f.room, sibling} {
		require.NoError(t, f.change(f.owner, f.manager, RoleOwner, key, false))
	}
	filter := RoleAssignmentFilter{UserID: f.member}
	for _, active := range []bool{false, true} {
		read := withPrivilegedSelection(ctx, f.manager, active, localOwnerSelection(sibling))
		rows, total, err := f.ListRoleAssignments(read, f.manager, filter, 50, 0)
		require.NoError(t, err)
		if !active {
			require.Zero(t, total)
			require.Empty(t, rows)
		} else {
			require.Equal(t, 1, total)
			require.Len(t, rows, 1)
			require.Equal(t, sibling, rows[0].Target)
		}
		_, err = f.GetUserLocalRoleAssignments(read, f.manager, "missing", f.room)
		require.ErrorIs(t, err, ErrPermissionDenied)
	}
	read := withPrivilegedSelection(ctx, f.manager, true, localOwnerSelection(f.room))
	for _, key := range []RoleAssignmentTarget{f.group, sibling, {RoomID: "missing"}} {
		_, _, err := f.ListRoleAssignments(read, f.manager, RoleAssignmentFilter{Target: &key}, 50, 0)
		require.ErrorIs(t, err, ErrPermissionDenied)
	}
	for i, key := range []RoleAssignmentTarget{f.room, thread} {
		rows, total, err := f.ListRoleAssignments(read, f.manager, RoleAssignmentFilter{RoleName: "helper"}, 1, i)
		require.NoError(t, err)
		require.Equal(t, 2, total)
		require.Len(t, rows, 1)
		require.Equal(t, key, rows[0].Target)
	}
	rows, total, err := f.ListRoleAssignments(read, f.manager, RoleAssignmentFilter{Target: &f.room, UserID: f.member, RoleName: "helper"}, 50, 0)
	require.NoError(t, err)
	require.Equal(t, 1, total)
	require.Len(t, rows, 1)
	require.Equal(t, f.room, rows[0].Target)
	rows, total, err = f.ListRoleAssignments(read, f.manager, RoleAssignmentFilter{Target: &f.room}, 50, 0)
	require.NoError(t, err)
	require.Equal(t, 2, total)
	for _, row := range rows {
		require.Equal(t, f.room, row.Target)
	}
	_, _, err = f.ListRoleAssignments(read, f.manager, RoleAssignmentFilter{ScopedOnly: true}, 50, 0)
	require.ErrorIs(t, err, ErrInvalidArgument)
	for _, query := range []RoleAssignmentFilter{{UserID: "missing"}, {RoleName: "missing"}, {Target: &f.room, UserID: f.member, RoleName: RoleOwner}} {
		rows, total, err = f.ListRoleAssignments(read, f.manager, query, 50, 0)
		require.NoError(t, err)
		require.Zero(t, total)
		require.Empty(t, rows)
	}
	state, err := f.GetUserLocalRoleAssignments(read, f.manager, f.manager, f.room)
	require.NoError(t, err)
	require.NotContains(t, state.RevocableRoleNames, RoleOwner)
	require.NotContains(t, state.RevocableRoleNames, RoleAdmin)
	require.Contains(t, state.AssignableRoleNames, RoleOwner)
	require.NotContains(t, state.AssignableRoleNames, RoleEveryone)
	require.NoError(t, f.change(f.owner, f.member, "helper", f.room, true))
	rows, total, err = f.ListRoleAssignments(ctx, f.owner, filter, 50, 0)
	require.NoError(t, err)
	require.Equal(t, 4, total)
	require.Equal(t, RoleAssignmentTarget{}, rows[0].Target)
	filter.ScopedOnly = true
	rows, total, err = f.ListRoleAssignments(ctx, f.owner, filter, 50, 0)
	require.NoError(t, err)
	require.Equal(t, 3, total)
	var remaining []RoleAssignmentTarget
	for _, row := range rows {
		remaining = append(remaining, row.Target)
	}
	require.ElementsMatch(t, []RoleAssignmentTarget{f.group, sibling, thread}, remaining)
	legacy, err := f.GetUserRoleAssignments(ctx, f.owner, f.member)
	require.NoError(t, err)
	require.Equal(t, []string{"helper"}, legacy.RoleNames)
	require.NoError(t, f.change(f.owner, f.manager, RoleOwner, f.room, true))
	rows, total, err = f.ListRoleAssignments(read, f.manager, filter, 50, 0)
	require.NoError(t, err)
	require.Zero(t, total)
	require.Empty(t, rows)
}

func TestRoleAssignmentRosterOmitsBotsAndDeletedUsers(t *testing.T) {
	f := localRoles(t)
	ctx := f.ctx
	allowBotCreation(t, ctx, f.ChattoCore, f.manager)
	bot, err := f.CreateBot(ctx, f.manager, "helper_bot", "Bot")
	require.NoError(t, err)
	require.NoError(t, f.DeleteUser(ctx, SystemActorID, f.member))

	// Simulate stored rows that the current admin commands cannot create.
	for _, id := range []string{bot.User.Id, f.member} {
		event := newEvent(SystemActorID, dirRoleAssigned(id, "helper"))
		_, err := f.appendRoleAssignmentEvent(ctx, id, false, event, nil)
		require.NoError(t, err)
		require.True(t, f.rbacModel.hasRole(id, "helper"))
	}
	require.NoError(t, f.AssignServerRole(ctx, SystemActorID, f.manager, "helper"))
	rows, total, err := f.ListRoleAssignments(ctx, f.owner, RoleAssignmentFilter{RoleName: "helper"}, 1, 0)
	require.NoError(t, err)
	require.Equal(t, 1, total)
	require.Equal(t, []RoleAssignmentMember{{UserID: f.manager, RoleName: "helper"}}, rows)
}

func TestLocalRoleReadHintsAndLifecycle(t *testing.T) {
	f := localRoles(t)
	ctx := f.ctx
	thread, _ := f.thread(t)
	require.NoError(t, f.change(f.owner, f.member, "helper", thread, false))
	require.NoError(t, f.DeleteMessage(ctx, f.member, KindChannel, f.room.RoomID, thread.ThreadRootEventID))
	state, err := f.GetUserLocalRoleAssignments(ctx, f.owner, f.member, thread)
	require.NoError(t, err)
	require.Equal(t, []string{"helper"}, state.RoleNames)
	// Retraction leaves the stored root and its replies. The command still
	// accepts an assignment while the thread exists.
	require.Contains(t, state.AssignableRoleNames, "helper")
	require.NoError(t, f.change(f.owner, f.member, "helper", thread, false))
	require.Contains(t, state.RevocableRoleNames, "helper")
	rows, total, err := f.ListRoleAssignments(ctx, f.owner, RoleAssignmentFilter{Target: &thread}, 50, 0)
	require.NoError(t, err)
	require.Equal(t, 1, total)
	require.Len(t, rows, 1)
	require.NoError(t, f.change(f.owner, f.member, "helper", thread, true))

	_, err = f.CreateServerRole(ctx, SystemActorID, "delegate", "Delegate", "")
	require.NoError(t, err)
	require.NoError(t, f.GrantServerPermission(ctx, SystemActorID, "delegate", PermRoleAssign))
	require.NoError(t, f.change(f.owner, f.manager, "delegate", f.group, false))
	require.NoError(t, f.GrantUserRoomPermission(ctx, SystemActorID, f.room.RoomID, f.manager, PermMessageManage))
	require.NoError(t, f.DenyServerPermission(ctx, SystemActorID, "helper", PermMessageManage))
	require.NoError(t, f.change(f.owner, f.member, "helper", f.room, false))
	state, err = f.GetUserLocalRoleAssignments(ctx, f.manager, f.member, f.room)
	require.NoError(t, err)
	require.NotContains(t, state.AssignableRoleNames, "helper")
	require.NotContains(t, state.AssignableRoleNames, RoleOwner)
	require.Contains(t, state.RevocableRoleNames, "helper")
	require.ErrorIs(t, f.change(f.manager, f.member, "helper", f.room, false), ErrPermissionDenied)
	require.NoError(t, f.change(f.manager, f.member, "helper", f.room, true))
	require.NoError(t, f.change(f.owner, f.member, "helper", f.room, false))
	next := mustCreateRoomGroup(t, ctx, f.ChattoCore, SystemActorID, "Elsewhere", "")
	require.NoError(t, f.roomLayout.MoveRoomToGroup(ctx, SystemActorID, f.room.RoomID, next.Id))
	_, err = f.GetUserLocalRoleAssignments(ctx, f.manager, f.member, f.room)
	require.ErrorIs(t, err, ErrPermissionDenied)
	rows, total, err = f.ListRoleAssignments(ctx, f.manager, RoleAssignmentFilter{UserID: f.member}, 50, 0)
	require.NoError(t, err)
	require.Zero(t, total)
	require.Empty(t, rows)
	require.NoError(t, f.SetUserDeactivated(ctx, f.owner, f.manager, true))
	_, _, err = f.ListRoleAssignments(ctx, f.manager, RoleAssignmentFilter{RoleName: "helper"}, 50, 0)
	require.ErrorIs(t, err, ErrPermissionDenied)
}

func TestExplainLocalPermissionsSources(t *testing.T) {
	f := localRoles(t)
	ctx := f.ctx
	thread, _ := f.thread(t)
	require.NoError(t, f.GrantServerPermission(ctx, SystemActorID, "helper", PermMessageManage))
	require.NoError(t, f.AssignServerRole(ctx, SystemActorID, f.member, "helper"))
	for _, key := range []RoleAssignmentTarget{f.group, f.room, thread} {
		require.NoError(t, f.change(f.owner, f.member, "helper", key, false))
	}
	require.NoError(t, f.change(f.owner, f.member, RoleOwner, thread, false))
	traces, sources, err := f.ExplainLocalPermissions(ctx, f.owner, f.member, f.room)
	require.NoError(t, err)
	require.Equal(t, []ExplainedRoleAssignment{{RoleName: "helper", AssignedOnServer: true, LocalTargets: []RoleAssignmentTarget{f.group, f.room}}}, sources)
	var decision PermissionExplanation
	for _, exp := range traces {
		if exp.Permission == PermMessageManage {
			decision = exp
		}
	}
	require.Equal(t, DecisionAllow, decision.State)
	require.Equal(t, LevelServer, decision.DecidedAt)
	require.Equal(t, "helper", decision.DecidedByRole)
	_, sources, err = f.ExplainLocalPermissions(ctx, f.owner, f.member, f.group)
	require.NoError(t, err)
	require.Equal(t, []ExplainedRoleAssignment{{RoleName: "helper", AssignedOnServer: true, LocalTargets: []RoleAssignmentTarget{f.group}}}, sources)
	_, _, err = f.ExplainLocalPermissions(ctx, f.owner, f.owner, f.room)
	require.ErrorIs(t, err, ErrPermissionDenied)
	_, _, err = f.ExplainLocalPermissions(ctx, f.manager, f.member, f.room)
	require.ErrorIs(t, err, ErrPermissionDenied)
	traces, sources, err = f.ExplainLocalPermissions(ctx, f.owner, f.member, thread)
	require.NoError(t, err)
	require.Equal(t, []ExplainedRoleAssignment{
		{RoleName: "helper", AssignedOnServer: true, LocalTargets: []RoleAssignmentTarget{f.group, f.room, thread}},
		{RoleName: RoleOwner, LocalTargets: []RoleAssignmentTarget{thread}},
	}, sources)
	var permissions []Permission
	for _, exp := range traces {
		permissions = append(permissions, exp.Permission)
		require.Equal(t, RoleOwner, exp.DecidedByRole)
	}
	require.ElementsMatch(t, []Permission{PermMessageRead, PermMessageReadInteractions, PermMessagePostInThread, PermMessagePostInInteractions, PermMessageAttach, PermMessageReact, PermMessageManage, PermRoleAssign}, permissions)
	dm, _, err := f.RoomCommands().StartDM(ctx, RoomStartDMInput{ActorID: f.member, ParticipantIDs: []string{f.manager}})
	require.NoError(t, err)
	conversation, err := f.RoomCommands().CreateRoom(ctx, RoomCreateInput{ActorID: f.member, Private: true})
	require.NoError(t, err)
	for _, key := range []RoleAssignmentTarget{{RoomID: dm.Id}, {RoomID: conversation.Id}, {RoomID: "missing"}, {GroupID: "missing"}} {
		_, _, err = f.ExplainLocalPermissions(ctx, f.owner, f.member, key)
		require.ErrorIs(t, err, ErrPermissionDenied)
		_, _, err = f.ListRoleAssignments(ctx, f.manager, RoleAssignmentFilter{Target: &key}, 50, 0)
		require.ErrorIs(t, err, ErrPermissionDenied)
	}
	allowBotCreation(t, ctx, f.ChattoCore, f.manager)
	bot, err := f.CreateBot(ctx, f.manager, "helper_bot", "Bot")
	require.NoError(t, err)
	require.NoError(t, f.change(f.owner, f.manager, RoleOwner, f.room, false))
	require.NoError(t, f.GrantUserRoomPermission(ctx, SystemActorID, f.room.RoomID, bot.User.Id, PermMessageManage))
	_, sources, err = f.ExplainLocalPermissions(ctx, f.owner, bot.User.Id, f.room)
	require.NoError(t, err)
	require.Equal(t, []ExplainedRoleAssignment{{RoleName: RoleOwner, LocalTargets: []RoleAssignmentTarget{f.room}}}, sources)
	_, _, err = f.ListRoleAssignments(ctx, bot.User.Id, RoleAssignmentFilter{Target: &f.room}, 50, 0)
	require.ErrorIs(t, err, ErrPermissionDenied)
	_, err = f.GetUserLocalRoleAssignments(ctx, f.owner, bot.User.Id, f.room)
	require.ErrorIs(t, err, ErrHumanAccountRequired)
}

func TestLocalRoleDirectoryGrant(t *testing.T) {
	f := localRoles(t)
	require.NoError(t, f.change(f.owner, f.manager, RoleOwner, f.room, false))
	reads := f.RoomDirectoryReads()
	active := withPrivilegedSelection(f.ctx, f.manager, true, localOwnerSelection(f.room))
	for _, tc := range []struct {
		kind        RoomKind
		group, room string
		want        *bool
	}{
		{KindChannel, f.group.GroupID, f.room.RoomID, new(true)},
		{KindChannel, f.group.GroupID, "", new(false)},
		{KindChannel, "", f.room.RoomID, nil},
		{KindDM, "", f.room.RoomID, nil},
	} {
		grant, err := reads.localRoleGrant(active, f.manager, tc.kind, tc.group, tc.room)
		require.NoError(t, err)
		require.Equal(t, tc.want, grant)
	}
	inactive := withPrivilegedSelection(f.ctx, f.manager, false, localOwnerSelection(f.room))
	grant, err := reads.localRoleGrant(inactive, f.manager, KindChannel, f.group.GroupID, f.room.RoomID)
	require.NoError(t, err)
	require.Equal(t, new(false), grant)
}
