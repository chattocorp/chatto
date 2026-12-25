// Package push provides Web Push notification functionality.
package push

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/chattocorp/chatto/cli/internal/pb/chatto/core/notification/v1"
	"github.com/chattocorp/chatto/cli/internal/pb/chatto/core/runtime_state/v1"
	"io"
	"net"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"

	webpush "github.com/SherClockHolmes/webpush-go"
	"github.com/charmbracelet/log"
	"golang.org/x/net/idna"

	"github.com/chattocorp/chatto/cli/internal/config"
	"github.com/chattocorp/chatto/cli/internal/messagemarkdown"
	"github.com/chattocorp/chatto/cli/internal/pushendpoint"
)

// Sender sends Web Push notifications.
type Sender struct {
	config           config.PushConfig
	logger           *log.Logger
	httpClient       webpush.HTTPClient
	validateEndpoint func(string) error
	requestSlots     chan struct{}
	now              func() time.Time
}

const (
	// Keep ordinary encrypted requests compact, but grow for a longer installed
	// client route without reaching push providers' common 4 KiB body ceiling.
	pushRecordSize    uint32 = 2048
	maxPushRecordSize uint32 = 3990
	// aes128gcm framing uses 86 header bytes, a delimiter, and a 16-byte tag.
	pushRecordOverhead        = 103
	declarativeWebPushValue   = 8030
	pushRequestTimeout        = 10 * time.Second
	maxConcurrentPushRequests = 16
)

// NewSender creates a new push notification sender.
// Returns nil if push is not configured.
func NewSender(cfg config.PushConfig, logger *log.Logger) *Sender {
	if !cfg.IsConfigured() {
		return nil
	}
	return &Sender{
		config:           cfg,
		logger:           logger,
		httpClient:       pushendpoint.NewHTTPClient(pushRequestTimeout),
		validateEndpoint: pushendpoint.Validate,
		requestSlots:     make(chan struct{}, maxConcurrentPushRequests),
		now:              time.Now,
	}
}

// Payload represents the data sent in a push notification.
type Payload struct {
	Title string `json:"title,omitempty"`
	Body  string `json:"body,omitempty"`
	// Icon is the colour image displayed beside the notification content.
	Icon string `json:"icon,omitempty"`
	// Badge is the transparent monochrome image masked by Android's status bar.
	Badge          string `json:"badge,omitempty"`
	Tag            string `json:"tag,omitempty"`
	NotificationID string `json:"notificationId,omitempty"`
	// ServerOrigin and RecipientID scope native notification cleanup to one account.
	ServerOrigin string `json:"serverOrigin,omitempty"`
	RecipientID  string `json:"recipientId,omitempty"`
	URL          string `json:"url,omitempty"`
	// AttentionLevel is "important" or "ambient". Workers badge only explicit
	// important activity; an absent or unknown value leaves the badge unchanged.
	AttentionLevel string `json:"attentionLevel,omitempty"`
	// TTLSeconds overrides the provider retention horizon. Notification alerts
	// set this to their remaining immutable delivery lifetime; other push types
	// retain the normal 24-hour default.
	TTLSeconds int `json:"-"`
	// DeliveryDeadline is the immutable absolute provider-retention boundary for
	// time-sensitive alerts. Sender calculates the remaining TTL only after it
	// acquires a request slot so local contention cannot extend that boundary.
	DeliveryDeadline time.Time `json:"-"`
	// Action is empty for regular user-visible notifications. Control pushes set
	// it to a command such as "dismiss" and do not display a new notification.
	Action string `json:"action,omitempty"`
}

type declarativeNotification struct {
	Title    string                       `json:"title"`
	Body     string                       `json:"body,omitempty"`
	Navigate string                       `json:"navigate"`
	Tag      string                       `json:"tag,omitempty"`
	Icon     string                       `json:"icon,omitempty"`
	Badge    string                       `json:"badge,omitempty"`
	Data     *declarativeNotificationData `json:"data,omitempty"`
}

type declarativeNotificationData struct {
	NotificationID string `json:"notificationId,omitempty"`
	// ServerOrigin and RecipientID scope native notification cleanup to one account.
	ServerOrigin   string `json:"serverOrigin,omitempty"`
	RecipientID    string `json:"recipientId,omitempty"`
	URL            string `json:"url,omitempty"`
	AttentionLevel string `json:"attentionLevel,omitempty"`
}

