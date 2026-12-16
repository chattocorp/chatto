package http_server

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"net/url"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/chattocorp/chatto/cli/internal/assets"
	"github.com/chattocorp/chatto/cli/internal/authctx"
	"github.com/chattocorp/chatto/cli/internal/core"
	"github.com/chattocorp/chatto/cli/internal/core/linkpreview"
	"github.com/chattocorp/chatto/cli/internal/core/remoteimage"
	evtv1 "github.com/chattocorp/chatto/cli/internal/pb/chatto/core/evt/v1"
	"github.com/chattocorp/chatto/cli/pkg/signedurl"
	"github.com/gin-gonic/gin"
)

const protectedAssetCacheControl = "private, no-store"

func (s *HTTPServer) setupAssetRoutes() {
	// Server assets use *path which catches everything including /t/signedPath for transforms
	// The serveServerAsset handler detects and routes transform requests appropriately
	// These handlers probe both NATS and S3 backends automatically
	s.router.GET("/assets/server/*path", s.serveServerAsset)
	s.router.GET("/assets/remote/:preset/:signature", s.serveRemoteImage)
	s.router.GET("/assets/files/:assetID", s.serveStableAttachment)
	s.router.GET("/assets/files/:assetID/image/:dimensions/:fit", s.serveStableTransformedAttachment)
	s.router.GET("/assets/hls/:assetID/master.m3u8", s.serveHLSMasterPlaylist)
	s.router.GET("/assets/hls/:assetID/renditions/:rendition/playlist.m3u8", s.serveHLSMediaPlaylist)
	s.router.GET("/assets/hls/:assetID/renditions/:rendition/segments/:segment", s.serveHLSSegment)
}

// transformRequest holds the parameters for a transformed asset request.
// This allows sharing the transformation logic between different asset types.
type transformRequest struct {
	// ResourceID1 and ResourceID2 are used for signing verification.
	// For attachments: ("attachment", attachmentID)
	// For server assets: ("server", key)
	ResourceID1 string
	ResourceID2 string
	SignedPath  string
	// CachePrefix distinguishes cache keys between asset types (e.g., "attachment", "server")
	CachePrefix string
	// AssetID is used for ETag generation and logging
	AssetID string
	// Options selects the preview format. Nil uses the default image transform.
	Options *assets.TransformOptions
	// FetchAsset returns the asset data and content type. Concurrent requests
	// for the same derivative call it only once, after Authorize.
	// The reader will be closed if it implements io.Closer.
	FetchAsset func(ctx context.Context) (io.Reader, string, error)
	// Authorize checks if access is allowed. Return true if authorized.
	// It runs before the cache lookup and FetchAsset, so it must not depend on
	// FetchAsset. If nil, asset is considered public and no authorization is
	// needed.
	Authorize func(c *gin.Context) bool
	// Remote marks a public source on another host, whose image can change
	// at its URL and can fail. The pipeline then sends a content-based ETag
	// and a short Cache-Control, caches animated GIFs to spare the remote
	// host, and lets clients cache failures briefly. See ADR-128.
	Remote bool
	// StaleAssetID names an older cached derivative of the same image. When
	// the source fails, the pipeline serves that copy instead of an error.
	// The remote image route uses it for the previous cache generation.
	StaleAssetID string
}

// cacheControl returns the Cache-Control header of a successful response.
func (r transformRequest) cacheControl() string {
	if r.Remote {
		return remoteImageCacheControl
	}
	return transformedAssetCacheControl(r.Authorize == nil)
}

// etag returns the ETag of one derivative. Stored assets never change at
// their URL, so their ETag names the asset and size. A remote image can
// change, so its ETag names the content.
func (r transformRequest) etag(params *signedurl.TransformParams, data []byte) string {
	if r.Remote {
		sum := sha256.Sum256(data)
		return fmt.Sprintf("\"%s\"", hex.EncodeToString(sum[:16]))
	}
	return fmt.Sprintf("\"%s-%d-%d-%s\"", r.AssetID, params.Width, params.Height, params.Fit)
}

type assetDeliveryMode int

const (
	deliveryChattoStream assetDeliveryMode = iota
	deliveryS3Redirect
)

const largeAttachmentRedirectThreshold = 32 << 20

func protectedAssetDeliveryMode(attachment *evtv1.Attachment) assetDeliveryMode {
	if attachment == nil {
		return deliveryChattoStream
	}
	// S3 serves the stored type verbatim, without Chatto's sandbox policy.
	contentType, passive := originalAttachmentResponseType(attachment.GetContentType())
	if !passive {
		return deliveryChattoStream
	}
	if storage := attachment.GetStorage(); storage != nil {
		if _, ok := storage.GetAsset().(*evtv1.DeprecatedAsset_S3); !ok {
			return deliveryChattoStream
		}
	}
	if strings.HasPrefix(contentType, "video/") || strings.HasPrefix(contentType, "audio/") {
		return deliveryS3Redirect
	}
	if attachment.GetSize() >= largeAttachmentRedirectThreshold {
		return deliveryS3Redirect
	}
	return deliveryChattoStream
}

