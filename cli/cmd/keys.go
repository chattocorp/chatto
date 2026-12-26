package cmd

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"syscall"
	"time"

	"filippo.io/age"
	"github.com/charmbracelet/log"
	"github.com/chattocorp/chatto/cli/internal/config"
	"github.com/chattocorp/chatto/cli/internal/core"
	"github.com/chattocorp/chatto/cli/internal/kms"
	"github.com/chattocorp/chatto/cli/internal/natsresources"
	"github.com/chattocorp/chatto/cli/pkg/natsauth"
	"github.com/chattocorp/chatto/pkg/jetstreamutil"
	"github.com/nats-io/nats.go"
	"github.com/nats-io/nats.go/jetstream"
	"github.com/spf13/cobra"
	"golang.org/x/term"
)

// KeyExport is the plaintext format inside age-encrypted key export files.
type KeyExport struct {
	Version   int           `json:"version"`
	CreatedAt time.Time     `json:"created_at"`
	KeyCount  int           `json:"key_count"`
	Keys      []ExportedKey `json:"keys"`
}

// ExportedKey is one key export entry.
type ExportedKey struct {
	// KeyRef is the literal key ref. New KMS-backed entries use opaque refs
	// such as "kek.Abc123"; legacy exports may only have UserID.
	KeyRef string `json:"key_ref,omitempty"`
	UserID string `json:"user_id,omitempty"`
	Key    []byte `json:"key"` // raw legacy key bytes or protobuf-encoded key record
}

var (
	keysConfigFile      string
	keysOutput          string
	keysPassphraseFile  string
	keysPassphraseStdin bool
)

var keysCmd = &cobra.Command{
	Use:   "keys",
	Short: "Manage encryption keys",
	Long:  "Inspect, verify, export and import encryption keys separately from data backups.",
}

var keysExportCmd = &cobra.Command{
	Use:   "export",
	Short: "Export encryption keys",
	Long: `Exports key encryption keys and legacy user keys to a passphrase-encrypted file.
The export excludes short-lived call keys. With root protection, use
chatto backup --encrypt --include-keys and retain the root file separately.

The export file is encrypted using age (age-encryption.org) and contains
the key-encryption keys needed to unwrap encrypted message bodies and durable
user PII. Wrapped app DEK records live in RUNTIME_STATE and are included in
normal data backups. Store this file securely — anyone with the file,
passphrase, and data backup can decrypt encrypted Chatto content.

Use together with 'chatto backup' for complete disaster recovery:
  1. chatto backup -c chatto.toml
  2. chatto keys export -c chatto.toml -o keys.backup`,
	Run: runKeysExport,
}

var keysImportCmd = &cobra.Command{
	Use:   "import <file>",
	Short: "Import encryption keys",
	Long: `Imports Chatto encryption key records from a file created by 'chatto keys export'.
Root-protected stores require a full restore with the matching root key file.

By default, existing records are NOT overwritten. Records are only imported
when the destination bucket does not already contain that key ref.

Use together with 'chatto restore' for complete disaster recovery:
  1. chatto restore backup.tar.gz -c chatto.toml
  2. chatto keys import keys.backup -c chatto.toml`,
	Args: cobra.ExactArgs(1),
	Run:  runKeysImport,
}

func init() {
	rootCmd.AddCommand(keysCmd)
	keysCmd.AddCommand(newKeyInspectionCommand("status", "Show the key backend and record counts"))
	keysCmd.AddCommand(newKeyInspectionCommand("verify", "Check the structure of stored encryption keys"))
	keysCmd.AddCommand(keysExportCmd)
	keysCmd.AddCommand(keysImportCmd)

	keysExportCmd.Flags().StringVarP(&keysConfigFile, "config", "c", "", "path to configuration file (default: chatto.toml)")
	keysExportCmd.Flags().StringVarP(&keysOutput, "output", "o", "", "output file path (required)")
	keysExportCmd.Flags().StringVar(&keysPassphraseFile, "passphrase-file", "", "file containing the encryption passphrase")
	keysExportCmd.Flags().BoolVar(&keysPassphraseStdin, "passphrase-stdin", false, "read the encryption passphrase from stdin")
	_ = keysExportCmd.MarkFlagRequired("output")

	keysImportCmd.Flags().StringVarP(&keysConfigFile, "config", "c", "", "path to configuration file (default: chatto.toml)")
	keysImportCmd.Flags().StringVar(&keysPassphraseFile, "passphrase-file", "", "file containing the decryption passphrase")
	keysImportCmd.Flags().BoolVar(&keysPassphraseStdin, "passphrase-stdin", false, "read the decryption passphrase from stdin")
}

