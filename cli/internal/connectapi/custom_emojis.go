// SPDX-FileCopyrightText: 2026-present Chatto contributors
//
// SPDX-License-Identifier: AGPL-3.0-or-later

package connectapi

import (
	"context"
	"errors"
	"image"
	"math"
	"regexp"
	"strconv"
	"unicode"
	"unicode/utf8"

	"connectrpc.com/connect"
	"github.com/chattocorp/chatto/cli/internal/core"
	"github.com/chattocorp/chatto/cli/internal/messagemarkdown"
	apiv1 "github.com/chattocorp/chatto/cli/internal/pb/chatto/api/v1"
	projectionv1 "github.com/chattocorp/chatto/cli/internal/pb/chatto/core/projection/v1"
)

type customEmojiService struct{ api *API }

func (a *API) emojiDisplay(ctx context.Context, row *projectionv1.CustomEmojiSnapshot) *apiv1.CustomEmojiDisplay {
	url := func(id string) string { return a.absolutizeServerURL(ctx, "/assets/emoji/"+row.Id+"/"+id) }
	out := &apiv1.CustomEmojiDisplay{Name: row.Name, ImageUrl: url(row.Images.Image.Id)}
	if still := row.Images.Still; still != nil {
		out.StillUrl = new(url(still.Id))
	}
	return out
}

var shortcode = regexp.MustCompile(":[A-Za-z0-9_-]{2,64}:")

func emojiWord(r rune) bool {
	return r == '_' || unicode.IsLetter(r) || unicode.IsNumber(r) || unicode.IsMark(r)
}

func (a *API) profileEmojis(ctx context.Context, profile *apiv1.ServerPublicProfile) []*apiv1.CustomEmojiDisplay {
	seen := map[string]bool{}
	var out []*apiv1.CustomEmojiDisplay
	scan := func(text string) {
		for _, span := range shortcode.FindAllStringIndex(text, -1) {
			start, end := span[0], span[1]
			left, _ := utf8.DecodeLastRuneInString(text[:start])
			right, _ := utf8.DecodeRuneInString(text[end:])
			if emojiWord(left) || emojiWord(right) {
				continue
			}
			row := a.core.ResolveCustomEmoji(text[start+1 : end-1])
			if row != nil && !seen[row.Id] {
				seen[row.Id] = true
				out = append(out, a.emojiDisplay(ctx, row))
			}
		}
	}
	scan(profile.GetDescription())
	welcome := profile.GetWelcomeMessage()
	messagemarkdown.WalkEmojiText([]byte(welcome), func(i, j int) { scan(welcome[i:j]) })
	return out
}

func (s *customEmojiService) resource(ctx context.Context, row *projectionv1.CustomEmojiSnapshot, viewer string, manager bool) *apiv1.CustomEmoji {
	out := &apiv1.CustomEmoji{Id: row.Id, Display: s.api.emojiDisplay(ctx, row), CreatedAt: row.CreatedAt, SelectionAvailability: apiv1.CustomEmojiSelectionAvailability_CUSTOM_EMOJI_SELECTION_AVAILABILITY_ALLOWED}
	if core.ReservedEmojiName(row.Name) {
		out.SelectionAvailability = apiv1.CustomEmojiSelectionAvailability_CUSTOM_EMOJI_SELECTION_AVAILABILITY_BUILTIN_CONFLICT
	}
	if row.CreatorId != "" {
		out.CreatorId = new(row.CreatorId)
	}
	if manager || viewer == row.CreatorId {
		out.ReplaceImageAvailability = apiv1.CustomEmojiReplaceImageAvailability_CUSTOM_EMOJI_REPLACE_IMAGE_AVAILABILITY_ALLOWED.Enum()
		out.DeleteAvailability = apiv1.CustomEmojiDeleteAvailability_CUSTOM_EMOJI_DELETE_AVAILABILITY_ALLOWED.Enum()
	} else {
		out.ReplaceImageAvailability = apiv1.CustomEmojiReplaceImageAvailability_CUSTOM_EMOJI_REPLACE_IMAGE_AVAILABILITY_PERMISSION_DENIED.Enum()
		out.DeleteAvailability = apiv1.CustomEmojiDeleteAvailability_CUSTOM_EMOJI_DELETE_AVAILABILITY_PERMISSION_DENIED.Enum()
	}
	return out
}

func emojiSource(upload *apiv1.CustomEmojiUpload) core.EmojiSource {
	src := core.EmojiSource{Data: upload.GetSource().GetImage()}
	if crop := upload.GetCrop(); crop != nil {
		x, y, size := int(crop.Left), int(crop.Top), int(crop.Side)
		src.Crop = &image.Rectangle{Min: image.Pt(x, y), Max: image.Pt(x+size, y+size)}
	}
	return src
}

