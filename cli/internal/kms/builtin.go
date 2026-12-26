// Package kms defines Chatto's key-wrapping boundary.
package kms

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"strings"

	keymaterialv1 "github.com/chattocorp/chatto/cli/internal/pb/chatto/core/key_material/v1"

	"github.com/charmbracelet/log"
	gonanoid "github.com/matoous/go-nanoid/v2"
	"github.com/nats-io/nats.go/jetstream"
	"google.golang.org/protobuf/proto"

	"github.com/chattocorp/chatto/cli/internal/encryption"
	"github.com/chattocorp/chatto/pkg/jetstreamutil"
)

const (
	// AlgorithmBuiltinXChaCha20Poly1305V1 identifies the built-in in-process
	// wrapper used for protobuf UserKeyEncryptionKey records in ENCRYPTION_KEYS.
	AlgorithmBuiltinXChaCha20Poly1305V1 = "builtin-xchacha20-poly1305-v1"
	// AlgorithmLiveKitCallE2EEV1 identifies raw per-call LiveKit E2EE keys
	// stored behind the KMS boundary.
	AlgorithmLiveKitCallE2EEV1 = "livekit-call-e2ee-v1"
)

var (
	ErrInvalidKeyRef                = errors.New("invalid key ref")
	ErrUnsupportedWrappingAlgorithm = errors.New("unsupported content key wrapping algorithm")
)

const (
	keyRefAlphabet = "0123456789ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz"
	keyRefLength   = 24
)

// WrappedContentKey is the opaque wrapped-key material returned by a KMS.
type WrappedContentKey struct {
	EncryptedContentKey []byte
	Nonce               []byte
	Algorithm           string
	Metadata            []byte
}

// KeyWrapper is the key-only KMS boundary used by Chatto core.
type KeyWrapper interface {
	CreateKey(ctx context.Context, owner string) (string, error)
	KeyExists(ctx context.Context, keyRef string) (bool, error)
	WrapContentKey(ctx context.Context, keyRef string, contentKey, aad []byte) (*WrappedContentKey, error)
	UnwrapContentKey(ctx context.Context, keyRef string, wrapped WrappedContentKey, aad []byte) ([]byte, error)
	ShredKey(ctx context.Context, keyRef string) error
}

// CallKeyStore owns short-lived per-call media encryption keys.
type CallKeyStore interface {
	CreateCallKey(ctx context.Context, callID string) (keyRef string, encodedKey string, err error)
	GetCallKey(ctx context.Context, keyRef string) (encodedKey string, err error)
	CallKeyExists(ctx context.Context, keyRef string) (bool, error)
	ShredCallKey(ctx context.Context, keyRef string) error
}

// LegacyKeyProvider exposes raw local KEKs only for decrypting pre-envelope
// message bodies. New code should use KeyWrapper instead.
type LegacyKeyProvider interface {
	LegacyUserKey(ctx context.Context, userID string) ([]byte, error)
}

// Providers separates key wrapping from legacy reads and short-lived call keys.
type Providers struct {
	Wrapper KeyWrapper
	Legacy  LegacyKeyProvider
	Calls   CallKeyStore
}

// NewProviders selects the key providers for both core and standalone search.
// Each runtime supplies its own handle to ENCRYPTION_KEYS.
func NewProviders(kv *jetstreamutil.KeyValue, logger *log.Logger) Providers {
	builtin := NewBuiltin(kv, logger)
	return Providers{Wrapper: builtin, Legacy: builtin, Calls: builtin}
}

// Builtin is Chatto's default in-process KMS.
type Builtin struct {
	kv     *jetstreamutil.KeyValue
	logger *log.Logger
}

var _ KeyWrapper = (*Builtin)(nil)
var _ LegacyKeyProvider = (*Builtin)(nil)
var _ CallKeyStore = (*Builtin)(nil)

// NewBuiltin creates a KV-backed KMS. The KV bucket should be ENCRYPTION_KEYS.
func NewBuiltin(kv *jetstreamutil.KeyValue, logger *log.Logger) *Builtin {
	if logger == nil {
		logger = log.WithPrefix("kms.Builtin")
	}
	return &Builtin{kv: kv, logger: logger}
}

// LegacyUserKeyRef returns the key of a user's raw 32-byte legacy key. Only
// message bodies written before envelope encryption use it, and new writes
// never do. Upgrades and key-bearing backups must keep it while those bodies
// stay readable. Crypto-shredding must remove it together with the user's
// current KEK.
func LegacyUserKeyRef(userID string) string {
	return "user." + userID
}

