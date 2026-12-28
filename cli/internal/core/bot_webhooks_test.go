package core

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/chattocorp/chatto/cli/internal/config"
	"github.com/chattocorp/chatto/cli/internal/evtstream"
	"github.com/chattocorp/chatto/cli/internal/natsresources"
	evtv1 "github.com/chattocorp/chatto/cli/internal/pb/chatto/core/evt/v1"
	logv1 "github.com/chattocorp/chatto/cli/internal/pb/chatto/core/log/v1"
	"github.com/chattocorp/chatto/cli/internal/testutil"
	"github.com/chattocorp/chatto/pkg/events"
	jobqueue "github.com/chattocorp/chatto/pkg/jobs"
	"github.com/nats-io/nats.go/jetstream"
	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/proto"
)

func webhookTestBot(t *testing.T, c *ChattoCore) (string, string, string) {
	t.Helper()
	ctx := testContext(t)
	owner, err := c.CreateUser(ctx, SystemActorID, "webhook-owner", "Owner", "password123")
	require.NoError(t, err)
	allowBotCreation(t, ctx, c, owner.GetId())
	bot, err := c.CreateBot(ctx, owner.GetId(), "outbound_bot", "Outbound")
	require.NoError(t, err)
	require.NoError(t, c.SetUserPermissionState(ctx, owner.GetId(), bot.User.GetId(), PermissionTargetScope{Kind: MatrixScopeDM}, PermMessageRead, PermissionStateAllow))
	room, _, err := c.FindOrCreateDM(ctx, owner.GetId(), []string{bot.User.GetId()})
	require.NoError(t, err)
	return owner.GetId(), bot.User.GetId(), room.GetId()
}

// waitForBotOnReplica waits until replica knows the bot. A webhook command
// checks the manager before it waits for its projections, so a replica that
// lags behind the bot creation correctly returns ErrNotFound.
func waitForBotOnReplica(t *testing.T, replica *ChattoCore, bot string) {
	t.Helper()
	require.NoError(t, replica.userModel.waitForUsersCurrent(testContext(t), "bot on replica", evtstream.UserAggregate(bot).AllEventsFilter()))
}

func waitWebhookOutcome(t *testing.T, c *ChattoCore, owner, bot, status string) *logv1.Entry {
	t.Helper()
	var result *BotOutboundWebhook
	require.Eventually(t, func() bool {
		ctx, cancel := context.WithTimeout(context.Background(), time.Second)
		defer cancel()
		var err error
		result, err = getOnlyWebhook(ctx, c, owner, bot)
		return err == nil && result != nil && result.Latest != nil && result.Latest.GetBotWebhookDeliveryFailed() != nil && status == "failed"
	}, 5*time.Second, 10*time.Millisecond)
	return result.Latest
}

// waitWebhookDeliveriesDrained waits for source handoff and all durable delivery work.
func waitWebhookDeliveriesDrained(t *testing.T, c *ChattoCore, replicas ...*ChattoCore) {
	t.Helper()
	ctx := testContext(t)
	// The server updates pending counts asynchronously after a publish, so an
	// empty consumer alone does not prove handoff. Wait for the acknowledgement
	// floor to reach the latest posted message.
	target, err := c.EventPublisher.LastSubjectSeq(ctx, evtstream.RoomEventTypeFilter(evtstream.EventMessagePosted))
	require.NoError(t, err)
	require.Eventually(t, func() bool {
		source, err := c.botWebhooks.sourceConsumer.Info(ctx)
		if err != nil || source.AckFloor.Stream < target || source.NumPending != 0 || source.NumAckPending != 0 {
			return false
		}
		// The job view applies a fact after JOBS stores it. Thus the view
		// can lack a job that the source has just handed off, and a view
		// without unfinished jobs does not prove that the work is done. Read
		// the facts from the stream first.
		finished, unfinished, err := webhookJobFacts(ctx, c)
		if err != nil || unfinished {
			return false
		}
		jobs, _, err := c.jobs.List(ctx, jobqueue.ListOptions{Limit: 200})
		if err != nil {
			return false
		}
		listed := make(map[string]bool, len(jobs))
		for _, job := range jobs {
			if job.Type != jobTypeWebhook {
				continue
			}
			if job.Status == jobqueue.Queued || job.Status == jobqueue.Running {
				return false
			}
			listed[job.ID] = true
		}
		// Callers read job results from the view, so it must have each
		// finished job.
		for id := range finished {
			if !listed[id] {
				return false
			}
		}
		return true
	}, 5*time.Second, 10*time.Millisecond)
}

// webhookJobFacts reads the facts of the webhook jobs from the JOBS stream. It
// returns the IDs of the jobs with a final fact, and whether a job has a fact
// that is not final. A finished job keeps only its final fact, because the
// queue removes the earlier facts.
func webhookJobFacts(ctx context.Context, c *ChattoCore) (finished map[string]bool, unfinished bool, err error) {
	// Use a private handle: a refresh of the shared stream handle is a data
	// race with the readers of its cached information.
	stream, err := c.js.Stream(ctx, natsresources.Jobs)
	if err != nil {
		return nil, false, err
	}
	info, err := stream.Info(ctx, jetstream.WithSubjectFilter(jobSubjectPrefix+"."+jobTypeWebhook+".>"))
	if err != nil {
		return nil, false, err
	}
	finished = make(map[string]bool)
	for subject := range info.State.Subjects {
		// Subject: jobs.webhook.{jobId}.{fact}.
		parts := strings.Split(subject, ".")
		if len(parts) != 4 {
			return nil, false, fmt.Errorf("unexpected job subject %q", subject)
		}
		switch parts[3] {
		case "succeeded", "failed":
			finished[parts[2]] = true
		case "deleted":
		default:
			unfinished = true
		}
	}
	return finished, unfinished, nil
}
func requireNoWebhookOutcomes(t *testing.T, c *ChattoCore) {
	t.Helper()
	facts, _, err := c.EventPublisher.SubjectEvents(testContext(t), "evt.bot_webhook_delivery.>")
	require.NoError(t, err)
	require.Empty(t, facts, "success and skip must not append delivery facts to EVT")
	keys, err := c.storage.runtimeStateKV.Keys(testContext(t))
	if err != nil {
		require.ErrorIs(t, err, jetstream.ErrNoKeysFound)
		return
	}
	for _, key := range keys {
		require.NotContains(t, key, "bot_webhook", "webhooks use job facts in JOBS, not runtime state")
	}
}
func TestBotOutboundWebhookSourceSyncSharesOnlyCapturedPrefix(t *testing.T) {
	c, _ := newTestCore(t)
	startCoreServices(t, c)
	owner, bot, _ := webhookTestBot(t, c)
	ctx := testContext(t)
	// Use a separate handoff model so the running consumer cannot advance it.
	model := newBotWebhookModel(c, c.botWebhooks.projection)
	tail, err := c.EventPublisher.LastSubjectSeq(ctx, evtstream.EventSubjectFilter())
	require.NoError(t, err)
	require.NoError(t, model.syncSourceEndpoints(ctx, tail))
	covered := model.sourceSyncSeq

	cancelled, cancel := context.WithCancel(ctx)
	cancel()
	// Covered messages need no network reads, even with a cancelled context.
	require.NoError(t, model.syncSourceEndpoints(cancelled, tail))

	endpoint, _, err := c.CreateBotOutboundWebhook(ctx, owner, bot, "Later endpoint", "https://example.com/webhook", "", true)
	require.NoError(t, err)
	later, err := c.EventPublisher.LastSubjectSeq(ctx, evtstream.EventSubjectFilter())
	require.NoError(t, err)
	require.Greater(t, later, tail)
	// A newer prefix needs a fresh barrier. Failure must not advance coverage.
	require.Error(t, model.syncSourceEndpoints(cancelled, later))
	require.Equal(t, covered, model.sourceSyncSeq)
	require.NoError(t, model.syncSourceEndpoints(ctx, later))
	require.GreaterOrEqual(t, model.sourceSyncSeq, later)
	require.NotNil(t, model.projection.Projection().get(bot, endpoint.ID))
}

