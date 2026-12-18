package core

import "context"

// The Grant, Deny and Clear methods let tests in core and other packages set
// permissions without authorization. Production changes go through
// SetRolePermissionState or SetUserPermissionState, which check authorization
// on each write attempt.

// ----------------------------------------------------------------------------
// Server-scope role grants
// ----------------------------------------------------------------------------

// GrantServerPermission grants a permission to a role's server-level default.
func (c *ChattoCore) GrantServerPermission(ctx context.Context, actorID, roleName string, perm Permission) error {
	return c.applyPermissionState(ctx, actorID, ScopeServer, "", rbacRoleSubject, roleName, perm, PermissionStateAllow, nil)
}

// DenyServerPermission denies a permission at a role's server-level default.
func (c *ChattoCore) DenyServerPermission(ctx context.Context, actorID, roleName string, perm Permission) error {
	return c.applyPermissionState(ctx, actorID, ScopeServer, "", rbacRoleSubject, roleName, perm, PermissionStateDeny, nil)
}

// ClearServerPermissionState clears both grant and denial for a permission.
func (c *ChattoCore) ClearServerPermissionState(ctx context.Context, actorID, roleName string, perm Permission) error {
	return c.applyPermissionState(ctx, actorID, ScopeServer, "", rbacRoleSubject, roleName, perm, PermissionStateNone, nil)
}

// ----------------------------------------------------------------------------
// User-level overrides
// ----------------------------------------------------------------------------

// GrantUserPermission grants a permission directly to a user at server scope.
func (c *ChattoCore) GrantUserPermission(ctx context.Context, actorID, userID string, perm Permission) error {
	return c.applyPermissionState(ctx, actorID, ScopeServer, "", rbacUserSubject, userID, perm, PermissionStateAllow, nil)
}

// DenyUserPermission denies a permission directly to a user at server scope.
func (c *ChattoCore) DenyUserPermission(ctx context.Context, actorID, userID string, perm Permission) error {
	return c.applyPermissionState(ctx, actorID, ScopeServer, "", rbacUserSubject, userID, perm, PermissionStateDeny, nil)
}

// ClearUserPermissionState clears both the grant and denial for a user-level
// permission at server scope.
func (c *ChattoCore) ClearUserPermissionState(ctx context.Context, actorID, userID string, perm Permission) error {
	return c.applyPermissionState(ctx, actorID, ScopeServer, "", rbacUserSubject, userID, perm, PermissionStateNone, nil)
}

// GrantUserRoomPermission grants a permission directly to a user for a specific room.
func (c *ChattoCore) GrantUserRoomPermission(ctx context.Context, actorID, roomID, userID string, perm Permission) error {
	return c.applyPermissionState(ctx, actorID, ScopeRoom, roomID, rbacUserSubject, userID, perm, PermissionStateAllow, nil)
}

// DenyUserRoomPermission denies a permission directly to a user for a specific room.
func (c *ChattoCore) DenyUserRoomPermission(ctx context.Context, actorID, roomID, userID string, perm Permission) error {
	return c.applyPermissionState(ctx, actorID, ScopeRoom, roomID, rbacUserSubject, userID, perm, PermissionStateDeny, nil)
}

// ClearUserRoomPermissionState clears both the grant and denial for a
// user-level permission for a specific room.
func (c *ChattoCore) ClearUserRoomPermissionState(ctx context.Context, actorID, roomID, userID string, perm Permission) error {
	return c.applyPermissionState(ctx, actorID, ScopeRoom, roomID, rbacUserSubject, userID, perm, PermissionStateNone, nil)
}

// GrantUserGroupPermission grants a permission directly to a user at a room
// group's scope.
func (c *ChattoCore) GrantUserGroupPermission(ctx context.Context, actorID, groupID, userID string, perm Permission) error {
	return c.applyPermissionState(ctx, actorID, ScopeGroup, groupID, rbacUserSubject, userID, perm, PermissionStateAllow, nil)
}

