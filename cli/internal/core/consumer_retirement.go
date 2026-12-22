package core

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/nats-io/nats.go/jetstream"
)

const (
	// retiredConsumerGrace is how long a replica must see a retired consumer
	// unused before it deletes the consumer. A replica of an earlier version
	// keeps a pull open on its consumer almost all the time, and it fails when
	// the consumer disappears. So the grace period starts again each time a
	// pass sees a pull or an unacknowledged delivery: during a rolling upgrade,
	// and after a rollback and a new upgrade, older replicas keep their
	// consumers until they stop.
	retiredConsumerGrace = 15 * time.Minute
	// retiredConsumerCheckEvery is the time between two retirement passes in
	// each replica. A pass reads the info of each retired consumer that still
	// exists, and deletes those that the grace period allows: at most two
	// JetStream API requests for each retired consumer. A replica stops its
	// passes when no retired consumer exists. An earlier version creates them
	// again only while it runs, and a later start of this version checks again.
	retiredConsumerCheckEvery = 5 * time.Minute
)

// consumerRetirement names durable consumers of one stream that a replacement
// consumer replaced. Deleting them skips the rollback window of ADR-069 on
// purpose (ADR-123): an earlier version creates them again at their configured
// start. Idempotent handlers then repeat retained work, or, for the
// notification consumers, skip the facts before the rollback.
type consumerRetirement struct {
	stream jetstream.Stream
	names  []string
}

// createReplacementConsumer creates a consumer that takes over the work of
// retired consumers. It starts after the lowest position of the retired
// consumers that still exist. When none exists, config selects the start. It
// returns jetstream.ErrConsumerExists when another replica created the
// consumer with a different start.
func createReplacementConsumer(ctx context.Context, js jetstream.JetStream, stream jetstream.Stream, config jetstream.ConsumerConfig, retired []string) (jetstream.Consumer, error) {
	start, found, err := retiredConsumersStart(ctx, js, stream, retired)
	if err != nil {
		return nil, err
	}
	if found {
		config.DeliverPolicy, config.OptStartSeq = jetstream.DeliverByStartSequencePolicy, start
	}
	return stream.CreateConsumer(ctx, config)
}

// retiredConsumersStart returns the first sequence after the lowest position
// of the named consumers, and whether one exists.
func retiredConsumersStart(ctx context.Context, js jetstream.JetStream, stream jetstream.Stream, names []string) (uint64, bool, error) {
	info, err := currentStreamInfo(ctx, js, stream.CachedInfo().Config.Name)
	if err != nil {
		return 0, false, fmt.Errorf("read stream tail: %w", err)
	}
	var lowest uint64
	found := false
	for _, name := range names {
		consumer, err := stream.Consumer(ctx, name)
		if errors.Is(err, jetstream.ErrConsumerNotFound) {
			continue
		}
		if err != nil {
			return 0, false, fmt.Errorf("read retired consumer %s: %w", name, err)
		}
		position, err := retiredConsumerPosition(ctx, stream, consumer.CachedInfo(), info.State.LastSeq)
		if err != nil {
			return 0, false, fmt.Errorf("read position of retired consumer %s: %w", name, err)
		}
		if !found || position < lowest {
			lowest = position
		}
		found = true
	}
	return lowest + 1, found, nil
}

// retiredConsumerPosition returns the last sequence through which a consumer
// has handled every matching fact. tail is a stream tail that was read before
// info.
//
// The acknowledgement floor alone is too low for a consumer with rare facts:
// it stays at the last matching fact, or at zero. Without pending work the
// position is the tail. With pending work it is the sequence before the first
// matching fact after the floor. Thus one pending rare fact does not make the
// replacement read all other facts since the previous one again.
func retiredConsumerPosition(ctx context.Context, stream jetstream.Stream, info *jetstream.ConsumerInfo, tail uint64) (uint64, error) {
	floor := info.AckFloor.Stream
	if info.NumAckPending == 0 {
		if info.NumPending == 0 {
			return max(floor, tail), nil
		}
		// Every delivery is acknowledged. A consumer that delivered nothing
		// reports the sequence before its start here.
		floor = max(floor, info.Delivered.Stream)
	}
	filters := info.Config.FilterSubjects
	if len(filters) == 0 {
		filters = []string{cmp.Or(info.Config.FilterSubject, ">")}
	}
	var first uint64
	for _, filter := range filters {
		msg, err := stream.GetMsg(ctx, floor+1, jetstream.WithGetMsgSubject(filter))
		if errors.Is(err, jetstream.ErrMsgNotFound) {
			continue
		}
		if err != nil {
			return 0, err
		}
		if first == 0 || msg.Sequence < first {
			first = msg.Sequence
		}
	}
	if first == 0 {
		return floor, nil
	}
	return first - 1, nil
}

