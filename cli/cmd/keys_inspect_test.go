// SPDX-FileCopyrightText: 2026-present Chatto contributors
//
// SPDX-License-Identifier: AGPL-3.0-or-later

package cmd

import (
	"bytes"
	"context"
	"github.com/chattocorp/chatto/pkg/jetstreamutil"
	"github.com/nats-io/jsm.go"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/nats-io/nats.go/jetstream"
	"github.com/stretchr/testify/require"

	"github.com/chattocorp/chatto/cli/internal/kms"
	"github.com/chattocorp/chatto/cli/internal/natsresources"
)

func TestKeyInspection(t *testing.T) {
	ctx := t.Context()
	_, _, js := startTestNATS(t)
	run := func(name, want, problem string) {
		t.Helper()
		var out bytes.Buffer
		err := inspectKeys(ctx, js, &out, name)
		if problem == "" {
			require.NoError(t, err)
		} else {
			require.EqualError(t, err, problem)
		}

		require.Equal(t, want, out.String())
	}

	for _, name := range []string{"status", "verify"} {
		run(name, "", "ENCRYPTION_KEYS bucket does not exist")
	}
	_, err := js.KeyValue(ctx, natsresources.EncryptionKeys)
	require.ErrorIs(t, err, jetstream.ErrBucketNotFound)

	kv, err := js.CreateKeyValue(ctx, jetstream.KeyValueConfig{Bucket: natsresources.EncryptionKeys})
	require.NoError(t, err)
	run("verify", "Valid: 0\nMalformed or unsupported: 0\nUnknown: 0\n", "")
	put := func(ref string, value []byte) {
		t.Helper()
		_, err := kv.Put(ctx, ref, value)
		require.NoError(t, err)
	}
	put("kek.private", []byte(strings.Repeat("K", 32)))
	put("user.private", []byte(strings.Repeat("L", 32)))
	put(kms.CallKeyRef("private"), callRecord(t, kms.AlgorithmLiveKitCallE2EEV1, 32))
	run("verify", "Valid: 3\nMalformed or unsupported: 0\nUnknown: 0\n", "")
	put("kek.malformed", callRecord(t, "private-algorithm", 32))
	run("verify", "Valid: 3\nMalformed or unsupported: 1\nUnknown: 0\n", "encryption key record verification failed")
	// A raw subject can contain characters that the KV Get API rejects.
	_, err = js.Publish(ctx, "$KV."+natsresources.EncryptionKeys+".other!", []byte("private-data"))
	require.NoError(t, err)
	stream, err := js.Stream(ctx, "KV_"+natsresources.EncryptionKeys)
	require.NoError(t, err)
	before, err := stream.Info(ctx)
	require.NoError(t, err)
	run("status", "Backend: built-in\nRoot key protection: not configured\nKey encryption keys: 2\nLegacy user keys: 1\nCall keys: 1\nUnknown: 1\n", "")
	run("verify", "Valid: 3\nMalformed or unsupported: 1\nUnknown: 1\n", "encryption key record verification failed")
	after, err := stream.Info(ctx)
	require.NoError(t, err)
	require.Equal(t, before.State.LastSeq, after.State.LastSeq)
	require.Equal(t, before.State.Msgs, after.State.Msgs)
	require.NoError(t, kv.Purge(ctx, "kek.malformed"))
	run("verify", "Valid: 3\nMalformed or unsupported: 0\nUnknown: 1\n", "encryption key record verification failed")
}

func TestKeyScanRequiresCompletion(t *testing.T) {
	ctx := t.Context()
	_, _, js := startTestNATS(t)
	kv, err := js.CreateKeyValue(ctx, jetstream.KeyValueConfig{Bucket: natsresources.EncryptionKeys})
	require.NoError(t, err)
	_, err = kv.Put(ctx, "kek.private", []byte(strings.Repeat("K", 32)))
	require.NoError(t, err)
	entry, err := kv.Get(ctx, "kek.private")
	require.NoError(t, err)
	for _, n := range []int{0, 1} {
		updates := make(chan jetstream.KeyValueEntry, n)
		if n > 0 {
			updates <- entry
		}
		close(updates)
		counts, err := scanKeyRecords(ctx, updates)
		require.Error(t, err)
		require.Zero(t, counts)
	}
	updates := make(chan jetstream.KeyValueEntry, 3)
	updates <- entry
	updates <- entry
	updates <- nil
	counts, err := scanKeyRecords(ctx, updates)
	require.NoError(t, err)
	require.Equal(t, keyCounts{keks: 1, valid: 1, unprotected: 1}, counts)
	canceled, cancel := context.WithCancel(ctx)
	cancel()
	_, err = scanKeyRecords(canceled, updates)
	require.ErrorIs(t, err, context.Canceled)
}

func TestProtectedKeyBackup(t *testing.T) {
	ctx := t.Context()
	_, nc, js := startTestNATS(t)
	kv, err := js.CreateKeyValue(ctx, jetstream.KeyValueConfig{Bucket: natsresources.EncryptionKeys})
	require.NoError(t, err)
	leader, err := jetstreamutil.NewKeyValue(js, kv)
	require.NoError(t, err)
	file := t.TempDir() + "/root"
	require.NoError(t, os.WriteFile(file, bytes.Repeat([]byte{7}, 32), 0600))
	keys, err := kms.NewProviders(ctx, leader, nil, file)
	require.NoError(t, err)
	ref, err := keys.Wrapper.CreateKey(ctx, "user")
	require.NoError(t, err)
	wrapped, err := keys.Wrapper.WrapContentKey(ctx, ref, make([]byte, 32), nil)
	require.NoError(t, err)
	_, err = exportAllKeys(ctx, leader)
	require.ErrorIs(t, err, protectedTransfer)
	_, _, _, err = importKeys(ctx, leader, []ExportedKey{{KeyRef: "kek.other", Key: make([]byte, 32)}})
	require.ErrorIs(t, err, protectedTransfer)
	var out bytes.Buffer
	require.NoError(t, inspectKeys(ctx, js, &out, "status"))
	require.Contains(t, out.String(), "Root key protection: file")
	require.Contains(t, out.String(), "Protected records: 1")
	require.NotContains(t, out.String(), file)
	require.NoError(t, inspectKeys(ctx, js, &out, "verify"))
	mgr, err := jsm.New(nc)
	require.NoError(t, err)
	dir := t.TempDir()
	name := "KV_" + natsresources.EncryptionKeys
	info := backupStream(ctx, mgr, name, dir, 1, 1, true)
	require.Empty(t, info.Error)
	_, dstConn, dst := startTestNATS(t)
	receiver, err := jsm.New(dstConn)
	require.NoError(t, err)
	_, _, err = receiver.RestoreSnapshotFromDirectory(ctx, name, filepath.Join(dir, name))
	require.NoError(t, err)
	bucket, err := dst.KeyValue(ctx, natsresources.EncryptionKeys)
	require.NoError(t, err)
	restored, err := jetstreamutil.NewKeyValue(dst, bucket)
	require.NoError(t, err)
	_, err = kms.NewProviders(ctx, restored, nil, "")
	require.Error(t, err)
	cold, err := kms.NewProviders(ctx, restored, nil, file)
	require.NoError(t, err)
	got, err := cold.Wrapper.UnwrapContentKey(ctx, ref, *wrapped, nil)
	require.NoError(t, err)
	require.Equal(t, make([]byte, 32), got)
}
