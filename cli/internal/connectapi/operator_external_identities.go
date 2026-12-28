package connectapi

import (
	"context"

	"connectrpc.com/connect"
	"github.com/chattocorp/chatto/cli/internal/core"
	operatorv1 "github.com/chattocorp/chatto/cli/internal/pb/chatto/operator/v1"
)

func (s *operatorUserService) ListUserExternalIdentities(ctx context.Context, req *connect.Request[operatorv1.ListUserExternalIdentitiesRequest]) (*connect.Response[operatorv1.ListUserExternalIdentitiesResponse], error) {
	identities, err := s.api.core.ExternalIdentitiesForUser(ctx, req.Msg.GetUserId())
	if err != nil {
		return nil, err
	}
	policy := s.api.externalIdentitySignInPolicy()
	rows := make([]*operatorv1.UserExternalIdentity, 0, len(identities))
	for _, identity := range identities {
		rows = append(rows, operatorExternalIdentity(identity, policy))
	}
	return connect.NewResponse(&operatorv1.ListUserExternalIdentitiesResponse{Identities: rows}), nil
}

func (s *operatorUserService) LinkUserExternalIdentity(ctx context.Context, req *connect.Request[operatorv1.LinkUserExternalIdentityRequest]) (*connect.Response[operatorv1.LinkUserExternalIdentityResponse], error) {
	identity, err := s.api.linkVerifiedIdentity(ctx, req.Msg.GetUserId(), req.Msg.GetProviderId(), req.Msg.GetSubject())
	if err != nil {
		return nil, err
	}
	return connect.NewResponse(&operatorv1.LinkUserExternalIdentityResponse{
		Identity: operatorExternalIdentity(identity, s.api.externalIdentitySignInPolicy()),
	}), nil
}

func (s *operatorUserService) UnlinkUserExternalIdentity(ctx context.Context, req *connect.Request[operatorv1.UnlinkUserExternalIdentityRequest]) (*connect.Response[operatorv1.UnlinkUserExternalIdentityResponse], error) {
	if err := s.api.core.DisconnectExternalIdentityAs(ctx, core.SystemActorID, req.Msg.GetUserId(), req.Msg.GetSubjectHash(), s.api.externalIdentitySignInPolicy()); err != nil {
		return nil, err
	}
	return connect.NewResponse(&operatorv1.UnlinkUserExternalIdentityResponse{}), nil
}

func operatorExternalIdentity(identity core.ExternalIdentity, policy core.ExternalIdentitySignInPolicy) *operatorv1.UserExternalIdentity {
	return &operatorv1.UserExternalIdentity{
		ProviderId: identity.ProviderID, ProviderType: identity.ProviderType,
		Issuer: identity.Issuer, Subject: identity.Subject, SubjectHash: identity.SubjectHash,
		LoginAvailable: policy.AllowsIdentity(identity),
	}
}