func (s *HTTPServer) serveServerAsset(c *gin.Context) {
	path := c.Param("path")

	// Trim leading slash
	if len(path) > 0 && path[0] == '/' {
		path = path[1:]
	}

	// /assets/server/* is intentionally unauthenticated and may only serve
	// explicitly public, server-scoped assets. Classify the base key before
	// transform signature parsing, derivative-cache access, object reads, or
	// image transformation so shared-store private objects always look absent.
	key := path
	signedPath := ""
	transformRequest := false
	if idx := strings.LastIndex(path, "/t/"); idx != -1 {
		transformRequest = true
		key = path[:idx]
		signedPath = path[idx+3:]
	}
	location, public := s.core.ResolvePublicServerAsset(c.Request.Context(), key)
	if key == "" || !public {
		c.JSON(http.StatusNotFound, gin.H{"error": "Asset not found"})
		return
	}
	if transformRequest && signedPath == "" {
		c.JSON(http.StatusNotFound, gin.H{"error": "Asset not found"})
		return
	}

	// Check if this is a transform request: path ends with /t/{signedPath}
	// Pattern: {key}/t/{signedPath}
	if transformRequest {
		s.serveTransformedServerAsset(c, key, signedPath, location)
		return
	}

	s.logger.Debug("Serving server asset", "asset_id", key)

	// Probe both NATS and S3 backends
	reader, info, err := s.core.GetPublicServerAsset(c.Request.Context(), location)
	if err != nil {
		s.logger.Error("Failed to get server asset", "error", err, "asset_id", key)
		c.JSON(http.StatusNotFound, gin.H{"error": "Asset not found"})
		return
	}
	// Close the reader if it implements io.Closer
	if closer, ok := reader.(io.Closer); ok {
		defer closer.Close()
	}

	// Get content type, fall back to extension-based detection
	contentType := info.ContentType
	if contentType == "" {
		contentType = getContentType(key)
	}

	// Immutable asset - cache forever
	c.Header("Cache-Control", "public, max-age=31536000, immutable")
	c.Header("ETag", fmt.Sprintf("\"%s\"", key))
	c.Header("Vary", "Accept-Encoding")
	if requestETagMatches(c.GetHeader("If-None-Match"), c.Writer.Header().Get("ETag")) {
		c.Status(http.StatusNotModified)
		return
	}

	if serveServerVideoRange(c, contentType, info.Size, reader) {
		return
	}

	c.DataFromReader(
		http.StatusOK,
		info.Size,
		contentType,
		reader,
		nil,
	)
}

// maxBufferedServerVideoSize bounds the public server video that
// serveServerAsset reads into memory to answer a byte-range request. The
// link_preview_media job stores no larger MP4.
const maxBufferedServerVideoSize = linkpreview.MaxMediaSize

// bufferedServerVideoSlots bounds the byte-range responses that buffer a
// server video at the same time in this process, so unauthenticated requests
// can hold at most 4 × maxBufferedServerVideoSize bytes.
var bufferedServerVideoSlots = make(chan struct{}, 4)

// bufferedServerVideoSlotWait bounds how long a range request waits for a
// free slot. Normal contention ends well within it, and the request keeps
// range support. Beyond it, the request streams the complete video, so slow
// or stalled clients cannot block video delivery. A variable, so that tests
// can shorten it.
var bufferedServerVideoSlotWait = 10 * time.Second

// bufferedServerVideoWriteTimeout bounds how long one buffered response may
// take to send, and so how long a slow reader holds a slot.
const bufferedServerVideoWriteTimeout = time.Minute

// serveServerVideoRange answers a byte-range request for a public server
// video and reports whether it did. Browsers request video in ranges, and
// Safari plays only video that answers them. The object stores give no
// seekable reader, so the video is read into memory. While all slots are in
// use, the request waits for a free one for at most
// bufferedServerVideoSlotWait. Requests without a Range header, videos larger
// than the limit, and requests that waited too long stream the complete video
// instead.
func serveServerVideoRange(c *gin.Context, contentType string, size int64, reader io.Reader) bool {
	if !strings.HasPrefix(contentType, "video/") || size > maxBufferedServerVideoSize || c.GetHeader("Range") == "" {
		return false
	}
	wait := time.NewTimer(bufferedServerVideoSlotWait)
	defer wait.Stop()
	select {
	case bufferedServerVideoSlots <- struct{}{}:
		defer func() { <-bufferedServerVideoSlots }()
	case <-wait.C:
		return false
	case <-c.Request.Context().Done():
		// The client went away; there is nobody to answer.
		return true
	}
	data, err := io.ReadAll(io.LimitReader(reader, maxBufferedServerVideoSize+1))
	if err != nil || int64(len(data)) > maxBufferedServerVideoSize {
		c.JSON(http.StatusNotFound, gin.H{"error": "Asset not found"})
		return true
	}
	// A writer without deadline support keeps the server's defaults; the
	// slot count still bounds the memory.
	_ = http.NewResponseController(c.Writer).SetWriteDeadline(time.Now().Add(bufferedServerVideoWriteTimeout))
	c.Header("Content-Type", contentType)
	http.ServeContent(c.Writer, c.Request, "", time.Time{}, bytes.NewReader(data))
	return true
}

