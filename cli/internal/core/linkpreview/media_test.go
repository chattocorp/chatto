package linkpreview

import (
	"bytes"
	"context"
	"image"
	"image/color"
	"image/gif"
	"image/png"
	"io"
	"net/http"
	"testing"

	"github.com/HugoSmits86/nativewebp"
	"github.com/charmbracelet/log"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/chattocorp/chatto/cli/internal/assets"
	evtv1 "github.com/chattocorp/chatto/cli/internal/pb/chatto/core/evt/v1"
)

type storedMedia struct {
	data        []byte
	contentType string
}

func encodeTestGIF(t *testing.T, frames int) []byte {
	t.Helper()
	palette := color.Palette{color.Black, color.White}
	animation := &gif.GIF{}
	for i := range frames {
		frame := image.NewPaletted(image.Rect(0, 0, 4, 3), palette)
		frame.SetColorIndex(i%4, 0, 1)
		animation.Image = append(animation.Image, frame)
		animation.Delay = append(animation.Delay, 10)
	}
	var buf bytes.Buffer
	require.NoError(t, gif.EncodeAll(&buf, animation))
	return buf.Bytes()
}

func encodeTestWebP(t *testing.T) []byte {
	t.Helper()
	var buf bytes.Buffer
	require.NoError(t, nativewebp.Encode(&buf, image.NewRGBA(image.Rect(0, 0, 6, 4)), nil))
	return buf.Bytes()
}

// animatedWebPHeader is the start of an extended WebP file whose VP8X flags
// mark an animation.
var animatedWebPHeader = []byte("RIFF\x16\x00\x00\x00WEBPVP8X\x0a\x00\x00\x00\x02\x00\x00\x00\x05\x00\x00\x03\x00\x00")

func encodeTestPNG(t *testing.T) []byte {
	t.Helper()
	var buf bytes.Buffer
	require.NoError(t, png.Encode(&buf, image.NewRGBA(image.Rect(0, 0, 5, 2))))
	return buf.Bytes()
}

// newMediaTestFetcher returns a fetcher whose page and image clients answer
// with handler, and records every stored asset.
func newMediaTestFetcher(handler func(*http.Request) (*http.Response, error), stored *[]storedMedia) *Fetcher {
	assetsConfig := assets.DefaultConfig()
	client := &http.Client{Transport: roundTripFunc(handler)}
	return &Fetcher{
		logger:       log.New(io.Discard),
		assetsConfig: &assetsConfig,
		httpClient:   client,
		imageClient:  client,
		storeImage: func(_ context.Context, data []byte, contentType, filename string) (*evtv1.AssetRecord, error) {
			*stored = append(*stored, storedMedia{data: data, contentType: contentType})
			id := "asset-" + contentType
			return &evtv1.AssetRecord{Id: id, Filename: filename, ContentType: contentType, Storage: &evtv1.AssetRecord_Nats{Nats: &evtv1.NATSAsset{Key: id}}}, nil
		},
	}
}