func (p Payload) MarshalJSON() ([]byte, error) {
	type payloadJSON struct {
		Title          string                   `json:"title,omitempty"`
		Body           string                   `json:"body,omitempty"`
		Icon           string                   `json:"icon,omitempty"`
		Badge          string                   `json:"badge,omitempty"`
		Tag            string                   `json:"tag,omitempty"`
		NotificationID string                   `json:"notificationId,omitempty"`
		ServerOrigin   string                   `json:"serverOrigin,omitempty"`
		RecipientID    string                   `json:"recipientId,omitempty"`
		URL            string                   `json:"url,omitempty"`
		Action         string                   `json:"action,omitempty"`
		AttentionLevel string                   `json:"attentionLevel,omitempty"`
		WebPush        int                      `json:"web_push,omitempty"`
		Mutable        bool                     `json:"mutable,omitempty"`
		Notification   *declarativeNotification `json:"notification,omitempty"`
	}

	out := payloadJSON{
		Title:          p.Title,
		Body:           p.Body,
		Icon:           p.Icon,
		Badge:          p.Badge,
		Tag:            p.Tag,
		NotificationID: p.NotificationID,
		ServerOrigin:   p.ServerOrigin,
		RecipientID:    p.RecipientID,
		URL:            p.URL,
		Action:         p.Action,
		AttentionLevel: p.AttentionLevel,
	}
	if p.declarativeNotificationEligible() {
		out.WebPush = declarativeWebPushValue
		out.Mutable = true
		out.Notification = &declarativeNotification{
			Title:    p.Title,
			Body:     p.Body,
			Navigate: p.URL,
			Tag:      p.Tag,
			Icon:     p.Icon,
			Badge:    p.Badge,
			Data: &declarativeNotificationData{
				NotificationID: p.NotificationID,
				AttentionLevel: p.AttentionLevel,
				ServerOrigin:   p.ServerOrigin,
				RecipientID:    p.RecipientID,
				URL:            p.URL,
			},
		}
	}
	return json.Marshal(out)
}

func (p Payload) declarativeNotificationEligible() bool {
	return p.Action == "" && p.Title != "" && p.URL != ""
}

func (p Payload) isUserVisibleNotification() bool {
	return p.Action == ""
}

// deliveryUrgency keeps visible notifications prompt on sleeping mobile
// devices without using high-priority delivery for silent control pushes.
func (p Payload) deliveryUrgency() webpush.Urgency {
	if p.isUserVisibleNotification() {
		return webpush.UrgencyHigh
	}
	return webpush.UrgencyNormal
}

func (p Payload) deliveryTTL(now time.Time) (int, bool) {
	if !p.DeliveryDeadline.IsZero() {
		remaining := p.DeliveryDeadline.Sub(now)
		if remaining <= 0 {
			return 0, false
		}
		// Truncation is intentional: the provider must never retain the payload
		// beyond the absolute deadline. Zero means immediate delivery only.
		return int(remaining / time.Second), true
	}
	if p.TTLSeconds > 0 {
		return p.TTLSeconds, true
	}
	return 24 * 60 * 60, true
}

// PayloadContext provides optional context for building push payloads.
type PayloadContext struct {
	// MessagePreview is the raw message text to format and truncate.
	MessagePreview string
	// PreviewTimezone is the recipient's saved IANA time zone. If the server
	// cannot use it, it formats the timestamp in UTC.
	PreviewTimezone string
	// PreviewHour12 requests a 12-hour clock. The default is 24-hour time.
	PreviewHour12 bool
	// RoomName is the unformatted name, if the channel has one.
	RoomName string
	// IsConversation suppresses the channel prefix for group conversations (ADR-134).
	IsConversation bool
}

// maxPreviewLength is the maximum number of Unicode code points in a message
// preview, including the ellipsis added when truncating.
const maxPreviewLength = 100

// Match the supported timestamp token syntax from FDR-030 and the Chatto client.
var messageTimestampToken = regexp.MustCompile(`<t:[0-9]{1,12}:F>`)

// Match each backslash run together with the character that follows it.
var previewBackslashRun = regexp.MustCompile(`\\+[^\\]?`)

