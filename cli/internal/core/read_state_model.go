package core

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/charmbracelet/log"

	"github.com/chattocorp/chatto/pkg/jetstreamutil"
)

// MarkRoomAsReadResult describes the timestamp response for a room-level read
// marker update.
type MarkRoomAsReadResult struct {
	LastReadAt         time.Time
	PreviousLastReadAt time.Time
}

// MarkThreadAsReadResult describes the timestamp response for a thread-level
// read marker update.
type MarkThreadAsReadResult struct {
	// LastReadAt is the retained marker after this operation. Zero means no marker.
	LastReadAt time.Time
	// PreviousLastReadAt is the marker observed by the successful advance decision.
	PreviousLastReadAt time.Time
}

// ReadState returns the operation-level model for user-facing read marker
// updates. Public transports should authenticate at the edge, pass the actor
// ID here, and let this model own membership checks and anchor validation.
func (c *ChattoCore) ReadState() *ReadStateModel {
	return c.readStateModel
}

// ReadStateModel owns user-facing read marker reads and mutations. Lower-level marker
// helpers stay available for trusted/internal callers, while this model keeps
// public API authorization and anchor semantics in one place.
type ReadStateModel struct {
	index         *ReadStateIndex
	rooms         *RoomModel
	policy        *AuthorizationModel
	integration   readStateIntegration
	notifications *NotificationOccurrenceModel
	logger        *log.Logger
}

// newReadStateModel returns a ReadStateModel with all collaborators.
// Membership checks use policy, so this model does not depend on
// RoomMembershipModel, which depends on it.
func newReadStateModel(
	index *ReadStateIndex,
	rooms *RoomModel,
	policy *AuthorizationModel,
	integration readStateIntegration,
	notifications *NotificationOccurrenceModel,
	logger *log.Logger,
) *ReadStateModel {
	return &ReadStateModel{
		index: index, rooms: rooms, policy: policy, integration: integration,
		notifications: notifications, logger: logger,
	}
}

// Run maintains the process-wide read marker index until ctx is cancelled.
func (s *ReadStateModel) Run(ctx context.Context) error {
	return s.index.Run(ctx)
}

// WaitReady blocks until the read marker index has applied its initial
// RUNTIME_STATE snapshot.
func (s *ReadStateModel) WaitReady(ctx context.Context) error {
	return s.index.WaitReady(ctx)
}

// Resync replaces the read-state watcher and waits for a current snapshot.
func (s *ReadStateModel) Resync(ctx context.Context) error {
	return s.index.Resync(ctx)
}

func (s *ReadStateModel) MarkRoomAsRead(ctx context.Context, actorID, roomID, upToEventID string) (*MarkRoomAsReadResult, error) {
	room, kind, err := s.policy.requireRoomMessageReader(ctx, actorID, roomID)
	if err != nil {
		return nil, err
	}

	var (
		lastEventID string
		lastTime    time.Time
		hasLast     bool
	)
	if strings.TrimSpace(upToEventID) != "" {
		targetEventID, targetTime, found, err := s.roomReadAnchor(ctx, actorID, kind, room.Id, upToEventID)
		if err != nil {
			return nil, err
		}
		if found && !targetTime.IsZero() {
			lastEventID = targetEventID
			lastTime = targetTime
			hasLast = true
		}
	}
	if !hasLast {
		lastEventID, lastTime, hasLast, err = s.GetRoomLastReadableEvent(ctx, kind, actorID, room.Id)
		if err != nil {
			return nil, err
		}
	}

	previousEventID, _, err := s.PeekLastReadEventID(ctx, actorID, room.Id)
	if err != nil {
		return nil, err
	}

	markerUpdated := false
	if hasLast {
		advance, err := s.AdvanceLastReadEventID(ctx, kind, actorID, room.Id, lastEventID)
		if err != nil {
			return nil, err
		}
		markerUpdated = advance.Updated
		if advance.CurrentEventID != "" {
			lastEventID = advance.CurrentEventID
			lastTime = advance.CurrentTime
		}
	}

	badgeUnread, err := s.notifications.HasNotificationUnread(ctx, actorID, room.Id, "")
	if err != nil {
		return nil, fmt.Errorf("read room Badge state: %w", err)
	}
	readNotifications := 0
	if hasLast && lastEventID != "" {
		readNotifications, err = s.notifications.MarkCoveredRead(ctx, actorID, room.Id, "", lastEventID)
		if err != nil {
			return nil, fmt.Errorf("reconcile room read state with notifications: %w", err)
		}
	}
	if markerUpdated || readNotifications > 0 || badgeUnread {
		s.NotifyRoomMarkedAsRead(ctx, actorID, kind, room.Id)
	}

	result := &MarkRoomAsReadResult{}
	if hasLast && !lastTime.IsZero() {
		result.LastReadAt = lastTime
	}
	if previousEventID != "" {
		if previousTime, err := s.GetEventTimestamp(ctx, kind, room.Id, previousEventID); err == nil && !previousTime.IsZero() {
			result.PreviousLastReadAt = previousTime
		}
	}
	return result, nil
}

