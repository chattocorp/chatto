package core

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/nats-io/nats.go/jetstream"
)

const (
	// retiredConsumerGrace is the age of a replacement consumer from which
	// replicas delete the consumers that it replaces. A rolling or blue/green
	// upgrade ends well before this, so no replica of an earlier version still
	// uses them. A replica of an earlier version fails when its consumer
	// disappears, and on restart it creates the consumer again.
	retiredConsumerGrace = 15 * time.Minute
	// retiredConsumerCheckEvery is the time between two retirement passes in
	// each replica. For each retirement, a pass reads the replacement info and,
	// after the grace period, sends one delete request for each retired
	// consumer: at most 16 JetStream API requests for the two retirements.
	// Passes continue for the process lifetime, so they also remove consumers
	// that an earlier version created again.
	retiredConsumerCheckEvery = 5 * time.Minute
)

// consumerRetirement names durable consumers that a replacement consumer on the
// same stream replaced. Deleting them skips the rollback window of ADR-069 on
// purpose (ADR-123): an earlier version creates them again at their configured
// start, and its idempotent handlers repeat retained work.
type consumerRetirement struct {
	stream      jetstream.Stream
	names       []string
	replacement jetstream.Consumer
}

// replacementSettled reports whether the replacement consumer is older than
// retiredConsumerGrace, by the server clock of info.
func replacementSettled(info *jetstream.ConsumerInfo) bool {
	return info.TimeStamp.Sub(info.Created) >= retiredConsumerGrace
}

// deleteRetiredConsumers deletes the consumers of r. An absent consumer counts
// as deleted.
func deleteRetiredConsumers(ctx context.Context, r consumerRetirement) error {
	for _, name := range r.names {
		if err := r.stream.DeleteConsumer(ctx, name); err != nil && !errors.Is(err, jetstream.ErrConsumerNotFound) {
			return fmt.Errorf("delete retired consumer %s: %w", name, err)
		}
	}
	return nil
}

// retiredConsumers lists the consumer retirements of this version.
func (c *ChattoCore) retiredConsumers() []consumerRetirement {
	return []consumerRetirement{
		{stream: c.storage.serverEvtStream, names: retiredEffectConsumerNames, replacement: c.effectHandoffConsumer},
		{stream: c.storage.jobsStream, names: retiredCleanupJobConsumerNames, replacement: c.jobConsumers[jobTypeAssetCleanup]},
	}
}

// runConsumerRetirement deletes retired consumers once their replacement is
// older than retiredConsumerGrace. A failed pass is logged and repeated; it
// never stops the server.
func (c *ChattoCore) runConsumerRetirement(ctx context.Context) error {
	retirements := c.retiredConsumers()
	ticker := time.NewTicker(retiredConsumerCheckEvery)
	defer ticker.Stop()
	for {
		for _, r := range retirements {
			info, err := currentConsumerInfo(ctx, c.js, r.replacement)
			switch {
			case err != nil:
				if ctx.Err() == nil {
					c.logger.Warn("Read replacement consumer failed", "consumer", r.replacement.CachedInfo().Name, "error", err)
				}
			case replacementSettled(info):
				if err := deleteRetiredConsumers(ctx, r); err != nil && ctx.Err() == nil {
					c.logger.Warn("Delete retired consumers failed", "error", err)
				}
			}
		}
		select {
		case <-ctx.Done():
			return nil
		case <-ticker.C:
		}
	}
}
