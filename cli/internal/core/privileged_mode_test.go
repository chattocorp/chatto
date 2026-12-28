package core

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/chattocorp/chatto/cli/internal/authctx"
	"github.com/stretchr/testify/require"
)

func TestPermissionResolver_PrivilegedModeGatesElevatedHumanPermissions(t *testing.T) {
	chatto, _ := setupTestCore(t)
	ctx := testContext(t)
	user, err := chatto.CreateUser(ctx, SystemActorID, "privileged-owner", "Privileged Owner", "password123")
	if err != nil {
		t.Fatalf("CreateUser: %v", err)
	}
	if err := chatto.AssignOwnerRole(ctx, user.Id); err != nil {
		t.Fatalf("AssignOwnerRole: %v", err)
	}

	t.Run("invalid credentials cannot inherit internal authority", func(t *testing.T) {
		for _, c := range []authctx.RuntimeCredential{
			{Kind: authctx.RuntimeCredentialKindBearerToken, UserID: user.Id},
			{Kind: "unknown", UserID: user.Id, Handle: "other"},
			{Kind: authctx.RuntimeCredentialKindCookieSession, UserID: "other", Handle: "cookie"},
		} {
			invalid := authctx.WithAuthenticatedUser(ctx, user, c)
			for _, request := range []context.Context{invalid, withRoleEntitlement(invalid, user.Id)} {
				require.False(t, privilegedModeAllows(request, user.Id, time.Now()))
				for _, perm := range []Permission{PermServerManage, PermMessagePost} {
					allowed, err := chatto.HasServerPermission(request, user.Id, perm)
					require.ErrorIs(t, err, ErrNotAuthenticated)
					require.False(t, allowed)
				}
			}
		}
	})

	credentialContext := func(deadline time.Time) context.Context {
		return authctx.WithCredential(ctx, authctx.RuntimeCredential{
			Kind:                    authctx.RuntimeCredentialKindBearerToken,
			UserID:                  user.Id,
			Handle:                  "test-session",
			PrivilegedRoles:         []string{RoleOwner},
			PrivilegedModeExpiresAt: deadline,
		})
	}

	unarmed := credentialContext(time.Time{})
	if allowed, err := chatto.HasServerPermission(unarmed, user.Id, PermServerManage); err != nil || allowed {
		t.Fatalf("unarmed server.manage = %v, %v; want false, nil", allowed, err)
	}
	mismatched := authctx.WithCredential(ctx, authctx.RuntimeCredential{
		Kind:                    authctx.RuntimeCredentialKindBearerToken,
		UserID:                  "another-user",
		Handle:                  "another-session",
		PrivilegedModeExpiresAt: time.Now().Add(time.Minute),
	})
	if allowed, err := chatto.HasServerPermission(mismatched, user.Id, PermServerManage); err != nil || allowed {
		t.Fatalf("mismatched session server.manage = %v, %v; want false, nil", allowed, err)
	}
	if allowed, err := chatto.HasServerPermission(unarmed, user.Id, PermMessagePost); err != nil || !allowed {
		t.Fatalf("unarmed message.post = %v, %v; want true, nil", allowed, err)
	}
	if len(chatto.ProtectedRoles(user.Id)) == 0 {
		t.Fatalf("owner should be available for activation")
	}

	armed := credentialContext(time.Now().Add(time.Minute))
	if allowed, err := chatto.HasServerPermission(armed, user.Id, PermServerManage); err != nil || !allowed {
		t.Fatalf("armed server.manage = %v, %v; want true, nil", allowed, err)
	}
	expired := credentialContext(time.Now().Add(-time.Second))
	if allowed, err := chatto.HasServerPermission(expired, user.Id, PermServerManage); err != nil || allowed {
		t.Fatalf("expired server.manage = %v, %v; want false, nil", allowed, err)
	}
}

func TestPermissionResolver_DirectGrantDoesNotRequireShieldMode(t *testing.T) {
	chatto, _ := setupTestCore(t)
	ctx := testContext(t)
	user, err := chatto.CreateUser(ctx, SystemActorID, "changing-privileges", "Changing Privileges", "password123")
	if err != nil {
		t.Fatalf("CreateUser: %v", err)
	}
	inactive := authctx.WithCredential(ctx, authctx.RuntimeCredential{
		Kind:   authctx.RuntimeCredentialKindBearerToken,
		UserID: user.Id,
		Handle: "changing-session",
	})
	if allowed, err := chatto.HasServerPermission(inactive, user.Id, PermRoomCreate); err != nil || allowed {
		t.Fatalf("permission before grant = %v, %v; want false, nil", allowed, err)
	}
	if err := chatto.GrantUserPermission(ctx, SystemActorID, user.Id, PermRoomCreate); err != nil {
		t.Fatalf("GrantUserPermission: %v", err)
	}
	if allowed, err := chatto.HasServerPermission(inactive, user.Id, PermRoomCreate); err != nil || !allowed {
		t.Fatalf("permission after grant = %v, %v; want true, nil", allowed, err)
	}
	if roles := chatto.ProtectedRoles(user.Id); len(roles) != 0 {
		t.Fatalf("direct grant offered role activation: %v", roles)
	}
	if err := chatto.DenyUserPermission(ctx, SystemActorID, user.Id, PermRoomCreate); err != nil {
		t.Fatalf("DenyUserPermission: %v", err)
	}
	if allowed, err := chatto.HasServerPermission(inactive, user.Id, PermRoomCreate); err != nil || allowed {
		t.Fatalf("permission after deny = %v, %v; want false, nil", allowed, err)
	}
}

