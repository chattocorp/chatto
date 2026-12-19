package core

import (
	"errors"
	"fmt"
	"sort"

	"google.golang.org/protobuf/proto"

	"github.com/chattocorp/chatto/cli/internal/encryption"
	evtv1 "github.com/chattocorp/chatto/cli/internal/pb/chatto/core/evt/v1"
	"github.com/chattocorp/chatto/cli/internal/pb/chatto/core/projection/v1"
)

var mentionablesSnapshotContractID = snapshotContractID("v2", &projectionv1.MentionablesProjectionSnapshot{})

func (*MentionablesProjection) SnapshotContractID() string {
	return mentionablesSnapshotContractID
}

func (p *MentionablesProjection) snapshotLoginSource(event *evtv1.Event) (mentionableLoginSource, error) {
	source := p.loginSource(event)
	if event.GetId() == "" || source.userID == "" || source.key == nil {
		return source, fmt.Errorf("mentionables snapshot has invalid login source for user %q, event %q", source.userID, event.GetId())
	}
	return source, nil
}

func (p *MentionablesProjection) Snapshot() ([]byte, error) {
	p.RLock()
	defer p.RUnlock()
	snapshot := &projectionv1.MentionablesProjectionSnapshot{}
	if len(p.userLogins) != len(p.userLoginSources) {
		return nil, fmt.Errorf("mentionables snapshot login and source counts differ")
	}
	for _, userID := range sortedMapKeys(p.userLoginSources) {
		event := p.userLoginSources[userID]
		source, err := p.snapshotLoginSource(event)
		if err != nil {
			return nil, err
		}
		if source.userID != userID || p.userLogins[userID] == "" {
			return nil, fmt.Errorf("mentionables snapshot has unmatched login source for user %q, event %q", userID, event.GetId())
		}
		snapshot.UserLoginSources = append(snapshot.UserLoginSources, proto.Clone(event).(*evtv1.Event))
	}
	for _, userID := range sortedMapKeys(p.dekEvents) {
		purposes := make([]int, 0, len(p.dekEvents[userID]))
		for purpose := range p.dekEvents[userID] {
			purposes = append(purposes, int(purpose))
		}
		sort.Ints(purposes)
		for _, rawPurpose := range purposes {
			purpose := evtv1.UserDEKPurpose(rawPurpose)
			epochs := make([]int, 0, len(p.dekEvents[userID][purpose]))
			for epoch := range p.dekEvents[userID][purpose] {
				epochs = append(epochs, int(epoch))
			}
			sort.Ints(epochs)
			for _, epoch := range epochs {
				snapshot.Keys = append(snapshot.Keys, proto.Clone(p.dekEvents[userID][purpose][int32(epoch)]).(*evtv1.UserDEKGeneratedEvent))
			}
		}
	}
	roleSet := make(map[string]struct{})
	for _, owners := range p.owners {
		for owner := range owners {
			if owner.kind == mentionableOwnerRole {
				roleSet[owner.id] = struct{}{}
			}
		}
	}
	snapshot.RoleNames = sortedMapKeys(roleSet)
	return proto.MarshalOptions{Deterministic: true}.Marshal(snapshot)
}

func (p *MentionablesProjection) Restore(data []byte) error {
	snapshot := &projectionv1.MentionablesProjectionSnapshot{}
	if len(data) > 0 {
		if err := proto.Unmarshal(data, snapshot); err != nil {
			return fmt.Errorf("unmarshal mentionables snapshot: %w", err)
		}
	}
	restored := newMentionablesProjectionWithDEKResolver(p.dekResolver)
	seenKeys := make(map[string]struct{}, len(snapshot.GetKeys()))
	for _, key := range snapshot.GetKeys() {
		identity := fmt.Sprintf("%s\x00%d\x00%d", key.GetUserId(), key.GetPurpose(), key.GetEpoch())
		if _, duplicate := seenKeys[identity]; duplicate {
			return fmt.Errorf("mentionables snapshot repeats key")
		}
		seenKeys[identity] = struct{}{}
		restored.applyDEKGenerated(key)
	}
	seenUsers := make(map[string]struct{}, len(snapshot.GetUserLoginSources()))
	for _, event := range snapshot.GetUserLoginSources() {
		source, err := restored.snapshotLoginSource(event)
		if err != nil {
			return err
		}
		if _, duplicate := seenUsers[source.userID]; duplicate {
			return fmt.Errorf("mentionables snapshot repeats user %q", source.userID)
		}
		seenUsers[source.userID] = struct{}{}

		login, err := source.resolve(restored.dekResolver, event.GetId())
		if errors.Is(err, encryption.ErrKeyNotFound) {
			// A shredding request after the cutoff can destroy the key before
			// restart. Cold replay also skips this login (ADR-007).
			continue
		}
		key := mentionableLookupKey(login)
		if err != nil || key == "" {
			return fmt.Errorf("mentionables snapshot login source could not be restored for user %q, event %q", source.userID, event.GetId())
		}
		restored.setUserLogin(source.userID, key, event)
	}
	seenRoles := make(map[string]struct{}, len(snapshot.GetRoleNames()))
	for _, roleName := range snapshot.GetRoleNames() {
		if roleName == "" {
			return fmt.Errorf("mentionables snapshot has empty role name")
		}
		if _, duplicate := seenRoles[roleName]; duplicate {
			return fmt.Errorf("mentionables snapshot repeats role %q", roleName)
		}
		seenRoles[roleName] = struct{}{}
		restored.addOwner(roleName, mentionableOwner{kind: mentionableOwnerRole, id: roleName})
	}
	p.Lock()
	p.owners, p.userLogins, p.userLoginSources, p.dekEvents = restored.owners, restored.userLogins, restored.userLoginSources, restored.dekEvents
	p.Unlock()
	return nil
}
