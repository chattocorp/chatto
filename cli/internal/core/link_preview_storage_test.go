package core

import (
	"context"
	"io"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/chattocorp/chatto/cli/internal/core/linkpreview"
	evtv1 "github.com/chattocorp/chatto/cli/internal/pb/chatto/core/evt/v1"
	jobqueue "github.com/chattocorp/chatto/pkg/jobs"
)

func TestContentAssetID(t *testing.T) {
	first := ContentAssetID("secret", []byte("cat.gif"))
	if first != ContentAssetID("secret", []byte("cat.gif")) {
		t.Fatal("equal content got different IDs")
	}
	if first == ContentAssetID("secret", []byte("dog.gif")) {
		t.Fatal("different content got the same ID")
	}
	if first == ContentAssetID("other secret", []byte("cat.gif")) {
		t.Fatal("the ID does not depend on the secret")
	}
	// Public server asset URLs accept only the shape of NewAssetID.
	if id, namespaced, ok := serverAssetRequestKey(first); !ok || namespaced || id != first {
		t.Fatalf("content ID %q is not a valid server asset ID", first)
	}
	if len(first) != len(NewAssetID()) {
		t.Fatalf("content ID %q does not have the length of NewAssetID", first)
	}
}

func TestStoreLinkPreviewImageStoresEqualContentOnce(t *testing.T) {
	for _, backend := range []string{"nats", "s3"} {
		t.Run(backend, func(t *testing.T) {
			var core *ChattoCore
			if backend == "s3" {
				core, _, _ = setupTestCoreWithS3(t)
			} else {
				core, _ = setupTestCore(t)
			}
			ctx := testContext(t)
			data := []byte("GIF89a-same-bytes")

			first, err := core.storeLinkPreviewImage(ctx, data, "image/gif", "link-preview.gif")
			if err != nil {
				t.Fatalf("store first copy: %v", err)
			}
			second, err := core.storeLinkPreviewImage(ctx, data, "image/gif", "link-preview.gif")
			if err != nil {
				t.Fatalf("store second copy: %v", err)
			}
			if first.GetId() != core.contentAssetID(data) || second.GetId() != first.GetId() {
				t.Fatalf("asset IDs = %q, %q; want content ID %q", first.GetId(), second.GetId(), core.contentAssetID(data))
			}
			if ServerAssetDeliveryKey(first) != ServerAssetDeliveryKey(second) {
				t.Fatal("equal content got different storage keys")
			}

			location, ok := core.ResolvePublicServerAsset(ctx, ServerAssetDeliveryKey(first))
			if !ok {
				t.Fatal("stored preview media is not a public server asset")
			}
			reader, _, err := core.GetPublicServerAsset(ctx, location)
			if err != nil {
				t.Fatalf("read stored preview media: %v", err)
			}
			if closer, ok := reader.(io.Closer); ok {
				defer closer.Close()
			}
			got, err := io.ReadAll(reader)
			if err != nil {
				t.Fatalf("read stored bytes: %v", err)
			}
			if string(got) != string(data) {
				t.Fatalf("stored bytes = %q, want %q", got, data)
			}

			if backend == "nats" {
				info, err := core.storage.serverAssets.GetInfo(ctx, PublicServerAssetObjectKey(first.GetId()))
				if err != nil {
					t.Fatalf("inspect stored object: %v", err)
				}
				firstNUID := info.NUID
				if _, err := core.storeLinkPreviewImage(ctx, data, "image/gif", "link-preview.gif"); err != nil {
					t.Fatalf("store third copy: %v", err)
				}
				info, err = core.storage.serverAssets.GetInfo(ctx, PublicServerAssetObjectKey(first.GetId()))
				if err != nil {
					t.Fatalf("inspect stored object again: %v", err)
				}
				if info.NUID != firstNUID {
					t.Fatal("storing equal content wrote the object again")
				}
			}
		})
	}
}

func animatedPreview(original *evtv1.AssetRecord) *evtv1.LinkPreview {
	return &evtv1.LinkPreview{
		Url:       "https://example.com/cat.gif",
		EmbedType: "media",
		Media:     &evtv1.MediaPreview{Original: original, Width: 4, Height: 3, Animated: true},
	}
}

