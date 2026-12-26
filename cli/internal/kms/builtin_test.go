package kms

import (
	"context"
	"testing"
	"time"

	"github.com/nats-io/nats.go/jetstream"
	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/proto"

	"github.com/chattocorp/chatto/cli/internal/encryption"
	keymaterialv1 "github.com/chattocorp/chatto/cli/internal/pb/chatto/core/key_material/v1"
	"github.com/chattocorp/chatto/cli/internal/testutil"
	"github.com/chattocorp/chatto/pkg/jetstreamutil"
)

// getOverrideKV injects read results while retaining real KV writes in lifecycle tests.
type getOverrideKV struct {
	jetstream.KeyValue
	get func(context.Context, string) (jetstream.KeyValueEntry, error)
}

func (kv getOverrideKV) Get(ctx context.Context, key string) (jetstream.KeyValueEntry, error) {
	return kv.get(ctx, key)
}

func TestBuiltinWrapAfterDelayedKeyVisibility(t *testing.T) {
	k, js, ctx := setupBuiltinKMSWithJetStream(t)
	keyRef, err := k.CreateKey(ctx, "U1")
	require.NoError(t, err)
	calls := 0
	// A follower that has not applied the Create answers every direct read
	// with a miss; the miss is confirmed through the stream leader.
	k.kv, err = jetstreamutil.NewKeyValue(js, getOverrideKV{KeyValue: k.kv.KeyValue, get: func(context.Context, string) (jetstream.KeyValueEntry, error) {
		calls++
		return nil, jetstream.ErrKeyNotFound
	}})
	require.NoError(t, err)
	contentKey, err := encryption.GenerateKey()
	require.NoError(t, err)
	wrapped, err := k.WrapContentKey(ctx, keyRef, contentKey, []byte("aad"))
	require.NoError(t, err)
	require.Equal(t, 1, calls)
	unwrapped, err := k.UnwrapContentKey(ctx, keyRef, *wrapped, []byte("aad"))
	require.NoError(t, err)
	require.Equal(t, contentKey, unwrapped)
}

func setupBuiltinKMS(t *testing.T) (*Builtin, context.Context) {
	t.Helper()
	k, _, ctx := setupBuiltinKMSWithJetStream(t)
	return k, ctx
}

func setupBuiltinKMSWithJetStream(t *testing.T) (*Builtin, jetstream.JetStream, context.Context) {
	t.Helper()
	_, nc := testutil.StartNATS(t)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	t.Cleanup(cancel)
	js, err := jetstream.New(nc)
	require.NoError(t, err)
	bucket, err := js.CreateOrUpdateKeyValue(ctx, jetstream.KeyValueConfig{
		Bucket:  "TEST_ENCRYPTION_KEYS",
		History: 1,
	})
	require.NoError(t, err)
	kv, err := jetstreamutil.NewKeyValue(js, bucket)
	require.NoError(t, err)
	return NewBuiltin(kv, nil), js, ctx
}

func TestBuiltinKeyRecordAndEnvelope(t *testing.T) {
	k, ctx := setupBuiltinKMS(t)

	keyRef, err := k.CreateKey(ctx, "U1")
	require.NoError(t, err)
	require.NotEmpty(t, keyRef)
	require.NotEqual(t, LegacyUserKeyRef("U1"), keyRef)

	entry, err := k.kv.Get(ctx, keyRef)
	require.NoError(t, err)
	var stored keymaterialv1.UserKeyEncryptionKey
	require.NoError(t, proto.Unmarshal(entry.Value(), &stored))
	require.Equal(t, AlgorithmBuiltinXChaCha20Poly1305V1, stored.GetAlgorithm())
	require.Len(t, stored.GetKey(), encryption.KeySize)

	contentKey, err := encryption.GenerateKey()
	require.NoError(t, err)
	wrapped, err := k.WrapContentKey(ctx, keyRef, contentKey, []byte("user=U1\x00epoch=1"))
	require.NoError(t, err)
	require.Equal(t, AlgorithmBuiltinXChaCha20Poly1305V1, wrapped.Algorithm)
	require.NotEmpty(t, wrapped.EncryptedContentKey)
	require.Len(t, wrapped.Nonce, encryption.XNonceSize)
}

