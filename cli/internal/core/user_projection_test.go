package core

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"sync/atomic"
	"testing"
	"time"

	runtimestatev1 "github.com/chattocorp/chatto/cli/internal/pb/chatto/core/runtime_state/v1"
	"github.com/chattocorp/chatto/cli/internal/readmodel"

	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/chattocorp/chatto/cli/internal/encryption"
	"github.com/chattocorp/chatto/cli/internal/evtstream"
	"github.com/chattocorp/chatto/cli/internal/kms"
	evtv1 "github.com/chattocorp/chatto/cli/internal/pb/chatto/core/evt/v1"
)

func TestUserAuthProjectionIdentityCollision(t *testing.T) {
	hash := ExternalIdentityHash("issuer", "subject")
	for _, remove := range []string{"unlink", "delete", "request shredding", "shred"} {
		for _, userID := range []string{"first", "last"} {
			t.Run(remove+"/"+userID, func(t *testing.T) {
				p := newUserAuthProjection()
				p.applyOIDCSubjectLinked(&evtv1.UserOIDCSubjectLinkedEvent{
					UserId: "first", Issuer: "issuer", Subject: "subject",
				})
				p.applyExternalIdentityLinked(&evtv1.UserExternalIdentityLinkedEvent{
					UserId: "last", Issuer: "issuer", Subject: "subject", SubjectHash: hash,
				})

				checkOwner := func(want string) {
					t.Helper()
					owner, claimed := p.ExternalIdentityOwnerID("issuer", "subject")
					require.Equal(t, want, owner)
					require.Equal(t, want != "", claimed)
					authID, _, ok := p.ExternalIdentityAuthentication("issuer", "subject")
					require.Equal(t, want, authID)
					require.Equal(t, claimed, ok)
					if claimed {
						require.Equal(t, []string{want}, p.VerifiedAccountIDs())
						require.Equal(t, 1, p.IdentityCount())
					} else {
						require.Empty(t, p.VerifiedAccountIDs())
						require.Zero(t, p.IdentityCount())
					}
				}
				checkOwner("last")
				require.Len(t, p.ExternalIdentities("first"), 1)
				require.Len(t, p.ExternalIdentities("last"), 1)

				event := &evtv1.Event{Id: "remove"}
				switch remove {
				case "unlink":
					event.Event = &evtv1.Event_UserExternalIdentityUnlinked{UserExternalIdentityUnlinked: &evtv1.UserExternalIdentityUnlinkedEvent{UserId: userID, SubjectHash: hash}}
				case "delete":
					event.Event = &evtv1.Event_UserAccountDeleted{UserAccountDeleted: &evtv1.UserAccountDeletedEvent{UserId: userID}}
				case "request shredding":
					event.Event = &evtv1.Event_UserKeyShreddingRequested{UserKeyShreddingRequested: &evtv1.UserKeyShreddingRequestedEvent{UserId: userID}}
				case "shred":
					event.Event = &evtv1.Event_UserKeyShredded{UserKeyShredded: &evtv1.UserKeyShreddedEvent{UserId: userID}}
				}
				require.NoError(t, p.Apply(event, 3))
				require.Nil(t, p.ExternalIdentities(userID))
				if userID == "last" {
					checkOwner("")
					require.Len(t, p.ExternalIdentities("first"), 1)
				} else {
					checkOwner("last")
					require.Len(t, p.ExternalIdentities("last"), 1)
				}
			})
		}
	}
}

func TestUserAuthProjectionUnlinkCredentialReplay(t *testing.T) {
	for _, preserve := range []bool{false, true} {
		t.Run(fmt.Sprintf("preserve=%t", preserve), func(t *testing.T) {
			p := newUserAuthProjection()
			p.ensureUserLocked("U1").authGeneration = 10
			require.NoError(t, p.Apply(&evtv1.Event{
				Id: "unlink",
				Event: &evtv1.Event_UserExternalIdentityUnlinked{UserExternalIdentityUnlinked: &evtv1.UserExternalIdentityUnlinkedEvent{
					UserId: "U1", SubjectHash: "identity", PreserveExistingCredentials: preserve,
				}},
			}, 20))
			generation, active := p.AuthGeneration("U1")
			require.True(t, active)
			if preserve {
				require.Equal(t, uint64(10), generation)
			} else {
				require.Equal(t, uint64(20), generation, "historical unlink events must still revoke credentials")
			}
		})
	}
}