// retiredConsumers lists the consumer retirements of this version.
func (c *ChattoCore) retiredConsumers() []consumerRetirement {
	return []consumerRetirement{
		{stream: c.storage.serverEvtStream, names: retiredEffectConsumerNames},
		{stream: c.storage.serverEvtStream, names: retiredNotificationConsumerNames},
		{stream: c.storage.jobsStream, names: retiredCleanupJobConsumerNames},
	}
}

// retiredConsumerTracker remembers, for each retired consumer, since when this
// process has seen it unused. One process sees only its own passes, so each
// replica waits the full grace period itself.
type retiredConsumerTracker struct {
	now func() time.Time
	// unusedSince is the time of the first pass in a row that saw the
	// consumer without a pull and without an unacknowledged delivery.
	unusedSince map[string]time.Time
}

func newRetiredConsumerTracker(now func() time.Time) *retiredConsumerTracker {
	return &retiredConsumerTracker{now: now, unusedSince: map[string]time.Time{}}
}

// pass checks the consumers of each retirement once and deletes the consumers
// that were unused for the grace period. It reports whether a retired consumer
// still exists after the pass.
func (t *retiredConsumerTracker) pass(ctx context.Context, retirements []consumerRetirement) (bool, error) {
	remaining := false
	var errs []error
	for _, r := range retirements {
		for _, name := range r.names {
			key := r.stream.CachedInfo().Config.Name + "/" + name
			consumer, err := r.stream.Consumer(ctx, name)
			if errors.Is(err, jetstream.ErrConsumerNotFound) {
				delete(t.unusedSince, key)
				continue
			}
			if err != nil {
				remaining = true
				errs = append(errs, fmt.Errorf("read retired consumer %s: %w", name, err))
				continue
			}
			info := consumer.CachedInfo()
			if info.NumWaiting > 0 || info.NumAckPending > 0 {
				delete(t.unusedSince, key)
				remaining = true
				continue
			}
			since, seen := t.unusedSince[key]
			if !seen {
				t.unusedSince[key] = t.now()
				remaining = true
				continue
			}
			if t.now().Sub(since) < retiredConsumerGrace {
				remaining = true
				continue
			}
			if err := r.stream.DeleteConsumer(ctx, name); err != nil && !errors.Is(err, jetstream.ErrConsumerNotFound) {
				errs = append(errs, fmt.Errorf("delete retired consumer %s: %w", name, err))
				remaining = true
				continue
			}
			delete(t.unusedSince, key)
		}
	}
	return remaining, errors.Join(errs...)
}

// runConsumerRetirement deletes retired consumers that this process saw unused
// for retiredConsumerGrace. A failed pass is logged and repeated; it never
// stops the server.
func (c *ChattoCore) runConsumerRetirement(ctx context.Context) error {
	retirements := c.retiredConsumers()
	tracker := newRetiredConsumerTracker(time.Now)
	ticker := time.NewTicker(retiredConsumerCheckEvery)
	defer ticker.Stop()
	for {
		remaining, err := tracker.pass(ctx, retirements)
		if err != nil && ctx.Err() == nil {
			c.logger.Warn("Retired consumer check failed", "error", err)
		}
		if !remaining && err == nil {
			return nil
		}
		select {
		case <-ctx.Done():
			return nil
		case <-ticker.C:
		}
	}
}