func TestPermissionResolver_BotCredentialDoesNotRequirePrivilegedMode(t *testing.T) {
	chatto, _ := setupTestCore(t)
	ctx := testContext(t)
	owner, err := chatto.CreateUser(ctx, SystemActorID, "privileged-bot-owner", "Privileged Bot Owner", "password123")
	if err != nil {
		t.Fatalf("CreateUser: %v", err)
	}
	if err := chatto.AssignOwnerRole(ctx, owner.Id); err != nil {
		t.Fatalf("AssignOwnerRole: %v", err)
	}
	allowBotCreation(t, ctx, chatto, owner.Id)
	bot, err := chatto.CreateBot(ctx, owner.Id, "privileged_bot", "Privileged Bot")
	if err != nil {
		t.Fatalf("CreateBot: %v", err)
	}
	if err := chatto.SetUserPermissionState(ctx, owner.Id, bot.User.Id, PermissionTargetScope{Kind: MatrixScopeServer}, PermRoomCreate, PermissionStateAllow); err != nil {
		t.Fatalf("SetUserPermissionState: %v", err)
	}
	botContext := authctx.WithCredential(ctx, authctx.RuntimeCredential{
		Kind:   authctx.RuntimeCredentialKindBotAPIKey,
		UserID: bot.User.Id,
		Handle: bot.APIKey,
	})
	if allowed, err := chatto.HasServerPermission(botContext, bot.User.Id, PermRoomCreate); err != nil || !allowed {
		t.Fatalf("bot room.create = %v, %v; want true, nil", allowed, err)
	}
}

func TestChattoCore_BearerPrivilegedModeUsesRenewableSession(t *testing.T) {
	chatto, _ := setupTestCore(t)
	ctx := testContext(t)
	user, err := chatto.CreateUser(ctx, SystemActorID, "privileged-bearer", "Privileged Bearer", "password123")
	if err != nil {
		t.Fatalf("CreateUser: %v", err)
	}
	if err := chatto.AssignServerRole(ctx, SystemActorID, user.Id, RoleModerator); err != nil {
		t.Fatal(err)
	}
	credentials, err := chatto.CreateBearerSessionWithSource(ctx, user.Id, "password_login")
	if err != nil {
		t.Fatalf("CreateBearerSessionWithSource: %v", err)
	}

	deadline, err := chatto.SetBearerPrivilegedMode(ctx, credentials.AccessToken, ActivateAllPrivilegedRoles)
	if err != nil {
		t.Fatalf("SetBearerPrivilegedMode(active): %v", err)
	}
	if remaining := time.Until(deadline.ExpiresAt); remaining <= 0 || remaining > PrivilegedModeWindow {
		t.Fatalf("activation remaining = %v, want within (0, %v]", remaining, PrivilegedModeWindow)
	}
	validated, err := chatto.ValidatePublicBearerCredential(ctx, credentials.AccessToken)
	if err != nil {
		t.Fatalf("ValidatePublicBearerCredential: %v", err)
	}
	if !validated.PrivilegedModeExpiresAt.Equal(deadline.ExpiresAt) {
		t.Fatalf("validated deadline = %v, want %v", validated.PrivilegedModeExpiresAt, deadline)
	}
	rotated, err := chatto.RefreshBearerSession(ctx, credentials.RefreshToken, testRefreshRequestIDA, "")
	if err != nil {
		t.Fatalf("RefreshBearerSession: %v", err)
	}
	validated, err = chatto.ValidatePublicBearerCredential(ctx, rotated.AccessToken)
	if err != nil {
		t.Fatalf("ValidatePublicBearerCredential(rotated): %v", err)
	}
	if !validated.PrivilegedModeExpiresAt.Equal(deadline.ExpiresAt) {
		t.Fatalf("rotated deadline = %v, want %v", validated.PrivilegedModeExpiresAt, deadline)
	}
	retried, err := chatto.SetBearerPrivilegedMode(ctx, credentials.AccessToken, ActivateAllPrivilegedRoles)
	if err != nil || !retried.ExpiresAt.Equal(deadline.ExpiresAt) {
		t.Fatalf("idempotent activation = %v, %v; want %v, nil", retried, err, deadline)
	}
	if deactivated, err := chatto.SetBearerPrivilegedMode(ctx, credentials.AccessToken, DeactivatePrivilegedMode); err != nil || !deactivated.ExpiresAt.IsZero() {
		t.Fatalf("deactivation = %v, %v; want zero, nil", deactivated, err)
	}
	validated, err = chatto.ValidatePublicBearerCredential(ctx, credentials.AccessToken)
	if err != nil || !validated.PrivilegedModeExpiresAt.IsZero() {
		t.Fatalf("validated deactivation = %v, %v; want zero, nil", validated.PrivilegedModeExpiresAt, err)
	}
}

