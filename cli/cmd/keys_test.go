package cmd

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/nats-io/nats.go/jetstream"
	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/proto"

	"github.com/chattocorp/chatto/cli/internal/kms"
	"github.com/chattocorp/chatto/cli/internal/pb/chatto/core/key_material/v1"
	"github.com/chattocorp/chatto/cli/internal/pb/chatto/core/runtime_state/v1"
)

func TestEncryptDecryptKeysRoundTrip(t *testing.T) {
	keys := []ExportedKey{
		{KeyRef: "kek.alice", Key: []byte("01234567890123456789012345678901")}, // 32 bytes
		{UserID: "user-bob", Key: []byte("abcdefghijklmnopqrstuvwxyz012345")},  // legacy v2 shape
	}

	passphrase := "test-passphrase-123"
	tempFile := filepath.Join(t.TempDir(), "keys.age")

	// Encrypt to file
	if err := encryptKeysToFile(keys, passphrase, tempFile); err != nil {
		t.Fatal("encryptKeysToFile failed:", err)
	}

	// Verify the file starts with age header
	data, err := os.ReadFile(tempFile)
	if err != nil {
		t.Fatal("Failed to read encrypted file:", err)
	}
	if !strings.HasPrefix(string(data), "age-encryption.org/v1\n") {
		t.Error("Encrypted file does not start with age header")
	}

	// Decrypt with correct passphrase
	decrypted, err := decryptKeysFromFile(tempFile, passphrase)
	if err != nil {
		t.Fatal("decryptKeysFromFile failed:", err)
	}

	if len(decrypted) != len(keys) {
		t.Fatalf("Decrypted %d keys, want %d", len(decrypted), len(keys))
	}

	for i, dk := range decrypted {
		if dk.KeyRef != keys[i].KeyRef {
			t.Errorf("Key %d: KeyRef = %q, want %q", i, dk.KeyRef, keys[i].KeyRef)
		}
		if dk.UserID != keys[i].UserID {
			t.Errorf("Key %d: UserID = %q, want %q", i, dk.UserID, keys[i].UserID)
		}
		if string(dk.Key) != string(keys[i].Key) {
			t.Errorf("Key %d: key content mismatch", i)
		}
	}

	// Decrypt with wrong passphrase should fail
	_, err = decryptKeysFromFile(tempFile, "wrong-passphrase")
	if err == nil {
		t.Error("Expected decryption to fail with wrong passphrase")
	}
}

func callRecord(t *testing.T, algorithm string, size int) []byte {
	t.Helper()
	data, err := proto.Marshal(&keymaterialv1.UserKeyEncryptionKey{
		Algorithm: algorithm, Key: []byte(strings.Repeat("X", size)),
	})
	require.NoError(t, err)
	return data
}

func TestExportWithoutDurableKeys(t *testing.T) {
	ctx := t.Context()
	_, _, js := startTestNATS(t)
	kv, err := js.CreateKeyValue(ctx, jetstream.KeyValueConfig{Bucket: "ENCRYPTION_KEYS"})
	require.NoError(t, err)
	keys, err := exportAllKeys(ctx, kv)
	require.NoError(t, err)
	require.Empty(t, keys)

	_, err = kv.Create(ctx, kms.CallKeyRef("private-call"), callRecord(t, kms.AlgorithmLiveKitCallE2EEV1, 32))
	require.NoError(t, err)
	keys, err = exportAllKeys(ctx, kv)
	require.NoError(t, err)
	require.Empty(t, keys)
}