func TestBotOutboundWebhookRetriesAndAcknowledgement(t *testing.T) {
	c, _ := newTestCore(t)
	c.config.BotWebhooks = config.BotWebhooksConfig{MaxAttempts: 3, RetryDelay: config.Duration(50 * time.Millisecond)}
	type receivedRequest struct {
		body    []byte
		headers http.Header
		at      time.Time
	}
	received := make(chan receivedRequest, 4)
	var calls atomic.Int32
	server := newLocalhostServer(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		received <- receivedRequest{body, r.Header.Clone(), time.Now()}
		if calls.Add(1) < 3 {
			w.WriteHeader(503)
		} else {
			w.WriteHeader(204)
		}
	}))
	defer server.Close()
	c.botWebhooks.client = newBotWebhookModel(c, c.botWebhooks.projection).client
	startCoreServices(t, c)
	owner, bot, room := webhookTestBot(t, c)
	ctx := testContext(t)
	metadata, secret, err := c.CreateBotOutboundWebhook(ctx, owner, bot, "Test endpoint", server.URL, "Bearer receiver-secret", true)
	require.NoError(t, err)
	source, err := c.PostMessage(ctx, KindDM, room, owner, "Hello @outbound_bot", nil, "", "", nil, false)
	require.NoError(t, err)
	waitWebhookDeliveriesDrained(t, c)
	require.Equal(t, int32(3), calls.Load())
	var previous time.Time
	id := botWebhookDeliveryID(bot, metadata.ID, source.GetId())
	for i := range 3 {
		request := <-received
		var payload botWebhookPayload
		require.NoError(t, json.Unmarshal(request.body, &payload))
		require.Equal(t, []string{"direct_message", "mention"}, payload.Triggers)
		require.Equal(t, "Hello @outbound_bot", payload.Message.Body)
		require.Equal(t, id, payload.ID)
		require.Equal(t, "Bearer receiver-secret", request.headers.Get("Authorization"))
		mac := hmac.New(sha256.New, []byte(secret))
		mac.Write([]byte(request.headers.Get("Chatto-Webhook-Timestamp") + "."))
		mac.Write(request.body)
		require.Equal(t, "v1="+hex.EncodeToString(mac.Sum(nil)), request.headers.Get("Chatto-Webhook-Signature"))
		if i > 0 {
			require.GreaterOrEqual(t, request.at.Sub(previous), time.Duration(50*(1<<(i-1)))*time.Millisecond)
		}
		previous = request.at
	}
	// A repeated source handoff cannot recreate a completed job.
	data, err := proto.Marshal(source)
	require.NoError(t, err)
	seq, err := c.EventPublisher.LastSubjectSeq(ctx, evtstream.RoomAggregate(room).Subject("message_posted"))
	require.NoError(t, err)
	require.NoError(t, c.botWebhooks.materialize(ctx, events.DurableDelivery{Data: data, StreamSequence: seq}))
	waitWebhookDeliveriesDrained(t, c)
	require.Equal(t, int32(3), calls.Load())
	requireNoWebhookOutcomes(t, c)
	stored := c.botWebhooks.projection.Projection().get(bot, metadata.ID).Configuration
	encoded, err := proto.Marshal(stored)
	require.NoError(t, err)
	require.NotContains(t, string(encoded), server.URL)
	require.NotContains(t, string(encoded), secret)
}
func TestBotOutboundWebhookFailureAndAccessLoss(t *testing.T) {
	for _, test := range []struct {
		name   string
		revoke bool
	}{{"exhaustion", false}, {"revoked", true}} {
		t.Run(test.name, func(t *testing.T) {
			c, _ := newTestCore(t)
			c.config.BotWebhooks = config.BotWebhooksConfig{MaxAttempts: 2, RetryDelay: config.Duration(100 * time.Millisecond)}
			var calls atomic.Int32
			first := make(chan struct{}, 1)
			server := newLocalhostServer(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				calls.Add(1)
				select {
				case first <- struct{}{}:
				default:
				}
				w.WriteHeader(503)
			}))
			defer server.Close()
			c.botWebhooks.client = newBotWebhookModel(c, c.botWebhooks.projection).client
			startCoreServices(t, c)
			owner, bot, room := webhookTestBot(t, c)
			ctx := testContext(t)
			_, _, err := c.CreateBotOutboundWebhook(ctx, owner, bot, "Test endpoint", server.URL, "", true)
			require.NoError(t, err)
			_, err = c.PostMessage(ctx, KindDM, room, owner, "Hello", nil, "", "", nil, false)
			require.NoError(t, err)
			select {
			case <-first:
			case <-ctx.Done():
				t.Fatal("no first attempt")
			}
			if test.revoke {
				require.NoError(t, c.SetUserPermissionState(ctx, owner, bot, PermissionTargetScope{Kind: MatrixScopeDM}, PermMessageRead, PermissionStateNone))
				waitWebhookDeliveriesDrained(t, c)
				requireNoWebhookOutcomes(t, c)
				require.Equal(t, int32(1), calls.Load())
			} else {
				result := waitWebhookOutcome(t, c, owner, bot, "failed").GetBotWebhookDeliveryFailed()
				require.Equal(t, uint32(2), result.GetAttempts())
				require.Equal(t, uint32(503), result.GetHttpStatus())
				waitWebhookDeliveriesDrained(t, c)
				require.Equal(t, int32(2), calls.Load())
			}
		})
	}
}
func TestBotOutboundWebhookManagerBoundary(t *testing.T) {
	c, _ := setupTestCore(t)
	owner, bot, _ := webhookTestBot(t, c)
	ctx := testContext(t)
	stranger, err := c.CreateUser(ctx, SystemActorID, "stranger", "Stranger", "password123")
	require.NoError(t, err)
	_, _, err = c.CreateBotOutboundWebhook(ctx, stranger.GetId(), bot, "Test endpoint", "https://example.com/hook", "", true)
	require.Error(t, err)
	_, _, err = c.CreateBotOutboundWebhook(ctx, owner, bot, "Test endpoint", "http://example.com/hook", "", true)
	require.ErrorIs(t, err, ErrInvalidArgument)
	_, _, err = c.CreateBotOutboundWebhook(ctx, owner, bot, "Test endpoint", "https://example.com/hook", "Bearer x\r\nX-Evil: y", true)
	require.ErrorIs(t, err, ErrInvalidArgument)
	_, _, err = c.CreateBotOutboundWebhook(ctx, owner, bot, "Test endpoint", "https://example.com/hook", "", true)
	require.NoError(t, err)
	_, err = getOnlyWebhook(ctx, c, stranger.GetId(), bot)
	require.Error(t, err)
	_, err = getOnlyWebhook(ctx, c, bot, bot)
	require.Error(t, err)
	saved, err := getOnlyWebhook(ctx, c, owner, bot)
	require.NoError(t, err)
	require.Equal(t, "https://example.com/hook", saved.URL)
	require.NoError(t, c.RevokeBotOutboundWebhook(ctx, owner, bot, saved.ID))
	w, err := getOnlyWebhook(ctx, c, owner, bot)
	require.NoError(t, err)
	require.Nil(t, w)
	require.NoError(t, c.RevokeBotOutboundWebhook(ctx, owner, bot, saved.ID))
}

