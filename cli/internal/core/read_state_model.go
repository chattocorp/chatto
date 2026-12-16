package core

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/charmbracelet/log"

	"github.com/chattocorp/chatto/pkg/jetstreamutil"
)

// MarkServerAsRead takes one cutoff across rooms, DMs and threads. Retrying
// after a partial write also repairs notification state when the cursor is current.
func (s *ReadStateModel) MarkServerAsRead(ctx context.Context, actorID string) error {
	if err := requireAuthenticatedActor(actorID); err != nil {
		return err
	}
	if err := s.rooms.timeline.Projector().WaitForCurrent(ctx); err != nil {
		return err
	}
	id := s.rooms.timeline.Projection().lastServerPostID()
	if id == "" {
		return nil
	}
	return s.markSharedRead(ctx, actorID, allRoomsScope, id)
}

// markSharedRead covers the room or server with one marker and one notification
// boundary. A retry can repair notifications even when the marker is current.
func (s *ReadStateModel) markSharedRead(ctx context.Context, userID, roomID, eventID string) error {
	advance, err := s.advanceReadMarker(ctx, userID, roomID, roomAndThreadsScope, eventID)
	if err != nil {
		return err
	}
	changed, err := s.notifications.MarkCoveredRead(ctx, userID, roomID, roomAndThreadsScope, eventID)
	if advance.updated || changed {
		s.notifyReadStateChanged(ctx, userID, roomID, true)
	}
	return err
}

