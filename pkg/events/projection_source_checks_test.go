package events

import (
	"context"
	"errors"
	"testing"
	"testing/synctest"
	"time"

	"github.com/nats-io/nats.go"
	"github.com/nats-io/nats.go/jetstream"
)

func testSourceChecks() *ProjectionSourceChecks {
	return NewProjectionSourceChecks(func(info *jetstream.StreamInfo) (string, error) {
		return info.Config.Name, nil
	})
}

func TestSharedSourceChecksOnlyShareMetadata(t *testing.T) {
	nc := startTestNATS(t)
	js := must(jetstream.New(nc))
	ctx := t.Context()
	stream := must(js.CreateStream(ctx, jetstream.StreamConfig{Name: "CHECKS", Subjects: []string{"evt.>"}}))
	group := testSourceChecks()
	projector := func(subject string) *Projector {
		p := statusProjector(time.Minute)
		p.js, p.stream, p.sourceChecks = js, stream, group
		p.subjects = []string{subject}
		return p
	}
	a, b := projector("evt.a"), projector("evt.b")
	check := func(wantReads, wantA, wantB uint64) {
		t.Helper()
		before := nc.Stats().OutMsgs
		round := time.Now()
		done := make(chan error, 1)
		go func() { done <- a.checkSource(ctx, round) }()
		secondErr := b.checkSource(ctx, round)
		if err := <-done; err != nil {
			t.Fatal(err)
		}
		if secondErr != nil {
			t.Fatal(secondErr)
		}
		if got := nc.Stats().OutMsgs - before; got != wantReads {
			t.Fatalf("round sent %d requests, want %d", got, wantReads)
		}
		if x, y := a.Status().ObservedSeq, b.Status().ObservedSeq; x != wantA || y != wantB {
			t.Fatalf("targets = %d, %d, want %d, %d", x, y, wantA, wantB)
		}
	}
	must(js.Publish(ctx, "evt.a", nil))
	check(3, 1, 0) // one metadata read plus two exact lookups
	last := a.Status().LastSourceCheckAt
	check(1, 1, 0)
	if x, y := a.Status().LastSourceCheckAt, b.Status().LastSourceCheckAt; !x.After(last) || !x.Equal(y) {
		t.Fatalf("idle projectors did not report the same fresh sample: %v and %v", x, y)
	}
	if !a.statusAt(time.Now().Add(time.Hour)).Stalled || b.statusAt(time.Now().Add(time.Hour)).Stalled {
		t.Fatal("only the undelivered matching event should cause a stall")
	}

	must(js.Publish(ctx, "evt.b", nil))
	if got := must(b.CurrentTargetSeq(ctx)); got != 2 {
		t.Fatalf("explicit target = %d", got)
	}
	check(3, 1, 2)
	must(js.Publish(ctx, "evt.other", nil))
	check(3, 1, 2)
	// Deleting a matching event in the middle preserves the stream tail.
	if err := stream.DeleteMsg(ctx, 2); err != nil {
		t.Fatal(err)
	}
	check(3, 1, 0)
	check(1, 1, 0)

	connected := nc.StatusChanged(nats.CONNECTED)
	if err := nc.ForceReconnect(); err != nil {
		t.Fatal(err)
	}
	select {
	case <-connected:
	case <-time.After(5 * time.Second):
		t.Fatal("no reconnect")
	}
	check(3, 1, 0)
}

type checkStream struct {
	jetstream.Stream
	info   *jetstream.StreamInfo
	seq    uint64
	reads  int
	err    error
	onRead func()
}

func (s *checkStream) CachedInfo() *jetstream.StreamInfo { return s.info }
func (s *checkStream) GetLastMsgForSubject(context.Context, string) (*jetstream.RawStreamMsg, error) {
	s.reads++
	if s.onRead != nil {
		s.onRead()
	}
	return &jetstream.RawStreamMsg{Sequence: s.seq}, s.err
}

type checkJS struct {
	jetstream.JetStream
	stream *checkStream
	err    error
}

func (js *checkJS) Stream(context.Context, string) (jetstream.Stream, error) {
	return js.stream, js.err
}

