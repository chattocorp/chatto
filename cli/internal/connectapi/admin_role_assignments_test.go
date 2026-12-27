package connectapi

import (
	"context"
	"testing"

	"connectrpc.com/connect"
	"github.com/chattocorp/chatto/cli/internal/core"
	adminv1 "github.com/chattocorp/chatto/cli/internal/pb/chatto/admin/v1"
	apiv1 "github.com/chattocorp/chatto/cli/internal/pb/chatto/api/v1"
	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/proto"
)

func TestAdminUserRoleAssignmentsRequireOnlyAssignmentAuthority(t *testing.T) {
	env := newConnectAPITestEnv(t)
	target, err := env.core.CreateUser(env.ctx, core.SystemActorID, "assignment-target", "Target", "password123")
	require.NoError(t, err)
	require.NoError(t, env.core.AddVerifiedEmailDirect(env.ctx, target.Id, "target@example.com"))
	require.NoError(t, env.core.GrantUserPermission(env.ctx, core.SystemActorID, env.viewer.Id, core.PermRoleAssign))
	ctx := withCaller(env.ctx, env.viewer)
	request := connect.NewRequest(&adminv1.GetUserRoleAssignmentsRequest{UserId: target.Id})
	_, err = env.adminUsers.GetUserRoleAssignments(env.ctx, request)
	require.Equal(t, connect.CodeUnauthenticated, errorCode(err))
	_, err = env.adminUsers.GetMember(ctx, connect.NewRequest(&adminv1.GetMemberRequest{Target: &adminv1.GetMemberRequest_UserId{UserId: target.Id}}))
	require.Equal(t, connect.CodePermissionDenied, errorCode(err))

	// This role grants no new authority; a role.assign-only delegate may use it.
	_, err = env.core.CreateServerRole(env.ctx, core.SystemActorID, "helper", "Helper", "", false)
	require.NoError(t, err)
	state, err := env.adminUsers.GetUserRoleAssignments(ctx, request)
	require.NoError(t, err)
	require.Equal(t, target.Id, state.Msg.GetAssignments().GetUserId())
	require.Empty(t, state.Msg.GetAssignments().GetRoleNames())
	require.Contains(t, state.Msg.GetAssignments().GetAssignableRoleNames(), "helper")
	require.NotContains(t, state.Msg.GetAssignments().GetAssignableRoleNames(), core.RoleModerator)
	require.NotContains(t, state.Msg.GetAssignments().GetAssignableRoleNames(), core.RoleOwner)
	require.NotContains(t, state.Msg.GetAssignments().GetAssignableRoleNames(), core.RoleEveryone)
	_, err = env.adminUsers.AssignRole(ctx, connect.NewRequest(&adminv1.AssignRoleRequest{UserId: target.Id, RoleName: "helper"}))
	require.NoError(t, err)
	state, err = env.adminUsers.GetUserRoleAssignments(ctx, request)
	require.NoError(t, err)
	require.Equal(t, []string{"helper"}, state.Msg.GetAssignments().GetRoleNames())
	require.Contains(t, state.Msg.GetAssignments().GetRevocableRoleNames(), "helper")

	// Scoped ceilings and deny removal must use the mutation policy, not only
	// the actor's server-level permission list.
	groups, err := env.core.ListRoomGroupsOrdered(env.ctx, core.KindChannel)
	require.NoError(t, err)
	room, err := env.core.CreateRoom(env.ctx, core.SystemActorID, core.KindChannel, groups[0].GetId(), "assignment-room", "")
	require.NoError(t, err)
	require.NoError(t, env.core.GrantRoomPermission(env.ctx, core.SystemActorID, room.Id, "helper", core.PermMessageManage))
	state, err = env.adminUsers.GetUserRoleAssignments(ctx, request)
	require.NoError(t, err)
	require.NotContains(t, state.Msg.GetAssignments().GetAssignableRoleNames(), "helper")
	require.NotContains(t, state.Msg.GetAssignments().GetRevocableRoleNames(), "helper")
	require.NoError(t, env.core.GrantUserRoomPermission(env.ctx, core.SystemActorID, room.Id, env.viewer.Id, core.PermMessageManage))
	state, err = env.adminUsers.GetUserRoleAssignments(ctx, request)
	require.NoError(t, err)
	require.Contains(t, state.Msg.GetAssignments().GetAssignableRoleNames(), "helper")
	require.Contains(t, state.Msg.GetAssignments().GetRevocableRoleNames(), "helper")
	require.NoError(t, env.core.DenyServerPermission(env.ctx, core.SystemActorID, "helper", core.PermRoomCreate))
	state, err = env.adminUsers.GetUserRoleAssignments(ctx, request)
	require.NoError(t, err)
	require.Contains(t, state.Msg.GetAssignments().GetAssignableRoleNames(), "helper")
	require.NotContains(t, state.Msg.GetAssignments().GetRevocableRoleNames(), "helper")

	// Every request rechecks authority, including after a grant is lost/regained.
	require.NoError(t, env.core.ClearUserPermissionState(env.ctx, core.SystemActorID, env.viewer.Id, core.PermRoleAssign))
	_, err = env.adminUsers.GetUserRoleAssignments(ctx, connect.NewRequest(&adminv1.GetUserRoleAssignmentsRequest{UserId: "missing"}))
	require.Equal(t, connect.CodePermissionDenied, errorCode(err))
	require.NoError(t, env.core.GrantUserPermission(env.ctx, core.SystemActorID, env.viewer.Id, core.PermRoleAssign))
	_, err = env.adminUsers.GetUserRoleAssignments(ctx, request)
	require.NoError(t, err)
	_, err = env.adminUsers.GetUserRoleAssignments(ctx, connect.NewRequest(&adminv1.GetUserRoleAssignmentsRequest{UserId: "missing"}))
	require.Equal(t, connect.CodeNotFound, errorCode(err))
	_, err = env.adminUsers.GetUserRoleAssignments(ctx, connect.NewRequest(&adminv1.GetUserRoleAssignmentsRequest{}))
	require.Equal(t, connect.CodeInvalidArgument, errorCode(err))

	allowBotCreation(t, env.ctx, env.core, env.viewer.Id)
	bot, err := env.core.CreateBot(env.ctx, env.viewer.Id, "assignment-bot", "Bot")
	require.NoError(t, err)
	_, err = env.adminUsers.GetUserRoleAssignments(ctx, connect.NewRequest(&adminv1.GetUserRoleAssignmentsRequest{UserId: bot.User.GetId()}))
	require.Equal(t, connect.CodeFailedPrecondition, errorCode(err))
	require.NoError(t, env.core.DeleteUser(env.ctx, core.SystemActorID, target.Id))
	_, err = env.adminUsers.GetUserRoleAssignments(ctx, request)
	require.Equal(t, connect.CodeNotFound, errorCode(err))
}