func TestBotOutboundWebhookExpiryAndRevocation(t *testing.T) {
	for _, mode := range []string{"expiry", "revocation"} {
		t.Run(mode, func(t *testing.T) {
			c, _ := newTestCore(t)
			c.config.BotWebhooks = config.BotWebhooksConfig{MaxAttempts: 5, RetryDelay: config.Duration(time.Second), Expiry: config.Duration(200 * time.Millisecond)}
			if mode == "revocation" {
				c.config.BotWebhooks.Expiry = config.Duration(time.Hour)
				c.config.BotWebhooks.RetryDelay = config.Duration(200 * time.Millisecond)
			}
			var calls atomic.Int32
			server := newLocalhostServer(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { calls.Add(1); w.WriteHeader(503) }))
			defer server.Close()
			c.botWebhooks.client = newBotWebhookModel(c, c.botWebhooks.projection).client
			startCoreServices(t, c)
			owner, bot, room := webhookTestBot(t, c)
			ctx := testContext(t)
			endpoint, _, err := c.CreateBotOutboundWebhook(ctx, owner, bot, "Test endpoint", server.URL, "", true)
			require.NoError(t, err)
			_, err = c.PostMessage(ctx, KindDM, room, owner, "Hello", nil, "", "", nil, false)
			require.NoError(t, err)
			require.Eventually(t, func() bool { return calls.Load() == 1 }, 3*time.Second, 10*time.Millisecond)
			if mode == "revocation" {
				err = c.RevokeBotOutboundWebhook(ctx, owner, bot, endpoint.ID)
				require.NoError(t, err)
			}
			waitWebhookDeliveriesDrained(t, c)
			require.Equal(t, int32(1), calls.Load())
			if mode == "revocation" {
				requireNoWebhookOutcomes(t, c)
				return
			}
			entry, err := c.latestOperationalLog(ctx, botWebhookLogFilter(bot, endpoint.ID))
			require.NoError(t, err)
			require.NotNil(t, entry)
			require.Equal(t, "expired", entry.GetBotWebhookDeliveryFailed().GetReason())
		})
	}
}

func TestBotOutboundWebhookRestartRecoversRetryState(t *testing.T) {
	ns, _ := testutil.StartNATS(t)
	firstNC := newReplicaConn(t, ns)
	c, err := NewChattoCore(testContext(t), firstNC, testCoreConfig())
	require.NoError(t, err)
	c.config.BotWebhooks = config.BotWebhooksConfig{MaxAttempts: 2, RetryDelay: config.Duration(time.Second)}
	var calls atomic.Int32
	server := newLocalhostServer(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { calls.Add(1); w.WriteHeader(503) }))
	defer server.Close()
	c.botWebhooks.client = newBotWebhookModel(c, c.botWebhooks.projection).client
	runCtx, cancel := context.WithCancel(testContext(t))
	defer cancel()
	done := make(chan error, 1)
	go func() { done <- c.Run(runCtx) }()
	require.NoError(t, c.WaitForBoot(testContext(t)))
	owner, bot, room := webhookTestBot(t, c)
	ctx := testContext(t)
	_, _, err = c.CreateBotOutboundWebhook(ctx, owner, bot, "Test endpoint", server.URL, "", true)
	require.NoError(t, err)
	_, err = c.PostMessage(ctx, KindDM, room, owner, "Hello", nil, "", "", nil, false)
	require.NoError(t, err)
	require.Eventually(t, func() bool {
		info, err := c.botWebhooks.sourceConsumer.Info(ctx)
		return err == nil && info.NumPending == 0 && info.NumAckPending == 0 && calls.Load() == 1
	}, 3*time.Second, 10*time.Millisecond)
	// EVT is acknowledged after durable acceptance. A new process recovers the
	// pending retry without repeating source fanout.
	cancel()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("core did not stop")
	}
	// Close the connection of the stopped core, as a process exit does.
	firstNC.Close()
	replica := startReplica(t, ns, c.config)
	waitWebhookDeliveriesDrained(t, replica)
	require.Equal(t, int32(2), calls.Load())
	requireNoWebhookOutcomes(t, replica)
}

func TestBotOutboundWebhookBackoff(t *testing.T) {
	job := &botWebhookDelivery{RetryDelay: 30 * time.Second}
	for i, want := range []time.Duration{30 * time.Second, time.Minute, 2 * time.Minute, 4 * time.Minute, 8 * time.Minute, 16 * time.Minute, 30 * time.Minute, 30 * time.Minute} {
		require.Equal(t, want, jobqueue.Backoff(job.RetryDelay, uint32(i+1)))
	}
}

func TestBotOutboundWebhookRedirectDoesNotForwardSecrets(t *testing.T) {
	c, _ := newTestCore(t)
	c.config.BotWebhooks = config.BotWebhooksConfig{MaxAttempts: 1}
	var forwarded atomic.Int32
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { forwarded.Add(1) }))
	defer target.Close()
	redirect := newLocalhostServer(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, target.URL, http.StatusTemporaryRedirect)
	}))
	defer redirect.Close()
	c.botWebhooks.client = newBotWebhookModel(c, c.botWebhooks.projection).client
	startCoreServices(t, c)
	owner, bot, room := webhookTestBot(t, c)
	ctx := testContext(t)
	_, _, err := c.CreateBotOutboundWebhook(ctx, owner, bot, "Test endpoint", redirect.URL, "Bearer secret", true)
	require.NoError(t, err)
	_, err = c.PostMessage(ctx, KindDM, room, owner, "Hello", nil, "", "", nil, false)
	require.NoError(t, err)
	result := waitWebhookOutcome(t, c, owner, bot, "failed")
	require.Equal(t, uint32(307), result.GetBotWebhookDeliveryFailed().GetHttpStatus())
	require.Zero(t, forwarded.Load())
}