func TestSourceChecksInvalidateUncertainTargets(t *testing.T) {
	info := &jetstream.StreamInfo{Config: jetstream.StreamConfig{Name: "CHECKS"}, Created: time.Now(), Cluster: &jetstream.ClusterInfo{Leader: "A"}}
	stream := &checkStream{info: info, seq: 7}
	js := &checkJS{JetStream: must(jetstream.New(startTestNATS(t))), stream: stream}
	p := statusProjector(time.Minute)
	identity := "first"
	p.js, p.stream, p.subjects = js, stream, []string{"evt.a"}
	p.sourceChecks = NewProjectionSourceChecks(func(*jetstream.StreamInfo) (string, error) { return identity, nil })
	check := func(wantReads int) {
		t.Helper()
		before := stream.reads
		if err := p.checkSource(t.Context(), time.Now()); err != nil {
			t.Fatal(err)
		}
		if got := stream.reads - before; got != wantReads || p.Status().ObservedSeq != stream.seq {
			t.Fatalf("exact reads = %d, target = %d, want %d, %d", got, p.Status().ObservedSeq, wantReads, stream.seq)
		}
	}
	check(1)
	check(0)
	identity = "replacement"
	check(1)
	info.Cluster.Leader = ""
	check(1)
	check(1)
	info.Cluster.Leader = "B"
	check(1)
	info.Created = info.Created.Add(time.Hour)
	stream.seq = 3
	// An append during the exact lookup must invalidate the next check.
	stream.onRead = func() { info.State.LastSeq++ }
	check(1)
	stream.onRead = nil
	check(1)
	check(0)

	js.err = errors.New("metadata unavailable")
	check(1) // exact fallback
	js.err = nil
	check(0) // the last version is still valid
	last := p.Status().LastSourceCheckAt
	js.err = errors.New("metadata unavailable")
	stream.err = errors.New("lookup failed")
	if err := p.checkSource(t.Context(), time.Now()); !errors.Is(err, stream.err) || !last.Equal(p.Status().LastSourceCheckAt) {
		t.Fatalf("failed check: err %v, last success %v", err, p.Status().LastSourceCheckAt)
	}
	js.err, stream.err = nil, nil
	check(0)
	info.Config.AllowDirect = true
	check(1)
	check(1)

	// A grouped wait must also bypass the pair for direct reads or
	// when the caller has opted out of source checks.
	p.advance(stream.seq)
	for _, group := range []*ProjectionSourceChecks{p.sourceChecks, nil} {
		p.sourceChecks = group
		info.Config.AllowDirect = group != nil
		before := stream.reads
		if err := WaitForProjectionsCurrent(t.Context(), p); err != nil {
			t.Fatal(err)
		}
		if stream.reads != before+1 {
			t.Fatal("grouped wait skipped the exact lookup")
		}
	}
}

type blockedMetadata struct {
	jetstream.JetStream
	started chan struct{}
}

func (js blockedMetadata) Stream(ctx context.Context, _ string) (jetstream.Stream, error) {
	close(js.started)
	<-ctx.Done()
	return nil, ctx.Err()
}

func TestSharedSourceChecksSurviveReaderCancellation(t *testing.T) {
	js := must(jetstream.New(startTestNATS(t)))
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	stream := must(js.CreateStream(ctx, jetstream.StreamConfig{Name: "CHECKS", Subjects: []string{"evt.>"}}))
	group := testSourceChecks()
	blocked := blockedMetadata{JetStream: js, started: make(chan struct{})}
	a := &Projector{js: blocked, stream: stream, sourceChecks: group, subjects: []string{"evt.a"}}
	b := &Projector{js: js, stream: stream, sourceChecks: group, subjects: []string{"evt.b"}}
	round := time.Now()
	reader, stop := context.WithCancel(ctx)
	defer stop()
	done := make(chan error, 1)
	go func() { done <- a.checkSource(reader, round) }()
	select {
	case <-blocked.started:
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	waiter, abandon := context.WithCancel(ctx)
	abandon()
	if err := b.checkSource(waiter, round); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled waiter: %v", err)
	}
	stop()
	if err := b.checkSource(ctx, round); err != nil || b.checkedSource.version.conn == nil {
		t.Fatalf("second reader did not obtain its own sample: %v", err)
	}
	if err := <-done; !errors.Is(err, context.Canceled) || !a.Status().LastSourceCheckAt.IsZero() {
		t.Fatalf("cancelled reader: %v", err)
	}
}