func TestImportRejectsCallKeyBeforeWritingLegacyKey(t *testing.T) {
	ctx := t.Context()
	_, _, js := startTestNATS(t)
	kv, err := js.CreateKeyValue(ctx, jetstream.KeyValueConfig{Bucket: "ENCRYPTION_KEYS"})
	require.NoError(t, err)
	call := ExportedKey{KeyRef: kms.CallKeyRef("private-call"), Key: callRecord(t, kms.AlgorithmLiveKitCallE2EEV1, 32)}
	legacy := ExportedKey{UserID: "legacy", Key: []byte(strings.Repeat("L", 32))}
	_, _, _, err = importKeys(ctx, kv, []ExportedKey{legacy, call})
	require.Error(t, err)
	require.NotContains(t, err.Error(), "private-call")
	_, err = kv.Get(ctx, "user.legacy")
	require.ErrorIs(t, err, jetstream.ErrKeyNotFound)
	imported, _, _, err := importKeys(ctx, kv, []ExportedKey{legacy})
	require.NoError(t, err)
	require.Equal(t, 1, imported)
}

type exportReadFailure struct {
	jetstream.KeyValue
	err error
}

func (kv exportReadFailure) Get(context.Context, string) (jetstream.KeyValueEntry, error) {
	return nil, kv.err
}

func TestExportWhileCallEnds(t *testing.T) {
	ctx := t.Context()
	_, _, js := startTestNATS(t)
	kv, err := js.CreateKeyValue(ctx, jetstream.KeyValueConfig{Bucket: "ENCRYPTION_KEYS"})
	require.NoError(t, err)
	_, err = kv.Create(ctx, kms.CallKeyRef("private-call"), callRecord(t, kms.AlgorithmLiveKitCallE2EEV1, 32))
	require.NoError(t, err)
	keys, err := exportAllKeys(ctx, exportReadFailure{kv, jetstream.ErrKeyNotFound})
	require.NoError(t, err)
	require.Empty(t, keys)
	_, err = exportAllKeys(ctx, exportReadFailure{kv, errors.New("unavailable")})
	require.Error(t, err)
	require.NotContains(t, err.Error(), "private-call")

	_, err = kv.Create(ctx, "user.legacy", []byte(strings.Repeat("L", 32)))
	require.NoError(t, err)
	_, err = exportAllKeys(ctx, exportReadFailure{kv, jetstream.ErrKeyNotFound})
	require.ErrorIs(t, err, jetstream.ErrKeyNotFound)
	require.NotContains(t, err.Error(), "user.legacy")
}

