package connectapi

import (
	"context"
	"errors"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"connectrpc.com/connect"
	"github.com/bluesky-social/indigo/atproto/identity"
	"github.com/chattocorp/chatto/cli/internal/readmodel"
	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"

	"github.com/chattocorp/chatto/cli/internal/authctx"
	"github.com/chattocorp/chatto/cli/internal/config"
	"github.com/chattocorp/chatto/cli/internal/core"
	"github.com/chattocorp/chatto/cli/internal/email"
	adminv1 "github.com/chattocorp/chatto/cli/internal/pb/chatto/admin/v1"
	apiv1 "github.com/chattocorp/chatto/cli/internal/pb/chatto/api/v1"
	configv1 "github.com/chattocorp/chatto/cli/internal/pb/chatto/config/v1"
	evtv1 "github.com/chattocorp/chatto/cli/internal/pb/chatto/core/evt/v1"
)

// BenchmarkGetViewer measures the authenticated handler with a warm core and embedded NATS.
// Credential validation, transport encoding, and fixture setup are outside the timed loop.
func BenchmarkGetViewer(b *testing.B) {
	for _, role := range []string{"member", core.RoleModerator, core.RoleOwner} {
		b.Run(role, func(b *testing.B) {
			env := newConnectAPITestEnvWithTimeout(b, 10*time.Minute)
			if role != "member" {
				require.NoError(b, env.core.AssignServerRole(env.ctx, core.SystemActorID, env.viewer.Id, role))
			}
			ctx := authctx.WithCredential(withCaller(env.ctx, env.viewer), authctx.RuntimeCredential{
				UserID: env.viewer.Id, Kind: authctx.RuntimeCredentialKindCookieSession,
			})
			measure := func(b *testing.B, ctx context.Context) {
				req := connect.NewRequest(&apiv1.GetViewerRequest{})
				_, err := env.viewerService.GetViewer(ctx, req)
				require.NoError(b, err)
				b.ReportAllocs()
				for b.Loop() {
					if _, err := env.viewerService.GetViewer(ctx, req); err != nil {
						b.Fatal(err)
					}
				}
			}
			b.Run("inactive", func(b *testing.B) { measure(b, ctx) })
			if role != "member" {
				b.Run("active", func(b *testing.B) {
					measure(b, privilegedModeContext(ctx, time.Now().Add(core.PrivilegedModeWindow), readmodel.ServerSelection(role)))
				})
			}
		})
	}
}

func TestViewerServicePrivilegedModeLifecycle(t *testing.T) {
	env := newConnectAPITestEnv(t)
	owner, err := env.core.CreateUser(env.ctx, core.SystemActorID, "privileged-viewer", "Privileged Viewer", "password")
	if err != nil {
		t.Fatalf("CreateUser: %v", err)
	}
	if err := env.core.AssignOwnerRole(env.ctx, owner.Id); err != nil {
		t.Fatalf("AssignOwnerRole: %v", err)
	}
	credentials, err := env.core.CreateBearerSessionWithSource(env.ctx, owner.Id, "password_login")
	if err != nil {
		t.Fatalf("CreateBearerSessionWithSource: %v", err)
	}
	requestContext := func() context.Context {
		validated, err := env.core.ValidatePublicBearerCredential(env.ctx, credentials.AccessToken)
		if err != nil {
			t.Fatalf("ValidatePublicBearerCredential: %v", err)
		}
		ctx := withCaller(env.ctx, owner)
		return authctx.WithCredential(ctx, authctx.RuntimeCredential{
			Kind:                    authctx.RuntimeCredentialKindBearerToken,
			UserID:                  owner.Id,
			Handle:                  credentials.AccessToken,
			ExpiresAt:               validated.ExpiresAt,
			PrivilegedModeExpiresAt: validated.PrivilegedModeExpiresAt,
			PrivilegedSelection:     validated.PrivilegedSelection,
		})
	}

	// The same owner can activate a moderation role without activating owner.
	if err := env.core.AssignServerRole(env.ctx, core.SystemActorID, owner.Id, core.RoleModerator); err != nil {
		t.Fatal(err)
	}
	unarmed, err := env.viewerService.GetViewer(requestContext(), connect.NewRequest(&apiv1.GetViewerRequest{}))
	if err != nil {
		t.Fatalf("GetViewer unarmed: %v", err)
	}
	if state := unarmed.Msg.GetPrivilegedMode(); !state.GetAvailable() || state.GetActive() {
		t.Fatalf("unarmed privileged mode = %+v, want available and inactive", state)
	}
	if apiCapabilityGranted(unarmed.Msg.GetCapabilities().GetGrants(), viewerCapabilityAdminViewSystem) {
		t.Fatal("unarmed owner has effective system capability")
	}

	preview := unarmed.Msg.PrivilegedMode.GetRoleSelection().GetPermissionPreview()
	require.Equal(t, apiv1.PrivilegedPermissionPreview_BASIS_ALL_PROTECTED_ROLES_ACTIVE, preview.GetBasis())
	require.True(t, apiCapabilityGranted(preview.GetGrants(), viewerCapabilityAdminViewSystem))
	if roles := unarmed.Msg.PrivilegedMode.GetRoleSelection().GetAvailableRoles(); !slices.Equal(roles, []string{core.RoleModerator, core.RoleOwner}) {
		t.Fatalf("selectable roles = %v", roles)
	}
	activateRoles := func(names ...string) (*connect.Response[apiv1.ActivatePrivilegedRolesResponse], error) {
		return env.viewerService.ActivatePrivilegedRoles(requestContext(), connect.NewRequest(&apiv1.ActivatePrivilegedRolesRequest{RoleNames: names}))
	}
	if _, err := activateRoles(core.RoleAdmin); errorCode(err) != connect.CodePermissionDenied {
		t.Fatalf("unassigned role error = %v", err)
	}
	if _, err := activateRoles(); errorCode(err) != connect.CodeInvalidArgument {
		t.Fatalf("empty role selection error = %v", err)
	}
	moderator, err := activateRoles(core.RoleModerator)
	if err != nil {
		t.Fatal(err)
	}
	if apiCapabilityGranted(moderator.Msg.Capabilities.Grants, viewerCapabilityAdminViewSystem) {
		t.Fatal("moderator selection activated the owner override")
	}
	if can, err := env.core.HasServerPermission(requestContext(), owner.Id, core.PermRoomMemberRemove); err != nil || !can {
		t.Fatalf("selected moderator grant = %t, %v", can, err)
	}
	if can, err := env.core.CanAdminSystemView(requestContext(), owner.Id); err != nil || can {
		t.Fatalf("persisted owner override = %t, %v", can, err)
	}
	if _, err := env.viewerService.DeactivatePrivilegedMode(requestContext(), connect.NewRequest(&apiv1.DeactivatePrivilegedModeRequest{})); err != nil {
		t.Fatal(err)
	}
	activated, err := env.viewerService.ActivatePrivilegedMode(requestContext(), connect.NewRequest(&apiv1.ActivatePrivilegedModeRequest{}))
	if err != nil {
		t.Fatalf("ActivatePrivilegedMode: %v", err)
	}
	require.True(t, proto.Equal(preview.GetViewerPermissions(), activated.Msg.ViewerPermissions))
	ordinary := activated.Msg.PrivilegedMode.RoleSelection.PermissionPreview
	require.Equal(t, apiv1.PrivilegedPermissionPreview_BASIS_NO_PROTECTED_ROLES_ACTIVE, ordinary.GetBasis())
	require.True(t, proto.Equal(ordinary.ViewerPermissions, unarmed.Msg.ViewerPermissions))
	require.False(t, apiCapabilityGranted(ordinary.Grants, viewerCapabilityAdminViewSystem))
	if !activated.Msg.GetPrivilegedMode().GetActive() || activated.Msg.GetPrivilegedMode().GetExpiresAt() == nil {
		t.Fatalf("activated privileged mode = %+v, want active deadline", activated.Msg.GetPrivilegedMode())
	}
	if !apiCapabilityGranted(activated.Msg.GetCapabilities().GetGrants(), viewerCapabilityReviewReports) {
		t.Fatal("incorrect report review grant after activated response")
	}
	if !apiCapabilityGranted(activated.Msg.GetCapabilities().GetGrants(), viewerCapabilityAdminViewSystem) {
		t.Fatal("activation response lacks newly effective system capability")
	}
	if _, err := env.viewerService.ActivatePrivilegedMode(requestContext(), connect.NewRequest(&apiv1.ActivatePrivilegedModeRequest{})); err != nil {
		t.Fatalf("idempotent ActivatePrivilegedMode: %v", err)
	}
	armed, err := env.viewerService.GetViewer(requestContext(), connect.NewRequest(&apiv1.GetViewerRequest{}))
	if err != nil {
		t.Fatalf("GetViewer armed: %v", err)
	}
	if !apiCapabilityGranted(armed.Msg.GetCapabilities().GetGrants(), viewerCapabilityAdminViewSystem) {
		t.Fatal("armed owner lacks effective system capability")
	}
	if !proto.Equal(activated.Msg.GetCapabilities(), armed.Msg.GetCapabilities()) ||
		!proto.Equal(activated.Msg.GetViewerPermissions(), armed.Msg.GetViewerPermissions()) {
		t.Fatal("activation authorization differs from GetViewer")
	}
	activationLog, err := env.core.ListEventLog(requestContext(), owner.Id, core.EventLogQuery{
		Filter: core.EventLogFilter{EventType: "PrivilegedModeActivatedEvent", ActorID: owner.Id},
	})
	if err != nil {
		t.Fatalf("ListEventLog activation: %v", err)
	}
	if len(activationLog.Entries) != 2 {
		t.Fatalf("privileged-mode activation audit entries = %d, want 2", len(activationLog.Entries))
	}

	// The event log is newest first. The legacy request selected both assigned
	// roles, while the earlier picker request selected only moderator.
	for i, want := range [][]string{{core.RoleModerator, core.RoleOwner}, {core.RoleModerator}} {
		var event evtv1.Event
		require.NoError(t, protojson.Unmarshal([]byte(activationLog.Entries[i].PayloadJSON), &event))
		require.Empty(t, event.GetPrivilegedModeActivated().RoleNames)
		require.Len(t, event.GetPrivilegedModeActivated().Assignments, len(want))
		for i, name := range want {
			key := event.GetPrivilegedModeActivated().Assignments[i]
			require.Equal(t, name, key.RoleName)
			require.Nil(t, key.Scope)
		}
	}

	armedContext := requestContext()
	deactivated, err := env.viewerService.DeactivatePrivilegedMode(armedContext, connect.NewRequest(&apiv1.DeactivatePrivilegedModeRequest{}))
	if err != nil {
		t.Fatalf("DeactivatePrivilegedMode: %v", err)
	}
	if apiCapabilityGranted(deactivated.Msg.GetCapabilities().GetGrants(), viewerCapabilityReviewReports) {
		t.Fatal("incorrect report review grant after deactivated response")
	}
	if apiCapabilityGranted(deactivated.Msg.GetCapabilities().GetGrants(), viewerCapabilityAdminViewSystem) {
		t.Fatal("deactivation response retains system capability")
	}
	if _, err := env.viewerService.DeactivatePrivilegedMode(requestContext(), connect.NewRequest(&apiv1.DeactivatePrivilegedModeRequest{})); err != nil {
		t.Fatalf("idempotent DeactivatePrivilegedMode: %v", err)
	}
	deactivationLog, err := env.core.ListEventLog(armedContext, owner.Id, core.EventLogQuery{
		Filter: core.EventLogFilter{EventType: "PrivilegedModeDeactivatedEvent", ActorID: owner.Id},
	})
	if err != nil {
		t.Fatalf("ListEventLog deactivation: %v", err)
	}
	if len(deactivationLog.Entries) != 2 {
		t.Fatalf("privileged-mode deactivation audit entries = %d, want 2", len(deactivationLog.Entries))
	}
	disarmed, err := env.viewerService.GetViewer(requestContext(), connect.NewRequest(&apiv1.GetViewerRequest{}))
	if err != nil {
		t.Fatalf("GetViewer disarmed: %v", err)
	}
	require.True(t, proto.Equal(preview, deactivated.Msg.PrivilegedMode.RoleSelection.PermissionPreview))
	if disarmed.Msg.GetPrivilegedMode().GetActive() {
		t.Fatal("deactivated privileged mode remains active")
	}
	if !proto.Equal(deactivated.Msg.GetCapabilities(), disarmed.Msg.GetCapabilities()) ||
		!proto.Equal(deactivated.Msg.GetViewerPermissions(), disarmed.Msg.GetViewerPermissions()) {
		t.Fatal("deactivation authorization differs from GetViewer")
	}
}

func TestViewerCookieActivationAuditsExplicitRoleSelection(t *testing.T) {
	env := newConnectAPITestEnv(t)
	user := env.viewer
	require.NoError(t, env.core.AssignOwnerRole(env.ctx, user.Id))
	require.NoError(t, env.core.AssignServerRole(env.ctx, core.SystemActorID, user.Id, core.RoleModerator))
	require.NoError(t, env.core.GrantUserPermission(env.ctx, core.SystemActorID, user.Id, core.PermAdminAuditView))
	handle, _, err := env.core.CreateCookieSession(env.ctx, user.Id, "password_login")
	require.NoError(t, err)
	ctx := authctx.WithCredential(withCaller(env.ctx, user), authctx.RuntimeCredential{
		Kind: authctx.RuntimeCredentialKindCookieSession, UserID: user.Id, Handle: handle,
	})

	response, err := env.viewerService.ActivatePrivilegedRoles(ctx, connect.NewRequest(&apiv1.ActivatePrivilegedRolesRequest{
		RoleNames: []string{core.RoleModerator},
	}))
	require.NoError(t, err)
	log, err := env.core.ListEventLog(ctx, user.Id, core.EventLogQuery{
		Filter: core.EventLogFilter{EventType: "PrivilegedModeActivatedEvent", ActorID: user.Id},
	})
	require.NoError(t, err)
	require.Len(t, log.Entries, 1)
	var event evtv1.Event
	require.NoError(t, protojson.Unmarshal([]byte(log.Entries[0].PayloadJSON), &event))
	activation := event.GetPrivilegedModeActivated()
	require.Empty(t, activation.RoleNames)
	require.Len(t, activation.Assignments, 1)
	require.Equal(t, core.RoleModerator, activation.Assignments[0].RoleName)
	require.True(t, proto.Equal(response.Msg.PrivilegedMode.ExpiresAt, activation.GetExpiresAt()))
}

