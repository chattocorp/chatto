package storage

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/chattocorp/chatto/authling/internal/config"
	"github.com/chattocorp/chatto/authling/internal/natsruntime"
	"github.com/nats-io/nats.go/jetstream"
)

// JetStream documents that Update resets an existing per-key TTL. This is a
// security contract for signup flows: verification must neither remove nor
// prematurely consume their expiration.
func TestRuntimeStateUpdatePreservesAndResetsPerKeyTTL(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 8*time.Second)
	defer cancel()
	connection, err := natsruntime.Open(ctx, config.NATSConfig{Embedded: config.EmbeddedNATSConfig{Enabled: true, DataDir: t.TempDir()}})
	if err != nil {
		t.Fatal(err)
	}
	defer connection.Close()
	js, err := jetstream.New(connection.NATS)
	if err != nil {
		t.Fatal(err)
	}
	stores, err := OpenStores(ctx, js, 1)
	if err != nil {
		t.Fatal(err)
	}

	const ttl = 2 * time.Second
	revision, err := stores.RuntimeState.Create(ctx, "ttl-contract", []byte("created"), jetstream.KeyTTL(ttl))
	if err != nil {
		t.Fatal(err)
	}
	time.Sleep(1200 * time.Millisecond)
	if _, err := stores.RuntimeState.UpdateWithTTL(ctx, "ttl-contract", []byte("updated"), revision, ttl); err != nil {
		t.Fatal(err)
	}
	time.Sleep(1200 * time.Millisecond)
	if _, err := stores.RuntimeState.Get(ctx, "ttl-contract"); err != nil {
		t.Fatalf("updated key expired on original deadline: %v", err)
	}

	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		_, err := stores.RuntimeState.Get(ctx, "ttl-contract")
		if errors.Is(err, jetstream.ErrKeyNotFound) {
			return
		}
		time.Sleep(25 * time.Millisecond)
	}
	t.Fatal("updated key did not expire after its reset TTL")
}

// An outage lasts longer than the former three-attempt budget. The remaining
// operations use a real JetStream server to verify complete bucket provisioning.
func TestOpenStoresRecoversFromStartupTimeouts(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
	defer cancel()
	connection, err := natsruntime.Open(ctx, config.NATSConfig{Embedded: config.EmbeddedNATSConfig{Enabled: true, DataDir: t.TempDir()}})
	if err != nil {
		t.Fatal(err)
	}
	defer connection.Close()
	js, err := jetstream.New(connection.NATS)
	if err != nil {
		t.Fatal(err)
	}
	unavailable := &startupOutageJetStream{JetStream: js}
	stores, err := OpenStores(ctx, unavailable, 1)
	if err != nil {
		t.Fatal(err)
	}
	if stores.Keys == nil || stores.RuntimeState == nil || unavailable.attempts != 6 {
		t.Fatalf("incomplete provisioning after %d attempts", unavailable.attempts)
	}
}

type startupOutageJetStream struct {
	jetstream.JetStream
	attempts int
}

func (js *startupOutageJetStream) CreateOrUpdateKeyValue(ctx context.Context, cfg jetstream.KeyValueConfig) (jetstream.KeyValue, error) {
	js.attempts++
	if js.attempts <= 4 {
		return nil, context.DeadlineExceeded
	}
	return js.JetStream.CreateOrUpdateKeyValue(ctx, cfg)
}

// An AUTHLING_JOBS stream of an earlier release gains message schedules in
// place, with its facts.
func TestOpenJobsEnablesMessageSchedulesInPlace(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 8*time.Second)
	defer cancel()
	connection, err := natsruntime.Open(ctx, config.NATSConfig{Embedded: config.EmbeddedNATSConfig{Enabled: true, DataDir: t.TempDir()}})
	if err != nil {
		t.Fatal(err)
	}
	defer connection.Close()
	js, err := jetstream.New(connection.NATS)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = js.CreateStream(ctx, jetstream.StreamConfig{
		Name: JobStreamName, Subjects: []string{JobSubjectPrefix + ".>"}, Retention: jetstream.LimitsPolicy,
		Storage: jetstream.FileStorage, Replicas: 1, AllowMsgTTL: true,
	}); err != nil {
		t.Fatal(err)
	}
	if _, err = js.Publish(ctx, JobSubjectPrefix+".erasure.j.queued", []byte(`{"id":"j"}`)); err != nil {
		t.Fatal(err)
	}
	stream, err := OpenJobs(ctx, js, 1)
	if err != nil {
		t.Fatal(err)
	}
	info, err := stream.Info(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if !info.Config.AllowMsgSchedules || !info.Config.AllowRollup || info.State.Msgs != 1 {
		t.Fatalf("stream after OpenJobs = %+v, %d messages", info.Config, info.State.Msgs)
	}
}