func TestBotOutboundWebhookFanoutAcrossReplicas(t *testing.T) {
	ns, _ := testutil.StartNATS(t)
	c, err := NewChattoCore(testContext(t), newReplicaConn(t, ns), testCoreConfig())
	require.NoError(t, err)
	c.config.BotWebhooks = config.BotWebhooksConfig{MaxAttempts: 2, RetryDelay: config.Duration(10 * time.Millisecond)}
	var good, bad atomic.Int32
	server := newLocalhostServer(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/good" {
			good.Add(1)
			w.WriteHeader(204)
		} else {
			bad.Add(1)
			w.WriteHeader(503)
		}
	}))
	defer server.Close()
	c.botWebhooks.client = newBotWebhookModel(c, c.botWebhooks.projection).client
	startCoreServices(t, c)
	replica := startReplica(t, ns, c.config)
	owner, first, _ := webhookTestBot(t, c)
	ctx := testContext(t)
	allowBotCreation(t, ctx, c, owner)
	second, err := c.CreateBot(ctx, owner, "second_bot", "Second")
	require.NoError(t, err)
	require.NoError(t, c.SetUserPermissionState(ctx, owner, second.User.GetId(), PermissionTargetScope{Kind: MatrixScopeDM}, PermMessageRead, PermissionStateAllow))
	room := createLegacyDMForTest(t, c, ctx, []string{owner, first, second.User.GetId()})
	_, _, err = c.CreateBotOutboundWebhook(ctx, owner, first, "Test endpoint", server.URL+"/good", "", true)
	require.NoError(t, err)
	_, _, err = c.CreateBotOutboundWebhook(ctx, owner, second.User.GetId(), "Test endpoint", server.URL+"/bad", "", true)
	require.NoError(t, err)
	_, err = c.PostMessage(ctx, KindDM, room.GetId(), owner, "Activate both bots", nil, "", "", nil, false)
	require.NoError(t, err)
	waitWebhookDeliveriesDrained(t, c, replica)
	waitWebhookOutcome(t, c, owner, second.User.GetId(), "failed")
	require.Equal(t, int32(1), good.Load())
	require.Equal(t, int32(2), bad.Load())
}

func TestBotOutboundWebhookSourceExpiryRecordsFailure(t *testing.T) {
	c, _ := newTestCore(t)
	c.config.BotWebhooks = config.BotWebhooksConfig{}
	var calls atomic.Int32
	server := newLocalhostServer(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { calls.Add(1) }))
	defer server.Close()
	c.botWebhooks.client = newBotWebhookModel(c, c.botWebhooks.projection).client
	c.botWebhooks.now = func() time.Time { return time.Now().Add(25 * time.Hour) }
	startCoreServices(t, c)
	owner, bot, room := webhookTestBot(t, c)
	ctx := testContext(t)
	_, _, err := c.CreateBotOutboundWebhook(ctx, owner, bot, "Test endpoint", server.URL, "", true)
	require.NoError(t, err)
	_, err = c.PostMessage(ctx, KindDM, room, owner, "Expired before materialization", nil, "", "", nil, false)
	require.NoError(t, err)
	result := waitWebhookOutcome(t, c, owner, bot, "failed").GetBotWebhookDeliveryFailed()
	require.Equal(t, "expired", result.GetReason())
	require.Equal(t, uint32(1), result.GetAttempts())
	require.Zero(t, calls.Load())
}

func TestBotOutboundWebhookDMReadInteractions(t *testing.T) {
	c, _ := newTestCore(t)
	c.config.BotWebhooks = config.BotWebhooksConfig{}
	var calls atomic.Int32
	delivered := make(chan struct{}, 2)
	server := newLocalhostServer(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		w.WriteHeader(http.StatusNoContent)
		delivered <- struct{}{}
	}))
	defer server.Close()
	c.botWebhooks.client = newBotWebhookModel(c, c.botWebhooks.projection).client
	startCoreServices(t, c)
	owner, bot, room := webhookTestBot(t, c)
	ctx := testContext(t)
	scope := PermissionTargetScope{Kind: MatrixScopeDM}
	require.NoError(t, c.SetUserPermissionState(ctx, owner, bot, scope, PermMessageRead, PermissionStateNone))
	require.NoError(t, c.SetUserPermissionState(ctx, owner, bot, scope, PermMessageReadInteractions, PermissionStateAllow))
	broad, err := c.CanReadMessages(ctx, bot, KindDM, room)
	require.NoError(t, err)
	require.False(t, broad)
	_, _, err = c.CreateBotOutboundWebhook(ctx, owner, bot, "Test endpoint", server.URL, "", true)
	require.NoError(t, err)
	message, err := c.PostMessage(ctx, KindDM, room, owner, "Hello without a mention", nil, "", "", nil, false)
	require.NoError(t, err)
	_, err = c.RoomTimelineReads().GetMessage(ctx, bot, room, message.GetId())
	require.NoError(t, err)
	allowed, err := c.CanReadThreadMessages(ctx, bot, KindDM, room, message.GetId())
	require.NoError(t, err)
	require.True(t, allowed)
	allowed, err = c.CanReadMessageEvent(ctx, bot, KindDM, room, message)
	require.NoError(t, err)
	require.True(t, allowed)
	// The jobs view can lag source acknowledgement. Await the HTTP effect.
	select {
	case <-delivered:
	case <-ctx.Done():
		t.Fatal("wait for webhook delivery:", ctx.Err())
	}
	waitWebhookDeliveriesDrained(t, c)
	require.Equal(t, int32(1), calls.Load())

	other, err := c.CreateUser(ctx, SystemActorID, "dm-other", "Other", "password123")
	require.NoError(t, err)
	_, err = c.RoomTimelineReads().GetMessage(ctx, other.GetId(), room, message.GetId())
	require.ErrorIs(t, err, ErrNotRoomMember)
	group := createLegacyDMForTest(t, c, ctx, []string{other.GetId(), owner, bot})
	_, err = c.PostMessage(ctx, KindDM, group.GetId(), other.GetId(), "Group DM without a mention", nil, "", "", nil, false)
	require.NoError(t, err)
	// The jobs view can lag source acknowledgement. Await the HTTP effect.
	select {
	case <-delivered:
	case <-ctx.Done():
		t.Fatal("wait for webhook delivery:", ctx.Err())
	}
	waitWebhookDeliveriesDrained(t, c)
	require.Equal(t, int32(2), calls.Load())

	require.NoError(t, c.AssignAdminRole(ctx, other.GetId()))
	for _, permission := range []Permission{PermMessageRead, PermMessageReadInteractions} {
		require.NoError(t, c.SetUserPermissionState(ctx, other.GetId(), owner, scope, permission, PermissionStateDeny))
	}
	_, err = c.RoomTimelineReads().GetMessage(ctx, bot, room, message.GetId())
	require.ErrorIs(t, err, ErrPermissionDenied)
	for _, permission := range []Permission{PermMessageRead, PermMessageReadInteractions} {
		require.NoError(t, c.SetUserPermissionState(ctx, other.GetId(), owner, scope, permission, PermissionStateNone))
	}
	_, err = c.RoomTimelineReads().GetMessage(ctx, bot, room, message.GetId())
	require.NoError(t, err)

	require.NoError(t, c.SetUserPermissionState(ctx, owner, bot, scope, PermMessageReadInteractions, PermissionStateNone))
	_, err = c.RoomTimelineReads().GetMessage(ctx, bot, room, message.GetId())
	require.ErrorIs(t, err, ErrPermissionDenied)
	_, err = c.PostMessage(ctx, KindDM, room, owner, "No read grant", nil, "", "", nil, false)
	require.NoError(t, err)
	waitWebhookDeliveriesDrained(t, c)
	require.Equal(t, int32(2), calls.Load())
}

