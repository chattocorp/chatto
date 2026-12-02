package pictures

import (
	"context"
	"errors"
	"fmt"

	"github.com/chattocorp/chatto/authling/internal/accounts"
	corev1 "github.com/chattocorp/chatto/authling/internal/pb/authling/core/v1"
	"github.com/nats-io/nats.go/jetstream"
)

// MaxObjectBytes bounds a stored picture object. A 512 × 512 JPEG with the
// authentication tag is far smaller; the bound stops a damaged or foreign
// object from using unbounded memory on read.
const MaxObjectBytes = 2 << 20

// Objects stores encrypted pictures in one NATS object store. It implements
// accounts.PictureObjects. It never decrypts and never sees plaintext.
type Objects struct {
	store jetstream.ObjectStore
	name  string
}

var _ accounts.PictureObjects = (*Objects)(nil)

// NewObjects binds the provisioned profile-picture object store.
func NewObjects(store jetstream.ObjectStore, name string) *Objects {
	return &Objects{store: store, name: name}
}

// Location returns the NATS location of a new picture object.
func (o *Objects) Location(pictureID string) *corev1.ProfilePictureLocation {
	return &corev1.ProfilePictureLocation{Backend: &corev1.ProfilePictureLocation_Nats{Nats: &corev1.NATSObjectLocation{ObjectStore: o.name, ObjectName: pictureID}}}
}

// objectName returns the object name of a location in this store. Authling
// has one backend; a location in another store or backend is an error.
func (o *Objects) objectName(location *corev1.ProfilePictureLocation) (string, error) {
	nats := location.GetNats()
	if nats == nil || nats.GetObjectStore() != o.name || nats.GetObjectName() == "" {
		return "", fmt.Errorf("unsupported profile picture location")
	}
	return nats.GetObjectName(), nil
}

// Put writes one encrypted picture object.
func (o *Objects) Put(ctx context.Context, location *corev1.ProfilePictureLocation, ciphertext []byte) error {
	name, err := o.objectName(location)
	if err != nil {
		return err
	}
	if len(ciphertext) > MaxObjectBytes {
		return fmt.Errorf("profile picture object is too large")
	}
	if _, err := o.store.PutBytes(ctx, name, ciphertext); err != nil {
		return fmt.Errorf("store profile picture: %w", err)
	}
	return nil
}

// Get reads one encrypted picture object. It returns
// accounts.ErrPictureNotFound when the object does not exist.
func (o *Objects) Get(ctx context.Context, location *corev1.ProfilePictureLocation) ([]byte, error) {
	name, err := o.objectName(location)
	if err != nil {
		return nil, err
	}
	info, err := o.store.GetInfo(ctx, name)
	if errors.Is(err, jetstream.ErrObjectNotFound) {
		return nil, accounts.ErrPictureNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("read profile picture info: %w", err)
	}
	if info.Size > MaxObjectBytes {
		return nil, fmt.Errorf("profile picture object is too large")
	}
	data, err := o.store.GetBytes(ctx, name)
	if errors.Is(err, jetstream.ErrObjectNotFound) {
		return nil, accounts.ErrPictureNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("read profile picture: %w", err)
	}
	if len(data) > MaxObjectBytes {
		return nil, fmt.Errorf("profile picture object is too large")
	}
	return data, nil
}

// Delete removes one picture object. A missing object is not an error, so
// cleanup jobs can repeat the deletion.
func (o *Objects) Delete(ctx context.Context, location *corev1.ProfilePictureLocation) error {
	name, err := o.objectName(location)
	if err != nil {
		return err
	}
	if err := o.store.Delete(ctx, name); err != nil && !errors.Is(err, jetstream.ErrObjectNotFound) {
		return fmt.Errorf("delete profile picture: %w", err)
	}
	return nil
}
