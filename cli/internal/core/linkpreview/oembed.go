package linkpreview

import (
	"context"
	"encoding/json"
	"encoding/xml"
	"io"
	"iter"
	"mime"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"

	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

// Discovered metadata has a short deadline so an optional endpoint does not
// keep the composer waiting for an otherwise usable Open Graph card.
const discoveredOEmbedTimeout = 3 * time.Second

type oEmbedEndpoint struct {
	url   *url.URL
	isXML bool
}

// oEmbedMetadata holds the fields that Chatto can use in its native previews.
// Provider-supplied HTML and author and provider links are ignored.
type oEmbedMetadata struct {
	XMLName      xml.Name `json:"-" xml:"oembed"`
	Type         string   `json:"type" xml:"type"`
	URL          string   `json:"url" xml:"url"`
	Title        string   `json:"title" xml:"title"`
	ProviderName string   `json:"provider_name" xml:"provider_name"`
	ThumbnailURL string   `json:"thumbnail_url" xml:"thumbnail_url"`
}

// discoverOEmbedEndpoint selects one advertised endpoint. Relative references
// resolve against the final page URL. The advertised query is sent as written.
func discoverOEmbedEndpoint(pageURL *url.URL, headers []string, page *html.Node) *oEmbedEndpoint {
	for _, header := range headers {
		for member := range splitLinkHeader(header) {
			target, params, ok := strings.Cut(strings.TrimSpace(member), ">")
			if !ok || !strings.HasPrefix(target, "<") {
				continue
			}
			_, attrs, err := mime.ParseMediaType("link" + params)
			if err != nil || attrs["anchor"] != "" {
				continue
			}
			if endpoint := parseOEmbedEndpoint(pageURL, target[1:], attrs["rel"], attrs["type"]); endpoint != nil {
				return endpoint
			}
		}
	}

	for element := range page.ChildNodes() {
		if element.DataAtom != atom.Html {
			continue
		}
		for head := range element.ChildNodes() {
			if head.DataAtom != atom.Head {
				continue
			}
			for link := range head.ChildNodes() {
				if link.DataAtom != atom.Link {
					continue
				}
				var href, rel, mediaType string
				for _, attr := range link.Attr {
					switch attr.Key {
					case "href":
						href = attr.Val
					case "rel":
						rel = attr.Val
					case "type":
						mediaType = attr.Val
					}
				}
				if endpoint := parseOEmbedEndpoint(pageURL, href, rel, mediaType); endpoint != nil {
					return endpoint
				}
			}
		}
	}
	return nil
}

// splitLinkHeader separates link values without splitting a URI or a quoted
// parameter that contains a comma.
func splitLinkHeader(value string) iter.Seq[string] {
	return func(yield func(string) bool) {
		var inURI, inQuote, escaped bool
		start := 0
		for i, char := range value {
			switch {
			case escaped:
				escaped = false
			case inQuote:
				escaped = char == '\\'
				if char == '"' {
					inQuote = false
				}
			case inURI:
				inURI = char != '>'
			case char == '<':
				inURI = true
			case char == '"':
				inQuote = true
			case char == ',':
				if !yield(value[start:i]) {
					return
				}
				start = i + 1
			}
		}
		yield(value[start:])
	}
}

func parseOEmbedEndpoint(pageURL *url.URL, href, rel, mediaType string) *oEmbedEndpoint {
	relations := strings.Fields(strings.ToLower(rel))
	// Flickr advertises its oEmbed endpoint with rel="alternative".
	if !slices.Contains(relations, "alternate") && !slices.Contains(relations, "alternative") {
		return nil
	}
	mediaType, _, err := mime.ParseMediaType(mediaType)
	if err != nil || (mediaType != "application/json+oembed" && mediaType != "text/xml+oembed") {
		return nil
	}
	endpoint := resolveOEmbedURL(pageURL, href)
	if endpoint == nil {
		return nil
	}
	return &oEmbedEndpoint{url: endpoint, isXML: mediaType == "text/xml+oembed"}
}

// resolveOEmbedURL accepts HTTP(S) URLs without embedded credentials. Only
// discovery links can be relative. Network policy is enforced by the client.
func resolveOEmbedURL(base *url.URL, raw string) *url.URL {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil
	}
	target, err := url.Parse(raw)
	if err != nil {
		return nil
	}
	if base != nil {
		target = base.ResolveReference(target)
	}
	if (target.Scheme != "https" && target.Scheme != "http") || target.Hostname() == "" || target.User != nil {
		return nil
	}
	return target
}

// fetchDiscoveredOEmbed uses the page client's destination checks and keeps
// redirects on the advertised endpoint's origin. The second return value
// indicates that the provider declared the resource private.
func (f *Fetcher) fetchDiscoveredOEmbed(ctx context.Context, endpoint oEmbedEndpoint) (oEmbedMetadata, bool) {
	ctx, cancel := context.WithTimeout(ctx, discoveredOEmbedTimeout)
	defer cancel()

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint.url.String(), nil)
	if err != nil {
		return oEmbedMetadata{}, false
	}
	req.Header.Set("User-Agent", "ChattoBot/1.0 (Link Preview)")
	if endpoint.isXML {
		req.Header.Set("Accept", "text/xml, application/xml")
	} else {
		req.Header.Set("Accept", "application/json")
	}

	// Copy the client so page and provider requests retain their own redirect
	// policies. A redirect must not forward the endpoint query as a referrer.
	client := *f.httpClient
	client.CheckRedirect = func(req *http.Request, via []*http.Request) error {
		if len(via) >= 5 || req.URL.User != nil || !sameOrigin(req.URL.String(), endpoint.url.String()) {
			return http.ErrUseLastResponse
		}
		req.Header.Del("Referer")
		if f.httpClient.CheckRedirect != nil {
			return f.httpClient.CheckRedirect(req, via)
		}
		return nil
	}
	resp, err := client.Do(req)
	if err != nil {
		return oEmbedMetadata{}, false
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusUnauthorized {
		return oEmbedMetadata{}, true
	}
	if resp.StatusCode != http.StatusOK {
		return oEmbedMetadata{}, false
	}

	body, err := io.ReadAll(io.LimitReader(resp.Body, MaxOEmbedSize+1))
	if err != nil || len(body) > MaxOEmbedSize {
		return oEmbedMetadata{}, false
	}
	var metadata oEmbedMetadata
	if endpoint.isXML {
		err = xml.Unmarshal(body, &metadata)
	} else {
		err = json.Unmarshal(body, &metadata)
	}
	if err != nil {
		return oEmbedMetadata{}, false
	}
	switch metadata.Type {
	case "photo", "link", "video", "rich":
		return metadata, false
	default:
		return oEmbedMetadata{}, false
	}
}
