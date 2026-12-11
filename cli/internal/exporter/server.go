package exporter

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"sync/atomic"
	"time"

	"github.com/charmbracelet/log"
	"github.com/nats-io/nats.go"
	"github.com/nats-io/nats.go/jetstream"
	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promhttp"
	"golang.org/x/sync/errgroup"
	"google.golang.org/protobuf/proto"

	"github.com/chattocorp/chatto/cli/internal/config"
	"github.com/chattocorp/chatto/cli/internal/natsresources"
	cachestatev1 "github.com/chattocorp/chatto/cli/internal/pb/chatto/core/cache_state/v1"
	evtv1 "github.com/chattocorp/chatto/cli/internal/pb/chatto/core/evt/v1"
	"github.com/chattocorp/chatto/pkg/jetstreamutil"
)

const readTimeout = 5 * time.Second

type Options struct {
	Config  config.ExporterConfig
	Core    config.CoreConfig
	NC      *nats.Conn
	JS      jetstream.JetStream
	Version string
	Logger  *log.Logger
	// SessionTTL is the server's auth.token_ttl. The exporter uses it to get
	// the latest use of a cookie session from its expiry.
	SessionTTL time.Duration
}

type Server struct {
	cfg     config.ExporterConfig
	coreCfg config.CoreConfig
	nc      *nats.Conn
	version string
	logger  *log.Logger

	js       jetstream.JetStream
	evt      jetstream.Stream
	memoryKV *jetstreamutil.KeyValue
	// runtimeKV is RUNTIME_STATE. The exporter only reads the key families
	// in runtimeStateWatchFilters.
	runtimeKV jetstream.KeyValue
	stats     *evtStats
	s3        *s3Scanner

	replayTarget uint64
	replayFailed atomic.Bool
	// now gives the time for the activity window. Tests replace it.
	now func() time.Time
}

func New(opts Options) (*Server, error) {
	if opts.NC == nil {
		return nil, fmt.Errorf("nats connection is required")
	}
	logger := opts.Logger
	if logger == nil {
		logger = log.WithPrefix("exporter")
	}
	s3, err := newS3Scanner(opts.Core.Assets, opts.Config.S3TimeoutOrDefault())
	if err != nil {
		return nil, err
	}
	version := opts.Version
	if version == "" {
		version = "unknown"
	}
	return &Server{
		cfg:     opts.Config,
		coreCfg: opts.Core,
		nc:      opts.NC,
		js:      opts.JS,
		version: version,
		logger:  logger,
		stats:   newEVTStats(opts.SessionTTL),
		now:     time.Now,
		s3:      s3,
	}, nil
}

func (s *Server) Run(ctx context.Context) error {
	if err := s.initResources(ctx); err != nil {
		return err
	}

	registry := prometheus.NewRegistry()
	registry.MustRegister(newCollector(s))

	mux := http.NewServeMux()
	mux.Handle(s.cfg.PathOrDefault(), promhttp.HandlerFor(registry, promhttp.HandlerOpts{}))
	httpServer := &http.Server{
		Addr:              net.JoinHostPort(s.cfg.BindAddressOrDefault(), fmt.Sprint(s.cfg.PortOrDefault())),
		Handler:           mux,
		ReadHeaderTimeout: readTimeout,
	}

	g, gctx := errgroup.WithContext(ctx)
	g.Go(func() error {
		return s.runEVTReplay(gctx)
	})
	for _, filter := range runtimeStateWatchFilters {
		g.Go(func() error {
			return s.runRuntimeStateWatch(gctx, filter)
		})
	}
	if s.s3 != nil {
		g.Go(func() error {
			s.s3.run(gctx, s.cfg.S3RefreshIntervalOrDefault())
			return nil
		})
	}
	g.Go(func() error {
		<-gctx.Done()
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if err := httpServer.Shutdown(shutdownCtx); err != nil && !errors.Is(err, http.ErrServerClosed) {
			return err
		}
		return nil
	})
	g.Go(func() error {
		s.logger.Info("Starting Chatto exporter", "url", s.url())
		err := httpServer.ListenAndServe()
		if errors.Is(err, http.ErrServerClosed) {
			return nil
		}
		return err
	})

	if err := g.Wait(); err != nil && !errors.Is(err, context.Canceled) {
		return err
	}
	return nil
}

func (s *Server) initResources(ctx context.Context) error {
	js := s.js
	if js == nil {
		var err error
		js, err = jetstream.New(s.nc, jetstream.WithDefaultTimeout(30*time.Second))
		if err != nil {
			return fmt.Errorf("create JetStream context: %w", err)
		}
	}
	evt, err := js.Stream(ctx, natsresources.EVT)
	if err != nil {
		return fmt.Errorf("open EVT stream: %w", err)
	}
	memoryBucket, err := js.KeyValue(ctx, natsresources.MemoryCache)
	if err != nil {
		return fmt.Errorf("open MEMORY_CACHE KV bucket: %w", err)
	}
	memoryKV, err := jetstreamutil.NewKeyValue(js, memoryBucket)
	if err != nil {
		return err
	}
	info, err := evt.Info(ctx)
	if err != nil {
		return fmt.Errorf("read EVT stream info: %w", err)
	}
	runtimeKV, err := js.KeyValue(ctx, natsresources.RuntimeState)
	if err != nil {
		return fmt.Errorf("open RUNTIME_STATE KV bucket: %w", err)
	}
	s.js = js
	s.evt = evt
	s.runtimeKV = runtimeKV
	s.memoryKV = memoryKV
	s.replayTarget = info.State.LastSeq
	if s.replayTarget == 0 {
		s.stats.markReplayComplete()
	}
	return nil
}

