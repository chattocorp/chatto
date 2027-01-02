package http_server

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/chattocorp/chatto/cli/internal/config"
	"github.com/chattocorp/chatto/cli/internal/core"
	"github.com/chattocorp/chatto/cli/internal/lease"
	"github.com/chattocorp/chatto/cli/internal/testutil"
	"github.com/nats-io/nats-server/v2/server"
	"github.com/nats-io/nats.go"
	"github.com/stretchr/testify/require"
)

// BenchmarkIdleCommunity measures both replicas together. One iteration is
// one full projector pull without clients, followed by two scrapes of each replica.
func BenchmarkIdleCommunity(b *testing.B) {
	const idleMinutes = 2
	for _, fixture := range []struct {
		name     string
		messages int
		liveKit  bool
	}{
		{name: "0_messages"},
		{name: "1000_messages", messages: 1000},
		{name: "0_messages_livekit", liveKit: true},
	} {
		b.Run(fixture.name, func(b *testing.B) {
			var cfg config.LiveKitConfig
			var lists atomic.Uint64
			if fixture.liveKit {
				mux := http.NewServeMux()
				mux.HandleFunc("POST /twirp/livekit.RoomService/ListRooms", func(w http.ResponseWriter, _ *http.Request) {
					lists.Add(1)
					// An empty protobuf ListRoomsResponse has no bytes.
					w.Header().Set("Content-Type", "application/protobuf")
					w.WriteHeader(http.StatusOK)
				})
				srv := httptest.NewServer(mux)
				b.Cleanup(srv.Close)
				cfg = config.LiveKitConfig{Enabled: true, URL: srv.URL, APIKey: "idle", APISecret: "idle-benchmark"}
			}
			ns, first := testutil.StartNATS(b)
			second, err := nats.Connect(nats.DefaultURL, nats.InProcessServer(ns))
			require.NoError(b, err)
			b.Cleanup(second.Close)
			conns := []*nats.Conn{first, second}
			var handlers []http.Handler
			var replicas []*core.ChattoCore
			for _, nc := range conns {
				c, err := core.NewChattoCore(b.Context(), nc, config.CoreConfig{SkipSetupWizard: true, SecretKey: "idle-benchmark", Assets: config.AssetsConfig{SigningSecret: "idle-benchmark"}})
				require.NoError(b, err)
				require.NoError(b, c.ConfigureLiveKitCalls(cfg))
				startCoreServices(b, c)
				replicas = append(replicas, c)
				s := &HTTPServer{core: c, nc: nc}
				metrics, err := s.newMetricsServer()
				require.NoError(b, err)
				handlers = append(handlers, metrics.Handler)
			}
			if fixture.messages > 0 {
				c := replicas[0]
				ctx := b.Context()
				user, err := c.CreateUser(ctx, core.SystemActorID, "idlebench", "Benchmark", "password123")
				require.NoError(b, err)
				room, err := c.CreateRoom(ctx, user.Id, core.KindChannel, "", "history", "")
				require.NoError(b, err)
				_, err = c.JoinRoom(ctx, user.Id, core.KindChannel, user.Id, room.Id)
				require.NoError(b, err)
				for i := range fixture.messages {
					_, err := c.Messages().PostMessage(ctx, core.MessagePostInput{ActorID: user.Id, RoomID: room.Id, Body: fmt.Sprintf("history %d", i)})
					require.NoError(b, err)
				}
			}
			for _, c := range replicas {
				require.NoError(b, c.WaitForProjectionsCurrent(b.Context()))
				require.NoError(b, c.Ready(b.Context()))
			}
			// Let the first periodic check establish each projection's exact
			// target before measuring steady-state traffic.
			time.Sleep(35 * time.Second)
			// Observe renewal attempts separately. Keep the observer off the
			// measured connections so it does not inflate received bytes.
			observer, err := nats.Connect(nats.DefaultURL, nats.InProcessServer(ns))
			require.NoError(b, err)
			b.Cleanup(observer.Close)
			var renewals atomic.Uint64
			_, err = observer.Subscribe("$KV.MEMORY_CACHE.lease.>", func(msg *nats.Msg) {
				record, err := lease.DecodeRecord(msg.Data)
				if err == nil && record.RenewedAt.After(record.AcquiredAt) {
					renewals.Add(1)
				}
			})
			require.NoError(b, err)
			var failedLists atomic.Uint64
			if fixture.liveKit {
				_, err = observer.Subscribe("$KV.MEMORY_CACHE.livekit.reconciliation.list_failures", func(msg *nats.Msg) {
					if len(msg.Data) > 0 {
						failedLists.Add(1)
					}
				})
				require.NoError(b, err)
			}
			require.NoError(b, observer.Flush())
			var idle idleCost
			var scrapes [2]idleCost
			var elapsed [2]time.Duration
			initialLists := lists.Load()
			for b.Loop() {
				before := sampleIdleCost(b, ns, conns)
				time.Sleep(idleMinutes * time.Minute)
				after := sampleIdleCost(b, ns, conns)
				idle.addDelta(before, after)
				for i := range scrapes {
					before = after
					start := time.Now()
					for _, handler := range handlers {
						w := httptest.NewRecorder()
						handler.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/metrics", nil))
						require.Equal(b, http.StatusOK, w.Code)
						require.Contains(b, w.Body.String(), "chatto_ready 1")
					}
					elapsed[i] += time.Since(start)
					after = sampleIdleCost(b, ns, conns)
					scrapes[i].addDelta(before, after)
				}
			}
			minutes := b.N * idleMinutes
			idle.report(b, minutes, "min")
			if fixture.liveKit {
				count := lists.Load() - initialLists
				require.Positive(b, count)
				require.Zero(b, failedLists.Load(), "LiveKit reconciliation failed")
				b.ReportMetric(float64(count)/float64(minutes), "livekit-lists/min")
			}
			b.ReportMetric(float64(renewals.Load())/float64(minutes), "lease-renewals/min")
			for i, unit := range []string{"first-scrape", "repeat-scrape"} {
				n := b.N * len(handlers)
				scrapes[i].report(b, n, unit)
				b.ReportMetric(float64(elapsed[i].Microseconds())/float64(n), "us/"+unit)
			}
		})
	}
}

