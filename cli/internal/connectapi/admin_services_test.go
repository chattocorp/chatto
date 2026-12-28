package connectapi

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strings"
	"testing"
	"time"

	"connectrpc.com/connect"
	"github.com/chattocorp/chatto/cli/internal/config"
	"github.com/chattocorp/chatto/cli/internal/core"
	"github.com/chattocorp/chatto/cli/internal/core/remoteimage"
	"github.com/chattocorp/chatto/cli/internal/evtstream"
	adminv1 "github.com/chattocorp/chatto/cli/internal/pb/chatto/admin/v1"
	apiv1 "github.com/chattocorp/chatto/cli/internal/pb/chatto/api/v1"
	authv1 "github.com/chattocorp/chatto/cli/internal/pb/chatto/auth/v1"
	configv1 "github.com/chattocorp/chatto/cli/internal/pb/chatto/config/v1"
	evtv1 "github.com/chattocorp/chatto/cli/internal/pb/chatto/core/evt/v1"
	discoveryv1 "github.com/chattocorp/chatto/cli/internal/pb/chatto/discovery/v1"
	"github.com/chattocorp/chatto/cli/internal/pb/chatto/discovery/v1/discoveryv1connect"
	"github.com/chattocorp/chatto/cli/internal/readmodel"
	"github.com/chattocorp/chatto/cli/internal/testutil"
	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/types/known/fieldmaskpb"
	"google.golang.org/protobuf/types/known/timestamppb"
)

func TestServerDiscoveryReadsProjectedAdmissionWithoutNATS(t *testing.T) {
	_, nc := testutil.StartNATS(t)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	// SetupRequired has its own broker reads. Disable setup to isolate discovery's
	// policy hint; authoritative account creation still requires a current policy.
	cfg := config.ChattoConfig{Core: config.CoreConfig{SkipSetupWizard: true, SecretKey: "test-core-secret"}}
	c, err := core.NewChattoCore(ctx, nc, cfg.Core)
	if err != nil {
		t.Fatal(err)
	}
	stop := testutil.StartService(t, "ChattoCore", c.Run, c.WaitForBoot)
	if err := c.ConfigModel().SetServerConfig(ctx, core.SystemActorID, &configv1.ServerConfig{
		RegistrationAdmission: evtv1.RegistrationAdmission_REGISTRATION_ADMISSION_INVITE_ONLY,
	}); err != nil {
		t.Fatal(err)
	}
	// Stop the workers before removing their broker. This test checks that the
	// discovery read uses the retained projection, not worker failure handling.
	stop()
	nc.Close()
	service := &serverDiscoveryService{api: New(c, cfg, "test")}
	response, err := service.GetServer(ctx, connect.NewRequest(&discoveryv1.GetServerRequest{}))
	if err != nil {
		t.Fatalf("discovery requires NATS for projected admission: %v", err)
	}
	if response.Msg.GetLogin().GetAccountCreationPolicy() != apiv1.AccountCreationPolicy_ACCOUNT_CREATION_POLICY_INVITE_ONLY {
		t.Fatal("discovery lost the projected invite-only policy")
	}
}

func TestExternalIdentityAccountCreationReplacesBoundInvitation(t *testing.T) {
	for _, status := range []string{"active", "used", "revoked", "expired"} {
		t.Run(status, func(t *testing.T) {
			env := newConnectAPITestEnv(t)
			if err := env.core.AssignAdminRole(env.ctx, env.viewer.Id); err != nil {
				t.Fatal(err)
			}
			if err := env.core.ConfigModel().SetServerConfig(env.ctx, core.SystemActorID, &configv1.ServerConfig{
				RegistrationAdmission: evtv1.RegistrationAdmission_REGISTRATION_ADMISSION_INVITE_ONLY,
			}); err != nil {
				t.Fatal(err)
			}
			var original core.InvitationState
			var err error
			if status == "expired" {
				// Replay an already expired creation fact without a wall-clock sleep.
				id := core.NewInvitationID()
				event := &evtv1.Event{Id: core.NewEventID(), ActorId: env.viewer.Id, CreatedAt: timestamppb.New(time.Now().Add(-2 * time.Hour)),
					Event: &evtv1.Event_InvitationCreated{InvitationCreated: &evtv1.InvitationCreatedEvent{
						InvitationId: id, ExpiresAt: timestamppb.New(time.Now().Add(-time.Hour)),
					}}}
				if _, err := env.core.EventPublisher.AppendEventually(env.ctx, evtstream.InvitationAggregate(id).SubjectFor(event), event); err != nil {
					t.Fatal(err)
				}
				original, err = env.core.GetInvitation(env.ctx, env.viewer.Id, id)
			} else {
				original, err = env.core.CreateInvitationCode(env.ctx, env.viewer.Id, "")
			}
			if err != nil {
				t.Fatal(err)
			}
			switch status {
			case "used":
				_, err = env.core.CreateSelfServiceUser(env.ctx, core.SystemActorID, "earlier-user", "Earlier User", "password123", "earlier@example.test", original.ID)
			case "revoked":
				_, err = env.core.RevokeInvitation(env.ctx, env.viewer.Id, original.ID)
			}
			if err != nil {
				t.Fatal(err)
			}
			token, err := env.core.CreatePendingExternalIdentityCreateFlow(env.ctx, core.PendingExternalIdentityFlow{
				ProviderID: "oidc-main", ProviderType: config.AuthProviderTypeOpenIDConnect,
				Issuer: "https://id.example", Subject: "replacement-code", InvitationID: original.ID,
			})
			if err != nil {
				t.Fatal(err)
			}
			pending, err := env.externalAuth.GetPendingExternalIdentity(env.ctx, connect.NewRequest(&authv1.GetPendingExternalIdentityRequest{Token: token}))
			if err != nil {
				t.Fatal(err)
			}
			if pending.Msg.GetPending().GetInvitationRequired() != (status != "active") {
				t.Fatal("incorrect invitation-required hint")
			}
			// Explicit invalid input must not fall back to even an active bound code.
			_, err = env.externalAuth.CreateExternalIdentityAccount(env.ctx, connect.NewRequest(&authv1.CreateExternalIdentityAccountRequest{
				Token: token, Login: "replacement-user", InvitationCode: "invalid",
			}))
			requireConnectCode(t, err, connect.CodeInvalidArgument)
			flow, err := env.core.GetPendingExternalIdentityCreateFlow(env.ctx, token)
			if err != nil || flow.InvitationID != original.ID {
				t.Fatalf("failed replacement changed the stored flow: %v", err)
			}
			replacement, err := env.core.CreateInvitationCode(env.ctx, env.viewer.Id, "")
			if err != nil {
				t.Fatal(err)
			}
			_, err = env.externalAuth.CreateExternalIdentityAccount(env.ctx, connect.NewRequest(&authv1.CreateExternalIdentityAccountRequest{
				Token: token, Login: "replacement-user", InvitationCode: env.core.InvitationCode(replacement.ID),
			}))
			if err != nil {
				t.Fatalf("replacement signup: %v", err)
			}
			after, err := env.core.GetInvitation(env.ctx, env.viewer.Id, replacement.ID)
			if err != nil || !after.Used {
				t.Fatalf("replacement not consumed: %v", err)
			}
			old, err := env.core.GetInvitation(env.ctx, env.viewer.Id, original.ID)
			if err != nil || string(core.InvitationStatusAt(old, time.Now())) != status {
				t.Fatalf("original invitation changed: %v", err)
			}
		})
	}
}

func TestServerDiscoveryServiceGetServerPublicMetadata(t *testing.T) {
	autoProvision := true
	api := New(nil, config.ChattoConfig{
		Auth: config.AuthConfig{
			Providers: []config.AuthProviderConfig{
				{ID: "hub provider", Type: config.AuthProviderTypeOpenIDConnect, Label: "Chatto Hub", IssuerURL: "https://id.example", AutoProvision: &autoProvision},
			},
		},
	}, "9.8.7")
	mux := http.NewServeMux()
	for _, handler := range api.Handlers() {
		mux.Handle(handler.ServicePath, handler.Handler)
	}
	ts := httptest.NewServer(mux)
	t.Cleanup(ts.Close)

	client := discoveryv1connect.NewServerDiscoveryServiceClient(ts.Client(), ts.URL)
	resp, err := client.GetServer(context.Background(), connect.NewRequest(&discoveryv1.GetServerRequest{}))
	if err != nil {
		t.Fatalf("GetServer: %v", err)
	}

	msg := resp.Msg
	if msg.GetProfile().GetName() != "Chatto" {
		t.Fatalf("profile name = %q, want Chatto", msg.GetProfile().GetName())
	}
	if msg.GetProfile().GetVersion() != "9.8.7" {
		t.Fatalf("profile version = %q, want 9.8.7", msg.GetProfile().GetVersion())
	}
	if !msg.GetLogin().GetDirectRegistrationEnabled() {
		t.Fatal("DirectRegistrationEnabled = false, want true")
	}
	if msg.GetLogin().DirectLoginEnabled == nil || !msg.GetLogin().GetDirectLoginEnabled() {
		t.Fatal("DirectLoginEnabled is absent or false, want explicit true")
	}
	if msg.GetLogin().GetAccountCreationPolicy() != apiv1.AccountCreationPolicy_ACCOUNT_CREATION_POLICY_OPEN {
		t.Fatalf("AccountCreationPolicy = %v, want OPEN", msg.GetLogin().GetAccountCreationPolicy())
	}
	if len(msg.GetLogin().GetProviders()) != 1 {
		t.Fatalf("providers len = %d, want 1", len(msg.GetLogin().GetProviders()))
	}
	provider := msg.GetLogin().GetProviders()[0]
	if provider.Id != "hub provider" {
		t.Fatalf("provider Id = %q, want hub provider", provider.Id)
	}
	if provider.LoginUrl != "/auth/providers/hub%20provider" {
		t.Fatalf("provider LoginUrl = %q, want escaped provider path", provider.LoginUrl)
	}
	if provider.GetIssuerUrl() != "https://id.example" {
		t.Fatalf("provider IssuerUrl = %q, want https://id.example", provider.GetIssuerUrl())
	}
	if !provider.GetAutoProvision() {
		t.Fatal("provider AutoProvision = false, want true")
	}
}

func TestIsValidInternalRedirectPath(t *testing.T) {
	for _, test := range []struct {
		value string
		valid bool
	}{
		{value: "/chat/-/settings/account", valid: true},
		{value: "//attacker.example", valid: false},
		{value: "/chat\\settings", valid: false},
		{value: "/\t/attacker.example", valid: false},
		{value: "/\r/attacker.example", valid: false},
		{value: "/\n/attacker.example", valid: false},
		{value: "/\x7f/attacker.example", valid: false},
	} {
		if got := isValidInternalRedirectPath(test.value); got != test.valid {
			t.Errorf("isValidInternalRedirectPath(%q) = %v, want %v", test.value, got, test.valid)
		}
	}
}

func TestServerDiscoveryServiceGetServerReportsDisabledDirectLogin(t *testing.T) {
	disabled, enabled := false, true
	api := New(nil, config.ChattoConfig{
		Auth: config.AuthConfig{DirectLogin: &disabled, DirectRegistration: &enabled},
	}, "9.8.7")

	resp, err := (&serverDiscoveryService{api: api}).GetServer(context.Background(), connect.NewRequest(&discoveryv1.GetServerRequest{}))
	if err != nil {
		t.Fatalf("GetServer: %v", err)
	}
	if resp.Msg.GetLogin().DirectLoginEnabled == nil || resp.Msg.GetLogin().GetDirectLoginEnabled() {
		t.Fatal("DirectLoginEnabled is absent or true, want explicit false")
	}
	if resp.Msg.GetLogin().GetDirectRegistrationEnabled() {
		t.Fatal("DirectRegistrationEnabled = true, want false while direct login is disabled")
	}
}

func TestExternalIdentityAccountCreationRechecksCurrentInvitationPolicy(t *testing.T) {
	env := newConnectAPITestEnv(t)
	createToken, err := env.core.CreatePendingExternalIdentityCreateFlow(env.ctx, core.PendingExternalIdentityFlow{
		ProviderID:   "oidc-main",
		ProviderType: config.AuthProviderTypeOpenIDConnect,
		Issuer:       "https://id.example",
		Subject:      "created-while-open",
	})
	if err != nil {
		t.Fatalf("CreatePendingExternalIdentityCreateFlow: %v", err)
	}
	if err := env.core.ConfigModel().SetServerConfig(env.ctx, "test", &configv1.ServerConfig{RegistrationAdmission: evtv1.RegistrationAdmission_REGISTRATION_ADMISSION_INVITE_ONLY}); err != nil {
		t.Fatal(err)
	}
	_, err = env.externalAuth.CreateExternalIdentityAccount(env.ctx, connect.NewRequest(&authv1.CreateExternalIdentityAccountRequest{
		Token: createToken,
		Login: "policy-change",
	}))
	requireConnectCode(t, err, connect.CodeInvalidArgument)
}

func TestExternalIdentityAccountCreationAcceptsCodeAndReportsGate(t *testing.T) {
	env := newConnectAPITestEnv(t)
	if err := env.core.ConfigModel().SetServerConfig(env.ctx, "test", &configv1.ServerConfig{RegistrationAdmission: evtv1.RegistrationAdmission_REGISTRATION_ADMISSION_INVITE_ONLY}); err != nil {
		t.Fatal(err)
	}
	if err := env.core.AssignAdminRole(env.ctx, env.viewer.Id); err != nil {
		t.Fatal(err)
	}
	invitation, err := env.core.CreateInvitationCode(env.ctx, env.viewer.Id, "")
	if err != nil {
		t.Fatal(err)
	}
	token, err := env.core.CreatePendingExternalIdentityCreateFlow(env.ctx, core.PendingExternalIdentityFlow{
		ProviderID: "oidc-main", ProviderType: config.AuthProviderTypeOpenIDConnect,
		Issuer: "https://id.example", Subject: "needs-code",
	})
	if err != nil {
		t.Fatal(err)
	}
	pending, err := env.externalAuth.GetPendingExternalIdentity(env.ctx, connect.NewRequest(&authv1.GetPendingExternalIdentityRequest{Token: token}))
	if err != nil || !pending.Msg.GetPending().GetInvitationRequired() {
		t.Fatalf("missing code gate: %v", err)
	}
	_, err = env.externalAuth.CreateExternalIdentityAccount(env.ctx, connect.NewRequest(&authv1.CreateExternalIdentityAccountRequest{
		Token: token, Login: "with-code", InvitationCode: env.core.InvitationCode(invitation.ID),
	}))
	if err != nil {
		t.Fatal(err)
	}
	state, err := env.core.GetInvitation(env.ctx, env.viewer.Id, invitation.ID)
	if err != nil || !state.Used {
		t.Fatalf("SSO did not consume code: %v", err)
	}
}

func TestOpenExternalIdentityAccountCreationDoesNotRedeemCapturedInvitation(t *testing.T) {
	env := newConnectAPITestEnv(t)
	if err := env.core.AssignAdminRole(env.ctx, env.viewer.Id); err != nil {
		t.Fatalf("AssignAdminRole: %v", err)
	}
	invitation, err := env.core.CreateInvitationCode(env.ctx, env.viewer.Id, "")
	if err != nil {
		t.Fatalf("CreateInvitation: %v", err)
	}
	createToken, err := env.core.CreatePendingExternalIdentityCreateFlow(env.ctx, core.PendingExternalIdentityFlow{
		ProviderID:   "oidc-main",
		ProviderType: config.AuthProviderTypeOpenIDConnect,
		Issuer:       "https://id.example",
		Subject:      "created-while-invited",
		InvitationID: invitation.ID,
	})
	if err != nil {
		t.Fatalf("CreatePendingExternalIdentityCreateFlow: %v", err)
	}
	if err := env.core.ConfigModel().SetServerConfig(env.ctx, "test", &configv1.ServerConfig{}); err != nil {
		t.Fatal(err)
	}
	_, err = env.externalAuth.CreateExternalIdentityAccount(env.ctx, connect.NewRequest(&authv1.CreateExternalIdentityAccountRequest{
		Token: createToken,
		Login: "now-open",
	}))
	if err != nil {
		t.Fatalf("CreateExternalIdentityAccount: %v", err)
	}
	state, err := env.core.GetInvitation(env.ctx, env.viewer.Id, invitation.ID)
	if err != nil {
		t.Fatalf("GetInvitation: %v", err)
	}
	if state.Used {
		t.Fatalf("invitation used = %t, want false", state.Used)
	}
}

