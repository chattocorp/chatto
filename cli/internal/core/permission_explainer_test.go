package core

import (
	"context"
	"testing"
	"time"

	"github.com/chattocorp/chatto/cli/internal/authctx"
	"github.com/chattocorp/chatto/cli/internal/readmodel"
)

func TestPermissionExplainer_PrivilegedModeAgreesWithResolver(t *testing.T) {
	c, _ := setupTestCore(t)
	ctx := testContext(t)
	user, err := c.CreateUser(ctx, SystemActorID, "explain-privileged", "Explain Privileged", "password123")
	if err != nil {
		t.Fatal(err)
	}
	if err := c.AssignServerRole(ctx, SystemActorID, user.Id, RoleAdmin); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name, credentialUser string
		deadline             time.Time
		want                 DecisionKind
	}{
		{"inactive", user.Id, time.Time{}, DecisionDeny},
		{"active", user.Id, time.Now().Add(time.Hour), DecisionAllow},
		{"expired", user.Id, time.Now().Add(-time.Hour), DecisionDeny},
		{"another user", "inspector", time.Now().Add(time.Hour), DecisionDeny},
	} {
		t.Run(tc.name, func(t *testing.T) {
			requestCtx := authctx.WithCredential(ctx, authctx.RuntimeCredential{Kind: authctx.RuntimeCredentialKindBearerToken, UserID: tc.credentialUser, Handle: "explanation-session", PrivilegedSelection: readmodel.PrivilegedSelection{Roles: []string{RoleAdmin}}, PrivilegedModeExpiresAt: tc.deadline})
			for _, perm := range []Permission{PermServerManage, PermServerManageNeighbors} {
				exp, err := c.PermResolver().ExplainServerPermission(requestCtx, user.Id, perm)
				if err != nil {
					t.Fatal(err)
				}
				actual, err := c.PermResolver().Resolve(requestCtx, user.Id, KindChannel, "", perm)
				if err != nil {
					t.Fatal(err)
				}
				if exp.State != actual || exp.State != tc.want {
					t.Fatalf("%s: explanation=%s resolver=%s want=%s", perm, exp.State, actual, tc.want)
				}
				if tc.want == DecisionDeny && (exp.DecidedByRole != "@privileged-mode" || len(exp.Trace) < 2) {
					t.Fatalf("missing gate and underlying grant: %+v", exp)
				}
			}
		})
	}
}

