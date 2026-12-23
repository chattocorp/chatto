package connectapi

import (
	"context"
	"errors"
	"time"

	"connectrpc.com/connect"
	"github.com/chattocorp/chatto/cli/internal/authctx"
	"github.com/chattocorp/chatto/cli/internal/core"
	apiv1 "github.com/chattocorp/chatto/cli/internal/pb/chatto/api/v1"
	"github.com/chattocorp/chatto/cli/internal/pb/chatto/api/v1/apiv1connect"
	"google.golang.org/protobuf/types/known/timestamppb"
)

func sessionRequired() error {
	return connect.NewError(connect.CodePermissionDenied, errors.New("a human session is required"))
}

// Keep account recovery, privileged mode and credential delegation behind a
// session even when the key holder has the owner override.
func personalKeyInterceptor(next connect.UnaryFunc) connect.UnaryFunc {
	return func(ctx context.Context, req connect.AnyRequest) (connect.AnyResponse, error) {
		if cred, ok := authctx.CredentialForContext(ctx); ok && cred.Kind == authctx.RuntimeCredentialKindPersonalAPIKey {
			switch req.Spec().Procedure {
			case apiv1connect.PushNotificationServiceSubscribeProcedure,
				apiv1connect.MyAccountServiceChangePasswordProcedure,
				apiv1connect.MyAccountServiceRequestEmailVerificationProcedure,
				apiv1connect.MyAccountServiceConfirmEmailVerificationProcedure,
				apiv1connect.MyAccountServiceSetPrimaryEmailProcedure,
				apiv1connect.MyAccountServiceStartExternalIdentityLinkProcedure,
				apiv1connect.MyAccountServiceDisconnectExternalIdentityProcedure,
				apiv1connect.MyAccountServiceRequestAccountDeletionProcedure,
				apiv1connect.MyAccountServiceDeleteMyAccountProcedure,
				apiv1connect.ViewerServiceActivatePrivilegedModeProcedure,
				apiv1connect.ViewerServiceActivatePrivilegedRolesProcedure,
				apiv1connect.ViewerServiceDeactivatePrivilegedModeProcedure,
				apiv1connect.BotServiceCreateBotProcedure,
				apiv1connect.BotServiceCreateBotApiKeyProcedure,
				apiv1connect.BotServiceCreateBotIncomingWebhookProcedure,
				apiv1connect.BotServiceCreateBotOutboundWebhookProcedure,
				apiv1connect.BotServiceUpdateBotOutboundWebhookProcedure:
				return nil, sessionRequired()
			}
		}
		return next(ctx, req)
	}
}

func personalKeyOwner(ctx context.Context, expected string) (Caller, error) {
	caller, err := requireCaller(ctx)
	if err != nil {
		return Caller{}, err
	}
	cred, ok := authctx.CredentialForContext(ctx)
	if !ok || !cred.Kind.IsSession() || caller.Kind != authctx.PrincipalHuman {
		return Caller{}, sessionRequired()
	}
	return caller, requireExpectedUser(caller, expected)
}

func apiPersonalKey(k core.PersonalKey) *apiv1.PersonalApiKey {
	m := &apiv1.PersonalApiKey{Id: k.ID, Name: k.Name, CreatedAt: timestamppb.New(k.CreatedAt), ProtectedRoleNames: k.Roles}
	if !k.ExpiresAt.IsZero() {
		m.ExpiresAt = timestamppb.New(k.ExpiresAt)
	}
	switch {
	case !k.UsageAvailable:
		m.LastUsedState = apiv1.CredentialLastUsedState_CREDENTIAL_LAST_USED_STATE_UNAVAILABLE
	case k.LastUsedAt.IsZero():
		m.LastUsedState = apiv1.CredentialLastUsedState_CREDENTIAL_LAST_USED_STATE_NO_USE_RECORDED
	default:
		m.LastUsedState = apiv1.CredentialLastUsedState_CREDENTIAL_LAST_USED_STATE_RECORDED
		m.LastUsedAt = timestamppb.New(k.LastUsedAt)
	}
	return m
}

func (s *accountService) ListPersonalApiKeys(ctx context.Context, req *connect.Request[apiv1.ListPersonalApiKeysRequest]) (*connect.Response[apiv1.ListPersonalApiKeysResponse], error) {
	caller, err := personalKeyOwner(ctx, req.Msg.ExpectedUserId)
	if err != nil {
		return nil, err
	}
	keys, err := s.api.core.ListPersonalKeys(ctx, caller.UserID)
	if err != nil {
		return nil, err
	}
	res := &apiv1.ListPersonalApiKeysResponse{AvailableProtectedRoleNames: s.api.core.ProtectedRoles(caller.UserID)}
	for _, k := range keys {
		res.Keys = append(res.Keys, apiPersonalKey(k))
	}
	return connect.NewResponse(res), nil
}

func (s *accountService) CreatePersonalApiKey(ctx context.Context, req *connect.Request[apiv1.CreatePersonalApiKeyRequest]) (*connect.Response[apiv1.CreatePersonalApiKeyResponse], error) {
	caller, err := personalKeyOwner(ctx, req.Msg.ExpectedUserId)
	if err != nil {
		return nil, err
	}
	cred, _ := authctx.CredentialForContext(ctx)
	if cred.OAuthClientID != "" {
		return nil, sessionRequired()
	}
	if err := s.api.requireFreshCredential(ctx, caller, req.Msg.CurrentPassword); err != nil {
		return nil, err
	}
	var expiry time.Time
	if ts := req.Msg.ExpiresAt; ts != nil {
		if !ts.IsValid() || ts.AsTime().IsZero() {
			return nil, invalidArgument("invalid expiry")
		}
		expiry = ts.AsTime()
	}
	key, secret, err := s.api.core.CreatePersonalKey(ctx, caller.UserID, req.Msg.Name, expiry, req.Msg.ProtectedRoleNames)
	if err != nil {
		return nil, err
	}
	res := connect.NewResponse(&apiv1.CreatePersonalApiKeyResponse{Key: apiPersonalKey(key), ApiKey: secret})
	res.Header().Set("Cache-Control", "no-store")
	return res, nil
}

func (s *accountService) RevokePersonalApiKey(ctx context.Context, req *connect.Request[apiv1.RevokePersonalApiKeyRequest]) (*connect.Response[apiv1.RevokePersonalApiKeyResponse], error) {
	caller, err := personalKeyOwner(ctx, req.Msg.ExpectedUserId)
	if err != nil {
		return nil, err
	}
	if err := s.api.core.RevokePersonalKey(ctx, caller.UserID, req.Msg.KeyId); err != nil {
		return nil, err
	}
	return connect.NewResponse(&apiv1.RevokePersonalApiKeyResponse{}), nil
}