func runKeysExport(cmd *cobra.Command, args []string) {
	cfg, err := config.ReadConfig(keysConfigFile)
	if err != nil {
		log.Fatal("Failed to read configuration", "error", err)
	}

	if cfg.Core.RootKeyFile != "" {
		log.Fatal(protectedTransfer.Error())
	}
	passphrase, err := getPassphrase(passphraseInput{
		file:  keysPassphraseFile,
		stdin: keysPassphraseStdin,
	}, "Enter passphrase for key export: ", true)
	if err != nil {
		log.Fatal("Failed to read passphrase", "error", err)
	}

	nc, err := connectForKeys(cfg)
	if err != nil {
		log.Fatal("Failed to connect to NATS", "error", err)
	}
	defer nc.Close()

	ctx := context.Background()
	js, err := jetstream.New(nc)
	if err != nil {
		log.Fatal("Failed to create JetStream context", "error", err)
	}

	bucket, err := js.KeyValue(ctx, natsresources.EncryptionKeys)
	if err != nil {
		log.Fatal("Failed to open ENCRYPTION_KEYS bucket", "error", err)
	}
	kv, err := jetstreamutil.NewKeyValue(js, bucket)
	if err != nil {
		log.Fatal("Failed to open ENCRYPTION_KEYS bucket", "error", err)
	}

	keys, err := exportAllKeys(ctx, kv)
	if err != nil {
		log.Fatal("Failed to export keys", "error", err)
	}

	log.Info("Exported keys", "count", len(keys))

	if len(keys) == 0 {
		log.Warn("No exportable encryption keys found. No file written.")
		return
	}

	if err := encryptKeysToFile(keys, passphrase, keysOutput); err != nil {
		log.Fatal("Failed to write encrypted key export", "error", err)
	}

	log.Info("Key export complete", "file", keysOutput, "keys", len(keys))
	log.Warn("This file contains your encryption keys. Store it securely!")
}

func runKeysImport(cmd *cobra.Command, args []string) {
	importFile := args[0]

	cfg, err := config.ReadConfig(keysConfigFile)
	if err != nil {
		log.Fatal("Failed to read configuration", "error", err)
	}

	if cfg.Core.RootKeyFile != "" {
		log.Fatal(protectedTransfer.Error())
	}
	passphrase, err := getPassphrase(passphraseInput{
		file:  keysPassphraseFile,
		stdin: keysPassphraseStdin,
	}, "Enter passphrase for key import: ", false)
	if err != nil {
		log.Fatal("Failed to read passphrase", "error", err)
	}

	keys, err := decryptKeysFromFile(importFile, passphrase)
	if err != nil {
		log.Fatal("Failed to decrypt keys (wrong passphrase?)", "error", err)
	}

	log.Info("Decrypted keys from export", "count", len(keys))

	nc, err := connectForKeys(cfg)
	if err != nil {
		log.Fatal("Failed to connect to NATS", "error", err)
	}
	defer nc.Close()

	ctx := context.Background()
	js, err := jetstream.New(nc)
	if err != nil {
		log.Fatal("Failed to create JetStream context", "error", err)
	}

	encryptionKV, err := openOrCreateKeyValue(ctx, js, core.EncryptionKeysConfig(cfg.NATS.ReplicasOrDefault()))
	if err != nil {
		log.Fatal("Failed to open ENCRYPTION_KEYS bucket", "error", err)
	}

	imported, skippedExisting, skippedWrappedDEKs, err := importKeys(ctx, encryptionKV, keys)
	if err != nil {
		log.Fatal("Failed to import keys", "error", err)
	}
	if skippedWrappedDEKs > 0 {
		log.Warn("Skipped wrapped DEK records from key export; wrapped DEKs belong in RUNTIME_STATE and are restored with data backups", "skipped_wrapped_deks", skippedWrappedDEKs)
	}

	log.Info("Key import complete", "imported", imported, "skipped_existing", skippedExisting, "skipped_wrapped_deks", skippedWrappedDEKs)
}

// openOrCreateKeyValue opens or creates a bucket and binds leader-routed reads.
func openOrCreateKeyValue(ctx context.Context, js jetstream.JetStream, cfg jetstream.KeyValueConfig) (*jetstreamutil.KeyValue, error) {
	bucket, err := js.KeyValue(ctx, cfg.Bucket)
	if errors.Is(err, jetstream.ErrBucketNotFound) {
		bucket, err = js.CreateOrUpdateKeyValue(ctx, cfg)
	}
	if err != nil {
		return nil, err
	}
	return jetstreamutil.NewKeyValue(js, bucket)
}

