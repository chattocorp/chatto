package core

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/chattocorp/chatto/cli/internal/readmodel"
)

// AdminCreateUserRequest describes one operator-created user.
type AdminCreateUserRequest struct {
	Login         string
	DisplayName   string
	Password      string
	VerifiedEmail string
	RoleNames     []string
}

// AdminCreateUserAs commits the account and trusted email together. Role
// assignments follow. A failed response read must never undo completed writes.
func (c *ChattoCore) AdminCreateUserAs(ctx context.Context, actorID string, req AdminCreateUserRequest) (*readmodel.User, error) {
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

	return c.GetUser(ctx, user.GetId())
}

// AdminDeleteUserAs permanently deletes a user with an explicit actor.
func (c *ChattoCore) AdminDeleteUserAs(ctx context.Context, actorID, userID string) error {
	if err := c.requireHumanUser(ctx, userID); err != nil {
		return err
	}
	return c.DeleteUser(ctx, actorID, userID)
}

// AdminAddUserVerifiedEmailAs adds an already-verified email with an explicit actor.
func (c *ChattoCore) AdminAddUserVerifiedEmailAs(ctx context.Context, actorID, userID, email string) (*readmodel.User, error) {
	if err := c.AddVerifiedEmailDirectAs(ctx, actorID, userID, email); err != nil {
		return nil, err
	}
	return c.GetUser(ctx, userID)
}
