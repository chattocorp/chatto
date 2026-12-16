package core

import (
	"context"

	pubsubv1 "github.com/chattocorp/chatto/cli/internal/pb/chatto/core/pubsub/v1"
	realtimev1 "github.com/chattocorp/chatto/cli/internal/pb/chatto/realtime/v1"
)

// coveredThreadPosition maps the shared cutoff to a message in this thread.
// A thread started after the cutoff has no inherited marker.
func (s *ReadStateModel) coveredThreadPosition(roomID, rootID string, through uint64) readPosition {
	root := s.readPosition(roomID, rootID)
	if root.seq == 0 || root.seq > through {
		return readPosition{}
	}
	id := s.rooms.threads.Projection().lastReplyThrough(rootID, through)
	return s.readPosition(roomID, id)
}

// HasUnreadReplies compares the latest visible reply with the effective cursor.
// The caller must check access to the thread before requesting viewer state.
func (s *ReadStateModel) HasUnreadReplies(ctx context.Context, userID, roomID, rootID, latestID string) (bool, error) {
	pos, _, _, err := s.effectiveReadPosition(ctx, userID, roomID, rootID)
	if err != nil {
		return false, err
	}
	return s.readPosition(roomID, latestID).after(pos), nil
}

func (s *ReadStateModel) latestThreadMessageEventID(threadRootEventID string) string {
	threads := s.rooms.threads.Projection()
	threads.RLock()
	defer threads.RUnlock()
	root, _ := threads.eventIDs.Lookup(threadRootEventID)
	if replyID := threads.latestReplyLocked(root); replyID != "" {
		return replyID
	}
	return threadRootEventID
}

// publishThreadViewerStateChangedEvent publishes a user-scoped thread state
// invalidation. It fires for follow changes and read-marker advances; projection
// transports hydrate the complete current root row from its identifiers.
func (s *ReadStateModel) publishThreadViewerStateChangedEvent(ctx context.Context, userID, roomID, threadRootEventID string, isFollowing bool) {
	event := newPubSubEvent(userID, &pubsubv1.PubSubEvent{
		Event: &pubsubv1.PubSubEvent_ThreadViewerStateChanged{
			ThreadViewerStateChanged: &realtimev1.ThreadViewerStateChangedEvent{
				RoomId:            roomID,
				ThreadRootEventId: threadRootEventID,
				IsFollowing:       isFollowing,
			},
		},
	})

	if err := s.integration.publishUserPubSubEvent(ctx, userID, event); err != nil {
		s.logger.Warn("Failed to publish thread follow changed event", "error", err, "user_id", userID, "thread_root_event_id", threadRootEventID)
	}
}
