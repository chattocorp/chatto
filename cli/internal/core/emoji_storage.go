// SPDX-FileCopyrightText: 2026-present Chatto contributors
//
// SPDX-License-Identifier: AGPL-3.0-or-later

package core

import (
	"cmp"
	"context"
	"errors"
	"image"
	"io"
	"time"

	"github.com/chattocorp/chatto/cli/internal/assets"
	"github.com/chattocorp/chatto/cli/internal/evtstream"
	evtv1 "github.com/chattocorp/chatto/cli/internal/pb/chatto/core/evt/v1"
	jobv1 "github.com/chattocorp/chatto/cli/internal/pb/chatto/core/job/v1"
	"github.com/chattocorp/chatto/pkg/events"
	jobqueue "github.com/chattocorp/chatto/pkg/jobs"
	"golang.org/x/sync/semaphore"
	"google.golang.org/protobuf/proto"
)

const (
	jobTypeEmojiCleanup = "emoji_cleanup"
	jobTypeEmojiCheck   = "emoji_upload_check"
)

var emojiPixels = semaphore.NewWeighted(assets.MaxDecodedImagePixels)

// EmojiSource contains untrusted upload bytes and an optional square in oriented pixels.
type EmojiSource struct {
	Data []byte
	Crop *image.Rectangle
}

func emojiTransformError(err error) error {
	for _, validation := range []error{assets.ErrEmojiInvalid, assets.ErrEmojiUploadTooLarge, assets.ErrEmojiFormat, assets.ErrEmojiDimensions, assets.ErrEmojiFrameLimit, assets.ErrEmojiCrop, assets.ErrEmojiOutputTooLarge} {
		if errors.Is(err, validation) {
			return invalidArgument(validation.Error())
		}
	}
	return err
}

func transformEmoji(ctx context.Context, src EmojiSource) (*assets.TransformResult, error) {
	t, err := assets.PrepareTransform(src.Data, &assets.TransformOptions{Emoji: &assets.EmojiOptions{Crop: src.Crop}})
	if err != nil {
		return nil, emojiTransformError(err)
	}
	weight := t.PixelWeight()
	if err := emojiPixels.Acquire(ctx, weight); err != nil {
		return nil, err
	}
	defer emojiPixels.Release(weight)
	out, err := t.Transform(assets.MaxEmojiDim, assets.MaxEmojiDim, assets.FitContain)
	if err != nil {
		return nil, emojiTransformError(err)
	}
	return out, nil
}

func (c *ChattoCore) emojiAsset(data []byte, mime string) *evtv1.AssetRecord {
	id := NewAssetID()
	a := &evtv1.AssetRecord{Id: id, Size: int64(len(data)), ContentType: mime}
	key := "emoji/" + id
	if c.ShouldUseS3() {
		a.Storage = &evtv1.AssetRecord_S3{S3: &evtv1.S3Asset{Key: key, Bucket: new(c.s3Client.Bucket())}}
	} else {
		a.Storage = &evtv1.AssetRecord_Nats{Nats: &evtv1.NATSAsset{Key: key}}
	}
	return a
}

func (c *ChattoCore) putEmoji(ctx context.Context, a *evtv1.AssetRecord, data []byte) error {
	if s := a.GetS3(); s != nil {
		_, err := c.s3Client.PutObjectFromBytes(ctx, s.Key, data, a.ContentType)
		return err
	}
	_, err := c.storage.serverAssets.PutBytes(ctx, a.GetNats().Key, data)
	return err
}

func (c *ChattoCore) storeEmoji(ctx context.Context, id string, src EmojiSource) (*evtv1.CustomEmojiImages, error) {
	out, err := transformEmoji(ctx, src)
	if err != nil {
		return nil, err
	}
	pair := &evtv1.CustomEmojiImages{Image: c.emojiAsset(out.Data, out.ContentType)}
	if len(out.StillPNG) > 0 {
		pair.Still = c.emojiAsset(out.StillPNG, "image/png")
	}
	// Schedule before the first PUT. The grace period exceeds the command
	// deadline. Even an ambiguous append result must not trigger eager deletion.
	payload, err := proto.Marshal(&jobv1.EmojiUploadCheck{EmojiId: id, Images: pair})
	if err != nil {
		return nil, err
	}
	err = c.jobs.Enqueue(ctx, jobqueue.Spec{ID: jobqueue.ID(jobTypeEmojiCheck, pair.Image.Id), Type: jobTypeEmojiCheck, Payload: payload, MaxAttempts: jobqueue.UnlimitedAttempts, RetryDelay: assetCleanupRetryDelay, NotBefore: time.Now().Add(time.Hour)})
	if err != nil {
		return nil, err
	}
	if err = c.putEmoji(ctx, pair.Image, out.Data); err != nil {
		return nil, err
	}
	if pair.Still != nil {
		if err = c.putEmoji(ctx, pair.Still, out.StillPNG); err != nil {
			return nil, err
		}
	}
	return pair, nil
}

