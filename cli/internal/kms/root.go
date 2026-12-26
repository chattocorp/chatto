// SPDX-FileCopyrightText: 2026-present Chatto contributors
//
// SPDX-License-Identifier: AGPL-3.0-or-later

package kms

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/binary"
	"errors"
	"io"
	"os"
	"runtime"
	"time"

	"github.com/nats-io/nats.go/jetstream"
	"google.golang.org/protobuf/proto"

	km "github.com/chattocorp/chatto/cli/internal/pb/chatto/core/key_material/v1"
	"github.com/chattocorp/chatto/pkg/datacrypto"
	"github.com/chattocorp/chatto/pkg/jetstreamutil"
)

// StorageKeyRef is the immutable activation record. It follows the backup
// policy of ENCRYPTION_KEYS and must survive for the life of the deployment.
const StorageKeyRef = "root.storage"
const fileScheme = "file-xchacha20-poly1305-v1"

var (
	errRootRequired    = errors.New("root key protection is active. Configure core.root_key_file")
	errRootDenied      = errors.New("root key access denied")
	errRootUnavailable = errors.New("root key unavailable")
	errWrongRoot       = errors.New("root key does not authenticate the storage key")
	errCorrupt         = errors.New("invalid protected key record")
)

// rootProvider wraps only the deployment storage key. Implementations must
// authenticate aad and return safe errors without provider details or secrets.
// The version selects the provider key, never a path supplied by storage.
type rootProvider interface {
	scheme() string
	version() string
	wrap(ctx context.Context, key, aad []byte) ([]byte, error)
	unwrap(ctx context.Context, version string, wrapped, aad []byte) ([]byte, error)
}

type fileRoot []byte

func loadFileRoot(path string) (fileRoot, error) {
	info, err := os.Stat(path)
	if errors.Is(err, os.ErrPermission) {
		return nil, errRootDenied
	}
	if err != nil || !info.Mode().IsRegular() {
		return nil, errRootUnavailable
	}
	f, err := os.Open(path)
	if errors.Is(err, os.ErrPermission) {
		return nil, errRootDenied
	}
	if err != nil {
		return nil, errRootUnavailable
	}
	defer f.Close()
	info, err = f.Stat()
	if err != nil || !info.Mode().IsRegular() {
		return nil, errRootUnavailable
	}
	// A read-only service group may read a mounted secret. Windows uses ACLs.
	if runtime.GOOS != "windows" && info.Mode().Perm()&0037 != 0 {
		return nil, errors.New("root key file permissions must restrict access to the owner and optional read-only group")
	}
	key, err := io.ReadAll(io.LimitReader(f, datacrypto.KeySize+1))
	if err != nil || len(key) != datacrypto.KeySize || bytes.Equal(key, make([]byte, datacrypto.KeySize)) {
		clear(key)
		return nil, errors.New("root key file must contain exactly 32 random bytes")
	}
	return key, nil
}

func (fileRoot) scheme() string { return fileScheme }

func (fileRoot) version() string { return "1" }

func (f fileRoot) wrap(ctx context.Context, key, aad []byte) ([]byte, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	sealed, err := datacrypto.WrapKey(f, key, aad)
	if err != nil {
		return nil, errRootUnavailable
	}
	return append(sealed.Nonce, sealed.Ciphertext...), nil
}

func (f fileRoot) unwrap(ctx context.Context, version string, wrapped, aad []byte) ([]byte, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if version != f.version() || len(wrapped) != datacrypto.NonceSize+48 {
		return nil, errCorrupt
	}
	key, err := datacrypto.UnwrapKey(f, wrapped[datacrypto.NonceSize:], wrapped[:datacrypto.NonceSize], aad)
	if err != nil {
		return nil, errWrongRoot
	}
	return key, nil
}

// Length framing keeps arbitrary references and metadata unambiguous.
func binding(domain string, id []byte, fields ...string) []byte {
	b := append([]byte(domain), id...)
	for _, s := range fields {
		b = binary.BigEndian.AppendUint64(b, uint64(len(s)))
		b = append(b, s...)
	}
	return b
}