func TestViewerLegacyActivationRetryKeepsStoredSelection(t *testing.T) {
	for _, kind := range []authctx.RuntimeCredentialKind{authctx.RuntimeCredentialKindBearerToken, authctx.RuntimeCredentialKindCookieSession} {
		t.Run(string(kind), func(t *testing.T) {
			env := newConnectAPITestEnv(t)
			user := env.viewer
			require.NoError(t, env.core.AssignServerRole(env.ctx, core.SystemActorID, user.Id, core.RoleModerator))
			var handle string
			if kind == authctx.RuntimeCredentialKindCookieSession {
				id, _, err := env.core.CreateCookieSession(env.ctx, user.Id, "password_login")
				require.NoError(t, err)
				handle = id
			} else {
				tokens, err := env.core.CreateBearerSessionWithSource(env.ctx, user.Id, "password_login")
				require.NoError(t, err)
				handle = tokens.AccessToken
			}
			// Reuse the request credential to exercise a retry even when authentication
			// preceded the first activation. The persisted session owns the selection.
			ctx := authctx.WithCredential(withCaller(env.ctx, user), authctx.RuntimeCredential{UserID: user.Id, Handle: handle, Kind: kind})
			activate := func() *apiv1.ActivatePrivilegedModeResponse {
				t.Helper()
				res, err := env.viewerService.ActivatePrivilegedMode(ctx, connect.NewRequest(&apiv1.ActivatePrivilegedModeRequest{}))
				require.NoError(t, err)
				return res.Msg
			}
			require.NoError(t, env.core.GrantUserPermission(env.ctx, core.SystemActorID, user.Id, core.PermAdminAuditView))
			first := activate()
			require.False(t, apiCapabilityGranted(first.Capabilities.Grants, viewerCapabilityAdminViewSystem))
			require.NoError(t, env.core.RevokeServerRole(env.ctx, core.SystemActorID, user.Id, core.RoleModerator))
			retry := activate()
			require.False(t, retry.PrivilegedMode.Available)
			require.True(t, proto.Equal(first.PrivilegedMode.ExpiresAt, retry.PrivilegedMode.ExpiresAt))
			require.NoError(t, env.core.AssignOwnerRole(env.ctx, user.Id))
			retry = activate()
			require.Equal(t, []string{core.RoleOwner}, retry.PrivilegedMode.RoleSelection.AvailableRoles)
			require.True(t, proto.Equal(first.PrivilegedMode.ExpiresAt, retry.PrivilegedMode.ExpiresAt))
			require.False(t, apiCapabilityGranted(retry.Capabilities.Grants, viewerCapabilityAdminViewSystem))
			_, err := env.viewerService.ActivatePrivilegedRoles(ctx, connect.NewRequest(&apiv1.ActivatePrivilegedRolesRequest{RoleNames: []string{core.RoleOwner}}))
			require.Equal(t, connect.CodeInvalidArgument, errorCode(err))
			log, err := env.core.ListEventLog(ctx, user.Id, core.EventLogQuery{
				Filter: core.EventLogFilter{EventType: "PrivilegedModeActivatedEvent", ActorID: user.Id},
			})
			require.NoError(t, err)
			require.Len(t, log.Entries, 1)
			var event evtv1.Event
			require.NoError(t, protojson.Unmarshal([]byte(log.Entries[0].PayloadJSON), &event))
			require.Empty(t, event.GetPrivilegedModeActivated().RoleNames)
			require.Len(t, event.GetPrivilegedModeActivated().Assignments, 1)
			require.Equal(t, core.RoleModerator, event.GetPrivilegedModeActivated().Assignments[0].RoleName)
			if kind == authctx.RuntimeCredentialKindCookieSession {
				session, err := env.core.ValidateCookieCredential(ctx, handle)
				require.NoError(t, err)
				require.Empty(t, session.PrivilegedRoles)
				require.Equal(t, readmodel.ServerSelection(core.RoleModerator), core.CookiePrivilegedSelection(session))
			} else {
				session, err := env.core.ValidatePublicBearerCredential(ctx, handle)
				require.NoError(t, err)
				require.Equal(t, readmodel.ServerSelection(core.RoleModerator), session.PrivilegedSelection)
			}
		})
	}
}

func TestViewerCanEndShieldModeAfterLastProtectedRoleIsRevoked(t *testing.T) {
	env := newConnectAPITestEnv(t)
	user, err := env.core.CreateUser(env.ctx, core.SystemActorID, "shield-moderator", "Moderator", "password")
	require.NoError(t, err)
	require.NoError(t, env.core.AssignServerRole(env.ctx, core.SystemActorID, user.Id, core.RoleModerator))
	tokens, err := env.core.CreateBearerSessionWithSource(env.ctx, user.Id, "password_login")
	require.NoError(t, err)
	request := func() context.Context {
		validated, err := env.core.ValidatePublicBearerCredential(env.ctx, tokens.AccessToken)
		require.NoError(t, err)
		return authctx.WithCredential(withCaller(env.ctx, user), authctx.RuntimeCredential{UserID: user.Id, Handle: tokens.AccessToken, Kind: authctx.RuntimeCredentialKindBearerToken, PrivilegedModeExpiresAt: validated.PrivilegedModeExpiresAt, PrivilegedSelection: validated.PrivilegedSelection})
	}
	active, err := env.viewerService.ActivatePrivilegedRoles(request(), connect.NewRequest(&apiv1.ActivatePrivilegedRolesRequest{RoleNames: []string{core.RoleModerator}}))
	require.NoError(t, err)
	require.NoError(t, env.core.RevokeServerRole(env.ctx, core.SystemActorID, user.Id, core.RoleModerator))
	retry := func(want connect.Code) {
		t.Helper()
		_, err := env.viewerService.ActivatePrivilegedRoles(request(), connect.NewRequest(&apiv1.ActivatePrivilegedRolesRequest{RoleNames: []string{core.RoleModerator}}))
		require.Equal(t, want, errorCode(err))
		credential, ok := authctx.CredentialForContext(request())
		require.True(t, ok)
		require.Equal(t, readmodel.ServerSelection(core.RoleModerator), credential.PrivilegedSelection)
		require.True(t, credential.PrivilegedModeExpiresAt.Equal(active.Msg.PrivilegedMode.ExpiresAt.AsTime()))
		allowed, err := env.core.HasServerPermission(request(), user.Id, core.PermRoomMemberRemove)
		require.NoError(t, err)
		require.False(t, allowed)
	}
	retry(connect.CodeFailedPrecondition)
	viewer, err := env.viewerService.GetViewer(request(), connect.NewRequest(&apiv1.GetViewerRequest{}))
	require.NoError(t, err)
	state := viewer.Msg.PrivilegedMode
	require.False(t, state.Available)
	require.True(t, state.Active)
	require.True(t, proto.Equal(active.Msg.PrivilegedMode.ExpiresAt, state.ExpiresAt))
	require.NoError(t, env.core.AssignServerRole(env.ctx, core.SystemActorID, user.Id, core.RoleAdmin))
	retry(connect.CodePermissionDenied)
	require.NoError(t, env.core.RevokeServerRole(env.ctx, core.SystemActorID, user.Id, core.RoleAdmin))
	_, err = env.viewerService.DeactivatePrivilegedMode(request(), connect.NewRequest(&apiv1.DeactivatePrivilegedModeRequest{}))
	require.NoError(t, err)
	require.NoError(t, env.core.AssignServerRole(env.ctx, core.SystemActorID, user.Id, core.RoleModerator))
	viewer, err = env.viewerService.GetViewer(request(), connect.NewRequest(&apiv1.GetViewerRequest{}))
	require.NoError(t, err)
	require.False(t, viewer.Msg.PrivilegedMode.Active)
}

// A preview uses the same server scope as an active selection.
func TestViewerPreviewsCustomProtectedRole(t *testing.T) {
	env := newConnectAPITestEnv(t)
	const helper = "room-helper"
	require.NoError(t, env.core.GrantUserPermission(env.ctx, core.SystemActorID, env.viewer.Id, core.PermRoleManage))
	_, err := env.core.AdminCreateServerRole(env.ctx, env.viewer.Id, core.AdminRoleInput{
		Name: helper, DisplayName: "Room helper", RequiresShieldMode: true,
	})
	require.NoError(t, err)
	user := env.viewer
	require.NoError(t, env.core.AssignServerRole(env.ctx, core.SystemActorID, user.Id, helper))
	require.NoError(t, env.core.GrantServerPermission(env.ctx, core.SystemActorID, helper, core.PermRoleAssign))
	groups, err := env.core.ListRoomGroupsOrdered(env.ctx, core.KindChannel)
	require.NoError(t, err)
	room, err := env.core.CreateRoom(env.ctx, core.SystemActorID, core.KindChannel, groups[0].GetId(), "preview-room", "")
	require.NoError(t, err)
	require.NoError(t, env.core.GrantRoomPermission(env.ctx, core.SystemActorID, room.Id, helper, core.PermRoomMemberRemove))
	handle, _, err := env.core.CreateCookieSession(env.ctx, user.Id, "password_login")
	require.NoError(t, err)
	ctx := authctx.WithCredential(withCaller(env.ctx, user), authctx.RuntimeCredential{
		Kind: authctx.RuntimeCredentialKindCookieSession, UserID: user.Id, Handle: handle,
	})
	viewer, err := env.viewerService.GetViewer(ctx, connect.NewRequest(&apiv1.GetViewerRequest{}))
	require.NoError(t, err)
	preview := viewer.Msg.PrivilegedMode.GetRoleSelection().GetPermissionPreview()
	require.Equal(t, apiv1.PrivilegedPermissionPreview_BASIS_ALL_PROTECTED_ROLES_ACTIVE, preview.GetBasis())
	require.True(t, apiCapabilityGranted(preview.GetGrants(), viewerCapabilityAssignRoles))
	require.False(t, apiCapabilityGranted(viewer.Msg.Capabilities.Grants, viewerCapabilityAssignRoles))
	require.False(t, apiCapabilityGranted(preview.GetGrants(), viewerCapabilityAdminViewSystem))
	require.False(t, apiPermissionGranted(preview.GetViewerPermissions().GetPermissions(), string(core.PermRoomMemberRemove)))
}

func TestViewerServicePrivilegedModeRejectsIneligibleCallers(t *testing.T) {
	env := newConnectAPITestEnv(t)
	credentials, err := env.core.CreateBearerSessionWithSource(env.ctx, env.viewer.Id, "password_login")
	if err != nil {
		t.Fatalf("CreateBearerSessionWithSource: %v", err)
	}
	if err := env.core.GrantUserPermission(env.ctx, core.SystemActorID, env.viewer.Id, core.PermRoleManage); err != nil {
		t.Fatal(err)
	}
	humanContext := withBearerCredential(env.ctx, env.viewer, credentials.AccessToken)
	if _, err := env.viewerService.ActivatePrivilegedMode(humanContext, connect.NewRequest(&apiv1.ActivatePrivilegedModeRequest{})); errorCode(err) != connect.CodeFailedPrecondition {
		t.Fatalf("unentitled activation code = %v, want failed_precondition", errorCode(err))
	}
	validated, err := env.core.ValidatePublicBearerCredential(env.ctx, credentials.AccessToken)
	if err != nil {
		t.Fatalf("ValidatePublicBearerCredential: %v", err)
	}
	if !validated.PrivilegedModeExpiresAt.IsZero() {
		t.Fatalf("unentitled activation wrote deadline %v", validated.PrivilegedModeExpiresAt)
	}

	allowBotCreation(t, env.ctx, env.core, env.viewer.Id)
	bot, err := env.core.CreateBot(env.ctx, env.viewer.Id, "privileged_mode_bot", "Privileged Mode Bot")
	if err != nil {
		t.Fatalf("CreateBot: %v", err)
	}
	botContext := authctx.WithCredential(withCaller(env.ctx, bot.User), authctx.RuntimeCredential{
		Kind:   authctx.RuntimeCredentialKindBotAPIKey,
		UserID: bot.User.Id,
		Handle: bot.APIKey,
	})
	if _, err := env.viewerService.ActivatePrivilegedMode(botContext, connect.NewRequest(&apiv1.ActivatePrivilegedModeRequest{})); errorCode(err) != connect.CodeFailedPrecondition {
		t.Fatalf("bot activation code = %v, want failed_precondition", errorCode(err))
	}
}

func TestViewerServiceGetViewerReturnsSelfScopedState(t *testing.T) {
	env := newConnectAPITestEnv(t)
	ctx := withCaller(env.ctx, env.viewer)

	if _, err := env.viewerService.GetViewer(env.ctx, connect.NewRequest(&apiv1.GetViewerRequest{})); errorCode(err) != connect.CodeUnauthenticated {
		t.Fatalf("unauthenticated GetViewer code = %v, want unauthenticated", errorCode(err))
	}
	if err := env.core.AddVerifiedEmailDirect(env.ctx, env.viewer.Id, "viewer-connect@example.com"); err != nil {
		t.Fatalf("AddVerifiedEmailDirect: %v", err)
	}
	tz := "Europe/Berlin"
	tf := evtv1.TimeFormat_TIME_FORMAT_24H
	if _, err := env.core.UpdateUserSettings(env.ctx, env.viewer.Id, core.UserSettingsInput{
		Timezone:   &tz,
		TimeFormat: &tf,
	}); err != nil {
		t.Fatalf("UpdateUserSettings: %v", err)
	}
	offlineResp, err := env.viewerService.GetViewer(ctx, connect.NewRequest(&apiv1.GetViewerRequest{}))
	if err != nil {
		t.Fatalf("GetViewer offline presence: %v", err)
	}
	if offlineResp.Msg.GetUser().GetProfile().GetPresenceStatus() != apiv1.PresenceStatus_PRESENCE_STATUS_OFFLINE {
		t.Fatalf("initial viewer presence = %v, want OFFLINE", offlineResp.Msg.GetUser().GetProfile().GetPresenceStatus())
	}

	if err := env.core.SetPresence(env.ctx, env.viewer.Id, core.PresenceStatusAway); err != nil {
		t.Fatalf("SetPresence: %v", err)
	}
	if err := env.core.GrantServerPermission(env.ctx, core.SystemActorID, core.RoleEveryone, core.PermRoleAssign); err != nil {
		t.Fatalf("GrantServerPermission role.assign: %v", err)
	}

	resp, err := env.viewerService.GetViewer(ctx, connect.NewRequest(&apiv1.GetViewerRequest{}))
	if err != nil {
		t.Fatalf("GetViewer: %v", err)
	}
	user := resp.Msg.GetUser()
	profile := user.GetProfile()
	if profile.GetId() != env.viewer.Id || profile.GetLogin() != env.viewer.Login || profile.GetDisplayName() != env.viewer.DisplayName {
		t.Fatalf("viewer user = %+v, want id/login/display name from fixture", user)
	}
	if !user.GetHasVerifiedEmail() {
		t.Fatal("HasVerifiedEmail = false, want true")
	}
	if !user.GetHasPassword() {
		t.Fatal("HasPassword = false, want true")
	}
	if profile.GetPresenceStatus() != apiv1.PresenceStatus_PRESENCE_STATUS_AWAY {
		t.Fatalf("PresenceStatus = %v, want AWAY", profile.GetPresenceStatus())
	}
	if settings := user.GetSettings(); settings.GetTimezone() != tz || settings.GetTimeFormat() != apiv1.TimeFormat_TIME_FORMAT_24_HOUR {
		t.Fatalf("settings = %+v, want timezone %q and 24-hour format", settings, tz)
	}
	if user.GetSettings().ShareTimezone == nil || user.GetSettings().GetShareTimezone() {
		t.Fatalf("share_timezone = %v, want explicit false capability", user.GetSettings().ShareTimezone)
	}
	if profile.GetTimezone() != "" {
		t.Fatalf("private profile timezone = %q, want empty", profile.GetTimezone())
	}
	if caps := resp.Msg.GetCapabilities(); !apiCapabilityGranted(caps.GetGrants(), viewerCapabilityAssignRoles) || apiCapabilityGranted(caps.GetGrants(), viewerCapabilityAdminManageUsers) {
		t.Fatalf("viewer capabilities = %+v, want role.assign true and account management false", caps.GetGrants())
	}
	if apiCapabilityGranted(resp.Msg.GetCapabilities().GetGrants(), viewerCapabilityAdminViewSystem) {
		t.Fatalf("viewer system capability = true for regular viewer, want false")
	}
	if resp.Msg.GetViewerPermissions() == nil {
		t.Fatal("ViewerPermissions = nil")
	}
	if got, want := len(resp.Msg.GetViewerPermissions().GetPermissions()), len(core.AllPermissions()); got != want {
		t.Fatalf("viewer permissions len = %d, want %d", got, want)
	}
	if apiPermissionGrantPresent(resp.Msg.GetViewerPermissions().GetPermissions(), viewerCapabilityAdminViewSystem) {
		t.Fatalf("%s should be exposed only as an owner-only capability, not as a permission grant", viewerCapabilityAdminViewSystem)
	}
	if resp.Msg.GetViewerState() == nil {
		t.Fatal("ViewerState = nil")
	}

	owner, err := env.core.CreateUser(env.ctx, core.SystemActorID, "viewer-owner", "Viewer Owner", "password")
	if err != nil {
		t.Fatalf("CreateUser owner: %v", err)
	}
	if err := env.core.AssignOwnerRole(env.ctx, owner.Id); err != nil {
		t.Fatalf("AssignOwnerRole: %v", err)
	}
	ownerResp, err := env.viewerService.GetViewer(withCaller(env.ctx, owner), connect.NewRequest(&apiv1.GetViewerRequest{}))
	if err != nil {
		t.Fatalf("GetViewer owner: %v", err)
	}
	if !apiCapabilityGranted(ownerResp.Msg.GetCapabilities().GetGrants(), viewerCapabilityAdminViewSystem) {
		t.Fatalf("owner system capability = false, want true")
	}
	if apiPermissionGrantPresent(ownerResp.Msg.GetViewerPermissions().GetPermissions(), viewerCapabilityAdminViewSystem) {
		t.Fatalf("%s should not be exposed as a permission grant for owners", viewerCapabilityAdminViewSystem)
	}
}