// ----------------------------------------------------------------------------
// Room-scope role grants
// ----------------------------------------------------------------------------

// GrantRoomPermission grants a permission to a role for a specific room.
func (c *ChattoCore) GrantRoomPermission(ctx context.Context, actorID, roomID, roleName string, perm Permission) error {
	return c.applyPermissionState(ctx, actorID, ScopeRoom, roomID, rbacRoleSubject, roleName, perm, PermissionStateAllow, nil)
}

// DenyRoomPermission denies a permission for a role at a specific room.
func (c *ChattoCore) DenyRoomPermission(ctx context.Context, actorID, roomID, roleName string, perm Permission) error {
	return c.applyPermissionState(ctx, actorID, ScopeRoom, roomID, rbacRoleSubject, roleName, perm, PermissionStateDeny, nil)
}

// ClearRoomPermissionState removes both grant and denial for a permission at
// room level.
func (c *ChattoCore) ClearRoomPermissionState(ctx context.Context, actorID, roomID, roleName string, perm Permission) error {
	return c.applyPermissionState(ctx, actorID, ScopeRoom, roomID, rbacRoleSubject, roleName, perm, PermissionStateNone, nil)
}

// ----------------------------------------------------------------------------
// Group-scope role grants
// ----------------------------------------------------------------------------

// GrantGroupPermission writes a group-scope grant for a role on a specific room group.
func (c *ChattoCore) GrantGroupPermission(ctx context.Context, actorID, groupID, roleName string, perm Permission) error {
	return c.applyPermissionState(ctx, actorID, ScopeGroup, groupID, rbacRoleSubject, roleName, perm, PermissionStateAllow, nil)
}

// DenyGroupPermission writes a group-scope deny for a role on a specific room group.
func (c *ChattoCore) DenyGroupPermission(ctx context.Context, actorID, groupID, roleName string, perm Permission) error {
	return c.applyPermissionState(ctx, actorID, ScopeGroup, groupID, rbacRoleSubject, roleName, perm, PermissionStateDeny, nil)
}

// ClearGroupPermissionState removes both allow and deny for a role on a room group.
func (c *ChattoCore) ClearGroupPermissionState(ctx context.Context, actorID, groupID, roleName string, perm Permission) error {
	return c.applyPermissionState(ctx, actorID, ScopeGroup, groupID, rbacRoleSubject, roleName, perm, PermissionStateNone, nil)
}

// ----------------------------------------------------------------------------
// User-override read helpers
// ----------------------------------------------------------------------------

// GetUserExplicitServerOverride returns the user's explicit user-level
// allow/deny at server scope for the given permission, or DecisionNone when
// there's no user-level override.
func (c *ChattoCore) GetUserExplicitServerOverride(ctx context.Context, userID string, perm Permission) (DecisionKind, error) {
	return c.rbacModel.decision(ScopeServer, "", userID, perm), nil
}

// GetUserExplicitDMOverride returns the user's explicit direct-message-scope
// allow or deny, or DecisionNone when no override exists.
func (c *ChattoCore) GetUserExplicitDMOverride(ctx context.Context, userID string, perm Permission) (DecisionKind, error) {
	return c.rbacModel.decision(ScopeDM, "", userID, perm), nil
}

// GetUserExplicitGroupOverride returns the user's explicit user-level
// allow/deny at the given room group's scope, or DecisionNone.
func (c *ChattoCore) GetUserExplicitGroupOverride(ctx context.Context, groupID, userID string, perm Permission) (DecisionKind, error) {
	return c.rbacModel.decision(ScopeGroup, groupID, userID, perm), nil
}

// GetUserExplicitRoomOverride returns the user's explicit user-level
// allow/deny at the given room's scope, or DecisionNone.
func (c *ChattoCore) GetUserExplicitRoomOverride(ctx context.Context, roomID, userID string, perm Permission) (DecisionKind, error) {
	return c.rbacModel.decision(ScopeRoom, roomID, userID, perm), nil
}