func BenchmarkUserProjectionGetReferences(b *testing.B) {
	const memberCount = 10_000
	key, err := encryption.GenerateKey()
	if err != nil {
		b.Fatal(err)
	}
	p := NewUserProjection(staticProjectionKeyWrapper{key: key}, staticProjectionDEKStore{})
	userIDs := make([]string, memberCount)
	for i := range memberCount {
		userID := fmt.Sprintf("user-%05d", i)
		eventID := fmt.Sprintf("event-%05d", i)
		userIDs[i] = userID
		contentKey := &messageContentKey{epoch: 1, purpose: evtv1.UserDEKPurpose_USER_DEK_PURPOSE_USER_PII, key: key}
		encryptedLogin, err := encryptUserPIIStringWithDEK(contentKey, eventID, userID, evtstream.EventUserAccountCreated, "login", userID)
		if err != nil {
			b.Fatal(err)
		}
		encryptedDisplayName, err := encryptUserPIIStringWithDEK(contentKey, eventID, userID, evtstream.EventUserAccountCreated, "display_name", userID)
		if err != nil {
			b.Fatal(err)
		}
		p.users[userID] = &projectedUser{
			user:        &readmodel.User{Id: userID, CreatedAt: timestamppb.New(time.Unix(int64(i), 0))},
			login:       newProjectedUserPII(eventID, evtstream.EventUserAccountCreated, "login", encryptedLogin),
			displayName: newProjectedUserPII(eventID, evtstream.EventUserAccountCreated, "display_name", encryptedDisplayName),
		}
		p.deks.store(&evtv1.UserDEKGeneratedEvent{UserId: userID, Epoch: 1, Purpose: evtv1.UserDEKPurpose_USER_DEK_PURPOSE_USER_PII, ContentKeyRef: "dek.test"})
	}

	for _, method := range []string{"hydrate-profiles", "active-ids", "admin-metadata"} {
		b.Run(method, func(b *testing.B) {
			b.ReportAllocs()
			for b.Loop() {
				var count int
				if method == "hydrate-profiles" {
					count = len(p.GetReferences(userIDs))
				} else if method == "admin-metadata" {
					count = len(p.ActiveDirectoryMetadata())
				} else {
					count = len(p.ActiveIDs(userIDs))
				}
				if count != memberCount {
					b.Fatalf("returned %d users, want %d", count, memberCount)
				}
			}
		})
	}
}

func TestUserProjectionActiveIDsDoesNotHydrateProfiles(t *testing.T) {
	// No key resolver is installed. Hydrating these encrypted fields would fail.
	p := NewUserProjection(nil, nil)
	for _, id := range []string{"active", "deleted", "shredded"} {
		p.users[id] = &projectedUser{
			user:     &readmodel.User{Id: id},
			login:    newProjectedUserPII("event", evtstream.EventUserAccountCreated, "login", &evtv1.EncryptedUserString{}),
			deleted:  id == "deleted",
			shredded: id == "shredded",
		}
	}
	require.Equal(t, []string{"active"}, p.ActiveIDs([]string{"deleted", "active", "missing", "shredded"}))
	require.Equal(t, []string{"active"}, p.AllActiveIDs())
	created := timestamppb.Now()
	p.users["active"].user.CreatedAt = created
	metadata := p.ActiveDirectoryMetadata()
	require.Len(t, metadata, 1)
	require.Equal(t, "active", metadata[0].ID)
	require.Equal(t, created, metadata[0].CreatedAt)
	metadata[0].CreatedAt.Seconds++
	require.NotEqual(t, created.Seconds, metadata[0].CreatedAt.Seconds)
}

func userEvent(id string, ts time.Time, event *evtv1.Event) *evtv1.Event {
	event.Id = id
	event.CreatedAt = timestamppb.New(ts)
	return event
}

type staticProjectionKeyWrapper struct {
	key         []byte
	unwrapCalls *int
	unwrapErr   error
}

type staticProjectionDEKStore struct{}

func (w staticProjectionKeyWrapper) CreateKey(context.Context, string) (string, error) {
	return "test-key", nil
}

func (w staticProjectionKeyWrapper) KeyExists(context.Context, string) (bool, error) {
	return true, nil
}

func (w staticProjectionKeyWrapper) WrapContentKey(context.Context, string, []byte, []byte) (*kms.WrappedContentKey, error) {
	return nil, nil
}

func (w staticProjectionKeyWrapper) UnwrapContentKey(context.Context, string, kms.WrappedContentKey, []byte) ([]byte, error) {
	if w.unwrapCalls != nil {
		(*w.unwrapCalls)++
	}
	if w.unwrapErr != nil {
		return nil, w.unwrapErr
	}
	return append([]byte(nil), w.key...), nil
}

func (w staticProjectionKeyWrapper) ShredKey(context.Context, string) error {
	return nil
}

func (s staticProjectionDEKStore) Get(context.Context, string) (*runtimestatev1.UserDataEncryptionKey, error) {
	return &runtimestatev1.UserDataEncryptionKey{
		EncryptedContentKey: []byte("wrapped"),
		ContentKeyNonce:     []byte("nonce"),
		WrappingKeyRef:      "test-key",
	}, nil
}

// overlappingDEKStore blocks each read until want reads are in flight. A
// sequential caller cannot reach the barrier and gets an error instead.
type overlappingDEKStore struct {
	want    int32
	arrived atomic.Int32
	ready   chan struct{}
}

func (s *overlappingDEKStore) Get(ctx context.Context, ref string) (*runtimestatev1.UserDataEncryptionKey, error) {
	if s.arrived.Add(1) == s.want {
		close(s.ready)
	}
	select {
	case <-s.ready:
	case <-ctx.Done():
		return nil, ctx.Err()
	case <-time.After(5 * time.Second):
		return nil, errors.New("DEK reads did not overlap")
	}
	return staticProjectionDEKStore{}.Get(ctx, ref)
}