func TestMyAccountServiceUpdatesSelfProfileAndSettings(t *testing.T) {
	env := newConnectAPITestEnv(t)
	ctx := withCaller(env.ctx, env.viewer)

	if _, err := env.users.UpdateUserProfile(env.ctx, connect.NewRequest(&apiv1.UpdateUserProfileRequest{
		UserId:      env.viewer.Id,
		DisplayName: new("No Auth"),
	})); errorCode(err) != connect.CodeUnauthenticated {
		t.Fatalf("unauthenticated UpdateUserProfile code = %v, want unauthenticated", errorCode(err))
	}
	if _, err := env.users.UpdateUserProfile(ctx, connect.NewRequest(&apiv1.UpdateUserProfileRequest{UserId: env.viewer.Id})); errorCode(err) != connect.CodeInvalidArgument {
		t.Fatalf("empty UpdateUserProfile code = %v, want invalid_argument", errorCode(err))
	}

	profileResp, err := env.users.UpdateUserProfile(ctx, connect.NewRequest(&apiv1.UpdateUserProfileRequest{
		UserId:      env.viewer.Id,
		DisplayName: new("Connect Profile"),
		Login:       new("connect-profile"),
		Bio:         new("Connect profile bio"),
	}))
	if err != nil {
		t.Fatalf("UpdateUserProfile: %v", err)
	}
	if user := profileResp.Msg.GetUser(); user.GetId() != env.viewer.Id || user.GetDisplayName() != "Connect Profile" || user.GetLogin() != "connect-profile" || user.GetBio() != "Connect profile bio" {
		t.Fatalf("updated profile = %+v, want renamed viewer", user)
	}
	firstLoginChange, err := env.core.GetLastLoginChange(env.ctx, env.viewer.Id)
	if err != nil {
		t.Fatalf("GetLastLoginChange: %v", err)
	}
	if firstLoginChange.IsZero() {
		t.Fatal("first profile login change did not start the cooldown")
	}
	if _, err := env.users.UpdateUserProfile(ctx, connect.NewRequest(&apiv1.UpdateUserProfileRequest{
		UserId: env.viewer.Id,
		Login:  new("connect-profile-blocked"),
	})); errorCode(err) != connect.CodeFailedPrecondition {
		t.Fatalf("UpdateUserProfile during cooldown code = %v, want failed precondition (err=%v)", errorCode(err), err)
	}
	if err := env.core.GrantUserPermission(env.ctx, core.SystemActorID, env.viewer.Id, core.PermUserManageAccounts); err != nil {
		t.Fatalf("GrantUserPermission user.manage-accounts: %v", err)
	}
	bypassResp, err := env.users.UpdateUserProfile(ctx, connect.NewRequest(&apiv1.UpdateUserProfileRequest{
		UserId: env.viewer.Id,
		Login:  new("connect-profile-bypass"),
	}))
	if err != nil {
		t.Fatalf("UpdateUserProfile with own cooldown bypass: %v", err)
	}
	if got := bypassResp.Msg.GetUser().GetLogin(); got != "connect-profile-bypass" {
		t.Fatalf("bypassed profile login = %q, want connect-profile-bypass", got)
	}
	bypassLoginChange, err := env.core.GetLastLoginChange(env.ctx, env.viewer.Id)
	if err != nil {
		t.Fatalf("GetLastLoginChange after bypass: %v", err)
	}
	if !bypassLoginChange.Equal(firstLoginChange) {
		t.Fatalf("bypassed profile update advanced cooldown timestamp: was %v, now %v", firstLoginChange, bypassLoginChange)
	}

	tz := "Europe/Berlin"
	settingsResp, err := env.account.UpdateSettings(ctx, connect.NewRequest(&apiv1.UpdateSettingsRequest{
		Timezone:   &tz,
		TimeFormat: apiv1.TimeFormat_TIME_FORMAT_24_HOUR.Enum(),
	}))
	if err != nil {
		t.Fatalf("UpdateSettings: %v", err)
	}
	if settings := settingsResp.Msg.GetSettings(); settings.GetTimezone() != tz || settings.GetTimeFormat() != apiv1.TimeFormat_TIME_FORMAT_24_HOUR || settings.GetShareTimezone() {
		t.Fatalf("settings = %+v, want timezone %q and 24-hour format", settings, tz)
	}
	usersResp, err := env.users.BatchGetUsers(ctx, connect.NewRequest(&apiv1.BatchGetUsersRequest{UserIds: []string{env.viewer.Id}}))
	if err != nil {
		t.Fatalf("BatchGetUsers: %v", err)
	}
	if users := usersResp.Msg.GetUsers(); len(users) != 1 || users[0].GetUser().GetBio() != "Connect profile bio" || users[0].GetUser().GetTimezone() != "" {
		t.Fatalf("public user = %+v, want bio and private timezone", users)
	}

	share := true
	sharedResp, err := env.account.UpdateSettings(ctx, connect.NewRequest(&apiv1.UpdateSettingsRequest{ShareTimezone: &share}))
	if err != nil {
		t.Fatalf("UpdateSettings share timezone: %v", err)
	}
	if !sharedResp.Msg.GetSettings().GetShareTimezone() {
		t.Fatal("share_timezone = false, want true")
	}
	usersResp, err = env.users.BatchGetUsers(ctx, connect.NewRequest(&apiv1.BatchGetUsersRequest{UserIds: []string{env.viewer.Id}}))
	if err != nil {
		t.Fatalf("BatchGetUsers shared timezone: %v", err)
	}
	if got := usersResp.Msg.GetUsers()[0].GetUser().GetTimezone(); got != tz {
		t.Fatalf("public timezone = %q, want %q", got, tz)
	}

	clear := ""
	clearResp, err := env.account.UpdateSettings(ctx, connect.NewRequest(&apiv1.UpdateSettingsRequest{
		Timezone: &clear,
	}))
	if err != nil {
		t.Fatalf("UpdateSettings clear timezone: %v", err)
	}
	if settings := clearResp.Msg.GetSettings(); settings.Timezone == nil || settings.GetTimezone() != "" {
		t.Fatalf("cleared timezone must preserve the explicit browser default: %+v", settings)
	}
}

func TestMyAccountServiceRejectsPasswordChangesWhenDirectLoginDisabled(t *testing.T) {
	env := newConnectAPITestEnv(t)
	env.api.config.Auth.DirectLogin = new(false)
	for _, tc := range []struct{ login, password string }{
		{"sso-passwordless", ""},
		{"sso-with-password", "oldpassword123"},
	} {
		user, err := env.core.CreateUser(env.ctx, core.SystemActorID, tc.login, "SSO User", tc.password)
		if err != nil {
			t.Fatal(err)
		}
		// An invalid body must still hit the policy gate before validation.
		_, err = env.account.ChangePassword(withCaller(env.ctx, user), connect.NewRequest(&apiv1.ChangePasswordRequest{}))
		if errorCode(err) != connect.CodePermissionDenied {
			t.Fatalf("ChangePassword code = %v, want permission_denied", errorCode(err))
		}
		hasPassword, err := env.core.HasPassword(env.ctx, user.Id)
		if err != nil || hasPassword != (tc.password != "") {
			t.Fatalf("stored password changed: hasPassword=%v, err=%v", hasPassword, err)
		}
	}
}

func TestSSOOnlyFreshAuthentication(t *testing.T) {
	env := newConnectAPITestEnv(t)
	env.api.config.Auth.DirectLogin = new(false)
	user, err := env.core.CreateUser(env.ctx, core.SystemActorID, "sso-fresh-user", "SSO User", "oldpassword123")
	if err != nil {
		t.Fatal(err)
	}
	freshToken, err := env.core.CreateAuthTokenWithSource(env.ctx, user.Id, "oidc_login")
	if err != nil {
		t.Fatal(err)
	}
	freshCtx := withBearerCredential(env.ctx, user, freshToken)
	caller, err := requireCaller(freshCtx)
	if err != nil {
		t.Fatal(err)
	}
	if err := env.api.requireFreshCredential(freshCtx, caller, ""); err != nil {
		t.Fatalf("fresh SSO credential rejected: %v", err)
	}
	sessionID, _, err := env.core.CreateCookieSession(env.ctx, user.Id, "oidc_login")
	if err != nil {
		t.Fatal(err)
	}
	cookieCtx := authctx.WithCredential(withCaller(env.ctx, user), authctx.RuntimeCredential{
		Kind: authctx.RuntimeCredentialKindCookieSession, UserID: user.Id, Handle: sessionID,
	})
	if err := env.api.requireFreshCredential(cookieCtx, caller, ""); err != nil {
		t.Fatalf("fresh SSO cookie rejected: %v", err)
	}
	delegatedToken, err := env.core.CreateAuthTokenWithSource(env.ctx, user.Id, "oauth_code_exchange")
	if err != nil {
		t.Fatal(err)
	}
	delegatedCtx := withBearerCredential(env.ctx, user, delegatedToken)
	if err := env.api.requireFreshCredentialOrPassword(delegatedCtx, caller, "oldpassword123"); !errors.Is(err, core.ErrFreshAuthRequired) {
		t.Fatalf("password proof on SSO-only server = %v, want fresh auth required", err)
	}
	env.api.config.Auth.DirectLogin = new(true)
	if err := env.api.requireFreshCredentialOrPassword(delegatedCtx, caller, "oldpassword123"); err != nil {
		t.Fatalf("password proof with direct login enabled: %v", err)
	}
}

func TestMyAccountServiceSetsPassword(t *testing.T) {
	env := newConnectAPITestEnv(t)
	passwordless, err := env.core.CreateUser(env.ctx, core.SystemActorID, "connect-passwordless", "Connect Passwordless", "")
	if err != nil {
		t.Fatalf("CreateUser passwordless: %v", err)
	}
	ctx := withCaller(env.ctx, passwordless)
	freshToken, err := env.core.CreateAuthTokenWithSource(env.ctx, passwordless.Id, "test_login")
	if err != nil {
		t.Fatalf("CreateAuthTokenWithSource: %v", err)
	}
	freshCtx := withBearerCredential(env.ctx, passwordless, freshToken)
	oauthToken, err := env.core.CreateAuthTokenWithSource(env.ctx, passwordless.Id, "oauth_code_exchange")
	if err != nil {
		t.Fatalf("CreateAuthTokenWithSource oauth: %v", err)
	}
	oauthCtx := withBearerCredential(env.ctx, passwordless, oauthToken)

	if _, err := env.account.ChangePassword(env.ctx, connect.NewRequest(&apiv1.ChangePasswordRequest{
		Password: "newpassword456",
	})); errorCode(err) != connect.CodeUnauthenticated {
		t.Fatalf("unauthenticated ChangePassword code = %v, want unauthenticated", errorCode(err))
	}
	for _, password := range []string{strings.Repeat("a", 73), strings.Repeat("a", 128), strings.Repeat("😀", 18) + "a", strings.Repeat("😀", 32)} {
		if _, err := env.account.ChangePassword(ctx, connect.NewRequest(&apiv1.ChangePasswordRequest{Password: password})); errorCode(err) != connect.CodeInvalidArgument || !errors.Is(err, core.ErrPasswordTooLong) {
			t.Fatalf("overlength ChangePassword = %v", err)
		}
	}
	if _, err := env.account.ChangePassword(ctx, connect.NewRequest(&apiv1.ChangePasswordRequest{})); errorCode(err) != connect.CodeInvalidArgument {
		t.Fatalf("empty ChangePassword code = %v, want invalid_argument", errorCode(err))
	}
	if _, err := env.account.ChangePassword(ctx, connect.NewRequest(&apiv1.ChangePasswordRequest{
		Password: "short",
	})); errorCode(err) != connect.CodeInvalidArgument {
		t.Fatalf("short ChangePassword code = %v, want invalid_argument", errorCode(err))
	}

	if _, err := env.account.ChangePassword(ctx, connect.NewRequest(&apiv1.ChangePasswordRequest{
		Password: "newpassword456",
	})); errorCode(err) != connect.CodeFailedPrecondition {
		t.Fatalf("ChangePassword without fresh credential code = %v, want failed_precondition", errorCode(err))
	}
	if _, err := env.account.ChangePassword(oauthCtx, connect.NewRequest(&apiv1.ChangePasswordRequest{
		Password: "newpassword456",
	})); errorCode(err) != connect.CodeFailedPrecondition {
		t.Fatalf("ChangePassword with OAuth token code = %v, want failed_precondition", errorCode(err))
	}
	if _, err := env.account.ChangePassword(freshCtx, connect.NewRequest(&apiv1.ChangePasswordRequest{
		Password: "newpassword456",
	})); err != nil {
		t.Fatalf("ChangePassword: %v", err)
	}
	if _, err := env.core.VerifyPassword(env.ctx, passwordless.Login, "newpassword456"); err != nil {
		t.Fatalf("VerifyPassword: %v", err)
	}
	if _, err := env.account.ChangePassword(ctx, connect.NewRequest(&apiv1.ChangePasswordRequest{
		Password: "anotherpassword456",
	})); errorCode(err) != connect.CodeInvalidArgument {
		t.Fatalf("second ChangePassword without current code = %v, want invalid_argument", errorCode(err))
	}
	if _, err := env.account.ChangePassword(ctx, connect.NewRequest(&apiv1.ChangePasswordRequest{
		Password:        "anotherpassword456",
		CurrentPassword: "wrongpassword",
	})); errorCode(err) != connect.CodeInvalidArgument {
		t.Fatalf("second ChangePassword wrong current code = %v, want invalid_argument", errorCode(err))
	}
	if _, err := env.account.ChangePassword(ctx, connect.NewRequest(&apiv1.ChangePasswordRequest{
		Password:        "anotherpassword456",
		CurrentPassword: "newpassword456",
	})); err != nil {
		t.Fatalf("ChangePassword with current: %v", err)
	}
	if _, err := env.core.VerifyPassword(env.ctx, passwordless.Login, "anotherpassword456"); err != nil {
		t.Fatalf("VerifyPassword changed: %v", err)
	}
}