func TestChattoCore_CookiePrivilegedModeRoundTrip(t *testing.T) {
	chatto, _ := setupTestCore(t)
	ctx := testContext(t)
	user, err := chatto.CreateUser(ctx, SystemActorID, "privileged-cookie", "Privileged Cookie", "password123")
	if err != nil {
		t.Fatalf("CreateUser: %v", err)
	}
	if err := chatto.AssignServerRole(ctx, SystemActorID, user.Id, RoleModerator); err != nil {
		t.Fatal(err)
	}
	sessionID, _, err := chatto.CreateCookieSession(ctx, user.Id, "password_login")
	if err != nil {
		t.Fatalf("CreateCookieSession: %v", err)
	}
	deadline, err := chatto.SetCookiePrivilegedMode(ctx, sessionID, ActivateAllPrivilegedRoles)
	if err != nil {
		t.Fatalf("SetCookiePrivilegedMode(active): %v", err)
	}
	validated, err := chatto.ValidateCookieCredential(ctx, sessionID)
	if err != nil {
		t.Fatalf("ValidateCookieCredential: %v", err)
	}
	if got := validated.GetPrivilegedModeExpiresAt().AsTime(); !got.Equal(deadline.ExpiresAt) {
		t.Fatalf("validated deadline = %v, want %v", got, deadline)
	}
	if _, err := chatto.SetCookiePrivilegedMode(ctx, sessionID, DeactivatePrivilegedMode); err != nil {
		t.Fatalf("SetCookiePrivilegedMode(inactive): %v", err)
	}
	validated, err = chatto.ValidateCookieCredential(ctx, sessionID)
	if err != nil || validated.GetPrivilegedModeExpiresAt() != nil {
		t.Fatalf("validated deactivation = %v, %v; want nil, nil", validated.GetPrivilegedModeExpiresAt(), err)
	}
}

func TestChattoCore_CookiePrivilegedModeRejectsRevokedSession(t *testing.T) {
	chatto, _ := setupTestCore(t)
	ctx := testContext(t)
	user, err := chatto.CreateUser(ctx, SystemActorID, "revoked-privileged-cookie", "Revoked Privileged Cookie", "password123")
	if err != nil {
		t.Fatalf("CreateUser: %v", err)
	}
	sessionID, _, err := chatto.CreateCookieSession(ctx, user.Id, "password_login")
	if err != nil {
		t.Fatalf("CreateCookieSession: %v", err)
	}
	if err := chatto.SetPasswordHash(ctx, user.Id, "newpassword456"); err != nil {
		t.Fatalf("SetPasswordHash: %v", err)
	}
	if _, err := chatto.SetCookiePrivilegedMode(ctx, sessionID, ActivateAllPrivilegedRoles); !errors.Is(err, ErrCookieSessionNotFound) {
		t.Fatalf("SetCookiePrivilegedMode error = %v, want ErrCookieSessionNotFound", err)
	}
}

