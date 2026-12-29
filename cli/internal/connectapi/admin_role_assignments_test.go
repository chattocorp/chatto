package connectapi

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"connectrpc.com/connect"
	"github.com/chattocorp/chatto/cli/internal/config"
	"github.com/chattocorp/chatto/cli/internal/core"
	adminv1 "github.com/chattocorp/chatto/cli/internal/pb/chatto/admin/v1"
	"github.com/chattocorp/chatto/cli/internal/pb/chatto/admin/v1/adminv1connect"
	apiv1 "github.com/chattocorp/chatto/cli/internal/pb/chatto/api/v1"
	"github.com/chattocorp/chatto/cli/internal/pb/chatto/api/v1/apiv1connect"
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
	assignment := &apiv1.RoleAssignment{RoleName: core.RoleModerator, Scope: local}
	grant := connect.NewRequest(&adminv1.AssignRoleRequest{UserId: member.Id, Assignment: assignment})
	revoke := connect.NewRequest(&adminv1.RevokeRoleRequest{UserId: member.Id, Assignment: assignment})
	get := connect.NewRequest(&adminv1.GetUserRoleAssignmentsRequest{UserId: member.Id, Scope: local})
	list := connect.NewRequest(&adminv1.ListRoleAssignmentsRequest{Scope: local})
	explain := connect.NewRequest(&adminv1.ExplainPermissionsRequest{UserId: member.Id, AssignmentScope: local})

	allowBotCreation(t, env.ctx, env.core, env.viewer.Id)
	bot, err := env.core.CreateBot(env.ctx, env.viewer.Id, "local-bot", "Bot")
	require.NoError(t, err)
	denied := func(ctx context.Context, code connect.Code) {
		t.Helper()
		_, err := env.adminUsers.AssignRole(ctx, grant)
		requireConnectCode(t, err, code)
		_, err = env.adminUsers.GetUserRoleAssignments(ctx, get)
		requireConnectCode(t, err, code)
		_, err = env.adminUsers.ListRoleAssignments(ctx, list)
		requireConnectCode(t, err, code)
		_, err = env.permissions.ExplainPermissions(ctx, explain)
		requireConnectCode(t, err, code)
		_, err = env.adminUsers.RevokeRole(ctx, revoke)
		requireConnectCode(t, err, code)
	}
	denied(env.ctx, connect.CodeUnauthenticated)
	denied(withCaller(env.ctx, bot.User), connect.CodePermissionDenied)
	_, err = env.adminUsers.AssignRole(owner, connect.NewRequest(&adminv1.AssignRoleRequest{
		UserId: member.Id, Assignment: &apiv1.RoleAssignment{RoleName: core.RoleOwner, Scope: &apiv1.RoleAssignmentScope{}},
	}))
	requireConnectCode(t, err, connect.CodeInvalidArgument)
	grant.Msg.ProtoReflect().SetUnknown([]byte{80, 1})
	_, err = env.adminUsers.AssignRole(owner, grant)
	requireConnectCode(t, err, connect.CodeInvalidArgument)
	grant.Msg.ProtoReflect().SetUnknown(nil)
	assignment.ProtoReflect().SetUnknown([]byte{80, 1})
	_, err = env.adminUsers.RevokeRole(owner, revoke)
	requireConnectCode(t, err, connect.CodeInvalidArgument)
	assignment.ProtoReflect().SetUnknown(nil)
	explain.Msg.RoomId = room.Id
	_, err = env.permissions.ExplainPermissions(owner, explain)
	requireConnectCode(t, err, connect.CodeInvalidArgument)
	explain.Msg.RoomId = ""
	grant.Msg.RoleName = core.RoleOwner
	_, err = env.adminUsers.AssignRole(owner, grant)
	requireConnectCode(t, err, connect.CodeInvalidArgument)
	grant.Msg.RoleName = ""
	grantResult, err := env.adminUsers.AssignRole(owner, grant)
	require.NoError(t, err)
	require.Nil(t, grantResult.Msg.Member)
	_, err = env.adminUsers.AssignRole(owner, connect.NewRequest(&adminv1.AssignRoleRequest{
		UserId: member.Id, Assignment: &apiv1.RoleAssignment{RoleName: core.RoleModerator, Scope: group},
	}))
	require.NoError(t, err)
	denied(inactive, connect.CodePermissionDenied)

	legacy, err := env.adminUsers.GetUserRoleAssignments(owner, connect.NewRequest(&adminv1.GetUserRoleAssignmentsRequest{UserId: member.Id}))
	require.NoError(t, err)
	require.Empty(t, legacy.Msg.Assignments.RoleNames)
	state, err := env.adminUsers.GetUserRoleAssignments(owner, get)
	require.NoError(t, err)
	require.Equal(t, []string{core.RoleModerator}, state.Msg.Assignments.RoleNames)
	require.Contains(t, state.Msg.Assignments.RevocableRoleNames, core.RoleModerator)
	require.True(t, proto.Equal(local, state.Msg.Assignments.Scope))
	roster, err := env.adminUsers.ListRoleAssignments(owner, list)
	require.NoError(t, err)
	require.EqualValues(t, 1, roster.Msg.Page.TotalCount)
	require.Len(t, roster.Msg.Assignments, 1)
	require.Equal(t, member.Id, roster.Msg.Assignments[0].UserId)
	require.True(t, proto.Equal(assignment, roster.Msg.Assignments[0].Assignment))
	trace, err := env.permissions.ExplainPermissions(owner, explain)
	require.NoError(t, err)
	require.NotEmpty(t, trace.Msg.Explanations)
	require.Len(t, trace.Msg.Assignments, 2)
	require.True(t, proto.Equal(local, trace.Msg.AssignmentScope))
	require.True(t, proto.Equal(group, trace.Msg.Assignments[0].Scope))
	require.True(t, proto.Equal(assignment, trace.Msg.Assignments[1]))
	// The same caller can manage the room without seeing the group row,
	// even in a user search with a page boundary between the two rows.
	require.NoError(t, env.core.GrantUserRoomPermission(env.ctx, core.SystemActorID, room.Id, env.viewer.Id, core.PermRoleAssign))
	serverGrant := connect.NewRequest(&adminv1.AssignRoleRequest{UserId: member.Id, Assignment: &apiv1.RoleAssignment{RoleName: core.RoleModerator}})
	_, err = env.adminUsers.AssignRole(inactive, serverGrant)
	requireConnectCode(t, err, connect.CodePermissionDenied)
	serverResult, err := env.adminUsers.AssignRole(owner, serverGrant)
	require.NoError(t, err)
	require.NotNil(t, serverResult.Msg.Member)
	all := connect.NewRequest(&adminv1.ListRoleAssignmentsRequest{UserId: new(member.Id), Page: &apiv1.PageRequest{Limit: 1}})
	first, err := env.adminUsers.ListRoleAssignments(owner, all)
	require.NoError(t, err)
	require.EqualValues(t, 3, first.Msg.Page.TotalCount)
	require.Nil(t, first.Msg.Assignments[0].Assignment.Scope)
	all.Msg.ScopedOnly = true
	only, err := env.adminUsers.ListRoleAssignments(owner, all)
	require.NoError(t, err)
	require.EqualValues(t, 2, only.Msg.Page.TotalCount)
	require.NotNil(t, only.Msg.Assignments[0].Assignment.Scope)
	filtered, err := env.adminUsers.ListRoleAssignments(inactive, connect.NewRequest(&adminv1.ListRoleAssignmentsRequest{
		UserId: new(member.Id), Page: &apiv1.PageRequest{Limit: 1},
	}))
	require.NoError(t, err)
	require.Len(t, filtered.Msg.Assignments, 1)
	require.True(t, proto.Equal(assignment, filtered.Msg.Assignments[0].Assignment))
	require.EqualValues(t, 1, filtered.Msg.Page.TotalCount)
	require.False(t, filtered.Msg.Page.HasMore)
	_, err = env.adminUsers.ListRoleAssignments(inactive, connect.NewRequest(&adminv1.ListRoleAssignmentsRequest{Scope: group}))
	requireConnectCode(t, err, connect.CodePermissionDenied)

	_, err = env.adminUsers.RevokeRole(owner, connect.NewRequest(&adminv1.RevokeRoleRequest{UserId: member.Id, Assignment: serverGrant.Msg.Assignment}))
	require.NoError(t, err)
	_, err = env.adminUsers.RevokeRole(owner, revoke)
	require.NoError(t, err)
	state, err = env.adminUsers.GetUserRoleAssignments(owner, get)
	require.NoError(t, err)
	require.Empty(t, state.Msg.Assignments.RoleNames)
	trace, err = env.permissions.ExplainPermissions(owner, explain)
	require.NoError(t, err)
	require.Len(t, trace.Msg.Assignments, 1)

	require.True(t, proto.Equal(group, trace.Msg.Assignments[0].Scope))
}