func TestExternalIdentityAccountCreationSyncsGroupRoles(t *testing.T) {
	env := newConnectAPITestEnv(t)
	env.api.config.Auth.Providers = []config.AuthProviderConfig{
		{ID: "company", Type: config.AuthProviderTypeOpenIDConnect, Label: "Company", GroupRoles: "chat-mods:moderator"},
	}
	token, err := env.core.CreatePendingExternalIdentityCreateFlow(env.ctx, core.PendingExternalIdentityFlow{
		ProviderID: "company", ProviderType: config.AuthProviderTypeOpenIDConnect, ProviderLabel: "Company",
		Issuer: "https://id.example", Subject: "group-member", Groups: []string{"chat-mods"}, GroupsKnown: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	created, err := env.externalAuth.CreateExternalIdentityAccount(env.ctx, connect.NewRequest(&authv1.CreateExternalIdentityAccountRequest{
		Token: token, Login: "group-member", DisplayName: "Group Member",
	}))
	if err != nil {
		t.Fatalf("CreateExternalIdentityAccount: %v", err)
	}
	roles, err := env.core.GetUserRoles(env.ctx, created.Msg.GetUserId())
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Contains(roles, core.RoleModerator) {
		t.Fatalf("roles = %v, want moderator from group_roles", roles)
	}
}

func TestAccountUnlinkRequiresEnabledSignInMethod(t *testing.T) {
	for _, tc := range []struct {
		name        string
		password    bool
		directLogin bool
		otherIssuer string
		allowed     bool
	}{
		{name: "disabled stored password", password: true},
		{name: "passwordless"},
		{name: "enabled stored password", password: true, directLogin: true, allowed: true},
		{name: "obsolete provider", password: true, otherIssuer: "https://obsolete.example"},
		{name: "configured provider with renamed ID", password: true, otherIssuer: "https://alternate.example", allowed: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			env := newConnectAPITestEnv(t)
			env.api.config.Auth.DirectLogin = &tc.directLogin
			env.api.config.Auth.Providers = []config.AuthProviderConfig{
				{ID: "company", Type: config.AuthProviderTypeOpenIDConnect, IssuerURL: "https://company.example"},
				{ID: "renamed-alternate", Type: config.AuthProviderTypeOpenIDConnect, IssuerURL: "https://alternate.example"},
			}
			password := ""
			if tc.password {
				password = "password123"
			}
			user, err := env.core.CreateUser(env.ctx, core.SystemActorID, "unlink-user", "Unlink User", password)
			if err != nil {
				t.Fatal(err)
			}
			identity, err := env.core.LinkExternalIdentityAs(env.ctx, core.SystemActorID, "company", "oidc", "https://company.example", "subject", user.Id)
			if err != nil {
				t.Fatal(err)
			}
			if tc.otherIssuer != "" {
				if err := env.core.LinkExternalIdentity(env.ctx, "old-alternate", "oidc", tc.otherIssuer, "other", user.Id); err != nil {
					t.Fatal(err)
				}
			}
			token, err := env.core.CreateAuthTokenWithSource(env.ctx, user.Id, "oidc_login")
			if err != nil {
				t.Fatal(err)
			}
			ctx := withBearerCredential(env.ctx, user, token)
			list, err := env.account.ListExternalIdentities(ctx, connect.NewRequest(&apiv1.ListExternalIdentitiesRequest{}))
			if err != nil {
				t.Fatal(err)
			}
			found := false
			for _, row := range list.Msg.LinkedIdentities {
				if row.SubjectHash == identity.SubjectHash {
					found = true
					want := apiv1.DisconnectEligibility_DISCONNECT_ELIGIBILITY_LAST_ENABLED_SIGN_IN_METHOD
					if tc.allowed {
						want = apiv1.DisconnectEligibility_DISCONNECT_ELIGIBILITY_ALLOWED
					}
					if row.GetDisconnectEligibility() != want {
						t.Fatalf("disconnect_eligibility = %v, want %v", row.GetDisconnectEligibility(), want)
					}
				}
			}
			if !found {
				t.Fatal("linked identity missing")
			}
			_, err = env.account.DisconnectExternalIdentity(ctx, connect.NewRequest(&apiv1.DisconnectExternalIdentityRequest{SubjectHash: identity.SubjectHash}))
			if tc.allowed {
				if err != nil {
					t.Fatal(err)
				}
			} else if !errors.Is(err, core.ErrExternalIdentityLastMethod) {
				t.Fatalf("unlink error = %v, want last-method rejection", err)
			}
			remaining, err := env.core.ExternalIdentitiesForUser(env.ctx, user.Id)
			if err != nil {
				t.Fatal(err)
			}
			stillLinked := slices.ContainsFunc(remaining, func(row core.ExternalIdentity) bool { return row.SubjectHash == identity.SubjectHash })
			if stillLinked == tc.allowed {
				t.Fatalf("identity retained = %v, allowed = %v", stillLinked, tc.allowed)
			}
		})
	}
}

func TestExternalIdentityFlowsAndAccountManagement(t *testing.T) {
	env := newConnectAPITestEnv(t)
	env.api.config.Auth.Providers = []config.AuthProviderConfig{
		{ID: "github-main", Type: config.AuthProviderTypeGitHub, Label: "GitHub"},
		{ID: "discord-main", Type: config.AuthProviderTypeDiscord, Label: "Discord"},
		{ID: "gitlab-main", Type: config.AuthProviderTypeGitLab, Label: "GitLab"},
	}

	createToken, err := env.core.CreatePendingExternalIdentityCreateFlow(env.ctx, core.PendingExternalIdentityFlow{
		ProviderID:      "github-main",
		ProviderType:    config.AuthProviderTypeGitHub,
		ProviderLabel:   "GitHub",
		Issuer:          "github-main",
		Subject:         "12345",
		LoginHint:       "sso-user",
		DisplayNameHint: "SSO User",
		AvatarURL:       "https://avatars.example.test/u/12345",
	})
	if err != nil {
		t.Fatalf("CreatePendingExternalIdentityCreateFlow: %v", err)
	}

	pending, err := env.externalAuth.GetPendingExternalIdentity(env.ctx, connect.NewRequest(&authv1.GetPendingExternalIdentityRequest{
		Token: createToken,
	}))
	if err != nil {
		t.Fatalf("GetPendingExternalIdentity: %v", err)
	}
	if pending.Msg.Pending.GetKind() != authv1.ExternalIdentityFlowKind_EXTERNAL_IDENTITY_FLOW_KIND_CREATE_ACCOUNT || pending.Msg.Pending.GetProviderId() != "github-main" {
		t.Fatalf("pending = %+v", pending.Msg.Pending)
	}
	if got, want := pending.Msg.Pending.GetAvatarUrl(), env.core.RemoteImagePath(remoteimage.PresetAvatar, "https://avatars.example.test/u/12345"); got != want {
		t.Fatalf("pending avatar URL = %q", got)
	}

	created, err := env.externalAuth.CreateExternalIdentityAccount(env.ctx, connect.NewRequest(&authv1.CreateExternalIdentityAccountRequest{
		Token:       createToken,
		Login:       "sso-user",
		DisplayName: "Chosen SSO User",
	}))
	if err != nil {
		t.Fatalf("CreateExternalIdentityAccount: %v", err)
	}
	createdAuthToken := created.Msg.GetToken()
	userID, err := env.core.ValidateAuthToken(env.ctx, createdAuthToken)
	if err != nil {
		t.Fatalf("ValidateAuthToken: %v", err)
	}
	if userID != created.Msg.GetUserId() {
		t.Fatalf("created token user = %q, want %q", userID, created.Msg.GetUserId())
	}
	createdUser, err := env.core.GetUser(env.ctx, created.Msg.GetUserId())
	if err != nil {
		t.Fatalf("GetUser created: %v", err)
	}
	if createdUser.GetDisplayName() != "Chosen SSO User" {
		t.Fatalf("created display name = %q, want Chosen SSO User", createdUser.GetDisplayName())
	}
	if _, err := env.core.GetPendingExternalIdentityFlow(env.ctx, createToken); !errors.Is(err, core.ErrExternalIdentityFlowNotFound) {
		t.Fatalf("pending create flow after confirmation error = %v, want ErrExternalIdentityFlowNotFound", err)
	}

	cookieOnlyToken, err := env.core.CreatePendingExternalIdentityCreateFlow(env.ctx, core.PendingExternalIdentityFlow{
		ProviderID:    "gitlab-main",
		ProviderType:  config.AuthProviderTypeGitLab,
		ProviderLabel: "GitLab",
		Issuer:        "gitlab-main",
		Subject:       "cookie-only-account",
		LoginHint:     "cookie-only-sso-user",
	})
	if err != nil {
		t.Fatalf("CreatePendingExternalIdentityCreateFlow cookie only: %v", err)
	}
	cookieOnlyRequest := connect.NewRequest(&authv1.CreateExternalIdentityAccountRequest{
		Token: cookieOnlyToken,
		Login: "cookie-only-sso-user",
	})
	cookieOnlyRequest.Header().Set(BrowserAuthenticationModeHeader, BrowserAuthenticationModeCookie)
	cookieOnlyCreated, err := env.externalAuth.CreateExternalIdentityAccount(env.ctx, cookieOnlyRequest)
	if err != nil {
		t.Fatalf("CreateExternalIdentityAccount cookie only: %v", err)
	}
	if cookieOnlyCreated.Msg.GetToken() != "" || cookieOnlyCreated.Msg.GetRefreshToken() != "" ||
		cookieOnlyCreated.Msg.GetExpiresIn() != 0 || cookieOnlyCreated.Msg.GetRefreshTokenExpiresIn() != 0 {
		t.Fatalf("cookie-only external identity response contains bearer credentials: %+v", cookieOnlyCreated.Msg)
	}

	fallbackToken, err := env.core.CreatePendingExternalIdentityCreateFlow(env.ctx, core.PendingExternalIdentityFlow{
		ProviderID:      "discord-main",
		ProviderType:    config.AuthProviderTypeDiscord,
		ProviderLabel:   "Discord",
		Issuer:          "discord-main",
		Subject:         "fallback-display-name",
		LoginHint:       "fallback-user",
		DisplayNameHint: strings.Repeat("Provider ", 8),
	})
	if err != nil {
		t.Fatalf("CreatePendingExternalIdentityCreateFlow fallback: %v", err)
	}
	fallbackCreated, err := env.externalAuth.CreateExternalIdentityAccount(env.ctx, connect.NewRequest(&authv1.CreateExternalIdentityAccountRequest{
		Token: fallbackToken,
		Login: "fallback-user",
	}))
	if err != nil {
		t.Fatalf("CreateExternalIdentityAccount fallback: %v", err)
	}
	fallbackUser, err := env.core.GetUser(env.ctx, fallbackCreated.Msg.GetUserId())
	if err != nil {
		t.Fatalf("GetUser fallback: %v", err)
	}
	if fallbackUser.GetDisplayName() != "fallback-user" {
		t.Fatalf("fallback display name = %q, want login", fallbackUser.GetDisplayName())
	}

	createdUserRef := &readmodel.User{Id: created.Msg.GetUserId()}
	createdCtx := withBearerCredential(env.ctx, createdUserRef, createdAuthToken)
	list, err := env.account.ListExternalIdentities(createdCtx, connect.NewRequest(&apiv1.ListExternalIdentitiesRequest{}))
	if err != nil {
		t.Fatalf("ListExternalIdentities: %v", err)
	}
	if len(list.Msg.GetProviders()) != 3 ||
		list.Msg.GetProviders()[0].GetLinkUrl() != "/auth/providers/github-main?intent=link" ||
		!list.Msg.GetProviders()[0].GetLinked() ||
		list.Msg.GetProviders()[0].GetLinkedIdentitySubjectHash() == "" {
		t.Fatalf("providers = %+v", list.Msg.GetProviders())
	}
	if len(list.Msg.GetLinkedIdentities()) != 1 || list.Msg.GetLinkedIdentities()[0].GetProviderId() != "github-main" {
		t.Fatalf("linked identities = %+v", list.Msg.GetLinkedIdentities())
	}
	_, err = env.account.DisconnectExternalIdentity(createdCtx, connect.NewRequest(&apiv1.DisconnectExternalIdentityRequest{
		SubjectHash: list.Msg.GetProviders()[0].GetLinkedIdentitySubjectHash(),
	}))
	requireConnectCode(t, err, connect.CodeFailedPrecondition)

	if _, err := env.account.StartExternalIdentityLink(withCaller(env.ctx, createdUserRef), connect.NewRequest(&apiv1.StartExternalIdentityLinkRequest{
		ProviderId:   "discord-main",
		RedirectPath: "/chat/-/settings/account",
	})); errorCode(err) != connect.CodeFailedPrecondition {
		t.Fatalf("StartExternalIdentityLink without credential code = %v, want failed_precondition", errorCode(err))
	}
	started, err := env.account.StartExternalIdentityLink(createdCtx, connect.NewRequest(&apiv1.StartExternalIdentityLinkRequest{
		ProviderId:   "discord-main",
		RedirectPath: "/chat/-/settings/account",
	}))
	if err != nil {
		t.Fatalf("StartExternalIdentityLink: %v", err)
	}
	startURL, err := url.Parse(started.Msg.GetStartUrl())
	if err != nil {
		t.Fatalf("start url parse: %v", err)
	}
	if startURL.Path != "/auth/providers/discord-main" || startURL.Query().Get("intent") != "link" || startURL.Query().Get("link_start") == "" {
		t.Fatalf("start url = %q", started.Msg.GetStartUrl())
	}
	linkStart, err := env.core.ConsumePendingExternalIdentityLinkStart(env.ctx, startURL.Query().Get("link_start"))
	if err != nil {
		t.Fatalf("ConsumePendingExternalIdentityLinkStart: %v", err)
	}
	if linkStart.BoundUserID != created.Msg.GetUserId() || linkStart.ProviderID != "discord-main" || linkStart.RedirectPath != "/chat/-/settings/account" {
		t.Fatalf("link start = %+v", linkStart)
	}

	linkToken, err := env.core.CreatePendingExternalIdentityLinkFlow(env.ctx, core.PendingExternalIdentityFlow{
		ProviderID:   "discord-main",
		ProviderType: config.AuthProviderTypeDiscord,
		Issuer:       "discord-main",
		Subject:      "abc123",
	}, env.viewer.Id)
	if err != nil {
		t.Fatalf("CreatePendingExternalIdentityLinkFlow: %v", err)
	}
	linked, err := env.externalAuth.ConfirmExternalIdentityLink(env.ctx, connect.NewRequest(&authv1.ConfirmExternalIdentityLinkRequest{
		Token: linkToken,
	}))
	if err != nil {
		t.Fatalf("ConfirmExternalIdentityLink: %v", err)
	}
	if linked.Msg.LinkedIdentity.GetProviderId() != "discord-main" || linked.Msg.LinkedIdentity.GetSubjectHash() == "" {
		t.Fatalf("linked identity = %+v", linked.Msg.LinkedIdentity)
	}
	oauthViewerToken, err := env.core.CreateAuthTokenWithSource(env.ctx, env.viewer.Id, "oauth_code_exchange")
	if err != nil {
		t.Fatalf("CreateAuthTokenWithSource oauth viewer: %v", err)
	}
	oauthCredentialCtx := withBearerCredential(env.ctx, env.viewer, oauthViewerToken)
	_, err = env.account.DisconnectExternalIdentity(oauthCredentialCtx, connect.NewRequest(&apiv1.DisconnectExternalIdentityRequest{
		SubjectHash: linked.Msg.LinkedIdentity.GetSubjectHash(),
	}))
	requireConnectCode(t, err, connect.CodeFailedPrecondition)
	_, err = env.account.DisconnectExternalIdentity(oauthCredentialCtx, connect.NewRequest(&apiv1.DisconnectExternalIdentityRequest{
		SubjectHash:     linked.Msg.LinkedIdentity.GetSubjectHash(),
		CurrentPassword: "password",
	}))
	if err != nil {
		t.Fatalf("DisconnectExternalIdentity delegated password proof: %v", err)
	}
	if err := env.core.RequireFreshAuthForBearerToken(env.ctx, oauthViewerToken); !errors.Is(err, core.ErrFreshAuthRequired) {
		t.Fatalf("delegated credential freshness = %v, want unchanged privileges", err)
	}
	if err := env.core.LinkExternalIdentity(env.ctx, "discord-main", config.AuthProviderTypeDiscord, "discord-main", "abc123", env.viewer.Id); err != nil {
		t.Fatalf("LinkExternalIdentity again: %v", err)
	}

	staleViewerToken, err := env.core.CreateAuthTokenWithSource(env.ctx, env.viewer.Id, "unknown")
	if err != nil {
		t.Fatalf("CreateAuthTokenWithSource stale viewer: %v", err)
	}
	viewerCredentialCtx := withBearerCredential(env.ctx, env.viewer, staleViewerToken)
	_, err = env.account.DisconnectExternalIdentity(viewerCredentialCtx, connect.NewRequest(&apiv1.DisconnectExternalIdentityRequest{
		SubjectHash: linked.Msg.LinkedIdentity.GetSubjectHash(),
	}))
	requireConnectCode(t, err, connect.CodeFailedPrecondition)
	disconnected, err := env.account.DisconnectExternalIdentity(viewerCredentialCtx, connect.NewRequest(&apiv1.DisconnectExternalIdentityRequest{
		SubjectHash:     linked.Msg.LinkedIdentity.GetSubjectHash(),
		CurrentPassword: "password",
	}))
	if err != nil {
		t.Fatalf("DisconnectExternalIdentity: %v", err)
	}
	requireEmptyResponse(t, disconnected.Msg)
	found, err := env.core.GetUserByExternalIdentity(env.ctx, "discord-main", "abc123")
	if err != nil {
		t.Fatalf("GetUserByExternalIdentity after disconnect: %v", err)
	}
	if found != nil {
		t.Fatalf("GetUserByExternalIdentity after disconnect = %+v, want nil", found)
	}
	if _, err := env.core.GetPendingExternalIdentityFlow(env.ctx, linkToken); !errors.Is(err, core.ErrExternalIdentityFlowNotFound) {
		t.Fatalf("pending link flow after confirmation error = %v, want ErrExternalIdentityFlowNotFound", err)
	}

}

func TestExternalIdentityCreateDisplayName(t *testing.T) {
	tests := []struct {
		name      string
		login     string
		requested string
		hint      string
		want      string
	}{
		{
			name:      "valid requested name overrides hint",
			login:     "sso-user",
			requested: "Chosen User",
			hint:      "SSO User",
			want:      "Chosen User",
		},
		{
			name:  "valid hint",
			login: "sso-user",
			hint:  "SSO User",
			want:  "SSO User",
		},
		{
			name:  "empty hint falls back",
			login: "sso-user",
			hint:  " ",
			want:  "sso-user",
		},
		{
			name:  "punctuation is preserved",
			login: "sso-user",
			hint:  "User, Inc.",
			want:  "User, Inc.",
		},
		{
			name:  "too long falls back",
			login: "sso-user",
			hint:  strings.Repeat("A", core.MaxDisplayNameLength+1),
			want:  "sso-user",
		},
		{
			name:  "emoji prefix is preserved",
			login: "sso-user",
			hint:  "😀 User",
			want:  "😀 User",
		},
		{
			name:  "invisible hint falls back",
			login: "sso-user",
			hint:  "\u3164",
			want:  "sso-user",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := externalIdentityCreateDisplayName(tt.login, tt.requested, tt.hint); got != tt.want {
				t.Fatalf("externalIdentityCreateDisplayName(%q, %q, %q) = %q, want %q", tt.login, tt.requested, tt.hint, got, tt.want)
			}
		})
	}
}

