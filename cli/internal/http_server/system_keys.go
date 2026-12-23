package http_server

import (
	"net/http"
	"net/netip"
	"strings"

	"github.com/chattocorp/chatto/cli/internal/config"
	"github.com/chattocorp/chatto/cli/internal/connectapi"
	"github.com/chattocorp/chatto/cli/internal/pb/chatto/admin/v1/adminv1connect"
	"github.com/chattocorp/chatto/cli/internal/pb/chatto/api/v1/apiv1connect"
	"github.com/gin-gonic/gin"
)

// System is opt-in per procedure, including within administrative services.
// Public, account-relative and newly added procedures are denied by default.
func allowsSystemKey(procedure string) bool {
	switch procedure {
	case adminv1connect.AdminUserServiceListMembersProcedure,
		adminv1connect.AdminImportServiceImportUserProcedure,
		adminv1connect.AdminImportServiceImportUserAvatarProcedure,
		adminv1connect.AdminImportServiceImportRoomProcedure,
		adminv1connect.AdminImportServiceImportRoomEventProcedure,
		adminv1connect.AdminImportServiceImportMessageProcedure,
		adminv1connect.AdminImportServiceImportMessagesProcedure,
		adminv1connect.AdminImportServiceImportMessageChangeProcedure,
		adminv1connect.AdminImportServiceImportReactionProcedure,
		adminv1connect.AdminImportServiceImportReactionChangesProcedure,
		apiv1connect.AssetUploadServiceCreateUploadProcedure,
		apiv1connect.AssetUploadServiceGetUploadProcedure,
		apiv1connect.AssetUploadServiceUploadChunkProcedure,
		apiv1connect.AssetUploadServiceCompleteUploadProcedure,
		apiv1connect.AssetUploadServiceCancelUploadProcedure,
		adminv1connect.AdminUserServiceCreateUserProcedure,
		adminv1connect.AdminUserServiceAddVerifiedEmailProcedure,
		adminv1connect.AdminUserServiceGetLoginPolicyProcedure,
		adminv1connect.AdminUserServiceDeleteUserProcedure,
		adminv1connect.AdminExternalIdentityServiceLinkUserExternalIdentityProcedure,
		adminv1connect.AdminExternalIdentityServiceUnlinkUserExternalIdentityProcedure,
		adminv1connect.AdminExternalIdentityServiceListUserExternalIdentitiesProcedure,
		adminv1connect.AdminRoomServiceListRoomsProcedure,
		apiv1connect.RoomServiceCreateRoomProcedure,
		apiv1connect.RoomServiceAddMemberProcedure,
		apiv1connect.UserServiceUpdateUserProfileProcedure,
		adminv1connect.AdminUserServiceGetMemberProcedure,
		adminv1connect.AdminUserServiceBatchGetMembersProcedure,
		adminv1connect.AdminUserServiceGetUserRoleAssignmentsProcedure,
		adminv1connect.AdminUserServiceAssignRoleProcedure,
		adminv1connect.AdminUserServiceRevokeRoleProcedure,
		adminv1connect.AdminUserServiceChangeUserPasswordProcedure,
		adminv1connect.AdminUserServiceClearUsernameCooldownProcedure,
		adminv1connect.AdminRoleServiceListRolesProcedure,
		adminv1connect.AdminRoomLayoutServiceGetRoomProcedure,
		apiv1connect.MessageServiceGetMessageProcedure,
		apiv1connect.MessageServiceBatchGetMessagesProcedure:
		return true
	}
	return connectapi.DevelopmentSeedProcedure != "" && procedure == connectapi.DevelopmentSeedProcedure
}

// A reserved bearer may never fall back to another credential or enter a
// non-Connect authentication flow. Check all values before parsing the token.
func hasSystemBearer(r *http.Request) bool {
	for _, value := range r.Header.Values("Authorization") {
		if scheme, token, ok := strings.Cut(value, " "); ok && strings.EqualFold(scheme, "Bearer") && strings.HasPrefix(strings.TrimSpace(token), config.SystemKeyPrefix) {
			return true
		}
	}
	return false
}

func (s *HTTPServer) authenticateSystemKey(r *http.Request, procedure string) (string, bool) {
	values := r.Header.Values("Authorization")
	if len(values) != 1 || len(r.Header.Values("Origin")) != 0 || len(r.Header.Values(connectapi.RealtimeMinimumCursorHeader)) != 0 || !allowsSystemKey(procedure) {
		return "", false
	}
	token, ok := strings.CutPrefix(values[0], "Bearer ")
	if !ok {
		return "", false
	}
	client, ok := systemClientAddress(r, s.systemKeys)
	if !ok {
		return "", false
	}
	return s.systemKeys.Authenticate(token, client)
}

// Never fall back to the proxy address. A trusted proxy must supply one
// sanitized chain and overwrite the original scheme. Only a loopback hop
// from a local TLS terminator may carry the credential in cleartext.
func systemClientAddress(r *http.Request, keys config.SystemKeys) (netip.Addr, bool) {
	var invalid netip.Addr
	remote, err := netip.ParseAddrPort(r.RemoteAddr)
	if err != nil || remote.Addr().Zone() != "" {
		return invalid, false
	}
	peer := remote.Addr().Unmap()
	if r.TLS == nil && !peer.IsLoopback() {
		return invalid, false
	}
	if !keys.TrustedProxy(peer) {
		for header := range r.Header {
			name := strings.ToLower(header)
			if name == "forwarded" || name == "x-real-ip" || strings.HasPrefix(name, "x-forwarded-") {
				return invalid, false
			}
		}
		return peer, true
	}
	chain := r.Header.Values("X-Forwarded-For")
	scheme := r.Header.Values("X-Forwarded-Proto")
	if len(r.Header.Values("Forwarded")) != 0 || len(chain) != 1 || len(scheme) != 1 || scheme[0] != "https" {
		return invalid, false
	}
	var client netip.Addr
	// Validate even the part to the left of the first untrusted hop.
	for hop := range strings.SplitSeq(chain[0], ",") {
		addr, err := netip.ParseAddr(strings.TrimSpace(hop))
		if err != nil || addr.Zone() != "" {
			return invalid, false
		}
		if !keys.TrustedProxy(addr) {
			client = addr.Unmap()
		}
	}
	return client, client.IsValid()
}

func restrictSystemBearer(c *gin.Context) {
	if hasSystemBearer(c.Request) && !strings.HasPrefix(c.Request.URL.Path, connectAPIPrefix+"/") {
		c.AbortWithStatus(http.StatusUnauthorized)
		return
	}
	c.Next()
}