func TestBotOutboundWebhookChannelSelection(t *testing.T) {
	c, _ := newTestCore(t)
	c.config.BotWebhooks = config.BotWebhooksConfig{}
	var calls atomic.Int32
	server := newLocalhostServer(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { calls.Add(1); w.WriteHeader(204) }))
	defer server.Close()
	c.botWebhooks.client = newBotWebhookModel(c, c.botWebhooks.projection).client
	startCoreServices(t, c)
	owner, bot, _ := webhookTestBot(t, c)
	ctx := testContext(t)
	room, err := c.CreateRoom(ctx, owner, KindChannel, "", "webhooks", "")
	require.NoError(t, err)
	_, err = c.AddMember(ctx, owner, KindChannel, room.GetId(), bot)
	require.NoError(t, err)
	require.NoError(t, c.SetUserPermissionState(ctx, owner, bot, PermissionTargetScope{Kind: MatrixScopeRoom, ID: room.GetId()}, PermMessageReadInteractions, PermissionStateAllow))
	_, _, err = c.CreateBotOutboundWebhook(ctx, owner, bot, "Test endpoint", server.URL, "", true)
	require.NoError(t, err)
	for _, body := range []string{"Ordinary channel message", "@all broadcast", "Hello @outbound_bot"} {
		_, err = c.PostMessage(ctx, KindChannel, room.GetId(), owner, body, nil, "", "", nil, false)
		require.NoError(t, err)
	}
	_, err = c.PostMessage(ctx, KindChannel, room.GetId(), bot, "Self mention @outbound_bot", nil, "", "", nil, false)
	require.NoError(t, err)
	waitWebhookDeliveriesDrained(t, c)
	consumer, err := c.storage.serverEvtStream.Consumer(ctx, botWebhookSourceConsumer)
	require.NoError(t, err)
	require.Eventually(t, func() bool {
		info, err := consumer.Info(ctx)
		return err == nil && info.NumPending == 0 && info.NumAckPending == 0
	}, 3*time.Second, 10*time.Millisecond)
	require.Equal(t, int32(1), calls.Load())
	requireNoWebhookOutcomes(t, c)
}

func TestBotOutboundWebhookConcurrentCreationReturnsOwnSecret(t *testing.T) {
	c, _ := setupTestCore(t)
	owner, bot, _ := webhookTestBot(t, c)
	ctx := testContext(t)
	type response struct {
		webhook *BotOutboundWebhook
		secret  string
		err     error
	}
	responses := make(chan response, 8)
	for range 8 {
		go func() {
			w, s, err := c.CreateBotOutboundWebhook(ctx, owner, bot, "Test endpoint", "https://example.com/hook", "", false)
			responses <- response{w, s, err}
		}()
	}
	var succeeded []response
	for range 8 {
		r := <-responses
		if errors.Is(r.err, events.ErrConflict) {
			continue
		}
		require.NoError(t, r.err)
		succeeded = append(succeeded, r)
	}
	require.GreaterOrEqual(t, len(succeeded), 2)
	records, _, err := c.EventPublisher.SubjectEvents(ctx, "evt.user."+bot+".bot_outbound_webhook_configured")
	require.NoError(t, err)
	secrets := map[string]string{}
	for _, record := range records {
		creds, err := c.botWebhooks.credentials(ctx, record)
		require.NoError(t, err)
		secrets[record.GetBotOutboundWebhookConfigured().GetWebhookId()] = creds.SigningSecret
	}
	for _, r := range succeeded {
		if secrets[r.webhook.ID] != r.secret {
			t.Fatal("creation paired another configuration with its signing secret")
		}
	}
}

func TestBotOutboundWebhookMembershipLossIsTerminal(t *testing.T) {
	c, _ := newTestCore(t)
	c.config.BotWebhooks = config.BotWebhooksConfig{MaxAttempts: 2, RetryDelay: config.Duration(200 * time.Millisecond)}
	var calls atomic.Int32
	server := newLocalhostServer(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { calls.Add(1); w.WriteHeader(503) }))
	defer server.Close()
	c.botWebhooks.client = newBotWebhookModel(c, c.botWebhooks.projection).client
	startCoreServices(t, c)
	owner, bot, _ := webhookTestBot(t, c)
	ctx := testContext(t)
	room, err := c.CreateRoom(ctx, owner, KindChannel, "", "membership-test", "")
	require.NoError(t, err)
	_, err = c.AddMember(ctx, owner, KindChannel, room.GetId(), bot)
	require.NoError(t, err)
	require.NoError(t, c.SetUserPermissionState(ctx, owner, bot, PermissionTargetScope{Kind: MatrixScopeRoom, ID: room.GetId()}, PermMessageReadInteractions, PermissionStateAllow))
	_, _, err = c.CreateBotOutboundWebhook(ctx, owner, bot, "Test endpoint", server.URL, "", true)
	require.NoError(t, err)
	_, err = c.PostMessage(ctx, KindChannel, room.GetId(), owner, "Hello @outbound_bot", nil, "", "", nil, false)
	require.NoError(t, err)
	require.Eventually(t, func() bool { return calls.Load() == 1 }, time.Second*3, time.Millisecond*10)
	require.NoError(t, c.LeaveRoom(ctx, bot, KindChannel, bot, room.GetId()))
	waitWebhookDeliveriesDrained(t, c)
	requireNoWebhookOutcomes(t, c)
	require.Equal(t, int32(1), calls.Load())
}

// Repeated source handoff persists one immutable job before acknowledgement.
func TestBotOutboundWebhookDurableHandoff(t *testing.T) {
	c, _ := newTestCore(t)
	ctx := testContext(t)
	request := &botWebhookDelivery{DeliveryID: "stable-job", BotUserID: "bot", WebhookID: "endpoint", SourceEventID: "source", MaxAttempts: 3, RetryDelay: time.Second, ExpiresAt: time.Now().Add(time.Hour)}
	require.NoError(t, c.botWebhooks.enqueue(ctx, request))
	require.NoError(t, c.botWebhooks.enqueue(ctx, request))
	// The job has one queued fact; the repeated handoff changed nothing.
	info, err := c.storage.jobsStream.Info(ctx, jetstream.WithSubjectFilter("jobs.webhook.stable-job.>"))
	require.NoError(t, err)
	require.Equal(t, map[string]uint64{"jobs.webhook.stable-job.queued": 1}, info.State.Subjects)
}

func TestBotOutboundWebhookFailureIsIdempotent(t *testing.T) {
	c, _ := setupTestCore(t)
	ctx := testContext(t)
	delivery := &botWebhookDelivery{DeliveryID: "terminal-test", BotUserID: "bot", WebhookID: "endpoint", SourceEventID: "source"}
	require.NoError(t, c.botWebhooks.fail(ctx, delivery, 2, "http_error", 503))
	require.NoError(t, c.botWebhooks.fail(ctx, delivery, 2, "http_error", 503))

	info, err := c.storage.logStream.Info(ctx)
	require.NoError(t, err)
	require.Equal(t, uint64(1), info.State.Msgs)
	facts, _, err := c.EventPublisher.SubjectEvents(ctx, "evt.bot_webhook_delivery.>")
	require.NoError(t, err)
	require.Empty(t, facts)
}

