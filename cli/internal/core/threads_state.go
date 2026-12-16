package core

import (
	"context"
	"encoding/binary"
	"fmt"
	"time"

	pubsubv1 "github.com/chattocorp/chatto/cli/internal/pb/chatto/core/pubsub/v1"
	realtimev1 "github.com/chattocorp/chatto/cli/internal/pb/chatto/realtime/v1"
	"github.com/chattocorp/chatto/pkg/jetstreamutil"
)

// threadReadPosition keeps the exact key's revision for compare-and-swap,
// even if a wider scope supplies the newer position.
func (s *ReadStateModel) threadReadPosition(ctx context.Context, userID, roomID, rootID string) (readPosition, uint64, bool, error) {
	pos, revision, exists, err := s.exactThreadPosition(ctx, userID, roomID, rootID)
	if err != nil || roomID == allRoomsScope {
		return pos, revision, exists, err
	}
	// A room-wide marker inherits only the server position. An individual
	// thread also inherits the room-wide position, projected onto its replies.
	through, _, _, err := s.exactThreadPosition(ctx, userID, allRoomsScope, allThreadsScope)
	if err != nil {
		return readPosition{}, 0, false, err
	}
	if rootID != allThreadsScope {
		room, _, _, err := s.exactThreadPosition(ctx, userID, roomID, allThreadsScope)
		if err != nil {
			return readPosition{}, 0, false, err
		}
		if room.seq > through.seq {
			through = room
		}
		if through.seq > pos.seq {
			through = s.coveredThreadPosition(roomID, rootID, through.seq)
		}
	}
	if through.seq > pos.seq && through.after(pos) {
		pos = through
	}
	return pos, revision, exists, nil
}

func (s *ReadStateModel) exactThreadPosition(ctx context.Context, userID, roomID, rootID string) (readPosition, uint64, bool, error) {
	entry, exists, err := s.index.threadMarker(ctx, userID, roomID, rootID)
	if err != nil || !exists {
		return readPosition{}, 0, false, err
	}
	pos, err := s.storedThreadPosition(ctx, roomID, entry.value)
	return pos, entry.revision, true, err
}

// A marker from another replica can arrive before its message. Only treat
// it as empty after the timeline catches up. Keep the key's revision for CAS.
func (s *ReadStateModel) storedThreadPosition(ctx context.Context, roomID string, value []byte) (readPosition, error) {
	if len(value) == 0 {
		return readPosition{}, nil
	}
	if len(value) == 8 {
		return readPosition{at: time.Unix(0, int64(binary.BigEndian.Uint64(value)))}, nil
	}
	pos := s.readPosition(roomID, string(value))
	if pos.seq != 0 {
		return pos, nil
	}
	if err := s.rooms.timeline.Projector().WaitForCurrent(ctx); err != nil {
		return readPosition{}, err
	}
	pos = s.readPosition(roomID, pos.id)
	if pos.seq == 0 {
		return readPosition{}, nil
	}
	return pos, nil
}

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

// GetThreadLastOpened returns the last covered post in this thread, or zero.
func (s *ReadStateModel) GetThreadLastOpened(ctx context.Context, kind RoomKind, userID, roomID, threadRootEventID string) (time.Time, error) {
	pos, _, _, err := s.threadReadPosition(ctx, userID, roomID, threadRootEventID)
	return pos.at, err
}

// HasUnreadReplies compares the latest visible reply with the effective cursor.
// The caller must check access to the thread before requesting viewer state.
func (s *ReadStateModel) HasUnreadReplies(ctx context.Context, userID, roomID, rootID, latestID string) (bool, error) {
	pos, _, _, err := s.threadReadPosition(ctx, userID, roomID, rootID)
	if err != nil {
		return false, err
	}
	return s.readPosition(roomID, latestID).after(pos), nil
}