func CallKeyRef(callID string) string {
	return "call.e2ee." + callID
}

func IsKeyRef(keyRef string) bool {
	return strings.HasPrefix(keyRef, "kek.") || strings.HasPrefix(keyRef, "user.")
}

func IsCallKeyRef(keyRef string) bool {
	return strings.HasPrefix(keyRef, "call.e2ee.")
}

func ValidateKeyRef(keyRef string) error {
	if IsKeyRef(keyRef) {
		return nil
	}
	return fmt.Errorf("%w for KMS operation: %s", ErrInvalidKeyRef, keyRef)
}

func ValidateCallKeyRef(keyRef string) error {
	if IsCallKeyRef(keyRef) {
		return nil
	}
	return fmt.Errorf("%w for call key operation: %s", ErrInvalidKeyRef, keyRef)
}

func keyPath(keyRef string) string {
	return keyRef
}

func encodeUserKeyEncryptionKey(key []byte) ([]byte, error) {
	if len(key) != encryption.KeySize {
		return nil, fmt.Errorf("invalid KEK length: got %d, want %d", len(key), encryption.KeySize)
	}
	data, err := proto.Marshal(&keymaterialv1.UserKeyEncryptionKey{
		Key:       key,
		Algorithm: AlgorithmBuiltinXChaCha20Poly1305V1,
	})
	if err != nil {
		return nil, fmt.Errorf("failed to encode encryption key: %w", err)
	}
	return data, nil
}

func DecodeUserKeyEncryptionKeyRecord(keyRef string, data []byte) ([]byte, error) {
	if err := ValidateKeyRef(keyRef); err != nil {
		return nil, err
	}
	if strings.HasPrefix(keyRef, "user.") {
		if len(data) == encryption.KeySize {
			return append([]byte(nil), data...), nil
		}
		return nil, fmt.Errorf("invalid legacy user key record")
	}
	var stored keymaterialv1.UserKeyEncryptionKey
	if err := proto.Unmarshal(data, &stored); err == nil &&
		stored.GetAlgorithm() == AlgorithmBuiltinXChaCha20Poly1305V1 &&
		len(stored.GetKey()) == encryption.KeySize {
		return append([]byte(nil), stored.GetKey()...), nil
	}
	if len(data) == encryption.KeySize {
		return append([]byte(nil), data...), nil
	}
	if stored.GetAlgorithm() != "" && stored.GetAlgorithm() != AlgorithmBuiltinXChaCha20Poly1305V1 {
		return nil, fmt.Errorf("%w: %s", ErrUnsupportedWrappingAlgorithm, stored.GetAlgorithm())
	}
	if len(stored.GetKey()) > 0 && len(stored.GetKey()) != encryption.KeySize {
		return nil, fmt.Errorf("invalid key-encryption-key length: got %d, want %d", len(stored.GetKey()), encryption.KeySize)
	}
	return nil, fmt.Errorf("invalid key-encryption-key record")
}

// RecordKind identifies the role of a record in ENCRYPTION_KEYS.
type RecordKind string

const (
	RecordKEK        RecordKind = "key encryption"
	RecordLegacyUser RecordKind = "legacy user"
	RecordCall       RecordKind = "call"
)

// ValidateRecord checks the stored format independently of export policy.
// It returns the known kind even for malformed data. Errors omit references
// and stored values so callers can report them to operators.
func ValidateRecord(ref string, data []byte) (RecordKind, error) {
	var kind RecordKind
	var err error
	switch {
	case IsCallKeyRef(ref):
		kind = RecordCall
		_, err = decodeCallKeyRecord(ref, data)
	case IsKeyRef(ref):
		kind = RecordKEK
		if strings.HasPrefix(ref, "user.") {
			kind = RecordLegacyUser
		}
		_, err = DecodeUserKeyEncryptionKeyRecord(ref, data)
	default:
		return "", ErrInvalidKeyRef
	}
	if err != nil {
		return kind, fmt.Errorf("invalid %s key record", kind)
	}
	return kind, nil
}

