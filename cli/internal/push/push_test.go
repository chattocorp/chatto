package push

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"
	"unicode/utf8"

	notificationv1 "github.com/chattocorp/chatto/cli/internal/pb/chatto/core/notification/v1"
	runtimestatev1 "github.com/chattocorp/chatto/cli/internal/pb/chatto/core/runtime_state/v1"

	webpush "github.com/SherClockHolmes/webpush-go"
	"github.com/charmbracelet/log"
	"github.com/golang-jwt/jwt/v5"

	"github.com/chattocorp/chatto/cli/internal/config"
	"github.com/chattocorp/chatto/cli/internal/core"
	"github.com/chattocorp/chatto/cli/internal/pushendpoint"
)

type contextBlockingHTTPClient struct {
	started chan struct{}
}

func (c *contextBlockingHTTPClient) Do(req *http.Request) (*http.Response, error) {
	close(c.started)
	<-req.Context().Done()
	return nil, req.Context().Err()
}

type concurrencyTrackingHTTPClient struct {
	current atomic.Int32
	maximum atomic.Int32
	calls   atomic.Int32
}

func (c *concurrencyTrackingHTTPClient) Do(*http.Request) (*http.Response, error) {
	current := c.current.Add(1)
	c.calls.Add(1)
	for {
		maximum := c.maximum.Load()
		if current <= maximum || c.maximum.CompareAndSwap(maximum, current) {
			break
		}
	}
	time.Sleep(5 * time.Millisecond)
	c.current.Add(-1)
	return &http.Response{
		StatusCode: http.StatusCreated,
		Body:       io.NopCloser(strings.NewReader("")),
	}, nil
}

func TestNewSender(t *testing.T) {
	logger := log.New(nil)

	t.Run("returns nil when not configured", func(t *testing.T) {
		cfg := config.PushConfig{}
		sender := NewSender(cfg, logger)
		if sender != nil {
			t.Error("Expected nil sender when not configured")
		}
	})

	t.Run("returns nil when enabled but missing keys", func(t *testing.T) {
		cfg := config.PushConfig{
			Enabled: true,
			// Missing VAPID keys
		}
		sender := NewSender(cfg, logger)
		if sender != nil {
			t.Error("Expected nil sender when keys missing")
		}
	})

	t.Run("returns sender when fully configured", func(t *testing.T) {
		cfg := config.PushConfig{
			Enabled:         true,
			VAPIDPublicKey:  "test-public-key",
			VAPIDPrivateKey: "test-private-key",
			VAPIDSubject:    "mailto:test@example.com",
		}
		sender := NewSender(cfg, logger)
		if sender == nil {
			t.Error("Expected non-nil sender when configured")
		}
	})
}

func TestEndpointLogID(t *testing.T) {
	endpoint := "https://push.example.com/send/private-device-token"

	got := EndpointLogID(endpoint)
	if got == "" {
		t.Fatal("EndpointLogID returned empty string")
	}
	if len(got) != 16 {
		t.Fatalf("EndpointLogID length = %d, want 16", len(got))
	}
	if got != EndpointLogID(endpoint) {
		t.Fatal("EndpointLogID should be stable for the same endpoint")
	}
	if got == endpoint || strings.Contains(got, "private-device-token") {
		t.Fatalf("EndpointLogID leaked endpoint material: %q", got)
	}
}

func TestPayloadMarshal(t *testing.T) {
	t.Run("marshals all fields", func(t *testing.T) {
		payload := &Payload{
			Title:          "Test Title",
			Body:           "Test Body",
			Icon:           "/icons/icon.png",
			Badge:          "/icons/badge.png",
			Tag:            "test-tag",
			NotificationID: "notif-123",
			URL:            "/chat/room/123",
		}

		data, err := json.Marshal(payload)
		if err != nil {
			t.Fatalf("Failed to marshal payload: %v", err)
		}

		// Unmarshal and verify
		var result map[string]any
		if err := json.Unmarshal(data, &result); err != nil {
			t.Fatalf("Failed to unmarshal: %v", err)
		}

		if result["title"] != "Test Title" {
			t.Errorf("Expected title 'Test Title', got %v", result["title"])
		}
		if result["notificationId"] != "notif-123" {
			t.Errorf("Expected notificationId 'notif-123', got %v", result["notificationId"])
		}
		if result["url"] != "/chat/room/123" {
			t.Errorf("Expected url '/chat/room/123', got %v", result["url"])
		}
		if result["web_push"] != float64(declarativeWebPushValue) {
			t.Errorf("Expected web_push %d, got %v", declarativeWebPushValue, result["web_push"])
		}
		if result["mutable"] != true {
			t.Errorf("Expected mutable true, got %v", result["mutable"])
		}
		if _, exists := result["app_badge"]; exists {
			t.Error("Push payload must not set a numeric app badge")
		}

		notification, ok := result["notification"].(map[string]any)
		if !ok {
			t.Fatalf("Expected declarative notification object, got %T", result["notification"])
		}
		if notification["title"] != "Test Title" {
			t.Errorf("Expected declarative title 'Test Title', got %v", notification["title"])
		}
		if notification["body"] != "Test Body" {
			t.Errorf("Expected declarative body 'Test Body', got %v", notification["body"])
		}
		if notification["navigate"] != "/chat/room/123" {
			t.Errorf("Expected declarative navigate '/chat/room/123', got %v", notification["navigate"])
		}
		if notification["tag"] != "test-tag" {
			t.Errorf("Expected declarative tag 'test-tag', got %v", notification["tag"])
		}
		if _, exists := notification["app_badge"]; exists {
			t.Error("Declarative notification must not set a numeric app badge")
		}

		notificationData, ok := notification["data"].(map[string]any)
		if !ok {
			t.Fatalf("Expected declarative notification data object, got %T", notification["data"])
		}
		if notificationData["notificationId"] != "notif-123" {
			t.Errorf("Expected declarative notificationId 'notif-123', got %v", notificationData["notificationId"])
		}
		if notificationData["url"] != "/chat/room/123" {
			t.Errorf("Expected declarative data url '/chat/room/123', got %v", notificationData["url"])
		}
	})

	t.Run("omits empty optional fields", func(t *testing.T) {
		payload := &Payload{
			Title: "Test Title",
			Body:  "Test Body",
		}

		data, err := json.Marshal(payload)
		if err != nil {
			t.Fatalf("Failed to marshal payload: %v", err)
		}

		var result map[string]any
		if err := json.Unmarshal(data, &result); err != nil {
			t.Fatalf("Failed to unmarshal: %v", err)
		}

		if _, ok := result["icon"]; ok {
			t.Error("Expected icon to be omitted when empty")
		}
		if _, ok := result["notificationId"]; ok {
			t.Error("Expected notificationId to be omitted when empty")
		}
		if _, ok := result["web_push"]; ok {
			t.Error("Expected web_push to be omitted when navigate URL is empty")
		}
		if _, ok := result["notification"]; ok {
			t.Error("Expected declarative notification to be omitted when navigate URL is empty")
		}
	})

}

type vapidTestClient struct {
	authorization string
}

func (c *vapidTestClient) Do(req *http.Request) (*http.Response, error) {
	c.authorization = req.Header.Get("Authorization")
	return &http.Response{StatusCode: http.StatusCreated, Body: http.NoBody}, nil
}

