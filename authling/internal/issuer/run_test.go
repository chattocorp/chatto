package issuer

import (
	"context"
	"io"
	"log/slog"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/chattocorp/chatto/authling/internal/config"
	"github.com/chattocorp/chatto/authling/internal/evtstream"
	"github.com/chattocorp/chatto/authling/internal/keyvault"
	"github.com/chattocorp/chatto/authling/internal/natsruntime"
	"github.com/chattocorp/chatto/authling/internal/storage"
	"github.com/chattocorp/chatto/pkg/events"
	"github.com/nats-io/nats.go/jetstream"
)

// outage makes a set number of operations time out.
type outage struct{ remaining atomic.Int32 }

func (o *outage) err() error {
	if o.remaining.Add(-1) >= 0 {
		return context.DeadlineExceeded
	}
	return nil
}

// tailOutage times out before the issuer tail is read.
type tailOutage struct {
	jetstream.Stream
	*outage
}

func (s tailOutage) GetLastMsgForSubject(ctx context.Context, subject string) (*jetstream.RawStreamMsg, error) {
	if err := s.err(); err != nil {
		return nil, err
	}
	return s.Stream.GetLastMsgForSubject(ctx, subject)
}

// retryLog counts the retry warnings of a running service.
type retryLog struct {
	mu   sync.Mutex
	text strings.Builder
}

func (l *retryLog) Write(record []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.text.Write(record)
}

func (l *retryLog) retries() int {
	l.mu.Lock()
	defer l.mu.Unlock()
	return strings.Count(l.text.String(), "OIDC signing-key reconciliation failed; retrying")
}

// answerOutage stores the event, then loses the answer.
type answerOutage struct {
	jetstream.JetStream
	*outage
}

func (j answerOutage) Publish(ctx context.Context, subject string, data []byte, options ...jetstream.PublishOpt) (*jetstream.PubAck, error) {
	ack, err := j.JetStream.Publish(ctx, subject, data, options...)
	if err != nil {
		return nil, err
	}
	if err := j.err(); err != nil {
		return nil, err
	}
	return ack, nil
}

// keyOutage times out before a signing key is stored.
type keyOutage struct {
	jetstream.KeyValue
	*outage
}

func (k keyOutage) Create(ctx context.Context, key string, value []byte, options ...jetstream.KVCreateOpt) (uint64, error) {
	if err := k.err(); err != nil {
		return 0, err
	}
	return k.KeyValue.Create(ctx, key, value, options...)
}

// TestRunContinuesRotationAfterNATSTimeouts lets each NATS operation of the
// reconciler time out. Run must not return, because the process stops with it,
// and must complete the due rotation after NATS recovers.
func TestRunContinuesRotationAfterNATSTimeouts(t *testing.T) {
	const timeouts = 2
	for _, operation := range []string{"tail read", "append answer", "key write"} {
		t.Run(operation, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
			defer cancel()
			connection, err := natsruntime.Open(ctx, config.NATSConfig{Embedded: config.EmbeddedNATSConfig{Enabled: true, DataDir: t.TempDir()}})
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = connection.Close() })
			js, stream, err := storage.Open(ctx, connection.NATS, 1)
			if err != nil {
				t.Fatal(err)
			}
			stores, err := storage.OpenStores(ctx, js, 1)
			if err != nil {
				t.Fatal(err)
			}

			fault := &outage{}
			logJS, logStream := js, stream
			var keys jetstream.KeyValue = stores.Keys
			switch operation {
			case "tail read":
				logStream = tailOutage{stream, fault}
			case "append answer":
				logJS = answerOutage{js, fault}
			case "key write":
				keys = keyOutage{stores.Keys, fault}
			}
			quiet := slog.New(slog.NewTextHandler(io.Discard, nil))
			publisher := evtstream.NewPublisher(events.NewEncodedEventLog(logJS, logStream, quiet))
			handle, err := events.NewDecodedProjectionHandle(js, stream, NewProjection(), evtstream.Decode, events.ProjectorOptions{Logger: quiet})
			if err != nil {
				t.Fatal(err)
			}
			projectorDone := make(chan error, 1)
			projectorContext, stopProjector := context.WithCancel(ctx)
			go func() { projectorDone <- handle.Projector().Run(projectorContext) }()
			defer func() { stopProjector(); <-projectorDone }()
			if err := handle.Projector().WaitForStartup(ctx); err != nil {
				t.Fatal(err)
			}

			var logs retryLog
			var elapsed atomic.Int64
			start := time.Now()
			service := NewService(publisher, handle, keyvault.New(keys), "https://auth.example", 24*time.Hour,
				slog.New(slog.NewTextHandler(&logs, nil)),
				WithClock(func() time.Time { return start.Add(time.Duration(elapsed.Load())) }),
				WithLifecycleTiming(time.Hour, time.Hour, 5*time.Millisecond),
			)
			if err := service.Initialize(ctx); err != nil {
				t.Fatal(err)
			}
			fault.remaining.Store(timeouts)
			elapsed.Store(int64(24 * time.Hour))

			runContext, stop := context.WithCancel(ctx)
			defer stop()
			runDone := make(chan error, 1)
			go func() { runDone <- service.Run(runContext) }()
			for {
				// The projection can show the event before Run logs its lost
				// answer, and Run does not log an error after cancellation.
				if state, _ := service.State(); state.HasPrepared && logs.retries() >= timeouts {
					break
				}
				select {
				case err := <-runDone:
					t.Fatalf("Run stopped after a NATS timeout: %v", err)
				case err := <-projectorDone:
					projectorDone <- err
					t.Fatalf("issuer history is invalid after a retry: %v", err)
				case <-ctx.Done():
					t.Fatal("rotation did not continue after NATS timeouts")
				case <-time.After(5 * time.Millisecond):
				}
			}
			stop()
			if err := <-runDone; err != nil {
				t.Fatalf("Run after cancellation = %v", err)
			}
			if got := logs.retries(); got != timeouts {
				t.Fatalf("logged %d retries, want %d:\n%s", got, timeouts, logs.text.String())
			}
		})
	}
}