// TestPermissionExplainer_AgreesWithHas asserts that for every fixture and every
// applicable permission, Has*Permission and Explain*Permission produce the same
// bool result. This is the safety net guaranteeing the explanation can't drift
// from the bool path: both share the same applicable-decision collector.
//
// It also asserts that the explanation identifies one trace entry as the
// resolver's winning decision. The trace may include an ignored everyone
// baseline after a direct-user or named-role decision.
func TestPermissionExplainer_AgreesWithHas(t *testing.T) {
	core, _ := setupTestCore(t)
	ctx := testContext(t)

	// Three subjects with distinct role configurations:
	//   regular: just everyone
	//   adminUser: admin role
	//   denyUser: custom role denying message.post
	regular := mustCreateUser(t, ctx, core, SystemActorID, "regular", "Regular", "password123")
	adminUser := mustCreateUser(t, ctx, core, SystemActorID, "adminuser", "Admin User", "password123")
	if err := core.AssignServerRole(ctx, SystemActorID, adminUser.Id, RoleAdmin); err != nil {
		t.Fatalf("assign admin role: %v", err)
	}
	denyUser := mustCreateUser(t, ctx, core, SystemActorID, "denyuser", "Deny User", "password123")
	if _, err := core.CreateServerRole(ctx, SystemActorID, "denytest", "Deny message.post", "Test deny role"); err != nil {
		t.Fatalf("create deny role: %v", err)
	}
	if err := core.DenyServerPermission(ctx, SystemActorID, "denytest", PermMessagePost); err != nil {
		t.Fatalf("deny perm: %v", err)
	}
	if err := core.AssignServerRole(ctx, SystemActorID, denyUser.Id, "denytest"); err != nil {
		t.Fatalf("assign deny role: %v", err)
	}

	// A space owned by adminUser, with an extra member (regular) and a non-member (denyUser).

	// A room on the server; adminUser is auto-member of all rooms (creator).
	room, err := core.CreateRoom(ctx, adminUser.Id, KindChannel, "", "general", "")
	if err != nil {
		t.Fatalf("create room: %v", err)
	}
	if _, err := core.JoinRoom(ctx, regular.Id, KindChannel, regular.Id, room.Id); err != nil {
		t.Fatalf("regular joins room: %v", err)
	}

	// Room-level override: deny message.post for the everyone role in this room.
	// Owners should still post via the effective-owner override.
	if err := core.DenyRoomPermission(ctx, SystemActorID, room.Id, "everyone", PermMessagePost); err != nil {
		t.Fatalf("deny room perm: %v", err)
	}

	subjects := []struct {
		name string
		id   string
	}{
		{"regular", regular.Id},
		{"adminUser", adminUser.Id},
		{"denyUser", denyUser.Id},
	}

	t.Run("instance scope", func(t *testing.T) {
		for _, s := range subjects {
			t.Run(s.name, func(t *testing.T) {
				for _, meta := range PermissionsForScope(ScopeServer) {
					assertAgreement(t, ctx, core, s.id, KindChannel, "", meta.Permission, ScopeServer)
				}
			})
		}
	})

	t.Run("room scope", func(t *testing.T) {
		for _, s := range subjects {
			t.Run(s.name, func(t *testing.T) {
				for _, meta := range PermissionsForScope(ScopeRoom) {
					assertAgreement(t, ctx, core, s.id, KindChannel, room.Id, meta.Permission, ScopeRoom)
				}
			})
		}
	})

	t.Run("ExplainAllPermissions matches scope", func(t *testing.T) {
		for _, s := range subjects {
			t.Run(s.name+"/instance", func(t *testing.T) {
				exps, err := core.permissionResolver.ExplainAllPermissions(ctx, s.id, "", "")
				if err != nil {
					t.Fatalf("ExplainAllPermissions: %v", err)
				}
				if got, want := len(exps), len(PermissionsForScope(ScopeServer)); got != want {
					t.Errorf("instance: got %d explanations, want %d", got, want)
				}
			})
			t.Run(s.name+"/room", func(t *testing.T) {
				exps, err := core.permissionResolver.ExplainAllPermissions(ctx, s.id, KindChannel, room.Id)
				if err != nil {
					t.Fatalf("ExplainAllPermissions: %v", err)
				}
				if got, want := len(exps), len(PermissionsForScope(ScopeRoom)); got != want {
					t.Errorf("room: got %d explanations, want %d", got, want)
				}
			})
		}
	})

	t.Run("roomID without a room kind is an error", func(t *testing.T) {
		if _, err := core.permissionResolver.ExplainAllPermissions(ctx, regular.Id, "", room.Id); err == nil {
			t.Error("expected error for roomID without a room kind")
		}
	})
}

