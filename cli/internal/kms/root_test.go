// SPDX-FileCopyrightText: 2026-present Chatto contributors
//
// SPDX-License-Identifier: AGPL-3.0-or-later

package kms

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/nats-io/nats.go/jetstream"
	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/proto"

	"github.com/chattocorp/chatto/cli/internal/encryption"
	km "github.com/chattocorp/chatto/cli/internal/pb/chatto/core/key_material/v1"
	"github.com/chattocorp/chatto/pkg/jetstreamutil"
)

func rootFile(t *testing.T) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "secret")
	key, err := encryption.GenerateKey()
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(path, key, 0600))
	return path
}

func checkRootProvider(t *testing.T, p rootProvider) {
	t.Helper()
	key, err := encryption.GenerateKey()
	require.NoError(t, err)
	ctx := t.Context()
	sealed, err := p.wrap(ctx, key, []byte("context"))
	require.NoError(t, err)
	got, err := p.unwrap(ctx, p.version(), sealed, []byte("context"))
	require.NoError(t, err)
	require.Equal(t, key, got)
	_, err = p.unwrap(ctx, p.version(), sealed, []byte("other"))
	require.Error(t, err)
	require.NotErrorIs(t, err, encryption.ErrKeyNotFound)
	_, err = p.unwrap(ctx, "unknown", sealed, []byte("context"))
	require.Error(t, err)
}

func TestFileRoot(t *testing.T) {
	path := rootFile(t)
	root, err := loadFileRoot(path)
	require.NoError(t, err)
	checkRootProvider(t, root)
	if runtime.GOOS != "windows" {
		require.NoError(t, os.Chmod(path, 0644))
		_, err = loadFileRoot(path)
		require.ErrorContains(t, err, "permissions")
		require.NoError(t, os.Chmod(path, 0440))
	}
	k, js, ctx := setupBuiltinKMSWithJetStream(t)
	old, err := k.CreateKey(ctx, "old")
	require.NoError(t, err)
	keys, err := NewProviders(ctx, k.kv, nil, path)
	require.NoError(t, err)
	unavailable, err := jetstreamutil.NewKeyValue(js, getOverrideKV{KeyValue: k.kv.KeyValue, get: func(context.Context, string) (jetstream.KeyValueEntry, error) { return nil, context.DeadlineExceeded }})
	require.NoError(t, err)
	down, err := NewProviders(ctx, unavailable, nil, path)
	require.NoError(t, err)
	checkKeyWrapper(t, ctx, keys.Wrapper, down.Wrapper)
	ref, err := keys.Wrapper.CreateKey(ctx, "new")
	require.NoError(t, err)
	call, encoded, err := keys.Calls.CreateCallKey(ctx, "C1")
	require.NoError(t, err)
	entry, err := k.kv.Get(ctx, ref)
	require.NoError(t, err)
	var record km.UserKeyEncryptionKey
	require.NoError(t, proto.Unmarshal(entry.Value(), &record))
	require.Empty(t, record.Key)
	require.NotNil(t, record.ProtectedKey)
	require.NotEqual(t, 32, len(entry.Value()))
	for _, id := range []string{call, ref} {
		e, err := k.kv.Get(ctx, id)
		require.NoError(t, err)
		_, protected, err := ValidateRecord(id, e.Value())
		require.NoError(t, err)
		require.True(t, protected)
	}
	_, err = NewProviders(ctx, k.kv, nil, "")
	require.ErrorIs(t, err, errRootRequired)
	_, err = NewProviders(ctx, k.kv, nil, rootFile(t))
	require.ErrorIs(t, err, errWrongRoot)
	cold, err := NewProviders(ctx, k.kv, nil, path)
	require.NoError(t, err)
	got, err := cold.Calls.GetCallKey(ctx, call)
	require.NoError(t, err)
	require.Equal(t, encoded, got)
	for _, id := range []string{old, ref} {
		_, err = cold.Wrapper.WrapContentKey(ctx, id, make([]byte, 32), nil)
		require.NoError(t, err)
	}
	_, err = k.kv.Create(ctx, "kek.swapped", entry.Value())
	require.NoError(t, err)
	_, err = cold.Wrapper.WrapContentKey(ctx, "kek.swapped", make([]byte, 32), nil)
	require.ErrorIs(t, err, errCorrupt)
	require.NotErrorIs(t, err, encryption.ErrKeyNotFound)
	record.ProtectedKey.Version++
	unsupported, err := proto.Marshal(&record)
	require.NoError(t, err)
	_, _, err = ValidateRecord(ref, unsupported)
	require.ErrorIs(t, err, errCorrupt)
	record.ProtectedKey.Version--
	record.ProtectedKey.Ciphertext[0] ^= 1
	damaged, err := proto.Marshal(&record)
	require.NoError(t, err)
	_, err = cold.Wrapper.(*Builtin).decode(ref, damaged)
	require.ErrorIs(t, err, errCorrupt)
	require.NotErrorIs(t, err, encryption.ErrDecryptionFailed)
	record.Key = bytes.Repeat([]byte{1}, 32)
	bad, err := proto.Marshal(&record)
	require.NoError(t, err)
	_, _, err = ValidateRecord(ref, bad)
	require.Error(t, err)
	require.NoError(t, os.Remove(path))
	require.NoError(t, cold.Wrapper.ShredKey(ctx, ref))
	require.NoError(t, cold.Calls.ShredCallKey(ctx, call))
}