// previewLocation uses UTC for browser default, a zone the server cannot
// load, or Go's "Local" alias, which refers to the server's own time zone.
func previewLocation(zone string) *time.Location {
	if zone != "" && zone != "Local" {
		if location, err := time.LoadLocation(zone); err == nil {
			return location
		}
	}
	return time.UTC
}

// formatPreviewTimestamps changes only tokens in plain Markdown text. The
// time uses the UTC offset at each instant so a browser can display it without
// access to the recipient's settings or a running service worker.
func formatPreviewTimestamps(body, zone string, hour12 bool) string {
	if !messageTimestampToken.MatchString(body) {
		return body
	}
	source := []byte(replacePreviewBackslashes(body, `\`, `\\`))
	location := previewLocation(zone)
	layout := "2006-01-02 15:04 UTC"
	if hour12 {
		layout = "2006-01-02 3:04 PM UTC"
	}
	var formatted strings.Builder
	last := 0
	messagemarkdown.WalkPlainText(source, func(start, stop int) {
		for _, match := range messageTimestampToken.FindAllIndex(source[start:stop], -1) {
			tokenStart, tokenEnd := start+match[0], start+match[1]
			formatted.Write(source[last:tokenStart])
			digits := source[tokenStart+len("<t:") : tokenEnd-len(":F>")]
			// The pattern limits the match to at most 12 decimal digits.
			seconds, _ := strconv.ParseInt(string(digits), 10, 64)
			date := time.Unix(seconds, 0).In(location)
			formatted.WriteString(date.Format(layout))
			if _, offset := date.Zone(); offset != 0 {
				formatted.WriteString(date.Format("-07:00"))
			}
			last = tokenEnd
		}
	})
	if last == 0 {
		return body
	}
	formatted.Write(source[last:])
	// The formatted timestamps do not add backslashes or change which runs
	// precede quotes or parentheses, so the preview can restore each run.
	return replacePreviewBackslashes(formatted.String(), `\\`, `\`)
}

// replacePreviewBackslashes doubles backslashes before parsing and restores
// them after formatting. It preserves escapes before quotes and parentheses
// so the parser can recognize link titles and destinations.
func replacePreviewBackslashes(body, old, replacement string) string {
	if !strings.Contains(body, old) {
		return body
	}
	return previewBackslashRun.ReplaceAllStringFunc(body, func(run string) string {
		if strings.IndexByte(`"'()`, run[len(run)-1]) >= 0 {
			return run
		}
		return strings.ReplaceAll(run, old, replacement)
	})
}

// truncatePreview truncates a message to maxPreviewLength Unicode code points,
// preferring a nearby whitespace boundary and including the ellipsis in the
// limit. It never slices through a UTF-8 encoding.
func truncatePreview(text string) string {
	if utf8.RuneCountInString(text) <= maxPreviewLength {
		return text
	}
	runes := []rune(text)
	contentLimit := maxPreviewLength - 1
	breakPoint := contentLimit
	for i := contentLimit - 1; i > contentLimit-20 && i > 0; i-- {
		if unicode.IsSpace(runes[i]) {
			breakPoint = i
			break
		}
	}
	return string(runes[:breakPoint]) + "…"
}

// SendResult contains the result of a push notification send attempt.
type SendResult struct {
	// HTTPStatus is zero when the push service returned no HTTP response.
	HTTPStatus int
	Endpoint   string
	Success    bool
	Error      error
	// Gone indicates the subscription is no longer valid and should be deleted
	Gone bool
}

// AuthorizationRejected ends retries for this alert only. A server
// configuration error can cause the provider to reject a valid subscription.
func (r *SendResult) AuthorizationRejected() bool {
	return r.HTTPStatus == http.StatusUnauthorized || r.HTTPStatus == http.StatusForbidden
}