// newLocalhostServer starts a server with a localhost URL. It listens on the
// address that the webhook client dials first. Otherwise, a server of another
// process on the same port of the other loopback address gets the requests.
func newLocalhostServer(t *testing.T, handler http.Handler) *httptest.Server {
	t.Helper()
	addresses, err := net.DefaultResolver.LookupIP(t.Context(), "ip", "localhost")
	require.NoError(t, err)
	var listener net.Listener
	// The client also skips an address that is not available on this host.
	for _, address := range addresses {
		if listener, err = net.Listen("tcp", net.JoinHostPort(address.String(), "0")); err == nil {
			break
		}
	}
	require.NoError(t, err)
	server := httptest.NewUnstartedServer(handler)
	require.NoError(t, server.Listener.Close())
	server.Listener = listener
	server.Start()
	server.URL = fmt.Sprintf("http://localhost:%d", listener.Addr().(*net.TCPAddr).Port)
	return server
}

func TestBotOutboundWebhookPoolBoundsHTTPAndCancelsOnShutdown(t *testing.T) {
	c, _ := newTestCore(t)
	c.config.BotWebhooks = config.BotWebhooksConfig{}
	var calls atomic.Int32
	release := make(chan struct{})
	server := newLocalhostServer(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.Copy(io.Discard, r.Body)
		calls.Add(1)
		select {
		case <-r.Context().Done():
		case <-release:
		}
	}))
	defer server.Close()
	defer close(release)
	c.botWebhooks.client = newBotWebhookModel(c, c.botWebhooks.projection).client
	ctx := testContext(t)
	runCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	done := make(chan error, 1)
	go func() { done <- c.Run(runCtx) }()
	require.NoError(t, c.WaitForBoot(ctx))
	owner, bot, room := webhookTestBot(t, c)
	_, _, err := c.CreateBotOutboundWebhook(ctx, owner, bot, "Test endpoint", server.URL, "", true)
	require.NoError(t, err)
	for range botWebhookConcurrency + 1 {
		_, err = c.PostMessage(ctx, KindDM, room, owner, "Hello", nil, "", "", nil, false)
		require.NoError(t, err)
	}
	// All source events can be acknowledged while HTTP requests remain blocked.
	require.Eventually(t, func() bool {
		info, err := c.botWebhooks.sourceConsumer.Info(ctx)
		return err == nil && info.NumPending == 0 && info.NumAckPending == 0 && calls.Load() == botWebhookConcurrency
	}, 3*time.Second, 10*time.Millisecond)
	require.Len(t, jobsOfType(t, ctx, c, "webhook"), botWebhookConcurrency+1)
	cancel()
	select {
	case <-done:
	case <-time.After(3 * time.Second):
		t.Fatal("active webhook requests prevented shutdown")
	}
	require.Equal(t, int32(botWebhookConcurrency), calls.Load())
	requireNoWebhookOutcomes(t, c)
}

func TestBotWebhookURLPolicy(t *testing.T) {
	for _, raw := range []string{"http://localhost/hook", "http://runling.localhost:55030/hook", "http://RUNLING.LOCALHOST./hook", "https://example.com/hook", "https://localhost/hook"} {
		require.NoError(t, validateBotWebhookURL(raw), raw)
	}
	for _, raw := range []string{"http://127.0.0.1/hook", "http://[::1]/hook", "http://192.168.1.10/hook", "http://localhost.example.com/hook", "http://notlocalhost/hook", "http://.localhost/hook", "http://example.com/hook", "http://user:secret@localhost/hook", "http://localhost/hook#fragment"} {
		require.ErrorIs(t, validateBotWebhookURL(raw), ErrInvalidArgument, raw)
	}
}

// Existing delivery tests use one endpoint; collection tests select IDs explicitly.
func getOnlyWebhook(ctx context.Context, c *ChattoCore, owner, bot string) (*BotOutboundWebhook, error) {
	items, err := c.ListBotOutboundWebhooks(ctx, owner, bot)
	if err != nil {
		return nil, err
	}
	if len(items) == 0 {
		return nil, nil
	}
	if len(items) != 1 {
		return nil, errors.New("expected one webhook")
	}
	return items[0], nil
}

func TestBotOutboundWebhookMultipleEndpointsPreserveCredentials(t *testing.T) {
	c, _ := setupTestCore(t)
	owner, bot, room := webhookTestBot(t, c)
	ctx := testContext(t)
	requests := make(chan string, 10)
	server := newLocalhostServer(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { requests <- r.URL.Path; w.WriteHeader(204) }))
	defer server.Close()
	endpointURL := server.URL
	first, firstSecret, err := c.CreateBotOutboundWebhook(ctx, owner, bot, "First", endpointURL+"/first", "Bearer first", true)
	require.NoError(t, err)
	second, secondSecret, err := c.CreateBotOutboundWebhook(ctx, owner, bot, "Second", endpointURL+"/second", "Bearer second", true)
	require.NoError(t, err)
	require.NotEqual(t, first.ID, second.ID)
	require.NotEqual(t, firstSecret, secondSecret)
	post := func() {
		_, err := c.PostMessage(ctx, KindDM, room, owner, "Hello", nil, "", "", nil, false)
		require.NoError(t, err)
		waitWebhookDeliveriesDrained(t, c)
	}
	post()
	require.Len(t, requests, 2)
	paths := []string{<-requests, <-requests}
	require.ElementsMatch(t, []string{"/first", "/second"}, paths)
	paused := false
	_, err = c.UpdateBotOutboundWebhook(ctx, owner, bot, first.ID, BotOutboundWebhookPatch{Enabled: &paused})
	require.NoError(t, err)
	post()
	require.Len(t, requests, 1)
	require.Equal(t, "/second", <-requests)
	resumed := true
	_, err = c.UpdateBotOutboundWebhook(ctx, owner, bot, first.ID, BotOutboundWebhookPatch{Enabled: &resumed})
	require.NoError(t, err)
	restored := c.botWebhooks.projection.Projection().get(bot, first.ID)
	creds, err := c.botWebhooks.credentials(ctx, restored.Configuration)
	require.NoError(t, err)
	require.Equal(t, firstSecret, creds.SigningSecret)
	require.Equal(t, "Bearer first", creds.Authorization)
	require.Equal(t, first.URL, creds.URL)
	require.NoError(t, c.RevokeBotOutboundWebhook(ctx, owner, bot, second.ID))
	_, err = c.UpdateBotOutboundWebhook(ctx, owner, bot, second.ID, BotOutboundWebhookPatch{Enabled: &resumed})
	require.ErrorIs(t, err, ErrNotFound)
	post()
	require.Len(t, requests, 1)
	require.Equal(t, "/first", <-requests)
}

func TestBotOutboundWebhookPauseResumeCancelsOldRetry(t *testing.T) {
	c, _ := newTestCore(t)
	c.config.BotWebhooks = config.BotWebhooksConfig{MaxAttempts: 3, RetryDelay: config.Duration(500 * time.Millisecond)}
	var calls atomic.Int32
	server := newLocalhostServer(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { calls.Add(1); w.WriteHeader(503) }))
	defer server.Close()
	startCoreServices(t, c)
	owner, bot, room := webhookTestBot(t, c)
	ctx := testContext(t)
	endpoint, _, err := c.CreateBotOutboundWebhook(ctx, owner, bot, "Endpoint", server.URL, "", true)
	require.NoError(t, err)
	_, err = c.PostMessage(ctx, KindDM, room, owner, "Hello", nil, "", "", nil, false)
	require.NoError(t, err)
	require.Eventually(t, func() bool { return calls.Load() == 1 }, 3*time.Second, 5*time.Millisecond)
	enabled := false
	_, err = c.UpdateBotOutboundWebhook(ctx, owner, bot, endpoint.ID, BotOutboundWebhookPatch{Enabled: &enabled})
	require.NoError(t, err)
	enabled = true
	_, err = c.UpdateBotOutboundWebhook(ctx, owner, bot, endpoint.ID, BotOutboundWebhookPatch{Enabled: &enabled})
	require.NoError(t, err)
	waitWebhookDeliveriesDrained(t, c)
	require.Equal(t, int32(1), calls.Load())
	requireNoWebhookOutcomes(t, c)
}

