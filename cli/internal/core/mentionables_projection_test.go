package core

import (
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/proto"

	"github.com/chattocorp/chatto/cli/internal/encryption"
	evtv1 "github.com/chattocorp/chatto/cli/internal/pb/chatto/core/evt/v1"
	"github.com/chattocorp/chatto/cli/internal/pb/chatto/core/projection/v1"
)

func TestMentionablesProjection_RetainsOnlyLoginDigestsAndShredReleasesHandle(t *testing.T) {
	key, err := encryption.GenerateKey()
	require.NoError(t, err)
	p := NewMentionablesProjection(staticProjectionKeyWrapper{key: key}, staticProjectionDEKStore{})
	require.NoError(t, p.Apply(&evtv1.Event{
		Id: "K1",
		Event: &evtv1.Event_UserDekGenerated{UserDekGenerated: &evtv1.UserDEKGeneratedEvent{
			UserId:        "U1",
			Epoch:         1,
			Purpose:       evtv1.UserDEKPurpose_USER_DEK_PURPOSE_USER_PII,
			ContentKeyRef: "dek.test",
		}},
	}, 1))
	contentKey := &messageContentKey{epoch: 1, purpose: evtv1.UserDEKPurpose_USER_DEK_PURPOSE_USER_PII, key: key}
	require.NoError(t, p.Apply(userEvent("E1", time.Now(), accountCreated(t, contentKey, "E1", "U1", "Alice", "Alice A.")), 2))

	p.RLock()
	claim, _ := p.claims.Get(mentionableOwner{kind: mentionableOwnerUser, id: "U1"})
	require.Equal(t, mentionableLookupKey("Alice"), claim.handle)
	require.Zero(t, p.claims.byHandle.Count("alice"))
	p.RUnlock()
	require.False(t, p.Availability("alice", nil).Available)
	p.dekResolver.keyWrapper = staticProjectionKeyWrapper{unwrapErr: errors.New("KMS unavailable")}
	// The process cache still has the key. Drop it, as its lifetime does.
	p.dekResolver.ForgetUser("U1")
	err = p.Apply(userEvent("E1b", time.Now(), loginChanged(t, contentKey, "E1b", "U1", "Alice2")), 3)
	require.ErrorContains(t, err, "KMS unavailable")
	require.False(t, p.Availability("alice", nil).Available)
	require.True(t, p.Availability("alice2", nil).Available)

	require.NoError(t, p.Apply(&evtv1.Event{
		Id: "E2",
		Event: &evtv1.Event_UserKeyShreddingRequested{UserKeyShreddingRequested: &evtv1.UserKeyShreddingRequestedEvent{
			UserId: "U1",
		}},
	}, 4))
	require.True(t, p.Availability("alice", nil).Available)
	p.RLock()
	_, retained := p.claims.Get(mentionableOwner{kind: mentionableOwnerUser, id: "U1"})
	p.RUnlock()
	require.False(t, retained)
}