func TestSystemUserServiceLifecycle(t *testing.T) {
	env := newConnectAPITestEnv(t)
	operator := &adminUserManagementService{api: env.api}

	createResp, err := operator.CreateUser(systemKeyContext(env.ctx, "migration"), connect.NewRequest(&adminv1.CreateUserRequest{
		Login:         "operator-api-user",
		DisplayName:   "Operator API User",
		Password:      new("password123"),
		VerifiedEmail: "operator-api@example.com",
		RoleNames:     []string{core.RoleAdmin},
	}))
	if err != nil {
		t.Fatalf("CreateUser: %v", err)
	}
	member := createResp.Msg.GetMember()
	user := member.GetUser()
	if user.GetId() == "" || user.GetLogin() != "operator-api-user" || user.GetDisplayName() != "Operator API User" {
		t.Fatalf("created member = %+v", member)
	}
	if got := strings.Join(member.GetRoles(), ","); got != core.RoleAdmin {
		t.Fatalf("created roles = %q, want %s", got, core.RoleAdmin)
	}
	if got := len(member.GetVerifiedEmails()); got != 1 {
		t.Fatalf("created verified email count = %d, want 1", got)
	}
	if _, err := env.core.VerifyPassword(env.ctx, "operator-api-user", "password123"); err != nil {
		t.Fatalf("VerifyPassword initial: %v", err)
	}

	getByLoginResp, err := operator.GetMember(systemKeyContext(env.ctx, "migration"), connect.NewRequest(&adminv1.GetMemberRequest{Target: &adminv1.GetMemberRequest_Login{Login: "operator-api-user"}}))
	if err != nil {
		t.Fatalf("GetUser by login: %v", err)
	}
	if getByLoginResp.Msg.GetMember().GetUser().GetId() != user.GetId() {
		t.Fatalf("GetMember by login id = %q, want %q", getByLoginResp.Msg.GetMember().GetUser().GetId(), user.GetId())
	}
	getByEmailResp, err := operator.GetMember(systemKeyContext(env.ctx, "migration"), connect.NewRequest(&adminv1.GetMemberRequest{Target: &adminv1.GetMemberRequest_VerifiedEmail{VerifiedEmail: "operator-api@example.com"}}))
	if err != nil {
		t.Fatalf("GetUser by email: %v", err)
	}
	if getByEmailResp.Msg.GetMember().GetUser().GetId() != user.GetId() {
		t.Fatalf("GetMember by email id = %q, want %q", getByEmailResp.Msg.GetMember().GetUser().GetId(), user.GetId())
	}
	if _, err := operator.GetMember(systemKeyContext(env.ctx, "migration"), connect.NewRequest(&adminv1.GetMemberRequest{Target: &adminv1.GetMemberRequest_VerifiedEmail{VerifiedEmail: "missing-operator-api@example.com"}})); errorCode(err) != connect.CodeNotFound {
		t.Fatalf("missing GetUser by email err = %v, want not found", err)
	}

	updateResp, err := env.users.UpdateUserProfile(systemKeyContext(env.ctx, "migration"), connect.NewRequest(&apiv1.UpdateUserProfileRequest{UpdateMask: &fieldmaskpb.FieldMask{Paths: []string{"login", "display_name"}},
		UserId:      user.GetId(),
		Login:       new("operator-api-renamed"),
		DisplayName: new("Operator API Renamed"),
	}))
	if err != nil {
		t.Fatalf("UpdateUser: %v", err)
	}
	if got := updateResp.Msg.GetUser().GetLogin(); got != "operator-api-renamed" {
		t.Fatalf("updated login = %q, want operator-api-renamed", got)
	}

	if _, err := operator.ChangeUserPassword(systemKeyContext(env.ctx, "migration"), connect.NewRequest(&adminv1.ChangeUserPasswordRequest{
		UserId:   user.GetId(),
		Password: "newpassword123",
	})); err != nil {
		t.Fatalf("ChangeUserPassword: %v", err)
	}
	if _, err := env.core.VerifyPassword(env.ctx, "operator-api-renamed", "newpassword123"); err != nil {
		t.Fatalf("VerifyPassword updated: %v", err)
	}

	emailResp, err := operator.AddVerifiedEmail(systemKeyContext(env.ctx, "migration"), connect.NewRequest(&adminv1.AddVerifiedEmailRequest{
		UserId: user.GetId(),
		Email:  "operator-api-alt@example.com",
	}))
	if err != nil {
		t.Fatalf("AddVerifiedEmail: %v", err)
	}
	if got := len(emailResp.Msg.GetMember().GetVerifiedEmails()); got != 2 {
		t.Fatalf("verified email count = %d, want 2", got)
	}

	if _, err := operator.AssignRole(systemKeyContext(env.ctx, "migration"), connect.NewRequest(&adminv1.AssignRoleRequest{
		UserId:   user.GetId(),
		RoleName: core.RoleModerator,
	})); err != nil {
		t.Fatalf("AssignRole: %v", err)
	}
	roleResp, err := operator.RevokeRole(systemKeyContext(env.ctx, "migration"), connect.NewRequest(&adminv1.RevokeRoleRequest{
		UserId:   user.GetId(),
		RoleName: core.RoleAdmin,
	}))
	if err != nil {
		t.Fatalf("RevokeRole: %v", err)
	}
	if got := strings.Join(roleResp.Msg.GetMember().GetRoles(), ","); got != core.RoleModerator {
		t.Fatalf("roles after revoke = %q, want %s", got, core.RoleModerator)
	}

	if _, err := operator.DeleteUser(systemKeyContext(env.ctx, "migration"), connect.NewRequest(&adminv1.DeleteUserRequest{UserId: user.GetId()})); err != nil {
		t.Fatalf("DeleteUser: %v", err)
	}
	if _, err := operator.GetMember(systemKeyContext(env.ctx, "migration"), connect.NewRequest(&adminv1.GetMemberRequest{Target: &adminv1.GetMemberRequest_UserId{UserId: user.GetId()}})); errorCode(err) != connect.CodeNotFound {
		t.Fatalf("GetUser after delete err = %v, want not found", err)
	}
}

func TestAdminUserServiceSelfCannotDeleteAccountFromMemberDetails(t *testing.T) {
	env := newConnectAPITestEnv(t)
	admin := &adminUserManagementService{api: env.api}

	user, err := env.core.CreateUser(env.ctx, core.SystemActorID, "admin-api-self-delete", "Admin API Self Delete", "password123")
	if err != nil {
		t.Fatalf("CreateUser setup: %v", err)
	}
	if err := env.core.AssignAdminRole(env.ctx, user.GetId()); err != nil {
		t.Fatalf("AssignAdminRole setup: %v", err)
	}

	details, err := admin.GetMember(withCaller(env.ctx, user), connect.NewRequest(&adminv1.GetMemberRequest{
		Target: &adminv1.GetMemberRequest_UserId{UserId: user.GetId()},
	}))
	if err != nil {
		t.Fatalf("GetMember self: %v", err)
	}
	if details.Msg.GetMember().GetViewerCanDeleteAccount() {
		t.Fatalf("ViewerCanDeleteAccount for self = true, want false")
	}
}

func TestSystemUserServiceListUsesSharedPageInfo(t *testing.T) {
	env := newConnectAPITestEnv(t)
	operator := &adminUserManagementService{api: env.api}

	for i := 1; i <= 2; i++ {
		login := fmt.Sprintf("operator-api-page-%d", i)
		if _, err := env.core.CreateUser(env.ctx, core.SystemActorID, login, "Admin API Page", "password123"); err != nil {
			t.Fatalf("CreateUser %s: %v", login, err)
		}
	}

	defaultResp, err := operator.ListMembers(systemKeyContext(env.ctx, "migration"), connect.NewRequest(&adminv1.ListMembersRequest{Search: "operator-api-page"}))
	if err != nil {
		t.Fatalf("ListMembers default page: %v", err)
	}
	if got := len(defaultResp.Msg.GetUserIds()); got != 2 {
		t.Fatalf("default ListMembers users = %d, want 2", got)
	}
	if page := defaultResp.Msg.GetPage(); page.GetTotalCount() != 2 || page.GetHasMore() {
		t.Fatalf("default ListMembers page = %+v, want total 2 has_more false", page)
	}

	firstPageResp, err := operator.ListMembers(systemKeyContext(env.ctx, "migration"), connect.NewRequest(&adminv1.ListMembersRequest{
		Search: "operator-api-page",
		Page:   &apiv1.PageRequest{Limit: 1},
	}))
	if err != nil {
		t.Fatalf("ListMembers first page: %v", err)
	}
	if got := len(firstPageResp.Msg.GetUserIds()); got != 1 {
		t.Fatalf("first page ListMembers users = %d, want 1", got)
	}
	if page := firstPageResp.Msg.GetPage(); page.GetTotalCount() != 2 || !page.GetHasMore() {
		t.Fatalf("first page ListMembers page = %+v, want total 2 has_more true", page)
	}
}

func TestSystemUserServiceUpdateUserValidatesAllFieldsBeforeWriting(t *testing.T) {
	env := newConnectAPITestEnv(t)

	user, err := env.core.CreateUser(env.ctx, core.SystemActorID, "operator-api-update-rollback", "Original Display", "password123")
	if err != nil {
		t.Fatalf("CreateUser setup: %v", err)
	}

	_, err = env.users.UpdateUserProfile(systemKeyContext(env.ctx, "migration"), connect.NewRequest(&apiv1.UpdateUserProfileRequest{UpdateMask: &fieldmaskpb.FieldMask{Paths: []string{"login", "display_name"}},
		UserId:      user.GetId(),
		DisplayName: new("Changed Display"),
		Login:       new("bad login"),
	}))
	if errorCode(err) != connect.CodeInvalidArgument {
		t.Fatalf("UpdateUser error = %v, want invalid argument", err)
	}

	got, err := env.core.GetUser(env.ctx, user.GetId())
	if err != nil {
		t.Fatalf("GetUser after rollback: %v", err)
	}
	if got.GetDisplayName() != "Original Display" {
		t.Fatalf("display name after rollback = %q, want Original Display", got.GetDisplayName())
	}
	if got.GetLogin() != "operator-api-update-rollback" {
		t.Fatalf("login after rollback = %q, want operator-api-update-rollback", got.GetLogin())
	}
}

func TestSystemUserServiceUpdateUserEventsUseSystemActor(t *testing.T) {
	env := newConnectAPITestEnv(t)

	user, err := env.core.CreateUser(env.ctx, core.SystemActorID, "operator-api-actor", "Operator Actor", "password123")
	if err != nil {
		t.Fatalf("CreateUser setup: %v", err)
	}

	if _, err := env.users.UpdateUserProfile(systemKeyContext(env.ctx, "migration"), connect.NewRequest(&apiv1.UpdateUserProfileRequest{UpdateMask: &fieldmaskpb.FieldMask{Paths: []string{"login", "display_name"}},
		UserId:      user.GetId(),
		Login:       new("operator-api-actor-renamed"),
		DisplayName: new("Operator Actor Renamed"),
	})); err != nil {
		t.Fatalf("UpdateUser: %v", err)
	}

	loginEvents, _, err := env.core.EventPublisher.SubjectEvents(env.ctx, evtstream.UserAggregate(user.GetId()).Subject(evtstream.EventUserLoginChanged))
	if err != nil {
		t.Fatalf("SubjectEvents login changed: %v", err)
	}
	if len(loginEvents) != 1 {
		t.Fatalf("login changed events = %d, want 1", len(loginEvents))
	}
	if got := loginEvents[0].GetActorId(); got != core.SystemActorID {
		t.Fatalf("login changed actor = %q, want %q", got, core.SystemActorID)
	}

	displayEvents, _, err := env.core.EventPublisher.SubjectEvents(env.ctx, evtstream.UserAggregate(user.GetId()).Subject(evtstream.EventUserDisplayNameChanged))
	if err != nil {
		t.Fatalf("SubjectEvents display name changed: %v", err)
	}
	if len(displayEvents) != 1 {
		t.Fatalf("display name changed events = %d, want 1", len(displayEvents))
	}
	if got := displayEvents[0].GetActorId(); got != core.SystemActorID {
		t.Fatalf("display name changed actor = %q, want %q", got, core.SystemActorID)
	}
}

