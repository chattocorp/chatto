package core

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/chattocorp/chatto/cli/internal/evtstream"
	"github.com/chattocorp/chatto/pkg/events"
	jobqueue "github.com/chattocorp/chatto/pkg/jobs"
)

// configureMessageBodyErasure registers the message body erasure job.
// Existing edit and retraction facts are the durable handoff. The background sweep
// covers history from before the effect handoff existed.
func (c *ChattoCore) configureMessageBodyErasure() error {
	_, err := c.newEVTEffectJob(jobTypeMessageBodyErasure, []string{
		evtstream.RoomEventTypeFilter(evtstream.EventMessageEdited),
		evtstream.RoomEventTypeFilter(evtstream.EventMessageRetracted),
	}, c.eraseMessageBodies, jobqueue.EffectOptions{NotBefore: erasureNotBefore,
		MaxAttempts: jobqueue.UnlimitedAttempts,
		RetryDelay:  assetCleanupRetryDelay,
	})
	return err
}

func (c *ChattoCore) eraseMessageBodies(ctx context.Context, delivery events.DurableDelivery) error {
	event, err := decodeDurableCoreDelivery(delivery)
	if err != nil {
		return err
	}
	var roomID, messageID string
	retraction := event.GetMessageRetracted()
	switch {
	case retraction != nil:
		roomID, messageID = retraction.GetRoomId(), retraction.GetEventId()
	case event.GetMessageEdited() != nil:
		edit := event.GetMessageEdited()
		roomID, messageID = edit.GetRoomId(), edit.GetEventId()
	}
	if roomID == "" || messageID == "" || delivery.Subject != evtstream.RoomAggregate(roomID).SubjectFor(event) {
		return events.TerminateDelivery("invalid message change", errors.New("room subject and message change do not match"))
	}
	if withinGrace(messageErasure(event).GetEraseAt()) {
		return errors.New("message body erasure not due")
	}
	if err := c.roomModel.waitForTimeline(ctx, events.SubjectPosition(delivery.Subject, delivery.StreamSequence)); err != nil {
		return err
	}
	if entry, ok := c.roomModel.timelineEntry(messageID); ok && entry.RoomID != roomID {
		return events.TerminateDelivery("invalid message change", errors.New("message belongs to a different room"))
	}
	if retraction != nil {
		return c.secureDeleteMessageBodyEvents(ctx, c.retractedMessageBodySeqs(messageID))
	}
	return c.secureDeleteMessageBodyEvents(ctx, c.roomModel.obsoleteBodyEventSeqs(messageID))
}

// Retracting an original releases any historical copies on linked echoes.
// Retracting an echo releases only that echo's own body history.
func (c *ChattoCore) retractedMessageBodySeqs(messageID string) []uint64 {
	seqs := c.roomModel.obsoleteBodyEventSeqs(messageID)
	if !c.roomModel.isEcho(messageID) {
		for _, id := range c.roomModel.linkedEventIDs(messageID) {
			linked, _, _ := c.roomModel.bodyEventSeqs(id)
			seqs = append(seqs, linked...)
		}
	}
	return seqs
}

func (c *ChattoCore) secureDeleteMessageBodyEvents(ctx context.Context, seqs []uint64) error {
	if len(seqs) == 0 {
		return nil
	}
	var result error
	for _, seq := range seqs {
		if seq == 0 {
			continue
		}
		keep, err := c.protectRetainedBody(ctx, seq)
		if err != nil {
			return err
		}
		if keep {
			continue
		}
		if err := secureDeleteStreamMessage(ctx, c.storage.serverEvtStream, seq); err != nil {
			result = errors.Join(result, fmt.Errorf("erase message body at sequence %d: %w", seq, err))
			if ctx.Err() != nil {
				break
			}
			continue
		}
		c.eventReader.Forget(seq)
	}
	return result
}

// runMessageBodySweep repairs history from before durable erasure jobs.
// A restart reconstructs unfinished work from the timeline. Within a pass
// keep only failed sequences, so one unavailable record cannot block others.
func (c *ChattoCore) runMessageBodySweep(ctx context.Context) error {
	if err := c.WaitForBoot(ctx); err != nil {
		return err
	}
	pending := c.roomModel.allObsoleteBodyEventSeqs()
	for len(pending) > 0 {
		// The edit that gives the previous body its retention deadline can
		// follow its replacement in the same committed batch. Catch up after
		// collecting candidates, before checking their deadlines.
		err := c.roomModel.waitForContentCurrent(ctx)
		if err == nil {
			retry := pending[:0]
			for _, seq := range pending {
				if ctx.Err() != nil {
					return ctx.Err()
				}
				if e := c.sweepObsoleteBody(ctx, seq); e != nil {
					retry = append(retry, seq)
					err = e
				}
			}
			pending = retry
		}
		if err != nil {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			c.logger.Warn("Message body sweep will retry", "remaining", len(pending), "error", err)
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-time.After(time.Minute):
			}
		}
	}
	return nil
}

// A snapshot can still reference bodies erased since it was captured.
// Check the authoritative record once instead of deleting a missing record
// and then making a second request to confirm its absence.
func (c *ChattoCore) sweepObsoleteBody(ctx context.Context, seq uint64) error {
	body, err := c.storedBody(ctx, seq)
	if err != nil {
		return err
	}
	if body != nil {
		if c.roomModel.bodyRetained(body.Body.BodyEventId) {
			return nil
		}
		if err := secureDeleteStreamMessage(ctx, c.storage.serverEvtStream, seq); err != nil {
			return err
		}
	}
	c.eventReader.Forget(seq)
	return nil
}