// failingDEKStore fails reads for one content key reference.
type failingDEKStore struct {
	failRef string
}

func (s failingDEKStore) Get(ctx context.Context, ref string) (*runtimestatev1.UserDataEncryptionKey, error) {
	if ref == s.failRef {
		return nil, errors.New("DEK store unavailable")
	}
	return staticProjectionDEKStore{}.Get(ctx, ref)
}

// addHydratableTestUser adds an active user whose PII uses its own DEK record.
func addHydratableTestUser(t *testing.T, p *UserProjection, key []byte, userID string) {
	t.Helper()
	eventID := "event-" + userID
	contentKey := &messageContentKey{epoch: 1, purpose: evtv1.UserDEKPurpose_USER_DEK_PURPOSE_USER_PII, key: key}
	encryptedLogin, err := encryptUserPIIStringWithDEK(contentKey, eventID, userID, evtstream.EventUserAccountCreated, "login", userID)
	require.NoError(t, err)
	encryptedDisplayName, err := encryptUserPIIStringWithDEK(contentKey, eventID, userID, evtstream.EventUserAccountCreated, "display_name", "Name "+userID)
	require.NoError(t, err)
	p.users[userID] = &projectedUser{
		user:        &readmodel.User{Id: userID},
		login:       newProjectedUserPII(eventID, evtstream.EventUserAccountCreated, "login", encryptedLogin),
		displayName: newProjectedUserPII(eventID, evtstream.EventUserAccountCreated, "display_name", encryptedDisplayName),
	}
	p.deks.store(&evtv1.UserDEKGeneratedEvent{UserId: userID, Epoch: 1, Purpose: evtv1.UserDEKPurpose_USER_DEK_PURPOSE_USER_PII, ContentKeyRef: "dek." + userID})
}

func TestUserProjectionUsersContextHydratesConcurrently(t *testing.T) {
	key, err := encryption.GenerateKey()
	require.NoError(t, err)
	userIDs := []string{"U1", "U2", "U3", "U4"}
	store := &overlappingDEKStore{want: int32(len(userIDs)), ready: make(chan struct{})}
	p := NewUserProjection(staticProjectionKeyWrapper{key: key}, store)
	for _, userID := range userIDs {
		addHydratableTestUser(t, p, key, userID)
	}

	users, err := p.UsersContext(testContext(t))
	require.NoError(t, err)
	got := make([]string, 0, len(users))
	for _, user := range users {
		require.Equal(t, user.GetId(), user.GetLogin())
		require.Equal(t, "Name "+user.GetId(), user.GetDisplayName())
		got = append(got, user.GetId())
	}
	sort.Strings(got)
	require.Equal(t, userIDs, got)
}

func TestUserProjectionUsersContextFailsClosedOnKeyError(t *testing.T) {
	key, err := encryption.GenerateKey()
	require.NoError(t, err)
	p := NewUserProjection(staticProjectionKeyWrapper{key: key}, failingDEKStore{failRef: "dek.U2"})
	for _, userID := range []string{"U1", "U2", "U3"} {
		addHydratableTestUser(t, p, key, userID)
	}

	users, err := p.UsersContext(testContext(t))
	require.ErrorContains(t, err, "DEK store unavailable", "a key failure must not look like a missing user")
	require.Nil(t, users)
}

func newEncryptedUserProjection(t *testing.T, userID string) (*UserProjection, *messageContentKey) {
	t.Helper()
	key, err := encryption.GenerateKey()
	require.NoError(t, err)
	p := NewUserProjection(staticProjectionKeyWrapper{key: key}, staticProjectionDEKStore{})
	require.NoError(t, p.Apply(&evtv1.Event{
		Id: "K1",
		Event: &evtv1.Event_UserDekGenerated{UserDekGenerated: &evtv1.UserDEKGeneratedEvent{
			UserId:        userID,
			Epoch:         1,
			Purpose:       evtv1.UserDEKPurpose_USER_DEK_PURPOSE_USER_PII,
			ContentKeyRef: "dek.test",
		}},
	}, 1))
	return p, &messageContentKey{epoch: 1, purpose: evtv1.UserDEKPurpose_USER_DEK_PURPOSE_USER_PII, key: key}
}

func accountCreated(t *testing.T, contentKey *messageContentKey, eventID, userID, login, displayName string) *evtv1.Event {
	t.Helper()
	encryptedLogin, err := encryptUserPIIStringWithDEK(contentKey, eventID, userID, evtstream.EventUserAccountCreated, "login", login)
	require.NoError(t, err)
	encryptedDisplayName, err := encryptUserPIIStringWithDEK(contentKey, eventID, userID, evtstream.EventUserAccountCreated, "display_name", displayName)
	require.NoError(t, err)
	return &evtv1.Event{Event: &evtv1.Event_UserAccountCreated{UserAccountCreated: &evtv1.UserAccountCreatedEvent{
		UserId:               userID,
		EncryptedLogin:       encryptedLogin,
		EncryptedDisplayName: encryptedDisplayName,
	}}}
}

