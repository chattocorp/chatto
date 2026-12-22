package jobs

import (
	"bytes"
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"time"

	"github.com/nats-io/nats.go/jetstream"

	"github.com/chattocorp/chatto/pkg/events"
)

// EffectOptions is the queue policy of one effect type.
type EffectOptions struct {
	// NotBefore reads the earliest execution time from a durable source.
	NotBefore func(events.DurableDelivery) (time.Time, error)
	// MaxAttempts is the automatic attempt budget. It must be positive.
	MaxAttempts uint32
	// RetryDelay is the first backoff delay, at least one millisecond.
	RetryDelay time.Duration
	// SourceMayExpire means that stream limits can remove a source message
	// before its job runs, and that another process owns that outcome. The job
	// then succeeds without work. Otherwise a missing source fails the job.
	SourceMayExpire bool
	// FilterSubjects selects the source messages of this effect when one
	// EffectSource serves several effects. Empty selects every message of the
	// source. The source consumer must deliver every subject that a filter
	// selects.
	FilterSubjects []string
	// Accept selects the source messages that need a job, after
	// FilterSubjects. Nil accepts every message. Rejected messages get no job.
	// An error retries the source message.
	Accept func(events.DurableDelivery) (bool, error)
	// Logger receives failed attempts. Nil discards them. Handler errors
	// follow the DurableDeliveryHandler contract and must not contain secrets
	// or personal data.
	Logger *slog.Logger
}

// Effect runs an existing durable effect as a job type. An EffectSource hands
// it the messages of a durable consumer: it acknowledges a source message only
// after the queue accepts a job for it. The job stores only the source
// subject, sequence, and a message digest. Each attempt reads the message
// again and runs the unchanged handler, so its fences and idempotency checks
// stay in place.
type Effect struct {
	queue   *Queue
	kind    string
	stream  jetstream.Stream
	handle  events.DurableDeliveryHandler
	options EffectOptions
	logger  *slog.Logger
}

// NewEffect binds handle to the queue as job type kind. stream is the stream
// of the source messages; the job identity includes its name. Register Handle
// with Queue.Work under the same type, and give the effect to an
// EffectSource.
func NewEffect(queue *Queue, kind string, stream jetstream.Stream, handle events.DurableDeliveryHandler, options EffectOptions) (*Effect, error) {
	if queue == nil || stream == nil || handle == nil {
		panic("jobs: effect requires a queue, a stream, and a handler")
	}
	if !safeToken.MatchString(kind) || options.MaxAttempts == 0 || options.RetryDelay < time.Millisecond || slices.Contains(options.FilterSubjects, "") {
		return nil, errors.New("jobs: invalid effect options")
	}
	logger := options.Logger
	if logger == nil {
		logger = slog.New(slog.DiscardHandler)
	}
	return &Effect{queue: queue, kind: kind, stream: stream, handle: handle, options: options, logger: logger}, nil
}

// Type returns the job type of this effect.
func (e *Effect) Type() string { return e.kind }

// FilterSubjects returns the subject filters of this effect. The consumer of
// its source must deliver these subjects.
func (e *Effect) FilterSubjects() []string { return slices.Clone(e.options.FilterSubjects) }

// selects reports whether a source message on subject is for this effect.
func (e *Effect) selects(subject string) bool {
	if len(e.options.FilterSubjects) == 0 {
		return true
	}
	return slices.ContainsFunc(e.options.FilterSubjects, func(filter string) bool {
		return events.SubjectMatchesFilter(filter, subject)
	})
}

