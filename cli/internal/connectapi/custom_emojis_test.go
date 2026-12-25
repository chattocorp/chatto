// SPDX-FileCopyrightText: 2026-present Chatto contributors
//
// SPDX-License-Identifier: AGPL-3.0-or-later

package connectapi

import (
	"connectrpc.com/connect"
	"github.com/chattocorp/chatto/cli/internal/core"
	apiv1 "github.com/chattocorp/chatto/cli/internal/pb/chatto/api/v1"
	configv1 "github.com/chattocorp/chatto/cli/internal/pb/chatto/config/v1"
	evtv1 "github.com/chattocorp/chatto/cli/internal/pb/chatto/core/evt/v1"
	discoveryv1 "github.com/chattocorp/chatto/cli/internal/pb/chatto/discovery/v1"
	"github.com/stretchr/testify/require"
	"testing"
	"time"
)

func TestStatusEmojiRefFromStoredSelection(t *testing.T) {
	require.Nil(t, coreCustomStatusToAPI(&evtv1.CustomUserStatus{}))
	status := coreCustomStatusToAPI(&evtv1.CustomUserStatus{Emoji: "💬", CustomEmojiId: new("em"), Text: "Away"})
	require.Equal(t, "em", status.GetEmojiRef().GetCustomEmojiId())
	require.Empty(t, status.GetEmojiRef().GetUnicode())
}

func TestEmojiUploadError(t *testing.T) {
	for delay, seconds := range map[time.Duration]string{0: "1", 1500 * time.Millisecond: "2"} {
		var mapped *connect.Error
		require.ErrorAs(t, emojiUploadError(&core.RateLimitedError{RetryAfter: delay}), &mapped)
		require.Equal(t, connect.CodeResourceExhausted, mapped.Code())
		require.Equal(t, seconds, mapped.Meta().Get("Retry-After"))
	}
	require.ErrorIs(t, emojiUploadError(core.ErrEmojiNameTaken), core.ErrEmojiNameTaken)
}

func TestCustomEmojiService(t *testing.T) {
	e := newConnectAPITestEnv(t)
	s := customEmojiService{api: e.api}
	ctx := withCaller(e.ctx, e.viewer)
	id := e.viewer.Id
	image := &apiv1.CustomEmojiUpload{Source: &apiv1.ImageUpload{Image: connectAPITestPNG(), Filename: "private.png"}}
	create := func(name string) (*connect.Response[apiv1.CreateCustomEmojiResponse], error) {
		return s.CreateCustomEmoji(ctx, connect.NewRequest(&apiv1.CreateCustomEmojiRequest{Name: name, Image: image}))
	}
	_, err := create("ChattoWave")
	require.ErrorIs(t, err, core.ErrPermissionDenied)
	require.NoError(t, e.core.GrantUserPermission(ctx, core.SystemActorID, id, core.PermEmojiCreate))
	_, err = create("HeArT")
	require.ErrorIs(t, err, core.ErrEmojiNameTaken)
	res, err := create("ChattoWave")
	require.NoError(t, err)
	row := res.Msg.Emoji
	require.Equal(t, id, row.GetCreatorId())
	require.Equal(t, apiv1.CustomEmojiSelectionAvailability_CUSTOM_EMOJI_SELECTION_AVAILABILITY_ALLOWED, row.SelectionAvailability)
	_, err = create("chattowave")
	require.ErrorIs(t, err, core.ErrEmojiNameTaken)
	_, err = create("OtherEmoji")
	require.NoError(t, err)
	profile := &apiv1.ServerPublicProfile{Description: new(":chattowave:"), WelcomeMessage: new(":ChattoWave: \u0060:OtherEmoji:\u0060 [label](https://local/:OtherEmoji:)")}
	require.NoError(t, e.core.ConfigModel().SetServerConfig(ctx, core.SystemActorID, &configv1.ServerConfig{Description: profile.GetDescription(), WelcomeMessage: profile.GetWelcomeMessage()}))
	discovery := serverDiscoveryService{api: e.api}
	public, err := discovery.GetServer(e.ctx, connect.NewRequest(&discoveryv1.GetServerRequest{}))
	require.NoError(t, err)
	require.Len(t, public.Msg.CustomEmojis, 1)
	require.Equal(t, "ChattoWave", public.Msg.CustomEmojis[0].Name)
	require.Len(t, e.api.profileEmojis(ctx, profile), 1)
	profile.WelcomeMessage = new("> [:OtherEmoji:](https://local)")
	require.Len(t, e.api.profileEmojis(ctx, profile), 2)
	list, err := s.ListCustomEmojis(ctx, connect.NewRequest(&apiv1.ListCustomEmojisRequest{}))
	require.NoError(t, err)
	require.Len(t, list.Msg.Emojis, 2)
	batch, err := s.BatchGetCustomEmojis(ctx, connect.NewRequest(&apiv1.BatchGetCustomEmojisRequest{CustomEmojiIds: []string{row.Id, "missing", row.Id}}))
	require.NoError(t, err)
	require.Len(t, batch.Msg.Emojis, 1)
	stored := e.core.CustomEmoji(row.Id).Images.Image
	require.Empty(t, stored.Filename)
	data, mime, err := e.core.ReadEmojiImage(ctx, row.Id, stored.Id)
	require.NoError(t, err)
	require.NotEmpty(t, data)
	require.Equal(t, "image/png", mime)
	status, err := e.account.SetCustomStatus(ctx, connect.NewRequest(&apiv1.SetCustomStatusRequest{EmojiRef: &apiv1.EmojiRef{Value: &apiv1.EmojiRef_CustomEmojiId{CustomEmojiId: row.Id}}, Text: "Hello"}))
	require.NoError(t, err)
	require.Equal(t, row.Id, status.Msg.Status.EmojiRef.GetCustomEmojiId())
	owner, err := e.core.GetUser(ctx, id)
	require.NoError(t, err)
	require.Empty(t, owner.GetCustomStatus().GetEmoji())
	require.Equal(t, row.Id, owner.GetCustomStatus().GetCustomEmojiId())
	require.NoError(t, e.core.DenyUserPermission(ctx, core.SystemActorID, id, core.PermEmojiCreate))
	_, err = create("AnotherEmoji")
	require.ErrorIs(t, err, core.ErrPermissionDenied)
	changed, err := s.ReplaceCustomEmojiImage(ctx, connect.NewRequest(&apiv1.ReplaceCustomEmojiImageRequest{CustomEmojiId: row.Id, Image: image}))
	require.NoError(t, err)
	require.NotEqual(t, row.Display.ImageUrl, changed.Msg.Emoji.Display.ImageUrl)
	_, _, err = e.core.ReadEmojiImage(ctx, row.Id, stored.Id)
	require.ErrorIs(t, err, core.ErrNotFound)
	_, err = s.DeleteCustomEmoji(ctx, connect.NewRequest(&apiv1.DeleteCustomEmojiRequest{CustomEmojiId: row.Id}))
	require.NoError(t, err)
	_, err = s.GetCustomEmoji(ctx, connect.NewRequest(&apiv1.GetCustomEmojiRequest{CustomEmojiId: row.Id}))
	require.ErrorIs(t, err, core.ErrNotFound)
	require.Nil(t, e.core.ResolveCustomEmoji("chattowave"))
}
