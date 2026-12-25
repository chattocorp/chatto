package events_test

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"testing"
	"time"

	"github.com/nats-io/nats.go/jetstream"

	. "github.com/chattocorp/chatto/pkg/events"
)

// pageStream changes what one page read sees: counted runs after the read
// counted its pending records, and fetch replaces the fetched batch.
type pageStream struct {
	jetstream.Stream
	counted func()
	fetch   func(jetstream.MessageBatch) jetstream.MessageBatch
}

func (s pageStream) CreateConsumer(ctx context.Context, config jetstream.ConsumerConfig) (jetstream.Consumer, error) {
	consumer, err := s.Stream.CreateConsumer(ctx, config)
	return &pageConsumer{Consumer: consumer, stream: s}, err
}

type pageConsumer struct {
	jetstream.Consumer
	stream  pageStream
	counted bool
}

func (c *pageConsumer) Info(ctx context.Context) (*jetstream.ConsumerInfo, error) {
	info, err := c.Consumer.Info(ctx)
	if !c.counted && c.stream.counted != nil {
		c.stream.counted()
	}
	c.counted = true
	return info, err
}

func (c *pageConsumer) Fetch(batch int, opts ...jetstream.FetchOpt) (jetstream.MessageBatch, error) {
	msgs, err := c.Consumer.Fetch(batch, opts...)
	if err == nil && c.stream.fetch != nil {
		msgs = c.stream.fetch(msgs)
	}
	return msgs, err
}

// partialBatch drops the first messages of a batch, or all of them.
type partialBatch struct {
	jetstream.MessageBatch
	msgs chan jetstream.Msg
}

func (b partialBatch) Messages() <-chan jetstream.Msg { return b.msgs }

func appendPageTestRecords(t *testing.T, log *EncodedEventLog, subject string, count int) []uint64 {
	t.Helper()
	var sequences []uint64
	for i := range count {
		sequence, err := log.AppendEventually(testContext(t), subject, EncodedRecord{ID: subject + strconv.Itoa(i), Data: []byte("data")})
		if err != nil {
			t.Fatal(err)
		}
		sequences = append(sequences, sequence)
	}
	return sequences
}

func TestSubjectRecordsAfterPageSkipsRecordsDeletedDuringRead(t *testing.T) {
	for name, deleted := range map[string][]int{
		"first": {0}, "middle": {2}, "last": {4}, "several": {1, 3}, "all": {0, 1, 2, 3, 4},
	} {
		for _, maxBytes := range []int{0, 1 << 20} {
			t.Run(fmt.Sprintf("%s/%d", name, maxBytes), func(t *testing.T) {
				js, stream := setupTestStream(t)
				ctx := testContext(t)
				subject := "evt.compatibility.page.deleted"
				var want []uint64
				sequences := appendPageTestRecords(t, NewEncodedEventLog(js, stream, testLogger()), subject, 5)
				for i, sequence := range sequences {
					if !slices.Contains(deleted, i) {
						want = append(want, sequence)
					}
				}
				hooked := pageStream{Stream: stream, counted: func() {
					for _, i := range deleted {
						if err := stream.SecureDeleteMsg(ctx, sequences[i]); err != nil {
							t.Error(err)
						}
					}
				}}

				started := time.Now()
				page, err := NewEncodedEventLog(js, hooked, testLogger()).SubjectRecordsAfterPage(ctx, subject, 0, 100, maxBytes)
				if err != nil {
					t.Fatal(err)
				}
				var got []uint64
				for _, record := range page.Records {
					got = append(got, record.Sequence)
				}
				if !slices.Equal(got, want) || page.More {
					t.Fatalf("sequences = %v, more = %v, want %v and no more", got, page.More, want)
				}
				if elapsed := time.Since(started); elapsed > 3*time.Second {
					t.Fatalf("read took %s", elapsed)
				}
			})
		}
	}
}

// A lost message must not look like the end of the history or like a deleted
// record.
func TestSubjectRecordsAfterPageRejectsIncompleteRead(t *testing.T) {
	for name, drop := range map[string]int{"first message lost": 1, "all messages lost": 5} {
		t.Run(name, func(t *testing.T) {
			js, stream := setupTestStream(t)
			subject := "evt.compatibility.page.lost"
			appendPageTestRecords(t, NewEncodedEventLog(js, stream, testLogger()), subject, 5)
			hooked := pageStream{Stream: stream, fetch: func(batch jetstream.MessageBatch) jetstream.MessageBatch {
				msgs := make(chan jetstream.Msg, 5)
				received := 0
				for msg := range batch.Messages() {
					if received++; received > drop {
						msgs <- msg
					}
				}
				close(msgs)
				return partialBatch{batch, msgs}
			}}
			page, err := NewEncodedEventLog(js, hooked, testLogger()).SubjectRecordsAfterPage(testContext(t), subject, 0, 100, 0)
			if err == nil {
				t.Fatalf("page = %+v, want an error", page)
			}
		})
	}
}

// The fetch itself must stop with the caller, also when no record arrives.
func TestSubjectRecordsAfterPageStopsWithContext(t *testing.T) {
	js, stream := setupTestStream(t)
	subject := "evt.compatibility.page.canceled"
	appendPageTestRecords(t, NewEncodedEventLog(js, stream, testLogger()), subject, 5)
	ctx, cancel := context.WithCancel(testContext(t))
	hooked := pageStream{Stream: stream, fetch: func(batch jetstream.MessageBatch) jetstream.MessageBatch {
		time.AfterFunc(20*time.Millisecond, cancel)
		return partialBatch{batch, make(chan jetstream.Msg)}
	}}
	_, err := NewEncodedEventLog(js, hooked, testLogger()).SubjectRecordsAfterPage(ctx, subject, 0, 100, 0)
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("error = %v, want context.Canceled", err)
	}
}