func (s *Server) runEVTReplay(ctx context.Context) error {
	consumer, err := s.evt.OrderedConsumer(ctx, jetstream.OrderedConsumerConfig{
		FilterSubjects:    []string{"evt.>"},
		DeliverPolicy:     jetstream.DeliverAllPolicy,
		InactiveThreshold: 30 * time.Second,
	})
	if err != nil {
		s.replayFailed.Store(true)
		return fmt.Errorf("create EVT ordered consumer: %w", err)
	}

	failed := make(chan error, 1)
	consume, err := consumer.Consume(func(msg jetstream.Msg) {
		if err := s.handleEVTMessage(msg); err != nil {
			select {
			case failed <- err:
			default:
			}
		}
	}, jetstream.ConsumeErrHandler(func(_ jetstream.ConsumeContext, err error) {
		s.logger.Warn("EVT exporter consumer error (auto-recovering)", "error", err)
	}))
	if err != nil {
		s.replayFailed.Store(true)
		return fmt.Errorf("start EVT consume: %w", err)
	}
	defer consume.Stop()

	select {
	case <-ctx.Done():
		return nil
	case err := <-failed:
		s.replayFailed.Store(true)
		return err
	}
}

// runRuntimeStateWatch keeps one key family of runtimeStateWatchFilters
// current. It only reads. It uses one key filter, as RUNTIME_STATE watchers
// must. The initial values are the live keys of the family: one for each
// bot that used a credential, and one for each live session or bearer access
// record.
func (s *Server) runRuntimeStateWatch(ctx context.Context, filter string) error {
	watcher, err := s.runtimeKV.Watch(ctx, filter)
	if err != nil {
		s.replayFailed.Store(true)
		return fmt.Errorf("watch %s: %w", filter, err)
	}
	defer func() { _ = watcher.Stop() }()
	for {
		select {
		case <-ctx.Done():
			return nil
		case entry, ok := <-watcher.Updates():
			if !ok {
				if ctx.Err() != nil {
					return nil
				}
				s.replayFailed.Store(true)
				return fmt.Errorf("watch %s ended", filter)
			}
			if entry == nil {
				s.stats.markRuntimeStateSynced()
				continue
			}
			s.stats.applyRuntimeState(entry.Key(), entry.Value(), entry.Operation() != jetstream.KeyValuePut)
		}
	}
}

func (s *Server) handleEVTMessage(msg jetstream.Msg) error {
	meta, err := msg.Metadata()
	if err != nil {
		return fmt.Errorf("EVT message metadata: %w", err)
	}
	var event evtv1.Event
	if err := proto.Unmarshal(msg.Data(), &event); err != nil {
		return fmt.Errorf("unmarshal EVT event at seq %d: %w", meta.Sequence.Stream, err)
	}
	s.stats.apply(&event, meta.Sequence.Stream)
	if meta.Sequence.Stream >= s.replayTarget {
		s.stats.markReplayComplete()
	}
	return nil
}

func (s *Server) presenceSnapshot(ctx context.Context) (map[string]int, error) {
	if s.memoryKV == nil {
		return nil, fmt.Errorf("MEMORY_CACHE KV bucket is not open")
	}
	lister, err := s.memoryKV.ListKeysFiltered(ctx, "presence.>")
	if err != nil {
		return nil, err
	}

	counts := map[string]int{
		"online":         0,
		"away":           0,
		"do_not_disturb": 0,
	}

	keys, err := uniqueListedKeys(lister)
	if err != nil {
		return nil, err
	}
	for _, key := range keys {
		// Presence metrics are advisory; any replica may answer.
		entry, err := s.memoryKV.GetAnyReplica(ctx, key)
		if err != nil {
			if errors.Is(err, jetstream.ErrKeyNotFound) {
				continue
			}
			return nil, err
		}
		var presence cachestatev1.UserPresence
		if err := proto.Unmarshal(entry.Value(), &presence); err != nil {
			return nil, err
		}
		counts[presenceStatusLabel(presence.GetStatus())]++
	}
	return counts, nil
}

func uniqueListedKeys(lister jetstream.KeyLister) ([]string, error) {
	seen := make(map[string]struct{})
	keys := make([]string, 0)
	for key := range lister.Keys() {
		if _, ok := seen[key]; ok {
			continue
		}
		seen[key] = struct{}{}
		keys = append(keys, key)
	}
	if err := lister.Stop(); err != nil {
		return nil, err
	}
	return keys, nil
}

func presenceStatusLabel(status cachestatev1.UserPresenceStatus) string {
	switch status {
	case cachestatev1.UserPresenceStatus_USER_PRESENCE_STATUS_AWAY:
		return "away"
	case cachestatev1.UserPresenceStatus_USER_PRESENCE_STATUS_DO_NOT_DISTURB:
		return "do_not_disturb"
	default:
		return "online"
	}
}

func (s *Server) url() string {
	return "http://" + net.JoinHostPort(s.cfg.BindAddressOrDefault(), fmt.Sprint(s.cfg.PortOrDefault())) + s.cfg.PathOrDefault()
}
