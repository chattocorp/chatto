package core

import (
	"errors"
	"fmt"

	"github.com/chattocorp/chatto/cli/internal/pb/chatto/core/projection/v1"
)

// insertUnique keeps the first value and returns false for a repeated key.
func insertUnique[K comparable, V any](m map[K]V, key K, value V) bool {
	if _, exists := m[key]; exists {
		return false
	}
	m[key] = value
	return true
}

// insertUniqueIDs fills a temporary set. Use it only when the duplicate
// error already includes the quoted ID.
func insertUniqueIDs(set map[string]struct{}, ids []string, emptyMessage, duplicatePrefix string) error {
	for _, id := range ids {
		if id == "" {
			return errors.New(emptyMessage)
		}
		if !insertUnique(set, id, struct{}{}) {
			return fmt.Errorf("%s %q", duplicatePrefix, id)
		}
	}
	return nil
}

func snapshotReplayGuard(guard projectionReplayGuard) *projectionv1.ProjectionReplayGuardSnapshot {
	snapshot := &projectionv1.ProjectionReplayGuardSnapshot{
		HighestSequence:   guard.highestSeq,
		CompatibilityMode: guard.compatibilityMode,
		ReplayComplete:    guard.replayComplete,
	}
	if guard.compatibilityMode {
		snapshot.EventIds = sortedMapKeys(guard.eventIDs)
	}
	return snapshot
}

func restoreReplayGuard(snapshot *projectionv1.ProjectionReplayGuardSnapshot) (projectionReplayGuard, error) {
	guard := newProjectionReplayGuard()
	if snapshot == nil {
		return guard, nil
	}
	guard.highestSeq = snapshot.GetHighestSequence()
	guard.compatibilityMode = snapshot.GetCompatibilityMode()
	guard.replayComplete = snapshot.GetReplayComplete()
	if len(snapshot.GetEventIds()) > 0 && !guard.compatibilityMode {
		return projectionReplayGuard{}, fmt.Errorf("snapshot replay guard has event IDs outside compatibility mode")
	}
	if err := insertUniqueIDs(guard.eventIDs, snapshot.GetEventIds(),
		"snapshot replay guard has an empty event ID", "snapshot replay guard repeats event ID"); err != nil {
		return projectionReplayGuard{}, err
	}
	if guard.replayComplete && !guard.compatibilityMode {
		guard.eventIDs = nil
	}
	return guard, nil
}
