package events

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/nats-io/nats.go/jetstream"
)

type startupErrorStream struct {
	stubStream
	err error
}

func (s startupErrorStream) GetLastMsgForSubject(ctx context.Context, _ string) (*jetstream.RawStreamMsg, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return nil, s.err
}

func TestProjectorStartupContextErrors(t *testing.T) {
	newProjector := func(err error) *Projector {
		return must(NewDecodedProjector(stubJetStream{}, startupErrorStream{err: err}, &timeoutTestProjection{},
			func([]byte) (DecodedEvent[string], error) { return DecodedEvent[string]{}, nil }, ProjectorOptions{}))
	}

	for _, cause := range []error{context.DeadlineExceeded, context.Canceled} {
		t.Run(cause.Error(), func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				p := newProjector(cause)
				ctx, cancel := context.WithCancel(t.Context())
				defer cancel()
				startup := make(chan error, 1)
				go func() { startup <- p.WaitForStartup(ctx) }()
				sequence := startWait(ctx, p, SubjectPosition("evt.timeout.item", 1))
				synctest.Wait()

				if err := p.Run(ctx); !errors.Is(err, cause) {
					t.Fatalf("Run = %v, want %v", err, cause)
				}
				synctest.Wait()
				cancel() // Release any waiter that Run left blocked.
				for method, err := range map[string]error{"Err": p.Err(), "WaitForStartup": <-startup, "WaitFor": (<-sequence).err} {
					if !errors.Is(err, ErrProjectionFailed) || !errors.Is(err, cause) {
						t.Errorf("%s = %v, want projection failure wrapping %v", method, err, cause)
					}
				}
			})
		})
	}

	t.Run("caller cancellation", func(t *testing.T) {
		p := newProjector(nil)
		ctx, cancel := context.WithCancel(t.Context())
		cancel()
		if err := p.Run(ctx); !errors.Is(err, context.Canceled) || p.Err() != nil {
			t.Fatalf("Run = %v, Err = %v, want cancellation without failure", err, p.Err())
		}
	})
}

type timeoutTestProjection struct {
	count atomic.Int64
}

func (*timeoutTestProjection) Subjects() []string { return []string{"evt.timeout.>"} }
func (p *timeoutTestProjection) Apply(string, uint64) error {
	p.count.Add(1)
	return nil
}
func (*timeoutTestProjection) Snapshot() ([]byte, error) { return nil, nil }
func (*timeoutTestProjection) Restore([]byte) error      { return nil }
func (*timeoutTestProjection) SnapshotContractID() string {
	return "timeout-test-v1"
}

type timeoutSnapshotSource struct {
	canceled chan struct{}
}

func (s *timeoutSnapshotSource) LoadProjectionSnapshot(ctx context.Context, _ ProjectionSnapshotLoadRequest) (ProjectionSnapshot, error) {
	<-ctx.Done()
	close(s.canceled)
	return ProjectionSnapshot{}, ctx.Err()
}

func TestProjectorSnapshotLoadTimeoutFallsBackToColdReplay(t *testing.T) {
	connection := startTestNATS(t)
	js, err := jetstream.New(connection)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	t.Cleanup(cancel)
	stream, err := js.CreateStream(ctx, jetstream.StreamConfig{
		Name:     "EVENTS_TIMEOUT_TEST",
		Subjects: []string{"evt.timeout.>"},
		Storage:  jetstream.FileStorage,
	})
	if err != nil {
		t.Fatal(err)
	}
	eventLog := NewEncodedEventLog(js, stream, nil)
	if _, err := eventLog.AppendEventually(ctx, "evt.timeout.aggregate.created", EncodedRecord{ID: "timeout-event", Data: []byte("event")}); err != nil {
		t.Fatal(err)
	}

	projection := &timeoutTestProjection{}
	source := &timeoutSnapshotSource{canceled: make(chan struct{})}
	projector := must(NewDecodedProjector(
		js,
		stream,
		projection,
		func(data []byte) (DecodedEvent[string], error) {
			return DecodedEvent[string]{Event: string(data), ID: string(data)}, nil
		},
		ProjectorOptions{Snapshots: &SnapshotOptions{Key: "timeout", Source: source, ResolveStreamIdentity: func(*jetstream.StreamInfo) (string, error) { return "timeout-stream", nil }}},
	))
	projector.snapshots.loadTimeout = 20 * time.Millisecond

	runCtx, stop := context.WithCancel(context.Background())
	t.Cleanup(stop)
	go func() { _ = projector.Run(runCtx) }()
	deadline := time.Now().Add(2 * time.Second)
	for !projector.Status().StartupComplete && time.Now().Before(deadline) {
		time.Sleep(time.Millisecond)
	}
	if projection.count.Load() != 1 || projector.Status().SnapshotRestored {
		t.Fatalf("timeout fallback projection count/status = %d/%#v", projection.count.Load(), projector.Status())
	}
	select {
	case <-source.canceled:
	default:
		t.Fatal("snapshot source was not canceled at the load deadline")
	}
}
