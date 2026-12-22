package core

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/nats-io/nats.go/jetstream"

	"github.com/chattocorp/chatto/cli/internal/evtstream"
	"github.com/chattocorp/chatto/cli/internal/logbridge"
	"github.com/chattocorp/chatto/pkg/events"
	jobqueue "github.com/chattocorp/chatto/pkg/jobs"
)

// effectHandoffConsumerName is the one durable EVT consumer that hands the
// facts of all EVT effect jobs and of media jobs to JOBS. The name is a
// persisted resource contract (ADR-069). Its filter is the union of the
// handoff filters. A consumer delivers a subject that is added to its filter
// only from its current position, so a handoff that must also receive earlier
// facts needs a new version: v2 added the media handoff.
const effectHandoffConsumerName = "chatto-effect-handoff-v2"

const (
	// effectHandoffAckWait bounds how long a crashed replica holds a handoff.
	// A handoff only appends job facts.
	effectHandoffAckWait = 2 * time.Minute
	// effectHandoffMaxPending bounds the facts in handoff at one time.
	effectHandoffMaxPending = 64
	// effectHandoffConcurrency bounds concurrent handoffs in each replica.
	effectHandoffConcurrency = 8
)

// retiredEffectConsumerNames are the durable EVT consumers that each handed
// off one effect before chatto-effect-handoff-v1 replaced them. Each one held
// a replicated Raft group. Their positions set the start of the replacement
// once. Replicas delete them when the replacement is older than
// retiredConsumerGrace (consumer_retirement.go, ADR-123).
var retiredEffectConsumerNames = []string{
	"chatto-asset-cleanup-v1",
	"chatto-branding-cleanup-v1",
	"chatto-call-key-cleanup-v1",
	"chatto-message-body-erasure-v1",
	"chatto-runtime-credential-cleanup-v1",
	"chatto-user-key-shredding-v1",
	"chatto-user-push-subscription-cleanup-v1",
	// v2 replaced these: the first handoff consumer and the media handoff.
	"chatto-effect-handoff-v1",
	"chatto-asset-processing-v1",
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
	handoffs := []*jobqueue.Handoff{c.mediaHandoff}
	consumer, err := ensureEffectHandoffConsumer(ctx, c.js, stream, effectHandoffFilterSubjects(c.evtEffects, handoffs))
	if err != nil {
		return fmt.Errorf("create effect handoff consumer: %w", err)
	}
	c.effectHandoffConsumer = consumer
	c.effectHandoff, err = jobqueue.NewEffectSource(consumer, c.evtEffects, jobqueue.EffectSourceOptions{
		Handoffs:    handoffs,
		Concurrency: effectHandoffConcurrency,
		Logger:      logbridge.Slog(c.logger.WithPrefix("EffectHandoff")),
	})
	return err
}

// effectHandoffFilterSubjects returns the sorted, distinct filters of effects
// and handoffs. A consumer rejects two equal filters.
func effectHandoffFilterSubjects(effects []*jobqueue.Effect, handoffs []*jobqueue.Handoff) []string {
	var filters []string
	for _, effect := range effects {
		filters = append(filters, effect.FilterSubjects()...)
	}
	for _, handoff := range handoffs {
		filters = append(filters, handoff.FilterSubjects()...)
	}
	slices.Sort(filters)
	return slices.Compact(filters)
}

func effectHandoffConsumerConfig(filters []string) (jetstream.ConsumerConfig, error) {
	return evtstream.EffectConsumerConfig{
		Name:           effectHandoffConsumerName,
		Description:    "Hand off EVT facts to effect jobs",
		FilterSubjects: filters,
		AckWait:        effectHandoffAckWait,
		MaxAckPending:  effectHandoffMaxPending,
		DeliverPolicy:  jetstream.DeliverAllPolicy,
	}.ConsumerConfig()
}

// ensureEffectHandoffConsumer creates the handoff consumer, or updates the
// filter of the existing one. The start position is set once, at creation;
// an update keeps it.
//
// A new consumer starts after the lowest position of the retired consumers
// that still exist, so it delivers every fact that one of them had not handed
// off (see retiredEffectConsumersStart). It delivers some facts again that another retired
// consumer had handed off. Those handoffs make no new job while JOBS keeps the
// job (ADR-123), and the effect handlers are idempotent. Without a retired
// consumer, it starts at the start of EVT.
func ensureEffectHandoffConsumer(ctx context.Context, js jetstream.JetStream, stream jetstream.Stream, filters []string) (jetstream.Consumer, error) {
	for {
		config, err := effectHandoffConsumerConfig(filters)
		if err != nil {
			return nil, err
		}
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
		start, found, err := retiredEffectConsumersStart(ctx, js, stream)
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
// position of the retired consumers, and whether one exists.
//
// The position of a consumer is its acknowledgement floor, except when it has
// no pending and no unacknowledged facts. Then it has handed off every
// matching fact up to the stream tail that was read before its info. A
// filtered consumer that never received a fact keeps floor zero, so the floor
// alone would replay all of EVT.
func retiredEffectConsumersStart(ctx context.Context, js jetstream.JetStream, stream jetstream.Stream) (uint64, bool, error) {
	info, err := currentStreamInfo(ctx, js, stream.CachedInfo().Config.Name)
	if err != nil {
		return 0, false, fmt.Errorf("read stream tail: %w", err)
	}
	tail := info.State.LastSeq
	var lowest uint64
	found := false
	for _, name := range retiredEffectConsumerNames {
		consumer, err := stream.Consumer(ctx, name)
		if errors.Is(err, jetstream.ErrConsumerNotFound) {
			continue
		}
		if err != nil {
			return 0, false, fmt.Errorf("read retired consumer %s: %w", name, err)
		}
		consumerInfo := consumer.CachedInfo()
		position := consumerInfo.AckFloor.Stream
		if consumerInfo.NumPending == 0 && consumerInfo.NumAckPending == 0 {
			position = max(position, tail)
		}
		if !found || position < lowest {
			lowest = position
		}
		found = true
	}
	return lowest + 1, found, nil
}

// runEffectHandoff hands EVT facts to the effect jobs until cancellation.
func (c *ChattoCore) runEffectHandoff(ctx context.Context) error {
	if c.effectHandoff == nil {
		return fmt.Errorf("effect handoff is not configured")
	}
	return c.effectHandoff.Run(ctx)
}
