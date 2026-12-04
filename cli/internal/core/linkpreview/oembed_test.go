package linkpreview

import (
	"context"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestFetchDiscoveredOEmbedPhoto(t *testing.T) {
	const page = "https://short.example/cat"
	const finalPage = "https://gallery.example/photos/cat?source=chat"
	const image = "https://images.example/cat.gif"
	gif := encodeTestGIF(t, 2)
	var stored []storedMedia
	var requests []string
	fetcher := newMediaTestFetcher(func(req *http.Request) (*http.Response, error) {
		requests = append(requests, req.URL.String())
		switch req.URL.Path {
		case "/cat":
			redirect := response(http.StatusFound, "", "")
			redirect.Header.Set("Location", finalPage)
			return redirect, nil
		case "/photos/cat":
			page := response(http.StatusOK, "text/html", `<head>
				<link rel="alternative" type="application/json+oembed" href="../preview?url=cat&amp;format=json">
				<title>Gallery</title>
				<meta property="og:image" content="https://images.example/poster.png">
			</head>`)
			page.Request = req
			return page, nil
		case "/preview":
			assert.Equal(t, "application/json", req.Header.Get("Accept"))
			return response(http.StatusOK, "application/json", `{
				"type":"photo", "url":"`+image+`", "title":"Cat", "provider_name":"Gallery"
			}`), nil
		case "/cat.gif":
			return response(http.StatusOK, "image/gif", string(gif)), nil
		default:
			t.Fatalf("unexpected request %q", req.URL)
			return nil, nil
		}
	}, &stored)

	result, err := fetcher.Fetch(context.Background(), page)
	require.NoError(t, err)
	assert.Equal(t, []string{page, finalPage, "https://gallery.example/preview?url=cat&format=json", image}, requests)
	assert.Equal(t, EmbedTypeMedia, result.EmbedType)
	assert.Equal(t, "Cat", result.Title)
	assert.Equal(t, "Gallery", result.SiteName)
	assert.True(t, result.Media.GetAnimated())
	require.Len(t, stored, 2)
	assert.Equal(t, gif, stored[0].data)
	assert.Equal(t, page, result.ToProto(page).GetUrl())
}

func TestFetchDiscoveredXMLFromLinkHeader(t *testing.T) {
	const initialPage = "https://short.example/cat"
	const finalPage = "https://videos.example/posts/cat"
	const endpoint = "https://embed.example/metadata?tags=cat,dance"
	const thumbnail = "https://images.example/cat.png"
	png := encodeTestPNG(t)
	var stored []storedMedia
	var requests []string
	fetcher := newMediaTestFetcher(func(req *http.Request) (*http.Response, error) {
		requests = append(requests, req.URL.String())
		switch req.URL.String() {
		case initialPage:
			redirect := response(http.StatusFound, "", "")
			redirect.Header.Set("Location", finalPage)
			return redirect, nil
		case finalPage:
			page := response(http.StatusOK, "text/html", `<meta property="og:description" content="Open Graph description">`)
			page.Header.Add("Link", `</styles>; rel=preload, <`+endpoint+`>; title="Cat, dance"; rel="alternate"; type="text/xml+oembed"`)
			return page, nil
		case endpoint:
			assert.Empty(t, req.Referer())
			return response(http.StatusOK, "text/xml", `<oembed>
				<type>video</type><title>Cat dance</title><provider_name>Videos</provider_name>
				<thumbnail_url>`+thumbnail+`</thumbnail_url>
				<html>&lt;iframe src="https://player.example/cat"&gt;&lt;/iframe&gt;</html>
			</oembed>`), nil
		case thumbnail:
			return response(http.StatusOK, "image/png", string(png)), nil
		default:
			t.Fatalf("unexpected request %q", req.URL)
			return nil, nil
		}
	}, &stored)

	result, err := fetcher.Fetch(context.Background(), initialPage)
	require.NoError(t, err)
	assert.Equal(t, []string{initialPage, finalPage, endpoint, thumbnail}, requests)
	assert.Equal(t, "generic", result.EmbedType)
	assert.Equal(t, "Cat dance", result.Title)
	assert.Equal(t, "Videos", result.SiteName)
	assert.Equal(t, "Open Graph description", result.Description)
	assert.Empty(t, result.EmbedID)
	assert.Nil(t, result.Media)
	assert.Len(t, stored, 1)
	assert.Equal(t, "image/webp", result.ImageAsset.GetContentType())
}

func TestFetchDiscoveredOEmbedFallback(t *testing.T) {
	tests := []struct {
		name        string
		href        string
		status      int
		body        string
		redirect    string
		wantPrivate bool
	}{
		{name: "malformed response", href: "/preview", status: 200, body: `{"type":"photo"`},
		{name: "oversized response", href: "/preview", status: 200, body: `{"type":"link","title":"Ignored"}` + strings.Repeat(" ", MaxOEmbedSize)},
		{name: "unsupported type", href: "/preview", status: 200, body: `{"type":"unknown","title":"Ignored"}`},
		{name: "unsupported scheme", href: "file:///preview"},
		{name: "credentials", href: "https://user:pass@gallery.example/preview"},
		{name: "cross-origin redirect", href: "/preview", status: 302, redirect: "https://other.example/preview"},
		{name: "provider failure", href: "/preview", status: 503},
		{name: "private resource", href: "/preview", status: 401, wantPrivate: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var stored []storedMedia
			var requests []string
			fetcher := newMediaTestFetcher(func(req *http.Request) (*http.Response, error) {
				requests = append(requests, req.URL.String())
				switch req.URL.String() {
				case "https://gallery.example/page":
					return response(http.StatusOK, "text/html", `<head>
						<link rel="alternate" type="application/json+oembed" href="`+tt.href+`">
						<meta property="og:title" content="Gallery page">
					</head>`), nil
				case "https://gallery.example/preview":
					resp := response(tt.status, "application/json", tt.body)
					if tt.redirect != "" {
						resp.Header.Set("Location", tt.redirect)
					}
					return resp, nil
				default:
					t.Fatalf("unexpected request %q", req.URL)
					return nil, nil
				}
			}, &stored)

			result, err := fetcher.Fetch(context.Background(), "https://gallery.example/page")
			if tt.wantPrivate {
				require.ErrorIs(t, err, ErrUnavailable)
				require.Nil(t, result)
			} else {
				require.NoError(t, err)
				assert.Equal(t, "Gallery page", result.Title)
				assert.Equal(t, "generic", result.EmbedType)
			}
			if tt.status == 0 {
				assert.Len(t, requests, 1)
			} else {
				assert.Len(t, requests, 2)
			}
			assert.Empty(t, stored)
		})
	}
}

