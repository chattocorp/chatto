package connectapi

import (
	"context"

	"github.com/chattocorp/chatto/cli/internal/core"
	adminv1 "github.com/chattocorp/chatto/cli/internal/pb/chatto/admin/v1"
	apiv1 "github.com/chattocorp/chatto/cli/internal/pb/chatto/api/v1"
)

// assembleAdminMembers reads the shared presence snapshot once per batch.
// Singular reads and mutation responses retain their authoritative KV reads.
func (s *adminUserManagementService) assembleAdminMembers(ctx context.Context, members *core.AdminMemberList) (*adminv1.BatchGetMembersResponse, error) {
	ids := make([]string, 0, len(members.Users))
	for _, member := range members.Users {
		ids = append(ids, member.ID)
	}
	presences, err := s.api.core.GetUserPresences(ctx, ids)
	if err != nil {
		return nil, err
	}
	response := &adminv1.BatchGetMembersResponse{
		Members: make([]*adminv1.AdminMember, 0, len(members.Users)),
		Roles:   make([]*apiv1.Role, 0, len(members.Roles)),
	}
	for _, member := range members.Users {
		apiMember, err := s.adminMemberWithPresence(ctx, member, presences[member.ID])
		if err != nil {
			return nil, err
		}
		response.Members = append(response.Members, apiMember)
	}
	for _, role := range members.Roles {
		response.Roles = append(response.Roles, publicAPIRoleFromAdminMemberSummary(role))
	}
	return response, nil
}
