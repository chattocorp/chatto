// SPDX-License-Identifier: AGPL-3.0-or-later

package connectapi

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"time"

	"github.com/chattocorp/chatto/cli/internal/authctx"
	"github.com/chattocorp/chatto/cli/internal/core"
	apiv1 "github.com/chattocorp/chatto/cli/internal/pb/chatto/api/v1"
	realtimev1 "github.com/chattocorp/chatto/cli/internal/pb/chatto/realtime/v1"
)

// RealtimeReadTagHeader identifies reusable responses at one catch-up boundary.
const RealtimeReadTagHeader = "Chatto-Realtime-Read-Tag"

// The random key lasts for one API instance. Restarts, mixed-version reads,
// replica changes and session changes all require ordinary reconciliation.
func (a *API) checkpointScope(ctx context.Context, userID string) string {
	credential, ok := authctx.CredentialForContext(ctx)
	if !ok || credential.UserID != userID || credential.PrivilegedModeExpiresAt.After(time.Now()) || a.checkpointKey == "" {
		return ""
	}
	mac := hmac.New(sha256.New, []byte(a.checkpointKey))
	mac.Write([]byte(userID + "\x00" + string(credential.Kind) + "\x00" + credential.Handle))
	return base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
}

func readTag(scope, cursor string) string {
	mac := hmac.New(sha256.New, []byte(scope))
	mac.Write([]byte(cursor))
	return base64.RawURLEncoding.EncodeToString(mac.Sum(nil)[:16])
}

// ValidateRealtimeState only grants reuse on an uninterrupted, empty replay.
// There is no auxiliary checkpoint work for clients that did not opt in.
func (a *API) ValidateRealtimeState(ctx context.Context, userID string, boundary uint64, previous string, caught *realtimev1.RealtimeCaughtUp) {
	scope := a.checkpointScope(ctx, userID)
	if scope == "" {
		return
	}
	ctx, cancel := context.WithTimeout(ctx, 250*time.Millisecond)
	defer cancel()
	token, current := a.core.RealtimeCheckpoint(ctx, userID, scope, boundary, previous)
	if token != "" {
		caught.StateCheckpoint = &realtimev1.RealtimeStateCheckpoint{Token: token, ReadTag: readTag(scope, caught.Cursor)}
	}
	caught.StateCurrent = current
}

// Do not certify a response whose meaning can change just because time passes.
// Badge sources expire independently of the notification list. The response
// does not carry their deadlines, so a lit badge requires a fresh read.
func reusableResponse(response any, now time.Time) bool {
	roomSafe := func(row *apiv1.RoomWithViewerState) bool {
		v := row.GetViewerState()
		return v != nil && !v.GetHasUnread() && v.GetSlowModeNextPostAt() == nil && v.GetInvitation() == nil
	}
	switch r := response.(type) {
	case *apiv1.GetServerProfileResponse, *apiv1.GetRuntimeConfigResponse:
		return true
	case *apiv1.GetViewerResponse:
		return !r.GetPrivilegedMode().GetActive() &&
			!r.GetViewerState().GetHasUnreadRooms() &&
			!r.GetCapabilities().GetHasUnreadFollowedThreads() &&
			r.GetUser().GetActions().GetChangeUsername().GetAvailableAt() == nil
	case *apiv1.ListRoomsResponse:
		for _, row := range r.GetRooms() {
			if !roomSafe(row) {
				return false
			}
		}
	case *apiv1.ListRoomGroupsResponse:
		for _, group := range r.GetGroups() {
			for _, item := range group.GetItems() {
				if room := item.GetRoom(); room != nil && !roomSafe(room) {
					return false
				}
			}
		}
	case *apiv1.ListNotificationOccurrencesResponse:
		expiry := r.GetNextExpiryAt()
		return expiry == nil || expiry.AsTime().After(now.Add(core.RealtimeCheckpointLifetime))
	default:
		return false
	}
	return true
}
