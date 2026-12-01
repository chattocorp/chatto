package jobs

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"maps"
	"testing"
	"time"

	"github.com/nats-io/nats.go/jetstream"

	"github.com/chattocorp/chatto/pkg/events"
)

// testEffect returns an effect, its job consumer, and a source stream with an
// effect source whose consumer captures every source subject.
func testEffect(t *testing.T, handle events.DurableDeliveryHandler, options EffectOptions) (*Effect, *EffectSource, jetstream.Consumer, jetstream.Stream) {
	t.Helper()
	q, jobsConsumer := testQueue(t, Options{})
	stream := testSourceStream(t)
	effect := must(NewEffect(q, "work", stream, handle, options))
	return effect, testSource(t, stream, effect), jobsConsumer, stream
}

func testSourceStream(t *testing.T) jetstream.Stream {
	t.Helper()
	return must(testJS.CreateStream(t.Context(), jetstream.StreamConfig{Name: "SOURCE", Subjects: []string{"source.>"}, Storage: jetstream.MemoryStorage}))
}

func testSource(t *testing.T, stream jetstream.Stream, effects ...*Effect) *EffectSource {
	t.Helper()
	consumer := must(stream.CreateOrUpdateConsumer(t.Context(), jetstream.ConsumerConfig{Durable: "effect", AckPolicy: jetstream.AckExplicitPolicy, MaxDeliver: -1}))
	return must(NewEffectSource(consumer, effects, EffectSourceOptions{}))
}

// runSource runs source until the test ends.
func runSource(t *testing.T, source *EffectSource) {
	t.Helper()
	ctx, stop := context.WithCancel(t.Context())
	done := make(chan error, 1)
	go func() { done <- source.Run(ctx) }()
	t.Cleanup(func() { stop(); <-done })
}

func TestEffectRunsHandlerOnceForAcceptedSourceMessages(t *testing.T) {
	var handled []string
	done := make(chan struct{}, 4)
	effect, effectSource, jobsConsumer, source := testEffect(t, func(_ context.Context, d events.DurableDelivery) error {
		handled = append(handled, d.Subject+"="+string(d.Data))
		done <- struct{}{}
		return nil
	}, EffectOptions{MaxAttempts: 3, RetryDelay: time.Millisecond, Accept: func(d events.DurableDelivery) (bool, error) {
		return d.Subject == "source.wanted", nil
	}})
	ctx := t.Context()
	must(testJS.Publish(ctx, "source.ignored", []byte("a")))
	must(testJS.Publish(ctx, "source.wanted", []byte("b")))
	runSource(t, effectSource)
	runView(t, effect.queue)
	runWorker(t, effect.queue, jobsConsumer, effect.Handle, 1)
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("effect did not run")
	}
	// The view follows the stream; wait until it holds the job.
	var jobs []Job
	for deadline := time.Now().Add(5 * time.Second); len(jobs) == 0 && time.Now().Before(deadline); time.Sleep(10 * time.Millisecond) {
		jobs, _, _ = effect.queue.List(ctx, ListOptions{Limit: 10})
	}
	if len(jobs) != 1 || jobs[0].Type != effect.Type() {
		t.Fatalf("jobs = %+v, want one job for the accepted message", jobs)
	}
	awaitStatus(t, effect.queue, jobs[0].ID, Succeeded)
	if len(handled) != 1 || handled[0] != "source.wanted=b" {
		t.Fatalf("handled = %v", handled)
	}
	info := must(source.Info(ctx))
	if info.State.Msgs != 2 {
		t.Fatalf("source messages = %d", info.State.Msgs)
	}
}

