package core

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/nats-io/nats.go/jetstream"
	"golang.org/x/sync/errgroup"

	"github.com/chattocorp/chatto/cli/internal/logbridge"
	"github.com/chattocorp/chatto/pkg/events"
	jobqueue "github.com/chattocorp/chatto/pkg/jobs"
)

// effectHandoffConsumerName is the one durable EVT consumer that hands the
// facts of all EVT effect jobs to JOBS. The name is a persisted resource
// contract (ADR-069). Its filter is the union of the effect filters, so an
// effect added later receives facts from the consumer position at that time.
const effectHandoffConsumerName = "chatto-effect-handoff-v1"

const (
	// effectHandoffAckWait bounds how long a crashed replica holds a handoff.
	// A handoff only appends job facts.
	effectHandoffAckWait = 2 * time.Minute
	// effectHandoffMaxPending bounds the facts in handoff at one time.
	effectHandoffMaxPending = 64
	// effectHandoffConcurrency bounds concurrent handoffs in each replica.
	effectHandoffConcurrency = 8
	// retiredEffectConsumerCheckEvery is the time between two retirement
	// passes. A pass reads the info of each retired consumer that still
	// exists: at most seven JetStream API requests. The passes stop when no
	// retired consumer exists.
	retiredEffectConsumerCheckEvery = 30 * time.Second
	// retiredEffectConsumerIdlePasses is the number of passes in a row that
	// must see a retired consumer without pulls and without unacknowledged
	// deliveries before a replica deletes it. An idle older worker keeps a
	// pull open almost all the time, so one pass alone can miss it.
	retiredEffectConsumerIdlePasses = 3
)

// retiredEffectConsumerNames are the durable EVT consumers that each handed
// off one effect before chatto-effect-handoff-v1 replaced them. Each one held
// a replicated Raft group. Their positions set the start of the replacement
// once. A replica deletes each one when no older replica uses it any more
// (ADR-123, ADR-069).
var retiredEffectConsumerNames = []string{
	"chatto-asset-cleanup-v1",
	"chatto-branding-cleanup-v1",
	"chatto-call-key-cleanup-v1",
	"chatto-message-body-erasure-v1",
	"chatto-runtime-credential-cleanup-v1",
	"chatto-user-key-shredding-v1",
	"chatto-user-push-subscription-cleanup-v1",
}

// newEVTEffectJob registers an effect job whose source facts are on EVT.
// filters selects its facts. The effect handoff consumer delivers them.
func (c *ChattoCore) newEVTEffectJob(kind string, filters []string, handle events.DurableDeliveryHandler, options jobqueue.EffectOptions) (*jobqueue.Effect, error) {
	options.FilterSubjects = filters
	effect, err := c.newEffectJob(kind, c.storage.serverEvtStream, handle, options)
	if err != nil {
		return nil, err
	}
	c.evtEffects = append(c.evtEffects, effect)
	return effect, nil
}

// configureEffectHandoff creates the effect handoff consumer and its source.
// Register every EVT effect job first.
func (c *ChattoCore) configureEffectHandoff(ctx context.Context) error {
	stream := c.storage.serverEvtStream
	consumer, err := ensureEffectHandoffConsumer(ctx, stream, effectHandoffFilterSubjects(c.evtEffects))
	if err != nil {
		return fmt.Errorf("create effect handoff consumer: %w", err)
	}
	c.effectHandoffConsumer = consumer
	c.effectHandoff, err = jobqueue.NewEffectSource(consumer, c.evtEffects, jobqueue.EffectSourceOptions{
		Concurrency: effectHandoffConcurrency,
		Logger:      logbridge.Slog(c.logger.WithPrefix("EffectHandoff")),
	})
	return err
}

// effectHandoffFilterSubjects returns the sorted, distinct filters of effects.
// A consumer rejects two equal filters.
func effectHandoffFilterSubjects(effects []*jobqueue.Effect) []string {
	var filters []string
	for _, effect := range effects {
		filters = append(filters, effect.FilterSubjects()...)
	}
	slices.Sort(filters)
	return slices.Compact(filters)
}

func effectHandoffConsumerConfig(filters []string) jetstream.ConsumerConfig {
	return jetstream.ConsumerConfig{
		Name:            effectHandoffConsumerName,
		Durable:         effectHandoffConsumerName,
		Description:     "Hand off EVT facts to effect jobs",
		FilterSubjects:  filters,
		DeliverPolicy:   jetstream.DeliverAllPolicy,
		AckPolicy:       jetstream.AckExplicitPolicy,
		AckWait:         effectHandoffAckWait,
		MaxDeliver:      -1,
		ReplayPolicy:    jetstream.ReplayInstantPolicy,
		MaxAckPending:   effectHandoffMaxPending,
		MaxRequestBatch: effectHandoffMaxPending,
	}
}