// Send sends a push notification to a single subscription.
func (s *Sender) Send(ctx context.Context, sub *runtimestatev1.PushSubscription, payload *Payload) *SendResult {
	result := &SendResult{
		Endpoint: sub.GetEndpoint(),
	}
	var provider, reason string
	if s.logger != nil && s.logger.GetLevel() <= log.DebugLevel {
		provider = pushProvider(result.Endpoint)
		defer func() {
			s.logger.Debug("Web Push delivery", "endpoint_hash", EndpointLogID(result.Endpoint),
				"provider", provider, "http_status", result.HTTPStatus, "reason", reason)
		}()
	}
	if ctx == nil {
		ctx = context.Background()
	}
	if err := s.validateEndpoint(sub.GetEndpoint()); err != nil {
		result.Error = errors.New("push delivery failed: invalid endpoint")
		return result
	}
	requestCtx, cancel := context.WithTimeout(ctx, pushRequestTimeout)
	defer cancel()

	select {
	case s.requestSlots <- struct{}{}:
		defer func() { <-s.requestSlots }()
	case <-requestCtx.Done():
		result.Error = requestCtx.Err()
		return result
	}
	ttl, deliverable := payload.deliveryTTL(s.now())
	if !deliverable {
		result.Error = context.DeadlineExceeded
		return result
	}

	// Marshal payload to JSON
	payloadJSON, err := json.Marshal(payload)
	if err != nil {
		result.Error = fmt.Errorf("failed to marshal payload: %w", err)
		return result
	}
	recordSize, err := recordSizeForPayload(len(payloadJSON))
	if err != nil {
		result.Error = err
		return result
	}

	// Create webpush subscription from our proto
	subscription := &webpush.Subscription{
		Endpoint: sub.GetEndpoint(),
		Keys: webpush.Keys{
			P256dh: sub.P256Dh,
			Auth:   sub.Auth,
		},
	}

	// Send the push notification
	resp, err := webpush.SendNotificationWithContext(requestCtx, payloadJSON, subscription, &webpush.Options{
		Subscriber:      normalizeVAPIDSubject(s.config.VAPIDSubject),
		VAPIDPublicKey:  s.config.VAPIDPublicKey,
		VAPIDPrivateKey: s.config.VAPIDPrivateKey,
		TTL:             ttl,
		Urgency:         payload.deliveryUrgency(),
		RecordSize:      recordSize,
		HTTPClient:      s.httpClient,
	})
	if err != nil {
		switch {
		case errors.Is(err, context.Canceled):
			result.Error = context.Canceled
		case errors.Is(err, context.DeadlineExceeded):
			result.Error = context.DeadlineExceeded
		default:
			result.Error = errors.New("push delivery request failed")
		}
		return result
	}
	defer resp.Body.Close()

	result.HTTPStatus = resp.StatusCode

	// Check response status
	switch resp.StatusCode {
	case 200, 201, 202:
		result.Success = true
	case 404, 410:
		// 404 Not Found or 410 Gone - subscription is no longer valid
		result.Gone = true
		result.Error = pushServiceStatusError("subscription expired or invalid", resp.StatusCode)
	default:
		result.Error = pushServiceStatusError("push service returned status", resp.StatusCode)
	}

	// Keep the drain bounded even when the provider supplies diagnostic data.
	body := io.LimitReader(resp.Body, 4096)
	if !result.Success && (provider == "apple" || provider == "google") {
		reason = rejectionReason(provider, body)
	} else {
		_, _ = io.Copy(io.Discard, body)
	}
	return result
}

func recordSizeForPayload(payloadLength int) (uint32, error) {
	required := payloadLength + pushRecordOverhead
	if required > int(maxPushRecordSize) {
		return 0, errors.New("push delivery failed: payload too large")
	}
	if required <= int(pushRecordSize) {
		return pushRecordSize, nil
	}
	return uint32(required), nil
}

func normalizeVAPIDSubject(subject string) string {
	// webpush-go adds mailto: unless the subject starts with lowercase https:.
	subject = strings.TrimSpace(subject)
	scheme, rest, ok := strings.Cut(subject, ":")
	if ok {
		switch {
		case strings.EqualFold(scheme, "mailto"):
			return strings.TrimSpace(rest)
		case strings.EqualFold(scheme, "https"):
			return "https:" + rest
		}
	}
	return subject
}

func pushProvider(endpoint string) string {
	u, err := url.Parse(endpoint)
	if err != nil {
		return "unknown"
	}
	host := strings.TrimSuffix(strings.ToLower(u.Hostname()), ".")
	switch {
	case host == "push.apple.com" || strings.HasSuffix(host, ".push.apple.com"):
		return "apple"
	case host == "fcm.googleapis.com", host == "android.googleapis.com":
		return "google"
	case host == "push.services.mozilla.com" || strings.HasSuffix(host, ".push.services.mozilla.com"):
		return "mozilla"
	default:
		return "unknown"
	}
}

