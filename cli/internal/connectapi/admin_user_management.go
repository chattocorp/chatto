package connectapi

import (
	"context"
	"errors"
	"strings"

	"github.com/chattocorp/chatto/cli/internal/readmodel"

	"connectrpc.com/connect"
	"github.com/chattocorp/chatto/cli/internal/authctx"
	"github.com/chattocorp/chatto/cli/internal/core"
	adminv1 "github.com/chattocorp/chatto/cli/internal/pb/chatto/admin/v1"
	apiv1 "github.com/chattocorp/chatto/cli/internal/pb/chatto/api/v1"
	"google.golang.org/protobuf/types/known/timestamppb"
)

const (
	defaultAdminMemberLimit = 20
	maxAdminMemberLimit     = 100
)

type adminUserManagementService struct {
	api *API
}

func (s *adminUserManagementService) ListMembers(ctx context.Context, req *connect.Request[adminv1.ListMembersRequest]) (*connect.Response[adminv1.ListMembersResponse], error) {
	caller, err := requirePrincipal(ctx)
	if err != nil {
		return nil, err
	}
	limit, offset := apiPagination(req.Msg.GetPage(), defaultAdminMemberLimit, maxAdminMemberLimit)
	members, err := s.api.core.ListAdminMembers(ctx, targetActorID(caller), core.AdminMemberListInput{
		Search: req.Msg.GetSearch(),
		Limit:  limit,
		Offset: offset,
	})
	if err != nil {
		return nil, err
	}
	response := &adminv1.ListMembersResponse{
		UserIds: members.UserIDs,
		Page:    apiPageInfo(members.TotalCount, members.HasMore),
	}
	return connect.NewResponse(response), nil
}

func (s *adminUserManagementService) GetMember(ctx context.Context, req *connect.Request[adminv1.GetMemberRequest]) (*connect.Response[adminv1.GetMemberResponse], error) {
	caller, err := requirePrincipal(ctx)
	if err != nil {
		return nil, err
	}
	var userID string
	switch target := req.Msg.GetTarget().(type) {
	case *adminv1.GetMemberRequest_UserId:
		userID = strings.TrimSpace(target.UserId)
		if userID == "" {
			return nil, invalidArgument("user_id is required")
		}
	case *adminv1.GetMemberRequest_Login:
		login := strings.TrimSpace(target.Login)
		if login == "" {
			return nil, invalidArgument("login is required")
		}
		user, err := s.api.core.GetUserByLogin(ctx, login)
		if err != nil {
			return nil, err
		}
		userID = user.GetId()
	case *adminv1.GetMemberRequest_VerifiedEmail:
		if err := requireSystem(ctx); err != nil {
			return nil, err
		}
		email := strings.TrimSpace(target.VerifiedEmail)
		if email == "" {
			return nil, invalidArgument("verified_email is required")
		}
		user, err := s.api.core.GetUserByVerifiedEmail(ctx, email)
		if err != nil {
			return nil, err
		}
		userID = user.GetId()
	default:
		return nil, invalidArgument("provide exactly one member selector")
	}
	details, err := s.api.core.GetAdminMemberDetails(ctx, targetActorID(caller), userID)
	if err != nil {
		return nil, err
	}
	member, err := s.adminMember(ctx, *details.Member)
	if err != nil {
		return nil, err
	}
	response := &adminv1.GetMemberResponse{
		Member:                         member,
		Roles:                          adminAPIRolesFromAdminMemberRoles(details.Roles),
		AvailablePermissions:           corePermissionsToStrings(details.AvailablePermissions),
		ViewerCanAssignRoles:           details.ViewerCanAssignRoles,
		ViewerCanManageRoles:           details.ViewerCanManageRoles,
		ViewerCanManageUserPermissions: details.ViewerCanManageUserPermissions,
		AssignableRoleNames:            details.AssignableRoleNames,
		RevocableRoleNames:             details.RevocableRoleNames,
		RoleAssignmentLimitsEnforced:   true,
	}
	return connect.NewResponse(response), nil
}

func (s *adminUserManagementService) BatchGetMembers(ctx context.Context, req *connect.Request[adminv1.BatchGetMembersRequest]) (*connect.Response[adminv1.BatchGetMembersResponse], error) {
	caller, err := requirePrincipal(ctx)
	if err != nil {
		return nil, err
	}

	members, err := s.api.core.BatchGetAdminMembers(ctx, targetActorID(caller), req.Msg.GetUserIds())
	if err != nil {
		return nil, err
	}
	response, err := s.assembleAdminMembers(ctx, members)
	if err != nil {
		return nil, err
	}
	return connect.NewResponse(response), nil
}