func TestMyAccountServiceManagesVerifiedEmails(t *testing.T) {
	env := newConnectAPITestEnv(t)
	ctx := withCaller(env.ctx, env.viewer)
	mailer := email.NewMockSender(true)
	env.api.emailQueue = mailer

	// The account requests a code through the authenticated API. The address is
	// not verified until the code delivered by the configured sender is confirmed.
	if _, err := env.account.RequestEmailVerification(ctx, connect.NewRequest(&apiv1.RequestEmailVerificationRequest{
		Email: "First@Example.com", ExpectedUserId: env.viewer.Id,
	})); err != nil {
		t.Fatalf("RequestEmailVerification: %v", err)
	}
	message := mailer.LastMessage()
	if message == nil || message.To != "first@example.com" {
		t.Fatalf("verification message = %+v, want normalized recipient", message)
	}
	listed, err := env.account.ListVerifiedEmails(ctx, connect.NewRequest(&apiv1.ListVerifiedEmailsRequest{ExpectedUserId: env.viewer.Id}))
	if err != nil {
		t.Fatalf("ListVerifiedEmails before confirmation: %v", err)
	}
	if emails := listed.Msg.GetVerifiedEmails(); len(emails) != 0 {
		t.Fatalf("emails before confirmation = %+v, want none", emails)
	}
	if _, err := env.account.SetPrimaryEmail(ctx, connect.NewRequest(&apiv1.SetPrimaryEmailRequest{
		Email: "first@example.com", ExpectedUserId: env.viewer.Id,
	})); errorCode(err) != connect.CodeNotFound {
		t.Fatalf("SetPrimaryEmail before confirmation code = %v, want not_found", errorCode(err))
	}
	code := regexp.MustCompile(`\b[0-9]{6}\b`).FindString(message.Body)
	if code == "" {
		t.Fatalf("verification message body has no code: %q", message.Body)
	}
	confirmed, err := env.account.ConfirmEmailVerification(ctx, connect.NewRequest(&apiv1.ConfirmEmailVerificationRequest{
		Email: "first@example.com", Code: code, ExpectedUserId: env.viewer.Id,
	}))
	if err != nil {
		t.Fatalf("ConfirmEmailVerification: %v", err)
	}
	if emails := confirmed.Msg.GetVerifiedEmails(); len(emails) != 1 || !emails[0].GetPrimary() {
		t.Fatalf("confirmed emails = %+v, want one primary address", emails)
	}
	if _, err := env.account.RequestEmailVerification(ctx, connect.NewRequest(&apiv1.RequestEmailVerificationRequest{
		Email: "FIRST@example.com", ExpectedUserId: env.viewer.Id,
	})); errorCode(err) != connect.CodeAlreadyExists {
		t.Fatalf("RequestEmailVerification verified address code = %v, want already_exists", errorCode(err))
	}

	// A second verified address stays secondary until the account selects it.
	if err := env.core.AddVerifiedEmailDirect(ctx, env.viewer.Id, "second@example.com"); err != nil {
		t.Fatalf("AddVerifiedEmailDirect second: %v", err)
	}
	selected, err := env.account.SetPrimaryEmail(ctx, connect.NewRequest(&apiv1.SetPrimaryEmailRequest{
		Email: "second@example.com", ExpectedUserId: env.viewer.Id,
	}))
	if err != nil {
		t.Fatalf("SetPrimaryEmail: %v", err)
	}
	primary := ""
	for _, address := range selected.Msg.GetVerifiedEmails() {
		if address.GetPrimary() {
			primary = address.GetEmail()
		}
	}
	if primary != "second@example.com" {
		t.Fatalf("primary email = %q, want second@example.com", primary)
	}
}

func TestMyAccountServiceBindsVerifiedEmailRequestsToExpectedUser(t *testing.T) {
	env := newConnectAPITestEnv(t)
	ctx := withCaller(env.ctx, env.viewer)
	mailer := email.NewMockSender(true)
	env.api.emailQueue = mailer
	otherUserID := "U-another-account"

	if _, err := env.account.ListVerifiedEmails(ctx, connect.NewRequest(&apiv1.ListVerifiedEmailsRequest{
		ExpectedUserId: otherUserID,
	})); errorCode(err) != connect.CodeFailedPrecondition {
		t.Fatalf("ListVerifiedEmails mismatched account code = %v, want failed_precondition", errorCode(err))
	}

	if _, err := env.account.RequestEmailVerification(ctx, connect.NewRequest(&apiv1.RequestEmailVerificationRequest{
		Email: "bound-request@example.com", ExpectedUserId: otherUserID,
	})); errorCode(err) != connect.CodeFailedPrecondition {
		t.Fatalf("RequestEmailVerification mismatched account code = %v, want failed_precondition", errorCode(err))
	}
	if messages := mailer.Messages(); len(messages) != 0 {
		t.Fatalf("mismatched account sent %d verification messages, want none", len(messages))
	}

	const pendingAddress = "bound-confirmation@example.com"
	code, err := env.core.CreateEmailVerificationCode(ctx, env.viewer.Id, pendingAddress)
	if err != nil {
		t.Fatalf("CreateEmailVerificationCode: %v", err)
	}
	if _, err := env.account.ConfirmEmailVerification(ctx, connect.NewRequest(&apiv1.ConfirmEmailVerificationRequest{
		Email: pendingAddress, Code: code, ExpectedUserId: otherUserID,
	})); errorCode(err) != connect.CodeFailedPrecondition {
		t.Fatalf("ConfirmEmailVerification mismatched account code = %v, want failed_precondition", errorCode(err))
	}
	if _, err := env.account.ConfirmEmailVerification(ctx, connect.NewRequest(&apiv1.ConfirmEmailVerificationRequest{
		Email: pendingAddress, Code: code, ExpectedUserId: env.viewer.Id,
	})); err != nil {
		t.Fatalf("ConfirmEmailVerification after mismatched account: %v", err)
	}

	const secondaryAddress = "bound-primary@example.com"
	if err := env.core.AddVerifiedEmailDirect(ctx, env.viewer.Id, secondaryAddress); err != nil {
		t.Fatalf("AddVerifiedEmailDirect: %v", err)
	}
	if _, err := env.account.SetPrimaryEmail(ctx, connect.NewRequest(&apiv1.SetPrimaryEmailRequest{
		Email: secondaryAddress, ExpectedUserId: otherUserID,
	})); errorCode(err) != connect.CodeFailedPrecondition {
		t.Fatalf("SetPrimaryEmail mismatched account code = %v, want failed_precondition", errorCode(err))
	}
	listed, err := env.account.ListVerifiedEmails(ctx, connect.NewRequest(&apiv1.ListVerifiedEmailsRequest{
		ExpectedUserId: env.viewer.Id,
	}))
	if err != nil {
		t.Fatalf("ListVerifiedEmails: %v", err)
	}
	for _, address := range listed.Msg.GetVerifiedEmails() {
		if address.GetEmail() == secondaryAddress && address.GetPrimary() {
			t.Fatalf("mismatched account selected %q as primary", secondaryAddress)
		}
	}
}

func TestUserServiceAvatarAndMyAccountServiceDeletion(t *testing.T) {
	env := newConnectAPITestEnv(t)
	ctx := withCaller(env.ctx, env.viewer)

	if _, err := env.users.UploadAvatar(env.ctx, connect.NewRequest(&apiv1.UploadAvatarRequest{
		UserId: env.viewer.Id, Image: &apiv1.ImageUpload{Image: connectAPITestPNG()},
	})); errorCode(err) != connect.CodeUnauthenticated {
		t.Fatalf("unauthenticated UploadAvatar code = %v, want unauthenticated", errorCode(err))
	}
	if _, err := env.users.UploadAvatar(ctx, connect.NewRequest(&apiv1.UploadAvatarRequest{UserId: env.viewer.Id})); errorCode(err) != connect.CodeInvalidArgument {
		t.Fatalf("empty UploadAvatar code = %v, want invalid_argument", errorCode(err))
	}
	if _, err := env.users.UploadAvatar(ctx, connect.NewRequest(&apiv1.UploadAvatarRequest{
		Image: &apiv1.ImageUpload{Image: connectAPITestPNG()},
	})); errorCode(err) != connect.CodeInvalidArgument {
		t.Fatalf("missing target UploadAvatar code = %v, want invalid_argument", errorCode(err))
	}
	if _, err := env.users.DeleteAvatar(ctx, connect.NewRequest(&apiv1.DeleteAvatarRequest{})); errorCode(err) != connect.CodeInvalidArgument {
		t.Fatalf("missing target DeleteAvatar code = %v, want invalid_argument", errorCode(err))
	}

	uploadAvatarResp, err := env.users.UploadAvatar(ctx, connect.NewRequest(&apiv1.UploadAvatarRequest{
		UserId: env.viewer.Id,
		Image: &apiv1.ImageUpload{
			Image:       connectAPITestPNG(),
			Filename:    "avatar.png",
			ContentType: "image/png",
		},
	}))
	if err != nil {
		t.Fatalf("UploadAvatar: %v", err)
	}
	if user := uploadAvatarResp.Msg.GetUser(); user.GetId() != env.viewer.Id || user.GetAvatarUrl() == "" {
		t.Fatalf("UploadAvatar user = %+v, want viewer with avatar URL", user)
	}
	// Responses send resized avatars, never the stored image.
	if got := uploadAvatarResp.Msg.GetUser().GetAvatarUrl(); !strings.Contains(got, "/t/") {
		t.Fatalf("UploadAvatar avatar URL = %q, want a transform URL", got)
	}
	batchResp, err := env.users.BatchGetUsers(ctx, connect.NewRequest(&apiv1.BatchGetUsersRequest{UserIds: []string{env.viewer.Id}}))
	if err != nil {
		t.Fatalf("BatchGetUsers: %v", err)
	}
	if len(batchResp.Msg.GetUsers()) != 1 {
		t.Fatalf("BatchGetUsers returned %d users, want 1", len(batchResp.Msg.GetUsers()))
	}
	directoryUser := batchResp.Msg.GetUsers()[0].GetUser()
	if small, large := directoryUser.GetAvatarUrl(), directoryUser.GetAvatarUrlLarge(); !strings.Contains(large, "/t/") || large == small {
		t.Fatalf("BatchGetUsers avatar URLs = %q / %q, want a distinct large transform URL", small, large)
	}
	// The admin member and realtime snapshot users follow the same contract.
	adminMember, err := (&adminUserManagementService{api: env.api}).adminMember(ctx, core.AdminMember{ID: env.viewer.Id})
	if err != nil {
		t.Fatalf("adminMember: %v", err)
	}
	if small, large := adminMember.GetUser().GetAvatarUrl(), adminMember.GetUser().GetAvatarUrlLarge(); !strings.Contains(small, "/t/") || !strings.Contains(large, "/t/") || large == small {
		t.Fatalf("admin member avatar URLs = %q / %q, want two distinct transform URLs", small, large)
	}
	avatarRecord, err := env.core.GetUserAvatar(ctx, env.viewer.Id)
	if err != nil {
		t.Fatalf("GetUserAvatar: %v", err)
	}
	viewerUser, err := env.core.GetUser(ctx, env.viewer.Id)
	if err != nil {
		t.Fatalf("GetUser: %v", err)
	}
	snapshotUser, err := env.api.realtimeSnapshotUser(ctx, &core.HydratedUserContent{User: viewerUser, Avatar: avatarRecord})
	if err != nil {
		t.Fatalf("realtimeSnapshotUser: %v", err)
	}
	if large := snapshotUser.GetAvatarUrlLarge(); !strings.Contains(large, "/t/") || large == snapshotUser.GetAvatarUrl() {
		t.Fatalf("snapshot large avatar URL = %q, want a distinct transform URL", large)
	}

	deleteAvatarResp, err := env.users.DeleteAvatar(ctx, connect.NewRequest(&apiv1.DeleteAvatarRequest{UserId: env.viewer.Id}))
	if err != nil {
		t.Fatalf("DeleteAvatar: %v", err)
	}
	if deleteAvatarResp.Msg.GetUser().GetId() != env.viewer.Id {
		t.Fatalf("DeleteAvatar user id = %q, want %q", deleteAvatarResp.Msg.GetUser().GetId(), env.viewer.Id)
	}
	if deleteAvatarResp.Msg.GetUser().AvatarUrl != nil {
		t.Fatalf("DeleteAvatar avatar URL = %q, want nil", deleteAvatarResp.Msg.GetUser().GetAvatarUrl())
	}
	if _, err := env.users.DeleteAvatar(ctx, connect.NewRequest(&apiv1.DeleteAvatarRequest{UserId: env.viewer.Id})); err != nil {
		t.Fatalf("idempotent DeleteAvatar: %v", err)
	}

	tokenResp, err := env.account.RequestAccountDeletion(ctx, connect.NewRequest(&apiv1.RequestAccountDeletionRequest{}))
	if err != nil {
		t.Fatalf("RequestAccountDeletion: %v", err)
	}
	if tokenResp.Msg.GetConfirmationToken() == "" {
		t.Fatal("confirmation token is empty")
	}
	if _, err := env.account.DeleteMyAccount(ctx, connect.NewRequest(&apiv1.DeleteMyAccountRequest{})); errorCode(err) != connect.CodeInvalidArgument {
		t.Fatalf("empty DeleteMyAccount code = %v, want invalid_argument", errorCode(err))
	}

	deleteResp, err := env.account.DeleteMyAccount(ctx, connect.NewRequest(&apiv1.DeleteMyAccountRequest{
		ConfirmationToken: tokenResp.Msg.GetConfirmationToken(),
	}))
	if err != nil {
		t.Fatalf("DeleteMyAccount: %v", err)
	}
	requireEmptyResponse(t, deleteResp.Msg)
}

func TestAccountDeletionRequiresDeleteSelfPermission(t *testing.T) {
	env := newConnectAPITestEnv(t)
	tokenResp, err := env.account.RequestAccountDeletion(withCaller(env.ctx, env.viewer), connect.NewRequest(&apiv1.RequestAccountDeletionRequest{}))
	if err != nil {
		t.Fatalf("RequestAccountDeletion before deny: %v", err)
	}
	if tokenResp.Msg.GetConfirmationToken() == "" {
		t.Fatal("confirmation token is empty before deny")
	}

	// Revoking user.delete-self must disable the whole self-service flow:
	// new token issuance and redemption of an already-issued token both refuse
	// to act (FDR-018 kill-switch).
	if err := env.core.DenyUserPermission(env.ctx, core.SystemActorID, env.viewer.Id, core.PermUserDeleteSelf); err != nil {
		t.Fatalf("DenyUserPermission user.delete-self: %v", err)
	}

	if _, err := env.account.RequestAccountDeletion(withCaller(env.ctx, env.viewer), connect.NewRequest(&apiv1.RequestAccountDeletionRequest{})); errorCode(err) != connect.CodePermissionDenied {
		t.Fatalf("denied RequestAccountDeletion code = %v, want permission_denied", errorCode(err))
	}
	if _, err := env.account.DeleteMyAccount(withCaller(env.ctx, env.viewer), connect.NewRequest(&apiv1.DeleteMyAccountRequest{
		ConfirmationToken: tokenResp.Msg.GetConfirmationToken(),
	})); errorCode(err) != connect.CodePermissionDenied {
		t.Fatalf("denied DeleteMyAccount code = %v, want permission_denied", errorCode(err))
	}

	if err := env.core.GrantUserPermission(env.ctx, core.SystemActorID, env.viewer.Id, core.PermUserDeleteSelf); err != nil {
		t.Fatalf("GrantUserPermission user.delete-self: %v", err)
	}
	deleteResp, err := env.account.DeleteMyAccount(withCaller(env.ctx, env.viewer), connect.NewRequest(&apiv1.DeleteMyAccountRequest{
		ConfirmationToken: tokenResp.Msg.GetConfirmationToken(),
	}))
	if err != nil {
		t.Fatalf("DeleteMyAccount with restored permission: %v", err)
	}
	requireEmptyResponse(t, deleteResp.Msg)
}