func TestPermissionExplainer_NamedSubjectsAndEveryoneBaseline(t *testing.T) {
	core, _ := setupTestCore(t)
	ctx := testContext(t)

	user := mustCreateUser(t, ctx, core, SystemActorID, "explainer-baseline", "Explainer Baseline", "password123")
	if err := core.AssignServerRole(ctx, SystemActorID, user.Id, RoleAdmin); err != nil {
		t.Fatalf("assign admin: %v", err)
	}
	if err := core.DenyServerPermission(ctx, SystemActorID, RoleEveryone, PermAdminUsersView); err != nil {
		t.Fatalf("deny everyone: %v", err)
	}

	exp, err := core.permissionResolver.ExplainServerPermission(ctx, user.Id, PermAdminUsersView)
	if err != nil {
		t.Fatalf("ExplainServerPermission: %v", err)
	}
	if exp.State != DecisionAllow || exp.DecidedByRole != RoleAdmin {
		t.Fatalf("decision = %s by %q, want allow by admin; trace=%+v", exp.State, exp.DecidedByRole, exp.Trace)
	}
	if !traceContains(exp.Trace, RoleEveryone, LevelServer, DecisionDeny) {
		t.Fatalf("expected ignored everyone deny in trace, got %+v", exp.Trace)
	}

	if _, err := core.CreateServerRole(ctx, SystemActorID, "suspended", "Suspended", "Blocks capabilities"); err != nil {
		t.Fatalf("create suspended: %v", err)
	}
	if err := core.DenyServerPermission(ctx, SystemActorID, "suspended", PermAdminUsersView); err != nil {
		t.Fatalf("deny suspended: %v", err)
	}
	if err := core.AssignServerRole(ctx, SystemActorID, user.Id, "suspended"); err != nil {
		t.Fatalf("assign suspended: %v", err)
	}

	exp, err = core.permissionResolver.ExplainServerPermission(ctx, user.Id, PermAdminUsersView)
	if err != nil {
		t.Fatalf("ExplainServerPermission with suspended role: %v", err)
	}
	if exp.State != DecisionDeny || exp.DecidedByRole != "suspended" {
		t.Fatalf("decision = %s by %q, want deny by suspended; trace=%+v", exp.State, exp.DecidedByRole, exp.Trace)
	}
}

func TestPermissionExplainer_ReportsIncludedPermission(t *testing.T) {
	core, _ := setupTestCore(t)
	ctx := testContext(t)
	user, err := core.CreateUser(ctx, SystemActorID, "included-explanation", "Included Explanation", "password123")
	if err != nil {
		t.Fatalf("CreateUser: %v", err)
	}
	if err := core.DenyUserPermission(ctx, SystemActorID, user.GetId(), PermMessageReadInteractions); err != nil {
		t.Fatalf("DenyUserPermission: %v", err)
	}

	explanation, err := core.PermResolver().ExplainServerPermission(ctx, user.GetId(), PermMessageReadInteractions)
	if err != nil {
		t.Fatalf("ExplainServerPermission: %v", err)
	}
	if explanation.State != DecisionAllow || explanation.IncludedBy != PermMessageRead {
		t.Fatalf("explanation = %+v, want allow included by %s", explanation, PermMessageRead)
	}
	if explanation.DecidedByRole != RoleEveryone {
		t.Fatalf("decided by = %q, want %q", explanation.DecidedByRole, RoleEveryone)
	}
}

// This test does not call t.Parallel: installTestPermissionInclusion changes
// the package-wide permission catalog.
func TestPermissionExplainer_ReportsExplicitIncludedPermission(t *testing.T) {
	broad, narrow := installTestPermissionInclusion(t)
	core, _ := setupTestCore(t)
	ctx := testContext(t)
	user, err := core.CreateUser(ctx, SystemActorID, "included-explanation", "Included Explanation", "password123")
	if err != nil {
		t.Fatalf("CreateUser: %v", err)
	}
	if err := core.GrantUserPermission(ctx, SystemActorID, user.GetId(), broad); err != nil {
		t.Fatalf("grant broad permission: %v", err)
	}
	if err := core.DenyUserPermission(ctx, SystemActorID, user.GetId(), narrow); err != nil {
		t.Fatalf("deny narrow permission: %v", err)
	}
	explanation, err := core.PermResolver().ExplainServerPermission(ctx, user.GetId(), narrow)
	if err != nil {
		t.Fatalf("ExplainServerPermission: %v", err)
	}
	if explanation.State != DecisionAllow || explanation.IncludedBy != broad {
		t.Fatalf("explanation = %+v, want allow included by %s", explanation, broad)
	}
}