func TestAttachLinkPreviewVideo(t *testing.T) {
	c, _ := setupTestCore(t)
	ctx := testContext(t)
	c.VideoUploadsEnabled = true
	source, err := c.storeLinkPreviewImage(ctx, []byte("GIF89a-animated"), "image/gif", "link-preview.gif")
	require.NoError(t, err)

	// Without an MP4, the preview keeps the GIF and queues the conversion once.
	preview := animatedPreview(source)
	require.False(t, c.attachLinkPreviewVideo(ctx, preview))
	require.Nil(t, preview.GetMedia().GetVideo())
	require.False(t, c.attachLinkPreviewVideo(ctx, animatedPreview(source)))
	// The jobs view follows the queue asynchronously, so wait for the job.
	var job jobqueue.Job
	require.Eventually(t, func() bool {
		var err error
		job, err = c.jobs.Get(ctx, jobqueue.ID(JobTypeLinkPreviewMedia, source.GetId()))
		return err == nil
	}, 10*time.Second, 10*time.Millisecond)
	require.Equal(t, JobTypeLinkPreviewMedia, job.Type)
	require.Len(t, jobsOfType(t, ctx, c, JobTypeLinkPreviewMedia), 1)

	// The job stores the MP4 once; later previews of the GIF carry it.
	conversions := 0
	convert := func(_ context.Context, sourceID string, input io.Reader) ([]byte, error) {
		conversions++
		require.Equal(t, source.GetId(), sourceID)
		data, err := io.ReadAll(input)
		require.NoError(t, err)
		require.Equal(t, "GIF89a-animated", string(data))
		return []byte("mp4 bytes"), nil
	}
	require.NoError(t, c.ProcessLinkPreviewMediaJob(ctx, source.GetId(), convert))
	require.NoError(t, c.ProcessLinkPreviewMediaJob(ctx, source.GetId(), convert))
	require.Equal(t, 1, conversions)

	preview = animatedPreview(source)
	require.True(t, c.attachLinkPreviewVideo(ctx, preview))
	video := preview.GetMedia().GetVideo()
	require.Equal(t, c.linkPreviewVideoAssetID(source.GetId()), video.GetId())
	require.Equal(t, "video/mp4", video.GetContentType())
	_, public := c.ResolvePublicServerAsset(ctx, ServerAssetDeliveryKey(video))
	require.True(t, public)
	require.NoError(t, validateLinkPreview(preview))
}

func TestAttachLinkPreviewVideoSkipsStillsAndDisabledVideo(t *testing.T) {
	c, _ := setupTestCore(t)
	ctx := testContext(t)
	source, err := c.storeLinkPreviewImage(ctx, []byte("GIF89a-animated"), "image/gif", "link-preview.gif")
	require.NoError(t, err)

	c.VideoUploadsEnabled = false
	require.False(t, c.attachLinkPreviewVideo(ctx, animatedPreview(source)))
	c.VideoUploadsEnabled = true
	still := animatedPreview(source)
	still.Media.Animated = false
	require.False(t, c.attachLinkPreviewVideo(ctx, still))
	// ffmpeg in common use cannot decode animated WebP, so it plays as it is.
	webp, err := c.storeLinkPreviewImage(ctx, []byte("RIFF-animated-webp"), "image/webp", "link-preview.webp")
	require.NoError(t, err)
	require.False(t, c.attachLinkPreviewVideo(ctx, animatedPreview(webp)))
	require.Empty(t, jobsOfType(t, ctx, c, JobTypeLinkPreviewMedia))
}

func TestProcessLinkPreviewMediaJobWithoutSourceFailsPermanently(t *testing.T) {
	c, _ := setupTestCore(t)
	ctx := testContext(t)

	err := c.ProcessLinkPreviewMediaJob(ctx, NewAssetID(), func(context.Context, string, io.Reader) ([]byte, error) {
		t.Fatal("converted a missing source")
		return nil, nil
	})
	var failure *jobqueue.Failure
	require.ErrorAs(t, err, &failure)
	require.True(t, failure.Permanent)
}

func TestProcessLinkPreviewMediaJobRejectsOversizedMP4(t *testing.T) {
	c, _ := setupTestCore(t)
	ctx := testContext(t)
	c.VideoUploadsEnabled = true
	source, err := c.storeLinkPreviewImage(ctx, []byte("GIF89a-huge-animation"), "image/gif", "link-preview.gif")
	require.NoError(t, err)

	err = c.ProcessLinkPreviewMediaJob(ctx, source.GetId(), func(context.Context, string, io.Reader) ([]byte, error) {
		return make([]byte, linkpreview.MaxMediaSize+1), nil
	})
	var failure *jobqueue.Failure
	require.ErrorAs(t, err, &failure)
	require.True(t, failure.Permanent)
	// The preview keeps playing the GIF.
	require.False(t, c.attachLinkPreviewVideo(ctx, animatedPreview(source)))
}