func TestBotOutboundWebhookLimitAcrossReplicas(t *testing.T) {
	ns, _ := testutil.StartNATS(t)
	c := startReplica(t, ns, testCoreConfig())
	replica := startReplica(t, ns, c.config)
	ctx := testContext(t)
	owner, bot, _ := webhookTestBot(t, c)
	waitForBotOnReplica(t, replica, bot)
	for range 19 {
		_, _, err := c.CreateBotOutboundWebhook(ctx, owner, bot, "Endpoint", "https://example.com/hook", "", false)
		require.NoError(t, err)
	}
	results := make(chan error, 2)
	for _, instance := range []*ChattoCore{c, replica} {
		go func() {
			_, _, err := instance.CreateBotOutboundWebhook(ctx, owner, bot, "Last", "https://example.com/hook", "", false)
			results <- err
		}()
	}
	failures := 0
	for range 2 {
		if err := <-results; err != nil {
			require.ErrorIs(t, err, ErrInvalidArgument)
			failures++
		}
	}
	require.Equal(t, 1, failures)
	items, err := replica.ListBotOutboundWebhooks(ctx, owner, bot)
	require.NoError(t, err)
	require.Len(t, items, 20)
	require.NoError(t, replica.RevokeBotOutboundWebhook(ctx, owner, bot, items[0].ID))
	_, _, err = c.CreateBotOutboundWebhook(ctx, owner, bot, "Replacement", "https://example.com/hook", "", false)
	require.NoError(t, err)
}

func TestBotOutboundWebhookLifecycleManagerBoundary(t *testing.T) {
	c, _ := setupTestCore(t)
	ctx := testContext(t)
	owner, bot, _ := webhookTestBot(t, c)
	endpoint, _, err := c.CreateBotOutboundWebhook(ctx, owner, bot, "Endpoint", "https://example.com/hook", "", true)
	require.NoError(t, err)
	stranger, err := c.CreateUser(ctx, SystemActorID, "other-manager", "Other", "password123")
	require.NoError(t, err)
	enabled := false
	for _, actor := range []string{stranger.GetId(), bot} {
		_, err = c.GetBotOutboundWebhook(ctx, actor, bot, endpoint.ID)
		require.Error(t, err)
		_, err = c.UpdateBotOutboundWebhook(ctx, actor, bot, endpoint.ID, BotOutboundWebhookPatch{Enabled: &enabled})
		require.Error(t, err)
		require.Error(t, c.RevokeBotOutboundWebhook(ctx, actor, bot, endpoint.ID))
	}
	allowBotCreation(t, ctx, c, owner)
	otherBot, err := c.CreateBot(ctx, owner, "other_bot", "Other bot")
	require.NoError(t, err)
	_, err = c.UpdateBotOutboundWebhook(ctx, owner, otherBot.User.GetId(), endpoint.ID, BotOutboundWebhookPatch{Enabled: &enabled})
	require.ErrorIs(t, err, ErrNotFound)
	require.NoError(t, c.RevokeBotOutboundWebhook(ctx, owner, otherBot.User.GetId(), endpoint.ID))
	current, err := c.GetBotOutboundWebhook(ctx, owner, bot, endpoint.ID)
	require.NoError(t, err)
	require.True(t, current.Enabled)
}

func TestBotOutboundWebhookProjectionKeepsIndependentEndpoints(t *testing.T) {
	p := newBotWebhookProjection()
	configure := func(id string) *evtv1.Event {
		x := &evtv1.BotOutboundWebhookConfiguredEvent{BotUserId: "bot", WebhookId: id, Enabled: true, Credentials: &evtv1.EncryptedUserString{}}
		return &evtv1.Event{Event: &evtv1.Event_BotOutboundWebhookConfigured{BotOutboundWebhookConfigured: x}}
	}
	require.NoError(t, p.Apply(configure("first"), 1))
	require.NoError(t, p.Apply(configure("second"), 2))
	require.Len(t, p.list("bot"), 2)
	// Editing one endpoint must not replace the other endpoint.
	require.NoError(t, p.Apply(configure("first"), 3))
	require.Len(t, p.list("bot"), 2)
	require.NotNil(t, p.get("bot", "second"))
	// Revocation is endpoint-scoped and a later update cannot revive it.
	revoked := &evtv1.BotOutboundWebhookRevokedEvent{BotUserId: "other-bot", WebhookId: "first"}
	require.NoError(t, p.Apply(&evtv1.Event{Event: &evtv1.Event_BotOutboundWebhookRevoked{BotOutboundWebhookRevoked: revoked}}, 4))
	require.NotNil(t, p.get("bot", "first"))
	revoked.BotUserId = "bot"
	require.NoError(t, p.Apply(&evtv1.Event{Event: &evtv1.Event_BotOutboundWebhookRevoked{BotOutboundWebhookRevoked: revoked}}, 5))
	require.Nil(t, p.get("bot", "first"))
	updated := &evtv1.BotOutboundWebhookUpdatedEvent{BotUserId: "bot", WebhookId: "first", Enabled: true}
	require.NoError(t, p.Apply(&evtv1.Event{Event: &evtv1.Event_BotOutboundWebhookUpdated{BotOutboundWebhookUpdated: updated}}, 6))
	require.Nil(t, p.get("bot", "first"))
	require.NotNil(t, p.get("bot", "second"))
	require.NoError(t, p.Apply(&evtv1.Event{Event: &evtv1.Event_UserAccountDeleted{UserAccountDeleted: &evtv1.UserAccountDeletedEvent{UserId: "bot"}}}, 7))
	require.Empty(t, p.list("bot"))
}