func TestPermissionExplainer_AgreesWithBotReadInclusion(t *testing.T) {
	core, _ := setupTestCore(t)
	ctx := testContext(t)
	owner, err := core.CreateUser(ctx, SystemActorID, "explanation_bot_owner", "Explanation Owner", "password123")
	if err != nil {
		t.Fatalf("CreateUser: %v", err)
	}
	allowBotCreation(t, ctx, core, owner.GetId())
	bot, err := core.CreateBot(ctx, owner.GetId(), "explanation_reader_bot", "Explanation Reader Bot")
	if err != nil {
		t.Fatalf("CreateBot: %v", err)
	}

	explanation, err := core.PermResolver().ExplainServerPermission(ctx, bot.User.GetId(), PermMessageReadInteractions)
	if err != nil {
		t.Fatalf("ExplainServerPermission before grant: %v", err)
	}
	if explanation.State != DecisionDeny || explanation.DecidedByRole != "@bot-allowlist" {
		t.Fatalf("unconfigured bot explanation = %+v", explanation)
	}

	if err := core.SetUserPermissionState(ctx, owner.GetId(), bot.User.GetId(), PermissionTargetScope{Kind: MatrixScopeServer}, PermMessageRead, PermissionStateAllow); err != nil {
		t.Fatalf("grant bot message.read: %v", err)
	}
	explanation, err = core.PermResolver().ExplainServerPermission(ctx, bot.User.GetId(), PermMessageReadInteractions)
	if err != nil {
		t.Fatalf("ExplainServerPermission after grant: %v", err)
	}
	if explanation.State != DecisionAllow || explanation.IncludedBy != PermMessageRead || explanation.DecidedByRole != bot.User.GetId() {
		t.Fatalf("configured bot explanation = %+v", explanation)
	}
}

func TestPermissionExplainer_NearerEveryoneDenyBeatsNamedAllow(t *testing.T) {
	core, _ := setupTestCore(t)
	ctx := testContext(t)

	owner := mustCreateUser(t, ctx, core, SystemActorID, "explainer-scope-owner", "Owner", "password123")
	if err := core.AssignServerRole(ctx, SystemActorID, owner.Id, RoleOwner); err != nil {
		t.Fatalf("assign owner: %v", err)
	}
	room := mustCreateRoom(t, ctx, core, owner.Id, KindChannel, "", "explainer-scope", "Explainer Scope")
	admin := mustCreateUser(t, ctx, core, SystemActorID, "explainer-scope-admin", "Admin", "password123")
	if err := core.AssignServerRole(ctx, SystemActorID, admin.Id, RoleAdmin); err != nil {
		t.Fatalf("assign admin: %v", err)
	}
	if err := core.GrantServerPermission(ctx, SystemActorID, RoleAdmin, PermRoomList); err != nil {
		t.Fatalf("grant admin: %v", err)
	}
	if err := core.DenyRoomPermission(ctx, SystemActorID, room.Id, RoleEveryone, PermRoomList); err != nil {
		t.Fatalf("deny everyone: %v", err)
	}

	exp, err := core.permissionResolver.ExplainRoomPermission(ctx, admin.Id, KindChannel, room.Id, PermRoomList)
	if err != nil {
		t.Fatalf("ExplainRoomPermission: %v", err)
	}
	if exp.State != DecisionDeny || exp.DecidedByRole != RoleEveryone || exp.DecidedAt != LevelRoom {
		t.Fatalf("decision = %s at %s by %q, want room deny by everyone; trace=%+v", exp.State, exp.DecidedAt, exp.DecidedByRole, exp.Trace)
	}
}