func TestAdminUserServiceManagesOwnUsernameCooldown(t *testing.T) {
	for _, grant := range []string{"admin role", "account management permission"} {
		t.Run(grant, func(t *testing.T) {
			env := newConnectAPITestEnv(t)
			user, err := env.core.CreateUser(env.ctx, core.SystemActorID, "self-manager", "Self Manager", "password")
			if err != nil {
				t.Fatalf("CreateUser: %v", err)
			}
			if _, err := env.core.UpdateUserLogin(env.ctx, user.Id, "self-manager-first"); err != nil {
				t.Fatalf("start cooldown: %v", err)
			}
			before, err := env.core.GetLastLoginChange(env.ctx, user.Id)
			if err != nil || before.IsZero() {
				t.Fatalf("expected active cooldown: %v", err)
			}
			if grant == "admin role" {
				err = env.core.AssignAdminRole(env.ctx, user.Id)
			} else {
				err = env.core.GrantUserPermission(env.ctx, core.SystemActorID, user.Id, core.PermUserManageAccounts)
			}
			if err != nil {
				t.Fatalf("grant account management: %v", err)
			}
			token, err := env.core.CreateAuthTokenWithSource(env.ctx, user.Id, "password_login")
			if err != nil {
				t.Fatalf("CreateAuthTokenWithSource: %v", err)
			}
			ctx := withArmedBearerCredential(env.ctx, user, token)
			resp, err := env.users.UpdateUserProfile(ctx, connect.NewRequest(&apiv1.UpdateUserProfileRequest{
				UserId: user.Id,
				Login:  new("self-manager-second"),
			}))
			if err != nil {
				t.Fatalf("admin self rename during cooldown: %v", err)
			}
			if resp.Msg.GetUser().GetLogin() != "self-manager-second" {
				t.Fatal("admin self rename did not update the login")
			}
			after, err := env.core.GetLastLoginChange(env.ctx, user.Id)
			if err != nil || !after.Equal(before) {
				t.Fatalf("admin self rename must preserve the cooldown: %v", err)
			}
			if _, err := env.adminUsers.ClearUsernameCooldown(ctx, connect.NewRequest(&adminv1.ClearUsernameCooldownRequest{
				UserId: user.Id,
			})); err != nil {
				t.Fatalf("clear own cooldown: %v", err)
			}
			after, err = env.core.GetLastLoginChange(env.ctx, user.Id)
			if err != nil || !after.IsZero() {
				t.Fatalf("own cooldown must be cleared: %v", err)
			}
			if err := env.core.DenyUserPermission(env.ctx, core.SystemActorID, user.Id, core.PermUserManageAccounts); err != nil {
				t.Fatalf("deny account management: %v", err)
			}
			// Without account management, a self rename follows the ordinary
			// self-service cooldown rules again.
			if _, err := env.users.UpdateUserProfile(ctx, connect.NewRequest(&apiv1.UpdateUserProfileRequest{
				UserId: user.Id,
				Login:  new("self-manager-third"),
			})); err != nil {
				t.Fatalf("self rename after permission denial: %v", err)
			}
			if _, err := env.users.UpdateUserProfile(ctx, connect.NewRequest(&apiv1.UpdateUserProfileRequest{
				UserId: user.Id,
				Login:  new("self-manager-denied"),
			})); errorCode(err) != connect.CodeFailedPrecondition {
				t.Fatalf("second self rename after permission denial = %v, want failed_precondition", err)
			}
			if _, err := env.adminUsers.ClearUsernameCooldown(ctx, connect.NewRequest(&adminv1.ClearUsernameCooldownRequest{
				UserId: user.Id,
			})); errorCode(err) != connect.CodePermissionDenied {
				t.Fatalf("self clear after permission denial = %v, want permission_denied", err)
			}
		})
	}
}

func TestAdminUserServiceUpdatesUsersAndClearsCooldown(t *testing.T) {
	env := newConnectAPITestEnv(t)
	target, err := env.core.CreateUser(env.ctx, core.SystemActorID, "admin-user-target", "Admin User Target", "password")
	if err != nil {
		t.Fatalf("CreateUser target: %v", err)
	}
	regular, err := env.core.CreateUser(env.ctx, core.SystemActorID, "admin-user-regular", "Admin User Regular", "password")
	if err != nil {
		t.Fatalf("CreateUser regular: %v", err)
	}

	if _, err := env.users.UpdateUserProfile(env.ctx, connect.NewRequest(&apiv1.UpdateUserProfileRequest{
		UserId:      target.Id,
		DisplayName: new("No Auth"),
	})); errorCode(err) != connect.CodeUnauthenticated {
		t.Fatalf("unauthenticated UpdateUserProfile code = %v, want unauthenticated", errorCode(err))
	}
	if _, err := env.adminUsers.ChangeUserPassword(env.ctx, connect.NewRequest(&adminv1.ChangeUserPasswordRequest{
		UserId:   target.Id,
		Password: "newpassword456",
	})); errorCode(err) != connect.CodeUnauthenticated {
		t.Fatalf("unauthenticated ChangeUserPassword code = %v, want unauthenticated", errorCode(err))
	}
	if _, err := env.adminUsers.DeleteUser(env.ctx, connect.NewRequest(&adminv1.DeleteUserRequest{
		UserId: target.Id,
	})); errorCode(err) != connect.CodeUnauthenticated {
		t.Fatalf("unauthenticated DeleteUser code = %v, want unauthenticated", errorCode(err))
	}
	if _, err := env.users.UpdateUserProfile(withCaller(env.ctx, regular), connect.NewRequest(&apiv1.UpdateUserProfileRequest{
		UserId:      target.Id,
		DisplayName: new("Denied"),
	})); errorCode(err) != connect.CodePermissionDenied {
		t.Fatalf("regular UpdateUserProfile code = %v, want permission_denied", errorCode(err))
	}
	if _, err := env.adminUsers.ChangeUserPassword(withCaller(env.ctx, regular), connect.NewRequest(&adminv1.ChangeUserPasswordRequest{
		UserId:   target.Id,
		Password: "newpassword456",
	})); errorCode(err) != connect.CodePermissionDenied {
		t.Fatalf("regular ChangeUserPassword code = %v, want permission_denied", errorCode(err))
	}
	if _, err := env.adminUsers.DeleteUser(withCaller(env.ctx, regular), connect.NewRequest(&adminv1.DeleteUserRequest{
		UserId: target.Id,
	})); errorCode(err) != connect.CodePermissionDenied {
		t.Fatalf("regular DeleteUser code = %v, want permission_denied", errorCode(err))
	}
	if _, err := env.core.UpdateUserLogin(env.ctx, regular.Id, "admin-user-regular-renamed"); err != nil {
		t.Fatalf("UpdateUserLogin regular: %v", err)
	}
	if _, err := env.users.UpdateUserProfile(withCaller(env.ctx, regular), connect.NewRequest(&apiv1.UpdateUserProfileRequest{
		UserId: regular.Id,
		Login:  new("admin-user-regular-bypass"),
	})); errorCode(err) != connect.CodeFailedPrecondition {
		t.Fatalf("regular self UpdateUserProfile during cooldown code = %v, want failed_precondition", errorCode(err))
	}
	if _, err := env.core.UpdateUserLogin(env.ctx, regular.Id, "admin-user-regular-cooldown"); !errors.Is(err, core.ErrLoginChangeCooldown) {
		t.Fatalf("regular cooldown after rejected self UpdateUserProfile err = %v, want cooldown", err)
	}
	if _, err := env.adminUsers.ClearUsernameCooldown(withCaller(env.ctx, regular), connect.NewRequest(&adminv1.ClearUsernameCooldownRequest{
		UserId: regular.Id,
	})); errorCode(err) != connect.CodePermissionDenied {
		t.Fatalf("regular self ClearUsernameCooldown code = %v, want permission_denied", errorCode(err))
	}
	if _, err := env.core.UpdateUserLogin(env.ctx, regular.Id, "regular-still-cooldown"); !errors.Is(err, core.ErrLoginChangeCooldown) {
		t.Fatalf("regular cooldown after denied self clear err = %v, want cooldown", err)
	}

	roleAssigner, err := env.core.CreateUser(env.ctx, core.SystemActorID, "admin-user-role-assigner", "Admin User Role Assigner", "password")
	if err != nil {
		t.Fatalf("CreateUser role assigner: %v", err)
	}
	if err := env.core.GrantUserPermission(env.ctx, core.SystemActorID, roleAssigner.Id, core.PermRoleAssign); err != nil {
		t.Fatalf("GrantUserPermission role.assign: %v", err)
	}
	if _, err := env.adminUsers.ChangeUserPassword(withCaller(env.ctx, roleAssigner), connect.NewRequest(&adminv1.ChangeUserPasswordRequest{
		UserId:   target.Id,
		Password: "newpassword456",
	})); errorCode(err) != connect.CodePermissionDenied {
		t.Fatalf("role.assign-only ChangeUserPassword code = %v, want permission_denied", errorCode(err))
	}

	accountManager, err := env.core.CreateUser(env.ctx, core.SystemActorID, "admin-user-account-manager", "Admin User Account Manager", "password")
	if err != nil {
		t.Fatalf("CreateUser account manager: %v", err)
	}
	if err := env.core.GrantUserPermission(env.ctx, core.SystemActorID, accountManager.Id, core.PermUserManageAccounts); err != nil {
		t.Fatalf("GrantUserPermission user.manage-accounts: %v", err)
	}
	if _, err := env.adminUsers.GetMember(withCaller(env.ctx, accountManager), connect.NewRequest(&adminv1.GetMemberRequest{
		Target: &adminv1.GetMemberRequest_UserId{UserId: target.Id},
	})); errorCode(err) != connect.CodePermissionDenied {
		t.Fatalf("account manager GetMember code = %v, want permission_denied", errorCode(err))
	}
	accountUpdateResp, err := env.users.UpdateUserProfile(withCaller(env.ctx, accountManager), connect.NewRequest(&apiv1.UpdateUserProfileRequest{
		UserId:      target.Id,
		DisplayName: new("Account Managed Target"),
	}))
	if err != nil {
		t.Fatalf("account manager UpdateUserProfile: %v", err)
	}
	if accountUpdateResp.Msg.GetUser().GetDisplayName() != "Account Managed Target" {
		t.Fatalf("account manager UpdateUserProfile user display name = %q, want Account Managed Target", accountUpdateResp.Msg.GetUser().GetDisplayName())
	}
	if _, err := env.adminUsers.ChangeUserPassword(withCaller(env.ctx, accountManager), connect.NewRequest(&adminv1.ChangeUserPasswordRequest{
		UserId:   target.Id,
		Password: "accountmanagerpass456",
	})); errorCode(err) != connect.CodeFailedPrecondition {
		t.Fatalf("account manager stale ChangeUserPassword code = %v, want failed_precondition", errorCode(err))
	}
	accountManagerToken, err := env.core.CreateAuthTokenWithSource(env.ctx, accountManager.Id, "password_login")
	if err != nil {
		t.Fatalf("CreateAuthTokenWithSource account manager: %v", err)
	}
	accountManagerResp, err := env.adminUsers.ChangeUserPassword(withArmedBearerCredential(env.ctx, accountManager, accountManagerToken), connect.NewRequest(&adminv1.ChangeUserPasswordRequest{
		UserId:   target.Id,
		Password: "accountmanagerpass456",
	}))
	if err != nil {
		t.Fatalf("account manager ChangeUserPassword: %v", err)
	}
	if got := accountManagerResp.Msg.GetMember().GetUser().GetId(); got != target.Id {
		t.Fatalf("account manager password member ID = %q, want %q", got, target.Id)
	}
	if _, err := env.core.VerifyPassword(env.ctx, target.Login, "accountmanagerpass456"); err != nil {
		t.Fatalf("account-manager-set password should verify: %v", err)
	}

	admin, err := env.core.CreateUser(env.ctx, core.SystemActorID, "admin-user-admin", "Admin User Admin", "password")
	if err != nil {
		t.Fatalf("CreateUser admin: %v", err)
	}
	if err := env.core.AssignAdminRole(env.ctx, admin.Id); err != nil {
		t.Fatalf("AssignAdminRole: %v", err)
	}
	adminToken, err := env.core.CreateAuthTokenWithSource(env.ctx, admin.Id, "password_login")
	if err != nil {
		t.Fatalf("CreateAuthTokenWithSource admin: %v", err)
	}
	adminCtx := withArmedBearerCredential(env.ctx, admin, adminToken)

	if _, err := env.users.UpdateUserProfile(adminCtx, connect.NewRequest(&apiv1.UpdateUserProfileRequest{
		UserId: target.Id,
	})); errorCode(err) != connect.CodeInvalidArgument {
		t.Fatalf("empty UpdateUserProfile code = %v, want invalid_argument", errorCode(err))
	}
	for _, password := range []string{strings.Repeat("a", 72), strings.Repeat("😀", 18)} {
		if _, err := env.adminUsers.ChangeUserPassword(adminCtx, connect.NewRequest(&adminv1.ChangeUserPasswordRequest{UserId: target.Id, Password: password})); err != nil {
			t.Fatalf("72-byte ChangeUserPassword = %v", err)
		}
		if err := env.core.VerifyUserPassword(env.ctx, target.Id, password); err != nil {
			t.Fatal(err)
		}
	}
	for _, password := range []string{strings.Repeat("a", 73), strings.Repeat("a", 128), strings.Repeat("😀", 18) + "a", strings.Repeat("😀", 32)} {
		if _, err := env.adminUsers.ChangeUserPassword(adminCtx, connect.NewRequest(&adminv1.ChangeUserPasswordRequest{UserId: target.Id, Password: password})); errorCode(err) != connect.CodeInvalidArgument || !errors.Is(err, core.ErrPasswordTooLong) {
			t.Fatalf("overlength ChangeUserPassword = %v", err)
		}
	}
	if _, err := env.adminUsers.ChangeUserPassword(adminCtx, connect.NewRequest(&adminv1.ChangeUserPasswordRequest{
		UserId: target.Id,
	})); errorCode(err) != connect.CodeInvalidArgument {
		t.Fatalf("empty ChangeUserPassword code = %v, want invalid_argument", errorCode(err))
	}
	if _, err := env.adminUsers.DeleteUser(adminCtx, connect.NewRequest(&adminv1.DeleteUserRequest{})); errorCode(err) != connect.CodeInvalidArgument {
		t.Fatalf("empty DeleteUser code = %v, want invalid_argument", errorCode(err))
	}
	if _, err := env.adminUsers.ChangeUserPassword(adminCtx, connect.NewRequest(&adminv1.ChangeUserPasswordRequest{
		UserId:   target.Id,
		Password: "short",
	})); errorCode(err) != connect.CodeInvalidArgument {
		t.Fatalf("short ChangeUserPassword code = %v, want invalid_argument", errorCode(err))
	}
	if _, err := env.adminUsers.ChangeUserPassword(adminCtx, connect.NewRequest(&adminv1.ChangeUserPasswordRequest{
		UserId:   admin.Id,
		Password: "newpassword456",
	})); errorCode(err) != connect.CodePermissionDenied {
		t.Fatalf("self ChangeUserPassword code = %v, want permission_denied", errorCode(err))
	}
	resp, err := env.users.UpdateUserProfile(adminCtx, connect.NewRequest(&apiv1.UpdateUserProfileRequest{
		UserId:      target.Id,
		DisplayName: new("Managed Target"),
		Login:       new("managed-target"),
	}))
	if err != nil {
		t.Fatalf("UpdateUserProfile: %v", err)
	}
	if user := resp.Msg.GetUser(); user.GetId() != target.Id || user.GetDisplayName() != "Managed Target" || user.GetLogin() != "managed-target" {
		t.Fatalf("updated user = %+v, want managed target", user)
	}
	passwordResp, err := env.adminUsers.ChangeUserPassword(adminCtx, connect.NewRequest(&adminv1.ChangeUserPasswordRequest{
		UserId:   target.Id,
		Password: "adminpassword456",
	}))
	if err != nil {
		t.Fatalf("ChangeUserPassword: %v", err)
	}
	if got := passwordResp.Msg.GetMember().GetUser().GetId(); got != target.Id {
		t.Fatalf("password member ID = %q, want %q", got, target.Id)
	}
	if _, err := env.core.VerifyPassword(env.ctx, "managed-target", "adminpassword456"); err != nil {
		t.Fatalf("admin password should verify: %v", err)
	}

	if _, err := env.core.UpdateUserLogin(env.ctx, target.Id, "target-self-rename"); err != nil {
		t.Fatalf("UpdateUserLogin target: %v", err)
	}
	if _, err := env.core.UpdateUserLogin(env.ctx, target.Id, "target-blocked"); !errors.Is(err, core.ErrLoginChangeCooldown) {
		t.Fatalf("second self rename err = %v, want cooldown", err)
	}
	clearResp, err := env.adminUsers.ClearUsernameCooldown(adminCtx, connect.NewRequest(&adminv1.ClearUsernameCooldownRequest{
		UserId: target.Id,
	}))
	if err != nil {
		t.Fatalf("ClearUsernameCooldown: %v", err)
	}
	requireEmptyResponse(t, clearResp.Msg)
	if _, err := env.core.UpdateUserLogin(env.ctx, target.Id, "target-unblocked"); err != nil {
		t.Fatalf("self rename after cooldown clear: %v", err)
	}
	deleteResp, err := env.adminUsers.DeleteUser(adminCtx, connect.NewRequest(&adminv1.DeleteUserRequest{
		UserId: target.Id,
	}))
	if err != nil {
		t.Fatalf("DeleteUser: %v", err)
	}
	requireEmptyResponse(t, deleteResp.Msg)
	if _, err := env.core.GetUser(env.ctx, target.Id); !errors.Is(err, core.ErrNotFound) {
		t.Fatalf("GetUser after DeleteUser err = %v, want not found", err)
	}
}