// serveStableAttachment serves the canonical authenticated asset URL:
//
//	/assets/files/{assetID}
//
// The URL identifies the binary, while the access ticket (or, for API clients,
// the request's cookie/bearer token) authorizes access. download=1 streams the
// original with an attachment disposition, including when storage is on S3.
func (s *HTTPServer) serveStableAttachment(c *gin.Context) {
	ctx := c.Request.Context()
	assetID := c.Param("assetID")

	attachment, ok := s.resolveStableAttachment(c, ctx, assetID, nil)
	if !ok {
		return
	}

	download := c.Query("download") == "1"
	if !download && protectedAssetDeliveryMode(attachment) == deliveryS3Redirect {
		if presignedURL, err := s.core.TryPresignedAttachmentURL(ctx, attachment, core.S3AssetRedirectTTL); err == nil {
			c.Header("Cache-Control", protectedAssetCacheControl)
			c.Redirect(http.StatusFound, presignedURL)
			return
		}
	}

	reader, info, err := s.core.GetAttachmentReader(ctx, attachment)
	if err != nil {
		s.logger.Error("Failed to get stable attachment", "error", err, "attachment_id", assetID)
		c.JSON(http.StatusNotFound, gin.H{"error": "Attachment not found"})
		return
	}
	if closer, ok := reader.(io.Closer); ok {
		defer closer.Close()
	}

	contentType := setOriginalAttachmentSecurityHeaders(c, info.ContentType)
	if download {
		c.Header("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{
			"filename": attachmentDownloadFilename(attachment.GetFilename()),
		}))
	}

	c.Header("Cache-Control", protectedAssetCacheControl)
	c.Header("ETag", fmt.Sprintf("\"%s\"", assetID))
	c.Header("Vary", "Accept-Encoding, Authorization, Cookie")
	// Chatto-backed streams are sequential. Seekable media delivery requires an
	// S3 redirect, whose object server handles byte ranges directly.
	c.Header("Accept-Ranges", "none")
	c.DataFromReader(http.StatusOK, info.Size, contentType, reader, nil)
}

const originalAttachmentSandboxCSP = "sandbox"

// attachmentDownloadFilename removes path components and control characters
// before the MIME encoder quotes or encodes the user-supplied filename.
func attachmentDownloadFilename(filename string) string {
	filename = filepath.Base(strings.ReplaceAll(filename, "\\", "/"))
	filename = strings.Map(func(r rune) rune {
		if r < 32 || r == 127 {
			return -1
		}
		return r
	}, filename)
	if filename == "" || filename == "." || filename == ".." || filename == "/" {
		return "attachment"
	}
	return filename
}

// setOriginalAttachmentSecurityHeaders sets the security headers for an
// original attachment response and returns the Content-Type to send with it.
func setOriginalAttachmentSecurityHeaders(c *gin.Context, storedContentType string) string {
	contentType, passive := originalAttachmentResponseType(storedContentType)
	c.Header("X-Content-Type-Options", "nosniff")
	if !passive {
		c.Header("Content-Security-Policy", originalAttachmentSandboxCSP)
		// The document may load external resources after preview consent. Do not
		// expose its ticketed URL through those requests' Referer headers.
		c.Header("Referrer-Policy", "no-referrer")
	}
	return contentType
}

// passiveAttachmentMediaTypes are the media types that a browser displays
// without running uploaded scripts. Original attachments of these types do
// not need the sandbox policy, and only these types may redirect to S3.
var passiveAttachmentMediaTypes = map[string]bool{
	"image/png":       true,
	"image/jpeg":      true,
	"image/gif":       true,
	"image/webp":      true,
	"image/avif":      true,
	"text/plain":      true,
	"application/pdf": true,
}

// originalAttachmentResponseType returns the canonical Content-Type for an
// original attachment response and whether the type is passive. The
// stored type is client-declared and older records were not normalized, so
// every response is classified again here. Types that are not on the passive
// allowlist, including malformed and unknown types, need the sandbox policy.
func originalAttachmentResponseType(storedContentType string) (contentType string, passive bool) {
	contentType, ok := core.CanonicalContentType(storedContentType)
	if !ok {
		return contentType, false
	}
	mediaType, _, _ := strings.Cut(contentType, ";")
	return contentType, passiveAttachmentMediaTypes[mediaType] ||
		strings.HasPrefix(mediaType, "video/") ||
		strings.HasPrefix(mediaType, "audio/")
}