func loginChanged(t *testing.T, contentKey *messageContentKey, eventID, userID, login string) *evtv1.Event {
	t.Helper()
	encryptedLogin, err := encryptUserPIIStringWithDEK(contentKey, eventID, userID, evtstream.EventUserLoginChanged, "login", login)
	require.NoError(t, err)
	return &evtv1.Event{Event: &evtv1.Event_UserLoginChanged{UserLoginChanged: &evtv1.UserLoginChangedEvent{
		UserId:         userID,
		EncryptedLogin: encryptedLogin,
	}}}
}

func loginCooldownStarted(userID string) *evtv1.Event {
	return &evtv1.Event{Event: &evtv1.Event_UserLoginCooldownStarted{UserLoginCooldownStarted: &evtv1.UserLoginCooldownStartedEvent{
		UserId: userID,
	}}}
}

func displayNameChanged(t *testing.T, contentKey *messageContentKey, eventID, userID, displayName string) *evtv1.Event {
	t.Helper()
	encryptedDisplayName, err := encryptUserPIIStringWithDEK(contentKey, eventID, userID, evtstream.EventUserDisplayNameChanged, "display_name", displayName)
	require.NoError(t, err)
	return &evtv1.Event{Event: &evtv1.Event_UserDisplayNameChanged{UserDisplayNameChanged: &evtv1.UserDisplayNameChangedEvent{
		UserId:               userID,
		EncryptedDisplayName: encryptedDisplayName,
	}}}
}

func TestUserProjection_AccountProfileAndLogin(t *testing.T) {
	p, contentKey := newEncryptedUserProjection(t, "U1")
	createdAt := time.Date(2026, 5, 26, 10, 0, 0, 0, time.UTC)

	require.NoError(t, p.Apply(userEvent("E1", createdAt, accountCreated(t, contentKey, "E1", "U1", "Alice", "Alice A.")), 2))

	got, ok := p.Get("U1")
	require.True(t, ok)
	require.Equal(t, "U1", got.GetId())
	require.Equal(t, "Alice", got.GetLogin())
	require.Equal(t, "Alice A.", got.GetDisplayName())
	require.True(t, got.GetCreatedAt().AsTime().Equal(createdAt))

	byLogin, ok := p.GetByLogin("alice")
	require.True(t, ok)
	require.Equal(t, "U1", byLogin.GetId())
	require.Equal(t, 1, p.Count())
}

func TestUserProjection_RetainsEncryptedPIIAndDecryptsOnRead(t *testing.T) {
	key, err := encryption.GenerateKey()
	require.NoError(t, err)
	unwrapCalls := 0
	p := NewUserProjection(staticProjectionKeyWrapper{key: key, unwrapCalls: &unwrapCalls}, staticProjectionDEKStore{})
	// Count each resolution: without the process cache, only the request cache reuses a key.
	p.dekResolver.processCache = nil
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
	createdAt := time.Date(2026, 5, 26, 10, 0, 0, 0, time.UTC)
	require.NoError(t, p.Apply(userEvent("E1", createdAt, accountCreated(t, contentKey, "E1", "U1", "Alice", "Alice A.")), 2))
	require.Equal(t, 1, unwrapCalls, "projection apply decrypts login transiently to derive its lookup digest")

	p.RLock()
	projected := p.users["U1"]
	require.NotNil(t, projected)
	require.Empty(t, projected.user.GetLogin())
	require.Empty(t, projected.user.GetDisplayName())
	require.NotEmpty(t, projected.login.encrypted.GetEncryptedValue())
	require.NotEmpty(t, projected.displayName.encrypted.GetEncryptedValue())
	require.Equal(t, "U1", p.loginIndex[userPIILookupHash("Alice")])
	_, plaintextIndexed := p.loginIndex["alice"]
	p.RUnlock()
	require.False(t, plaintextIndexed)

	got, ok, err := p.GetContext(context.Background(), "U1")
	require.NoError(t, err)
	require.True(t, ok)
	require.Equal(t, "Alice", got.GetLogin())
	require.Equal(t, "Alice A.", got.GetDisplayName())
	require.Equal(t, 2, unwrapCalls, "one user hydration should reuse its DEK within the read")

	encryptedEmail, err := encryptUserPIIStringWithDEK(contentKey, "E2", "U1", evtstream.EventUserVerifiedEmailAdded, "email", "Alice@Example.com")
	require.NoError(t, err)
	require.NoError(t, p.Apply(&evtv1.Event{
		Id: "E2",
		Event: &evtv1.Event_UserVerifiedEmailAdded{UserVerifiedEmailAdded: &evtv1.UserVerifiedEmailAddedEvent{
			UserId:         "U1",
			EncryptedEmail: encryptedEmail,
		}},
	}, 3))
	require.Equal(t, 3, unwrapCalls, "projection apply decrypts email transiently to derive its lookup digest")
	p.RLock()
	projectedEmail := p.users["U1"].verifiedEmail[emailHash("Alice@Example.com")]
	require.NotEmpty(t, projectedEmail.pii.encrypted.GetEncryptedValue())
	p.RUnlock()

	byEmail, ok, err := p.GetByEmailContext(context.Background(), "alice@example.com")
	require.NoError(t, err)
	require.True(t, ok)
	require.Equal(t, "U1", byEmail.GetId())
	require.Equal(t, 4, unwrapCalls, "profile and email hydration should share one DEK unwrap")
}