func TestSendVAPIDAuthorization(t *testing.T) {
	const origin = "https://web.push.apple.com"
	for _, tt := range []struct{ name, subject, want string }{
		{"bare email", "admin@example.com", "mailto:admin@example.com"},
		{"mailto", "mailto:admin@example.com", "mailto:admin@example.com"},
		{"https", "https://example.com/push", "https://example.com/push"},
		{"outer spaces", " admin@example.com ", "mailto:admin@example.com"},
		{"mixed case mailto", "MailTo:Admin@example.com", "mailto:Admin@example.com"},
		{"space after scheme", "mailto: admin@example.com", "mailto:admin@example.com"},
		{"mixed case https", " HTTPS://example.com/Push-Contact ", "https://example.com/Push-Contact"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			client := &vapidTestClient{}
			sender := newTestSender(t, client)
			sender.config.VAPIDSubject = tt.subject
			sub := newTestPushSubscription(t, origin+"/test")
			if result := sender.Send(t.Context(), sub, &Payload{Title: "Test"}); !result.Success {
				t.Fatal("send to test client failed")
			}

			params, ok := strings.CutPrefix(client.authorization, "vapid ")
			if !ok {
				t.Fatal("missing VAPID authorization")
			}
			var token, key string
			for param := range strings.SplitSeq(params, ",") {
				name, value, _ := strings.Cut(strings.TrimSpace(param), "=")
				switch name {
				case "t":
					token = value
				case "k":
					key = value
				}
			}
			if key != sender.config.VAPIDPublicKey {
				t.Fatal("VAPID key differs from configured public key")
			}
			raw, err := base64.RawURLEncoding.DecodeString(key)
			if err != nil {
				t.Fatal("invalid VAPID key encoding")
			}
			publicKey, err := ecdsa.ParseUncompressedPublicKey(elliptic.P256(), raw)
			if err != nil {
				t.Fatal("invalid VAPID public key")
			}
			var claims jwt.RegisteredClaims
			_, err = jwt.ParseWithClaims(token, &claims, func(*jwt.Token) (any, error) {
				return publicKey, nil
			}, jwt.WithValidMethods([]string{"ES256"}), jwt.WithAudience(origin), jwt.WithExpirationRequired())
			if err != nil {
				t.Fatal("invalid VAPID signature, audience or expiration")
			}
			if time.Until(claims.ExpiresAt.Time) > 24*time.Hour {
				t.Fatal("VAPID lifetime exceeds RFC 8292 limit")
			}
			if claims.Subject != tt.want {
				t.Fatal("incorrect signed VAPID contact")
			}
		})
	}
}

type notificationTestSignalKind string

const (
	notificationTestSignalDirectMessage  notificationTestSignalKind = "direct_message"
	notificationTestSignalDirectMention  notificationTestSignalKind = "direct_mention"
	notificationTestSignalReply          notificationTestSignalKind = "reply"
	notificationTestSignalFollowedThread notificationTestSignalKind = "followed_thread"
	notificationTestSignalFollowedRoom   notificationTestSignalKind = "followed_room"
	notificationTestSignalReaction       notificationTestSignalKind = "reaction"
	notificationTestSignalRoomMessage    notificationTestSignalKind = "room_message"
)

func notificationOccurrenceForTest(id, recipientID, actorID, roomID, eventID, threadRootID string, reasons ...notificationTestSignalKind) *notificationv1.NotificationOccurrence {
	occurrence := &notificationv1.NotificationOccurrence{
		Id:          id,
		RecipientId: recipientID,
		ActorId:     actorID,
	}
	if len(reasons) > 0 {
		message := &notificationv1.NotificationMessageReference{RoomId: roomID, EventId: eventID, ThreadRootEventId: optionalString(threadRootID)}
		occurrence.Signal = notificationSignalForTest(reasons[0], message)
	}
	return occurrence
}

func notificationSignalForTest(kind notificationTestSignalKind, message *notificationv1.NotificationMessageReference) *notificationv1.NotificationSignal {
	signal := &notificationv1.NotificationSignal{}
	switch kind {
	case notificationTestSignalDirectMessage:
		signal.Kind = &notificationv1.NotificationSignal_DirectMessageReceived{DirectMessageReceived: &notificationv1.DirectMessageReceived{Message: message}}
	case notificationTestSignalReply:
		signal.Kind = &notificationv1.NotificationSignal_ReplyReceived{ReplyReceived: &notificationv1.ReplyReceived{Message: message}}
	case notificationTestSignalReaction:
		signal.Kind = &notificationv1.NotificationSignal_ReactionReceived{ReactionReceived: &notificationv1.ReactionReceived{Message: message}}
	case notificationTestSignalDirectMention:
		signal.Kind = &notificationv1.NotificationSignal_DirectMentionReceived{DirectMentionReceived: &notificationv1.DirectMentionReceived{Message: message}}
	case notificationTestSignalFollowedThread:
		signal.Kind = &notificationv1.NotificationSignal_FollowedThreadActivity{FollowedThreadActivity: &notificationv1.FollowedThreadActivity{Message: message}}
	case notificationTestSignalRoomMessage:
		signal.Kind = &notificationv1.NotificationSignal_RoomMessageReceived{RoomMessageReceived: &notificationv1.RoomMessageReceived{Message: message}}
	default:
		signal.Kind = &notificationv1.NotificationSignal_FollowedRoomActivity{FollowedRoomActivity: &notificationv1.FollowedRoomActivity{Message: message}}
	}
	return signal
}

func optionalString(value string) *string {
	if value == "" {
		return nil
	}
	return &value
}

