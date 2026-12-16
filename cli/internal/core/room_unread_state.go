package core

import (
	"context"
	"fmt"
	"time"

	pubsubv1 "github.com/chattocorp/chatto/cli/internal/pb/chatto/core/pubsub/v1"
	realtimev1 "github.com/chattocorp/chatto/cli/internal/pb/chatto/realtime/v1"
	"github.com/chattocorp/chatto/pkg/jetstreamutil"
)

// NotifyRoomMarkedAsRead publishes a live event to notify the user that they marked
// a room as read. This enables real-time updates to unread indicators.
// This is best-effort - failures are logged but don't affect the mark-as-read operation.
func (s *ReadStateModel) NotifyRoomMarkedAsRead(ctx context.Context, userID string, kind RoomKind, roomID string, includeThreads bool) {
	event := newPubSubEvent(userID, &pubsubv1.PubSubEvent{
		Event: &pubsubv1.PubSubEvent_RoomReadStateChanged{
			RoomReadStateChanged: &realtimev1.RoomReadStateChangedEvent{
				RoomId: roomID, IncludesThreads: includeThreads,
			},
		},
	})

	if err := s.integration.publishUserPubSubEvent(ctx, userID, event); err != nil {
		s.logger.Warn("Failed to publish room marked as read event",
			"user_id", userID,
			"kind", kind,
			"room_id", roomID,
			"error", err)
	}
}

// GetRoomLastEvent returns the last root message's event ID and proto-level
// `created_at` timestamp for a room. Excludes thread replies — only root
// messages affect room-level unread tracking. exists is false if the room
// has no ordinary root messages. Historical imports do not advance this marker.
//
// Uses the proto's `created_at` rather than JetStream's stored time so the
// value stays correct after #354 phase 4d (which re-publishes messages
// with fresh JetStream timestamps but leaves the proto payloads intact).
func (s *ReadStateModel) GetRoomLastEvent(ctx context.Context, kind RoomKind, roomID string) (eventID string, ts time.Time, exists bool, err error) {
	entry := s.rooms.getRoomLastRootEntry(roomID)
	if entry == nil {
		return "", time.Time{}, false, nil
	}
	return entry.EventID, entry.CreatedAt, true, nil
}

// GetRoomLastReadableEvent returns the most recent room-visible message that
// userID can currently read. Channel echoes use the interaction relationship
// of their canonical thread root.
func (s *ReadStateModel) GetRoomLastReadableEvent(ctx context.Context, kind RoomKind, userID, roomID string) (eventID string, ts time.Time, exists bool, err error) {
	pos, err := s.lastReadableRoomEventThrough(ctx, kind, userID, roomID, 0)
	return pos.id, pos.at, pos.id != "", err
}

// Never expose the shared event itself. It may be a reply or a message
// that the viewer cannot read.
func (s *ReadStateModel) lastReadableRoomEventThrough(ctx context.Context, kind RoomKind, userID, roomID string, through uint64) (readPosition, error) {
	var access roomMessageReadAccess
	err := s.policy.view.ReadContext(ctx, func(readCtx context.Context, _ uint64) error {
		var err error
		access, err = s.policy.roomMessageReadAccess(readCtx, userID, kind, roomID)
		return err
	})
	if err != nil {
		return readPosition{}, err
	}
	visible := func(entry *TimelineEntry) bool {
		if entry == nil || !entry.IsMessagePost() || entry.InThreadEventID != "" || entry.HistoricalImport {
			return false
		}
		return s.rooms.canReadTimelineEntryLocked(access, userID, roomID, entry)
	}
	entry, ok := s.rooms.timeline.Projection().lastVisibleRoomEntryThrough(roomID, access.historyCutoff, through, visible)
	if !ok || entry == nil {
		return readPosition{}, nil
	}
	return readPosition{id: entry.EventID, at: entry.CreatedAt, seq: entry.StreamSeq}, nil
}

