// SPDX-FileCopyrightText: 2026-present Chatto contributors
//
// SPDX-License-Identifier: AGPL-3.0-or-later

package core

import (
	"bytes"
	"image"
	"image/color"
	"image/gif"
	"testing"
	"time"

	"github.com/chattocorp/chatto/cli/internal/config"
	"github.com/chattocorp/chatto/cli/internal/evtstream"
	evtv1 "github.com/chattocorp/chatto/cli/internal/pb/chatto/core/evt/v1"
	jobv1 "github.com/chattocorp/chatto/cli/internal/pb/chatto/core/job/v1"
	"github.com/chattocorp/chatto/cli/internal/testutil"
	"github.com/chattocorp/chatto/cli/internal/testutil/fakes3"
	"github.com/chattocorp/chatto/pkg/events"
	jobqueue "github.com/chattocorp/chatto/pkg/jobs"
	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/proto"
)

func TestCustomEmojiRegistrationAndReactions(t *testing.T) {
	c, _ := setupTestCore(t)
	ctx := testContext(t)
	user, room, msg := setupReactionTest(t, c, ctx)
	require.NoError(t, c.GrantUserPermission(ctx, SystemActorID, user.Id, PermEmojiCreate))
	src := EmojiSource{Data: createTestPNG(32, 32)}
	results := make(chan error, 2)
	for _, name := range []string{"ChattoWave", "chattowave"} {
		go func() { _, err := c.UploadCustomEmoji(ctx, user.Id, "", name, src); results <- err }()
	}
	a, b := <-results, <-results
	if a != nil {
		a, b = b, a
	}
	require.NoError(t, a)
	require.ErrorIs(t, b, ErrEmojiNameTaken)
	row := c.ResolveCustomEmoji("CHATTOWAVE")
	require.NotNil(t, row)
	// An uncertain acknowledgement must never delete the winning image.
	payload, err := proto.Marshal(&jobv1.EmojiUploadCheck{EmojiId: row.Id, Images: row.Images})
	require.NoError(t, err)
	require.NoError(t, c.checkEmojiUpload(ctx, payload))
	_, _, err = c.ReadEmojiImage(ctx, row.Id, row.Images.Image.Id)
	require.NoError(t, err)
	var failure *jobqueue.Failure
	require.ErrorAs(t, c.checkEmojiUpload(ctx, []byte{0xff}), &failure)
	require.True(t, failure.Permanent)
	groups := c.groupReactions([]ReactionSummary{{Emoji: "ChattoWave", UserIDs: []string{"U9"}}, {Emoji: "chattowave", UserIDs: []string{"U1", "U9"}}})
	require.Equal(t, []ReactionSummary{{Emoji: row.Name, UserIDs: []string{"U1", "U9"}}}, groups)
	other := joinedReactionTestUser(t, c, room.Id, "other")
	require.ErrorIs(t, c.DeleteCustomEmoji(ctx, other, row.Id), ErrPermissionDenied)
	for _, name := range []string{"ChattoWave", "chattowave"} {
		event := newReactionAddedEvent(user.Id, room.Id, msg, name)
		subject := evtstream.RoomAggregate(room.Id).SubjectFor(event)
		seq, err := c.EventPublisher.AppendEventually(ctx, subject, event)
		require.NoError(t, err)
		require.NoError(t, c.roomModel.waitForReactions(ctx, events.SubjectPosition(subject, seq)))
	}
	input := ReactionMutationInput{ActorID: user.Id, RoomID: room.Id, MessageEventID: msg, Emoji: "CHATTOWAVE"}
	added, err := c.ReactionModel().AddReaction(ctx, input)
	require.NoError(t, err)
	require.False(t, added)
	page, err := c.RoomTimelineReads().ListReactionUsers(ctx, user.Id, room.Id, msg, input.Emoji, 50, 0)
	require.NoError(t, err)
	require.Equal(t, []string{user.Id}, page.UserIDs)
	removed, err := c.ReactionModel().RemoveReaction(ctx, input)
	require.NoError(t, err)
	require.True(t, removed)
	require.Empty(t, c.roomModel.reactionsForMessage(msg))
	added, err = c.ReactionModel().AddReaction(ctx, input)
	require.NoError(t, err)
	require.True(t, added)
	require.Equal(t, row.Name, c.roomModel.reactionsForMessage(msg)[0].Emoji)
	require.NoError(t, c.GrantUserPermission(ctx, SystemActorID, other, PermEmojiManage))
	require.NoError(t, c.DeleteCustomEmoji(ctx, other, row.Id))
	require.Eventually(t, func() bool {
		_, err := c.storage.serverAssets.GetBytes(ctx, row.Images.Image.GetNats().Key)
		return err != nil
	}, 5*time.Second, 25*time.Millisecond)
}