func TestKeysExportImportRoundTrip(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	// --- Source server: create encryption keys ---

	_, _, srcJS := startTestNATS(t)

	srcKV, err := srcJS.CreateKeyValue(ctx, jetstream.KeyValueConfig{
		Bucket:  "ENCRYPTION_KEYS",
		Storage: jetstream.FileStorage,
	})
	if err != nil {
		t.Fatal("Failed to create ENCRYPTION_KEYS bucket:", err)
	}

	userKeyEncryptionKey, err := proto.Marshal(&keymaterialv1.UserKeyEncryptionKey{
		Key:       []byte("DDDDDDDDDDDDDDDDDDDDDDDDDDDDDDDD"),
		Algorithm: "builtin-xchacha20-poly1305-v1",
	})
	if err != nil {
		t.Fatal("marshal user key encryption key:", err)
	}

	testKeys := map[string][]byte{
		"user.alice":    []byte("AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA"), // 32 bytes
		"user.bob":      []byte("BBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBB"),
		"user.charlie":  []byte("CCCCCCCCCCCCCCCCCCCCCCCCCCCCCCCC"),
		"kek.DEKRef01":  userKeyEncryptionKey,
		"kek.LegacyRaw": []byte("RRRRRRRRRRRRRRRRRRRRRRRRRRRRRRRR"),
	}

	for k, v := range testKeys {
		if _, err := srcKV.Put(ctx, k, v); err != nil {
			t.Fatalf("Failed to put key %s: %v", k, err)
		}
	}

	callRef := kms.CallKeyRef("private-call")
	_, err = srcKV.Put(ctx, callRef, callRecord(t, kms.AlgorithmLiveKitCallE2EEV1, 32))
	require.NoError(t, err)

	// --- Export keys ---

	exported, err := exportAllKeys(ctx, srcKV)
	if err != nil {
		t.Fatal("exportAllKeys failed:", err)
	}

	if len(exported) != len(testKeys) {
		t.Fatalf("Exported %d keys, want %d", len(exported), len(testKeys))
	}

	exportedByRef := make(map[string][]byte)
	exportedByUser := make(map[string][]byte)
	for _, ek := range exported {
		exportedByRef[ek.KeyRef] = ek.Key
		if ek.UserID != "" {
			exportedByUser[ek.UserID] = ek.Key
		}
	}

	for k, wantVal := range testKeys {
		got, ok := exportedByRef[k]
		if !ok {
			t.Errorf("Missing exported key ref %s", k)
			continue
		}
		if string(got) != string(wantVal) {
			t.Errorf("Key for %s: got %q, want %q", k, got, wantVal)
		}
	}
	if _, ok := exportedByUser["alice"]; !ok {
		t.Error("legacy user key should still populate user_id")
	}

	require.NotContains(t, exportedByRef, callRef)

	// --- Encrypt to file and decrypt ---

	passphrase := "test-passphrase"
	tempFile := filepath.Join(t.TempDir(), "keys.age")

	if err := encryptKeysToFile(exported, passphrase, tempFile); err != nil {
		t.Fatal("encryptKeysToFile failed:", err)
	}

	decrypted, err := decryptKeysFromFile(tempFile, passphrase)
	if err != nil {
		t.Fatal("decryptKeysFromFile failed:", err)
	}

	// --- Import into a fresh NATS server ---

	_, _, dstJS := startTestNATS(t)

	dstKV, err := dstJS.CreateKeyValue(ctx, jetstream.KeyValueConfig{
		Bucket:  "ENCRYPTION_KEYS",
		Storage: jetstream.FileStorage,
	})
	if err != nil {
		t.Fatal("Failed to create destination ENCRYPTION_KEYS bucket:", err)
	}
	imported, skippedExisting, skippedWrappedDEKs, err := importKeys(ctx, dstKV, decrypted)
	if err != nil {
		t.Fatal("importKeys failed:", err)
	}

	if imported != len(testKeys) {
		t.Errorf("Imported %d keys, want %d", imported, len(testKeys))
	}
	if skippedExisting != 0 {
		t.Errorf("Skipped existing %d keys, want 0", skippedExisting)
	}
	if skippedWrappedDEKs != 0 {
		t.Errorf("Skipped wrapped DEKs %d, want 0", skippedWrappedDEKs)
	}

	// --- Verify: keys survived the round-trip ---

	for k, wantVal := range testKeys {
		entry, err := dstKV.Get(ctx, k)
		if err != nil {
			t.Fatalf("Failed to get key %s from destination: %v", k, err)
		}
		if string(entry.Value()) != string(wantVal) {
			t.Errorf("Key %s: got %q, want %q", k, string(entry.Value()), string(wantVal))
		}
	}

	// --- Verify: importing again skips existing keys ---

	imported, skippedExisting, _, err = importKeys(ctx, dstKV, decrypted)
	if err != nil {
		t.Fatal("second importKeys failed:", err)
	}
	if imported != 0 || skippedExisting != len(testKeys) {
		t.Errorf("second import imported=%d skipped_existing=%d, want 0/%d", imported, skippedExisting, len(testKeys))
	}

	for _, key := range decrypted {
		if _, err := dstKV.Create(ctx, keyRefForImport(key), key.Key); err == nil {
			t.Errorf("Expected key %s to already exist on second import", keyRefForImport(key))
		}
	}
}

func TestKeyRefForImport_LegacyV2UserID(t *testing.T) {
	got := keyRefForImport(ExportedKey{UserID: "alice"})
	if got != "user.alice" {
		t.Fatalf("keyRefForImport legacy = %q, want user.alice", got)
	}
}

