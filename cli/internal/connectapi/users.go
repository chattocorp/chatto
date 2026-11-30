package connectapi

import (
	"context"

	"github.com/chattocorp/chatto/cli/internal/readmodel"

	"github.com/chattocorp/chatto/cli/internal/core"
	apiv1 "github.com/chattocorp/chatto/cli/internal/pb/chatto/api/v1"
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
	avatarURL, err := userAvatarURL(ctx, api, user.GetId(), avatar)
	if err != nil {
		return nil, err
	}
	if avatarURL != "" {
		summary.AvatarUrl = new(api.absolutizeServerURL(ctx, avatarURL))
		// Profile views show the avatar larger than lists do.
		largeURL, err := userAvatarURL(ctx, api, user.GetId(), squareAvatar(largeAvatarSize))
		if err != nil {
			return nil, err
		}
		summary.AvatarUrlLarge = new(api.absolutizeServerURL(ctx, largeURL))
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

// userAvatarURL returns the user's avatar URL at the given transform, or at
// defaultAvatarSize when avatar is nil. It returns "" without an avatar.
func userAvatarURL(ctx context.Context, api *API, userID string, avatar *apiv1.ImageTransformOptions) (string, error) {
	if avatar == nil {
		avatar = squareAvatar(defaultAvatarSize)
	}

	width, height := int(avatar.GetWidth()), int(avatar.GetHeight())
	fit := "cover"
	if avatar.GetFit() == apiv1.ImageFitMode_IMAGE_FIT_MODE_CONTAIN {
		fit = "contain"
	}
	return api.core.GetUserAvatarURL(ctx, userID, &width, &height, fit)
}
