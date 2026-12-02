package linkpreview

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"mime"
	"net/http"
	"net/url"
	"strings"

	"github.com/chattocorp/chatto/cli/internal/assets"
	evtv1 "github.com/chattocorp/chatto/cli/internal/pb/chatto/core/evt/v1"
)

const (
	// EmbedTypeMedia marks a preview of a URL that points at an image or an
	// animated GIF instead of an HTML page.
	EmbedTypeMedia = "media"

	// MaxMediaSize bounds the original image or GIF that a media preview
	// stores. The configured upload limit applies when it is smaller.
	MaxMediaSize int64 = 15 * 1024 * 1024
)

// mediaContentTypes lists the original formats that a media preview stores.
// The server can decode each of them to make the still preview image, except
// animated WebP, which browsers play from the original.
var mediaContentTypes = map[string]string{
	"image/png":  ".png",
	"image/jpeg": ".jpg",
	"image/gif":  ".gif",
	"image/webp": ".webp",
}

// isMediaResponse reports whether a Content-Type header names a format that
// media previews accept. The stored type always comes from the content.
func isMediaResponse(contentType string) bool {
	mediaType, _, err := mime.ParseMediaType(contentType)
	if err != nil {
		return false
	}
	_, ok := mediaContentTypes[mediaType]
	return ok
}

func (f *Fetcher) maxMediaSize() int64 {
	if f.assetsConfig != nil && f.assetsConfig.MaxUploadSize > 0 && f.assetsConfig.MaxUploadSize < MaxMediaSize {
		return f.assetsConfig.MaxUploadSize
	}
	return MaxMediaSize
}

// fetchMediaURL downloads mediaURL and makes a media preview from it.
func (f *Fetcher) fetchMediaURL(ctx context.Context, mediaURL string) (*FetchResult, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, mediaURL, nil)
	if err != nil {
		return nil, fmt.Errorf("create media request: %w", err)
	}
	req.Header.Set("User-Agent", "Mozilla/5.0 (compatible; ChattoBot/1.0; Link Preview)")
	req.Header.Set("Accept", "image/gif,image/png,image/jpeg,image/webp;q=0.9")
	resp, err := f.imageClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("%w: fetch media: %v", ErrUnavailable, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("%w: media returned status %d", ErrUnavailable, resp.StatusCode)
	}
	if !isMediaResponse(resp.Header.Get("Content-Type")) {
		return nil, fmt.Errorf("%w: unsupported media type", ErrUnavailable)
	}
	return f.mediaPreview(ctx, mediaURL, resp.Body)
}

// mediaPreview stores the image in body and returns a media preview for it.
// It stores two public server assets: the original bytes, which keep the
// animation of a GIF, and a still WebP image of the first frame. Clients that
// do not know media previews show the still image in a normal card.
func (f *Fetcher) mediaPreview(ctx context.Context, rawURL string, body io.Reader) (*FetchResult, error) {
	limit := f.maxMediaSize()
	data, err := io.ReadAll(io.LimitReader(body, limit+1))
	if err != nil {
		return nil, fmt.Errorf("%w: read media: %v", ErrUnavailable, err)
	}
	if int64(len(data)) > limit {
		return nil, fmt.Errorf("%w: media is larger than %d bytes", ErrUnavailable, limit)
	}
	contentType := assets.DetectImageContentType(data)
	extension, ok := mediaContentTypes[contentType]
	if !ok {
		return nil, fmt.Errorf("%w: unsupported media content", ErrUnavailable)
	}
	// The video admission check keeps the canvas and frame-size limits but
	// allows long GIFs: the poster decodes only the first frame, and browsers
	// or the MP4 conversion play the rest.
	info, err := assets.InspectLinkPreviewMedia(data)
	if err != nil {
		return nil, fmt.Errorf("%w: inspect media: %v", ErrUnavailable, err)
	}
	if f.storeImage == nil {
		return nil, fmt.Errorf("store media: no image store configured")
	}
	// An animated WebP gets no still image: Chatto cannot decode its frames,
	// and browsers play the original. Clients that do not know media previews
	// then show a card without an image.
	animatedWebP := assets.IsAnimatedWebP(data)
	var poster []byte
	if !animatedWebP {
		if poster, err = assets.ProcessLinkPreviewPoster(data); err != nil {
			return nil, fmt.Errorf("%w: process media poster: %v", ErrUnavailable, err)
		}
	}
	original, err := f.storeImage(ctx, data, contentType, "link-preview"+extension)
	if err != nil {
		return nil, fmt.Errorf("store media: %w", err)
	}
	var still *evtv1.AssetRecord
	if poster != nil {
		if still, err = f.storeImage(ctx, poster, "image/webp", "link-preview.webp"); err != nil {
			return nil, fmt.Errorf("store media poster: %w", err)
		}
	}

	result := &FetchResult{
		EmbedType:  EmbedTypeMedia,
		ImageAsset: still,
		Media: &evtv1.MediaPreview{
			Original: original,
			Width:    uint32(info.Width),
			Height:   uint32(info.Height),
			Animated: animatedWebP || (info.Format == "gif" && info.Frames > 1),
		},
	}
	if parsed, err := url.Parse(rawURL); err == nil {
		result.SiteName = strings.TrimPrefix(parsed.Hostname(), "www.")
	}
	return result, nil
}

