package cmd

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"sync"
	"testing"
	"time"

	notificationv1 "github.com/chattocorp/chatto/cli/internal/pb/chatto/core/notification/v1"
	runtimestatev1 "github.com/chattocorp/chatto/cli/internal/pb/chatto/core/runtime_state/v1"
	"github.com/chattocorp/chatto/cli/internal/readmodel"

	"github.com/charmbracelet/log"
	"google.golang.org/protobuf/types/known/fieldmaskpb"

	"github.com/chattocorp/chatto/cli/internal/config"
	"github.com/chattocorp/chatto/cli/internal/core"
	evtv1 "github.com/chattocorp/chatto/cli/internal/pb/chatto/core/evt/v1"
	"github.com/chattocorp/chatto/cli/internal/push"
	"github.com/chattocorp/chatto/cli/internal/testutil"
	"github.com/nats-io/nats.go"
	"github.com/stretchr/testify/require"
)

func TestLogPushTestDelivery(t *testing.T) {
	const endpoint = "https://example.test/private-subscription"
	for _, tc := range []struct {
		outcome string
		result  push.SendResult
	}{
		{"accepted", push.SendResult{Success: true, HTTPStatus: 201}},
		{"provider_rejected", push.SendResult{HTTPStatus: 403}},
		{"subscription_gone", push.SendResult{Gone: true, HTTPStatus: 410}},
		{"timeout", push.SendResult{Error: context.DeadlineExceeded}},
		{"canceled", push.SendResult{Error: context.Canceled}},
		{"request_failed", push.SendResult{Error: errors.New("private-subscription")}},
	} {
		t.Run(tc.outcome, func(t *testing.T) {
			var buf bytes.Buffer
			logger := log.New(&buf)
			logger.SetFormatter(log.JSONFormatter)
			tc.result.Endpoint = endpoint
			logPushTestDelivery(logger, 2, &tc.result)
			var fields map[string]any
			if err := json.Unmarshal(buf.Bytes(), &fields); err != nil {
				t.Fatal(err)
			}
			if fields["outcome"] != tc.outcome || fields["subscription_count"] != float64(2) || fields["endpoint_hash"] != push.EndpointLogID(endpoint) {
				t.Fatalf("unexpected delivery log: %v", fields)
			}
			status, hasStatus := fields["http_status"]
			if hasStatus != (tc.result.HTTPStatus != 0) || hasStatus && status != float64(tc.result.HTTPStatus) {
				t.Fatalf("unexpected HTTP status: %v", fields)
			}
			if bytes.Contains(buf.Bytes(), []byte("private-subscription")) {
				t.Fatal("log disclosed subscription data")
			}
		})
	}
}

type recordingNotificationPushSender struct {
	mu        sync.Mutex
	calls     int
	inputs    [][]*runtimestatev1.PushSubscription
	payload   []*push.Payload
	deadlines []time.Time
	results   func([]*runtimestatev1.PushSubscription) []*push.SendResult
}

func TestNotificationPushCustomDomain(t *testing.T) {
	chattoCore, ctx, recipient, _, occurrence := notificationPushFixture(t, 1)
	if _, err := chattoCore.SavePushSubscriptionForClientWithCleanupToken(ctx, recipient.Id,
		"https://push.example.test/custom", "key", "auth", "browser", "custom.example.test", "custom-domain-test-cleanup-token-1234"); err != nil {
		t.Fatal(err)
	}
	sender := &recordingNotificationPushSender{results: func(subscriptions []*runtimestatev1.PushSubscription) []*push.SendResult {
		return []*push.SendResult{{Endpoint: subscriptions[0].GetEndpoint(), Success: true}}
	}}
	handler := notificationAlertHandler(chattoCore, config.ChattoConfig{
		Webserver: config.WebserverConfig{
			URL:            "https://official.example.test",
			AllowedOrigins: []string{"https://custom.example.test", "*"},
		},
	}, sender, log.New(io.Discard))
	if err := handler(ctx, occurrence); err != nil {
		t.Fatal(err)
	}
	if len(sender.payload) != 1 {
		t.Fatalf("payload count = %d, want 1", len(sender.payload))
	}
	want := "https://custom.example.test/chat/-/" + occurrence.GetSignal().GetDirectMessageReceived().GetMessage().GetRoomId()
	if sender.payload[0].URL != want {
		t.Fatalf("URL = %q, want %q", sender.payload[0].URL, want)
	}
}

