package core

import (
	"context"
	"errors"

	"github.com/nats-io/nats.go/jetstream"
)

// VisitKVSnapshot visits the latest live values matching one key filter.
// Only the nil sentinel proves the initial snapshot was complete. Callers
// that mutate state must tolerate retry after any prefix of the snapshot.
func VisitKVSnapshot(ctx context.Context, kv jetstream.KeyValue, filter string, visit func(jetstream.KeyValueEntry) error, opts ...jetstream.WatchOpt) error {
	watcher, err := kv.WatchFiltered(ctx, []string{filter}, append(opts, jetstream.IgnoreDeletes())...)
	if err != nil {
		return err
	}
	defer func() { _ = watcher.Stop() }()
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case entry, ok := <-watcher.Updates():
			if !ok {
				return errors.New("KV snapshot ended before completion")
			}
			if entry == nil {
				return nil
			}
			if err := visit(entry); err != nil {
				return err
			}
		}
	}
}
