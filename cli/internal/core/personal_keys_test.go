package core

import (
	"bytes"
	"testing"
	"time"

	"github.com/chattocorp/chatto/cli/internal/authctx"
	evtv1 "github.com/chattocorp/chatto/cli/internal/pb/chatto/core/evt/v1"
	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/types/known/timestamppb"
)

func TestPersonalKeyLifecycle(t *testing.T) {
	_, replicas := startBotReplicas(t)
	c, other, id := replicas.first, replicas.second, replicas.ownerID
	ctx := testContext(t)
	generation, err := c.CurrentAuthGeneration(ctx, id)
	require.NoError(t, err)
	session := authctx.WithCredential(ctx, authctx.RuntimeCredential{Kind: authctx.RuntimeCredentialKindCookieSession, UserID: id, Handle: "session", AuthGeneration: generation})
	k, secret, err := c.CreatePersonalKey(session, id, " CI ", time.Time{}, nil)
	require.NoError(t, err)
	user, cred, err := other.ValidatePersonalKey(ctx, secret)
	require.NoError(t, err)
	require.Equal(t, id, user.Id)
	require.Equal(t, k.ID, cred.Handle)
	keys, err := other.ListPersonalKeys(ctx, id)
	require.NoError(t, err)
	require.Len(t, keys, 1)
	require.Equal(t, "CI", keys[0].Name)
	require.False(t, keys[0].LastUsedAt.IsZero())
	_, _, err = c.CreatePersonalKey(authctx.WithCredential(ctx, cred), id, "copy", time.Time{}, nil)
	require.ErrorIs(t, err, ErrNotAuthenticated)
	require.NoError(t, c.RevokePersonalKey(ctx, id, k.ID))
	_, _, err = other.ValidatePersonalKey(ctx, secret)
	require.ErrorIs(t, err, ErrAuthTokenNotFound)
	_, secret, err = c.CreatePersonalKey(session, id, "second", time.Time{}, nil)
	require.NoError(t, err)
	require.NoError(t, c.RevokeUserSessions(ctx, id))
	_, _, err = other.ValidatePersonalKey(ctx, secret)
	require.ErrorIs(t, err, ErrAuthTokenNotFound)
	_, _, err = c.CreatePersonalKey(session, id, "stale", time.Time{}, nil)
	require.ErrorIs(t, err, ErrNotAuthenticated)
}

func TestPersonalKeyProtectedRoles(t *testing.T) {
	c, _ := setupTestCore(t)
	ctx := testContext(t)
	id := createGenerationZeroPasswordUser(t, c, "key-owner")
	require.NoError(t, c.AssignOwnerRole(ctx, id))
	session := authctx.WithCredential(ctx, authctx.RuntimeCredential{Kind: authctx.RuntimeCredentialKindCookieSession, UserID: id, Handle: "session"})
	roles := []string{RoleOwner}
	_, _, err := c.CreatePersonalKey(session, id, "key", time.Time{}, roles)
	require.Error(t, err)
	_, secret, err := c.CreatePersonalKey(session, id, "key", time.Now().Add(time.Hour), roles)
	require.NoError(t, err)
	check := func(want bool) {
		t.Helper()
		_, cred, err := c.ValidatePersonalKey(ctx, secret)
		require.NoError(t, err)
		allowed, err := c.HasServerPermission(authctx.WithCredential(ctx, cred), id, PermServerManage)
		require.NoError(t, err)
		require.Equal(t, want, allowed)
	}
	check(true)
	require.NoError(t, c.RevokeServerRole(ctx, SystemActorID, id, RoleOwner))
	require.NoError(t, c.AssignOwnerRole(ctx, id))
	check(false)
}

func TestPersonalKeyReplayAndRedaction(t *testing.T) {
	p := newUserAuthProjection()
	id := "human"
	created := timestamppb.Now()
	require.NoError(t, p.Apply(userEvent("account", created.AsTime(), &evtv1.Event{Event: &evtv1.Event_UserAccountCreated{UserAccountCreated: &evtv1.UserAccountCreatedEvent{UserId: id}}}), 1))
	fact := &evtv1.PersonalApiKeyCreatedEvent{UserId: id, KeyId: "key", Verifier: bytes.Repeat([]byte{1}, 32), EncryptedName: &evtv1.EncryptedUserString{EncryptedValue: []byte("encrypted")}}
	event := userEvent("key-created", created.AsTime(), &evtv1.Event{Event: &evtv1.Event_PersonalApiKeyCreated{PersonalApiKeyCreated: fact}})
	require.NoError(t, p.Apply(event, 2))
	record := p.personalKey(id, "key")
	require.NotNil(t, record)
	payload, err := marshalEventLogPayloadJSON(event)
	require.NoError(t, err)
	require.NotContains(t, string(payload), "verifier")
	require.NotContains(t, string(payload), "encryptedName")
	require.Len(t, fact.Verifier, 32)
	require.NoError(t, p.Apply(userEvent("key-revoked", created.AsTime(), &evtv1.Event{Event: &evtv1.Event_PersonalApiKeyRevoked{PersonalApiKeyRevoked: &evtv1.PersonalApiKeyRevokedEvent{UserId: id, KeyId: "key"}}}), 3))
	require.Empty(t, p.personalKeys(id))
	select {
	case <-record.revoked:
	default:
		t.Fatal("watch was not closed")
	}
}