func keyRefForImport(key ExportedKey) string {
	if key.KeyRef != "" {
		return key.KeyRef
	}
	if key.UserID == "" {
		return ""
	}
	return "user." + key.UserID
}

var protectedTransfer = errors.New("standalone key transfer does not support root protection. Use a full backup with --include-keys and retain the root file separately")

func checkKeyTransfer(ctx context.Context, kv jetstream.KeyValue) error {
	_, err := kv.Get(ctx, kms.StorageKeyRef)
	if errors.Is(err, jetstream.ErrKeyNotFound) {
		return nil
	}
	if err != nil {
		return errors.New("cannot check root protection state")
	}
	return protectedTransfer
}

func importKeys(ctx context.Context, kv jetstream.KeyValue, keys []ExportedKey) (imported int, skippedExisting int, skippedWrappedDEKs int, err error) {
	if err := checkKeyTransfer(ctx, kv); err != nil {
		return 0, 0, 0, err
	}
	type importableKey struct {
		ref string
		key []byte
	}
	importable := make([]importableKey, 0, len(keys))
	for i, key := range keys {
		keyRef := keyRefForImport(key)
		if strings.HasPrefix(keyRef, "dek.") {
			skippedWrappedDEKs++
			continue
		}
		kind, protected, err := kms.ValidateRecord(keyRef, key.Key)
		if err != nil {
			return 0, 0, 0, fmt.Errorf("invalid export entry %d: %w", i+1, err)
		}
		if protected || kind == kms.RecordStorage {
			return 0, 0, 0, protectedTransfer
		}
		if kind == kms.RecordCall {
			return 0, 0, 0, fmt.Errorf("cannot import call key at entry %d", i+1)
		}
		importable = append(importable, importableKey{ref: keyRef, key: key.Key})
	}

	for _, key := range importable {
		_, err := kv.Create(ctx, key.ref, key.key)
		if err != nil {
			if !jetstreamutil.IsSequenceConflict(err) {
				return imported, skippedExisting, skippedWrappedDEKs, fmt.Errorf("failed to import key: %w", err)
			}
			// A conflict can come from a write that is still in progress and
			// can still fail. Count the key as existing only after a read
			// confirms it.
			if _, getErr := kv.Get(ctx, key.ref); getErr != nil {
				return imported, skippedExisting, skippedWrappedDEKs, fmt.Errorf("failed to import key: %w", errors.Join(err, getErr))
			}
			skippedExisting++
			continue
		}
		imported++
	}
	return imported, skippedExisting, skippedWrappedDEKs, nil
}

// exportAllKeys reads KEK entries from the ENCRYPTION_KEYS KV bucket.
func exportAllKeys(ctx context.Context, kv jetstream.KeyValue) ([]ExportedKey, error) {
	if err := checkKeyTransfer(ctx, kv); err != nil {
		return nil, err
	}
	keys, err := kv.Keys(ctx)
	if err != nil {
		if errors.Is(err, jetstream.ErrNoKeysFound) {
			return nil, nil
		}
		return nil, fmt.Errorf("failed to list keys: %w", err)
	}

	var exported []ExportedKey
	for _, key := range keys {
		entry, err := kv.Get(ctx, key)
		// Calls can end between listing the bucket and reading the key.
		if kms.IsCallKeyRef(key) && errors.Is(err, jetstream.ErrKeyNotFound) {
			continue
		}
		if err != nil {
			return nil, fmt.Errorf("failed to read encryption key: %w", err)
		}
		kind, protected, err := kms.ValidateRecord(key, entry.Value())
		if err != nil {
			return nil, fmt.Errorf("invalid ENCRYPTION_KEYS record: %w", err)
		}
		if protected || kind == kms.RecordStorage {
			return nil, protectedTransfer
		}
		if kind == kms.RecordCall {
			continue
		}

		exportedKey := ExportedKey{
			KeyRef: key,
			Key:    entry.Value(),
		}
		if kind == kms.RecordLegacyUser {
			exportedKey.UserID = strings.TrimPrefix(key, "user.")
		}
		exported = append(exported, exportedKey)
	}

	return exported, nil
}