func TestEffectHandleClassifiesSourceAndHandlerOutcomes(t *testing.T) {
	var result error
	var seen events.DurableDelivery
	effect, _, _, _ := testEffect(t, func(_ context.Context, d events.DurableDelivery) error {
		seen = d
		return result
	}, EffectOptions{MaxAttempts: 3, RetryDelay: time.Millisecond})
	ctx := t.Context()
	ack := must(testJS.Publish(ctx, "source.one", []byte("payload")))
	digest := sha256.Sum256([]byte("payload"))
	job := func(subject string, sequence uint64, digest []byte) Job {
		payload := must(json.Marshal(effectSource{Subject: subject, Sequence: sequence, DataSHA256: digest}))
		return Job{ID: "j", Payload: payload, Attempts: 2}
	}
	valid := job("source.one", ack.Sequence, digest[:])
	tests := []struct {
		name       string
		job        Job
		mayExpire  bool
		handlerErr error
		category   string // Empty means success; "retry" means a plain error.
	}{
		{name: "success", job: valid},
		{name: "retryable", job: valid, handlerErr: errors.New("temporary"), category: "retry"},
		{name: "terminated", job: valid, handlerErr: events.TerminateDelivery("bad", nil), category: "invalid_source"},
		{name: "invalid payload", job: Job{Payload: []byte{0xff}}, category: "invalid_payload"},
		{name: "subject mismatch", job: job("source.other", ack.Sequence, digest[:]), category: "source_mismatch"},
		{name: "replaced source", job: job("source.one", ack.Sequence, make([]byte, sha256.Size)), category: "source_mismatch"},
		{name: "missing source", job: job("source.one", ack.Sequence+1000, digest[:]), category: "source_missing"},
		{name: "expired source", job: job("source.one", ack.Sequence+1000, digest[:]), mayExpire: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result = tt.handlerErr
			effect.options.SourceMayExpire = tt.mayExpire
			err := effect.Handle(ctx, tt.job)
			switch tt.category {
			case "":
				noError(t, err)
			case "retry":
				if err == nil || errors.As(err, new(*Failure)) {
					t.Fatalf("Handle = %v, want a plain retryable error", err)
				}
			default:
				failure, ok := errors.AsType[*Failure](err)
				if !ok || failure.Category != tt.category || !failure.Permanent {
					t.Fatalf("Handle = %v, want permanent %s", err, tt.category)
				}
			}
		})
	}
	if seen.Subject != "source.one" || seen.StreamSequence != ack.Sequence || seen.NumDelivered != 2 || string(seen.Data) != "payload" {
		t.Fatalf("handler delivery = %+v", seen)
	}
}

func TestEffectSourceHandsEachMessageToTheEffectsThatSelectIt(t *testing.T) {
	q, _ := testQueue(t, Options{})
	stream := testSourceStream(t)
	ctx := t.Context()
	effect := func(kind string, filters ...string) *Effect {
		return must(NewEffect(q, kind, stream, func(context.Context, events.DurableDelivery) error { return nil }, EffectOptions{
			MaxAttempts: 1, RetryDelay: time.Millisecond, FilterSubjects: filters,
		}))
	}
	alpha := effect("alpha", "source.a", "source.shared")
	beta := effect("beta", "source.*.b", "source.shared")
	all := effect("all")
	runView(t, q)
	runSource(t, testSource(t, stream, alpha, beta, all))
	for _, subject := range []string{"source.a", "source.x.b", "source.shared", "source.none"} {
		must(testJS.Publish(ctx, subject, []byte(subject)))
	}
	want := map[string]int{"alpha": 2, "beta": 2, "all": 4}
	var counts map[string]int
	for deadline := time.Now().Add(5 * time.Second); time.Now().Before(deadline); time.Sleep(10 * time.Millisecond) {
		jobs, _, err := q.List(ctx, ListOptions{Limit: 20})
		noError(t, err)
		counts = map[string]int{}
		for _, job := range jobs {
			counts[job.Type]++
		}
		if maps.Equal(counts, want) {
			return
		}
	}
	t.Fatalf("jobs by type = %v, want %v", counts, want)
}

func TestNewEffectSourceRejectsMixedEffects(t *testing.T) {
	q, _ := testQueue(t, Options{})
	stream := testSourceStream(t)
	other := must(testJS.CreateStream(t.Context(), jetstream.StreamConfig{Name: "OTHER", Subjects: []string{"other.>"}, Storage: jetstream.MemoryStorage}))
	consumer := must(stream.CreateOrUpdateConsumer(t.Context(), jetstream.ConsumerConfig{Durable: "effect", AckPolicy: jetstream.AckExplicitPolicy}))
	effect := func(kind string, s jetstream.Stream) *Effect {
		return must(NewEffect(q, kind, s, func(context.Context, events.DurableDelivery) error { return nil }, EffectOptions{MaxAttempts: 1, RetryDelay: time.Millisecond}))
	}
	for name, effects := range map[string][]*Effect{
		"duplicate type": {effect("work", stream), effect("work", stream)},
		"two streams":    {effect("work", stream), effect("other", other)},
	} {
		if _, err := NewEffectSource(consumer, effects, EffectSourceOptions{}); err == nil {
			t.Errorf("%s: NewEffectSource succeeded", name)
		}
	}
}

