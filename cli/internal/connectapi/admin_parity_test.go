package connectapi

import (
	"testing"

	"connectrpc.com/authn"
	"connectrpc.com/connect"
	"github.com/chattocorp/chatto/cli/internal/authctx"
	"github.com/chattocorp/chatto/cli/internal/core"
	admin "github.com/chattocorp/chatto/cli/internal/pb/chatto/admin/v1"
	"github.com/stretchr/testify/require"
)

// No core is installed. Every credential must be rejected before lookup.
func TestAdminParityAccountDenials(t *testing.T) {
	users := adminUserManagementService{}
	imports := adminImportService{}
	links := adminExternalIdentityService{}
	rooms := adminRoomService{}
	for _, kind := range []authctx.RuntimeCredentialKind{authctx.RuntimeCredentialKindBearerToken, authctx.RuntimeCredentialKindPersonalAPIKey, authctx.RuntimeCredentialKindBotAPIKey} {
		t.Run(string(kind), func(t *testing.T) {
			ctx := authctx.WithCredential(t.Context(), authctx.RuntimeCredential{Kind: kind, Handle: "test", UserID: "account", PrivilegedRoles: []string{core.RoleOwner}})
			principal, state := authctx.PrincipalForContext(ctx)
			require.Equal(t, authctx.PrincipalValid, state)
			ctx = authn.SetInfo(ctx, principal)
			denied := func(_ any, err error) { t.Helper(); require.ErrorIs(t, err, core.ErrPermissionDenied) }
			denied(imports.ImportUser(ctx, connect.NewRequest(&admin.ImportUserRequest{})))
			denied(imports.ImportUserAvatar(ctx, connect.NewRequest(&admin.ImportUserAvatarRequest{})))
			denied(imports.ImportRoom(ctx, connect.NewRequest(&admin.ImportRoomRequest{})))
			denied(imports.ImportRoomEvent(ctx, connect.NewRequest(&admin.ImportRoomEventRequest{})))
			denied(imports.ImportMessage(ctx, connect.NewRequest(&admin.ImportMessageRequest{})))
			denied(imports.ImportMessages(ctx, connect.NewRequest(&admin.ImportMessagesRequest{})))
			denied(imports.ImportMessageChange(ctx, connect.NewRequest(&admin.ImportMessageChangeRequest{})))
			denied(imports.ImportReaction(ctx, connect.NewRequest(&admin.ImportReactionRequest{})))
			denied(imports.ImportReactionChanges(ctx, connect.NewRequest(&admin.ImportReactionChangesRequest{})))
			denied(users.CreateUser(ctx, connect.NewRequest(&admin.CreateUserRequest{})))
			denied(users.GetLoginPolicy(ctx, connect.NewRequest(&admin.GetLoginPolicyRequest{})))
			denied(users.AddVerifiedEmail(ctx, connect.NewRequest(&admin.AddVerifiedEmailRequest{})))
			denied(users.GetMember(ctx, connect.NewRequest(&admin.GetMemberRequest{Target: &admin.GetMemberRequest_VerifiedEmail{VerifiedEmail: "test@example.org"}})))
			denied(links.ListUserExternalIdentities(ctx, connect.NewRequest(&admin.ListUserExternalIdentitiesRequest{})))
			denied(links.LinkUserExternalIdentity(ctx, connect.NewRequest(&admin.LinkUserExternalIdentityRequest{})))
			denied(links.UnlinkUserExternalIdentity(ctx, connect.NewRequest(&admin.UnlinkUserExternalIdentityRequest{})))
			denied(rooms.ListRooms(ctx, connect.NewRequest(&admin.ListRoomsRequest{})))
		})
	}
}