func TestBuildPayloadFromOccurrence(t *testing.T) {
	baseURL := "https://chatto.example.com"
	t.Run("preserves attention for legacy and declarative workers", func(t *testing.T) {
		for _, test := range []struct {
			level notificationv1.NotificationAttentionLevel
			want  string
		}{
			{notificationv1.NotificationAttentionLevel_NOTIFICATION_ATTENTION_LEVEL_IMPORTANT, "important"},
			{notificationv1.NotificationAttentionLevel_NOTIFICATION_ATTENTION_LEVEL_AMBIENT, "ambient"},
			{notificationv1.NotificationAttentionLevel(99), ""},
		} {
			notif := notificationOccurrenceForTest("notification", "recipient", "actor", "room", "event", "", notificationTestSignalReaction)
			notif.AttentionLevel = test.level
			payload := BuildPayloadFromOccurrenceForSubscription(notif, "Actor", baseURL, nil, nil)
			encoded, err := json.Marshal(payload)
			if err != nil {
				t.Fatal(err)
			}
			var decoded struct {
				AttentionLevel string
				Notification   struct {
					Data struct{ AttentionLevel string }
				}
			}
			if err := json.Unmarshal(encoded, &decoded); err != nil {
				t.Fatal(err)
			}
			if decoded.AttentionLevel != test.want || decoded.Notification.Data.AttentionLevel != test.want {
				t.Fatalf("attention level %v: payload = %+v, want %q in both formats", test.level, decoded, test.want)
			}
		}
	})

	t.Run("builds DM message payload without context", func(t *testing.T) {
		notif := notificationOccurrenceForTest("notif-123", "user-1", "user-2", "dm-room-456", "event-789", "", notificationTestSignalDirectMessage)

		payload := BuildPayloadFromOccurrenceForSubscription(notif, "Alice", baseURL, nil, nil)

		if payload.Title != "@Alice sent you a new DM" {
			t.Errorf("Expected '@Alice sent you a new DM', got %s", payload.Title)
		}
		if payload.Body != "" {
			t.Errorf("Expected empty body, got %s", payload.Body)
		}
		if payload.Tag != "dm-event-789" {
			t.Errorf("Expected tag 'dm-event-789', got %s", payload.Tag)
		}
		if payload.URL != "https://chatto.example.com/chat/-/dm-room-456" {
			t.Errorf("Expected URL for DM room, got %s", payload.URL)
		}
		if payload.NotificationID != "notif-123" {
			t.Errorf("Expected notificationId 'notif-123', got %s", payload.NotificationID)
		}
	})

	for _, signal := range []notificationTestSignalKind{
		notificationTestSignalDirectMention, notificationTestSignalReaction, notificationTestSignalReply, notificationTestSignalFollowedThread,
	} {
		t.Run("conversation title for "+string(signal), func(t *testing.T) {
			notif := notificationOccurrenceForTest("notif", "recipient", "actor", "room", "event", "", signal)
			ctx := &PayloadContext{RoomName: "Weekend trip", IsConversation: true}
			payload := BuildPayloadFromOccurrenceForSubscription(notif, "Alice", baseURL, nil, ctx)
			if !strings.HasSuffix(payload.Title, " in Weekend trip") {
				t.Errorf("unexpected conversation title: %s", payload.Title)
			}
		})
	}

	t.Run("names a conversation in a direct message payload", func(t *testing.T) {
		notif := notificationOccurrenceForTest("notif-123", "", "", "conversation-room", "event-789", "", notificationTestSignalDirectMessage)
		ctx := &PayloadContext{MessagePreview: "Hi all", RoomName: "Weekend trip"}

		payload := BuildPayloadFromOccurrenceForSubscription(notif, "Alice", baseURL, nil, ctx)

		if payload.Title != "@Alice posted in Weekend trip" {
			t.Errorf("Expected '@Alice posted in Weekend trip', got %s", payload.Title)
		}
		if payload.Body != "Hi all" {
			t.Errorf("Expected 'Hi all', got %s", payload.Body)
		}
	})

	t.Run("builds DM message payload with preview", func(t *testing.T) {
		notif := notificationOccurrenceForTest("notif-123", "", "", "dm-room-456", "", "", notificationTestSignalDirectMessage)
		ctx := &PayloadContext{MessagePreview: "Hey, how are you?"}

		payload := BuildPayloadFromOccurrenceForSubscription(notif, "Alice", baseURL, nil, ctx)

		if payload.Title != "@Alice sent you a new DM" {
			t.Errorf("Expected '@Alice sent you a new DM', got %s", payload.Title)
		}
		if payload.Body != "Hey, how are you?" {
			t.Errorf("Expected 'Hey, how are you?', got %s", payload.Body)
		}
	})

	t.Run("builds mention payload without context", func(t *testing.T) {
		notif := notificationOccurrenceForTest("notif-456", "", "", "room-2", "event-3", "", notificationTestSignalDirectMention)

		payload := BuildPayloadFromOccurrenceForSubscription(notif, "Bob", baseURL, nil, nil)

		if payload.Title != "@Bob mentioned you" {
			t.Errorf("Expected '@Bob mentioned you', got %s", payload.Title)
		}
		if payload.Body != "" {
			t.Errorf("Expected empty body, got %s", payload.Body)
		}
		if payload.URL != "https://chatto.example.com/chat/-/room-2?highlight=event-3" {
			t.Errorf("Expected URL with highlight param, got %s", payload.URL)
		}
	})

	t.Run("builds mention payload with room name and preview", func(t *testing.T) {
		notif := notificationOccurrenceForTest("notif-456", "", "", "room-2", "event-3", "", notificationTestSignalDirectMention)
		ctx := &PayloadContext{MessagePreview: "Hey @Bob check this out", RoomName: "general"}

		payload := BuildPayloadFromOccurrenceForSubscription(notif, "Alice", baseURL, nil, ctx)

		if payload.Title != "@Alice mentioned you in #general" {
			t.Errorf("Expected '@Alice mentioned you in #general', got %s", payload.Title)
		}
		if payload.Body != "Hey @Bob check this out" {
			t.Errorf("Expected 'Hey @Bob check this out', got %s", payload.Body)
		}
	})

	t.Run("builds mention payload without event ID", func(t *testing.T) {
		notif := notificationOccurrenceForTest("notif-789", "", "", "room-2", "", "", notificationTestSignalDirectMention)

		payload := BuildPayloadFromOccurrenceForSubscription(notif, "Charlie", baseURL, nil, nil)

		if payload.URL != "https://chatto.example.com/chat/-/room-2" {
			t.Errorf("Expected URL without event param, got %s", payload.URL)
		}
	})

	t.Run("builds thread mention payload", func(t *testing.T) {
		notif := notificationOccurrenceForTest("notif-thread-mention", "", "", "room-2", "mention-event", "thread-root", notificationTestSignalDirectMention)

		payload := BuildPayloadFromOccurrenceForSubscription(notif, "Bob", baseURL, nil, nil)

		expectedURL := "https://chatto.example.com/chat/-/room-2/thread-root?highlight=mention-event"
		if payload.URL != expectedURL {
			t.Errorf("Expected URL %s, got %s", expectedURL, payload.URL)
		}
	})

	t.Run("builds room-level reply payload without context", func(t *testing.T) {
		notif := notificationOccurrenceForTest("notif-abc", "", "", "room-y", "reply-event", "", notificationTestSignalReply)

		payload := BuildPayloadFromOccurrenceForSubscription(notif, "Diana", baseURL, nil, nil)

		if payload.Title != "@Diana replied to you" {
			t.Errorf("Expected '@Diana replied to you', got %s", payload.Title)
		}
		if payload.Body != "" {
			t.Errorf("Expected empty body, got %s", payload.Body)
		}
		if payload.Tag != "reply-reply-event" {
			t.Errorf("Expected tag 'reply-reply-event', got %s", payload.Tag)
		}
		// Room-level reply navigates to room with highlight
		if payload.URL != "https://chatto.example.com/chat/-/room-y?highlight=reply-event" {
			t.Errorf("Expected URL for room with highlight, got %s", payload.URL)
		}
	})

	t.Run("builds thread reply payload without context", func(t *testing.T) {
		notif := notificationOccurrenceForTest("notif-abc", "", "", "room-y", "reply-event", "thread-root", notificationTestSignalReply)

		payload := BuildPayloadFromOccurrenceForSubscription(notif, "Diana", baseURL, nil, nil)

		if payload.Title != "@Diana replied to you" {
			t.Errorf("Expected '@Diana replied to you', got %s", payload.Title)
		}
		// Thread reply: navigate to thread root and highlight the reply event itself.
		expectedURL := "https://chatto.example.com/chat/-/room-y/thread-root?highlight=reply-event"
		if payload.URL != expectedURL {
			t.Errorf("Expected URL %s, got %s", expectedURL, payload.URL)
		}
	})

	t.Run("builds reply payload with preview", func(t *testing.T) {
		notif := notificationOccurrenceForTest("notif-abc", "", "", "room-y", "reply-event", "", notificationTestSignalReply)
		ctx := &PayloadContext{MessagePreview: "Thanks for the update!"}

		payload := BuildPayloadFromOccurrenceForSubscription(notif, "Diana", baseURL, nil, ctx)

		if payload.Title != "@Diana replied to you" {
			t.Errorf("Expected '@Diana replied to you', got %s", payload.Title)
		}
		if payload.Body != "Thanks for the update!" {
			t.Errorf("Expected 'Thanks for the update!', got %s", payload.Body)
		}
	})

	t.Run("builds reply payload with room name and preview", func(t *testing.T) {
		notif := notificationOccurrenceForTest("notif-abc", "", "", "room-y", "reply-event", "", notificationTestSignalReply)
		ctx := &PayloadContext{MessagePreview: "Thanks for the update!", RoomName: "general"}

		payload := BuildPayloadFromOccurrenceForSubscription(notif, "Diana", baseURL, nil, ctx)

		if payload.Title != "@Diana replied to you in #general" {
			t.Errorf("Expected '@Diana replied to you in #general', got %s", payload.Title)
		}
		if payload.Body != "Thanks for the update!" {
			t.Errorf("Expected 'Thanks for the update!', got %s", payload.Body)
		}
	})

	t.Run("builds reaction payload from reaction occurrence", func(t *testing.T) {
		notif := notificationOccurrenceForTest("notif-reaction", "user-author", "user-reactor", "room-y", "message-event", "", notificationTestSignalReaction)
		notif.GetSignal().GetReactionReceived().Emoji = "thumbsup"
		ctx := &PayloadContext{MessagePreview: "The message that was reacted to", RoomName: "general"}

		payload := BuildPayloadFromOccurrenceForSubscription(notif, "Diana", baseURL, nil, ctx)

		if payload.Title != "@Diana reacted to your message in #general" {
			t.Errorf("unexpected reaction title: %s", payload.Title)
		}
		if payload.Body != ":thumbsup: · The message that was reacted to" {
			t.Errorf("unexpected reaction body: %s", payload.Body)
		}
		if payload.Tag != "reaction-message-event" {
			t.Errorf("unexpected reaction tag: %s", payload.Tag)
		}
		if payload.URL != "https://chatto.example.com/chat/-/room-y?highlight=message-event" {
			t.Errorf("unexpected reaction URL: %s", payload.URL)
		}
	})

	t.Run("builds room message payload with room name and preview", func(t *testing.T) {
		notif := notificationOccurrenceForTest("notif-room-message", "", "", "room-news", "room-event", "", notificationTestSignalRoomMessage)
		ctx := &PayloadContext{MessagePreview: "A watched room has a new message", RoomName: "news"}

		payload := BuildPayloadFromOccurrenceForSubscription(notif, "Eve", baseURL, nil, ctx)

		if payload.Title != "@Eve posted in #news" {
			t.Errorf("Expected '@Eve posted in #news', got %s", payload.Title)
		}
		if payload.Body != "A watched room has a new message" {
			t.Errorf("Expected room message preview, got %s", payload.Body)
		}
		if payload.Tag != "room-message-room-event" {
			t.Errorf("Expected tag 'room-message-room-event', got %s", payload.Tag)
		}
		expectedURL := "https://chatto.example.com/chat/-/room-news?highlight=room-event"
		if payload.URL != expectedURL {
			t.Errorf("Expected URL %s, got %s", expectedURL, payload.URL)
		}
	})

	t.Run("escapes notification URL path segments and highlight query", func(t *testing.T) {
		notif := notificationOccurrenceForTest("notif-escaped", "", "", "room with spaces", "event+plus", "", notificationTestSignalDirectMention)

		payload := BuildPayloadFromOccurrenceForSubscription(notif, "Bob", baseURL, nil, nil)

		expectedURL := "https://chatto.example.com/chat/-/room%20with%20spaces?highlight=event%2Bplus"
		if payload.URL != expectedURL {
			t.Errorf("Expected URL %s, got %s", expectedURL, payload.URL)
		}
	})

	t.Run("builds default payload for unknown type", func(t *testing.T) {
		notif := notificationOccurrenceForTest("notif-unknown", "", "", "", "", "")

		payload := BuildPayloadFromOccurrenceForSubscription(notif, "Unknown", baseURL, nil, nil)

		if payload.Title != "New notification" {
			t.Errorf("Expected 'New notification', got %s", payload.Title)
		}
		if payload.Body != "You have a new notification" {
			t.Errorf("Unexpected body: %s", payload.Body)
		}
	})

	t.Run("sets icon and badge URLs", func(t *testing.T) {
		notif := notificationOccurrenceForTest("notif-icons", "", "", "room", "", "", notificationTestSignalDirectMessage)

		payload := BuildPayloadFromOccurrenceForSubscription(notif, "Test", baseURL, nil, nil)

		expectedIcon := "https://chatto.example.com/icons/icon-192.png"
		if payload.Icon != expectedIcon {
			t.Errorf("Expected icon %s, got %s", expectedIcon, payload.Icon)
		}
		expectedBadge := "https://chatto.example.com/icons/notification-badge.png"
		if payload.Badge != expectedBadge {
			t.Errorf("Expected badge %s, got %s", expectedBadge, payload.Badge)
		}

		data, err := json.Marshal(payload)
		if err != nil {
			t.Fatal(err)
		}
		var decoded struct {
			Icon         string `json:"icon"`
			Badge        string `json:"badge"`
			Notification struct {
				Icon  string `json:"icon"`
				Badge string `json:"badge"`
			} `json:"notification"`
		}
		if err := json.Unmarshal(data, &decoded); err != nil {
			t.Fatal(err)
		}
		if decoded.Icon != expectedIcon || decoded.Notification.Icon != expectedIcon {
			t.Errorf("Expected colour icon in both payload formats, got %+v", decoded)
		}
		if decoded.Badge != expectedBadge || decoded.Notification.Badge != expectedBadge {
			t.Errorf("Expected transparent badge in both payload formats, got %+v", decoded)
		}
	})

	t.Run("truncates long message preview", func(t *testing.T) {
		notif := notificationOccurrenceForTest("notif-long", "", "", "room", "", "", notificationTestSignalDirectMessage)
		// Create a preview longer than maxPreviewLength
		longPreview := "This is a very long message that exceeds the maximum preview length and should be truncated with an ellipsis at the end to fit within the allowed characters"
		ctx := &PayloadContext{MessagePreview: longPreview}

		payload := BuildPayloadFromOccurrenceForSubscription(notif, "Test", baseURL, nil, ctx)

		// Body should be truncated (just the preview, no prefix)
		if len(payload.Body) > maxPreviewLength+3 { // +3 for ellipsis
			t.Errorf("Body too long: %d chars", len(payload.Body))
		}
		if !strings.HasSuffix(payload.Body, "…") {
			t.Errorf("Expected body to end with ellipsis, got %s", payload.Body)
		}
	})
}