func TestAdminUserServiceDeleteUserDoesNotRequireFreshCredential(t *testing.T) {
	env := newConnectAPITestEnv(t)
	target, err := env.core.CreateUser(env.ctx, core.SystemActorID, "stale-delete-target", "Stale Delete Target", "password")
	if err != nil {
		t.Fatalf("CreateUser target: %v", err)
	}
	if err := env.core.AssignAdminRole(env.ctx, env.viewer.Id); err != nil {
		t.Fatalf("AssignAdminRole: %v", err)
	}
	staleToken, err := env.core.CreateAuthTokenWithSource(env.ctx, env.viewer.Id, "unknown")
	if err != nil {
		t.Fatalf("CreateAuthTokenWithSource: %v", err)
	}

	deleteResp, err := env.adminUsers.DeleteUser(
		withArmedBearerCredential(env.ctx, env.viewer, staleToken),
		connect.NewRequest(&adminv1.DeleteUserRequest{UserId: target.Id}),
	)
	if err != nil {
		t.Fatalf("DeleteUser with stale credential: %v", err)
	}
	requireEmptyResponse(t, deleteResp.Msg)
	if _, err := env.core.GetUser(env.ctx, target.Id); !errors.Is(err, core.ErrNotFound) {
		t.Fatalf("GetUser after DeleteUser err = %v, want not found", err)
	}
}

func TestAdminUserServiceDeleteUserPreservesSelfTargetContract(t *testing.T) {
	env := newConnectAPITestEnv(t)

	deleteResp, err := env.adminUsers.DeleteUser(
		withCaller(env.ctx, env.viewer),
		connect.NewRequest(&adminv1.DeleteUserRequest{UserId: env.viewer.Id}),
	)
	if err != nil {
		t.Fatalf("self DeleteUser: %v", err)
	}
	requireEmptyResponse(t, deleteResp.Msg)
	if _, err := env.core.GetUser(env.ctx, env.viewer.Id); !errors.Is(err, core.ErrNotFound) {
		t.Fatalf("GetUser after self DeleteUser err = %v, want not found", err)
	}
}

func TestAdminUserServiceListsAndGetsMembers(t *testing.T) {
	env := newConnectAPITestEnv(t)
	target, err := env.core.CreateUser(env.ctx, core.SystemActorID, "admin-member-target", "Admin Member Target", "password")
	if err != nil {
		t.Fatalf("CreateUser target: %v", err)
	}
	regular, err := env.core.CreateUser(env.ctx, core.SystemActorID, "admin-member-regular", "Admin Member Regular", "password")
	if err != nil {
		t.Fatalf("CreateUser regular: %v", err)
	}
	admin, err := env.core.CreateUser(env.ctx, core.SystemActorID, "admin-member-admin", "Admin Member Admin", "password")
	if err != nil {
		t.Fatalf("CreateUser admin: %v", err)
	}
	if err := env.core.AssignAdminRole(env.ctx, admin.Id); err != nil {
		t.Fatalf("AssignAdminRole: %v", err)
	}
	if err := env.core.AssignServerRole(env.ctx, core.SystemActorID, target.Id, core.RoleModerator); err != nil {
		t.Fatalf("AssignServerRole target: %v", err)
	}
	if err := env.core.AddVerifiedEmailDirect(env.ctx, target.Id, "admin-member-target@example.test"); err != nil {
		t.Fatalf("AddVerifiedEmailDirect target: %v", err)
	}
	if err := env.core.AddVerifiedEmailDirect(env.ctx, target.Id, "admin-member-primary@example.test"); err != nil {
		t.Fatalf("AddVerifiedEmailDirect target primary: %v", err)
	}
	if err := env.core.SetPrimaryVerifiedEmail(env.ctx, target.Id, "admin-member-primary@example.test"); err != nil {
		t.Fatalf("SetPrimaryVerifiedEmail target: %v", err)
	}
	if _, err := env.core.UpdateUserLogin(env.ctx, target.Id, "admin-member-target-renamed"); err != nil {
		t.Fatalf("UpdateUserLogin target: %v", err)
	}

	if _, err := env.adminUsers.ListMembers(env.ctx, connect.NewRequest(&adminv1.ListMembersRequest{})); errorCode(err) != connect.CodeUnauthenticated {
		t.Fatalf("unauthenticated ListMembers code = %v, want unauthenticated", errorCode(err))
	}
	if _, err := env.adminUsers.BatchGetMembers(env.ctx, connect.NewRequest(&adminv1.BatchGetMembersRequest{UserIds: []string{target.Id}})); errorCode(err) != connect.CodeUnauthenticated {
		t.Fatalf("unauthenticated BatchGetMembers code = %v, want unauthenticated", errorCode(err))
	}

	regularCtx := withCaller(env.ctx, regular)
	if _, err := env.adminUsers.ListMembers(regularCtx, connect.NewRequest(&adminv1.ListMembersRequest{
		Search: "target",
		Page:   &apiv1.PageRequest{Limit: 10},
	})); errorCode(err) != connect.CodePermissionDenied {
		t.Fatalf("regular ListMembers code = %v, want permission denied", errorCode(err))
	}
	if _, err := env.adminUsers.GetMember(regularCtx, connect.NewRequest(&adminv1.GetMemberRequest{
		Target: &adminv1.GetMemberRequest_UserId{UserId: target.Id},
	})); errorCode(err) != connect.CodePermissionDenied {
		t.Fatalf("regular GetMember code = %v, want permission denied", errorCode(err))
	}
	if _, err := env.adminUsers.BatchGetMembers(regularCtx, connect.NewRequest(&adminv1.BatchGetMembersRequest{UserIds: []string{target.Id}})); errorCode(err) != connect.CodePermissionDenied {
		t.Fatalf("regular BatchGetMembers code = %v, want permission denied", errorCode(err))
	}

	adminCtx := withCaller(env.ctx, admin)
	batchResp, err := env.adminUsers.BatchGetMembers(adminCtx, connect.NewRequest(&adminv1.BatchGetMembersRequest{
		UserIds: []string{target.Id, "missing-user", regular.Id, target.Id},
	}))
	if err != nil {
		t.Fatalf("BatchGetMembers admin: %v", err)
	}
	if got := batchResp.Msg.GetMembers(); len(got) != 2 || got[0].GetUser().GetId() != target.Id || got[1].GetUser().GetId() != regular.Id {
		t.Fatalf("BatchGetMembers members = %+v, want target,regular", got)
	}
	batchTarget := batchResp.Msg.GetMembers()[0]
	if got := batchTarget.GetRoles(); len(got) != 1 || got[0] != core.RoleModerator {
		t.Fatalf("BatchGetMembers target roles = %v, want explicit moderator only", got)
	}
	if !batchTarget.GetHasVerifiedEmail() || len(batchTarget.GetVerifiedEmails()) != 2 || batchTarget.GetPrimaryVerifiedEmail() != "admin-member-primary@example.test" {
		t.Fatalf("BatchGetMembers emails = has:%v emails:%v primary:%q, want both addresses and selected primary", batchTarget.GetHasVerifiedEmail(), batchTarget.GetVerifiedEmails(), batchTarget.GetPrimaryVerifiedEmail())
	}
	if batchResp.Msg.GetMembers()[1].PrimaryVerifiedEmail != nil {
		t.Fatalf("BatchGetMembers regular primary email = %q, want absent", batchResp.Msg.GetMembers()[1].GetPrimaryVerifiedEmail())
	}
	if batchTarget.GetLastLoginChange() == nil {
		t.Fatal("BatchGetMembers LastLoginChange is nil, want visible cooldown timestamp")
	}
	if len(batchResp.Msg.GetRoles()) == 0 {
		t.Fatal("BatchGetMembers roles are empty")
	}

	listResp, err := env.adminUsers.ListMembers(adminCtx, connect.NewRequest(&adminv1.ListMembersRequest{
		Search: "target",
		Page:   &apiv1.PageRequest{Limit: 10},
	}))
	if err != nil {
		t.Fatalf("ListMembers admin: %v", err)
	}
	if listResp.Msg.GetPage().GetTotalCount() != 1 || len(listResp.Msg.GetUserIds()) != 1 || listResp.Msg.GetUserIds()[0] != target.Id {
		t.Fatalf("ListMembers = %+v, want target ID and total 1", listResp.Msg)
	}

	getResp, err := env.adminUsers.GetMember(adminCtx, connect.NewRequest(&adminv1.GetMemberRequest{
		Target: &adminv1.GetMemberRequest_UserId{UserId: target.Id},
	}))
	if err != nil {
		t.Fatalf("GetMember admin: %v", err)
	}
	member := getResp.Msg.GetMember()
	if member.GetUser().GetId() != target.Id || member.GetUser().GetLogin() != "admin-member-target-renamed" {
		t.Fatalf("GetMember member = %+v, want renamed target", member)
	}
	if !member.GetHasVerifiedEmail() || len(member.GetVerifiedEmails()) != 2 || member.GetPrimaryVerifiedEmail() != "admin-member-primary@example.test" {
		t.Fatalf("GetMember emails = has:%v emails:%v primary:%q, want both addresses and selected primary", member.GetHasVerifiedEmail(), member.GetVerifiedEmails(), member.GetPrimaryVerifiedEmail())
	}
	if member.GetLastLoginChange() == nil {
		t.Fatal("GetMember LastLoginChange is nil, want visible cooldown timestamp")
	}
	if !getResp.Msg.GetViewerCanAssignRoles() || !getResp.Msg.GetViewerCanManageRoles() || !getResp.Msg.GetViewerCanManageUserPermissions() {
		t.Fatalf("GetMember admin capabilities = assign:%v manage:%v perms:%v, want all true", getResp.Msg.GetViewerCanAssignRoles(), getResp.Msg.GetViewerCanManageRoles(), getResp.Msg.GetViewerCanManageUserPermissions())
	}
	if len(getResp.Msg.GetRoles()) == 0 || len(getResp.Msg.GetAvailablePermissions()) == 0 {
		t.Fatalf("GetMember roles/perms empty: roles=%d perms=%d", len(getResp.Msg.GetRoles()), len(getResp.Msg.GetAvailablePermissions()))
	}
	getByLoginResp, err := env.adminUsers.GetMember(adminCtx, connect.NewRequest(&adminv1.GetMemberRequest{
		Target: &adminv1.GetMemberRequest_Login{Login: "admin-member-target-renamed"},
	}))
	if err != nil {
		t.Fatalf("GetMember by login: %v", err)
	}
	if got := getByLoginResp.Msg.GetMember().GetUser().GetId(); got != target.Id {
		t.Fatalf("GetMember by login id = %q, want %q", got, target.Id)
	}
	if _, err := env.adminUsers.GetMember(adminCtx, connect.NewRequest(&adminv1.GetMemberRequest{
		Target: &adminv1.GetMemberRequest_UserId{UserId: "missing-user"},
	})); errorCode(err) != connect.CodeNotFound {
		t.Fatalf("missing GetMember code = %v, want not found", errorCode(err))
	}
}