func TestAdminUserRoleAssignmentsMatchMemberLimits(t *testing.T) {
	env := newConnectAPITestEnv(t)
	require.NoError(t, env.core.AssignOwnerRole(env.ctx, env.viewer.Id))
	ctx := withCaller(env.ctx, env.viewer)
	request := connect.NewRequest(&adminv1.GetUserRoleAssignmentsRequest{UserId: env.viewer.Id})
	_, err := env.adminUsers.GetUserRoleAssignments(withBearerCredential(env.ctx, env.viewer, "inactive-review-session"), request)
	require.Equal(t, connect.CodePermissionDenied, errorCode(err))
	_, err = env.adminUsers.GetUserRoleAssignments(withArmedBearerCredential(env.ctx, env.viewer, "active-review-session"), request)
	require.NoError(t, err)
	state, err := env.adminUsers.GetUserRoleAssignments(ctx, connect.NewRequest(&adminv1.GetUserRoleAssignmentsRequest{UserId: env.viewer.Id}))
	require.NoError(t, err)
	details, err := env.adminUsers.GetMember(ctx, connect.NewRequest(&adminv1.GetMemberRequest{Target: &adminv1.GetMemberRequest_UserId{UserId: env.viewer.Id}}))
	require.NoError(t, err)
	require.ElementsMatch(t, details.Msg.GetMember().GetRoles(), state.Msg.GetAssignments().GetRoleNames())
	require.Equal(t, details.Msg.GetAssignableRoleNames(), state.Msg.GetAssignments().GetAssignableRoleNames())
	require.Equal(t, details.Msg.GetRevocableRoleNames(), state.Msg.GetAssignments().GetRevocableRoleNames())
	require.NotContains(t, state.Msg.GetAssignments().GetRevocableRoleNames(), core.RoleOwner)
	require.NotContains(t, state.Msg.GetAssignments().GetRevocableRoleNames(), core.RoleAdmin)
}

