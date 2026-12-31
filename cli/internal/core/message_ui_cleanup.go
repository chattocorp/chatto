package core

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/chattocorp/chatto/pkg/jetstreamutil"
	"github.com/nats-io/nats.go/jetstream"
)

// Boot waits for the initial message UI index. Repeat cleanup to catch
// late writes and recover from a crash after a retraction.
func (c *ChattoCore) runUICleanup(ctx context.Context) error {
	if err := c.WaitForBoot(ctx); err != nil {
		return err
	}
	ticker := time.NewTicker(15 * time.Minute)
	defer ticker.Stop()
	for {
		if err := c.cleanUI(ctx, c.messageUI.snapshot()); err != nil && ctx.Err() == nil {
			c.logger.Warn("message UI cleanup will retry")
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-ticker.C:
		}
	}
}

func (c *ChattoCore) cleanUI(ctx context.Context, keys map[string]uint64) error {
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
		if !c.uiObsolete(room, id) {
			continue
		}
		_, err := c.storage.runtimeStateKV.DeleteAt(ctx, key, revision)
		if err != nil && !errors.Is(err, jetstream.ErrKeyNotFound) && !jetstreamutil.IsSequenceConflict(err) {
			failure = err
		}
	}
	return failure
}

// A missing room is enough to remove its UI. In a live room, require
// a matching message and positive evidence of message or author deletion.
func (c *ChattoCore) uiObsolete(room, id string) bool {
	if !c.roomModel.roomExists(room) {
		return true
	}
	entry, ok := c.roomModel.timelineEntry(id)
	if !ok || entry.RoomID != room {
		return false
	}
	return c.roomModel.messageHydrationState(id).HasDeletedAt ||
		c.CaptureUserContentSnapshot(timelineEntryMessageAuthorID(entry)).Deleted()
}