func TestMentionablesSnapshotMatchesReplayAtEveryCutoff(t *testing.T) {
	key, err := encryption.GenerateKey()
	require.NoError(t, err)
	contentKey := &messageContentKey{epoch: 1, purpose: evtv1.UserDEKPurpose_USER_DEK_PURPOSE_USER_PII, key: key}
	nextKey := &messageContentKey{epoch: 2, purpose: contentKey.purpose, key: key}
	now := time.Unix(1_700_000_000, 0)
	history := []*evtv1.Event{
		{Id: "K1", Event: &evtv1.Event_UserDekGenerated{UserDekGenerated: processCacheTestEvent("U1")}},
		userEvent("E1", now, accountCreated(t, contentKey, "E1", "U1", "First", "Name")),
		userEvent("E2", now, loginChanged(t, nextKey, "E2", "U1", "MissingEpoch")),
		{Id: "K2", Event: &evtv1.Event_UserDekGenerated{UserDekGenerated: &evtv1.UserDEKGeneratedEvent{
			UserId: "U1", Epoch: 2, Purpose: contentKey.purpose, ContentKeyRef: "dek.next",
		}}},
		userEvent("E3", now, loginChanged(t, nextKey, "E3", "U1", "Second")),
		{Id: "S1", Event: &evtv1.Event_UserKeyShreddingRequested{UserKeyShreddingRequested: &evtv1.UserKeyShreddingRequestedEvent{UserId: "U1"}}},
		userKeyShreddedSnapshotTestEvent("S2", "U1"),
		{Id: "D1", Event: &evtv1.Event_UserAccountDeleted{UserAccountDeleted: &evtv1.UserAccountDeletedEvent{UserId: "U1"}}},
	}
	newView := func(unwrapErr error) (*ServerContentView, *MentionablesProjection) {
		keys := NewContentKeyProjection()
		p := NewMentionablesProjection(staticProjectionKeyWrapper{key: key, unwrapErr: unwrapErr}, staticProjectionDEKStore{})
		p.dekResolver.userRevoked = keys.UserShredded
		keys.onUserKeysCleared = p.dekResolver.ForgetUser
		return newServerContentView(
			newInfallibleServerContentComponent("content_keys", keys, keys.Apply),
			newServerContentComponent("mentionables", p, p),
		), p
	}
	apply := func(t *testing.T, view *ServerContentView, i int) {
		t.Helper()
		mutation, err := view.Prepare(history[i], uint64(i+1))
		require.NoError(t, err)
		mutation.Commit()
	}
	live, _ := newView(nil)
	for i, event := range history {
		apply(t, live, i)
		snapshot, err := live.SnapshotComponents()
		require.NoError(t, err)
		for _, tc := range []struct {
			name      string
			unwrapErr error
		}{
			{"intact", nil},
			// A later shredding request can destroy the key before restart,
			// while the published snapshot still predates that request.
			{"shredded", encryption.ErrKeyNotFound},
		} {
			t.Run(event.GetId()+"/"+tc.name, func(t *testing.T) {
				replay, want := newView(tc.unwrapErr)
				restored, got := newView(tc.unwrapErr)
				require.NoError(t, restored.RestoreComponents(snapshot))
				for j := range history {
					apply(t, replay, j)
					if j > i {
						apply(t, restored, j)
					}
					if j >= i {
						require.Equal(t, mentionableHandles(want), mentionableHandles(got))
						wantBytes, err := want.Snapshot()
						require.NoError(t, err)
						gotBytes, err := got.Snapshot()
						require.NoError(t, err)
						require.Equal(t, wantBytes, gotBytes)
					}
				}
			})
		}
	}
}

func TestMentionablesSnapshotKeepsLastAppliedLoginSource(t *testing.T) {
	key, err := encryption.GenerateKey()
	require.NoError(t, err)
	contentKey := &messageContentKey{epoch: 1, purpose: evtv1.UserDEKPurpose_USER_DEK_PURPOSE_USER_PII, key: key}
	p := NewMentionablesProjection(staticProjectionKeyWrapper{key: key}, staticProjectionDEKStore{})
	require.NoError(t, p.Apply(&evtv1.Event{Id: "K1", Event: &evtv1.Event_UserDekGenerated{UserDekGenerated: processCacheTestEvent("U1")}}, 1))
	now := time.Unix(1_700_000_000, 0)
	require.NoError(t, p.Apply(userEvent("E1", now, accountCreated(t, contentKey, "E1", "U1", "First", "Name")), 2))
	contentKey.epoch++
	require.NoError(t, p.Apply(userEvent("E2", now, loginChanged(t, contentKey, "E2", "U1", "Other")), 3))
	payload, err := p.Snapshot()
	require.NoError(t, err)
	restored := NewMentionablesProjection(staticProjectionKeyWrapper{key: key}, staticProjectionDEKStore{})
	require.NoError(t, restored.Restore(payload))
	require.Equal(t, "U1", restored.Availability("First", nil).OwnerID)
	claim, _ := restored.claims.Get(mentionableOwner{kind: mentionableOwnerUser, id: "U1"})
	require.Equal(t, "E1", claim.login.eventID)
}