// serveStableTransformedAttachment serves an authenticated image derivative:
//
//	/assets/files/{assetID}/image/{width}x{height}/{fit}
//
// Transform dimensions remain visible and stable in the URL. Authorization
// comes from the asset-scoped access ticket or request credentials.
func (s *HTTPServer) serveStableTransformedAttachment(c *gin.Context) {
	ctx := c.Request.Context()
	assetID := c.Param("assetID")
	params, err := parseStableTransformParams(c.Param("dimensions"), c.Param("fit"))
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}

	attachment, ok := s.resolveStableAttachment(c, ctx, assetID, params)
	if !ok {
		return
	}

	s.serveTransformedAssetWithParams(c, transformRequest{
		CachePrefix: AttachmentStableCachePrefix,
		AssetID:     assetID,
		Options:     &assets.TransformOptions{JPEGQuality: AttachmentDerivativeJPEGQuality, PreserveAPNG: true},
		FetchAsset: func(ctx context.Context) (io.Reader, string, error) {
			reader, info, err := s.core.GetAttachmentReader(ctx, attachment)
			if err != nil {
				return nil, "", err
			}
			return reader, info.ContentType, nil
		},
		Authorize: func(c *gin.Context) bool { return true },
	}, params)
}

const (
	// AttachmentDerivativeJPEGQuality keeps displayed attachment images compact
	// without changing the encoding quality of public server assets.
	AttachmentDerivativeJPEGQuality = 75
	// AttachmentStableCachePrefix is versioned whenever attachment derivative
	// encoding changes so older cached bytes cannot be reused.
	AttachmentStableCachePrefix = core.AttachmentDerivativeCacheResource
)

func parseStableTransformParams(dimensions, fit string) (*signedurl.TransformParams, error) {
	widthText, heightText, ok := strings.Cut(dimensions, "x")
	if !ok {
		return nil, fmt.Errorf("invalid dimensions")
	}
	width, err := strconv.Atoi(widthText)
	if err != nil {
		return nil, fmt.Errorf("invalid width")
	}
	height, err := strconv.Atoi(heightText)
	if err != nil {
		return nil, fmt.Errorf("invalid height")
	}
	params := &signedurl.TransformParams{Width: width, Height: height, Fit: fit}
	if params.Width < 1 || params.Width > 2048 {
		return nil, fmt.Errorf("width out of range [1, 2048]: %d", params.Width)
	}
	if params.Height < 1 || params.Height > 2048 {
		return nil, fmt.Errorf("height out of range [1, 2048]: %d", params.Height)
	}
	if params.Fit != "contain" && params.Fit != "cover" && params.Fit != "exact" {
		return nil, fmt.Errorf("invalid fit mode: %s", params.Fit)
	}
	return params, nil
}

func (s *HTTPServer) resolveStableAttachment(c *gin.Context, ctx context.Context, assetID string, params *signedurl.TransformParams) (*evtv1.Attachment, bool) {
	if assetID == "" {
		c.JSON(http.StatusNotFound, gin.H{"error": "Attachment not found"})
		return nil, false
	}

	userID, authCtx, ok := s.resolveStableAssetViewerID(c, ctx, assetID, params)
	if !ok {
		return nil, false
	}
	return s.resolveAttachmentForViewer(c, authCtx, assetID, userID)
}

func (s *HTTPServer) resolveAttachmentForViewer(c *gin.Context, ctx context.Context, assetID, userID string) (*evtv1.Attachment, bool) {
	state := s.core.GetAssetState(assetID)
	declared := state.Creation
	if declared == nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "Attachment not found"})
		return nil, false
	}
	roomID := state.RoomID
	if roomID == "" {
		s.logger.Warn("Asset has no room scope", "attachment_id", assetID)
		c.JSON(http.StatusForbidden, gin.H{"error": "Access denied"})
		return nil, false
	}

	kind, err := s.core.FindRoomKind(ctx, roomID)
	if err != nil {
		s.logger.Error("Failed to resolve room kind for stable attachment auth", "error", err, "room_id", roomID)
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to verify access"})
		return nil, false
	}
	isMember, err := s.core.RoomMembershipExists(ctx, kind, userID, roomID)
	if err != nil {
		s.logger.Error("Failed to check stable attachment room membership", "error", err)
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to verify access"})
		return nil, false
	}
	if !isMember {
		c.JSON(http.StatusForbidden, gin.H{"error": "Access denied: not a member of the room"})
		return nil, false
	}
	canRead, err := s.core.CanReadRoomAsset(ctx, userID, kind, roomID, assetID)
	if err != nil {
		s.logger.Error("Failed to check stable attachment message-read permission", "error", err)
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to verify access"})
		return nil, false
	}
	if !canRead {
		c.JSON(http.StatusForbidden, gin.H{"error": "Access denied"})
		return nil, false
	}

	attachment := core.AttachmentFromAsset(declared.GetAsset())
	if attachment == nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "Attachment not found"})
		return nil, false
	}
	attachment.RoomId = roomID
	return attachment, true
}

