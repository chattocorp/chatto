package core

import (
	"errors"
	"fmt"
	"slices"
	"strings"

	"google.golang.org/protobuf/proto"

	"github.com/chattocorp/chatto/cli/internal/encryption"
	"github.com/chattocorp/chatto/cli/internal/evtstream"
	"github.com/chattocorp/chatto/cli/internal/pb/chatto/core/projection/v1"
)

var mentionablesSnapshotContractID = snapshotContractID("v3", &projectionv1.MentionablesProjectionSnapshot{})

func (*MentionablesProjection) SnapshotContractID() string {
	return mentionablesSnapshotContractID
}

// Validate the source before resolving a key. Even a shredded login must
// have valid authentication context and a matching key event in the snapshot.
// Capture only inspects projected state under the apply barrier.
func (p *MentionablesProjection) snapshotLoginSource(userID string, login *projectedUserPII) (mentionableLoginSource, error) {
	if login == nil {
		return mentionableLoginSource{}, fmt.Errorf("mentionables snapshot has no login for user %q", userID)
	}
	key := p.deks.pii(userID, login.encrypted.GetContentKeyEpoch())
	if userID == "" || login.eventID == "" || key == nil || login.purpose != "login" ||
		(login.eventType != evtstream.EventUserAccountCreated && login.eventType != evtstream.EventUserLoginChanged) {
		return mentionableLoginSource{}, fmt.Errorf("mentionables snapshot has invalid login source for user %q, event %q", userID, login.eventID)
	}
	return mentionableLoginSource{userID: userID, login: login, key: key}, nil
}

func (p *MentionablesProjection) Snapshot() ([]byte, error) {
	p.RLock()
	defer p.RUnlock()
	snapshot := &projectionv1.MentionablesProjectionSnapshot{}
	// The order is by ID within each kind of owner.
	for _, claim := range slices.SortedFunc(p.claims.All(), func(a, b mentionableClaim) int { return strings.Compare(a.owner.id, b.owner.id) }) {
		switch claim.owner.kind {
		case mentionableOwnerUser:
			if _, err := p.snapshotLoginSource(claim.owner.id, claim.login); err != nil {
				return nil, err
			}
			snapshot.UserLoginSources = append(snapshot.UserLoginSources, &projectionv1.MentionableUserLoginSnapshot{
				UserId: claim.owner.id, Login: snapshotProjectedUserPII(claim.login),
			})
		case mentionableOwnerRole:
			snapshot.RoleNames = append(snapshot.RoleNames, claim.owner.id)
		}
	}
	snapshot.Keys = p.deks.snapshot()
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
	if !restored.deks.restore(snapshot.GetKeys()) {
		return fmt.Errorf("mentionables snapshot has invalid or repeated key")
	}
	seenUsers := make(map[string]struct{}, len(snapshot.GetUserLoginSources()))
	for _, row := range snapshot.GetUserLoginSources() {
		value, err := restoreProjectedUserPII(row.GetLogin())
		if err != nil {
			return fmt.Errorf("mentionables snapshot login: %w", err)
		}
		source, err := restored.snapshotLoginSource(row.GetUserId(), value)
		if err != nil {
			return err
		}
		if !insertUnique(seenUsers, source.userID, struct{}{}) {
			return fmt.Errorf("mentionables snapshot repeats user %q", source.userID)
		}
		login, err := source.resolve(restored.dekResolver)
		if errors.Is(err, encryption.ErrKeyNotFound) {
			// A shredding request after the cutoff can destroy the key before
			// restart. Cold replay also skips this login (ADR-007).
			continue
		}
		key := mentionableLookupKey(login)
		if err != nil || key == "" {
			return fmt.Errorf("mentionables snapshot login source could not be restored for user %q, event %q", source.userID, value.eventID)
		}
		restored.setUserLogin(source.userID, key, value)
	}
	seenRoles := make(map[string]struct{}, len(snapshot.GetRoleNames()))
	if err := insertUniqueIDs(seenRoles, snapshot.GetRoleNames(),
		"mentionables snapshot has empty role name", "mentionables snapshot repeats role"); err != nil {
		return err
	}
	for _, roleName := range snapshot.GetRoleNames() {
		restored.addOwner(roleName, mentionableOwner{kind: mentionableOwnerRole, id: roleName})
	}
	p.Lock()
	p.claims, p.deks = restored.claims, restored.deks
	p.Unlock()
	return nil
}