func TestSystemUserServiceClearUsernameCooldownUsesSystemActor(t *testing.T) {
	env := newConnectAPITestEnv(t)
	operator := &adminUserManagementService{api: env.api}

	user, err := env.core.CreateUser(env.ctx, core.SystemActorID, "operator-api-cooldown", "Operator API Cooldown", "password123")
	if err != nil {
		t.Fatalf("CreateUser setup: %v", err)
	}
	if _, err := env.core.UpdateUserLogin(env.ctx, user.GetId(), "operator-api-cooldown-renamed"); err != nil {
		t.Fatalf("UpdateUserLogin setup: %v", err)
	}
	if _, err := env.core.UpdateUserLogin(env.ctx, user.GetId(), "operator-api-cooldown-blocked"); !errors.Is(err, core.ErrLoginChangeCooldown) {
		t.Fatalf("second UpdateUserLogin error = %v, want cooldown", err)
	}

	_, err = operator.ClearUsernameCooldown(systemKeyContext(env.ctx, "migration"), connect.NewRequest(&adminv1.ClearUsernameCooldownRequest{
		UserId: user.GetId(),
	}))
	if err != nil {
		t.Fatalf("ClearUsernameCooldown: %v", err)
	}

	if _, err := env.core.UpdateUserLogin(env.ctx, user.GetId(), "operator-api-cooldown-unblocked"); err != nil {
		t.Fatalf("UpdateUserLogin after clear: %v", err)
	}

	clearEvents, _, err := env.core.EventPublisher.SubjectEvents(env.ctx, evtstream.UserAggregate(user.GetId()).Subject(evtstream.EventUserLoginCooldownCleared))
	if err != nil {
		t.Fatalf("SubjectEvents login cooldown cleared: %v", err)
	}
	if len(clearEvents) != 1 {
		t.Fatalf("login cooldown cleared events = %d, want 1", len(clearEvents))
	}
	if got := clearEvents[0].GetActorId(); got != core.SystemActorID {
		t.Fatalf("login cooldown cleared actor = %q, want %q", got, core.SystemActorID)
	}
}

func TestSystemUserServiceAddVerifiedEmailRejectsMissingUserWithoutClaimingEmail(t *testing.T) {
	env := newConnectAPITestEnv(t)
	operator := &adminUserManagementService{api: env.api}

	_, err := operator.AddVerifiedEmail(systemKeyContext(env.ctx, "migration"), connect.NewRequest(&adminv1.AddVerifiedEmailRequest{
		UserId: "UmissingVerifiedEmail",
		Email:  "missing-operator@example.com",
	}))
	if errorCode(err) != connect.CodeNotFound {
		t.Fatalf("AddVerifiedEmail error = %v, want not found", err)
	}
	if claimed, err := env.core.IsEmailClaimed(env.ctx, "missing-operator@example.com"); err != nil || claimed {
		t.Fatalf("IsEmailClaimed after missing user add = %t, %v; want false, nil", claimed, err)
	}
}

func TestSystemUserServiceAssignRoleRejectsMissingUserWithoutPersistingRole(t *testing.T) {
	env := newConnectAPITestEnv(t)
	operator := &adminUserManagementService{api: env.api}

	_, err := operator.AssignRole(systemKeyContext(env.ctx, "migration"), connect.NewRequest(&adminv1.AssignRoleRequest{
		UserId:   "UmissingAdminUser",
		RoleName: core.RoleAdmin,
	}))
	if errorCode(err) != connect.CodeNotFound {
		t.Fatalf("AssignRole error = %v, want not found", err)
	}
	roles, rolesErr := env.core.GetUserRoles(env.ctx, "UmissingAdminUser")
	if rolesErr != nil {
		t.Fatalf("GetUserRoles after missing user assignment: %v", rolesErr)
	}
	if len(roles) != 0 {
		t.Fatalf("missing user roles = %v after NotFound response, want none", roles)
	}

	beforeRevocations, _, err := env.core.EventPublisher.SubjectEvents(env.ctx, evtstream.RBACServerAggregate().Subject(evtstream.EventRBACRoleRevoked))
	if err != nil {
		t.Fatalf("SubjectEvents role revoked before: %v", err)
	}
	_, err = operator.RevokeRole(systemKeyContext(env.ctx, "migration"), connect.NewRequest(&adminv1.RevokeRoleRequest{
		UserId:   "UmissingAdminUser",
		RoleName: core.RoleAdmin,
	}))
	if errorCode(err) != connect.CodeNotFound {
		t.Fatalf("RevokeRole error = %v, want not found", err)
	}
	afterRevocations, _, err := env.core.EventPublisher.SubjectEvents(env.ctx, evtstream.RBACServerAggregate().Subject(evtstream.EventRBACRoleRevoked))
	if err != nil {
		t.Fatalf("SubjectEvents role revoked after: %v", err)
	}
	if len(afterRevocations) != len(beforeRevocations) {
		t.Fatalf("role revocation events changed from %d to %d for missing user", len(beforeRevocations), len(afterRevocations))
	}
}

func TestUserServiceGetUserReadsPublicUsers(t *testing.T) {
	env := newConnectAPITestEnv(t)

	if _, err := env.users.GetUser(env.ctx, connect.NewRequest(&apiv1.GetUserRequest{Target: &apiv1.GetUserRequest_UserId{UserId: env.viewer.Id}})); errorCode(err) != connect.CodeUnauthenticated {
		t.Fatalf("unauthenticated GetUser code = %v, want unauthenticated", errorCode(err))
	}
	if _, err := env.users.BatchGetUsers(env.ctx, connect.NewRequest(&apiv1.BatchGetUsersRequest{UserIds: []string{env.viewer.Id}})); errorCode(err) != connect.CodeUnauthenticated {
		t.Fatalf("unauthenticated BatchGetUsers code = %v, want unauthenticated", errorCode(err))
	}

	ctx := withCaller(env.ctx, env.viewer)
	offlineUser, err := env.core.CreateUser(env.ctx, core.SystemActorID, "offline-profile", "Offline Profile", "password")
	if err != nil {
		t.Fatalf("CreateUser offline profile: %v", err)
	}
	offlineResp, err := env.users.GetUser(ctx, connect.NewRequest(&apiv1.GetUserRequest{Target: &apiv1.GetUserRequest_UserId{UserId: offlineUser.Id}}))
	if err != nil {
		t.Fatalf("GetUser offline profile: %v", err)
	}
	if offlineResp.Msg.GetUser().GetUser().GetPresenceStatus() != apiv1.PresenceStatus_PRESENCE_STATUS_OFFLINE {
		t.Fatalf("offline profile presence = %v, want OFFLINE", offlineResp.Msg.GetUser().GetUser().GetPresenceStatus())
	}

	if _, err := env.core.SetUserCustomStatus(env.ctx, env.viewer.Id, "👋", "around", nil); err != nil {
		t.Fatalf("SetUserCustomStatus: %v", err)
	}
	if err := env.core.SetPresenceWithOptions(env.ctx, env.viewer.Id, "ONLINE", true); err != nil {
		t.Fatalf("SetPresenceWithOptions: %v", err)
	}
	if err := env.core.AssignServerRole(env.ctx, core.SystemActorID, env.viewer.Id, "admin"); err != nil {
		t.Fatalf("AssignServerRole: %v", err)
	}

	resp, err := env.users.GetUser(ctx, connect.NewRequest(&apiv1.GetUserRequest{Target: &apiv1.GetUserRequest_UserId{UserId: env.viewer.Id}}))
	if err != nil {
		t.Fatalf("GetUser: %v", err)
	}
	userRow := resp.Msg.GetUser()
	user := userRow.GetUser()
	if user.GetId() != env.viewer.Id || user.GetLogin() != env.viewer.Login || user.GetDisplayName() != env.viewer.DisplayName {
		t.Fatalf("GetUser user = %+v, want viewer public profile", user)
	}
	if user.GetPresenceStatus() != apiv1.PresenceStatus_PRESENCE_STATUS_ONLINE {
		t.Fatalf("PresenceStatus = %v, want ONLINE", user.GetPresenceStatus())
	}
	if user.GetCustomStatus().GetText() != "around" {
		t.Fatalf("CustomStatus = %+v, want status text", user.GetCustomStatus())
	}
	if roles := strings.Join(userRow.GetRoles(), ","); roles != "everyone,admin" {
		t.Fatalf("GetUser roles = %q, want everyone,admin", roles)
	}
	// Batch reads use the presence watcher. The direct GetUser read above
	// reads KV and does not guarantee that the batch snapshot has caught up.
	deadline := time.Now().Add(5 * time.Second)
	for {
		statuses, err := env.core.GetUserPresences(env.ctx, []string{env.viewer.Id})
		if err != nil {
			t.Fatal(err)
		}
		if statuses[env.viewer.Id] == core.PresenceStatusOnline {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("presence watcher did not catch up")
		}
		time.Sleep(time.Millisecond)
	}
	batchResp, err := env.users.BatchGetUsers(ctx, connect.NewRequest(&apiv1.BatchGetUsersRequest{
		UserIds: []string{env.viewer.Id, "missing-user", env.viewer.Id},
	}))
	if err != nil {
		t.Fatalf("BatchGetUsers: %v", err)
	}
	if got := batchResp.Msg.GetUsers(); len(got) != 1 {
		t.Fatalf("BatchGetUsers len = %d, want 1: %+v", len(got), got)
	} else if got[0].GetUser().GetId() != env.viewer.Id || got[0].GetUser().GetLogin() != env.viewer.Login || got[0].GetUser().GetDisplayName() != env.viewer.DisplayName || got[0].GetUser().GetPresenceStatus() != apiv1.PresenceStatus_PRESENCE_STATUS_ONLINE {
		t.Fatalf("BatchGetUsers user = %+v, want viewer user profile", got[0])
	}

	byLoginResp, err := env.users.GetUser(ctx, connect.NewRequest(&apiv1.GetUserRequest{Target: &apiv1.GetUserRequest_Login{Login: env.viewer.Login}}))
	if err != nil {
		t.Fatalf("GetUser by login: %v", err)
	}
	if byLoginResp.Msg.GetUser().GetUser().GetId() != env.viewer.Id {
		t.Fatalf("GetUser by login id = %q, want %q", byLoginResp.Msg.GetUser().GetUser().GetId(), env.viewer.Id)
	}

	if _, err := env.users.GetUser(ctx, connect.NewRequest(&apiv1.GetUserRequest{Target: &apiv1.GetUserRequest_Login{Login: "missing-user"}})); errorCode(err) != connect.CodeNotFound {
		t.Fatalf("missing GetUser by login code = %v, want not found", errorCode(err))
	}

	if _, err := env.users.GetUser(ctx, connect.NewRequest(&apiv1.GetUserRequest{Target: &apiv1.GetUserRequest_UserId{UserId: "missing-user"}})); errorCode(err) != connect.CodeNotFound {
		t.Fatalf("missing GetUser code = %v, want not found", errorCode(err))
	}

	if _, err := env.users.GetUser(ctx, connect.NewRequest(&apiv1.GetUserRequest{})); errorCode(err) != connect.CodeInvalidArgument {
		t.Fatalf("missing GetUser target code = %v, want invalid_argument", errorCode(err))
	}
}

func TestAdminRoleServiceManagesRoles(t *testing.T) {
	env := newConnectAPITestEnv(t)

	if _, err := env.roles.ListRoles(env.ctx, connect.NewRequest(&adminv1.ListRolesRequest{})); errorCode(err) != connect.CodeUnauthenticated {
		t.Fatalf("unauthenticated ListRoles code = %v, want unauthenticated", errorCode(err))
	}
	if _, err := env.publicRoles.ListRoles(env.ctx, connect.NewRequest(&apiv1.ListRolesRequest{})); errorCode(err) != connect.CodeUnauthenticated {
		t.Fatalf("unauthenticated public ListRoles code = %v, want unauthenticated", errorCode(err))
	}
	if _, err := env.publicRoles.GetRole(env.ctx, connect.NewRequest(&apiv1.GetRoleRequest{Name: core.RoleEveryone})); errorCode(err) != connect.CodeUnauthenticated {
		t.Fatalf("unauthenticated public GetRole code = %v, want unauthenticated", errorCode(err))
	}
	if _, err := env.publicRoles.BatchGetRoles(env.ctx, connect.NewRequest(&apiv1.BatchGetRolesRequest{Names: []string{core.RoleEveryone}})); errorCode(err) != connect.CodeUnauthenticated {
		t.Fatalf("unauthenticated public BatchGetRoles code = %v, want unauthenticated", errorCode(err))
	}

	publicListResp, err := env.publicRoles.ListRoles(withCaller(env.ctx, env.viewer), connect.NewRequest(&apiv1.ListRolesRequest{}))
	if err != nil {
		t.Fatalf("public ListRoles regular: %v", err)
	}
	if len(publicListResp.Msg.GetRoles()) < 4 {
		t.Fatalf("public ListRoles regular len = %d, want default roles", len(publicListResp.Msg.GetRoles()))
	}
	if publicListResp.Msg.GetRoles()[0].GetName() == "" {
		t.Fatalf("public ListRoles first role = %+v, want role metadata", publicListResp.Msg.GetRoles()[0])
	}

	listResp, err := env.roles.ListRoles(withCaller(env.ctx, env.viewer), connect.NewRequest(&adminv1.ListRolesRequest{}))
	if err != nil {
		t.Fatalf("ListRoles regular: %v", err)
	}
	if len(listResp.Msg.GetRoles()) < 4 {
		t.Fatalf("ListRoles regular len = %d, want default roles", len(listResp.Msg.GetRoles()))
	}
	if listResp.Msg.GetViewerCanManageRoles() || listResp.Msg.GetViewerCanAssignRoles() {
		t.Fatalf("regular capabilities manage=%v assign=%v, want false/false", listResp.Msg.GetViewerCanManageRoles(), listResp.Msg.GetViewerCanAssignRoles())
	}

	for _, role := range listResp.Msg.GetRoles() {
		if role.MemberCount != nil || role.PermissionGrantCount != nil || role.PermissionDenialCount != nil {
			t.Fatal("regular viewer received administrative role totals")
		}
	}
	if _, err := env.roles.CreateRole(withCaller(env.ctx, env.viewer), connect.NewRequest(&adminv1.CreateRoleRequest{
		Name:        "helpdesk",
		DisplayName: "Helpdesk",
	})); errorCode(err) != connect.CodePermissionDenied {
		t.Fatalf("regular CreateRole code = %v, want permission denied", errorCode(err))
	}

	if err := env.core.AssignServerRole(env.ctx, core.SystemActorID, env.viewer.Id, core.RoleAdmin); err != nil {
		t.Fatalf("AssignServerRole admin: %v", err)
	}

	adminList, err := env.roles.ListRoles(withCaller(env.ctx, env.viewer), connect.NewRequest(&adminv1.ListRolesRequest{}))
	if err != nil {
		t.Fatalf("admin ListRoles: %v", err)
	}
	for _, role := range adminList.Msg.GetRoles() {
		if role.MemberCount == nil || role.PermissionGrantCount == nil || role.PermissionDenialCount == nil {
			t.Fatal("admin role totals are absent, including zero values")
		}
	}

	if _, err := env.roles.CreateRole(withCaller(env.ctx, env.viewer), connect.NewRequest(&adminv1.CreateRoleRequest{
		Name:        "InvalidName",
		DisplayName: "Invalid",
	})); errorCode(err) != connect.CodeInvalidArgument {
		t.Fatalf("invalid CreateRole code = %v, want invalid argument", errorCode(err))
	}

	createResp, err := env.roles.CreateRole(withCaller(env.ctx, env.viewer), connect.NewRequest(&adminv1.CreateRoleRequest{
		Name:        "helpdesk",
		DisplayName: "Helpdesk",
		Description: "Support queue",
		Pingable:    true,
	}))
	if err != nil {
		t.Fatalf("CreateRole: %v", err)
	}
	if got := createResp.Msg.GetRole().GetRole(); got.GetName() != "helpdesk" || !got.GetPingable() {
		t.Fatalf("created role = %+v, want helpdesk pingable", got)
	}

	if _, err := env.roles.CreateRole(withCaller(env.ctx, env.viewer), connect.NewRequest(&adminv1.CreateRoleRequest{
		Name:        "helpdesk",
		DisplayName: "Duplicate",
	})); errorCode(err) != connect.CodeAlreadyExists {
		t.Fatalf("duplicate CreateRole code = %v, want already exists", errorCode(err))
	}
	if _, err := env.roles.CreateRole(withCaller(env.ctx, env.viewer), connect.NewRequest(&adminv1.CreateRoleRequest{
		Name:        "triage",
		DisplayName: "Triage",
	})); err != nil {
		t.Fatalf("CreateRole triage: %v", err)
	}
	publicGetResp, err := env.publicRoles.GetRole(withCaller(env.ctx, env.viewer), connect.NewRequest(&apiv1.GetRoleRequest{Name: "helpdesk"}))
	if err != nil {
		t.Fatalf("public GetRole: %v", err)
	}
	if got := publicGetResp.Msg.GetRole(); got.GetName() != "helpdesk" || got.GetDisplayName() != "Helpdesk" || !got.GetPingable() {
		t.Fatalf("public GetRole role = %+v, want helpdesk metadata", got)
	}
	if _, err := env.publicRoles.GetRole(withCaller(env.ctx, env.viewer), connect.NewRequest(&apiv1.GetRoleRequest{Name: "missing-role"})); errorCode(err) != connect.CodeNotFound {
		t.Fatalf("missing public GetRole code = %v, want not found", errorCode(err))
	}
	publicBatchResp, err := env.publicRoles.BatchGetRoles(withCaller(env.ctx, env.viewer), connect.NewRequest(&apiv1.BatchGetRolesRequest{
		Names: []string{"helpdesk", "missing-role", core.RoleEveryone, "helpdesk"},
	}))
	if err != nil {
		t.Fatalf("public BatchGetRoles: %v", err)
	}
	if got := publicBatchResp.Msg.GetRoles(); len(got) != 2 || got[0].GetName() != "helpdesk" || got[1].GetName() != core.RoleEveryone {
		t.Fatalf("public BatchGetRoles roles = %+v, want helpdesk,everyone", got)
	}
	reorderResp, err := env.roles.ReorderRoles(withCaller(env.ctx, env.viewer), connect.NewRequest(&adminv1.ReorderRolesRequest{
		RoleNames: []string{"triage", "helpdesk"},
	}))
	if err != nil {
		t.Fatalf("ReorderRoles: %v", err)
	}
	var customOrder []string
	for _, role := range reorderResp.Msg.GetRoles() {
		if !role.GetRole().GetIsSystem() {
			customOrder = append(customOrder, role.GetRole().GetName())
		}
	}
	if strings.Join(customOrder, ",") != "triage,helpdesk" {
		t.Fatalf("custom role order = %v, want triage,helpdesk", customOrder)
	}

	member, err := env.core.CreateUser(env.ctx, core.SystemActorID, "role-service-member", "Role Service Member", "password")
	if err != nil {
		t.Fatalf("CreateUser member: %v", err)
	}
	if err := env.core.AssignServerRole(env.ctx, core.SystemActorID, member.Id, "helpdesk"); err != nil {
		t.Fatalf("AssignServerRole helpdesk: %v", err)
	}

	getResp, err := env.roles.GetRole(withCaller(env.ctx, env.viewer), connect.NewRequest(&adminv1.GetRoleRequest{Name: "helpdesk"}))
	if err != nil {
		t.Fatalf("GetRole: %v", err)
	}
	if !getResp.Msg.GetViewerCanManageRoles() || !getResp.Msg.GetViewerCanAssignRoles() {
		t.Fatalf("GetRole capabilities manage=%v assign=%v, want true/true", getResp.Msg.GetViewerCanManageRoles(), getResp.Msg.GetViewerCanAssignRoles())
	}
	membersResp, err := env.roles.ListMembers(withCaller(env.ctx, env.viewer), connect.NewRequest(&adminv1.AdminRoleServiceListMembersRequest{Name: "helpdesk"}))
	if err != nil {
		t.Fatal(err)
	}
	if len(membersResp.Msg.Members) != 1 || membersResp.Msg.Members[0].Id != member.Id {
		t.Fatal("expected explicit member")
	}

	if _, err := env.roles.GetRole(withCaller(env.ctx, env.viewer), connect.NewRequest(&adminv1.GetRoleRequest{Name: "missing-role"})); errorCode(err) != connect.CodeNotFound {
		t.Fatalf("missing GetRole code = %v, want not found", errorCode(err))
	}

	if _, err := env.roles.UpdateRole(withCaller(env.ctx, env.viewer), connect.NewRequest(&adminv1.UpdateRoleRequest{
		Name: "helpdesk",
	})); errorCode(err) != connect.CodeInvalidArgument {
		t.Fatalf("empty UpdateRole code = %v, want invalid argument", errorCode(err))
	}
	pingable := false
	updateResp, err := env.roles.UpdateRole(withCaller(env.ctx, env.viewer), connect.NewRequest(&adminv1.UpdateRoleRequest{
		Name:        "helpdesk",
		DisplayName: new("Support"),
		Description: new("Support team"),
		Pingable:    &pingable,
	}))
	if err != nil {
		t.Fatalf("UpdateRole: %v", err)
	}
	if updateResp.Msg.GetRole().GetRole().GetDisplayName() != "Support" || updateResp.Msg.GetRole().GetRole().GetPingable() {
		t.Fatalf("updated role = %+v, want Support pingable false", updateResp.Msg.GetRole())
	}
	partialRoleResp, err := env.roles.UpdateRole(withCaller(env.ctx, env.viewer), connect.NewRequest(&adminv1.UpdateRoleRequest{
		Name:        "helpdesk",
		Description: new("Escalation queue"),
	}))
	if err != nil {
		t.Fatalf("partial UpdateRole: %v", err)
	}
	if got := partialRoleResp.Msg.GetRole().GetRole(); got.GetDisplayName() != "Support" || got.GetDescription() != "Escalation queue" || got.GetPingable() {
		t.Fatalf("partial role = %+v, want preserved display/pingable and updated description", got)
	}

	if _, err := env.roles.DeleteRole(withCaller(env.ctx, env.viewer), connect.NewRequest(&adminv1.DeleteRoleRequest{
		Name: core.RoleOwner,
	})); errorCode(err) != connect.CodeFailedPrecondition {
		t.Fatalf("DeleteRole owner code = %v, want failed precondition", errorCode(err))
	}
	deleteResp, err := env.roles.DeleteRole(withCaller(env.ctx, env.viewer), connect.NewRequest(&adminv1.DeleteRoleRequest{Name: "helpdesk"}))
	if err != nil {
		t.Fatalf("DeleteRole: %v", err)
	}
	requireEmptyResponse(t, deleteResp.Msg)
	if _, err := env.roles.DeleteRole(withCaller(env.ctx, env.viewer), connect.NewRequest(&adminv1.DeleteRoleRequest{Name: "triage"})); err != nil {
		t.Fatalf("DeleteRole triage: %v", err)
	}
}