func TestFetchMediaURL(t *testing.T) {
	animated := encodeTestGIF(t, 3)
	still := encodeTestGIF(t, 1)
	pngData := encodeTestPNG(t)
	webpData := encodeTestWebP(t)
	tests := []struct {
		name         string
		contentType  string
		body         []byte
		wantType     string
		wantAnimated bool
		wantWidth    uint32
		wantHeight   uint32
	}{
		{name: "animated GIF", contentType: "image/gif", body: animated, wantType: "image/gif", wantAnimated: true, wantWidth: 4, wantHeight: 3},
		{name: "single-frame GIF", contentType: "image/gif", body: still, wantType: "image/gif", wantWidth: 4, wantHeight: 3},
		{name: "still WebP", contentType: "image/webp", body: webpData, wantType: "image/webp", wantWidth: 6, wantHeight: 4},
		{name: "PNG with parameters", contentType: "image/png; charset=binary", body: pngData, wantType: "image/png", wantWidth: 5, wantHeight: 2},
		// The stored type comes from the content, not from the header.
		{name: "PNG served as GIF", contentType: "image/gif", body: pngData, wantType: "image/png", wantWidth: 5, wantHeight: 2},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var stored []storedMedia
			fetcher := newMediaTestFetcher(func(*http.Request) (*http.Response, error) {
				return response(http.StatusOK, tt.contentType, string(tt.body)), nil
			}, &stored)

			result, err := fetcher.Fetch(context.Background(), "https://www.example.com/cat.gif")
			require.NoError(t, err)

			assert.Equal(t, EmbedTypeMedia, result.EmbedType)
			assert.Equal(t, "example.com", result.SiteName)
			require.NotNil(t, result.Media)
			assert.Equal(t, tt.wantAnimated, result.Media.GetAnimated())
			assert.Equal(t, tt.wantWidth, result.Media.GetWidth())
			assert.Equal(t, tt.wantHeight, result.Media.GetHeight())
			assert.Equal(t, tt.wantType, result.Media.GetOriginal().GetContentType())
			assert.Equal(t, "image/webp", result.ImageAsset.GetContentType())

			require.Len(t, stored, 2)
			assert.Equal(t, tt.body, stored[0].data, "the original keeps its bytes, and so its animation")
			assert.Equal(t, "image/webp", stored[1].contentType)

			proto := result.ToProto("https://www.example.com/cat.gif")
			assert.Equal(t, EmbedTypeMedia, proto.GetEmbedType())
			assert.Equal(t, result.ImageAsset.GetId(), proto.GetImageAssetId())
			assert.Equal(t, tt.wantAnimated, proto.GetMedia().GetAnimated())
		})
	}
}

func TestFetchMediaRejectsUnusableImages(t *testing.T) {
	tests := []struct {
		name        string
		contentType string
		body        []byte
	}{
		{name: "not an image", contentType: "image/png", body: []byte("not an image")},
		{name: "unsupported type", contentType: "image/svg+xml", body: []byte("<svg/>")},
		{name: "too large", contentType: "image/gif", body: make([]byte, MaxMediaSize+1)},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var stored []storedMedia
			fetcher := newMediaTestFetcher(func(*http.Request) (*http.Response, error) {
				return response(http.StatusOK, tt.contentType, string(tt.body)), nil
			}, &stored)

			_, err := fetcher.Fetch(context.Background(), "https://example.com/file")
			require.ErrorIs(t, err, ErrUnavailable)
			assert.Empty(t, stored)
		})
	}
}

func TestFetchMediaPlaysAnimatedWebPWithoutStillImage(t *testing.T) {
	var stored []storedMedia
	fetcher := newMediaTestFetcher(func(*http.Request) (*http.Response, error) {
		return response(http.StatusOK, "image/webp", string(animatedWebPHeader)), nil
	}, &stored)

	result, err := fetcher.Fetch(context.Background(), "https://example.com/cat.webp")
	require.NoError(t, err)
	require.NotNil(t, result.Media)
	assert.True(t, result.Media.GetAnimated())
	assert.Equal(t, uint32(6), result.Media.GetWidth())
	assert.Equal(t, uint32(4), result.Media.GetHeight())
	assert.Equal(t, "image/webp", result.Media.GetOriginal().GetContentType())
	// Chatto cannot decode the frames, so it stores only the original.
	assert.Nil(t, result.ImageAsset)
	require.Len(t, stored, 1)
	assert.Equal(t, animatedWebPHeader, stored[0].data)
}

func TestFetchMediaUsesSmallerUploadLimit(t *testing.T) {
	var stored []storedMedia
	body := encodeTestGIF(t, 2)
	fetcher := newMediaTestFetcher(func(*http.Request) (*http.Response, error) {
		return response(http.StatusOK, "image/gif", string(body)), nil
	}, &stored)
	fetcher.assetsConfig.MaxUploadSize = int64(len(body) - 1)

	_, err := fetcher.Fetch(context.Background(), "https://example.com/cat.gif")
	require.ErrorIs(t, err, ErrUnavailable)
	assert.Empty(t, stored)
}