// ReadEmojiImage only serves the current version from its recorded location.
func (c *ChattoCore) ReadEmojiImage(ctx context.Context, id, version string) ([]byte, string, error) {
	pair := c.CustomEmoji(id).GetImages()
	a := pair.GetImage()
	if a.GetId() != version {
		a = pair.GetStill()
	}
	if version == "" || a.GetId() != version {
		return nil, "", ErrNotFound
	}
	if s := a.GetS3(); s != nil {
		client, err := c.configuredS3()
		if err != nil {
			return nil, "", err
		}
		reader, _, err := client.getObjectFromBucket(ctx, s.GetBucket(), s.Key)
		if err != nil {
			return nil, "", err
		}
		defer reader.Close()
		data, err := io.ReadAll(io.LimitReader(reader, a.Size))
		if err == nil && int64(len(data)) != a.Size {
			return nil, "", io.ErrUnexpectedEOF
		}
		return data, a.ContentType, err
	}
	data, err := c.storage.serverAssets.GetBytes(ctx, a.GetNats().Key)
	return data, a.ContentType, err
}

func (c *ChattoCore) configureEmojiCleanup() error {
	agg := evtstream.ConfigSubjectAggregate(ConfigSubjectServer)
	_, err := c.newEVTEffectJob(jobTypeEmojiCleanup, []string{agg.Subject(evtstream.EventCustomEmojiImageReplaced), agg.Subject(evtstream.EventCustomEmojiDeleted)}, c.cleanupEmoji, jobqueue.EffectOptions{MaxAttempts: jobqueue.UnlimitedAttempts, RetryDelay: assetCleanupRetryDelay})
	return err
}

func (c *ChattoCore) cleanupEmoji(ctx context.Context, d events.DurableDelivery) error {
	event, err := decodeDurableCoreDelivery(d)
	if err != nil {
		return err
	}
	if d.Subject != evtstream.ConfigSubjectAggregate(ConfigSubjectServer).SubjectFor(event) {
		return events.TerminateDelivery("invalid emoji change", errors.New("subject mismatch"))
	}
	retired := event.GetCustomEmojiDeleted().GetRetired()
	if v := event.GetCustomEmojiImageReplaced(); v != nil {
		retired = v.Retired
	}
	return c.removeEmojiImages(ctx, retired)
}

func (c *ChattoCore) checkEmojiUpload(ctx context.Context, payload []byte) error {
	var check jobv1.EmojiUploadCheck
	if err := proto.Unmarshal(payload, &check); err != nil || check.EmojiId == "" || check.Images.GetImage().GetId() == "" {
		return &jobqueue.Failure{Category: "invalid_payload", Permanent: true}
	}
	if _, _, _, err := c.configModel.prepareSubject(ctx, ConfigSubjectServer); err != nil {
		return err
	}
	if c.CustomEmoji(check.EmojiId).GetImages().GetImage().GetId() == check.Images.GetImage().GetId() {
		return nil
	}
	return c.removeEmojiImages(ctx, check.Images)
}

func (c *ChattoCore) removeEmojiImages(ctx context.Context, pair *evtv1.CustomEmojiImages) error {
	remove := func(a *evtv1.AssetRecord) error {
		if a == nil {
			return nil
		}
		if cmp.Or(a.GetS3().GetKey(), a.GetNats().GetKey()) != "emoji/"+a.Id {
			return &jobqueue.Failure{Category: "invalid_payload", Permanent: true}
		}
		if s := a.GetS3(); s != nil {
			client, err := c.configuredS3()
			if err != nil {
				return err
			}
			return client.DeleteObjectFromBucket(ctx, s.GetBucket(), s.GetKey())
		}
		return c.mediaModel.deleteStoredObject(ctx, assetStorageFromAsset(a))
	}
	return errors.Join(remove(pair.GetImage()), remove(pair.GetStill()))
}