func TestNotificationAlertHandlerUsesRecipientTimePreferences(t *testing.T) {
	chattoCore, ctx, recipient, actor, occurrence := notificationPushFixture(t, 1)
	message := occurrence.GetSignal().GetDirectMessageReceived().GetMessage()
	if err := chattoCore.EditMessage(ctx, actor.Id, core.KindDM, message.GetRoomId(), message.GetEventId(),
		"Winter: <t:1767268800:F>. Summer: <t:1782907200:F>."); err != nil {
		t.Fatal(err)
	}
	if _, err := chattoCore.UpdateUserSettings(ctx, actor.Id, core.UserSettingsInput{
		Timezone:   new("America/New_York"),
		TimeFormat: evtv1.TimeFormat_TIME_FORMAT_12H.Enum(),
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := chattoCore.SavePushSubscription(ctx, recipient.Id, "https://push.example.test/timezone", "key", "auth", "browser"); err != nil {
		t.Fatal(err)
	}

	const utcPreview = "Winter: 2026-01-01 12:00 UTC. Summer: 2026-07-01 12:00 UTC."
	for _, tt := range []struct {
		name     string
		settings core.UserSettingsInput
		want     string
	}{
		{name: "unset", want: utcPreview},
		{
			name:     "private zone with 12-hour time",
			settings: core.UserSettingsInput{Timezone: new("Europe/Berlin"), TimeFormat: evtv1.TimeFormat_TIME_FORMAT_12H.Enum()},
			want:     "Winter: 2026-01-01 1:00 PM UTC+01:00. Summer: 2026-07-01 2:00 PM UTC+02:00.",
		},
		{
			name:     "same zone with 24-hour time",
			settings: core.UserSettingsInput{TimeFormat: evtv1.TimeFormat_TIME_FORMAT_24H.Enum()},
			want:     "Winter: 2026-01-01 13:00 UTC+01:00. Summer: 2026-07-01 14:00 UTC+02:00.",
		},
		{
			name:     "browser default zone with 12-hour time",
			settings: core.UserSettingsInput{Timezone: new(""), TimeFormat: evtv1.TimeFormat_TIME_FORMAT_12H.Enum()},
			want:     "Winter: 2026-01-01 12:00 PM UTC. Summer: 2026-07-01 12:00 PM UTC.",
		},
		{
			name:     "server-local zone falls back to UTC",
			settings: core.UserSettingsInput{Timezone: new("Local"), TimeFormat: evtv1.TimeFormat_TIME_FORMAT_24H.Enum()},
			want:     utcPreview,
		},
	} {
		t.Run(tt.name, func(t *testing.T) {
			if tt.settings.Timezone != nil || tt.settings.TimeFormat != nil {
				if _, err := chattoCore.UpdateUserSettings(ctx, recipient.Id, tt.settings); err != nil {
					t.Fatal(err)
				}
			}
			sender := &recordingNotificationPushSender{results: func(subscriptions []*runtimestatev1.PushSubscription) []*push.SendResult {
				return []*push.SendResult{{Endpoint: subscriptions[0].GetEndpoint(), Success: true}}
			}}
			if err := notificationAlertHandler(chattoCore, config.ChattoConfig{}, sender, log.New(io.Discard))(ctx, occurrence); err != nil {
				t.Fatal(err)
			}
			if len(sender.payload) != 1 {
				t.Fatalf("payload count = %d, want 1", len(sender.payload))
			}
			if got := sender.payload[0].Body; got != tt.want {
				t.Errorf("body = %q, want %q", got, tt.want)
			}
		})
	}
}

func (s *recordingNotificationPushSender) SendToMany(ctx context.Context, subscriptions []*runtimestatev1.PushSubscription, payload *push.Payload) []*push.SendResult {
	return s.SendToManyMapped(ctx, subscriptions, func(*runtimestatev1.PushSubscription) *push.Payload {
		return payload
	})
}

func (s *recordingNotificationPushSender) SendToManyMapped(
	ctx context.Context,
	subscriptions []*runtimestatev1.PushSubscription,
	payloadFor func(*runtimestatev1.PushSubscription) *push.Payload,
) []*push.SendResult {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.calls++
	s.inputs = append(s.inputs, subscriptions)
	if len(subscriptions) > 0 {
		copyPayload := *payloadFor(subscriptions[0])
		s.payload = append(s.payload, &copyPayload)
	}
	deadline, _ := ctx.Deadline()
	s.deadlines = append(s.deadlines, deadline)
	return s.results(subscriptions)
}

func startPushReplica(t *testing.T, ctx context.Context, nc *nats.Conn) *core.ChattoCore {
	t.Helper()
	chattoCore, err := core.NewChattoCore(ctx, nc, config.CoreConfig{
		SecretKey: "notification-push-handler-test-secret",
		Assets:    config.AssetsConfig{SigningSecret: "notification-push-handler-test-assets"},
	})
	if err != nil {
		t.Fatalf("NewChattoCore: %v", err)
	}
	// Keep alert occurrences pending so these tests can exercise the production
	// provider handler directly. The durable worker retries ordinary transport
	// failures without resolving the occurrence.
	chattoCore.SetNotificationAlertHandler(func(context.Context, *notificationv1.NotificationOccurrence) error {
		return errors.New("hold notification alert for direct handler test")
	})
	testutil.StartService(t, "push replica", chattoCore.Run, chattoCore.WaitForBoot)
	return chattoCore
}

func notificationPushFixture(t *testing.T, messageCount int) (*core.ChattoCore, context.Context, *readmodel.User, *readmodel.User, *notificationv1.NotificationOccurrence) {
	t.Helper()
	_, nc := testutil.StartNATS(t)
	return pushFixtureOn(t, nc, messageCount)
}

func pushFixtureOn(t *testing.T, nc *nats.Conn, messageCount int) (*core.ChattoCore, context.Context, *readmodel.User, *readmodel.User, *notificationv1.NotificationOccurrence) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	t.Cleanup(cancel)
	chattoCore := startPushReplica(t, ctx, nc)
	alice, err := chattoCore.CreateUser(ctx, core.SystemActorID, "push-handler-alice", "Alice", "password")
	if err != nil {
		t.Fatalf("CreateUser alice: %v", err)
	}
	bob, err := chattoCore.CreateUser(ctx, core.SystemActorID, "push-handler-bob", "Bob", "password")
	if err != nil {
		t.Fatalf("CreateUser bob: %v", err)
	}
	room, _, err := chattoCore.FindOrCreateDM(ctx, alice.Id, []string{bob.Id})
	if err != nil {
		t.Fatalf("FindOrCreateDM: %v", err)
	}
	var latest *evtv1.Event
	for index := range messageCount {
		latest, err = chattoCore.PostMessage(ctx, core.KindDM, room.Id, bob.Id, "push handler message", nil, "", "", nil, false)
		if err != nil {
			t.Fatalf("PostMessage %d: %v", index, err)
		}
	}
	if err := testutil.WaitForNotificationWorker(ctx, nc); err != nil {
		t.Fatalf("wait for the notification worker: %v", err)
	}
	occurrences, err := chattoCore.NotificationOccurrences().List(ctx, alice.Id)
	if err != nil {
		t.Fatalf("List occurrences: %v", err)
	}
	for _, occurrence := range occurrences {
		if occurrence.GetSourceEventId() == latest.GetId() {
			return chattoCore, ctx, alice, bob, occurrence
		}
	}
	t.Fatalf("occurrence for %s was not materialized", latest.GetId())
	return nil, nil, nil, nil, nil
}

func TestNotificationAlertHandlerCompletesWhenAnyCurrentDeviceAccepts(t *testing.T) {
	chattoCore, ctx, alice, _, occurrence := notificationPushFixture(t, 2)
	endpoints := []string{
		"https://push.example.test/gone",
		"https://push.example.test/accepted",
		"https://push.example.test/failed",
	}
	for _, endpoint := range endpoints {
		if _, err := chattoCore.SavePushSubscription(ctx, alice.Id, endpoint, "key", "auth", "browser"); err != nil {
			t.Fatalf("SavePushSubscription %s: %v", endpoint, err)
		}
	}
	sender := &recordingNotificationPushSender{results: func(subscriptions []*runtimestatev1.PushSubscription) []*push.SendResult {
		results := make([]*push.SendResult, 0, len(subscriptions))
		for _, subscription := range subscriptions {
			if subscription.GetEndpoint() == endpoints[0] {
				results = append(results, &push.SendResult{Endpoint: subscription.GetEndpoint(), Gone: true})
			} else if subscription.GetEndpoint() == endpoints[1] {
				results = append(results, &push.SendResult{Endpoint: subscription.GetEndpoint(), Success: true})
			} else {
				results = append(results, &push.SendResult{Endpoint: subscription.GetEndpoint(), Error: errors.New("provider unavailable")})
			}
		}
		return results
	}}
	handler := notificationAlertHandler(chattoCore, config.ChattoConfig{
		Webserver: config.WebserverConfig{URL: "https://chat.example.test"},
	}, sender, log.New(io.Discard))

	if err := handler(ctx, occurrence); err != nil {
		t.Fatalf("notification alert handler: %v", err)
	}
	if sender.calls != 1 || len(sender.payload) != 1 {
		t.Fatalf("sender calls/payload = (%d, %+v), want one call with one payload", sender.calls, sender.payload)
	}
	if deadline := sender.payload[0].DeliveryDeadline; deadline.IsZero() || deadline.After(time.Now().Add(2*time.Minute)) {
		t.Fatalf("notification provider deadline = %v, want remaining immutable alert lifetime", deadline)
	}
	wantDeadline := core.NotificationAlertDeadline(occurrence)
	if parentDeadline, ok := ctx.Deadline(); ok && parentDeadline.Before(wantDeadline) {
		wantDeadline = parentDeadline
	}
	if len(sender.deadlines) != 1 || sender.deadlines[0].IsZero() || !sender.deadlines[0].Equal(wantDeadline) {
		t.Fatalf("notification provider context deadline = %v, want %v", sender.deadlines, wantDeadline)
	}
	remaining, err := chattoCore.GetUserPushSubscriptions(ctx, alice.Id)
	if err != nil {
		t.Fatalf("GetUserPushSubscriptions: %v", err)
	}
	if len(remaining) != 2 {
		t.Fatalf("remaining subscriptions = %+v, want accepted and transiently failed endpoints", remaining)
	}
	for _, subscription := range remaining {
		if subscription.GetEndpoint() == endpoints[0] {
			t.Fatalf("gone subscription remains: %+v", remaining)
		}
	}
}

func TestNotificationAlertHandlerRevalidatesDNDAndReadState(t *testing.T) {
	t.Run("do not disturb", func(t *testing.T) {
		chattoCore, ctx, alice, _, occurrence := notificationPushFixture(t, 1)
		if _, err := chattoCore.SavePushSubscription(ctx, alice.Id, "https://push.example.test/dnd", "key", "auth", "browser"); err != nil {
			t.Fatalf("SavePushSubscription: %v", err)
		}
		if err := chattoCore.SetPresence(ctx, alice.Id, core.PresenceStatusDoNotDisturb); err != nil {
			t.Fatalf("SetPresence: %v", err)
		}
		sender := &recordingNotificationPushSender{results: func([]*runtimestatev1.PushSubscription) []*push.SendResult {
			t.Fatal("DND handler contacted provider")
			return nil
		}}
		err := notificationAlertHandler(chattoCore, config.ChattoConfig{}, sender, log.New(io.Discard))(ctx, occurrence)
		if !errors.Is(err, core.ErrNotificationAlertSuppressed) || sender.calls != 0 {
			t.Fatalf("DND handler = (%v, %d calls), want suppressed without provider", err, sender.calls)
		}
	})

	t.Run("read before final delivery", func(t *testing.T) {
		chattoCore, ctx, alice, _, occurrence := notificationPushFixture(t, 1)
		if _, err := chattoCore.SavePushSubscription(ctx, alice.Id, "https://push.example.test/read", "key", "auth", "browser"); err != nil {
			t.Fatalf("SavePushSubscription: %v", err)
		}
		if _, err := chattoCore.NotificationOccurrences().MarkRead(ctx, alice.Id, occurrence.GetId()); err != nil {
			t.Fatalf("MarkRead: %v", err)
		}
		sender := &recordingNotificationPushSender{results: func([]*runtimestatev1.PushSubscription) []*push.SendResult {
			t.Fatal("read occurrence contacted provider")
			return nil
		}}
		err := notificationAlertHandler(chattoCore, config.ChattoConfig{}, sender, log.New(io.Discard))(ctx, occurrence)
		if !errors.Is(err, core.ErrNotificationAlertSuppressed) {
			t.Fatalf("read handler = %v, want suppressed", err)
		}
		if sender.calls != 0 {
			t.Fatalf("read handler provider calls = %d, want zero", sender.calls)
		}
	})

	t.Run("policy downgraded before final delivery", func(t *testing.T) {
		chattoCore, ctx, alice, _, occurrence := notificationPushFixture(t, 1)
		if _, err := chattoCore.SavePushSubscription(ctx, alice.Id, "https://push.example.test/policy", "key", "auth", "browser"); err != nil {
			t.Fatalf("SavePushSubscription: %v", err)
		}
		if _, err := chattoCore.NotificationPolicy().UpdateNotificationPolicy(
			ctx,
			alice.Id,
			"",
			&evtv1.NotificationDeliveryModes{DirectMessages: evtv1.NotificationDeliveryMode_NOTIFICATION_DELIVERY_MODE_IN_APP_NOTIFICATION.Enum()},
			&fieldmaskpb.FieldMask{Paths: []string{"direct_messages"}},
		); err != nil {
			t.Fatalf("UpdateNotificationPolicy: %v", err)
		}
		sender := &recordingNotificationPushSender{results: func([]*runtimestatev1.PushSubscription) []*push.SendResult {
			t.Fatal("policy-downgraded occurrence contacted provider")
			return nil
		}}
		err := notificationAlertHandler(chattoCore, config.ChattoConfig{}, sender, log.New(io.Discard))(ctx, occurrence)
		if !errors.Is(err, core.ErrNotificationAlertSuppressed) || sender.calls != 0 {
			t.Fatalf("policy-downgraded handler = (%v, %d calls), want suppressed without provider", err, sender.calls)
		}
	})
}

func TestNotificationAlertHandlerRejectsTransferredEndpoint(t *testing.T) {
	chattoCore, ctx, alice, bob, occurrence := notificationPushFixture(t, 1)
	endpoint := "https://push.example.test/transferred"
	if _, err := chattoCore.SavePushSubscription(ctx, alice.Id, endpoint, "alice-key", "alice-auth", "browser"); err != nil {
		t.Fatalf("SavePushSubscription alice: %v", err)
	}
	if _, err := chattoCore.SavePushSubscription(ctx, bob.Id, endpoint, "bob-key", "bob-auth", "browser"); err != nil {
		t.Fatalf("SavePushSubscription bob: %v", err)
	}
	sender := &recordingNotificationPushSender{results: func([]*runtimestatev1.PushSubscription) []*push.SendResult {
		t.Fatal("transferred endpoint contacted provider")
		return nil
	}}
	err := notificationAlertHandler(chattoCore, config.ChattoConfig{}, sender, log.New(io.Discard))(ctx, occurrence)
	if !errors.Is(err, core.ErrNotificationAlertSuppressed) || sender.calls != 0 {
		t.Fatalf("transferred handler = (%v, %d calls), want suppressed without provider", err, sender.calls)
	}
}

func TestNotificationAlertAuthorizationRejection(t *testing.T) {
	c, ctx, user, _, alert := notificationPushFixture(t, 2)
	const endpoint = "https://push.example.test/device"
	_, err := c.SavePushSubscription(ctx, user.Id, endpoint, "key", "auth", "browser")
	require.NoError(t, err)
	alerts, err := c.NotificationOccurrences().List(ctx, user.Id)
	require.NoError(t, err)
	require.Len(t, alerts, 2)
	status := 401
	rejected := errors.New("authorization rejected")
	sender := &recordingNotificationPushSender{results: func(subs []*runtimestatev1.PushSubscription) []*push.SendResult {
		require.Len(t, subs, 1)
		if status == 201 {
			return []*push.SendResult{{Endpoint: endpoint, Success: true}}
		}
		return []*push.SendResult{{Endpoint: endpoint, HTTPStatus: status, Error: rejected}}
	}}
	logger := log.New(io.Discard)
	handler := notificationAlertHandler(c, config.ChattoConfig{}, sender, logger)
	for _, a := range alerts {
		require.ErrorIs(t, handler(ctx, a), core.ErrNotificationAlertSuppressed)
		records, err := c.GetUserPushSubscriptions(ctx, user.Id)
		require.NoError(t, err)
		require.Len(t, records, 1)
		require.False(t, c.PushAlertRejected(ctx, a, records[0]))
		status = 403
	}
	require.Equal(t, 2, sender.calls)
	require.ErrorIs(t, pushTestHandler(c, config.ChattoConfig{}, sender, logger)(ctx, user.Id), rejected)
	status = 201
	require.NoError(t, handler(ctx, alert))
}

func TestNotificationAlertMixedFailureAcrossReplicas(t *testing.T) {
	ns, nc := testutil.StartNATS(t)
	c, ctx, user, _, alert := pushFixtureOn(t, nc, 2)
	const rejected = "https://push.example.test/rejected"
	const transient = "https://push.example.test/transient"
	save := func(endpoint string) {
		_, err := c.SavePushSubscription(ctx, user.Id, endpoint, "key", "auth", "browser")
		require.NoError(t, err)
	}
	save(rejected)
	save(transient)
	failure := errors.New("temporary failure")
	status := 503
	sender := &recordingNotificationPushSender{results: func(subs []*runtimestatev1.PushSubscription) []*push.SendResult {
		var results []*push.SendResult
		for _, sub := range subs {
			result := &push.SendResult{Endpoint: sub.GetEndpoint(), HTTPStatus: status, Error: failure}
			if sub.GetEndpoint() == rejected {
				result.HTTPStatus = 403
				result.Error = errors.New("rejected")
			} else if status == 201 {
				result.Success = true
				result.Error = nil
			}
			results = append(results, result)
		}
		return results
	}}
	logger := log.New(io.Discard)
	require.ErrorIs(t, notificationAlertHandler(c, config.ChattoConfig{}, sender, logger)(ctx, alert), failure)
	require.Len(t, sender.inputs[0], 2)
	conn, err := nats.Connect(nats.DefaultURL, nats.InProcessServer(ns))
	require.NoError(t, err)
	t.Cleanup(conn.Close)
	replica := startPushReplica(t, ctx, conn)
	retry := notificationAlertHandler(replica, config.ChattoConfig{}, sender, logger)
	for _, status = range []int{429, 0, 400} {
		require.ErrorIs(t, retry(ctx, alert), failure)
		inputs := sender.inputs[sender.calls-1]
		require.Len(t, inputs, 1)
		require.Equal(t, transient, inputs[0].GetEndpoint())
	}
	status = 201
	require.NoError(t, pushTestHandler(replica, config.ChattoConfig{}, sender, logger)(ctx, user.Id))
	require.Len(t, sender.inputs[sender.calls-1], 2)
	alerts, err := replica.NotificationOccurrences().List(ctx, user.Id)
	require.NoError(t, err)
	require.Len(t, alerts, 2)
	for _, other := range alerts {
		if other.GetId() != alert.GetId() {
			require.NoError(t, retry(ctx, other))
			require.Len(t, sender.inputs[sender.calls-1], 2)
		}
	}
	save(rejected)
	require.NoError(t, retry(ctx, alert))
	require.Len(t, sender.inputs[sender.calls-1], 2)
	records, err := c.GetUserPushSubscriptions(ctx, user.Id)
	require.NoError(t, err)
	require.Len(t, records, 2)
	for _, record := range records {
		require.False(t, c.PushAlertRejected(ctx, alert, record))
	}
}

func TestNotificationGoneResponseKeepsNewSave(t *testing.T) {
	c, ctx, user, _, alert := notificationPushFixture(t, 1)
	const endpoint = "https://push.example.test/refreshed"
	save := func() {
		_, err := c.SavePushSubscription(ctx, user.Id, endpoint, "key", "auth", "browser")
		require.NoError(t, err)
	}
	save()
	gone := errors.New("gone")
	sender := &recordingNotificationPushSender{results: func(subs []*runtimestatev1.PushSubscription) []*push.SendResult {
		save()
		return []*push.SendResult{{Endpoint: endpoint, HTTPStatus: 410, Gone: true, Error: gone}}
	}}
	logger := log.New(io.Discard)
	require.ErrorIs(t, notificationAlertHandler(c, config.ChattoConfig{}, sender, logger)(ctx, alert), core.ErrNotificationAlertSuppressed)
	require.ErrorIs(t, pushTestHandler(c, config.ChattoConfig{}, sender, logger)(ctx, user.Id), gone)
	records, err := c.GetUserPushSubscriptions(ctx, user.Id)
	require.NoError(t, err)
	require.Len(t, records, 1)
	require.Equal(t, 2, sender.calls)
}
