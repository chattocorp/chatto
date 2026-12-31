package events

import (
	"context"
	"errors"
	"testing"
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
	var first, second sourceCheck
	check := func(wantReads, wantA, wantB uint64) {
		t.Helper()
		before := nc.Stats().OutMsgs
		round := time.Now()
		done := make(chan error, 1)
		go func() { done <- a.checkSource(ctx, round, &first) }()
		secondErr := b.checkSource(ctx, round, &second)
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
	var previous sourceCheck
	check := func(wantReads int) {
		t.Helper()
		before := stream.reads
		if err := p.checkSource(t.Context(), time.Now(), &previous); err != nil {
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
	check(1) // establish a new pair
	check(0)
	last := p.Status().LastSourceCheckAt
	js.err = errors.New("metadata unavailable")
	stream.err = errors.New("lookup failed")
	if err := p.checkSource(t.Context(), time.Now(), &previous); !errors.Is(err, stream.err) || !last.Equal(p.Status().LastSourceCheckAt) {
		t.Fatalf("failed check: err %v, last success %v", err, p.Status().LastSourceCheckAt)
	}
	js.err, stream.err = nil, nil
	check(1)
	info.Config.AllowDirect = true
	check(1)
	check(1)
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
	go func() { done <- a.checkSource(reader, round, &sourceCheck{}) }()
	select {
	case <-blocked.started:
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	waiter, abandon := context.WithCancel(ctx)
	abandon()
	if err := b.checkSource(waiter, round, &sourceCheck{}); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled waiter: %v", err)
	}
	stop()
	var previous sourceCheck
	if err := b.checkSource(ctx, round, &previous); err != nil || previous.version.conn == nil {
		t.Fatalf("second reader did not obtain its own sample: %v", err)
	}
	if err := <-done; !errors.Is(err, context.Canceled) || !a.Status().LastSourceCheckAt.IsZero() {
		t.Fatalf("cancelled reader: %v", err)
	}
}
