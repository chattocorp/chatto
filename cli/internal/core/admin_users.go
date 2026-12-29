package core

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/chattocorp/chatto/cli/internal/readmodel"
)

// AdminUserView is the core representation returned by operator user
// administration workflows.
type AdminUserView struct {
	User           *readmodel.User
	RoleNames      []string
	VerifiedEmails []VerifiedEmail
}

// AdminUserList is a paginated operator user listing.
type AdminUserList struct {
	Users      []*AdminUserView
	TotalCount int
	HasMore    bool
}

// AdminCreateUserRequest describes one operator-created user.
type AdminCreateUserRequest struct {
	Login         string
	DisplayName   string
	Password      string
	VerifiedEmail string
	RoleNames     []string
}

// AdminUpdateOperatorUserRequest describes one operator profile update.
type AdminUpdateOperatorUserRequest struct {
	UserID      string
	Login       *string
	DisplayName *string
}

// AdminListUsers returns users with their admin-facing role and verified-email
// data hydrated.
func (c *ChattoCore) AdminListUsers(ctx context.Context, search string, limit, offset int) (*AdminUserList, error) {
	if limit <= 0 {
		limit = 20
	}
	if limit > 100 {
		limit = 100
	}
	if offset < 0 {
		return nil, ErrInvalidArgument
	}

	search = strings.TrimSpace(search)
	if strings.Contains(search, "@") {
		user, err := c.GetUserByVerifiedEmail(ctx, search)
		if errors.Is(err, ErrNotFound) {
			return &AdminUserList{}, nil
		}
		if err != nil {
			return nil, err
		}
		if offset > 0 {
			return &AdminUserList{TotalCount: 1}, nil
		}
		view, err := c.AdminGetUser(ctx, user.GetId())
		if err != nil {
			return nil, err
		}
		return &AdminUserList{
			Users:      []*AdminUserView{view},
			TotalCount: 1,
		}, nil
	}

	ids, totalCount, err := c.ListServerMemberIDs(ctx, search, limit, offset)
	if err != nil {
		return nil, err
	}
	users := make([]*AdminUserView, 0, len(ids))
	for _, id := range ids {
		user, err := c.AdminGetUser(ctx, id)
		if errors.Is(err, ErrNotFound) {
			continue
		}
		if err != nil {
			return nil, err
		}
		users = append(users, user)
	}
	return &AdminUserList{
		Users:      users,
		TotalCount: totalCount,
		HasMore:    offset+len(users) < totalCount,
	}, nil
}

// AdminGetUser returns a hydrated operator view for one user ID.
func (c *ChattoCore) AdminGetUser(ctx context.Context, userID string) (*AdminUserView, error) {
	user, err := c.GetUser(ctx, userID)
	if err != nil {
		return nil, err
	}
	roles, err := c.GetUserRoles(ctx, userID)
	if err != nil {
		return nil, err
	}
	emails, err := c.GetVerifiedEmails(ctx, userID)
	if err != nil {
		return nil, err
	}
	return &AdminUserView{
		User:           user,
		RoleNames:      append([]string(nil), roles...),
		VerifiedEmails: append([]VerifiedEmail(nil), emails...),
	}, nil
}

// AdminCreateUserAs commits the account and trusted email together. Role
// assignments follow. A failed response read must never undo completed writes.
func (c *ChattoCore) AdminCreateUserAs(ctx context.Context, actorID string, req AdminCreateUserRequest) (*AdminUserView, error) {
	var authorize func() error
	if actorID != SystemActorID {
		authorize = func() error { return c.authorizeProvisioning(ctx, actorID, req) }
		if err := authorize(); err != nil {
			return nil, err
		}
	}
	displayName := strings.TrimSpace(req.DisplayName)
	if displayName == "" {
		displayName = LoginDisplayName(req.Login)
	}
	for _, roleName := range req.RoleNames {
		if roleName == RoleEveryone {
			return nil, ErrImplicitRole
		}
		if !c.rbacModel.roleExists(roleName) {
			return nil, ErrRoleNotFound
		}
	}

	user, err := c.createUserWithOptions(ctx, actorID, req.Login, displayName, req.Password, userCreationOptions{
		authorize:     authorize,
		trustedEmails: nonemptyOperatorEmail(strings.ToLower(strings.TrimSpace(req.VerifiedEmail))),
	})
	if err != nil {
		return nil, err
	}
	for _, roleName := range req.RoleNames {
		if err := c.AssignServerRoleToExistingUser(ctx, actorID, user.GetId(), roleName); err != nil {
			cleanup, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
			defer cancel()
			c.rollbackUserCreation(cleanup, user)
			return nil, fmt.Errorf("failed to assign role to new user: %w", err)
		}
	}

	return c.AdminGetUser(ctx, user.GetId())
}