func TestPreviewLocationFallsBackToUTC(t *testing.T) {
	for _, zone := range []string{"", "Local", "Unavailable/Zone"} {
		if got := previewLocation(zone); got != time.UTC {
			t.Errorf("previewLocation(%q) = %v, want UTC", zone, got)
		}
	}
}

func TestOccurrencePushPayloadFormatsMessageTimestamps(t *testing.T) {
	occurrence := notificationOccurrenceForTest("notif-123", "", "", "room-1", "event-1", "", notificationTestSignalDirectMention)
	for _, tt := range []struct {
		name    string
		message string
		want    string
	}{
		{
			name:    "multiple timestamps",
			message: "From <t:0:F> to <t:3600:F>.",
			want:    "From 1970-01-01 00:00 UTC to 1970-01-01 01:00 UTC.",
		},
		{
			name:    "literal text",
			message: "Examples: <t:soon:F>, <t:3600:R>, and <t:1234567890123:F>.",
			want:    "Examples: <t:soon:F>, <t:3600:R>, and <t:1234567890123:F>.",
		},
		{
			name:    "inline code and backslashes",
			message: "Use ``<t:0:F>`` or see \\<t:3600:F>.",
			want:    "Use ``<t:0:F>`` or see \\1970-01-01 01:00 UTC.",
		},
		{
			name:    "fenced code",
			message: "~~~txt\n<t:0:F>\n~~~\nThen <t:1:F>.",
			want:    "~~~txt\n<t:0:F>\n~~~\nThen 1970-01-01 00:00 UTC.",
		},
		{
			name:    "indented code",
			message: "    <t:0:F>\n\nThen <t:3600:F>.",
			want:    "    <t:0:F>\n\nThen 1970-01-01 01:00 UTC.",
		},
		{
			name:    "blockquote with a continuation line",
			message: "> Quote <t:0:F>\ncontinued <t:1:F>\n\nThen <t:3600:F>.",
			want:    "> Quote <t:0:F>\ncontinued <t:1:F>\n\nThen 1970-01-01 01:00 UTC.",
		},
		{
			name:    "link label and title",
			message: "[**<t:0:F>**](/help \"<t:1:F>\") then **<t:3600:F>**.",
			want:    "[**<t:0:F>**](/help \"<t:1:F>\") then **1970-01-01 01:00 UTC**.",
		},
		{
			name:    "link with an escaped quote in its title",
			message: `[<t:0:F>](/help "\"<t:1:F>\"") then <t:3600:F>.`,
			want:    `[<t:0:F>](/help "\"<t:1:F>\"") then 1970-01-01 01:00 UTC.`,
		},
		{
			name:    "format before truncating",
			message: strings.Repeat("界", 89) + " <t:0:F>",
			want:    strings.Repeat("界", 89) + "…",
		},
	} {
		t.Run(tt.name, func(t *testing.T) {
			payload := BuildPayloadFromOccurrenceForSubscription(occurrence, "Alice", "https://chatto.example.com", nil, &PayloadContext{MessagePreview: tt.message})
			data, err := json.Marshal(payload)
			if err != nil {
				t.Fatal(err)
			}
			var decoded struct {
				Body         string                  `json:"body"`
				Notification declarativeNotification `json:"notification"`
			}
			if err := json.Unmarshal(data, &decoded); err != nil {
				t.Fatal(err)
			}
			if decoded.Body != tt.want || decoded.Notification.Body != tt.want {
				t.Errorf("legacy body = %q, declarative body = %q, want both %q", decoded.Body, decoded.Notification.Body, tt.want)
			}
		})
	}
}