type unavailableRoot struct {
	fileRoot
	failure error
}

func (p unavailableRoot) unwrap(context.Context, string, []byte, []byte) ([]byte, error) {
	return nil, p.failure
}

func TestRootActivationFailure(t *testing.T) {
	k, ctx := setupBuiltinKMS(t)
	path := rootFile(t)
	root, err := loadFileRoot(path)
	require.NoError(t, err)
	for _, failure := range []error{errRootDenied, context.DeadlineExceeded} {
		_, err = openStorage(ctx, k.kv, unavailableRoot{root, failure})
		require.ErrorIs(t, err, failure)
		_, err = k.kv.Get(ctx, StorageKeyRef)
		require.ErrorIs(t, err, jetstream.ErrKeyNotFound)
	}
	for _, size := range []int{0, 31, 33} {
		require.NoError(t, os.WriteFile(path, bytes.Repeat([]byte{42}, size), 0600))
		_, err = NewProviders(ctx, k.kv, nil, path)
		require.Error(t, err)
		require.NotContains(t, err.Error(), path)
	}
	_, err = NewProviders(ctx, k.kv, nil, path+".missing")
	require.ErrorIs(t, err, errRootUnavailable)
	_, err = k.kv.Get(ctx, StorageKeyRef)
	require.ErrorIs(t, err, jetstream.ErrKeyNotFound)
}

func TestConcurrentRootActivation(t *testing.T) {
	k, ctx := setupBuiltinKMS(t)
	path := rootFile(t)
	type result struct {
		keys Providers
		err  error
	}
	results := make(chan result, 2)
	for range 2 {
		go func() { keys, err := NewProviders(ctx, k.kv, nil, path); results <- result{keys, err} }()
	}
	first, second := <-results, <-results
	require.NoError(t, first.err)
	require.NoError(t, second.err)
	ref, err := first.keys.Wrapper.CreateKey(ctx, "U1")
	require.NoError(t, err)
	_, err = second.keys.Wrapper.WrapContentKey(ctx, ref, make([]byte, 32), nil)
	require.NoError(t, err)
	root, err := loadFileRoot(path)
	require.NoError(t, err)
	for _, failure := range []error{errRootDenied, context.DeadlineExceeded} {
		_, err = openStorage(ctx, k.kv, unavailableRoot{root, failure})
		require.ErrorIs(t, err, failure)
		require.NotErrorIs(t, err, encryption.ErrKeyNotFound)
	}
	e, err := k.kv.Get(ctx, StorageKeyRef)
	require.NoError(t, err)
	r, err := parseStorage(e.Value())
	require.NoError(t, err)
	r.StorageKeyId[0] ^= 1
	data, err := proto.Marshal(r)
	require.NoError(t, err)
	_, err = k.kv.Put(ctx, StorageKeyRef, data)
	require.NoError(t, err)
	_, err = NewProviders(ctx, k.kv, nil, path)
	require.ErrorIs(t, err, errWrongRoot)
	require.NoError(t, k.kv.Purge(ctx, StorageKeyRef))
	_, err = NewProviders(ctx, k.kv, nil, path)
	require.Error(t, err)
	_, err = k.kv.Get(ctx, StorageKeyRef)
	require.ErrorIs(t, err, jetstream.ErrKeyNotFound)
}