// encryptKeysToFile encrypts keys with age and writes them to a file.
func encryptKeysToFile(keys []ExportedKey, passphrase, filePath string) error {
	export := KeyExport{
		Version:   3,
		CreatedAt: time.Now().UTC(),
		KeyCount:  len(keys),
		Keys:      keys,
	}

	plaintext, err := json.MarshalIndent(export, "", "  ")
	if err != nil {
		return fmt.Errorf("failed to marshal keys: %w", err)
	}

	outFile, err := os.OpenFile(filePath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0600)
	if err != nil {
		return fmt.Errorf("failed to create output file: %w", err)
	}
	defer outFile.Close()

	recipient, err := age.NewScryptRecipient(passphrase)
	if err != nil {
		return fmt.Errorf("failed to create age recipient: %w", err)
	}

	w, err := age.Encrypt(outFile, recipient)
	if err != nil {
		return fmt.Errorf("failed to initialize encryption: %w", err)
	}

	if _, err := w.Write(plaintext); err != nil {
		return fmt.Errorf("failed to write encrypted data: %w", err)
	}

	if err := w.Close(); err != nil {
		return fmt.Errorf("failed to finalize encryption: %w", err)
	}

	return nil
}

// decryptKeysFromFile reads an age-encrypted key export and decrypts it.
func decryptKeysFromFile(filePath, passphrase string) ([]ExportedKey, error) {
	inFile, err := os.Open(filePath)
	if err != nil {
		return nil, fmt.Errorf("failed to open file: %w", err)
	}
	defer inFile.Close()

	identity, err := age.NewScryptIdentity(passphrase)
	if err != nil {
		return nil, fmt.Errorf("failed to create age identity: %w", err)
	}

	r, err := age.Decrypt(inFile, identity)
	if err != nil {
		return nil, fmt.Errorf("decryption failed: %w", err)
	}

	plaintext, err := io.ReadAll(r)
	if err != nil {
		return nil, fmt.Errorf("failed to read decrypted data: %w", err)
	}

	var export KeyExport
	if err := json.Unmarshal(plaintext, &export); err != nil {
		return nil, fmt.Errorf("failed to parse key export: %w", err)
	}

	if export.Version != 2 && export.Version != 3 {
		return nil, fmt.Errorf("unsupported key export version: %d (expected 2 or 3)", export.Version)
	}

	return export.Keys, nil
}

type passphraseInput struct {
	file  string
	stdin bool
}

// getPassphrase reads one validated passphrase from an explicit source or a
// hidden interactive prompt.
func getPassphrase(input passphraseInput, prompt string, confirm bool) (string, error) {
	if err := validateSecretSources(
		secretSource{name: "--passphrase-file", selected: input.file != ""},
		secretSource{name: "--passphrase-stdin", selected: input.stdin},
	); err != nil {
		return "", err
	}

	if input.file != "" {
		passphrase, err := readSecretFile(input.file)
		if err != nil {
			return "", fmt.Errorf("failed to read passphrase file: %w", err)
		}
		return requirePassphrase(passphrase)
	}
	if input.stdin {
		passphrase, err := readSecretStdin()
		if err != nil {
			return "", fmt.Errorf("failed to read passphrase from stdin: %w", err)
		}
		return requirePassphrase(passphrase)
	}

	if !term.IsTerminal(int(syscall.Stdin)) {
		return "", fmt.Errorf("non-interactive passphrase input requires --passphrase-stdin or --passphrase-file")
	}

	// Interactive: prompt with hidden input.
	fmt.Fprint(os.Stderr, prompt)
	pass, err := term.ReadPassword(int(syscall.Stdin))
	fmt.Fprintln(os.Stderr) // newline after hidden input
	if err != nil {
		return "", err
	}

	if len(pass) == 0 {
		return "", fmt.Errorf("passphrase cannot be empty")
	}

	if confirm {
		fmt.Fprint(os.Stderr, "Confirm passphrase: ")
		pass2, err := term.ReadPassword(int(syscall.Stdin))
		fmt.Fprintln(os.Stderr)
		if err != nil {
			return "", err
		}
		if string(pass) != string(pass2) {
			return "", fmt.Errorf("passphrases do not match")
		}
	}

	return string(pass), nil
}

func requirePassphrase(passphrase string) (string, error) {
	if passphrase == "" {
		return "", fmt.Errorf("passphrase cannot be empty")
	}
	return passphrase, nil
}

// connectForKeys connects to NATS for key operations (same pattern as backup).
func connectForKeys(cfg config.ChattoConfig) (*nats.Conn, error) {
	authOpts, err := natsauth.ConnectOptions(cfg.NATS.Client.NATSAuthConfig())
	if err != nil {
		return nil, fmt.Errorf("failed to get NATS auth options: %w", err)
	}
	nc, err := nats.Connect(cfg.NATS.Client.URL, authOpts...)
	if err != nil {
		return nil, fmt.Errorf("failed to connect to NATS: %w", err)
	}
	return nc, nil
}
