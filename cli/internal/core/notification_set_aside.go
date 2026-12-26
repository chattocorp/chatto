package core

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/chattocorp/chatto/cli/internal/evtstream"
	evtv1 "github.com/chattocorp/chatto/cli/internal/pb/chatto/core/evt/v1"
	notificationv1 "github.com/chattocorp/chatto/cli/internal/pb/chatto/core/notification/v1"
	"github.com/chattocorp/chatto/pkg/events"
)

// processOrSetAside handles a delivery of the notification worker. When a fact
// keeps failing, it hands the fact to a job, so that later facts can proceed
// (ADR-076).
func (m *NotificationMaterializer) processOrSetAside(ctx context.Context, delivery events.DurableDelivery) error {
	err := m.processDelivery(ctx, delivery)
	if err == nil || ctx.Err() != nil || delivery.NumDelivered < notificationWorkerMaxAttempts {
		return err
	}
	if _, terminated := events.TerminationReason(err); terminated {
		return err
	}
	if enqueueErr := m.setAside.Enqueue(ctx, delivery); enqueueErr != nil {
		return errors.Join(err, fmt.Errorf("set notification fact aside: %w", enqueueErr))
	}
	m.core.logger.Error("Notification fact keeps failing; a job continues it", "stream_sequence", delivery.StreamSequence, "attempts", delivery.NumDelivered, "error", err)
	return nil
}

// runSetAside is the job handler of a fact that was set aside. It runs after
// later facts, and at the same time as the worker. The worker can handle a
// departure or an account deletion after this handler decided to notify and
// before it stored the notification. The worker then finds nothing to remove,
// so this handler removes it. Later departures find the stored notification.
func (m *NotificationMaterializer) runSetAside(ctx context.Context, delivery events.DurableDelivery) error {
	// Another replica can have handled later facts that this one has not applied.
	if err := m.core.WaitForProjectionsCurrent(ctx); err != nil {
		return fmt.Errorf("wait for projections before set-aside notification fact: %w", err)
	}
	if err := m.core.notificationOccurrences.WaitReady(ctx); err != nil {
		return fmt.Errorf("wait for notification projection before set-aside fact: %w", err)
	}
	if err := m.processDelivery(ctx, delivery); err != nil {
		return err
	}
	var event evtv1.Event
	if err := evtstream.DecodeEvent(delivery.Data, &event); err != nil {
		return events.TerminateDelivery("invalid Chatto event envelope", err)
	}
	if err := m.waitForDecisions(ctx); err != nil {
		return err
	}
	occurrences := m.core.notificationOccurrences
	stored := occurrences.projection.Projection().sourceOccurrences(event.GetId())
	var ended []*notificationv1.NotificationOccurrence
	if err := m.readAt(ctx, time.Now().UTC()).batches(len(stored), func(snapshot *notificationDecisionSnapshot, start, end int) {
		for _, occurrence := range stored[start:end] {
			if snapshot.recipientLeft(occurrence) {
				ended = append(ended, occurrence)
			}
		}
	}); err != nil {
		return err
	}
	if len(ended) == 0 {
		return nil
	}
	_, err := occurrences.deleteOccurrences(ctx, ended)
	return err
}

// recipientLeft reports whether the recipient's account is deleted, or whether
// the recipient left the room after the source of the occurrence. A loss of
// permissions does not count: it only hides a notification. Implicit members of
// a universal room leave through a suspension. They also count as left when the
// room stops being universal: the state does not differ from a departure.
func (s *notificationDecisionSnapshot) recipientLeft(occurrence *notificationv1.NotificationOccurrence) bool {
	userID := occurrence.GetRecipientId()
	if active := s.activeUser(userID); !active {
		return true
	}
	if occurrence.GetSignal().GetRoomInvitationReceived() != nil {
		return false // The recipient is not a member yet.
	}
	roomID := NotificationOccurrenceRoomID(occurrence)
	if !s.rooms.Membership.IsMember(roomID, userID) {
		room, exists := s.rooms.Catalog.Get(roomID)
		if !exists || !room.GetUniversal() || s.rooms.Bans.IsActive(roomID, userID, s.at) {
			return true
		}
	}
	return s.predatesMembership(userID, roomID, occurrence.GetSourceStreamSequence())
}

// sourceOccurrences returns the stored notifications of one source event. It
// scans all rows, so use it only for rare work.
func (p *NotificationProjection) sourceOccurrences(sourceEventID string) []*notificationv1.NotificationOccurrence {
	p.RLock()
	defer p.RUnlock()
	var matches []*notificationv1.NotificationOccurrence
	for row := range p.rows.byID.All() {
		if p.rows.sourceEventID(row) == sourceEventID {
			matches = append(matches, p.rows.occurrence(row))
		}
	}
	return matches
}