func (s *ReadStateModel) MarkThreadAsRead(ctx context.Context, actorID, roomID, threadRootEventID, upToEventID string) (*MarkThreadAsReadResult, error) {
	room, kind, err := s.policy.requireThreadMessageReader(ctx, actorID, roomID, threadRootEventID)
	if err != nil {
		return nil, err
	}
	if _, err := s.policy.requireThreadRoot(ctx, kind, room.Id, threadRootEventID); err != nil {
		return nil, err
	}

	markerEventID := ""
	if strings.TrimSpace(upToEventID) != "" {
		eventID, err := s.threadReadAnchor(ctx, kind, room.Id, threadRootEventID, upToEventID)
		if err != nil {
			return nil, err
		}
		markerEventID = eventID
	} else {
		events, err := s.integration.GetThreadEvents(ctx, kind, room.Id, threadRootEventID)
		if err != nil {
			return nil, err
		}
		for _, event := range slices.Backward(events) {
			if event != nil && event.GetMessagePosted() != nil {
				markerEventID = event.Id
				break
			}
		}
	}

	result, err := s.advanceThreadLastReadEventID(ctx, kind, actorID, room.Id, threadRootEventID, markerEventID)
	if err != nil {
		return nil, err
	}
	if markerEventID != "" {
		if _, err := s.notifications.MarkCoveredRead(ctx, actorID, room.Id, threadRootEventID, markerEventID); err != nil {
			return nil, fmt.Errorf("reconcile thread read state with notifications: %w", err)
		}
		s.integration.NotifyNotificationUnreadStateChanged(ctx, actorID, actorID, room.Id, threadRootEventID)
	}
	return result, nil
}

func (s *ReadStateModel) roomReadAnchor(ctx context.Context, actorID string, kind RoomKind, roomID, eventID string) (eventIDOut string, ts time.Time, found bool, err error) {
	if strings.TrimSpace(eventID) == "" {
		return "", time.Time{}, false, nil
	}
	event, err := s.integration.GetRoomEventByEventID(ctx, kind, roomID, eventID)
	if err != nil {
		return "", time.Time{}, false, err
	}
	if event == nil {
		return "", time.Time{}, false, fmt.Errorf("up_to_event_id event not found: %w", ErrNotFound)
	}
	message := event.GetMessagePosted()
	if message == nil || message.GetInThread() != "" || message.GetEchoOfEventId() != "" {
		return "", time.Time{}, false, invalidArgument("up_to_event_id must identify a root message in the room timeline")
	}
	allowed, err := s.policy.CanReadMessage(ctx, actorID, kind, roomID, event.Id)
	if err != nil {
		return "", time.Time{}, false, err
	}
	if !allowed {
		return "", time.Time{}, false, ErrPermissionDenied
	}
	if createdAt := event.GetCreatedAt(); createdAt != nil {
		return event.Id, createdAt.AsTime(), true, nil
	}
	return event.Id, time.Time{}, true, nil
}