// Enqueue hands one source message to the queue. It returns nil when the queue
// has the job, or when the effect does not select the message. An EffectSource
// calls it for each message. An application that runs its own consumer can call
// it for a message that it cannot process now. Acknowledge the message only
// after Enqueue returns nil. Repeated calls for one message accept one job.
func (e *Effect) Enqueue(ctx context.Context, d events.DurableDelivery) error {
	if !e.selects(d.Subject) {
		return nil
	}
	if e.options.Accept != nil {
		accepted, err := e.options.Accept(d)
		if err != nil || !accepted {
			return err
		}
	}
	var notBefore time.Time
	if e.options.NotBefore != nil {
		at, err := e.options.NotBefore(d)
		if err != nil {
			return err
		}
		notBefore = at
	}
	digest := sha256.Sum256(d.Data)
	payload, err := json.Marshal(effectSource{Subject: d.Subject, Sequence: d.StreamSequence, DataSHA256: digest[:]})
	if err != nil {
		return err
	}
	// The digest keeps identities distinct when a recreated stream reuses
	// sequence numbers. Redelivery of the same message keeps the same identity.
	source := fmt.Sprintf("%s:%d:%x", e.stream.CachedInfo().Config.Name, d.StreamSequence, digest)
	return e.queue.Enqueue(ctx, Spec{
		NotBefore: notBefore, ID: ID(e.kind, source), Type: e.kind, Payload: payload,
		MaxAttempts: e.options.MaxAttempts, RetryDelay: e.options.RetryDelay,
	})
}

// Handoff is a custom handoff of an EffectSource. It accepts the work of a
// selected source message in its own way, for example a job with an
// application payload. It must accept the work before it returns, and accept
// it only once, because the source can deliver a message again.
type Handoff struct {
	name    string
	filters []string
	handle  events.DurableDeliveryHandler
}

// NewHandoff returns a handoff with a name that is unique in its source.
// filterSubjects selects its source messages and must not be empty. handle
// returns an error to receive the message again, or an error from
// events.TerminateDelivery to reject the message for this handoff only.
func NewHandoff(name string, filterSubjects []string, handle events.DurableDeliveryHandler) (*Handoff, error) {
	if handle == nil {
		panic("jobs: handoff requires a handler")
	}
	if !safeToken.MatchString(name) || len(filterSubjects) == 0 || slices.Contains(filterSubjects, "") {
		return nil, errors.New("jobs: invalid handoff")
	}
	return &Handoff{name: name, filters: slices.Clone(filterSubjects), handle: handle}, nil
}

// FilterSubjects returns the subject filters of this handoff. The consumer of
// its source must deliver these subjects.
func (h *Handoff) FilterSubjects() []string { return slices.Clone(h.filters) }

func (h *Handoff) selects(subject string) bool {
	return slices.ContainsFunc(h.filters, func(filter string) bool {
		return events.SubjectMatchesFilter(filter, subject)
	})
}

// EffectSourceOptions configures the handoff of an EffectSource.
type EffectSourceOptions struct {
	// Handoffs are further handoffs of the source, for jobs whose payload is
	// not a reference to the source message.
	Handoffs []*Handoff
	// Concurrency bounds concurrent handoffs. Zero selects eight.
	Concurrency int
	// Logger receives handoff diagnostics. Nil discards them.
	Logger *slog.Logger
}

// EffectSource hands the messages of one durable consumer to one or more
// effects of the same stream. One consumer for several effects saves the
// replicated consumer state of each further effect. For each message, it
// enqueues one job for each effect that selects the message, and then
// acknowledges the message. A failed enqueue returns the message; on
// redelivery, the jobs that were already accepted keep their identity, so the
// queue does not accept them again.
type EffectSource struct {
	worker *events.DurableWorker
}

