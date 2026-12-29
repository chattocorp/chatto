package connectapi

import (
	"context"
	"strings"

	"connectrpc.com/connect"
	"github.com/chattocorp/chatto/cli/internal/core"
	adminv1 "github.com/chattocorp/chatto/cli/internal/pb/chatto/admin/v1"
)

type adminExternalIdentityService struct{ api *API }

func (a *API) linkVerifiedIdentity(ctx context.Context, actorID, userID, providerID, subject string) (core.ExternalIdentity, error) {
	if strings.TrimSpace(subject) == "" {
		return core.ExternalIdentity{}, core.ErrInvalidArgument
	}
	provider, ok := a.authProvider(providerID)
	if !ok {
		return core.ExternalIdentity{}, core.ErrNotFound
	}
	issuer := externalIdentityProviderIssuer(provider)
	return a.core.LinkExternalIdentityAs(ctx, actorID, provider.ID, provider.Type, issuer, subject, userID)
}

func adminExternalIdentity(identity core.ExternalIdentity, policy core.ExternalIdentitySignInPolicy) *adminv1.UserExternalIdentity {
	return &adminv1.UserExternalIdentity{
		ProviderId: identity.ProviderID, ProviderType: identity.ProviderType,
		Issuer: identity.Issuer, Subject: identity.Subject, SubjectHash: identity.SubjectHash,
		LoginAvailable: policy.AllowsIdentity(identity),
	}
}

func (s *adminExternalIdentityService) ListUserExternalIdentities(ctx context.Context, req *connect.Request[adminv1.ListUserExternalIdentitiesRequest]) (*connect.Response[adminv1.ListUserExternalIdentitiesResponse], error) {
	caller, err := requireCaller(ctx)
	if err != nil {
		return nil, err
	}
	if err := s.api.core.RequireIdentityManager(ctx, caller.UserID); err != nil {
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
	caller, err := requireCaller(ctx)
	if err != nil {
		return nil, err
	}
	if err := s.api.requireIdentityChange(ctx, caller, req.Msg.GetUserId()); err != nil {
		return nil, err
	}
	identity, err := s.api.linkVerifiedIdentity(ctx, caller.UserID, req.Msg.GetUserId(), req.Msg.GetProviderId(), req.Msg.GetSubject())
	if err != nil {
		return nil, err
	}
	return connect.NewResponse(&adminv1.LinkUserExternalIdentityResponse{
		Identity: adminExternalIdentity(identity, s.api.externalIdentitySignInPolicy()),
	}), nil
}

func (s *adminExternalIdentityService) UnlinkUserExternalIdentity(ctx context.Context, req *connect.Request[adminv1.UnlinkUserExternalIdentityRequest]) (*connect.Response[adminv1.UnlinkUserExternalIdentityResponse], error) {
	caller, err := requireCaller(ctx)
	if err != nil {
		return nil, err
	}
	if err := s.api.requireIdentityChange(ctx, caller, req.Msg.GetUserId()); err != nil {
		return nil, err
	}
	if err := s.api.core.DisconnectExternalIdentityAs(ctx, caller.UserID, req.Msg.GetUserId(), req.Msg.GetSubjectHash(), s.api.externalIdentitySignInPolicy()); err != nil {
		return nil, err
	}
	return connect.NewResponse(&adminv1.UnlinkUserExternalIdentityResponse{}), nil
}

func (a *API) requireIdentityChange(ctx context.Context, caller Caller, target string) error {
	if caller.UserID == strings.TrimSpace(target) {
		return core.ErrPermissionDenied
	}
	if err := a.core.RequireIdentityManager(ctx, caller.UserID); err != nil {
		return err
	}
	return a.requireFreshCredential(ctx, caller, "")
}