// resolveHLS authorizes one HLS playlist or segment request. Every request
// checks the source-video access ticket and the room membership of its user
// again, so membership loss revokes a playlist ticket that was already issued.
// Callers accept only segment IDs and roles from the durable HLS manifest.
func (s *HTTPServer) resolveHLS(c *gin.Context) (*evtv1.AssetProcessedHLS, string, bool) {
	assetID := c.Param("assetID")
	access := c.Query("access")
	if assetID == "" || access == "" {
		c.JSON(http.StatusForbidden, gin.H{"error": "HLS access ticket required"})
		return nil, "", false
	}
	ticket, err := signedurl.ParseSignedHLSAccessTicket(s.config.Core.Assets.SigningSecret, access)
	if err != nil {
		s.logger.Warn("Invalid HLS access ticket", "error", err, "asset_id", assetID)
		c.JSON(http.StatusForbidden, gin.H{"error": "Invalid HLS access ticket"})
		return nil, "", false
	}
	if ticket.Expired(time.Now().Unix()) {
		c.JSON(http.StatusForbidden, gin.H{"error": "HLS access ticket expired"})
		return nil, "", false
	}
	if ticket.AssetID != assetID {
		c.JSON(http.StatusForbidden, gin.H{"error": "HLS access ticket does not match asset"})
		return nil, "", false
	}
	if _, ok := s.resolveAttachmentForViewer(c, c.Request.Context(), assetID, ticket.UserID); !ok {
		return nil, "", false
	}
	manifest := s.core.GetAssetState(assetID).VideoManifest
	if manifest == nil || manifest.Succeeded == nil || manifest.Succeeded.GetVideo().GetHls() == nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "HLS generation not found"})
		return nil, "", false
	}
	return manifest.Succeeded.GetVideo().GetHls(), access, true
}

func parseHLSIndex(c *gin.Context, name string, size int) (int, bool) {
	index, err := strconv.Atoi(c.Param(name))
	if err != nil || index < 0 || index >= size {
		c.JSON(http.StatusNotFound, gin.H{"error": "HLS resource not found"})
		return 0, false
	}
	return index, true
}

func hlsChildPath(assetID, access, suffix string) string {
	values := url.Values{}
	values.Set("access", access)
	return fmt.Sprintf("/assets/hls/%s/%s?%s", url.PathEscape(assetID), suffix, values.Encode())
}

func renderHLSMasterPlaylist(hls *evtv1.AssetProcessedHLS, childURL func(index int) string) ([]byte, error) {
	if hls == nil || len(hls.GetRenditions()) == 0 {
		return nil, fmt.Errorf("HLS manifest contains no renditions")
	}
	var playlist strings.Builder
	playlist.WriteString("#EXTM3U\n#EXT-X-VERSION:3\n#EXT-X-INDEPENDENT-SEGMENTS\n")
	for i, rendition := range hls.GetRenditions() {
		if rendition == nil || rendition.GetBandwidth() < 1 || rendition.GetWidth() < 1 || rendition.GetHeight() < 1 || len(rendition.GetSegments()) == 0 {
			return nil, fmt.Errorf("HLS rendition %d is incomplete", i)
		}
		fmt.Fprintf(&playlist, "#EXT-X-STREAM-INF:BANDWIDTH=%d,RESOLUTION=%dx%d\n%s\n", rendition.GetBandwidth(), rendition.GetWidth(), rendition.GetHeight(), childURL(i))
	}
	return []byte(playlist.String()), nil
}

func renderHLSMediaPlaylist(rendition *evtv1.AssetHLSRendition, segmentURL func(index int) string) ([]byte, error) {
	if rendition == nil || len(rendition.GetSegments()) == 0 {
		return nil, fmt.Errorf("HLS rendition contains no segments")
	}
	var targetDuration int64
	for i, segment := range rendition.GetSegments() {
		if segment == nil || segment.GetAssetId() == "" || segment.GetDurationMs() < 1 {
			return nil, fmt.Errorf("HLS segment %d is incomplete", i)
		}
		seconds := (segment.GetDurationMs() + 999) / 1000
		if seconds > targetDuration {
			targetDuration = seconds
		}
	}
	var playlist strings.Builder
	fmt.Fprintf(&playlist, "#EXTM3U\n#EXT-X-VERSION:3\n#EXT-X-TARGETDURATION:%d\n#EXT-X-MEDIA-SEQUENCE:0\n#EXT-X-PLAYLIST-TYPE:VOD\n#EXT-X-INDEPENDENT-SEGMENTS\n", targetDuration)
	for i, segment := range rendition.GetSegments() {
		fmt.Fprintf(&playlist, "#EXTINF:%.3f,\n%s\n", float64(segment.GetDurationMs())/1000, segmentURL(i))
	}
	playlist.WriteString("#EXT-X-ENDLIST\n")
	return []byte(playlist.String()), nil
}

func (s *HTTPServer) hlsDerivative(c *gin.Context, originAssetID, assetID string, role evtv1.AssetDerivativeRole) (*evtv1.Attachment, bool) {
	declared := s.core.GetAssetState(assetID).Creation
	if declared == nil || declared.GetParentAssetId() != originAssetID || declared.GetDerivativeRole() != role {
		c.JSON(http.StatusNotFound, gin.H{"error": "HLS resource not found"})
		return nil, false
	}
	attachment := core.AttachmentFromAsset(declared.GetAsset())
	if attachment == nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "HLS resource not found"})
		return nil, false
	}
	return attachment, true
}