func mentionableHandles(p *MentionablesProjection) map[mentionableOwner]string {
	handles := map[mentionableOwner]string{}
	for claim := range p.claims.All() {
		handles[claim.owner] = claim.handle
	}
	return handles
}

func TestMentionablesSharedHandleStaysClaimedUntilLastOwnerLeaves(t *testing.T) {
	key, err := encryption.GenerateKey()
	require.NoError(t, err)
	contentKey := &messageContentKey{epoch: 1, purpose: evtv1.UserDEKPurpose_USER_DEK_PURPOSE_USER_PII, key: key}
	p := NewMentionablesProjection(staticProjectionKeyWrapper{key: key}, staticProjectionDEKStore{})
	seq := uint64(0)
	apply := func(event *evtv1.Event) {
		t.Helper()
		seq++
		require.NoError(t, p.Apply(event, seq))
	}
	role := &mentionableOwner{kind: mentionableOwnerRole, id: "helpers"}
	user := &mentionableOwner{kind: mentionableOwnerUser, id: "U1"}

	apply(&evtv1.Event{Id: "K1", Event: &evtv1.Event_UserDekGenerated{UserDekGenerated: processCacheTestEvent("U1")}})
	apply(&evtv1.Event{Id: "R1", Event: &evtv1.Event_RbacRoleCreated{RbacRoleCreated: &evtv1.RbacRoleCreatedEvent{RoleName: "Helpers"}}})
	apply(userEvent("E1", time.Now(), accountCreated(t, contentKey, "E1", "U1", "helpers", "Name")))
	require.False(t, p.Availability("helpers", role).Available, "a second owner also claims the handle")
	require.False(t, p.Availability("helpers", user).Available)

	apply(userEvent("E2", time.Now(), loginChanged(t, contentKey, "E2", "U1", "other")))
	require.True(t, p.Availability("helpers", role).Available)
	require.Equal(t, "U1", p.Availability("other", nil).OwnerID)

	apply(&evtv1.Event{Id: "R2", Event: &evtv1.Event_RbacRoleDeleted{RbacRoleDeleted: &evtv1.RbacRoleDeletedEvent{RoleName: "Helpers"}}})
	require.True(t, p.Availability("helpers", nil).Available)
	require.True(t, p.Availability("other", user).Available)
	require.False(t, p.Availability(MentionHandleAll, nil).Available)
}

func TestMentionablesSnapshotBeforeAccountDeletionRestoresAfterPhysicalShredding(t *testing.T) {
	chatto := setupTestCoreWithEncryption(t)
	ctx := testContext(t)
	deleted, err := chatto.CreateUser(ctx, SystemActorID, "delete-me", "Delete Me", "password123")
	require.NoError(t, err)
	active, err := chatto.CreateUser(ctx, SystemActorID, "keep-me", "Keep Me", "password123")
	require.NoError(t, err)
	live := chatto.mentionables.mentionables.Projection()
	require.Equal(t, deleted.GetId(), live.Availability("delete-me", nil).OwnerID)
	payload, err := live.Snapshot()
	require.NoError(t, err)
	require.NoError(t, chatto.DeleteUser(ctx, deleted.GetId(), deleted.GetId()))

	// A new process has neither cached keys nor knowledge of the later
	// shredding request. It must restore before it can replay that request.
	restored := NewMentionablesProjection(chatto.encryption.keyWrapper, chatto.encryption.contentKeys)
	require.NoError(t, restored.Restore(payload))
	require.True(t, restored.Availability("delete-me", nil).Available)
	require.Equal(t, active.GetId(), restored.Availability("keep-me", nil).OwnerID)
}

