package testutil

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/nats-io/nats.go"
	"github.com/nats-io/nats.go/jetstream"

	"github.com/chattocorp/chatto/cli/internal/natsresources"
)

// WaitForNotificationWorker waits until the notification worker has
// acknowledged each EVT fact that it reads and that was stored before the
// call. Chatto itself never waits for this worker. A test uses this function
// to make asynchronous notification work complete.
func WaitForNotificationWorker(ctx context.Context, nc *nats.Conn) error {
	js, err := jetstream.New(nc)
	if err != nil {
		return err
	}
	stream, err := js.Stream(ctx, natsresources.EVT)
	if err != nil {
		return err
	}
	found := false
	names := stream.ConsumerNames(ctx)
	for name := range names.Name() {
		if !strings.HasPrefix(name, "chatto-notification-materializer-") {
			continue
		}
		found = true
		if err := waitForConsumer(ctx, stream, name); err != nil {
			return fmt.Errorf("wait for %s: %w", name, err)
		}
	}
	if err := names.Err(); err != nil {
		return err
	}
	if !found {
		return errors.New("the notification worker has no consumer")
	}
	return nil
}

func waitForConsumer(ctx context.Context, stream jetstream.Stream, name string) error {
	consumer, err := stream.Consumer(ctx, name)
	if err != nil {
		return err
	}
	var boundary uint64
	for _, filter := range consumer.CachedInfo().Config.FilterSubjects {
		last, err := stream.GetLastMsgForSubject(ctx, filter)
		if errors.Is(err, jetstream.ErrMsgNotFound) {
			continue
		}
		if err != nil {
			return err
		}
		boundary = max(boundary, last.Sequence)
	}
	ticker := time.NewTicker(5 * time.Millisecond)
	defer ticker.Stop()
	for {
		info, err := consumer.Info(ctx)
		if err != nil {
			return err
		}
		// A new consumer starts after the facts that existed before it. It
		// reports them as delivered with consumer sequence zero.
		if info.AckFloor.Stream >= boundary ||
			(info.Delivered.Consumer == 0 && info.NumAckPending == 0 && info.Delivered.Stream >= boundary) {
			return nil
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-ticker.C:
		}
	}
}
