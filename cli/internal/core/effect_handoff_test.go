package core

import (
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/nats-io/nats.go/jetstream"

	"github.com/chattocorp/chatto/cli/internal/testutil"
)

// TestEffectHandoffConsumerStartsAfterTheLowestRetiredFloor pins the
// migration from the retired effect consumers: the replacement starts after
// the lowest acknowledgement floor, keeps that start when its filter changes,
// and the retired consumers are deleted.
func TestEffectHandoffConsumerStartsAfterTheLowestRetiredFloor(t *testing.T) {
	_, nc := testutil.StartNATS(t)
	ctx := testContext(t)
	js, err := jetstream.New(nc)
	if err != nil {
		t.Fatal(err)
	}
	stream, err := js.CreateStream(ctx, jetstream.StreamConfig{Name: "HANDOFF", Subjects: []string{"evt.>"}, Storage: jetstream.MemoryStorage})
	if err != nil {
		t.Fatal(err)
	}
	for i := range 10 {
		if _, err := js.Publish(ctx, fmt.Sprintf("evt.%d", i), nil); err != nil {
			t.Fatal(err)
		}
	}
	// Two retired consumers that acknowledged through sequences 7 and 3.
	for name, acked := range map[string]int{retiredEffectConsumerNames[0]: 7, retiredEffectConsumerNames[1]: 3} {
		consumer, err := stream.CreateConsumer(ctx, jetstream.ConsumerConfig{Durable: name, AckPolicy: jetstream.AckExplicitPolicy})
		if err != nil {
			t.Fatal(err)
		}
		batch, err := consumer.Fetch(acked, jetstream.FetchMaxWait(time.Second))
		if err != nil {
			t.Fatal(err)
		}
		for msg := range batch.Messages() {
			if err := msg.DoubleAck(ctx); err != nil {
				t.Fatal(err)
			}
		}
	}

	consumer, err := ensureEffectHandoffConsumer(ctx, stream, []string{"evt.1", "evt.2"})
	if err != nil {
		t.Fatal(err)
	}
	config := consumer.CachedInfo().Config
	if config.DeliverPolicy != jetstream.DeliverByStartSequencePolicy || config.OptStartSeq != 4 {
		t.Fatalf("handoff start = %v at %d, want sequence 4", config.DeliverPolicy, config.OptStartSeq)
	}
	// A retired consumer stays while an older replica holds a delivery from
	// it, and is deleted after enough idle passes in a row.
	busy := retiredEffectConsumerNames[0]
	pull, err := stream.Consumer(ctx, busy)
	if err != nil {
		t.Fatal(err)
	}
	held, err := pull.Next(jetstream.FetchMaxWait(5 * time.Second))
	if err != nil {
		t.Fatal(err)
	}
	retired := newRetiredEffectConsumers(stream)
	for range retiredEffectConsumerIdlePasses + 1 {
		if remaining, err := retired.pass(ctx); err != nil || !remaining {
			t.Fatalf("pass with a held delivery = %v, %v; want remaining", remaining, err)
		}
	}
	if _, err := stream.Consumer(ctx, busy); err != nil {
		t.Fatalf("busy retired consumer: %v, want kept", err)
	}
	if err := held.DoubleAck(ctx); err != nil {
		t.Fatal(err)
	}
	for pass := 1; ; pass++ {
		remaining, err := retired.pass(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if !remaining {
			break
		}
		if pass > retiredEffectConsumerIdlePasses {
			t.Fatalf("retired consumers remain after %d idle passes", pass)
		}
	}
	for _, name := range retiredEffectConsumerNames {
		if _, err := stream.Consumer(ctx, name); !errors.Is(err, jetstream.ErrConsumerNotFound) {
			t.Fatalf("retired consumer %s: %v, want deleted", name, err)
		}
	}

	consumer, err = ensureEffectHandoffConsumer(ctx, stream, []string{"evt.1", "evt.2", "evt.3"})
	if err != nil {
		t.Fatal(err)
	}
	config = consumer.CachedInfo().Config
	if config.OptStartSeq != 4 || len(config.FilterSubjects) != 3 {
		t.Fatalf("updated handoff config = start %d, filters %v; want start 4 and three filters", config.OptStartSeq, config.FilterSubjects)
	}
}

// TestEffectHandoffConsumerStartsAtTheStartWithoutRetiredConsumers covers a
// new server.
func TestEffectHandoffConsumerStartsAtTheStartWithoutRetiredConsumers(t *testing.T) {
	core, _ := setupTestCore(t)
	info, err := core.effectHandoffConsumer.Info(testContext(t))
	if err != nil {
		t.Fatal(err)
	}
	if info.Config.DeliverPolicy != jetstream.DeliverAllPolicy {
		t.Fatalf("handoff deliver policy = %v, want all", info.Config.DeliverPolicy)
	}
	if want := effectHandoffFilterSubjects(core.evtEffects); len(info.Config.FilterSubjects) != len(want) {
		t.Fatalf("handoff filters = %v, want %v", info.Config.FilterSubjects, want)
	}
}
