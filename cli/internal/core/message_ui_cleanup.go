package core

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/chattocorp/chatto/pkg/jetstreamutil"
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
	if err := c.messageUI.waitReady(ctx); err != nil {
		return err
	}
	return c.cleanUISnapshot(ctx, c.messageUI.snapshot())
}

func (c *ChattoCore) cleanUISnapshot(ctx context.Context, keys map[string]uint64) error {
	if len(keys) == 0 {
		return nil
	}
	// Each UI key follows its post. Catch up after taking the snapshot so
	// an older projection cannot make a new room look deleted.
	if err := c.roomModel.waitForContentCurrent(ctx); err != nil {
		return err
	}
	var failure error
	for key, revision := range keys {
		// The watch covers message_ui.>, but cleanup owns only *.*.
		suffix, found := strings.CutPrefix(key, uiPrefix)
		room, id, ok := strings.Cut(suffix, ".")
		if !found || !ok || room == "" || id == "" || strings.Contains(id, ".") {
			continue
		}
		entry, exists := c.roomModel.timelineEntry(id)
		_, roomExists := c.roomModel.room(room)
		if roomExists && (!exists || entry.RoomID != room || !c.roomModel.messageHydrationState(id).HasDeletedAt && !c.CaptureUserContentSnapshot(timelineEntryMessageAuthorID(entry)).Deleted()) {
			continue
		}
		_, err := c.storage.runtimeStateKV.DeleteAt(ctx, key, revision)
		if err != nil && !errors.Is(err, jetstream.ErrKeyNotFound) && !jetstreamutil.IsSequenceConflict(err) {
			failure = err
		}
	}
	return failure
}
