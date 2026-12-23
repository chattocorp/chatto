package core

import (
	"fmt"
	"github.com/chattocorp/chatto/cli/internal/pb/chatto/core/projection/v1"
	"slices"

	"google.golang.org/protobuf/proto"
)

var contentKeySnapshotContractID = snapshotContractID("v1", &projectionv1.ContentKeyProjectionSnapshot{})

func (*ContentKeyProjection) SnapshotContractID() string {
	return contentKeySnapshotContractID
}

func (p *ContentKeyProjection) Snapshot() ([]byte, error) {
	p.RLock()
	defer p.RUnlock()
	snapshot := &projectionv1.ContentKeyProjectionSnapshot{ReplayGuard: snapshotReplayGuard(p.replayGuard)}
	snapshot.ShreddedUserIds = sortedMapKeys(p.shreddedUsers)
	for key := range p.keys.All() {
		snapshot.Keys = append(snapshot.Keys, key.event(p.users.Resolve(key.user)))
	}
	slices.SortFunc(snapshot.Keys, compareUserDEKs)
	return proto.MarshalOptions{Deterministic: true}.Marshal(snapshot)
}

func (p *ContentKeyProjection) Restore(data []byte) error {
	snapshot := &projectionv1.ContentKeyProjectionSnapshot{}
	if len(data) > 0 {
		if err := proto.Unmarshal(data, snapshot); err != nil {
			return fmt.Errorf("unmarshal content key snapshot: %w", err)
		}
	}
	guard, err := restoreReplayGuard(snapshot.GetReplayGuard())
	if err != nil {
		return fmt.Errorf("content key snapshot replay guard: %w", err)
	}
	restored := NewContentKeyProjection()
	restored.replayGuard = guard
	for _, userID := range snapshot.GetShreddedUserIds() {
		if userID == "" {
			return fmt.Errorf("content key snapshot has empty shredded user id")
		}
		if _, duplicate := restored.shreddedUsers[userID]; duplicate {
			return fmt.Errorf("content key snapshot repeats shredded user %q", userID)
		}
		restored.shreddedUsers[userID] = struct{}{}
	}
	for _, key := range snapshot.GetKeys() {
		if !validUserDEK(key) {
			return fmt.Errorf("content key snapshot has invalid key")
		}
		if user, known := restored.users.Lookup(key.GetUserId()); known {
			if _, duplicate := restored.keys.Get(contentKeyID{user, key.GetPurpose(), key.GetEpoch()}); duplicate {
				return fmt.Errorf("content key snapshot repeats a key")
			}
		}
		restored.applyDEKGeneratedLocked(key)
	}
	p.Lock()
	p.contentKeyState = restored.contentKeyState
	p.Unlock()
	return nil
}
