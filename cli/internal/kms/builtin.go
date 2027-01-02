// Package kms defines Chatto's key-wrapping boundary.
package kms

import (
	"bytes"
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
	"github.com/chattocorp/chatto/pkg/datacrypto"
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
func NewProviders(ctx context.Context, kv *jetstreamutil.KeyValue, logger *log.Logger, rootFile string) (Providers, error) {
	var root rootProvider
	if rootFile != "" {
		f, err := loadFileRoot(rootFile)
		if err != nil {
			return Providers{}, err
		}
		defer clear(f)
		root = f
	}
	sk, err := openStorage(ctx, kv, root)
	if err != nil {
		return Providers{}, err
	}
	builtin := newBuiltin(kv, logger)
	builtin.storage = sk
	return Providers{Wrapper: builtin, Legacy: builtin, Calls: builtin}, nil
}

// Builtin is Chatto's default in-process KMS.
type Builtin struct {
	storage *storageKey
	kv      *jetstreamutil.KeyValue
	logger  *log.Logger
}

var _ KeyWrapper = (*Builtin)(nil)
var _ LegacyKeyProvider = (*Builtin)(nil)
var _ CallKeyStore = (*Builtin)(nil)

// newBuiltin creates a KV-backed KMS. The KV bucket should be ENCRYPTION_KEYS.
func newBuiltin(kv *jetstreamutil.KeyValue, logger *log.Logger) *Builtin {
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
	return ErrInvalidKeyRef
}

func ValidateCallKeyRef(keyRef string) error {
	if IsCallKeyRef(keyRef) {
		return nil
	}
	return ErrInvalidKeyRef
}

func keyPath(keyRef string) string {
	return keyRef
}

func (b *Builtin) encode(ref, algorithm string, key []byte) ([]byte, error) {
	r := &keymaterialv1.UserKeyEncryptionKey{Algorithm: algorithm}
	if b.storage == nil {
		r.Key = key
	} else {
		sk := b.storage
		sealed, err := datacrypto.WrapKey(sk.key, key, binding("chatto:record:v1", sk.id, ref, algorithm))
		if err != nil {
			return nil, errCorrupt
		}
		r.ProtectedKey = &keymaterialv1.ProtectedKey{Version: 1, StorageKeyId: sk.id, Nonce: sealed.Nonce, Ciphertext: sealed.Ciphertext}
	}
	return proto.Marshal(r)
}

func parseRecord(ref string, data []byte) (RecordKind, *keymaterialv1.UserKeyEncryptionKey, error) {
	var r keymaterialv1.UserKeyEncryptionKey
	kind := RecordKEK
	algorithm := AlgorithmBuiltinXChaCha20Poly1305V1
	switch {
	case IsCallKeyRef(ref):
		kind, algorithm = RecordCall, AlgorithmLiveKitCallE2EEV1
	case strings.HasPrefix(ref, "user."):
		if len(data) != encryption.KeySize {
			return RecordLegacyUser, nil, errors.New("invalid legacy user key record")
		}
		r.Key = data
		return RecordLegacyUser, &r, nil
	case IsKeyRef(ref):
		if len(data) == encryption.KeySize {
			r.Key = data
			return kind, &r, nil
		}
	default:
		return "", nil, ErrInvalidKeyRef
	}
	if proto.Unmarshal(data, &r) != nil {
		return kind, nil, errCorrupt
	}
	if r.Algorithm != algorithm {
		return kind, nil, ErrUnsupportedWrappingAlgorithm
	}
	if p := r.ProtectedKey; p != nil {
		if len(r.Key) != 0 || p.Version != 1 || len(p.StorageKeyId) != 16 || len(p.Nonce) != datacrypto.NonceSize || len(p.Ciphertext) != 48 {
			return kind, nil, errCorrupt
		}
	} else if len(r.Key) != encryption.KeySize {
		return kind, nil, errors.New("invalid key-encryption-key length")
	}
	return kind, &r, nil
}

func (b *Builtin) decode(ref string, data []byte) ([]byte, error) {
	_, r, err := parseRecord(ref, data)
	if err != nil {
		return nil, err
	}
	p := r.ProtectedKey
	if p == nil {
		return bytes.Clone(r.Key), nil
	}
	if b.storage == nil {
		return nil, errRootRequired
	}
	if !bytes.Equal(b.storage.id, p.StorageKeyId) {
		return nil, errCorrupt
	}
	key, err := datacrypto.UnwrapKey(b.storage.key, p.Ciphertext, p.Nonce, binding("chatto:record:v1", p.StorageKeyId, ref, r.Algorithm))
	if err != nil {
		return nil, errCorrupt
	}
	return key, nil
}

// RecordKind identifies the role of a record in ENCRYPTION_KEYS.
type RecordKind string

const (
	RecordStorage    RecordKind = "storage"
	RecordKEK        RecordKind = "key encryption"
	RecordLegacyUser RecordKind = "legacy user"
	RecordCall       RecordKind = "call"
)

// ValidateRecord checks the stored format independently of export policy.
// It returns the known kind even for malformed data. Errors omit references
// and stored values so callers can report them to operators.
// The second result reports protection of a valid inner key.
func ValidateRecord(ref string, data []byte) (RecordKind, bool, error) {
	if ref == StorageKeyRef {
		_, err := parseStorage(data)
		return RecordStorage, false, err
	}
	kind, r, err := parseRecord(ref, data)
	return kind, r.GetProtectedKey() != nil, err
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
	key, err := b.decode(keyRef, entry.Value())
	if err != nil {
		return nil, fmt.Errorf("failed to decode encryption key: %w", err)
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
func (b *Builtin) CreateKey(ctx context.Context, _ string) (string, error) {
	key, err := encryption.GenerateKey()
	if err != nil {
		return "", err
	}
	for range 5 {
		keyRef, err := newKeyRef()
		if err != nil {
			return "", err
		}
		data, err := b.encode(keyRef, AlgorithmBuiltinXChaCha20Poly1305V1, key)
		if err != nil {
			return "", err
		}
		if _, err := b.kv.Create(ctx, keyPath(keyRef), data); err != nil {
			if jetstreamutil.IsSequenceConflict(err) {
				continue
			}
			return "", fmt.Errorf("failed to store encryption key: %w", err)
		}
		b.logger.Info("created encryption key")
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
	data, err := b.encode(keyRef, AlgorithmLiveKitCallE2EEV1, key)
	if err != nil {
		return "", "", fmt.Errorf("failed to encode call key: %w", err)
	}
	if _, err := b.kv.Create(ctx, keyPath(keyRef), data); err != nil {
		if jetstreamutil.IsSequenceConflict(err) {
			return "", "", fmt.Errorf("call key already exists: %w", err)
		}
		return "", "", fmt.Errorf("failed to store call key: %w", err)
	}
	b.logger.Info("created call encryption key")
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
	key, err := b.decode(keyRef, entry.Value())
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
	b.logger.Info("shredded encryption key")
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
	b.logger.Info("shredded call encryption key")
	return nil
}
