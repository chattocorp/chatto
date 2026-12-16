package core

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"

	notificationv1 "github.com/chattocorp/chatto/cli/internal/pb/chatto/core/notification/v1"

	"github.com/nats-io/nats.go/jetstream"

	"github.com/chattocorp/chatto/pkg/jetstreamutil"
)

const notificationReadBoundaryKeyPrefix = "notification_read_boundary."

type notificationReadBoundary struct {
	targetSequence uint64
}

func notificationReadBoundaryKey(userID, roomID, threadRootEventID string) string {
	key := notificationReadBoundaryKeyPrefix + userID + "." + roomID
	if threadRootEventID != "" {
		key += "." + threadRootEventID
	}
	return key
}

func notificationReadBoundaryFilter(userID string) string {
	return notificationReadBoundaryKeyPrefix + userID + ".>"
}

func encodeNotificationReadBoundary(boundary notificationReadBoundary) []byte {
	value := make([]byte, 16)
	binary.BigEndian.PutUint64(value[:8], boundary.targetSequence)
	// Keep the 16-byte format readable by older replicas. The second word
	// used to track reactions, which have their own notification state.
	binary.BigEndian.PutUint64(value[8:], boundary.targetSequence)
	return value
}

func decodeNotificationReadBoundary(value []byte) (notificationReadBoundary, error) {
	if len(value) != 16 {
		return notificationReadBoundary{}, fmt.Errorf("notification read boundary has invalid length %d", len(value))
	}
	return notificationReadBoundary{
		targetSequence: binary.BigEndian.Uint64(value[:8]),
	}, nil
}

// recordNotificationReadBoundary saves the last covered message for late delivery and repair.
func (m *NotificationOccurrenceModel) recordNotificationReadBoundary(ctx context.Context, userID, roomID, threadRootEventID, targetEventID string) (notificationReadBoundary, error) {
	entry, ok := m.core.roomModel.timelineEntry(targetEventID)
	if !ok || (roomID != allRoomsScope && entry.RoomID != roomID) {
		return notificationReadBoundary{}, ErrNotFound
	}
	next := notificationReadBoundary{targetSequence: entry.StreamSeq}
	key := notificationReadBoundaryKey(userID, roomID, threadRootEventID)
	for range maxNotificationStateWriteRetries {
		current, err := m.kv.Get(ctx, key)
		if errors.Is(err, jetstream.ErrKeyNotFound) {
			if revision, err := m.kv.Create(ctx, key, encodeNotificationReadBoundary(next), jetstream.KeyTTL(notificationTTL)); err == nil {
				if err := m.core.notificationBoundaries.waitForRevision(ctx, key, revision); err != nil {
					return notificationReadBoundary{}, err
				}
				return next, nil
			} else if !jetstreamutil.IsSequenceConflict(err) {
				return notificationReadBoundary{}, fmt.Errorf("create notification read boundary: %w", err)
			}
			continue
		}
		if err != nil {
			return notificationReadBoundary{}, fmt.Errorf("read notification read boundary: %w", err)
		}
		previous, err := decodeNotificationReadBoundary(current.Value())
		if err != nil {
			return notificationReadBoundary{}, err
		}
		next.targetSequence = max(next.targetSequence, previous.targetSequence)
		if previous == next {
			if err := m.core.notificationBoundaries.waitForRevision(ctx, key, current.Revision()); err != nil {
				return notificationReadBoundary{}, err
			}
			return next, nil
		}
		if revision, err := m.core.storage.runtimeStateKV.UpdateWithTTL(ctx, key, encodeNotificationReadBoundary(next), current.Revision(), notificationTTL); err == nil {
			if err := m.core.notificationBoundaries.waitForRevision(ctx, key, revision); err != nil {
				return notificationReadBoundary{}, err
			}
			return next, nil
		} else if !jetstreamutil.IsSequenceConflict(err) {
			return notificationReadBoundary{}, fmt.Errorf("update notification read boundary: %w", err)
		}
	}
	return notificationReadBoundary{}, fmt.Errorf("write notification read boundary after %d attempts", maxNotificationStateWriteRetries)
}

func (m *NotificationOccurrenceModel) notificationReadBoundary(ctx context.Context, userID, roomID, threadRootEventID string) (notificationReadBoundary, bool, error) {
	return m.core.notificationBoundaries.readBoundary(ctx, userID, roomID, threadRootEventID)
}

func (m *NotificationOccurrenceModel) occurrenceCoveredByReadBoundary(ctx context.Context, occurrence *notificationv1.NotificationOccurrence) (bool, error) {
	if occurrence.GetSignal().GetReactionReceived() != nil {
		return false, nil
	}
	message := notificationSignalMessage(occurrence.GetSignal())
	if occurrence.GetSourceStreamSequence() == 0 || message == nil {
		return false, nil
	}
	boundary, exists, err := m.notificationReadBoundary(ctx, occurrence.GetRecipientId(), message.GetRoomId(), message.GetThreadRootEventId())
	if err != nil || !exists {
		return false, err
	}
	return occurrenceCoveredByBoundary(occurrence, boundary), nil
}

// A reaction targets a message, but reading the message never reads the reaction.
func occurrenceCoveredByBoundary(occurrence *notificationv1.NotificationOccurrence, boundary notificationReadBoundary) bool {
	signal := occurrence.GetSignal()
	seq := occurrence.GetSourceStreamSequence()
	return seq != 0 && seq <= boundary.targetSequence && signal.GetReactionReceived() == nil && notificationSignalMessage(signal) != nil
}

func (m *NotificationOccurrenceModel) purgeNotificationReadBoundaries(ctx context.Context, userID string) error {
	lister, err := m.kv.ListKeysFiltered(ctx, notificationReadBoundaryFilter(userID))
	if errors.Is(err, jetstream.ErrNoKeysFound) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("list notification read boundaries: %w", err)
	}
	for key := range lister.Keys() {
		if err := m.core.notificationMaterializer.deleteRuntimeStateKey(ctx, key); err != nil {
			return err
		}
	}
	return nil
}