func TestWaitForProjectionsCurrentChecksFreshTargets(t *testing.T) {
	ctx := waitTestContext(t)
	nc := startTestNATS(t)
	js := must(jetstream.New(nc))
	stream := must(js.CreateStream(ctx, jetstream.StreamConfig{Name: "CHECKS", Subjects: []string{"evt.>"}}))
	group := testSourceChecks()
	projector := func(name string) *Projector {
		p := statusProjector(time.Minute)
		p.js, p.stream, p.sourceChecks = js, stream, group
		p.consumerName, p.subjects = name, []string{"evt." + name}
		return p
	}
	a, b := projector("a"), projector("b")
	wait := func(want uint64) {
		t.Helper()
		before := nc.Stats().OutMsgs
		if err := WaitForProjectionsCurrent(ctx, a, b); err != nil {
			t.Fatal(err)
		}
		if got := nc.Stats().OutMsgs - before; got != want {
			t.Fatalf("sent %d requests, want %d", got, want)
		}
	}
	wait(3)
	wait(1)
	cancelled, cancel := context.WithCancel(ctx)
	cancel()
	if err := WaitForProjectionsCurrent(cancelled, a); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled wait: %v", err)
	}
	wait(1)

	// A periodic sample taken before this append cannot satisfy the wait.
	if err := a.checkSource(ctx, time.Now()); err != nil {
		t.Fatal(err)
	}
	last := a.Status().LastSourceCheckAt
	must(js.Publish(ctx, "evt.a", nil))
	done := make(chan error, 1)
	go func() { done <- WaitForProjectionsCurrent(ctx, a, b) }()
	waitForWaiters(t, a, 1)
	requireNotDone(t, done, "group wait")
	if got := a.Status().ObservedSeq; got != 0 {
		t.Fatalf("group wait changed periodic observation to %d", got)
	}
	a.advance(1)
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if !a.Status().LastSourceCheckAt.Equal(last) || !b.Status().LastSourceCheckAt.IsZero() {
		t.Fatal("explicit wait updated periodic health")
	}
	wait(1)
	must(js.Publish(ctx, "evt.other", nil))
	wait(3)

	// The delivered event remains part of the wait after deletion, even
	// when another check has cached an empty target.
	must(js.Publish(ctx, "evt.b", nil))
	b.observeDelivered(3)
	if err := stream.DeleteMsg(ctx, 3); err != nil {
		t.Fatal(err)
	}
	if err := b.checkSource(ctx, time.Now()); err != nil {
		t.Fatal(err)
	}
	go func() { done <- WaitForProjectionsCurrent(ctx, a, b) }()
	waitForWaiters(t, b, 1)
	b.fail(3, errors.New("apply failed"))
	if err := <-done; !errors.Is(err, ErrProjectionFailed) {
		t.Fatalf("failed projection: %v", err)
	}
}

func TestWaitForProjectionsCurrentBoundsMetadata(t *testing.T) {
	js := must(jetstream.New(startTestNATS(t)))
	for _, timeout := range []time.Duration{0, 400 * time.Millisecond} {
		synctest.Test(t, func(t *testing.T) {
			ctx := t.Context()
			want := time.Second
			if timeout > 0 {
				var cancel context.CancelFunc
				ctx, cancel = context.WithTimeout(ctx, timeout)
				defer cancel()
				want = timeout / 2
			}
			group := testSourceChecks()
			blocked := blockedMetadata{JetStream: js, started: make(chan struct{})}
			projector := func(name string) (*Projector, *checkStream) {
				stream := &checkStream{info: &jetstream.StreamInfo{Config: jetstream.StreamConfig{Name: "CHECKS"}}}
				p := statusProjector(time.Minute)
				p.js, p.stream, p.sourceChecks = blocked, stream, group
				p.consumerName, p.subjects = name, []string{"evt." + name}
				return p, stream
			}
			a, first := projector("a")
			b, second := projector("b")
			start := time.Now()
			if err := WaitForProjectionsCurrent(ctx, a, b); err != nil {
				t.Fatal(err)
			}
			if elapsed := time.Since(start); elapsed != want || first.reads != 1 || second.reads != 1 {
				t.Fatalf("fallback after %s with %d and %d reads, want %s and one each", elapsed, first.reads, second.reads, want)
			}
		})
	}
}

func TestWaitForProjectionsCurrentDuringPeriodicCheck(t *testing.T) {
	ctx := waitTestContext(t)
	nc := startTestNATS(t)
	js := must(jetstream.New(nc))
	stream := must(js.CreateStream(ctx, jetstream.StreamConfig{Name: "CHECKS", Subjects: []string{"evt.>"}}))
	p := statusProjector(time.Minute)
	p.js, p.stream, p.consumerName, p.subjects = js, stream, "a", []string{"evt.a"}
	// Prime the empty target. Hold the next metadata response while
	// a write commits. The old sample must not satisfy the later wait.
	p.sourceChecks = testSourceChecks()
	if err := WaitForProjectionsCurrent(ctx, p); err != nil {
		t.Fatal(err)
	}
	read, release := make(chan struct{}), make(chan struct{})
	p.sourceChecks.resolve = func(info *jetstream.StreamInfo) (string, error) {
		if info.State.LastSeq == 0 {
			close(read)
			select {
			case <-release:
			case <-ctx.Done():
				return "", ctx.Err()
			}
		}
		return info.Config.Name, nil
	}
	periodic := make(chan error, 1)
	go func() { periodic <- p.checkSource(ctx, time.Now()) }()
	select {
	case <-read:
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	must(js.Publish(ctx, "evt.a", nil))
	done := make(chan error, 1)
	go func() { done <- WaitForProjectionsCurrent(ctx, p) }()
	close(release)
	if err := <-periodic; err != nil {
		t.Fatal(err)
	}
	waitForWaiters(t, p, 1)
	p.advance(1)
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}