// NewEffectSource binds consumer to effects. All effects must use the stream
// of consumer and have distinct types. The application owns the consumer: its
// filter must deliver every subject that an effect selects. Run the source
// until shutdown.
func NewEffectSource(consumer jetstream.Consumer, effects []*Effect, options EffectSourceOptions) (*EffectSource, error) {
	if consumer == nil || len(effects) == 0 || slices.Contains(effects, nil) {
		panic("jobs: effect source requires a consumer and effects")
	}
	if slices.Contains(options.Handoffs, nil) {
		panic("jobs: effect source handoffs must not be nil")
	}
	kinds := make(map[string]bool, len(effects)+len(options.Handoffs))
	for _, effect := range effects {
		if kinds[effect.kind] || effect.stream.CachedInfo().Config.Name != effects[0].stream.CachedInfo().Config.Name {
			return nil, errors.New("jobs: effects of one source need distinct types and one stream")
		}
		kinds[effect.kind] = true
	}
	for _, handoff := range options.Handoffs {
		if kinds[handoff.name] {
			return nil, errors.New("jobs: handoffs of one source need distinct names")
		}
		kinds[handoff.name] = true
	}
	handoffs := slices.Clone(options.Handoffs)
	logger := options.Logger
	if logger == nil {
		logger = slog.New(slog.DiscardHandler)
	}
	effects = slices.Clone(effects)
	// handOff applies the result of one effect or handoff. A termination
	// rejects the message only for that effect or handoff, so the others of
	// the message still run. Any other error returns the message; the effects
	// and handoffs that already accepted their work accept it only once.
	handOff := func(name string, err error) error {
		if err == nil {
			return nil
		}
		if reason, terminated := events.TerminationReason(err); terminated {
			logger.Warn("Handoff rejected a source message", "handoff", name, "reason", reason, "error", err)
			return nil
		}
		return fmt.Errorf("hand off to %s: %w", name, err)
	}
	worker, err := events.NewDurableWorker(consumer, func(ctx context.Context, d events.DurableDelivery) error {
		for _, effect := range effects {
			if err := handOff(effect.kind, effect.Enqueue(ctx, d)); err != nil {
				return err
			}
		}
		for _, handoff := range handoffs {
			if !handoff.selects(d.Subject) {
				continue
			}
			if err := handOff(handoff.name, handoff.handle(ctx, d)); err != nil {
				return err
			}
		}
		return nil
	}, events.DurableWorkerOptions{
		MaxConcurrent: cmp.Or(options.Concurrency, 8),
		RetryDelay:    5 * time.Second,
		Logger:        logger,
	})
	if err != nil {
		return nil, fmt.Errorf("jobs: configure effect source: %w", err)
	}
	return &EffectSource{worker: worker}, nil
}

// Run hands source messages to the queue until cancellation. The queue's
// workers perform the effects.
func (s *EffectSource) Run(ctx context.Context) error {
	return s.worker.Run(ctx)
}

// Handle is the queue handler of this effect. A handler error created with
// events.TerminateDelivery fails the job permanently; other errors use the
// automatic retry budget and the backoff of the queue. A delay from
// events.RetryDeliveryAfter has no effect.
func (e *Effect) Handle(ctx context.Context, job Job) error {
	ref := new(effectSource)
	if err := json.Unmarshal(job.Payload, ref); err != nil || ref.Subject == "" || ref.Sequence == 0 {
		return &Failure{Category: "invalid_payload", Permanent: true}
	}
	msg, err := e.stream.GetMsg(ctx, ref.Sequence)
	if errors.Is(err, jetstream.ErrMsgNotFound) {
		if e.options.SourceMayExpire {
			return nil
		}
		return &Failure{Category: "source_missing", Permanent: true}
	}
	if err != nil {
		return err
	}
	if digest := sha256.Sum256(msg.Data); msg.Subject != ref.Subject || !bytes.Equal(digest[:], ref.DataSHA256) {
		return &Failure{Category: "source_mismatch", Permanent: true}
	}
	err = e.handle(ctx, events.DurableDelivery{
		Subject:        msg.Subject,
		Data:           msg.Data,
		StreamSequence: msg.Sequence,
		PublishedAt:    msg.Time,
		NumDelivered:   uint64(job.Attempts),
	})
	if err == nil || ctx.Err() != nil {
		return err
	}
	reason, terminated := events.TerminationReason(err)
	e.logger.Warn("Effect job attempt failed", "job_type", e.kind, "job_id", job.ID, "attempt", job.Attempts, "terminated", terminated, "reason", reason, "error", err)
	if terminated {
		return &Failure{Category: "invalid_source", Permanent: true}
	}
	return err
}