func TestBuildPayloadFromOccurrenceForSubscription(t *testing.T) {
	notif := notificationOccurrenceForTest(
		"notif-remote",
		"",
		"",
		"room-remote",
		"event-remote",
		"",
		notificationTestSignalDirectMention,
	)
	subscription := &runtimestatev1.PushSubscription{
		ClientHost: "app.example.com",
	}

	payload := BuildPayloadFromOccurrenceForSubscription(
		notif,
		"Alice",
		"https://remote.example.com",
		subscription,
		nil,
	)

	if payload.URL != "https://app.example.com/chat/remote.example.com/room-remote?highlight=event-remote" {
		t.Fatalf("URL = %q", payload.URL)
	}
	if payload.Icon != "https://remote.example.com/icons/icon-192.png" {
		t.Fatalf("Icon = %q", payload.Icon)
	}
	if payload.Badge != "https://remote.example.com/icons/notification-badge.png" {
		t.Fatalf("Badge = %q", payload.Badge)
	}
}

func TestNavigationBaseURL(t *testing.T) {
	tests := []struct {
		name          string
		subscription  *runtimestatev1.PushSubscription
		serverBaseURL string
		serverOrigins []string
		want          string
	}{
		{
			name:          "custom domain uses bundled client route",
			subscription:  &runtimestatev1.PushSubscription{ClientHost: "custom.example.com"},
			serverBaseURL: "https://chat.example.com",
			serverOrigins: []string{"https://chat.example.com", "https://custom.example.com"},
			want:          "https://custom.example.com/chat/-",
		},
		{
			name:          "alias uses configured HTTP scheme and default port",
			subscription:  &runtimestatev1.PushSubscription{ClientHost: "CUSTOM.EXAMPLE.COM:80"},
			serverBaseURL: "https://chat.example.com",
			serverOrigins: []string{"http://custom.example.com"},
			want:          "http://custom.example.com:80/chat/-",
		},
		{
			name:          "different alias port remains a remote client",
			subscription:  &runtimestatev1.PushSubscription{ClientHost: "custom.example.com:8443"},
			serverBaseURL: "https://chat.example.com",
			serverOrigins: []string{"https://custom.example.com"},
			want:          "https://custom.example.com:8443/chat/chat.example.com",
		},
		{
			name:          "unrelated client remains remote with aliases configured",
			subscription:  &runtimestatev1.PushSubscription{ClientHost: "app.example.com"},
			serverBaseURL: "https://chat.example.com",
			serverOrigins: []string{"https://custom.example.com"},
			want:          "https://app.example.com/chat/chat.example.com",
		},
		{
			name:          "legacy subscription uses bundled client",
			subscription:  &runtimestatev1.PushSubscription{},
			serverBaseURL: "https://chat.example.com",
			want:          "https://chat.example.com/chat/-",
		},
		{
			name:          "remote server opens in stored client host",
			subscription:  &runtimestatev1.PushSubscription{ClientHost: "app.example.com"},
			serverBaseURL: "https://remote.example.com",
			want:          "https://app.example.com/chat/remote.example.com",
		},
		{
			name:          "remote route lowercases the server hostname",
			subscription:  &runtimestatev1.PushSubscription{ClientHost: "app.example.com"},
			serverBaseURL: "https://REMOTE.EXAMPLE.COM",
			want:          "https://app.example.com/chat/remote.example.com",
		},
		{
			name:          "remote route uses the browser IDNA hostname",
			subscription:  &runtimestatev1.PushSubscription{ClientHost: "app.example.com"},
			serverBaseURL: "https://b\u00fccher.example",
			want:          "https://app.example.com/chat/xn--bcher-kva.example",
		},
		{
			name:          "remote route preserves browser IPv6 brackets",
			subscription:  &runtimestatev1.PushSubscription{ClientHost: "app.example.com"},
			serverBaseURL: "https://[0:0::1]:8443",
			want:          "https://app.example.com/chat/[::1]",
		},
		{
			name:          "remote client preserves a non-default port",
			subscription:  &runtimestatev1.PushSubscription{ClientHost: "app.example.com:8443"},
			serverBaseURL: "https://remote.example.com",
			want:          "https://app.example.com:8443/chat/remote.example.com",
		},
		{
			name:          "same origin uses bundled client route",
			subscription:  &runtimestatev1.PushSubscription{ClientHost: "chat.example.com"},
			serverBaseURL: "https://chat.example.com",
			want:          "https://chat.example.com/chat/-",
		},
		{
			name:          "default port is the same origin",
			subscription:  &runtimestatev1.PushSubscription{ClientHost: "chat.example.com:443"},
			serverBaseURL: "https://chat.example.com",
			want:          "https://chat.example.com:443/chat/-",
		},
		{
			name:          "loopback remote client uses HTTP",
			subscription:  &runtimestatev1.PushSubscription{ClientHost: "localhost:5173"},
			serverBaseURL: "https://remote.example.com",
			want:          "http://localhost:5173/chat/remote.example.com",
		},
		{
			name:          "same loopback origin preserves HTTPS",
			subscription:  &runtimestatev1.PushSubscription{ClientHost: "localhost:8443"},
			serverBaseURL: "https://localhost:8443",
			want:          "https://localhost:8443/chat/-",
		},
		{
			name:          "malformed persisted host falls back safely",
			subscription:  &runtimestatev1.PushSubscription{ClientHost: "https://app.example.com"},
			serverBaseURL: "https://remote.example.com",
			want:          "https://remote.example.com/chat/-",
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if got := NavigationBaseURL(test.subscription, test.serverBaseURL, test.serverOrigins...); got != test.want {
				t.Fatalf("NavigationBaseURL() = %q, want %q", got, test.want)
			}
		})
	}
}