func decodeCallKeyRecord(keyRef string, data []byte) ([]byte, error) {
	if err := ValidateCallKeyRef(keyRef); err != nil {
		return nil, err
	}
	var stored keymaterialv1.UserKeyEncryptionKey
	if err := proto.Unmarshal(data, &stored); err != nil {
		return nil, fmt.Errorf("failed to decode call key: %w", err)
	}
	if stored.GetAlgorithm() != AlgorithmLiveKitCallE2EEV1 {
		if stored.GetAlgorithm() == "" {
			return nil, fmt.Errorf("invalid call key: algorithm is empty")
		}
		return nil, fmt.Errorf("%w: %s", ErrUnsupportedWrappingAlgorithm, stored.GetAlgorithm())
	}
	if len(stored.GetKey()) != encryption.KeySize {
		return nil, fmt.Errorf("invalid call key length: got %d, want %d", len(stored.GetKey()), encryption.KeySize)
	}
	return append([]byte(nil), stored.GetKey()...), nil
}

// getEntry reads a KEK from any replica. KEKs never change after Create, so
// an older revision is the same key. A miss is decided again through the
// stream leader, so a key created through another replica is never reported
// missing. A successful read can still precede a shred.
func (b *Builtin) getEntry(ctx context.Context, keyRef string) (jetstream.KeyValueEntry, error) {
	entry, err := b.kv.GetAnyReplica(ctx, keyPath(keyRef))
	if errors.Is(err, jetstream.ErrKeyNotFound) {
		return b.kv.Get(ctx, keyPath(keyRef))
	}
	return entry, err
}

func (b *Builtin) getKey(ctx context.Context, keyRef string) ([]byte, error) {
	if err := ValidateKeyRef(keyRef); err != nil {
		return nil, err
	}
	entry, err := b.getEntry(ctx, keyRef)
	if err != nil {
		if errors.Is(err, jetstream.ErrKeyNotFound) {
			return nil, nil
		}
		return nil, fmt.Errorf("failed to get encryption key: %w", err)
	}
	key, err := DecodeUserKeyEncryptionKeyRecord(keyRef, entry.Value())
	if err != nil {
		return nil, fmt.Errorf("failed to decode encryption key %s: %w", keyRef, err)
	}
	return key, nil
}

// LegacyUserKey returns a raw KEK for legacy direct-key body decrypt only.
func (b *Builtin) LegacyUserKey(ctx context.Context, userID string) ([]byte, error) {
	return b.getKey(ctx, LegacyUserKeyRef(userID))
}

func newKeyRef() (string, error) {
	id, err := gonanoid.Generate(keyRefAlphabet, keyRefLength)
	if err != nil {
		return "", err
	}
	return "kek." + id, nil
}

// CreateKey generates and stores a new KEK, returning its opaque KMS key ref.
func (b *Builtin) CreateKey(ctx context.Context, owner string) (string, error) {
	key, err := encryption.GenerateKey()
	if err != nil {
		return "", err
	}
	for range 5 {
		keyRef, err := newKeyRef()
		if err != nil {
			return "", err
		}
		data, err := encodeUserKeyEncryptionKey(key)
		if err != nil {
			return "", err
		}
		if _, err := b.kv.Create(ctx, keyPath(keyRef), data); err != nil {
			if jetstreamutil.IsSequenceConflict(err) {
				continue
			}
			return "", fmt.Errorf("failed to store encryption key: %w", err)
		}
		b.logger.Info("created encryption key", "key_ref", keyRef, "owner", owner)
		return keyRef, nil
	}
	return "", fmt.Errorf("failed to allocate unique encryption key ref")
}

// KeyExists checks if a KEK exists.
func (b *Builtin) KeyExists(ctx context.Context, keyRef string) (bool, error) {
	if err := ValidateKeyRef(keyRef); err != nil {
		return false, err
	}
	_, err := b.getEntry(ctx, keyRef)
	if err != nil {
		if errors.Is(err, jetstream.ErrKeyNotFound) {
			return false, nil
		}
		return false, err
	}
	return true, nil
}