// Bot inspection must report the same authority as unattended API requests.
func TestBotPermissionsIndependentOfInspectorPrivilegedMode(t *testing.T) {
	for _, ownerRole := range []string{RoleOwner, RoleAdmin} {
		t.Run(ownerRole, func(t *testing.T) {
			c, _ := setupTestCore(t)
			ctx := testContext(t)
			owner, err := c.CreateUser(ctx, SystemActorID, "ceiling-owner", "Owner", "password123")
			if err != nil {
				t.Fatal(err)
			}
			if err := c.AssignServerRoleToExistingUser(ctx, SystemActorID, owner.Id, ownerRole); err != nil {
				t.Fatal(err)
			}
			// Make the named role's entitlement explicit instead of relying on defaults.
			if err := c.GrantServerPermission(ctx, SystemActorID, RoleAdmin, PermMessageManage); err != nil {
				t.Fatal(err)
			}
			group, err := c.roomLayout.CreateRoomGroup(ctx, SystemActorID, "Automation", "")
			if err != nil {
				t.Fatal(err)
			}
			room, err := c.CreateRoom(ctx, SystemActorID, KindChannel, group.Id, "automation", "")
			if err != nil {
				t.Fatal(err)
			}
			scopes := []struct {
				name                      string
				target                    PermissionTargetScope
				kind                      RoomKind
				roomID, groupID, matrixID string
			}{
				{"server", PermissionTargetScope{Kind: MatrixScopeServer}, KindChannel, "", "", "server"},
				{"group", PermissionTargetScope{Kind: MatrixScopeGroup, ID: group.Id}, KindChannel, "", group.Id, "group:" + group.Id},
				{"room", PermissionTargetScope{Kind: MatrixScopeRoom, ID: room.Id}, KindChannel, room.Id, "", "room:" + room.Id},
				{"dm", PermissionTargetScope{Kind: MatrixScopeDM}, KindDM, "", "", "dm"},
			}
			for _, scope := range scopes {
				t.Run(scope.name, func(t *testing.T) {
					allowBotCreation(t, ctx, c, owner.Id)
					bot, err := c.CreateBot(ctx, owner.Id, scope.name+"_bot", "Bot")
					if err != nil {
						t.Fatal(err)
					}
					contexts := []struct {
						name       string
						credential authctx.RuntimeCredential
					}{
						{"inactive", authctx.RuntimeCredential{Handle: "test-session", Kind: authctx.RuntimeCredentialKindBearerToken, UserID: owner.Id}},
						{"active", authctx.RuntimeCredential{Handle: "test-session", Kind: authctx.RuntimeCredentialKindBearerToken, UserID: owner.Id, PrivilegedModeExpiresAt: time.Now().Add(time.Minute)}},
						{"expired", authctx.RuntimeCredential{Handle: "test-session", Kind: authctx.RuntimeCredentialKindBearerToken, UserID: owner.Id, PrivilegedModeExpiresAt: time.Now().Add(-time.Minute)}},
						{"unrelated", authctx.RuntimeCredential{Handle: "test-session", Kind: authctx.RuntimeCredentialKindBearerToken, UserID: "other", PrivilegedModeExpiresAt: time.Now().Add(time.Minute)}},
						{"bot", authctx.RuntimeCredential{Handle: "test-session", Kind: authctx.RuntimeCredentialKindBotAPIKey, UserID: bot.User.Id}},
					}
					check := func(want DecisionKind) {
						t.Helper()
						for _, session := range contexts {
							readCtx := authctx.WithCredential(ctx, session.credential)
							var got DecisionKind
							var err error
							if scope.groupID != "" {
								got, err = c.PermResolver().ResolveGroup(readCtx, bot.User.Id, scope.kind, scope.groupID, PermMessageManage)
							} else {
								got, err = c.PermResolver().Resolve(readCtx, bot.User.Id, scope.kind, scope.roomID, PermMessageManage)
							}
							if err != nil || got != want {
								t.Fatalf("%s resolve = %s, %v; want %s", session.name, got, err, want)
							}
							// Room inspection also exercises inherited group grants.
							explainRoom := scope.roomID
							if scope.groupID != "" {
								explainRoom = room.Id
							}
							exp, err := c.PermResolver().ExplainRoomPermission(readCtx, bot.User.Id, scope.kind, explainRoom, PermMessageManage)
							if err != nil || exp.State != want {
								t.Fatalf("%s explanation = %s, %v; want %s", session.name, exp.State, err, want)
							}
						}
					}
					check(DecisionDeny)
					if err := c.SetUserPermissionState(ctx, owner.Id, bot.User.Id, scope.target, PermMessageManage, PermissionStateAllow); err != nil {
						t.Fatal(err)
					}
					check(DecisionAllow)
					for _, session := range contexts[:3] {
						matrix, err := c.GetUserPermissionMatrixIncludingDM(authctx.WithCredential(ctx, session.credential), owner.Id, bot.User.Id, true)
						if err != nil {
							t.Fatal(err)
						}
						found := false
						for _, cell := range matrix.Cells {
							if cell.ScopeID == scope.matrixID && cell.Permission == string(PermMessageManage) {
								found = true
								if cell.Effective != MatrixDecisionAllow || cell.AllowPermitted == nil || !*cell.AllowPermitted {
									t.Fatalf("%s matrix cell = %+v", session.name, cell)
								}
							}
						}
						if !found {
							t.Fatalf("missing matrix cell %s", scope.matrixID)
						}
					}
					if err := c.RevokeServerRole(ctx, SystemActorID, owner.Id, ownerRole); err != nil {
						t.Fatal(err)
					}
					if err := c.DenyUserPermission(ctx, SystemActorID, owner.Id, PermMessageManage); err != nil {
						t.Fatal(err)
					}
					check(DecisionDeny)
					if err := c.AssignServerRoleToExistingUser(ctx, SystemActorID, owner.Id, ownerRole); err != nil {
						t.Fatal(err)
					}
					if err := c.ClearUserPermissionState(ctx, SystemActorID, owner.Id, PermMessageManage); err != nil {
						t.Fatal(err)
					}
				})
			}
		})
	}
}