func TestMentionablesSnapshotRejectsInvalidSourcesAndKeyFailures(t *testing.T) {
	key, err := encryption.GenerateKey()
	require.NoError(t, err)
	contentKey := &messageContentKey{epoch: 1, purpose: evtv1.UserDEKPurpose_USER_DEK_PURPOSE_USER_PII, key: key}
	p := NewMentionablesProjection(staticProjectionKeyWrapper{key: key}, staticProjectionDEKStore{})
	p.deks.store(processCacheTestEvent("U1"))
	event := userEvent("E1", time.Unix(1_700_000_000, 0), accountCreated(t, contentKey, "E1", "U1", "SecretLogin", "Name"))
	require.NoError(t, p.Apply(event, 2))
	payload, err := p.Snapshot()
	require.NoError(t, err)

	checkRejected := func(err error) {
		t.Helper()
		require.ErrorContains(t, err, "E1")
		require.NotContains(t, err.Error(), "SecretLogin")
	}
	broken := NewMentionablesProjection(staticProjectionKeyWrapper{unwrapErr: errors.New("KMS unavailable")}, staticProjectionDEKStore{})
	broken.addOwner("existing", mentionableOwner{kind: mentionableOwnerRole, id: "existing"})
	checkRejected(broken.Restore(payload))
	require.False(t, broken.Availability("existing", nil).Available)

	snapshot := &projectionv1.MentionablesProjectionSnapshot{}
	require.NoError(t, proto.Unmarshal(payload, snapshot))
	// A missing key in the store may suppress a valid login. It must not
	// suppress a structurally invalid source.
	shredded := NewMentionablesProjection(staticProjectionKeyWrapper{unwrapErr: encryption.ErrKeyNotFound}, staticProjectionDEKStore{})
	for name, damage := range map[string]func(*projectionv1.MentionableUserLoginSnapshot){
		"missing user":       func(row *projectionv1.MentionableUserLoginSnapshot) { row.UserId = "" },
		"missing login":      func(row *projectionv1.MentionableUserLoginSnapshot) { row.Login = nil },
		"missing event":      func(row *projectionv1.MentionableUserLoginSnapshot) { row.Login.EventId = "" },
		"wrong event":        func(row *projectionv1.MentionableUserLoginSnapshot) { row.Login.EventType = "user_bio_changed" },
		"wrong purpose":      func(row *projectionv1.MentionableUserLoginSnapshot) { row.Login.Purpose = "display_name" },
		"missing ciphertext": func(row *projectionv1.MentionableUserLoginSnapshot) { row.Login.Encrypted = nil },
		"missing epoch":      func(row *projectionv1.MentionableUserLoginSnapshot) { row.Login.Encrypted.ContentKeyEpoch = 0 },
	} {
		t.Run(name, func(t *testing.T) {
			bad := proto.CloneOf(snapshot)
			damage(bad.UserLoginSources[0])
			data, err := proto.Marshal(bad)
			require.NoError(t, err)
			require.Error(t, shredded.Restore(data))
		})
	}
	// A different, well-formed event ID fails authentication with an intact key.
	changed := proto.CloneOf(snapshot)
	changed.UserLoginSources[0].Login.EventId = "E2"
	data, err := proto.Marshal(changed)
	require.NoError(t, err)
	require.Error(t, p.Restore(data))
	require.False(t, p.Availability("SecretLogin", nil).Available)

	snapshot.UserLoginSources = append(snapshot.UserLoginSources, snapshot.UserLoginSources[0])
	repeated, err := proto.Marshal(snapshot)
	require.NoError(t, err)
	require.EqualError(t, p.Restore(repeated), `mentionables snapshot repeats user "U1"`)

	// A missing projected key event is a broken snapshot, even when the
	// corresponding key is also absent from the external store.
	p.deks.byUser.DeleteAll("U1")
	_, err = p.Snapshot()
	checkRejected(err)
	snapshot.Reset()
	require.NoError(t, proto.Unmarshal(payload, snapshot))
	snapshot.Keys = nil
	invalid, err := proto.Marshal(snapshot)
	require.NoError(t, err)
	checkRejected(shredded.Restore(invalid))
}