func TestFetchGiphyPage(t *testing.T) {
	pageURL := "https://giphy.com/gifs/cat-dance-abc123"
	animated := encodeTestGIF(t, 2)
	tests := []struct {
		name      string
		oEmbed    string
		wantMedia bool
	}{
		{name: "photo on Giphy media host", oEmbed: `{"type":"photo","url":"https://media.giphy.com/media/abc123/giphy.gif","title":"Cat Dance GIF"}`, wantMedia: true},
		{name: "media URL on another host", oEmbed: `{"type":"photo","url":"https://evil.example/giphy.gif"}`},
		{name: "media URL without HTTPS", oEmbed: `{"type":"photo","url":"http://media.giphy.com/media/abc123/giphy.gif"}`},
		{name: "not a photo", oEmbed: `{"type":"rich","url":"https://media.giphy.com/media/abc123/giphy.gif"}`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var stored []storedMedia
			var requested []string
			fetcher := newMediaTestFetcher(func(req *http.Request) (*http.Response, error) {
				requested = append(requested, req.URL.Host+req.URL.Path)
				switch {
				case req.URL.Host == "giphy.com" && req.URL.Path == "/services/oembed":
					assert.Equal(t, pageURL, req.URL.Query().Get("url"))
					return response(http.StatusOK, "application/json", tt.oEmbed), nil
				case req.URL.Host == "media.giphy.com":
					return response(http.StatusOK, "image/gif", string(animated)), nil
				default:
					// The fallback page has no Open Graph metadata.
					return response(http.StatusOK, "text/html", `<head>
						<link rel="alternate" type="application/json+oembed" href="https://other.example/preview">
					</head>`), nil
				}
			}, &stored)

			result, err := fetcher.Fetch(context.Background(), pageURL)
			require.NoError(t, err)
			assert.NotContains(t, requested, "evil.example/giphy.gif")
			assert.NotContains(t, requested, "other.example/preview")
			if !tt.wantMedia {
				assert.Nil(t, result.Media)
				return
			}
			require.NotNil(t, result.Media)
			assert.True(t, result.Media.GetAnimated())
			assert.Equal(t, "Cat Dance GIF", result.Title)
			assert.Equal(t, "GIPHY", result.SiteName)
		})
	}
}

func TestFetchGiphyMediaURLAcceptsOnlyImages(t *testing.T) {
	animated := encodeTestGIF(t, 2)
	var stored []storedMedia
	fetcher := newMediaTestFetcher(func(req *http.Request) (*http.Response, error) {
		// Giphy answers a request that accepts HTML with its page.
		if bytes.Contains([]byte(req.Header.Get("Accept")), []byte("text/html")) {
			return response(http.StatusOK, "text/html", "<html></html>"), nil
		}
		return response(http.StatusOK, "image/gif", string(animated)), nil
	}, &stored)

	result, err := fetcher.Fetch(context.Background(), "https://media.giphy.com/media/abc123/giphy.gif")
	require.NoError(t, err)
	require.NotNil(t, result.Media)
	assert.True(t, result.Media.GetAnimated())
	assert.Equal(t, "GIPHY", result.SiteName)
}

func TestIsGiphyPageURL(t *testing.T) {
	assert.True(t, IsGiphyPageURL("https://giphy.com/gifs/cat-abc123"))
	assert.True(t, IsGiphyPageURL("https://www.giphy.com/stickers/cat-abc123"))
	assert.False(t, IsGiphyPageURL("http://giphy.com/gifs/cat-abc123"))
	assert.False(t, IsGiphyPageURL("https://giphy.com/search/cat"))
	assert.False(t, IsGiphyPageURL("https://notgiphy.com/gifs/cat"))
}