type idleCost struct {
	api, kv, out, sent, received uint64
}

// Read server counters directly so the measurement itself sends no requests.
// Stream sequence changes count committed KV writes, including lease renewals.
func sampleIdleCost(b *testing.B, ns *server.Server, conns []*nats.Conn) idleCost {
	info, err := ns.Jsz(&server.JSzOptions{Streams: true})
	require.NoError(b, err)
	cost := idleCost{api: info.API.Total}
	for _, account := range info.AccountDetails {
		for _, stream := range account.Streams {
			if strings.HasPrefix(stream.Name, "KV_") {
				cost.kv += stream.State.LastSeq
			}
		}
	}
	for _, nc := range conns {
		stats := nc.Stats()
		cost.out += stats.OutMsgs
		cost.sent += stats.OutBytes
		cost.received += stats.InBytes
	}
	return cost
}

func (c *idleCost) addDelta(before, after idleCost) {
	c.api += after.api - before.api
	c.kv += after.kv - before.kv
	c.out += after.out - before.out
	c.sent += after.sent - before.sent
	c.received += after.received - before.received
}

func (c idleCost) report(b *testing.B, n int, unit string) {
	b.ReportMetric(float64(c.api)/float64(n), "js-api/"+unit)
	b.ReportMetric(float64(c.kv)/float64(n), "kv-writes/"+unit)
	b.ReportMetric(float64(c.out)/float64(n), "outgoing/"+unit)
	b.ReportMetric(float64(c.sent)/float64(n), "sent-B/"+unit)
	b.ReportMetric(float64(c.received)/float64(n), "received-B/"+unit)
}