func TestPermissionExplainer_NearerEveryoneAllowIsAttributedAsWinner(t *testing.T) {
	core, _ := setupTestCore(t)
	ctx := testContext(t)

	owner := mustCreateUser(t, ctx, core, SystemActorID, "explainer-allow-owner", "Owner", "password123")
	if err := core.AssignServerRole(ctx, SystemActorID, owner.Id, RoleOwner); err != nil {
		t.Fatalf("assign owner: %v", err)
	}
	admin := mustCreateUser(t, ctx, core, SystemActorID, "explainer-allow-admin", "Admin", "password123")
	if err := core.AssignServerRole(ctx, SystemActorID, admin.Id, RoleAdmin); err != nil {
		t.Fatalf("assign admin: %v", err)
	}
	room, err := core.CreateRoom(ctx, owner.Id, KindChannel, "", "explainer-allow-room", "")
	if err != nil {
		t.Fatalf("create room: %v", err)
	}
	if err := core.GrantServerPermission(ctx, SystemActorID, RoleAdmin, PermRoomList); err != nil {
		t.Fatalf("grant admin server permission: %v", err)
	}
	if err := core.GrantRoomPermission(ctx, SystemActorID, room.Id, RoleEveryone, PermRoomList); err != nil {
		t.Fatalf("grant everyone room permission: %v", err)
	}

	exp, err := core.permissionResolver.ExplainRoomPermission(ctx, admin.Id, KindChannel, room.Id, PermRoomList)
	if err != nil {
		t.Fatalf("ExplainRoomPermission: %v", err)
	}
	if exp.State != DecisionAllow || exp.DecidedByRole != RoleEveryone || exp.DecidedAt != LevelRoom {
		t.Fatalf("decision = %s at %s by %q, want room allow by everyone; trace=%+v", exp.State, exp.DecidedAt, exp.DecidedByRole, exp.Trace)
	}
}

func traceContains(trace []TraceEntry, subject string, level PermissionLevel, decision DecisionKind) bool {
	for _, entry := range trace {
		if entry.RoleName == subject && entry.Level == level && entry.Decision == decision {
			return true
		}
	}
	return false
}

// assertAgreement verifies Has*Permission and Explain*Permission produce
// consistent results for a single (user, scope, permission) tuple.
func assertAgreement(
	t *testing.T,
	ctx context.Context,
	core *ChattoCore,
	userID string,
	kind RoomKind,
	roomID string,
	perm Permission,
	scope PermissionScope,
) {
	t.Helper()

	var (
		hasResult bool
		hasErr    error
		exp       PermissionExplanation
		expErr    error
	)
	switch scope {
	case ScopeServer:
		hasResult, hasErr = core.permissionResolver.HasServerPermission(ctx, userID, perm)
		exp, expErr = core.permissionResolver.ExplainServerPermission(ctx, userID, perm)
	case ScopeRoom:
		hasResult, hasErr = core.permissionResolver.HasRoomPermission(ctx, userID, kind, roomID, perm)
		exp, expErr = core.permissionResolver.ExplainRoomPermission(ctx, userID, kind, roomID, perm)
	default:
		t.Fatalf("unknown scope %v", scope)
	}

	if (hasErr == nil) != (expErr == nil) {
		t.Errorf("perm %s: error mismatch — has=%v explain=%v", perm, hasErr, expErr)
		return
	}
	if hasErr != nil {
		return
	}

	expectedAllow := exp.State == DecisionAllow
	if hasResult != expectedAllow {
		t.Errorf("perm %s (%s/%s/%s): Has=%v but Explain.State=%s (decidedAt=%s by=%s)",
			perm, userID, kind, roomID, hasResult, exp.State, exp.DecidedAt, exp.DecidedByRole)
	}

	// State / DecidedAt / DecidedByRole must identify a trace entry. Do not
	// infer the winner by scanning for any deny: an everyone deny may be
	// overridden by a same-scope or nearer direct-user/named-role allow.
	if len(exp.Trace) > 0 {
		foundWinner := false
		for _, entry := range exp.Trace {
			if entry.Decision == exp.State && entry.Level == exp.DecidedAt && entry.RoleName == exp.DecidedByRole {
				foundWinner = true
				break
			}
		}
		if !foundWinner {
			t.Errorf("perm %s: winner state=%s level=%s subject=%s missing from trace %+v", perm, exp.State, exp.DecidedAt, exp.DecidedByRole, exp.Trace)
		}
	} else {
		if exp.State != DecisionNone {
			t.Errorf("perm %s: empty trace but State=%s (expected none)", perm, exp.State)
		}
	}
}