// MarkReadResult contains the visible timeline positions before and after a read.
// Zero means that the timeline has no read marker.
type MarkReadResult struct {
	LastReadAt         time.Time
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

// MarkRoomAsRead includes all thread posts only on explicit, unanchored reads.
// Advance one marker. Notification boundaries remain separate and safe to retry.
func (s *ReadStateModel) MarkRoomAsRead(ctx context.Context, actorID, roomID, upToEventID string, includeThreads bool) (*MarkReadResult, error) {
	if includeThreads && upToEventID != "" {
		return nil, invalidArgument("include_threads requires an empty up_to_event_id")
	}
	room, kind, err := s.policy.requireRoomMessageReader(ctx, actorID, roomID)
	if err != nil {
		return nil, err
	}

	if includeThreads {
		return s.markRoomAndThreadsAsRead(ctx, actorID, room.Id)
	}
	id, err := s.roomReadAnchor(ctx, actorID, kind, room.Id, upToEventID)
	if err != nil {
		return nil, err
	}
	if id == "" {
		return &MarkReadResult{}, nil
	}
	advance, err := s.advanceReadMarker(ctx, actorID, room.Id, "", id)
	if err != nil {
		return nil, err
	}
	changed, err := s.notifications.MarkCoveredRead(ctx, actorID, room.Id, "", advance.current.id)
	if advance.updated || changed {
		s.notifyReadStateChanged(ctx, actorID, room.Id, false)
	}
	if err != nil {
		return nil, fmt.Errorf("reconcile room read state with notifications: %w", err)
	}
	return &MarkReadResult{LastReadAt: advance.current.at, PreviousLastReadAt: advance.previous.at}, nil
}

// A shared cutoff can be a reply or a hidden post. Return only room timestamps.
func (s *ReadStateModel) markRoomAndThreadsAsRead(ctx context.Context, userID, roomID string) (*MarkReadResult, error) {
	if err := s.rooms.timeline.Projector().WaitForCurrent(ctx); err != nil {
		return nil, err
	}
	previous, _, _, err := s.effectiveReadPosition(ctx, userID, roomID, "")
	if err != nil {
		return nil, err
	}
	through, ok := s.rooms.lastRoomMessageEntry(roomID)
	if !ok {
		return &MarkReadResult{PreviousLastReadAt: previous.at, LastReadAt: previous.at}, nil
	}
	if err := s.markSharedRead(ctx, userID, roomID, through.EventID); err != nil {
		return nil, err
	}
	current, _, _, err := s.effectiveReadPosition(ctx, userID, roomID, "")
	if err != nil {
		return nil, err
	}
	return &MarkReadResult{PreviousLastReadAt: previous.at, LastReadAt: current.at}, nil
}

// MarkThreadAsRead advances one thread to the given message or its latest post.
func (s *ReadStateModel) MarkThreadAsRead(ctx context.Context, actorID, roomID, threadRootEventID, upToEventID string) (*MarkReadResult, error) {
	room, kind, err := s.policy.requireThreadMessageReader(ctx, actorID, roomID, threadRootEventID)
	if err != nil {
		return nil, err
	}
	if _, err := s.policy.requireThreadRoot(ctx, kind, room.Id, threadRootEventID); err != nil {
		return nil, err
	}

	markerEventID, err := s.threadReadAnchor(ctx, kind, room.Id, threadRootEventID, upToEventID)
	if err != nil {
		return nil, err
	}
	advance, err := s.advanceReadMarker(ctx, actorID, room.Id, threadRootEventID, markerEventID)
	if err != nil {
		return nil, err
	}
	if advance.updated {
		following := s.rooms.threadFollowState(actorID, room.Id, threadRootEventID) == ThreadFollowStateFollowing
		s.publishThreadViewerStateChangedEvent(ctx, actorID, room.Id, threadRootEventID, following)
	}
	changed, err := s.notifications.MarkCoveredRead(ctx, actorID, room.Id, threadRootEventID, markerEventID)
	if advance.updated || changed {
		s.integration.NotifyNotificationUnreadStateChanged(ctx, actorID, actorID, room.Id, threadRootEventID)
	}
	if err != nil {
		return nil, fmt.Errorf("reconcile thread read state with notifications: %w", err)
	}
	return &MarkReadResult{LastReadAt: advance.current.at, PreviousLastReadAt: advance.previous.at}, nil
}

func (s *ReadStateModel) roomReadAnchor(ctx context.Context, actorID string, kind RoomKind, roomID, eventID string) (string, error) {
	if strings.TrimSpace(eventID) == "" {
		id, _, _, err := s.GetRoomLastReadableEvent(ctx, kind, actorID, roomID)
		return id, err
	}
	event, err := s.integration.GetRoomEventByEventID(ctx, kind, roomID, eventID)
	if err != nil {
		return "", err
	}
	if event == nil {
		return "", fmt.Errorf("up_to_event_id event not found: %w", ErrNotFound)
	}
	message := event.GetMessagePosted()
	if message == nil || message.GetInThread() != "" || message.GetEchoOfEventId() != "" {
		return "", invalidArgument("up_to_event_id must identify a root message in the room timeline")
	}
	allowed, err := s.policy.CanReadMessage(ctx, actorID, kind, roomID, event.Id)
	if err != nil {
		return "", err
	}
	if !allowed {
		return "", ErrPermissionDenied
	}
	if createdAt := event.GetCreatedAt(); createdAt != nil && !createdAt.AsTime().IsZero() {
		return event.Id, nil
	}
	id, _, _, err := s.GetRoomLastReadableEvent(ctx, kind, actorID, roomID)
	return id, err
}

func (s *ReadStateModel) threadReadAnchor(ctx context.Context, kind RoomKind, roomID, threadRootEventID, eventID string) (string, error) {
	if strings.TrimSpace(eventID) == "" {
		return s.latestThreadMessageEventID(threadRootEventID), nil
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
	pos, _, _, err := s.effectiveReadPosition(ctx, actorID, roomID, "")
	if err != nil || pos.id == "" {
		return nil, err
	}
	if s.rooms.roomHistoryCutoff(roomID, actorID) != 0 {
		allowed, err := s.policy.CanReadMessage(ctx, actorID, kind, roomID, pos.id)
		if err != nil || !allowed {
			return nil, err
		}
	}
	return &ReadMarker{EventID: pos.id, LastReadAt: pos.at}, nil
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
	pos, _, _, err := s.effectiveReadPosition(ctx, actorID, roomID, rootID)
	if err != nil || (pos.at.IsZero() && pos.id == "") {
		return nil, err
	}
	return &ReadMarker{EventID: pos.id, LastReadAt: pos.at}, nil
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