func TestBotGrantCeilingUsesOnlyOwnerEntitlement(t *testing.T) {
	c, _ := setupTestCore(t)
	ctx := testContext(t)
	owner, err := c.CreateUser(ctx, SystemActorID, "grant-owner", "Owner", "password123")
	require.NoError(t, err)
	manager, err := c.CreateUser(ctx, SystemActorID, "grant-manager", "Manager", "password123")
	require.NoError(t, err)
	require.NoError(t, c.AssignServerRole(ctx, SystemActorID, owner.Id, RoleAdmin))
	require.NoError(t, c.GrantUserPermission(ctx, SystemActorID, manager.Id, PermBotManage))
	require.NoError(t, c.DenyUserPermission(ctx, SystemActorID, manager.Id, PermRoomCreate))
	allowBotCreation(t, ctx, c, owner.Id)
	bot, err := c.CreateBot(ctx, owner.Id, "grant_bot", "Bot")
	require.NoError(t, err)
	session := func(id string) context.Context {
		return authctx.WithCredential(ctx, authctx.RuntimeCredential{
			Handle: "session", Kind: authctx.RuntimeCredentialKindBearerToken, UserID: id,
		})
	}
	scope := PermissionTargetScope{Kind: MatrixScopeServer}
	edit := func(actor string, perm Permission, state PermissionState) error {
		return c.SetUserPermissionState(session(actor), actor, bot.User.Id, scope, perm, state)
	}
	checkCell := func(perm Permission, want bool) {
		t.Helper()
		matrix, err := c.GetUserPermissionMatrix(session(manager.Id), manager.Id, bot.User.Id)
		require.NoError(t, err)
		for _, cell := range matrix.Cells {
			if cell.ScopeID == "server" && cell.Permission == string(perm) {
				require.NotNil(t, cell.AllowPermitted)
				require.Equal(t, want, *cell.AllowPermitted)
				return
			}
		}
		t.Fatalf("missing server cell for %s", perm)
	}
	for _, actor := range []string{owner.Id, manager.Id} {
		allowed, err := c.HasServerPermission(session(actor), actor, PermRoomCreate)
		require.NoError(t, err)
		require.False(t, allowed)
		checkCell(PermRoomCreate, true)
		require.NoError(t, edit(actor, PermRoomCreate, PermissionStateAllow))
		allowed, err = c.HasServerPermission(ctx, bot.User.Id, PermRoomCreate)
		require.NoError(t, err)
		require.True(t, allowed)
		require.NoError(t, edit(actor, PermRoomCreate, PermissionStateNone))
	}
	require.NoError(t, edit(manager.Id, PermRoomCreate, PermissionStateAllow))
	t.Run("room visible to the editor through their session and to the owner through a protected role", func(t *testing.T) {
		group, err := c.roomLayout.CreateRoomGroup(ctx, SystemActorID, "Restricted rooms", "")
		require.NoError(t, err)
		room, err := c.CreateRoom(ctx, SystemActorID, KindChannel, group.Id, "bot-grants", "")
		require.NoError(t, err)
		for _, perm := range []Permission{PermRoomList, PermMessagePost} {
			require.NoError(t, c.DenyRoomPermission(ctx, SystemActorID, room.Id, RoleEveryone, perm))
			require.NoError(t, c.GrantRoomPermission(ctx, SystemActorID, room.Id, RoleAdmin, perm))
		}
		require.NoError(t, c.GrantUserRoomPermission(ctx, SystemActorID, room.Id, manager.Id, PermRoomList))
		target := PermissionTargetScope{Kind: MatrixScopeRoom, ID: room.Id}
		matrix, err := c.GetUserPermissionMatrixPage(session(manager.Id), manager.Id, bot.User.Id, false, PermissionScopeQuery{Scope: &target})
		require.NoError(t, err)
		var allow *bool
		for _, cell := range matrix.Cells {
			if cell.ScopeID == "room:"+room.Id && cell.Permission == string(PermMessagePost) {
				allow = cell.AllowPermitted
			}
		}
		require.NotNil(t, allow)
		require.True(t, *allow)
		require.NoError(t, c.SetUserPermissionState(session(manager.Id), manager.Id, bot.User.Id, target, PermMessagePost, PermissionStateAllow))
		require.NoError(t, c.DenyUserRoomPermission(ctx, SystemActorID, room.Id, manager.Id, PermRoomList))
		matrix, err = c.GetUserPermissionMatrixPage(session(manager.Id), manager.Id, bot.User.Id, false, PermissionScopeQuery{Scope: &target})
		require.NoError(t, err)
		require.Empty(t, matrix.Scopes)
	})
	require.NoError(t, c.RevokeServerRole(ctx, SystemActorID, owner.Id, RoleAdmin))
	require.NoError(t, c.GrantUserPermission(ctx, SystemActorID, manager.Id, PermRoomCreate))
	managerAllowed, err := c.HasServerPermission(session(manager.Id), manager.Id, PermRoomCreate)
	require.NoError(t, err)
	require.True(t, managerAllowed)
	checkCell(PermRoomCreate, false)
	allowed, err := c.HasServerPermission(ctx, bot.User.Id, PermRoomCreate)
	require.NoError(t, err)
	require.False(t, allowed)
	require.NoError(t, edit(manager.Id, PermRoomCreate, PermissionStateNone))
	require.ErrorIs(t, edit(manager.Id, PermRoomCreate, PermissionStateAllow), ErrBotOwnerPermissionCeiling)

	checkCell(PermUserDeleteSelf, true)
	require.NoError(t, edit(manager.Id, PermUserDeleteSelf, PermissionStateAllow))
	allowed, err = c.HasServerPermission(ctx, bot.User.Id, PermUserDeleteSelf)
	require.NoError(t, err)
	require.True(t, allowed)
	allowed, err = c.CanDeleteUser(ctx, bot.User.Id, bot.User.Id)
	require.NoError(t, err)
	require.False(t, allowed)
}