func (s *adminUserManagementService) GetUserRoleAssignments(ctx context.Context, req *connect.Request[adminv1.GetUserRoleAssignmentsRequest]) (*connect.Response[adminv1.GetUserRoleAssignmentsResponse], error) {
	caller, err := requirePrincipal(ctx)
	if err != nil {
		return nil, err
	}
	assignments, err := s.api.core.GetUserRoleAssignments(ctx, targetActorID(caller), req.Msg.GetUserId())
	if err != nil {
		return nil, err
	}
	return connect.NewResponse(&adminv1.GetUserRoleAssignmentsResponse{
		Assignments: &adminv1.UserRoleAssignments{
			UserId: assignments.UserID, RoleNames: assignments.RoleNames,
			AssignableRoleNames: assignments.AssignableRoleNames,
			RevocableRoleNames:  assignments.RevocableRoleNames,
		},
	}), nil
}

func (s *adminUserManagementService) AssignRole(ctx context.Context, req *connect.Request[adminv1.AssignRoleRequest]) (*connect.Response[adminv1.AssignRoleResponse], error) {
	caller, err := requirePrincipal(ctx)
	if err != nil {
		return nil, err
	}
	if req.Msg.GetUserId() == "" {
		return nil, invalidArgument("user_id is required")
	}
	if req.Msg.GetRoleName() == "" {
		return nil, invalidArgument("role_name is required")
	}
	if err := s.api.core.AdminAssignServerRole(ctx, targetActorID(caller), req.Msg.GetUserId(), req.Msg.GetRoleName()); err != nil {
		return nil, err
	}
	member, err := s.adminMemberAfterMutation(ctx, targetActorID(caller), req.Msg.GetUserId())
	if err != nil {
		return nil, err
	}
	return connect.NewResponse(&adminv1.AssignRoleResponse{Member: member}), nil
}

func (s *adminUserManagementService) RevokeRole(ctx context.Context, req *connect.Request[adminv1.RevokeRoleRequest]) (*connect.Response[adminv1.RevokeRoleResponse], error) {
	caller, err := requirePrincipal(ctx)
	if err != nil {
		return nil, err
	}
	if req.Msg.GetUserId() == "" {
		return nil, invalidArgument("user_id is required")
	}
	if req.Msg.GetRoleName() == "" {
		return nil, invalidArgument("role_name is required")
	}
	if err := s.api.core.AdminRevokeServerRole(ctx, targetActorID(caller), req.Msg.GetUserId(), req.Msg.GetRoleName()); err != nil {
		return nil, err
	}
	member, err := s.adminMemberAfterMutation(ctx, targetActorID(caller), req.Msg.GetUserId())
	if err != nil {
		return nil, err
	}
	return connect.NewResponse(&adminv1.RevokeRoleResponse{Member: member}), nil
}

func (s *adminUserManagementService) ChangeUserPassword(ctx context.Context, req *connect.Request[adminv1.ChangeUserPasswordRequest]) (*connect.Response[adminv1.ChangeUserPasswordResponse], error) {
	caller, err := requirePrincipal(ctx)
	if err != nil {
		return nil, err
	}
	if req.Msg.GetUserId() == "" {
		return nil, invalidArgument("user_id is required")
	}
	if req.Msg.GetPassword() == "" {
		return nil, invalidArgument("password is required")
	}
	if targetActorID(caller) == req.Msg.GetUserId() {
		return nil, core.ErrPermissionDenied
	}
	canManage, err := s.api.core.CanManageUserAccounts(ctx, targetActorID(caller))
	if err != nil {
		return nil, err
	}
	if !canManage {
		return nil, core.ErrPermissionDenied
	}
	if caller.Kind != authctx.PrincipalSystem {
		if err := s.api.requireFreshCredential(ctx, caller, ""); err != nil {
			return nil, err
		}
	}
	if err := s.api.core.AdminSetUserPasswordAuthorized(ctx, targetActorID(caller), req.Msg.GetUserId(), req.Msg.GetPassword()); err != nil {
		return nil, err
	}
	member, err := s.adminMemberAfterMutation(ctx, targetActorID(caller), req.Msg.GetUserId())
	if err != nil {
		return nil, err
	}
	return connect.NewResponse(&adminv1.ChangeUserPasswordResponse{Member: member}), nil
}

