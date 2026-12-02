package core

import (
	"context"
	"errors"
	"fmt"
	"io"
	"sync"
	"time"

	"github.com/charmbracelet/log"
	"google.golang.org/protobuf/proto"

	"github.com/chattocorp/chatto/cli/internal/core/linkpreview"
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
	if !LinkPreviewMediaHasVideo(media) || media.GetVideo() != nil || !c.VideoUploadsEnabled {
		return false
	}
	sourceID := media.GetOriginal().GetId()
	if video := c.LinkPreviewVideo(ctx, sourceID); video != nil {
		media.Video = video
		return true
	}
	if err := c.enqueueLinkPreviewMediaJob(ctx, sourceID); err != nil {
		c.logger.Warn("Failed to queue link preview GIF conversion", "asset_id", sourceID, "error", err)
	}
	return false
}

// LinkPreviewMediaHasVideo reports whether media is an animated GIF that the
// link_preview_media job converts to MP4. Animated WebP plays as it is: the
// ffmpeg versions in common use cannot decode it.
func LinkPreviewMediaHasVideo(media *evtv1.MediaPreview) bool {
	return media.GetAnimated() && media.GetOriginal().GetId() != "" && media.GetOriginal().GetContentType() == "image/gif"
}

// linkPreviewVideoMissTTL is how long a process remembers that a GIF has no
// stored MP4. The conversion of a new GIF takes seconds, so readers get the
// MP4 soon after it is stored.
const linkPreviewVideoMissTTL = 30 * time.Second

// maxLinkPreviewVideoCacheEntries bounds the memory of linkPreviewVideoCache.
// A full cache starts again empty; the cost is one object lookup per GIF.
const maxLinkPreviewVideoCacheEntries = 10_000

// linkPreviewVideoCache is a process-local memory of MP4 lookups. A stored
// MP4 never changes, so a found record stays valid. A miss expires after
// linkPreviewVideoMissTTL. It is an optimization only: each process can look
// up the object store again at any time.
type linkPreviewVideoCache struct {
	mu      sync.Mutex
	entries map[string]linkPreviewVideoCacheEntry
}

type linkPreviewVideoCacheEntry struct {
	video     *evtv1.AssetRecord
	checkedAt time.Time
}

// LinkPreviewVideo returns the stored MP4 of the link-preview GIF sourceID,
// or nil while there is none. Messages keep the media of their preview when
// they are sent, which can be before the conversion finished, so readers
// resolve the MP4 with this function.
func (c *ChattoCore) LinkPreviewVideo(ctx context.Context, sourceID string) *evtv1.AssetRecord {
	cache := &c.linkPreviewVideos
	cache.mu.Lock()
	entry, ok := cache.entries[sourceID]
	cache.mu.Unlock()
	if ok && (entry.video != nil || time.Since(entry.checkedAt) < linkPreviewVideoMissTTL) {
		return entry.video
	}

	video := c.storedPublicServerAsset(ctx, c.linkPreviewVideoAssetID(sourceID), "video/mp4", linkPreviewVideoFilename)
	cache.remember(sourceID, video)
	return video
}

// remember records the result of an MP4 lookup; video is nil for a miss.
func (cache *linkPreviewVideoCache) remember(sourceID string, video *evtv1.AssetRecord) {
	cache.mu.Lock()
	defer cache.mu.Unlock()
	if cache.entries == nil || len(cache.entries) >= maxLinkPreviewVideoCacheEntries {
		cache.entries = make(map[string]linkPreviewVideoCacheEntry)
	}
	cache.entries[sourceID] = linkPreviewVideoCacheEntry{video: video, checkedAt: time.Now()}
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
	if int64(len(video)) > linkpreview.MaxMediaSize {
		// The server answers byte-range requests, which Safari needs to play
		// video, only up to this size. A larger MP4 would not play there, so
		// the preview keeps the GIF.
		return &jobqueue.Failure{Category: "too_large", Permanent: true}
	}
	stored, err := c.storePublicServerAssetOnce(ctx, videoID, video, "video/mp4", linkPreviewVideoFilename)
	if err != nil {
		return fmt.Errorf("store link preview MP4: %w", err)
	}
	// Readers in this process get the MP4 at once. Other processes find it
	// when their remembered miss expires.
	c.linkPreviewVideos.remember(sourceID, stored)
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