func (s *HTTPServer) serveGeneratedHLSPlaylist(c *gin.Context, playlist []byte, err error) {
	if err != nil {
		s.logger.Error("Invalid durable HLS manifest", "error", err, "asset_id", c.Param("assetID"))
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Invalid HLS manifest"})
		return
	}
	c.Header("Cache-Control", protectedAssetCacheControl)
	c.Header("Vary", "Origin")
	c.Data(http.StatusOK, "application/vnd.apple.mpegurl", playlist)
}

func (s *HTTPServer) serveHLSMasterPlaylist(c *gin.Context) {
	hls, access, ok := s.resolveHLS(c)
	if !ok {
		return
	}
	assetID := c.Param("assetID")
	playlist, err := renderHLSMasterPlaylist(hls, func(index int) string {
		return hlsChildPath(assetID, access, fmt.Sprintf("renditions/%d/playlist.m3u8", index))
	})
	s.serveGeneratedHLSPlaylist(c, playlist, err)
}

func (s *HTTPServer) serveHLSMediaPlaylist(c *gin.Context) {
	hls, access, ok := s.resolveHLS(c)
	if !ok {
		return
	}
	renditionIndex, ok := parseHLSIndex(c, "rendition", len(hls.GetRenditions()))
	if !ok {
		return
	}
	assetID := c.Param("assetID")
	rendition := hls.GetRenditions()[renditionIndex]
	playlist, err := renderHLSMediaPlaylist(rendition, func(index int) string {
		return hlsChildPath(assetID, access, fmt.Sprintf("renditions/%d/segments/%d.ts", renditionIndex, index))
	})
	s.serveGeneratedHLSPlaylist(c, playlist, err)
}

func (s *HTTPServer) serveHLSSegment(c *gin.Context) {
	hls, _, ok := s.resolveHLS(c)
	if !ok {
		return
	}
	renditionIndex, ok := parseHLSIndex(c, "rendition", len(hls.GetRenditions()))
	if !ok {
		return
	}
	rendition := hls.GetRenditions()[renditionIndex]
	segmentText := strings.TrimSuffix(c.Param("segment"), ".ts")
	segmentIndex, err := strconv.Atoi(segmentText)
	if err != nil || segmentIndex < 0 || segmentIndex >= len(rendition.GetSegments()) {
		c.JSON(http.StatusNotFound, gin.H{"error": "HLS resource not found"})
		return
	}
	attachment, ok := s.hlsDerivative(c, c.Param("assetID"), rendition.GetSegments()[segmentIndex].GetAssetId(), evtv1.AssetDerivativeRole_ASSET_DERIVATIVE_ROLE_HLS_MEDIA_SEGMENT)
	if !ok {
		return
	}
	reader, info, err := s.core.GetAttachmentReader(c.Request.Context(), attachment)
	if err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "HLS resource not found"})
		return
	}
	if closer, ok := reader.(io.Closer); ok {
		defer closer.Close()
	}
	c.Header("Cache-Control", protectedAssetCacheControl)
	c.Header("Vary", "Origin")
	c.DataFromReader(http.StatusOK, info.Size, "video/mp2t", reader, nil)
}

// resolveStableAssetViewerID returns the viewer and the context that must
// authorize the read. A signed ticket is a bounded capability without a
// runtime credential. A cookie or bearer request authorizes with its
// credential, so privileged mode applies as for other requests.
func (s *HTTPServer) resolveStableAssetViewerID(c *gin.Context, ctx context.Context, assetID string, params *signedurl.TransformParams) (string, context.Context, bool) {
	if access := c.Query("access"); access != "" {
		ticket, err := signedurl.ParseSignedAssetAccessTicket(s.config.Core.Assets.SigningSecret, access)
		if err != nil {
			s.logger.Warn("Invalid asset access ticket", "error", err, "asset_id", assetID)
			c.JSON(http.StatusForbidden, gin.H{"error": "Invalid asset access ticket"})
			return "", nil, false
		}
		if ticket.Expired(time.Now().Unix()) {
			c.JSON(http.StatusForbidden, gin.H{"error": "Asset access ticket expired"})
			return "", nil, false
		}
		if ticket.AssetID != assetID {
			c.JSON(http.StatusForbidden, gin.H{"error": "Asset access ticket does not match asset"})
			return "", nil, false
		}
		if !ticket.MatchesTransform(params) {
			c.JSON(http.StatusForbidden, gin.H{"error": "Asset access ticket does not match derivative"})
			return "", nil, false
		}
		return ticket.UserID, ctx, true
	}

	if params != nil {
		c.JSON(http.StatusForbidden, gin.H{"error": "Asset derivative URL requires a signed access ticket"})
		return "", nil, false
	}

	reqWithUser := s.injectUserIntoContext(c)
	if authenticationValidationError(reqWithUser.Context()) != nil {
		c.JSON(http.StatusServiceUnavailable, gin.H{"error": "Authentication service temporarily unavailable"})
		return "", nil, false
	}
	user := authctx.ForContext(reqWithUser.Context())
	if user == nil {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "Authentication required"})
		return "", nil, false
	}
	return user.Id, reqWithUser.Context(), true
}