func (s *adminUserManagementService) ClearUsernameCooldown(ctx context.Context, req *connect.Request[adminv1.ClearUsernameCooldownRequest]) (*connect.Response[adminv1.ClearUsernameCooldownResponse], error) {
	caller, err := requirePrincipal(ctx)
	if err != nil {
		return nil, err
	}
	if req.Msg.GetUserId() == "" {
		return nil, invalidArgument("user_id is required")
	}
	if err := s.api.core.AdminClearLoginChangeCooldown(ctx, targetActorID(caller), req.Msg.GetUserId()); err != nil {
		return nil, err
	}
	return connect.NewResponse(&adminv1.ClearUsernameCooldownResponse{}), nil
}

func (s *adminUserManagementService) SetUserDeactivated(ctx context.Context, req *connect.Request[adminv1.SetUserDeactivatedRequest]) (*connect.Response[adminv1.SetUserDeactivatedResponse], error) {
	caller, err := requireCaller(ctx)
	if err != nil {
		return nil, err
	}
	if err := s.api.core.SetUserDeactivated(ctx, caller.UserID, req.Msg.GetUserId(), req.Msg.GetDeactivated()); err != nil {
		return nil, err
	}
	member, err := s.adminMemberAfterMutation(ctx, caller.UserID, req.Msg.GetUserId())
	if err != nil {
		return nil, err
	}
	return connect.NewResponse(&adminv1.SetUserDeactivatedResponse{Member: member}), nil
}

func (s *adminUserManagementService) DeleteUser(ctx context.Context, req *connect.Request[adminv1.DeleteUserRequest]) (*connect.Response[adminv1.DeleteUserResponse], error) {
	caller, err := requirePrincipal(ctx)
	if err != nil {
		return nil, err
	}
	if req.Msg.GetUserId() == "" {
		return nil, invalidArgument("user_id is required")
	}
	if cred, ok := authctx.CredentialForContext(ctx); ok && cred.Kind == authctx.RuntimeCredentialKindPersonalAPIKey && req.Msg.GetUserId() == targetActorID(caller) {
		return nil, sessionRequired()
	}
	canDelete, err := s.api.core.CanDeleteUser(ctx, targetActorID(caller), req.Msg.GetUserId())
	if err != nil {
		return nil, err
	}
	if !canDelete {
		return nil, core.ErrPermissionDenied
	}
	if err := s.api.core.AdminDeleteUserAs(ctx, targetActorID(caller), req.Msg.GetUserId()); err != nil {
		return nil, err
	}
	return connect.NewResponse(&adminv1.DeleteUserResponse{}), nil
}

func (s *adminUserManagementService) adminMember(ctx context.Context, member core.AdminMember) (*adminv1.AdminMember, error) {
	presence, err := s.api.core.GetUserPresence(ctx, member.ID)
	if err != nil {
		presence = core.PresenceStatusOffline
	}
	return s.adminMemberWithPresence(ctx, member, presence)
}

func (s *adminUserManagementService) adminMemberWithPresence(ctx context.Context, member core.AdminMember, presence string) (*adminv1.AdminMember, error) {
	response := &adminv1.AdminMember{
		Roles:                       append([]string{}, member.Roles...),
		CreatedAt:                   member.CreatedAt,
		HasVerifiedEmail:            member.HasVerifiedEmail,
		VerifiedEmails:              append([]string{}, member.VerifiedEmails...),
		ViewerCanDeleteAccount:      member.ViewerCanDeleteAccount,
		Deactivated:                 member.Deactivated,
		ViewerCanChangeDeactivation: new(member.ViewerCanChangeDeactivation),
		User:                        adminMemberUserWithPresence(member, presence),
	}
	if err := setUserAvatarURLs(ctx, s.api, response.User, nil); err != nil {
		return nil, err
	}
	if member.PrimaryVerifiedEmail != "" {
		response.PrimaryVerifiedEmail = new(member.PrimaryVerifiedEmail)
	}
	if member.LastLoginChange != nil {
		response.LastLoginChange = timestamppb.New(*member.LastLoginChange)
	}
	return response, nil
}

func adminMemberUserWithPresence(member core.AdminMember, presence string) *apiv1.User {
	summary := &apiv1.User{
		Id:             member.ID,
		Login:          member.Login,
		DisplayName:    member.DisplayName,
		Deleted:        member.Deleted,
		Deactivated:    member.Deactivated,
		PresenceStatus: corePresenceStatusToAPI(presence),
		CustomStatus:   coreCustomStatusToAPI(member.CustomStatus),
	}
	if member.IsBot && !member.Deleted {
		summary.Bot = &apiv1.BotInfo{OwnerUserId: member.BotOwnerUserID}
	}
	if member.Bio != "" {
		summary.Bio = new(member.Bio)
	}
	if member.SharedTimezone != "" {
		summary.Timezone = new(member.SharedTimezone)
	}
	return summary
}