func (s *customEmojiService) viewer(ctx context.Context) (string, bool, error) {
	caller, err := requireCaller(ctx)
	if err != nil {
		return "", false, err
	}
	manager, err := s.api.core.HasServerPermission(ctx, caller.UserID, core.PermEmojiManage)
	return caller.UserID, manager, err
}

func (s *customEmojiService) ListCustomEmojis(ctx context.Context, req *connect.Request[apiv1.ListCustomEmojisRequest]) (*connect.Response[apiv1.ListCustomEmojisResponse], error) {
	viewer, manager, err := s.viewer(ctx)
	c := s.api.core
	if err != nil {
		return nil, err
	}
	rows, next := c.CustomEmojis(req.Msg.AfterId, nil)
	out := make([]*apiv1.CustomEmoji, 0, len(rows))
	for _, row := range rows {
		out = append(out, s.resource(ctx, row, viewer, manager))
	}
	return connect.NewResponse(&apiv1.ListCustomEmojisResponse{Emojis: out, NextAfterId: next}), nil
}

func (s *customEmojiService) GetCustomEmoji(ctx context.Context, req *connect.Request[apiv1.GetCustomEmojiRequest]) (*connect.Response[apiv1.GetCustomEmojiResponse], error) {
	viewer, manager, err := s.viewer(ctx)
	c := s.api.core
	if err != nil {
		return nil, err
	}
	row := c.CustomEmoji(req.Msg.CustomEmojiId)
	if row == nil {
		return nil, core.ErrNotFound
	}
	return connect.NewResponse(&apiv1.GetCustomEmojiResponse{Emoji: s.resource(ctx, row, viewer, manager)}), nil
}

func (s *customEmojiService) BatchGetCustomEmojis(ctx context.Context, req *connect.Request[apiv1.BatchGetCustomEmojisRequest]) (*connect.Response[apiv1.BatchGetCustomEmojisResponse], error) {
	viewer, manager, err := s.viewer(ctx)
	c := s.api.core
	if err != nil {
		return nil, err
	}
	if len(req.Msg.CustomEmojiIds) == 0 || len(req.Msg.CustomEmojiIds) > 100 {
		return nil, invalidArgument("expected 1 to 100 emoji IDs")
	}
	rows, _ := c.CustomEmojis("", req.Msg.CustomEmojiIds)
	out := make([]*apiv1.CustomEmoji, 0, len(rows))
	for _, row := range rows {
		out = append(out, s.resource(ctx, row, viewer, manager))
	}
	return connect.NewResponse(&apiv1.BatchGetCustomEmojisResponse{Emojis: out}), nil
}

// Only uploads expose the account-specific retry time.
func emojiUploadError(err error) error {
	if limited, ok := errors.AsType[*core.RateLimitedError](err); ok {
		result := connect.NewError(connect.CodeResourceExhausted, core.ErrRateLimited)
		result.Meta().Set("Retry-After", strconv.Itoa(max(1, int(math.Ceil(limited.RetryAfter.Seconds())))))
		return result
	}
	return err
}

func (s *customEmojiService) CreateCustomEmoji(ctx context.Context, req *connect.Request[apiv1.CreateCustomEmojiRequest]) (*connect.Response[apiv1.CreateCustomEmojiResponse], error) {
	viewer, manager, err := s.viewer(ctx)
	c := s.api.core
	if err != nil {
		return nil, err
	}
	row, err := c.UploadCustomEmoji(ctx, viewer, "", req.Msg.Name, emojiSource(req.Msg.Image))
	if err != nil {
		return nil, emojiUploadError(err)
	}
	return connect.NewResponse(&apiv1.CreateCustomEmojiResponse{Emoji: s.resource(ctx, row, viewer, manager)}), nil
}

func (s *customEmojiService) ReplaceCustomEmojiImage(ctx context.Context, req *connect.Request[apiv1.ReplaceCustomEmojiImageRequest]) (*connect.Response[apiv1.ReplaceCustomEmojiImageResponse], error) {
	viewer, manager, err := s.viewer(ctx)
	c := s.api.core
	if err != nil {
		return nil, err
	}
	row, err := c.UploadCustomEmoji(ctx, viewer, req.Msg.CustomEmojiId, "", emojiSource(req.Msg.Image))
	if err != nil {
		return nil, emojiUploadError(err)
	}
	return connect.NewResponse(&apiv1.ReplaceCustomEmojiImageResponse{Emoji: s.resource(ctx, row, viewer, manager)}), nil
}

func (s *customEmojiService) DeleteCustomEmoji(ctx context.Context, req *connect.Request[apiv1.DeleteCustomEmojiRequest]) (*connect.Response[apiv1.DeleteCustomEmojiResponse], error) {
	caller, err := requireCaller(ctx)
	if err != nil {
		return nil, err
	}
	c := s.api.core
	if err := c.DeleteCustomEmoji(ctx, caller.UserID, req.Msg.CustomEmojiId); err != nil {
		return nil, err
	}
	return connect.NewResponse(&apiv1.DeleteCustomEmojiResponse{}), nil
}