// serveTransformedAsset handles the common logic for serving transformed images.
// It parses the signed path, checks cache, fetches the asset, transforms it, and serves the result.
func (s *HTTPServer) serveTransformedAsset(c *gin.Context, req transformRequest) {
	// Parse and verify the signed path
	params, err := signedurl.ParseSignedTransformPath(s.config.Core.Assets.SigningSecret, req.ResourceID1, req.ResourceID2, req.SignedPath)
	if err != nil {
		s.logger.Warn("Invalid transform path",
			"resource_id1", req.ResourceID1,
			"resource_id2", req.ResourceID2,
			"error", err)
		c.JSON(http.StatusForbidden, gin.H{"error": "Invalid or expired transform URL"})
		return
	}

	s.serveTransformedAssetWithParams(c, req, params)
}

func (s *HTTPServer) serveTransformedAssetWithParams(c *gin.Context, req transformRequest, params *signedurl.TransformParams) {
	ctx := c.Request.Context()

	// Build cache key with prefix to distinguish between asset types
	cacheKey := core.ImageCacheKey(req.CachePrefix, req.AssetID, params.Width, params.Height, params.Fit)

	if req.Authorize != nil && !req.Authorize(c) {
		return
	}

	// Try cache first
	if cached, err := s.cachedDerivative(ctx, req, cacheKey); err == nil && cached != nil {
		s.logger.Debug("Cache hit for transformed asset",
			"asset_id", req.AssetID,
			"cache_key", cacheKey)
		s.writeTransformedImage(c, req, params, cached, assets.DetectImageContentType(cached), "HIT")
		return
	}

	// Cache miss. Only the request that does the shared transform opens the
	// source, so waiting requests do not buffer source bytes.
	result, err := s.imageTransforms.do(ctx, cacheKey,
		func() ([]byte, error) {
			reader, contentType, err := req.FetchAsset(ctx)
			if err != nil {
				return nil, fmt.Errorf("%w: %w", errTransformSourceNotFound, err)
			}
			if closer, ok := reader.(io.Closer); ok {
				defer closer.Close()
			}
			allowAPNG := contentType == "image/apng" && req.Options != nil && req.Options.PreserveAPNG
			if !isImageContentType(contentType) && !allowAPNG {
				return nil, errTransformSourceNotImage
			}
			data, err := io.ReadAll(reader)
			if err != nil {
				return nil, fmt.Errorf("read asset: %w", err)
			}
			return data, nil
		},
		func(data []byte) (*transformedImage, error) {
			var result *assets.TransformResult
			var err error
			if req.Options != nil {
				result, err = assets.TransformImageWithOptions(data, params.Width, params.Height, assets.FitMode(params.Fit), *req.Options)
			} else {
				result, err = assets.TransformImage(data, params.Width, params.Height, assets.FitMode(params.Fit))
			}
			if err != nil {
				return nil, fmt.Errorf("transform image: %w", err)
			}
			// Do not copy or cache the original once per preview size.
			if result.ContentType == "image/apng" {
				return &transformedImage{Data: data, ContentType: result.ContentType}, nil
			}
			transformedData, err := io.ReadAll(result.Reader)
			if err != nil {
				return nil, fmt.Errorf("read transformed image: %w", err)
			}
			// Store in cache (fire-and-forget). Animated GIFs are large, so only
			// remote ones are cached, to spare the remote host.
			if result.ContentType != "image/gif" || req.Remote {
				store := s.core.StoreCachedResize
				if req.Remote {
					// Remote keys never change content within a generation, so
					// an existing object is never replaced.
					store = s.core.StoreCachedResizeIfAbsent
				}
				go func() {
					if err := store(context.Background(), cacheKey, transformedData); err != nil {
						s.logger.Warn("Failed to cache transformed image", "error", err, "cache_key", cacheKey)
					}
				}()
			}
			return &transformedImage{Data: transformedData, ContentType: result.ContentType}, nil
		},
	)
	if err != nil && req.StaleAssetID != "" {
		staleKey := core.ImageCacheKey(req.CachePrefix, req.StaleAssetID, params.Width, params.Height, params.Fit)
		if stale, staleErr := s.cachedDerivative(ctx, req, staleKey); staleErr == nil && stale != nil {
			s.logger.Debug("Serving an older copy after a failed source", "error", err, "asset_id", req.AssetID)
			s.writeTransformedImage(c, req, params, stale, assets.DetectImageContentType(stale), "STALE")
			return
		}
	}
	if err != nil && req.Remote {
		// Clients can ask again soon, but not on every render.
		c.Header("Cache-Control", remoteImageFailureCacheControl)
	}
	switch {
	case errors.Is(err, errTransformSourceNotFound):
		if errors.Is(err, remoteimage.ErrRejected) {
			// Remote hosts often lack an image; that is not a server failure.
			s.logger.Debug("Remote image unavailable", "error", err, "asset_id", req.AssetID)
		} else {
			s.logger.Error("Failed to get asset", "error", err, "asset_id", req.AssetID)
		}
		c.JSON(http.StatusNotFound, gin.H{"error": "Asset not found"})
		return
	case errors.Is(err, errTransformSourceNotImage):
		c.JSON(http.StatusBadRequest, gin.H{"error": "Asset is not an image"})
		return
	case err != nil && req.Remote:
		// A remote image that passed the header check can still be corrupt.
		s.logger.Debug("Remote image could not be transformed", "error", err, "asset_id", req.AssetID)
		c.JSON(http.StatusNotFound, gin.H{"error": "Asset not found"})
		return
	case err != nil:
		s.logger.Error("Failed to transform image", "error", err, "asset_id", req.AssetID)
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to transform image"})
		return
	}

	s.writeTransformedImage(c, req, params, result.Data, result.ContentType, "MISS")
}

