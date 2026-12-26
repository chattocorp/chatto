// SPDX-FileCopyrightText: 2026-present Chatto contributors
//
// SPDX-License-Identifier: AGPL-3.0-or-later

package cmd

import (
	"bytes"
	"context"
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
	require.Equal(t, keyCounts{keks: 1, valid: 1}, counts)
	canceled, cancel := context.WithCancel(ctx)
	cancel()
	_, err = scanKeyRecords(canceled, updates)
	require.ErrorIs(t, err, context.Canceled)
}