func TestAdminPermissionServiceMatricesAndWrites(t *testing.T) {
	env := newConnectAPITestEnv(t)

	if _, err := env.permissions.GetRolePermissionTierMatrix(env.ctx, connect.NewRequest(&adminv1.GetRolePermissionTierMatrixRequest{})); errorCode(err) != connect.CodeUnauthenticated {
		t.Fatalf("unauthenticated GetRolePermissionTierMatrix code = %v, want unauthenticated", errorCode(err))
	}
	if _, err := env.permissions.GetRolePermissionTierMatrix(withCaller(env.ctx, env.viewer), connect.NewRequest(&adminv1.GetRolePermissionTierMatrixRequest{})); errorCode(err) != connect.CodePermissionDenied {
		t.Fatalf("regular GetRolePermissionTierMatrix code = %v, want permission denied", errorCode(err))
	}

	if err := env.core.GrantUserPermission(env.ctx, core.SystemActorID, env.viewer.Id, core.PermRoleManage); err != nil {
		t.Fatalf("GrantUserPermission role.manage: %v", err)
	}
	ctx := withCaller(env.ctx, env.viewer)
	tierResp, err := env.permissions.GetRolePermissionTierMatrix(ctx, connect.NewRequest(&adminv1.GetRolePermissionTierMatrixRequest{}))
	if err != nil {
		t.Fatalf("GetRolePermissionTierMatrix: %v", err)
	}
	if len(tierResp.Msg.GetMatrix().GetRoles()) == 0 || len(tierResp.Msg.GetMatrix().GetApplicablePermissions()) == 0 {
		t.Fatalf("tier matrix = %+v, want roles and permissions", tierResp.Msg.GetMatrix())
	}
	emptyScopeTierResp, err := env.permissions.GetRolePermissionTierMatrix(ctx, connect.NewRequest(&adminv1.GetRolePermissionTierMatrixRequest{
		Scope: &adminv1.PermissionScope{},
	}))
	if err != nil {
		t.Fatalf("GetRolePermissionTierMatrix empty scope: %v", err)
	}
	if len(emptyScopeTierResp.Msg.GetMatrix().GetRoles()) == 0 || len(emptyScopeTierResp.Msg.GetMatrix().GetApplicablePermissions()) == 0 {
		t.Fatalf("empty-scope tier matrix = %+v, want roles and permissions", emptyScopeTierResp.Msg.GetMatrix())
	}

	if _, err := env.permissions.SetRolePermission(ctx, connect.NewRequest(&adminv1.SetRolePermissionRequest{
		RoleName:   core.RoleModerator,
		Permission: "unknown.permission",
		Decision:   adminv1.PermissionDecision_PERMISSION_DECISION_ALLOW,
	})); errorCode(err) != connect.CodeInvalidArgument {
		t.Fatalf("SetRolePermission unknown permission code = %v, want invalid argument (err=%v)", errorCode(err), err)
	}
	if _, err := env.permissions.SetRolePermission(ctx, connect.NewRequest(&adminv1.SetRolePermissionRequest{
		RoleName:   "missing-role",
		Permission: string(core.PermMessagePost),
		Decision:   adminv1.PermissionDecision_PERMISSION_DECISION_ALLOW,
	})); errorCode(err) != connect.CodeNotFound {
		t.Fatalf("SetRolePermission unknown role code = %v, want not found (err=%v)", errorCode(err), err)
	}
	setResp, err := env.permissions.SetRolePermission(ctx, connect.NewRequest(&adminv1.SetRolePermissionRequest{
		RoleName:   core.RoleModerator,
		Permission: string(core.PermMessagePost),
		Decision:   adminv1.PermissionDecision_PERMISSION_DECISION_ALLOW,
		Scope:      &adminv1.PermissionScope{},
	}))
	if err != nil {
		t.Fatalf("SetRolePermission empty scope allow: %v", err)
	}
	if decision := setResp.Msg.GetDecision(); decision.GetPermission() != string(core.PermMessagePost) || decision.GetDecision() != adminv1.PermissionDecision_PERMISSION_DECISION_ALLOW || decision.GetScope().GetKind() != adminv1.PermissionScopeKind_PERMISSION_SCOPE_KIND_SERVER {
		t.Fatalf("SetRolePermission decision = %+v, want server allow", decision)
	}
	roleMatrixResp, err := env.permissions.GetRolePermissionMatrix(ctx, connect.NewRequest(&adminv1.GetRolePermissionMatrixRequest{
		RoleName: core.RoleModerator,
	}))
	if err != nil {
		t.Fatalf("GetRolePermissionMatrix: %v", err)
	}
	if cell := findAPIPermissionCell(roleMatrixResp.Msg.GetMatrix().GetCells(), "server", string(core.PermMessagePost)); cell == nil || cell.GetOverride() != adminv1.PermissionDecision_PERMISSION_DECISION_ALLOW {
		t.Fatalf("server message.post cell = %+v, want allow override", cell)
	}
	for _, scope := range roleMatrixResp.Msg.GetMatrix().GetScopes() {
		if scope.GetKind() == adminv1.PermissionScopeKind_PERMISSION_SCOPE_KIND_DM {
			t.Fatal("legacy-shaped role matrix included the DM scope")
		}
	}
	dmMatrixResp, err := env.permissions.GetRolePermissionMatrix(ctx, connect.NewRequest(&adminv1.GetRolePermissionMatrixRequest{
		RoleName:                  core.RoleModerator,
		IncludeDirectMessageScope: true,
	}))
	if err != nil {
		t.Fatalf("GetRolePermissionMatrix with DM: %v", err)
	}
	var dmScopeFound bool
	for _, scope := range dmMatrixResp.Msg.GetMatrix().GetScopes() {
		if scope.GetKind() == adminv1.PermissionScopeKind_PERMISSION_SCOPE_KIND_DM {
			dmScopeFound = scope.GetId() == "dm"
		}
	}
	if !dmScopeFound {
		t.Fatalf("DM matrix scope missing or invalid: %+v", dmMatrixResp.Msg.GetMatrix().GetScopes())
	}
	if _, err := env.permissions.SetRolePermission(ctx, connect.NewRequest(&adminv1.SetRolePermissionRequest{
		RoleName:   core.RoleModerator,
		Permission: string(core.PermMessagePost),
		Decision:   adminv1.PermissionDecision_PERMISSION_DECISION_DENY,
		Scope:      &adminv1.PermissionScope{Kind: adminv1.PermissionScopeKind_PERMISSION_SCOPE_KIND_DM},
	})); err != nil {
		t.Fatalf("SetRolePermission DM deny: %v", err)
	}
	roleDecisionsResp, err := env.permissions.ListRolePermissionDecisions(ctx, connect.NewRequest(&adminv1.ListRolePermissionDecisionsRequest{
		RoleName: core.RoleModerator,
	}))
	if err != nil {
		t.Fatalf("ListRolePermissionDecisions: %v", err)
	}
	if roleDecisionsResp.Msg.GetRoleName() != core.RoleModerator {
		t.Fatalf("role decisions role name = %q, want %q", roleDecisionsResp.Msg.GetRoleName(), core.RoleModerator)
	}
	if decision := findAPIPermissionDecision(roleDecisionsResp.Msg.GetDecisions(), adminv1.PermissionScopeKind_PERMISSION_SCOPE_KIND_SERVER, "", string(core.PermMessagePost)); decision == nil || decision.GetOverride() != adminv1.PermissionDecision_PERMISSION_DECISION_ALLOW {
		t.Fatalf("server message.post decision = %+v, want allow override", decision)
	}
	if decision := findAPIPermissionDecision(roleDecisionsResp.Msg.GetDecisions(), adminv1.PermissionScopeKind_PERMISSION_SCOPE_KIND_DM, "", string(core.PermMessagePost)); decision != nil {
		t.Fatalf("legacy-shaped decision list included DM decision: %+v", decision)
	}
	dmDecisionsResp, err := env.permissions.ListRolePermissionDecisions(ctx, connect.NewRequest(&adminv1.ListRolePermissionDecisionsRequest{
		RoleName:                  core.RoleModerator,
		IncludeDirectMessageScope: true,
	}))
	if err != nil {
		t.Fatalf("ListRolePermissionDecisions with DM: %v", err)
	}
	if decision := findAPIPermissionDecision(dmDecisionsResp.Msg.GetDecisions(), adminv1.PermissionScopeKind_PERMISSION_SCOPE_KIND_DM, "", string(core.PermMessagePost)); decision == nil || decision.GetOverride() != adminv1.PermissionDecision_PERMISSION_DECISION_DENY {
		t.Fatalf("DM message.post decision = %+v, want deny override", decision)
	}
	if _, err := env.permissions.GetRolePermissionMatrix(ctx, connect.NewRequest(&adminv1.GetRolePermissionMatrixRequest{
		RoleName: "missing-role",
	})); errorCode(err) != connect.CodeNotFound {
		t.Fatalf("missing GetRolePermissionMatrix code = %v, want not found", errorCode(err))
	}
	if _, err := env.permissions.SetRolePermission(env.ctx, connect.NewRequest(&adminv1.SetRolePermissionRequest{
		RoleName:   core.RoleModerator,
		Permission: string(core.PermMessagePost),
		Decision:   adminv1.PermissionDecision_PERMISSION_DECISION_NONE,
		Scope:      &adminv1.PermissionScope{Kind: adminv1.PermissionScopeKind_PERMISSION_SCOPE_KIND_SERVER},
	})); errorCode(err) != connect.CodeUnauthenticated {
		t.Fatalf("unauthenticated SetRolePermission clear code = %v, want unauthenticated", errorCode(err))
	}
	clearResp, err := env.permissions.SetRolePermission(ctx, connect.NewRequest(&adminv1.SetRolePermissionRequest{
		RoleName:   core.RoleModerator,
		Permission: string(core.PermMessagePost),
		Decision:   adminv1.PermissionDecision_PERMISSION_DECISION_NONE,
		Scope:      &adminv1.PermissionScope{Kind: adminv1.PermissionScopeKind_PERMISSION_SCOPE_KIND_SERVER},
	}))
	if err != nil {
		t.Fatalf("SetRolePermission clear: %v", err)
	}
	if decision := clearResp.Msg.GetDecision(); decision.GetPermission() != string(core.PermMessagePost) || decision.GetDecision() != adminv1.PermissionDecision_PERMISSION_DECISION_NONE || decision.GetScope().GetKind() != adminv1.PermissionScopeKind_PERMISSION_SCOPE_KIND_SERVER {
		t.Fatalf("SetRolePermission clear decision = %+v, want server none", decision)
	}
	roleMatrixResp, err = env.permissions.GetRolePermissionMatrix(ctx, connect.NewRequest(&adminv1.GetRolePermissionMatrixRequest{
		RoleName: core.RoleModerator,
	}))
	if err != nil {
		t.Fatalf("GetRolePermissionMatrix after revoke: %v", err)
	}
	if cell := findAPIPermissionCell(roleMatrixResp.Msg.GetMatrix().GetCells(), "server", string(core.PermMessagePost)); cell == nil || cell.GetOverride() != adminv1.PermissionDecision_PERMISSION_DECISION_NONE {
		t.Fatalf("server message.post cell after revoke = %+v, want no override", cell)
	}
	if _, err := env.permissions.SetRolePermission(ctx, connect.NewRequest(&adminv1.SetRolePermissionRequest{
		RoleName:   core.RoleModerator,
		Permission: string(core.PermMessagePost),
		Decision:   adminv1.PermissionDecision_PERMISSION_DECISION_ALLOW,
		Scope:      &adminv1.PermissionScope{Kind: adminv1.PermissionScopeKind(99), Id: "future"},
	})); errorCode(err) != connect.CodeInvalidArgument {
		t.Fatalf("future scope SetRolePermission code = %v, want invalid_argument", errorCode(err))
	}

	if err := env.core.GrantUserPermission(env.ctx, core.SystemActorID, env.viewer.Id, core.PermUserManagePermissions); err != nil {
		t.Fatalf("GrantUserPermission user.manage-permissions: %v", err)
	}
	target, err := env.core.CreateUser(env.ctx, core.SystemActorID, "permission-target", "Permission Target", "password")
	if err != nil {
		t.Fatalf("CreateUser target: %v", err)
	}
	if _, err := env.permissions.SetUserPermission(ctx, connect.NewRequest(&adminv1.SetUserPermissionRequest{
		UserId:     target.Id,
		Permission: "unknown.permission",
		Decision:   adminv1.PermissionDecision_PERMISSION_DECISION_ALLOW,
	})); errorCode(err) != connect.CodeInvalidArgument {
		t.Fatalf("SetUserPermission unknown permission code = %v, want invalid argument (err=%v)", errorCode(err), err)
	}
	if _, err := env.permissions.SetUserPermission(ctx, connect.NewRequest(&adminv1.SetUserPermissionRequest{
		UserId:     target.Id,
		Permission: string(core.PermAdminUsersView),
		Decision:   adminv1.PermissionDecision_PERMISSION_DECISION_DENY,
		Scope:      &adminv1.PermissionScope{Kind: adminv1.PermissionScopeKind_PERMISSION_SCOPE_KIND_SERVER},
	})); err != nil {
		t.Fatalf("SetUserPermission server deny: %v", err)
	}
	userMatrixResp, err := env.permissions.GetUserPermissionMatrix(ctx, connect.NewRequest(&adminv1.GetUserPermissionMatrixRequest{
		UserId: target.Id,
	}))
	if err != nil {
		t.Fatalf("GetUserPermissionMatrix: %v", err)
	}
	if cell := findAPIPermissionCell(userMatrixResp.Msg.GetMatrix().GetCells(), "server", string(core.PermAdminUsersView)); cell == nil || cell.GetOverride() != adminv1.PermissionDecision_PERMISSION_DECISION_DENY {
		t.Fatalf("user server admin.users.view cell = %+v, want deny override", cell)
	}
	if _, err := env.permissions.GetUserPermissionMatrix(ctx, connect.NewRequest(&adminv1.GetUserPermissionMatrixRequest{
		UserId: "missing-user",
	})); errorCode(err) != connect.CodeNotFound {
		t.Fatalf("missing GetUserPermissionMatrix code = %v, want not found", errorCode(err))
	}
	userDecisionsResp, err := env.permissions.ListUserPermissionDecisions(ctx, connect.NewRequest(&adminv1.ListUserPermissionDecisionsRequest{
		UserId: target.Id,
	}))
	if err != nil {
		t.Fatalf("ListUserPermissionDecisions: %v", err)
	}
	if userDecisionsResp.Msg.GetUserId() != target.Id {
		t.Fatalf("user decisions user ID = %q, want %q", userDecisionsResp.Msg.GetUserId(), target.Id)
	}
	if decision := findAPIPermissionDecision(userDecisionsResp.Msg.GetDecisions(), adminv1.PermissionScopeKind_PERMISSION_SCOPE_KIND_SERVER, "", string(core.PermAdminUsersView)); decision == nil || decision.GetOverride() != adminv1.PermissionDecision_PERMISSION_DECISION_DENY {
		t.Fatalf("user server admin.users.view decision = %+v, want deny override", decision)
	}
	if _, err := env.permissions.ListUserPermissionDecisions(ctx, connect.NewRequest(&adminv1.ListUserPermissionDecisionsRequest{
		UserId: "missing-user",
	})); errorCode(err) != connect.CodeNotFound {
		t.Fatalf("missing ListUserPermissionDecisions code = %v, want not found", errorCode(err))
	}
	if _, err := env.permissions.ExplainPermissions(env.ctx, connect.NewRequest(&adminv1.ExplainPermissionsRequest{UserId: target.Id})); errorCode(err) != connect.CodeUnauthenticated {
		t.Fatalf("unauthenticated ExplainPermissions code = %v, want unauthenticated", errorCode(err))
	}
	if _, err := env.permissions.ExplainPermissions(ctx, connect.NewRequest(&adminv1.ExplainPermissionsRequest{UserId: env.viewer.Id})); errorCode(err) != connect.CodePermissionDenied {
		t.Fatalf("self ExplainPermissions code = %v, want permission denied", errorCode(err))
	}
	unprivileged, err := env.core.CreateUser(env.ctx, core.SystemActorID, "permission-unprivileged", "Permission Unprivileged", "password")
	if err != nil {
		t.Fatalf("CreateUser unprivileged: %v", err)
	}
	if _, err := env.permissions.ExplainPermissions(withCaller(env.ctx, unprivileged), connect.NewRequest(&adminv1.ExplainPermissionsRequest{UserId: target.Id})); errorCode(err) != connect.CodePermissionDenied {
		t.Fatalf("unprivileged ExplainPermissions code = %v, want permission denied", errorCode(err))
	}
	explainResp, err := env.permissions.ExplainPermissions(ctx, connect.NewRequest(&adminv1.ExplainPermissionsRequest{UserId: target.Id}))
	if err != nil {
		t.Fatalf("ExplainPermissions: %v", err)
	}
	if len(explainResp.Msg.GetExplanations()) == 0 {
		t.Fatal("ExplainPermissions returned no explanations")
	}

	roomManager, err := env.core.CreateUser(env.ctx, core.SystemActorID, "permission-room-manager", "Permission Room Manager", "password")
	if err != nil {
		t.Fatalf("CreateUser room manager: %v", err)
	}
	room := env.createJoinedRoom("permission-room")
	if _, err := env.core.JoinRoom(env.ctx, roomManager.Id, core.KindChannel, roomManager.Id, room.Id); err != nil {
		t.Fatalf("JoinRoom room manager: %v", err)
	}
	if err := env.core.GrantUserRoomPermission(env.ctx, core.SystemActorID, room.Id, roomManager.Id, core.PermRoomManage); err != nil {
		t.Fatalf("GrantUserRoomPermission room.manage: %v", err)
	}
	roomManagerCtx := withCaller(env.ctx, roomManager)
	if _, err := env.permissions.SetRolePermission(roomManagerCtx, connect.NewRequest(&adminv1.SetRolePermissionRequest{
		RoleName:   core.RoleEveryone,
		Permission: string(core.PermMessageReact),
		Decision:   adminv1.PermissionDecision_PERMISSION_DECISION_DENY,
		Scope: &adminv1.PermissionScope{
			Kind: adminv1.PermissionScopeKind_PERMISSION_SCOPE_KIND_ROOM,
			Id:   room.Id,
		},
	})); err != nil {
		t.Fatalf("SetRolePermission room manager deny: %v", err)
	}
	roomTierResp, err := env.permissions.GetRolePermissionTierMatrix(roomManagerCtx, connect.NewRequest(&adminv1.GetRolePermissionTierMatrixRequest{
		Scope: &adminv1.PermissionScope{
			Kind: adminv1.PermissionScopeKind_PERMISSION_SCOPE_KIND_ROOM,
			Id:   room.Id,
		},
	}))
	if err != nil {
		t.Fatalf("GetRolePermissionTierMatrix room manager: %v", err)
	}
	everyone := findAPITierRole(roomTierResp.Msg.GetMatrix().GetRoles(), core.RoleEveryone)
	if everyone == nil || !slices.Contains(everyone.GetOverride().GetPermissionDenials(), string(core.PermMessageReact)) {
		t.Fatalf("everyone room override = %+v, want message.react denial", everyone)
	}
	groupManager, err := env.core.CreateUser(env.ctx, core.SystemActorID, "permission-group-manager", "Permission Group Manager", "password")
	if err != nil {
		t.Fatalf("CreateUser group manager: %v", err)
	}
	if err := env.core.GrantUserGroupPermission(env.ctx, core.SystemActorID, room.GetGroupId(), groupManager.Id, core.PermRoomManage); err != nil {
		t.Fatalf("GrantUserGroupPermission room.manage: %v", err)
	}
	groupManagerCtx := withCaller(env.ctx, groupManager)
	if _, err := env.permissions.SetRolePermission(groupManagerCtx, connect.NewRequest(&adminv1.SetRolePermissionRequest{
		RoleName:   core.RoleEveryone,
		Permission: string(core.PermMessageReact),
		Decision:   adminv1.PermissionDecision_PERMISSION_DECISION_DENY,
		Scope: &adminv1.PermissionScope{
			Kind: adminv1.PermissionScopeKind_PERMISSION_SCOPE_KIND_GROUP,
			Id:   room.GetGroupId(),
		},
	})); err != nil {
		t.Fatalf("SetRolePermission group manager deny: %v", err)
	}
	if _, err := env.permissions.GetRolePermissionTierMatrix(groupManagerCtx, connect.NewRequest(&adminv1.GetRolePermissionTierMatrixRequest{
		Scope: &adminv1.PermissionScope{
			Kind: adminv1.PermissionScopeKind_PERMISSION_SCOPE_KIND_GROUP,
			Id:   room.GetGroupId(),
		},
	})); err != nil {
		t.Fatalf("GetRolePermissionTierMatrix group manager: %v", err)
	}
	roomExplainResp, err := env.permissions.ExplainPermissions(ctx, connect.NewRequest(&adminv1.ExplainPermissionsRequest{
		UserId: target.Id,
		RoomId: room.Id,
	}))
	if err != nil {
		t.Fatalf("ExplainPermissions room: %v", err)
	}
	if len(roomExplainResp.Msg.GetExplanations()) == 0 {
		t.Fatal("ExplainPermissions room returned no explanations")
	}
	dmExplainResp, err := env.permissions.ExplainPermissions(ctx, connect.NewRequest(&adminv1.ExplainPermissionsRequest{
		UserId: target.Id,
		Scope:  &adminv1.PermissionScope{Kind: adminv1.PermissionScopeKind_PERMISSION_SCOPE_KIND_DM},
	}))
	if err != nil {
		t.Fatalf("ExplainPermissions DM: %v", err)
	}
	if len(dmExplainResp.Msg.GetExplanations()) == 0 || dmExplainResp.Msg.GetExplanations()[0].GetDecidedAt() == adminv1.PermissionDecisionLevel_PERMISSION_DECISION_LEVEL_UNSPECIFIED {
		t.Fatalf("ExplainPermissions DM returned no typed levels: %+v", dmExplainResp.Msg.GetExplanations())
	}
	if _, err := env.permissions.ExplainPermissions(ctx, connect.NewRequest(&adminv1.ExplainPermissionsRequest{
		UserId: target.Id,
		RoomId: room.Id,
		Scope:  &adminv1.PermissionScope{Kind: adminv1.PermissionScopeKind_PERMISSION_SCOPE_KIND_DM},
	})); errorCode(err) != connect.CodeInvalidArgument {
		t.Fatalf("conflicting ExplainPermissions target code = %v, want invalid argument", errorCode(err))
	}
	if _, err := env.permissions.ExplainPermissions(ctx, connect.NewRequest(&adminv1.ExplainPermissionsRequest{
		UserId: target.Id,
		RoomId: "missing-room",
	})); errorCode(err) != connect.CodePermissionDenied {
		t.Fatalf("missing room ExplainPermissions code = %v, want permission denied", errorCode(err))
	}
}

