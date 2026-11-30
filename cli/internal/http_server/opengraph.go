package http_server

import (
	"bytes"
	"context"
	"fmt"
	"html"
	"regexp"
	"strings"
)

// app.html marks a block of default title and description tags. The server
// replaces the whole block, including the markers, with generated tags.
const (
	ogBlockStart = "<!-- OG_META_START -->"
	ogBlockEnd   = "<!-- OG_META_END -->"
)

// OpenGraphMeta holds metadata for OpenGraph tags.
type OpenGraphMeta struct {
	Title        string
	Description  string
	Image        string
	URL          string
	Type         string // "website" for all pages
	SiteName     string
	CanonicalURL string // set when the content lives on a different instance
}

// Regex patterns for route matching.
var (
	roomRoutePattern = regexp.MustCompile(`^/chat/([a-zA-Z0-9._-]+)/([a-zA-Z0-9_-]+)(?:/.*)?$`)
)

// generateTags returns the HTML string for OpenGraph meta tags.
func (meta *OpenGraphMeta) generateTags() string {
	var sb strings.Builder

	// These replace the defaults in the app.html block.
	sb.WriteString(fmt.Sprintf(`<title>%s</title>`, html.EscapeString(meta.Title)))
	sb.WriteString("\n\t\t")
	sb.WriteString(fmt.Sprintf(`<meta name="description" content="%s" />`, html.EscapeString(meta.Description)))
	sb.WriteString("\n\t\t")

	// Core OpenGraph tags
	sb.WriteString(fmt.Sprintf(`<meta property="og:title" content="%s" />`, html.EscapeString(meta.Title)))
	sb.WriteString("\n\t\t")
	sb.WriteString(fmt.Sprintf(`<meta property="og:description" content="%s" />`, html.EscapeString(meta.Description)))
	sb.WriteString("\n\t\t")
	sb.WriteString(fmt.Sprintf(`<meta property="og:url" content="%s" />`, html.EscapeString(meta.URL)))
	sb.WriteString("\n\t\t")
	sb.WriteString(fmt.Sprintf(`<meta property="og:type" content="%s" />`, html.EscapeString(meta.Type)))
	sb.WriteString("\n\t\t")
	sb.WriteString(fmt.Sprintf(`<meta property="og:site_name" content="%s" />`, html.EscapeString(meta.SiteName)))

	// Image tag (only if we have one)
	if meta.Image != "" {
		sb.WriteString("\n\t\t")
		sb.WriteString(fmt.Sprintf(`<meta property="og:image" content="%s" />`, html.EscapeString(meta.Image)))
	}

	// Logo tag (non-standard, but some validators check for it)
	if meta.Image != "" {
		sb.WriteString("\n\t\t")
		sb.WriteString(fmt.Sprintf(`<meta property="og:logo" content="%s" />`, html.EscapeString(meta.Image)))
	}

	// Twitter Card tags
	if meta.Image != "" {
		sb.WriteString("\n\t\t")
		sb.WriteString(`<meta name="twitter:card" content="summary_large_image" />`)
	} else {
		sb.WriteString("\n\t\t")
		sb.WriteString(`<meta name="twitter:card" content="summary" />`)
	}
	sb.WriteString("\n\t\t")
	sb.WriteString(fmt.Sprintf(`<meta name="twitter:title" content="%s" />`, html.EscapeString(meta.Title)))
	sb.WriteString("\n\t\t")
	sb.WriteString(fmt.Sprintf(`<meta name="twitter:description" content="%s" />`, html.EscapeString(meta.Description)))

	if meta.Image != "" {
		sb.WriteString("\n\t\t")
		sb.WriteString(fmt.Sprintf(`<meta name="twitter:image" content="%s" />`, html.EscapeString(meta.Image)))
	}

	// Canonical URL for content that lives on a different instance
	if meta.CanonicalURL != "" {
		sb.WriteString("\n\t\t")
		sb.WriteString(fmt.Sprintf(`<link rel="canonical" href="%s" />`, html.EscapeString(meta.CanonicalURL)))
	}

	return sb.String()
}

// getOpenGraphMeta determines the appropriate OpenGraph metadata for a URL path.
func (s *HTTPServer) getOpenGraphMeta(ctx context.Context, urlPath string) *OpenGraphMeta {
	baseURL := strings.TrimSuffix(s.config.Webserver.URL, "/")

	// Get server name for both site_name and og:title — server identity
	// is the single source of truth for link previews.
	serverName := "Chatto"
	description := "Come join our community!"
	if s.core != nil && s.core.ConfigModel() != nil {
		if name := s.core.ConfigModel().GetEffectiveServerName(); name != "" {
			serverName = name
		}
		if desc := s.core.ConfigModel().GetEffectiveDescription(); desc != "" {
			description = desc
		}
	}

	// The server banner doubles as the OG link-preview image.
	var defaultImage string
	if s.core != nil {
		width, height := 1200, 630
		bannerURL, err := s.core.GetServerBannerURL(ctx, &width, &height, "cover")
		if err == nil && bannerURL != "" {
			// Crawlers require an absolute og:image URL.
			defaultImage = configuredWebserverOrigin(s.config.Webserver.URL) + bannerURL
		}
	}

	// Default metadata (for /, /login, /register, etc.)
	defaultMeta := &OpenGraphMeta{
		Title:       serverName,
		Description: description,
		Image:       defaultImage,
		URL:         baseURL + urlPath,
		Type:        "website",
		SiteName:    serverName,
	}

	// Check for room routes: /chat/{serverSegment}/{roomSegment}/*
	var serverSegment, roomSegment string
	if matches := roomRoutePattern.FindStringSubmatch(urlPath); len(matches) > 2 {
		serverSegment = matches[1]
		roomSegment = matches[2]
	}

	// Remote server: we can't look up the resource locally, but we can
	// point crawlers to the canonical URL on the server that owns it.
	if roomSegment != "" && !isSpecialRoute(roomSegment) && serverSegment != "" && serverSegment != "-" {
		canonicalURL := fmt.Sprintf("https://%s/chat/-/%s", serverSegment, roomSegment)
		defaultMeta.CanonicalURL = canonicalURL
		defaultMeta.URL = canonicalURL
		return defaultMeta
	}

	return defaultMeta
}

// isSpecialRoute returns true for route segments that look like room IDs but aren't.
func isSpecialRoute(segment string) bool {
	specialRoutes := map[string]bool{
		"admin":    true,
		"settings": true,
		"spaces":   true,
		"dm":       true,
	}
	return specialRoutes[segment]
}

// injectOpenGraphTags replaces the marked block of default tags in HTML content
// with generated tags. Content without a complete block is returned unchanged.
func (s *HTTPServer) injectOpenGraphTags(ctx context.Context, content []byte, urlPath string) []byte {
	before, rest, found := bytes.Cut(content, []byte(ogBlockStart))
	if !found {
		return content
	}
	_, after, found := bytes.Cut(rest, []byte(ogBlockEnd))
	if !found {
		return content
	}
	ogTags := s.getOpenGraphMeta(ctx, urlPath).generateTags()
	result := make([]byte, 0, len(before)+len(ogTags)+len(after))
	result = append(result, before...)
	result = append(result, ogTags...)
	return append(result, after...)
}