// CreateCallKey generates and stores a per-call LiveKit E2EE key.
func (b *Builtin) CreateCallKey(ctx context.Context, callID string) (string, string, error) {
	if callID == "" {
		return "", "", fmt.Errorf("%w for call key operation: empty call id", ErrInvalidKeyRef)
	}
	key, err := encryption.GenerateKey()
	if err != nil {
		return "", "", err
	}
	keyRef := CallKeyRef(callID)
	data, err := proto.Marshal(&keymaterialv1.UserKeyEncryptionKey{
		Key:       key,
		Algorithm: AlgorithmLiveKitCallE2EEV1,
	})
	if err != nil {
		return "", "", fmt.Errorf("failed to encode call key: %w", err)
	}
	if _, err := b.kv.Create(ctx, keyPath(keyRef), data); err != nil {
		if jetstreamutil.IsSequenceConflict(err) {
			return "", "", fmt.Errorf("call key already exists: %w", err)
		}
		return "", "", fmt.Errorf("failed to store call key: %w", err)
	}
	b.logger.Info("created call encryption key", "key_ref", keyRef)
	return keyRef, base64.RawStdEncoding.EncodeToString(key), nil
}

// GetCallKey returns the base64url-encoded per-call LiveKit E2EE key.
func (b *Builtin) GetCallKey(ctx context.Context, keyRef string) (string, error) {
	if err := ValidateCallKeyRef(keyRef); err != nil {
		return "", err
	}
	entry, err := b.getEntry(ctx, keyRef)
	if err != nil {
		if errors.Is(err, jetstream.ErrKeyNotFound) {
			return "", encryption.ErrKeyNotFound
		}
		return "", fmt.Errorf("failed to get call key: %w", err)
	}
	key, err := decodeCallKeyRecord(keyRef, entry.Value())
	if err != nil {
		return "", err
	}
	return base64.RawStdEncoding.EncodeToString(key), nil
}

func (b *Builtin) CallKeyExists(ctx context.Context, keyRef string) (bool, error) {
	if err := ValidateCallKeyRef(keyRef); err != nil {
		return false, err
	}
	_, err := b.getEntry(ctx, keyRef)
	if err != nil {
		if errors.Is(err, jetstream.ErrKeyNotFound) {
			return false, nil
		}
		return false, err
	}
	return true, nil
}

// WrapContentKey wraps a content key with the referenced built-in KEK.
func (b *Builtin) WrapContentKey(ctx context.Context, keyRef string, contentKey, aad []byte) (*WrappedContentKey, error) {
	kek, err := b.getKey(ctx, keyRef)
	if err != nil {
		return nil, err
	}
	if kek == nil {
		return nil, encryption.ErrKeyNotFound
	}
	wrapped, err := encryption.WrapContentKey(kek, contentKey, aad)
	if err != nil {
		return nil, err
	}
	return &WrappedContentKey{
		EncryptedContentKey: wrapped.EncryptedContentKey,
		Nonce:               wrapped.Nonce,
		Algorithm:           AlgorithmBuiltinXChaCha20Poly1305V1,
	}, nil
}

// UnwrapContentKey unwraps a content key with the referenced built-in KEK.
func (b *Builtin) UnwrapContentKey(ctx context.Context, keyRef string, wrapped WrappedContentKey, aad []byte) ([]byte, error) {
	if wrapped.Algorithm != "" && wrapped.Algorithm != AlgorithmBuiltinXChaCha20Poly1305V1 {
		return nil, fmt.Errorf("%w: %s", ErrUnsupportedWrappingAlgorithm, wrapped.Algorithm)
	}
	kek, err := b.getKey(ctx, keyRef)
	if err != nil {
		return nil, err
	}
	if kek == nil {
		return nil, encryption.ErrKeyNotFound
	}
	return encryption.UnwrapContentKey(kek, wrapped.EncryptedContentKey, wrapped.Nonce, aad)
}

// ShredKey permanently removes a KEK.
func (b *Builtin) ShredKey(ctx context.Context, keyRef string) error {
	if err := ValidateKeyRef(keyRef); err != nil {
		return err
	}
	err := b.kv.Purge(ctx, keyPath(keyRef))
	if err != nil {
		if errors.Is(err, jetstream.ErrKeyNotFound) {
			return nil
		}
		return fmt.Errorf("failed to delete encryption key: %w", err)
	}
	b.logger.Info("shredded encryption key", "key_ref", keyRef)
	return nil
}

func (b *Builtin) ShredCallKey(ctx context.Context, keyRef string) error {
	if err := ValidateCallKeyRef(keyRef); err != nil {
		return err
	}
	err := b.kv.Purge(ctx, keyPath(keyRef))
	if err != nil {
		if errors.Is(err, jetstream.ErrKeyNotFound) {
			return nil
		}
		return fmt.Errorf("failed to delete call key: %w", err)
	}
	b.logger.Info("shredded call encryption key", "key_ref", keyRef)
	return nil
}
