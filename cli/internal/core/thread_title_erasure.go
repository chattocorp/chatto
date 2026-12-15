package core

import (
	"context"
	"errors"

	"github.com/chattocorp/chatto/cli/internal/evtstream"
	"github.com/chattocorp/chatto/pkg/events"
	jobqueue "github.com/chattocorp/chatto/pkg/jobs"
)

// configureThreadTitleErasure registers the thread title erasure job. A new
// title makes earlier title payloads of the thread obsolete. A retraction of
// a thread root makes all title payloads of the thread obsolete. The job
// secure-deletes obsolete payloads from EVT, as message body erasure does for
// edits and retractions (FDR-070).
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
	return c.secureDeleteMessageBodyEvents(ctx, c.roomModel.threads.Projection().ObsoleteTitleSeqs(rootID, all))
}