func TestBuiltinKeyWrapperContract(t *testing.T) {
	k, js, ctx := setupBuiltinKMSWithJetStream(t)
	unavailable, err := jetstreamutil.NewKeyValue(js, getOverrideKV{
		KeyValue: k.kv.KeyValue,
		get: func(context.Context, string) (jetstream.KeyValueEntry, error) {
			return nil, context.DeadlineExceeded
		},
	})
	require.NoError(t, err)
	checkKeyWrapper(t, ctx, NewProviders(k.kv, nil).Wrapper, NewProviders(unavailable, nil).Wrapper)
}

// checkKeyWrapper exercises the same store through a healthy client and a
// client whose reads fail. Neither client needs to expose the stored key.
func checkKeyWrapper(t *testing.T, ctx context.Context, keys, unavailable KeyWrapper) {
	t.Helper()
	ref, err := keys.CreateKey(ctx, "U1")
	require.NoError(t, err)
	require.NotEmpty(t, ref)
	exists, err := keys.KeyExists(ctx, ref)
	require.NoError(t, err)
	require.True(t, exists)

	key, err := encryption.GenerateKey()
	require.NoError(t, err)
	aad := []byte("user=U1\x00epoch=1")
	wrapped, err := keys.WrapContentKey(ctx, ref, key, aad)
	require.NoError(t, err)
	require.NotNil(t, wrapped)
	got, err := keys.UnwrapContentKey(ctx, ref, *wrapped, aad)
	require.NoError(t, err)
	require.Equal(t, key, got)
	got, err = keys.UnwrapContentKey(ctx, ref, *wrapped, []byte("user=U1\x00epoch=2"))
	require.Error(t, err)
	require.NotErrorIs(t, err, encryption.ErrKeyNotFound)
	require.Empty(t, got)

	_, err = unavailable.KeyExists(ctx, ref)
	require.Error(t, err)
	require.NotErrorIs(t, err, encryption.ErrKeyNotFound)
	_, err = unavailable.WrapContentKey(ctx, ref, key, aad)
	require.Error(t, err)
	require.NotErrorIs(t, err, encryption.ErrKeyNotFound)
	_, err = unavailable.UnwrapContentKey(ctx, ref, *wrapped, aad)
	require.Error(t, err)
	require.NotErrorIs(t, err, encryption.ErrKeyNotFound)

	require.NoError(t, keys.ShredKey(ctx, ref))
	require.NoError(t, keys.ShredKey(ctx, ref))
	exists, err = keys.KeyExists(ctx, ref)
	require.NoError(t, err)
	require.False(t, exists)
	_, err = keys.WrapContentKey(ctx, ref, key, aad)
	require.ErrorIs(t, err, encryption.ErrKeyNotFound)
	_, err = keys.UnwrapContentKey(ctx, ref, *wrapped, aad)
	require.ErrorIs(t, err, encryption.ErrKeyNotFound)
}

func TestBuiltinReadsLegacyRawKEK(t *testing.T) {
	k, ctx := setupBuiltinKMS(t)
	key, err := encryption.GenerateKey()
	require.NoError(t, err)
	for _, keyRef := range []string{LegacyUserKeyRef("U1"), "kek.legacyRaw"} {
		_, err = k.kv.Create(ctx, keyRef, key)
		require.NoError(t, err)

		contentKey, err := encryption.GenerateKey()
		require.NoError(t, err)
		wrapped, err := k.WrapContentKey(ctx, keyRef, contentKey, []byte("aad"))
		require.NoError(t, err)

		unwrapped, err := k.UnwrapContentKey(ctx, keyRef, *wrapped, []byte("aad"))
		require.NoError(t, err)
		require.Equal(t, contentKey, unwrapped)
	}
}

func TestBuiltinRejectsMalformedUserKeyEncryptionKey(t *testing.T) {
	k, ctx := setupBuiltinKMS(t)
	keyRef := "kek.malformed"
	data, err := proto.Marshal(&keymaterialv1.UserKeyEncryptionKey{
		Key:       []byte("too-short"),
		Algorithm: AlgorithmBuiltinXChaCha20Poly1305V1,
	})
	require.NoError(t, err)
	_, err = k.kv.Create(ctx, keyRef, data)
	require.NoError(t, err)

	contentKey, err := encryption.GenerateKey()
	require.NoError(t, err)
	_, err = k.WrapContentKey(ctx, keyRef, contentKey, []byte("aad"))
	require.ErrorContains(t, err, "invalid key-encryption-key length")
}

