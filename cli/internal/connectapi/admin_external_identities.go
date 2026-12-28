package connectapi

import (
	"context"
	"strings"

	"connectrpc.com/connect"
	"github.com/chattocorp/chatto/cli/internal/config"
	"github.com/chattocorp/chatto/cli/internal/core"
	adminv1 "github.com/chattocorp/chatto/cli/internal/pb/chatto/admin/v1"
)

type adminExternalIdentityService struct{ api *API }

func (a *API) linkVerifiedIdentity(ctx context.Context, userID, providerID, subject string) (core.ExternalIdentity, error) {
	if strings.TrimSpace(subject) == "" {
		return core.ExternalIdentity{}, core.ErrInvalidArgument
	}
	provider, ok := a.authProvider(providerID)
	if !ok {
		return core.ExternalIdentity{}, core.ErrNotFound
	}
	issuer := externalIdentityProviderIssuer(provider)
	return a.core.LinkExternalIdentityAs(ctx, core.SystemActorID, provider.ID, provider.Type, issuer, subject, userID)
}

// externalIdentitySignInPolicy describes configuration, without contacting an
// external provider or assuming it is reachable. Provider labels and historic
// provider IDs are not part of identity ownership.
func (a *API) externalIdentitySignInPolicy() core.ExternalIdentitySignInPolicy {
	policy := core.ExternalIdentitySignInPolicy{PasswordLoginEnabled: a.config.Auth.DirectLoginOrDefault()}
	for _, provider := range a.config.Auth.Providers {
		policy.Issuers = append(policy.Issuers, externalIdentityProviderIssuer(provider))
	}
	return policy
}

func externalIdentityProviderIssuer(provider config.AuthProviderConfig) string {
	if provider.Type == config.AuthProviderTypeOpenIDConnect {
		return provider.IssuerURL
	}
	return provider.ID
}

func adminExternalIdentity(identity core.ExternalIdentity, policy core.ExternalIdentitySignInPolicy) *adminv1.UserExternalIdentity {
	return &adminv1.UserExternalIdentity{
		ProviderId: identity.ProviderID, ProviderType: identity.ProviderType,
		Issuer: identity.Issuer, Subject: identity.Subject, SubjectHash: identity.SubjectHash,
		LoginAvailable: policy.AllowsIdentity(identity),
	}
}

func (s *adminExternalIdentityService) ListUserExternalIdentities(ctx context.Context, req *connect.Request[adminv1.ListUserExternalIdentitiesRequest]) (*connect.Response[adminv1.ListUserExternalIdentitiesResponse], error) {
	if err := requireSystem(ctx); err != nil {
		return nil, err
	}
	identities, err := s.api.core.ExternalIdentitiesForUser(ctx, req.Msg.GetUserId())
	if err != nil {
		return nil, err
	}
	policy := s.api.externalIdentitySignInPolicy()
	rows := make([]*adminv1.UserExternalIdentity, 0, len(identities))
	for _, identity := range identities {
		rows = append(rows, adminExternalIdentity(identity, policy))
	}
	return connect.NewResponse(&adminv1.ListUserExternalIdentitiesResponse{Identities: rows}), nil
}

func (s *adminExternalIdentityService) LinkUserExternalIdentity(ctx context.Context, req *connect.Request[adminv1.LinkUserExternalIdentityRequest]) (*connect.Response[adminv1.LinkUserExternalIdentityResponse], error) {
	if err := requireSystem(ctx); err != nil {
		return nil, err
	}
	identity, err := s.api.linkVerifiedIdentity(ctx, req.Msg.GetUserId(), req.Msg.GetProviderId(), req.Msg.GetSubject())
	if err != nil {
		return nil, err
	}
	return connect.NewResponse(&adminv1.LinkUserExternalIdentityResponse{
		Identity: adminExternalIdentity(identity, s.api.externalIdentitySignInPolicy()),
	}), nil
}

func (s *adminExternalIdentityService) UnlinkUserExternalIdentity(ctx context.Context, req *connect.Request[adminv1.UnlinkUserExternalIdentityRequest]) (*connect.Response[adminv1.UnlinkUserExternalIdentityResponse], error) {
	if err := requireSystem(ctx); err != nil {
		return nil, err
	}
	if err := s.api.core.DisconnectExternalIdentityAs(ctx, core.SystemActorID, req.Msg.GetUserId(), req.Msg.GetSubjectHash(), s.api.externalIdentitySignInPolicy()); err != nil {
		return nil, err
	}
	return connect.NewResponse(&adminv1.UnlinkUserExternalIdentityResponse{}), nil
}
