package connectapi

import (
	"context"

	"connectrpc.com/connect"
	"github.com/chattocorp/chatto/cli/internal/core"
	apiv1 "github.com/chattocorp/chatto/cli/internal/pb/chatto/api/v1"
	evtv1 "github.com/chattocorp/chatto/cli/internal/pb/chatto/core/evt/v1"
)

func (s *messageService) FetchLinkPreview(ctx context.Context, req *connect.Request[apiv1.FetchLinkPreviewRequest]) (*connect.Response[apiv1.FetchLinkPreviewResponse], error) {
	if _, err := requireCaller(ctx); err != nil {
		return nil, err
	}

	preview, err := s.api.core.GetLinkPreview(ctx, req.Msg.Url)
	if err != nil {
		return nil, err
	}
	if preview == nil {
		return connect.NewResponse(&apiv1.FetchLinkPreviewResponse{}), nil
	}
	if req.Msg.GetOmitPreviewToken() {
		return connect.NewResponse(&apiv1.FetchLinkPreviewResponse{
			Preview: apiLinkPreview(ctx, s.api, preview),
		}), nil
	}
	tokenURL := preview.GetUrl()
	if tokenURL == "" {
		tokenURL = req.Msg.Url
	}
	token, err := s.api.core.CreateLinkPreviewToken(ctx, tokenURL)
	if err != nil {
		return nil, err
	}

	return connect.NewResponse(&apiv1.FetchLinkPreviewResponse{
		Preview:      apiLinkPreview(ctx, s.api, preview),
		PreviewToken: token,
	}), nil
}

func apiLinkPreview(ctx context.Context, api *API, preview *evtv1.LinkPreview) *apiv1.LinkPreview {
	if preview == nil {
		return nil
	}

	imageAssetID := preview.GetImageAssetId()
	imageAssetKey := imageAssetID
	if image := preview.GetImageAsset(); image != nil && image.GetId() != "" {
		imageAssetID = image.GetId()
		imageAssetKey = core.ServerAssetDeliveryKey(image)
	}

	imageURL := ""
	if imageAssetKey != "" {
		imageURL = api.absolutizeMediaURL(ctx, api.core.GetTransformedServerAssetURL(imageAssetKey, 600, 314, "contain"))
	}

	out := &apiv1.LinkPreview{
		Url: preview.GetUrl(),
	}
	if title := preview.GetTitle(); title != "" {
		out.Title = new(title)
	}
	if description := preview.GetDescription(); description != "" {
		out.Description = new(description)
	}
	if imageURL != "" {
		out.ImageUrl = new(imageURL)
	}
	if imageAssetID != "" {
		out.ImageAssetId = new(imageAssetID)
	}
	if siteName := preview.GetSiteName(); siteName != "" {
		out.SiteName = new(siteName)
	}
	if embedType := preview.GetEmbedType(); embedType != "" {
		out.EmbedType = new(embedType)
	}
	if embedID := preview.GetEmbedId(); embedID != "" {
		out.EmbedId = new(embedID)
	}
	if socialPost := preview.GetSocialPost(); socialPost != nil {
		out.SocialPost = apiSocialPostPreview(ctx, api, socialPost, 0)
	}
	out.Media = apiMediaPreview(ctx, api, preview.GetMedia())
	return out
}

// apiMediaPreview maps a stored media preview to untransformed public server
// asset URLs. An image transform would drop the animation of a GIF.
func apiMediaPreview(ctx context.Context, api *API, media *evtv1.MediaPreview) *apiv1.MediaPreview {
	if media == nil || media.GetOriginal().GetId() == "" {
		return nil
	}
	mapped := &apiv1.MediaPreview{
		Url:         api.absolutizeMediaURL(ctx, serverAssetURL(media.GetOriginal())),
		Width:       media.GetWidth(),
		Height:      media.GetHeight(),
		Animated:    media.GetAnimated(),
		ContentType: media.GetOriginal().GetContentType(),
	}
	video := media.GetVideo()
	if video.GetId() == "" && core.LinkPreviewMediaHasVideo(media) {
		// The message can be older than the conversion of its GIF.
		video = api.core.LinkPreviewVideo(ctx, media.GetOriginal().GetId())
	}
	if video.GetId() != "" {
		mapped.VideoUrl = new(api.absolutizeMediaURL(ctx, serverAssetURL(video)))
	}
	return mapped
}

// serverAssetURL returns the untransformed public URL of a server asset.
func serverAssetURL(asset *evtv1.AssetRecord) string {
	return "/assets/server/" + core.ServerAssetDeliveryKey(asset)
}

func apiSocialPostPreview(ctx context.Context, api *API, socialPost *evtv1.SocialPostPreview, quoteDepth int) *apiv1.SocialPostPreview {
	if socialPost == nil {
		return nil
	}
	mapped := &apiv1.SocialPostPreview{
		Provider:       socialPost.GetProvider(),
		Text:           socialPost.GetText(),
		PublishedAt:    socialPost.GetPublishedAt(),
		ContentWarning: optionalString(socialPost.GetContentWarning()),
		Url:            socialPost.GetUrl(),
	}
	if author := socialPost.GetAuthor(); author != nil {
		mapped.Author = &apiv1.SocialPostAuthor{
			DisplayName: author.GetDisplayName(),
			Handle:      author.GetHandle(),
		}
		mapped.Author.AvatarUrl, mapped.Author.AvatarAssetId = linkPreviewAsset(ctx, api, author.GetAvatarAsset(), listAvatarSize, listAvatarSize, "cover")
	}
	if external := socialPost.GetExternalLink(); external != nil {
		mapped.ExternalLink = &apiv1.SocialPostExternalLink{
			Url:         external.GetUrl(),
			Title:       optionalString(external.GetTitle()),
			Description: optionalString(external.GetDescription()),
		}
		mapped.ExternalLink.ImageUrl, mapped.ExternalLink.ImageAssetId = linkPreviewAsset(ctx, api, external.GetImageAsset(), 600, 314, "contain")
	}
	for _, image := range socialPost.GetImages() {
		imageURL, assetID := linkPreviewAsset(ctx, api, image.GetAsset(), 600, 600, "contain")
		if imageURL == nil || assetID == nil {
			continue
		}
		mapped.Images = append(mapped.Images, &apiv1.SocialPostImage{
			Url: *imageURL, AssetId: *assetID, Alt: optionalString(image.GetAlt()),
			Width: optionalUint32(image.GetWidth()), Height: optionalUint32(image.GetHeight()),
		})
	}
	if quoteDepth == 0 {
		mapped.QuotedPost = apiSocialPostPreview(ctx, api, socialPost.GetQuotedPost(), quoteDepth+1)
	}
	return mapped
}

func linkPreviewAsset(ctx context.Context, api *API, asset *evtv1.AssetRecord, width, height int, fit string) (*string, *string) {
	if asset == nil || asset.GetId() == "" {
		return nil, nil
	}
	assetID := asset.GetId()
	url := api.absolutizeMediaURL(ctx, api.core.GetTransformedServerAssetURL(core.ServerAssetDeliveryKey(asset), width, height, fit))
	if url == "" {
		return nil, &assetID
	}
	return &url, &assetID
}

func optionalString(value string) *string {
	if value == "" {
		return nil
	}
	return &value
}

func optionalUint32(value uint32) *uint32 {
	if value == 0 {
		return nil
	}
	return &value
}
