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
				apiv1connect.MyAccountServiceRemoveVerifiedEmailProcedure,
				apiv1connect.MyAccountServiceStartExternalIdentityLinkProcedure,
				apiv1connect.MyAccountServiceDisconnectExternalIdentityProcedure,
				apiv1connect.MyAccountServiceRequestAccountDeletionProcedure,
				apiv1connect.MyAccountServiceDeleteMyAccountProcedure,
				apiv1connect.ViewerServiceActivatePrivilegedModeProcedure,
				apiv1connect.ViewerServiceActivatePrivilegedRolesProcedure,
				apiv1connect.ViewerServiceDeactivatePrivilegedModeProcedure,
				apiv1connect.BotServiceCreateBotProcedure,
				apiv1connect.ApiKeyServiceCreateApiKeyProcedure,
				apiv1connect.BotServiceCreateBotIncomingWebhookProcedure,
				apiv1connect.BotServiceCreateBotOutboundWebhookProcedure,
				apiv1connect.BotServiceUpdateBotOutboundWebhookProcedure:
				return nil, sessionRequired()
			}
		}
		return next(ctx, req)
	}
}

type apiKeyService struct{ api *API }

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

func apiPersonalKey(k core.PersonalKey) *apiv1.ApiKey {
	m := &apiv1.ApiKey{Id: k.ID, Name: k.Name, CreatedAt: timestamppb.New(k.CreatedAt), ProtectedRoleNames: k.Roles}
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

func (s *apiKeyService) ListApiKeys(ctx context.Context, req *connect.Request[apiv1.ListApiKeysRequest]) (*connect.Response[apiv1.ListApiKeysResponse], error) {
	if id := req.Msg.GetBotUserId(); id != "" {
		caller, err := requireCaller(ctx)
		if err != nil {
			return nil, err
		}
		bot, err := s.api.core.GetBot(ctx, caller.UserID, id)
		if err != nil {
			return nil, err
		}
		s.api.core.HydrateBotCredentialUsage(ctx, bot)
		return connect.NewResponse(&apiv1.ListApiKeysResponse{Keys: apiBotKeys(bot)}), nil
	}
	personal := req.Msg.GetPersonal()
	if personal == nil {
		return nil, invalidArgument("key owner is required")
	}
	caller, err := personalKeyOwner(ctx, personal.ExpectedUserId)
	if err != nil {
		return nil, err
	}
	keys, err := s.api.core.ListPersonalKeys(ctx, caller.UserID)
	if err != nil {
		return nil, err
	}
	res := &apiv1.ListApiKeysResponse{AvailableProtectedRoleNames: s.api.core.ProtectedRoles(caller.UserID)}
	for _, k := range keys {
		res.Keys = append(res.Keys, apiPersonalKey(k))
	}
	return connect.NewResponse(res), nil
}

func (s *apiKeyService) CreateApiKey(ctx context.Context, req *connect.Request[apiv1.CreateApiKeyRequest]) (*connect.Response[apiv1.CreateApiKeyResponse], error) {
	if id := req.Msg.GetBotUserId(); id != "" {
		caller, err := requireCaller(ctx)
		if err != nil {
			return nil, err
		}
		issued, err := s.api.core.CreateBotAPIKey(ctx, caller.UserID, id, req.Msg.Name)
		if err != nil {
			return nil, err
		}
		return issuedKeyResponse(apiBotAPIKeyByID(apiBotKeys(issued.Bot), issued.KeyID), issued.Credential), nil
	}
	personal := req.Msg.GetPersonal()
	if personal == nil {
		return nil, invalidArgument("key owner is required")
	}
	caller, err := personalKeyOwner(ctx, personal.ExpectedUserId)
	if err != nil {
		return nil, err
	}
	cred, _ := authctx.CredentialForContext(ctx)
	if cred.OAuthClientID != "" {
		return nil, sessionRequired()
	}
	if err := s.api.requireFreshCredential(ctx, caller, personal.CurrentPassword); err != nil {
		return nil, err
	}
	var expiry time.Time
	if ts := personal.ExpiresAt; ts != nil {
		if !ts.IsValid() || ts.AsTime().IsZero() {
			return nil, invalidArgument("invalid expiry")
		}
		expiry = ts.AsTime()
	}
	key, secret, err := s.api.core.CreatePersonalKey(ctx, caller.UserID, req.Msg.Name, expiry, personal.ProtectedRoleNames)
	if err != nil {
		return nil, err
	}
	return issuedKeyResponse(apiPersonalKey(key), secret), nil
}

func issuedKeyResponse(key *apiv1.ApiKey, secret string) *connect.Response[apiv1.CreateApiKeyResponse] {
	res := connect.NewResponse(&apiv1.CreateApiKeyResponse{Key: key, Secret: secret})
	res.Header().Set("Cache-Control", "no-store")
	return res
}

func (s *apiKeyService) RevokeApiKey(ctx context.Context, req *connect.Request[apiv1.RevokeApiKeyRequest]) (*connect.Response[apiv1.RevokeApiKeyResponse], error) {
	if id := req.Msg.GetBotUserId(); id != "" {
		caller, err := requireCaller(ctx)
		if err != nil {
			return nil, err
		}
		if _, err := s.api.core.RevokeBotAPIKey(ctx, caller.UserID, id, req.Msg.KeyId); err != nil {
			return nil, err
		}
		return connect.NewResponse(&apiv1.RevokeApiKeyResponse{}), nil
	}
	personal := req.Msg.GetPersonal()
	if personal == nil {
		return nil, invalidArgument("key owner is required")
	}
	caller, err := personalKeyOwner(ctx, personal.ExpectedUserId)
	if err != nil {
		return nil, err
	}
	if err := s.api.core.RevokePersonalKey(ctx, caller.UserID, req.Msg.KeyId); err != nil {
		return nil, err
	}
	return connect.NewResponse(&apiv1.RevokeApiKeyResponse{}), nil
}

func apiBotKeys(bot *core.Bot) []*apiv1.ApiKey {
	keys := make([]*apiv1.ApiKey, 0, len(bot.APIKeys))
	for _, key := range bot.APIKeys {
		mapped := &apiv1.ApiKey{Id: key.ID, Name: key.Name, CreatedAt: timestamppb.New(key.CreatedAt)}
		switch key.LastUsedState {
		case core.BotCredentialLastUsedNoUseRecorded:
			mapped.LastUsedState = apiv1.CredentialLastUsedState_CREDENTIAL_LAST_USED_STATE_NO_USE_RECORDED
		case core.BotCredentialLastUsedRecorded:
			mapped.LastUsedState = apiv1.CredentialLastUsedState_CREDENTIAL_LAST_USED_STATE_RECORDED
			mapped.LastUsedAt = timestamppb.New(key.LastUsedAt)
		case core.BotCredentialLastUsedUnavailable:
			mapped.LastUsedState = apiv1.CredentialLastUsedState_CREDENTIAL_LAST_USED_STATE_UNAVAILABLE
		}
		keys = append(keys, mapped)
	}
	return keys
}