func TestAdminUserServiceAssignsAndRevokesRoles(t *testing.T) {
	env := newConnectAPITestEnv(t)
	target, err := env.core.CreateUser(env.ctx, core.SystemActorID, "admin-role-target", "Admin Role Target", "password")
	if err != nil {
		t.Fatalf("CreateUser target: %v", err)
	}
	regular, err := env.core.CreateUser(env.ctx, core.SystemActorID, "admin-role-regular", "Admin Role Regular", "password")
	if err != nil {
		t.Fatalf("CreateUser regular: %v", err)
	}
	admin, err := env.core.CreateUser(env.ctx, core.SystemActorID, "admin-role-admin", "Admin Role Admin", "password")
	if err != nil {
		t.Fatalf("CreateUser admin: %v", err)
	}
	if err := env.core.AssignAdminRole(env.ctx, admin.Id); err != nil {
		t.Fatalf("AssignAdminRole: %v", err)
	}
	if err := env.core.AddVerifiedEmailDirect(env.ctx, target.Id, "admin-role-target@example.test"); err != nil {
		t.Fatalf("AddVerifiedEmailDirect target: %v", err)
	}
	adminCtx := withCaller(env.ctx, admin)

	if _, err := env.adminUsers.AssignRole(env.ctx, connect.NewRequest(&adminv1.AssignRoleRequest{
		UserId:   target.Id,
		RoleName: core.RoleModerator,
	})); errorCode(err) != connect.CodeUnauthenticated {
		t.Fatalf("unauthenticated AssignRole code = %v, want unauthenticated", errorCode(err))
	}
	if _, err := env.adminUsers.AssignRole(withCaller(env.ctx, regular), connect.NewRequest(&adminv1.AssignRoleRequest{
		UserId:   target.Id,
		RoleName: core.RoleModerator,
	})); errorCode(err) != connect.CodePermissionDenied {
		t.Fatalf("regular AssignRole code = %v, want permission_denied", errorCode(err))
	}
	if _, err := env.adminUsers.AssignRole(adminCtx, connect.NewRequest(&adminv1.AssignRoleRequest{
		UserId: target.Id,
	})); errorCode(err) != connect.CodeInvalidArgument {
		t.Fatalf("empty role AssignRole code = %v, want invalid_argument", errorCode(err))
	}
	roleAssigner, err := env.core.CreateUser(env.ctx, core.SystemActorID, "admin-role-assigner-only", "Admin Role Assigner Only", "password")
	if err != nil {
		t.Fatalf("CreateUser role assigner: %v", err)
	}
	if err := env.core.GrantUserPermission(env.ctx, core.SystemActorID, roleAssigner.Id, core.PermRoleAssign); err != nil {
		t.Fatalf("GrantUserPermission role.assign: %v", err)
	}
	if err := env.core.GrantUserPermission(env.ctx, core.SystemActorID, roleAssigner.Id, core.PermMessageManage); err != nil {
		t.Fatalf("GrantUserPermission message.manage: %v", err)
	}
	if err := env.core.GrantUserPermission(env.ctx, core.SystemActorID, roleAssigner.Id, core.PermRoomMemberRemove); err != nil {
		t.Fatalf("GrantUserPermission room.remove-member: %v", err)
	}
	if err := env.core.GrantUserPermission(env.ctx, core.SystemActorID, roleAssigner.Id, core.PermMessagePin); err != nil {
		t.Fatalf("GrantUserPermission message.pin: %v", err)
	}
	roleAssignerCtx := withCaller(env.ctx, roleAssigner)
	if _, err := env.adminUsers.GetMember(roleAssignerCtx, connect.NewRequest(&adminv1.GetMemberRequest{
		Target: &adminv1.GetMemberRequest_UserId{UserId: target.Id},
	})); errorCode(err) != connect.CodePermissionDenied {
		t.Fatalf("role.assign-only GetMember code = %v, want permission_denied", errorCode(err))
	}
	roleAssignerResp, err := env.adminUsers.AssignRole(roleAssignerCtx, connect.NewRequest(&adminv1.AssignRoleRequest{
		UserId:   target.Id,
		RoleName: core.RoleModerator,
	}))
	if err != nil {
		t.Fatalf("role.assign-only AssignRole: %v", err)
	}
	if !slices.Contains(roleAssignerResp.Msg.GetMember().GetRoles(), core.RoleModerator) {
		t.Fatalf("role.assign-only AssignRole response = %+v, want assigned moderator", roleAssignerResp.Msg)
	}
	if roleAssignerResp.Msg.GetMember().GetHasVerifiedEmail() || len(roleAssignerResp.Msg.GetMember().GetVerifiedEmails()) != 0 || roleAssignerResp.Msg.GetMember().PrimaryVerifiedEmail != nil {
		t.Fatalf("role.assign-only response exposed verified email metadata: %+v", roleAssignerResp.Msg.GetMember())
	}
	roleAssignerRevokeResp, err := env.adminUsers.RevokeRole(roleAssignerCtx, connect.NewRequest(&adminv1.RevokeRoleRequest{
		UserId:   target.Id,
		RoleName: core.RoleModerator,
	}))
	if err != nil {
		t.Fatalf("role.assign-only RevokeRole: %v", err)
	}
	if slices.Contains(roleAssignerRevokeResp.Msg.GetMember().GetRoles(), core.RoleModerator) {
		t.Fatalf("role.assign-only RevokeRole response = %+v, want revoked moderator", roleAssignerRevokeResp.Msg)
	}
	if _, err := env.adminUsers.AssignRole(roleAssignerCtx, connect.NewRequest(&adminv1.AssignRoleRequest{
		UserId:   target.Id,
		RoleName: core.RoleOwner,
	})); errorCode(err) != connect.CodePermissionDenied {
		t.Fatalf("role.assign-only owner assignment code = %v, want permission_denied", errorCode(err))
	}

	memberDetails, err := env.adminUsers.GetMember(adminCtx, connect.NewRequest(&adminv1.GetMemberRequest{
		Target: &adminv1.GetMemberRequest_UserId{UserId: target.Id},
	}))
	if err != nil {
		t.Fatalf("GetMember assignment limits: %v", err)
	}
	if !memberDetails.Msg.GetRoleAssignmentLimitsEnforced() || !slices.Contains(memberDetails.Msg.GetAssignableRoleNames(), core.RoleModerator) || slices.Contains(memberDetails.Msg.GetAssignableRoleNames(), core.RoleOwner) || slices.Contains(memberDetails.Msg.GetAssignableRoleNames(), core.RoleEveryone) || slices.Contains(memberDetails.Msg.GetRevocableRoleNames(), core.RoleEveryone) {
		t.Fatalf("assignment limits = enforced:%v assignable:%v revocable:%v, want moderator but neither owner nor everyone", memberDetails.Msg.GetRoleAssignmentLimitsEnforced(), memberDetails.Msg.GetAssignableRoleNames(), memberDetails.Msg.GetRevocableRoleNames())
	}

	assignResp, err := env.adminUsers.AssignRole(adminCtx, connect.NewRequest(&adminv1.AssignRoleRequest{
		UserId:   target.Id,
		RoleName: core.RoleModerator,
	}))
	if err != nil {
		t.Fatalf("AssignRole: %v", err)
	}
	if !slices.Contains(assignResp.Msg.GetMember().GetRoles(), core.RoleModerator) {
		t.Fatalf("AssignRole response = %+v, want assigned moderator", assignResp.Msg)
	}
	roles, err := env.core.GetUserRoles(env.ctx, target.Id)
	if err != nil {
		t.Fatalf("GetUserRoles after assign: %v", err)
	}
	if len(roles) != 1 || roles[0] != core.RoleModerator {
		t.Fatalf("roles after assign = %v, want moderator", roles)
	}

	revokeResp, err := env.adminUsers.RevokeRole(adminCtx, connect.NewRequest(&adminv1.RevokeRoleRequest{
		UserId:   target.Id,
		RoleName: core.RoleModerator,
	}))
	if err != nil {
		t.Fatalf("RevokeRole: %v", err)
	}
	if slices.Contains(revokeResp.Msg.GetMember().GetRoles(), core.RoleModerator) {
		t.Fatalf("RevokeRole response = %+v, want revoked moderator", revokeResp.Msg)
	}
	roles, err = env.core.GetUserRoles(env.ctx, target.Id)
	if err != nil {
		t.Fatalf("GetUserRoles after revoke: %v", err)
	}
	if len(roles) != 0 {
		t.Fatalf("roles after revoke = %v, want none", roles)
	}

	if _, err := env.adminUsers.RevokeRole(adminCtx, connect.NewRequest(&adminv1.RevokeRoleRequest{
		UserId:   admin.Id,
		RoleName: core.RoleAdmin,
	})); errorCode(err) != connect.CodeFailedPrecondition {
		t.Fatalf("self admin RevokeRole code = %v, want failed_precondition", errorCode(err))
	}
}

func TestServerServiceGetMotdAndRuntimeConfig(t *testing.T) {
	env := newConnectAPITestEnv(t)
	env.api.config = config.ChattoConfig{
		Auth: config.AuthConfig{DirectRegistration: new(false)},
		Push: config.PushConfig{
			Enabled:         true,
			VAPIDPublicKey:  "test-public-key",
			VAPIDPrivateKey: "test-private-key",
			VAPIDSubject:    "mailto:admin@example.com",
		},
		Video: config.VideoConfig{Enabled: true},
		LiveKit: config.LiveKitConfig{
			Enabled:   true,
			URL:       "wss://livekit.example.test",
			APIKey:    "lk-key",
			APISecret: "lk-secret",
		},
	}
	if err := env.core.ConfigModel().SetServerConfig(env.ctx, core.SystemActorID, &configv1.ServerConfig{
		Motd: "Authenticated MOTD",
	}); err != nil {
		t.Fatalf("SetServerConfig: %v", err)
	}

	if _, err := env.serverState.GetMotd(env.ctx, connect.NewRequest(&apiv1.GetMotdRequest{})); errorCode(err) != connect.CodeUnauthenticated {
		t.Fatalf("unauthenticated GetMotd code = %v, want unauthenticated", errorCode(err))
	}
	if _, err := env.serverState.GetServerProfile(env.ctx, connect.NewRequest(&apiv1.GetServerProfileRequest{})); errorCode(err) != connect.CodeUnauthenticated {
		t.Fatalf("unauthenticated GetServerProfile code = %v, want unauthenticated", errorCode(err))
	}
	if _, err := env.serverState.GetRuntimeConfig(env.ctx, connect.NewRequest(&apiv1.GetRuntimeConfigRequest{})); errorCode(err) != connect.CodeUnauthenticated {
		t.Fatalf("unauthenticated GetRuntimeConfig code = %v, want unauthenticated", errorCode(err))
	}

	motdResp, err := env.serverState.GetMotd(withCaller(env.ctx, env.viewer), connect.NewRequest(&apiv1.GetMotdRequest{}))
	if err != nil {
		t.Fatalf("GetMotd: %v", err)
	}
	if motdResp.Msg.GetMotd() != "Authenticated MOTD" {
		t.Fatalf("MOTD = %q, want Authenticated MOTD", motdResp.Msg.GetMotd())
	}
	profileResp, err := env.serverState.GetServerProfile(withCaller(env.ctx, env.viewer), connect.NewRequest(&apiv1.GetServerProfileRequest{}))
	if err != nil {
		t.Fatalf("GetServerProfile: %v", err)
	}
	if profileResp.Msg.GetProfile().GetName() == "" {
		t.Fatal("GetServerProfile returned an empty server name")
	}

	runtimeResp, err := env.serverState.GetRuntimeConfig(withCaller(env.ctx, env.viewer), connect.NewRequest(&apiv1.GetRuntimeConfigRequest{}))
	if err != nil {
		t.Fatalf("GetRuntimeConfig: %v", err)
	}
	runtime := runtimeResp.Msg.GetRuntime()
	if !runtime.GetPushNotificationsEnabled() || runtime.GetVapidPublicKey() != "test-public-key" {
		t.Fatalf("push fields = enabled %v key %q, want true/test-public-key", runtime.GetPushNotificationsEnabled(), runtime.GetVapidPublicKey())
	}
	if !runtime.GetVideoProcessingEnabled() {
		t.Fatal("VideoProcessingEnabled = false, want true")
	}
	if runtime.GetLivekitUrl() != "wss://livekit.example.test" {
		t.Fatalf("LivekitUrl = %q, want configured URL", runtime.GetLivekitUrl())
	}
	if runtime.GetMaxUploadSize() <= 0 || runtime.GetMaxVideoUploadSize() != runtime.GetMaxUploadSize() {
		t.Fatalf("upload sizes = %d/%d, want equal positive values", runtime.GetMaxUploadSize(), runtime.GetMaxVideoUploadSize())
	}
	if runtime.GetMessageEditWindowSeconds() != int32(core.MessageEditWindow/time.Second) {
		t.Fatalf("MessageEditWindowSeconds = %d, want %d", runtime.GetMessageEditWindowSeconds(), int32(core.MessageEditWindow/time.Second))
	}
}

func TestAdminServerServiceUpdateServerConfig(t *testing.T) {
	env := newConnectAPITestEnv(t)
	ctx := withCaller(env.ctx, env.viewer)

	if _, err := env.serverState.UpdateServerConfig(env.ctx, connect.NewRequest(&adminv1.UpdateServerConfigRequest{
		ServerName: new("Nope"),
	})); errorCode(err) != connect.CodeUnauthenticated {
		t.Fatalf("unauthenticated UpdateServerConfig code = %v, want unauthenticated", errorCode(err))
	}
	if _, err := env.serverState.GetServerConfig(env.ctx, connect.NewRequest(&adminv1.GetServerConfigRequest{})); errorCode(err) != connect.CodeUnauthenticated {
		t.Fatalf("unauthenticated GetServerConfig code = %v, want unauthenticated", errorCode(err))
	}

	if _, err := env.serverState.UpdateServerConfig(ctx, connect.NewRequest(&adminv1.UpdateServerConfigRequest{
		ServerName: new("Nope"),
	})); errorCode(err) != connect.CodePermissionDenied {
		t.Fatalf("UpdateServerConfig without permission code = %v, want permission denied", errorCode(err))
	}
	if _, err := env.serverState.GetServerConfig(ctx, connect.NewRequest(&adminv1.GetServerConfigRequest{})); errorCode(err) != connect.CodePermissionDenied {
		t.Fatalf("GetServerConfig without permission code = %v, want permission denied", errorCode(err))
	}

	if err := env.core.GrantServerPermission(env.ctx, core.SystemActorID, core.RoleEveryone, core.PermServerManage); err != nil {
		t.Fatalf("GrantServerPermission manage server: %v", err)
	}

	initialResp, err := env.serverState.GetServerConfig(ctx, connect.NewRequest(&adminv1.GetServerConfigRequest{}))
	if err != nil {
		t.Fatalf("GetServerConfig: %v", err)
	}
	if initialResp.Msg.GetConfig().GetServerName() != "" || initialResp.Msg.GetPublicProfile().GetName() != "Chatto" {
		t.Fatalf("initial server config response = %+v", initialResp.Msg)
	}

	resp, err := env.serverState.UpdateServerConfig(ctx, connect.NewRequest(&adminv1.UpdateServerConfigRequest{
		ServerName:     new("Connect Settings"),
		Description:    new("Description from Connect"),
		Motd:           new("MOTD from Connect"),
		WelcomeMessage: new("Welcome from Connect"),
	}))
	if err != nil {
		t.Fatalf("UpdateServerConfig: %v", err)
	}
	publicProfile := resp.Msg.GetPublicProfile()
	if publicProfile.GetName() != "Connect Settings" ||
		publicProfile.GetDescription() != "Description from Connect" ||
		publicProfile.GetWelcomeMessage() != "Welcome from Connect" {
		t.Fatalf("updated public profile = %+v", publicProfile)
	}
	if resp.Msg.GetConfig().GetServerName() != "Connect Settings" ||
		resp.Msg.GetConfig().GetDescription() != "Description from Connect" ||
		resp.Msg.GetConfig().GetMotd() != "MOTD from Connect" ||
		resp.Msg.GetConfig().GetWelcomeMessage() != "Welcome from Connect" {
		t.Fatalf("updated config response = %+v", resp.Msg.GetConfig())
	}

	cfg := env.core.ConfigModel().GetServerConfig()
	if cfg.GetServerName() != "Connect Settings" ||
		cfg.GetDescription() != "Description from Connect" ||
		cfg.GetMotd() != "MOTD from Connect" ||
		cfg.GetWelcomeMessage() != "Welcome from Connect" {
		t.Fatalf("stored config = %+v", cfg)
	}

	if _, err := env.serverState.UpdateServerConfig(ctx, connect.NewRequest(&adminv1.UpdateServerConfigRequest{
		Description: new("Updated description only"),
	})); err != nil {
		t.Fatalf("partial UpdateServerConfig: %v", err)
	}
	cfg = env.core.ConfigModel().GetServerConfig()
	if cfg.GetServerName() != "Connect Settings" || cfg.GetDescription() != "Updated description only" {
		t.Fatalf("partial stored config = %+v", cfg)
	}
	getResp, err := env.serverState.GetServerConfig(ctx, connect.NewRequest(&adminv1.GetServerConfigRequest{}))
	if err != nil {
		t.Fatalf("GetServerConfig after partial update: %v", err)
	}
	if getResp.Msg.GetConfig().GetServerName() != "Connect Settings" ||
		getResp.Msg.GetConfig().GetDescription() != "Updated description only" ||
		getResp.Msg.GetPublicProfile().GetDescription() != "Updated description only" {
		t.Fatalf("partial server config response = %+v", getResp.Msg)
	}
}