// An owner without active privileged mode resolves like any other human.
func TestPermissionResolver_PrivilegedModeGatesOwnerOverride(t *testing.T) {
	c, _ := setupTestCore(t)
	ctx := testContext(t)
	owner, err := c.CreateUser(ctx, SystemActorID, "gated-owner", "Gated Owner", "password123")
	if err != nil {
		t.Fatalf("CreateUser owner: %v", err)
	}
	if err := c.AssignOwnerRole(ctx, owner.Id); err != nil {
		t.Fatalf("AssignOwnerRole: %v", err)
	}
	other, err := c.CreateUser(ctx, SystemActorID, "gated-other", "Gated Other", "password123")
	if err != nil {
		t.Fatalf("CreateUser other: %v", err)
	}
	group, err := c.roomLayout.CreateRoomGroup(ctx, SystemActorID, "Gated", "")
	if err != nil {
		t.Fatalf("CreateRoomGroup: %v", err)
	}
	open, err := c.CreateRoom(ctx, SystemActorID, KindChannel, group.Id, "open", "")
	if err != nil {
		t.Fatalf("CreateRoom open: %v", err)
	}
	restricted, err := c.CreateRoom(ctx, SystemActorID, KindChannel, group.Id, "restricted", "")
	if err != nil {
		t.Fatalf("CreateRoom restricted: %v", err)
	}
	for _, perm := range []Permission{PermRoomList, PermRoomJoin, PermMessageRead} {
		if err := c.DenyRoomPermission(ctx, SystemActorID, restricted.Id, RoleEveryone, perm); err != nil {
			t.Fatalf("DenyRoomPermission %s: %v", perm, err)
		}
	}
	dm, _, err := c.FindOrCreateDM(ctx, owner.Id, []string{other.Id})
	if err != nil {
		t.Fatalf("FindOrCreateDM: %v", err)
	}
	allowBotCreation(t, ctx, c, other.Id)
	bot, err := c.CreateBot(ctx, other.Id, "gated_checker", "Gated Checker")
	if err != nil {
		t.Fatalf("CreateBot: %v", err)
	}

	session := func(userID string, deadline time.Time) context.Context {
		return authctx.WithCredential(ctx, authctx.RuntimeCredential{
			Kind:                    authctx.RuntimeCredentialKindCookieSession,
			UserID:                  userID,
			Handle:                  "gated-session-" + userID,
			PrivilegedRoles:         []string{RoleOwner},
			PrivilegedModeExpiresAt: deadline,
		})
	}
	contexts := []struct {
		name       string
		ctx        context.Context
		overridden bool
	}{
		{"inactive", session(owner.Id, time.Time{}), false},
		{"expired", session(owner.Id, time.Now().Add(-time.Second)), false},
		{"active", session(owner.Id, time.Now().Add(time.Minute)), true},
		{"other human", session(other.Id, time.Now().Add(time.Minute)), false},
		{"bot key", authctx.WithCredential(ctx, authctx.RuntimeCredential{
			Kind:   authctx.RuntimeCredentialKindBotAPIKey,
			UserID: bot.User.Id,
			Handle: bot.User.Id,
		}), false},
		{"fixed inactive evaluation", withPrivilegedModeEvaluation(session(owner.Id, time.Now().Add(time.Minute)), owner.Id, false), false},
		{"fixed active evaluation", withPrivilegedModeEvaluation(ctx, owner.Id, true, RoleOwner), true},
		{"internal", ctx, true},
	}
	for _, tc := range contexts {
		t.Run(tc.name, func(t *testing.T) {
			checks := []struct {
				name  string
				check func(context.Context) (bool, error)
				want  bool
			}{
				{"see restricted", func(ctx context.Context) (bool, error) {
					return c.CanSeeRoom(ctx, owner.Id, KindChannel, restricted.Id)
				}, tc.overridden},
				{"join restricted", func(ctx context.Context) (bool, error) {
					return c.authorization.CanJoinRoomAt(ctx, owner.Id, KindChannel, restricted.Id)
				}, tc.overridden},
				{"read restricted", func(ctx context.Context) (bool, error) {
					return c.CanReadMessages(ctx, owner.Id, KindChannel, restricted.Id)
				}, tc.overridden},
				{"server.manage", func(ctx context.Context) (bool, error) {
					return c.HasServerPermission(ctx, owner.Id, PermServerManage)
				}, tc.overridden},
				{"see open", func(ctx context.Context) (bool, error) {
					return c.CanSeeRoom(ctx, owner.Id, KindChannel, open.Id)
				}, true},
				{"read open", func(ctx context.Context) (bool, error) {
					return c.CanReadMessages(ctx, owner.Id, KindChannel, open.Id)
				}, true},
				{"read DM", func(ctx context.Context) (bool, error) {
					return c.CanReadMessages(ctx, owner.Id, KindDM, dm.Id)
				}, true},
			}
			for _, check := range checks {
				if got, err := check.check(tc.ctx); err != nil || got != check.want {
					t.Errorf("%s = %v, %v; want %v, nil", check.name, got, err, check.want)
				}
			}

			explanation, err := c.PermResolver().ExplainRoomPermission(tc.ctx, owner.Id, KindChannel, restricted.Id, PermMessageRead)
			if err != nil {
				t.Fatalf("ExplainRoomPermission: %v", err)
			}
			if tc.overridden {
				if explanation.State != DecisionAllow || explanation.DecidedByRole != RoleOwner {
					t.Errorf("explanation = %s by %q; want allow by owner", explanation.State, explanation.DecidedByRole)
				}
			} else if explanation.State != DecisionDeny || explanation.DecidedByRole != RoleEveryone {
				t.Errorf("explanation = %s by %q; want deny by everyone", explanation.State, explanation.DecidedByRole)
			}

			// Entitlement keeps the owner override for discovery and ceilings.
			if len(c.ProtectedRoles(owner.Id)) == 0 {
				t.Errorf("owner should be available for activation")
			}
			resolver := c.PermResolver()
			decision, err := resolver.resolveInContentView(tc.ctx, func(readCtx context.Context) (DecisionKind, error) {
				return resolver.resolveEntitlementWithGroup(readCtx, owner.Id, KindChannel, restricted.Id, "", PermMessageRead)
			})
			if err != nil || decision != DecisionAllow {
				t.Errorf("entitlement message.read = %s, %v; want allow, nil", decision, err)
			}
		})
	}

	// Ordinary grants still apply to an owner outside privileged mode.
	if err := c.GrantUserRoomPermission(ctx, SystemActorID, restricted.Id, owner.Id, PermRoomJoin); err != nil {
		t.Fatalf("GrantUserRoomPermission: %v", err)
	}
	if allowed, err := c.authorization.CanJoinRoomAt(session(owner.Id, time.Time{}), owner.Id, KindChannel, restricted.Id); err != nil || !allowed {
		t.Fatalf("inactive join with direct grant = %v, %v; want true, nil", allowed, err)
	}
}