func storageAAD(r *km.StorageKey) []byte {
	return binding("chatto:storage:v1", r.StorageKeyId, StorageKeyRef, r.Provider, r.RootKeyVersion)
}

func parseStorage(data []byte) (*km.StorageKey, error) {
	var r km.StorageKey
	if proto.Unmarshal(data, &r) != nil || r.Version != 1 || len(r.StorageKeyId) != 16 || r.Provider != fileScheme || r.RootKeyVersion != "1" || len(r.WrappedKey) != datacrypto.NonceSize+48 {
		return nil, errCorrupt
	}
	return &r, nil
}

type storageKey struct{ id, key []byte }

func openStorage(ctx context.Context, kv *jetstreamutil.KeyValue, root rootProvider) (*storageKey, error) {
	entry, err := kv.Get(ctx, StorageKeyRef)
	if errors.Is(err, jetstream.ErrKeyNotFound) {
		if root == nil {
			return nil, nil
		}
		return activate(ctx, kv, root)
	}
	if err != nil {
		return nil, errors.New("cannot read root protection state")
	}
	return decodeStorage(ctx, root, entry.Value())
}

func readWinner(ctx context.Context, kv *jetstreamutil.KeyValue, root rootProvider) (*storageKey, error) {
	entry, err := kv.Get(ctx, StorageKeyRef)
	if err != nil {
		return nil, errors.New("cannot read root protection state")
	}
	return decodeStorage(ctx, root, entry.Value())
}

func decodeStorage(ctx context.Context, root rootProvider, data []byte) (*storageKey, error) {
	if root == nil {
		return nil, errRootRequired
	}
	r, err := parseStorage(data)
	if err != nil {
		return nil, err
	}
	if r.Provider != root.scheme() {
		return nil, errWrongRoot
	}
	key, err := root.unwrap(ctx, r.RootKeyVersion, r.WrappedKey, storageAAD(r))
	if err != nil {
		return nil, err
	}
	if len(key) != datacrypto.KeySize {
		return nil, errCorrupt
	}
	return &storageKey{r.StorageKeyId, key}, nil
}

// Activation is a stopped-deployment operation. A missing storage key in a
// previously protected store must never be replaced with a fresh one.
func activate(ctx context.Context, kv *jetstreamutil.KeyValue, root rootProvider) (*storageKey, error) {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Minute)
	defer cancel()
	w, err := kv.WatchAll(ctx, jetstream.IgnoreDeletes())
	if err != nil {
		return nil, errors.New("cannot inspect keys before activation")
	}
	defer w.Stop()
scan:
	for {
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case e, ok := <-w.Updates():
			if !ok {
				return nil, errors.New("key scan interrupted before activation")
			}
			if e == nil {
				break scan
			}
			if e.Key() == StorageKeyRef {
				return readWinner(ctx, kv, root)
			}
			_, protected, err := ValidateRecord(e.Key(), e.Value())
			if err != nil || protected {
				return nil, errors.New("cannot initialize storage key over invalid or protected records. Run chatto keys verify and check for a missing storage key")
			}
		}
	}
	key, err := datacrypto.GenerateKey()
	if err != nil {
		return nil, err
	}
	defer clear(key)
	r := &km.StorageKey{Version: 1, StorageKeyId: make([]byte, 16), Provider: root.scheme(), RootKeyVersion: root.version()}
	rand.Read(r.StorageKeyId)
	r.WrappedKey, err = root.wrap(ctx, key, storageAAD(r))
	if err != nil {
		return nil, err
	}
	check, err := root.unwrap(ctx, r.RootKeyVersion, r.WrappedKey, storageAAD(r))
	if err != nil {
		return nil, err
	}
	defer clear(check)
	if !bytes.Equal(check, key) {
		return nil, errWrongRoot
	}
	data, err := proto.Marshal(r)
	if err != nil {
		return nil, errCorrupt
	}
	if _, err = parseStorage(data); err != nil {
		return nil, err
	}
	if _, err = kv.Create(ctx, StorageKeyRef, data); err != nil && !jetstreamutil.IsSequenceConflict(err) {
		return nil, errors.New("cannot persist storage key")
	}
	return readWinner(ctx, kv, root)
}