func (s *ReadStateModel) threadReadAnchor(ctx context.Context, kind RoomKind, roomID, threadRootEventID, eventID string) (string, error) {
	if strings.TrimSpace(eventID) == "" {
		return "", nil
	}
	event, err := s.integration.GetRoomEventByEventID(ctx, kind, roomID, eventID)
	if err != nil {
		return "", err
	}
	if event == nil {
		return "", fmt.Errorf("up_to_event_id event not found: %w", ErrNotFound)
	}
	message := event.GetMessagePosted()
	if message == nil {
		return "", invalidArgument("up_to_event_id must identify a message in the thread")
	}
	if event.Id == threadRootEventID {
		if message.GetInThread() == "" && message.GetEchoOfEventId() == "" {
			return event.Id, nil
		}
		return "", invalidArgument("up_to_event_id must identify a message in the thread")
	}
	if message.GetInThread() != threadRootEventID {
		return "", invalidArgument("up_to_event_id must identify a message in the thread")
	}
	return event.Id, nil
}

// ReadMarker is a stored position, independent of notification attention.
// A nil result means that no non-empty marker has been stored.
type ReadMarker struct {
	EventID    string
	LastReadAt time.Time
}

// GetRoomReadMarker reads only; it never performs lazy marker initialization.
func (s *ReadStateModel) GetRoomReadMarker(ctx context.Context, actorID, roomID string) (*ReadMarker, error) {
	_, kind, err := s.policy.requireRoomMessageReader(ctx, actorID, roomID)
	if err != nil {
		return nil, err
	}
	id, _, err := s.PeekLastReadEventID(ctx, actorID, roomID)
	if err != nil {
		return nil, err
	}
	if id != "" && s.rooms.roomHistoryCutoff(roomID, actorID) != 0 {
		allowed, err := s.policy.CanReadMessage(ctx, actorID, kind, roomID, id)
		if err != nil || !allowed {
			return nil, err
		}
	}
	return s.readMarker(ctx, kind, roomID, id)
}

// GetThreadReadMarker reads only after checking access to the thread root.
func (s *ReadStateModel) GetThreadReadMarker(ctx context.Context, actorID, roomID, rootID string) (*ReadMarker, error) {
	_, kind, err := s.policy.requireThreadMessageReader(ctx, actorID, roomID, rootID)
	if err != nil {
		return nil, err
	}
	if _, err := s.policy.requireThreadRoot(ctx, kind, roomID, rootID); err != nil {
		return nil, err
	}
	entry, exists, err := s.index.threadMarker(ctx, actorID, roomID, rootID)
	if err != nil {
		return nil, err
	}
	if !exists {
		return nil, nil
	}
	return s.readMarker(ctx, kind, roomID, string(entry.value))
}

func (s *ReadStateModel) readMarker(ctx context.Context, kind RoomKind, roomID, eventID string) (*ReadMarker, error) {
	if eventID == "" {
		return nil, nil
	}
	at, err := s.GetEventTimestamp(ctx, kind, roomID, eventID)
	if err != nil {
		return nil, err
	}
	return &ReadMarker{EventID: eventID, LastReadAt: at}, nil
}

// initializeLastReadEventID creates the member's initial room marker without
// replacing a marker already written by another replica or a concurrent
// user-facing read operation.
func (s *ReadStateModel) initializeLastReadEventID(ctx context.Context, userID, roomID, eventID string) error {
	bucket := s.index.kv
	key := roomReadEventKey(userID, roomID)
	revision, err := bucket.Create(ctx, key, []byte(eventID))
	if err != nil {
		if !jetstreamutil.IsSequenceConflict(err) {
			return fmt.Errorf("failed to initialize read marker: %w", err)
		}
		current, getErr := bucket.Get(ctx, key)
		if getErr != nil {
			return fmt.Errorf("re-read concurrently initialized read marker: %w", getErr)
		}
		revision = current.Revision()
	}
	if err := s.index.waitForRevision(ctx, key, revision); err != nil {
		return fmt.Errorf("wait for initialized read marker: %w", err)
	}
	return nil
}