func TestUserProjectionContentSnapshotDefersHydrationAndKeepsCapturedGeneration(t *testing.T) {
	key, err := encryption.GenerateKey()
	require.NoError(t, err)
	unwrapCalls := 0
	p := NewUserProjection(staticProjectionKeyWrapper{key: key, unwrapCalls: &unwrapCalls}, staticProjectionDEKStore{})
	// Count each resolution: without the process cache, only the request cache reuses a key.
	p.dekResolver.processCache = nil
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
	require.NoError(t, p.Apply(userEvent("E1", time.Now(), accountCreated(t, contentKey, "E1", "U1", "alice", "Alice")), 2))
	require.Equal(t, 1, unwrapCalls, "projection apply derives the login index")

	snapshot := p.contentSnapshot("U1")
	require.NotNil(t, snapshot)
	require.Equal(t, 1, unwrapCalls, "capturing projected state must not resolve a key")

	require.NoError(t, p.Apply(userEvent("E2", time.Now(), displayNameChanged(t, contentKey, "E2", "U1", "Alice Updated")), 3))
	user, ok, err := p.hydrateUserSnapshot(WithDEKRequestCache(context.Background()), snapshot, time.Now())
	require.NoError(t, err)
	require.True(t, ok)
	require.Equal(t, "Alice", user.GetDisplayName(), "hydration must use the captured generation")
	require.Equal(t, 2, unwrapCalls, "hydration resolves the captured key after the copy")
}

func TestUserProjection_ReadErrorsDoNotBecomeAbsenceOrTombstones(t *testing.T) {
	p, contentKey := newEncryptedUserProjection(t, "U1")
	require.NoError(t, p.Apply(userEvent("E1", time.Now(), accountCreated(t, contentKey, "E1", "U1", "Alice", "Alice A.")), 2))
	encryptedEmail, err := encryptUserPIIStringWithDEK(contentKey, "E2", "U1", evtstream.EventUserVerifiedEmailAdded, "email", "alice@example.com")
	require.NoError(t, err)
	require.NoError(t, p.Apply(&evtv1.Event{
		Id: "E2",
		Event: &evtv1.Event_UserVerifiedEmailAdded{UserVerifiedEmailAdded: &evtv1.UserVerifiedEmailAddedEvent{
			UserId:         "U1",
			EncryptedEmail: encryptedEmail,
		}},
	}, 3))
	auth := newUserAuthProjection()
	require.NoError(t, auth.Apply(&evtv1.Event{
		Id: "E3",
		Event: &evtv1.Event_UserExternalIdentityLinked{UserExternalIdentityLinked: &evtv1.UserExternalIdentityLinkedEvent{
			UserId:      "U1",
			Issuer:      "https://issuer.example",
			Subject:     "subject-1",
			SubjectHash: ExternalIdentityHash("https://issuer.example", "subject-1"),
		}},
	}, 4))

	p.dekResolver.keyWrapper = staticProjectionKeyWrapper{unwrapErr: errors.New("KMS unavailable")}
	// The process cache still has the key. Drop it, as its lifetime does.
	p.dekResolver.ForgetUser("U1")
	changed := loginChanged(t, contentKey, "E4", "U1", "Alice2")
	event := userEvent("E4", time.Now(), changed)
	_, err = p.Prepare(event, 5)
	require.ErrorContains(t, err, "KMS unavailable")
	require.ErrorContains(t, p.Apply(event, 5), "KMS unavailable", "failed preparation must allow a retry")
	require.NoError(t, p.Apply(event, 5), "standalone Apply must ignore the duplicate")
	require.True(t, p.LoginExists("Alice"), "failed projection apply must preserve the prior lookup")
	require.False(t, p.LoginExists("Alice2"))
	user, ok, err := p.GetContext(context.Background(), "U1")
	require.ErrorContains(t, err, "KMS unavailable")
	require.False(t, ok)
	require.Nil(t, user)
	reference, ok, err := p.GetReferenceContext(context.Background(), "U1")
	require.ErrorContains(t, err, "KMS unavailable")
	require.False(t, ok)
	require.Nil(t, reference, "operational failures must not look like deleted users")
	ownerID, claimed := p.EmailOwnerID("alice@example.com")
	require.True(t, claimed, "uniqueness lookup must not depend on KMS availability")
	require.Equal(t, "U1", ownerID)
	ownerID, claimed = auth.ExternalIdentityOwnerID("https://issuer.example", "subject-1")
	require.True(t, claimed, "identity uniqueness lookup must not depend on KMS availability")
	require.Equal(t, "U1", ownerID)
}

