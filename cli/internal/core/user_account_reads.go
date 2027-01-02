package core

import (
	"context"
	"iter"
	"slices"

	"github.com/chattocorp/chatto/cli/internal/config"
	"github.com/chattocorp/chatto/cli/internal/evtstream"
	"github.com/chattocorp/chatto/cli/internal/readmodel"
)

// ViewerAccount supplies the signed-in user's profile and account settings.
// Commands still enforce their own password and provider policies.
type ViewerAccount struct {
	User               *readmodel.User
	HasPassword        bool
	UsernameManaged    bool
	DisplayNameManaged bool
}

// GetViewerAccount waits once for the viewer's account and authentication
// events. Password and identity checks share the same deletion subjects.
func (c *ChattoCore) GetViewerAccount(ctx context.Context, userID string) (ViewerAccount, error) {
	// Only build subjects for a known account. Load the profile after the
	// wait so a deletion on another replica cannot leave a stale profile.
	bot, _, exists := c.userModel.isBotAndOwner(userID)
	if !exists {
		return ViewerAccount{}, ErrNotFound
	}

	authSubjects := userPasswordAuthSubjects(userID)
	checkProviders := !bot && slices.ContainsFunc(c.config.AuthProviders, func(p config.AuthProviderConfig) bool {
		return p.ManageUsernames || p.ManageDisplayNames
	})
	if checkProviders {
		authSubjects = append(authSubjects, userExternalIdentityAuthSubjects(userID)...)
	}
	account := evtstream.UserAggregate(userID).AllEventsFilter()
	if err := c.userModel.waitForUserProjectionsCurrent(ctx, "viewer account", []string{account}, authSubjects); err != nil {
		return ViewerAccount{}, err
	}
	user, err := c.GetUser(ctx, userID)
	if err != nil {
		return ViewerAccount{}, err
	}
	_, hasPassword := c.userModel.passwordHash(userID)
	result := ViewerAccount{User: user, HasPassword: hasPassword}
	if checkProviders {
		result.UsernameManaged = c.usernameManaged(userID)
		result.DisplayNameManaged = c.displayNameManaged(userID)
	}
	return result, nil
}

// GetUser retrieves a user from the user projection.
func (m *UserModel) GetUser(ctx context.Context, userID string) (*readmodel.User, error) {
	user, ok, err := m.user(ctx, userID)
	if err != nil {
		return nil, err
	}
	if ok {
		return user, nil
	}
	return nil, ErrNotFound
}

// GetUserByLogin retrieves a user by their login name using the login index.
func (m *UserModel) GetUserByLogin(ctx context.Context, login string) (*readmodel.User, error) {
	user, ok, err := m.userByLogin(ctx, login)
	if err != nil {
		return nil, err
	}
	if ok {
		return user, nil
	}
	return nil, ErrNotFound
}

// activeIDs filters candidates against the current account projection.
func (m *UserModel) activeIDs(ids []string) []string {
	return m.users.Projection().ActiveIDs(ids)
}

// countActiveIDs reads only lifecycle metadata while the caller holds the
// membership read lock. Do not call back into the room model here.
func (m *UserModel) countActiveIDs(ids iter.Seq[string]) int {
	p := m.users.Projection()
	p.RLock()
	defer p.RUnlock()
	count := 0
	for id := range ids {
		if p.activeLocked(id) {
			count++
		}
	}
	return count
}

// allActiveIDs returns the active accounts used by universal-room membership.
func (m *UserModel) allActiveIDs() []string {
	return m.users.Projection().AllActiveIDs()
}
