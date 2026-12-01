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
// the lowest position, keeps that start when its filter changes, and the
// retired consumers are deleted. A filtered consumer that never received a
// fact does not move the start back to the start of the stream.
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
	// A third retired consumer whose filter matched no fact: floor zero,
	// nothing pending.
	if _, err := stream.CreateConsumer(ctx, jetstream.ConsumerConfig{Durable: retiredEffectConsumerNames[2], FilterSubject: "evt.none", AckPolicy: jetstream.AckExplicitPolicy}); err != nil {
		t.Fatal(err)
	}

	consumer, err := ensureEffectHandoffConsumer(ctx, js, stream, []string{"evt.1", "evt.2"})
	if err != nil {
		t.Fatal(err)
	}
	config := consumer.CachedInfo().Config
	if config.DeliverPolicy != jetstream.DeliverByStartSequencePolicy || config.OptStartSeq != 4 {
		t.Fatalf("handoff start = %v at %d, want sequence 4", config.DeliverPolicy, config.OptStartSeq)
	}
	if err := deleteRetiredConsumers(ctx, consumerRetirement{stream: stream, names: retiredEffectConsumerNames}); err != nil {
		t.Fatal(err)
	}
	for _, name := range retiredEffectConsumerNames {
		if _, err := stream.Consumer(ctx, name); !errors.Is(err, jetstream.ErrConsumerNotFound) {
			t.Fatalf("retired consumer %s: %v, want deleted", name, err)
		}
	}

	consumer, err = ensureEffectHandoffConsumer(ctx, js, stream, []string{"evt.1", "evt.2", "evt.3"})
	if err != nil {
		t.Fatal(err)
	}
	config = consumer.CachedInfo().Config
	if config.OptStartSeq != 4 || len(config.FilterSubjects) != 3 {
		t.Fatalf("updated handoff config = start %d, filters %v; want start 4 and three filters", config.OptStartSeq, config.FilterSubjects)
	}
}

// TestRetiredEffectConsumerStartSkipsCaughtUpConsumers covers a server whose
// retired consumers are all caught up: the replacement starts after the tail.
func TestRetiredEffectConsumerStartSkipsCaughtUpConsumers(t *testing.T) {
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
	for i := range 5 {
		if _, err := js.Publish(ctx, fmt.Sprintf("evt.%d", i), nil); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := stream.CreateConsumer(ctx, jetstream.ConsumerConfig{Durable: retiredEffectConsumerNames[0], FilterSubject: "evt.none", AckPolicy: jetstream.AckExplicitPolicy}); err != nil {
		t.Fatal(err)
	}
	start, found, err := retiredEffectConsumersStart(ctx, js, stream)
	if err != nil || !found || start != 6 {
		t.Fatalf("start = %d, %v, %v; want 6 after the tail", start, found, err)
	}
}

func TestReplacementSettledAfterTheGracePeriod(t *testing.T) {
	created := time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)
	for _, tt := range []struct {
		age  time.Duration
		want bool
	}{
		{age: 0, want: false},
		{age: retiredConsumerGrace - time.Second, want: false},
		{age: retiredConsumerGrace, want: true},
	} {
		info := &jetstream.ConsumerInfo{Created: created, TimeStamp: created.Add(tt.age)}
		if got := replacementSettled(info); got != tt.want {
			t.Errorf("settled at age %v = %v, want %v", tt.age, got, tt.want)
		}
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
