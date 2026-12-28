package core

import (
	"context"
	"encoding/binary"
	"fmt"
	"time"

	"github.com/chattocorp/chatto/pkg/jetstreamutil"
)

// The reserved "all" token cannot be a room or event ID. An empty root
// selects the room timeline. A shared marker covers roots and replies.
const (
	allRoomsScope       = "all"
	roomAndThreadsScope = "all"
)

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

// effectiveReadPosition returns the latest applicable position, but always
// the exact key's revision and existence for conditional writes.
func (s *ReadStateModel) effectiveReadPosition(ctx context.Context, userID, roomID, rootID string) (readPosition, uint64, bool, error) {
	pos, rev, exists, err := s.exactReadPosition(ctx, userID, roomID, rootID)
	if err != nil || roomID == allRoomsScope {
		return pos, rev, exists, err
	}
	through, _, _, err := s.exactReadPosition(ctx, userID, allRoomsScope, roomAndThreadsScope)
	if err != nil {
		return readPosition{}, 0, false, err
	}
	if rootID != roomAndThreadsScope {
		shared, _, _, err := s.exactReadPosition(ctx, userID, roomID, roomAndThreadsScope)
		if err != nil {
			return readPosition{}, 0, false, err
		}
		if shared.seq > through.seq {
			through = shared
		}
	}
	if through.seq <= pos.seq {
		return pos, rev, exists, nil
	}
	// Never expose the shared anchor. Project it onto the requested timeline.
	switch rootID {
	case "":
		room, ok := s.rooms.room(roomID)
		if !ok {
			return readPosition{}, 0, false, ErrNotFound
		}
		through, err = s.lastReadableRoomEventThrough(ctx, KindOfRoom(room), userID, roomID, through.seq)
		if err != nil {
			return readPosition{}, 0, false, err
		}
	case roomAndThreadsScope:
		// An internal room-wide write compares directly with the server cutoff.
	default:
		through = s.coveredThreadPosition(roomID, rootID, through.seq)
	}
	if through.after(pos) {
		pos = through
	}
	return pos, rev, exists, nil
}

func (s *ReadStateModel) exactReadPosition(ctx context.Context, userID, roomID, rootID string) (readPosition, uint64, bool, error) {
	if rootID == "" {
		entry, exists, err := s.index.roomMarker(ctx, userID, roomID)
		if err != nil || !exists {
			return readPosition{}, 0, false, err
		}
		return s.readPosition(roomID, string(entry.value)), entry.revision, true, nil
	}
	entry, exists, err := s.index.threadMarker(ctx, userID, roomID, rootID)
	if err != nil || !exists {
		return readPosition{}, 0, false, err
	}
	pos, err := s.storedReadPosition(ctx, roomID, entry.value)
	return pos, entry.revision, true, err
}

// A marker from another replica can arrive before its message. Only treat
// it as empty after the timeline catches up. Keep the key's revision for CAS.
func (s *ReadStateModel) storedReadPosition(ctx context.Context, roomID string, value []byte) (readPosition, error) {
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

// markerAdvance reports the positions observed by the successful write or no-op.
type markerAdvance struct {
	previous, current readPosition
	updated           bool
}

// advanceReadMarker applies the same revision check to individual and shared
// markers. The key layout stays compatible with existing room and thread reads.
func (s *ReadStateModel) advanceReadMarker(ctx context.Context, userID, roomID, rootID, eventID string) (*markerAdvance, error) {
	var key string
	if rootID == "" {
		key = roomReadEventKey(userID, roomID)
	} else {
		key = threadLastOpenedKey(userID, roomID, rootID)
	}
	next := s.readPosition(roomID, eventID)
	bucket := s.index.kv
	for range maxReadMarkerUpdateRetries {
		previous, revision, exists, err := s.effectiveReadPosition(ctx, userID, roomID, rootID)
		if err != nil {
			return nil, err
		}
		if !next.after(previous) {
			return &markerAdvance{previous: previous, current: previous}, nil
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
		return &markerAdvance{previous: previous, current: next, updated: true}, nil
	}
	return nil, fmt.Errorf("read marker update failed after %d retries", maxReadMarkerUpdateRetries)
}