func TestUserProjection_LoginCooldownUsesEnvelopeTime(t *testing.T) {
	p, contentKey := newEncryptedUserProjection(t, "U1")
	createdAt := time.Date(2026, 5, 26, 10, 0, 0, 0, time.UTC)
	changedAt := createdAt.Add(5 * time.Minute)

	require.NoError(t, p.Apply(userEvent("E1", createdAt, accountCreated(t, contentKey, "E1", "U1", "Alice", "Alice A.")), 2))
	require.True(t, p.LoginChangedAt("U1").IsZero())

	require.NoError(t, p.Apply(userEvent("E3", changedAt, loginChanged(t, contentKey, "E3", "U1", "Alice2")), 3))
	require.True(t, p.LoginChangedAt("U1").IsZero())
	require.False(t, p.LoginExists("Alice"))
	require.True(t, p.LoginExists("alice2"))

	require.NoError(t, p.Apply(userEvent("E4", changedAt, loginCooldownStarted("U1")), 4))
	require.True(t, p.LoginChangedAt("U1").Equal(changedAt))

	require.NoError(t, p.Apply(&evtv1.Event{
		Id:    "E5",
		Event: &evtv1.Event_UserLoginCooldownCleared{UserLoginCooldownCleared: &evtv1.UserLoginCooldownClearedEvent{UserId: "U1"}},
	}, 5))
	require.True(t, p.LoginChangedAt("U1").IsZero())
}

func TestUserProjection_CustomStatusSetClearAndExpiry(t *testing.T) {
	p, contentKey := newEncryptedUserProjection(t, "U1")
	createdAt := time.Date(2026, 5, 26, 10, 0, 0, 0, time.UTC)
	future := time.Now().Add(time.Hour)
	past := time.Now().Add(-time.Hour)

	require.NoError(t, p.Apply(userEvent("E1", createdAt, accountCreated(t, contentKey, "E1", "U1", "Alice", "Alice A.")), 2))
	require.NoError(t, p.Apply(&evtv1.Event{
		Id: "E2",
		Event: &evtv1.Event_UserCustomStatusSet{UserCustomStatusSet: &evtv1.UserCustomStatusSetEvent{
			UserId: "U1",
			Status: &evtv1.CustomUserStatus{
				Emoji:     "🌿",
				Text:      "In focus mode",
				ExpiresAt: timestamppb.New(future),
			},
		}},
	}, 3))

	got, ok := p.Get("U1")
	require.True(t, ok)
	require.Equal(t, "🌿", got.GetCustomStatus().GetEmoji())
	require.Equal(t, "In focus mode", got.GetCustomStatus().GetText())

	require.NoError(t, p.Apply(&evtv1.Event{
		Id: "E3",
		Event: &evtv1.Event_UserCustomStatusSet{UserCustomStatusSet: &evtv1.UserCustomStatusSetEvent{
			UserId: "U1",
			Status: &evtv1.CustomUserStatus{
				Emoji:     "☕",
				Text:      "Coffee",
				ExpiresAt: timestamppb.New(past),
			},
		}},
	}, 4))

	got, ok = p.Get("U1")
	require.True(t, ok)
	require.Nil(t, got.GetCustomStatus())

	require.NoError(t, p.Apply(&evtv1.Event{
		Id: "E4",
		Event: &evtv1.Event_UserCustomStatusSet{UserCustomStatusSet: &evtv1.UserCustomStatusSetEvent{
			UserId: "U1",
			Status: &evtv1.CustomUserStatus{
				Emoji: "✅",
				Text:  "Back",
			},
		}},
	}, 5))
	require.NoError(t, p.Apply(&evtv1.Event{
		Id:    "E5",
		Event: &evtv1.Event_UserCustomStatusCleared{UserCustomStatusCleared: &evtv1.UserCustomStatusClearedEvent{UserId: "U1"}},
	}, 6))

	got, ok = p.Get("U1")
	require.True(t, ok)
	require.Nil(t, got.GetCustomStatus())
}