// Only known codes are safe for logs. Even a reason field can contain private data.
func rejectionReason(provider string, body io.Reader) string {
	data, err := io.ReadAll(body)
	if err != nil {
		return ""
	}
	var response struct {
		Reason string
		Error  struct{ Status string }
	}
	if json.Unmarshal(data, &response) != nil {
		return ""
	}
	switch provider {
	case "apple":
		switch response.Reason {
		case "BadTtl", "BadUrgency", "BadWebPushRequest", "BadWebPushTopic", "VapidPkHashMismatch",
			"IdleTimeout", "BadAuthorizationHeader", "BadJwtToken", "BadVapidPublicKey", "BadPath",
			"MethodNotAllowed", "PayloadTooLarge", "TooManyRequests", "InternalServerError", "ServiceUnavailable", "Shutdown":
			return response.Reason
		}
	case "google":
		switch response.Error.Status {
		case "INVALID_ARGUMENT", "NOT_FOUND", "PERMISSION_DENIED", "RESOURCE_EXHAUSTED",
			"UNAUTHENTICATED", "UNAVAILABLE", "INTERNAL":
			return response.Error.Status
		}
	}
	return ""
}

func pushServiceStatusError(prefix string, statusCode int) error {
	return fmt.Errorf("%s %d", prefix, statusCode)
}

// EndpointLogID returns a stable, opaque identifier for a push endpoint.
func EndpointLogID(endpoint string) string {
	hash := sha256.Sum256([]byte(endpoint))
	return hex.EncodeToString(hash[:8])
}

// SendToMany sends a push notification to multiple subscriptions.
// Returns results for each subscription.
func (s *Sender) SendToMany(ctx context.Context, subscriptions []*runtimestatev1.PushSubscription, payload *Payload) []*SendResult {
	return s.SendToManyMapped(ctx, subscriptions, func(*runtimestatev1.PushSubscription) *Payload {
		return payload
	})
}

// SendToManyMapped sends a destination-specific payload to each subscription.
// It is used when click routes differ between installed web clients.
func (s *Sender) SendToManyMapped(
	ctx context.Context,
	subscriptions []*runtimestatev1.PushSubscription,
	payloadFor func(*runtimestatev1.PushSubscription) *Payload,
) []*SendResult {
	if len(subscriptions) > pushendpoint.MaxSubscriptionsPerUser {
		subscriptions = subscriptions[:pushendpoint.MaxSubscriptionsPerUser]
	}
	results := make([]*SendResult, len(subscriptions))
	if len(subscriptions) == 0 {
		return results
	}

	workerCount := min(len(subscriptions), maxConcurrentPushRequests)
	jobs := make(chan int)
	var workers sync.WaitGroup
	workers.Add(workerCount)
	for range workerCount {
		go func() {
			defer workers.Done()
			for i := range jobs {
				results[i] = s.Send(ctx, subscriptions[i], payloadFor(subscriptions[i]))
			}
		}()
	}
	for i := range subscriptions {
		jobs <- i
	}
	close(jobs)
	workers.Wait()
	return results
}

func buildAppURL(baseURL string, segments []string, queryKey, queryValue string) string {
	raw, err := url.JoinPath(baseURL, segments...)
	if err != nil {
		return ""
	}

	u, err := url.Parse(raw)
	if err != nil {
		return raw
	}
	if queryKey != "" && queryValue != "" {
		query := u.Query()
		query.Set(queryKey, queryValue)
		u.RawQuery = query.Encode()
	}
	return u.String()
}

func buildNotificationURL(baseURL, roomID, threadRootID, highlightEventID string) string {
	segments := []string{}
	if roomID != "" {
		segments = append(segments, roomID)
	}
	if threadRootID != "" {
		segments = append(segments, threadRootID)
	}
	return buildAppURL(baseURL, segments, "highlight", highlightEventID)
}

// BuildPayloadFromOccurrenceForSubscription creates a payload whose click
// target opens the server in the web client that owns this subscription.
// serverOrigins contains the trusted, exact public origins of this server.
func BuildPayloadFromOccurrenceForSubscription(
	occurrence *notificationv1.NotificationOccurrence,
	actorDisplayName, serverBaseURL string,
	subscription *runtimestatev1.PushSubscription,
	payloadCtx *PayloadContext,
	serverOrigins ...string,
) *Payload {
	return buildPayloadFromOccurrence(
		occurrence,
		actorDisplayName,
		serverBaseURL,
		NavigationBaseURL(subscription, serverBaseURL, serverOrigins...),
		payloadCtx,
	)
}