func TestBotOutboundWebhookEditPreservesIdentityAndOmittedFields(t *testing.T) {
	c, _ := setupTestCore(t)
	owner, bot, _ := webhookTestBot(t, c)
	ctx := testContext(t)
	original, secret, err := c.CreateBotOutboundWebhook(ctx, owner, bot, "Endpoint", "https://example.com/old", "Bearer original", false)
	require.NoError(t, err)
	before := c.botWebhooks.projection.Projection().get(bot, original.ID)
	newURL := "https://example.com/new"
	updated, err := c.UpdateBotOutboundWebhook(ctx, owner, bot, original.ID, BotOutboundWebhookPatch{URL: &newURL})
	require.NoError(t, err)
	require.Equal(t, original.ID, updated.ID)
	require.Equal(t, original.Name, updated.Name)
	require.Equal(t, original.CreatedAt, updated.CreatedAt)
	require.False(t, updated.Enabled)
	require.Equal(t, newURL, updated.URL)
	after := c.botWebhooks.projection.Projection().get(bot, original.ID)
	require.Greater(t, after.Sequence, before.Sequence)
	// Cold replay must keep the original date while applying the new destination.
	replayed := newBotWebhookProjection()
	require.NoError(t, replayed.Apply(before.Configuration, before.Sequence))
	require.NoError(t, replayed.Apply(after.Configuration, after.Sequence))
	require.Equal(t, before.CreatedAt, replayed.get(bot, original.ID).CreatedAt)
	creds, err := c.botWebhooks.credentials(ctx, after.Configuration)
	require.NoError(t, err)
	require.Equal(t, secret, creds.SigningSecret)
	require.Equal(t, "Bearer original", creds.Authorization)

	// Repeating the same patch must not cancel work through a new sequence.
	_, err = c.UpdateBotOutboundWebhook(ctx, owner, bot, original.ID, BotOutboundWebhookPatch{URL: &newURL})
	require.NoError(t, err)
	require.Equal(t, after.Sequence, c.botWebhooks.projection.Projection().get(bot, original.ID).Sequence)
	for _, authorization := range []string{"Bearer replacement", ""} {
		updated, err = c.UpdateBotOutboundWebhook(ctx, owner, bot, original.ID, BotOutboundWebhookPatch{Authorization: &authorization})
		require.NoError(t, err)
		require.Equal(t, newURL, updated.URL)
		require.Equal(t, original.CreatedAt, updated.CreatedAt)
		require.Equal(t, authorization != "", updated.HasAuthorization)
		creds, err = c.botWebhooks.credentials(ctx, c.botWebhooks.projection.Projection().get(bot, original.ID).Configuration)
		require.NoError(t, err)
		require.Equal(t, authorization, creds.Authorization)
		require.Equal(t, secret, creds.SigningSecret)
	}
	invalidURL, invalidHeader := "http://example.com", "Bearer invalid\r\nInjected: value"
	_, err = c.UpdateBotOutboundWebhook(ctx, owner, bot, original.ID, BotOutboundWebhookPatch{URL: &invalidURL})
	require.ErrorIs(t, err, ErrInvalidArgument)
	_, err = c.UpdateBotOutboundWebhook(ctx, owner, bot, original.ID, BotOutboundWebhookPatch{Authorization: &invalidHeader})
	require.ErrorIs(t, err, ErrInvalidArgument)
	require.NoError(t, c.RevokeBotOutboundWebhook(ctx, owner, bot, original.ID))
	_, err = c.UpdateBotOutboundWebhook(ctx, owner, bot, original.ID, BotOutboundWebhookPatch{URL: &newURL})
	require.ErrorIs(t, err, ErrNotFound)
}

func TestBotOutboundWebhookEditCancelsOldRetry(t *testing.T) {
	c, _ := newTestCore(t)
	c.config.BotWebhooks = config.BotWebhooksConfig{MaxAttempts: 3, RetryDelay: config.Duration(500 * time.Millisecond)}
	var oldCalls, newCalls atomic.Int32
	server := newLocalhostServer(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/old" {
			oldCalls.Add(1)
			w.WriteHeader(503)
			return
		}
		newCalls.Add(1)
		w.WriteHeader(204)
	}))
	defer server.Close()
	startCoreServices(t, c)
	owner, bot, room := webhookTestBot(t, c)
	ctx := testContext(t)
	baseURL := server.URL
	endpoint, _, err := c.CreateBotOutboundWebhook(ctx, owner, bot, "Endpoint", baseURL+"/old", "", true)
	require.NoError(t, err)
	_, err = c.PostMessage(ctx, KindDM, room, owner, "Before edit", nil, "", "", nil, false)
	require.NoError(t, err)
	require.Eventually(t, func() bool { return oldCalls.Load() == 1 }, 3*time.Second, 5*time.Millisecond)
	newURL := baseURL + "/new"
	_, err = c.UpdateBotOutboundWebhook(ctx, owner, bot, endpoint.ID, BotOutboundWebhookPatch{URL: &newURL})
	require.NoError(t, err)
	waitWebhookDeliveriesDrained(t, c)
	require.Equal(t, int32(1), oldCalls.Load())
	require.Zero(t, newCalls.Load())
	requireNoWebhookOutcomes(t, c)
	_, err = c.PostMessage(ctx, KindDM, room, owner, "After edit", nil, "", "", nil, false)
	require.NoError(t, err)
	waitWebhookDeliveriesDrained(t, c)
	require.Equal(t, int32(1), newCalls.Load())
}

func TestBotOutboundWebhookConcurrentEditsMergeAcrossReplicas(t *testing.T) {
	ns, _ := testutil.StartNATS(t)
	c := startReplica(t, ns, testCoreConfig())
	replica := startReplica(t, ns, c.config)
	ctx := testContext(t)
	owner, bot, _ := webhookTestBot(t, c)
	waitForBotOnReplica(t, replica, bot)
	endpoint, secret, err := c.CreateBotOutboundWebhook(ctx, owner, bot, "Endpoint", "https://example.com/old", "", false)
	require.NoError(t, err)
	url, authorization := "https://example.com/new", "Bearer new"
	results := make(chan error, 2)
	go func() {
		_, err := c.UpdateBotOutboundWebhook(ctx, owner, bot, endpoint.ID, BotOutboundWebhookPatch{URL: &url})
		results <- err
	}()
	go func() {
		_, err := replica.UpdateBotOutboundWebhook(ctx, owner, bot, endpoint.ID, BotOutboundWebhookPatch{Authorization: &authorization})
		results <- err
	}()
	require.NoError(t, <-results)
	require.NoError(t, <-results)
	updated, err := replica.GetBotOutboundWebhook(ctx, owner, bot, endpoint.ID)
	require.NoError(t, err)
	require.Equal(t, url, updated.URL)
	require.True(t, updated.HasAuthorization)
	require.Equal(t, endpoint.CreatedAt, updated.CreatedAt)
	creds, err := replica.botWebhooks.credentials(ctx, replica.botWebhooks.projection.Projection().get(bot, endpoint.ID).Configuration)
	require.NoError(t, err)
	require.Equal(t, authorization, creds.Authorization)
	require.Equal(t, secret, creds.SigningSecret)
}

// Queue categories that the webhook log does not know must still produce a
// diagnostic entry, recorded as internal_error.
func TestBotOutboundWebhookFailureMapsQueueCategories(t *testing.T) {
	c, _ := setupTestCore(t)
	ctx := testContext(t)
	for i, reason := range []string{"attempt_failed", "attempts_exhausted", "invalid_payload", "transport_error"} {
		delivery := &botWebhookDelivery{DeliveryID: fmt.Sprintf("mapped-%d", i), BotUserID: "bot", WebhookID: "endpoint", SourceEventID: "source"}
		require.NoError(t, c.botWebhooks.fail(ctx, delivery, 1, reason, 0))
		entry, err := c.latestOperationalLog(ctx, strings.TrimSuffix(botWebhookLogFilter("bot", "endpoint"), "*")+delivery.DeliveryID)
		require.NoError(t, err)
		require.NotNil(t, entry)
		want := "internal_error"
		if reason == "transport_error" {
			want = reason
		}
		require.Equal(t, want, entry.GetBotWebhookDeliveryFailed().GetReason())
	}
}