// SetThreadLastReadEventID stores eventID as the latest thread message the user
// has seen, but only if it is newer than the existing marker (advance-only).
// Returns the previous marker time (zero if never opened before).
func (s *ReadStateModel) SetThreadLastReadEventID(ctx context.Context, kind RoomKind, userID, roomID, threadRootEventID, eventID string) (time.Time, error) {
	result, err := s.advanceThreadLastReadEventID(ctx, kind, userID, roomID, threadRootEventID, eventID)
	if err != nil {
		return time.Time{}, err
	}
	return result.PreviousLastReadAt, nil
}

// advanceThreadLastReadEventID returns the timestamps from the successful CAS
// decision, including the retained marker when the request does not advance it.
func (s *ReadStateModel) advanceThreadLastReadEventID(ctx context.Context, kind RoomKind, userID, roomID, threadRootEventID, eventID string) (*MarkThreadAsReadResult, error) {
	next := s.readPosition(roomID, eventID)
	return s.advanceThreadPosition(ctx, kind, userID, roomID, threadRootEventID, next, []byte(eventID))
}

// SetThreadLastOpenedAt retains compatibility with legacy timestamp callers.
func (s *ReadStateModel) SetThreadLastOpenedAt(ctx context.Context, kind RoomKind, userID, roomID, threadRootEventID string, ts time.Time) (time.Time, error) {
	buf := make([]byte, 8)
	binary.BigEndian.PutUint64(buf, uint64(ts.UnixNano()))
	result, err := s.advanceThreadPosition(ctx, kind, userID, roomID, threadRootEventID, readPosition{at: ts}, buf)
	if err != nil {
		return time.Time{}, err
	}
	return result.PreviousLastReadAt, nil
}

// advanceThreadPosition updates only the requested key. Room-wide reads use
// one room invalidation instead of publishing a change for each thread.
func (s *ReadStateModel) advanceThreadPosition(ctx context.Context, kind RoomKind, userID, roomID, rootID string, next readPosition, value []byte) (*MarkThreadAsReadResult, error) {
	bucket := s.index.kv
	key := threadLastOpenedKey(userID, roomID, rootID)
	for range maxReadMarkerUpdateRetries {
		previous, revision, exists, err := s.threadReadPosition(ctx, userID, roomID, rootID)
		if err != nil {
			return nil, err
		}
		if !next.after(previous) {
			return &MarkThreadAsReadResult{PreviousLastReadAt: previous.at, LastReadAt: previous.at}, nil
		}
		var written uint64
		if exists {
			written, err = bucket.Update(ctx, key, value, revision)
		} else {
			written, err = bucket.Create(ctx, key, value)
		}
		if jetstreamutil.IsSequenceConflict(err) {
			if err := s.index.waitForRevisionAfter(ctx, key, revision); err != nil {
				return nil, err
			}
			continue
		}
		if err != nil {
			return nil, fmt.Errorf("advance thread read marker: %w", err)
		}
		if err := s.index.waitForRevision(ctx, key, written); err != nil {
			return nil, err
		}
		if rootID != allThreadsScope {
			s.publishThreadViewerStateChangedEvent(ctx, userID, kind, roomID, rootID, s.rooms.threadFollowState(userID, roomID, rootID) == ThreadFollowStateFollowing)
		}
		return &MarkThreadAsReadResult{PreviousLastReadAt: previous.at, LastReadAt: next.at, updated: true}, nil
	}
	return nil, fmt.Errorf("thread read marker update failed after %d retries", maxReadMarkerUpdateRetries)
}

// SetThreadLastOpened records the latest current reply in the thread as read.
// Returns the previous marker time (zero if never opened before).
func (s *ReadStateModel) SetThreadLastOpened(ctx context.Context, kind RoomKind, userID, roomID, threadRootEventID string) (time.Time, error) {
	latestID := s.latestThreadMessageEventID(threadRootEventID)
	if latestID == "" {
		return time.Time{}, nil
	}
	return s.SetThreadLastReadEventID(ctx, kind, userID, roomID, threadRootEventID, latestID)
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
func (s *ReadStateModel) publishThreadViewerStateChangedEvent(ctx context.Context, userID string, kind RoomKind, roomID, threadRootEventID string, isFollowing bool) {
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