func TestRoleAssignmentFilterRejectsLossyQueries(t *testing.T) {
	key := core.RoleAssignmentTarget{RoomID: "room", ThreadRootEventID: "root"}
	msg := &adminv1.ListRoleAssignmentsRequest{UserId: new("member"), RoleName: new("helper"), Scope: apiRoleAssignmentTarget(key)}
	filter, err := roleAssignmentFilter(msg)
	require.NoError(t, err)
	require.Equal(t, core.RoleAssignmentFilter{UserID: "member", RoleName: "helper", Target: &key}, filter)
	msg.ProtoReflect().SetUnknown([]byte{80, 1})
	for _, invalid := range []*adminv1.ListRoleAssignmentsRequest{msg, {UserId: new("")}, {RoleName: new("")}, {Scope: &apiv1.RoleAssignmentScope{}}} {
		_, err := roleAssignmentFilter(invalid)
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

// A misspelled field must fail before invoking a handler. Exercise both
// Connect JSON codec names so a charset cannot bypass this check.
func TestRoleAssignmentStrictJSON(t *testing.T) {
	for _, path := range []string{adminv1connect.AdminUserServiceAssignRoleProcedure, adminv1connect.AdminUserServiceRevokeRoleProcedure, adminv1connect.AdminUserServiceListRoleAssignmentsProcedure, apiv1connect.ViewerServiceActivatePrivilegedRolesProcedure} {
		handler := connect.NewUnaryHandler(path, func(_ context.Context, _ *connect.Request[adminv1.AssignRoleRequest]) (*connect.Response[adminv1.AssignRoleResponse], error) {
			return connect.NewResponse(&adminv1.AssignRoleResponse{}), nil
		}, HandlerOptionsForWebserver(config.WebserverConfig{})...)
		for _, mime := range []string{"application/json", "application/json; charset=utf-8"} {
			for _, assignment := range []string{`{"roleName":"owner","scpoe":{"roomId":"R"}}`, `{"roleName":"owner","scope":{"romId":"R"}}`, `{"roleName":"owner","scope":{"roomId":"R","extra":1}}`, `{"roleName":"owner","scope":{}}`, `{"roleName":"owner","scope":{"thread":{"roomId":"R"}}}`, `{"roleName":"owner","scope":null}`} {
				req := httptest.NewRequest(http.MethodPost, path, strings.NewReader(`{"userId":"U","assignment":`+assignment+`}`))
				req.Header.Set("Content-Type", mime)
				w := httptest.NewRecorder()
				handler.ServeHTTP(w, req)
				if strings.Contains(assignment, "null") {
					require.Equal(t, http.StatusOK, w.Code)
				} else {
					require.Equal(t, http.StatusBadRequest, w.Code, "%s %s %s", path, mime, assignment)
				}
			}
		}
	}
}