// NavigationBaseURL reconstructs the client route for a subscription. Records
// without a usable client host fall back to this server's bundled app route.
// serverOrigins must contain only trusted, exact HTTP or HTTPS public origins
// of this server, such as WebserverConfig.ServerOrigins. Matching aliases use
// the bundled app route and the configured origin's scheme.
func NavigationBaseURL(subscription *runtimestatev1.PushSubscription, serverBaseURL string, serverOrigins ...string) string {
	legacyURL := buildAppURL(serverBaseURL, []string{"chat", "-"}, "", "")
	if subscription == nil || subscription.ClientHost == "" {
		return legacyURL
	}

	serverURL, err := url.Parse(serverBaseURL)
	if err != nil || serverURL.Scheme == "" || serverURL.Hostname() == "" {
		return legacyURL
	}
	clientURL, err := url.Parse(serverURL.Scheme + "://" + subscription.ClientHost)
	if err != nil || clientURL.Host != subscription.ClientHost || clientURL.Hostname() == "" {
		return legacyURL
	}
	clientHostname, err := canonicalHostname(clientURL.Hostname())
	if err != nil {
		return legacyURL
	}
	clientURL.Host = hostnameWithOptionalPort(clientHostname, clientURL.Port())

	for _, origin := range serverOrigins {
		aliasURL, err := url.Parse(origin)
		if err != nil || (aliasURL.Scheme != "https" && aliasURL.Scheme != "http") || aliasURL.Hostname() == "" {
			continue
		}
		candidate := *clientURL
		candidate.Scheme = aliasURL.Scheme
		if sameOriginHost(&candidate, aliasURL) {
			return buildAppURL(candidate.String(), []string{"chat", "-"}, "", "")
		}
	}

	if sameOriginHost(clientURL, serverURL) {
		return buildAppURL(clientURL.String(), []string{"chat", "-"}, "", "")
	}

	clientURL.Scheme = "https"
	if isLoopbackHostname(clientHostname) {
		clientURL.Scheme = "http"
	}
	serverRouteHostname, err := browserRouteHostname(serverURL.Hostname())
	if err != nil {
		return legacyURL
	}
	return buildAppURL(clientURL.String(), []string{"chat", serverRouteHostname}, "", "")
}

func sameOriginHost(clientURL, serverURL *url.URL) bool {
	clientHostname, clientErr := canonicalHostname(clientURL.Hostname())
	serverHostname, serverErr := canonicalHostname(serverURL.Hostname())
	if clientErr != nil || serverErr != nil || clientHostname != serverHostname {
		return false
	}
	return effectivePort(clientURL) == effectivePort(serverURL)
}

func canonicalHostname(hostname string) (string, error) {
	if ip := net.ParseIP(hostname); ip != nil {
		return strings.ToLower(ip.String()), nil
	}
	value, err := idna.Lookup.ToASCII(strings.ToLower(hostname))
	if err != nil {
		return "", err
	}
	return strings.ToLower(value), nil
}

func browserRouteHostname(hostname string) (string, error) {
	value, err := canonicalHostname(hostname)
	if err != nil {
		return "", err
	}
	if strings.Contains(value, ":") {
		return "[" + value + "]", nil
	}
	return value, nil
}

func hostnameWithOptionalPort(hostname, port string) string {
	if port != "" {
		return net.JoinHostPort(hostname, port)
	}
	if strings.Contains(hostname, ":") {
		return "[" + hostname + "]"
	}
	return hostname
}

func effectivePort(value *url.URL) string {
	if port := value.Port(); port != "" {
		return port
	}
	switch strings.ToLower(value.Scheme) {
	case "http":
		return "80"
	case "https":
		return "443"
	default:
		return ""
	}
}

func isLoopbackHostname(hostname string) bool {
	if strings.EqualFold(hostname, "localhost") {
		return true
	}
	ip := net.ParseIP(hostname)
	return ip != nil && ip.IsLoopback()
}