// ensureEffectHandoffConsumer creates the handoff consumer, or updates the
// filter of the existing one. The start position is set once, at creation;
// an update keeps it.
//
// A new consumer starts after the lowest acknowledgement floor of the
// retired consumers that still exist, so it delivers every fact that one of
// them had not handed off. It delivers some facts again that another retired
// consumer had handed off. Those handoffs make no new job while JOBS keeps the
// job (ADR-123), and the effect handlers are idempotent. Without a retired
// consumer, it starts at the start of EVT.
func ensureEffectHandoffConsumer(ctx context.Context, stream jetstream.Stream, filters []string) (jetstream.Consumer, error) {
	for {
		config := effectHandoffConsumerConfig(filters)
		existing, err := stream.Consumer(ctx, effectHandoffConsumerName)
		if err == nil {
			stored := existing.CachedInfo().Config
			storedFilters := stored.FilterSubjects
			if len(storedFilters) == 0 && stored.FilterSubject != "" {
				storedFilters = []string{stored.FilterSubject}
			}
			if slices.Equal(storedFilters, filters) {
				return existing, nil
			}
			config.DeliverPolicy, config.OptStartSeq = stored.DeliverPolicy, stored.OptStartSeq
			return stream.UpdateConsumer(ctx, config)
		}
		if !errors.Is(err, jetstream.ErrConsumerNotFound) {
			return nil, err
		}
		start, found, err := retiredEffectConsumersStart(ctx, stream)
		if err != nil {
			return nil, err
		}
		if found {
			config.DeliverPolicy, config.OptStartSeq = jetstream.DeliverByStartSequencePolicy, start
		}
		consumer, err := stream.CreateConsumer(ctx, config)
		if errors.Is(err, jetstream.ErrConsumerExists) {
			// Another replica created it with a different start. Use that one.
			continue
		}
		return consumer, err
	}
}

// retiredEffectConsumersStart returns the first sequence after the lowest
// acknowledgement floor of the retired consumers, and whether one exists.
func retiredEffectConsumersStart(ctx context.Context, stream jetstream.Stream) (uint64, bool, error) {
	var floor uint64
	found := false
	for _, name := range retiredEffectConsumerNames {
		consumer, err := stream.Consumer(ctx, name)
		if errors.Is(err, jetstream.ErrConsumerNotFound) {
			continue
		}
		if err != nil {
			return 0, false, fmt.Errorf("read retired consumer %s: %w", name, err)
		}
		ackFloor := consumer.CachedInfo().AckFloor.Stream
		if !found || ackFloor < floor {
			floor = ackFloor
		}
		found = true
	}
	return floor + 1, found, nil
}

// retiredEffectConsumers deletes the retired effect consumers when no older
// replica uses them. An older replica fails when its consumer disappears, and
// a restarted older replica creates the consumer again at its configured
// start. Thus a replica deletes a retired consumer only after
// retiredEffectConsumerIdlePasses passes in a row saw no pull and no
// unacknowledged delivery on it. Each replica runs these passes; an absent
// consumer counts as deleted.
//
// This skips ADR-069's rollback window on purpose. A server version from
// before the handoff consumer creates the retired consumers again at their
// configured start: it hands off retained facts again, and the idempotent
// handlers do the work again for jobs that JOBS no longer keeps.
type retiredEffectConsumers struct {
	stream jetstream.Stream
	// idle counts the passes in a row that saw each consumer idle.
	idle map[string]int
}

func newRetiredEffectConsumers(stream jetstream.Stream) *retiredEffectConsumers {
	return &retiredEffectConsumers{stream: stream, idle: map[string]int{}}
}

// pass checks each retired consumer once and deletes the idle ones. It
// reports whether a retired consumer still exists.
func (r *retiredEffectConsumers) pass(ctx context.Context) (bool, error) {
	remaining := false
	for _, name := range retiredEffectConsumerNames {
		consumer, err := r.stream.Consumer(ctx, name)
		if errors.Is(err, jetstream.ErrConsumerNotFound) {
			continue
		}
		if err != nil {
			return true, fmt.Errorf("read retired consumer %s: %w", name, err)
		}
		info := consumer.CachedInfo()
		if info.NumWaiting > 0 || info.NumAckPending > 0 {
			r.idle[name] = 0
			remaining = true
			continue
		}
		r.idle[name]++
		if r.idle[name] < retiredEffectConsumerIdlePasses {
			remaining = true
			continue
		}
		if err := r.stream.DeleteConsumer(ctx, name); err != nil && !errors.Is(err, jetstream.ErrConsumerNotFound) {
			return true, fmt.Errorf("delete retired consumer %s: %w", name, err)
		}
	}
	return remaining, nil
}

// run repeats passes until no retired consumer exists or ctx ends. A failed
// pass is logged and repeated; it does not stop the handoff.
func (r *retiredEffectConsumers) run(ctx context.Context, logger interface{ Warn(any, ...any) }) error {
	ticker := time.NewTicker(retiredEffectConsumerCheckEvery)
	defer ticker.Stop()
	for {
		remaining, err := r.pass(ctx)
		if err != nil && ctx.Err() == nil {
			logger.Warn("Retired effect consumer check failed", "error", err)
		}
		if !remaining {
			return nil
		}
		select {
		case <-ctx.Done():
			return nil
		case <-ticker.C:
		}
	}
}

// runEffectHandoff hands EVT facts to the effect jobs until cancellation, and
// deletes the retired effect consumers when they are idle.
func (c *ChattoCore) runEffectHandoff(ctx context.Context) error {
	if c.effectHandoff == nil {
		return fmt.Errorf("effect handoff is not configured")
	}
	g, gctx := errgroup.WithContext(ctx)
	g.Go(func() error { return c.effectHandoff.Run(gctx) })
	g.Go(func() error {
		return newRetiredEffectConsumers(c.storage.serverEvtStream).run(gctx, c.logger.WithPrefix("EffectHandoff"))
	})
	return g.Wait()
}