// TestPermissionExplainer_UserLevelTrace asserts that the explainer surfaces
// user-level grants and denies in the trace, attributed to the user (subject
// = userID). Without this, the inspector UI would silently miss user-level
// overrides applied via grantUserPermission / denyUserPermission.
func TestPermissionExplainer_UserLevelTrace(t *testing.T) {
	core, _ := setupTestCore(t)
	ctx := testContext(t)

	user := mustCreateUser(t, ctx, core, SystemActorID, "explainer-user-level", "User", "password123")

	t.Run("server-level user grant appears in trace", func(t *testing.T) {
		if err := core.GrantUserPermission(ctx, SystemActorID, user.Id, PermAdminUsersView); err != nil {
			t.Fatalf("GrantUserPermission: %v", err)
		}
		exp, err := core.permissionResolver.ExplainServerPermission(ctx, user.Id, PermAdminUsersView)
		if err != nil {
			t.Fatalf("ExplainServerPermission: %v", err)
		}
		if exp.State != DecisionAllow {
			t.Errorf("expected DecisionAllow, got %s", exp.State)
		}
		// First trace entry should be the user-level grant.
		if len(exp.Trace) == 0 {
			t.Fatal("expected non-empty trace")
		}
		if exp.Trace[0].RoleName != user.Id {
			t.Errorf("expected first trace entry attributed to user %s, got %s", user.Id, exp.Trace[0].RoleName)
		}
		if exp.Trace[0].Decision != DecisionAllow {
			t.Errorf("expected first trace decision Allow, got %s", exp.Trace[0].Decision)
		}
	})

	t.Run("server-level user deny appears in trace", func(t *testing.T) {
		other := mustCreateUser(t, ctx, core, SystemActorID, "explainer-user-deny", "Other", "password123")
		if err := core.DenyUserPermission(ctx, SystemActorID, other.Id, PermMessagePost); err != nil {
			t.Fatalf("DenyUserPermission: %v", err)
		}
		exp, err := core.permissionResolver.ExplainServerPermission(ctx, other.Id, PermMessagePost)
		if err != nil {
			t.Fatalf("ExplainServerPermission: %v", err)
		}
		if exp.State != DecisionDeny {
			t.Errorf("expected DecisionDeny, got %s", exp.State)
		}
		if len(exp.Trace) == 0 || exp.Trace[0].RoleName != other.Id || exp.Trace[0].Decision != DecisionDeny {
			t.Errorf("expected first trace entry to be user-level deny on %s, got %+v", other.Id, exp.Trace)
		}
	})

	t.Run("room-scoped user grant appears in trace at LevelRoom", func(t *testing.T) {
		roomUser := mustCreateUser(t, ctx, core, SystemActorID, "explainer-room-user", "Room User", "password123")
		room := mustCreateRoom(t, ctx, core, SystemActorID, KindChannel, "", "explainer-room", "Room")
		if err := core.GrantUserRoomPermission(ctx, SystemActorID, room.Id, roomUser.Id, PermMessageManage); err != nil {
			t.Fatalf("GrantUserRoomPermission: %v", err)
		}
		exp, err := core.permissionResolver.ExplainRoomPermission(ctx, roomUser.Id, KindChannel, room.Id, PermMessageManage)
		if err != nil {
			t.Fatalf("ExplainRoomPermission: %v", err)
		}
		if exp.State != DecisionAllow {
			t.Errorf("expected DecisionAllow, got %s", exp.State)
		}
		if len(exp.Trace) == 0 || exp.Trace[0].Level != LevelRoom {
			t.Errorf("expected first trace entry at LevelRoom, got %+v", exp.Trace)
		}
	})
}