func TestOccurrenceTag(t *testing.T) {
	t.Run("returns DM tag with event ID", func(t *testing.T) {
		notif := notificationOccurrenceForTest("", "", "", "room-123", "event-abc", "", notificationTestSignalDirectMessage)
		tag := OccurrenceTag(notif)
		if tag != "dm-event-abc" {
			t.Errorf("Expected 'dm-event-abc', got %s", tag)
		}
	})

	t.Run("returns mention tag with event ID", func(t *testing.T) {
		notif := notificationOccurrenceForTest("", "", "", "room-456", "event-def", "", notificationTestSignalDirectMention)
		tag := OccurrenceTag(notif)
		if tag != "mention-event-def" {
			t.Errorf("Expected 'mention-event-def', got %s", tag)
		}
	})

	t.Run("returns reply tag with event ID", func(t *testing.T) {
		notif := notificationOccurrenceForTest("", "", "", "room-789", "event-ghi", "", notificationTestSignalReply)
		tag := OccurrenceTag(notif)
		if tag != "reply-event-ghi" {
			t.Errorf("Expected 'reply-event-ghi', got %s", tag)
		}
	})

	t.Run("returns reaction tag with message event ID", func(t *testing.T) {
		notif := notificationOccurrenceForTest("", "", "", "room-789", "event-reacted", "", notificationTestSignalReaction)
		tag := OccurrenceTag(notif)
		if tag != "reaction-event-reacted" {
			t.Errorf("Expected 'reaction-event-reacted', got %s", tag)
		}
	})

	t.Run("returns room message tag with event ID", func(t *testing.T) {
		notif := notificationOccurrenceForTest("", "", "", "room-101", "event-room", "", notificationTestSignalFollowedRoom)
		tag := OccurrenceTag(notif)
		if tag != "room-message-event-room" {
			t.Errorf("Expected 'room-message-event-room', got %s", tag)
		}
	})

	t.Run("returns empty for unknown type", func(t *testing.T) {
		notif := notificationOccurrenceForTest("", "", "", "", "", "")
		tag := OccurrenceTag(notif)
		if tag != "" {
			t.Errorf("Expected empty string, got %s", tag)
		}
	})
}

func TestTruncatePreview(t *testing.T) {
	t.Run("returns short text unchanged", func(t *testing.T) {
		text := "Hello world"
		result := truncatePreview(text)
		if result != text {
			t.Errorf("Expected '%s', got '%s'", text, result)
		}
	})

	t.Run("truncates at word boundary", func(t *testing.T) {
		// Create text just over the limit
		text := "This is a test message that is slightly longer than one hundred characters and should be truncated properly"
		result := truncatePreview(text)

		if got := utf8.RuneCountInString(result); got > maxPreviewLength {
			t.Errorf("Result too long: %d characters", got)
		}
		if !strings.HasSuffix(result, "…") {
			t.Errorf("Expected ellipsis at end")
		}
	})

	t.Run("keeps exactly the character limit unchanged", func(t *testing.T) {
		text := strings.Repeat("界", maxPreviewLength)
		if result := truncatePreview(text); result != text {
			t.Fatalf("truncatePreview changed a preview at the limit")
		}
	})

	t.Run("truncates multibyte text without splitting UTF-8", func(t *testing.T) {
		result := truncatePreview(strings.Repeat("界", maxPreviewLength+1))
		want := strings.Repeat("界", maxPreviewLength-1) + "…"
		if result != want {
			t.Fatalf("truncatePreview() = %q, want %q", result, want)
		}
		if !utf8.ValidString(result) {
			t.Fatal("truncatePreview returned invalid UTF-8")
		}
		if got := utf8.RuneCountInString(result); got != maxPreviewLength {
			t.Fatalf("truncatePreview character count = %d, want %d", got, maxPreviewLength)
		}
	})

	t.Run("truncates text without nearby whitespace at the hard limit", func(t *testing.T) {
		result := truncatePreview(strings.Repeat("x", maxPreviewLength+20))
		want := strings.Repeat("x", maxPreviewLength-1) + "…"
		if result != want {
			t.Fatalf("truncatePreview() = %q, want %q", result, want)
		}
	})
}

func TestSendResult(t *testing.T) {
	t.Run("result fields", func(t *testing.T) {
		result := &SendResult{
			Endpoint: "https://push.example.com/endpoint",
			Success:  true,
			Error:    nil,
			Gone:     false,
		}

		if result.Endpoint != "https://push.example.com/endpoint" {
			t.Error("Endpoint not set correctly")
		}
		if !result.Success {
			t.Error("Success should be true")
		}
		if result.Gone {
			t.Error("Gone should be false")
		}
	})
}

type diagnosticClient struct {
	status int
	body   string
}

func (c diagnosticClient) Do(*http.Request) (*http.Response, error) {
	return &http.Response{StatusCode: c.status, Body: io.NopCloser(strings.NewReader(c.body))}, nil
}

func TestPushDiagnostics(t *testing.T) {
	for _, tt := range []struct {
		host, provider string
		status         int
		body, reason   string
	}{
		{"web.push.apple.com", "apple", 403, `{"reason":"BadJwtToken","detail":"private"}`, "BadJwtToken"},
		{"fcm.googleapis.com", "google", 403, `{"error":{"status":"PERMISSION_DENIED","message":"private"}}`, "PERMISSION_DENIED"},
		{"updates.push.services.mozilla.com", "mozilla", 201, "private", ""},
		{"web.push.apple.com.private.example", "unknown", 403, `{"reason":"BadJwtToken"}`, ""},
		{"web.push.apple.com", "apple", 410, `{"reason":"private"}`, ""},
		{"web.push.apple.com", "apple", 403, strings.Repeat(" ", 4096) + `{"reason":"BadJwtToken"}`, ""},
	} {
		t.Run(tt.host, func(t *testing.T) {
			sender := newTestSender(t, diagnosticClient{tt.status, tt.body})
			var logs strings.Builder
			sender.logger = log.New(&logs)
			sender.logger.SetFormatter(log.JSONFormatter)
			sub := newTestPushSubscription(t, "https://"+tt.host+"/private")
			payload := &Payload{Title: "private"}
			sender.Send(t.Context(), sub, payload)
			if logs.Len() != 0 {
				t.Fatal("unexpected output at info level")
			}
			sender.logger.SetLevel(log.DebugLevel)
			result := sender.Send(t.Context(), sub, payload)
			var fields map[string]any
			if err := json.Unmarshal([]byte(logs.String()), &fields); err != nil {
				t.Fatal(err)
			}
			if fields["provider"] != tt.provider || fields["reason"] != tt.reason || fields["http_status"] != float64(tt.status) || fields["endpoint_hash"] != EndpointLogID(sub.Endpoint) {
				t.Fatalf("unexpected diagnostics: %v", fields)
			}
			if strings.Contains(logs.String(), "private") || strings.Contains(logs.String(), tt.host) || (result.Error != nil && (strings.Contains(result.Error.Error(), "private") || (tt.reason != "" && strings.Contains(result.Error.Error(), tt.reason)))) {
				t.Fatal("private data in log or provider detail in returned error")
			}
		})
	}
}