func TestLocalRoleHandlers(t *testing.T) {
	env := newConnectAPITestEnv(t)
	member, err := env.core.CreateUser(env.ctx, core.SystemActorID, "local-member", "Member", "password123")
	require.NoError(t, err)
	require.NoError(t, env.core.AssignOwnerRole(env.ctx, env.viewer.Id))
	owner := withArmedBearerCredential(env.ctx, env.viewer, "active")
	inactive := withBearerCredential(env.ctx, env.viewer, "inactive")
	groupID := env.defaultRoomGroupID(t)
	room, err := env.core.CreateRoom(env.ctx, core.SystemActorID, core.KindChannel, groupID, "roster", "")
	require.NoError(t, err)
	group := apiRoleAssignmentTarget(core.RoleAssignmentTarget{GroupID: groupID})
	local := apiRoleAssignmentTarget(core.RoleAssignmentTarget{RoomID: room.Id})
	assignment := &apiv1.LocalRoleAssignment{RoleName: core.RoleModerator, Target: local}
	grant := connect.NewRequest(&adminv1.AssignLocalRoleRequest{UserId: member.Id, Assignment: assignment})
	revoke := connect.NewRequest(&adminv1.RevokeLocalRoleRequest{UserId: member.Id, Assignment: assignment})
	get := connect.NewRequest(&adminv1.GetUserLocalRoleAssignmentsRequest{UserId: member.Id, Target: local})
	list := connect.NewRequest(&adminv1.ListLocalRoleAssignmentsRequest{Target: local})
	explain := connect.NewRequest(&adminv1.ExplainLocalPermissionsRequest{UserId: member.Id, Target: local})

	allowBotCreation(t, env.ctx, env.core, env.viewer.Id)
	bot, err := env.core.CreateBot(env.ctx, env.viewer.Id, "local-bot", "Bot")
	require.NoError(t, err)
	denied := func(ctx context.Context, code connect.Code) {
		t.Helper()
		_, err := env.adminUsers.AssignLocalRole(ctx, grant)
		requireConnectCode(t, err, code)
		_, err = env.adminUsers.GetUserLocalRoleAssignments(ctx, get)
		requireConnectCode(t, err, code)
		_, err = env.adminUsers.ListLocalRoleAssignments(ctx, list)
		requireConnectCode(t, err, code)
		_, err = env.permissions.ExplainLocalPermissions(ctx, explain)
		requireConnectCode(t, err, code)
		_, err = env.adminUsers.RevokeLocalRole(ctx, revoke)
		requireConnectCode(t, err, code)
	}
	denied(env.ctx, connect.CodeUnauthenticated)
	denied(withCaller(env.ctx, bot.User), connect.CodePermissionDenied)
	_, err = env.adminUsers.AssignLocalRole(owner, connect.NewRequest(&adminv1.AssignLocalRoleRequest{
		UserId: member.Id, Assignment: &apiv1.LocalRoleAssignment{RoleName: core.RoleOwner},
	}))
	requireConnectCode(t, err, connect.CodeInvalidArgument)
	_, err = env.adminUsers.AssignLocalRole(owner, grant)
	require.NoError(t, err)
	_, err = env.adminUsers.AssignLocalRole(owner, connect.NewRequest(&adminv1.AssignLocalRoleRequest{
		UserId: member.Id, Assignment: &apiv1.LocalRoleAssignment{RoleName: core.RoleModerator, Target: group},
	}))
	require.NoError(t, err)
	denied(inactive, connect.CodePermissionDenied)

	legacy, err := env.adminUsers.GetUserRoleAssignments(owner, connect.NewRequest(&adminv1.GetUserRoleAssignmentsRequest{UserId: member.Id}))
	require.NoError(t, err)
	require.Empty(t, legacy.Msg.Assignments.RoleNames)
	state, err := env.adminUsers.GetUserLocalRoleAssignments(owner, get)
	require.NoError(t, err)
	require.Equal(t, []string{core.RoleModerator}, state.Msg.Assignments.RoleNames)
	require.Contains(t, state.Msg.Assignments.RevocableRoleNames, core.RoleModerator)
	require.True(t, proto.Equal(local, state.Msg.Assignments.Target))
	roster, err := env.adminUsers.ListLocalRoleAssignments(owner, list)
	require.NoError(t, err)
	require.EqualValues(t, 1, roster.Msg.Page.TotalCount)
	require.Len(t, roster.Msg.Assignments, 1)
	require.Equal(t, member.Id, roster.Msg.Assignments[0].UserId)
	require.True(t, proto.Equal(assignment, roster.Msg.Assignments[0].Assignment))
	trace, err := env.permissions.ExplainLocalPermissions(owner, explain)
	require.NoError(t, err)
	require.NotEmpty(t, trace.Msg.Explanations)
	require.Len(t, trace.Msg.Assignments, 1)
	source := trace.Msg.Assignments[0]
	require.Equal(t, core.RoleModerator, source.RoleName)
	require.False(t, source.AssignedOnServer)
	require.Len(t, source.LocalTargets, 2)

	// The same caller can manage the room without seeing the group row,
	// even in a user search with a page boundary between the two rows.
	require.NoError(t, env.core.GrantUserRoomPermission(env.ctx, core.SystemActorID, room.Id, env.viewer.Id, core.PermRoleAssign))
	filtered, err := env.adminUsers.ListLocalRoleAssignments(inactive, connect.NewRequest(&adminv1.ListLocalRoleAssignmentsRequest{
		UserId: new(member.Id), Page: &apiv1.PageRequest{Limit: 1},
	}))
	require.NoError(t, err)
	require.Len(t, filtered.Msg.Assignments, 1)
	require.True(t, proto.Equal(assignment, filtered.Msg.Assignments[0].Assignment))
	require.EqualValues(t, 1, filtered.Msg.Page.TotalCount)
	require.False(t, filtered.Msg.Page.HasMore)
	_, err = env.adminUsers.ListLocalRoleAssignments(inactive, connect.NewRequest(&adminv1.ListLocalRoleAssignmentsRequest{Target: group}))
	requireConnectCode(t, err, connect.CodePermissionDenied)

	_, err = env.adminUsers.RevokeLocalRole(owner, revoke)
	require.NoError(t, err)
	state, err = env.adminUsers.GetUserLocalRoleAssignments(owner, get)
	require.NoError(t, err)
	require.Empty(t, state.Msg.Assignments.RoleNames)
	trace, err = env.permissions.ExplainLocalPermissions(owner, explain)
	require.NoError(t, err)
	require.Len(t, trace.Msg.Assignments, 1)
	require.Len(t, trace.Msg.Assignments[0].LocalTargets, 1)
	require.True(t, proto.Equal(group, trace.Msg.Assignments[0].LocalTargets[0]))
}

