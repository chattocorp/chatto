package events

import (
	"context"
	"time"

	"github.com/nats-io/nats.go"
)

// ProjectionSourceChecks shares stream metadata reads across projectors.
// Create one group per stream per application instance. Only the metadata
// is shared. Each projector keeps its own last matching sequence.
type ProjectionSourceChecks struct {
	resolve StreamIdentityResolver
	epoch   time.Time
	gate    chan struct{}
	latest  sourceSample
}

// NewProjectionSourceChecks aligns the periodic checks of projectors that
// start at different times. resolve identifies the stream incarnation.
func NewProjectionSourceChecks(resolve StreamIdentityResolver) *ProjectionSourceChecks {
	if resolve == nil {
		panic("events: source checks require a stream identity resolver")
	}
	return &ProjectionSourceChecks{resolve: resolve, epoch: time.Now(), gate: make(chan struct{}, 1)}
}

type sourceVersion struct {
	conn                   *nats.Conn
	reconnects             uint64
	name, identity, leader string
	created                time.Time
	last, messages         uint64
}

type sourceSample struct {
	version sourceVersion
	at      time.Time
}

func (v sourceVersion) connected() bool {
	return v.conn.IsConnected() && v.conn.Stats().Reconnects == v.reconnects
}

// sample serializes only metadata lookups. A cancelled reader releases the
// gate so another projector can retry with its own context.
func (s *ProjectionSourceChecks) sample(ctx context.Context, p *Projector, round time.Time) sourceSample {
	// Direct reads can come from a lagging replica. Never keep such a
	// target across checks, even when the stream leader reports no change.
	config := p.stream.CachedInfo().Config
	if config.AllowDirect {
		return sourceSample{}
	}
	select {
	case s.gate <- struct{}{}:
		defer func() { <-s.gate }()
	case <-ctx.Done():
		return sourceSample{}
	}
	// The gate can become available at the same time as the deadline.
	if ctx.Err() != nil {
		return sourceSample{}
	}
	conn := p.js.Conn()
	v := s.latest.version
	if !s.latest.at.Before(round) && v.conn == conn && v.name == config.Name && v.connected() {
		return s.latest
	}

	v = sourceVersion{conn: conn, reconnects: conn.Stats().Reconnects, name: config.Name}
	at := time.Now()
	info, err := p.freshStreamInfo(ctx)
	if err != nil || info.Config.AllowDirect || !v.connected() {
		return sourceSample{}
	}
	v.identity, err = resolveProjectionStreamIdentity(info, s.resolve)
	if err != nil {
		return sourceSample{}
	}
	if info.Cluster != nil {
		v.leader = info.Cluster.Leader
		if v.leader == "" {
			return sourceSample{}
		}
	}
	v.created = info.Created
	// Appends advance LastSeq. Without an append, a deletion, expiry or
	// purge reduces Msgs even when the last sequence does not change.
	v.last, v.messages = info.State.LastSeq, info.State.Msgs
	s.latest = sourceSample{version: v, at: at}
	return s.latest
}

// The version and matching target travel together. Concurrent lookups can
// finish in either order. An older version only causes another exact lookup.
type sourceCheck struct {
	version sourceVersion
	target  projectionTarget
}

// Bound the gate wait and metadata read together. Leave at least half of
// a short caller deadline for the exact lookup and the wait for application.
func sourceSampleContext(ctx context.Context) (context.Context, context.CancelFunc) {
	budget := time.Second
	if deadline, ok := ctx.Deadline(); ok {
		budget = min(budget, time.Until(deadline)/2)
	}
	return context.WithTimeout(ctx, budget)
}

func (p *Projector) checkSource(ctx context.Context, round time.Time) error {
	sampleCtx, cancel := sourceSampleContext(ctx)
	defer cancel()
	target, checkedAt, err := p.resolveTarget(ctx, sampleCtx, round)
	if err == nil {
		p.observeSource(target.seq, checkedAt)
	}
	return err
}

func (p *Projector) resolveTarget(ctx, sampleCtx context.Context, since time.Time) (projectionTarget, time.Time, error) {
	var sample sourceSample
	if p.sourceChecks != nil {
		sample = p.sourceChecks.sample(sampleCtx, p, since)
	}
	if err := ctx.Err(); err != nil {
		return projectionTarget{}, time.Time{}, err
	}
	if !sample.at.IsZero() {
		p.mu.Lock()
		previous := p.checkedSource
		p.mu.Unlock()
		if sample.version == previous.version {
			return previous.target, sample.at, nil
		}
	}

	// Read metadata BEFORE the exact target. An append between the two
	// reads must force a new lookup next time. An inconclusive sample
	// or a cancelled caller must not evict another caller's valid pair.
	target, err := p.currentTarget(ctx)
	if err == nil && !sample.at.IsZero() && sample.version.connected() {
		p.mu.Lock()
		p.checkedSource = sourceCheck{version: sample.version, target: target}
		p.mu.Unlock()
	}
	return target, time.Now(), err
}
