package core

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/nats-io/nats.go/jetstream"
)

// The durable room facts are the work list. Reconcile at boot and periodically
// so a crash after a retraction or a concurrent late write cannot leak storage.
// Every replica can run this pass. A stale pass cannot erase a newer revision.
func (c *ChattoCore) runUICleanup(ctx context.Context) error {
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-c.bootDone:
	}
	ticker := time.NewTicker(15 * time.Minute)
	defer ticker.Stop()
	for {
		if err := c.cleanUI(ctx); err != nil && ctx.Err() == nil {
			c.logger.Warn("message UI cleanup will retry")
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-ticker.C:
		}
	}
}

func (c *ChattoCore) cleanUI(ctx context.Context) error {
	kv := c.storage.runtimeStateKV
	list, err := kv.ListKeysFiltered(ctx, uiPrefix+"*.*")
	if errors.Is(err, jetstream.ErrNoKeysFound) {
		return nil
	}
	if err != nil {
		return err
	}
	defer list.Stop()
	// Capture the keys before catching up. Never infer removal from a
	// projection that has not yet reached the attachment commit.
	var keys []string
	for key := range list.Keys() {
		keys = append(keys, key)
	}
	if err = c.roomModel.waitForContentCurrent(ctx); err != nil {
		return err
	}
	var failure error
	for _, key := range keys {
		room, id, ok := strings.Cut(strings.TrimPrefix(key, uiPrefix), ".")
		if !ok {
			continue
		}
		entry, exists := c.roomModel.timelineEntry(id)
		_, roomExists := c.roomModel.room(room)
		if roomExists && (!exists || entry.RoomID != room || !entry.UIRemoved && !c.roomModel.messageHydrationState(id).HasDeletedAt && !c.CaptureUserContentSnapshot(timelineEntryMessageAuthorID(entry)).Deleted()) {
			continue
		}
		item, err := kv.Get(ctx, key)
		if errors.Is(err, jetstream.ErrKeyNotFound) {
			continue
		}
		if err == nil {
			_, err = kv.DeleteAt(ctx, key, item.Revision())
		}
		if err != nil {
			failure = err
		}
	}
	return failure
}