func TestUserProjection_VerifiedEmailAvatarOIDCAndDelete(t *testing.T) {
	p, contentKey := newEncryptedUserProjection(t, "U1")
	auth := newUserAuthProjection()
	model := newTestUserModel(t, nil, p, nil, auth, nil, nil, nil)
	createdAt := time.Date(2026, 5, 26, 10, 0, 0, 0, time.UTC)
	verifiedAt := createdAt.Add(time.Hour)

	require.NoError(t, p.Apply(userEvent("E1", createdAt, accountCreated(t, contentKey, "E1", "U1", "Alice", "Alice A.")), 2))
	encryptedEmail, err := encryptUserPIIStringWithDEK(contentKey, "E3", "U1", evtstream.EventUserVerifiedEmailAdded, "email", "Alice@Example.com")
	require.NoError(t, err)
	require.NoError(t, p.Apply(&evtv1.Event{
		Id:        "E3",
		CreatedAt: timestamppb.New(verifiedAt),
		Event: &evtv1.Event_UserVerifiedEmailAdded{UserVerifiedEmailAdded: &evtv1.UserVerifiedEmailAddedEvent{
			UserId:         "U1",
			EncryptedEmail: encryptedEmail,
		}},
	}, 3))
	require.NoError(t, p.Apply(&evtv1.Event{
		Id: "E4",
		Event: &evtv1.Event_UserAvatarSet{UserAvatarSet: &evtv1.UserAvatarSetEvent{
			UserId: "U1",
			Avatar: &evtv1.DeprecatedAsset{Asset: &evtv1.DeprecatedAsset_S3{S3: &evtv1.S3Asset{Key: "avatars/U1"}}},
		}},
	}, 4))
	require.NoError(t, auth.Apply(&evtv1.Event{
		Id: "E5",
		Event: &evtv1.Event_UserOidcSubjectLinked{UserOidcSubjectLinked: &evtv1.UserOIDCSubjectLinkedEvent{
			UserId:  "U1",
			Issuer:  "https://issuer.example",
			Subject: "subject-1",
		}},
	}, 5))

	emails := p.VerifiedEmails("U1")
	require.Len(t, emails, 1)
	require.Equal(t, "Alice@Example.com", emails[0].Email)
	require.True(t, emails[0].VerifiedAt.Equal(verifiedAt))
	byEmail, ok := p.GetByEmail("alice@example.com")
	require.True(t, ok)
	require.Equal(t, "U1", byEmail.GetId())
	byOIDC, ok, err := model.userByExternalIdentity(t.Context(), "https://issuer.example", "subject-1")
	require.NoError(t, err)
	require.True(t, ok)
	require.Equal(t, "U1", byOIDC.GetId())
	require.NoError(t, auth.Apply(&evtv1.Event{
		Id: "E5b",
		Event: &evtv1.Event_UserExternalIdentityLinked{UserExternalIdentityLinked: &evtv1.UserExternalIdentityLinkedEvent{
			UserId:       "U1",
			Issuer:       "github-main",
			Subject:      "12345",
			ProviderId:   "github-main",
			ProviderType: "github",
		}},
	}, 5))
	byExternal, ok, err := model.userByExternalIdentity(t.Context(), "github-main", "12345")
	require.NoError(t, err)
	require.True(t, ok)
	require.Equal(t, "U1", byExternal.GetId())
	require.NoError(t, auth.Apply(&evtv1.Event{
		Id: "E5c",
		Event: &evtv1.Event_UserExternalIdentityUnlinked{UserExternalIdentityUnlinked: &evtv1.UserExternalIdentityUnlinkedEvent{
			UserId:      "U1",
			SubjectHash: ExternalIdentityHash("github-main", "12345"),
		}},
	}, 5))
	_, ok, err = model.userByExternalIdentity(t.Context(), "github-main", "12345")
	require.NoError(t, err)
	require.False(t, ok)
	require.Len(t, auth.ExternalIdentities("U1"), 1)
	avatar, ok := p.Avatar("U1")
	require.True(t, ok)
	require.Equal(t, "avatars/U1", avatar.GetS3().GetKey())

	require.NoError(t, p.Apply(&evtv1.Event{
		Id:    "E6",
		Event: &evtv1.Event_UserAvatarCleared{UserAvatarCleared: &evtv1.UserAvatarClearedEvent{UserId: "U1"}},
	}, 6))
	_, ok = p.Avatar("U1")
	require.False(t, ok)

	deleted := &evtv1.Event{
		Id:    "E7",
		Event: &evtv1.Event_UserAccountDeleted{UserAccountDeleted: &evtv1.UserAccountDeletedEvent{UserId: "U1"}},
	}
	require.NoError(t, p.Apply(deleted, 7))
	require.NoError(t, auth.Apply(deleted, 7))
	_, ok = p.Get("U1")
	require.False(t, ok)
	require.False(t, p.LoginExists("alice"))
	require.False(t, p.EmailClaimed("Alice@Example.com"))
	_, ok, err = model.userByExternalIdentity(t.Context(), "https://issuer.example", "subject-1")
	require.NoError(t, err)
	require.False(t, ok)
	_, ok, err = model.userByExternalIdentity(t.Context(), "github-main", "12345")
	require.NoError(t, err)
	require.False(t, ok)
}

