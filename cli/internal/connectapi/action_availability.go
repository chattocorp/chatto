package connectapi

import (
	"context"
	"time"

	"github.com/chattocorp/chatto/cli/internal/core"
	apiv1 "github.com/chattocorp/chatto/cli/internal/pb/chatto/api/v1"
	"google.golang.org/protobuf/types/known/timestamppb"
)

// accountActions describes the actions available to the viewer. Account
// commands recheck the relevant rules before they make a change.
func accountActions(ctx context.Context, api *API, account core.ViewerAccount, canDelete bool, lastChange time.Time) (*apiv1.AccountActions, error) {
	username := &apiv1.UsernameChangeAvailability{State: apiv1.UsernameChangeAvailability_STATE_ALLOWED}
	if account.UsernameManaged {
		username.State = apiv1.UsernameChangeAvailability_STATE_PROVIDER_MANAGED
	}
	displayName := apiv1.DisplayNameChangeAvailability_DISPLAY_NAME_CHANGE_AVAILABILITY_ALLOWED
	if account.DisplayNameManaged {
		displayName = apiv1.DisplayNameChangeAvailability_DISPLAY_NAME_CHANGE_AVAILABILITY_PROVIDER_MANAGED
	}
	if !lastChange.IsZero() && time.Now().Before(lastChange.Add(core.LoginChangeCooldown)) {
		bypass, err := api.core.CanManageUserAccounts(ctx, account.User.Id)
		if err != nil {
			return nil, err
		}
		if !bypass {
			username.AvailableAt = timestamppb.New(lastChange.Add(core.LoginChangeCooldown))
		}
	}
	password := apiv1.PasswordChangeAvailability_PASSWORD_CHANGE_AVAILABILITY_ALLOWED
	if !api.config.Auth.DirectLoginOrDefault() {
		password = apiv1.PasswordChangeAvailability_PASSWORD_CHANGE_AVAILABILITY_DIRECT_LOGIN_DISABLED
	}
	deletion := apiv1.AccountDeletionAvailability_ACCOUNT_DELETION_AVAILABILITY_ALLOWED
	if !canDelete {
		deletion = apiv1.AccountDeletionAvailability_ACCOUNT_DELETION_AVAILABILITY_PERMISSION_DENIED
	}
	if account.User.IsBot {
		password = apiv1.PasswordChangeAvailability_PASSWORD_CHANGE_AVAILABILITY_UNSUPPORTED_ACCOUNT
		deletion = apiv1.AccountDeletionAvailability_ACCOUNT_DELETION_AVAILABILITY_UNSUPPORTED_ACCOUNT
	}
	return &apiv1.AccountActions{ChangeUsername: username, ChangePassword: password.Enum(), DeleteAccount: deletion.Enum(), ChangeDisplayName: displayName.Enum()}, nil
}

// disconnectAvailability gives configured restrictions precedence over the
// last-method check. Each listed identity has its own resource-scoped decision.
func disconnectAvailability(api *API, identity core.ExternalIdentity, identities []core.ExternalIdentity, hasPassword bool) apiv1.DisconnectEligibility {
	if api.core.IdentityUnlinkDisabled(identity) {
		return apiv1.DisconnectEligibility_DISCONNECT_ELIGIBILITY_DISABLED_BY_OPERATOR
	}
	if !api.externalIdentitySignInPolicy().CanDisconnect(identity.SubjectHash, identities, hasPassword) {
		return apiv1.DisconnectEligibility_DISCONNECT_ELIGIBILITY_LAST_ENABLED_SIGN_IN_METHOD
	}
	return apiv1.DisconnectEligibility_DISCONNECT_ELIGIBILITY_ALLOWED
}