func TestSend(t *testing.T) {
	t.Run("rejects an unsafe endpoint before using the HTTP client", func(t *testing.T) {
		client := &concurrencyTrackingHTTPClient{}
		sender := newTestSender(t, client)
		sender.validateEndpoint = pushendpoint.Validate
		result := sender.Send(context.Background(), newTestPushSubscription(t, "http://127.0.0.1/internal"), &Payload{Title: "Test"})

		if result.Error == nil {
			t.Fatal("expected unsafe endpoint error")
		}
		if client.calls.Load() != 0 {
			t.Fatalf("HTTP client calls = %d, want 0", client.calls.Load())
		}
	})

	t.Run("cancels an in-flight provider request with the caller context", func(t *testing.T) {
		client := &contextBlockingHTTPClient{started: make(chan struct{})}
		sender := newTestSender(t, client)
		subscription := newTestPushSubscription(t, "https://push.example.com/context")
		ctx, cancel := context.WithCancel(context.Background())
		resultCh := make(chan *SendResult, 1)

		go func() {
			resultCh <- sender.Send(ctx, subscription, &Payload{Title: "Test"})
		}()
		select {
		case <-client.started:
		case <-time.After(time.Second):
			t.Fatal("timed out waiting for provider request")
		}
		cancel()

		select {
		case result := <-resultCh:
			if !errors.Is(result.Error, context.Canceled) {
				t.Fatalf("Send error = %v, want context.Canceled", result.Error)
			}
		case <-time.After(time.Second):
			t.Fatal("Send did not return after context cancellation")
		}
	})

	t.Run("sends compact encrypted request", func(t *testing.T) {
		var bodyLen int
		var contentEncoding string
		var ttl string
		var urgency string
		var readErr error

		server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			var body []byte
			body, readErr = io.ReadAll(r.Body)
			if readErr != nil {
				w.WriteHeader(http.StatusInternalServerError)
				return
			}
			bodyLen = len(body)
			contentEncoding = r.Header.Get("Content-Encoding")
			ttl = r.Header.Get("TTL")
			urgency = r.Header.Get("Urgency")
			w.WriteHeader(http.StatusCreated)
		}))
		defer server.Close()

		sender := newTestSender(t, server.Client())
		result := sender.Send(context.Background(), newTestPushSubscription(t, server.URL), &Payload{
			Title: "Test",
			Body:  "Test body",
		})

		if result.Error != nil {
			t.Fatalf("Send error: %v", result.Error)
		}
		if readErr != nil {
			t.Fatalf("ReadAll request body: %v", readErr)
		}
		if !result.Success {
			t.Fatal("expected success")
		}
		if bodyLen != int(pushRecordSize) {
			t.Fatalf("request body length = %d, want %d", bodyLen, pushRecordSize)
		}
		if bodyLen >= 4096 {
			t.Fatalf("request body length = %d, want under 4096", bodyLen)
		}
		if contentEncoding != "aes128gcm" {
			t.Fatalf("Content-Encoding = %q, want aes128gcm", contentEncoding)
		}
		if ttl != "86400" {
			t.Fatalf("TTL = %q, want 86400", ttl)
		}
		if urgency != "high" {
			t.Fatalf("Urgency = %q, want high", urgency)
		}
	})

	t.Run("uses the notification alert remaining lifetime as provider TTL", func(t *testing.T) {
		var ttl string
		server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			ttl = r.Header.Get("TTL")
			w.WriteHeader(http.StatusCreated)
		}))
		defer server.Close()

		sender := newTestSender(t, server.Client())
		result := sender.Send(context.Background(), newTestPushSubscription(t, server.URL), &Payload{
			Title:      "Test",
			TTLSeconds: 73,
		})

		if result.Error != nil {
			t.Fatalf("Send error: %v", result.Error)
		}
		if ttl != "73" {
			t.Fatalf("TTL = %q, want 73", ttl)
		}
	})

	t.Run("calculates an absolute alert deadline after request slot admission", func(t *testing.T) {
		var ttl string
		server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			ttl = r.Header.Get("TTL")
			w.WriteHeader(http.StatusCreated)
		}))
		defer server.Close()

		sender := newTestSender(t, server.Client())
		for range cap(sender.requestSlots) {
			sender.requestSlots <- struct{}{}
		}
		started := make(chan struct{})
		sender.validateEndpoint = func(string) error {
			close(started)
			return nil
		}
		base := time.Now().UTC()
		current := base
		sender.now = func() time.Time { return current }
		subscription := newTestPushSubscription(t, server.URL)
		result := make(chan *SendResult, 1)
		go func() {
			result <- sender.Send(context.Background(), subscription, &Payload{
				Title:            "Test",
				DeliveryDeadline: base.Add(1500 * time.Millisecond),
			})
		}()
		<-started
		current = base.Add(1100 * time.Millisecond)
		<-sender.requestSlots
		got := <-result
		if got.Error != nil {
			t.Fatalf("Send error: %v", got.Error)
		}
		if ttl != "0" {
			t.Fatalf("TTL after request-slot contention = %q, want 0", ttl)
		}
	})

	t.Run("sends a notification at the accepted client host boundary", func(t *testing.T) {
		var bodyLen int
		server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			body, err := io.ReadAll(r.Body)
			if err != nil {
				t.Errorf("ReadAll request body: %v", err)
				w.WriteHeader(http.StatusInternalServerError)
				return
			}
			bodyLen = len(body)
			w.WriteHeader(http.StatusCreated)
		}))
		defer server.Close()

		clientHost := strings.Join([]string{
			strings.Repeat("a", 63),
			strings.Repeat("b", 63),
			strings.Repeat("c", 63),
			strings.Repeat("d", 61),
		}, ".") + ":1"
		if len(clientHost) != core.MaxPushClientHostLength {
			t.Fatalf("test client host length = %d, want %d", len(clientHost), core.MaxPushClientHostLength)
		}
		payload := BuildPayloadFromOccurrenceForSubscription(
			notificationOccurrenceForTest(
				strings.Repeat("n", 64),
				"",
				"",
				strings.Repeat("r", 64),
				strings.Repeat("e", 64),
				strings.Repeat("t", 64),
				notificationTestSignalDirectMention,
			),
			strings.Repeat("a", 80),
			"https://remote.example.com",
			&runtimestatev1.PushSubscription{ClientHost: clientHost},
			&PayloadContext{
				MessagePreview: strings.Repeat("p", maxPreviewLength),
				RoomName:       strings.Repeat("q", 100),
			},
		)

		sender := newTestSender(t, server.Client())
		result := sender.Send(context.Background(), newTestPushSubscription(t, server.URL), payload)
		if result.Error != nil || !result.Success {
			t.Fatalf("Send at route boundary = %+v, want success", result)
		}
		if bodyLen <= int(pushRecordSize) {
			t.Fatalf("request body length = %d, want adaptive record above %d", bodyLen, pushRecordSize)
		}
		if bodyLen > int(maxPushRecordSize) {
			t.Fatalf("request body length = %d, want at most %d", bodyLen, maxPushRecordSize)
		}
	})

	t.Run("uses normal urgency for silent dismiss pushes", func(t *testing.T) {
		var urgency string
		server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			urgency = r.Header.Get("Urgency")
			w.WriteHeader(http.StatusCreated)
		}))
		defer server.Close()

		sender := newTestSender(t, server.Client())
		result := sender.Send(context.Background(), newTestPushSubscription(t, server.URL), &Payload{
			Action: "dismiss",
			Tag:    "notification-1",
		})

		if result.Error != nil {
			t.Fatalf("Send error: %v", result.Error)
		}
		if urgency != "normal" {
			t.Fatalf("Urgency = %q, want normal", urgency)
		}
	})

	t.Run("does not disclose provider response body for non-gone failures", func(t *testing.T) {
		tests := []struct {
			name       string
			statusCode int
			body       string
		}{
			{name: "apple forbidden", statusCode: http.StatusForbidden, body: "invalid VAPID subject"},
			{name: "mozilla too large", statusCode: http.StatusRequestEntityTooLarge, body: "payload too large"},
		}

		for _, tt := range tests {
			t.Run(tt.name, func(t *testing.T) {
				server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					w.WriteHeader(tt.statusCode)
					_, _ = w.Write([]byte(tt.body))
				}))
				defer server.Close()

				sender := newTestSender(t, server.Client())
				result := sender.Send(context.Background(), newTestPushSubscription(t, server.URL), &Payload{
					Title: "Test",
				})

				if result.Error == nil {
					t.Fatal("expected error")
				}
				if result.HTTPStatus != tt.statusCode {
					t.Fatalf("HTTP status = %d, want %d", result.HTTPStatus, tt.statusCode)
				}
				if result.Gone {
					t.Fatal("expected non-gone failure")
				}
				if strings.Contains(result.Error.Error(), tt.body) {
					t.Fatalf("error %q disclosed provider body %q", result.Error, tt.body)
				}
				if !strings.Contains(result.Error.Error(), strconv.Itoa(tt.statusCode)) {
					t.Fatalf("error %q does not contain status %d", result.Error, tt.statusCode)
				}
			})
		}
	})

	t.Run("marks missing and gone subscriptions as gone", func(t *testing.T) {
		tests := []struct {
			name       string
			statusCode int
		}{
			{name: "not found", statusCode: http.StatusNotFound},
			{name: "gone", statusCode: http.StatusGone},
		}

		for _, tt := range tests {
			t.Run(tt.name, func(t *testing.T) {
				server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					w.WriteHeader(tt.statusCode)
					_, _ = w.Write([]byte("subscription is gone"))
				}))
				defer server.Close()

				sender := newTestSender(t, server.Client())
				result := sender.Send(context.Background(), newTestPushSubscription(t, server.URL), &Payload{
					Title: "Test",
				})

				if result.Error == nil {
					t.Fatal("expected error")
				}
				if !result.Gone {
					t.Fatal("expected gone result")
				}
			})
		}
	})
}

