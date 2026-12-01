package core

import (
	"context"
	"errors"
	"fmt"
	"io"
	"time"

	"github.com/charmbracelet/log"
	"google.golang.org/protobuf/proto"

	evtv1 "github.com/chattocorp/chatto/cli/internal/pb/chatto/core/evt/v1"
	jobv1 "github.com/chattocorp/chatto/cli/internal/pb/chatto/core/job/v1"
	jobqueue "github.com/chattocorp/chatto/pkg/jobs"
)

// JobTypeLinkPreviewMedia is the job type that converts the animated GIF of a
// media link preview to a looping MP4. Processes that run media jobs also run
// its consumer, because the conversion needs ffmpeg.
const JobTypeLinkPreviewMedia = "link_preview_media"

// linkPreviewVideoFilename is the filename of a converted link-preview GIF.
const linkPreviewVideoFilename = "link-preview.mp4"

// linkPreviewVideoAssetID returns the ID of the MP4 converted from the
// link-preview GIF sourceID. The ID depends only on the source, so every
// replica and every job attempt finds or writes the same object.
func (c *ChattoCore) linkPreviewVideoAssetID(sourceID string) string {
	return c.contentAssetID([]byte("link-preview-video\x00" + sourceID))
}

// attachLinkPreviewVideo prepares the MP4 of an animated media preview. When
// the MP4 is stored, it sets preview.Media.Video and returns true. Otherwise
// it queues the conversion and returns false; the GIF stays playable. A
// message posted before the conversion finishes keeps the GIF.
func (c *ChattoCore) attachLinkPreviewVideo(ctx context.Context, preview *evtv1.LinkPreview) bool {
	media := preview.GetMedia()
	if !media.GetAnimated() || media.GetVideo() != nil || media.GetOriginal().GetId() == "" || !c.VideoUploadsEnabled {
		return false
	}
	sourceID := media.GetOriginal().GetId()
	if video := c.storedPublicServerAsset(ctx, c.linkPreviewVideoAssetID(sourceID), "video/mp4", linkPreviewVideoFilename); video != nil {
		media.Video = video
		return true
	}
	if err := c.enqueueLinkPreviewMediaJob(ctx, sourceID); err != nil {
		c.logger.Warn("Failed to queue link preview GIF conversion", "asset_id", sourceID, "error", err)
	}
	return false
}

// enqueueLinkPreviewMediaJob queues the MP4 conversion of a link-preview GIF.
// The job ID is the source ID, so repeated previews of the same GIF queue it
// once while its facts are retained.
func (c *ChattoCore) enqueueLinkPreviewMediaJob(ctx context.Context, sourceID string) error {
	if c.jobs == nil {
		return errors.New("job queue unavailable")
	}
	payload, err := proto.Marshal(&jobv1.LinkPreviewMediaJob{AssetId: sourceID})
	if err != nil {
		return err
	}
	// The preview is useful while people still post the GIF. Missing tools or
	// an object-store outage can delay the conversion, so the job retries
	// until it expires; the GIF plays in the meantime.
	return c.jobs.Enqueue(ctx, jobqueue.Spec{
		ID: jobqueue.ID(JobTypeLinkPreviewMedia, sourceID), Type: JobTypeLinkPreviewMedia, Payload: payload,
		MaxAttempts: 10, RetryDelay: time.Minute, ExpiresAt: time.Now().Add(24 * time.Hour),
	})
}

// LinkPreviewGIFConverter converts the GIF in source to a looping, muted MP4
// and returns the MP4 bytes. The video package implements it with ffmpeg.
type LinkPreviewGIFConverter func(ctx context.Context, sourceID string, source io.Reader) ([]byte, error)

// ProcessLinkPreviewMediaJob converts the link-preview GIF sourceID to MP4
// and stores the result once. It is idempotent: when the MP4 is stored
// already, it returns without work.
func (c *ChattoCore) ProcessLinkPreviewMediaJob(ctx context.Context, sourceID string, convert LinkPreviewGIFConverter) error {
	videoID := c.linkPreviewVideoAssetID(sourceID)
	if c.storedPublicServerAsset(ctx, videoID, "video/mp4", linkPreviewVideoFilename) != nil {
		return nil
	}
	location, ok := c.ResolvePublicServerAsset(ctx, sourceID)
	if !ok {
		return &jobqueue.Failure{Category: "source_missing", Permanent: true}
	}
	reader, _, err := c.GetPublicServerAsset(ctx, location)
	if err != nil {
		return fmt.Errorf("open link preview GIF: %w", err)
	}
	if closer, ok := reader.(io.Closer); ok {
		defer closer.Close()
	}
	video, err := convert(ctx, sourceID, reader)
	if err != nil {
		return err
	}
	if _, err := c.storePublicServerAssetOnce(ctx, videoID, video, "video/mp4", linkPreviewVideoFilename); err != nil {
		return fmt.Errorf("store link preview MP4: %w", err)
	}
	return nil
}

// SetLinkPreviewMediaJobHandler registers the link-preview GIF conversion
// before Run starts. It runs in the media worker pool size of this process.
func (c *ChattoCore) SetLinkPreviewMediaJobHandler(handler func(ctx context.Context, assetID string) error) {
	c.linkPreviewMediaJobHandler = handler
}

// LinkPreviewMediaJobHandler decodes a link_preview_media job and runs
// process for its source asset. Server replicas and standalone media
// processes share it.
func LinkPreviewMediaJobHandler(logger *log.Logger, process func(ctx context.Context, assetID string) error) jobqueue.Handler {
	return func(ctx context.Context, job jobqueue.Job) error {
		request := new(jobv1.LinkPreviewMediaJob)
		if err := proto.Unmarshal(job.Payload, request); err != nil || request.AssetId == "" {
			return &jobqueue.Failure{Category: "invalid_payload", Permanent: true}
		}
		err := process(ctx, request.AssetId)
		if err != nil && ctx.Err() == nil {
			logger.Warn("Link preview GIF conversion failed; the job retries", "job_id", job.ID, "asset_id", request.AssetId, "attempt", job.Attempts, "error", err)
		}
		return err
	}
}