// GetLastReadEventID returns the user's last-read root-message event ID for a
// room. If no marker exists yet, it lazy-initializes the marker to the room's
// current last root event ("caught up at deploy time"); if the room has no
// messages, it returns "".
func (s *ReadStateModel) GetLastReadEventID(ctx context.Context, kind RoomKind, userID, roomID string) (string, error) {
	bucket := s.index.kv

	key := roomReadEventKey(userID, roomID)
	id, exists, err := s.PeekLastReadEventID(ctx, userID, roomID)
	if err != nil || exists {
		return id, err
	}

	// No marker yet — initialize to the room's current last root event so the
	// user starts caught up rather than seeing a wall of unreads.
	lastID, _, exists, err := s.GetRoomLastReadableEvent(ctx, kind, userID, roomID)
	if err != nil {
		return "", err
	}
	if !exists {
		return "", nil
	}
	// Use Create (atomic insert) rather than Put: a concurrent writer
	// (PostMessage auto-mark, MarkRoomAsRead) may have set a real marker
	// between our Get and our write, and we must not clobber it.
	revision, err := bucket.Create(ctx, key, []byte(lastID))
	if err != nil {
		if jetstreamutil.IsSequenceConflict(err) {
			current, getErr := bucket.Get(ctx, key)
			if getErr != nil {
				return "", fmt.Errorf("failed to re-read read marker after concurrent init: %w", getErr)
			}
			if waitErr := s.index.waitForRevision(ctx, key, current.Revision()); waitErr != nil {
				return "", fmt.Errorf("wait for concurrent read marker: %w", waitErr)
			}
			return string(current.Value()), nil
		}
		s.logger.Warn("Failed to lazy-initialize read marker", "user_id", userID, "room_id", roomID, "error", err)
		return lastID, nil
	}
	if err := s.index.waitForRevision(ctx, key, revision); err != nil {
		return "", fmt.Errorf("wait for initialized read marker: %w", err)
	}
	return lastID, nil
}

// PeekLastReadEventID returns the effective room marker without lazy initialization.
func (s *ReadStateModel) PeekLastReadEventID(ctx context.Context, userID, roomID string) (string, bool, error) {
	pos, _, exists, err := s.roomReadPosition(ctx, userID, roomID)
	return pos.id, exists || pos.id != "", err
}

// roomReadPosition combines both markers but keeps the room key's revision
// and existence for conditional writes, even when the shared position wins.
func (s *ReadStateModel) roomReadPosition(ctx context.Context, userID, roomID string) (readPosition, uint64, bool, error) {
	entry, exists, err := s.index.roomMarker(ctx, userID, roomID)
	if err != nil {
		return readPosition{}, 0, false, err
	}
	var pos readPosition
	if exists {
		pos = s.readPosition(roomID, string(entry.value))
	}
	through, err := s.sharedReadPosition(ctx, userID, roomID)
	if err != nil {
		return readPosition{}, 0, false, err
	}
	if through.seq > pos.seq {
		room, found := s.rooms.room(roomID)
		if !found {
			return readPosition{}, 0, false, ErrNotFound
		}
		covered, err := s.lastReadableRoomEventThrough(ctx, KindOfRoom(room), userID, roomID, through.seq)
		if err != nil {
			return readPosition{}, 0, false, err
		}
		if covered.after(pos) {
			pos = covered
		}
	}
	return pos, entry.revision, exists, nil
}

// SetLastReadEventID stores the user's last-read root-message event ID.
//
// Callers MUST pass either a root message event ID or the empty string. Thread
// reply event IDs are tracked separately by the thread read marker; using one
// here would make room-level unread comparisons point at the wrong timeline.
func (s *ReadStateModel) SetLastReadEventID(ctx context.Context, kind RoomKind, userID, roomID, eventID string) error {
	bucket := s.index.kv
	key := roomReadEventKey(userID, roomID)

	for range maxReadMarkerUpdateRetries {
		entry, exists, err := s.index.roomMarker(ctx, userID, roomID)
		if err != nil {
			return fmt.Errorf("read room marker index: %w", err)
		}

		var revision uint64
		if exists {
			revision, err = bucket.Update(ctx, key, []byte(eventID), entry.revision)
		} else {
			revision, err = bucket.Create(ctx, key, []byte(eventID))
		}
		if err != nil {
			if jetstreamutil.IsSequenceConflict(err) {
				if waitErr := s.index.waitForRevisionAfter(ctx, key, entry.revision); waitErr != nil {
					return fmt.Errorf("wait for conflicting read marker: %w", waitErr)
				}
				continue
			}
			return fmt.Errorf("failed to set read marker: %w", err)
		}
		if err := s.index.waitForRevision(ctx, key, revision); err != nil {
			return fmt.Errorf("wait for read marker: %w", err)
		}
		s.logger.Debug("Set last read event", "user_id", userID, "room_id", roomID, "event_id", eventID)
		return nil
	}

	return fmt.Errorf("read marker update failed after %d retries", maxReadMarkerUpdateRetries)
}