func TestAdminDiagnosticsServiceGetSystemInfoRequiresOwner(t *testing.T) {
	env := newConnectAPITestEnv(t)

	if _, err := env.adminDiagnostics.GetSystemInfo(env.ctx, connect.NewRequest(&adminv1.GetSystemInfoRequest{})); errorCode(err) != connect.CodeUnauthenticated {
		t.Fatalf("unauthenticated GetSystemInfo code = %v, want unauthenticated", errorCode(err))
	}

	member, err := env.core.CreateUser(env.ctx, core.SystemActorID, "diagnostics-member", "Diagnostics Member", "password")
	if err != nil {
		t.Fatalf("CreateUser member: %v", err)
	}
	if _, err := env.adminDiagnostics.GetSystemInfo(withCaller(env.ctx, member), connect.NewRequest(&adminv1.GetSystemInfoRequest{})); errorCode(err) != connect.CodePermissionDenied {
		t.Fatalf("non-owner GetSystemInfo code = %v, want permission denied", errorCode(err))
	}

	if err := env.core.AssignServerRole(env.ctx, core.SystemActorID, env.viewer.Id, core.RoleOwner); err != nil {
		t.Fatalf("AssignServerRole owner: %v", err)
	}
	resp, err := env.adminDiagnostics.GetSystemInfo(withCaller(env.ctx, env.viewer), connect.NewRequest(&adminv1.GetSystemInfoRequest{}))
	if err != nil {
		t.Fatalf("GetSystemInfo: %v", err)
	}

	if resp.Msg.GetSystemInfo().GetConnection() == nil {
		t.Fatal("Connection = nil")
	}
	if resp.Msg.GetSystemInfo().GetAccount() == nil {
		t.Fatal("Account = nil")
	}
	if resp.Msg.GetSystemInfo().GetNats() == nil {
		t.Fatal("Nats = nil")
	}
	if resp.Msg.GetSystemInfo().GetStats() == nil {
		t.Fatal("Stats = nil")
	}
	if len(resp.Msg.GetProjections()) == 0 {
		t.Fatal("Projections len = 0, want projection diagnostics")
	}
	if !resp.Msg.GetProjectionsAvailable() {
		t.Fatal("ProjectionsAvailable = false, want true")
	}
	if resp.Msg.GetAssetCleanup() == nil {
		t.Fatal("AssetCleanup = nil")
	}
	for _, key := range []string{"effect_handoff", "cleanup_jobs"} {
		if !slices.ContainsFunc(resp.Msg.GetDurableWorkers(), func(worker *adminv1.AdminDurableWorkerStatus) bool {
			return worker.GetKey() == key
		}) {
			t.Errorf("GetSystemInfo omitted worker %q", key)
		}
	}
	if got := resp.Msg.GetLivekit().GetConnectionState(); got != adminv1.AdminLiveKitConnectionState_ADMIN_LIVE_KIT_CONNECTION_STATE_NOT_CONFIGURED {
		t.Fatalf("Livekit.ConnectionState = %v, want not configured", got)
	}
}

func TestAdminLiveKitStatusMapping(t *testing.T) {
	webhookAt := time.Date(2026, 10, 10, 12, 0, 0, 0, time.UTC)
	mapped := adminLiveKitStatus(core.LiveKitAdminStatus{
		Enabled:            true,
		Configured:         true,
		URL:                "ws://livekit.example",
		APIKey:             "key",
		SeparateWebhookKey: true,
		WebhookURL:         "https://chat.example/webhooks/livekit",
		ConnectionState:    core.LiveKitConnectionUnauthorized,
		ConnectionError:    "twirp error unauthenticated: invalid token",
		InsecureURL:        true,
		LastWebhookAt:      webhookAt,
	})
	if !mapped.GetEnabled() || !mapped.GetConfigured() || mapped.GetUrl() != "ws://livekit.example" || mapped.GetApiKey() != "key" ||
		!mapped.GetSeparateWebhookKey() || mapped.GetWebhookUrl() != "https://chat.example/webhooks/livekit" ||
		mapped.GetConnectionError() == "" || !mapped.GetInsecureUrl() {
		t.Fatalf("mapped = %+v", mapped)
	}
	if mapped.GetConnectionState() != adminv1.AdminLiveKitConnectionState_ADMIN_LIVE_KIT_CONNECTION_STATE_UNAUTHORIZED {
		t.Fatalf("ConnectionState = %v", mapped.GetConnectionState())
	}
	if !mapped.GetLastWebhookAt().AsTime().Equal(webhookAt) || mapped.LastRejectedWebhookAt != nil {
		t.Fatalf("webhook times = %v, %v", mapped.GetLastWebhookAt(), mapped.LastRejectedWebhookAt)
	}
}