func TestShieldModeRoleProtection(t *testing.T) {
	c, _ := setupTestCore(t)
	ctx := testContext(t)
	manager, err := c.CreateUser(ctx, SystemActorID, "shield-manager", "Manager", "password123")
	if err != nil {
		t.Fatal(err)
	}
	user, err := c.CreateUser(ctx, SystemActorID, "shield-member", "Member", "password123")
	if err != nil {
		t.Fatal(err)
	}
	request := func(id string, roles ...string) context.Context {
		return authctx.WithCredential(ctx, authctx.RuntimeCredential{Handle: "test-session", Kind: authctx.RuntimeCredentialKindBearerToken, UserID: id, PrivilegedRoles: roles, PrivilegedModeExpiresAt: time.Now().Add(time.Minute)})
	}
	if err := c.GrantUserPermission(ctx, SystemActorID, manager.Id, PermRoleManage); err != nil {
		t.Fatal(err)
	}
	managerCtx := request(manager.Id)
	for _, name := range []string{"helper", "restricted"} {
		if _, err := c.AdminCreateServerRole(managerCtx, manager.Id, AdminRoleInput{Name: name, DisplayName: name, RequiresShieldMode: true}); err != nil {
			t.Fatal(err)
		}
		if err := c.AssignServerRole(ctx, SystemActorID, user.Id, name); err != nil {
			t.Fatal(err)
		}
	}
	if err := c.GrantServerPermission(ctx, SystemActorID, "helper", PermRoomCreate); err != nil {
		t.Fatal(err)
	}
	if err := c.GrantServerPermission(ctx, SystemActorID, RoleEveryone, PermRoleAssign); err != nil {
		t.Fatal(err)
	}
	check := func(session context.Context, perm Permission, want bool) {
		t.Helper()
		if got, err := c.HasServerPermission(session, user.Id, perm); err != nil || got != want {
			t.Fatalf("%s = %v, %v; want %v", perm, got, err, want)
		}
	}
	inactive := authctx.WithCredential(ctx, authctx.RuntimeCredential{Handle: "inactive", Kind: authctx.RuntimeCredentialKindCookieSession, UserID: user.Id})
	t.Run("room allow leaves the same role's server deny in force until selected", func(t *testing.T) {
		room, err := c.CreateRoom(ctx, SystemActorID, KindChannel, "", "shield-scope", "")
		require.NoError(t, err)
		// A separate allow makes losing the server deny observable.
		require.NoError(t, c.GrantUserPermission(ctx, SystemActorID, user.Id, PermMessageManage))
		require.NoError(t, c.DenyServerPermission(ctx, SystemActorID, "helper", PermMessageManage))
		require.NoError(t, c.GrantRoomPermission(ctx, SystemActorID, room.Id, "helper", PermMessageManage))
		for _, tc := range []struct {
			session context.Context
			want    DecisionKind
		}{
			{inactive, DecisionDeny}, {request(user.Id, "restricted"), DecisionDeny}, {request(user.Id, "helper"), DecisionAllow},
		} {
			decision, err := c.PermResolver().Resolve(tc.session, user.Id, KindChannel, room.Id, PermMessageManage)
			require.NoError(t, err)
			require.Equal(t, tc.want, decision)
		}
	})
	t.Run("including permission on an unselected protected role", func(t *testing.T) {
		resolve := func(session context.Context, want DecisionKind) {
			t.Helper()
			got, err := c.PermResolver().Resolve(session, user.Id, KindChannel, "", PermServerManageNeighbors)
			require.NoError(t, err)
			require.Equal(t, want, got)
		}
		resolve(inactive, DecisionNone)
		require.NoError(t, c.GrantServerPermission(ctx, SystemActorID, "helper", PermServerManage))
		resolve(inactive, DecisionDeny)
		resolve(request(user.Id, "restricted"), DecisionDeny)
		resolve(request(user.Id, "helper"), DecisionAllow)
		require.NoError(t, c.GrantUserPermission(ctx, SystemActorID, user.Id, PermServerManageNeighbors))
		resolve(inactive, DecisionAllow)
	})
	if err := c.GrantUserPermission(ctx, SystemActorID, user.Id, PermServerManage); err != nil {
		t.Fatal(err)
	}
	check(inactive, PermServerManage, true)
	check(request(user.Id, "helper"), PermServerManage, true)
	check(inactive, PermRoleAssign, true)
	check(inactive, PermRoomCreate, false)
	check(request(user.Id, "restricted"), PermRoomCreate, false)
	check(request(user.Id, "helper"), PermRoomCreate, true)
	if err := c.DenyServerPermission(ctx, SystemActorID, "restricted", PermRoomCreate); err != nil {
		t.Fatal(err)
	}
	check(request(user.Id, "helper"), PermRoomCreate, false)
	if err := c.DenyServerPermission(ctx, SystemActorID, "restricted", PermServerManage); err != nil {
		t.Fatal(err)
	}
	check(inactive, PermServerManage, false)
	check(request(user.Id, "helper"), PermServerManage, false)
	update := func(name string, protected bool) error {
		_, err := c.AdminUpdateServerRole(managerCtx, manager.Id, AdminRoleUpdateInput{Name: name, RequiresShieldMode: &protected})
		return err
	}
	if err := update(RoleOwner, false); !errors.Is(err, ErrInvalidArgument) {
		t.Fatalf("owner protection error = %v", err)
	}
	if err := update(RoleEveryone, true); !errors.Is(err, ErrInvalidArgument) {
		t.Fatalf("everyone protection error = %v", err)
	}
	if _, err := c.AdminUpdateServerRole(inactive, user.Id, AdminRoleUpdateInput{Name: "helper", RequiresShieldMode: new(false)}); !errors.Is(err, ErrPermissionDenied) {
		t.Fatalf("unauthorized edit = %v", err)
	}
	if err := update("helper", false); err != nil {
		t.Fatal(err)
	}
	check(inactive, PermRoomCreate, false)
	if err := c.RevokeServerRole(ctx, SystemActorID, user.Id, "restricted"); err != nil {
		t.Fatal(err)
	}
	check(inactive, PermRoomCreate, true)
}

// Replicas that predate the picker recognize only the old deadline. They must
// never interpret a selective activation as blanket elevation.
func TestShieldModeSelectiveWindowIsInvisibleToLegacyReaders(t *testing.T) {
	deadline := time.Now().Add(time.Minute)
	for _, record := range []any{
		AuthTokenData{PrivilegedModeExpiresAt: deadline, PrivilegedRoles: []string{RoleModerator}},
		RenewableSession{PrivilegedModeExpiresAt: deadline, PrivilegedRoles: []string{RoleModerator}},
	} {
		encoded, err := json.Marshal(record)
		if err != nil {
			t.Fatal(err)
		}
		var legacy struct {
			PrivilegedModeExpiresAt time.Time `json:"privileged_mode_expires_at"`
		}
		if err := json.Unmarshal(encoded, &legacy); err != nil {
			t.Fatal(err)
		}
		if !legacy.PrivilegedModeExpiresAt.IsZero() {
			t.Fatalf("legacy reader treats %T as fully elevated", record)
		}
	}
}
