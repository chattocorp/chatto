package connectapi

import (
	"testing"

	evtv1 "github.com/chattocorp/chatto/cli/internal/pb/chatto/core/evt/v1"
	"github.com/stretchr/testify/require"
)

func TestSystemKeyMedia(t *testing.T) {
	h := timelineHydrator{withoutViewer: true}
	preview := h.linkPreview(&evtv1.LinkPreview{Url: "https://example.org", Title: "Title", Description: "Text", ImageAsset: &evtv1.AssetRecord{Id: "image"}})
	require.Equal(t, "Title", preview.GetTitle())
	require.Equal(t, "Text", preview.GetDescription())
	require.Empty(t, preview.GetImageUrl())
	require.Empty(t, preview.GetImageAssetId())
	attachments := h.attachments("room", "event", []*evtv1.Attachment{{Id: "movie", Filename: "file.mp4", ContentType: "video/mp4"}}, nil)
	require.Len(t, attachments, 1)
	require.Equal(t, "movie", attachments[0].Id)
	require.Empty(t, attachments[0].GetAssetUrl())
	require.Empty(t, attachments[0].GetThumbnailAssetUrl())
	require.Nil(t, attachments[0].GetVideoProcessing())
}