func TestCustomEmojiSnapshotAndErasure(t *testing.T) {
	p := NewConfigProjection()
	creation := newEvent("operator", &evtv1.Event{Event: &evtv1.Event_CustomEmojiCreated{CustomEmojiCreated: &evtv1.CustomEmojiCreatedEvent{EmojiId: "E1", CreatorId: "bot", Name: "WavingCat", Images: &evtv1.CustomEmojiImages{Image: &evtv1.AssetRecord{Id: "A1"}}}}})
	require.NoError(t, p.Apply(creation, 1))
	view := newServerContentView(newServerContentComponent("config", p, p))
	_, err := view.Prepare(creation, 2)
	require.Error(t, err)
	require.Len(t, p.server.emojis.ids, 1)
	data, err := p.Snapshot()
	require.NoError(t, err)
	q := NewConfigProjection()
	require.NoError(t, q.Restore(data))
	_, _, metrics := q.adminProjectionEstimate()
	require.EqualValues(t, 1, projectionMetricByName(metrics, "custom_emojis").Value)
	require.Equal(t, "E1", q.server.emojis.names["wavingcat"])
	require.Equal(t, "bot", q.server.emojis.rows["E1"].CreatorId)
	require.NoError(t, q.Apply(&evtv1.Event{Event: &evtv1.Event_UserKeyShreddingRequested{UserKeyShreddingRequested: &evtv1.UserKeyShreddingRequestedEvent{UserId: "bot"}}}, 2))
	require.Empty(t, q.server.emojis.rows["E1"].CreatorId)
	require.Equal(t, "A1", q.server.emojis.rows["E1"].Images.Image.Id)
}

func TestCustomEmojiAnimationRecordedBucket(t *testing.T) {
	ctx := testContext(t)
	ns, conn := testutil.StartNATS(t)
	cfg := testCoreConfig()
	cfg.Assets.StorageBackend = config.StorageBackendS3
	cfg.Assets.S3 = config.S3Config{Endpoint: fakes3.NewServer(t).EndpointHost(), Bucket: "emoji-original", AccessKeyID: "test-key", SecretAccessKey: "test-secret", UseSSL: new(false), PathStyle: new(true)}
	c, err := NewChattoCore(ctx, conn, cfg)
	require.NoError(t, err)
	stop := testutil.StartService(t, "emoji writer", c.Run, c.WaitForBoot)
	storage := c.s3Client
	user, err := c.CreateUser(ctx, SystemActorID, "animator", "Animator", "password123")
	require.NoError(t, err)
	require.NoError(t, c.GrantUserPermission(ctx, SystemActorID, user.Id, PermEmojiCreate))
	palette := color.Palette{color.Black, color.White}
	first := image.NewPaletted(image.Rect(0, 0, 8, 8), palette)
	second := image.NewPaletted(first.Bounds(), palette)
	second.Pix[0] = 1
	var data bytes.Buffer
	require.NoError(t, gif.EncodeAll(&data, &gif.GIF{Image: []*image.Paletted{first, second}, Delay: []int{2, 3}}))
	row, err := c.UploadCustomEmoji(ctx, user.Id, "", "MovingCat", EmojiSource{Data: data.Bytes()})
	require.NoError(t, err)
	require.NotNil(t, row.Images.Still)
	require.Equal(t, storage.Bucket(), row.Images.Image.GetS3().GetBucket())
	require.Equal(t, storage.Bucket(), row.Images.Still.GetS3().GetBucket())
	// Replay on a NATS-backed server with a different default S3 bucket.
	stop()
	conn.Close()
	cfg.Assets.StorageBackend = config.StorageBackendNATS
	cfg.Assets.S3.Bucket = "another-bucket"
	c = startReplica(t, ns, cfg)
	require.Nil(t, c.s3Client)
	require.NotNil(t, c.CustomEmoji(row.Id))
	for _, asset := range []*evtv1.AssetRecord{row.Images.Image, row.Images.Still} {
		b, mime, err := c.ReadEmojiImage(ctx, row.Id, asset.Id)
		require.NoError(t, err)
		require.NotEmpty(t, b)
		require.Equal(t, asset.ContentType, mime)
	}
	require.NoError(t, c.DeleteCustomEmoji(ctx, user.Id, row.Id))
	require.Eventually(t, func() bool {
		_, err := storage.StatObject(ctx, row.Images.Image.GetS3().Key)
		_, stillErr := storage.StatObject(ctx, row.Images.Still.GetS3().Key)
		return IsNoSuchKeyError(err) && IsNoSuchKeyError(stillErr)
	}, 5*time.Second, 25*time.Millisecond)
}

func TestCustomEmojiReplayUsesIDAndIndexedName(t *testing.T) {
	p := NewConfigProjection()
	images := func(id string) *evtv1.CustomEmojiImages {
		return &evtv1.CustomEmojiImages{Image: &evtv1.AssetRecord{Id: id}}
	}
	create := &evtv1.CustomEmojiCreatedEvent{EmojiId: "E1", Name: "Future.Name", CreatorId: "owner", Images: images("A1")}
	require.False(t, emojiName.MatchString(create.Name))
	require.NoError(t, p.Apply(newEvent("actor", &evtv1.Event{Event: &evtv1.Event_CustomEmojiCreated{CustomEmojiCreated: create}}), 1))
	replace := &evtv1.CustomEmojiImageReplacedEvent{EmojiId: "E1", Name: "New.Name", Images: images("A2"), Retired: create.Images}
	require.NoError(t, p.Apply(newEvent("actor", &evtv1.Event{Event: &evtv1.Event_CustomEmojiImageReplaced{CustomEmojiImageReplaced: replace}}), 2))
	require.Equal(t, "A2", p.server.emojis.rows["E1"].Images.Image.Id)
	del := &evtv1.CustomEmojiDeletedEvent{EmojiId: "E1", Name: replace.Name, Retired: replace.Images}
	require.NoError(t, p.Apply(newEvent("actor", &evtv1.Event{Event: &evtv1.Event_CustomEmojiDeleted{CustomEmojiDeleted: del}}), 3))
	require.Empty(t, p.server.emojis.names)
	require.Empty(t, p.server.emojis.ids)
	require.Empty(t, p.server.emojis.rows)
}