// giphyOEmbed holds the fields of a Giphy oEmbed response that Chatto uses.
type giphyOEmbed struct {
	Type  string `json:"type"`
	URL   string `json:"url"`
	Title string `json:"title"`
}

// IsGiphyPageURL reports whether rawURL is a Giphy GIF or sticker page. Giphy
// serves these pages to Chatto without Open Graph metadata, so Chatto uses
// Giphy's oEmbed endpoint, which needs no API key, to find the GIF.
func IsGiphyPageURL(rawURL string) bool {
	parsed, err := url.Parse(rawURL)
	if err != nil || parsed.Scheme != "https" {
		return false
	}
	host := strings.ToLower(parsed.Hostname())
	if host != "giphy.com" && host != "www.giphy.com" {
		return false
	}
	return strings.HasPrefix(parsed.Path, "/gifs/") || strings.HasPrefix(parsed.Path, "/stickers/")
}

// isGiphyMediaURL reports whether an oEmbed media URL is on Giphy's media
// hosts, so that the oEmbed response cannot send the fetch to another site.
func isGiphyMediaURL(rawURL string) bool {
	parsed, err := url.Parse(rawURL)
	if err != nil || parsed.Scheme != "https" {
		return false
	}
	return strings.HasSuffix(strings.ToLower(parsed.Hostname()), ".giphy.com")
}

// fetchGiphy resolves a Giphy page through oEmbed and returns a media preview
// of its GIF.
func (f *Fetcher) fetchGiphy(ctx context.Context, rawURL string) (*FetchResult, error) {
	ctx, cancel := context.WithTimeout(ctx, SocialPostFetchTimeout)
	defer cancel()

	endpoint := "https://giphy.com/services/oembed?" + url.Values{"url": {rawURL}}.Encode()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, fmt.Errorf("create oEmbed request: %w", err)
	}
	req.Header.Set("User-Agent", "ChattoBot/1.0 (Link Preview)")
	req.Header.Set("Accept", "application/json")
	resp, err := f.httpClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("fetch oEmbed: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("oEmbed returned status %d", resp.StatusCode)
	}
	var metadata giphyOEmbed
	if err := json.NewDecoder(io.LimitReader(resp.Body, MaxOEmbedSize)).Decode(&metadata); err != nil {
		return nil, fmt.Errorf("decode oEmbed: %w", err)
	}
	if metadata.Type != "photo" || !isGiphyMediaURL(metadata.URL) {
		return nil, fmt.Errorf("oEmbed has no Giphy media URL")
	}
	result, err := f.fetchMediaURL(ctx, metadata.URL)
	if err != nil {
		return nil, err
	}
	result.Title = metadata.Title
	result.SiteName = "GIPHY"
	return result, nil
}