func TestBuiltinRejectsUnsupportedWrappingAlgorithm(t *testing.T) {
	k, ctx := setupBuiltinKMS(t)
	keyRef, err := k.CreateKey(ctx, "U1")
	require.NoError(t, err)

	_, err = k.UnwrapContentKey(ctx, keyRef, WrappedContentKey{
		Algorithm: "external-kms-v9",
	}, []byte("aad"))
	require.ErrorIs(t, err, ErrUnsupportedWrappingAlgorithm)
}

func TestBuiltinRejectsWrongPrefixRefs(t *testing.T) {
	k, ctx := setupBuiltinKMS(t)

	exists, err := k.KeyExists(ctx, "dek.content")
	require.ErrorIs(t, err, ErrInvalidKeyRef)
	require.False(t, exists)

	contentKey, err := encryption.GenerateKey()
	require.NoError(t, err)
	_, err = k.WrapContentKey(ctx, "dek.content", contentKey, []byte("aad"))
	require.ErrorIs(t, err, ErrInvalidKeyRef)

	_, err = k.UnwrapContentKey(ctx, "dek.content", WrappedContentKey{}, []byte("aad"))
	require.ErrorIs(t, err, ErrInvalidKeyRef)

	require.ErrorIs(t, k.ShredKey(ctx, "dek.content"), ErrInvalidKeyRef)
	require.ErrorIs(t, k.ShredKey(ctx, "other.content"), ErrInvalidKeyRef)
}

func TestBuiltinCallKeyLifecycle(t *testing.T) {
	k, ctx := setupBuiltinKMS(t)

	keyRef, encoded, err := k.CreateCallKey(ctx, "C123")
	require.NoError(t, err)
	require.Equal(t, CallKeyRef("C123"), keyRef)
	require.NotEmpty(t, encoded)

	got, err := k.GetCallKey(ctx, keyRef)
	require.NoError(t, err)
	require.Equal(t, encoded, got)

	exists, err := k.CallKeyExists(ctx, keyRef)
	require.NoError(t, err)
	require.True(t, exists)

	require.NoError(t, k.ShredCallKey(ctx, keyRef))
	exists, err = k.CallKeyExists(ctx, keyRef)
	require.NoError(t, err)
	require.False(t, exists)

	_, err = k.GetCallKey(ctx, keyRef)
	require.ErrorIs(t, err, encryption.ErrKeyNotFound)
}

func TestBuiltinCallKeysAreNotKEKRefs(t *testing.T) {
	k, ctx := setupBuiltinKMS(t)

	keyRef, _, err := k.CreateCallKey(ctx, "C456")
	require.NoError(t, err)

	contentKey, err := encryption.GenerateKey()
	require.NoError(t, err)
	_, err = k.WrapContentKey(ctx, keyRef, contentKey, []byte("aad"))
	require.ErrorIs(t, err, ErrInvalidKeyRef)

	_, err = k.UnwrapContentKey(ctx, keyRef, WrappedContentKey{}, []byte("aad"))
	require.ErrorIs(t, err, ErrInvalidKeyRef)

	require.ErrorIs(t, k.ShredCallKey(ctx, "kek.not-call"), ErrInvalidKeyRef)
}

func TestBuiltinRejectsUserProtobufRecord(t *testing.T) {
	k, ctx := setupBuiltinKMS(t)
	data, err := proto.Marshal(&keymaterialv1.UserKeyEncryptionKey{
		Key:       []byte("AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA"),
		Algorithm: AlgorithmBuiltinXChaCha20Poly1305V1,
	})
	require.NoError(t, err)
	_, err = k.kv.Create(ctx, LegacyUserKeyRef("U1"), data)
	require.NoError(t, err)

	_, err = k.LegacyUserKey(ctx, "U1")
	require.ErrorContains(t, err, "invalid legacy user key record")
}
