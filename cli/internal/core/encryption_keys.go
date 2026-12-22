package core

import (
	"context"
	"errors"

	"github.com/chattocorp/chatto/cli/internal/dekstore"
	"github.com/chattocorp/chatto/cli/internal/kms"
	evtv1 "github.com/chattocorp/chatto/cli/internal/pb/chatto/core/evt/v1"
)

// encryptionManager handles message body encryption/decryption.
type encryptionManager struct {
	keyWrapper  kms.KeyWrapper
	legacyKeys  kms.LegacyKeyProvider
	callKeys    kms.CallKeyStore
	contentKeys *dekstore.Store
}

// KeyWrapper returns the key-only KMS boundary used by encryption operations.
func (c *ChattoCore) KeyWrapper() kms.KeyWrapper {
	return c.encryption.keyWrapper
}

func (c *ChattoCore) deleteEncryptionKeyOnly(ctx context.Context, keyRef string) error {
	if c.encryption.keyWrapper == nil {
		return nil
	}
	return c.encryption.keyWrapper.ShredKey(ctx, keyRef)
}

func (c *ChattoCore) DeleteUserEncryptionKeyAs(ctx context.Context, actorID, userID string) error {
	if c.encryption.keyWrapper == nil {
		return nil // Encryption not configured
	}
	return c.keyShredding.Request(ctx, actorID, userID)
}

// wrapEventKey keeps the KMS result together with its wrapping key reference.
// The caller owns the wrapping key, including cleanup if the write fails.
func (c *ChattoCore) wrapEventKey(ctx context.Context, ref string, key, aad []byte) (*evtv1.WrappedContentKey, error) {
	wrapped, err := c.KeyWrapper().WrapContentKey(ctx, ref, key, aad)
	if err != nil {
		return nil, err
	}
	return &evtv1.WrappedContentKey{
		WrappingKeyRef:      ref,
		EncryptedContentKey: wrapped.EncryptedContentKey,
		Nonce:               wrapped.Nonce,
		Algorithm:           wrapped.Algorithm,
		Metadata:            wrapped.Metadata,
	}, nil
}

func (c *ChattoCore) unwrapEventKey(ctx context.Context, key *evtv1.WrappedContentKey, aad []byte) ([]byte, error) {
	if key.GetWrappingKeyRef() == "" {
		return nil, errors.New("missing event wrapping key reference")
	}
	return c.KeyWrapper().UnwrapContentKey(ctx, key.WrappingKeyRef, kms.WrappedContentKey{
		EncryptedContentKey: key.EncryptedContentKey,
		Nonce:               key.Nonce,
		Algorithm:           key.Algorithm,
		Metadata:            key.Metadata,
	}, aad)
}