func TestUserProjection_PublicAvatarIndexTracksLifecycle(t *testing.T) {
	p := NewUserProjection(staticProjectionKeyWrapper{}, staticProjectionDEKStore{})

	legacy := &evtv1.Event{Event: &evtv1.Event_UserAvatarSet{UserAvatarSet: &evtv1.UserAvatarSetEvent{
		UserId: "U1",
		Avatar: &evtv1.DeprecatedAsset{Asset: &evtv1.DeprecatedAsset_S3{S3: &evtv1.S3Asset{Key: "legacy-avatar-key"}}},
	}}}
	replacement := &evtv1.AssetRecord{
		Id:      "A-replacement",
		Storage: &evtv1.AssetRecord_Nats{Nats: &evtv1.NATSAsset{Key: "replacement-storage-key"}},
	}

	require.NoError(t, p.Apply(legacy, 1))
	require.True(t, p.IsPublicAvatarAsset("legacy-avatar-key"))

	require.NoError(t, p.Apply(&evtv1.Event{Event: &evtv1.Event_AssetCreated{AssetCreated: &evtv1.AssetCreatedEvent{
		UserId: "U1",
		Asset:  replacement,
	}}}, 2))
	require.False(t, p.IsPublicAvatarAsset("legacy-avatar-key"))
	require.True(t, p.IsPublicAvatarAsset("A-replacement"))
	require.True(t, p.IsPublicAvatarAsset("replacement-storage-key"))

	require.NoError(t, p.Apply(&evtv1.Event{Event: &evtv1.Event_AssetDeleted{AssetDeleted: &evtv1.AssetDeletedEvent{
		AssetId: "A-replacement",
	}}}, 3))
	require.False(t, p.IsPublicAvatarAsset("A-replacement"))
	require.False(t, p.IsPublicAvatarAsset("replacement-storage-key"))

	require.NoError(t, p.Apply(legacy, 4))
	require.NoError(t, p.Apply(&evtv1.Event{Event: &evtv1.Event_UserAvatarCleared{UserAvatarCleared: &evtv1.UserAvatarClearedEvent{
		UserId: "U1",
	}}}, 5))
	require.False(t, p.IsPublicAvatarAsset("legacy-avatar-key"))

	require.NoError(t, p.Apply(legacy, 6))
	require.NoError(t, p.Apply(&evtv1.Event{Event: &evtv1.Event_UserAccountDeleted{UserAccountDeleted: &evtv1.UserAccountDeletedEvent{
		UserId: "U1",
	}}}, 7))
	require.False(t, p.IsPublicAvatarAsset("legacy-avatar-key"))
}

func TestUserProjectionBotOwnerFollowsCurrentProfile(t *testing.T) {
	for _, tc := range []struct {
		name  string
		isBot bool
		owner string
		shred bool
	}{
		{"replace owner then delete", true, "U2", false},
		{"replace owner then shred", true, "U2", true},
		{"clear owner", true, "", false},
		{"replace bot with human", false, "U2", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p, key := newEncryptedUserProjection(t, "bot")
			create := func(seq uint64, isBot bool, owner string) {
				t.Helper()
				id := fmt.Sprintf("E%d", seq)
				created := accountCreated(t, key, id, "bot", "helper", "Helper")
				created.GetUserAccountCreated().IsBot = isBot
				created.GetUserAccountCreated().BotOwnerUserId = owner
				require.NoError(t, p.Apply(userEvent(id, time.Now(), created), seq))
			}
			create(2, true, "U1")
			require.Equal(t, []string{"bot"}, p.BotIDsOwnedBy("U1"))
			create(3, tc.isBot, tc.owner)
			require.Empty(t, p.BotIDsOwnedBy("U1"))
			if !tc.isBot || tc.owner == "" {
				require.Empty(t, p.BotIDsOwnedBy("U2"))
				return
			}
			require.Equal(t, []string{"bot"}, p.BotIDsOwnedBy("U2"))

			require.NoError(t, p.Apply(&evtv1.Event{Id: "E4", Event: &evtv1.Event_BotOwnerReassigned{
				BotOwnerReassigned: &evtv1.BotOwnerReassignedEvent{UserId: "bot", OwnerUserId: "U3"},
			}}, 4))
			require.Empty(t, p.BotIDsOwnedBy("U2"))
			require.Equal(t, []string{"bot"}, p.BotIDsOwnedBy("U3"))

			event := &evtv1.Event{Id: "E5", Event: &evtv1.Event_UserAccountDeleted{UserAccountDeleted: &evtv1.UserAccountDeletedEvent{UserId: "bot"}}}
			if tc.shred {
				event.Event = &evtv1.Event_UserKeyShredded{UserKeyShredded: &evtv1.UserKeyShreddedEvent{UserId: "bot"}}
			}
			require.NoError(t, p.Apply(event, 5))
			require.Empty(t, p.BotIDsOwnedBy("U3"))
			// The read also filters inactive accounts. Check that the row is gone.
			require.Zero(t, p.botOwners.Len())
		})
	}
}

func (p *UserProjection) Get(userID string) (*readmodel.User, bool) {
	user, ok, _ := p.GetContext(context.Background(), userID)
	return user, ok
}

func (p *UserProjection) GetReferences(userIDs []string) []*readmodel.User {
	users, _ := p.GetReferencesContext(context.Background(), userIDs)
	return users
}

func (p *UserProjection) GetByLogin(login string) (*readmodel.User, bool) {
	user, ok, _ := p.GetByLoginContext(context.Background(), login)
	return user, ok
}

func (p *UserProjection) GetByEmail(email string) (*readmodel.User, bool) {
	user, ok, _ := p.GetByEmailContext(context.Background(), email)
	return user, ok
}

func (p *UserProjection) VerifiedEmails(userID string) []VerifiedEmail {
	emails, _ := p.VerifiedEmailsContext(context.Background(), userID)
	return emails
}

func (p *UserProjection) Users() []*readmodel.User {
	users, _ := p.UsersContext(context.Background())
	return users
}

func (p *UserAuthProjection) IdentityCount() int {
	p.RLock()
	defer p.RUnlock()
	return p.identityClaims.Len()
}