func TestAdminDurableWorkerStatusMapping(t *testing.T) {
	mapped := adminDurableWorkerStatuses([]core.DurableWorkerAdminStatus{{
		Key:                   "call_key_cleanup",
		Health:                core.DurableWorkerHealthWorking,
		PendingCount:          3,
		AckPendingCount:       1,
		WaitingCount:          1,
		RedeliveredCount:      2,
		LastDeliveredSequence: 44,
		AckFloorSequence:      41,
	}})
	if len(mapped) != 1 {
		t.Fatalf("mapped len = %d, want 1", len(mapped))
	}
	if mapped[0].GetHealth() != adminv1.AdminDurableWorkerHealth_ADMIN_DURABLE_WORKER_HEALTH_WORKING || mapped[0].GetPendingCount() != "3" {
		t.Fatalf("mapped status = %+v", mapped[0])
	}
	if mapped[0].GetLastDeliveredSequence() != "44" || mapped[0].GetAckFloorSequence() != "41" {
		t.Fatalf("mapped sequences = %+v", mapped[0])
	}
}

func TestAdminNatsStatsPreservesUnavailablePresence(t *testing.T) {
	if got := adminNatsStats(nil); got != nil {
		t.Fatalf("adminNatsStats(nil) = %+v, want nil", got)
	}
}

func TestAdminAssetCleanupStatusMapping(t *testing.T) {
	now := time.Now().UTC().Truncate(time.Second)
	mapped := adminAssetCleanupStatus(core.AssetCleanupAdminStatus{
		Health:               core.AssetCleanupHealthRetrying,
		PendingCount:         2,
		OldestPendingAt:      now.Add(-time.Hour),
		PassInProgress:       true,
		LastPassAt:           now.Add(-time.Minute),
		LastSuccessfulPassAt: now.Add(-2 * time.Hour),
		UpdatedAt:            now,
		LastPassFailed:       true,
		LastInspectedSeq:     41,
		LatestDeletionSeq:    44,
	})
	if mapped.GetHealth() != adminv1.AdminAssetCleanupHealth_ADMIN_ASSET_CLEANUP_HEALTH_RETRYING {
		t.Fatalf("health = %v, want retrying", mapped.GetHealth())
	}
	if mapped.GetPendingCount() != 2 || mapped.GetLastInspectedSequence() != "41" || mapped.GetLatestDeletionSequence() != "44" {
		t.Fatalf("mapped status = %+v", mapped)
	}
	if !mapped.GetUpdatedAt().AsTime().Equal(now) || !mapped.GetOldestPendingAt().AsTime().Equal(now.Add(-time.Hour)) {
		t.Fatalf("mapped timestamps = %+v", mapped)
	}
}

func TestAdminAssetCleanupUnavailableStatusMapping(t *testing.T) {
	mapped := adminAssetCleanupStatus(core.AssetCleanupAdminStatus{
		Health: core.AssetCleanupHealthUnavailable,
	})
	if mapped.GetHealth() != adminv1.AdminAssetCleanupHealth_ADMIN_ASSET_CLEANUP_HEALTH_UNAVAILABLE {
		t.Fatalf("health = %v, want unavailable", mapped.GetHealth())
	}
}

func TestAdminEventLogServiceListsFiltersAndReadsEntries(t *testing.T) {
	env := newConnectAPITestEnv(t)

	if _, err := env.adminEventLog.ListEvents(env.ctx, connect.NewRequest(&adminv1.ListEventsRequest{})); errorCode(err) != connect.CodeUnauthenticated {
		t.Fatalf("unauthenticated ListEvents code = %v, want unauthenticated", errorCode(err))
	}

	member, err := env.core.CreateUser(env.ctx, core.SystemActorID, "event-log-member", "Event Log Member", "password")
	if err != nil {
		t.Fatalf("CreateUser member: %v", err)
	}
	if _, err := env.adminEventLog.ListEvents(withCaller(env.ctx, member), connect.NewRequest(&adminv1.ListEventsRequest{})); errorCode(err) != connect.CodePermissionDenied {
		t.Fatalf("non-auditor ListEvents code = %v, want permission denied", errorCode(err))
	}

	if err := env.core.GrantUserPermission(env.ctx, core.SystemActorID, env.viewer.Id, core.PermAdminAuditView); err != nil {
		t.Fatalf("GrantUserPermission admin.view-audit: %v", err)
	}
	ctx := withCaller(env.ctx, env.viewer)
	room := env.createJoinedRoom("event-log-connect")
	actor, err := env.core.CreateUser(env.ctx, core.SystemActorID, "event-log-actor", "Event Log Actor", "password")
	if err != nil {
		t.Fatalf("CreateUser actor: %v", err)
	}

	passwordEvents, err := env.adminEventLog.ListEvents(ctx, connect.NewRequest(&adminv1.ListEventsRequest{
		Limit: 10,
		Filter: &adminv1.AdminEventLogFilter{
			EventType: "UserPasswordHashChangedEvent",
		},
	}))
	if err != nil {
		t.Fatalf("ListEvents password changes: %v", err)
	}
	var passwordEntry *adminv1.AdminEventLogEntry
	for _, candidate := range passwordEvents.Msg.GetEntries() {
		if strings.Contains(candidate.GetPayloadJson(), actor.Id) {
			passwordEntry = candidate
			break
		}
	}
	if passwordEntry == nil {
		t.Fatalf("password-change event for user %q not found: %+v", actor.Id, passwordEvents.Msg.GetEntries())
	}
	if strings.Contains(passwordEntry.GetPayloadJson(), "passwordHash") {
		t.Fatalf("ListEvents exposed passwordHash: %s", passwordEntry.GetPayloadJson())
	}
	passwordDetail, err := env.adminEventLog.GetEvent(ctx, connect.NewRequest(&adminv1.GetEventRequest{Sequence: passwordEntry.GetSequence()}))
	if err != nil {
		t.Fatalf("GetEvent password change: %v", err)
	}
	if strings.Contains(passwordDetail.Msg.GetEntry().GetPayloadJson(), "passwordHash") {
		t.Fatalf("GetEvent exposed passwordHash: %s", passwordDetail.Msg.GetEntry().GetPayloadJson())
	}

	if _, err := env.core.JoinRoom(env.ctx, actor.Id, core.KindChannel, actor.Id, room.Id); err != nil {
		t.Fatalf("JoinRoom actor: %v", err)
	}

	resp, err := env.adminEventLog.ListEvents(ctx, connect.NewRequest(&adminv1.ListEventsRequest{
		Limit: 2,
		Filter: &adminv1.AdminEventLogFilter{
			EventType: "UserJoinedRoomEvent",
			ActorId:   actor.Id,
		},
	}))
	if err != nil {
		t.Fatalf("ListEvents: %v", err)
	}
	if len(resp.Msg.GetEntries()) != 1 {
		t.Fatalf("filtered entries len = %d, want 1 (%+v)", len(resp.Msg.GetEntries()), resp.Msg.GetEntries())
	}
	entry := resp.Msg.GetEntries()[0]
	if entry.GetEventType() != "UserJoinedRoomEvent" || entry.GetActorId() != actor.Id || entry.GetCreatedAt() == nil {
		t.Fatalf("filtered event entry = %+v, want actor join event", entry)
	}
	if resp.Msg.GetScanLimit() != core.FilteredEventLogScanLimit || resp.Msg.GetScannedCount() <= 0 {
		t.Fatalf("scan metadata = limit %d scanned %d, want filtered scan metadata", resp.Msg.GetScanLimit(), resp.Msg.GetScannedCount())
	}

	typesResp, err := env.adminEventLog.ListEventTypes(ctx, connect.NewRequest(&adminv1.ListEventTypesRequest{}))
	if err != nil {
		t.Fatalf("ListEventTypes: %v", err)
	}
	if !slices.Contains(typesResp.Msg.GetEventTypes(), "UserJoinedRoomEvent") || !slices.Contains(typesResp.Msg.GetEventTypes(), "decode-error") {
		t.Fatalf("event types = %v, want joined-room and decode-error", typesResp.Msg.GetEventTypes())
	}

	getResp, err := env.adminEventLog.GetEvent(ctx, connect.NewRequest(&adminv1.GetEventRequest{Sequence: entry.GetSequence()}))
	if err != nil {
		t.Fatalf("GetEvent: %v", err)
	}
	if getResp.Msg.GetEntry().GetSequence() != entry.GetSequence() || getResp.Msg.GetEntry().GetPayloadJson() == "" {
		t.Fatalf("GetEvent entry = %+v, want payload for sequence %s", getResp.Msg.GetEntry(), entry.GetSequence())
	}

	if _, err := env.adminEventLog.GetEvent(ctx, connect.NewRequest(&adminv1.GetEventRequest{Sequence: "9999999"})); errorCode(err) != connect.CodeNotFound {
		t.Fatalf("missing GetEvent code = %v, want not_found", errorCode(err))
	}
	if _, err := env.adminEventLog.GetEvent(ctx, connect.NewRequest(&adminv1.GetEventRequest{Sequence: "not-a-number"})); errorCode(err) != connect.CodeInvalidArgument {
		t.Fatalf("invalid sequence code = %v, want invalid_argument", errorCode(err))
	}
}

func TestRoomDirectoryServiceListRoomGroupsIncludesSidebarItems(t *testing.T) {
	env := newConnectAPITestEnv(t)
	groupID := env.defaultRoomGroupID(t)
	room := env.createJoinedRoom("layout-room")
	link, err := env.core.RoomLayout().CreateSidebarLink(env.ctx, core.SystemActorID, groupID, "Docs", "/docs")
	if err != nil {
		t.Fatalf("CreateSidebarLink: %v", err)
	}

	resp, err := env.directory.ListRoomGroups(withCaller(env.ctx, env.viewer), connect.NewRequest(&apiv1.ListRoomGroupsRequest{}))
	if err != nil {
		t.Fatalf("ListRoomGroups: %v", err)
	}

	group := findDirectoryGroup(resp.Msg.GetGroups(), groupID)
	if group == nil {
		t.Fatalf("group %q missing from response", groupID)
	}
	if !roomGroupItemsContainRoom(group.GetItems(), room.Id) {
		t.Fatalf("room %q missing from group items", room.Id)
	}
	if !roomGroupItemsContainSidebarLink(group.GetItems(), link.Id) {
		t.Fatalf("sidebar link %q missing from group items", link.Id)
	}
	if err := env.core.GrantUserGroupPermission(env.ctx, core.SystemActorID, groupID, env.viewer.Id, core.PermRoomManage); err != nil {
		t.Fatalf("GrantUserGroupPermission room.manage: %v", err)
	}
	resp, err = env.directory.ListRoomGroups(withCaller(env.ctx, env.viewer), connect.NewRequest(&apiv1.ListRoomGroupsRequest{}))
	if err != nil {
		t.Fatalf("ListRoomGroups after room.manage grant: %v", err)
	}
	group = findDirectoryGroup(resp.Msg.GetGroups(), groupID)
	if group == nil {
		t.Fatalf("group %q missing after room.manage grant", groupID)
	}
	if !apiRoomGroupPermissionGranted(group, core.PermRoomManage) {
		t.Fatalf("group room.manage viewer grant = %+v, want granted", group.GetViewerState())
	}
}

func TestAdminRoomLayoutServiceCreateRoomGroupRequiresRoomManage(t *testing.T) {
	env := newConnectAPITestEnv(t)
	member, err := env.core.CreateUser(env.ctx, core.SystemActorID, "layout-member", "Layout Member", "password")
	if err != nil {
		t.Fatalf("CreateUser member: %v", err)
	}

	_, err = env.adminLayout.ListRoomGroups(withCaller(env.ctx, member), connect.NewRequest(&adminv1.ListRoomGroupsRequest{}))
	requireConnectCode(t, err, connect.CodePermissionDenied)

	_, err = env.adminLayout.CreateRoomGroup(withCaller(env.ctx, member), connect.NewRequest(&adminv1.CreateRoomGroupRequest{
		Name:        "Operations",
		Description: "Private operations rooms",
	}))
	requireConnectCode(t, err, connect.CodePermissionDenied)

	if err := env.core.GrantUserPermission(env.ctx, core.SystemActorID, env.viewer.Id, core.PermRoomManage); err != nil {
		t.Fatalf("GrantUserPermission room.manage: %v", err)
	}
	if _, err := env.adminLayout.ListRoomGroups(withCaller(env.ctx, env.viewer), connect.NewRequest(&adminv1.ListRoomGroupsRequest{})); err != nil {
		t.Fatalf("ListRoomGroups: %v", err)
	}
	resp, err := env.adminLayout.CreateRoomGroup(withCaller(env.ctx, env.viewer), connect.NewRequest(&adminv1.CreateRoomGroupRequest{
		Name:        "Operations",
		Description: "Private operations rooms",
	}))
	if err != nil {
		t.Fatalf("CreateRoomGroup: %v", err)
	}
	if resp.Msg.GetGroup().GetName() != "Operations" {
		t.Fatalf("group name = %q, want Operations", resp.Msg.GetGroup().GetName())
	}
	if _, err := env.adminLayout.UpdateRoomGroup(withCaller(env.ctx, env.viewer), connect.NewRequest(&adminv1.UpdateRoomGroupRequest{
		GroupId: resp.Msg.GetGroup().GetId(),
	})); errorCode(err) != connect.CodeInvalidArgument {
		t.Fatalf("empty UpdateRoomGroup code = %v, want invalid argument", errorCode(err))
	}
	partialResp, err := env.adminLayout.UpdateRoomGroup(withCaller(env.ctx, env.viewer), connect.NewRequest(&adminv1.UpdateRoomGroupRequest{
		GroupId:     resp.Msg.GetGroup().GetId(),
		Description: new("Updated operations description"),
	}))
	if err != nil {
		t.Fatalf("partial UpdateRoomGroup: %v", err)
	}
	if got := partialResp.Msg.GetGroup(); got.GetName() != "Operations" || got.GetDescription() != "Updated operations description" {
		t.Fatalf("partial group = %+v, want preserved name and updated description", got)
	}
}

func TestAdminRoomLayoutServiceManagementReadsDoNotRequireDirectoryVisibility(t *testing.T) {
	env := newConnectAPITestEnv(t)
	groupID := env.defaultRoomGroupID(t)
	room, err := env.core.CreateRoom(env.ctx, core.SystemActorID, core.KindChannel, groupID, "private-managed-room", "Private")
	if err != nil {
		t.Fatalf("CreateRoom: %v", err)
	}
	if err := env.core.DenyRoomPermission(env.ctx, core.SystemActorID, room.Id, core.RoleEveryone, core.PermRoomList); err != nil {
		t.Fatalf("DenyRoomPermission room.list: %v", err)
	}
	roleManager, err := env.core.CreateUser(env.ctx, core.SystemActorID, "private-role-manager", "Private Role Manager", "password")
	if err != nil {
		t.Fatalf("CreateUser role manager: %v", err)
	}
	if err := env.core.GrantUserPermission(env.ctx, core.SystemActorID, roleManager.Id, core.PermRoleManage); err != nil {
		t.Fatalf("GrantUserPermission role.manage: %v", err)
	}
	ctx := withCaller(env.ctx, roleManager)
	if _, err := env.directory.GetRoom(ctx, connect.NewRequest(&apiv1.GetRoomRequest{RoomId: room.Id})); errorCode(err) != connect.CodePermissionDenied {
		t.Fatalf("directory GetRoom code = %v, want permission_denied", errorCode(err))
	}
	roomResp, err := env.adminLayout.GetRoom(ctx, connect.NewRequest(&adminv1.GetRoomRequest{RoomId: room.Id}))
	if err != nil {
		t.Fatalf("admin layout GetRoom: %v", err)
	}
	if roomResp.Msg.GetRoom().GetId() != room.Id || roomResp.Msg.GetViewerCanManageRoom() || !roomResp.Msg.GetViewerCanManagePermissions() {
		t.Fatalf("GetRoom response = %+v, want permission-only management access", roomResp.Msg)
	}
	groupResp, err := env.adminLayout.GetRoomGroup(ctx, connect.NewRequest(&adminv1.GetRoomGroupRequest{GroupId: groupID}))
	if err != nil {
		t.Fatalf("admin layout GetRoomGroup role manager: %v", err)
	}
	if groupResp.Msg.GetViewerCanManageGroup() || !groupResp.Msg.GetViewerCanManagePermissions() {
		t.Fatalf("GetRoomGroup role-manager capabilities = %+v", groupResp.Msg)
	}
	if len(groupResp.Msg.GetGroup().GetItems()) != 0 {
		t.Fatalf("GetRoomGroup exposed %d private layout items to role manager", len(groupResp.Msg.GetGroup().GetItems()))
	}

	groupManager, err := env.core.CreateUser(env.ctx, core.SystemActorID, "private-group-manager", "Private Group Manager", "password")
	if err != nil {
		t.Fatalf("CreateUser group manager: %v", err)
	}
	if err := env.core.GrantUserGroupPermission(env.ctx, core.SystemActorID, groupID, groupManager.Id, core.PermRoomManage); err != nil {
		t.Fatalf("GrantUserGroupPermission room.manage: %v", err)
	}
	groupResp, err = env.adminLayout.GetRoomGroup(withCaller(env.ctx, groupManager), connect.NewRequest(&adminv1.GetRoomGroupRequest{GroupId: groupID}))
	if err != nil {
		t.Fatalf("admin layout GetRoomGroup group manager: %v", err)
	}
	if !groupResp.Msg.GetViewerCanManageGroup() || !groupResp.Msg.GetViewerCanManagePermissions() {
		t.Fatalf("GetRoomGroup group-manager capabilities = %+v", groupResp.Msg)
	}
}