func TestFetchDiscoveredOEmbedPhotoFallsBackWithSharedDeadline(t *testing.T) {
	const page = "https://gallery.example/photos/cat"
	const photo = "https://images.example/cat.gif"
	const thumbnail = "https://images.example/thumbnail.png"
	const ogImage = "https://images.example/poster.png"
	png := encodeTestPNG(t)

	for _, tt := range []struct {
		name      string
		openGraph string
		wantImage string
	}{
		{name: "oEmbed thumbnail", wantImage: thumbnail},
		{name: "Open Graph image", openGraph: `<meta property="og:image" content="` + ogImage + `">`, wantImage: ogImage},
	} {
		t.Run(tt.name, func(t *testing.T) {
			var stored []storedMedia
			var deadlines []time.Time
			fetcher := newMediaTestFetcher(func(req *http.Request) (*http.Response, error) {
				switch req.URL.String() {
				case page:
					return response(http.StatusOK, "text/html", `<head>
						<link rel="alternate" type="application/json+oembed" href="/preview">
						`+tt.openGraph+`
					</head>`), nil
				case "https://gallery.example/preview":
					return response(http.StatusOK, "application/json", `{
						"type":"photo", "url":"`+photo+`", "thumbnail_url":"`+thumbnail+`", "title":"Cat"
					}`), nil
				case photo, tt.wantImage:
					deadline, ok := req.Context().Deadline()
					assert.True(t, ok, "the image request has a deadline")
					deadlines = append(deadlines, deadline)
					if req.URL.String() == photo {
						return response(http.StatusNotFound, "text/plain", ""), nil
					}
					return response(http.StatusOK, "image/png", string(png)), nil
				default:
					t.Fatalf("unexpected request %q", req.URL)
					return nil, nil
				}
			}, &stored)
			fetcher.imageClient = &http.Client{Transport: fetcher.imageClient.Transport, Timeout: ImageFetchTimeout}

			result, err := fetcher.Fetch(context.Background(), page)
			require.NoError(t, err)
			require.Len(t, deadlines, 2)
			assert.True(t, deadlines[0].Equal(deadlines[1]), "the two image requests share the same deadline")
			assert.Equal(t, "generic", result.EmbedType)
			assert.Equal(t, "Cat", result.Title)
			assert.Nil(t, result.Media)
			assert.Equal(t, "image/webp", result.ImageAsset.GetContentType())
			assert.Len(t, stored, 1)
		})
	}
}