func TestLocalRoleFilterRejectsLossyQueries(t *testing.T) {
	key := core.RoleAssignmentTarget{RoomID: "room", ThreadRootEventID: "root"}
	msg := &adminv1.ListLocalRoleAssignmentsRequest{UserId: new("member"), RoleName: new("helper"), Target: apiRoleAssignmentTarget(key)}
	filter, err := localRoleFilter(msg)
	require.NoError(t, err)
	require.Equal(t, core.LocalRoleFilter{UserID: "member", RoleName: "helper", Target: &key}, filter)
	msg.ProtoReflect().SetUnknown([]byte{80, 1})
	for _, invalid := range []*adminv1.ListLocalRoleAssignmentsRequest{msg, {UserId: new("")}, {RoleName: new("")}, {Target: &apiv1.RoleAssignmentTarget{}}} {
		_, err := localRoleFilter(invalid)
		require.ErrorIs(t, err, core.ErrInvalidArgument)
	}
}

func TestLocalOwnerOverrideHasNoMatrixLevel(t *testing.T) {
	for _, level := range []core.PermissionLevel{core.LevelGroup, core.LevelRoom, core.LevelThread} {
		exp := apiPermissionExplanation(core.PermissionExplanation{State: core.DecisionAllow, DecidedAt: level, DecidedByRole: core.RoleOwner, Trace: []core.TraceEntry{{Level: level, RoleName: core.RoleOwner, Decision: core.DecisionAllow}}})
		require.Zero(t, exp.DecidedAt)
		require.Zero(t, exp.Trace[0].Level)
		require.True(t, exp.Trace[0].Applied)
	}
	require.Equal(t, adminv1.PermissionDecisionLevel_PERMISSION_DECISION_LEVEL_SERVER, apiPermissionDecisionLevel(core.LevelServer, core.RoleOwner))
	require.Equal(t, adminv1.PermissionDecisionLevel_PERMISSION_DECISION_LEVEL_ROOM, apiPermissionDecisionLevel(core.LevelRoom, "helper"))
}
