package core

import (
	"testing"

	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/proto"

	evtv1 "github.com/chattocorp/chatto/cli/internal/pb/chatto/core/evt/v1"
	projectionv1 "github.com/chattocorp/chatto/cli/internal/pb/chatto/core/projection/v1"
)

func testUserDEK(userID string, purpose evtv1.UserDEKPurpose, epoch int32, ref string) *evtv1.UserDEKGeneratedEvent {
	return &evtv1.UserDEKGeneratedEvent{UserId: userID, Purpose: purpose, Epoch: epoch, ContentKeyRef: ref}
}

func TestUserDEKs(t *testing.T) {
	const pii, legacy, body = evtv1.UserDEKPurpose_USER_DEK_PURPOSE_USER_PII, evtv1.UserDEKPurpose_USER_DEK_PURPOSE_UNSPECIFIED, evtv1.UserDEKPurpose_USER_DEK_PURPOSE_MESSAGE_BODY
	deks := newUserDEKs()
	source := testUserDEK("U1", legacy, 1, "legacy")
	deks.store(source)
	source.ContentKeyRef = "changed"
	require.Equal(t, "legacy", deks.pii("U1", 1).GetContentKeyRef(), "a stored key is a copy")

	deks.store(testUserDEK("U1", pii, 1, "first"))
	deks.store(testUserDEK("U1", pii, 1, "last"))
	deks.store(testUserDEK("U1", body, 2, "body"))
	deks.store(testUserDEK("U2", pii, 1, "other"))
	for _, invalid := range []*evtv1.UserDEKGeneratedEvent{nil, testUserDEK("", pii, 1, "x"), testUserDEK("U1", pii, 0, "x"), testUserDEK("U1", pii, 3, "")} {
		deks.store(invalid)
	}
	require.Equal(t, 4, deks.Len())
	require.Equal(t, "last", deks.pii("U1", 1).GetContentKeyRef())
	require.Nil(t, deks.pii("U1", 2), "a message key does not decrypt PII")

	deks.byUser.DeleteAll("U1")
	require.Nil(t, deks.pii("U1", 1))
	require.Equal(t, "other", deks.pii("U2", 1).GetContentKeyRef())
}

func TestKeySnapshotsRejectInvalidAndRepeatedKeys(t *testing.T) {
	const purpose = evtv1.UserDEKPurpose_USER_DEK_PURPOSE_USER_PII
	key := testUserDEK("U1", purpose, 1, "a")
	for name, keys := range map[string][]*evtv1.UserDEKGeneratedEvent{
		"repeated":     {key, testUserDEK("U1", purpose, 1, "b")},
		"no user":      {testUserDEK("", purpose, 1, "a")},
		"no epoch":     {testUserDEK("U1", purpose, 0, "a")},
		"no reference": {testUserDEK("U1", purpose, 1, "")},
	} {
		for _, test := range []struct {
			projection snapshotProjection
			valid, bad proto.Message
		}{
			{NewContentKeyProjection(), &projectionv1.ContentKeyProjectionSnapshot{Keys: keys[:1]}, &projectionv1.ContentKeyProjectionSnapshot{Keys: keys}},
			{newUserProjectionWithDEKResolver(nil), &projectionv1.UserProfileProjectionSnapshot{Keys: keys[:1]}, &projectionv1.UserProfileProjectionSnapshot{Keys: keys}},
			{newMentionablesProjectionWithDEKResolver(nil), &projectionv1.MentionablesProjectionSnapshot{Keys: keys[:1]}, &projectionv1.MentionablesProjectionSnapshot{Keys: keys}},
		} {
			if len(keys) == 1 {
				test.valid = proto.Clone(test.bad)
				proto.Reset(test.valid)
			}
			restore := func(message proto.Message) error {
				data, err := proto.Marshal(message)
				require.NoError(t, err)
				return test.projection.Restore(data)
			}
			require.NoError(t, restore(test.valid))
			before, err := test.projection.Snapshot()
			require.NoError(t, err)
			require.Error(t, restore(test.bad), "%s: %T", name, test.projection)
			after, err := test.projection.Snapshot()
			require.NoError(t, err)
			require.Equal(t, before, after, "%s: %T", name, test.projection)
		}
	}
}