func buildPayloadFromOccurrence(
	occurrence *notificationv1.NotificationOccurrence,
	actorDisplayName, serverBaseURL, navigationBaseURL string,
	payloadCtx *PayloadContext,
) *Payload {
	payload := &Payload{
		NotificationID: occurrence.GetId(),
		RecipientID:    occurrence.GetRecipientId(),
		Icon:           buildAppURL(serverBaseURL, []string{"icons", "icon-192.png"}, "", ""),
		Badge:          buildAppURL(serverBaseURL, []string{"icons", "notification-badge.png"}, "", ""),
	}
	switch occurrence.GetAttentionLevel() {
	case notificationv1.NotificationAttentionLevel_NOTIFICATION_ATTENTION_LEVEL_IMPORTANT:
		payload.AttentionLevel = "important"
	case notificationv1.NotificationAttentionLevel_NOTIFICATION_ATTENTION_LEVEL_AMBIENT:
		payload.AttentionLevel = "ambient"
	}

	// Match the browser origin without a trailing slash or server path.
	if serverURL, err := url.Parse(serverBaseURL); err == nil && serverURL.Host != "" {
		payload.ServerOrigin = serverURL.Scheme + "://" + serverURL.Host
	}

	preview := ""
	roomName := ""
	if payloadCtx != nil {
		preview = truncatePreview(formatPreviewTimestamps(payloadCtx.MessagePreview, payloadCtx.PreviewTimezone, payloadCtx.PreviewHour12))
		roomName = payloadCtx.RoomName
		if roomName != "" && !payloadCtx.IsConversation && occurrence.GetSignal().GetDirectMessageReceived() == nil {
			roomName = "#" + roomName
		}
	}

	if call := occurrence.GetSignal().GetIncomingCall(); call != nil {
		payload.Title = "Incoming call"
		payload.Body = fmt.Sprintf("%s started a call.", actorDisplayName)
		payload.Tag = OccurrenceTag(occurrence)
		payload.URL = buildNotificationURL(navigationBaseURL, call.GetRoomId(), "", "")
		return payload
	}
	if invitation := occurrence.GetSignal().GetRoomInvitationReceived(); invitation != nil {
		payload.Title = fmt.Sprintf("%s invited you to a room", actorDisplayName)
		if roomName != "" {
			payload.Title = fmt.Sprintf("%s invited you to %s", actorDisplayName, roomName)
		}
		payload.Body = "Open the room to accept or decline the invitation."
		payload.Tag = OccurrenceTag(occurrence)
		payload.URL = buildNotificationURL(navigationBaseURL, invitation.GetRoomId(), "", "")
		return payload
	}

	target := occurrenceMessageReference(occurrence)
	if target == nil {
		payload.Title = "New notification"
		payload.Body = "You have a new notification"
		return payload
	}

	switch {
	case occurrence.GetSignal().GetDirectMessageReceived() != nil:
		// A conversation (ADR-134) also sends direct messages. Only a named
		// conversation has a room name here; DMs and unnamed conversations
		// do not.
		if roomName != "" {
			payload.Title = fmt.Sprintf("@%s posted in %s", actorDisplayName, roomName)
		} else {
			payload.Title = fmt.Sprintf("@%s sent you a new DM", actorDisplayName)
		}
		payload.Body = preview
		payload.Tag = OccurrenceTag(occurrence)
		payload.URL = buildNotificationURL(navigationBaseURL, target.GetRoomId(), "", "")

	case occurrenceHasMentionReason(occurrence):
		if roomName != "" {
			payload.Title = fmt.Sprintf("@%s mentioned you in %s", actorDisplayName, roomName)
		} else {
			payload.Title = fmt.Sprintf("@%s mentioned you", actorDisplayName)
		}
		payload.Body = preview
		payload.Tag = OccurrenceTag(occurrence)
		payload.URL = buildNotificationURL(navigationBaseURL, target.GetRoomId(), target.GetThreadRootEventId(), target.GetEventId())

	case occurrence.GetSignal().GetReactionReceived() != nil:
		if roomName != "" {
			payload.Title = fmt.Sprintf("@%s reacted to your message in %s", actorDisplayName, roomName)
		} else {
			payload.Title = fmt.Sprintf("@%s reacted to your message", actorDisplayName)
		}
		payload.Body = preview
		if emoji := occurrence.GetSignal().GetReactionReceived().GetEmoji(); emoji != "" {
			payload.Body = ":" + emoji + ":"
			if preview != "" {
				payload.Body += " · " + preview
			}
		}
		payload.Tag = OccurrenceTag(occurrence)
		payload.URL = buildNotificationURL(navigationBaseURL, target.GetRoomId(), target.GetThreadRootEventId(), target.GetEventId())

	case occurrence.GetSignal().GetReplyReceived() != nil:
		if roomName != "" {
			payload.Title = fmt.Sprintf("@%s replied to you in %s", actorDisplayName, roomName)
		} else {
			payload.Title = fmt.Sprintf("@%s replied to you", actorDisplayName)
		}
		payload.Body = preview
		payload.Tag = OccurrenceTag(occurrence)
		payload.URL = buildNotificationURL(navigationBaseURL, target.GetRoomId(), target.GetThreadRootEventId(), target.GetEventId())

	default:
		if roomName != "" {
			payload.Title = fmt.Sprintf("@%s posted in %s", actorDisplayName, roomName)
		} else {
			payload.Title = fmt.Sprintf("@%s posted a message", actorDisplayName)
		}
		payload.Body = preview
		payload.Tag = OccurrenceTag(occurrence)
		payload.URL = buildNotificationURL(navigationBaseURL, target.GetRoomId(), target.GetThreadRootEventId(), target.GetEventId())
	}

	return payload
}

