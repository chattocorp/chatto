package core

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/charmbracelet/log"

	"github.com/chattocorp/chatto/pkg/jetstreamutil"
)

// allThreadsScope is a reserved KV suffix, never a 14-character event ID.
// This key covers the room and every thread. For notification boundaries
// the same suffix covers threads only. The room has its own boundary.
const allThreadsScope = "all"

// allRoomsScope occupies the room segment of a server-wide marker. Real room
// IDs cannot equal this token. Only the server command writes this scope.
const allRoomsScope = "all"

// readPosition uses stream order locally. Only stable event IDs are persisted.
// Legacy timestamp markers have no sequence.
type readPosition struct {
	id  string
	seq uint64
	at  time.Time
}

func (p readPosition) after(other readPosition) bool {
	if p.seq != 0 && other.seq != 0 {
		return p.seq > other.seq
	}
	return p.at.After(other.at)
}

func (s *ReadStateModel) readPosition(roomID, id string) readPosition {
	if entry, ok := s.rooms.timelineEntry(id); ok && (roomID == allRoomsScope || entry.RoomID == roomID) {
		return readPosition{id: id, seq: entry.StreamSeq, at: entry.CreatedAt}
	}
	return readPosition{id: id}
}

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
	advance, err := s.advanceThreadLastReadEventID(ctx, KindChannel, actorID, allRoomsScope, allThreadsScope, id)
	if err != nil {
		return err
	}
	count, err := s.notifications.MarkCoveredRead(ctx, actorID, allRoomsScope, allThreadsScope, id)
	if advance.updated || count > 0 {
		s.notifyReadStateChanged(ctx, actorID, allRoomsScope, true)
	}
	return err
}

// MarkRoomAsReadResult describes the timestamp response for a room-level read
// marker update.
type MarkRoomAsReadResult struct {
	LastReadAt         time.Time
	PreviousLastReadAt time.Time
}

// MarkThreadAsReadResult describes the timestamp response for a thread-level
// read marker update.
type MarkThreadAsReadResult struct {
	// updated reports a successful marker write.
	updated bool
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

// MarkRoomAsRead includes all thread posts only on explicit, unanchored reads.
// Advance one marker. Notification boundaries remain separate and safe to retry.
func (s *ReadStateModel) MarkRoomAsRead(ctx context.Context, actorID, roomID, upToEventID string, includeThreads bool) (*MarkRoomAsReadResult, error) {
	if includeThreads && upToEventID != "" {
		return nil, invalidArgument("include_threads requires an empty up_to_event_id")
	}
	room, kind, err := s.policy.requireRoomMessageReader(ctx, actorID, roomID)
	if err != nil {
		return nil, err
	}

	var current readPosition
	var previousTime time.Time
	changed := false
	// A notification write can fail after the marker commits. The other
	// sessions still need to refresh the state that did change.
	defer func() {
		if changed {
			s.notifyReadStateChanged(ctx, actorID, room.Id, includeThreads)
		}
	}()

	if includeThreads {
		// Another replica may have accepted replies that are not in this timeline yet.
		if err := s.rooms.timeline.Projector().WaitForCurrent(ctx); err != nil {
			return nil, err
		}
		previous, _, _, err := s.roomReadPosition(ctx, actorID, room.Id)
		if err != nil {
			return nil, err
		}
		previousTime = previous.at
		if through, ok := s.rooms.lastRoomMessageEntry(room.Id); ok {
			advance, err := s.advanceThreadLastReadEventID(ctx, kind, actorID, room.Id, allThreadsScope, through.EventID)
			if err != nil {
				return nil, err
			}
			changed = advance.updated
			current, _, _, err = s.roomReadPosition(ctx, actorID, room.Id)
			if err != nil {
				return nil, err
			}
			count, err := s.notifications.MarkCoveredRead(ctx, actorID, room.Id, allThreadsScope, through.EventID)
			if err != nil {
				return nil, fmt.Errorf("reconcile thread read state with notifications: %w", err)
			}
			changed = changed || count > 0
		}
	} else {
		id, err := s.roomReadAnchor(ctx, actorID, kind, room.Id, upToEventID)
		if err != nil {
			return nil, err
		}
		if id != "" {
			advance, err := s.AdvanceLastReadEventID(ctx, kind, actorID, room.Id, id)
			if err != nil {
				return nil, err
			}
			current = readPosition{id: advance.CurrentEventID, at: advance.CurrentTime}
			previousTime = advance.PreviousTime
			changed = advance.Updated
		}
	}
	badgeUnread, err := s.notifications.HasNotificationUnread(ctx, actorID, room.Id, "")
	if err != nil {
		return nil, fmt.Errorf("read room Badge state: %w", err)
	}
	changed = changed || badgeUnread
	if current.id != "" {
		count, err := s.notifications.MarkCoveredRead(ctx, actorID, room.Id, "", current.id)
		if err != nil {
			return nil, fmt.Errorf("reconcile room read state with notifications: %w", err)
		}
		changed = changed || count > 0
	}
	return &MarkRoomAsReadResult{LastReadAt: current.at, PreviousLastReadAt: previousTime}, nil
}

// MarkThreadAsRead advances one thread to the given message or its latest post.
func (s *ReadStateModel) MarkThreadAsRead(ctx context.Context, actorID, roomID, threadRootEventID, upToEventID string) (*MarkThreadAsReadResult, error) {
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
	result, err := s.advanceThreadLastReadEventID(ctx, kind, actorID, room.Id, threadRootEventID, markerEventID)
	if err != nil {
		return nil, err
	}
	// A retry can repair a missing notification boundary without moving the
	// cursor. A newer unread reply does not change what this anchor covers.
	changed := result.updated
	if !changed {
		boundary, _, err := s.notifications.notificationReadBoundary(ctx, actorID, room.Id, threadRootEventID)
		if err != nil {
			return nil, err
		}
		changed = s.readPosition(room.Id, markerEventID).seq > boundary.targetSequence
	}
	count, err := s.notifications.MarkCoveredRead(ctx, actorID, room.Id, threadRootEventID, markerEventID)
	if err != nil {
		return nil, fmt.Errorf("reconcile thread read state with notifications: %w", err)
	}
	if changed || count > 0 {
		s.integration.NotifyNotificationUnreadStateChanged(ctx, actorID, actorID, room.Id, threadRootEventID)
	}
	return result, nil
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
	pos, _, _, err := s.roomReadPosition(ctx, actorID, roomID)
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
	pos, _, _, err := s.threadReadPosition(ctx, actorID, roomID, rootID)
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