func TestAdminRoomLayoutServiceCreateSidebarLinkRequiresRoomManage(t *testing.T) {
	env := newConnectAPITestEnv(t)
	groupID := env.defaultRoomGroupID(t)
	member, err := env.core.CreateUser(env.ctx, core.SystemActorID, "layout-link-member", "Layout Link Member", "password")
	if err != nil {
		t.Fatalf("CreateUser member: %v", err)
	}

	req := &adminv1.CreateSidebarLinkRequest{GroupId: groupID, Label: "Status", Url: "/status"}
	_, err = env.adminLayout.CreateSidebarLink(withCaller(env.ctx, member), connect.NewRequest(req))
	requireConnectCode(t, err, connect.CodePermissionDenied)

	if err := env.core.GrantUserGroupPermission(env.ctx, core.SystemActorID, groupID, env.viewer.Id, core.PermRoomManage); err != nil {
		t.Fatalf("GrantUserGroupPermission room.manage: %v", err)
	}
	resp, err := env.adminLayout.CreateSidebarLink(withCaller(env.ctx, env.viewer), connect.NewRequest(req))
	if err != nil {
		t.Fatalf("CreateSidebarLink: %v", err)
	}
	if resp.Msg.GetSidebarLink().GetUrl() != "/status" {
		t.Fatalf("sidebar link URL = %q, want /status", resp.Msg.GetSidebarLink().GetUrl())
	}
	if _, err := env.adminLayout.UpdateSidebarLink(withCaller(env.ctx, env.viewer), connect.NewRequest(&adminv1.UpdateSidebarLinkRequest{
		LinkId: resp.Msg.GetSidebarLink().GetId(),
	})); errorCode(err) != connect.CodeInvalidArgument {
		t.Fatalf("empty UpdateSidebarLink code = %v, want invalid argument", errorCode(err))
	}
	partialResp, err := env.adminLayout.UpdateSidebarLink(withCaller(env.ctx, env.viewer), connect.NewRequest(&adminv1.UpdateSidebarLinkRequest{
		LinkId: resp.Msg.GetSidebarLink().GetId(),
		Url:    new("/health"),
	}))
	if err != nil {
		t.Fatalf("partial UpdateSidebarLink: %v", err)
	}
	if got := partialResp.Msg.GetSidebarLink(); got.GetLabel() != "Status" || got.GetUrl() != "/health" {
		t.Fatalf("partial sidebar link = %+v, want preserved label and updated URL", got)
	}
}

func TestAdminRoomLayoutServiceRelativePlacements(t *testing.T) {
	env := newConnectAPITestEnv(t)
	firstGroupID := env.defaultRoomGroupID(t)
	if err := env.core.GrantUserPermission(env.ctx, core.SystemActorID, env.viewer.Id, core.PermRoomManage); err != nil {
		t.Fatalf("GrantUserPermission room.manage: %v", err)
	}
	ctx := withCaller(env.ctx, env.viewer)
	groupResp, err := env.adminLayout.CreateRoomGroup(ctx, connect.NewRequest(&adminv1.CreateRoomGroupRequest{Name: "Projects"}))
	if err != nil {
		t.Fatalf("CreateRoomGroup: %v", err)
	}
	secondGroupID := groupResp.Msg.GetGroup().GetId()
	room, err := env.core.CreateRoom(env.ctx, core.SystemActorID, core.KindChannel, secondGroupID, "project-room", "Project Room")
	if err != nil {
		t.Fatalf("CreateRoom: %v", err)
	}
	linkResp, err := env.adminLayout.CreateSidebarLink(ctx, connect.NewRequest(&adminv1.CreateSidebarLinkRequest{
		GroupId: firstGroupID,
		Label:   "Docs",
		Url:     "/docs",
	}))
	if err != nil {
		t.Fatalf("CreateSidebarLink: %v", err)
	}

	moveResp, err := env.adminLayout.MoveSidebarItem(ctx, connect.NewRequest(&adminv1.MoveSidebarItemRequest{
		Item: &adminv1.AdminRoomLayoutItemInput{
			Item: &adminv1.AdminRoomLayoutItemInput_SidebarLinkId{SidebarLinkId: linkResp.Msg.GetSidebarLink().GetId()},
		},
		GroupId: secondGroupID,
		Before: &adminv1.AdminRoomLayoutItemInput{
			Item: &adminv1.AdminRoomLayoutItemInput_RoomId{RoomId: room.GetId()},
		},
	}))
	if err != nil {
		t.Fatalf("MoveSidebarItem: %v", err)
	}
	items := moveResp.Msg.GetGroup().GetItems()
	if len(items) != 2 || items[0].GetSidebarLink().GetId() != linkResp.Msg.GetSidebarLink().GetId() || items[1].GetRoom().GetId() != room.GetId() {
		t.Fatalf("moved sidebar items = %+v, want link before room", items)
	}

	groupMoveResp, err := env.adminLayout.MoveRoomGroup(ctx, connect.NewRequest(&adminv1.MoveRoomGroupRequest{
		GroupId:       secondGroupID,
		BeforeGroupId: &firstGroupID,
	}))
	if err != nil {
		t.Fatalf("MoveRoomGroup: %v", err)
	}
	groups := groupMoveResp.Msg.GetGroups()
	if len(groups) < 2 || groups[0].GetId() != secondGroupID || groups[1].GetId() != firstGroupID {
		t.Fatalf("moved room groups = %+v, want second group before first", groups)
	}
}

// Check the public JSON boundary before any layout mutation can run.
func TestSidebarItemJSONRejectsInvalidReferences(t *testing.T) {
	env := newConnectAPITestEnv(t)
	mux := http.NewServeMux()
	for _, handler := range env.api.Handlers() {
		mux.Handle(handler.ServicePath, handler.Handler)
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mux.ServeHTTP(w, r.WithContext(withCaller(r.Context(), env.viewer)))
	}))
	t.Cleanup(server.Close)
	for _, body := range []string{
		`{"groupId":"group","item":{}}`,
		`{"groupId":"group","item":{"roomId":""}}`,
		`{"groupId":"group","item":{"sidebarLinkId":""}}`,
		`{"groupId":"group","item":{"roomId":"room","sidebarLinkId":"link"}}`,
		`{"groupId":"group","item":{"roomId":"room"},"before":{}}`,
	} {
		t.Run(body, func(t *testing.T) {
			req, err := http.NewRequest(http.MethodPost, server.URL+"/chatto.admin.v1.AdminRoomLayoutService/MoveSidebarItem", strings.NewReader(body))
			if err != nil {
				t.Fatal(err)
			}
			req.Header.Set("Content-Type", "application/json")
			req.Header.Set("Connect-Protocol-Version", "1")
			resp, err := server.Client().Do(req)
			if err != nil {
				t.Fatal(err)
			}
			defer resp.Body.Close()
			if resp.StatusCode != http.StatusBadRequest {
				t.Fatalf("status = %d, want 400", resp.StatusCode)
			}
		})
	}
}

func TestAdminRoomLayoutServiceRejectsIncompleteGroupLayout(t *testing.T) {
	for _, entry := range []*evtv1.SidebarGroupEntry{
		{Kind: evtv1.SidebarGroupEntry_ROOM, Id: "missing-room"},
		{Kind: evtv1.SidebarGroupEntry_SIDEBAR_LINK, Id: "missing-link"},
	} {
		response, err := roomGroupLayoutResponse(&core.AdminRoomGroupLayout{
			Group: &readmodel.RoomGroup{Id: "group", Entries: []*evtv1.SidebarGroupEntry{entry}},
		})
		require.ErrorContains(t, err, "incomplete room group layout")
		require.Nil(t, response)
	}
}

func TestAdminRoomLayoutServiceGetRoomGroupLayout(t *testing.T) {
	env := newConnectAPITestEnv(t)
	c, ctx := env.core, env.ctx
	const system = core.SystemActorID
	group, err := c.RoomLayout().CreateRoomGroup(ctx, system, "Team", "Details")
	require.NoError(t, err)
	target, err := c.RoomLayout().CreateRoomGroup(ctx, system, "Target", "")
	require.NoError(t, err)
	read := func(as context.Context, id string) (*adminv1.AdminRoomLayoutGroup, error) {
		res, err := env.adminLayout.GetRoomGroupLayout(as, connect.NewRequest(&adminv1.GetRoomGroupLayoutRequest{GroupId: id}))
		if err != nil {
			return nil, err
		}
		return res.Msg.Group, nil
	}
	_, err = read(ctx, group.Id)
	requireConnectCode(t, err, connect.CodeUnauthenticated)
	creator := withCaller(ctx, env.viewer)
	_, err = read(creator, "")
	requireConnectCode(t, err, connect.CodeInvalidArgument)
	require.NoError(t, c.GrantUserPermission(ctx, system, env.viewer.Id, core.PermRoleManage))
	_, err = read(creator, group.Id)
	requireConnectCode(t, err, connect.CodePermissionDenied)
	require.NoError(t, c.GrantUserPermission(ctx, system, env.viewer.Id, core.PermRoomCreate))
	create := func(name string) string {
		res, err := env.rooms.CreateRoom(creator, connect.NewRequest(&apiv1.CreateRoomRequest{GroupId: group.Id, Private: true, Name: name}))
		require.NoError(t, err)
		return res.Msg.Room.Id
	}
	named := create("named")
	link, err := c.RoomLayout().CreateSidebarLink(ctx, system, group.Id, "Docs", "/docs")
	require.NoError(t, err)
	unnamed := create("")
	archived := create("archive")
	_, err = env.rooms.ArchiveRoom(creator, connect.NewRequest(&apiv1.ArchiveRoomRequest{RoomId: archived}))
	require.NoError(t, err)
	_, err = read(creator, group.Id)
	requireConnectCode(t, err, connect.CodePermissionDenied)
	manager, err := c.CreateUser(ctx, system, "team-manager", "Team Manager", "password")
	require.NoError(t, err)
	as := withCaller(ctx, manager)
	_, err = c.CreateServerRole(ctx, system, "team-layout", "Team layout", "")
	require.NoError(t, err)
	require.NoError(t, c.AssignServerRole(ctx, system, manager.Id, "team-layout"))
	require.NoError(t, c.GrantGroupPermission(ctx, system, group.Id, "team-layout", core.PermRoomManage))
	require.NoError(t, c.GrantUserGroupPermission(ctx, system, group.Id, manager.Id, core.PermRoomCreate))
	require.NoError(t, c.DenyUserRoomPermission(ctx, system, named, manager.Id, core.PermRoomManage))
	require.NoError(t, c.DenyUserRoomPermission(ctx, system, archived, manager.Id, core.PermRoomManage))
	check := func() {
		t.Helper()
		g, err := read(as, group.Id)
		require.NoError(t, err)
		require.Equal(t, group.Name, g.Name)
		require.Equal(t, group.Description, g.Description)
		require.True(t, g.CanCreateRoom)
		require.Len(t, g.Items, 4)
		for i, id := range []string{named, "", unnamed, archived} {
			item := g.Items[i]
			if id == "" {
				require.Equal(t, link.Id, item.GetSidebarLink().GetId())
				require.Nil(t, item.ViewerCanManageRoom)
				continue
			}
			room := item.GetRoom()
			require.Equal(t, id, room.GetId())
			require.True(t, room.Private)
			require.Equal(t, id == archived, room.Archived)
			require.Equal(t, id == unnamed, room.Name == "")
			require.NotNil(t, item.ViewerCanManageRoom)
			require.Equal(t, id == unnamed, item.GetViewerCanManageRoom())
			fields := room.ProtoReflect().Descriptor().Fields()
			require.Nil(t, fields.ByName("member_ids"))
			require.Nil(t, fields.ByName("member_count"))
			_, err = env.directory.GetRoom(as, connect.NewRequest(&apiv1.GetRoomRequest{RoomId: id}))
			requireConnectCode(t, err, connect.CodePermissionDenied)
		}
	}
	check()
	_, err = env.rooms.UpdateRoom(as, connect.NewRequest(&apiv1.UpdateRoomRequest{RoomId: named, Description: new("denied")}))
	requireConnectCode(t, err, connect.CodePermissionDenied)
	_, err = env.rooms.ArchiveRoom(as, connect.NewRequest(&apiv1.ArchiveRoomRequest{RoomId: named}))
	requireConnectCode(t, err, connect.CodePermissionDenied)
	_, err = env.rooms.UnarchiveRoom(as, connect.NewRequest(&apiv1.UnarchiveRoomRequest{RoomId: archived}))
	requireConnectCode(t, err, connect.CodePermissionDenied)
	_, err = env.rooms.UpdateRoom(as, connect.NewRequest(&apiv1.UpdateRoomRequest{RoomId: unnamed, Description: new("allowed")}))
	require.NoError(t, err)
	_, err = env.rooms.ArchiveRoom(as, connect.NewRequest(&apiv1.ArchiveRoomRequest{RoomId: unnamed}))
	require.NoError(t, err)
	_, err = env.rooms.UnarchiveRoom(as, connect.NewRequest(&apiv1.UnarchiveRoomRequest{RoomId: unnamed}))
	require.NoError(t, err)
	move := func(dest string) error {
		_, err := env.adminLayout.MoveSidebarItem(as, connect.NewRequest(&adminv1.MoveSidebarItemRequest{GroupId: dest, Item: &adminv1.AdminRoomLayoutItemInput{Item: &adminv1.AdminRoomLayoutItemInput_RoomId{RoomId: named}}}))
		return err
	}
	requireConnectCode(t, move(target.Id), connect.CodePermissionDenied)
	require.NoError(t, c.GrantUserGroupPermission(ctx, system, target.Id, manager.Id, core.PermRoomManage))
	empty, err := read(as, target.Id)
	require.NoError(t, err)
	require.Empty(t, empty.Items)
	require.NoError(t, move(target.Id))
	moved, err := read(as, target.Id)
	require.NoError(t, err)
	require.Len(t, moved.Items, 1)
	require.Equal(t, named, moved.Items[0].GetRoom().Id)
	require.Equal(t, new(false), moved.Items[0].ViewerCanManageRoom)
	require.NoError(t, c.GrantUserPermission(ctx, system, manager.Id, core.PermRoomManage))
	require.NoError(t, c.ClearGroupPermissionState(ctx, system, group.Id, "team-layout", core.PermRoomManage))
	_, err = read(as, "missing")
	requireConnectCode(t, err, connect.CodeNotFound)
	_, err = env.adminLayout.MoveSidebarItem(as, connect.NewRequest(&adminv1.MoveSidebarItemRequest{GroupId: group.Id, Item: &adminv1.AdminRoomLayoutItemInput{Item: &adminv1.AdminRoomLayoutItemInput_RoomId{RoomId: named}}, Before: &adminv1.AdminRoomLayoutItemInput{Item: &adminv1.AdminRoomLayoutItemInput_SidebarLinkId{SidebarLinkId: link.Id}}}))
	require.NoError(t, err)
	check()
}