// OccurrenceTag returns the stable native-notification tag for an occurrence.
func OccurrenceTag(occurrence *notificationv1.NotificationOccurrence) string {
	if call := occurrence.GetSignal().GetIncomingCall(); call != nil {
		return "call-" + call.GetCallId()
	}
	if invitation := occurrence.GetSignal().GetRoomInvitationReceived(); invitation != nil {
		return "invitation-" + invitation.GetInvitationId()
	}
	target := occurrenceMessageReference(occurrence)
	if target == nil {
		return ""
	}
	eventID := target.GetEventId()
	switch {
	case occurrence.GetSignal().GetDirectMessageReceived() != nil:
		return "dm-" + eventID
	case occurrenceHasMentionReason(occurrence):
		return "mention-" + eventID
	case occurrence.GetSignal().GetReplyReceived() != nil:
		return "reply-" + eventID
	case occurrence.GetSignal().GetReactionReceived() != nil:
		return "reaction-" + eventID
	case target != nil:
		return "room-message-" + eventID
	default:
		return ""
	}
}

func occurrenceMessageReference(occurrence *notificationv1.NotificationOccurrence) *notificationv1.NotificationMessageReference {
	if occurrence == nil || occurrence.GetSignal() == nil {
		return nil
	}
	switch payload := occurrence.GetSignal().GetKind().(type) {
	case *notificationv1.NotificationSignal_DirectMessageReceived:
		return payload.DirectMessageReceived.GetMessage()
	case *notificationv1.NotificationSignal_DirectMentionReceived:
		return payload.DirectMentionReceived.GetMessage()
	case *notificationv1.NotificationSignal_ReplyReceived:
		return payload.ReplyReceived.GetMessage()
	case *notificationv1.NotificationSignal_RoleMentionReceived:
		return payload.RoleMentionReceived.GetMessage()
	case *notificationv1.NotificationSignal_HereMentionReceived:
		return payload.HereMentionReceived.GetMessage()
	case *notificationv1.NotificationSignal_AllMentionReceived:
		return payload.AllMentionReceived.GetMessage()
	case *notificationv1.NotificationSignal_FollowedThreadActivity:
		return payload.FollowedThreadActivity.GetMessage()
	case *notificationv1.NotificationSignal_FollowedRoomActivity:
		return payload.FollowedRoomActivity.GetMessage()
	case *notificationv1.NotificationSignal_ReactionReceived:
		return payload.ReactionReceived.GetMessage()
	case *notificationv1.NotificationSignal_RoomMessageReceived:
		return payload.RoomMessageReceived.GetMessage()
	default:
		return nil
	}
}

func occurrenceHasMentionReason(occurrence *notificationv1.NotificationOccurrence) bool {
	if occurrence == nil || occurrence.GetSignal() == nil {
		return false
	}
	return occurrence.GetSignal().GetDirectMentionReceived() != nil ||
		occurrence.GetSignal().GetRoleMentionReceived() != nil ||
		occurrence.GetSignal().GetHereMentionReceived() != nil ||
		occurrence.GetSignal().GetAllMentionReceived() != nil
}
