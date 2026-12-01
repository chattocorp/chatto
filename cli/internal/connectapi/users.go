package connectapi

import (
	"context"
	"fmt"

	"github.com/chattocorp/chatto/cli/internal/readmodel"

	"github.com/chattocorp/chatto/cli/internal/core"
	apiv1 "github.com/chattocorp/chatto/cli/internal/pb/chatto/api/v1"
	evtv1 "github.com/chattocorp/chatto/cli/internal/pb/chatto/core/evt/v1"
)

type userService struct {
	api *API
}

func userSummary(ctx context.Context, api *API, user *readmodel.User, avatar *apiv1.ImageTransformOptions) (*apiv1.User, error) {
	presence, err := api.core.GetUserPresence(ctx, user.GetId())
	if err != nil {
		return nil, err
	}
	return userSummaryWithPresence(ctx, api, user, avatar, presence)
}

func requiredUserSummary(ctx context.Context, api *API, user *readmodel.User) (*apiv1.User, error) {
	if user == nil {
		return nil, core.ErrNotFound
	}
	return userSummary(ctx, api, user, nil)
}

func userSummaryWithPresence(ctx context.Context, api *API, user *readmodel.User, avatar *apiv1.ImageTransformOptions, presence string) (*apiv1.User, error) {
	summary := &apiv1.User{
		Id:             user.GetId(),
		Login:          user.GetLogin(),
		DisplayName:    user.GetDisplayName(),
		Deleted:        user.GetDeleted(),
		Deactivated:    user.GetDeactivated(),
		PresenceStatus: corePresenceStatusToAPI(presence),
		CustomStatus:   coreCustomStatusToAPI(user.GetCustomStatus()),
	}
	if user.GetIsBot() && !user.GetDeleted() {
		summary.Bot = &apiv1.BotInfo{OwnerUserId: user.GetBotOwnerUserId()}
	}
	if user.GetBio() != "" {
		bio := user.GetBio()
		summary.Bio = &bio
	}
	timezone := ""
	if settings, err := api.core.GetUserSettings(ctx, user.GetId()); err == nil && settings != nil && settings.GetShareTimezone() {
		timezone = settings.GetTimezone()
	}
	if timezone != "" {
		summary.Timezone = &timezone
	}
	if err := setUserAvatarURLs(ctx, api, summary, avatar); err != nil {
		return nil, err
	}
	return summary, nil
}

// Avatar sizes in pixels. Stored avatars can be up to 512 px, so responses
// send signed transform URLs instead of the stored image.
const (
	// listAvatarSize is the avatar size for lists, timelines, calls, and
	// realtime payloads.
	listAvatarSize = 96
	// defaultAvatarSize is used when a response does not choose a size.
	defaultAvatarSize = 192
	// largeAvatarSize is the size of User.avatar_url_large for profile views.
	largeAvatarSize = 512
)

// squareAvatar returns transform options for a square, cropped avatar.
func squareAvatar(size int32) *apiv1.ImageTransformOptions {
	return &apiv1.ImageTransformOptions{Width: size, Height: size, Fit: apiv1.ImageFitMode_IMAGE_FIT_MODE_COVER}
}

// setUserAvatarURLs reads the user's avatar record once and sets both avatar
// URLs with setAvatarURLsFromRecord. It leaves both unset without an avatar.
func setUserAvatarURLs(ctx context.Context, api *API, summary *apiv1.User, avatar *apiv1.ImageTransformOptions) error {
	record, err := api.core.GetUserAvatar(ctx, summary.GetId())
	if err != nil {
		return err
	}
	return setAvatarURLsFromRecord(ctx, api, summary, record, avatar)
}

// setAvatarURLsFromRecord sets summary.AvatarUrl at the given transform (at
// defaultAvatarSize when avatar is nil) and summary.AvatarUrlLarge for profile
// views, from an avatar record. A nil record leaves both unset. Every response
// that includes a User sets both through this function, so the API never sends
// the stored image.
func setAvatarURLsFromRecord(ctx context.Context, api *API, summary *apiv1.User, record *evtv1.AssetRecord, avatar *apiv1.ImageTransformOptions) error {
	if record == nil {
		return nil
	}
	if avatar == nil {
		avatar = squareAvatar(defaultAvatarSize)
	}
	assetKey := core.ServerAssetDeliveryKey(record)
	if assetKey == "" {
		return fmt.Errorf("unknown avatar asset type")
	}
	fit := "cover"
	if avatar.GetFit() == apiv1.ImageFitMode_IMAGE_FIT_MODE_CONTAIN {
		fit = "contain"
	}
	url := api.core.GetTransformedServerAssetURL(assetKey, int(avatar.GetWidth()), int(avatar.GetHeight()), fit)
	summary.AvatarUrl = new(api.absolutizeServerURL(ctx, url))
	largeURL := api.core.GetTransformedServerAssetURL(assetKey, largeAvatarSize, largeAvatarSize, "cover")
	summary.AvatarUrlLarge = new(api.absolutizeServerURL(ctx, largeURL))
	return nil
}