// eventsDelivery returns the delivery of a stored fact with a delivery count.
func eventsDelivery(msg *jetstream.RawStreamMsg, delivered uint64) events.DurableDelivery {
	return events.DurableDelivery{Subject: msg.Subject, Data: msg.Data, StreamSequence: msg.Sequence, PublishedAt: msg.Time, NumDelivered: delivered}
}

func TestEffectSourceRunsHandoffsForTheirSubjects(t *testing.T) {
	q, _ := testQueue(t, Options{})
	stream := testSourceStream(t)
	ctx := t.Context()
	effect := must(NewEffect(q, "work", stream, func(context.Context, events.DurableDelivery) error { return nil }, EffectOptions{
		MaxAttempts: 1, RetryDelay: time.Millisecond, FilterSubjects: []string{"source.a"},
	}))
	handled := make(chan string, 4)
	handoff := must(NewHandoff("custom", []string{"source.b"}, func(_ context.Context, d events.DurableDelivery) error {
		handled <- d.Subject
		return nil
	}))
	consumer := must(stream.CreateOrUpdateConsumer(ctx, jetstream.ConsumerConfig{Durable: "effect", AckPolicy: jetstream.AckExplicitPolicy, MaxDeliver: -1}))
	runSource(t, must(NewEffectSource(consumer, []*Effect{effect}, EffectSourceOptions{Handoffs: []*Handoff{handoff}})))
	for _, subject := range []string{"source.a", "source.b"} {
		must(testJS.Publish(ctx, subject, nil))
	}
	select {
	case subject := <-handled:
		if subject != "source.b" {
			t.Fatalf("handoff received %s, want source.b", subject)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("handoff did not run")
	}
	select {
	case subject := <-handled:
		t.Fatalf("handoff also received %s", subject)
	case <-time.After(100 * time.Millisecond):
	}
	if _, err := NewEffectSource(consumer, []*Effect{effect}, EffectSourceOptions{Handoffs: []*Handoff{must(NewHandoff("work", []string{"source.b"}, func(context.Context, events.DurableDelivery) error { return nil }))}}); err == nil {
		t.Fatal("a handoff with the name of an effect was accepted")
	}
}

// A handoff that rejects a message does not stop another handoff of the same
// message.
func TestEffectSourceRejectionIsLocalToItsHandoff(t *testing.T) {
	q, _ := testQueue(t, Options{})
	stream := testSourceStream(t)
	ctx := t.Context()
	effect := must(NewEffect(q, "work", stream, func(context.Context, events.DurableDelivery) error { return nil }, EffectOptions{
		MaxAttempts: 1, RetryDelay: time.Millisecond, FilterSubjects: []string{"source.none"},
	}))
	rejecting := must(NewHandoff("rejecting", []string{"source.shared"}, func(context.Context, events.DurableDelivery) error {
		return events.TerminateDelivery("invalid", errors.New("invalid"))
	}))
	handled := make(chan struct{}, 1)
	accepting := must(NewHandoff("accepting", []string{"source.shared"}, func(context.Context, events.DurableDelivery) error {
		handled <- struct{}{}
		return nil
	}))
	consumer := must(stream.CreateOrUpdateConsumer(ctx, jetstream.ConsumerConfig{Durable: "effect", AckPolicy: jetstream.AckExplicitPolicy, MaxDeliver: -1}))
	runSource(t, must(NewEffectSource(consumer, []*Effect{effect}, EffectSourceOptions{Handoffs: []*Handoff{rejecting, accepting}})))
	must(testJS.Publish(ctx, "source.shared", nil))
	select {
	case <-handled:
	case <-time.After(5 * time.Second):
		t.Fatal("the second handoff did not run after the first rejected the message")
	}
}