func TestAdminServerServiceUpdatesServerBranding(t *testing.T) {
	env := newConnectAPITestEnv(t)
	ctx := withCaller(env.ctx, env.viewer)

	if _, err := env.serverState.UploadServerLogo(env.ctx, connect.NewRequest(&adminv1.UploadServerLogoRequest{
		Image: &apiv1.ImageUpload{Image: connectAPITestPNG()},
	})); errorCode(err) != connect.CodeUnauthenticated {
		t.Fatalf("unauthenticated UploadServerLogo code = %v, want unauthenticated", errorCode(err))
	}
	if _, err := env.serverState.UploadServerLogo(ctx, connect.NewRequest(&adminv1.UploadServerLogoRequest{
		Image: &apiv1.ImageUpload{Image: connectAPITestPNG()},
	})); errorCode(err) != connect.CodePermissionDenied {
		t.Fatalf("UploadServerLogo without permission code = %v, want permission_denied", errorCode(err))
	}

	if err := env.core.GrantServerPermission(env.ctx, core.SystemActorID, core.RoleEveryone, core.PermServerManage); err != nil {
		t.Fatalf("GrantServerPermission manage server: %v", err)
	}

	if _, err := env.serverState.UploadServerLogo(ctx, connect.NewRequest(&adminv1.UploadServerLogoRequest{})); errorCode(err) != connect.CodeInvalidArgument {
		t.Fatalf("empty UploadServerLogo code = %v, want invalid_argument", errorCode(err))
	}
	logoResp, err := env.serverState.UploadServerLogo(ctx, connect.NewRequest(&adminv1.UploadServerLogoRequest{
		Image: &apiv1.ImageUpload{
			Image:       connectAPITestPNG(),
			Filename:    "logo.png",
			ContentType: "image/png",
		},
	}))
	if err != nil {
		t.Fatalf("UploadServerLogo: %v", err)
	}
	if logoResp.Msg.GetPublicProfile().GetLogoUrl() == "" {
		t.Fatalf("UploadServerLogo public profile = %+v, want logo URL", logoResp.Msg.GetPublicProfile())
	}

	deleteLogoResp, err := env.serverState.DeleteServerLogo(ctx, connect.NewRequest(&adminv1.DeleteServerLogoRequest{}))
	if err != nil {
		t.Fatalf("DeleteServerLogo: %v", err)
	}
	if deleteLogoResp.Msg.GetPublicProfile().LogoUrl != nil {
		t.Fatalf("DeleteServerLogo logo URL = %q, want nil", deleteLogoResp.Msg.GetPublicProfile().GetLogoUrl())
	}

	if _, err := env.serverState.UploadServerBanner(ctx, connect.NewRequest(&adminv1.UploadServerBannerRequest{})); errorCode(err) != connect.CodeInvalidArgument {
		t.Fatalf("empty UploadServerBanner code = %v, want invalid_argument", errorCode(err))
	}
	bannerResp, err := env.serverState.UploadServerBanner(ctx, connect.NewRequest(&adminv1.UploadServerBannerRequest{
		Image: &apiv1.ImageUpload{
			Image:       connectAPITestPNG(),
			Filename:    "banner.png",
			ContentType: "image/png",
		},
	}))
	if err != nil {
		t.Fatalf("UploadServerBanner: %v", err)
	}
	if bannerResp.Msg.GetPublicProfile().GetBannerUrl() == "" {
		t.Fatalf("UploadServerBanner public profile = %+v, want banner URL", bannerResp.Msg.GetPublicProfile())
	}

	deleteBannerResp, err := env.serverState.DeleteServerBanner(ctx, connect.NewRequest(&adminv1.DeleteServerBannerRequest{}))
	if err != nil {
		t.Fatalf("DeleteServerBanner: %v", err)
	}
	if deleteBannerResp.Msg.GetPublicProfile().BannerUrl != nil {
		t.Fatalf("DeleteServerBanner banner URL = %q, want nil", deleteBannerResp.Msg.GetPublicProfile().GetBannerUrl())
	}
}

func TestAdminServerServiceSecurityConfig(t *testing.T) {
	env := newConnectAPITestEnv(t)
	ctx := withCaller(env.ctx, env.viewer)

	if _, err := env.serverState.GetServerSecurityConfig(env.ctx, connect.NewRequest(&adminv1.GetServerSecurityConfigRequest{})); errorCode(err) != connect.CodeUnauthenticated {
		t.Fatalf("unauthenticated GetServerSecurityConfig code = %v, want unauthenticated", errorCode(err))
	}
	if _, err := env.serverState.GetServerSecurityConfig(ctx, connect.NewRequest(&adminv1.GetServerSecurityConfigRequest{})); errorCode(err) != connect.CodePermissionDenied {
		t.Fatalf("GetServerSecurityConfig without permission code = %v, want permission denied", errorCode(err))
	}
	if _, err := env.serverState.UpdateBlockedUsernames(ctx, connect.NewRequest(&adminv1.UpdateBlockedUsernamesRequest{
		BlockedUsernames: []string{"root"},
	})); errorCode(err) != connect.CodePermissionDenied {
		t.Fatalf("UpdateBlockedUsernames without permission code = %v, want permission denied", errorCode(err))
	}

	if err := env.core.GrantServerPermission(env.ctx, core.SystemActorID, core.RoleEveryone, core.PermServerManage); err != nil {
		t.Fatalf("GrantServerPermission manage server: %v", err)
	}

	configResp, err := env.serverState.GetServerSecurityConfig(ctx, connect.NewRequest(&adminv1.GetServerSecurityConfigRequest{}))
	if err != nil {
		t.Fatalf("GetServerSecurityConfig: %v", err)
	}
	defaultBlockedUsernames := []string{"root", "admin", "superuser", "op", "operator", "support", "postmaster", "hostmaster", "webmaster", "abuse", "security", "noreply"}
	if !slices.Equal(configResp.Msg.GetBlockedUsernames(), defaultBlockedUsernames) {
		t.Fatalf("default blocked usernames = %q, want %q", configResp.Msg.GetBlockedUsernames(), defaultBlockedUsernames)
	}

	updateResp, err := env.serverState.UpdateBlockedUsernames(ctx, connect.NewRequest(&adminv1.UpdateBlockedUsernamesRequest{
		BlockedUsernames: []string{"root", "Reserved", " admin "},
	}))
	if err != nil {
		t.Fatalf("UpdateBlockedUsernames: %v", err)
	}
	if want := []string{"root", "reserved", "admin"}; !slices.Equal(updateResp.Msg.GetBlockedUsernames(), want) {
		t.Fatalf("updated blocked usernames = %q, want %q", updateResp.Msg.GetBlockedUsernames(), want)
	}
	stored := env.core.ConfigModel().GetEffectiveBlockedUsernames()
	if stored != "root\nreserved\nadmin" {
		t.Fatalf("stored blocked usernames = %q, want root/reserved/admin", stored)
	}

	compatResp, err := env.serverState.UpdateBlockedUsernames(ctx, connect.NewRequest(&adminv1.UpdateBlockedUsernamesRequest{
		BlockedUsernames: []string{"root\nreserved"},
	}))
	if err != nil {
		t.Fatalf("compat UpdateBlockedUsernames: %v", err)
	}
	if want := []string{"root", "reserved"}; !slices.Equal(compatResp.Msg.GetBlockedUsernames(), want) {
		t.Fatalf("compat blocked usernames = %q, want %q", compatResp.Msg.GetBlockedUsernames(), want)
	}

	if _, err := env.serverState.UpdateBlockedUsernames(ctx, connect.NewRequest(&adminv1.UpdateBlockedUsernamesRequest{
		BlockedUsernames: []string{strings.Repeat("u", core.MaxLoginLength+1)},
	})); errorCode(err) != connect.CodeInvalidArgument {
		t.Fatalf("oversized UpdateBlockedUsernames code = %v, want invalid argument", errorCode(err))
	}
}

func TestMyAccountServiceSettingsPatchPresence(t *testing.T) {
	env := newConnectAPITestEnv(t)
	ctx := withCaller(env.ctx, env.viewer)
	_, err := env.account.UpdateSettings(env.ctx, connect.NewRequest(&apiv1.UpdateSettingsRequest{}))
	requireConnectCode(t, err, connect.CodeUnauthenticated)
	_, err = env.account.UpdateSettings(ctx, connect.NewRequest(&apiv1.UpdateSettingsRequest{}))
	requireConnectCode(t, err, connect.CodeInvalidArgument)

	timezone, share := "Europe/Berlin", true
	_, err = env.account.UpdateSettings(ctx, connect.NewRequest(&apiv1.UpdateSettingsRequest{
		Timezone: &timezone, ShareTimezone: &share, TimeFormat: apiv1.TimeFormat_TIME_FORMAT_24_HOUR.Enum(),
	}))
	if err != nil {
		t.Fatal(err)
	}
	share = false
	response, err := env.account.UpdateSettings(ctx, connect.NewRequest(&apiv1.UpdateSettingsRequest{ShareTimezone: &share}))
	if err != nil {
		t.Fatal(err)
	}
	if got := response.Msg.GetSettings(); got.GetShareTimezone() || got.GetTimezone() != timezone || got.GetTimeFormat() != apiv1.TimeFormat_TIME_FORMAT_24_HOUR {
		t.Fatalf("false must be applied and omitted fields preserved: %+v", got)
	}
	clear := ""
	response, err = env.account.UpdateSettings(ctx, connect.NewRequest(&apiv1.UpdateSettingsRequest{
		Timezone: &clear, TimeFormat: apiv1.TimeFormat_TIME_FORMAT_UNSPECIFIED.Enum(),
	}))
	if err != nil {
		t.Fatal(err)
	}
	if got := response.Msg.GetSettings(); got.Timezone == nil || got.GetTimezone() != "" || got.GetTimeFormat() != apiv1.TimeFormat_TIME_FORMAT_AUTO {
		t.Fatalf("explicit defaults must clear overrides: %+v", got)
	}
}

func TestGetUserVerifiedIdentities(t *testing.T) {
	env := newConnectAPITestEnv(t)
	directory := identity.NewMockDirectory()
	env.api.atprotoDirectory = func() identity.Directory { return directory }
	target, err := env.core.CreateUser(env.ctx, core.SystemActorID, "handle-member", "Member", "password")
	require.NoError(t, err)
	ctx := withCaller(env.ctx, env.viewer)
	link := func(providerType, subject string) core.ExternalIdentity {
		id, err := env.core.LinkExternalIdentityAs(ctx, target.Id, providerType, providerType, providerType, subject, target.Id)
		require.NoError(t, err)
		return id
	}
	linked := link("atproto", "did:plc:member")
	link("atproto", "did:plc:missing")
	link("oidc", "did:plc:private")
	directory.Insert(identity.Identity{DID: "did:plc:member", Handle: "alice.example"})
	directory.Insert(identity.Identity{DID: "did:plc:private", Handle: "private.example"})
	read := func(include bool) []*apiv1.VerifiedIdentity {
		response, err := env.users.GetUser(ctx, connect.NewRequest(&apiv1.GetUserRequest{
			Target: &apiv1.GetUserRequest_UserId{UserId: target.Id}, IncludeVerifiedIdentities: include,
		}))
		require.NoError(t, err)
		return response.Msg.VerifiedIdentities
	}
	require.Empty(t, read(false))
	require.Equal(t, []*apiv1.VerifiedIdentity{{Method: "atproto", MethodLabel: "AT Protocol", Value: "alice.example"}}, read(true))
	directory.Insert(identity.Identity{DID: "did:plc:member", Handle: "new.example"})
	require.Equal(t, []*apiv1.VerifiedIdentity{{Method: "atproto", MethodLabel: "AT Protocol", Value: "new.example"}}, read(true))
	require.NoError(t, env.core.DisconnectExternalIdentityAs(ctx, target.Id, target.Id, linked.SubjectHash, core.ExternalIdentitySignInPolicy{PasswordLoginEnabled: true}))
	require.Empty(t, read(true))
}

func TestListExternalIdentitiesAccountLabels(t *testing.T) {
	env := newConnectAPITestEnv(t)
	directory := identity.NewMockDirectory()
	env.api.atprotoDirectory = func() identity.Directory { return directory }
	user, err := env.core.CreateUser(env.ctx, core.SystemActorID, "label-member", "Member", "password")
	require.NoError(t, err)
	ctx := withCaller(env.ctx, user)
	link := func(providerType, subject string) string {
		id, err := env.core.LinkExternalIdentityAs(ctx, user.Id, providerType, providerType, providerType, subject, user.Id)
		require.NoError(t, err)
		return id.SubjectHash
	}
	atproto := link("atproto", "did:plc:member")
	oidc := link("oidc", "did:plc:private")
	directory.Insert(identity.Identity{DID: "did:plc:member", Handle: "alice.example"})
	directory.Insert(identity.Identity{DID: "did:plc:private", Handle: "private.example"})
	read := func() map[string]string {
		list, err := env.account.ListExternalIdentities(ctx, connect.NewRequest(&apiv1.ListExternalIdentitiesRequest{}))
		require.NoError(t, err)
		labels := map[string]string{}
		for _, row := range list.Msg.LinkedIdentities {
			labels[row.SubjectHash] = row.GetAccountLabel()
		}
		return labels
	}
	// Only AT Protocol links resolve a public handle; OIDC subjects stay private.
	require.Equal(t, map[string]string{atproto: "alice.example", oidc: ""}, read())
	directory.Insert(identity.Identity{DID: "did:plc:member", Handle: "new.example"})
	require.Equal(t, map[string]string{atproto: "new.example", oidc: ""}, read())
}

// The verification email uses the language of the request's Accept-Language
// header, which @chatto/client sets from its locale option.
func TestMyAccountServiceVerificationEmailFollowsAcceptLanguage(t *testing.T) {
	env := newConnectAPITestEnv(t)
	ctx := withCaller(env.ctx, env.viewer)
	mailer := email.NewMockSender(true)
	env.api.emailQueue = mailer

	req := connect.NewRequest(&apiv1.RequestEmailVerificationRequest{Email: "polski@example.com", ExpectedUserId: env.viewer.Id})
	req.Header().Set("Accept-Language", "pl-PL")
	if _, err := env.account.RequestEmailVerification(ctx, req); err != nil {
		t.Fatalf("RequestEmailVerification: %v", err)
	}
	if message := mailer.LastMessage(); message == nil || !strings.Contains(message.Subject, "to Twój kod do") {
		t.Fatalf("verification message = %+v, want Polish", message)
	}
}

func TestMyAccountServiceRemoveVerifiedEmail(t *testing.T) {
	env := newConnectAPITestEnv(t)
	user := env.viewer
	require.NoError(t, env.core.AddVerifiedEmailDirect(env.ctx, user.Id, "first@example.com"))
	require.NoError(t, env.core.AddVerifiedEmailDirect(env.ctx, user.Id, "second@example.com"))
	req := connect.NewRequest(&apiv1.RemoveVerifiedEmailRequest{ExpectedUserId: user.Id, Email: "second@example.com"})
	_, err := env.account.RemoveVerifiedEmail(withCaller(env.ctx, user), req)
	require.ErrorIs(t, err, core.ErrFreshAuthRequired)
	handle, _, err := env.core.CreateCookieSession(env.ctx, user.Id, "password_login")
	require.NoError(t, err)
	ctx := authctx.WithCredential(withCaller(env.ctx, user), authctx.RuntimeCredential{
		Kind: authctx.RuntimeCredentialKindCookieSession, UserID: user.Id, Handle: handle,
	})
	req.Msg.ExpectedUserId = "other"
	_, err = env.account.RemoveVerifiedEmail(ctx, req)
	requireConnectCode(t, err, connect.CodeFailedPrecondition)
	req.Msg.ExpectedUserId = user.Id
	res, err := env.account.RemoveVerifiedEmail(ctx, req)
	require.NoError(t, err)
	require.Len(t, res.Msg.VerifiedEmails, 1)
	require.True(t, res.Msg.VerifiedEmails[0].Primary)
	require.Equal(t, "first@example.com", res.Msg.VerifiedEmails[0].Email)
}
