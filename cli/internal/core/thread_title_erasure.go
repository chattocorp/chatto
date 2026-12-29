package core

import (
	"context"
	"errors"
	"fmt"

	"github.com/chattocorp/chatto/cli/internal/evtstream"
	"github.com/chattocorp/chatto/pkg/events"
	jobqueue "github.com/chattocorp/chatto/pkg/jobs"
)

// configureThreadTitleErasure registers the thread title erasure job. A new
// title makes earlier title payloads of the thread obsolete. A retraction of
// a thread root makes all title payloads of the thread obsolete. The job
// secure-deletes obsolete payloads from EVT (FDR-070). It does not wait for the
// deletion grace period: a report shows message bodies only, so a retained
// title has no reader (FDR-069).
func (c *ChattoCore) configureThreadTitleErasure() error {
	_, err := c.newEVTEffectJob(jobTypeThreadTitleErasure, []string{
		evtstream.RoomEventTypeFilter(evtstream.EventThreadTitleChanged),
		evtstream.RoomEventTypeFilter(evtstream.EventMessageRetracted),
	}, c.eraseThreadTitles, jobqueue.EffectOptions{
		MaxAttempts: jobqueue.UnlimitedAttempts,
		RetryDelay:  assetCleanupRetryDelay,
	})
	return err
}

func (c *ChattoCore) eraseThreadTitles(ctx context.Context, delivery events.DurableDelivery) error {
	event, err := decodeDurableCoreDelivery(delivery)
	if err != nil {
		return err
	}
	var roomID, rootID string
	all := false
	switch {
	case event.GetThreadTitleChanged() != nil:
		change := event.GetThreadTitleChanged()
		roomID, rootID = change.GetRoomId(), change.GetThreadRootEventId()
	case event.GetMessageRetracted() != nil:
		retraction := event.GetMessageRetracted()
		roomID, rootID, all = retraction.GetRoomId(), retraction.GetEventId(), true
	}
	if roomID == "" || rootID == "" || delivery.Subject != evtstream.RoomAggregate(roomID).SubjectFor(event) {
		return events.TerminateDelivery("invalid thread title change", errors.New("room subject and thread title change do not match"))
	}
	if err := c.roomModel.waitForThreads(ctx, events.SubjectPosition(delivery.Subject, delivery.StreamSequence)); err != nil {
		return err
	}
	var result error
	for _, seq := range c.roomModel.threads.Projection().ObsoleteTitleSeqs(rootID, all) {
		if err := c.secureDeleteEvent(ctx, seq); err != nil {
			result = errors.Join(result, fmt.Errorf("erase thread title at sequence %d: %w", seq, err))
		}
	}
	return result
}