func TestImportKeysRejectsInvalidExportBeforeWriting(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	_, _, js := startTestNATS(t)
	kv, err := js.CreateKeyValue(ctx, jetstream.KeyValueConfig{
		Bucket:  "ENCRYPTION_KEYS",
		Storage: jetstream.FileStorage,
	})
	if err != nil {
		t.Fatal("Failed to create ENCRYPTION_KEYS bucket:", err)
	}

	valid := ExportedKey{KeyRef: "kek.valid", Key: []byte("VVVVVVVVVVVVVVVVVVVVVVVVVVVVVVVV")}
	invalid := ExportedKey{KeyRef: "other.bad", Key: []byte("BBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBB")}
	imported, skippedExisting, skippedWrappedDEKs, err := importKeys(ctx, kv, []ExportedKey{valid, invalid})
	if err == nil {
		t.Fatal("importKeys should reject unknown prefixes")
	}
	require.NotContains(t, err.Error(), invalid.KeyRef)
	if imported != 0 || skippedExisting != 0 || skippedWrappedDEKs != 0 {
		t.Fatalf("importKeys imported=%d skipped_existing=%d skipped_wrapped_deks=%d, want 0/0/0", imported, skippedExisting, skippedWrappedDEKs)
	}
	if _, err := kv.Get(ctx, "kek.valid"); err == nil {
		t.Fatal("valid key was written despite later invalid export record")
	}
}

func TestImportKeysSkipsWrappedDEKExportsWithoutBlockingKEKs(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	_, _, js := startTestNATS(t)
	kv, err := js.CreateKeyValue(ctx, jetstream.KeyValueConfig{
		Bucket:  "ENCRYPTION_KEYS",
		Storage: jetstream.FileStorage,
	})
	if err != nil {
		t.Fatal("Failed to create ENCRYPTION_KEYS bucket:", err)
	}

	wrappedDEK, err := proto.Marshal(&runtimestatev1.UserDataEncryptionKey{
		EncryptedContentKey: []byte("wrapped"),
		ContentKeyNonce:     []byte("nonce"),
		WrappingAlgorithm:   kms.AlgorithmBuiltinXChaCha20Poly1305V1,
		WrappingKeyRef:      "kek.valid",
	})
	if err != nil {
		t.Fatal("marshal wrapped DEK:", err)
	}

	keys := []ExportedKey{
		{KeyRef: "kek.valid", Key: []byte("VVVVVVVVVVVVVVVVVVVVVVVVVVVVVVVV")},
		{KeyRef: "dek.old", Key: wrappedDEK},
	}
	imported, skippedExisting, skippedWrappedDEKs, err := importKeys(ctx, kv, keys)
	if err != nil {
		t.Fatal("importKeys failed:", err)
	}
	if imported != 1 || skippedExisting != 0 || skippedWrappedDEKs != 1 {
		t.Fatalf("importKeys imported=%d skipped_existing=%d skipped_wrapped_deks=%d, want 1/0/1", imported, skippedExisting, skippedWrappedDEKs)
	}
	if _, err := kv.Get(ctx, "kek.valid"); err != nil {
		t.Fatalf("expected KEK to import: %v", err)
	}
	if _, err := kv.Get(ctx, "dek.old"); err == nil {
		t.Fatal("wrapped DEK should not be imported into ENCRYPTION_KEYS")
	}
}