// AdvanceLastReadEventID stores eventID as the user's room read marker only if
// it is newer than the marker already in RUNTIME_STATE. The compare-and-write
// loop uses KV revisions so concurrent replicas cannot move the marker
// backwards after seeing stale state.
func (s *ReadStateModel) AdvanceLastReadEventID(ctx context.Context, kind RoomKind, userID, roomID, eventID string) (*LastReadEventIDAdvance, error) {
	next := s.readPosition(roomID, eventID)
	bucket := s.index.kv
	key := roomReadEventKey(userID, roomID)
	for range maxReadMarkerUpdateRetries {
		previous, revision, exists, err := s.roomReadPosition(ctx, userID, roomID)
		if err != nil {
			return nil, err
		}
		result := &LastReadEventIDAdvance{
			PreviousEventID: previous.id, PreviousTime: previous.at,
			CurrentEventID: previous.id, CurrentTime: previous.at,
		}
		// An empty sentinel is a valid initial marker for an empty room.
		initializeEmpty := !exists && previous.id == "" && eventID == ""
		if !initializeEmpty && !next.after(previous) {
			return result, nil
		}

		var written uint64
		if exists {
			written, err = bucket.Update(ctx, key, []byte(eventID), revision)
		} else {
			written, err = bucket.Create(ctx, key, []byte(eventID))
		}
		if err != nil {
			if jetstreamutil.IsSequenceConflict(err) {
				if waitErr := s.index.waitForRevisionAfter(ctx, key, revision); waitErr != nil {
					return nil, fmt.Errorf("wait for conflicting read marker: %w", waitErr)
				}
				continue
			}
			return nil, fmt.Errorf("failed to advance read marker: %w", err)
		}
		if err := s.index.waitForRevision(ctx, key, written); err != nil {
			return nil, fmt.Errorf("wait for advanced read marker: %w", err)
		}
		result.CurrentEventID = eventID
		result.CurrentTime = next.at
		result.Updated = true
		s.logger.Debug("Advanced last read event", "user_id", userID, "room_id", roomID, "previous_event_id", previous.id, "event_id", eventID)
		return result, nil
	}

	return nil, fmt.Errorf("read marker update failed after %d retries", maxReadMarkerUpdateRetries)
}

// GetEventTimestamp returns the proto-level `created_at` timestamp for a
// root message event ID in a room. Returns zero time if the event ID is
// empty or the message doesn't exist (e.g. deleted or never published).
//
// Reads from the proto payload rather than JetStream's stored time so the
// value stays correct after #354 phase 4d (which re-publishes with fresh
// JetStream timestamps but preserves the proto payload).
func (s *ReadStateModel) GetEventTimestamp(ctx context.Context, kind RoomKind, roomID, eventID string) (time.Time, error) {
	if eventID == "" {
		return time.Time{}, nil
	}
	entry, ok := s.rooms.timelineEntry(eventID)
	if !ok {
		return time.Time{}, nil
	}
	// Honour roomID scope — same as GetRoomEventByEventID.
	if entry.RoomID != roomID {
		return time.Time{}, nil
	}
	return entry.CreatedAt, nil
}

// HasUnread reports whether a room has active Badge attention for a user.
// Thread Badge attention rolls up into the parent room. The result is independent
// of the user's last-read cursor and false when the user cannot see the room.
func (s *ReadStateModel) HasUnread(ctx context.Context, kind RoomKind, userID, roomID string) (bool, error) {
	isMember, err := s.policy.RoomMembershipExists(ctx, kind, userID, roomID)
	if err != nil {
		return false, fmt.Errorf("failed to check room membership: %w", err)
	}
	if !isMember {
		return s.notifications.invitationBadge(ctx, userID, roomID)
	}
	badgeUnread, err := s.notifications.HasNotificationUnread(ctx, userID, roomID, "")
	if err != nil {
		return false, fmt.Errorf("read notification Badge state: %w", err)
	}
	return badgeUnread, nil
}