// AdminUpdateOperatorUser updates operator-managed profile fields and returns
// the hydrated user view.
func (c *ChattoCore) AdminUpdateOperatorUser(ctx context.Context, req AdminUpdateOperatorUserRequest) (*AdminUserView, error) {
	if req.Login == nil && req.DisplayName == nil {
		return nil, ErrInvalidArgument
	}
	user, err := c.AdminUpdateUserProfile(ctx, req.UserID, req.Login, req.DisplayName, nil)
	if err != nil {
		return nil, err
	}
	return c.AdminGetUser(ctx, user.GetId())
}

// AdminSetUserPasswordAs sets a user's password with an explicit actor.
func (c *ChattoCore) AdminSetUserPasswordAs(ctx context.Context, actorID, userID, password string) (*AdminUserView, error) {
	if err := c.SetPasswordHashAs(ctx, actorID, userID, password); err != nil {
		return nil, err
	}
	return c.AdminGetUser(ctx, userID)
}

// AdminDeleteUserAs permanently deletes a user with an explicit actor.
func (c *ChattoCore) AdminDeleteUserAs(ctx context.Context, actorID, userID string) error {
	if err := c.requireHumanUser(ctx, userID); err != nil {
		return err
	}
	return c.DeleteUser(ctx, actorID, userID)
}

// AdminAddUserVerifiedEmailAs adds an already-verified email with an explicit actor.
func (c *ChattoCore) AdminAddUserVerifiedEmailAs(ctx context.Context, actorID, userID, email string) (*AdminUserView, error) {
	if actorID != SystemActorID {
		if actorID == userID {
			return nil, ErrPermissionDenied
		}
		if err := c.RequireIdentityManager(ctx, actorID); err != nil {
			return nil, err
		}
	}
	if err := c.AddVerifiedEmailDirectAs(ctx, actorID, userID, email); err != nil {
		return nil, err
	}
	return c.AdminGetUser(ctx, userID)
}

// AdminAssignUserRole assigns a role to an existing user.
func (c *ChattoCore) AdminAssignUserRole(ctx context.Context, userID, roleName string) (*AdminUserView, error) {
	if err := c.AssignServerRoleToExistingUser(ctx, SystemActorID, userID, roleName); err != nil {
		return nil, err
	}
	return c.AdminGetUser(ctx, userID)
}

// AdminRevokeUserRole revokes a role from an existing user.
func (c *ChattoCore) AdminRevokeUserRole(ctx context.Context, userID, roleName string) (*AdminUserView, error) {
	if err := c.RevokeServerRoleFromExistingUser(ctx, SystemActorID, userID, roleName); err != nil {
		return nil, err
	}
	return c.AdminGetUser(ctx, userID)
}

// AdminClearUserLoginChangeCooldown clears a user's self-service login-change
// cooldown as the system actor.
func (c *ChattoCore) AdminClearUserLoginChangeCooldown(ctx context.Context, userID string) error {
	return c.ClearLoginChangeCooldownAs(ctx, SystemActorID, userID)
}

// RequireIdentityManager checks the independent, server-wide recovery grant.
// It confers authority over every account, including owners.
func (c *ChattoCore) RequireIdentityManager(ctx context.Context, actor string) error {
	ok, err := c.CanManageUserIdentities(ctx, actor)
	if err != nil {
		return err
	}
	if !ok {
		return ErrPermissionDenied
	}
	return nil
}

func (c *ChattoCore) authorizeProvisioning(ctx context.Context, actor string, req AdminCreateUserRequest) error {
	return c.authorizeAtStableInputs(ctx, func() error {
		ok, err := c.CanManageUserAccounts(ctx, actor)
		if err != nil {
			return err
		}
		if !ok {
			return ErrPermissionDenied
		}
		if req.VerifiedEmail != "" {
			if err := c.RequireIdentityManager(ctx, actor); err != nil {
				return err
			}
		}
		for _, role := range req.RoleNames {
			if !c.rbacModel.roleExists(role) {
				return ErrRoleNotFound
			}
			ok, err := c.CanAssignRole(ctx, actor, role)
			if err != nil {
				return err
			}
			if !ok {
				return ErrPermissionDenied
			}
		}
		return nil
	})
}

// Self-service verifies ownership separately. Administrative changes must
// still be authorized on every attempt to append the identity fact.
func (c *ChattoCore) checkIdentityMutation(ctx context.Context, actor, target string) error {
	if actor == target || actor == SystemActorID {
		return nil
	}
	return c.authorizeAtStableInputs(ctx, func() error { return c.RequireIdentityManager(ctx, actor) })
}