func TestImportKeysRejectsMalformedKnownRecords(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	_, _, js := startTestNATS(t)
	kv, err := js.CreateKeyValue(ctx, jetstream.KeyValueConfig{
		Bucket:  "ENCRYPTION_KEYS",
		Storage: jetstream.FileStorage,
	})
	if err != nil {
		t.Fatal("Failed to create ENCRYPTION_KEYS bucket:", err)
	}

	malformedDEK, err := proto.Marshal(&runtimestatev1.UserDataEncryptionKey{
		EncryptedContentKey: []byte("wrapped"),
		WrappingAlgorithm:   kms.AlgorithmBuiltinXChaCha20Poly1305V1,
		WrappingKeyRef:      "kek.valid",
	})
	if err != nil {
		t.Fatal("marshal malformed DEK:", err)
	}
	for _, test := range []ExportedKey{
		{KeyRef: "kek.bad", Key: []byte("short")},
		{KeyRef: "user.bad", Key: []byte("short")},
	} {
		imported, skippedExisting, skippedWrappedDEKs, err := importKeys(ctx, kv, []ExportedKey{test})
		if err == nil {
			t.Fatalf("importKeys should reject malformed record %s", keyRefForImport(test))
		}
		if imported != 0 || skippedExisting != 0 || skippedWrappedDEKs != 0 {
			t.Fatalf("importKeys imported=%d skipped_existing=%d skipped_wrapped_deks=%d, want 0/0/0", imported, skippedExisting, skippedWrappedDEKs)
		}
	}
	imported, skippedExisting, skippedWrappedDEKs, err := importKeys(ctx, kv, []ExportedKey{{KeyRef: "dek.bad", Key: malformedDEK}})
	if err != nil {
		t.Fatalf("wrapped DEK export should be skipped before validation: %v", err)
	}
	if imported != 0 || skippedExisting != 0 || skippedWrappedDEKs != 1 {
		t.Fatalf("wrapped DEK import imported=%d skipped_existing=%d skipped_wrapped_deks=%d, want 0/0/1", imported, skippedExisting, skippedWrappedDEKs)
	}
}

func TestExportAllKeysRejectsInvalidBucketRecords(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	_, _, js := startTestNATS(t)
	malformedDEK, err := proto.Marshal(&runtimestatev1.UserDataEncryptionKey{
		EncryptedContentKey: []byte("wrapped"),
		WrappingAlgorithm:   kms.AlgorithmBuiltinXChaCha20Poly1305V1,
		WrappingKeyRef:      "kek.valid",
	})
	if err != nil {
		t.Fatal("marshal malformed DEK:", err)
	}
	for _, test := range []struct {
		name string
		ref  string
		data []byte
	}{
		{name: "invalid call", ref: "call.e2ee.bad", data: []byte("bad")},
		{name: "raw call", ref: "call.e2ee.bad", data: []byte(strings.Repeat("X", 32))},
		{name: "wrong call algorithm", ref: "call.e2ee.bad", data: callRecord(t, "private-algorithm", 32)},
		{name: "missing call algorithm", ref: "call.e2ee.bad", data: callRecord(t, "", 32)},
		{name: "short call", ref: "call.e2ee.bad", data: callRecord(t, kms.AlgorithmLiveKitCallE2EEV1, 31)},
		{name: "unknown prefix", ref: "other.bad", data: []byte("BBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBB")},
		{name: "malformed kek", ref: "kek.bad", data: []byte("short")},
		{name: "malformed dek", ref: "dek.bad", data: malformedDEK},
		{name: "malformed user", ref: "user.bad", data: []byte("short")},
	} {
		t.Run(test.name, func(t *testing.T) {
			kv, err := js.CreateKeyValue(ctx, jetstream.KeyValueConfig{
				Bucket:  "ENCRYPTION_KEYS_" + strings.ReplaceAll(test.name, " ", "_"),
				Storage: jetstream.FileStorage,
			})
			if err != nil {
				t.Fatal("Failed to create ENCRYPTION_KEYS bucket:", err)
			}
			if _, err := kv.Put(ctx, test.ref, test.data); err != nil {
				t.Fatal("Failed to put key:", err)
			}
			_, err = exportAllKeys(ctx, kv)
			require.Error(t, err)
			require.NotContains(t, err.Error(), test.ref)
			require.NotContains(t, err.Error(), "private-algorithm")
			require.NotContains(t, err.Error(), "XXXXXXXX")
		})
	}
}