func TestRecordSizeForPayload(t *testing.T) {
	if got, err := recordSizeForPayload(100); err != nil || got != pushRecordSize {
		t.Fatalf("compact record = %d, %v; want %d, nil", got, err, pushRecordSize)
	}

	expandedPayloadLength := int(pushRecordSize) - pushRecordOverhead + 1
	if got, err := recordSizeForPayload(expandedPayloadLength); err != nil || got != uint32(expandedPayloadLength+pushRecordOverhead) {
		t.Fatalf("expanded record = %d, %v; want %d, nil", got, err, expandedPayloadLength+pushRecordOverhead)
	}

	tooLargePayloadLength := int(maxPushRecordSize) - pushRecordOverhead + 1
	if _, err := recordSizeForPayload(tooLargePayloadLength); err == nil {
		t.Fatal("oversized payload error = nil, want rejection")
	}
}

func TestSendToMany(t *testing.T) {
	client := &concurrencyTrackingHTTPClient{}
	sender := newTestSender(t, client)
	subscription := newTestPushSubscription(t, "https://push.example.com/many")
	subscriptions := make([]*runtimestatev1.PushSubscription, maxConcurrentPushRequests*2)
	for i := range subscriptions {
		subscriptions[i] = subscription
	}

	results := sender.SendToMany(context.Background(), subscriptions, &Payload{
		Title: "Test",
		Body:  "Test body",
	})

	if len(results) != pushendpoint.MaxSubscriptionsPerUser {
		t.Fatalf("results = %d, want capped fan-out of %d", len(results), pushendpoint.MaxSubscriptionsPerUser)
	}
	for i, result := range results {
		if result == nil || !result.Success || result.Error != nil {
			t.Fatalf("result[%d] = %+v, want success", i, result)
		}
	}
	if got := int(client.calls.Load()); got != pushendpoint.MaxSubscriptionsPerUser {
		t.Fatalf("provider calls = %d, want %d", got, pushendpoint.MaxSubscriptionsPerUser)
	}
	if got := int(client.maximum.Load()); got > maxConcurrentPushRequests {
		t.Fatalf("maximum concurrent requests = %d, want at most %d", got, maxConcurrentPushRequests)
	} else if got < 2 {
		t.Fatalf("maximum concurrent requests = %d, want concurrent fanout", got)
	}
}

func newTestSender(t *testing.T, client webpush.HTTPClient) *Sender {
	t.Helper()

	privateKey, publicKey, err := webpush.GenerateVAPIDKeys()
	if err != nil {
		t.Fatalf("GenerateVAPIDKeys: %v", err)
	}

	sender := NewSender(config.PushConfig{
		Enabled:         true,
		VAPIDPublicKey:  publicKey,
		VAPIDPrivateKey: privateKey,
		VAPIDSubject:    "mailto:test@example.com",
	}, log.New(nil))
	if sender == nil {
		t.Fatal("expected configured sender")
	}
	sender.httpClient = client
	// Individual sender tests use private TLS fixtures. Production endpoint
	// validation and dial-time destination enforcement are covered separately.
	sender.validateEndpoint = func(string) error { return nil }
	return sender
}

func newTestPushSubscription(t *testing.T, endpoint string) *runtimestatev1.PushSubscription {
	t.Helper()

	_, x, y, err := elliptic.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatalf("GenerateKey: %v", err)
	}

	auth := make([]byte, 16)
	if _, err := rand.Read(auth); err != nil {
		t.Fatalf("Read auth: %v", err)
	}

	return &runtimestatev1.PushSubscription{
		Endpoint: endpoint,
		P256Dh:   base64.RawURLEncoding.EncodeToString(elliptic.Marshal(elliptic.P256(), x, y)),
		Auth:     base64.RawURLEncoding.EncodeToString(auth),
	}
}

func TestOccurrencePayloadCleanupIdentity(t *testing.T) {
	occurrence := notificationOccurrenceForTest("occurrence", "recipient", "actor", "room", "event", "", notificationTestSignalDirectMessage)
	payload := BuildPayloadFromOccurrenceForSubscription(occurrence, "", "https://chat.example.com/", nil, nil)
	if payload.ServerOrigin != "https://chat.example.com" || payload.RecipientID != "recipient" {
		t.Fatal("payload must identify the source server and recipient")
	}
	encoded, err := json.Marshal(payload)
	if err != nil {
		t.Fatal(err)
	}
	var decoded struct {
		ServerOrigin string `json:"serverOrigin"`
		RecipientID  string `json:"recipientId"`
		Notification struct {
			Data struct {
				ServerOrigin string `json:"serverOrigin"`
				RecipientID  string `json:"recipientId"`
			} `json:"data"`
		} `json:"notification"`
	}
	if err := json.Unmarshal(encoded, &decoded); err != nil {
		t.Fatal(err)
	}
	if decoded.ServerOrigin != payload.ServerOrigin || decoded.Notification.Data.ServerOrigin != payload.ServerOrigin ||
		decoded.RecipientID != payload.RecipientID || decoded.Notification.Data.RecipientID != payload.RecipientID {
		t.Fatal("legacy and declarative payloads must carry identical cleanup identity")
	}
}

func TestRoomInvitationPayloadUsesRoomOnlyURL(t *testing.T) {
	occurrence := &notificationv1.NotificationOccurrence{
		Id: "notification", RecipientId: "recipient",
		Signal:         &notificationv1.NotificationSignal{Kind: &notificationv1.NotificationSignal_RoomInvitationReceived{RoomInvitationReceived: &notificationv1.RoomInvitationReceived{RoomId: "private-room", InvitationId: "invitation"}}},
		AttentionLevel: notificationv1.NotificationAttentionLevel_NOTIFICATION_ATTENTION_LEVEL_IMPORTANT,
	}
	payload := BuildPayloadFromOccurrenceForSubscription(occurrence, "Alice", "https://chat.example", nil, &PayloadContext{RoomName: "private"})
	if payload.URL != "https://chat.example/chat/-/private-room" {
		t.Fatalf("URL = %q", payload.URL)
	}
	if payload.Title != "Alice invited you to #private" {
		t.Fatalf("title = %q", payload.Title)
	}
	if payload.Tag != "invitation-invitation" {
		t.Fatalf("tag = %q", payload.Tag)
	}
}

func TestIncomingCallPayloadOpensRoom(t *testing.T) {
	occurrence := &notificationv1.NotificationOccurrence{Signal: &notificationv1.NotificationSignal{Kind: &notificationv1.NotificationSignal_IncomingCall{IncomingCall: &notificationv1.IncomingCall{RoomId: "room", CallId: "first"}}}}
	payload := BuildPayloadFromOccurrenceForSubscription(occurrence, "Alice", "https://chat.example", nil, nil)
	if payload.URL != "https://chat.example/chat/-/room" || payload.Tag != "call-first" || payload.Title != "Incoming call" {
		t.Fatalf("unexpected call push: %+v", payload)
	}
}