// cachedDerivative reads a cached derivative, or nil when there is none. A
// read that overlaps a concurrent replacement of the object can stall, so
// remote derivatives, which a second writer can rarely replace, get a short
// read deadline and count as missing when it passes.
func (s *HTTPServer) cachedDerivative(ctx context.Context, req transformRequest, key string) ([]byte, error) {
	if req.Remote {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, remoteImageCacheReadTimeout)
		defer cancel()
	}
	return s.core.GetCachedResize(ctx, key)
}

// writeTransformedImage sends one derivative with its cache headers. It
// answers a matching conditional request for a public asset with 304.
func (s *HTTPServer) writeTransformedImage(c *gin.Context, req transformRequest, params *signedurl.TransformParams, data []byte, contentType, cacheState string) {
	public := req.Authorize == nil
	if contentType == "image/apng" {
		setOriginalAttachmentSecurityHeaders(c, contentType)
	}
	c.Header("Cache-Control", req.cacheControl())
	c.Header("ETag", req.etag(params, data))
	c.Header("Vary", transformedAssetVary(public))
	c.Header("X-Cache", cacheState)
	if public && requestETagMatches(c.GetHeader("If-None-Match"), c.Writer.Header().Get("ETag")) {
		c.Status(http.StatusNotModified)
		return
	}
	c.Data(http.StatusOK, contentType, data)
}

func transformedAssetCacheControl(public bool) string {
	if public {
		return "public, max-age=31536000, immutable"
	}
	return protectedAssetCacheControl
}

func transformedAssetVary(public bool) string {
	if public {
		return "Accept-Encoding"
	}
	return "Accept-Encoding, Authorization, Cookie"
}

// serveTransformedServerAsset serves a dynamically transformed version of an server asset.
// URL format: /assets/server/{key}/t/{signedPath}
// Called by serveServerAsset when it detects a transform pattern in the path.
// Opens only the backend object bound by pre-cache public classification.
func (s *HTTPServer) serveTransformedServerAsset(c *gin.Context, key, signedPath string, location *core.PublicServerAssetLocation) {
	s.logger.Debug("Serving transformed server asset", "asset_id", key, "signed_path", signedPath)

	s.serveTransformedAsset(c, transformRequest{
		ResourceID1: core.ServerAssetSignResource,
		ResourceID2: key,
		SignedPath:  signedPath,
		CachePrefix: core.ServerAssetSignResource,
		AssetID:     key,
		FetchAsset: func(ctx context.Context) (io.Reader, string, error) {
			reader, info, err := s.core.GetPublicServerAsset(ctx, location)
			if err != nil {
				s.logger.Debug("Failed to fetch server asset",
					"asset_id", key,
					"error", err)
				return nil, "", err
			}
			contentType := info.ContentType
			if contentType == "" {
				contentType = getContentType(key)
				s.logger.Debug("Content type from header is empty, using extension-based fallback",
					"asset_id", key,
					"fallback_content_type", contentType)
			}
			s.logger.Debug("Fetched server asset",
				"asset_id", key,
				"content_type", contentType,
				"size", info.Size)
			return reader, contentType, nil
		},
		Authorize: nil, // Instance assets are public
	})
}

// isImageContentType checks if the content type is an image.
func isImageContentType(contentType string) bool {
	return contentType == "image/jpeg" ||
		contentType == "image/png" ||
		contentType == "image/gif" ||
		contentType == "image/heic" ||
		contentType == "image/heif" ||
		contentType == "image/webp"
}

// getContentType returns the MIME type based on file extension.
func getContentType(path string) string {
	ext := filepath.Ext(path)
	switch ext {
	case ".webp":
		return "image/webp"
	case ".png":
		return "image/png"
	case ".jpg", ".jpeg":
		return "image/jpeg"
	case ".gif":
		return "image/gif"
	default:
		return "application/octet-stream"
	}
}