func (s *adminUserManagementService) adminMemberAfterMutation(ctx context.Context, actorID, userID string) (*adminv1.AdminMember, error) {
	user, err := s.api.core.GetUser(ctx, userID)
	if err != nil {
		return nil, err
	}
	return s.adminMemberAfterMutationForUser(ctx, actorID, user)
}

func (s *adminUserManagementService) adminMemberAfterMutationForUser(ctx context.Context, actorID string, user *readmodel.User) (*adminv1.AdminMember, error) {
	if user == nil {
		return nil, core.ErrNotFound
	}
	details, err := s.api.core.GetAdminMemberDetails(ctx, actorID, user.GetId())
	if err == nil {
		return s.adminMember(ctx, *details.Member)
	}
	if !errors.Is(err, core.ErrPermissionDenied) {
		return nil, err
	}
	roles, err := s.api.core.GetUserRoles(ctx, user.GetId())
	if err != nil {
		return nil, err
	}
	apiUser, err := userSummary(ctx, s.api, user, nil)
	if err != nil {
		return nil, err
	}
	response := &adminv1.AdminMember{
		Roles:       append([]string{}, roles...),
		CreatedAt:   user.GetCreatedAt(),
		User:        apiUser,
		Deactivated: user.GetDeactivated(),
	}
	return response, nil
}

func publicAPIRoleFromAdminMemberSummary(role core.AdminMemberRoleSummary) *apiv1.Role {
	return &apiv1.Role{
		Name:               role.Name,
		DisplayName:        role.DisplayName,
		Description:        role.Description,
		IsSystem:           role.IsSystem,
		Position:           role.Position,
		Pingable:           role.Pingable,
		RequiresShieldMode: role.RequiresShieldMode,
	}
}

func adminAPIRolesFromAdminMemberRoles(roles []core.AdminMemberRoleSummary) []*adminv1.AdminRole {
	out := make([]*adminv1.AdminRole, 0, len(roles))
	for _, role := range roles {
		out = append(out, &adminv1.AdminRole{Role: publicAPIRoleFromAdminMemberSummary(role)})
	}
	return out
}

func corePermissionsToStrings(perms []core.Permission) []string {
	out := make([]string, 0, len(perms))
	for _, perm := range perms {
		out = append(out, string(perm))
	}
	return out
}

func (s *adminUserManagementService) CreateUser(ctx context.Context, req *connect.Request[adminv1.CreateUserRequest]) (*connect.Response[adminv1.CreateUserResponse], error) {
	if err := requireSystem(ctx); err != nil {
		return nil, err
	}
	created, err := s.api.core.AdminCreateUserAs(ctx, core.SystemActorID, core.AdminCreateUserRequest{
		Login:         req.Msg.GetLogin(),
		DisplayName:   req.Msg.GetDisplayName(),
		Password:      req.Msg.GetPassword(),
		VerifiedEmail: req.Msg.GetVerifiedEmail(),
		RoleNames:     req.Msg.GetRoleNames(),
	})
	if err != nil {
		return nil, err
	}
	member, err := s.adminMemberAfterMutationForUser(ctx, core.SystemActorID, created.User)
	if err != nil {
		return nil, err
	}
	return connect.NewResponse(&adminv1.CreateUserResponse{Member: member}), nil
}

func (s *adminUserManagementService) AddVerifiedEmail(ctx context.Context, req *connect.Request[adminv1.AddVerifiedEmailRequest]) (*connect.Response[adminv1.AddVerifiedEmailResponse], error) {
	if err := requireSystem(ctx); err != nil {
		return nil, err
	}
	updated, err := s.api.core.AdminAddUserVerifiedEmailAs(ctx, core.SystemActorID, req.Msg.GetUserId(), req.Msg.GetEmail())
	if err != nil {
		return nil, err
	}
	member, err := s.adminMemberAfterMutationForUser(ctx, core.SystemActorID, updated.User)
	if err != nil {
		return nil, err
	}
	return connect.NewResponse(&adminv1.AddVerifiedEmailResponse{Member: member}), nil
}

func (s *adminUserManagementService) GetLoginPolicy(ctx context.Context, _ *connect.Request[adminv1.GetLoginPolicyRequest]) (*connect.Response[adminv1.GetLoginPolicyResponse], error) {
	if err := requireSystem(ctx); err != nil {
		return nil, err
	}
	return connect.NewResponse(&adminv1.GetLoginPolicyResponse{MaxLoginLength: uint32(s.api.core.LoginLengthLimit())}), nil
}
